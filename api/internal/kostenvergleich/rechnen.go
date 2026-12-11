// Package kostenvergleich rechnet je Mitglied und Monat nach, was Stromlieferant,
// Netzbetreiber und EEG verrechnen sollten, und vergleicht das mit den Kosten ohne
// EEG. Für Erzeuger vergleicht es den Erlös aus der EEG mit dem Verkauf derselben
// Menge an einen Abnehmer.
//
// Das Paket rechnet nur. Mengen kommen aus den Messdaten, der EEG-Betrag aus dem
// Probelauf der Abrechnung, Preise aus den Referenzwerten der EEG (E-Control-
// Tarifkalkulator oder von Hand) und dem Vertrag des Mitglieds.
//
// Alle Energiemengen in kWh, Preise in ct/kWh netto bzw. €/Jahr netto. Ergebnisse
// in € brutto (inkl. Umsatzsteuer), weil das Mitglied brutto zahlt. Bei der
// Einspeisung gilt auf beiden Seiten dieselbe Umsatzsteuer: die des Mitglieds als
// Verkäufer (EinspeiseUStPct, dieselbe Regel wie auf seiner EEG-Gutschrift). Ob eine
// Lieferung umsatzsteuerpflichtig ist und mit welchem Satz, hängt vom Verkäufer ab,
// nicht vom Abnehmer; ein Abnehmer zahlt daher dieselbe Steuer wie die EEG.
package kostenvergleich

import "math"

// Tarif sind die Preise, mit denen ein Monat gerechnet wird. Alle Werte netto.
type Tarif struct {
	// Lieferant (Energie)
	LieferantCtKwh    float64 `json:"lieferant_ct_kwh"`
	LieferantGrundEur float64 `json:"lieferant_grund_eur_jahr"`
	// Netzbetreiber
	NetzArbeitCtKwh  float64 `json:"netz_arbeit_ct_kwh"`  // Netznutzungsentgelt, Arbeitspreis
	NetzVerlustCtKwh float64 `json:"netz_verlust_ct_kwh"` // Netzverlustentgelt
	NetzFixEurJahr   float64 `json:"netz_fix_eur_jahr"`   // Grund-/Leistungspauschale + Messentgelt
	// Steuern und Abgaben
	ElAbgabeCtKwh float64 `json:"elektrizitaetsabgabe_ct_kwh"`
	// ElAbgabeNichtHaushaltCtKwh: Satz der Elektrizitätsabgabe für Mitglieder, die keine
	// Haushalte sind (Unternehmen, Vereine …), wenn er vom Satz oben abweicht (0 = gleich).
	// Der Handler setzt je Mitglied den passenden Satz in ElAbgabeCtKwh ein.
	ElAbgabeNichtHaushaltCtKwh float64 `json:"elektrizitaetsabgabe_nicht_haushalt_ct_kwh"`
	FoerderbeitragCtKwh        float64 `json:"foerderbeitrag_ct_kwh"`     // Erneuerbaren-Förderbeitrag
	FoerderpauschaleEur        float64 `json:"foerderpauschale_eur_jahr"` // Erneuerbaren-Förderpauschale
	SonstigeAbgabenPct         float64 `json:"sonstige_abgaben_pct"`      // z. B. Gebrauchsabgabe der Gemeinde, % auf Netz + Energie
	// Weitere Abgaben aus dem Tarifkalkulator, die keiner Spalte oben entsprechen (nicht befreit).
	WeitereCtKwh   float64 `json:"weitere_abgaben_ct_kwh"`
	WeitereEurJahr float64 `json:"weitere_abgaben_eur_jahr"`
	UStPct         float64 `json:"ust_pct"`
	// Einspeisung: Preis, den ein Abnehmer (Lieferant, OeMAG) für Überschuss zahlt, netto.
	EinspeiseCtKwh float64 `json:"einspeise_ct_kwh"`
	// EinspeiseUStPct: Umsatzsteuer des Mitglieds auf seine Einspeisung (0 bei Privatpersonen
	// und Kleinunternehmern, 13 bei pauschalierten Landwirten, 20 bei Regelbesteuerung).
	// Wird je Mitglied gesetzt (wie auf der EEG-Gutschrift), nicht gespeichert.
	EinspeiseUStPct float64 `json:"einspeise_ust_pct"`
	// Marktspanne für die Schwankungsbreite der Ersparnis (0 = unbekannt): günstigstes
	// und durchschnittliches rechenbares Produkt aller Anbieter im Netzgebiet.
	MarktMinCtKwh    float64 `json:"markt_min_ct_kwh"`
	MarktMinGrundEur float64 `json:"markt_min_grund_eur_jahr"`
	MarktAvgCtKwh    float64 `json:"markt_avg_ct_kwh"`
	MarktAvgGrundEur float64 `json:"markt_avg_grund_eur_jahr"`
	// Einspeisung: höchste und durchschnittliche Vergütung im Netzgebiet (0 = unbekannt).
	MarktEinspMaxCtKwh float64 `json:"markt_einspeise_max_ct_kwh"`
	MarktEinspAvgCtKwh float64 `json:"markt_einspeise_avg_ct_kwh"`
}

