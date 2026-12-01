package econtrol

import (
	"errors"
	"math"
	"sort"
	"strings"
)

// NetzAbgaben sind die Netzentgelte, Steuern und Abgaben eines Netzgebiets in der
// Form, mit der der Kostenvergleich rechnet (netto; ct/kWh bzw. €/Jahr).
type NetzAbgaben struct {
	NetzArbeitCtKwh     float64 `json:"netz_arbeit_ct_kwh"`
	NetzVerlustCtKwh    float64 `json:"netz_verlust_ct_kwh"`
	NetzFixEurJahr      float64 `json:"netz_fix_eur_jahr"`
	ElAbgabeCtKwh       float64 `json:"elektrizitaetsabgabe_ct_kwh"`
	FoerderbeitragCtKwh float64 `json:"foerderbeitrag_ct_kwh"`
	FoerderpauschaleEur float64 `json:"foerderpauschale_eur_jahr"`
	WeitereCtKwh        float64 `json:"weitere_abgaben_ct_kwh"`
	WeitereEurJahr      float64 `json:"weitere_abgaben_eur_jahr"`
	UStPct              float64 `json:"ust_pct"`
	// Brutto-Jahressumme Netz + Abgaben beim ersten Verbrauch, wie im Tarifkalkulator.
	BruttoJahrEur float64 `json:"brutto_jahr_eur"`
	VerbrauchKwh  float64 `json:"verbrauch_kwh"`
}

// Produkt ist ein Lieferantenprodukt mit abgeleitetem Arbeits- und Grundpreis (netto).
type Produkt struct {
	ID            int64   `json:"id"`
	Name          string  `json:"name"`
	Marke         string  `json:"marke"`
	Typ           string  `json:"typ"`
	CtKwh         float64 `json:"ct_kwh"`
	GrundEurJahr  float64 `json:"grund_eur_jahr"`
	BruttoJahrEur float64 `json:"brutto_jahr_eur"` // wie im Tarifkalkulator (Energie + Netz bzw. Vergütung)
	Link          string  `json:"link,omitempty"`
}

var ErrKeineNetzkosten = errors.New("keine Netzkosten in der Antwort")

func val(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

// linear trennt einen Jahresbetrag (Cent) in Anteil je kWh (ct/kWh) und Fixanteil (€/Jahr)
// aus zwei Abfragen mit verschiedenem Verbrauch.
func linear(c1, v1, c2, v2 float64) (ctKwh, eurJahr float64) {
	if v1 == v2 {
		return c1 / v1, 0
	}
	ctKwh = (c1 - c2) / (v1 - v2)
	eurJahr = (c1 - ctKwh*v1) / 100
	if math.Abs(eurJahr) < 0.005 {
		eurJahr = 0
	}
	if math.Abs(ctKwh) < 1e-9 {
		ctKwh = 0
	}
	return ctKwh, eurJahr
}

func ersteNetzkosten(r *ProductsRating) *GridCosts {
	if r == nil {
		return nil
	}
	for i := range r.RatedProducts {
		g := &r.RatedProducts[i].Grid
		if g.GridUsageRate != nil {
			return g
		}
	}
	return nil
}

func feeArt(name string) string {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "elektrizitätsabgabe") || strings.Contains(n, "elektrizitaetsabgabe"):
		return "elabgabe"
	case strings.Contains(n, "förderbeitrag") || strings.Contains(n, "foerderbeitrag"):
		return "foerderbeitrag"
	case strings.Contains(n, "förderpauschale") || strings.Contains(n, "foerderpauschale"):
		return "foerderpauschale"
	}
	return "weitere"
}

