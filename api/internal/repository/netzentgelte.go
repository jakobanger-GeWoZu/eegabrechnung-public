package repository

// Netzentgelte aus der gemeinsamen Datenquelle (Migration 20261202090000): geladener
// Stand, Auswahl je EEG und Entscheidungen der EEG zu Vorschlägen.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/lutzerb/eegabrechnung/internal/netzentgelte"
)

// NetzStand ist der zuletzt geladene Inhalt der Datenquelle.
type NetzStand struct {
	URL        string
	Version    string
	Daten      *netzentgelte.Stand // nil = noch nie erfolgreich geladen
	GeladenAm  *time.Time
	VersuchtAm *time.Time
	Fehler     string
}

func (r *KostenvergleichRepository) GetNetzStand(ctx context.Context) (NetzStand, error) {
	var s NetzStand
	var raw []byte
	err := r.db.QueryRow(ctx, `SELECT url, version, daten, geladen_am, versucht_am, fehler FROM netzentgelte_stand WHERE id = 1`).
		Scan(&s.URL, &s.Version, &raw, &s.GeladenAm, &s.VersuchtAm, &s.Fehler)
	if errors.Is(err, pgx.ErrNoRows) {
		return NetzStand{}, nil
	}
	if err != nil {
		return NetzStand{}, fmt.Errorf("get netzentgelte_stand: %w", err)
	}
	if len(raw) > 0 {
		var d netzentgelte.Stand
		if err := json.Unmarshal(raw, &d); err != nil {
			return NetzStand{}, fmt.Errorf("decode netzentgelte_stand: %w", err)
		}
		s.Daten = &d
	}
	return s, nil
}

// SetNetzStandGeladen speichert einen erfolgreich geladenen Stand.
func (r *KostenvergleichRepository) SetNetzStandGeladen(ctx context.Context, url string, d netzentgelte.Stand) error {
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(ctx, `INSERT INTO netzentgelte_stand (id, url, version, daten, geladen_am, versucht_am, fehler)
		VALUES (1, $1, $2, $3::jsonb, now(), now(), '')
		ON CONFLICT (id) DO UPDATE SET url = EXCLUDED.url, version = EXCLUDED.version, daten = EXCLUDED.daten,
			geladen_am = now(), versucht_am = now(), fehler = ''`, url, d.Index.Version, raw)
	return err
}

// SetNetzStandFehler vermerkt einen gescheiterten Abruf; der letzte gute Stand bleibt.
func (r *KostenvergleichRepository) SetNetzStandFehler(ctx context.Context, url, fehler string) error {
	if len(fehler) > 500 {
		fehler = fehler[:500]
	}
	_, err := r.db.Exec(ctx, `INSERT INTO netzentgelte_stand (id, url, versucht_am, fehler) VALUES (1, $1, now(), $2)
		ON CONFLICT (id) DO UPDATE SET url = EXCLUDED.url, versucht_am = now(), fehler = EXCLUDED.fehler`, url, fehler)
	return err
}

func (r *KostenvergleichRepository) GetNetzAuswahl(ctx context.Context, eegID uuid.UUID) (netzentgelte.Auswahl, error) {
	var a netzentgelte.Auswahl
	err := r.db.QueryRow(ctx, `SELECT kostenvergleich_netzbereich, kostenvergleich_netzebene, kostenvergleich_netz_tarifart
		FROM eegs WHERE id = $1`, eegID).Scan(&a.Netzbereich, &a.Netzebene, &a.Tarifart)
	if err != nil {
		return a, fmt.Errorf("get netz auswahl: %w", err)
	}
	return a, nil
}

func (r *KostenvergleichRepository) SetNetzAuswahl(ctx context.Context, eegID uuid.UUID, a netzentgelte.Auswahl) error {
	_, err := r.db.Exec(ctx, `UPDATE eegs SET kostenvergleich_netzbereich = $2, kostenvergleich_netzebene = $3,
		kostenvergleich_netz_tarifart = $4 WHERE id = $1`, eegID, a.Netzbereich, a.Netzebene, a.Tarifart)
	return err
}

// NetzEntscheidung einer EEG zu einem Vorschlag.
type NetzEntscheidung struct {
	Fingerprint  string    `json:"fingerprint"`
	GueltigAb    string    `json:"gueltig_ab"`
	Entscheidung string    `json:"entscheidung"` // uebernommen | eigene | spaeter
	SpaeterBis   *string   `json:"spaeter_bis,omitempty"`
	Von          string    `json:"von"` // E-Mail der Person ('' = gelöscht)
	Am           time.Time `json:"am"`
}

