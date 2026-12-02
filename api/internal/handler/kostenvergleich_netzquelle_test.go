package handler

import (
	"testing"

	"github.com/lutzerb/eegabrechnung/internal/kostenvergleich"
	"github.com/lutzerb/eegabrechnung/internal/repository"
)

// Netzwerte kommen nur aus der Datenquelle oder von Hand, Lieferant und Einspeisung aus der
// neuesten Zeile mit Lieferantenwerten (z. B. E-Control). Kein Rückgriff auf E-Control-Netzwerte.
func TestTarifMitNetzOhneRueckfall(t *testing.T) {
	red := 57.0
	quelle := repository.KVTarifZeile{GueltigAb: "2026-01-01", Quelle: "netzentgelte", NetzQuelle: "netzentgelte-at x",
		NetzReduktionPct: &red, Tarif: kostenvergleich.Tarif{NetzArbeitCtKwh: 8.79, NetzFixEurJahr: 40, ElAbgabeCtKwh: 0.1}}
	ec := repository.KVTarifZeile{GueltigAb: "2026-12-01", Quelle: "econtrol", NetzQuelle: kvNetzQuelleEControl, LieferantName: "EVN",
		Tarif: kostenvergleich.Tarif{LieferantCtKwh: 16, EinspeiseCtKwh: 7, NetzArbeitCtKwh: 9.5, NetzFixEurJahr: 55, ElAbgabeCtKwh: 1.5}}
	altEC := ec
	altEC.NetzQuelle = "" // vor der Änderung gespeichert

	for _, e := range []repository.KVTarifZeile{ec, altEC} {
		z, ohneNetz, lief := tarifMitNetz([]repository.KVTarifZeile{e, quelle}, kvMitgliedNetz{}, "2026-12-01")
		if z == nil || ohneNetz || lief == nil || z.Tarif.LieferantCtKwh != 16 || z.Tarif.EinspeiseCtKwh != 7 || z.LieferantName != "EVN" ||
			z.Tarif.NetzArbeitCtKwh != 8.79 || z.Tarif.NetzFixEurJahr != 40 || z.Tarif.ElAbgabeCtKwh != 0.1 || z.NetzReduktionPct == nil || *z.NetzReduktionPct != 57 {
			t.Errorf("mit Datenquelle: %+v %v", z, ohneNetz)
		}
		// Ohne Netzwerte aus der Datenquelle: nicht rechnen.
		if _, ohneNetz, _ := tarifMitNetz([]repository.KVTarifZeile{e}, kvMitgliedNetz{}, "2026-12-01"); !ohneNetz {
			t.Error("ohne Datenquelle darf nicht mit E-Control-Netzwerten gerechnet werden")
		}
	}
	// Vor dem E-Control-Abruf: Netzwerte da, Lieferant fehlt.
	if z, ohneNetz, lief := tarifMitNetz([]repository.KVTarifZeile{ec, quelle}, kvMitgliedNetz{}, "2026-11-01"); z == nil || ohneNetz || lief != nil || z.Tarif.LieferantCtKwh != 0 {
		t.Errorf("November: %+v %v", z, lief)
	}
	// Mitglied außerhalb des Hauptnetzbereichs: allgemeine Zeile reicht nicht.
	if _, ohneNetz, _ := tarifMitNetz([]repository.KVTarifZeile{ec, quelle}, kvMitgliedNetz{Bereiche: []string{"wien"}, MinPasst: 4}, "2026-12-01"); !ohneNetz {
		t.Error("Wien darf nicht mit den allgemeinen Netzwerten rechnen")
	}
	if netzAutoritativ(ec) || netzAutoritativ(altEC) || !netzAutoritativ(quelle) ||
		netzAutoritativ(repository.KVTarifZeile{Quelle: "manuell", Tarif: kostenvergleich.Tarif{LieferantCtKwh: 14}}) ||
		!netzAutoritativ(repository.KVTarifZeile{Quelle: "manuell", Tarif: kostenvergleich.Tarif{NetzArbeitCtKwh: 7}}) {
		t.Error("netzAutoritativ")
	}
}
