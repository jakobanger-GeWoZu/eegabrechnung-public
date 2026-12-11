package handler

// Neue Gemeinschaft aus dem EDA-Portal übernehmen: Stammdaten (Gemeinschaft, Mitglieder,
// Zählpunkte, Teilnahmefaktoren) aus dem Portal lesen, als Vorschau zeigen und auf
// Wunsch als neue EEG anlegen, samt Portal-Zugang und erstem Abruf aller Energiedaten.
// Nur mit EDA_PORTAL_ENABLED=true registriert, nur für Admins.

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lutzerb/eegabrechnung/internal/auth"
	"github.com/lutzerb/eegabrechnung/internal/domain"
	"github.com/lutzerb/eegabrechnung/internal/edaportal"
	"github.com/lutzerb/eegabrechnung/internal/repository"
)

type EDAPortalUebernahmeHandler struct {
	repo           *repository.EDAPortalRepository
	eegRepo        *repository.EEGRepository
	memberRepo     *repository.MemberRepository
	meterPointRepo *repository.MeterPointRepository
	participRepo   *repository.ParticipationRepository
	dienst         *edaportal.Dienst
	// heute liefert den Wiener Kalendertag (Tests setzen ihn fest).
	heute func() time.Time
}

func NewEDAPortalUebernahmeHandler(repo *repository.EDAPortalRepository, eegRepo *repository.EEGRepository, memberRepo *repository.MemberRepository, meterPointRepo *repository.MeterPointRepository, participRepo *repository.ParticipationRepository, dienst *edaportal.Dienst) *EDAPortalUebernahmeHandler {
	return &EDAPortalUebernahmeHandler{repo: repo, eegRepo: eegRepo, memberRepo: memberRepo, meterPointRepo: meterPointRepo, participRepo: participRepo, dienst: dienst, heute: heuteWienTag}
}

var wienZone = func() *time.Location {
	l, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		return time.UTC
	}
	return l
}()

func heuteWienTag() time.Time {
	j, m, t := time.Now().In(wienZone).Date()
	return time.Date(j, m, t, 0, 0, 0, 0, time.UTC)
}

// Status handles GET /eda-portal: nur vorhanden, wenn der Portal-Abruf eingeschaltet ist.
func (h *EDAPortalUebernahmeHandler) Status(w http.ResponseWriter, r *http.Request) {
	jsonOK(w, map[string]any{"enabled": true})
}

type uebernahmeZugang struct {
	Email    string `json:"email"`
	Passwort string `json:"passwort"`
	PortalID string `json:"portal_id"`
}

func (z *uebernahmeZugang) pruefen() string {
	z.Email = strings.ToLower(strings.TrimSpace(z.Email))
	z.PortalID = strings.TrimSpace(z.PortalID)
	if z.Email == "" || len(z.Email) > 254 || !strings.Contains(z.Email, "@") || strings.ContainsAny(z.Email, " \t\r\n") {
		return "Bitte die E-Mail-Adresse des EDA-Portal-Kontos eintragen."
	}
	if z.Passwort == "" || len(z.Passwort) > 200 {
		return "Bitte das Passwort des EDA-Portal-Kontos eintragen."
	}
	if z.PortalID != "" && !edaportal.PortalIDGueltig(z.PortalID) {
		return "Ungültige Portal-ID."
	}
	return ""
}

type uebernahmeGemeinschaft struct {
	PortalID     string `json:"portal_id"`
	RC           string `json:"rc"`
	ECID         string `json:"ecid"`
	Name         string `json:"name,omitempty"`
	Typ          string `json:"gemeinschaft_typ"`
	VorhandenID  string `json:"vorhanden_eeg_id,omitempty"`
	VorhandenNam string `json:"vorhanden_name,omitempty"`
}

