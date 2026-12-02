// Package netzentgelte liest die öffentliche Datenquelle „netzentgelte-at“
// (Netzentgelte, EEG-Ermäßigungen und Abgaben aus den Verordnungen, je Wert mit
// gültig ab und Quelle) und leitet daraus Vorschläge für den Kostenvergleich einer
// EEG ab. Übernommen wird nichts automatisch: jede EEG entscheidet selbst.
//
// Format: https://github.com/jakobanger-GeWoZu/netzentgelte-at (Schema v1).
package netzentgelte

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// StandardURL ist die veröffentlichte Datenquelle (GitHub Pages, ohne Schlüssel).
const StandardURL = "https://jakobanger-gewozu.github.io/netzentgelte-at/"

// Quelle eines Werts (Verordnung).
type Quelle struct {
	Titel      string `json:"titel"`
	BGBl       string `json:"bgbl,omitempty"`
	Fundstelle string `json:"fundstelle"`
	URL        string `json:"url"`
}

// Netzentgelt ist ein Eintrag aus netzentgelte.json. Werte netto.
type Netzentgelt struct {
	ID                    string   `json:"id"`
	Netzbereich           string   `json:"netzbereich"`
	Netzebene             int      `json:"netzebene"`
	Messart               string   `json:"messart"`
	Variante              string   `json:"variante,omitempty"`
	GueltigAb             string   `json:"gueltig_ab"`
	GueltigBis            *string  `json:"gueltig_bis"`
	Status                string   `json:"status"` // in_kraft | entwurf
	ArbeitspreisCtKwh     *float64 `json:"arbeitspreis_ct_kwh,omitempty"`
	ArbeitspreisSnapCtKwh *float64 `json:"arbeitspreis_snap_winap_ct_kwh,omitempty"`
	LeistungspreisCtKw    *float64 `json:"leistungspreis_ct_kw,omitempty"`
	LeistungspreisZeitr   string   `json:"leistungspreis_zeitraum,omitempty"` // monat | jahr | unklar
	PauschaleEurJahr      *float64 `json:"pauschale_eur_jahr,omitempty"`
	NetzverlustCtKwh      *float64 `json:"netzverlust_ct_kwh,omitempty"`
	Quelle                Quelle   `json:"quelle"`
	Anmerkung             string   `json:"anmerkung,omitempty"`
}

// Reduktion ist ein Eintrag aus eeg-reduktionen.json.
type Reduktion struct {
	ID           string   `json:"id"`
	Gemeinschaft string   `json:"gemeinschaft"` // lokal | regional | standort | beg
	Netzebenen   []int    `json:"netzebenen"`
	ReduktionPct float64  `json:"reduktion_pct"`
	GiltFuer     []string `json:"gilt_fuer"`
	GueltigAb    string   `json:"gueltig_ab"`
	GueltigBis   *string  `json:"gueltig_bis"`
	Status       string   `json:"status"`
	Quelle       Quelle   `json:"quelle"`
	Anmerkung    string   `json:"anmerkung,omitempty"`
}

// Verordnung ist eine im RIS erschienene Verordnung, deren Werte noch nicht eingetragen sind.
type Verordnung struct {
	BGBl  string `json:"bgbl"`
	Titel string `json:"titel"`
	Datum string `json:"datum"`
	URL   string `json:"url"`
}

// Index ist v1/index.json.
type Index struct {
	Version          string            `json:"version"`
	LetzteAenderung  *string           `json:"letzte_aenderung"`
	ZuletztGeprueft  *string           `json:"zuletzt_geprueft"`
	Dateien          map[string]string `json:"dateien"`
	Hinweis          string            `json:"hinweis"`
	OffeneVerordnung []Verordnung      `json:"offene_verordnungen"`
}

// Stand ist der zuletzt geladene Inhalt der Datenquelle.
type Stand struct {
	Index        Index         `json:"index"`
	Netzentgelte []Netzentgelt `json:"netzentgelte"`
	Reduktionen  []Reduktion   `json:"reduktionen"`
}

