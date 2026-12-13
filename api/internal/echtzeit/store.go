package echtzeit

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Einstellungen je EEG samt Zustand des letzten Laufs.
type Einstellungen struct {
	EEGID        uuid.UUID
	Enabled      bool
	Lat, Lon     *float64
	Gemeinschaft string
	WetterAbruf  *time.Time
	BerechnetAm  *time.Time
	Zustand      string // "", ok, zu_wenig_daten, kein_standort, fehler
	Hinweis      string
}

// Geraet eines Mitglieds.
type Geraet struct {
	ID            uuid.UUID
	EEGID         uuid.UUID
	MemberID      uuid.UUID
	Name          string
	Pseudonym     string
	WunschKW      float64
	CreatedAt     time.Time
	LetzterAbruf  *time.Time
	LetzteMeldung *time.Time
	Gemeinschaft  string // zufällige Kennung der EEG (für spätere MQTT-Themen)
}

// ErrNichtGefunden: Gerät oder Zeile gibt es nicht (oder nicht für diesen Aufrufer).
var ErrNichtGefunden = errors.New("nicht gefunden")

var kennungAlphabet = base32.NewEncoding("abcdefghijkmnpqrstuvwxyz23456789").WithPadding(base32.NoPadding)

func zufall(zeichen int) string {
	b := make([]byte, zeichen)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return kennungAlphabet.EncodeToString(b)[:zeichen]
}

// NeuesToken liefert ein Geräte-Token; gespeichert wird nur TokenHash davon.
func NeuesToken() string { return "ezt_" + zufall(40) }

// TokenHash ist die SHA-256-Prüfsumme eines Tokens.
func TokenHash(token string) string {
	h := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return hex.EncodeToString(h[:])
}

type speicher struct{ db *pgxpool.Pool }

func (s *speicher) einstellungen(ctx context.Context, eegID uuid.UUID) (Einstellungen, error) {
	// Zeile bei Bedarf anlegen, damit jede EEG ihre Kennung hat.
	if _, err := s.db.Exec(ctx, `
		INSERT INTO echtzeit_einstellungen (eeg_id, gemeinschaft) VALUES ($1, $2)
		ON CONFLICT (eeg_id) DO NOTHING`, eegID, zufall(10)); err != nil {
		return Einstellungen{}, fmt.Errorf("echtzeit einstellungen anlegen: %w", err)
	}
	e := Einstellungen{EEGID: eegID}
	err := s.db.QueryRow(ctx, `
		SELECT enabled, lat, lon, gemeinschaft, wetter_abruf_am, berechnet_am, zustand, hinweis
		  FROM echtzeit_einstellungen WHERE eeg_id = $1`, eegID).
		Scan(&e.Enabled, &e.Lat, &e.Lon, &e.Gemeinschaft, &e.WetterAbruf, &e.BerechnetAm, &e.Zustand, &e.Hinweis)
	if err != nil {
		return e, fmt.Errorf("echtzeit einstellungen: %w", err)
	}
	return e, nil
}

func (s *speicher) setzeEinstellungen(ctx context.Context, eegID uuid.UUID, enabled bool, lat, lon *float64) error {
	if _, err := s.einstellungen(ctx, eegID); err != nil {
		return err
	}
	_, err := s.db.Exec(ctx, `
		UPDATE echtzeit_einstellungen
		   SET enabled = $2, lat = $3, lon = $4, updated_at = now(),
		       -- neuer Standort: Wetter neu holen
		       wetter_abruf_am = CASE WHEN lat IS DISTINCT FROM $3 OR lon IS DISTINCT FROM $4 THEN NULL ELSE wetter_abruf_am END
		 WHERE eeg_id = $1`, eegID, enabled, lat, lon)
	return err
}

func (s *speicher) setzeStandort(ctx context.Context, eegID uuid.UUID, lat, lon float64) error {
	_, err := s.db.Exec(ctx, `UPDATE echtzeit_einstellungen SET lat = $2, lon = $3 WHERE eeg_id = $1`, eegID, lat, lon)
	return err
}

func (s *speicher) setzeZustand(ctx context.Context, eegID uuid.UUID, zustand, hinweis string, berechnet bool) error {
	_, err := s.db.Exec(ctx, `
		UPDATE echtzeit_einstellungen
		   SET zustand = $2, hinweis = $3, berechnet_am = CASE WHEN $4 THEN now() ELSE berechnet_am END
		 WHERE eeg_id = $1`, eegID, zustand, hinweis, berechnet)
	return err
}

