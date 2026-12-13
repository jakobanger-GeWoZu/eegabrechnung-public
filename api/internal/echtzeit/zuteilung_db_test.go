package echtzeit

import (
	"context"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Läuft nur mit ECHTZEIT_TEST_DSN (Datenbank mit eingespielten Migrationen).
// Prüft gegen die echte Datenbank: 20 Geräte zu je 5 kW fragen gleichzeitig ab,
// frei sind 5 kW; auch Nachzügler dürfen die Summe nicht über 5 kW bringen.
func TestZuteilungInDatenbankGleichzeitig(t *testing.T) {
	dsn := os.Getenv("ECHTZEIT_TEST_DSN")
	if dsn == "" {
		t.Skip("ECHTZEIT_TEST_DSN nicht gesetzt")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var eegID, memberID uuid.UUID
	if err := pool.QueryRow(ctx, `
		INSERT INTO eegs (organization_id, name, gemeinschaft_id, netzbetreiber)
		SELECT id, 'zuteilung-test-' || gen_random_uuid(), 'RC000000', 'AT000000' FROM organizations LIMIT 1 RETURNING id`).Scan(&eegID); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM eegs WHERE id = $1`, eegID)
	if err := pool.QueryRow(ctx, `INSERT INTO members (eeg_id, mitglieds_nr, name1, email) VALUES ($1, 'T1', 'Test', 't@example.org') RETURNING id`, eegID).Scan(&memberID); err != nil {
		t.Fatal(err)
	}
	d := NeuerDienst(pool, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := d.SetzeEinstellungen(ctx, eegID, true, nil, nil); err != nil {
		t.Fatal(err)
	}
	jetzt := time.Now()
	iv := IntervallBeginn(jetzt)
	if _, err := pool.Exec(ctx, `
		INSERT INTO echtzeit_prognose (eeg_id, intervall, gesichert_90, gesichert_99, stuetzwerte, quelle) VALUES ($1, $2, 5, 2, 30, 'test')`, eegID, iv); err != nil {
		t.Fatal(err)
	}
	sp := d.sp
	var tokens []string
	for i := 0; i < 20; i++ {
		_, tok, err := sp.geraetAnlegen(ctx, eegID, memberID, "Wallbox", 5)
		if err != nil {
			t.Fatal(err)
		}
		tokens = append(tokens, tok)
	}
	abfragen := func(ts []string) {
		var wg sync.WaitGroup
		for _, tok := range ts {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := d.SignalPerToken(ctx, tok); err != nil {
					t.Errorf("Signal: %v", err)
				}
			}()
		}
		wg.Wait()
	}
	abfragen(tokens)
	// Nachzügler: neue Geräte nach der Festlegung.
	var spaet []string
	for i := 0; i < 5; i++ {
		_, tok, _ := sp.geraetAnlegen(ctx, eegID, memberID, "Spät", 3)
		spaet = append(spaet, tok)
	}
	abfragen(spaet)
	abfragen(tokens) // zweiter Abruf ändert nichts
	var s90, s99 float64
	var n, mit int
	if err := pool.QueryRow(ctx, `SELECT SUM(kw_90), SUM(kw_99), COUNT(*), COUNT(*) FILTER (WHERE kw_90 > 0) FROM echtzeit_zuteilung WHERE eeg_id = $1 AND intervall = $2`, eegID, iv).Scan(&s90, &s99, &n, &mit); err != nil {
		t.Fatal(err)
	}
	if n != 25 {
		t.Fatalf("erwartet 25 Zeilen, bekommen %d", n)
	}
	if s90 != 5 || s99 != 2 {
		t.Fatalf("Summe der Zusagen %v / %v, erwartet genau 5 / 2 (nie mehr)", s90, s99)
	}
	if mit != 1 {
		t.Fatalf("erwartet ein Gerät mit Zusage, bekommen %d", mit)
	}
	// Veraltete Prognose: nichts zusagen.
	iv2 := iv.Add(Viertel)
	pool.Exec(ctx, `INSERT INTO echtzeit_prognose (eeg_id, intervall, gesichert_90, gesichert_99, stuetzwerte, quelle, berechnet_am) VALUES ($1, $2, 9, 9, 30, 'test', now() - interval '7 hours')`, eegID, iv2)
	d.jetzt = func() time.Time { return iv2.Add(time.Minute) }
	s, err := d.SignalPerToken(ctx, tokens[0])
	if err != nil || s.FreiKW90 != 0 || s.Gemeinschaft.FreiKW90 != 0 || s.Stufe != 0 {
		t.Fatalf("veraltete Prognose darf nichts zusagen: %+v %v", s, err)
	}
	if !s.GueltigBis.Equal(iv2.Add(Viertel + time.Minute)) {
		t.Fatalf("gueltig_bis falsch: %v", s.GueltigBis)
	}
}
