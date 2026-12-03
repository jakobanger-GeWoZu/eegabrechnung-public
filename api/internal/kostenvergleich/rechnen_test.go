package kostenvergleich

import (
	"math"
	"testing"
)

func nah(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 0.005 {
		t.Errorf("%s = %.4f, want %.4f", name, got, want)
	}
}

// Rechenbeispiel aus dem Konzept (netto, also USt 0): 3.500 kWh, 700 kWh aus der EEG,
// regionale EEG. Abgaben 1,5 ct/kWh setzen sich hier aus Elektrizitätsabgabe und
// Förderbeitrag zusammen, beide entfallen für den EEG-Anteil.
func TestRechenbeispielKonzept(t *testing.T) {
	tarif := Tarif{
		LieferantCtKwh: 15, LieferantGrundEur: 30,
		NetzArbeitCtKwh: 7, NetzVerlustCtKwh: 0.9, NetzFixEurJahr: 80,
		ElAbgabeCtKwh: 1.0, FoerderbeitragCtKwh: 0.5,
	}
	m := Mengen{VerbrauchKwh: 3500, EEGBezugKwh: 700, Monatsanteil: 12}
	e := Rechne(m, tarif, StandardRegeln("EEG", "RC_R"), EEGBetraege{BezugEur: 101})

	nah(t, "ohne Lieferant", e.BezugOhneEEG.LieferantEur, 555)
	nah(t, "ohne Netz", e.BezugOhneEEG.NetzEur, 356.5)
	nah(t, "ohne Abgaben", e.BezugOhneEEG.AbgabenEur, 52.5)
	nah(t, "ohne Summe", e.BezugOhneEEG.SummeEur, 964)
	nah(t, "mit Lieferant", e.BezugMitEEG.LieferantEur, 450)
	nah(t, "mit Netz", e.BezugMitEEG.NetzEur, 342.78)
	nah(t, "mit Abgaben", e.BezugMitEEG.AbgabenEur, 42)
	nah(t, "mit Summe", e.BezugMitEEG.SummeEur, 935.78)
	nah(t, "Ersparnis", e.ErsparnisEur, 28.22)
}

func TestLokalUndUSt(t *testing.T) {
	tarif := Tarif{NetzArbeitCtKwh: 10, UStPct: 20}
	m := Mengen{VerbrauchKwh: 100, EEGBezugKwh: 100, Monatsanteil: 1}
	e := Rechne(m, tarif, StandardRegeln("EEG", "RC_L"), EEGBetraege{})
	// 100 kWh × 10 ct × (1 − 0,57) × 1,2 = 5,16 €
	nah(t, "Netz lokal", e.BezugMitEEG.NetzEur, 5.16)
	nah(t, "Netz ohne", e.BezugOhneEEG.NetzEur, 12)
}

func TestBEGOhneBefreiung(t *testing.T) {
	tarif := Tarif{NetzArbeitCtKwh: 10, ElAbgabeCtKwh: 1.5}
	m := Mengen{VerbrauchKwh: 100, EEGBezugKwh: 40, Monatsanteil: 1}
	e := Rechne(m, tarif, StandardRegeln("BEG", "CC"), EEGBetraege{})
	nah(t, "Netz", e.BezugMitEEG.NetzEur, 10)
	nah(t, "Abgaben", e.BezugMitEEG.AbgabenEur, 1.5)
	nah(t, "Ersparnis", e.ErsparnisEur, 0)
}

func TestEinspeisung(t *testing.T) {
	tarif := Tarif{EinspeiseCtKwh: 6}
	m := Mengen{ErzeugungKwh: 1000, EEGEinspeisungKwh: 300, Monatsanteil: 1}
	e := Rechne(m, tarif, Regeln{}, EEGBetraege{GutschriftEur: 30})
	nah(t, "ohne", e.EinspeisungOhneEEG.SummeEur, 60)
	nah(t, "mit Abnehmer", e.EinspeisungMitEEG.AbnehmerEur, 42)
	nah(t, "mit Summe", e.EinspeisungMitEEG.SummeEur, 72)
	nah(t, "Mehrerlös", e.MehrerloesEur, 12)
	nah(t, "Vorteil", e.VorteilEur, 12)
}

func TestFixkostenAnteilUndKappung(t *testing.T) {
	tarif := Tarif{LieferantGrundEur: 120, NetzFixEurJahr: 60}
	// halber Monat, EEG-Anteil größer als Verbrauch wird gekappt
	m := Mengen{VerbrauchKwh: 10, EEGBezugKwh: 50, Monatsanteil: 0.5}
	e := Rechne(m, tarif, Regeln{}, EEGBetraege{})
	nah(t, "Grundpreis", e.BezugOhneEEG.LieferantEur, 5)
	nah(t, "Netz fix", e.BezugOhneEEG.NetzEur, 2.5)
	nah(t, "Grundpreis mit", e.BezugMitEEG.LieferantEur, 5)
	sum := Addiere(e, e)
	nah(t, "Summe 2x", sum.BezugOhneEEG.SummeEur, 15)
}
