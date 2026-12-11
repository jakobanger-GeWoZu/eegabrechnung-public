package handler

// Netzentgelte aus der gemeinsamen Datenquelle „netzentgelte-at“ (Migration
// 20261202090000, Paket internal/netzentgelte) für den Kostenvergleich.
//
// Die API lädt die Datenquelle alle 6 Stunden (NETZENTGELTE_URL, „off“ schaltet ab)
// und speichert den letzten guten Stand. Jede EEG wählt Netzbereich, Netzebene und
// Tarifart; daraus entstehen Vorschläge je Stichtag. Übernommen wird nie automatisch:
// „Übernehmen“ schreibt die Netzwerte in die Referenzwerte (neue Zeile ab dem Stichtag,
// übrige Werte aus der bis dahin gültigen Zeile), „Eigene Werte eintragen“ füllt das
// Formular der Referenzwerte vor, „Später“ blendet den Vorschlag 7 Tage aus (höchstens
// bis zum Stichtag). Entwürfe sind nur Vorschau.

import (
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/lutzerb/eegabrechnung/internal/auth"
	"github.com/lutzerb/eegabrechnung/internal/domain"
	"github.com/lutzerb/eegabrechnung/internal/kostenvergleich"
	"github.com/lutzerb/eegabrechnung/internal/netzentgelte"
	"github.com/lutzerb/eegabrechnung/internal/repository"
)

// SetNetzentgelteQuelle setzt die Adresse der Datenquelle ("" = abgeschaltet).
func (h *KostenvergleichHandler) SetNetzentgelteQuelle(url string, client *http.Client) {
	h.netzURL, h.netzClient = strings.TrimSpace(url), client
}

// AktualisiereNetzentgelte lädt die Datenquelle und speichert den Stand.
func (h *KostenvergleichHandler) AktualisiereNetzentgelte(ctx context.Context) error {
	if h.netzURL == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	st, err := netzentgelte.Hole(ctx, h.netzClient, h.netzURL)
	if err != nil {
		_ = h.repo.SetNetzStandFehler(context.Background(), h.netzURL, err.Error())
		return err
	}
	return h.repo.SetNetzStandGeladen(ctx, h.netzURL, st)
}

