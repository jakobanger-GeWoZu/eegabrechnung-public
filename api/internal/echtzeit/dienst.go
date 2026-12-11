package echtzeit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	Viertel         = 15 * time.Minute
	vorschauDauer   = 48 * time.Hour
	historieTageMax = 400
	// Eine Prognose, die älter ist, gilt nicht mehr: dann wird nichts zugesagt.
	prognoseFrisch = 6 * time.Hour
	// Ein Gerät nimmt an der Zuteilung teil, wenn es sich so kurz zuvor gemeldet hat.
	geraetAktiv = 30 * time.Minute
)

// Prognosequelle liefert die Prognose je Viertelstunde für eine EEG. Die eingebaute
// Quelle rechnet aus Wetter und Historie; eine andere (z. B. ein externer
// Now-Cast-Dienst) kann sie ersetzen, ohne dass sich Zuteilung und Signal ändern.
type Prognosequelle interface {
	Name() string
	Prognose(ctx context.Context, eegID uuid.UUID, ab time.Time, viertelstunden int) (ps []Prognose, zustand, hinweis string, err error)
}

// Veroeffentlicher bringt ein fertiges Signal zu den Geräten (MQTT). Optional.
type Veroeffentlicher interface {
	Signal(g Geraet, s Signal)
	Verbunden() []uuid.UUID
}

// Dienst bündelt Prognose, Zuteilung und Signal.
type Dienst struct {
	sp     *speicher
	quelle Prognosequelle
	log    *slog.Logger
	jetzt  func() time.Time
	mqtt   Veroeffentlicher
	mu     sync.Mutex
	laeuft map[uuid.UUID]bool
}

func NeuerDienst(db *pgxpool.Pool, wetter Wetterquelle, log *slog.Logger) *Dienst {
	sp := &speicher{db: db}
	return &Dienst{sp: sp, quelle: &EingebauteQuelle{sp: sp, wetter: wetter}, log: log, jetzt: time.Now, laeuft: map[uuid.UUID]bool{}}
}

// SetzeQuelle tauscht die Prognosequelle aus.
func (d *Dienst) SetzeQuelle(q Prognosequelle) { d.quelle = q }

// SetzeVeroeffentlicher schaltet die MQTT-Ausgabe dazu.
func (d *Dienst) SetzeVeroeffentlicher(v Veroeffentlicher) { d.mqtt = v }

// IntervallBeginn: Beginn der Viertelstunde, in der t liegt.
func IntervallBeginn(t time.Time) time.Time { return t.UTC().Truncate(Viertel) }

// ---- Eingebaute Prognosequelle: Wetter + Historie ----

type EingebauteQuelle struct {
	sp     *speicher
	wetter Wetterquelle
}

func (q *EingebauteQuelle) Name() string { return "eingebaut" }

func (q *EingebauteQuelle) Prognose(ctx context.Context, eegID uuid.UUID, ab time.Time, n int) ([]Prognose, string, string, error) {
	e, err := q.sp.einstellungen(ctx, eegID)
	if err != nil {
		return nil, "", "", err
	}
	lat, lon, err := q.standort(ctx, e)
	if err != nil {
		return nil, "kein_standort", "Standort für das Wetter fehlt: " + err.Error(), nil
	}
	historie, err := q.sp.historie(ctx, eegID, ab.AddDate(0, 0, -historieTageMax))
	if err != nil {
		return nil, "", "", err
	}
	if len(historie) == 0 {
		return nil, "zu_wenig_daten", "Es gibt noch keine Viertelstundenwerte für diese Gemeinschaft.", nil
	}
	if err := q.wetterNachziehen(ctx, e, lat, lon, historie[0].Zeit, ab); err != nil {
		return nil, "", "", err
	}
	wx, err := q.sp.wetter(ctx, eegID, historie[0].Zeit.Add(-time.Hour))
	if err != nil {
		return nil, "", "", err
	}
	jeStunde := make(map[time.Time]Wetter, len(wx))
	for _, w := range wx {
		jeStunde[stunde(w.Zeit)] = w
	}
	modell := NeuesAnalogModell(historie, wx)
	out := make([]Prognose, 0, n)
	mitWert, ohneWetter := 0, 0
	for i := 0; i < n; i++ {
		t := ab.Add(time.Duration(i) * Viertel)
		w, ok := jeStunde[stunde(t)]
		if !ok {
			ohneWetter++
			out = append(out, Prognose{Intervall: t})
			continue
		}
		p := modell.Vorhersage(t, w)
		if p.Gesichert90 != nil {
			mitWert++
		}
		out = append(out, p)
	}
	switch {
	case ohneWetter == n:
		return out, "fehler", "Für die nächsten Stunden liegt keine Wettervorhersage vor.", nil
	case mitWert == 0:
		return out, "zu_wenig_daten", fmt.Sprintf("Erst %d Tage mit Messwerten und Wetter. Für eine Aussage braucht es etwa drei Wochen.", modell.HistorieTage()), nil
	}
	return out, "ok", fmt.Sprintf("Grundlage: %d Tage Messwerte.", modell.HistorieTage()), nil
}

