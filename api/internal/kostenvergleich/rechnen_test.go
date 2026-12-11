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

// Einspeisung eines umsatzsteuerpflichtigen Mitglieds: Gutschrift der EEG und Erlös beim
// Abnehmer tragen dieselbe Umsatzsteuer (die des Mitglieds als Verkäufer).
func TestEinspeisungDieselbeUSt(t *testing.T) {
	for _, pct := range []float64{13, 20} {
		f := 1 + pct/100
		tarif := Tarif{EinspeiseCtKwh: 6, EinspeiseUStPct: pct}
		m := Mengen{ErzeugungKwh: 1000, EEGEinspeisungKwh: 300, Monatsanteil: 1}
		// EEG schreibt 300 kWh × 10 ct netto gut, brutto mit derselben USt.
		e := Rechne(m, tarif, Regeln{}, EEGBetraege{GutschriftEur: 30 * f})
		nah(t, "ohne", e.EinspeisungOhneEEG.SummeEur, 60*f)
		nah(t, "mit Abnehmer", e.EinspeisungMitEEG.AbnehmerEur, 42*f)
		nah(t, "mit EEG", e.EinspeisungMitEEG.EEGEur, 30*f)
		// Mehrerlös netto 12 €, brutto mit derselben USt — nicht 12 € + USt der Gutschrift allein.
		nah(t, "Mehrerlös", e.MehrerloesEur, 12*f)
	}
}

func TestErmaessigterArbeitspreisGerundet(t *testing.T) {
	// 5,95 × 0,72 = 4,284 → 4,28; 5,95 × 0,43 = 2,5585 → 2,56; 8,33 × 0,5 = 4,165 → 4,17
	for _, c := range []struct{ ap, pct, want float64 }{{5.95, 28, 4.28}, {5.95, 57, 2.56}, {8.33, 50, 4.17}, {7, 0, 7}, {7, 100, 0}} {
		if got := ErmaessigterArbeitspreis(c.ap, c.pct); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("ErmaessigterArbeitspreis(%v, %v) = %v, want %v", c.ap, c.pct, got, c.want)
		}
	}
	// Im Vergleich wird mit dem gerundeten Preis gerechnet: 1000 kWh × 2,56 ct = 25,60 €
	e := Rechne(Mengen{VerbrauchKwh: 1000, EEGBezugKwh: 1000, Monatsanteil: 1}, Tarif{NetzArbeitCtKwh: 5.95}, Regeln{NetzReduktionPct: 57}, EEGBetraege{})
	nah(t, "Netz mit", e.BezugMitEEG.NetzEur, 25.60)
}

func TestFixkostenJeBezugszaehlpunkt(t *testing.T) {
	tarif := Tarif{LieferantGrundEur: 120, NetzFixEurJahr: 60, FoerderpauschaleEur: 12}
	// reiner Erzeuger: keine Bezugs-Fixkosten
	e := Rechne(Mengen{ErzeugungKwh: 100, Monatsanteil: 1}, tarif, Regeln{}, EEGBetraege{})
	nah(t, "Erzeuger ohne", e.BezugOhneEEG.SummeEur, 0)
	nah(t, "Erzeuger mit", e.BezugMitEEG.SummeEur, 0)
	// zwei Bezugs-Zählpunkte: doppelte Fixkosten
	e = Rechne(Mengen{VerbrauchKwh: 100, Monatsanteil: 1, BezugZaehlpunkte: 2}, tarif, Regeln{}, EEGBetraege{})
	nah(t, "Grundpreis 2 ZP", e.BezugOhneEEG.LieferantEur, 20)
	nah(t, "Netz fix 2 ZP", e.BezugOhneEEG.NetzEur, 10)
	nah(t, "Förderpauschale 2 ZP", e.BezugOhneEEG.AbgabenEur, 2)
}

func TestStandardRegelnErmaessigungOffen(t *testing.T) {
	for typ, offen := range map[string]bool{"EEG": false, "BEG": false, "GEA": true, "P2P": true, "EVA": true} {
		if got := StandardRegeln(typ, "").NetzReduktionOffen; got != offen {
			t.Errorf("%s: NetzReduktionOffen = %v, want %v", typ, got, offen)
		}
	}
}