func (s *speicher) aktiveEEGs(ctx context.Context) ([]uuid.UUID, error) {
	rows, err := s.db.Query(ctx, `SELECT eeg_id FROM echtzeit_einstellungen WHERE enabled ORDER BY eeg_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// eegOrt liefert Ort und, falls gepflegt, den Wetterstandort aus den Now-Cast-Stammdaten.
func (s *speicher) eegOrt(ctx context.Context, eegID uuid.UUID) (ort string, lat, lon *float64, err error) {
	err = s.db.QueryRow(ctx, `SELECT COALESCE(ort, ''), wetter_lat, wetter_lon FROM eegs WHERE id = $1`, eegID).Scan(&ort, &lat, &lon)
	return
}

// historie liefert die Summen der Gemeinschaft je Viertelstunde seit ab. Tage, an
// denen deutlich weniger Zählpunkte geliefert haben als üblich, fallen weg, damit
// unvollständige Lieferungen das Modell nicht verfälschen.
func (s *speicher) historie(ctx context.Context, eegID uuid.UUID, ab time.Time) ([]Viertelstunde, error) {
	rows, err := s.db.Query(ctx, `
		SELECT er.ts,
		       COALESCE(SUM(er.wh_total) FILTER (WHERE mp.energierichtung = 'GENERATION'), 0) * 4,
		       COALESCE(SUM(er.wh_total) FILTER (WHERE mp.energierichtung = 'CONSUMPTION'), 0) * 4,
		       COUNT(*)
		  FROM energy_readings er
		  JOIN meter_points mp ON mp.id = er.meter_point_id
		 WHERE mp.eeg_id = $1 AND er.ts >= $2 AND er.quality <> 'L3'
		 GROUP BY er.ts
		 ORDER BY er.ts`, eegID, ab)
	if err != nil {
		return nil, fmt.Errorf("echtzeit historie: %w", err)
	}
	defer rows.Close()
	type zeile struct {
		v Viertelstunde
		n int
	}
	var alle []zeile
	for rows.Next() {
		var z zeile
		if err := rows.Scan(&z.v.Zeit, &z.v.Erzeugung, &z.v.Verbrauch, &z.n); err != nil {
			return nil, err
		}
		alle = append(alle, z)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return vollstaendigeTage(alle, func(z zeile) (time.Time, int) { return z.v.Zeit, z.n },
		func(z zeile) Viertelstunde { return z.v }), nil
}

// vollstaendigeTage behält Viertelstunden, an denen mindestens 90 % der an diesem
// Tag liefernden Zählpunkte dabei sind, und Tage, die mindestens 70 % des Höchstwerts
// der vorangegangenen 14 Tage erreichen.
func vollstaendigeTage[T any](alle []T, info func(T) (time.Time, int), wert func(T) Viertelstunde) []Viertelstunde {
	tagMax := map[string]int{}
	for _, z := range alle {
		t, n := info(z)
		k := t.In(Wien).Format("2006-01-02")
		if n > tagMax[k] {
			tagMax[k] = n
		}
	}
	tage := make([]string, 0, len(tagMax))
	for k := range tagMax {
		tage = append(tage, k)
	}
	sort.Strings(tage)
	gut := map[string]bool{}
	for i, k := range tage {
		ref := 0
		for j := i; j >= 0 && j > i-14; j-- {
			if tagMax[tage[j]] > ref {
				ref = tagMax[tage[j]]
			}
		}
		gut[k] = float64(tagMax[k]) >= 0.7*float64(ref)
	}
	var out []Viertelstunde
	for _, z := range alle {
		t, n := info(z)
		k := t.In(Wien).Format("2006-01-02")
		if gut[k] && float64(n) >= 0.9*float64(tagMax[k]) {
			out = append(out, wert(z))
		}
	}
	return out
}

func (s *speicher) wetterSpeichern(ctx context.Context, eegID uuid.UUID, werte []Wetter, quelle string) error {
	if len(werte) == 0 {
		return nil
	}
	zeiten := make([]time.Time, len(werte))
	str := make([]float64, len(werte))
	tmp := make([]float64, len(werte))
	for i, w := range werte {
		zeiten[i], str[i], tmp[i] = w.Zeit, w.Strahlung, w.Temperatur
	}
	_, err := s.db.Exec(ctx, `
		INSERT INTO echtzeit_wetter (eeg_id, zeit, strahlung, temperatur, quelle)
		SELECT $1, z, s, t, $5 FROM unnest($2::timestamptz[], $3::float8[], $4::float8[]) AS u(z, s, t)
		ON CONFLICT (eeg_id, zeit) DO UPDATE
		   SET strahlung = EXCLUDED.strahlung, temperatur = EXCLUDED.temperatur, quelle = EXCLUDED.quelle`,
		eegID, zeiten, str, tmp, quelle)
	if err != nil {
		return fmt.Errorf("echtzeit wetter speichern: %w", err)
	}
	return nil
}

func (s *speicher) wetterLoeschen(ctx context.Context, eegID uuid.UUID) error {
	_, err := s.db.Exec(ctx, `DELETE FROM echtzeit_wetter WHERE eeg_id = $1`, eegID)
	return err
}

func (s *speicher) wetter(ctx context.Context, eegID uuid.UUID, ab time.Time) ([]Wetter, error) {
	rows, err := s.db.Query(ctx, `SELECT zeit, strahlung, temperatur FROM echtzeit_wetter WHERE eeg_id = $1 AND zeit >= $2 ORDER BY zeit`, eegID, ab)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Wetter
	for rows.Next() {
		var w Wetter
		if err := rows.Scan(&w.Zeit, &w.Strahlung, &w.Temperatur); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// letztesArchiv: jüngster gespeicherter Archiv-Wert, nil wenn keiner.
func (s *speicher) wetterGrenzen(ctx context.Context, eegID uuid.UUID) (erstes, letztesArchiv *time.Time, err error) {
	err = s.db.QueryRow(ctx, `
		SELECT MIN(zeit), MAX(zeit) FILTER (WHERE quelle = 'archiv') FROM echtzeit_wetter WHERE eeg_id = $1`, eegID).
		Scan(&erstes, &letztesArchiv)
	return
}

func (s *speicher) wetterAbgerufen(ctx context.Context, eegID uuid.UUID) error {
	_, err := s.db.Exec(ctx, `UPDATE echtzeit_einstellungen SET wetter_abruf_am = now() WHERE eeg_id = $1`, eegID)
	return err
}

// prognoseSpeichern schreibt die Werte. Eine Viertelstunde, die schon begonnen hat,
// wird nicht mehr überschrieben: Was für sie zugesagt wurde, bleibt.
func (s *speicher) prognoseSpeichern(ctx context.Context, eegID uuid.UUID, quelle string, ps []Prognose) error {
	b := &pgx.Batch{}
	for _, p := range ps {
		b.Queue(`
			INSERT INTO echtzeit_prognose (eeg_id, intervall, erzeugung_kw, verbrauch_kw, mittel_kw, gesichert_90, gesichert_99, stuetzwerte, quelle, berechnet_am)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, now())
			ON CONFLICT (eeg_id, intervall) DO UPDATE
			   SET erzeugung_kw = EXCLUDED.erzeugung_kw, verbrauch_kw = EXCLUDED.verbrauch_kw, mittel_kw = EXCLUDED.mittel_kw,
			       gesichert_90 = EXCLUDED.gesichert_90, gesichert_99 = EXCLUDED.gesichert_99,
			       stuetzwerte = EXCLUDED.stuetzwerte, quelle = EXCLUDED.quelle, berechnet_am = now()
			 WHERE echtzeit_prognose.intervall > now()`,
			eegID, p.Intervall, p.Erzeugung, p.Verbrauch, p.Mittel, p.Gesichert90, p.Gesichert99, p.Stuetzwerte, quelle)
	}
	if err := s.db.SendBatch(ctx, b).Close(); err != nil {
		return fmt.Errorf("echtzeit prognose speichern: %w", err)
	}
	_, err := s.db.Exec(ctx, `DELETE FROM echtzeit_prognose WHERE eeg_id = $1 AND intervall < now() - interval '40 days'`, eegID)
	return err
}

// GespeichertePrognose ist eine Zeile aus echtzeit_prognose.
type GespeichertePrognose struct {
	Prognose
	BerechnetAm time.Time
}

func (s *speicher) prognose(ctx context.Context, q pgx.Tx, eegID uuid.UUID, von, bis time.Time) ([]GespeichertePrognose, error) {
	const sql = `
		SELECT intervall, erzeugung_kw, verbrauch_kw, mittel_kw, gesichert_90, gesichert_99, stuetzwerte, berechnet_am
		  FROM echtzeit_prognose WHERE eeg_id = $1 AND intervall >= $2 AND intervall < $3 ORDER BY intervall`
	var rows pgx.Rows
	var err error
	if q != nil {
		rows, err = q.Query(ctx, sql, eegID, von, bis)
	} else {
		rows, err = s.db.Query(ctx, sql, eegID, von, bis)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GespeichertePrognose
	for rows.Next() {
		var p GespeichertePrognose
		if err := rows.Scan(&p.Intervall, &p.Erzeugung, &p.Verbrauch, &p.Mittel, &p.Gesichert90, &p.Gesichert99, &p.Stuetzwerte, &p.BerechnetAm); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

const geraetSpalten = `g.id, g.eeg_id, g.member_id, g.name, g.pseudonym, g.wunsch_kw, g.created_at, g.letzter_abruf, g.letzte_meldung, e.gemeinschaft`

func scanGeraet(row pgx.Row) (Geraet, error) {
	var g Geraet
	err := row.Scan(&g.ID, &g.EEGID, &g.MemberID, &g.Name, &g.Pseudonym, &g.WunschKW, &g.CreatedAt, &g.LetzterAbruf, &g.LetzteMeldung, &g.Gemeinschaft)
	if errors.Is(err, pgx.ErrNoRows) {
		return g, ErrNichtGefunden
	}
	return g, err
}

func (s *speicher) geraetAnlegen(ctx context.Context, eegID, memberID uuid.UUID, name string, wunschKW float64) (Geraet, string, error) {
	token := NeuesToken()
	var id uuid.UUID
	err := s.db.QueryRow(ctx, `
		INSERT INTO echtzeit_geraete (eeg_id, member_id, name, pseudonym, token_hash, wunsch_kw)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		eegID, memberID, name, zufall(12), TokenHash(token), wunschKW).Scan(&id)
	if err != nil {
		return Geraet{}, "", fmt.Errorf("echtzeit gerät anlegen: %w", err)
	}
	g, err := s.geraet(ctx, id)
	return g, token, err
}