// standort: eigene Koordinaten, sonst der Wetterstandort der Now-Cast-Stammdaten,
// sonst wird der Ort der EEG einmal nachgeschlagen und gespeichert.
func (q *EingebauteQuelle) standort(ctx context.Context, e Einstellungen) (float64, float64, error) {
	if e.Lat != nil && e.Lon != nil {
		return *e.Lat, *e.Lon, nil
	}
	ort, lat, lon, err := q.sp.eegOrt(ctx, e.EEGID)
	if err != nil {
		return 0, 0, err
	}
	if lat == nil || lon == nil {
		if ort == "" {
			return 0, 0, errors.New("bei der EEG ist kein Ort eingetragen")
		}
		la, lo, err := q.wetter.Ort(ctx, ort)
		if err != nil {
			return 0, 0, err
		}
		lat, lon = &la, &lo
	}
	// auf Gemeindeebene runden, wie die Now-Cast-Stammdaten
	la, lo := math.Round(*lat*100)/100, math.Round(*lon*100)/100
	if err := q.sp.setzeStandort(ctx, e.EEGID, la, lo); err != nil {
		return 0, 0, err
	}
	return la, lo, nil
}

// wetterNachziehen holt fehlende Vergangenheit einmal aus dem Archiv und die
// Vorhersage höchstens einmal je Stunde.
func (q *EingebauteQuelle) wetterNachziehen(ctx context.Context, e Einstellungen, lat, lon float64, historieAb, jetzt time.Time) error {
	if e.WetterAbruf != nil && jetzt.Sub(*e.WetterAbruf) < time.Hour {
		return nil
	}
	if e.WetterAbruf == nil {
		// neu oder Standort geändert: altes Wetter passt nicht mehr
		if err := q.sp.wetterLoeschen(ctx, e.EEGID); err != nil {
			return err
		}
	}
	erstes, letztesArchiv, err := q.sp.wetterGrenzen(ctx, e.EEGID)
	if err != nil {
		return err
	}
	// Das Archiv hinkt einige Tage nach; die Lücke bis heute deckt die Vorhersage-Abfrage.
	archivBis := jetzt.AddDate(0, 0, -6)
	von := historieAb
	if letztesArchiv != nil && erstes != nil && !erstes.After(historieAb.Add(24*time.Hour)) {
		von = letztesArchiv.Add(time.Hour)
	}
	if von.Before(archivBis) && (letztesArchiv == nil || archivBis.Sub(*letztesArchiv) > 14*24*time.Hour || von.Equal(historieAb)) {
		werte, err := q.wetter.Archiv(ctx, lat, lon, von, archivBis)
		if err != nil {
			return err
		}
		if err := q.sp.wetterSpeichern(ctx, e.EEGID, werte, "archiv"); err != nil {
			return err
		}
	}
	werte, err := q.wetter.Vorhersage(ctx, lat, lon, 14, 3)
	if err != nil {
		return err
	}
	if err := q.sp.wetterSpeichern(ctx, e.EEGID, werte, "vorhersage"); err != nil {
		return err
	}
	return q.sp.wetterAbgerufen(ctx, e.EEGID)
}

// ---- Berechnung ----

// Berechne erneuert die Prognose einer EEG für die nächsten 48 Stunden.
func (d *Dienst) Berechne(ctx context.Context, eegID uuid.UUID) error {
	d.mu.Lock()
	if d.laeuft[eegID] {
		d.mu.Unlock()
		return nil
	}
	d.laeuft[eegID] = true
	d.mu.Unlock()
	defer func() { d.mu.Lock(); delete(d.laeuft, eegID); d.mu.Unlock() }()

	ab := IntervallBeginn(d.jetzt())
	ps, zustand, hinweis, err := d.quelle.Prognose(ctx, eegID, ab, int(vorschauDauer/Viertel)+1)
	if err != nil {
		_ = d.sp.setzeZustand(ctx, eegID, "fehler", err.Error(), false)
		return err
	}
	if len(ps) > 0 {
		if err := d.sp.prognoseSpeichern(ctx, eegID, d.quelle.Name(), ps); err != nil {
			_ = d.sp.setzeZustand(ctx, eegID, "fehler", err.Error(), false)
			return err
		}
	}
	return d.sp.setzeZustand(ctx, eegID, zustand, hinweis, true)
}

