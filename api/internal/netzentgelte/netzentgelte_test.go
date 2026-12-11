package netzentgelte

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func f(v float64) *float64 { return &v }
func s(v string) *string   { return &v }

func testStand() Stand {
	q := Quelle{Titel: "SNE-V", Fundstelle: "§ 5", URL: "https://example.org/a.pdf"}
	return Stand{
		Index: Index{Version: "abc"},
		Netzentgelte: []Netzentgelt{
			{ID: "noe-ne7-2026", Netzbereich: "niederoesterreich", Netzebene: 7, Messart: "nicht_leistungsgemessen", GueltigAb: "2026-01-01", GueltigBis: s("2026-12-31"),
				Status: "in_kraft", ArbeitspreisCtKwh: f(8.1), NetzverlustCtKwh: f(0.3), PauschaleEurJahr: f(40), Quelle: q},
			{ID: "noe-ne7-2027e", Netzbereich: "niederoesterreich", Netzebene: 7, Messart: "nicht_leistungsgemessen", Variante: "uebergang", GueltigAb: "2027-01-01",
				Status: "entwurf", ArbeitspreisCtKwh: f(7.53), NetzverlustCtKwh: f(0.265), PauschaleEurJahr: f(82.8), Quelle: q},
			{ID: "noe-ne7-bis10-2027e", Netzbereich: "niederoesterreich", Netzebene: 7, Messart: "leistungsgemessen_bis_10kw", GueltigAb: "2027-01-01",
				Status: "entwurf", ArbeitspreisCtKwh: f(6.11), LeistungspreisCtKw: f(261), LeistungspreisZeitr: "monat", Quelle: q},
			{ID: "wien-ne7-2027e", Netzbereich: "wien", Netzebene: 7, Messart: "nicht_leistungsgemessen", GueltigAb: "2027-01-01", Status: "entwurf", ArbeitspreisCtKwh: f(7), Quelle: q},
		},
		Reduktionen: []Reduktion{
			{ID: "lokal-2026", Gemeinschaft: "lokal", Netzebenen: []int{6, 7}, ReduktionPct: 57, GueltigAb: "2024-01-01", GueltigBis: s("2026-12-31"), Status: "in_kraft", Quelle: q},
			{ID: "lokal-2027e", Gemeinschaft: "lokal", Netzebenen: []int{6, 7}, ReduktionPct: 49, GueltigAb: "2027-01-01", Status: "entwurf", Quelle: q},
			{ID: "regional-2027e", Gemeinschaft: "regional", Netzebenen: []int{6, 7}, ReduktionPct: 22, GueltigAb: "2027-01-01", Status: "entwurf", Quelle: q},
		},
	}
}

func TestPaketeJeStichtag(t *testing.T) {
	st := testStand()
	// Tarifart mit Übergangsregel 2027 setzt den Tarif 2026 ohne Variante fort. Die
	// Ermäßigung ab 2024 allein ergibt keinen Vorschlag (vor dem ersten Netzentgelt).
	p := Pakete(st, Auswahl{Netzbereich: "niederoesterreich", Netzebene: 7, Tarifart: "nicht_leistungsgemessen|uebergang"}, "lokal")
	if len(p) != 2 {
		t.Fatalf("want 2 Pakete (2026, 2027), got %d: %+v", len(p), p)
	}
	if p[0].GueltigAb != "2026-01-01" || *p[0].NetzArbeitCtKwh != 8.1 || *p[0].ReduktionPct != 57 || p[0].Status != "in_kraft" {
		t.Errorf("Paket 2026 falsch: %+v", p[0])
	}
	q := p[1]
	if q.GueltigAb != "2027-01-01" || *q.NetzArbeitCtKwh != 7.53 || *q.PauschaleEurJahr != 82.8 || *q.ReduktionPct != 49 || q.Status != "entwurf" {
		t.Errorf("Paket 2027 falsch: %+v", q)
	}
	if len(q.Quellen) != 1 || len(q.EintragIDs) != 2 {
		t.Errorf("gleiche Quelle nur einmal, zwei Einträge: %+v", q)
	}

	// Gleiche Auswahl, regionale Gemeinschaft: anderer Prozentsatz, anderer Fingerprint.
	r := Pakete(st, Auswahl{Netzbereich: "niederoesterreich", Netzebene: 7, Tarifart: "nicht_leistungsgemessen|uebergang"}, "regional")
	if len(r) != 2 || r[0].ReduktionPct != nil || *r[1].ReduktionPct != 22 || r[1].Fingerprint == q.Fingerprint {
		t.Errorf("regional falsch: %+v", r)
	}
	// Ohne Gemeinschaft (BEG): nur Netzentgelt.
	b := Pakete(st, Auswahl{Netzbereich: "niederoesterreich", Netzebene: 7, Tarifart: "nicht_leistungsgemessen"}, "")
	if len(b) != 1 || b[0].GueltigAb != "2026-01-01" || b[0].ReduktionPct != nil {
		t.Errorf("BEG falsch: %+v", b)
	}
}