// Hole lädt index.json und die Dateien. basis ist die Wurzel der Seite (mit oder ohne /).
func Hole(ctx context.Context, client *http.Client, basis string) (Stand, error) {
	basis = strings.TrimRight(basis, "/") + "/"
	var st Stand
	if err := holeJSON(ctx, client, basis+"v1/index.json", &st.Index); err != nil {
		return st, err
	}
	if st.Index.Version == "" {
		return st, errors.New("index.json ohne version")
	}
	pfad := func(name string) string {
		if p := st.Index.Dateien[name]; p != "" && !strings.Contains(p, "..") && !strings.Contains(p, "://") {
			return basis + strings.TrimLeft(p, "/")
		}
		return basis + "v1/" + name + ".json"
	}
	var ne struct {
		Eintraege []Netzentgelt `json:"eintraege"`
	}
	if err := holeJSON(ctx, client, pfad("netzentgelte"), &ne); err != nil {
		return st, err
	}
	var re struct {
		Eintraege []Reduktion `json:"eintraege"`
	}
	if err := holeJSON(ctx, client, pfad("eeg-reduktionen"), &re); err != nil {
		return st, err
	}
	st.Netzentgelte, st.Reduktionen = ne.Eintraege, re.Eintraege
	return st, nil
}

func holeJSON(ctx context.Context, client *http.Client, url string, ziel any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %w", url, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", url, res.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(ziel); err != nil {
		return fmt.Errorf("%s: %w", url, err)
	}
	return nil
}

// Auswahl beschreibt, welche Netzentgelte für die EEG gelten.
type Auswahl struct {
	Netzbereich string `json:"netzbereich"`
	Netzebene   int    `json:"netzebene"`
	Tarifart    string `json:"tarifart"` // "messart" oder "messart|variante"
}

// TarifartSchluessel bildet den Schlüssel einer Tarifart.
// passtTarifart: genau dieselbe Tarifart, oder dieselbe Messart ohne Variante, wenn eine
// Variante gewählt ist. So setzt z. B. „nicht leistungsgemessen, Übergangsregel“ (2027)
// den bisherigen Tarif „nicht leistungsgemessen“ (2026) fort. Am selben Stichtag gewinnt
// der genaue Treffer (siehe Pakete).
func passtTarifart(e Netzentgelt, tarifart string) bool {
	if TarifartSchluessel(e.Messart, e.Variante) == tarifart {
		return true
	}
	m, v, mitVariante := strings.Cut(tarifart, "|")
	return mitVariante && v != "" && e.Variante == "" && e.Messart == m
}

func TarifartSchluessel(messart, variante string) string {
	if variante == "" {
		return messart
	}
	return messart + "|" + variante
}

// Gemeinschaft leitet die Spalte der Ermäßigungstabelle aus Gemeinschaftstyp und ECType ab.
// "" = keine Ermäßigung in der Datenquelle.
func Gemeinschaft(gemeinschaftTyp, shareType string) string {
	if gemeinschaftTyp != "EEG" {
		return ""
	}
	if shareType == "RC_L" {
		return "lokal"
	}
	return "regional"
}

// Paket ist ein Vorschlag: was sich für die Auswahl ab einem Stichtag ändert.
type Paket struct {
	Fingerprint      string   `json:"fingerprint"`
	GueltigAb        string   `json:"gueltig_ab"`
	Status           string   `json:"status"` // in_kraft | entwurf (entwurf, sobald ein Teil Entwurf ist)
	NetzArbeitCtKwh  *float64 `json:"netz_arbeit_ct_kwh"`
	NetzVerlustCtKwh *float64 `json:"netz_verlust_ct_kwh"`
	PauschaleEurJahr *float64 `json:"pauschale_eur_jahr"`
	LeistungCtKw     *float64 `json:"leistungspreis_ct_kw"`
	LeistungZeitraum string   `json:"leistungspreis_zeitraum,omitempty"`
	ReduktionPct     *float64 `json:"netz_reduktion_pct"`
	Quellen          []Quelle `json:"quellen"`
	Anmerkungen      []string `json:"anmerkungen"`
	EintragIDs       []string `json:"eintrag_ids"`
}