func (s *speicher) geraet(ctx context.Context, id uuid.UUID) (Geraet, error) {
	return scanGeraet(s.db.QueryRow(ctx, `
		SELECT `+geraetSpalten+` FROM echtzeit_geraete g JOIN echtzeit_einstellungen e ON e.eeg_id = g.eeg_id
		 WHERE g.id = $1 AND g.revoked_at IS NULL`, id))
}

// geraetPerToken findet ein aktives Gerät eines nicht ausgetretenen Mitglieds einer EEG, deren Funktion eingeschaltet ist.
func (s *speicher) geraetPerToken(ctx context.Context, token string) (Geraet, error) {
	return scanGeraet(s.db.QueryRow(ctx, `
		SELECT `+geraetSpalten+` FROM echtzeit_geraete g JOIN echtzeit_einstellungen e ON e.eeg_id = g.eeg_id
		 WHERE g.token_hash = $1 AND g.revoked_at IS NULL AND e.enabled
		   AND EXISTS (SELECT 1 FROM members m WHERE m.id = g.member_id AND m.status <> 'INACTIVE')`, TokenHash(token)))
}

func (s *speicher) geraete(ctx context.Context, eegID uuid.UUID, memberID *uuid.UUID) ([]Geraet, error) {
	rows, err := s.db.Query(ctx, `
		SELECT `+geraetSpalten+` FROM echtzeit_geraete g JOIN echtzeit_einstellungen e ON e.eeg_id = g.eeg_id
		 WHERE g.eeg_id = $1 AND g.revoked_at IS NULL AND ($2::uuid IS NULL OR g.member_id = $2)
		 ORDER BY g.created_at`, eegID, memberID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Geraet
	for rows.Next() {
		g, err := scanGeraet(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// geraetSperren beendet ein Gerät. memberID nil = Verwaltung (jedes Gerät der EEG).
func (s *speicher) geraetSperren(ctx context.Context, eegID uuid.UUID, memberID *uuid.UUID, id uuid.UUID) error {
	tag, err := s.db.Exec(ctx, `
		UPDATE echtzeit_geraete SET revoked_at = now()
		 WHERE id = $1 AND eeg_id = $2 AND revoked_at IS NULL AND ($3::uuid IS NULL OR member_id = $3)`, id, eegID, memberID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNichtGefunden
	}
	return nil
}

func (s *speicher) abrufMerken(ctx context.Context, id uuid.UUID) {
	_, _ = s.db.Exec(ctx, `UPDATE echtzeit_geraete SET letzter_abruf = now() WHERE id = $1`, id)
}

// liveSpeichern hält den Stand der laufenden Viertelstunde fest: eWh ersetzt den
// bisherigen Wert, pW wird gemittelt.
func (s *speicher) liveSpeichern(ctx context.Context, id uuid.UUID, intervall time.Time, eWh, pW *float64) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO echtzeit_live (geraet_id, intervall, e_wh, p_w_summe, meldungen)
		VALUES ($1, $2, $3, COALESCE($4, 0), CASE WHEN $4::float8 IS NULL THEN 0 ELSE 1 END)
		ON CONFLICT (geraet_id, intervall) DO UPDATE
		   SET e_wh = COALESCE(EXCLUDED.e_wh, echtzeit_live.e_wh),
		       p_w_summe = echtzeit_live.p_w_summe + EXCLUDED.p_w_summe,
		       meldungen = echtzeit_live.meldungen + EXCLUDED.meldungen,
		       updated_at = now()`, id, intervall, eWh, pW)
	if err != nil {
		return fmt.Errorf("echtzeit live speichern: %w", err)
	}
	_, _ = s.db.Exec(ctx, `UPDATE echtzeit_geraete SET letzte_meldung = now() WHERE id = $1`, id)
	_, _ = s.db.Exec(ctx, `DELETE FROM echtzeit_live WHERE geraet_id = $1 AND intervall < now() - interval '90 days'`, id)
	return nil
}