// Regeln beschreiben, was für den EEG-Anteil anders ist.
type Regeln struct {
	// NetzReduktionPct: Ermäßigung auf den Arbeitspreis des Netznutzungsentgelts
	// für Strom aus der Gemeinschaft (EEG lokal 57, regional 28, sonst 0).
	NetzReduktionPct float64 `json:"netz_reduktion_pct"`
	// NetzReduktionOffen: Für diese Gemeinschaftsart (oder Netzebene) ist keine Ermäßigung
	// hinterlegt. Gerechnet wird dann ohne Ermäßigung, der Monat wird markiert; das ist
	// keine Aussage, dass es keine Ermäßigung gibt.
	NetzReduktionOffen bool `json:"netz_reduktion_offen"`
	// ElAbgabeBefreit: Elektrizitätsabgabe entfällt für den EEG-Anteil.
	ElAbgabeBefreit bool `json:"elektrizitaetsabgabe_befreit"`
	// FoerderbeitragBefreit: Erneuerbaren-Förderbeitrag entfällt für den EEG-Anteil.
	FoerderbeitragBefreit bool `json:"foerderbeitrag_befreit"`
}

// Mengen eines Monats.
type Mengen struct {
	VerbrauchKwh      float64 `json:"verbrauch_kwh"`       // gesamter Verbrauch (wh_total, Bezug)
	EEGBezugKwh       float64 `json:"eeg_bezug_kwh"`       // davon aus der EEG (wh_self)
	ErzeugungKwh      float64 `json:"erzeugung_kwh"`       // gesamte Einspeisung (wh_total, Erzeugung)
	EEGEinspeisungKwh float64 `json:"eeg_einspeisung_kwh"` // davon an die EEG (wh_community)
	// Anteil des Monats, für den gerechnet wird (1 = ganzer Monat). Für Fixkosten.
	Monatsanteil float64 `json:"monatsanteil"`
	// BezugZaehlpunkte: Anzahl der Bezugs-Zählpunkte; Grundpreis, Netzpauschale und
	// Förderpauschale fallen je Zählpunkt an. 0 = ohne Bezug keine Fixkosten (reiner
	// Erzeuger), mit Bezug einer.
	BezugZaehlpunkte int `json:"bezug_zaehlpunkte"`
}

// EEGBetraege kommen aus dem Probelauf der Abrechnung, brutto.
type EEGBetraege struct {
	BezugEur      float64 `json:"bezug_eur"`      // was die EEG für Bezug und Gebühren verrechnet
	GutschriftEur float64 `json:"gutschrift_eur"` // was die EEG für die Einspeisung gutschreibt (inkl. USt laut Gutschrift)
}

// Kosten ist die Aufteilung der Bezugskosten, brutto.
type Kosten struct {
	LieferantEur float64 `json:"lieferant_eur"`
	NetzEur      float64 `json:"netz_eur"`
	AbgabenEur   float64 `json:"abgaben_eur"`
	EEGEur       float64 `json:"eeg_eur"`
	SummeEur     float64 `json:"summe_eur"`
}

// Erloes ist die Aufteilung der Einspeiseerlöse, brutto.
type Erloes struct {
	AbnehmerEur float64 `json:"abnehmer_eur"` // Verkauf an Lieferant/OeMAG
	EEGEur      float64 `json:"eeg_eur"`      // Gutschrift der EEG
	SummeEur    float64 `json:"summe_eur"`
}

// Ergebnis eines Monats oder eines Zeitraums.
type Ergebnis struct {
	BezugOhneEEG       Kosten  `json:"bezug_ohne_eeg"`
	BezugMitEEG        Kosten  `json:"bezug_mit_eeg"`
	ErsparnisEur       float64 `json:"ersparnis_eur"` // Bezug: ohne − mit (positiv = günstiger mit EEG)
	EinspeisungOhneEEG Erloes  `json:"einspeisung_ohne_eeg"`
	EinspeisungMitEEG  Erloes  `json:"einspeisung_mit_eeg"`
	MehrerloesEur      float64 `json:"mehrerloes_eur"` // Einspeisung: mit − ohne
	VorteilEur         float64 `json:"vorteil_eur"`    // Ersparnis + Mehrerlös
}

