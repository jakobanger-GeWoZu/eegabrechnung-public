package repository

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lutzerb/eegabrechnung/internal/db"
)

// Fortschritt je Abschnitt und Fortsetzen nach einem Abbruch gegen eine echte Datenbank.
// Needs a scratch PostgreSQL (migrations are applied): TEST_DATABASE_URL=postgres://…
func TestEDAPortalAbschnitteUndFortsetzung(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	org, eeg := uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO organizations (id, name, slug, portal_base_url) VALUES ($1, $2, $2, '')`, org, org.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO eegs (id, organization_id, gemeinschaft_id, netzbetreiber, name) VALUES ($1,$2,$3,'NB','x')`, eeg, org, eeg.String()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Exec(ctx, `DELETE FROM eegs WHERE id = $1`, eeg)
		pool.Exec(ctx, `DELETE FROM organizations WHERE id = $1`, org)
	})
	r := NewEDAPortalRepository(pool, make([]byte, 32))
	tag := func(s string) time.Time { d, _ := time.Parse("2006-01-02", s); return d }

	// Ohne Abruf gibt es nichts fortzusetzen.
	if f, err := r.Fortsetzung(ctx, eeg, tag("2024-01-01"), nil); err != nil || f != nil {
		t.Fatalf("leer: %v %v", f, err)
	}

	a, err := r.StarteAbruf(ctx, eeg, "manuell", nil, tag("2024-01-01"), tag("2026-12-11"))
	if err != nil {
		t.Fatal(err)
	}
	fertig := "2024-03-31"
	a.Abschnitt, a.Abschnitte, a.AbschnittNachrichten, a.FertigBis = 4, 36, 120, &fertig
	if err := r.AktualisiereAbruf(ctx, a); err != nil {
		t.Fatal(err)
	}
	b, err := r.Abruf(ctx, eeg, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if b.Abschnitt != 4 || b.Abschnitte != 36 || b.AbschnittNachrichten != 120 || b.FertigBis == nil || *b.FertigBis != fertig {
		t.Fatalf("gelesen: %+v", b)
	}
	if n, err := r.BeendeVerwaisteAbrufe(ctx); err != nil || n < 1 {
		t.Fatalf("verwaist: %d %v", n, err)
	}

	f, err := r.Fortsetzung(ctx, eeg, tag("2024-01-01"), nil)
	if err != nil || f == nil || !f.Equal(tag("2024-03-31")) {
		t.Fatalf("fortsetzung: %v %v", f, err)
	}
	// Ein Abruf, der erst nach dem gewünschten Beginn startete, zählt nicht.
	if f, _ := r.Fortsetzung(ctx, eeg, tag("2023-12-01"), nil); f != nil {
		t.Fatalf("später begonnen: %v", f)
	}
	// Abrufe vor dem letzten Erfolg zählen nicht.
	spaeter := time.Now().Add(time.Hour)
	if f, _ := r.Fortsetzung(ctx, eeg, tag("2024-01-01"), &spaeter); f != nil {
		t.Fatalf("vor letztem Erfolg: %v", f)
	}
}

// edaPortalTestEEG legt Organisation und EEG für einen DB-Test an.
func edaPortalTestEEG(t *testing.T) (*pgxpool.Pool, uuid.UUID) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	org, eeg := uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO organizations (id, name, slug, portal_base_url) VALUES ($1, $2, $2, '')`, org, org.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO eegs (id, organization_id, gemeinschaft_id, netzbetreiber, name) VALUES ($1,$2,$3,'NB','x')`, eeg, org, eeg.String()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Exec(ctx, `DELETE FROM eegs WHERE id = $1`, eeg)
		pool.Exec(ctx, `DELETE FROM organizations WHERE id = $1`, org)
		pool.Close()
	})
	return pool, eeg
}

// Ein nicht mehr entschlüsselbares Passwort sperrt den Zugang nicht: Er wird geliefert,
// das Passwort gilt als nicht gesetzt und ist als unlesbar markiert.
func TestEDAPortalZugangPasswortUnlesbar(t *testing.T) {
	pool, eeg := edaPortalTestEEG(t)
	ctx := context.Background()
	alt := make([]byte, 32)
	neu := make([]byte, 32)
	neu[0] = 1
	aktiv, email, pw := true, "konto@beispiel.at", "geheim"
	if err := NewEDAPortalRepository(pool, alt).SpeichereZugang(ctx, eeg, uuid.New(), EDAPortalZugangAenderung{Aktiv: &aktiv, Email: &email, Passwort: &pw}); err != nil {
		t.Fatal(err)
	}
	z, err := NewEDAPortalRepository(pool, alt).Zugang(ctx, eeg)
	if err != nil || z.Passwort != pw || !z.PasswortGesetzt || z.PasswortUnlesbar {
		t.Fatalf("lesbar: %+v %v", z, err)
	}
	z, err = NewEDAPortalRepository(pool, neu).Zugang(ctx, eeg)
	if err != nil {
		t.Fatalf("unlesbar darf keinen Fehler liefern: %v", err)
	}
	if z.Passwort != "" || z.PasswortGesetzt || !z.PasswortUnlesbar || z.Email != email {
		t.Fatalf("unlesbar: %+v", z)
	}
}