func TestInKraftVerdraengtEntwurf(t *testing.T) {
	st := testStand()
	a := Auswahl{Netzbereich: "niederoesterreich", Netzebene: 7, Tarifart: "nicht_leistungsgemessen|uebergang"}
	vorher := Pakete(st, a, "lokal")[1].Fingerprint
	k := st.Netzentgelte[1]
	k.ID, k.Status, k.ArbeitspreisCtKwh = "noe-ne7-2027", "in_kraft", f(7.6)
	k.Quelle.BGBl = "BGBl. II Nr. 1/2027"
	st.Netzentgelte = append(st.Netzentgelte, k)
	p := Pakete(st, a, "lokal")
	if len(p) != 2 || *p[1].NetzArbeitCtKwh != 7.6 || p[1].Fingerprint == vorher {
		t.Fatalf("kundgemachter Wert muss den Entwurf ersetzen und neu gemeldet werden: %+v", p)
	}
	if p[1].Status != "entwurf" { // Reduktion ist noch Entwurf
		t.Errorf("Status muss Entwurf bleiben, solange ein Teil Entwurf ist: %s", p[1].Status)
	}
}

func TestAuswahlHilfen(t *testing.T) {
	st := testStand()
	if got := StandardTarifart(st, "niederoesterreich", 7); got != "nicht_leistungsgemessen|uebergang" {
		t.Errorf("StandardTarifart = %q", got)
	}
	if n := Netzbereiche(st); len(n) != 2 || n[0].Label != "Niederösterreich" {
		t.Errorf("Netzbereiche = %+v", n)
	}
	for plz, want := range map[string]string{"2700": "niederoesterreich", "1010": "wien", "4020": "linz", "6850": "vorarlberg", "6020": "innsbruck", "8010": "graz", "x": ""} {
		if got := BereichAusPLZ(plz); got != want {
			t.Errorf("BereichAusPLZ(%s) = %q, want %q", plz, got, want)
		}
	}
	if Gemeinschaft("EEG", "RC_L") != "lokal" || Gemeinschaft("EEG", "RC_R") != "regional" || Gemeinschaft("BEG", "CC") != "" {
		t.Error("Gemeinschaft falsch")
	}
	heute := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	if got := SpaeterBis(heute, "2027-01-01"); got != "2027-01-01" {
		t.Errorf("SpaeterBis vor Stichtag = %s", got)
	}
	if got := SpaeterBis(heute, "2026-01-01"); got != "2027-01-04" {
		t.Errorf("SpaeterBis = %s", got)
	}
}

func TestHole(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/ne/v1/index.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"version":"v1x","dateien":{"netzentgelte":"v1/netzentgelte.json","eeg-reduktionen":"v1/eeg-reduktionen.json"},
			"offene_verordnungen":[{"bgbl":"BGBl. II Nr. 9/2027","titel":"SNE-T-V 2027","datum":"2027-01-02","url":"https://example.org"}]}`))
	})
	mux.HandleFunc("/ne/v1/netzentgelte.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"eintraege":[{"id":"a","netzbereich":"wien","netzebene":7,"messart":"nicht_leistungsgemessen","gueltig_ab":"2027-01-01","status":"entwurf","arbeitspreis_ct_kwh":7}]}`))
	})
	mux.HandleFunc("/ne/v1/eeg-reduktionen.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"eintraege":[]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	st, err := Hole(context.Background(), srv.Client(), srv.URL+"/ne")
	if err != nil {
		t.Fatal(err)
	}
	if st.Index.Version != "v1x" || len(st.Netzentgelte) != 1 || len(st.Index.OffeneVerordnung) != 1 {
		t.Errorf("Stand falsch: %+v", st)
	}
	if _, err := Hole(context.Background(), srv.Client(), srv.URL+"/fehlt"); err == nil {
		t.Error("404 muss ein Fehler sein")
	}
}