// Rechne vergleicht einen Monat.
func Rechne(m Mengen, t Tarif, r Regeln, eeg EEGBetraege) Ergebnis {
	ct := func(kwh, ctKwh float64) float64 { return kwh * ctKwh / 100 }
	f := m.Monatsanteil / 12
	if m.Monatsanteil <= 0 {
		f = 0
	}
	// Fixkosten je Bezugs-Zählpunkt.
	zp := float64(m.BezugZaehlpunkte)
	if zp <= 0 {
		zp = 0
		if m.VerbrauchKwh > 0 {
			zp = 1
		}
	}
	f *= zp
	ust := 1 + t.UStPct/100
	sonst := t.SonstigeAbgabenPct / 100

	c := math.Max(m.VerbrauchKwh, 0)
	s := math.Min(math.Max(m.EEGBezugKwh, 0), c)
	rest := c - s

	// Ohne EEG: alles vom Lieferanten, Netz und Abgaben voll.
	var ohne Kosten
	{
		energie := ct(c, t.LieferantCtKwh) + t.LieferantGrundEur*f
		netz := ct(c, t.NetzArbeitCtKwh+t.NetzVerlustCtKwh) + t.NetzFixEurJahr*f
		abg := ct(c, t.ElAbgabeCtKwh+t.FoerderbeitragCtKwh+t.WeitereCtKwh) + (t.FoerderpauschaleEur+t.WeitereEurJahr)*f + (energie+netz)*sonst
		ohne = Kosten{LieferantEur: energie * ust, NetzEur: netz * ust, AbgabenEur: abg * ust}
	}
	// Mit EEG: Lieferant nur Restbezug, Netz-Arbeitspreis für den EEG-Anteil ermäßigt,
	// befreite Abgaben nur auf den Restbezug.
	var mit Kosten
	{
		energie := ct(rest, t.LieferantCtKwh) + t.LieferantGrundEur*f
		red := math.Min(math.Max(r.NetzReduktionPct, 0), 100) / 100
		netz := ct(rest, t.NetzArbeitCtKwh) + ct(s, ErmaessigterArbeitspreis(t.NetzArbeitCtKwh, red*100)) + ct(c, t.NetzVerlustCtKwh) + t.NetzFixEurJahr*f
		elBasis, foBasis := c, c
		if r.ElAbgabeBefreit {
			elBasis = rest
		}
		if r.FoerderbeitragBefreit {
			foBasis = rest
		}
		abg := ct(elBasis, t.ElAbgabeCtKwh) + ct(foBasis, t.FoerderbeitragCtKwh) + ct(c, t.WeitereCtKwh) + (t.FoerderpauschaleEur+t.WeitereEurJahr)*f + (energie+netz)*sonst
		mit = Kosten{LieferantEur: energie * ust, NetzEur: netz * ust, AbgabenEur: abg * ust, EEGEur: eeg.BezugEur}
	}
	ohne.SummeEur = ohne.LieferantEur + ohne.NetzEur + ohne.AbgabenEur
	mit.SummeEur = mit.LieferantEur + mit.NetzEur + mit.AbgabenEur + mit.EEGEur

	// Einspeisung: ohne EEG alles an den Abnehmer, mit EEG der Rest. Der Abnehmer zahlt
	// dieselbe Umsatzsteuer wie die EEG auf ihrer Gutschrift (Steuer des Mitglieds).
	g := math.Max(m.ErzeugungKwh, 0)
	e := math.Min(math.Max(m.EEGEinspeisungKwh, 0), g)
	eUSt := 1 + math.Max(t.EinspeiseUStPct, 0)/100
	eOhne := Erloes{AbnehmerEur: ct(g, t.EinspeiseCtKwh) * eUSt}
	eOhne.SummeEur = eOhne.AbnehmerEur
	eMit := Erloes{AbnehmerEur: ct(g-e, t.EinspeiseCtKwh) * eUSt, EEGEur: eeg.GutschriftEur}
	eMit.SummeEur = eMit.AbnehmerEur + eMit.EEGEur

	res := Ergebnis{
		BezugOhneEEG: ohne, BezugMitEEG: mit,
		ErsparnisEur:       ohne.SummeEur - mit.SummeEur,
		EinspeisungOhneEEG: eOhne, EinspeisungMitEEG: eMit,
		MehrerloesEur: eMit.SummeEur - eOhne.SummeEur,
	}
	res.VorteilEur = res.ErsparnisEur + res.MehrerloesEur
	return res
}

