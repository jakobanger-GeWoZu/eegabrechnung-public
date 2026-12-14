package importer

import (
	"testing"
	"time"
)

// Die Exporte des EDA-Portals stehen in Wiener Ortszeit. Gespeichert werden muss der
// echte Zeitpunkt, sonst liegen Excel-Werte 1–2 Stunden neben den EDA-Werten.
func TestViennaInstant_WinterUndSommer(t *testing.T) {
	cases := []struct {
		wall string
		want string // UTC
	}{
		{"01.01.2026 00:00", "2025-12-31T23:00:00Z"}, // MEZ
		{"01.07.2026 00:00", "2026-06-30T22:00:00Z"}, // MESZ
		{"31.01.2026 23:45", "2026-01-31T22:45:00Z"},
	}
	for _, c := range cases {
		wall, err := parseDateTime(c.wall)
		if err != nil {
			t.Fatal(err)
		}
		got := viennaInstant(wall, time.Time{}).UTC().Format(time.RFC3339)
		if got != c.want {
			t.Errorf("%s: got %s, want %s", c.wall, got, c.want)
		}
	}
}

// Am 25.10.2026 gibt es 02:00–02:45 zweimal. In Reihenfolge gelesen muss jede Zeile
// einen eigenen, um 15 Minuten späteren Zeitpunkt bekommen.
func TestViennaInstant_DoppelteStundeImOktober(t *testing.T) {
	labels := []string{
		"25.10.2026 01:45",
		"25.10.2026 02:00", "25.10.2026 02:15", "25.10.2026 02:30", "25.10.2026 02:45", // MESZ
		"25.10.2026 02:00", "25.10.2026 02:15", "25.10.2026 02:30", "25.10.2026 02:45", // MEZ
		"25.10.2026 03:00",
	}
	var prev time.Time
	for i, l := range labels {
		wall, err := parseDateTime(l)
		if err != nil {
			t.Fatal(err)
		}
		ts := viennaInstant(wall, prev)
		if i > 0 && ts.Sub(prev) != 15*time.Minute {
			t.Fatalf("Zeile %d (%s): Abstand %v zur vorigen, erwartet 15m (%s → %s)", i, l, ts.Sub(prev), prev.UTC(), ts.UTC())
		}
		prev = ts
	}
	if got := prev.UTC().Format(time.RFC3339); got != "2026-10-25T02:00:00Z" {
		t.Errorf("03:00 MEZ = %s, want 2026-10-25T02:00:00Z", got)
	}
}

// Exporte, die die doppelte Stunde zusammenfassen (je Uhrzeit nur eine Zeile), bleiben
// lückenlos lesbar: die Zeile gilt als Sommerzeit.
func TestViennaInstant_DoppelteStundeZusammengefasst(t *testing.T) {
	var prev time.Time
	for _, l := range []string{"25.10.2026 01:45", "25.10.2026 02:00", "25.10.2026 02:45", "25.10.2026 03:00"} {
		wall, _ := parseDateTime(l)
		ts := viennaInstant(wall, prev)
		if !prev.IsZero() && !ts.After(prev) {
			t.Fatalf("%s: %s nicht nach %s", l, ts.UTC(), prev.UTC())
		}
		prev = ts
	}
}

// Die Sommerzeit-Lücke (02:00–02:45 am 29.03.2026) kommt im Export nicht vor; falls
// doch, darf es keinen Fehler geben.
func TestViennaInstant_LueckeImMaerz(t *testing.T) {
	wall, _ := parseDateTime("29.03.2026 03:00")
	if got := viennaInstant(wall, time.Time{}).UTC().Format(time.RFC3339); got != "2026-03-29T01:00:00Z" {
		t.Errorf("03:00 MESZ = %s", got)
	}
	wall, _ = parseDateTime("29.03.2026 02:15")
	_ = viennaInstant(wall, time.Time{})
}
