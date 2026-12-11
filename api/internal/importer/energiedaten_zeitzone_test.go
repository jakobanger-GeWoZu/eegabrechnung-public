package importer

import (
	"strings"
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
		ts, ok := viennaInstant(wall, time.Time{})
		got := ts.UTC().Format(time.RFC3339)
		if !ok || got != c.want {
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
		ts, ok := viennaInstant(wall, prev)
		if !ok {
			t.Fatalf("%s: als nicht vorhanden gemeldet", l)
		}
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
		ts, ok := viennaInstant(wall, prev)
		if !ok {
			t.Fatalf("%s: als nicht vorhanden gemeldet", l)
		}
		if !prev.IsZero() && !ts.After(prev) {
			t.Fatalf("%s: %s nicht nach %s", l, ts.UTC(), prev.UTC())
		}
		prev = ts
	}
}

// Die Sommerzeit-Lücke (02:00–02:45 am 29.03.2026) gibt es in Wien nicht. Solche Zeilen
// dürfen nicht still auf 03:00 rutschen (dort fielen sie mit der echten 03:00-Zeile
// zusammen), sondern werden als nicht vorhanden gemeldet.
func TestViennaInstant_LueckeImMaerz(t *testing.T) {
	wall, _ := parseDateTime("29.03.2026 03:00")
	if ts, ok := viennaInstant(wall, time.Time{}); !ok || ts.UTC().Format(time.RFC3339) != "2026-03-29T01:00:00Z" {
		t.Errorf("03:00 MESZ = %s (ok=%v)", ts.UTC(), ok)
	}
	for _, l := range []string{"29.03.2026 02:00", "29.03.2026 02:15", "29.03.2026 02:30", "29.03.2026 02:45"} {
		wall, _ = parseDateTime(l)
		if _, ok := viennaInstant(wall, time.Time{}); ok {
			t.Errorf("%s: gibt es in Wien nicht, ok=true", l)
		}
	}
}

// Die Format-A-Testdatei (eegfaktura-Beispiel, feste Zeit ohne Sommerzeit) hat am
// 26.03.2023 die Uhrzeiten 02:00–02:45. Sie werden nicht importiert, aber gemeldet, und
// der echte 03:00-Wert bleibt erhalten (früher hätte die 02:00-Zeile ihn überschrieben
// oder wäre von ihm überschrieben worden).
func TestParseEnergieDaten_FormatA_SommerzeitLueckeGemeldet(t *testing.T) {
	rows, h, err := ParseEnergieDatenMitHinweisen(fixtureFormatA)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(h.NichtVorhandeneUhrzeiten); n != 4 {
		t.Fatalf("nicht vorhandene Uhrzeiten: %d, erwartet 4 (%v)", n, h.NichtVorhandeneUhrzeiten)
	}
	if got := h.NichtVorhandeneUhrzeiten[0].Format("2006-01-02 15:04"); got != "2023-03-26 02:00" {
		t.Errorf("erste Lücke %s", got)
	}
	if txt := h.Text(); !strings.Contains(txt, "4 Viertelstunde(n) am 26.03.2023") {
		t.Errorf("Hinweistext: %q", txt)
	}
	const meter = "AT0099990000000000000000000020100"
	drei := time.Date(2023, 3, 26, 3, 0, 0, 0, importLoc)
	found := 0
	for _, r := range rows {
		if r.MeterID == meter && r.Ts.Equal(drei) {
			found++
			if r.WhTotal != 0.012 {
				t.Errorf("03:00-Wert %v, erwartet 0.012 aus der 03:00-Zeile", r.WhTotal)
			}
		}
	}
	if found != 1 {
		t.Errorf("03:00 kommt %d-mal vor", found)
	}
}
