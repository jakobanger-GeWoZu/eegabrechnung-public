package edaportal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Fehlerarten. Die Meldungen sind für die Oberfläche gedacht und enthalten nie Token,
// Passwort, Mailadresse oder Zählpunkte.
var (
	// ErrAnmeldung: E-Mail-Adresse oder Passwort werden vom Portal abgelehnt.
	ErrAnmeldung = errors.New("Das EDA-Portal lehnt die Anmeldung ab. Bitte E-Mail-Adresse und Passwort prüfen.")
	// ErrKeinZugriff: angemeldet, aber ohne Berechtigung für diese Gemeinschaft.
	ErrKeinZugriff = errors.New("Das Portal-Konto hat keinen Zugriff auf diese Gemeinschaft.")
	// ErrNichtGefunden: Portal-ID unbekannt.
	ErrNichtGefunden = errors.New("Das EDA-Portal kennt diese Gemeinschaft nicht. Bitte RC-Nummer bzw. Portal-ID prüfen.")
	// ErrPortalGeaendert: Antwort hat ein unerwartetes Format, oder das Portal leitet weiter.
	ErrPortalGeaendert = errors.New("Das EDA-Portal antwortet anders als erwartet (vermutlich hat sich das Portal geändert). Bitte die Energiedaten vorerst als Excel-Datei importieren.")
	// ErrStoerung: Portal nicht erreichbar, überlastet (429/5xx) oder Zeitüberschreitung.
	ErrStoerung = errors.New("Das EDA-Portal ist gerade nicht erreichbar. Bitte später erneut versuchen.")
)

// Client spricht die interne Web-API des Portals. Nicht nebenläufig verwenden.
type Client struct {
	LoginBasis string
	APIBasis   string
	HTTP       *http.Client
	// Pause zwischen zwei Aufrufen; 0 nur in Tests.
	Pause time.Duration
	// Wartezeiten vor erneuten Versuchen bei einer vorübergehenden Störung (Netz, 429, 5xx);
	// danach gilt der Aufruf als gescheitert. Leer = kein erneuter Versuch (Tests).
	Wartezeiten []time.Duration

	email, passwort string
	token           string
	letzterAufruf   time.Time
}

// NewClient legt einen Client für das echte Portal an.
func NewClient(email, passwort string) *Client {
	return &Client{
		LoginBasis:  LoginBasis,
		APIBasis:    APIBasis,
		HTTP:        NeuerHTTPClient(),
		Pause:       Pause,
		Wartezeiten: Wartezeiten,
		email:       strings.ToLower(strings.TrimSpace(email)),
		passwort:    passwort,
	}
}

