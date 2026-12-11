package handler

import (
	"testing"

	"github.com/lutzerb/eegabrechnung/internal/kostenvergleich"
	"github.com/lutzerb/eegabrechnung/internal/repository"
)

func TestTeilZeile(t *testing.T) {
	alt := &repository.KVTarifZeile{Quelle: "netzentgelte", NetzQuelle: "netzentgelte-at x", LieferantName: "Alt",
		Tarif: kostenvergleich.Tarif{NetzArbeitCtKwh: 5, ElAbgabeCtKwh: 0.1, UStPct: 20, LieferantCtKwh: 10, EinspeiseCtKwh: 7}}
	neu := repository.KVTarifZeile{Quelle: "manuell", LieferantName: "Neu",
		Tarif: kostenvergleich.Tarif{LieferantCtKwh: 14, EinspeiseCtKwh: 6, UStPct: 20}}

	z := teilZeile(alt, neu, "lieferant")
	if z.Tarif.NetzArbeitCtKwh != 5 || z.Tarif.ElAbgabeCtKwh != 0.1 || z.NetzQuelle != "netzentgelte-at x" || z.Quelle != "netzentgelte" {
		t.Fatalf("Netzwerte verloren: %+v", z)
	}
	if z.Tarif.LieferantCtKwh != 14 || z.Tarif.EinspeiseCtKwh != 6 || z.LieferantName != "Neu" {
		t.Fatalf("Lieferant nicht übernommen: %+v", z)
	}

	n2 := repository.KVTarifZeile{Quelle: "manuell", Tarif: kostenvergleich.Tarif{NetzArbeitCtKwh: 6, UStPct: 20}}
	z = teilZeile(alt, n2, "netz")
	if z.Tarif.NetzArbeitCtKwh != 6 || z.Tarif.ElAbgabeCtKwh != 0 || z.Tarif.LieferantCtKwh != 10 || z.NetzQuelle != "manuell" {
		t.Fatalf("Netz-Teil falsch: %+v", z)
	}

	z = teilZeile(nil, neu, "lieferant")
	if z.Tarif.NetzArbeitCtKwh != 0 || z.Tarif.LieferantCtKwh != 14 || z.Tarif.UStPct != 20 {
		t.Fatalf("neue Zeile falsch: %+v", z)
	}
}

// Lieferantenwerte von Hand in einer E-Control-Zeile: Zeile gilt danach als „von Hand“
// (Quellenangabe), die Netzwerte bleiben als E-Control-Kontrollwerte erkennbar.
func TestTeilZeileEControlWirdManuell(t *testing.T) {
	alt := &repository.KVTarifZeile{Quelle: "econtrol", Tarif: kostenvergleich.Tarif{NetzArbeitCtKwh: 9, LieferantCtKwh: 16}}
	z := teilZeile(alt, repository.KVTarifZeile{Quelle: "manuell", Tarif: kostenvergleich.Tarif{LieferantCtKwh: 14}}, "lieferant")
	if z.Quelle != "manuell" || z.NetzQuelle != kvNetzQuelleEControl || netzAutoritativ(z) {
		t.Fatalf("E-Control-Zeile nach Handeingabe: %+v", z)
	}
}