// vorhandene sucht eine EEG der Organisation mit derselben RC-Nummer oder Gemeinschafts-ID.
func (h *EDAPortalUebernahmeHandler) vorhandene(ctx context.Context, orgID uuid.UUID, rc, ecid string) (*domain.EEG, error) {
	eegs, err := h.eegRepo.List(ctx, orgID)
	if err != nil {
		return nil, err
	}
	for i := range eegs {
		e := &eegs[i]
		if (rc != "" && strings.EqualFold(strings.TrimSpace(e.EdaMarktpartnerID), rc)) ||
			(ecid != "" && strings.EqualFold(strings.TrimSpace(e.GemeinschaftID), ecid)) {
			return e, nil
		}
	}
	return nil, nil
}

// lesen meldet sich an, wählt die Gemeinschaft und liest ihre Stammdaten. Ist keine
// Portal-ID angegeben und sieht das Konto mehrere Gemeinschaften, kommt die Liste zurück.
func (h *EDAPortalUebernahmeHandler) lesen(ctx context.Context, z uebernahmeZugang) (*edaportal.Vorschau, []edaportal.Gemeinschaft, error) {
	c := edaportal.NewClient(z.Email, z.Passwort)
	if h.dienst != nil && h.dienst.NeuerClient != nil {
		c = h.dienst.NeuerClient(z.Email, z.Passwort)
	}
	if err := c.Anmelden(ctx); err != nil {
		return nil, nil, err
	}
	liste, err := c.Gemeinschaften(ctx)
	if err != nil {
		return nil, nil, err
	}
	var g *edaportal.Gemeinschaft
	for i := range liste {
		if z.PortalID != "" && liste[i].PortalID == z.PortalID {
			g = &liste[i]
		}
	}
	if g == nil {
		switch {
		case z.PortalID != "":
			return nil, nil, edaportal.ErrNichtGefunden
		case len(liste) == 0:
			return nil, nil, errors.New("Das Portal-Konto sieht keine Gemeinschaft.")
		case len(liste) > 1:
			return nil, liste, nil
		}
		g = &liste[0]
	}
	if !edaportal.PortalIDGueltig(g.PortalID) {
		return nil, nil, edaportal.ErrPortalGeaendert
	}
	st, err := c.Stammdaten(ctx, g.PortalID)
	if err != nil {
		return nil, nil, err
	}
	// Ergänzend aus der ECMPList des Netzbetreibers im Prozessmonitor: lokal/regional,
	// Verteilungsmodell und je Zählpunkt ConsentId und Anlagenart.
	nb := c.ListeAusNachrichten(ctx, g.PortalID, g.ECID, h.heute())
	if st.Art == "" && g.Art == "" && (nb.ECType == "RC_L" || nb.ECType == "RC_R") {
		st.Art = nb.ECType
	}
	if st.DisModel == "" {
		st.DisModel = nb.DisModel
	}
	for i := range st.Zaehlpunkte {
		if z, ok := nb.Zaehlpunkte[st.Zaehlpunkte[i].Zaehlpunkt]; ok {
			st.Zaehlpunkte[i].ConsentID = z.ConsentID
			st.Zaehlpunkte[i].Anlage = z.Anlage
		}
	}
	v := edaportal.BaueVorschau(*g, st, h.heute())
	return &v, nil, nil
}

func uebernahmeFehler(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, edaportal.ErrAnmeldung), errors.Is(err, edaportal.ErrKeinZugriff),
		errors.Is(err, edaportal.ErrNichtGefunden), errors.Is(err, edaportal.ErrPortalGeaendert),
		errors.Is(err, edaportal.ErrStoerung):
		jsonError(w, err.Error(), http.StatusBadGateway)
	default:
		msg := err.Error()
		if msg == "" || strings.Contains(msg, "://") {
			msg = "Das EDA-Portal konnte nicht gelesen werden."
		}
		jsonError(w, msg, http.StatusBadGateway)
	}
}

func adminClaims(w http.ResponseWriter, r *http.Request) (*auth.Claims, bool) {
	claims := auth.ClaimsFromContext(r.Context())
	if claims == nil {
		jsonError(w, "unauthorized", http.StatusUnauthorized)
		return nil, false
	}
	if claims.Role != "admin" {
		jsonError(w, "Nur Administratoren können eine Gemeinschaft aus dem EDA-Portal übernehmen.", http.StatusForbidden)
		return nil, false
	}
	return claims, true
}

