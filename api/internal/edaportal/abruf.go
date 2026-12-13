package edaportal

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/lutzerb/eegabrechnung/internal/domain"
	"github.com/lutzerb/eegabrechnung/internal/eda"
	edaxml "github.com/lutzerb/eegabrechnung/internal/eda/xml"
	"github.com/lutzerb/eegabrechnung/internal/repository"
)

var wien = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		return time.FixedZone("CET", 3600)
	}
	return loc
}()

// Speicher sind die Datenbankzugriffe des Abrufs (repository.EDAPortalRepository).
type Speicher interface {
	Zugang(ctx context.Context, eegID uuid.UUID) (*repository.EDAPortalZugang, error)
	MerkePortalID(ctx context.Context, eegID uuid.UUID, portalID string) error
	StarteAbruf(ctx context.Context, eegID uuid.UUID, ausloeser string, userID *uuid.UUID, von, bis time.Time) (*repository.EDAPortalAbruf, error)
	AktualisiereAbruf(ctx context.Context, a *repository.EDAPortalAbruf) error
	LetzterErfolg(ctx context.Context, eegID uuid.UUID) (*time.Time, error)
	// Fortsetzung: spätester fertig_bis eines nach `nach` gestarteten Abrufs, der bei oder vor
	// `ab` begann (nil = keiner).
	Fortsetzung(ctx context.Context, eegID uuid.UUID, ab time.Time, nach *time.Time) (*time.Time, error)
	BekannteNachrichten(ctx context.Context, eegID uuid.UUID, ids []string) (map[string]repository.EDAPortalNachrichtStand, error)
	// OffeneNachrichten: Nachrichten, die einen neuen Versuch brauchen, aber in diesem
	// Abruf (seit vor) noch nicht bearbeitet wurden, älteste zuerst.
	OffeneNachrichten(ctx context.Context, eegID uuid.UUID, vor time.Time, maxVersuche, limit int) ([]repository.EDAPortalNachricht, error)
	// NeuereNachricht: schon eine später erstellte Nachricht desselben Zählpunkts eingelesen,
	// deren Werte erster..letzter berühren?
	NeuereNachricht(ctx context.Context, eegID uuid.UUID, zaehlpunkt, messageID string, erstellt, erster, letzter time.Time) (bool, error)
	MerkeNachricht(ctx context.Context, eegID, abrufID uuid.UUID, n repository.EDAPortalNachricht) error
	ZaehlpunktBekannt(ctx context.Context, eegID uuid.UUID, zaehlpunkt string) (bool, error)
	FaelligeAutoAbrufe(ctx context.Context, abstand, wiederholung time.Duration) ([]uuid.UUID, error)
}

// Dienst führt Abrufe aus: je EEG höchstens einer gleichzeitig, im Hintergrund.
type Dienst struct {
	Speicher Speicher
	// EEG lädt eine EEG ohne Benutzerprüfung (eegRepo.GetByIDInternal).
	EEG func(ctx context.Context, eegID uuid.UUID) (*domain.EEG, error)
	// ZaehlpunktZurZeit: Zählpunkt-Zeile, die zu diesem Zeitpunkt angemeldet war
	// (meterPointRepo.GetByZaehlpunktAtTime) — wie beim Excel- und EDA-Mail-Import.
	ZaehlpunktZurZeit func(ctx context.Context, eegID uuid.UUID, zaehlpunkt string, ts time.Time) (*domain.MeterPoint, error)
	// Schreibe speichert Messwerte (readingRepo.UpsertBessereQualitaet); nurEchtBesser:
	// vorhandene Werte nur bei strikt besserer Qualität ersetzen.
	Schreibe func(ctx context.Context, readings []domain.EnergyReading, nurEchtBesser bool) (int, error)
	// NeuerClient: nur für Tests ersetzen.
	NeuerClient func(email, passwort string) *Client
	Log         *slog.Logger

	mu     sync.Mutex
	laeuft map[uuid.UUID]context.CancelFunc
	wg     sync.WaitGroup
}