// LeiteNetzAbgabenAb trennt die Netzkosten zweier Abfragen (Verbrauch v1, v2 in kWh)
// in Arbeits- und Fixanteile. Die Netzkosten sind im Netzgebiet für alle Produkte gleich.
func LeiteNetzAbgabenAb(r1 *ProductsRating, v1 float64, r2 *ProductsRating, v2 float64) (NetzAbgaben, error) {
	g1, g2 := ersteNetzkosten(r1), ersteNetzkosten(r2)
	if g1 == nil || g2 == nil || v1 <= 0 || v2 <= 0 {
		return NetzAbgaben{}, ErrKeineNetzkosten
	}
	var n NetzAbgaben
	n.VerbrauchKwh = v1
	n.BruttoJahrEur = val(g1.TotalGrossSum) / 100
	n.UStPct = math.Round(val(g1.TaxRate)*10000) / 100

	var f1, f2 float64
	n.NetzArbeitCtKwh, f1 = linear(val(g1.GridUsageRate), v1, val(g2.GridUsageRate), v2)
	n.NetzVerlustCtKwh, f2 = linear(val(g1.GridLossRate), v1, val(g2.GridLossRate), v2)
	// Grundpauschale und Messentgelt; ein Fixanteil in Arbeits-/Verlustentgelt käme dazu.
	b, bf := linear(val(g1.GridBaseRate)+val(g1.MeterRateNetSum), v1, val(g2.GridBaseRate)+val(g2.MeterRateNetSum), v2)
	n.NetzFixEurJahr = bf + f1 + f2
	n.NetzArbeitCtKwh += b // verbrauchsabhängige Grundpauschale (z. B. gestaffelt) zählt zur Arbeit

	sum := func(g *GridCosts, art string) float64 {
		var s float64
		for _, f := range g.CalculatedFees {
			if feeArt(f.Name) == art {
				s += f.Value
			}
		}
		return s
	}
	var x float64
	n.ElAbgabeCtKwh, x = linear(sum(g1, "elabgabe"), v1, sum(g2, "elabgabe"), v2)
	n.WeitereEurJahr += x
	n.FoerderbeitragCtKwh, x = linear(sum(g1, "foerderbeitrag"), v1, sum(g2, "foerderbeitrag"), v2)
	n.WeitereEurJahr += x
	pk, pf := linear(sum(g1, "foerderpauschale"), v1, sum(g2, "foerderpauschale"), v2)
	n.FoerderpauschaleEur = pf
	n.WeitereCtKwh += pk
	wk, wf := linear(sum(g1, "weitere"), v1, sum(g2, "weitere"), v2)
	n.WeitereCtKwh += wk
	n.WeitereEurJahr += wf

	r4 := func(v float64) float64 { return math.Round(v*10000) / 10000 }
	r2d := func(v float64) float64 { return math.Round(v*100) / 100 }
	n.NetzArbeitCtKwh, n.NetzVerlustCtKwh = r4(n.NetzArbeitCtKwh), r4(n.NetzVerlustCtKwh)
	n.ElAbgabeCtKwh, n.FoerderbeitragCtKwh, n.WeitereCtKwh = r4(n.ElAbgabeCtKwh), r4(n.FoerderbeitragCtKwh), r4(n.WeitereCtKwh)
	n.NetzFixEurJahr, n.FoerderpauschaleEur, n.WeitereEurJahr = r2d(n.NetzFixEurJahr), r2d(n.FoerderpauschaleEur), r2d(n.WeitereEurJahr)
	return n, nil
}

func link(p RatedProduct) string {
	if p.ChangeLink != nil {
		return p.ChangeLink.Link
	}
	return ""
}

func berechenbar(p RatedProduct) bool {
	return p.Energy.ComplexPrice == nil && p.RateZoningType != "COMPLEX" && p.Energy.EnergyRateTotal != 0
}

// BezugsProdukte der Marke brandID (0 = alle) mit Arbeitspreis aus zwei Abfragen,
// sortiert nach Bruttojahreskosten (günstigstes zuerst).
func BezugsProdukte(r1 *ProductsRating, v1 float64, r2 *ProductsRating, v2 float64, brandID int64) []Produkt {
	zweite := map[int64]RatedProduct{}
	if r2 != nil {
		for _, p := range r2.RatedProducts {
			zweite[p.ID] = p
		}
	}
	out := []Produkt{}
	if r1 == nil {
		return out
	}
	for _, p := range r1.RatedProducts {
		if (brandID != 0 && p.BrandID != brandID) || !berechenbar(p) || p.ProductType == "FEED_IN" {
			continue
		}
		ctKwh := p.Energy.EnergyRateTotal / v1
		if q, ok := zweite[p.ID]; ok && v1 != v2 {
			ctKwh, _ = linear(p.Energy.EnergyRateTotal, v1, q.Energy.EnergyRateTotal, v2)
		}
		out = append(out, Produkt{ID: p.ID, Name: p.ProductName, Marke: p.BrandName, Typ: p.ProductType,
			CtKwh: math.Round(ctKwh*10000) / 10000, GrundEurJahr: math.Round(p.Energy.BaseRate) / 100,
			BruttoJahrEur: math.Round(p.AnnualGrossRate) / 100, Link: link(p)})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].BruttoJahrEur < out[j].BruttoJahrEur })
	return out
}

