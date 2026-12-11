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

// Abgabe ist ein Eintrag aus abgaben.json (Elektrizitätsabgabe, Erneuerbaren-Förderbeitrag
// und -Förderpauschale), netto.
type Abgabe struct {
	ID         string  `json:"id"`
	Art        string  `json:"art"` // elektrizitaetsabgabe | foerderbeitrag_arbeit | foerderbeitrag_netzverlust | foerderbeitrag_leistung | foerderpauschale
	Wert       float64 `json:"wert"`
	Einheit    string  `json:"einheit"` // ct_kwh | eur_kw_jahr | eur_zaehlpunkt_jahr
	Netzebene  int     `json:"netzebene,omitempty"`
	Messart    string  `json:"messart,omitempty"`
	Variante   string  `json:"variante,omitempty"`
	GueltigAb  string  `json:"gueltig_ab"`
	GueltigBis *string `json:"gueltig_bis"`
	Status     string  `json:"status"`
	Quelle     Quelle  `json:"quelle"`
	Anmerkung  string  `json:"anmerkung,omitempty"`
}

// Netzbetreiber ist ein Eintrag aus netzbetreiber.json: die Kennung aus der
// Zählpunktnummer (Stellen 1–8, z. B. AT002000) und der Netzbereich, dessen Tarife gelten.
type Netzbetreiber struct {
	ID          string `json:"id"`
	Nummer      string `json:"nummer,omitempty"`
	Name        string `json:"name"`
	Bundesland  string `json:"bundesland,omitempty"`
	Netzbereich string `json:"netzbereich"`
}

