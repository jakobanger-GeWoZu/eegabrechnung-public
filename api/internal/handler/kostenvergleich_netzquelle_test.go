package handler

import (
	"testing"

	"github.com/lutzerb/eegabrechnung/internal/kostenvergleich"
	"github.com/lutzerb/eegabrechnung/internal/repository"
)

// Netzwerte aus dem E-Control-Tarifkalkulator gelten nur, solange es keine Zeile aus der
// Datenquelle oder von Hand gibt; Lieferant und Einspeisung kommen weiter aus der neuesten Zeile.
func TestTarifMitNetzEControlNurNotbehelf(t *testing.T) {
	red := 57.0
	quelle := repository.KVTarifZeile{GueltigAb: "2026-01-01", Quelle: "netzentgelte", NetzQuelle: "netzentgelte-at x",
		NetzReduktionPct: &red, Tarif: kostenvergleich.Tarif{LieferantCtKwh: 14, NetzArbeitCtKwh: 8.79, NetzFixEurJahr: 40, ElAbgabeCtKwh: 0.1}}
	ec := repository.KVTarifZeile{GueltigAb: "2026-12-01", Quelle: "econtrol", NetzQuelle: kvNetzQuelleEControl,
		Tarif: kostenvergleich.Tarif{LieferantCtKwh: 16, EinspeiseCtKwh: 7, NetzArbeitCtKwh: 9.5, NetzFixEurJahr: 55, ElAbgabeCtKwh: 1.5}}
	altEC := repository.KVTarifZeile{GueltigAb: "2026-12-01", Quelle: "econtrol", Tarif: ec.Tarif} // vor der Änderung gespeichert

	for _, e := range []repository.KVTarifZeile{ec, altEC} {
		z, fallback := tarifMitNetz([]repository.KVTarifZeile{e, quelle}, kvMitgliedNetz{}, "2026-12-01")
		if z == nil || fallback || z.Tarif.LieferantCtKwh != 16 || z.Tarif.EinspeiseCtKwh != 7 ||
			z.Tarif.NetzArbeitCtKwh != 8.79 || z.Tarif.NetzFixEurJahr != 40 || z.Tarif.ElAbgabeCtKwh != 0.1 || z.NetzReduktionPct == nil || *z.NetzReduktionPct != 57 {
			t.Errorf("mit Datenquelle: %+v %v", z, fallback)
		}
		// Ohne Zeile aus der Datenquelle: Notbehelf mit den E-Control-Werten.
		z, fallback = tarifMitNetz([]repository.KVTarifZeile{e}, kvMitgliedNetz{}, "2026-12-01")
		if z == nil || !fallback || z.Tarif.NetzArbeitCtKwh != 9.5 {
			t.Errorf("ohne Datenquelle: %+v %v", z, fallback)
		}
	}
	// Vor dem E-Control-Abruf gilt die ältere Zeile unverändert.
	if z, fb := tarifMitNetz([]repository.KVTarifZeile{ec, quelle}, kvMitgliedNetz{}, "2026-11-01"); z == nil || fb || z.Tarif.LieferantCtKwh != 14 {
		t.Errorf("November: %+v", z)
	}
	if netzAutoritativ(ec) || netzAutoritativ(altEC) || !netzAutoritativ(quelle) || !netzAutoritativ(repository.KVTarifZeile{Quelle: "manuell"}) {
		t.Error("netzAutoritativ")
	}
}
