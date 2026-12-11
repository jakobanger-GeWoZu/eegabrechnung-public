package repository

// Abfragen für den Kostenvergleich mit und ohne EEG (Migration 20261201120000).
// Eigene Tabellen und Spalten, nicht Teil des EEG-Scans und nicht im Backup.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lutzerb/eegabrechnung/internal/kostenvergleich"
)

type KostenvergleichRepository struct {
	db *pgxpool.Pool
}

func NewKostenvergleichRepository(db *pgxpool.Pool) *KostenvergleichRepository {
	return &KostenvergleichRepository{db: db}
}

// KVTarifZeile ist eine Zeile Referenzwerte einer EEG.
type KVTarifZeile struct {
	ID            uuid.UUID `json:"id"`
	EegID         uuid.UUID `json:"eeg_id"`
	Netzbetreiber string    `json:"netzbetreiber"`
	Netzbereich   string    `json:"netzbereich"` // '' = alle bzw. Hauptnetzbereich
	// Netzebene/Tarifart: 0/'' = Vorgabe des Netzbereichs; sonst nur für Zählpunkte mit genau
	// dieser Netzebene und Tarifart (Netzebene je Zählpunkt).
	Netzebene     int                   `json:"netzebene"`
	Tarifart      string                `json:"tarifart"`
	GueltigAb     string                `json:"gueltig_ab"` // YYYY-MM-DD
	Quelle        string                `json:"quelle"`     // econtrol | manuell | netzentgelte
	PLZ           string                `json:"plz"`
	LieferantName string                `json:"lieferant_name"`
	ProduktName   string                `json:"produkt_name"`
	Tarif         kostenvergleich.Tarif `json:"tarif"`
	// NetzReduktionPct: EEG-Ermäßigung auf den Netz-Arbeitspreis ab dieser Zeile
	// (nil = Regel aus den Einstellungen bzw. aus dem Gemeinschaftstyp).
	NetzReduktionPct *float64 `json:"netz_reduktion_pct"`
	// NetzQuelle: Herkunft der Netzwerte, z. B. „netzentgelte-at 1a2b3c, Entwurf“ ('' = wie quelle).
	NetzQuelle  string     `json:"netz_quelle"`
	AbgerufenAm *time.Time `json:"abgerufen_am,omitempty"`
	// Testumgebung: Werte aus der Testumgebung des E-Control-Tarifkalkulators (laut Rohdaten).
	Testumgebung bool            `json:"testumgebung"`
	Rohdaten     json.RawMessage `json:"-"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

const kvTarifCols = `id, eeg_id, netzbetreiber, to_char(gueltig_ab, 'YYYY-MM-DD'), quelle, plz, lieferant_name, produkt_name,
	lieferant_ct_kwh, lieferant_grund_eur_jahr, netz_arbeit_ct_kwh, netz_verlust_ct_kwh, netz_fix_eur_jahr,
	elektrizitaetsabgabe_ct_kwh, foerderbeitrag_ct_kwh, foerderpauschale_eur_jahr, sonstige_abgaben_pct, ust_pct,
	einspeise_ct_kwh, weitere_abgaben_ct_kwh, weitere_abgaben_eur_jahr, markt_min_ct_kwh, markt_min_grund_eur_jahr,
	markt_avg_ct_kwh, markt_avg_grund_eur_jahr, markt_einspeise_max_ct_kwh, markt_einspeise_avg_ct_kwh, abgerufen_am, updated_at, netz_reduktion_pct, netz_quelle, netzbereich, netzebene, tarifart,
	elektrizitaetsabgabe_nicht_haushalt_ct_kwh, COALESCE(quelle = 'econtrol' AND rohdaten->>'testumgebung' = 'true', false)`

func scanKVTarif(row pgx.Row) (KVTarifZeile, error) {
	var z KVTarifZeile
	t := &z.Tarif
	err := row.Scan(&z.ID, &z.EegID, &z.Netzbetreiber, &z.GueltigAb, &z.Quelle, &z.PLZ, &z.LieferantName, &z.ProduktName,
		&t.LieferantCtKwh, &t.LieferantGrundEur, &t.NetzArbeitCtKwh, &t.NetzVerlustCtKwh, &t.NetzFixEurJahr,
		&t.ElAbgabeCtKwh, &t.FoerderbeitragCtKwh, &t.FoerderpauschaleEur, &t.SonstigeAbgabenPct, &t.UStPct,
		&t.EinspeiseCtKwh, &t.WeitereCtKwh, &t.WeitereEurJahr, &t.MarktMinCtKwh, &t.MarktMinGrundEur,
		&t.MarktAvgCtKwh, &t.MarktAvgGrundEur, &t.MarktEinspMaxCtKwh, &t.MarktEinspAvgCtKwh, &z.AbgerufenAm, &z.UpdatedAt, &z.NetzReduktionPct, &z.NetzQuelle, &z.Netzbereich, &z.Netzebene, &z.Tarifart,
		&t.ElAbgabeNichtHaushaltCtKwh, &z.Testumgebung)
	return z, err
}

// ListTarife liefert alle Referenzwerte der EEG, neueste zuerst.
func (r *KostenvergleichRepository) ListTarife(ctx context.Context, eegID uuid.UUID) ([]KVTarifZeile, error) {
	rows, err := r.db.Query(ctx, `SELECT `+kvTarifCols+` FROM kostenvergleich_tarife WHERE eeg_id = $1
		ORDER BY gueltig_ab DESC, netzbereich, netzebene, tarifart, netzbetreiber`, eegID)
	if err != nil {
		return nil, fmt.Errorf("list kostenvergleich_tarife: %w", err)
	}
	defer rows.Close()
	out := []KVTarifZeile{}
	for rows.Next() {
		z, err := scanKVTarif(rows)
		if err != nil {
			return nil, fmt.Errorf("scan kostenvergleich_tarife: %w", err)
		}
		out = append(out, z)
	}
	return out, rows.Err()
}

// UpsertTarif speichert eine Zeile; dieselbe (EEG, Netzbetreiber, Netzbereich, Netzebene, Tarifart, gültig ab) wird überschrieben.
func (r *KostenvergleichRepository) UpsertTarif(ctx context.Context, z KVTarifZeile) (KVTarifZeile, error) {
	t := z.Tarif
	var raw any
	if len(z.Rohdaten) > 0 {
		raw = []byte(z.Rohdaten)
	}
	row := r.db.QueryRow(ctx, `
		INSERT INTO kostenvergleich_tarife (eeg_id, netzbetreiber, gueltig_ab, quelle, plz, lieferant_name, produkt_name,
			lieferant_ct_kwh, lieferant_grund_eur_jahr, netz_arbeit_ct_kwh, netz_verlust_ct_kwh, netz_fix_eur_jahr,
			elektrizitaetsabgabe_ct_kwh, foerderbeitrag_ct_kwh, foerderpauschale_eur_jahr, sonstige_abgaben_pct, ust_pct,
			einspeise_ct_kwh, weitere_abgaben_ct_kwh, weitere_abgaben_eur_jahr, abgerufen_am, rohdaten,
			markt_min_ct_kwh, markt_min_grund_eur_jahr, markt_avg_ct_kwh, markt_avg_grund_eur_jahr,
			markt_einspeise_max_ct_kwh, markt_einspeise_avg_ct_kwh, netz_reduktion_pct, netz_quelle, netzbereich, netzebene, tarifart,
			elektrizitaetsabgabe_nicht_haushalt_ct_kwh)
		VALUES ($1,$2,$3::date,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22::jsonb,$23,$24,$25,$26,$27,$28,$29,$30,$31,$32,$33,$34)
		ON CONFLICT (eeg_id, netzbetreiber, netzbereich, netzebene, tarifart, gueltig_ab) DO UPDATE SET
			quelle = EXCLUDED.quelle, plz = EXCLUDED.plz, lieferant_name = EXCLUDED.lieferant_name,
			produkt_name = EXCLUDED.produkt_name, lieferant_ct_kwh = EXCLUDED.lieferant_ct_kwh,
			lieferant_grund_eur_jahr = EXCLUDED.lieferant_grund_eur_jahr, netz_arbeit_ct_kwh = EXCLUDED.netz_arbeit_ct_kwh,
			netz_verlust_ct_kwh = EXCLUDED.netz_verlust_ct_kwh, netz_fix_eur_jahr = EXCLUDED.netz_fix_eur_jahr,
			elektrizitaetsabgabe_ct_kwh = EXCLUDED.elektrizitaetsabgabe_ct_kwh, foerderbeitrag_ct_kwh = EXCLUDED.foerderbeitrag_ct_kwh,
			elektrizitaetsabgabe_nicht_haushalt_ct_kwh = EXCLUDED.elektrizitaetsabgabe_nicht_haushalt_ct_kwh,
			foerderpauschale_eur_jahr = EXCLUDED.foerderpauschale_eur_jahr, sonstige_abgaben_pct = EXCLUDED.sonstige_abgaben_pct,
			ust_pct = EXCLUDED.ust_pct, einspeise_ct_kwh = EXCLUDED.einspeise_ct_kwh,
			weitere_abgaben_ct_kwh = EXCLUDED.weitere_abgaben_ct_kwh, weitere_abgaben_eur_jahr = EXCLUDED.weitere_abgaben_eur_jahr, abgerufen_am = EXCLUDED.abgerufen_am,
			markt_min_ct_kwh = EXCLUDED.markt_min_ct_kwh, markt_min_grund_eur_jahr = EXCLUDED.markt_min_grund_eur_jahr,
			markt_avg_ct_kwh = EXCLUDED.markt_avg_ct_kwh, markt_avg_grund_eur_jahr = EXCLUDED.markt_avg_grund_eur_jahr,
			markt_einspeise_max_ct_kwh = EXCLUDED.markt_einspeise_max_ct_kwh, markt_einspeise_avg_ct_kwh = EXCLUDED.markt_einspeise_avg_ct_kwh,
			netz_reduktion_pct = EXCLUDED.netz_reduktion_pct, netz_quelle = EXCLUDED.netz_quelle,
			rohdaten = EXCLUDED.rohdaten, updated_at = now()
		RETURNING `+kvTarifCols,
		z.EegID, z.Netzbetreiber, z.GueltigAb, z.Quelle, z.PLZ, z.LieferantName, z.ProduktName,
		t.LieferantCtKwh, t.LieferantGrundEur, t.NetzArbeitCtKwh, t.NetzVerlustCtKwh, t.NetzFixEurJahr,
		t.ElAbgabeCtKwh, t.FoerderbeitragCtKwh, t.FoerderpauschaleEur, t.SonstigeAbgabenPct, t.UStPct,
		t.EinspeiseCtKwh, t.WeitereCtKwh, t.WeitereEurJahr, z.AbgerufenAm, raw,
		t.MarktMinCtKwh, t.MarktMinGrundEur, t.MarktAvgCtKwh, t.MarktAvgGrundEur, t.MarktEinspMaxCtKwh, t.MarktEinspAvgCtKwh,
		z.NetzReduktionPct, z.NetzQuelle, z.Netzbereich, z.Netzebene, z.Tarifart, t.ElAbgabeNichtHaushaltCtKwh)
	out, err := scanKVTarif(row)
	if err != nil {
		return KVTarifZeile{}, fmt.Errorf("upsert kostenvergleich_tarife: %w", err)
	}
	return out, nil
}

// DeleteTarif löscht eine Zeile der EEG. false, wenn es sie nicht gibt.
func (r *KostenvergleichRepository) DeleteTarif(ctx context.Context, eegID, id uuid.UUID) (bool, error) {
	tag, err := r.db.Exec(ctx, `DELETE FROM kostenvergleich_tarife WHERE eeg_id = $1 AND id = $2`, eegID, id)
	if err != nil {
		return false, fmt.Errorf("delete kostenvergleich_tarife: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// KVMitglied ist der Vertrag des Mitglieds (netto). nil = Richtwert der EEG.
type KVMitglied struct {
	LieferantName     string     `json:"lieferant_name"`
	ProduktName       string     `json:"produkt_name"`
	LieferantCtKwh    *float64   `json:"lieferant_ct_kwh"`
	LieferantGrundEur *float64   `json:"lieferant_grund_eur_jahr"`
	EinspeiseCtKwh    *float64   `json:"einspeise_ct_kwh"`
	GeaendertVon      string     `json:"geaendert_von"`
	UpdatedAt         *time.Time `json:"updated_at,omitempty"`
}

// GetMitglied liefert den Vertrag; ohne Zeile einen leeren Vertrag.
func (r *KostenvergleichRepository) GetMitglied(ctx context.Context, memberID uuid.UUID) (KVMitglied, error) {
	var m KVMitglied
	var upd time.Time
	err := r.db.QueryRow(ctx, `SELECT lieferant_name, produkt_name, lieferant_ct_kwh, lieferant_grund_eur_jahr,
		einspeise_ct_kwh, geaendert_von, updated_at FROM kostenvergleich_mitglied WHERE member_id = $1`, memberID).
		Scan(&m.LieferantName, &m.ProduktName, &m.LieferantCtKwh, &m.LieferantGrundEur, &m.EinspeiseCtKwh, &m.GeaendertVon, &upd)
	if errors.Is(err, pgx.ErrNoRows) {
		return KVMitglied{}, nil
	}
	if err != nil {
		return KVMitglied{}, fmt.Errorf("get kostenvergleich_mitglied: %w", err)
	}
	m.UpdatedAt = &upd
	return m, nil
}

// SetMitglied speichert den Vertrag des Mitglieds.
func (r *KostenvergleichRepository) SetMitglied(ctx context.Context, memberID uuid.UUID, m KVMitglied) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO kostenvergleich_mitglied (member_id, lieferant_name, produkt_name, lieferant_ct_kwh,
			lieferant_grund_eur_jahr, einspeise_ct_kwh, geaendert_von, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,now())
		ON CONFLICT (member_id) DO UPDATE SET lieferant_name = EXCLUDED.lieferant_name,
			produkt_name = EXCLUDED.produkt_name, lieferant_ct_kwh = EXCLUDED.lieferant_ct_kwh,
			lieferant_grund_eur_jahr = EXCLUDED.lieferant_grund_eur_jahr, einspeise_ct_kwh = EXCLUDED.einspeise_ct_kwh,
			geaendert_von = EXCLUDED.geaendert_von, updated_at = now()`,
		memberID, m.LieferantName, m.ProduktName, m.LieferantCtKwh, m.LieferantGrundEur, m.EinspeiseCtKwh, m.GeaendertVon)
	if err != nil {
		return fmt.Errorf("set kostenvergleich_mitglied: %w", err)
	}
	return nil
}