// NeuerHTTPClient: Zeitlimit, keine Weiterleitungen (eine 3xx gilt als „Portal geändert“,
// das Token folgt ihr nie).
func NeuerHTTPClient() *http.Client {
	return &http.Client{
		Timeout: Zeitlimit,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// Anmelden holt ein neues Token.
func (c *Client) Anmelden(ctx context.Context) error {
	body, _ := json.Marshal(map[string]string{"email": c.email, "password": c.passwort})
	status, antwort, err := c.roh(ctx, http.MethodPost, c.LoginBasis+pfadLogin, body, false)
	if err != nil {
		return err
	}
	switch status {
	case http.StatusOK, http.StatusCreated:
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusUnprocessableEntity:
		return ErrAnmeldung
	default:
		return statusFehler(status)
	}
	var daten map[string]any
	if json.Unmarshal(antwort, &daten) != nil {
		return ErrPortalGeaendert
	}
	token := sucheText(daten, "token", "accessToken", "access_token", "jwt")
	if token == "" {
		return ErrPortalGeaendert
	}
	c.token = token
	return nil
}

// Gemeinschaft ist ein Eintrag der Liste aller Gemeinschaften des Kontos.
type Gemeinschaft struct {
	PortalID string // {id} in den Pfaden
	RC       string // RC/GC/CC-Nummer
	ECID     string // 33-stellige Gemeinschafts-ID
	// Name und Art (RC_L/RC_R), falls die Liste sie liefert (sonst leer).
	Name string
	Art  string
}

// Gemeinschaften listet alle Gemeinschaften, auf die das Konto Zugriff hat.
func (c *Client) Gemeinschaften(ctx context.Context) ([]Gemeinschaft, error) {
	var antwort struct {
		Data []map[string]any `json:"data"`
	}
	if err := c.getJSON(ctx, c.APIBasis+pfadGemeinschaften, &antwort); err != nil {
		return nil, err
	}
	if antwort.Data == nil {
		return nil, ErrPortalGeaendert
	}
	out := make([]Gemeinschaft, 0, len(antwort.Data))
	for _, e := range antwort.Data {
		g := Gemeinschaft{
			PortalID: textFeld(e, "id"),
			RC:       strings.ToUpper(textFeld(e, "energy_community_id", "energyCommunityId", "name")),
			ECID:     strings.ToUpper(textFeld(e, "ecid")),
			Name:     gemeinschaftsName(e),
			Art:      artAusFeldern(e),
		}
		if g.PortalID != "" {
			out = append(out, g)
		}
	}
	return out, nil
}

// FindePortalID sucht die Gemeinschaft mit dieser RC-Nummer.
func (c *Client) FindePortalID(ctx context.Context, rc string) (Gemeinschaft, error) {
	rc = strings.ToUpper(strings.TrimSpace(rc))
	liste, err := c.Gemeinschaften(ctx)
	if err != nil {
		return Gemeinschaft{}, err
	}
	for _, g := range liste {
		if g.RC == rc || ECIDPasstZuRC(g.ECID, rc) {
			if !PortalIDGueltig(g.PortalID) {
				return Gemeinschaft{}, ErrPortalGeaendert
			}
			return g, nil
		}
	}
	return Gemeinschaft{}, fmt.Errorf("Im EDA-Portal-Konto gibt es keine Gemeinschaft %s (%d Gemeinschaften gefunden). Bitte die RC-Nummer in den EDA-Einstellungen prüfen oder die Portal-ID eintragen.", rc, len(liste))
}

// ECIDPasstZuRC: Die 33-stellige Gemeinschafts-ID trägt die Marktpartner-ID an fester
// Stelle (AT + 6 Stellen Netzbetreiber + 5 Nullen + RC-Nummer + 12 Stellen, z. B.
// AT00200000000RC105970000000001289). Verglichen wird genau diese Stelle, nicht ein
// beliebiger Teil der Zeichenkette; eine vollständig eingetragene ECID passt auch.
func ECIDPasstZuRC(ecid, rc string) bool {
	ecid, rc = strings.ToUpper(strings.TrimSpace(ecid)), strings.ToUpper(strings.TrimSpace(rc))
	if ecid == "" || rc == "" {
		return false
	}
	if ecid == rc {
		return true
	}
	return len(ecid) == 33 && len(rc) == 8 && ecid[13:21] == rc
}

// PortalZaehlpunkt ist ein Zählpunkt aus den Stammdaten des Portals.
type PortalZaehlpunkt struct {
	Zaehlpunkt string
	Erzeuger   *bool  // isGenerator; nil = unbekannt
	ECState    string // new, requested, accepted …
	// Teilnehmer-Name (personenbezogen: nur anzeigen, nie protokollieren).
	Teilnehmer string
	// Teilnehmer-Daten, soweit das Portal sie liefert (für die Übernahme einer Gemeinschaft).
	Person Teilnehmer
	// Teilnahmefaktor-Verlauf (Prozent).
	Faktoren []FaktorEintrag
	// Standort des Zählpunkts, falls das Portal ihn liefert.
	Strasse, Plz, Ort string
	// Vom Netzbetreiber (ECMPList im Prozessmonitor): ConsentId und Anlagenart.
	ConsentID string
	Anlage    string
}

// FaktorEintrag ist ein Abschnitt im Verlauf des Teilnahmefaktors.
type FaktorEintrag struct {
	Von    string  `json:"von"`
	Bis    string  `json:"bis"` // "" = offen (Portal: 9999-12-31)
	Faktor float64 `json:"faktor"`
}

// GemeinschaftStamm sind die Stammdaten einer Gemeinschaft laut Portal.
type GemeinschaftStamm struct {
	// Name der Gemeinschaft, falls das Portal einen liefert (sonst leer; das Feld „name“
	// ist die RC-Nummer).
	Name string
	// Art der EEG laut Portal: RC_L (lokal), RC_R (regional) oder "" (nicht geliefert).
	Art string
	// Verteilungsmodell laut ECMPList des Netzbetreibers: S, D oder "" (unbekannt).
	DisModel    string
	Zaehlpunkte []PortalZaehlpunkt
}

// Zaehlpunkte liest die Zählpunkte aus den Stammdaten der Gemeinschaft.
func (c *Client) Zaehlpunkte(ctx context.Context, portalID string) ([]PortalZaehlpunkt, error) {
	st, err := c.Stammdaten(ctx, portalID)
	if err != nil {
		return nil, err
	}
	return st.Zaehlpunkte, nil
}

// Stammdaten liest Name und Zählpunkte der Gemeinschaft.
func (c *Client) Stammdaten(ctx context.Context, portalID string) (*GemeinschaftStamm, error) {
	if !PortalIDGueltig(portalID) {
		return nil, ErrNichtGefunden
	}
	var antwort map[string]any
	if err := c.getJSON(ctx, c.APIBasis+fmt.Sprintf(pfadGemeinschaft, url.PathEscape(portalID)), &antwort); err != nil {
		return nil, err
	}
	kopf := antwort
	liste, ok := antwort["meterpoints"].([]any)
	if !ok {
		if d, ok2 := antwort["data"].(map[string]any); ok2 {
			kopf = d
			liste, ok = d["meterpoints"].([]any)
		}
	}
	if !ok {
		return nil, ErrPortalGeaendert
	}
	st := &GemeinschaftStamm{Name: gemeinschaftsName(kopf), Art: artAusFeldern(kopf)}
	out := make([]PortalZaehlpunkt, 0, len(liste))
	for _, roh := range liste {
		e, ok := roh.(map[string]any)
		if !ok {
			continue
		}
		zp := strings.ToUpper(strings.ReplaceAll(textFeld(e, "name", "meterPointNumber"), " ", ""))
		if !ZaehlpunktGueltig(zp) {
			continue
		}
		p := PortalZaehlpunkt{Zaehlpunkt: zp, ECState: textFeld(e, "ecState")}
		if b, ok := e["isGenerator"].(bool); ok {
			p.Erzeuger = &b
		}
		p.Teilnehmer = teilnehmerName(e["participant"])
		p.Person = teilnehmerDaten(e["participant"])
		p.Strasse, p.Plz, p.Ort = zaehlpunktAdresse(e)
		if h, ok := e["history"].([]any); ok {
			for _, x := range h {
				m, ok := x.(map[string]any)
				if !ok {
					continue
				}
				f, ok := zahl(m["participationFactor"])
				if !ok {
					continue
				}
				bis := tagTeil(textFeld(m, "dateTo"))
				if strings.HasPrefix(bis, "9999") {
					bis = ""
				}
				p.Faktoren = append(p.Faktoren, FaktorEintrag{Von: tagTeil(textFeld(m, "dateFrom")), Bis: bis, Faktor: f})
			}
		}
		out = append(out, p)
	}
	st.Zaehlpunkte = out
	return st, nil
}

// Nachricht ist ein Eintrag der Nachrichtenliste des Prozessmonitors.
type Nachricht struct {
	MessageID      string
	ConversationID string
	Zaehlpunkt     string
	Erstellt       *time.Time
}

// NachrichtenSeite ist eine Seite der Liste.
type NachrichtenSeite struct {
	Nachrichten []Nachricht
	Seite       int
	LetzteSeite int
	Gesamt      int
}

// Nachrichten holt eine Seite der DATEN_CRMSG-Liste (Eingang von..bis, je einschließlich).
func (c *Client) Nachrichten(ctx context.Context, portalID string, seite int, von, bis time.Time) (*NachrichtenSeite, error) {
	return c.NachrichtenMitCode(ctx, portalID, MessageCodeDaten, seite, von, bis)
}

// NachrichtenMitCode holt eine Seite der Eingangsliste für einen MessageCode.
func (c *Client) NachrichtenMitCode(ctx context.Context, portalID, code string, seite int, von, bis time.Time) (*NachrichtenSeite, error) {
	if !PortalIDGueltig(portalID) {
		return nil, ErrNichtGefunden
	}
	q := url.Values{}
	q.Set("page", fmt.Sprint(seite))
	q.Set("messageCode", code)
	q.Set("from", von.Format("2006-01-02"))
	q.Set("to", bis.Format("2006-01-02"))
	adresse := c.APIBasis + fmt.Sprintf(pfadNachrichten, url.PathEscape(portalID)) + "?" + q.Encode()
	var antwort struct {
		Data []map[string]any `json:"data"`
		Meta map[string]any   `json:"meta"`
	}
	if err := c.getJSON(ctx, adresse, &antwort); err != nil {
		return nil, err
	}
	if antwort.Data == nil || antwort.Meta == nil {
		return nil, ErrPortalGeaendert
	}
	out := &NachrichtenSeite{Seite: seite}
	gesamt, mitGesamt := zahl(antwort.Meta["total"])
	if mitGesamt {
		out.Gesamt = int(gesamt)
	}
	if v, ok := zahl(antwort.Meta["last_page"]); ok {
		out.LetzteSeite = int(v)
	} else if mitGesamt && seite == 1 && len(antwort.Data) >= out.Gesamt {
		// Ohne Seitenzahl, aber alles auf der ersten Seite: eindeutig vollständig.
		out.LetzteSeite = 1
	} else {
		// Ohne Seitenzahl ließe sich nicht erkennen, ob weitere Seiten fehlen; still nur
		// die erste Seite zu lesen hieße, Nachrichten zu übergehen.
		return nil, ErrPortalGeaendert
	}
	for _, e := range antwort.Data {
		if mc := textFeld(e, "messageCode"); mc != "" && mc != code {
			continue // das Portal hat den Filter übergangen
		}
		n := Nachricht{
			MessageID:      textFeld(e, "messageId"),
			ConversationID: textFeld(e, "conversationId"),
			Zaehlpunkt:     strings.ToUpper(strings.ReplaceAll(textFeld(e, "meterPoint"), " ", "")),
		}
		if t, ok := zeit(textFeld(e, "createdAt")); ok {
			n.Erstellt = &t
		}
		if !nachrichtGueltig(n.MessageID) {
			continue
		}
		out.Nachrichten = append(out.Nachrichten, n)
	}
	return out, nil
}

// Payload holt das XML einer Nachricht.
func (c *Client) Payload(ctx context.Context, portalID, messageID string) ([]byte, error) {
	if !PortalIDGueltig(portalID) || !nachrichtGueltig(messageID) {
		return nil, ErrPortalGeaendert
	}
	adresse := c.APIBasis + fmt.Sprintf(pfadPayload, url.PathEscape(portalID), url.PathEscape(messageID))
	status, antwort, err := c.mitToken(ctx, http.MethodGet, adresse)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, statusFehler(status)
	}
	// Manche Antworten kommen als JSON-String verpackt.
	if t := bytes.TrimSpace(antwort); len(t) > 0 && t[0] == '"' {
		var s string
		if json.Unmarshal(t, &s) == nil {
			antwort = []byte(s)
		}
	}
	return antwort, nil
}

// ── intern ────────────────────────────────────────────────────────────────

func (c *Client) getJSON(ctx context.Context, adresse string, ziel any) error {
	status, antwort, err := c.mitToken(ctx, http.MethodGet, adresse)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return statusFehler(status)
	}
	if json.Unmarshal(antwort, ziel) != nil {
		return ErrPortalGeaendert
	}
	return nil
}

