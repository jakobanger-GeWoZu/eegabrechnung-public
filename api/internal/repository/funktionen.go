package repository

// Schalter je EEG für optionale Funktionen (Tabelle eeg_funktionen, Migration
// 20261211094853). Nicht Teil des EEG-Scans in eeg.go.

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

// FunktionenGespeichert returns the stored switches of an EEG (funktion → aktiv).
// Switches without a row are missing from the map; the caller applies the default.
func (r *EEGRepository) FunktionenGespeichert(ctx context.Context, eegID uuid.UUID) (map[string]bool, error) {
	rows, err := r.db.Query(ctx, `SELECT funktion, aktiv FROM eeg_funktionen WHERE eeg_id = $1`, eegID)
	if err != nil {
		return nil, fmt.Errorf("list eeg_funktionen: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var f string
		var a bool
		if err := rows.Scan(&f, &a); err != nil {
			return nil, fmt.Errorf("scan eeg_funktionen: %w", err)
		}
		out[f] = a
	}
	return out, rows.Err()
}

// SetFunktion stores one switch in eeg_funktionen.
func (r *EEGRepository) SetFunktion(ctx context.Context, eegID uuid.UUID, funktion string, aktiv bool) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO eeg_funktionen (eeg_id, funktion, aktiv) VALUES ($1, $2, $3)
		ON CONFLICT (eeg_id, funktion) DO UPDATE SET aktiv = EXCLUDED.aktiv, geaendert_am = now()`,
		eegID, funktion, aktiv)
	if err != nil {
		return fmt.Errorf("set eeg_funktion: %w", err)
	}
	return nil
}

// FunktionsSpalten returns the switches that live in their own eegs columns
// (referral_enabled, extra_meters_enabled) and whether EDA is in use: EDA credentials
// (IMAP/SMTP) are stored or the EEG sends over PONTON (eda_transport).
func (r *EEGRepository) FunktionsSpalten(ctx context.Context, eegID uuid.UUID) (werbepraemien, zusatzzaehler, edaZugang bool, err error) {
	err = r.db.QueryRow(ctx, `
		SELECT referral_enabled, extra_meters_enabled,
		       COALESCE(eda_imap_host, '') <> '' OR COALESCE(eda_imap_user, '') <> ''
		       OR COALESCE(eda_imap_password_enc, '') <> '' OR COALESCE(eda_smtp_host, '') <> ''
		       OR COALESCE(eda_smtp_user, '') <> '' OR COALESCE(eda_smtp_password_enc, '') <> ''
		       OR eda_transport = 'PONTON'
		FROM eegs WHERE id = $1`, eegID).Scan(&werbepraemien, &zusatzzaehler, &edaZugang)
	if err != nil {
		return false, false, false, fmt.Errorf("get funktions-spalten: %w", err)
	}
	return werbepraemien, zusatzzaehler, edaZugang, nil
}

// EDAPortalVorhanden reports whether the database knows the EDA-Portal-Abruf
// (table eda_portal_zugang). The table comes from a separate contribution; without it
// the EDA-Portal switch is not offered at all.
func (r *EEGRepository) EDAPortalVorhanden(ctx context.Context) (bool, error) {
	var vorhanden bool
	if err := r.db.QueryRow(ctx, `SELECT to_regclass('eda_portal_zugang') IS NOT NULL`).Scan(&vorhanden); err != nil {
		return false, fmt.Errorf("check eda_portal_zugang: %w", err)
	}
	return vorhanden, nil
}

// EDAPortalZugangAktiv reports whether the EEG has an active EDA-Portal access
// (eda_portal_zugang.aktiv). Call only after EDAPortalVorhanden returned true.
func (r *EEGRepository) EDAPortalZugangAktiv(ctx context.Context, eegID uuid.UUID) (bool, error) {
	var aktiv bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM eda_portal_zugang WHERE eeg_id = $1 AND aktiv)`, eegID).Scan(&aktiv)
	if err != nil {
		return false, fmt.Errorf("get eda_portal_zugang: %w", err)
	}
	return aktiv, nil
}

// SetWerbepraemienAktiv switches eegs.referral_enabled (keeps the bonus amount).
func (r *EEGRepository) SetWerbepraemienAktiv(ctx context.Context, eegID uuid.UUID, aktiv bool) error {
	if _, err := r.db.Exec(ctx, `UPDATE eegs SET referral_enabled = $2 WHERE id = $1`, eegID, aktiv); err != nil {
		return fmt.Errorf("set referral_enabled: %w", err)
	}
	return nil
}

// SetZusatzzaehlerAktiv switches eegs.extra_meters_enabled.
func (r *EEGRepository) SetZusatzzaehlerAktiv(ctx context.Context, eegID uuid.UUID, aktiv bool) error {
	if _, err := r.db.Exec(ctx, `UPDATE eegs SET extra_meters_enabled = $2 WHERE id = $1`, eegID, aktiv); err != nil {
		return fmt.Errorf("set extra_meters_enabled: %w", err)
	}
	return nil
}
