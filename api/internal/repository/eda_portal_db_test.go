package repository

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lutzerb/eegabrechnung/internal/db"
	"github.com/lutzerb/eegabrechnung/internal/domain"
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

// Qualitätsregel des Portal-Abrufs: Gleich gute Werte ersetzt nur der normale Modus,
// bessere immer, schlechtere nie; nurEchtBesser füllt bei Gleichstand nur Lücken.
func TestUpsertBessereQualitaet(t *testing.T) {
	pool, eeg := edaPortalTestEEG(t)
	ctx := context.Background()
	var member, mp uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO members (eeg_id, mitglieds_nr, name1, email) VALUES ($1, 'T1', 'Test', '') RETURNING id`, eeg).Scan(&member); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO meter_points (member_id, eeg_id, zaehlpunkt, energierichtung) VALUES ($1, $2, 'AT0020000000000000000000020089835', 'CONSUMPTION') RETURNING id`, member, eeg).Scan(&mp); err != nil {
		t.Fatal(err)
	}
	r := NewReadingRepository(pool)
	t0 := time.Date(2026, 11, 9, 23, 0, 0, 0, time.UTC)
	wert := func(ts time.Time, kwh float64, q string) domain.EnergyReading {
		return domain.EnergyReading{MeterPointID: mp, Ts: ts, WhTotal: kwh, Source: "eda", Quality: q}
	}
	lies := func(ts time.Time) (float64, string) {
		var v float64
		var q string
		if err := pool.QueryRow(ctx, `SELECT wh_total, quality FROM energy_readings WHERE meter_point_id = $1 AND ts = $2`, mp, ts).Scan(&v, &q); err != nil {
			t.Fatal(err)
		}
		return v, q
	}
	schreibe := func(nurEchtBesser bool, rs ...domain.EnergyReading) int {
		n, err := r.UpsertBessereQualitaet(ctx, rs, nurEchtBesser)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := schreibe(false, wert(t0, 1, "L2")); n != 1 {
		t.Fatalf("neu: %d", n)
	}
	// Gleiche Qualität, normaler Modus: neuer Wert gewinnt.
	schreibe(false, wert(t0, 2, "L2"))
	if v, _ := lies(t0); v != 2 {
		t.Fatalf("Gleichstand normal: %v", v)
	}
	// Gleiche Qualität, nurEchtBesser: bleibt, aber eine Lücke wird gefüllt.
	if n := schreibe(true, wert(t0, 3, "L2"), wert(t0.Add(15*time.Minute), 4, "L2")); n != 1 {
		t.Fatalf("nurEchtBesser geschrieben: %d, erwartet 1 (nur die Lücke)", n)
	}
	if v, _ := lies(t0); v != 2 {
		t.Fatalf("Gleichstand nurEchtBesser: %v", v)
	}
	if v, _ := lies(t0.Add(15 * time.Minute)); v != 4 {
		t.Fatalf("Lücke: %v", v)
	}
	// Schlechtere Qualität (L3) ersetzt nie.
	schreibe(false, wert(t0, 9, "L3"))
	if v, q := lies(t0); v != 2 || q != "L2" {
		t.Fatalf("L3: %v %s", v, q)
	}
	// Bessere Qualität ersetzt auch mit nurEchtBesser.
	schreibe(true, wert(t0, 5, "L1"))
	if v, q := lies(t0); v != 5 || q != "L1" {
		t.Fatalf("L1: %v %s", v, q)
	}
}

