package billing

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lutzerb/eegabrechnung/internal/db"
	"github.com/lutzerb/eegabrechnung/internal/repository"
)

// Monatswerte zählen nach Wiener Kalendermonaten: Ein Wert am 01.02. 00:30 Wiener Zeit
// (31.01. 23:30 UTC) gehört zum Februar, auch wenn die Datenbanksitzung in UTC läuft.
// Geprüft für GetMemberMonthlyEnergy (Mitgliederportal) und loadMonthlyKwh (Backfill).
// Braucht TEST_DATABASE_URL.
func TestMonatswerteNachWienerMonat(t *testing.T) {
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
	mustExec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	org, eeg, member, mp := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	mustExec(`INSERT INTO organizations (id, name, slug, portal_base_url) VALUES ($1,$2,$2,'')`, org, org.String())
	mustExec(`INSERT INTO eegs (id, organization_id, gemeinschaft_id, netzbetreiber, name) VALUES ($1,$2,$3,'NB','x')`, eeg, org, eeg.String())
	mustExec(`INSERT INTO members (id, eeg_id, mitglieds_nr, name1, email) VALUES ($1,$2,'M1','Monat','')`, member, eeg)
	mustExec(`INSERT INTO meter_points (id, member_id, eeg_id, zaehlpunkt, energierichtung) VALUES ($1,$2,$3,'AT0010000000000000000000000088888','CONSUMPTION')`, mp, member, eeg)
	for _, r := range []struct {
		ts string
		v  float64
	}{
		{"2026-01-15T10:00:00Z", 1}, // Jänner
		{"2026-01-31T23:30:00Z", 2}, // 01.02. 00:30 Wiener Zeit → Februar
	} {
		ts, _ := time.Parse(time.RFC3339, r.ts)
		mustExec(`INSERT INTO energy_readings (meter_point_id, ts, wh_total, wh_community, wh_self, source, quality)
			VALUES ($1,$2,$3,0,$3,'eda','L0')`, mp, ts, r.v)
	}

	portal, err := repository.NewReadingRepository(pool).GetMemberMonthlyEnergy(ctx, member)
	if err != nil {
		t.Fatal(err)
	}
	gotPortal := map[string]float64{}
	for _, m := range portal {
		gotPortal[m.Month] = m.WhTotalConsumption
	}
	if len(gotPortal) != 2 || gotPortal["2026-01"] != 1 || gotPortal["2026-02"] != 2 {
		t.Errorf("GetMemberMonthlyEnergy: %v, erwartet 2026-01=1, 2026-02=2", gotPortal)
	}

	from := time.Date(2025, 12, 31, 23, 0, 0, 0, time.UTC)
	to := time.Date(2026, 2, 28, 23, 0, 0, 0, time.UTC)
	rows, err := loadMonthlyKwh(ctx, pool, member, from, to)
	if err != nil {
		t.Fatal(err)
	}
	gotBackfill := map[string]float64{}
	for _, r := range rows {
		gotBackfill[r.month.Format("2006-01")] = r.consumptionKwh
	}
	if len(gotBackfill) != 2 || gotBackfill["2026-01"] != 1 || gotBackfill["2026-02"] != 2 {
		t.Errorf("loadMonthlyKwh: %v, erwartet 2026-01=1, 2026-02=2", gotBackfill)
	}
}