// mitToken ruft mit Token auf; bei 401 einmal neu anmelden und wiederholen. Vorübergehende
// Störungen (Netz, Zeitlimit, 429, 5xx) werden nach den Wartezeiten erneut versucht, damit
// ein kurzer Aussetzer des Portals keinen langen Abruf beendet.
func (c *Client) mitToken(ctx context.Context, methode, adresse string) (int, []byte, error) {
	for versuch := 0; ; versuch++ {
		status, antwort, err := c.mitTokenEinmal(ctx, methode, adresse)
		stoerung := errors.Is(err, ErrStoerung) || (err == nil && (status == http.StatusTooManyRequests || status >= 500))
		if !stoerung || versuch >= len(c.Wartezeiten) {
			return status, antwort, err
		}
		select {
		case <-ctx.Done():
			return 0, nil, ctx.Err()
		case <-time.After(c.Wartezeiten[versuch]):
		}
	}
}

func (c *Client) mitTokenEinmal(ctx context.Context, methode, adresse string) (int, []byte, error) {
	if c.token == "" {
		if err := c.Anmelden(ctx); err != nil {
			return 0, nil, err
		}
	}
	status, antwort, err := c.roh(ctx, methode, adresse, nil, true)
	if err == nil && status == http.StatusUnauthorized {
		if err := c.Anmelden(ctx); err != nil {
			return 0, nil, err
		}
		status, antwort, err = c.roh(ctx, methode, adresse, nil, true)
	}
	return status, antwort, err
}