func TestVarianteSchreibweiseDesPCStands(t *testing.T) {
	st := Stand{Netzentgelte: []Netzentgelt{
		{Netzbereich: "graz", Netzebene: 7, Messart: "leistungsgemessen_bis_10kw", Variante: "neues_verrechnungssystem"},
		{Netzbereich: "graz", Netzebene: 7, Messart: "nicht_leistungsgemessen", Variante: "uebergang_bis_umstellung"},
	}}
	if got := StandardTarifart(st, "graz", 7); got != "nicht_leistungsgemessen|uebergang_bis_umstellung" {
		t.Fatalf("Standard = %q", got)
	}
	for _, o := range Tarifarten(st, "graz", 7) {
		if strings.Contains(o.Label, "_") {
			t.Errorf("Rohwert im Label: %q", o.Label)
		}
	}
}

// Offen endende Ermäßigung in Kraft ab 2026, Entwurf ab 2027: Der Entwurf gilt ab 2027
// (Fehler vorher: der ältere Wert in Kraft verdrängte ihn auch für 2027).
func TestOffenerAlterWertVerdraengtSpaeterenEntwurfNicht(t *testing.T) {
	st := Stand{
		Netzentgelte: []Netzentgelt{
			{ID: "n26", Netzbereich: "noe", Netzebene: 7, Messart: "nicht_leistungsgemessen", ArbeitspreisCtKwh: f(8.8), GueltigAb: "2026-04-01", Status: "in_kraft"},
			{ID: "n27", Netzbereich: "noe", Netzebene: 7, Messart: "nicht_leistungsgemessen", ArbeitspreisCtKwh: f(8.4), GueltigAb: "2027-01-01", Status: "entwurf"},
		},
		Reduktionen: []Reduktion{
			{ID: "r26", Gemeinschaft: "lokal", Netzebenen: []int{6, 7}, ReduktionPct: 57, GueltigAb: "2026-04-01", Status: "in_kraft"},
			{ID: "r27", Gemeinschaft: "lokal", Netzebenen: []int{6, 7}, ReduktionPct: 49, GueltigAb: "2027-01-01", Status: "entwurf"},
		},
	}
	p := Pakete(st, Auswahl{Netzbereich: "noe", Netzebene: 7, Tarifart: "nicht_leistungsgemessen"}, "lokal")
	if len(p) != 2 || *p[0].ReduktionPct != 57 || p[1].GueltigAb != "2027-01-01" || *p[1].ReduktionPct != 49 {
		t.Fatalf("2027 muss den Entwurf (49 %%) zeigen: %+v", p)
	}
	// Wird 2027 kundgemacht, fällt der Entwurf weg.
	st.Reduktionen = append(st.Reduktionen, Reduktion{ID: "r27k", Gemeinschaft: "lokal", Netzebenen: []int{7}, ReduktionPct: 50, GueltigAb: "2027-01-01", Status: "in_kraft"})
	p = Pakete(st, Auswahl{Netzbereich: "noe", Netzebene: 7, Tarifart: "nicht_leistungsgemessen"}, "lokal")
	if *p[1].ReduktionPct != 50 {
		t.Fatalf("kundgemachter Wert muss gelten: %+v", p[1])
	}
}