// Vorschau handles POST /eda-portal/uebernahme/vorschau {email, passwort, portal_id?}.
// Antwort: {gemeinschaften: [...]} zur Auswahl oder {vorschau: {...}, vorhanden_eeg_id?}.
func (h *EDAPortalUebernahmeHandler) Vorschau(w http.ResponseWriter, r *http.Request) {
	claims, ok := adminClaims(w, r)
	if !ok {
		return
	}
	var z uebernahmeZugang
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&z); err != nil {
		jsonError(w, "Ungültige Anfrage.", http.StatusBadRequest)
		return
	}
	if msg := z.pruefen(); msg != "" {
		jsonError(w, msg, http.StatusBadRequest)
		return
	}
	v, liste, err := h.lesen(r.Context(), z)
	if err != nil {
		uebernahmeFehler(w, err)
		return
	}
	if v == nil {
		out := make([]uebernahmeGemeinschaft, 0, len(liste))
		for _, g := range liste {
			e := uebernahmeGemeinschaft{PortalID: g.PortalID, RC: g.RC, ECID: g.ECID, Name: g.Name, Typ: edaportal.TypAusRC(g.RC)}
			if vh, _ := h.vorhandene(r.Context(), claims.OrganizationID, g.RC, g.ECID); vh != nil {
				e.VorhandenID, e.VorhandenNam = vh.ID.String(), vh.DisplayNameOrName()
			}
			out = append(out, e)
		}
		jsonOK(w, map[string]any{"gemeinschaften": out})
		return
	}
	antwort := map[string]any{"vorschau": v}
	if vh, err := h.vorhandene(r.Context(), claims.OrganizationID, v.RC, v.ECID); err == nil && vh != nil {
		antwort["vorhanden_eeg_id"] = vh.ID.String()
		antwort["vorhanden_name"] = vh.DisplayNameOrName()
	}
	w.Header().Set("Cache-Control", "no-store")
	jsonOK(w, antwort)
}

type uebernahmeMitgliedEingabe struct {
	Schluessel  string `json:"schluessel"`
	Uebernehmen bool   `json:"uebernehmen"`
	Name1       string `json:"name1"`
	Name2       string `json:"name2"`
	Email       string `json:"email"`
	Strasse     string `json:"strasse"`
	Plz         string `json:"plz"`
	Ort         string `json:"ort"`
}

type uebernahmeAnlegenRequest struct {
	uebernahmeZugang
	Name          string                      `json:"name"`
	Netzbetreiber string                      `json:"netzbetreiber"`
	EdaShareType  string                      `json:"eda_share_type"`
	Mitglieder    []uebernahmeMitgliedEingabe `json:"mitglieder"`
	Energiedaten  bool                        `json:"energiedaten"`
	AutoAbruf     bool                        `json:"auto_abruf"`
}