func (c *Client) roh(ctx context.Context, methode, adresse string, body []byte, mitToken bool) (int, []byte, error) {
	if c.Pause > 0 && !c.letzterAufruf.IsZero() {
		if warte := c.Pause - time.Since(c.letzterAufruf); warte > 0 {
			select {
			case <-ctx.Done():
				return 0, nil, ctx.Err()
			case <-time.After(warte):
			}
		}
	}
	defer func() { c.letzterAufruf = time.Now() }()

	var leser io.Reader
	if body != nil {
		leser = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, methode, adresse, leser)
	if err != nil {
		return 0, nil, ErrPortalGeaendert
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if mitToken {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, nil, ctx.Err()
		}
		return 0, nil, ErrStoerung
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return 0, nil, ErrPortalGeaendert
	}
	antwort, err := io.ReadAll(io.LimitReader(resp.Body, MaxAntwortBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return 0, nil, ctx.Err()
		}
		return 0, nil, ErrStoerung
	}
	if len(antwort) > MaxAntwortBytes {
		return 0, nil, ErrPortalGeaendert
	}
	return resp.StatusCode, antwort, nil
}

func statusFehler(status int) error {
	switch {
	case status == http.StatusUnauthorized:
		return ErrAnmeldung
	case status == http.StatusForbidden:
		return ErrKeinZugriff
	case status == http.StatusNotFound || status == http.StatusBadRequest:
		return ErrNichtGefunden
	case status == http.StatusTooManyRequests || status >= 500:
		return ErrStoerung
	default:
		return ErrPortalGeaendert
	}
}

