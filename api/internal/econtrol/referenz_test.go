package econtrol

import (
	"encoding/json"
	"math"
	"testing"
)

func fp(v float64) *float64 { return &v }

// Werte aus der Testumgebung (PLZ 2700, 3.500 kWh, 01.12.2026). Für die zweite Abfrage
// (2.000 kWh) sind die Arbeitsanteile linear skaliert.
func rating(v float64) *ProductsRating {
	k := v / 3500
	return &ProductsRating{RatedProducts: []RatedProduct{
		{ID: 1265079, ProductType: "MAIN", ProductName: "Optima Aktiv", BrandID: 2401, BrandName: "EVN Energievertrieb",
			AnnualGrossRate: 189246.72 * k, RateZoningType: "STANDARD",
			Energy: EnergyCosts{EnergyRateTotal: 106155 * k, BaseRate: 6624},
			Grid: GridCosts{GridUsageRate: fp(30765 * k), GridLossRate: fp(1344 * k), GridBaseRate: fp(5400), MeterRateNetSum: fp(2616),
				TaxRate: fp(0.2), TotalGrossSum: fp(53911.92),
				CalculatedFees: []CalculatedFee{{Name: "Elektrizitätsabgabe", Value: 350 * k}, {Name: "Erneuerbaren-Förderbeitrag", Value: 2549.6 * k}, {Name: "Erneuerbaren-Förderpauschale", Value: 1902}}}},
		{ID: 1, ProductType: "MAIN", BrandID: 99, Energy: EnergyCosts{EnergyRateTotal: 5}},
	}}
}

func nah(t *testing.T, n string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 0.0005 {
		t.Errorf("%s = %v, want %v", n, got, want)
	}
}

func TestLeiteNetzAbgabenAb(t *testing.T) {
	n, err := LeiteNetzAbgabenAb(rating(3500), 3500, rating(2000), 2000)
	if err != nil {
		t.Fatal(err)
	}
	nah(t, "arbeit", n.NetzArbeitCtKwh, 8.79)
	nah(t, "verlust", n.NetzVerlustCtKwh, 0.384)
	nah(t, "fix", n.NetzFixEurJahr, 80.16)
	nah(t, "elabg", n.ElAbgabeCtKwh, 0.1)
	nah(t, "foerderbeitrag", n.FoerderbeitragCtKwh, 0.7285)
	nah(t, "pauschale", n.FoerderpauschaleEur, 19.02)
	nah(t, "weitere", n.WeitereCtKwh+n.WeitereEurJahr, 0)
	nah(t, "ust", n.UStPct, 20)
}

func TestProdukte(t *testing.T) {
	p := BezugsProdukte(rating(3500), 3500, rating(2000), 2000, 2401)
	if len(p) != 1 || p[0].Name != "Optima Aktiv" {
		t.Fatalf("produkte: %+v", p)
	}
	nah(t, "ct", p[0].CtKwh, 30.33)
	nah(t, "grund", p[0].GrundEurJahr, 66.24)

	var r ProductsRating
	_ = json.Unmarshal([]byte(`{"ratedProducts":[{"id":1266037,"productType":"FEED_IN","productName":"SonnenStrom Monat Mega","brandId":2401,"annualGrossRate":-32790,"rateZoningType":"STANDARD","calculatedProductEnergyCosts":{"energyRateTotal":-32790,"baseRate":0,"complexPrice":null},"calculatedGridCosts":{"gridUsageRate":null}},{"id":5,"productType":"FEED_IN","brandId":2401,"rateZoningType":"STANDARD","calculatedProductEnergyCosts":{"energyRateTotal":0,"complexPrice":"Floater"}}]}`), &r)
	e := EinspeiseProdukte(&r, 3000, 2401)
	if len(e) != 1 {
		t.Fatalf("einspeisung: %+v", e)
	}
	nah(t, "einspeise ct", e[0].CtKwh, 10.93)
}

func TestMarktspanneBezug(t *testing.T) {
	if m := MarktspanneBezug(nil); m.Anzahl != 0 || m.AvgCtKwh != 0 {
		t.Fatalf("leer: %+v", m)
	}
	m := MarktspanneBezug([]Produkt{
		{Name: "Billig", Marke: "A", CtKwh: 12.9, GrundEurJahr: 70.8},
		{Name: "Mittel", Marke: "B", CtKwh: 20, GrundEurJahr: 40},
		{Name: "Teuer", Marke: "C", CtKwh: 30.33, GrundEurJahr: 66.24},
	})
	if m.Anzahl != 3 || m.MinName != "Billig" || m.MinCtKwh != 12.9 || m.MinGrundEurJahr != 70.8 {
		t.Fatalf("min: %+v", m)
	}
	if m.AvgCtKwh != 21.0767 || m.AvgGrundEurJahr != 59.01 {
		t.Fatalf("avg: %+v", m)
	}
}