// Kennung: die Netzbetreiber-Nummer in Großbuchstaben (Feld nummer, sonst id).
func (n Netzbetreiber) Kennung() string {
	k := n.Nummer
	if k == "" {
		k = n.ID
	}
	return strings.ToUpper(strings.TrimSpace(k))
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
	Index         Index           `json:"index"`
	Netzentgelte  []Netzentgelt   `json:"netzentgelte"`
	Reduktionen   []Reduktion     `json:"reduktionen"`
	Abgaben       []Abgabe        `json:"abgaben"`
	Netzbetreiber []Netzbetreiber `json:"netzbetreiber"`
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
	// Abgaben und Netzbetreiber sind jünger als das Format: nur laden, wenn index.json sie nennt.
	if st.Index.Dateien["abgaben"] != "" {
		var ab struct {
			Eintraege []Abgabe `json:"eintraege"`
		}
		if err := holeJSON(ctx, client, pfad("abgaben"), &ab); err != nil {
			return st, err
		}
		st.Abgaben = ab.Eintraege
	}
	if st.Index.Dateien["netzbetreiber"] != "" {
		var nb struct {
			Eintraege []Netzbetreiber `json:"eintraege"`
		}
		if err := holeJSON(ctx, client, pfad("netzbetreiber"), &nb); err != nil {
			return st, err
		}
		st.Netzbetreiber = nb.Eintraege
	}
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
// "" = keine Spalte. Die Datenquelle kennt außerdem „standort“ (Standortbereich, ab 2027
// im Entwurf der SNE-T-V 2027, § 9 Z 3, 100 %) und „beg“ (im Format vorgesehen, ohne
// Einträge). Welche Gemeinschaftsart (z. B. GEA) den Standortbereich nutzt, sagt die
// Datenquelle nicht; diese Zuordnung wird hier bewusst nicht angenommen. Ohne Spalte
// rechnet der Kostenvergleich ohne Ermäßigung und markiert die Monate
// (kostenvergleich.Regeln.NetzReduktionOffen).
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
	// Abgaben (nil = die Datenquelle nennt für diesen Tag keinen Wert).
	ElAbgabeCtKwh *float64 `json:"elektrizitaetsabgabe_ct_kwh"`
	// ElAbgabeNichtHaushaltCtKwh: Satz für Mitglieder, die keine Haushalte sind, wenn er für
	// diese Tarifart vom Satz oben abweicht (Netzebene 7, nicht leistungsgemessen: oben der
	// Haushaltssatz nach § 7 Abs. 16 Z 1, hier der Satz nach Z 2). nil = gleicher Satz.
	ElAbgabeNichtHaushaltCtKwh *float64 `json:"elektrizitaetsabgabe_nicht_haushalt_ct_kwh,omitempty"`
	FoerderbeitragCtKwh        *float64 `json:"foerderbeitrag_ct_kwh"`     // Arbeit + Netzverlust
	FoerderpauschaleEur        *float64 `json:"foerderpauschale_eur_jahr"` // Förderpauschale + Förderbeitrag je Zählpunkt
	// Förderbeitrag als Leistungspreis (€/kW und Jahr): nur Hinweis, Leistung je Mitglied fehlt.
	FoerderLeistungEurKw *float64 `json:"foerderbeitrag_leistung_eur_kw_jahr"`
	Quellen              []Quelle `json:"quellen"`
	Anmerkungen          []string `json:"anmerkungen"`
	EintragIDs           []string `json:"eintrag_ids"`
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

// eintrag ist ein Wert einer Komponente (Netzentgelt, Ermäßigung, je Abgabe) mit Gültigkeit.
type eintrag struct {
	id, ab, status string
	bis            *string
	genau          bool // genauer Tarifart-Treffer (nur Netzentgelte)
	quelle         Quelle
	anmerkung      string
	ne             *Netzentgelt
	re             *Reduktion
	abg            *Abgabe
}

// komponente wählt je Stichtag einen Eintrag. Ein Entwurf fällt weg, sobald etwas ab
// demselben Tag oder später in Kraft steht (die Verordnung ist dann kundgemacht).
// Sonst gilt der jüngste Beginn, bei gleichem Beginn der genaue Treffer, dann in Kraft
// vor Entwurf. Ein älterer, offen endender Wert verdrängt also keinen späteren Entwurf.
type komponente []eintrag

func (k komponente) beste(tag string) *eintrag {
	var inKraftAb []string
	for _, e := range k {
		if e.status == "in_kraft" {
			inKraftAb = append(inKraftAb, e.ab)
		}
	}
	var b *eintrag
	for i := range k {
		e := &k[i]
		if !gilt(e.ab, e.bis, tag) || (e.status != "in_kraft" && kundgemachtAb(inKraftAb, e.ab)) {
			continue
		}
		if b == nil || e.ab > b.ab ||
			(e.ab == b.ab && (e.genau && !b.genau || e.genau == b.genau && e.status == "in_kraft" && b.status != "in_kraft")) {
			b = e
		}
	}
	return b
}

func passtEbene(liste []int, ebene int) bool {
	for _, n := range liste {
		if n == ebene {
			return true
		}
	}
	return false
}

// abgabePasst: Förderbeitrag je Netzebene (Eintrag Netzebene 1 gilt für 1 und 2) und
// Messart (Präfix, „leistungsgemessen“ gilt auch für „…_bis_10kw“); Förderpauschale
// Netzebene 3 gilt für 1 bis 3; Elektrizitätsabgabe ohne Netzebene, Variante
// „haushalt“ für nicht leistungsgemessene Zählpunkte auf Netzebene 7, sonst „sonstige“.
func abgabePasst(e Abgabe, ebene int, messart string) bool {
	switch e.Art {
	case "elektrizitaetsabgabe":
		return elAbgabePasst(e, haushaltsTarif(ebene, messart))
	case "foerderpauschale":
		return e.Netzebene == ebene || ebene <= 3 && e.Netzebene == 3
	default:
		ok := e.Netzebene == ebene || ebene == 2 && e.Netzebene == 1
		return ok && (e.Messart == "" || strings.HasPrefix(messart, e.Messart))
	}
}

// haushaltsTarif: Tarifart, auf der der Haushaltssatz der Elektrizitätsabgabe in Frage kommt
// (Netzebene 7, nicht leistungsgemessen). Ob er gilt, hängt dann noch vom Mitglied ab.
func haushaltsTarif(ebene int, messart string) bool {
	return ebene == 7 && messart == "nicht_leistungsgemessen"
}

// elAbgabePasst: Eintrag ohne Variante gilt für alle, „haushalt“ nur für Haushalte,
// „sonstige“ für alle anderen.
func elAbgabePasst(e Abgabe, haushalt bool) bool {
	if e.Variante == "" {
		return true
	}
	return e.Variante == "haushalt" && haushalt || e.Variante == "sonstige" && !haushalt
}

// Pakete bildet je Stichtag, an dem sich für die Auswahl etwas ändert, einen Vorschlag
// mit den dann geltenden Werten (Netzentgelt, Ermäßigung, Abgaben).
func Pakete(st Stand, a Auswahl, gemeinschaft string) []Paket {
	messart, _, _ := strings.Cut(a.Tarifart, "|")
	komp := map[string]komponente{}
	for i := range st.Netzentgelte {
		e := &st.Netzentgelte[i]
		if e.Netzbereich == a.Netzbereich && e.Netzebene == a.Netzebene && passtTarifart(*e, a.Tarifart) {
			komp["netz"] = append(komp["netz"], eintrag{id: e.ID, ab: e.GueltigAb, bis: e.GueltigBis, status: e.Status, quelle: e.Quelle,
				anmerkung: e.Anmerkung, genau: TarifartSchluessel(e.Messart, e.Variante) == a.Tarifart, ne: e})
		}
	}
	if gemeinschaft != "" {
		for i := range st.Reduktionen {
			r := &st.Reduktionen[i]
			if r.Gemeinschaft == gemeinschaft && passtEbene(r.Netzebenen, a.Netzebene) {
				komp["reduktion"] = append(komp["reduktion"], eintrag{id: r.ID, ab: r.GueltigAb, bis: r.GueltigBis, status: r.Status, quelle: r.Quelle, re: r})
			}
		}
	}
	for i := range st.Abgaben {
		e := &st.Abgaben[i]
		if abgabePasst(*e, a.Netzebene, messart) {
			anm := ""
			if e.Art == "elektrizitaetsabgabe" {
				anm = e.Anmerkung
			}
			komp[e.Art] = append(komp[e.Art], eintrag{id: e.ID, ab: e.GueltigAb, bis: e.GueltigBis, status: e.Status, quelle: e.Quelle, anmerkung: anm, abg: e})
		}
		// Auf einer Haushalts-Tarifart zusätzlich der Satz für Mitglieder, die keine Haushalte sind.
		if e.Art == "elektrizitaetsabgabe" && haushaltsTarif(a.Netzebene, messart) && e.Variante != "" && elAbgabePasst(*e, false) {
			komp["elektrizitaetsabgabe_nicht_haushalt"] = append(komp["elektrizitaetsabgabe_nicht_haushalt"],
				eintrag{id: e.ID, ab: e.GueltigAb, bis: e.GueltigBis, status: e.Status, quelle: e.Quelle, anmerkung: e.Anmerkung, abg: e})
		}
	}
	reihenfolge := []string{"netz", "reduktion", "elektrizitaetsabgabe", "elektrizitaetsabgabe_nicht_haushalt", "foerderbeitrag_arbeit", "foerderbeitrag_netzverlust",
		"foerderbeitrag_leistung", "foerderpauschale"}

	tage := map[string]bool{}
	for _, k := range komp {
		for _, e := range k {
			tage[e.ab] = true
		}
	}
	var sortiert []string
	for t := range tage {
		sortiert = append(sortiert, t)
	}
	sort.Strings(sortiert)

	plus := func(z **float64, v float64) {
		if *z == nil {
			*z = new(float64)
		}
		**z += v
	}
	out := []Paket{}
	for _, tag := range sortiert {
		gewaehlt := map[string]*eintrag{}
		neu := false
		for _, name := range reihenfolge {
			if e := komp[name].beste(tag); e != nil {
				gewaehlt[name] = e
				neu = neu || e.ab == tag
			}
		}
		if !neu {
			continue // an diesem Tag beginnt nur ein verdrängter Eintrag
		}
		if gewaehlt["netz"] == nil && len(komp["netz"]) > 0 {
			continue // vor dem ersten Netzentgelt: Abgaben allein sind kein Vorschlag
		}
		p := Paket{GueltigAb: tag, Status: "in_kraft", Quellen: []Quelle{}, Anmerkungen: []string{}, EintragIDs: []string{}}
		for _, name := range reihenfolge {
			e := gewaehlt[name]
			if e == nil {
				continue
			}
			if e.status != "in_kraft" {
				p.Status = "entwurf"
			}
			p.EintragIDs = append(p.EintragIDs, e.id)
			doppelt := false
			for _, q := range p.Quellen {
				doppelt = doppelt || q.URL == e.quelle.URL && q.Fundstelle == e.quelle.Fundstelle
			}
			if !doppelt {
				p.Quellen = append(p.Quellen, e.quelle)
			}
			if e.anmerkung != "" {
				p.Anmerkungen = append(p.Anmerkungen, e.anmerkung)
			}
			switch {
			case e.ne != nil:
				p.NetzArbeitCtKwh, p.NetzVerlustCtKwh, p.PauschaleEurJahr = e.ne.ArbeitspreisCtKwh, e.ne.NetzverlustCtKwh, e.ne.PauschaleEurJahr
				p.LeistungCtKw, p.LeistungZeitraum = e.ne.LeistungspreisCtKw, e.ne.LeistungspreisZeitr
			case e.re != nil:
				v := e.re.ReduktionPct
				p.ReduktionPct = &v
			case e.abg != nil:
				w := e.abg.Wert
				switch name {
				case "elektrizitaetsabgabe":
					p.ElAbgabeCtKwh = &w
				case "elektrizitaetsabgabe_nicht_haushalt":
					p.ElAbgabeNichtHaushaltCtKwh = &w
				case "foerderbeitrag_arbeit", "foerderbeitrag_netzverlust":
					plus(&p.FoerderbeitragCtKwh, w)
				case "foerderpauschale":
					plus(&p.FoerderpauschaleEur, w)
				case "foerderbeitrag_leistung":
					if e.abg.Einheit == "eur_zaehlpunkt_jahr" {
						plus(&p.FoerderpauschaleEur, w)
					} else {
						p.FoerderLeistungEurKw = &w
					}
				}
			}
		}
		if p.ElAbgabeNichtHaushaltCtKwh != nil && (p.ElAbgabeCtKwh == nil || *p.ElAbgabeNichtHaushaltCtKwh == *p.ElAbgabeCtKwh) {
			p.ElAbgabeNichtHaushaltCtKwh = nil // ohne Haushaltssatz bzw. gleicher Satz: kein eigener Wert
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
		f(p.NetzArbeitCtKwh), f(p.NetzVerlustCtKwh), f(p.PauschaleEurJahr), f(p.LeistungCtKw), f(p.ReduktionPct),
		f(p.ElAbgabeCtKwh), f(p.FoerderbeitragCtKwh), f(p.FoerderpauschaleEur), f(p.FoerderLeistungEurKw)}, "\x1f")
	if p.ElAbgabeNichtHaushaltCtKwh != nil {
		s += "\x1fnh" + f(p.ElAbgabeNichtHaushaltCtKwh)
	}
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

// BereichLabel liefert den Anzeigenamen eines Netzbereichs (sonst die Kennung).
func BereichLabel(b string) string {
	if l := bereichLabel[b]; l != "" {
		return l
	}
	return b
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

// NetzbetreiberMap: Kennung → Eintrag der Datenquelle.
func NetzbetreiberMap(st Stand) map[string]Netzbetreiber {
	m := make(map[string]Netzbetreiber, len(st.Netzbetreiber))
	for _, n := range st.Netzbetreiber {
		if k := n.Kennung(); k != "" && n.Netzbereich != "" {
			m[k] = n
		}
	}
	return m
}