func kundgemachtAb(inKraftAb []string, ab string) bool {
	for _, t := range inKraftAb {
		if t >= ab {
			return true
		}
	}
	return false
}

func gilt(ab string, bis *string, tag string) bool {
	return ab <= tag && (bis == nil || *bis >= tag)
}

// Pakete bildet je Stichtag, an dem sich für die Auswahl etwas ändert, einen Vorschlag
// mit den dann geltenden Werten. Entwürfe sind nur dabei, solange für denselben
// Schlüssel nichts ab demselben Tag oder später in Kraft steht.
func Pakete(st Stand, a Auswahl, gemeinschaft string) []Paket {
	var ne []Netzentgelt
	for _, e := range st.Netzentgelte {
		if e.Netzbereich == a.Netzbereich && e.Netzebene == a.Netzebene && passtTarifart(e, a.Tarifart) {
			ne = append(ne, e)
		}
	}
	var re []Reduktion
	if gemeinschaft != "" {
		for _, r := range st.Reduktionen {
			if r.Gemeinschaft != gemeinschaft {
				continue
			}
			for _, n := range r.Netzebenen {
				if n == a.Netzebene {
					re = append(re, r)
					break
				}
			}
		}
	}
	tage := map[string]bool{}
	for _, e := range ne {
		tage[e.GueltigAb] = true
	}
	for _, r := range re {
		tage[r.GueltigAb] = true
	}
	// Ein Entwurf fällt weg, sobald für denselben Schlüssel etwas ab demselben Tag oder
	// später in Kraft steht (die Verordnung ist dann kundgemacht). Sonst gilt je Stichtag
	// der jüngste Beginn, bei gleichem Beginn in Kraft vor Entwurf. Ein älterer, offen
	// endender Wert in Kraft verdrängt also keinen Entwurf mit späterem Beginn.
	var neAb, reAb []string
	for _, e := range ne {
		if e.Status == "in_kraft" {
			neAb = append(neAb, e.GueltigAb)
		}
	}
	for _, r := range re {
		if r.Status == "in_kraft" {
			reAb = append(reAb, r.GueltigAb)
		}
	}
	besterNE := func(tag string) *Netzentgelt {
		var b *Netzentgelt
		for i := range ne {
			e := &ne[i]
			if !gilt(e.GueltigAb, e.GueltigBis, tag) {
				continue
			}
			if e.Status != "in_kraft" && kundgemachtAb(neAb, e.GueltigAb) {
				continue
			}
			genau := TarifartSchluessel(e.Messart, e.Variante) == a.Tarifart
			bGenau := b != nil && TarifartSchluessel(b.Messart, b.Variante) == a.Tarifart
			if b == nil || e.GueltigAb > b.GueltigAb ||
				(e.GueltigAb == b.GueltigAb && (genau && !bGenau || genau == bGenau && e.Status == "in_kraft")) {
				b = e
			}
		}
		return b
	}
	besteRE := func(tag string) *Reduktion {
		var b *Reduktion
		for i := range re {
			r := &re[i]
			if !gilt(r.GueltigAb, r.GueltigBis, tag) {
				continue
			}
			if r.Status != "in_kraft" && kundgemachtAb(reAb, r.GueltigAb) {
				continue
			}
			if b == nil || r.GueltigAb > b.GueltigAb || (r.GueltigAb == b.GueltigAb && r.Status == "in_kraft") {
				b = r
			}
		}
		return b
	}
	var sortiert []string
	for t := range tage {
		sortiert = append(sortiert, t)
	}
	sort.Strings(sortiert)
	out := []Paket{}
	for _, tag := range sortiert {
		e, r := besterNE(tag), besteRE(tag)
		if (e == nil || e.GueltigAb != tag) && (r == nil || r.GueltigAb != tag) {
			continue // an diesem Tag beginnt nur ein verdrängter Eintrag
		}
		p := Paket{GueltigAb: tag, Status: "in_kraft", Quellen: []Quelle{}, Anmerkungen: []string{}, EintragIDs: []string{}}
		if e != nil {
			p.NetzArbeitCtKwh, p.NetzVerlustCtKwh, p.PauschaleEurJahr = e.ArbeitspreisCtKwh, e.NetzverlustCtKwh, e.PauschaleEurJahr
			p.LeistungCtKw, p.LeistungZeitraum = e.LeistungspreisCtKw, e.LeistungspreisZeitr
			if e.Status != "in_kraft" {
				p.Status = "entwurf"
			}
			p.Quellen = append(p.Quellen, e.Quelle)
			p.EintragIDs = append(p.EintragIDs, e.ID)
			if e.Anmerkung != "" {
				p.Anmerkungen = append(p.Anmerkungen, e.Anmerkung)
			}
		}
		if r != nil {
			v := r.ReduktionPct
			p.ReduktionPct = &v
			if r.Status != "in_kraft" {
				p.Status = "entwurf"
			}
			if e == nil || r.Quelle.URL != e.Quelle.URL || r.Quelle.Fundstelle != e.Quelle.Fundstelle {
				p.Quellen = append(p.Quellen, r.Quelle)
			}
			p.EintragIDs = append(p.EintragIDs, r.ID)
		}
		p.Fingerprint = fingerprint(a, gemeinschaft, p)
		out = append(out, p)
	}
	return out
}