// sucheText sucht ein Textfeld bis zwei Ebenen tief (ohne Groß-/Kleinschreibung).
func sucheText(m map[string]any, namen ...string) string {
	if v := textFeld(m, namen...); v != "" {
		return v
	}
	for _, x := range m {
		if inner, ok := x.(map[string]any); ok {
			if v := textFeld(inner, namen...); v != "" {
				return v
			}
		}
	}
	return ""
}

func textFeld(m map[string]any, namen ...string) string {
	for _, n := range namen {
		for k, v := range m {
			if !strings.EqualFold(k, n) {
				continue
			}
			switch t := v.(type) {
			case string:
				if s := strings.TrimSpace(t); s != "" {
					return s
				}
			case float64:
				return strings.TrimSuffix(fmt.Sprintf("%.0f", t), ".0")
			}
		}
	}
	return ""
}

func zahl(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case string:
		var f float64
		if _, err := fmt.Sscan(strings.ReplaceAll(strings.TrimSpace(t), ",", "."), &f); err == nil {
			return f, true
		}
	}
	return 0, false
}

func tagTeil(s string) string {
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}

func zeit(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, f := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.000000Z", "2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
		if t, err := time.Parse(f, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// teilnehmerName baut aus dem Teilnehmer-Objekt einen Anzeigenamen. Der Aufbau ist nicht
// belegt; gelesen werden übliche Felder, sonst bleibt der Name leer.
func teilnehmerName(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case map[string]any:
		if firma := textFeld(t, "companyName"); firma != "" {
			return firma
		}
		name := strings.TrimSpace(textFeld(t, "firstName") + " " + textFeld(t, "lastName"))
		if name != "" {
			return name
		}
		return textFeld(t, "name", "displayName", "fullName")
	}
	return ""
}

// Teilnehmer sind die Daten eines Teilnehmers laut Portal. Der Aufbau des Objekts
// „participant“ ist nicht belegt; gelesen werden übliche Feldnamen, auch in einem
// verschachtelten „address“. Personenbezogen: nie protokollieren.
type Teilnehmer struct {
	Kennung  string // Kennung des Teilnehmers im Portal, falls vorhanden
	Firma    string
	Titel    string
	Vorname  string
	Nachname string
	Email    string
	Telefon  string
	Strasse  string
	Plz      string
	Ort      string
}

// Leer meldet, ob gar nichts Brauchbares geliefert wurde.
func (t Teilnehmer) Leer() bool {
	return t.Firma == "" && t.Vorname == "" && t.Nachname == "" && t.Email == "" && t.Kennung == ""
}

func teilnehmerDaten(v any) Teilnehmer {
	switch t := v.(type) {
	case string:
		return Teilnehmer{Nachname: strings.TrimSpace(t)}
	case map[string]any:
		p := Teilnehmer{
			Kennung:  textFeld(t, "id", "participantId", "customerId", "customerNumber", "number"),
			Firma:    textFeld(t, "companyName", "company", "organisation", "organization", "firmenname"),
			Titel:    textFeld(t, "title", "academicTitle", "titel"),
			Vorname:  textFeld(t, "firstName", "firstname", "givenName", "vorname"),
			Nachname: textFeld(t, "lastName", "lastname", "familyName", "surname", "nachname"),
			Email:    textFeld(t, "email", "mail", "emailAddress"),
			Telefon:  textFeld(t, "phone", "phoneNumber", "telephone", "mobile", "telefon"),
		}
		if p.Firma == "" && p.Vorname == "" && p.Nachname == "" {
			p.Nachname = textFeld(t, "name", "displayName", "fullName")
		}
		adr := t
		for _, k := range []string{"address", "addressData", "adresse"} {
			if m, ok := t[k].(map[string]any); ok {
				adr = m
				break
			}
		}
		p.Strasse, p.Plz, p.Ort = adresseAus(adr)
		if !strings.Contains(p.Email, "@") {
			p.Email = ""
		}
		return p
	}
	return Teilnehmer{}
}

// adresseAus liest Straße (mit Hausnummer), PLZ und Ort aus einem Adress-Objekt.
func adresseAus(adr map[string]any) (strasse, plz, ort string) {
	strasse = textFeld(adr, "street", "streetName", "strasse", "addressLine1")
	if nr := textFeld(adr, "houseNumber", "streetNumber", "housenumber", "hausnummer"); nr != "" && strasse != "" {
		strasse += " " + nr
	}
	return strasse, textFeld(adr, "zip", "zipCode", "postalCode", "postcode", "plz"), textFeld(adr, "city", "town", "place", "ort")
}

// zaehlpunktAdresse liest den Standort eines Zählpunkts (nur aus einem eigenen
// Adress-Objekt des Zählpunkts, nie aus dem Teilnehmer).
func zaehlpunktAdresse(e map[string]any) (strasse, plz, ort string) {
	for _, k := range []string{"address", "meterPointAddress", "location", "installationAddress", "adresse", "standort"} {
		if m, ok := e[k].(map[string]any); ok {
			return adresseAus(m)
		}
	}
	return "", "", ""
}

// gemeinschaftsName sucht einen lesbaren Namen der Gemeinschaft (nicht die RC-Nummer).
// Die Feldnamen sind nicht belegt; gelesen werden übliche, auch in einem verschachtelten
// Objekt (z. B. "energyCommunity").
func gemeinschaftsName(m map[string]any) string {
	schluessel := []string{"title", "displayName", "display_name", "communityName", "community_name",
		"energyCommunityName", "energy_community_name", "ecName", "ec_name", "fullName", "full_name",
		"longName", "legalName", "companyName", "bezeichnung", "label", "description"}
	for _, obj := range objekteFlach(m) {
		for _, k := range schluessel {
			v := textFeld(obj, k)
			if v == "" || utf8.RuneCountInString(v) > 200 || keinName(v) {
				continue
			}
			return v
		}
	}
	return ""
}

// keinName: RC-Nummer, ECID oder Zählpunkt statt eines Namens.
func keinName(v string) bool {
	u := strings.ToUpper(strings.ReplaceAll(v, " ", ""))
	return marktpartnerMuster.MatchString(u) || (strings.HasPrefix(u, "AT") && len(u) == 33 && !strings.ContainsAny(u, "-_."))
}

var marktpartnerMuster = regexp.MustCompile(`^(RC|GC|CC|PP|SC)[0-9]{4,}$`)

// objekteFlach liefert das Objekt selbst und seine direkt verschachtelten Objekte
// (eine Ebene, ohne Listen wie meterpoints).
func objekteFlach(m map[string]any) []map[string]any {
	out := []map[string]any{m}
	for _, k := range []string{"energyCommunity", "energy_community", "community", "attributes", "details", "data"} {
		if o, ok := m[k].(map[string]any); ok {
			out = append(out, o)
		}
	}
	return out
}

// artAusFeldern sucht, ob die Gemeinschaft lokal (RC_L) oder regional (RC_R) ist. Die
// Feldnamen sind nicht belegt; erkannt werden Werte wie "RC_L"/"RC_R", "lokal"/"regional"
// in Feldern, deren Name nach Art/Typ klingt, sowie Wahrheitswerte wie "isLocal".
func artAusFeldern(m map[string]any) string {
	for _, obj := range objekteFlach(m) {
		for k, roh := range obj {
			kl := strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(k))
			switch v := roh.(type) {
			case bool:
				switch kl {
				case "islocal", "local", "lokal", "islokal":
					if v {
						return "RC_L"
					}
					return "RC_R"
				case "isregional", "regional":
					if v {
						return "RC_R"
					}
					return "RC_L"
				}
			case string:
				if a := artAusText(v); a != "" {
					if a == "RC_L" || a == "RC_R" {
						if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(v)), "RC_") || artSchluessel(kl) {
							return a
						}
					}
				}
			}
		}
	}
	return ""
}

func artSchluessel(kl string) bool {
	for _, t := range []string{"type", "typ", "share", "art", "scope", "area", "region", "kind", "level", "category", "kategorie", "variant"} {
		if strings.Contains(kl, t) {
			return true
		}
	}
	return false
}

// artAusText übersetzt einen Wert in RC_L/RC_R ("" = nicht erkannt).
func artAusText(v string) string {
	u := strings.ToUpper(strings.NewReplacer(" ", "", "-", "", "_", "").Replace(strings.TrimSpace(v)))
	switch u {
	case "RCL", "LOCAL", "LOKAL", "LOKALE", "LOKALEEEG", "LOCALEEG", "LOCALEC", "LOKALEEG":
		return "RC_L"
	case "RCR", "REGIONAL", "REGIONALE", "REGIONALEEEG", "REGIONALEEG", "REGIONALEC":
		return "RC_R"
	}
	return ""
}