// ErmaessigterArbeitspreis: Arbeitspreis des Netznutzungsentgelts nach der Ermäßigung für
// Energie aus der Gemeinschaft, kaufmännisch auf zwei Nachkommastellen in ct/kWh gerundet
// (so die Verordnung laut Datenquelle netzentgelte-at).
func ErmaessigterArbeitspreis(arbeitCtKwh, reduktionPct float64) float64 {
	v := arbeitCtKwh * (1 - math.Min(math.Max(reduktionPct, 0), 100)/100)
	// erst auf 6 Stellen, damit z. B. 4,165 nicht wegen der Gleitkommadarstellung abrundet
	v = math.Round(v*1e6) / 1e6
	return math.Round(v*100) / 100
}

// Addiere summiert Monatsergebnisse zu einem Zeitraum.
func Addiere(a, b Ergebnis) Ergebnis {
	ak := func(x, y Kosten) Kosten {
		return Kosten{x.LieferantEur + y.LieferantEur, x.NetzEur + y.NetzEur, x.AbgabenEur + y.AbgabenEur, x.EEGEur + y.EEGEur, x.SummeEur + y.SummeEur}
	}
	ae := func(x, y Erloes) Erloes {
		return Erloes{x.AbnehmerEur + y.AbnehmerEur, x.EEGEur + y.EEGEur, x.SummeEur + y.SummeEur}
	}
	return Ergebnis{
		BezugOhneEEG: ak(a.BezugOhneEEG, b.BezugOhneEEG), BezugMitEEG: ak(a.BezugMitEEG, b.BezugMitEEG),
		ErsparnisEur:       a.ErsparnisEur + b.ErsparnisEur,
		EinspeisungOhneEEG: ae(a.EinspeisungOhneEEG, b.EinspeisungOhneEEG), EinspeisungMitEEG: ae(a.EinspeisungMitEEG, b.EinspeisungMitEEG),
		MehrerloesEur: a.MehrerloesEur + b.MehrerloesEur,
		VorteilEur:    a.VorteilEur + b.VorteilEur,
	}
}

// Runde rundet alle Beträge auf Cent.
func Runde(e Ergebnis) Ergebnis {
	r := func(v float64) float64 { return math.Round(v*100) / 100 }
	rk := func(k Kosten) Kosten {
		return Kosten{r(k.LieferantEur), r(k.NetzEur), r(k.AbgabenEur), r(k.EEGEur), r(k.SummeEur)}
	}
	re := func(x Erloes) Erloes { return Erloes{r(x.AbnehmerEur), r(x.EEGEur), r(x.SummeEur)} }
	return Ergebnis{
		BezugOhneEEG: rk(e.BezugOhneEEG), BezugMitEEG: rk(e.BezugMitEEG), ErsparnisEur: r(e.ErsparnisEur),
		EinspeisungOhneEEG: re(e.EinspeisungOhneEEG), EinspeisungMitEEG: re(e.EinspeisungMitEEG),
		MehrerloesEur: r(e.MehrerloesEur), VorteilEur: r(e.VorteilEur),
	}
}

// StandardRegeln leitet die Regeln aus Gemeinschaftstyp und ECType ab, wenn weder die
// Referenzwert-Zeile (Datenquelle netzentgelte-at) noch die Einstellungen der EEG eine
// Ermäßigung nennen. EEG lokal (RC_L) 57 %, regional (RC_R) 28 % Ermäßigung auf den
// Netz-Arbeitspreis (Systemnutzungsentgelte-Verordnung 2026, Netzebenen 6 und 7); BEG
// ohne Ermäßigung. Für GEA, P2P und EVA ist keine Ermäßigung hinterlegt
// (NetzReduktionOffen): Die Datenquelle führt dafür keine eigene Spalte, eine Zuordnung
// wird hier nicht angenommen.
// Elektrizitätsabgabe entfällt für EEG und gemeinschaftliche Erzeugungsanlagen,
// nicht für BEG (BMF). Förderbeitrag: nur EEG.
func StandardRegeln(gemeinschaftTyp, shareType string) Regeln {
	r := Regeln{}
	switch gemeinschaftTyp {
	case "EEG":
		r.NetzReduktionPct = 28
		if shareType == "RC_L" {
			r.NetzReduktionPct = 57
		}
		r.ElAbgabeBefreit = true
		r.FoerderbeitragBefreit = true
	case "BEG":
	case "GEA":
		r.ElAbgabeBefreit = true
		r.NetzReduktionOffen = true
	default:
		r.NetzReduktionOffen = true
	}
	return r
}
