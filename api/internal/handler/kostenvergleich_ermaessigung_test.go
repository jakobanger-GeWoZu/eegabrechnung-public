package handler

import (
	"strings"
	"testing"

	"github.com/lutzerb/eegabrechnung/internal/kostenvergleich"
)

func TestErmaessigungFuer(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	eeg := kostenvergleich.StandardRegeln("EEG", "RC_L")
	gea := kostenvergleich.StandardRegeln("GEA", "")
	cases := []struct {
		name  string
		basis kostenvergleich.Regeln
		zeile *float64
		einst bool
		typ   string
		ebene int
		want  float64
		offen bool
	}{
		{"EEG Netzebene 7 eingebaut", eeg, nil, false, "EEG", 7, 57, false},
		{"EEG Zeile gewinnt", eeg, f(49), false, "EEG", 7, 49, false},
		{"EEG Netzebene 5 ohne Zeile offen", eeg, nil, false, "EEG", 5, 0, true},
		{"EEG Netzebene 5 aus Zeile", eeg, f(64), false, "EEG", 5, 64, false},
		{"EEG Netzebene 5 aus Einstellungen", kostenvergleich.Regeln{NetzReduktionPct: 30}, nil, true, "EEG", 5, 30, false},
		{"GEA ohne Zeile offen", gea, nil, false, "GEA", 7, 0, true},
		{"GEA mit Zeile", gea, f(100), false, "GEA", 7, 100, false},
		{"BEG ohne Ermäßigung, nicht offen", kostenvergleich.StandardRegeln("BEG", "CC"), nil, false, "BEG", 7, 0, false},
	}
	for _, c := range cases {
		r := ermaessigungFuer(c.basis, c.zeile, c.einst, c.typ, c.ebene)
		if r.NetzReduktionPct != c.want || r.NetzReduktionOffen != c.offen {
			t.Errorf("%s: got %v/%v, want %v/%v", c.name, r.NetzReduktionPct, r.NetzReduktionOffen, c.want, c.offen)
		}
	}
	if h := kvHinweisErmaessigungOffen("GEA", 7); !strings.Contains(h, "Gemeinschaftsart noch nicht hinterlegt") {
		t.Errorf("Hinweis GEA: %q", h)
	}
}

func TestElAbgabeJeRolle(t *testing.T) {
	for rolle, want := range map[string]struct {
		satz   float64
		unklar bool
	}{
		"privat": {0.1, false}, "": {0.1, false},
		"unternehmen": {0.82, false}, "verein": {0.82, false}, "gemeinde_bga": {0.82, false}, "gemeinde_hoheitlich": {0.82, false},
		"kleinunternehmer": {0.82, true}, "landwirt_pauschaliert": {0.82, true},
	} {
		h, u := kvHaushalt(rolle)
		tr := kostenvergleich.Tarif{ElAbgabeCtKwh: 0.1, ElAbgabeNichtHaushaltCtKwh: 0.82}
		elAbgabeFuerMitglied(&tr, h)
		if tr.ElAbgabeCtKwh != want.satz || u != want.unklar {
			t.Errorf("%q: Satz %v unklar %v, want %v %v", rolle, tr.ElAbgabeCtKwh, u, want.satz, want.unklar)
		}
	}
	// Ohne eigenen Satz bleibt der eine Satz für alle.
	tr := kostenvergleich.Tarif{ElAbgabeCtKwh: 1.5}
	elAbgabeFuerMitglied(&tr, false)
	if tr.ElAbgabeCtKwh != 1.5 {
		t.Errorf("Regelsatz geändert: %v", tr.ElAbgabeCtKwh)
	}
}

// Das Portal bekommt die Hinweise in Worten für Mitglieder, ohne Verwaltungsschritte.
func TestPortalHinweise(t *testing.T) {
	a := kvAntwort{Hinweise: []string{}}
	a.hinweis("Netzbereich für Netzbetreiber AT999000 unbekannt … Zuordnen unter Einstellungen › Kostenvergleich.", "Für einen Ihrer Zählpunkte …")
	a.hinweis("Verwaltung 2", "Für einen Ihrer Zählpunkte …") // gleiche Portal-Fassung nur einmal
	p := a.fuerPortal()
	if len(a.Hinweise) != 2 || len(p.Hinweise) != 1 || strings.Contains(p.Hinweise[0], "Einstellungen") || strings.Contains(p.Hinweise[0], "AT999000") {
		t.Errorf("Portal-Hinweise: %v / %v", a.Hinweise, p.Hinweise)
	}
	if leer := (kvAntwort{}).fuerPortal(); leer.Hinweise == nil {
		t.Error("Portal-Hinweise nil statt leer")
	}
}