// EinspeiseProdukte der Marke brandID (0 = alle): Vergütung in ct/kWh (positiv),
// Jahresgebühr als GrundEurJahr. Produkte ohne berechenbaren Preis (Floater) fehlen.
// Sortiert nach Vergütung, höchste zuerst.
func EinspeiseProdukte(r *ProductsRating, kwh float64, brandID int64) []Produkt {
	out := []Produkt{}
	if r == nil || kwh <= 0 {
		return out
	}
	for _, p := range r.RatedProducts {
		if (brandID != 0 && p.BrandID != brandID) || !berechenbar(p) || p.ProductType != "FEED_IN" {
			continue
		}
		out = append(out, Produkt{ID: p.ID, Name: p.ProductName, Marke: p.BrandName, Typ: p.ProductType,
			CtKwh: math.Round(-p.Energy.EnergyRateTotal/kwh*10000) / 10000, GrundEurJahr: math.Round(p.Energy.BaseRate) / 100,
			BruttoJahrEur: math.Round(-p.AnnualGrossRate) / 100, Link: link(p)})
	}
	if len(out) == 0 && brandID != 0 {
		// Der örtliche Versorger hat kein rechenbares Einspeiseprodukt: alle Anbieter zeigen.
		return EinspeiseProdukte(r, kwh, 0)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CtKwh > out[j].CtKwh })
	return out
}

// Marktspanne: günstigstes und durchschnittliches rechenbares Bezugsprodukt aller
// Anbieter im Netzgebiet, für die Schwankungsbreite der Ersparnis.
type Marktspanne struct {
	Anzahl          int     `json:"anzahl"`
	MinName         string  `json:"min_name"`
	MinMarke        string  `json:"min_marke"`
	MinCtKwh        float64 `json:"min_ct_kwh"`
	MinGrundEurJahr float64 `json:"min_grund_eur_jahr"`
	AvgCtKwh        float64 `json:"avg_ct_kwh"`
	AvgGrundEurJahr float64 `json:"avg_grund_eur_jahr"`
}

// MarktspanneBezug aus allen Bezugsprodukten (sortiert wie BezugsProdukte, günstigstes
// zuerst). Durchschnitt = arithmetisches Mittel von Arbeits- und Grundpreis.
func MarktspanneBezug(alle []Produkt) Marktspanne {
	m := Marktspanne{Anzahl: len(alle)}
	if len(alle) == 0 {
		return m
	}
	m.MinName, m.MinMarke, m.MinCtKwh, m.MinGrundEurJahr = alle[0].Name, alle[0].Marke, alle[0].CtKwh, alle[0].GrundEurJahr
	var ct, grund float64
	for _, p := range alle {
		ct += p.CtKwh
		grund += p.GrundEurJahr
	}
	n := float64(len(alle))
	m.AvgCtKwh = math.Round(ct/n*10000) / 10000
	m.AvgGrundEurJahr = math.Round(grund/n*100) / 100
	return m
}

// MarktspanneEinspeisung: höchste und durchschnittliche Vergütung (ct/kWh) aller
// rechenbaren Einspeiseprodukte im Netzgebiet.
func MarktspanneEinspeisung(alle []Produkt) (maxCt, avgCt float64) {
	if len(alle) == 0 {
		return 0, 0
	}
	var sum float64
	for _, p := range alle {
		sum += p.CtKwh
		if p.CtKwh > maxCt {
			maxCt = p.CtKwh
		}
	}
	return maxCt, math.Round(sum/float64(len(alle))*10000) / 10000
}