// fingerprint ändert sich, sobald sich ein Wert, der Status oder die Auswahl ändert –
// dann erscheint der Vorschlag erneut, auch wenn er vorher übernommen oder verschoben war.
func fingerprint(a Auswahl, gemeinschaft string, p Paket) string {
	f := func(v *float64) string {
		if v == nil {
			return "-"
		}
		return fmt.Sprintf("%.6g", *v)
	}
	s := strings.Join([]string{a.Netzbereich, fmt.Sprint(a.Netzebene), a.Tarifart, gemeinschaft, p.GueltigAb, p.Status,
		f(p.NetzArbeitCtKwh), f(p.NetzVerlustCtKwh), f(p.PauschaleEurJahr), f(p.LeistungCtKw), f(p.ReduktionPct)}, "\x1f")
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])[:24]
}

// Option ist ein Wert für eine Auswahlliste.
type Option struct {
	Wert  string `json:"wert"`
	Label string `json:"label"`
}

var bereichLabel = map[string]string{
	"burgenland": "Burgenland", "kaernten": "Kärnten", "klagenfurt": "Klagenfurt", "niederoesterreich": "Niederösterreich",
	"oberoesterreich": "Oberösterreich", "linz": "Linz", "salzburg": "Salzburg", "steiermark": "Steiermark", "graz": "Graz",
	"tirol": "Tirol", "innsbruck": "Innsbruck", "vorarlberg": "Vorarlberg", "wien": "Wien", "kleinwalsertal": "Kleinwalsertal",
}

var messartLabel = map[string]string{
	"nicht_leistungsgemessen":      "nicht leistungsgemessen (Haushalt)",
	"leistungsgemessen":            "leistungsgemessen",
	"leistungsgemessen_bis_10kw":   "leistungsgemessen bis 10 kW",
	"leistungsgemessen_ueber_10kw": "leistungsgemessen über 10 kW",
	"unterbrechbar":                "unterbrechbar",
}