// Offene Nachrichten: erneut nur, wenn sich die Zählpunkt-Zeilen geändert haben; ältere
// Nachrichten erkennen eine später erstellte, schon eingelesene.
func TestEDAPortalOffeneNachrichten(t *testing.T) {
	pool, eeg := edaPortalTestEEG(t)
	ctx := context.Background()
	r := NewEDAPortalRepository(pool, make([]byte, 32))
	zp := "AT0020000000000000000000020089835"
	a, err := r.StarteAbruf(ctx, eeg, "manuell", nil, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	erstellt := time.Date(2026, 11, 10, 6, 0, 0, 0, time.UTC)
	if err := r.MerkeNachricht(ctx, eeg, a.ID, EDAPortalNachricht{MessageID: "M1", Zaehlpunkt: zp, PortalErstellt: &erstellt, Status: "ohne_zaehlpunkt"}); err != nil {
		t.Fatal(err)
	}
	spaeter := time.Now().Add(time.Second)
	offen := func() []EDAPortalNachricht {
		o, err := r.OffeneNachrichten(ctx, eeg, spaeter, 3, 100)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	if o := offen(); len(o) != 0 {
		t.Fatalf("ohne Änderung offen: %+v", o)
	}
	if st, _ := r.BekannteNachrichten(ctx, eeg, []string{"M1"}); st["M1"].Nachholen {
		t.Fatal("ohne Änderung Nachholen")
	}
	// Zählpunkt angelegt → offen.
	var member, mp uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO members (eeg_id, mitglieds_nr, name1, email) VALUES ($1, 'T1', 'Test', '') RETURNING id`, eeg).Scan(&member); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO meter_points (member_id, eeg_id, zaehlpunkt, energierichtung, registriert_seit) VALUES ($1, $2, $3, 'CONSUMPTION', '2026-11-15') RETURNING id`, member, eeg, zp).Scan(&mp); err != nil {
		t.Fatal(err)
	}
	if o := offen(); len(o) != 1 || o[0].MessageID != "M1" || o[0].Versuche != 1 {
		t.Fatalf("nach Anlegen: %+v", o)
	}
	if st, _ := r.BekannteNachrichten(ctx, eeg, []string{"M1"}); !st["M1"].Nachholen {
		t.Fatal("nach Anlegen kein Nachholen")
	}
	// Erneut versucht, wieder nicht passend (Registriert seit zu spät): Stand festgehalten.
	if err := r.MerkeNachricht(ctx, eeg, a.ID, EDAPortalNachricht{MessageID: "M1", Zaehlpunkt: zp, PortalErstellt: &erstellt, Status: "teilweise"}); err != nil {
		t.Fatal(err)
	}
	spaeter = time.Now().Add(time.Second)
	if o := offen(); len(o) != 0 {
		t.Fatalf("nach Versuch offen: %+v", o)
	}
	// Registriert seit korrigiert → wieder offen.
	if _, err := pool.Exec(ctx, `UPDATE meter_points SET registriert_seit = '2026-11-01' WHERE id = $1`, mp); err != nil {
		t.Fatal(err)
	}
	if o := offen(); len(o) != 1 {
		t.Fatalf("nach Korrektur: %+v", o)
	}
	// In diesem Abruf schon bearbeitet (aktualisiert nach `vor`) → nicht noch einmal.
	if o, _ := r.OffeneNachrichten(ctx, eeg, erstellt, 3, 100); len(o) != 0 {
		t.Fatalf("schon bearbeitet: %+v", o)
	}
	// Fehlerhafte: bis maxVersuche.
	if err := r.MerkeNachricht(ctx, eeg, a.ID, EDAPortalNachricht{MessageID: "F1", PortalErstellt: &erstellt, Status: "fehler"}); err != nil {
		t.Fatal(err)
	}
	spaeter = time.Now().Add(time.Second)
	if o, _ := r.OffeneNachrichten(ctx, eeg, spaeter, 1, 100); len(o) != 1 {
		t.Fatalf("fehler über maxVersuche: %+v", o) // nur M1
	}
	if o, _ := r.OffeneNachrichten(ctx, eeg, spaeter, 2, 100); len(o) != 2 {
		t.Fatalf("fehler unter maxVersuche: %+v", o)
	}

	// Neuere Nachricht: M2 später erstellt, eingelesen für 10.11.
	neu := erstellt.Add(time.Hour)
	w1, w2 := time.Date(2026, 11, 9, 23, 0, 0, 0, time.UTC), time.Date(2026, 11, 10, 22, 45, 0, 0, time.UTC)
	if err := r.MerkeNachricht(ctx, eeg, a.ID, EDAPortalNachricht{MessageID: "M2", Zaehlpunkt: zp, PortalErstellt: &neu, Status: "eingelesen", ErsterWert: &w1, LetzterWert: &w2}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		erstellt, von, bis time.Time
		want               bool
	}{
		{erstellt, w1, w1.Add(time.Hour), true},                       // älter, überschneidet
		{neu.Add(time.Hour), w1, w2, false},                           // selbst neuer
		{erstellt, w2.Add(time.Hour), w2.Add(2 * time.Hour), false},   // kein Überschneiden
		{erstellt, w1.Add(-2 * time.Hour), w1.Add(-time.Hour), false}, // davor
	} {
		got, err := r.NeuereNachricht(ctx, eeg, zp, "M1", c.erstellt, c.von, c.bis)
		if err != nil || got != c.want {
			t.Errorf("NeuereNachricht(%v, %v–%v) = %v %v, erwartet %v", c.erstellt, c.von, c.bis, got, err, c.want)
		}
	}
	if got, _ := r.NeuereNachricht(ctx, eeg, zp, "M2", erstellt, w1, w2); got {
		t.Error("eigene Nachricht zählt nicht")
	}
}
