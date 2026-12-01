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

// SetNetzWerte ersetzt nur die Netzwerte einer bestehenden Zeile (Übernahme aus der Datenquelle).
func (r *KostenvergleichRepository) SetNetzWerte(ctx context.Context, id uuid.UUID, arbeit, verlust, fix float64, reduktion *float64, herkunft string) error {
	_, err := r.db.Exec(ctx, `UPDATE kostenvergleich_tarife SET netz_arbeit_ct_kwh = $2, netz_verlust_ct_kwh = $3,
		netz_fix_eur_jahr = $4, netz_reduktion_pct = $5, netz_quelle = $6, updated_at = now() WHERE id = $1`,
		id, arbeit, verlust, fix, reduktion, herkunft)
	if err != nil {
		return fmt.Errorf("set netz werte: %w", err)
	}
	return nil
}