// Starte lässt den Dienst im Hintergrund laufen: jede Minute Zuteilung und Signal
// für die laufende Viertelstunde, jede Stunde eine neue Prognose.
func (d *Dienst) Starte(ctx context.Context) {
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			d.takt(ctx)
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

func (d *Dienst) takt(ctx context.Context) {
	ids, err := d.sp.aktiveEEGs(ctx)
	if err != nil {
		d.log.Error("echtzeit: EEGs lesen", "error", err)
		return
	}
	verbunden := map[uuid.UUID]bool{}
	if d.mqtt != nil {
		for _, id := range d.mqtt.Verbunden() {
			d.sp.abrufMerken(ctx, id)
			verbunden[id] = true
		}
	}
	for _, id := range ids {
		e, err := d.sp.einstellungen(ctx, id)
		if err != nil {
			continue
		}
		if e.BerechnetAm == nil || d.jetzt().Sub(*e.BerechnetAm) >= time.Hour {
			c, cancel := context.WithTimeout(ctx, 2*time.Minute)
			if err := d.Berechne(c, id); err != nil {
				d.log.Error("echtzeit: Prognose", "eeg", id, "error", err)
			}
			cancel()
		}
		if d.mqtt == nil {
			continue
		}
		gs, err := d.sp.geraete(ctx, id, nil)
		if err != nil {
			continue
		}
		for _, g := range gs {
			// Nur verbundene Geräte zählen als Abrufer.
			if s, err := d.signal(ctx, g, verbunden[g.ID]); err == nil {
				d.mqtt.Signal(g, s)
			}
		}
	}
}

// ---- Zuteilung und Signal ----

// Signal ist die Nachricht an ein Gerät (REST und MQTT gleich).
type Signal struct {
	Version       int       `json:"version"`
	Zeit          time.Time `json:"zeit"`
	IntervallEnde time.Time `json:"intervall_ende"`
	GueltigBis    time.Time `json:"gueltig_bis"`
	// 0 = nichts frei, 1 = gesichert 90 %, 2 = gesichert 99 %
	Stufe        int     `json:"stufe"`
	FreiKW90     float64 `json:"frei_kw_90"`
	FreiKW99     float64 `json:"frei_kw_99"`
	WunschKW     float64 `json:"wunsch_kw"`
	Gemeinschaft struct {
		FreiKW90   float64 `json:"frei_kw_90"`
		FreiKW99   float64 `json:"frei_kw_99"`
		Teilnehmer int     `json:"teilnehmer"`
	} `json:"gemeinschaft"`
	// Unverbindlich: was dieses Gerät in den nächsten Viertelstunden voraussichtlich bekommt.
	Vorschau []SignalVorschau `json:"vorschau"`
}

type SignalVorschau struct {
	Von      time.Time `json:"von"`
	FreiKW90 float64   `json:"frei_kw_90"`
	FreiKW99 float64   `json:"frei_kw_99"`
}

func nichtNegativ(p *float64) float64 {
	if p == nil || math.IsNaN(*p) || *p < 0 {
		return 0
	}
	return math.Floor(*p*100) / 100
}

func tagesSchluessel(eegID uuid.UUID, t time.Time) string {
	return eegID.String() + "|" + t.In(Wien).Format("2006-01-02")
}

// SignalPerToken: Abruf eines Geräts mit seinem Token.
func (d *Dienst) SignalPerToken(ctx context.Context, token string) (Signal, error) {
	g, err := d.sp.geraetPerToken(ctx, token)
	if err != nil {
		return Signal{}, err
	}
	return d.signal(ctx, g, true)
}

// GeraetPerToken prüft ein Token (für MQTT-Anmeldung und Live-Meldungen).
func (d *Dienst) GeraetPerToken(ctx context.Context, token string) (Geraet, error) {
	return d.sp.geraetPerToken(ctx, token)
}

func (d *Dienst) signal(ctx context.Context, g Geraet, abruf bool) (Signal, error) {
	jetzt := d.jetzt()
	iv := IntervallBeginn(jetzt)
	if abruf {
		d.sp.abrufMerken(ctx, g.ID)
	}
	z, err := d.zuteilung(ctx, g, iv, jetzt, abruf)
	if err != nil {
		return Signal{}, err
	}
	s := Signal{Version: 1, Zeit: jetzt.UTC().Truncate(time.Second), IntervallEnde: iv.Add(Viertel), GueltigBis: iv.Add(Viertel + time.Minute),
		FreiKW90: z.kw90, FreiKW99: z.kw99, WunschKW: g.WunschKW}
	s.Gemeinschaft.FreiKW90, s.Gemeinschaft.FreiKW99, s.Gemeinschaft.Teilnehmer = z.frei90, z.frei99, z.teilnehmer
	switch {
	case z.kw99 > 0:
		s.Stufe = 2
	case z.kw90 > 0:
		s.Stufe = 1
	}
	// Vorschau: gleiche Regel mit den jetzt aktiven Geräten, unverbindlich.
	s.Vorschau = []SignalVorschau{}
	ps, err := d.sp.prognose(ctx, nil, g.EEGID, iv.Add(Viertel), iv.Add(12*time.Hour+Viertel))
	if err != nil {
		return s, nil
	}
	aktive, err := d.aktiveTeilnehmer(ctx, nil, g.EEGID, jetzt, &g)
	if err != nil {
		return s, nil
	}
	for _, p := range ps {
		reihe := Reihenfolge(aktive, tagesSchluessel(g.EEGID, p.Intervall))
		v := SignalVorschau{Von: p.Intervall}
		if jetzt.Sub(p.BerechnetAm) <= prognoseFrisch {
			v.FreiKW90 = Zuteilen(nichtNegativ(p.Gesichert90), reihe)[g.ID.String()]
			v.FreiKW99 = Zuteilen(nichtNegativ(p.Gesichert99), reihe)[g.ID.String()]
		}
		s.Vorschau = append(s.Vorschau, v)
	}
	return s, nil
}

type abfrager interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// aktiveTeilnehmer: Geräte, die sich in der letzten halben Stunde gemeldet haben
// oder gerade erst angelegt wurden. mit wird immer mitgezählt.
func (d *Dienst) aktiveTeilnehmer(ctx context.Context, tx pgx.Tx, eegID uuid.UUID, jetzt time.Time, mit *Geraet) ([]Teilnehmer, error) {
	var q abfrager = d.sp.db
	if tx != nil {
		q = tx
	}
	rows, err := q.Query(ctx, `
		SELECT id, wunsch_kw FROM echtzeit_geraete
		 WHERE eeg_id = $1 AND revoked_at IS NULL
		   AND GREATEST(created_at, COALESCE(letzter_abruf, created_at), COALESCE(letzte_meldung, created_at)) >= $2`,
		eegID, jetzt.Add(-geraetAktiv))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Teilnehmer
	dabei := false
	for rows.Next() {
		var id uuid.UUID
		var kw float64
		if err := rows.Scan(&id, &kw); err != nil {
			return nil, err
		}
		if mit != nil && id == mit.ID {
			dabei = true
		}
		out = append(out, Teilnehmer{ID: id.String(), WunschKW: kw})
	}
	if mit != nil && !dabei {
		out = append(out, Teilnehmer{ID: mit.ID.String(), WunschKW: mit.WunschKW})
	}
	return out, rows.Err()
}

type zuteilungErgebnis struct {
	kw90, kw99     float64
	frei90, frei99 float64
	teilnehmer     int
}

// zuteilung legt die Zusagen einer Viertelstunde beim ersten Bedarf fest und liefert
// die des Geräts. Festgelegte Zusagen ändern sich nicht mehr. Ein Gerät, das erst
// danach dazukommt (nachzuegler: es ruft selbst ab), bekommt nur, was noch übrig ist. So bleibt die Summe aller
// Zusagen immer höchstens so groß wie der gesicherte Überschuss.
func (d *Dienst) zuteilung(ctx context.Context, g Geraet, iv, jetzt time.Time, nachzuegler bool) (zuteilungErgebnis, error) {
	var z zuteilungErgebnis
	tx, err := d.sp.db.Begin(ctx)
	if err != nil {
		return z, err
	}
	defer tx.Rollback(ctx)

	// Lauf anlegen, falls es ihn noch nicht gibt.
	var frei90, frei99 float64
	ps, err := d.sp.prognose(ctx, tx, g.EEGID, iv, iv.Add(Viertel))
	if err != nil {
		return z, err
	}
	if len(ps) == 1 && jetzt.Sub(ps[0].BerechnetAm) <= prognoseFrisch {
		frei90, frei99 = nichtNegativ(ps[0].Gesichert90), nichtNegativ(ps[0].Gesichert99)
		if frei99 > frei90 {
			frei99 = frei90
		}
	}
	aktive, err := d.aktiveTeilnehmer(ctx, tx, g.EEGID, jetzt, nil)
	if err != nil {
		return z, err
	}
	tag, err := tx.Exec(ctx, `
		INSERT INTO echtzeit_zuteilungslauf (eeg_id, intervall, frei_90, frei_99, teilnehmer)
		VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`, g.EEGID, iv, frei90, frei99, len(aktive))
	if err != nil {
		return z, err
	}
	if tag.RowsAffected() == 1 {
		reihe := Reihenfolge(aktive, tagesSchluessel(g.EEGID, iv))
		z90, z99 := Zuteilen(frei90, reihe), Zuteilen(frei99, reihe)
		for _, t := range reihe {
			if _, err := tx.Exec(ctx, `
				INSERT INTO echtzeit_zuteilung (eeg_id, intervall, geraet_id, kw_90, kw_99) VALUES ($1, $2, $3, $4, $5)`,
				g.EEGID, iv, t.ID, z90[t.ID], math.Min(z99[t.ID], z90[t.ID])); err != nil {
				return z, err
			}
		}
	}
	// Lauf sperren, damit Nachzügler nacheinander bedient werden.
	if err := tx.QueryRow(ctx, `
		SELECT frei_90, frei_99, teilnehmer FROM echtzeit_zuteilungslauf WHERE eeg_id = $1 AND intervall = $2 FOR UPDATE`,
		g.EEGID, iv).Scan(&z.frei90, &z.frei99, &z.teilnehmer); err != nil {
		return z, err
	}
	err = tx.QueryRow(ctx, `SELECT kw_90, kw_99 FROM echtzeit_zuteilung WHERE eeg_id = $1 AND intervall = $2 AND geraet_id = $3`,
		g.EEGID, iv, g.ID).Scan(&z.kw90, &z.kw99)
	if errors.Is(err, pgx.ErrNoRows) && !nachzuegler {
		// Nur Anzeige (Portal, Verwaltung): ein Gerät, das selbst nicht abruft, bekommt nichts.
		return z, tx.Commit(ctx)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		// Nachzügler: nur der Rest.
		var s90, s99 float64
		if err := tx.QueryRow(ctx, `SELECT COALESCE(SUM(kw_90), 0), COALESCE(SUM(kw_99), 0) FROM echtzeit_zuteilung WHERE eeg_id = $1 AND intervall = $2`,
			g.EEGID, iv).Scan(&s90, &s99); err != nil {
			return z, err
		}
		ich := []Teilnehmer{{ID: g.ID.String(), WunschKW: g.WunschKW}}
		z.kw90 = Zuteilen(z.frei90-s90, ich)[g.ID.String()]
		z.kw99 = math.Min(Zuteilen(z.frei99-s99, ich)[g.ID.String()], z.kw90)
		if _, err := tx.Exec(ctx, `
			INSERT INTO echtzeit_zuteilung (eeg_id, intervall, geraet_id, kw_90, kw_99) VALUES ($1, $2, $3, $4, $5)`,
			g.EEGID, iv, g.ID, z.kw90, z.kw99); err != nil {
			return z, err
		}
		z.teilnehmer++
		if _, err := tx.Exec(ctx, `UPDATE echtzeit_zuteilungslauf SET teilnehmer = teilnehmer + 1 WHERE eeg_id = $1 AND intervall = $2`, g.EEGID, iv); err != nil {
			return z, err
		}
	} else if err != nil {
		return z, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM echtzeit_zuteilungslauf WHERE eeg_id = $1 AND intervall < $2`, g.EEGID, iv.AddDate(0, 0, -40)); err != nil {
		return z, err
	}
	return z, tx.Commit(ctx)
}

// ---- Live-Meldungen ----

// Meldung eines Geräts: entweder die Netto-Energie seit Beginn der Viertelstunde
// (e_wh, + Bezug / − Einspeisung) oder die momentane Netto-Leistung (p_w).
type Meldung struct {
	EWh *float64 `json:"e_wh"`
	PW  *float64 `json:"p_w"`
}

var ErrMeldung = errors.New("Meldung braucht e_wh oder p_w als Zahl im üblichen Bereich")

func (d *Dienst) Melde(ctx context.Context, g Geraet, m Meldung) error {
	ok := func(p *float64, grenze float64) bool {
		return p == nil || (!math.IsNaN(*p) && !math.IsInf(*p, 0) && math.Abs(*p) <= grenze)
	}
	// 1 MW Anschlussleistung als großzügige Obergrenze: 250 kWh je Viertelstunde.
	if (m.EWh == nil && m.PW == nil) || !ok(m.EWh, 250_000) || !ok(m.PW, 1_000_000) {
		return ErrMeldung
	}
	return d.sp.liveSpeichern(ctx, g.ID, IntervallBeginn(d.jetzt()), m.EWh, m.PW)
}

// ---- Für Portal und Verwaltung ----

func (d *Dienst) Einstellungen(ctx context.Context, eegID uuid.UUID) (Einstellungen, error) {
	return d.sp.einstellungen(ctx, eegID)
}

func (d *Dienst) SetzeEinstellungen(ctx context.Context, eegID uuid.UUID, enabled bool, lat, lon *float64) error {
	return d.sp.setzeEinstellungen(ctx, eegID, enabled, lat, lon)
}

// Vorschau: gespeicherte Prognose ab der laufenden Viertelstunde für 48 Stunden.
func (d *Dienst) Vorschau(ctx context.Context, eegID uuid.UUID) ([]GespeichertePrognose, error) {
	iv := IntervallBeginn(d.jetzt())
	return d.sp.prognose(ctx, nil, eegID, iv, iv.Add(vorschauDauer))
}

func (d *Dienst) Geraete(ctx context.Context, eegID uuid.UUID, memberID *uuid.UUID) ([]Geraet, error) {
	return d.sp.geraete(ctx, eegID, memberID)
}

const maxGeraeteJeMitglied = 5

var ErrZuVieleGeraete = errors.New("zu viele Geräte")

func (d *Dienst) GeraetAnlegen(ctx context.Context, eegID, memberID uuid.UUID, name string, wunschKW float64) (Geraet, string, error) {
	gs, err := d.sp.geraete(ctx, eegID, &memberID)
	if err != nil {
		return Geraet{}, "", err
	}
	if len(gs) >= maxGeraeteJeMitglied {
		return Geraet{}, "", ErrZuVieleGeraete
	}
	return d.sp.geraetAnlegen(ctx, eegID, memberID, name, wunschKW)
}

func (d *Dienst) GeraetSperren(ctx context.Context, eegID uuid.UUID, memberID *uuid.UUID, id uuid.UUID) error {
	return d.sp.geraetSperren(ctx, eegID, memberID, id)
}

// SignalFuerGeraet: aktuelles Signal eines Geräts für die Anzeige im Portal.
// Zählt nicht als Abruf durch das Gerät.
func (d *Dienst) SignalFuerGeraet(ctx context.Context, g Geraet) (Signal, error) {
	return d.signal(ctx, g, false)
}

// Zeitfenster ist ein zusammenhängender Zeitraum mit gesichertem Überschuss.
type Zeitfenster struct {
	Von       time.Time `json:"von"`
	Bis       time.Time `json:"bis"`
	MittelKW  float64   `json:"mittel_kw"` // Mittel des gesicherten Überschusses (90 %)
	EnergieKW float64   `json:"energie_kwh"`
}

// Fenster fasst Viertelstunden mit mindestens schwelleKW gesichertem Überschuss
// (90 %) zusammen.
func Fenster(ps []GespeichertePrognose, schwelleKW float64) []Zeitfenster {
	out := []Zeitfenster{}
	var akt *Zeitfenster
	n := 0
	schliessen := func() {
		if akt != nil {
			akt.MittelKW = math.Round(akt.MittelKW/float64(n)*100) / 100
			akt.EnergieKW = math.Round(akt.EnergieKW*10) / 10
			out = append(out, *akt)
			akt, n = nil, 0
		}
	}
	for _, p := range ps {
		kw := nichtNegativ(p.Gesichert90)
		if kw < schwelleKW || (akt != nil && !p.Intervall.Equal(akt.Bis)) {
			schliessen()
		}
		if kw < schwelleKW {
			continue
		}
		if akt == nil {
			akt = &Zeitfenster{Von: p.Intervall, Bis: p.Intervall}
		}
		akt.Bis = p.Intervall.Add(Viertel)
		akt.MittelKW += kw
		akt.EnergieKW += kw / 4
		n++
	}
	schliessen()
	return out
}