// KVEinstellungen der EEG. nil = aus Gemeinschaftstyp/ECType abgeleitet.
type KVEinstellungen struct {
	PortalEnabled         bool     `json:"portal_enabled"`
	NetzReduktionPct      *float64 `json:"netz_reduktion_pct"`
	ElAbgabeBefreit       *bool    `json:"elektrizitaetsabgabe_befreit"`
	FoerderbeitragBefreit *bool    `json:"foerderbeitrag_befreit"`
}

func (r *KostenvergleichRepository) GetEinstellungen(ctx context.Context, eegID uuid.UUID) (KVEinstellungen, error) {
	var e KVEinstellungen
	err := r.db.QueryRow(ctx, `SELECT kostenvergleich_portal_enabled, kostenvergleich_netz_reduktion_pct,
		kostenvergleich_elabgabe_befreit, kostenvergleich_foerderbeitrag_befreit FROM eegs WHERE id = $1`, eegID).
		Scan(&e.PortalEnabled, &e.NetzReduktionPct, &e.ElAbgabeBefreit, &e.FoerderbeitragBefreit)
	if err != nil {
		return KVEinstellungen{}, fmt.Errorf("get kostenvergleich settings: %w", err)
	}
	return e, nil
}

func (r *KostenvergleichRepository) SetEinstellungen(ctx context.Context, eegID uuid.UUID, e KVEinstellungen) error {
	_, err := r.db.Exec(ctx, `UPDATE eegs SET kostenvergleich_portal_enabled = $2, kostenvergleich_netz_reduktion_pct = $3,
		kostenvergleich_elabgabe_befreit = $4, kostenvergleich_foerderbeitrag_befreit = $5 WHERE id = $1`,
		eegID, e.PortalEnabled, e.NetzReduktionPct, e.ElAbgabeBefreit, e.FoerderbeitragBefreit)
	if err != nil {
		return fmt.Errorf("set kostenvergleich settings: %w", err)
	}
	return nil
}