// 2026 ohne Variante, 2027 mit Übergangsregel: eine Auswahl zeigt beide Jahre.
func TestVarianteSetztBisherigenTarifFort(t *testing.T) {
	bis := "2026-03-31"
	st := Stand{Netzentgelte: []Netzentgelt{
		{ID: "a26", Netzbereich: "stmk", Netzebene: 7, Messart: "nicht_leistungsgemessen", ArbeitspreisCtKwh: f(9.0), GueltigAb: "2026-01-01", Status: "in_kraft"},
		{ID: "d26", Netzbereich: "stmk", Netzebene: 7, Messart: "nicht_leistungsgemessen", Variante: "doppeltarif", ArbeitspreisCtKwh: f(9.5), GueltigAb: "2026-01-01", GueltigBis: &bis, Status: "in_kraft"},
		{ID: "u27", Netzbereich: "stmk", Netzebene: 7, Messart: "nicht_leistungsgemessen", Variante: "uebergang_bis_umstellung", ArbeitspreisCtKwh: f(8.0), GueltigAb: "2027-01-01", Status: "entwurf"},
	}}
	arten := Tarifarten(st, "stmk", 7)
	for _, o := range arten {
		if o.Wert == "nicht_leistungsgemessen" {
			t.Errorf("Messart ohne Variante darf neben ihren Varianten nicht eigens erscheinen: %+v", arten)
		}
	}
	p := Pakete(st, Auswahl{Netzbereich: "stmk", Netzebene: 7, Tarifart: StandardTarifart(st, "stmk", 7)}, "")
	if len(p) != 2 || *p[0].NetzArbeitCtKwh != 9.0 || *p[1].NetzArbeitCtKwh != 8.0 {
		t.Fatalf("erwartet 2026 = 9,0 (ohne Doppeltarif) und 2027 = 8,0: %+v", p)
	}
	// Genauer Treffer gewinnt am selben Stichtag.
	st.Netzentgelte = append(st.Netzentgelte, Netzentgelt{ID: "u26", Netzbereich: "stmk", Netzebene: 7, Messart: "nicht_leistungsgemessen",
		Variante: "uebergang_bis_umstellung", ArbeitspreisCtKwh: f(9.9), GueltigAb: "2026-01-01", Status: "in_kraft"})
	p = Pakete(st, Auswahl{Netzbereich: "stmk", Netzebene: 7, Tarifart: "nicht_leistungsgemessen|uebergang_bis_umstellung"}, "")
	if *p[0].NetzArbeitCtKwh != 9.9 {
		t.Fatalf("genauer Treffer muss gewinnen: %+v", p[0])
	}
}

// Elektrizitätsabgabe 2026 wie in der Datenquelle: Haushalt 0,1 ct (§ 7 Abs. 16 Z 1),
// sonstige 0,82 ct (Z 2); ab 2027 Regelsatz 1,5 ct ohne Variante.
func TestElAbgabeHaushaltUndNichtHaushalt(t *testing.T) {
	st := testStand()
	q := Quelle{Titel: "ElAbgG", Fundstelle: "§ 7", URL: "https://example.org/e"}
	st.Abgaben = []Abgabe{
		{ID: "ea-haushalt-2026", Art: "elektrizitaetsabgabe", Wert: 0.1, Einheit: "ct_kwh", Variante: "haushalt", GueltigAb: "2026-01-01", GueltigBis: s("2026-12-31"), Status: "in_kraft", Quelle: q},
		{ID: "ea-sonstige-2026", Art: "elektrizitaetsabgabe", Wert: 0.82, Einheit: "ct_kwh", Variante: "sonstige", GueltigAb: "2026-01-01", GueltigBis: s("2026-12-31"), Status: "in_kraft", Quelle: q},
		{ID: "ea-regel", Art: "elektrizitaetsabgabe", Wert: 1.5, Einheit: "ct_kwh", GueltigAb: "2027-01-01", Status: "in_kraft", Quelle: q},
	}
	p := Pakete(st, Auswahl{Netzbereich: "niederoesterreich", Netzebene: 7, Tarifart: "nicht_leistungsgemessen|uebergang"}, "lokal")
	if len(p) != 2 {
		t.Fatalf("want 2 Pakete, got %d", len(p))
	}
	if *p[0].ElAbgabeCtKwh != 0.1 || p[0].ElAbgabeNichtHaushaltCtKwh == nil || *p[0].ElAbgabeNichtHaushaltCtKwh != 0.82 {
		t.Errorf("2026 Haushaltstarif: %+v / %+v", p[0].ElAbgabeCtKwh, p[0].ElAbgabeNichtHaushaltCtKwh)
	}
	if *p[1].ElAbgabeCtKwh != 1.5 || p[1].ElAbgabeNichtHaushaltCtKwh != nil {
		t.Errorf("2027 Regelsatz für alle: %+v / %+v", p[1].ElAbgabeCtKwh, p[1].ElAbgabeNichtHaushaltCtKwh)
	}
	// Leistungsgemessen: schon der Satz für sonstige Lieferungen, kein zweiter Satz.
	l := Pakete(st, Auswahl{Netzbereich: "niederoesterreich", Netzebene: 7, Tarifart: "leistungsgemessen_bis_10kw"}, "lokal")
	for _, x := range l {
		if x.GueltigAb == "2027-01-01" {
			continue
		}
		if x.ElAbgabeCtKwh == nil || *x.ElAbgabeCtKwh != 0.82 || x.ElAbgabeNichtHaushaltCtKwh != nil {
			t.Errorf("leistungsgemessen %s: %+v", x.GueltigAb, x)
		}
	}
}
