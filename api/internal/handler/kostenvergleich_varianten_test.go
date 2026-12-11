package handler

import (
	"testing"

	"github.com/lutzerb/eegabrechnung/internal/kostenvergleich"
)

func TestKVVariantenAntwort(t *testing.T) {
	ve := func(v float64) kostenvergleich.Ergebnis { return kostenvergleich.Ergebnis{VorteilEur: v} }
	summe := map[string]kostenvergleich.Ergebnis{"landesversorger": ve(120), "durchschnitt": ve(80), "guenstigster": ve(30)}

	// Eigener Vertrag zuerst, Spanne über alle vollständigen Varianten.
	out, sp := kvVariantenAntwort(ve(150), true, summe, map[string]bool{}, true)
	if len(out) != 4 || out[0].Key != "vertrag" || out[1].Key != "landesversorger" || out[3].Key != "guenstigster" {
		t.Fatalf("reihenfolge: %+v", out)
	}
	if sp == nil || sp.MinKey != "guenstigster" || sp.MinVorteilEur != 30 || sp.MaxKey != "vertrag" || sp.MaxVorteilEur != 150 {
		t.Fatalf("spanne: %+v", sp)
	}

	// Unvollständige Varianten (fehlende Marktwerte) zählen nicht zur Spanne.
	out, sp = kvVariantenAntwort(ve(0), false, summe, map[string]bool{"guenstigster": true}, true)
	if len(out) != 3 || out[2].Vollstaendig {
		t.Fatalf("unvollständig: %+v", out)
	}
	if sp.MinKey != "durchschnitt" || sp.MaxKey != "landesversorger" {
		t.Fatalf("spanne ohne günstigstes: %+v", sp)
	}

	// Nicht alle Monate gerechnet: keine Spanne.
	if _, sp = kvVariantenAntwort(ve(0), false, summe, nil, false); sp != nil {
		t.Fatalf("spanne trotz Lücken: %+v", sp)
	}

	// Ohne Marktwerte nur der Landesversorger.
	out, sp = kvVariantenAntwort(ve(0), false, map[string]kostenvergleich.Ergebnis{"landesversorger": ve(50)}, nil, true)
	if len(out) != 1 || sp.MinVorteilEur != 50 || sp.MaxVorteilEur != 50 {
		t.Fatalf("nur landesversorger: %+v %+v", out, sp)
	}
}

// Der Landesversorger heißt nur so, wenn Lieferanten- und Einspeisepreis in allen Monaten
// aus dem Tarifkalkulator stammen; ein eigener Vertrag zählt dabei nicht.
func TestVariantenBeschriftenNachHerkunft(t *testing.T) {
	ec := kvHerkunft{Art: "econtrol"}
	man := kvHerkunft{Art: "manuell"}
	mit := kvHerkunft{Art: "mitglied"}
	neu := func() []kvVariante {
		return []kvVariante{{Key: "landesversorger", Label: "Örtlicher Landesversorger"}, {Key: "durchschnitt", Label: "Durchschnitt aller Angebote"}}
	}
	v := neu()
	kvVariantenBeschriften(v, []kvHerkunft{ec, mit}, nil, []kvHerkunft{ec}, false)
	if v[0].Label != "Örtlicher Landesversorger" || v[1].Label != "Durchschnitt aller Angebote" {
		t.Fatalf("nur E-Control: %+v", v)
	}
	v = neu()
	kvVariantenBeschriften(v, []kvHerkunft{man, ec}, nil, []kvHerkunft{ec}, false)
	if v[0].Label == "Örtlicher Landesversorger" || v[1].Label != "Durchschnitt aller Angebote" {
		t.Fatalf("gemischt: %+v", v)
	}
	v = neu()
	kvVariantenBeschriften(v, nil, []kvHerkunft{man}, []kvHerkunft{man}, true)
	if v[0].Label != "Richtwert der EEG (Lieferant laut Eingabe der Verwaltung) – Ersatzwert aus einem anderen Netzbereich" {
		t.Fatalf("Einspeisung von Hand, anderes Netz: %q", v[0].Label)
	}
}