// RunNetzentgelte lädt beim Start und danach alle 6 Stunden.
func (h *KostenvergleichHandler) RunNetzentgelte(ctx context.Context) {
	if h.netzURL == "" {
		return
	}
	t := time.NewTicker(6 * time.Hour)
	defer t.Stop()
	for {
		if err := h.AktualisiereNetzentgelte(ctx); err != nil {
			slog.Warn("netzentgelte: abruf fehlgeschlagen", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

type kvNetzQuelle struct {
	Aktiv              bool                      `json:"aktiv"`
	URL                string                    `json:"url"`
	Version            string                    `json:"version"`
	GeladenAm          *time.Time                `json:"geladen_am"`
	VersuchtAm         *time.Time                `json:"versucht_am"`
	Fehler             string                    `json:"fehler"`
	ZuletztGeprueft    *string                   `json:"zuletzt_geprueft"`
	LetzteAenderung    *string                   `json:"letzte_aenderung"`
	Hinweis            string                    `json:"hinweis"`
	OffeneVerordnungen []netzentgelte.Verordnung `json:"offene_verordnungen"`
}

type kvNetzWerte struct {
	TarifID          *uuid.UUID `json:"tarif_id,omitempty"`
	GueltigAb        string     `json:"gueltig_ab,omitempty"`
	Netzbereich      string     `json:"netzbereich"` // Zeile für diesen Netzbereich ('' = allgemeine Zeile)
	NetzArbeitCtKwh  float64    `json:"netz_arbeit_ct_kwh"`
	NetzVerlustCtKwh float64    `json:"netz_verlust_ct_kwh"`
	NetzFixEurJahr   float64    `json:"netz_fix_eur_jahr"`
	ReduktionPct     float64    `json:"netz_reduktion_pct"`
	ElAbgabeCtKwh    float64    `json:"elektrizitaetsabgabe_ct_kwh"`
	// ElAbgabeNichtHaushaltCtKwh: Satz für Mitglieder, die keine Haushalte sind (0 = gleicher Satz).
	ElAbgabeNichtHaushaltCtKwh float64 `json:"elektrizitaetsabgabe_nicht_haushalt_ct_kwh"`
	FoerderbeitragCtKwh        float64 `json:"foerderbeitrag_ct_kwh"`
	FoerderpauschaleEur        float64 `json:"foerderpauschale_eur_jahr"`
}

type kvNetzPaket struct {
	netzentgelte.Paket
	// Zustand: offen | spaeter | uebernommen | eigene | abgedeckt (die EEG hat für den
	// Zeitraum schon Werte ab einem späteren Tag oder genau diese Werte) | entwurf (noch
	// nicht kundgemacht: nur Hinweis, nichts zu tun, zählt nicht als offen)
	Zustand      string                       `json:"zustand"`
	Entscheidung *repository.NetzEntscheidung `json:"entscheidung,omitempty"`
	Bisher       *kvNetzWerte                 `json:"bisher"` // bis dahin gültige Werte (nil = keine Referenzwerte)
	// Vorlage für „Eigene Werte eintragen“: vollständige Zeile wie bei „Übernehmen“.
	Vorlage          kostenvergleich.Tarif `json:"vorlage"`
	VorlageReduktion *float64              `json:"vorlage_netz_reduktion_pct"`
	VorlageLieferant string                `json:"vorlage_lieferant_name"`
	VorlageProdukt   string                `json:"vorlage_produkt_name"`
	Hinweise         []string              `json:"hinweise"`
}

type kvNetzNB struct {
	Kennung string `json:"kennung"`
	Name    string `json:"name"`
	Anzahl  int    `json:"zaehlpunkte"`
	Eigene  bool   `json:"eigene_zuordnung"` // Netzbereich von der Organisation festgelegt
}

// kvNetzBereich: ein Netzbereich der EEG mit Auswahl und Vorschlägen.
type kvNetzBereich struct {
	Netzbereich string `json:"netzbereich"`
	Label       string `json:"label"`
	Haupt       bool   `json:"haupt"`              // Werte liegen in den allgemeinen Zeilen
	Zeilen      string `json:"zeilen_netzbereich"` // Netzbereich der Referenzwert-Zeilen ('' = allgemein)
	// Abweichend: Zählpunkte dieses Netzbereichs mit eigener Netzebene/Tarifart; ihre
	// Werte liegen in Zeilen genau für diese Netzebene und Tarifart.
	Abweichend     bool                  `json:"abweichend"`
	ZeilenEbene    int                   `json:"zeilen_netzebene"`
	ZeilenTarifart string                `json:"zeilen_tarifart"`
	Auswahl        netzentgelte.Auswahl  `json:"auswahl"` // gespeichert
	Wirksam        netzentgelte.Auswahl  `json:"wirksam"` // mit Standard-Tarifart
	Netzebenen     []int                 `json:"netzebenen"`
	Tarifarten     []netzentgelte.Option `json:"tarifarten"`
	// Netzbetreiber der aktiven Zählpunkte in diesem Netzbereich.
	Netzbetreiber []kvNetzNB    `json:"netzbetreiber"`
	Zaehlpunkte   int           `json:"zaehlpunkte"`
	Pakete        []kvNetzPaket `json:"pakete"`
	OffenAnzahl   int           `json:"offen_anzahl"`
	// Kontrolle: Abweichungen der Netzwerte aus dem letzten E-Control-Abruf (nur Kontrollwert,
	// Netzebene 7) von den Werten, mit denen gerechnet wird.
	Kontrolle []string `json:"kontrolle"`
}

// kvNetzUnbekannt: Netzbetreiber ohne Netzbereich (weder Datenquelle noch Zuordnung).
type kvNetzUnbekannt struct {
	Kennung   string `json:"kennung"`
	Anzahl    int    `json:"zaehlpunkte"`
	Vorschlag string `json:"vorschlag"` // aus der PLZ der Zählpunkte
}

type kvNetzAntwort struct {
	Quelle       kvNetzQuelle          `json:"quelle"`
	Auswahl      netzentgelte.Auswahl  `json:"auswahl"`               // Hauptnetzbereich, gespeichert
	Vorschlag    string                `json:"vorschlag_netzbereich"` // für den Hauptnetzbereich
	Gemeinschaft string                `json:"gemeinschaft"`          // lokal | regional | ""
	Netzbereiche []netzentgelte.Option `json:"netzbereiche"`
	Bereiche     []kvNetzBereich       `json:"bereiche"`
	Unbekannt    []kvNetzUnbekannt     `json:"unbekannte_netzbetreiber"`
	OffenAnzahl  int                   `json:"offen_anzahl"`
}

func nahe(a, b float64) bool { return math.Abs(a-b) < 1e-4 }

// netzVorlage baut die Zeile, die „Übernehmen“ ab dem Stichtag speichern würde.
// fremd: die bisherige Zeile gilt für eine andere Netzebene (Gruppe mit eigener Netzebene
// ohne eigene Zeile); ihre Netzwerte und Abgaben passen nicht und werden nicht übernommen.
// netzVorlage: Netzwerte, Ermäßigung und Abgaben nur aus dem Paket der Datenquelle (fehlt
// ein Wert, 0 und Hinweis; nie ein alter oder eingebauter Wert). USt und sonstige Abgaben aus
// der bisherigen Zeile desselben Geltungsbereichs, Lieferant/Einspeisung/Markt aus lief (nur
// als Vorlage für „Eigene Werte eintragen“; „Übernehmen“ schreibt nur Netzwerte).
func netzVorlage(p netzentgelte.Paket, basis, lief *repository.KVTarifZeile) (kostenvergleich.Tarif, *float64, []string) {
	t := kostenvergleich.Tarif{UStPct: 20}
	var red *float64
	hinweise := []string{}
	if basis != nil {
		t.UStPct, t.SonstigeAbgabenPct = basis.Tarif.UStPct, basis.Tarif.SonstigeAbgabenPct
	}
	if lief != nil {
		l := lief.Tarif
		t.LieferantCtKwh, t.LieferantGrundEur, t.EinspeiseCtKwh = l.LieferantCtKwh, l.LieferantGrundEur, l.EinspeiseCtKwh
		t.MarktMinCtKwh, t.MarktMinGrundEur, t.MarktAvgCtKwh, t.MarktAvgGrundEur = l.MarktMinCtKwh, l.MarktMinGrundEur, l.MarktAvgCtKwh, l.MarktAvgGrundEur
		t.MarktEinspMaxCtKwh, t.MarktEinspAvgCtKwh = l.MarktEinspMaxCtKwh, l.MarktEinspAvgCtKwh
	}
	if p.NetzArbeitCtKwh != nil {
		t.NetzArbeitCtKwh = *p.NetzArbeitCtKwh
	}
	if p.NetzVerlustCtKwh != nil {
		t.NetzVerlustCtKwh = *p.NetzVerlustCtKwh
	}
	if p.PauschaleEurJahr != nil {
		t.NetzFixEurJahr = *p.PauschaleEurJahr
	} else {
		hinweise = append(hinweise, "Fixe Netzkosten (Pauschale): für diesen Tag kein Wert in der Datenquelle, 0 eingesetzt. Bitte prüfen.")
	}
	fehlt := []string{}
	if p.ElAbgabeNichtHaushaltCtKwh != nil {
		t.ElAbgabeNichtHaushaltCtKwh = *p.ElAbgabeNichtHaushaltCtKwh
	}
	if p.ElAbgabeCtKwh != nil {
		t.ElAbgabeCtKwh = *p.ElAbgabeCtKwh
	} else {
		fehlt = append(fehlt, "Elektrizitätsabgabe")
	}
	if p.FoerderbeitragCtKwh != nil {
		t.FoerderbeitragCtKwh = *p.FoerderbeitragCtKwh
	} else {
		fehlt = append(fehlt, "Förderbeitrag")
	}
	if p.FoerderpauschaleEur != nil {
		t.FoerderpauschaleEur = *p.FoerderpauschaleEur
	} else {
		fehlt = append(fehlt, "Förderpauschale")
	}
	if len(fehlt) > 0 {
		hinweise = append(hinweise, strings.Join(fehlt, ", ")+": für diesen Tag kein Wert in der Datenquelle, 0 eingesetzt. Bitte prüfen.")
	}
	if p.LeistungCtKw != nil {
		z := "je Monat"
		if p.LeistungZeitraum == "jahr" {
			z = "je Jahr"
		} else if p.LeistungZeitraum != "monat" {
			z = "(Zeitraum laut Datenquelle unklar)"
		}
		hinweise = append(hinweise, "Leistungspreis "+strings.ReplaceAll(fmtZahl(*p.LeistungCtKw), ".", ",")+" ct/kW "+z+
			": im Kostenvergleich nicht gerechnet, weil die Leistung je Mitglied fehlt.")
	}
	if p.FoerderLeistungEurKw != nil {
		hinweise = append(hinweise, "Förderbeitrag als Leistungspreis "+strings.ReplaceAll(fmtZahl(*p.FoerderLeistungEurKw), ".", ",")+
			" €/kW und Jahr: im Kostenvergleich nicht gerechnet, weil die Leistung je Mitglied fehlt.")
	}
	if p.ReduktionPct != nil {
		v := *p.ReduktionPct
		red = &v
	}
	return t, red, hinweise
}

func fmtZahl(v float64) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// netzbereichAufloeser liefert den Netzbereich je Netzbetreiber-Kennung: zuerst die
// Zuordnung der Organisation, dann die Datenquelle ("" = unbekannt).
func netzbereichAufloeser(d *netzentgelte.Stand, zu map[string]string) func(string) (string, string, bool) {
	var nb map[string]netzentgelte.Netzbetreiber
	if d != nil {
		nb = netzentgelte.NetzbetreiberMap(*d)
	}
	return func(kennung string) (bereich, name string, eigene bool) {
		k := strings.ToUpper(kennung)
		n := nb[k]
		if b := zu[k]; b != "" {
			return b, n.Name, true
		}
		return n.Netzbereich, n.Name, false
	}
}

// netzAntwort berechnet Netzbereiche, Vorschläge und ihren Zustand für eine EEG.
func (h *KostenvergleichHandler) netzAntwort(ctx context.Context, eeg *domain.EEG) (kvNetzAntwort, *repository.NetzStand, error) {
	out := kvNetzAntwort{Netzbereiche: []netzentgelte.Option{}, Bereiche: []kvNetzBereich{}, Unbekannt: []kvNetzUnbekannt{},
		Quelle: kvNetzQuelle{OffeneVerordnungen: []netzentgelte.Verordnung{}}}
	st, err := h.repo.GetNetzStand(ctx)
	if err != nil {
		return out, nil, err
	}
	out.Quelle.Aktiv = h.netzURL != ""
	out.Quelle.URL, out.Quelle.Version, out.Quelle.GeladenAm, out.Quelle.VersuchtAm, out.Quelle.Fehler = h.netzURL, st.Version, st.GeladenAm, st.VersuchtAm, st.Fehler
	if out.Quelle.URL == "" {
		out.Quelle.URL = st.URL
	}
	haupt, err := h.repo.GetNetzAuswahl(ctx, eeg.ID)
	if err != nil {
		return out, &st, err
	}
	out.Auswahl = haupt
	out.Vorschlag = netzentgelte.BereichAusPLZ(eeg.Plz)
	share := h.eegRepo.ResolveShareType(ctx, eeg)
	out.Gemeinschaft = netzentgelte.Gemeinschaft(eeg.GemeinschaftTyp, share)
	if st.Daten == nil {
		return out, &st, nil
	}
	d := *st.Daten
	out.Quelle.ZuletztGeprueft, out.Quelle.LetzteAenderung, out.Quelle.Hinweis = d.Index.ZuletztGeprueft, d.Index.LetzteAenderung, d.Index.Hinweis
	if d.Index.OffeneVerordnung != nil {
		out.Quelle.OffeneVerordnungen = d.Index.OffeneVerordnung
	}
	out.Netzbereiche = netzentgelte.Netzbereiche(d)
	label := map[string]string{}
	for _, o := range out.Netzbereiche {
		label[o.Wert] = o.Label
	}

	// Netzbereiche aus den Zählpunkten (Netzbetreiber-Kennung der Zählpunktnummer).
	nbs, err := h.repo.ListEEGNetzbetreiber(ctx, eeg.ID)
	if err != nil {
		return out, &st, err
	}
	k, err := h.netzKontext(ctx, eeg, &st)
	if err != nil {
		return out, &st, err
	}
	nbJe := map[string][]kvNetzNB{}
	for _, n := range nbs {
		b, name, eigene := k.los(n.Kennung)
		if b == "" || label[b] == "" {
			out.Unbekannt = append(out.Unbekannt, kvNetzUnbekannt{Kennung: n.Kennung, Anzahl: n.Anzahl, Vorschlag: netzentgelte.BereichAusPLZ(n.PLZ)})
			continue
		}
		nbJe[b] = append(nbJe[b], kvNetzNB{Kennung: n.Kennung, Name: name, Anzahl: n.Anzahl, Eigene: eigene})
	}
	var reihenfolge []string
	for b := range k.anzahl {
		if label[b] != "" {
			reihenfolge = append(reihenfolge, b)
		}
	}
	slices.SortFunc(reihenfolge, func(a, b string) int {
		if k.anzahl[a] != k.anzahl[b] {
			return k.anzahl[b] - k.anzahl[a]
		}
		return strings.Compare(a, b)
	})
	if haupt.Netzbereich == "" && k.hauptBereich != "" {
		out.Vorschlag = k.hauptBereich
	}
	var liste []string
	if k.hauptBereich != "" {
		liste = append(liste, k.hauptBereich)
	}
	for _, b := range reihenfolge {
		if b != k.hauptBereich {
			liste = append(liste, b)
		}
	}
	if len(liste) == 0 {
		return out, &st, nil
	}

	tarife, err := h.repo.ListTarife(ctx, eeg.ID)
	if err != nil {
		return out, &st, err
	}
	einst, err := h.repo.GetEinstellungen(ctx, eeg.ID)
	if err != nil {
		return out, &st, err
	}
	regeln, _ := h.regelnFuer(ctx, eeg, einst)
	ents, err := h.repo.ListNetzEntscheidungen(ctx, eeg.ID)
	if err != nil {
		return out, &st, err
	}
	entByFP := map[string]repository.NetzEntscheidung{}
	for _, e := range ents {
		entByFP[e.Fingerprint] = e
	}
	heute := time.Now().In(viennaLoc).Format("2006-01-02")

	// Zählpunkte mit eigener Netzebene/Tarifart je Netzbereich.
	type abw struct {
		a netzentgelte.Auswahl
		n int
	}
	abweichend := map[string][]*abw{}
	for _, z := range k.zps {
		b, a, x := k.gruppe(z)
		if !x || label[b] == "" {
			continue
		}
		i := slices.IndexFunc(abweichend[b], func(g *abw) bool { return g.a == a })
		if i < 0 {
			abweichend[b] = append(abweichend[b], &abw{a: a})
			i = len(abweichend[b]) - 1
		}
		abweichend[b][i].n++
	}

	for _, b := range liste {
		nb := kvNetzBereich{Netzbereich: b, Label: label[b], Haupt: b == k.hauptBereich, Netzbetreiber: []kvNetzNB{},
			Pakete: []kvNetzPaket{}, Tarifarten: []netzentgelte.Option{}, Netzebenen: []int{}}
		if nb.Label == "" {
			nb.Label = b
		}
		if g := nbJe[b]; g != nil {
			nb.Netzbetreiber = g
		}
		nb.Zaehlpunkte = k.anzahl[b]
		nb.Auswahl = k.vorgabe(b)
		if nb.Haupt {
			nb.Auswahl.Tarifart = haupt.Tarifart
		}
		nb.Wirksam = k.vorgabeWirksam(b)
		nb.Zeilen = k.zeilen(b, nb.Wirksam, false).Bereich
		nb.Netzebenen = netzentgelte.Netzebenen(d, b)
		nb.Tarifarten = netzentgelte.Tarifarten(d, b, nb.Auswahl.Netzebene)
		h.fuellePakete(&nb, d, out.Gemeinschaft, tarife, regeln, entByFP, heute)
		nb.Kontrolle = econtrolKontrolle(tarife, nb)
		out.OffenAnzahl += nb.OffenAnzahl
		out.Bereiche = append(out.Bereiche, nb)

		gruppen := abweichend[b]
		slices.SortFunc(gruppen, func(x, y *abw) int {
			if x.a.Netzebene != y.a.Netzebene {
				return x.a.Netzebene - y.a.Netzebene
			}
			return strings.Compare(x.a.Tarifart, y.a.Tarifart)
		})
		for _, g := range gruppen {
			s := k.zeilen(b, g.a, true)
			ab := kvNetzBereich{Netzbereich: b, Label: nb.Label, Abweichend: true, Zeilen: s.Bereich, ZeilenEbene: s.Ebene, ZeilenTarifart: s.Tarifart,
				Auswahl: g.a, Wirksam: g.a, Netzbetreiber: []kvNetzNB{}, Pakete: []kvNetzPaket{}, Zaehlpunkte: g.n,
				Netzebenen: []int{}, Tarifarten: netzentgelte.Tarifarten(d, b, g.a.Netzebene), Kontrolle: []string{}}
			h.fuellePakete(&ab, d, out.Gemeinschaft, tarife, regeln, entByFP, heute)
			out.OffenAnzahl += ab.OffenAnzahl
			out.Bereiche = append(out.Bereiche, ab)
		}
	}
	return out, &st, nil
}

func (nb *kvNetzBereich) scope() kvScope {
	return kvScope{Bereich: nb.Zeilen, Ebene: nb.ZeilenEbene, Tarifart: nb.ZeilenTarifart}
}

// econtrolKontrolle vergleicht die Netzwerte des neuesten E-Control-Abrufs (gilt nur für
// Netzebene 7 und den Abruftag) mit den Netzwerten, mit denen an diesem Tag gerechnet wird.
// Nur für den Hauptnetzbereich bzw. Bereiche ohne eigene Netzebene, wenn sie Netzebene 7 nutzen.
func econtrolKontrolle(tarife []repository.KVTarifZeile, nb kvNetzBereich) []string {
	out := []string{}
	if nb.Abweichend || nb.Wirksam.Netzebene != 7 {
		return out
	}
	scope := nb.scope()
	var ec *repository.KVTarifZeile
	for i := range tarife {
		t := &tarife[i]
		if !netzAutoritativ(*t) && t.Quelle == "econtrol" && t.Netzbetreiber == "" && scopeVon(*t) == scope &&
			(t.Tarif.NetzArbeitCtKwh > 0 || t.Tarif.NetzFixEurJahr > 0) && (ec == nil || t.GueltigAb > ec.GueltigAb) {
			ec = t
		}
	}
	if ec == nil {
		return out
	}
	n := netzZeileFuer(tarife, scope, ec.GueltigAb)
	if n == nil || scopeVon(*n) != scope {
		return out
	}
	ab := func(name string, e, w float64, einheit string, tol float64) {
		if math.Abs(e-w) > tol {
			out = append(out, name+": E-Control "+strings.ReplaceAll(fmtZahl(math.Round(e*1000)/1000), ".", ",")+" "+einheit+
				", gerechnet wird mit "+strings.ReplaceAll(fmtZahl(math.Round(w*1000)/1000), ".", ",")+" "+einheit+". Bitte prüfen.")
		}
	}
	e, w := ec.Tarif, n.Tarif
	ab("Netz-Arbeitspreis", e.NetzArbeitCtKwh+e.NetzVerlustCtKwh, w.NetzArbeitCtKwh+w.NetzVerlustCtKwh, "ct/kWh (inkl. Netzverlust)", 0.05)
	ab("Fixe Netzkosten", e.NetzFixEurJahr, w.NetzFixEurJahr, "€/Jahr", 2)
	ab("Elektrizitätsabgabe", e.ElAbgabeCtKwh, w.ElAbgabeCtKwh, "ct/kWh", 0.05)
	return out
}

// fuellePakete berechnet Vorschläge und ihren Zustand für einen Netzbereich bzw. eine
// Gruppe von Zählpunkten mit eigener Netzebene.
func (h *KostenvergleichHandler) fuellePakete(nb *kvNetzBereich, d netzentgelte.Stand, gemeinschaft string, tarife []repository.KVTarifZeile,
	regeln kostenvergleich.Regeln, entByFP map[string]repository.NetzEntscheidung, heute string) {
	scope := nb.scope()
	pakete := netzentgelte.Pakete(d, nb.Wirksam, gemeinschaft)
	for i, p := range pakete {
		naechster := "9999-12-31" // Beginn des nächsten Stichtags = Ende dieses Pakets
		if i+1 < len(pakete) {
			naechster = pakete[i+1].GueltigAb
		}
		kp := kvNetzPaket{Paket: p, Zustand: "offen"}
		// Bisherige Netzwerte nur aus einer Zeile mit genau diesem Geltungsbereich (Datenquelle
		// oder von Hand); Lieferant und Einspeisung für die Vorlage aus der neuesten Zeile damit.
		basis := netzZeileFuer(tarife, scope, p.GueltigAb)
		fremd := basis != nil && scopeVon(*basis) != scope
		if basis != nil && !fremd {
			id := basis.ID
			red := regeln.NetzReduktionPct
			if basis.NetzReduktionPct != nil {
				red = *basis.NetzReduktionPct
			}
			t := basis.Tarif
			kp.Bisher = &kvNetzWerte{TarifID: &id, GueltigAb: basis.GueltigAb, Netzbereich: basis.Netzbereich,
				NetzArbeitCtKwh: t.NetzArbeitCtKwh, NetzVerlustCtKwh: t.NetzVerlustCtKwh, NetzFixEurJahr: t.NetzFixEurJahr, ReduktionPct: red,
				ElAbgabeCtKwh: t.ElAbgabeCtKwh, ElAbgabeNichtHaushaltCtKwh: t.ElAbgabeNichtHaushaltCtKwh,
				FoerderbeitragCtKwh: t.FoerderbeitragCtKwh, FoerderpauschaleEur: t.FoerderpauschaleEur}
		}
		lief := lieferZeileFuer(tarife, scope, p.GueltigAb)
		if lief != nil {
			kp.VorlageLieferant, kp.VorlageProdukt = lief.LieferantName, lief.ProduktName
		}
		if fremd {
			basis = nil
		}
		kp.Vorlage, kp.VorlageReduktion, kp.Hinweise = netzVorlage(p, basis, lief)

		if e, ok := entByFP[p.Fingerprint]; ok {
			e := e
			kp.Entscheidung = &e
			switch {
			case e.Entscheidung != "spaeter":
				kp.Zustand = e.Entscheidung
			case e.SpaeterBis != nil && *e.SpaeterBis > heute:
				kp.Zustand = "spaeter"
			}
		}
		if p.Status == "entwurf" && kp.Zustand == "offen" {
			kp.Zustand = "entwurf"
		}
		if kp.Zustand == "offen" {
			// Schon erledigt: die EEG hat für den Zeitraum dieses Pakets (bis zum nächsten
			// Stichtag) eigene Werte ab einem späteren Tag, oder die Zeile ab dem Stichtag
			// enthält genau diese Werte. Eine Zeile erst ab einem späteren Stichtag deckt
			// einen früheren Zeitraum nicht ab: Wer 2027 zuerst übernimmt, bekommt 2026
			// trotzdem angeboten (Kostenvergleich für vergangene Jahre).
			for _, z := range tarife {
				if z.Netzbetreiber == "" && netzAutoritativ(z) && scopeVon(z) == scope && z.GueltigAb > p.GueltigAb && z.GueltigAb < naechster {
					kp.Zustand = "abgedeckt"
					break
				}
			}
			if kp.Zustand == "offen" && basis != nil && scopeVon(*basis) == scope && basis.GueltigAb == p.GueltigAb && netzGleich(p, kp.Bisher) {
				kp.Zustand = "abgedeckt"
			}
		}
		if kp.Zustand == "offen" {
			nb.OffenAnzahl++
		}
		nb.Pakete = append(nb.Pakete, kp)
	}
}

func netzGleich(p netzentgelte.Paket, b *kvNetzWerte) bool {
	if b == nil {
		return false
	}
	gleich := func(v *float64, w float64) bool { return v == nil || nahe(*v, w) }
	return gleich(p.NetzArbeitCtKwh, b.NetzArbeitCtKwh) && gleich(p.NetzVerlustCtKwh, b.NetzVerlustCtKwh) &&
		gleich(p.PauschaleEurJahr, b.NetzFixEurJahr) && gleich(p.ReduktionPct, b.ReduktionPct) &&
		gleich(p.ElAbgabeCtKwh, b.ElAbgabeCtKwh) && gleich(p.ElAbgabeNichtHaushaltCtKwh, b.ElAbgabeNichtHaushaltCtKwh) &&
		gleich(p.FoerderbeitragCtKwh, b.FoerderbeitragCtKwh) &&
		gleich(p.FoerderpauschaleEur, b.FoerderpauschaleEur)
}

// GetNetzentgelte: GET /eegs/{eegID}/kostenvergleich/netzentgelte
func (h *KostenvergleichHandler) GetNetzentgelte(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	resp, _, err := h.netzAntwort(r.Context(), eeg)
	if err != nil {
		slog.Error("netzentgelte: antwort", "error", err)
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	}
	writeKV(w, resp)
}

var reNetzbereich = regexp.MustCompile(`^[a-z0-9_]{1,40}$`)

// PutNetzAuswahl: PUT /eegs/{eegID}/kostenvergleich/netzentgelte/auswahl (nur Admins).
// Body {netzbereich, netzebene, tarifart, haupt}: haupt = Hauptnetzbereich der EEG
// (seine Werte liegen in den allgemeinen Zeilen), sonst Auswahl für einen weiteren
// Netzbereich der EEG.
func (h *KostenvergleichHandler) PutNetzAuswahl(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireAdminEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	var body struct {
		netzentgelte.Auswahl
		Haupt *bool `json:"haupt"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid request body", http.StatusBadRequest)
		return
	}
	a := body.Auswahl
	a.Netzbereich, a.Tarifart = strings.TrimSpace(a.Netzbereich), strings.TrimSpace(a.Tarifart)
	if a.Netzebene < 1 || a.Netzebene > 7 {
		jsonError(w, "netzebene muss 1 bis 7 sein", http.StatusBadRequest)
		return
	}
	if len(a.Netzbereich) > 40 || len(a.Tarifart) > 80 || (a.Netzbereich != "" && !reNetzbereich.MatchString(a.Netzbereich)) {
		jsonError(w, "auswahl ungültig", http.StatusBadRequest)
		return
	}
	st, err := h.repo.GetNetzStand(r.Context())
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	}
	if st.Daten != nil && a.Netzbereich != "" {
		bekannt := false
		for _, o := range netzentgelte.Netzbereiche(*st.Daten) {
			bekannt = bekannt || o.Wert == a.Netzbereich
		}
		if !bekannt {
			jsonError(w, "netzbereich unbekannt", http.StatusBadRequest)
			return
		}
		if a.Tarifart != "" {
			bekannt = false
			for _, o := range netzentgelte.Tarifarten(*st.Daten, a.Netzbereich, a.Netzebene) {
				bekannt = bekannt || o.Wert == a.Tarifart
			}
			if !bekannt {
				a.Tarifart = "" // passt nicht zur Netzebene → Standard
			}
		}
	}
	haupt, err := h.repo.GetNetzAuswahl(r.Context(), eeg.ID)
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	}
	istHaupt := body.Haupt == nil || *body.Haupt || a.Netzbereich == haupt.Netzbereich
	if istHaupt {
		err = h.repo.SetNetzAuswahl(r.Context(), eeg.ID, a)
	} else {
		if a.Netzbereich == "" {
			jsonError(w, "netzbereich fehlt", http.StatusBadRequest)
			return
		}
		err = h.repo.SetNetzAuswahlWeitere(r.Context(), eeg.ID, a)
	}
	if err != nil {
		jsonError(w, "failed to save", http.StatusInternalServerError)
		return
	}
	h.GetNetzentgelte(w, r)
}

var reNBKennung = regexp.MustCompile(`^AT[0-9]{6}$`)

// PutNetzbetreiberZuordnung: PUT /eegs/{eegID}/kostenvergleich/netzentgelte/netzbetreiber (nur Admins).
// Body {kennung, netzbereich}: legt für die Organisation fest, zu welchem Netzbereich ein
// Netzbetreiber gehört ("" = Zuordnung entfernen, dann gilt wieder die Datenquelle).
func (h *KostenvergleichHandler) PutNetzbetreiberZuordnung(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireAdminEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	var body struct {
		Kennung     string `json:"kennung"`
		Netzbereich string `json:"netzbereich"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid request body", http.StatusBadRequest)
		return
	}
	k := strings.ToUpper(strings.TrimSpace(body.Kennung))
	b := strings.TrimSpace(body.Netzbereich)
	if !reNBKennung.MatchString(k) {
		jsonError(w, "kennung: 8 Zeichen wie AT002000", http.StatusBadRequest)
		return
	}
	if b != "" {
		st, err := h.repo.GetNetzStand(r.Context())
		if err != nil {
			jsonError(w, "query error", http.StatusInternalServerError)
			return
		}
		bekannt := false
		if st.Daten != nil {
			for _, o := range netzentgelte.Netzbereiche(*st.Daten) {
				bekannt = bekannt || o.Wert == b
			}
		}
		if !bekannt {
			jsonError(w, "netzbereich unbekannt", http.StatusBadRequest)
			return
		}
	}
	if err := h.repo.SetNetzbetreiberZuordnung(r.Context(), eeg.OrganizationID, k, b, claimUser(r)); err != nil {
		jsonError(w, "failed to save", http.StatusInternalServerError)
		return
	}
	h.GetNetzentgelte(w, r)
}

// paketFuer sucht einen aktuellen Vorschlag nach Fingerprint, samt seinem Netzbereich.
func (h *KostenvergleichHandler) paketFuer(w http.ResponseWriter, r *http.Request, eeg *domain.EEG) (*kvNetzPaket, *kvNetzBereich, bool) {
	fp := chi.URLParam(r, "fingerprint")
	resp, _, err := h.netzAntwort(r.Context(), eeg)
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return nil, nil, false
	}
	for bi := range resp.Bereiche {
		b := &resp.Bereiche[bi]
		for i := range b.Pakete {
			if b.Pakete[i].Fingerprint == fp {
				return &b.Pakete[i], b, true
			}
		}
	}
	jsonError(w, "Vorschlag nicht (mehr) vorhanden; bitte neu laden", http.StatusNotFound)
	return nil, nil, false
}

func claimUser(r *http.Request) *uuid.UUID {
	c := auth.ClaimsFromContext(r.Context())
	if c == nil {
		return nil
	}
	id, err := uuid.Parse(c.Subject)
	if err != nil {
		return nil
	}
	return &id
}

// PostNetzUebernehmen: POST /eegs/{eegID}/kostenvergleich/netzentgelte/{fingerprint}/uebernehmen (nur Admins).
// Schreibt Netzwerte und Abgaben in die Zeile ab dem Stichtag (Hauptnetzbereich:
// allgemeine Zeile, sonst Zeile des Netzbereichs): gibt es sie schon, nur diese Werte;
// sonst eine neue Zeile mit den übrigen Werten der bis dahin gültigen Zeile.
func (h *KostenvergleichHandler) PostNetzUebernehmen(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireAdminEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	p, b, ok := h.paketFuer(w, r, eeg)
	if !ok {
		return
	}
	if p.Status != "in_kraft" {
		jsonError(w, "Entwurf: Übernehmen geht erst, wenn die Verordnung kundgemacht ist.", http.StatusConflict)
		return
	}
	// Ohne gespeicherten Hauptnetzbereich wird der vorgeschlagene jetzt festgehalten,
	// damit die allgemeinen Zeilen nicht später einem anderen Bereich zugerechnet werden.
	if b.Haupt && !b.Abweichend && b.Auswahl.Netzbereich != "" {
		if cur, err := h.repo.GetNetzAuswahl(r.Context(), eeg.ID); err == nil && cur.Netzbereich == "" {
			_ = h.repo.SetNetzAuswahl(r.Context(), eeg.ID, b.Auswahl)
		}
	}
	st, _ := h.repo.GetNetzStand(r.Context())
	herkunft := "netzentgelte-at " + st.Version
	tarife, err := h.repo.ListTarife(r.Context(), eeg.ID)
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	}
	// Gibt es ab dem Stichtag schon eine Zeile mit genau diesem Geltungsbereich (z. B. vom
	// E-Control-Abruf oder von Hand), bekommt sie nur die Netzwerte; sonst eine neue Zeile
	// nur mit Netzwerten (Lieferant und Einspeisung kommen aus ihren eigenen Zeilen).
	scope := b.scope()
	var gleich *repository.KVTarifZeile
	for i := range tarife {
		if tarife[i].Netzbetreiber == "" && tarife[i].GueltigAb == p.GueltigAb && scopeVon(tarife[i]) == scope {
			gleich = &tarife[i]
		}
	}
	if gleich != nil {
		err = h.repo.SetNetzWerte(r.Context(), gleich.ID, repository.NetzWerte{
			Arbeit: p.Vorlage.NetzArbeitCtKwh, Verlust: p.Vorlage.NetzVerlustCtKwh, Fix: p.Vorlage.NetzFixEurJahr, Reduktion: p.VorlageReduktion,
			ElAbgabe: &p.Vorlage.ElAbgabeCtKwh, ElAbgabeNichtHaushalt: p.Vorlage.ElAbgabeNichtHaushaltCtKwh, Foerderbeitrag: &p.Vorlage.FoerderbeitragCtKwh, Foerderpauschale: &p.Vorlage.FoerderpauschaleEur, Herkunft: herkunft})
	} else {
		v := p.Vorlage
		v.LieferantCtKwh, v.LieferantGrundEur, v.EinspeiseCtKwh = 0, 0, 0
		v.MarktMinCtKwh, v.MarktMinGrundEur, v.MarktAvgCtKwh, v.MarktAvgGrundEur, v.MarktEinspMaxCtKwh, v.MarktEinspAvgCtKwh = 0, 0, 0, 0, 0, 0
		z := repository.KVTarifZeile{EegID: eeg.ID, Netzbereich: scope.Bereich, Netzebene: scope.Ebene, Tarifart: scope.Tarifart, GueltigAb: p.GueltigAb, Quelle: "netzentgelte", Tarif: v,
			NetzReduktionPct: p.VorlageReduktion, NetzQuelle: herkunft}
		_, err = h.repo.UpsertTarif(r.Context(), z)
	}
	if err != nil {
		slog.Error("netzentgelte: übernehmen", "error", err)
		jsonError(w, "failed to save", http.StatusInternalServerError)
		return
	}
	if err := h.repo.SetNetzEntscheidung(r.Context(), eeg.ID, p.Fingerprint, p.GueltigAb, "uebernommen", nil, claimUser(r)); err != nil {
		jsonError(w, "failed to save", http.StatusInternalServerError)
		return
	}
	h.GetNetzentgelte(w, r)
}

// PostNetzSpaeter: POST /eegs/{eegID}/kostenvergleich/netzentgelte/{fingerprint}/spaeter (nur Admins).
func (h *KostenvergleichHandler) PostNetzSpaeter(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireAdminEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	p, _, ok := h.paketFuer(w, r, eeg)
	if !ok {
		return
	}
	bis := netzentgelte.SpaeterBis(time.Now().In(viennaLoc), p.GueltigAb)
	if err := h.repo.SetNetzEntscheidung(r.Context(), eeg.ID, p.Fingerprint, p.GueltigAb, "spaeter", &bis, claimUser(r)); err != nil {
		jsonError(w, "failed to save", http.StatusInternalServerError)
		return
	}
	h.GetNetzentgelte(w, r)
}

// PostNetzAktualisieren: POST /eegs/{eegID}/kostenvergleich/netzentgelte/aktualisieren (nur Admins),
// höchstens ein Abruf je Minute.
func (h *KostenvergleichHandler) PostNetzAktualisieren(w http.ResponseWriter, r *http.Request) {
	_, _, ok := requireAdminEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	if h.netzURL == "" {
		jsonError(w, "Datenquelle am Server abgeschaltet (NETZENTGELTE_URL=off)", http.StatusConflict)
		return
	}
	st, _ := h.repo.GetNetzStand(r.Context())
	if st.VersuchtAm == nil || time.Since(*st.VersuchtAm) > time.Minute {
		if err := h.AktualisiereNetzentgelte(r.Context()); err != nil {
			slog.Warn("netzentgelte: abruf fehlgeschlagen", "error", err)
		}
	}
	h.GetNetzentgelte(w, r)
}

var reFingerprint = regexp.MustCompile(`^[0-9a-f]{24}$`)

// merkeEigene vermerkt „Eigene Werte eingetragen“, wenn das Formular aus einem Vorschlag kam.
func (h *KostenvergleichHandler) merkeEigene(r *http.Request, eegID uuid.UUID, fingerprint, gueltigAb string) {
	if !reFingerprint.MatchString(fingerprint) {
		return
	}
	if err := h.repo.SetNetzEntscheidung(r.Context(), eegID, fingerprint, gueltigAb, "eigene", nil, claimUser(r)); err != nil {
		slog.Warn("netzentgelte: eigene werte vermerken", "error", err)
	}
}