func kurz(s string, n int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// Anlegen handles POST /eda-portal/uebernahme. Liest die Stammdaten erneut aus dem
// Portal (Richtung, Faktor und Daten kommen nur von dort), legt EEG, Mitglieder und
// Zählpunkte an, speichert den Portal-Zugang und startet auf Wunsch den ersten Abruf.
// Schlägt ein Schritt fehl, wird die neue EEG wieder gelöscht.
func (h *EDAPortalUebernahmeHandler) Anlegen(w http.ResponseWriter, r *http.Request) {
	claims, ok := adminClaims(w, r)
	if !ok {
		return
	}
	var req uebernahmeAnlegenRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&req); err != nil {
		jsonError(w, "Ungültige Anfrage.", http.StatusBadRequest)
		return
	}
	if msg := req.pruefen(); msg != "" {
		jsonError(w, msg, http.StatusBadRequest)
		return
	}
	if req.PortalID == "" {
		jsonError(w, "Bitte die Gemeinschaft auswählen.", http.StatusBadRequest)
		return
	}
	req.Name = kurz(req.Name, 200)
	if req.Name == "" {
		jsonError(w, "Bitte einen Namen für die Gemeinschaft eintragen.", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	v, _, err := h.lesen(ctx, req.uebernahmeZugang)
	if err != nil {
		uebernahmeFehler(w, err)
		return
	}
	if v.Typ == "" || !domain.ValidGemeinschaftTyp(v.Typ) {
		jsonError(w, "Die Art der Gemeinschaft lässt sich aus der Marktpartner-ID nicht ableiten.", http.StatusConflict)
		return
	}
	shareType := strings.TrimSpace(req.EdaShareType)
	if v.Typ == "EEG" {
		if shareType != "RC_L" && shareType != "RC_R" {
			jsonError(w, "Bitte angeben, ob die EEG lokal oder regional ist.", http.StatusBadRequest)
			return
		}
	} else {
		shareType = ""
	}
	nbID := ""
	if len(v.NetzbetreiberIDs) > 0 {
		nbID = v.NetzbetreiberIDs[0]
	}
	req.Netzbetreiber = kurz(req.Netzbetreiber, 200)
	if !domain.AllowsMultiNetzbetreiber(v.Typ) && req.Netzbetreiber == "" {
		jsonError(w, "Bitte den Netzbetreiber eintragen.", http.StatusBadRequest)
		return
	}
	if vh, err := h.vorhandene(ctx, claims.OrganizationID, v.RC, v.ECID); err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	} else if vh != nil {
		jsonError(w, "Diese Gemeinschaft gibt es in der Plattform schon („"+vh.DisplayNameOrName()+"“). Für sie den Abruf unter Einstellungen › EDA-Portal einrichten.", http.StatusConflict)
		return
	}

	eingaben := map[string]uebernahmeMitgliedEingabe{}
	for _, m := range req.Mitglieder {
		eingaben[m.Schluessel] = m
	}
	// Gewählte Mitglieder vorab bestimmen: Ein Zählpunkt darf in der EEG nur einmal aktiv
	// sein. Liefert das Portal ihn bei zwei Teilnehmern, muss einer abgewählt werden;
	// sonst würde das Anlegen erst mittendrin am eindeutigen Index scheitern.
	var auswahl []edaportal.UebernahmeMitglied
	for _, m := range v.Mitglieder {
		if e, gewaehlt := eingaben[m.Schluessel]; gewaehlt && !e.Uebernehmen {
			continue
		}
		auswahl = append(auswahl, m)
	}
	if doppelt := edaportal.DoppeltAktiv(auswahl); len(doppelt) > 0 {
		zps := make([]string, 0, len(doppelt))
		for zp := range doppelt {
			zps = append(zps, zp)
		}
		sort.Strings(zps)
		jsonError(w, "Der Zählpunkt "+zps[0]+" ist bei mehreren ausgewählten Mitgliedern aktiv ("+strings.Join(doppelt[zps[0]], ", ")+
			"). Ein Zählpunkt darf nur einmal aktiv sein: bitte eines dieser Mitglieder abwählen.", http.StatusConflict)
		return
	}

	eeg := &domain.EEG{
		OrganizationID:    claims.OrganizationID,
		GemeinschaftID:    v.ECID,
		GemeinschaftTyp:   v.Typ,
		Netzbetreiber:     req.Netzbetreiber,
		Name:              req.Name,
		EdaMarktpartnerID: v.RC,
		EdaDisModel:       v.DisModel, // "" = Standard (dynamisch)
	}
	if !domain.AllowsMultiNetzbetreiber(v.Typ) {
		eeg.EdaNetzbetreiberID = nbID
	}
	if err := h.eegRepo.Create(ctx, eeg, shareType); err != nil {
		if msg, ok := eegUniqueViolationMessage(err); ok {
			jsonError(w, msg, http.StatusConflict)
			return
		}
		slog.Error("eda portal takeover: create EEG failed", "error", err)
		jsonError(w, "Die Gemeinschaft konnte nicht angelegt werden.", http.StatusInternalServerError)
		return
	}
	// Ab hier: bei jedem Fehler die halb angelegte EEG wieder entfernen.
	entfernen := func(grund string, err error) {
		slog.Error("eda portal takeover failed, removing EEG", "step", grund, "eeg_id", eeg.ID, "error", err)
		if derr := h.eegRepo.Delete(context.WithoutCancel(ctx), eeg.ID, claims.OrganizationID); derr != nil {
			slog.Error("eda portal takeover: cleanup failed", "eeg_id", eeg.ID, "error", derr)
		}
	}
	aufraeumen := func(grund string, err error) {
		entfernen(grund, err)
		jsonError(w, "Die Übernahme ist fehlgeschlagen ("+grund+"). Es wurde nichts angelegt.", http.StatusInternalServerError)
	}
	shareTypeTeilnahme := h.eegRepo.ResolveShareType(ctx, eeg)

	type offen struct {
		memberID uuid.UUID
		z        edaportal.UebernahmeZaehlpunkt
	}
	var zps []offen
	mitglieder := 0
	for _, m := range auswahl {
		e, gewaehlt := eingaben[m.Schluessel]
		name1, name2, email, strasse, plz, ort := m.Name1, m.Name2, m.Email, m.Strasse, m.Plz, m.Ort
		if gewaehlt {
			name1, name2 = kurz(e.Name1, 200), kurz(e.Name2, 200)
			email, strasse, plz, ort = kurz(e.Email, 254), kurz(e.Strasse, 200), kurz(e.Plz, 20), kurz(e.Ort, 200)
		}
		if name1 == "" {
			name1, name2 = m.Name1, m.Name2
		}
		nr, err := h.memberRepo.NextMemberNumber(ctx, eeg.ID)
		if err != nil {
			aufraeumen("Mitgliedsnummer", err)
			return
		}
		mem := &domain.Member{
			EegID:        eeg.ID,
			MitgliedsNr:  nr,
			Name1:        name1,
			Name2:        name2,
			Email:        email,
			Strasse:      strasse,
			Plz:          plz,
			Ort:          ort,
			Titel:        kurz(m.Titel, 100),
			Telefon:      kurz(m.Telefon, 100),
			BusinessRole: "privat",
			Status:       "ACTIVE",
		}
		if d, ok := datum(m.BeitrittsDatum); ok {
			mem.BeitrittsDatum = &d
		}
		if !m.Aktiv {
			mem.Status = "INACTIVE"
			if d, ok := datum(m.AustrittsDatum); ok {
				mem.AustrittsDatum = &d
			}
		}
		if err := h.memberRepo.Create(ctx, mem); err != nil {
			aufraeumen("Mitglied", err)
			return
		}
		mitglieder++
		for _, z := range m.Zaehlpunkte {
			zps = append(zps, offen{mem.ID, z})
		}
	}
	// Abgemeldete Zählpunkte zuerst, damit ein wiederverwendeter Zählpunkt (Mieterwechsel)
	// danach aktiv angelegt werden kann.
	angelegt := 0
	for _, runde := range []bool{true, false} {
		for _, o := range zps {
			if (o.z.AbgemeldetAm != "") != runde {
				continue
			}
			mp := &domain.MeterPoint{
				MemberID:            o.memberID,
				EegID:               eeg.ID,
				Zaehlpunkt:          o.z.Zaehlpunkt,
				Energierichtung:     o.z.Richtung,
				Verteilungsmodell:   "DYNAMIC",
				ZugeteilteMenugePct: o.z.Faktor,
				// Noch nicht angemeldet (ohne „Registriert seit“): „Neu“ wie beim manuellen
				// Anlegen, erst mit Anmeldedatum „Aktiviert“.
				Status:    "NEW",
				Strasse:   o.z.Strasse,
				Plz:       o.z.Plz,
				Ort:       o.z.Ort,
				ConsentID: o.z.ConsentID,
			}
			if o.z.Anlage != "" && o.z.Richtung == "GENERATION" {
				anlage := o.z.Anlage
				mp.GenerationType = &anlage
			}
			if d, ok := datum(o.z.RegistriertSeit); ok {
				mp.RegistriertSeit = &d
				mp.Status = "ACTIVATED"
			}
			if err := h.meterPointRepo.Create(ctx, mp); err != nil {
				var pgErr *pgconn.PgError
				if errors.As(err, &pgErr) && pgErr.Code == "23505" {
					entfernen("Zählpunkt doppelt", err)
					jsonError(w, "Der Zählpunkt "+mp.Zaehlpunkt+" wäre doppelt aktiv. Bitte eines der Mitglieder mit diesem Zählpunkt abwählen. Es wurde nichts angelegt.", http.StatusConflict)
					return
				}
				aufraeumen("Zählpunkt", err)
				return
			}
			if verlauf := edaportal.MehrfachteilnahmeVerlauf(o.z); len(verlauf) > 0 && h.participRepo != nil {
				abschnitte := make([]repository.FaktorAbschnitt, 0, len(verlauf))
				for _, f := range verlauf {
					von, ok := datum(f.Von)
					if !ok {
						continue
					}
					a := repository.FaktorAbschnitt{Von: von, Faktor: f.Faktor}
					if b, ok := datum(f.Bis); ok {
						a.Bis = &b
					}
					abschnitte = append(abschnitte, a)
				}
				if err := h.participRepo.InsertImportedHistory(ctx, eeg.ID, mp.ID, shareTypeTeilnahme, abschnitte, "Übernahme aus dem EDA-Portal"); err != nil {
					aufraeumen("Teilnahmefaktor", err)
					return
				}
			}
			if mp.ConsentID != "" {
				if err := h.meterPointRepo.UpdateConsentID(ctx, mp.ID, mp.ConsentID); err != nil {
					aufraeumen("Zustimmung", err)
					return
				}
			}
			if d, ok := datum(o.z.AbgemeldetAm); ok {
				if err := h.meterPointRepo.UpdateAbgemeldetAm(ctx, mp.ID, eeg.ID, mp.Zaehlpunkt, d, "Übernahme aus dem EDA-Portal", "eda"); err != nil {
					aufraeumen("Zählpunkt abmelden", err)
					return
				}
			}
			angelegt++
		}
	}

	userID, _ := uuid.Parse(claims.Subject)
	aktiv := true
	portalID := v.PortalID
	if err := h.repo.SpeichereZugang(ctx, eeg.ID, userID, repository.EDAPortalZugangAenderung{
		Aktiv: &aktiv, Email: &req.Email, Passwort: &req.Passwort, AutoAbruf: &req.AutoAbruf,
	}); err != nil {
		aufraeumen("Portal-Zugang", err)
		return
	}
	if err := h.repo.MerkePortalID(ctx, eeg.ID, portalID); err != nil {
		aufraeumen("Portal-ID", err)
		return
	}

	antwort := map[string]any{"eeg_id": eeg.ID.String(), "mitglieder": mitglieder, "zaehlpunkte": angelegt}
	if req.Energiedaten && h.dienst != nil {
		von := edaportal.FruehesterTag
		a, err := h.dienst.Starte(context.WithoutCancel(ctx), eeg.ID, "manuell", &userID, &von)
		if err != nil {
			// Die Gemeinschaft steht; den Abruf kann man auf der Import-Seite neu starten.
			slog.Warn("eda portal takeover: first fetch not started", "eeg_id", eeg.ID, "error", err)
			antwort["abruf_fehler"] = "Der erste Abruf der Energiedaten konnte nicht gestartet werden. Bitte auf der Seite Datenimport erneut starten."
		} else {
			antwort["abruf_id"] = a.ID.String()
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(antwort)
}

func datum(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse("2006-01-02", s)
	return t, err == nil
}