// ListNetzEntscheidungen liefert alle Entscheidungen der EEG, neueste zuerst.
func (r *KostenvergleichRepository) ListNetzEntscheidungen(ctx context.Context, eegID uuid.UUID) ([]NetzEntscheidung, error) {
	rows, err := r.db.Query(ctx, `SELECT e.fingerprint, to_char(e.gueltig_ab, 'YYYY-MM-DD'), e.entscheidung,
			to_char(e.spaeter_bis, 'YYYY-MM-DD'), COALESCE(u.email, ''), e.am
		  FROM kostenvergleich_netz_entscheidungen e LEFT JOIN users u ON u.id = e.user_id
		 WHERE e.eeg_id = $1 ORDER BY e.am DESC`, eegID)
	if err != nil {
		return nil, fmt.Errorf("list netz entscheidungen: %w", err)
	}
	defer rows.Close()
	out := []NetzEntscheidung{}
	for rows.Next() {
		var e NetzEntscheidung
		if err := rows.Scan(&e.Fingerprint, &e.GueltigAb, &e.Entscheidung, &e.SpaeterBis, &e.Von, &e.Am); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// SetNetzEntscheidung speichert die Entscheidung (ersetzt eine frühere zum selben Vorschlag).
func (r *KostenvergleichRepository) SetNetzEntscheidung(ctx context.Context, eegID uuid.UUID, fingerprint, gueltigAb, entscheidung string,
	spaeterBis *string, userID *uuid.UUID) error {
	_, err := r.db.Exec(ctx, `INSERT INTO kostenvergleich_netz_entscheidungen (eeg_id, fingerprint, gueltig_ab, entscheidung, spaeter_bis, user_id, am)
		VALUES ($1, $2, $3::date, $4, $5::date, $6, now())
		ON CONFLICT (eeg_id, fingerprint) DO UPDATE SET entscheidung = EXCLUDED.entscheidung, spaeter_bis = EXCLUDED.spaeter_bis,
			user_id = EXCLUDED.user_id, am = now()`, eegID, fingerprint, gueltigAb, entscheidung, spaeterBis, userID)
	if err != nil {
		return fmt.Errorf("set netz entscheidung: %w", err)
	}
	return nil
}

// NetzWerte sind die Werte, die „Übernehmen“ in eine bestehende Zeile schreibt.
// Abgaben (nil) bleiben unverändert, wenn die Datenquelle für den Tag keinen Wert nennt.
type NetzWerte struct {
	Arbeit, Verlust, Fix  float64
	Reduktion             *float64
	ElAbgabe              *float64
	ElAbgabeNichtHaushalt float64 // nur mit ElAbgabe geschrieben; 0 = gleicher Satz für alle
	Foerderbeitrag        *float64
	Foerderpauschale      *float64
	Herkunft              string
}

// SetNetzWerte ersetzt nur Netzwerte und Abgaben einer bestehenden Zeile (Übernahme aus der Datenquelle).
func (r *KostenvergleichRepository) SetNetzWerte(ctx context.Context, id uuid.UUID, w NetzWerte) error {
	_, err := r.db.Exec(ctx, `UPDATE kostenvergleich_tarife SET netz_arbeit_ct_kwh = $2, netz_verlust_ct_kwh = $3,
		netz_fix_eur_jahr = $4, netz_reduktion_pct = $5, netz_quelle = $6,
		elektrizitaetsabgabe_ct_kwh = COALESCE($7, elektrizitaetsabgabe_ct_kwh),
		elektrizitaetsabgabe_nicht_haushalt_ct_kwh = CASE WHEN $7::numeric IS NULL THEN elektrizitaetsabgabe_nicht_haushalt_ct_kwh ELSE $10 END,
		foerderbeitrag_ct_kwh = COALESCE($8, foerderbeitrag_ct_kwh),
		foerderpauschale_eur_jahr = COALESCE($9, foerderpauschale_eur_jahr), updated_at = now() WHERE id = $1`,
		id, w.Arbeit, w.Verlust, w.Fix, w.Reduktion, w.Herkunft, w.ElAbgabe, w.Foerderbeitrag, w.Foerderpauschale, w.ElAbgabeNichtHaushalt)
	if err != nil {
		return fmt.Errorf("set netz werte: %w", err)
	}
	return nil
}

// ListNetzAuswahlWeitere: Netzebene und Tarifart der weiteren Netzbereiche einer EEG.
func (r *KostenvergleichRepository) ListNetzAuswahlWeitere(ctx context.Context, eegID uuid.UUID) (map[string]netzentgelte.Auswahl, error) {
	rows, err := r.db.Query(ctx, `SELECT netzbereich, netzebene, tarifart FROM kostenvergleich_netz_auswahl WHERE eeg_id = $1`, eegID)
	if err != nil {
		return nil, fmt.Errorf("list netz auswahl: %w", err)
	}
	defer rows.Close()
	out := map[string]netzentgelte.Auswahl{}
	for rows.Next() {
		var a netzentgelte.Auswahl
		if err := rows.Scan(&a.Netzbereich, &a.Netzebene, &a.Tarifart); err != nil {
			return nil, err
		}
		out[a.Netzbereich] = a
	}
	return out, rows.Err()
}

// SetNetzAuswahlWeitere speichert Netzebene und Tarifart eines weiteren Netzbereichs.
func (r *KostenvergleichRepository) SetNetzAuswahlWeitere(ctx context.Context, eegID uuid.UUID, a netzentgelte.Auswahl) error {
	_, err := r.db.Exec(ctx, `INSERT INTO kostenvergleich_netz_auswahl (eeg_id, netzbereich, netzebene, tarifart)
		VALUES ($1, $2, $3, $4) ON CONFLICT (eeg_id, netzbereich) DO UPDATE SET netzebene = EXCLUDED.netzebene, tarifart = EXCLUDED.tarifart`,
		eegID, a.Netzbereich, a.Netzebene, a.Tarifart)
	if err != nil {
		return fmt.Errorf("set netz auswahl: %w", err)
	}
	return nil
}

// EEGNetzbetreiber: Netzbetreiber-Kennungen (Zählpunktnummer Stellen 1–8) der aktiven
// Zählpunkte einer EEG mit Anzahl und der häufigsten PLZ (Zählpunkt, sonst Mitglied).
type EEGNetzbetreiber struct {
	Kennung string
	Anzahl  int
	PLZ     string
}

func (r *KostenvergleichRepository) ListEEGNetzbetreiber(ctx context.Context, eegID uuid.UUID) ([]EEGNetzbetreiber, error) {
	rows, err := r.db.Query(ctx, `
		SELECT upper(left(mp.zaehlpunkt, 8)) AS nb, count(*)::int,
		       COALESCE(mode() WITHIN GROUP (ORDER BY COALESCE(NULLIF(mp.plz, ''), m.plz, '')), '')
		  FROM meter_points mp JOIN members m ON m.id = mp.member_id
		 WHERE m.eeg_id = $1 AND mp.abgemeldet_am IS NULL AND upper(left(mp.zaehlpunkt, 8)) ~ '^AT[0-9]{6}$'
		 GROUP BY 1 ORDER BY 2 DESC, 1`, eegID)
	if err != nil {
		return nil, fmt.Errorf("eeg netzbetreiber: %w", err)
	}
	defer rows.Close()
	out := []EEGNetzbetreiber{}
	for rows.Next() {
		var n EEGNetzbetreiber
		if err := rows.Scan(&n.Kennung, &n.Anzahl, &n.PLZ); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// NetzbetreiberZuordnung: von der Organisation festgelegte Netzbereiche je Kennung.
func (r *KostenvergleichRepository) NetzbetreiberZuordnung(ctx context.Context, orgID uuid.UUID) (map[string]string, error) {
	rows, err := r.db.Query(ctx, `SELECT netzbetreiber, netzbereich FROM netzbetreiber_netzbereich WHERE organization_id = $1`, orgID)
	if err != nil {
		return nil, fmt.Errorf("netzbetreiber zuordnung: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, b string
		if err := rows.Scan(&k, &b); err != nil {
			return nil, err
		}
		out[k] = b
	}
	return out, rows.Err()
}

// SetNetzbetreiberZuordnung legt den Netzbereich einer Kennung fest ("" = Zuordnung entfernen).
func (r *KostenvergleichRepository) SetNetzbetreiberZuordnung(ctx context.Context, orgID uuid.UUID, kennung, netzbereich string, userID *uuid.UUID) error {
	var err error
	if netzbereich == "" {
		_, err = r.db.Exec(ctx, `DELETE FROM netzbetreiber_netzbereich WHERE organization_id = $1 AND netzbetreiber = $2`, orgID, kennung)
	} else {
		_, err = r.db.Exec(ctx, `INSERT INTO netzbetreiber_netzbereich (organization_id, netzbetreiber, netzbereich, user_id)
			VALUES ($1, $2, $3, $4) ON CONFLICT (organization_id, netzbetreiber) DO UPDATE
			SET netzbereich = EXCLUDED.netzbereich, user_id = EXCLUDED.user_id, am = now()`, orgID, kennung, netzbereich, userID)
	}
	if err != nil {
		return fmt.Errorf("set netzbetreiber zuordnung: %w", err)
	}
	return nil
}

// ZPNetz: aktiver Zählpunkt mit eigener Netzebene/Tarifart (nil/” = Vorgabe).
type ZPNetz struct {
	MeterPointID uuid.UUID `json:"meter_point_id"`
	MemberID     uuid.UUID `json:"member_id"`
	Zaehlpunkt   string    `json:"zaehlpunkt"`
	Anlagenname  string    `json:"anlagenname"`
	Richtung     string    `json:"energierichtung"`
	PLZ          string    `json:"-"`
	Netzebene    *int      `json:"netzebene"`
	Tarifart     string    `json:"tarifart"`
}

// ListZaehlpunkteNetz: aktive Zählpunkte einer EEG (memberID != nil: nur eines Mitglieds),
// sortiert nach Mitglied und Zählpunkt.
func (r *KostenvergleichRepository) ListZaehlpunkteNetz(ctx context.Context, eegID uuid.UUID, memberID *uuid.UUID) ([]ZPNetz, error) {
	rows, err := r.db.Query(ctx, `
		SELECT mp.id, mp.member_id, mp.zaehlpunkt, mp.anlagenname, mp.energierichtung,
		       COALESCE(NULLIF(mp.plz, ''), m.plz, ''), kz.netzebene, COALESCE(kz.tarifart, '')
		  FROM meter_points mp JOIN members m ON m.id = mp.member_id
		  LEFT JOIN kostenvergleich_zaehlpunkt kz ON kz.meter_point_id = mp.id
		 WHERE m.eeg_id = $1 AND mp.abgemeldet_am IS NULL AND ($2::uuid IS NULL OR mp.member_id = $2)
		 ORDER BY mp.member_id, mp.zaehlpunkt`, eegID, memberID)
	if err != nil {
		return nil, fmt.Errorf("list zaehlpunkte netz: %w", err)
	}
	defer rows.Close()
	out := []ZPNetz{}
	for rows.Next() {
		var z ZPNetz
		if err := rows.Scan(&z.MeterPointID, &z.MemberID, &z.Zaehlpunkt, &z.Anlagenname, &z.Richtung, &z.PLZ, &z.Netzebene, &z.Tarifart); err != nil {
			return nil, err
		}
		out = append(out, z)
	}
	return out, rows.Err()
}

// SetZaehlpunktNetz speichert Netzebene/Tarifart eines Zählpunkts (nil und ” = Vorgabe, Zeile wird entfernt).
func (r *KostenvergleichRepository) SetZaehlpunktNetz(ctx context.Context, meterPointID uuid.UUID, netzebene *int, tarifart string, userID *uuid.UUID) error {
	var err error
	if netzebene == nil && tarifart == "" {
		_, err = r.db.Exec(ctx, `DELETE FROM kostenvergleich_zaehlpunkt WHERE meter_point_id = $1`, meterPointID)
	} else {
		_, err = r.db.Exec(ctx, `INSERT INTO kostenvergleich_zaehlpunkt (meter_point_id, netzebene, tarifart, user_id)
			VALUES ($1, $2, $3, $4) ON CONFLICT (meter_point_id) DO UPDATE
			SET netzebene = EXCLUDED.netzebene, tarifart = EXCLUDED.tarifart, user_id = EXCLUDED.user_id, am = now()`,
			meterPointID, netzebene, tarifart, userID)
	}
	if err != nil {
		return fmt.Errorf("set zaehlpunkt netz: %w", err)
	}
	return nil
}