// Fehler beim Start eines Abrufs.
var (
	ErrNichtEingerichtet = errors.New("Der Zugang zum EDA-Portal ist für diese Gemeinschaft nicht eingerichtet oder ausgeschaltet.")
	ErrLaeuftSchon       = errors.New("Für diese Gemeinschaft läuft bereits ein Abruf.")
	ErrZeitraum          = errors.New("Ungültiger Zeitraum.")
	ErrPasswortUnlesbar  = errors.New("Das gespeicherte Passwort des EDA-Portals lässt sich nicht mehr lesen. Bitte unter Einstellungen › EDA-Portal das Passwort neu eingeben.")
)

func (d *Dienst) log() *slog.Logger {
	if d.Log != nil {
		return d.Log
	}
	return slog.Default()
}

func (d *Dienst) client(email, passwort string) *Client {
	if d.NeuerClient != nil {
		return d.NeuerClient(email, passwort)
	}
	return NewClient(email, passwort)
}

func heuteWien() time.Time {
	j, m, t := time.Now().In(wien).Date()
	return time.Date(j, m, t, 0, 0, 0, 0, time.UTC)
}

// Zeitraum bestimmt von/bis (Eingangsdatum der Nachrichten). Ohne Angabe: ab einer Woche
// vor dem letzten erfolgreichen Abruf, beim ersten Abruf alles, was das Portal hält.
func (d *Dienst) Zeitraum(ctx context.Context, eegID uuid.UUID, von *time.Time) (time.Time, time.Time, error) {
	bis := heuteWien()
	if von != nil {
		v := time.Date(von.Year(), von.Month(), von.Day(), 0, 0, 0, 0, time.UTC)
		if v.After(bis) {
			return time.Time{}, time.Time{}, ErrZeitraum
		}
		if v.Before(FruehesterTag) {
			v = FruehesterTag
		}
		return v, bis, nil
	}
	letzter, err := d.Speicher.LetzterErfolg(ctx, eegID)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	v := FruehesterTag
	if letzter != nil {
		l := letzter.In(wien)
		v = time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -7)
		if v.Before(FruehesterTag) {
			v = FruehesterTag
		}
	}
	// Ist ein späterer Abruf mittendrin abgebrochen, ab seinem letzten fertigen Abschnitt
	// weitermachen (den Tag selbst noch einmal, bekannte Nachrichten kosten fast nichts).
	f, err := d.Speicher.Fortsetzung(ctx, eegID, v, letzter)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	if f != nil && f.After(v) && !f.After(bis) {
		v = *f
	}
	return v, bis, nil
}

// Starte legt einen Abruf an und führt ihn im Hintergrund aus.
func (d *Dienst) Starte(ctx context.Context, eegID uuid.UUID, ausloeser string, userID *uuid.UUID, von *time.Time) (*repository.EDAPortalAbruf, error) {
	a, z, err := d.anlegen(ctx, eegID, ausloeser, userID, von)
	if err != nil {
		return nil, err
	}
	kopie := *a // Antwort für den Aufrufer, bevor der Lauf `a` verändert
	laufCtx, cancel := context.WithCancel(context.Background())
	d.merke(eegID, cancel)
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		defer d.vergiss(eegID)
		defer cancel()
		d.fuehreAus(laufCtx, z, a)
	}()
	return &kopie, nil
}

// Abbrechen bricht den laufenden Abruf der EEG ab (false = keiner läuft hier).
func (d *Dienst) Abbrechen(eegID uuid.UUID) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if c, ok := d.laeuft[eegID]; ok {
		c()
		return true
	}
	return false
}

// Warte wartet auf alle laufenden Abrufe (Tests, Herunterfahren).
func (d *Dienst) Warte() { d.wg.Wait() }

func (d *Dienst) merke(eegID uuid.UUID, c context.CancelFunc) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.laeuft == nil {
		d.laeuft = map[uuid.UUID]context.CancelFunc{}
	}
	d.laeuft[eegID] = c
}

func (d *Dienst) vergiss(eegID uuid.UUID) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.laeuft, eegID)
}