// Netzbereiche, die in den Daten vorkommen (alphabetisch nach Name).
func Netzbereiche(st Stand) []Option {
	seen := map[string]bool{}
	out := []Option{}
	for _, e := range st.Netzentgelte {
		if e.Netzbereich == "oesterreich" || seen[e.Netzbereich] {
			continue
		}
		seen[e.Netzbereich] = true
		l := bereichLabel[e.Netzbereich]
		if l == "" {
			l = e.Netzbereich
		}
		out = append(out, Option{Wert: e.Netzbereich, Label: l})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}

// Netzebenen eines Netzbereichs.
func Netzebenen(st Stand, bereich string) []int {
	seen := map[int]bool{}
	out := []int{}
	for _, e := range st.Netzentgelte {
		if e.Netzbereich == bereich && !seen[e.Netzebene] {
			seen[e.Netzebene] = true
			out = append(out, e.Netzebene)
		}
	}
	sort.Ints(out)
	return out
}

// Tarifarten eines Netzbereichs und einer Netzebene.
// varianteLabel: Anzeige der Varianten auf Netzebene 7 (beide Schreibweisen der Datenquelle).
var varianteLabel = map[string]string{
	"uebergang":                "Übergangsregel",
	"uebergang_bis_umstellung": "Übergangsregel",
	"neues_verrechnungssystem": "neues Verrechnungssystem",
	"doppeltarif":              "Doppeltarif",
}

func Tarifarten(st Stand, bereich string, ebene int) []Option {
	seen := map[string]bool{}
	out := []Option{}
	for _, e := range st.Netzentgelte {
		k := TarifartSchluessel(e.Messart, e.Variante)
		if e.Netzbereich != bereich || e.Netzebene != ebene || seen[k] {
			continue
		}
		seen[k] = true
		l := messartLabel[e.Messart]
		if l == "" {
			l = e.Messart
		}
		if v := varianteLabel[e.Variante]; v != "" {
			l += ", " + v
		} else if e.Variante != "" {
			l += ", " + e.Variante
		}
		out = append(out, Option{Wert: k, Label: l})
	}
	// Eine Messart ohne Variante ist in jeder ihrer Varianten enthalten (passtTarifart)
	// und wird dann nicht eigens angeboten.
	mitVariante := map[string]bool{}
	for _, o := range out {
		if m, _, ok := strings.Cut(o.Wert, "|"); ok {
			mitVariante[m] = true
		}
	}
	gefiltert := out[:0]
	for _, o := range out {
		if !mitVariante[o.Wert] {
			gefiltert = append(gefiltert, o)
		}
	}
	out = gefiltert
	sort.Slice(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}

// StandardTarifart: für Netzebene 7 der nicht leistungsgemessene Haushalt (Übergangsregel
// vor Standard), sonst die erste Tarifart.
func StandardTarifart(st Stand, bereich string, ebene int) string {
	arten := Tarifarten(st, bereich, ebene)
	for _, k := range []string{"nicht_leistungsgemessen|uebergang", "nicht_leistungsgemessen|uebergang_bis_umstellung", "nicht_leistungsgemessen", "leistungsgemessen_bis_10kw", "leistungsgemessen"} {
		for _, o := range arten {
			if o.Wert == k {
				return k
			}
		}
	}
	if len(arten) > 0 {
		return arten[0].Wert
	}
	return ""
}

// BereichAusPLZ schlägt den Netzbereich nach der Postleitzahl vor (nur ein Vorschlag;
// Landeshauptstädte mit eigenem Netzbereich und Grenzfälle wählt die EEG selbst).
func BereichAusPLZ(plz string) string {
	plz = strings.TrimSpace(plz)
	if len(plz) != 4 {
		return ""
	}
	switch plz[0] {
	case '1':
		return "wien"
	case '2', '3':
		return "niederoesterreich"
	case '4':
		if strings.HasPrefix(plz, "40") {
			return "linz"
		}
		return "oberoesterreich"
	case '5':
		return "salzburg"
	case '6':
		if plz >= "6700" {
			if plz == "6991" || plz == "6992" {
				return "kleinwalsertal"
			}
			return "vorarlberg"
		}
		if strings.HasPrefix(plz, "60") {
			return "innsbruck"
		}
		return "tirol"
	case '7':
		return "burgenland"
	case '8':
		if strings.HasPrefix(plz, "80") {
			return "graz"
		}
		return "steiermark"
	case '9':
		if strings.HasPrefix(plz, "90") {
			return "klagenfurt"
		}
		return "kaernten"
	}
	return ""
}

// SpaeterBis: „Später“ blendet den Vorschlag 7 Tage aus, höchstens bis zum Stichtag.
func SpaeterBis(heute time.Time, gueltigAb string) string {
	bis := heute.AddDate(0, 0, 7).Format("2006-01-02")
	if gueltigAb > heute.Format("2006-01-02") && gueltigAb < bis {
		return gueltigAb
	}
	return bis
}