// ZaehleEControlAbruf zählt einen Abruf der E-Control-Schnittstelle einer Organisation.
func (r *KostenvergleichRepository) ZaehleEControlAbruf(ctx context.Context, orgID uuid.UUID, monat string) error {
	_, err := r.db.Exec(ctx, `INSERT INTO kostenvergleich_econtrol_abrufe (organization_id, monat, anzahl) VALUES ($1, $2, 1)
		ON CONFLICT (organization_id, monat) DO UPDATE SET anzahl = kostenvergleich_econtrol_abrufe.anzahl + 1`, orgID, monat)
	return err
}

// KVAbrufMonat ist die Zahl der Abrufe eines Monats.
type KVAbrufMonat struct {
	Monat  string `json:"monat"`
	Anzahl int    `json:"anzahl"`
}

// EControlAbrufe: Abrufe der Organisation je Monat, neueste zuerst (höchstens 36 Monate).
func (r *KostenvergleichRepository) EControlAbrufe(ctx context.Context, orgID uuid.UUID) ([]KVAbrufMonat, error) {
	rows, err := r.db.Query(ctx, `SELECT monat, anzahl FROM kostenvergleich_econtrol_abrufe
		WHERE organization_id = $1 ORDER BY monat DESC LIMIT 36`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []KVAbrufMonat{}
	for rows.Next() {
		var m KVAbrufMonat
		if err := rows.Scan(&m.Monat, &m.Anzahl); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// KVZugang ist der E-Control-Zugang einer Organisation (Passwort verschlüsselt).
type KVZugang struct {
	Umgebung    string // "test" | "produktiv"
	Benutzer    string
	PasswortEnc string
	UpdatedAt   time.Time
}

// GetEControlZugang: nil, nil wenn die Organisation keinen eigenen Zugang hinterlegt hat.
func (r *KostenvergleichRepository) GetEControlZugang(ctx context.Context, orgID uuid.UUID) (*KVZugang, error) {
	var z KVZugang
	err := r.db.QueryRow(ctx, `SELECT umgebung, benutzer, passwort_enc, updated_at
		FROM kostenvergleich_econtrol_zugang WHERE organization_id = $1`, orgID).
		Scan(&z.Umgebung, &z.Benutzer, &z.PasswortEnc, &z.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get econtrol zugang: %w", err)
	}
	return &z, nil
}

// SetEControlZugang legt den Zugang an oder ersetzt ihn. passwortEnc leer = bisheriges
// Passwort behalten (nur möglich, wenn schon eine Zeile existiert).
func (r *KostenvergleichRepository) SetEControlZugang(ctx context.Context, orgID uuid.UUID, umgebung, benutzer, passwortEnc string) error {
	var err error
	if passwortEnc == "" {
		var tag interface{ RowsAffected() int64 }
		tag, err = r.db.Exec(ctx, `UPDATE kostenvergleich_econtrol_zugang SET umgebung = $2, benutzer = $3, updated_at = now()
			WHERE organization_id = $1`, orgID, umgebung, benutzer)
		if err == nil && tag.RowsAffected() == 0 {
			return ErrKVKeinPasswort
		}
	} else {
		_, err = r.db.Exec(ctx, `INSERT INTO kostenvergleich_econtrol_zugang (organization_id, umgebung, benutzer, passwort_enc)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (organization_id) DO UPDATE SET umgebung = EXCLUDED.umgebung, benutzer = EXCLUDED.benutzer,
				passwort_enc = EXCLUDED.passwort_enc, updated_at = now()`, orgID, umgebung, benutzer, passwortEnc)
	}
	if err != nil {
		return fmt.Errorf("set econtrol zugang: %w", err)
	}
	return nil
}

// ErrKVKeinPasswort: neuer Zugang ohne Passwort.
var ErrKVKeinPasswort = errors.New("passwort fehlt")

func (r *KostenvergleichRepository) DeleteEControlZugang(ctx context.Context, orgID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `DELETE FROM kostenvergleich_econtrol_zugang WHERE organization_id = $1`, orgID)
	return err
}

// MitgliedPLZUndNetzbetreiber liefert PLZ (Zählpunkt-Adresse vor Mitgliedsadresse) und
// die Netzbetreiber-Kennungen (erste 8 Zeichen) der aktiven Zählpunkte eines Mitglieds.
func (r *KostenvergleichRepository) MitgliedPLZUndNetzbetreiber(ctx context.Context, memberID uuid.UUID) (plz string, nb []string, err error) {
	rows, err := r.db.Query(ctx, `
		SELECT DISTINCT left(mp.zaehlpunkt, 8), COALESCE(NULLIF(mp.plz, ''), m.plz, '')
		  FROM meter_points mp JOIN members m ON m.id = mp.member_id
		 WHERE mp.member_id = $1 AND mp.abgemeldet_am IS NULL
		 ORDER BY 1`, memberID)
	if err != nil {
		return "", nil, fmt.Errorf("member plz/nb: %w", err)
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var n, p string
		if err := rows.Scan(&n, &p); err != nil {
			return "", nil, err
		}
		if !seen[n] && n != "" {
			seen[n] = true
			nb = append(nb, n)
		}
		if plz == "" {
			plz = p
		}
	}
	return plz, nb, rows.Err()
}