func (d *Dienst) anlegen(ctx context.Context, eegID uuid.UUID, ausloeser string, userID *uuid.UUID, von *time.Time) (*repository.EDAPortalAbruf, *repository.EDAPortalZugang, error) {
	z, err := d.Speicher.Zugang(ctx, eegID)
	if err != nil {
		return nil, nil, err
	}
	if z != nil && z.Aktiv && z.PasswortUnlesbar {
		return nil, nil, ErrPasswortUnlesbar
	}
	if z == nil || !z.Aktiv || z.Email == "" || z.Passwort == "" {
		return nil, nil, ErrNichtEingerichtet
	}
	v, b, err := d.Zeitraum(ctx, eegID, von)
	if err != nil {
		return nil, nil, err
	}
	a, err := d.Speicher.StarteAbruf(ctx, eegID, ausloeser, userID, v, b)
	if errors.Is(err, repository.ErrEDAPortalAbrufLaeuft) {
		return nil, nil, ErrLaeuftSchon
	}
	if err != nil {
		return nil, nil, err
	}
	return a, z, nil
}

// LaufeAutomatisch prüft stündlich, ob ein täglicher Abruf fällig ist (zwischen 6 und 21
// Uhr Wiener Zeit), und führt fällige Abrufe nacheinander aus.
func (d *Dienst) LaufeAutomatisch(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		if h := time.Now().In(wien).Hour(); h >= 6 && h < 22 {
			d.automatischeRunde(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (d *Dienst) automatischeRunde(ctx context.Context) {
	ids, err := d.Speicher.FaelligeAutoAbrufe(ctx, 20*time.Hour, 3*time.Hour)
	if err != nil {
		d.log().Warn("eda portal: fällige Abrufe nicht lesbar", "error", err)
		return
	}
	for _, id := range ids {
		a, z, err := d.anlegen(ctx, id, "automatisch", nil, nil)
		if err != nil {
			if !errors.Is(err, ErrLaeuftSchon) && !errors.Is(err, ErrNichtEingerichtet) && !errors.Is(err, ErrPasswortUnlesbar) {
				d.log().Warn("eda portal: automatischer Abruf nicht gestartet", "eeg_id", id, "error", err)
			}
			continue
		}
		laufCtx, cancel := context.WithCancel(ctx)
		d.merke(id, cancel)
		d.fuehreAus(laufCtx, z, a)
		d.vergiss(id)
		cancel()
	}
}

// ── Ablauf eines Abrufs ───────────────────────────────────────────────────

type lauf struct {
	d          *Dienst
	ctx        context.Context
	eeg        *domain.EEG
	a          *repository.EDAPortalAbruf
	fehlen     map[string]bool
	erster     time.Time
	letzter    time.Time
	transition time.Time
}

func (d *Dienst) fuehreAus(ctx context.Context, z *repository.EDAPortalZugang, a *repository.EDAPortalAbruf) {
	l := &lauf{d: d, ctx: ctx, a: a, fehlen: map[string]bool{}}
	err := l.ausfuehren(z)
	jetzt := time.Now()
	a.BeendetAm = &jetzt
	l.abschluss()
	switch {
	case err == nil:
		a.Status = "fertig"
		a.Meldung = l.zusammenfassung()
	case errors.Is(err, context.Canceled):
		a.Status = "abgebrochen"
		a.Meldung = "Abgebrochen. Was bis dahin eingelesen wurde, bleibt gespeichert; ein neuer Abruf setzt fort."
	default:
		a.Status = "fehler"
		a.Meldung = nutzerMeldung(err)
		d.log().Warn("eda portal: Abruf fehlgeschlagen", "eeg_id", a.EegID, "abruf_id", a.ID, "error", err)
	}
	// Mit eigenem Kontext speichern: Bei Abbruch ist ctx schon beendet.
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := d.Speicher.AktualisiereAbruf(sctx, a); err != nil {
		d.log().Error("eda portal: Ergebnis nicht gespeichert", "abruf_id", a.ID, "error", err)
	}
	d.log().Info("eda portal: Abruf beendet", "eeg_id", a.EegID, "abruf_id", a.ID, "status", a.Status,
		"nachrichten", a.Nachrichten, "eingelesen", a.Eingelesen, "werte", a.Werte)
}

// nutzerMeldung: bekannte Fehler im Wortlaut, alles andere allgemein (Details im Log).
func nutzerMeldung(err error) string {
	for _, bekannt := range []error{ErrAnmeldung, ErrKeinZugriff, ErrNichtGefunden, ErrPortalGeaendert, ErrStoerung} {
		if errors.Is(err, bekannt) {
			return bekannt.Error()
		}
	}
	var hinweis *hinweisFehler
	if errors.As(err, &hinweis) {
		return hinweis.text
	}
	return "Der Abruf ist mit einem internen Fehler abgebrochen. Bitte später erneut versuchen oder die Energiedaten als Excel-Datei importieren."
}

type hinweisFehler struct{ text string }

func (h *hinweisFehler) Error() string { return h.text }

func (l *lauf) ausfuehren(z *repository.EDAPortalZugang) error {
	d := l.d
	eeg, err := d.EEG(l.ctx, l.a.EegID)
	if err != nil {
		return fmt.Errorf("eeg laden: %w", err)
	}
	l.eeg = eeg
	if eeg.EdaTransitionDate != nil {
		td := *eeg.EdaTransitionDate
		l.transition = time.Date(td.Year(), td.Month(), td.Day(), 0, 0, 0, 0, wien)
	}

	c := d.client(z.Email, z.Passwort)
	if err := c.Anmelden(l.ctx); err != nil {
		return err
	}
	portalID := z.PortalID
	if portalID == "" {
		if strings.TrimSpace(eeg.EdaMarktpartnerID) == "" {
			return &hinweisFehler{"Für die Suche im EDA-Portal fehlt die RC-Nummer (Marktpartner-ID) in den EDA-Einstellungen. Alternativ die Portal-ID eintragen."}
		}
		g, err := c.FindePortalID(l.ctx, eeg.EdaMarktpartnerID)
		if err != nil {
			if errors.Is(err, ErrStoerung) || errors.Is(err, ErrPortalGeaendert) || errors.Is(err, ErrAnmeldung) {
				return err
			}
			return &hinweisFehler{err.Error()}
		}
		portalID = g.PortalID
		if err := d.Speicher.MerkePortalID(l.ctx, eeg.ID, portalID); err != nil {
			d.log().Warn("eda portal: Portal-ID nicht gespeichert", "eeg_id", eeg.ID, "error", err)
		}
	}

	// In Abschnitten zu je einem Kalendermonat (nach Eingang der Nachricht): Liste des
	// Abschnitts lesen, dann seine Nachrichten in der Reihenfolge des Eingangs einlesen. Bei
	// gleicher Qualität gewinnt die neuere Nachricht, so kommen spätere Korrekturen des
	// Netzbetreibers richtig an. Nach jedem fertigen Abschnitt steht der Stand fest
	// (fertig_bis); bricht ein langer Abruf ab, setzt der nächste dort fort.
	von, _ := time.Parse("2006-01-02", l.a.Von)
	bis, _ := time.Parse("2006-01-02", l.a.Bis)
	abschnitte := Abschnitte(von, bis)
	l.a.Abschnitte = len(abschnitte)
	gesehen := map[string]bool{}
	for i, ab := range abschnitte {
		if err := l.ctx.Err(); err != nil {
			return err
		}
		l.a.Abschnitt = i + 1
		l.a.AbschnittNachrichten = 0
		if err := l.abschnitt(c, portalID, ab[0], ab[1], gesehen); err != nil {
			return err
		}
		ende := ab[1].Format("2006-01-02")
		l.a.FertigBis = &ende
		l.zwischenstand()
	}
	return l.nachholen(c, portalID)
}

// MaxNachholen: höchstens so viele offene Nachrichten je Abruf erneut holen (der Rest
// beim nächsten Abruf). Jede kostet einen Aufruf beim Portal.
const MaxNachholen = 2000

// nachholen holt offene Nachrichten direkt über ihre ID, auch wenn sie nicht mehr im
// Abrufzeitraum liegen: fehlerhafte (bis maxVersuche) und solche ohne bzw. mit nur
// teilweise passendem Zählpunkt, sobald sich dessen Zeilen in der Plattform geändert haben
// (z. B. Zählpunkt angelegt oder „Registriert seit“ korrigiert). Die Payload braucht keine
// Liste, nur die Nachrichten-ID.
func (l *lauf) nachholen(c *Client, portalID string) error {
	offen, err := l.d.Speicher.OffeneNachrichten(l.ctx, l.eeg.ID, l.a.GestartetAm, maxVersuche, MaxNachholen)
	if err != nil {
		return err
	}
	for i, o := range offen {
		if err := l.ctx.Err(); err != nil {
			return err
		}
		n := Nachricht{MessageID: o.MessageID, ConversationID: o.ConversationID, Zaehlpunkt: o.Zaehlpunkt, Erstellt: o.PortalErstellt}
		if !nachrichtGueltig(n.MessageID) {
			continue
		}
		l.a.Nachgeholt++
		stand := repository.EDAPortalNachrichtStand{Status: o.Status, Versuche: o.Versuche, Nachholen: o.Status != "fehler"}
		if err := l.nachricht(c, portalID, n, stand); err != nil {
			return err
		}
		if i%20 == 19 {
			l.zwischenstand()
		}
	}
	if len(offen) > 0 {
		l.zwischenstand()
	}
	return nil
}

// Abschnitte teilt von..bis (je einschließlich) in Kalendermonate.
func Abschnitte(von, bis time.Time) [][2]time.Time {
	var out [][2]time.Time
	for v := von; !v.After(bis); {
		ende := time.Date(v.Year(), v.Month()+1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1)
		if ende.After(bis) {
			ende = bis
		}
		out = append(out, [2]time.Time{v, ende})
		v = ende.AddDate(0, 0, 1)
	}
	return out
}

// abschnitt liest die Nachrichtenliste eines Abschnitts und dann die Nachrichten selbst.
func (l *lauf) abschnitt(c *Client, portalID string, von, bis time.Time, gesehen map[string]bool) error {
	d := l.d
	var alle []Nachricht
	for seite := 1; seite <= MaxSeiten; seite++ {
		s, err := c.Nachrichten(l.ctx, portalID, seite, von, bis)
		if err != nil {
			return err
		}
		for _, n := range s.Nachrichten {
			if !gesehen[n.MessageID] {
				gesehen[n.MessageID] = true
				alle = append(alle, n)
			}
		}
		l.a.Seiten++
		l.a.Nachrichten += len(s.Nachrichten)
		l.a.AbschnittNachrichten = len(alle)
		if seite%5 == 0 {
			l.zwischenstand()
		}
		if len(s.Nachrichten) == 0 || s.LetzteSeite <= seite {
			break
		}
		if seite == MaxSeiten {
			return &hinweisFehler{fmt.Sprintf("Das EDA-Portal meldet für %s mehr als %d Seiten Nachrichten; so viele liest der Abruf nicht. Bitte die Energiedaten dieses Monats als Excel-Datei importieren.", von.Format("01/2006"), MaxSeiten)}
		}
	}
	// Zähler aus Listenseiten können Doppelte enthalten: auf die echte Zahl setzen.
	l.a.Nachrichten = len(gesehen)
	sort.SliceStable(alle, func(i, j int) bool {
		a, b := alle[i].Erstellt, alle[j].Erstellt
		if a == nil || b == nil {
			return a != nil && b == nil
		}
		return a.Before(*b)
	})
	l.zwischenstand()

	const block = 200
	for start := 0; start < len(alle); start += block {
		ende := min(start+block, len(alle))
		ids := make([]string, 0, ende-start)
		for _, n := range alle[start:ende] {
			ids = append(ids, n.MessageID)
		}
		bekannt, err := d.Speicher.BekannteNachrichten(l.ctx, l.eeg.ID, ids)
		if err != nil {
			return err
		}
		for i, n := range alle[start:ende] {
			if err := l.ctx.Err(); err != nil {
				return err
			}
			if err := l.nachricht(c, portalID, n, bekannt[n.MessageID]); err != nil {
				return err
			}
			if i%20 == 19 {
				l.zwischenstand()
			}
		}
		l.zwischenstand()
	}
	return nil
}

const maxVersuche = 3

// nachricht liest eine Nachricht ein, sofern sie nicht schon erledigt ist. Ein Fehler hier
// bricht den Abruf ab (Portal gestört); eine unlesbare Nachricht nicht.
func (l *lauf) nachricht(c *Client, portalID string, n Nachricht, stand repository.EDAPortalNachrichtStand) error {
	d := l.d
	switch stand.Status {
	case "eingelesen", "uebersprungen":
		l.a.Bekannt++
		return nil
	case "teilweise":
		// Erneut nur, wenn sich die Zählpunkt-Zeilen seit dem letzten Versuch geändert haben.
		if !stand.Nachholen {
			l.a.Bekannt++
			if n.Zaehlpunkt != "" {
				l.fehlen[n.Zaehlpunkt] = true
			}
			return nil
		}
	case "ohne_zaehlpunkt":
		if !stand.Nachholen {
			l.a.OhneZaehlpunkt++
			if n.Zaehlpunkt != "" {
				l.fehlen[n.Zaehlpunkt] = true
			}
			return nil
		}
	case "fehler":
		if stand.Versuche >= maxVersuche {
			l.a.Bekannt++
			return nil
		}
	}
	// Zählpunkt aus der Liste noch nicht (angemeldet) in der Plattform: gar nicht erst holen.
	// Trotzdem merken: Der Stand der Zählpunkt-Zeilen wird festgehalten, damit die
	// Nachricht erst wieder versucht wird, wenn sich daran etwas ändert.
	if n.Zaehlpunkt != "" {
		ok, err := d.Speicher.ZaehlpunktBekannt(l.ctx, l.eeg.ID, n.Zaehlpunkt)
		if err != nil {
			return err
		}
		if !ok {
			l.a.OhneZaehlpunkt++
			l.fehlen[n.Zaehlpunkt] = true
			return l.merke(n, "ohne_zaehlpunkt", 0, nil, nil, "Zählpunkt in der Plattform nicht vorhanden oder ohne Anmeldedatum")
		}
	}
	roh, err := c.Payload(l.ctx, portalID, n.MessageID)
	if err != nil {
		if errors.Is(err, ErrNichtGefunden) {
			l.a.Fehlerhaft++
			return l.merke(n, "fehler", 0, nil, nil, "Nachricht im Portal nicht abrufbar")
		}
		return err
	}
	ergebnis, grund := l.einlesen(n, roh)
	if n.Zaehlpunkt == "" {
		n.Zaehlpunkt = ergebnis.zaehlpunkt
	}
	switch ergebnis.status {
	case "eingelesen":
		l.a.Eingelesen++
	case "teilweise":
		l.a.Eingelesen++
		l.fehlen[ergebnis.zaehlpunkt] = true
	case "ohne_zaehlpunkt":
		l.a.OhneZaehlpunkt++
		l.fehlen[ergebnis.zaehlpunkt] = true
	case "uebersprungen":
		l.a.Uebersprungen++
	case "fehler":
		l.a.Fehlerhaft++
	}
	if ergebnis.status == "" {
		return grund
	}
	return l.merke(n, ergebnis.status, ergebnis.werte, ergebnis.erster, ergebnis.letzter, ergebnis.meldung)
}

func (l *lauf) merke(n Nachricht, status string, werte int, erster, letzter *time.Time, meldung string) error {
	return l.d.Speicher.MerkeNachricht(l.ctx, l.eeg.ID, l.a.ID, repository.EDAPortalNachricht{
		MessageID: n.MessageID, ConversationID: n.ConversationID, Zaehlpunkt: n.Zaehlpunkt,
		PortalErstellt: n.Erstellt, Status: status, Werte: werte, ErsterWert: erster, LetzterWert: letzter,
		Meldung: meldung,
	})
}

type einleseErgebnis struct {
	status          string // "" = Abruf abbrechen (Datenbankfehler)
	zaehlpunkt      string
	werte           int
	erster, letzter *time.Time
	meldung         string
}

var verboteneDTD = regexp.MustCompile(`(?i)<!\s*(DOCTYPE|ENTITY)`)

// einlesen prüft und speichert eine Nachricht.
func (l *lauf) einlesen(n Nachricht, roh []byte) (einleseErgebnis, error) {
	if len(roh) > MaxXMLBytes {
		return einleseErgebnis{status: "fehler", meldung: "Nachricht zu groß"}, nil
	}
	if verboteneDTD.Match(roh) {
		return einleseErgebnis{status: "fehler", meldung: "Nachricht enthält eine Dokumenttyp-Angabe"}, nil
	}
	roh = bytes.TrimPrefix(roh, []byte("\xef\xbb\xbf"))
	rec, err := edaxml.ParseCRMsg(string(roh))
	if err != nil {
		return einleseErgebnis{status: "fehler", meldung: "Nachricht ist kein lesbarer Verbrauchsdatensatz"}, nil
	}
	zp := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(rec.Zaehlpunkt), " ", ""))
	rec.Zaehlpunkt = zp
	if !ZaehlpunktGueltig(zp) {
		return einleseErgebnis{status: "fehler", meldung: "Nachricht ohne gültige Zählpunktnummer"}, nil
	}
	if n.Zaehlpunkt != "" && n.Zaehlpunkt != zp {
		return einleseErgebnis{status: "fehler", meldung: "Zählpunkt in der Nachricht passt nicht zur Liste des Portals"}, nil
	}
	if rec.DocumentMode == "SIMU" {
		return einleseErgebnis{status: "uebersprungen", zaehlpunkt: zp, meldung: "Testnachricht (SIMU)"}, nil
	}
	if l.eeg.GemeinschaftID != "" && rec.GemeinschaftID != "" &&
		!strings.EqualFold(strings.TrimSpace(rec.GemeinschaftID), strings.TrimSpace(l.eeg.GemeinschaftID)) {
		return einleseErgebnis{status: "uebersprungen", zaehlpunkt: zp, meldung: "Nachricht gehört zu einer anderen Gemeinschaft"}, nil
	}
	// Nur Viertelstundenwerte: Stunden- oder Tagessummen in einem Viertelstunden-Feld wären falsch.
	nurQH := rec.Energies[:0]
	for _, e := range rec.Energies {
		if iv := strings.ToUpper(strings.TrimSpace(e.Intervall)); iv == "" || iv == "QH" {
			nurQH = append(nurQH, e)
		}
	}
	rec.Energies = nurQH

	keinZP := false
	cache := map[time.Time]uuid.UUID{}
	fehlt := map[time.Time]bool{}
	resolve := func(ts time.Time) (uuid.UUID, bool) {
		if id, ok := cache[ts]; ok {
			return id, true
		}
		if fehlt[ts] {
			return uuid.Nil, false
		}
		mp, err := l.d.ZaehlpunktZurZeit(l.ctx, l.eeg.ID, zp, ts)
		if err != nil || mp == nil {
			fehlt[ts] = true
			keinZP = true
			return uuid.Nil, false
		}
		cache[ts] = mp.ID
		return mp.ID, true
	}
	readings := eda.ReadingsFromCRMsg(resolve, rec, l.transition)
	if len(readings) == 0 {
		if keinZP {
			return einleseErgebnis{status: "ohne_zaehlpunkt", zaehlpunkt: zp, meldung: "Zählpunkt war zu dieser Zeit in der Plattform nicht angemeldet"}, nil
		}
		return einleseErgebnis{status: "uebersprungen", zaehlpunkt: zp, meldung: "keine Werte (vor dem EDA-Umstiegsdatum oder leer)"}, nil
	}
	for i := range readings {
		readings[i].Source = "eda"
	}
	var erster, letzter time.Time
	for _, r := range readings {
		if erster.IsZero() || r.Ts.Before(erster) {
			erster = r.Ts
		}
		if r.Ts.After(letzter) {
			letzter = r.Ts
		}
	}
	// Ist für diesen Zählpunkt schon eine später erstellte Nachricht eingelesen, deren Werte
	// sich mit diesen überschneiden (diese hier wird z. B. erst nach einem Fehler
	// nachgeholt), ersetzt sie gleich gute Werte nicht, sondern füllt nur Lücken.
	nurEchtBesser := false
	if n.Erstellt != nil {
		neuer, err := l.d.Speicher.NeuereNachricht(l.ctx, l.eeg.ID, zp, n.MessageID, *n.Erstellt, erster, letzter)
		if err != nil {
			return einleseErgebnis{}, fmt.Errorf("neuere nachricht: %w", err)
		}
		nurEchtBesser = neuer
	}
	geschrieben, err := l.d.Schreibe(l.ctx, readings, nurEchtBesser)
	if err != nil {
		return einleseErgebnis{}, fmt.Errorf("werte speichern: %w", err)
	}
	l3 := 0
	for _, r := range readings {
		if r.Quality == "L3" {
			l3++
		}
	}
	l.a.Werte += geschrieben
	l.a.WerteBehalten += len(readings) - geschrieben
	l.a.WerteL3 += l3
	if l.erster.IsZero() || erster.Before(l.erster) {
		l.erster = erster
	}
	if letzter.After(l.letzter) {
		l.letzter = letzter
	}
	status, meldung := "eingelesen", ""
	if keinZP {
		// Nicht als vollständig eingelesen führen: Der Rest wird nachgeholt, sobald sich
		// der Zählpunkt in der Plattform ändert (z. B. „Registriert seit“ früher gesetzt).
		status, meldung = "teilweise", "teilweise ohne angemeldeten Zählpunkt"
	}
	return einleseErgebnis{status: status, zaehlpunkt: zp, werte: geschrieben, erster: &erster, letzter: &letzter, meldung: meldung}, nil
}

func (l *lauf) abschluss() {
	if !l.erster.IsZero() {
		s := l.erster.In(wien).Format("2006-01-02")
		l.a.ErsterTag = &s
	}
	if !l.letzter.IsZero() {
		s := l.letzter.In(wien).Format("2006-01-02")
		l.a.LetzterTag = &s
	}
	l.a.ZaehlpunkteFehlen = make([]string, 0, len(l.fehlen))
	for zp := range l.fehlen {
		l.a.ZaehlpunkteFehlen = append(l.a.ZaehlpunkteFehlen, zp)
	}
	sort.Strings(l.a.ZaehlpunkteFehlen)
}

func (l *lauf) zwischenstand() {
	l.abschluss()
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := l.d.Speicher.AktualisiereAbruf(sctx, l.a); err != nil {
		l.d.log().Warn("eda portal: Zwischenstand nicht gespeichert", "abruf_id", l.a.ID, "error", err)
	}
}

func (l *lauf) zusammenfassung() string {
	a := l.a
	if a.Nachrichten == 0 && a.Nachgeholt == 0 {
		return "Keine Nachrichten im gewählten Zeitraum."
	}
	if a.Eingelesen == 0 && a.OhneZaehlpunkt == 0 && a.Fehlerhaft == 0 && a.Uebersprungen == 0 {
		return "Keine neuen Nachrichten, alles war schon eingelesen."
	}
	teile := []string{fmt.Sprintf("%d neue Nachrichten eingelesen", a.Eingelesen)}
	if a.Nachgeholt > 0 {
		teile = append(teile, fmt.Sprintf("%d ältere Nachrichten erneut versucht", a.Nachgeholt))
	}
	if a.OhneZaehlpunkt > 0 {
		teile = append(teile, fmt.Sprintf("%d ohne passenden Zählpunkt", a.OhneZaehlpunkt))
	}
	if a.Fehlerhaft > 0 {
		teile = append(teile, fmt.Sprintf("%d nicht lesbar (wird beim nächsten Abruf erneut versucht)", a.Fehlerhaft))
	}
	return strings.Join(teile, ", ") + "."
}
