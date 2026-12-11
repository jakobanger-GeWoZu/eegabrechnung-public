package handler

// Kostenvergleich mit und ohne EEG (Migrationen 20261211150000 und 20261211160000, Rechenkern in
// internal/kostenvergleich). Je Mitglied und Monat: was Lieferant, Netzbetreiber und
// EEG verrechnen sollten, was es ohne EEG gekostet hätte, und für Erzeuger der Erlös
// mit und ohne EEG.
//
// Mengen aus den Messdaten (ohne L3), EEG-Beträge aus dem Probelauf der Abrechnung
// (wie „Bisher offener Betrag“), Preise aus kostenvergleich_tarife (E-Control-
// Tarifkalkulator oder von Hand) und dem Vertrag des Mitglieds.
//
// Verwaltung: Karte auf der Mitgliedsseite und Einstellungen. Portal: Tab „Kosten“,
// nur mit eegs.kostenvergleich_portal_enabled (Standard aus — erst nach Freigabe der
// Darstellung durch E-Control einschalten), sonst 404.

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/lutzerb/eegabrechnung/internal/billing"
	"github.com/lutzerb/eegabrechnung/internal/domain"
	"github.com/lutzerb/eegabrechnung/internal/econtrol"
	"github.com/lutzerb/eegabrechnung/internal/invoice"
	"github.com/lutzerb/eegabrechnung/internal/kostenvergleich"
	"github.com/lutzerb/eegabrechnung/internal/repository"
)

// KostenvergleichHandler bündelt Verwaltungs- und Portal-Endpunkte.
type KostenvergleichHandler struct {
	repo        *repository.KostenvergleichRepository
	eegRepo     *repository.EEGRepository
	memberRepo  *repository.MemberRepository
	readingRepo *repository.ReadingRepository
	biller      openBalanceBiller
	portal      *MemberPortalHandler
	// E-Control-Zugang: je Organisation aus kostenvergleich_econtrol_zugang (mit encKey
	// entschlüsselt), sonst nicht eingerichtet. Bewusst kein Zugang für alle Organisationen
	// am Server: laut Nutzungsbedingungen braucht jeder Betreiber einen eigenen.
	encKey      []byte
	neuerClient func(cfg econtrol.Config, zaehler func(context.Context)) TarifkalkulatorClient
	// Datenquelle „netzentgelte-at“ (kostenvergleich_netzentgelte.go); "" = abgeschaltet.
	netzURL    string
	netzClient *http.Client
	// portalLimit: Berechnungen im Portal je Mitglied (jede rechnet bis zu 12 Probeläufe).
	portalLimit interface{ Allow(string) bool }
}

// SetPortalLimit begrenzt die Berechnungen im Mitgliederportal je Mitglied.
func (h *KostenvergleichHandler) SetPortalLimit(l interface{ Allow(string) bool }) { h.portalLimit = l }

func NewKostenvergleichHandler(repo *repository.KostenvergleichRepository, eegRepo *repository.EEGRepository,
	memberRepo *repository.MemberRepository, readingRepo *repository.ReadingRepository,
	biller *billing.Service, portal *MemberPortalHandler, encKey []byte) *KostenvergleichHandler {
	h := &KostenvergleichHandler{repo: repo, eegRepo: eegRepo, memberRepo: memberRepo, readingRepo: readingRepo, portal: portal,
		encKey: encKey, neuerClient: standardClient}
	if biller != nil {
		h.biller = biller
	}
	return h
}

// ---------------------------------------------------------------------------
// Ergebnis

type kvMonat struct {
	Monat     string                      `json:"monat"` // YYYY-MM
	Von       string                      `json:"von"`
	Bis       string                      `json:"bis"`
	Mengen    kostenvergleich.Mengen      `json:"mengen"`
	EEG       kostenvergleich.EEGBetraege `json:"eeg"`
	Ergebnis  kostenvergleich.Ergebnis    `json:"ergebnis"`
	TarifID   *uuid.UUID                  `json:"tarif_id,omitempty"`
	Gerechnet bool                        `json:"gerechnet"` // false = keine Referenzwerte für den Monat
	// ErmaessigungOffen: gerechnet ohne Netz-Ermäßigung, weil für diese Gemeinschaftsart bzw.
	// Netzebene keine hinterlegt ist (Anzeige markiert den Monat).
	ErmaessigungOffen bool `json:"ermaessigung_offen,omitempty"`
}

type kvAnnahmeLieferant struct {
	Quelle   string  `json:"quelle"` // mitglied | richtwert | fehlt
	Name     string  `json:"name"`
	Produkt  string  `json:"produkt"`
	CtKwh    float64 `json:"ct_kwh"`
	GrundEur float64 `json:"grund_eur_jahr"`
}

type kvAnnahmeEinspeisung struct {
	Quelle string  `json:"quelle"` // mitglied | richtwert | fehlt
	CtKwh  float64 `json:"ct_kwh"`
}

type kvTarifInfo struct {
	ID            uuid.UUID             `json:"id"`
	Quelle        string                `json:"quelle"`
	GueltigAb     string                `json:"gueltig_ab"`
	Netzbetreiber string                `json:"netzbetreiber"`
	Netzbereich   string                `json:"netzbereich"`
	Netzebene     int                   `json:"netzebene"`
	AbgerufenAm   *time.Time            `json:"abgerufen_am,omitempty"`
	Tarif         kostenvergleich.Tarif `json:"tarif"`
}

type kvAntwort struct {
	Jahr                int                      `json:"jahr"`
	Von                 string                   `json:"von,omitempty"`
	Bis                 string                   `json:"bis,omitempty"`
	HatDaten            bool                     `json:"hat_daten"`
	Verbraucher         bool                     `json:"verbraucher"`
	Erzeuger            bool                     `json:"erzeuger"`
	Summe               kostenvergleich.Ergebnis `json:"summe"`
	SummeMengen         kostenvergleich.Mengen   `json:"summe_mengen"`
	Monate              []kvMonat                `json:"monate"`
	Regeln              kostenvergleich.Regeln   `json:"regeln"`
	Gemeinschaft        string                   `json:"gemeinschaft_typ"`
	ShareType           string                   `json:"share_type"`
	Lieferant           kvAnnahmeLieferant       `json:"lieferant"`
	Einspeisung         kvAnnahmeEinspeisung     `json:"einspeisung"`
	Tarife              []kvTarifInfo            `json:"tarife"` // verwendete Referenzwerte
	Vertrag             repository.KVMitglied    `json:"vertrag"`
	PLZ                 string                   `json:"plz"`
	Netzbetreiber       []string                 `json:"netzbetreiber"`
	Netzbereiche        []string                 `json:"netzbereiche"`
	DatenquelleEControl bool                     `json:"datenquelle_econtrol"`
	// RichtwertAnderesNetz: Für den Netzbereich des Mitglieds gibt es keine Lieferantenwerte;
	// gerechnet ist mit denen eines anderen Netzbereichs der EEG (Ersatzwert).
	RichtwertAnderesNetz bool `json:"richtwert_anderes_netz"`
	// Quellen: woher die Werte jedes Bausteins stammen (Anzeige der Quellenangaben).
	Quellen kvQuellen `json:"quellen"`
	// LieferantAnderesNetz: Marktvarianten (Landesversorger, Durchschnitt, günstigstes
	// Angebot) mindestens eines Monats aus einem anderen Netzbereich.
	LieferantAnderesNetz bool `json:"lieferant_anderes_netz"`
	// Varianten: Ersparnis gegenüber verschiedenen Lieferanten bzw. Abnehmern
	// (Schwankungsbreite). Spanne = kleinster und größter Vorteil der vollständigen.
	Varianten []kvVariante `json:"varianten"`
	Spanne    *kvSpanne    `json:"spanne,omitempty"`
	Hinweise  []string     `json:"hinweise"`
	// portalHinweise: dieselben Hinweise in Worten für Mitglieder (ohne Verwaltungsschritte);
	// der Portal-Endpunkt gibt sie statt Hinweise aus.
	portalHinweise []string
}

// kvHerkunft: Herkunft der Werte eines Bausteins. art: econtrol (Tarifkalkulator) |
// manuell (von der EEG eingetragen) | mitglied (Vertrag des Mitglieds) | datenquelle
// (netzentgelte-at, Stand = Version der Datenquelle).
type kvHerkunft struct {
	Art          string     `json:"art"`
	AbgerufenAm  *time.Time `json:"abgerufen_am,omitempty"`
	Stand        string     `json:"stand,omitempty"`
	Testumgebung bool       `json:"testumgebung,omitempty"`
}

// kvQuellen je Baustein; Markt = Durchschnitt und günstigstes Angebot (Varianten).
type kvQuellen struct {
	Lieferant   []kvHerkunft `json:"lieferant"`
	Einspeisung []kvHerkunft `json:"einspeisung"`
	Markt       []kvHerkunft `json:"markt"`
	Netz        []kvHerkunft `json:"netz"`
}

func neueQuellen() kvQuellen {
	return kvQuellen{Lieferant: []kvHerkunft{}, Einspeisung: []kvHerkunft{}, Markt: []kvHerkunft{}, Netz: []kvHerkunft{}}
}

// kvMerke fügt eine Herkunft ohne Doppelte hinzu (Tag des Abrufs genügt).
func kvMerke(l *[]kvHerkunft, h kvHerkunft) {
	for _, x := range *l {
		if x.Art == h.Art && x.Stand == h.Stand && x.Testumgebung == h.Testumgebung &&
			(x.AbgerufenAm == nil) == (h.AbgerufenAm == nil) && (x.AbgerufenAm == nil || x.AbgerufenAm.Format("2006-01-02") == h.AbgerufenAm.Format("2006-01-02")) {
			return
		}
	}
	*l = append(*l, h)
}

// zeilenHerkunft: Herkunft der Lieferanten- bzw. Marktwerte einer Zeile.
func zeilenHerkunft(z *repository.KVTarifZeile) kvHerkunft {
	if z.Quelle == "econtrol" {
		return kvHerkunft{Art: "econtrol", AbgerufenAm: z.AbgerufenAm, Testumgebung: z.Testumgebung}
	}
	return kvHerkunft{Art: "manuell"}
}

// netzHerkunft: Herkunft der Netzwerte einer Zeile (Datenquelle oder von Hand).
func netzHerkunft(z *repository.KVTarifZeile) kvHerkunft {
	if v, ok := strings.CutPrefix(z.NetzQuelle, "netzentgelte-at"); ok {
		return kvHerkunft{Art: "datenquelle", Stand: strings.TrimSpace(v)}
	}
	if z.NetzQuelle == "" && z.Quelle == "netzentgelte" {
		return kvHerkunft{Art: "datenquelle"}
	}
	return kvHerkunft{Art: "manuell"}
}

// hinweis fügt einen Hinweis für die Verwaltung und seine Fassung für das Portal hinzu.
func (a *kvAntwort) hinweis(verwaltung, portal string) {
	a.Hinweise = append(a.Hinweise, verwaltung)
	if portal != "" && !slices.Contains(a.portalHinweise, portal) {
		a.portalHinweise = append(a.portalHinweise, portal)
	}
}

// fuerPortal: Antwort für das Mitgliederportal mit den Hinweisen in Worten für Mitglieder.
func (a kvAntwort) fuerPortal() kvAntwort {
	a.Hinweise = a.portalHinweise
	if a.Hinweise == nil {
		a.Hinweise = []string{}
	}
	return a
}

// kvVariante: Ergebnis des Jahres mit anderen Lieferanten-/Einspeisepreisen.
type kvVariante struct {
	Key           string  `json:"key"` // vertrag | landesversorger | durchschnitt | guenstigster
	Label         string  `json:"label"`
	Vollstaendig  bool    `json:"vollstaendig"` // für jeden gerechneten Monat gab es Preise
	OhneEEGEur    float64 `json:"bezug_ohne_eeg_eur"`
	MitEEGEur     float64 `json:"bezug_mit_eeg_eur"`
	ErsparnisEur  float64 `json:"ersparnis_eur"`
	MehrerloesEur float64 `json:"mehrerloes_eur"`
	VorteilEur    float64 `json:"vorteil_eur"`
}

type kvSpanne struct {
	MinVorteilEur float64 `json:"min_vorteil_eur"`
	MaxVorteilEur float64 `json:"max_vorteil_eur"`
	MinKey        string  `json:"min_key"`
	MaxKey        string  `json:"max_key"`
}

// kvVariantenDefs: Reihenfolge und Preise der Varianten. preis liefert Lieferant
// ct/kWh, Grundpreis €/Jahr und Einspeisevergütung ct/kWh aus der Referenzzeile;
// ok=false, wenn ein nötiger Wert fehlt.
var kvVariantenDefs = []struct {
	key, label string
	preis      func(t kostenvergleich.Tarif) (ct, grund, einsp float64)
}{
	{"landesversorger", "Örtlicher Landesversorger", func(t kostenvergleich.Tarif) (float64, float64, float64) {
		return t.LieferantCtKwh, t.LieferantGrundEur, t.EinspeiseCtKwh
	}},
	{"durchschnitt", "Durchschnitt aller Angebote", func(t kostenvergleich.Tarif) (float64, float64, float64) {
		return t.MarktAvgCtKwh, t.MarktAvgGrundEur, t.MarktEinspAvgCtKwh
	}},
	{"guenstigster", "Günstigstes Angebot (bzw. höchste Einspeisevergütung)", func(t kostenvergleich.Tarif) (float64, float64, float64) {
		return t.MarktMinCtKwh, t.MarktMinGrundEur, t.MarktEinspMaxCtKwh
	}},
}

// kvVariantenBeschriften: Die Varianten heißen nur dann „Örtlicher Landesversorger“ bzw.
// tragen keinen Zusatz, wenn ihre Werte in allen Monaten aus dem E-Control-
// Tarifkalkulator stammen: der Landesversorger nach den Herkünften von Lieferanten- und
// Einspeisepreis (Richtwert, ohne den eigenen Vertrag des Mitglieds), Durchschnitt und
// günstigstes Angebot nach den Marktwerten. Sonst „Richtwert der EEG“ bzw. „laut Eingabe
// der Verwaltung“; Werte eines anderen Netzbereichs zusätzlich „Ersatzwert“.
func kvVariantenBeschriften(v []kvVariante, lief, einsp, markt []kvHerkunft, anderesNetz bool) {
	nurEC := func(ls ...[]kvHerkunft) bool {
		n := 0
		for _, l := range ls {
			for _, h := range l {
				if h.Art == "mitglied" {
					continue
				}
				if h.Art != "econtrol" {
					return false
				}
				n++
			}
		}
		return n > 0
	}
	landesEC, marktEC := nurEC(lief, einsp), nurEC(markt)
	for i := range v {
		switch v[i].Key {
		case "landesversorger":
			if !landesEC {
				v[i].Label = "Richtwert der EEG (Lieferant laut Eingabe der Verwaltung)"
			}
		case "durchschnitt", "guenstigster":
			if !marktEC {
				v[i].Label += " (laut Eingabe der Verwaltung)"
			}
		default:
			continue
		}
		if anderesNetz {
			if v[i].Key == "landesversorger" && landesEC {
				v[i].Label = "Landesversorger eines anderen Netzbereichs"
			}
			v[i].Label += " – Ersatzwert aus einem anderen Netzbereich"
		}
	}
}

// kvVorschauCache hält EEG-weite Probeläufe je Zeitraum, damit der Vergleich für die
// ganze EEG nicht je Mitglied und Monat abrechnet.
type kvVorschauCache struct {
	m map[string]map[uuid.UUID]kostenvergleich.EEGBetraege
}

func (c *kvVorschauCache) get(ctx context.Context, b openBalanceBiller, eegID uuid.UUID, von, bis time.Time) (map[uuid.UUID]kostenvergleich.EEGBetraege, error) {
	key := von.Format(time.RFC3339) + "|" + bis.Format(time.RFC3339)
	if v, ok := c.m[key]; ok {
		return v, nil
	}
	out := map[uuid.UUID]kostenvergleich.EEGBetraege{}
	res, err := b.RunBilling(ctx, eegID, billing.RunOptions{PeriodStart: von, PeriodEnd: bis, Preview: true, SkipPDF: true})
	if err != nil && !errors.Is(err, billing.ErrNoReadings) {
		return nil, err
	}
	if res != nil {
		for _, inv := range res.Invoices {
			e := out[inv.MemberID]
			e.BezugEur += inv.ConsumptionNetAmount + inv.ConsumptionVatAmount
			e.GutschriftEur += inv.GenerationNetAmount + inv.GenerationVatAmount
			out[inv.MemberID] = e
		}
	}
	if c.m == nil {
		c.m = map[string]map[uuid.UUID]kostenvergleich.EEGBetraege{}
	}
	c.m[key] = out
	return out, nil
}

// kvVariantenAntwort baut die Liste der Varianten und die Spanne. Mit eigenem Vertrag
// steht das Hauptergebnis als „vertrag“ vorne.
func kvVariantenAntwort(haupt kostenvergleich.Ergebnis, mitVertrag bool, summe map[string]kostenvergleich.Ergebnis,
	fehlt map[string]bool, alleMonate bool) ([]kvVariante, *kvSpanne) {
	aus := func(key, label string, e kostenvergleich.Ergebnis, voll bool) kvVariante {
		e = kostenvergleich.Runde(e)
		return kvVariante{Key: key, Label: label, Vollstaendig: voll, OhneEEGEur: e.BezugOhneEEG.SummeEur,
			MitEEGEur: e.BezugMitEEG.SummeEur, ErsparnisEur: e.ErsparnisEur, MehrerloesEur: e.MehrerloesEur, VorteilEur: e.VorteilEur}
	}
	out := []kvVariante{}
	if mitVertrag {
		out = append(out, aus("vertrag", "Ihr eigener Vertrag", haupt, alleMonate))
	}
	for _, d := range kvVariantenDefs {
		e, ok := summe[d.key]
		if !ok {
			continue
		}
		out = append(out, aus(d.key, d.label, e, alleMonate && !fehlt[d.key]))
	}
	var sp *kvSpanne
	for _, v := range out {
		if !v.Vollstaendig {
			continue
		}
		if sp == nil {
			sp = &kvSpanne{MinVorteilEur: v.VorteilEur, MaxVorteilEur: v.VorteilEur, MinKey: v.Key, MaxKey: v.Key}
			continue
		}
		if v.VorteilEur < sp.MinVorteilEur {
			sp.MinVorteilEur, sp.MinKey = v.VorteilEur, v.Key
		}
		if v.VorteilEur > sp.MaxVorteilEur {
			sp.MaxVorteilEur, sp.MaxKey = v.VorteilEur, v.Key
		}
	}
	return out, sp
}

// regelnFuer: Einstellungen der EEG überschreiben die abgeleiteten Regeln.
func (h *KostenvergleichHandler) regelnFuer(ctx context.Context, eeg *domain.EEG, e repository.KVEinstellungen) (kostenvergleich.Regeln, string) {
	share := h.eegRepo.ResolveShareType(ctx, eeg)
	r := kostenvergleich.StandardRegeln(eeg.GemeinschaftTyp, share)
	if e.NetzReduktionPct != nil {
		r.NetzReduktionPct = *e.NetzReduktionPct
		r.NetzReduktionOffen = false
	}
	if e.ElAbgabeBefreit != nil {
		r.ElAbgabeBefreit = *e.ElAbgabeBefreit
	}
	if e.FoerderbeitragBefreit != nil {
		r.FoerderbeitragBefreit = *e.FoerderbeitragBefreit
	}
	return r, share
}

// ermaessigungFuer: Regeln eines Monats. zeile = Ermäßigung der Referenzwert-Zeile (nil =
// keine), ausEinstellungen = die EEG hat die Ermäßigung in den Einstellungen festgelegt.
// Die eingebauten Werte für EEG (28 bzw. 57 %) gelten laut Verordnung 2026 nur für die
// Netzebenen 6 und 7; für eine andere Netzebene ohne Wert aus Zeile oder Einstellungen ist
// die Ermäßigung offen (kein Wert angenommen). Offen heißt: ohne Ermäßigung gerechnet.
func ermaessigungFuer(basis kostenvergleich.Regeln, zeile *float64, ausEinstellungen bool, gemeinschaftTyp string, ebene int) kostenvergleich.Regeln {
	r := basis
	switch {
	case zeile != nil:
		r.NetzReduktionPct, r.NetzReduktionOffen = *zeile, false
	case ausEinstellungen:
	case gemeinschaftTyp == "EEG" && ebene >= 1 && ebene <= 5:
		r.NetzReduktionOffen = true
	}
	if r.NetzReduktionOffen {
		r.NetzReduktionPct = 0
	}
	return r
}

// kvHaushalt: ob für ein Mitglied der Haushaltssatz der Elektrizitätsabgabe gilt
// (§ 7 Abs. 16 Z 1 ElAbgG: Lieferung an natürliche Personen für den Haushalt). Privat (und
// ohne Angabe, Standard „privat“) = Haushalt; Unternehmen, Verein und Gemeinde = kein
// Haushalt; Kleinunternehmer, pauschalierte Landwirte und Unbekanntes = unklar (natürliche
// Person möglich, Verbrauch aber oft betrieblich), dann allgemeiner Satz mit Hinweis.
func kvHaushalt(rolle string) (haushalt, unklar bool) {
	switch rolle {
	case "", "privat":
		return true, false
	case "unternehmen", "verein", "gemeinde_bga", "gemeinde_hoheitlich":
		return false, false
	}
	return false, true
}

// elAbgabeFuerMitglied setzt für Nicht-Haushalte den Satz für Nicht-Haushalte ein, wenn die
// Zeile einen eigenen nennt.
func elAbgabeFuerMitglied(t *kostenvergleich.Tarif, haushalt bool) {
	if !haushalt && t.ElAbgabeNichtHaushaltCtKwh > 0 {
		t.ElAbgabeCtKwh = t.ElAbgabeNichtHaushaltCtKwh
	}
}

// kvHinweisErmaessigungOffen: Hinweis für die Verwaltung, wenn Monate ohne hinterlegte
// Ermäßigung gerechnet sind.
func kvHinweisErmaessigungOffen(gemeinschaftTyp string, ebene int) string {
	if gemeinschaftTyp == "EEG" {
		return "Ermäßigung für Netzebene " + itoa(ebene) + " noch nicht hinterlegt: Die markierten Monate sind ohne Ermäßigung auf das Netzentgelt gerechnet. " +
			"Netzentgelte aus der Datenquelle übernehmen oder die Ermäßigung unter Einstellungen › Kostenvergleich eintragen."
	}
	return "Ermäßigung für diese Gemeinschaftsart noch nicht hinterlegt: Die markierten Monate sind ohne Ermäßigung auf das Netzentgelt gerechnet. " +
		"Wer den geltenden Satz kennt, trägt ihn unter Einstellungen › Kostenvergleich ein."
}

var errKVMemberFremd = errors.New("member not in eeg")

// rechne baut den Vergleich eines Mitglieds für ein Kalenderjahr.
func (h *KostenvergleichHandler) rechne(ctx context.Context, eeg *domain.EEG, memberID uuid.UUID, jahr int, vs *kvVorschauCache) (kvAntwort, error) {
	loc := viennaLoc
	resp := kvAntwort{Jahr: jahr, Monate: []kvMonat{}, Tarife: []kvTarifInfo{}, Hinweise: []string{}, Netzbetreiber: []string{}, Varianten: []kvVariante{},
		Quellen: neueQuellen()}

	member, err := h.memberRepo.GetByID(ctx, memberID)
	if err != nil || member == nil || member.EegID != eeg.ID {
		return resp, errKVMemberFremd
	}
	einst, err := h.repo.GetEinstellungen(ctx, eeg.ID)
	if err != nil {
		return resp, err
	}
	resp.Regeln, resp.ShareType = h.regelnFuer(ctx, eeg, einst)
	resp.Gemeinschaft = eeg.GemeinschaftTyp
	tarife, err := h.repo.ListTarife(ctx, eeg.ID)
	if err != nil {
		return resp, err
	}
	vertrag, err := h.repo.GetMitglied(ctx, memberID)
	if err != nil {
		return resp, err
	}
	resp.Vertrag = vertrag
	plz, nb, err := h.repo.MitgliedPLZUndNetzbetreiber(ctx, memberID)
	if err != nil {
		return resp, err
	}
	resp.PLZ = plz
	if nb != nil {
		resp.Netzbetreiber = nb
	}
	// Netzbereich, Netzebene und Tarifart je Zählpunkt (Referenzwerte je Geltungsbereich).
	nk, err := h.netzKontext(ctx, eeg, nil)
	if err != nil {
		return resp, err
	}
	mnetz, unbekannt, netzHinweise := nk.mitglied(memberID, nb, tarife)
	resp.Netzbereiche = mnetz.Bereiche
	if resp.Netzbereiche == nil {
		resp.Netzbereiche = []string{}
	}
	for _, x := range netzHinweise {
		resp.hinweis(x, "Ihre Zählpunkte haben unterschiedliche Netztarife. Gerechnet ist mit dem Netztarif Ihres ersten Zählpunkts für den Strombezug.")
	}
	if len(unbekannt) > 0 && mnetz.Fehlt == "" {
		resp.hinweis("Netzbereich für Netzbetreiber "+strings.Join(unbekannt, ", ")+
			" unbekannt: gerechnet nur mit dem Netzbereich der übrigen Zählpunkte. Zuordnen unter Einstellungen › Kostenvergleich.",
			"Für einen Ihrer Zählpunkte kennt die Energiegemeinschaft den Netztarif noch nicht. Gerechnet ist mit dem Netztarif Ihrer übrigen Zählpunkte.")
	}

	// Zeitraum: Kalenderjahr, begrenzt auf die gelieferten Daten (letzter vollständiger Tag).
	first, last, err := h.readingRepo.MemberDataWindow(ctx, eeg.ID, memberID)
	if err != nil {
		return resp, err
	}
	von := time.Date(jahr, 1, 1, 0, 0, 0, 0, loc)
	bis := time.Date(jahr, 12, 31, 23, 59, 59, 0, loc)
	if first == nil || last == nil {
		return resp, nil
	}
	if f := first.In(loc); f.After(von) {
		von = time.Date(f.Year(), f.Month(), f.Day(), 0, 0, 0, 0, loc)
	}
	l := last.Add(15 * time.Minute).In(loc)
	if lastDay := time.Date(l.Year(), l.Month(), l.Day()-1, 23, 59, 59, 0, loc); lastDay.Before(bis) {
		bis = lastDay
	}
	if !von.Before(bis) {
		return resp, nil
	}

	rows, err := h.readingRepo.GetMemberEnergy(ctx, memberID, von, bis, "month", false)
	if err != nil {
		return resp, err
	}
	mengen := map[string]repository.PortalEnergyRow{}
	for _, r := range rows {
		mengen[r.Period] = r
	}

	// Fixkosten je Bezugs-Zählpunkt (heute angemeldete; vereinfachend für das ganze Jahr).
	bezugZPs := nk.bezugZaehlpunkte(memberID)
	// Umsatzsteuer auf die Einspeisung: dieselbe Regel wie auf der EEG-Gutschrift.
	einspUSt := invoice.GenerationVATPct(member)
	// Elektrizitätsabgabe: Haushaltssatz nur für Haushalte (natürliche Personen).
	haushalt, rolleUnklar := kvHaushalt(member.BusinessRole)
	elUnklar, elNurEinSatz := false, false

	richtwertFehlt, einspeiseFehlt, netzFehlt, ermOffen := false, false, false, false
	liefAnderesNetz := false                 // Marktwerte bzw. Richtwert aus einem anderen Netzbereich
	var letzteRegeln *kostenvergleich.Regeln // Regeln des neuesten gerechneten Monats (Anzeige)
	ermaessigungen := []float64{}            // je Monat verwendete Ermäßigung, ohne Doppelte
	varSumme := map[string]kostenvergleich.Ergebnis{}
	varFehlt := map[string]bool{}
	for m := time.Date(von.Year(), von.Month(), 1, 0, 0, 0, 0, loc); !m.After(bis); m = m.AddDate(0, 1, 0) {
		key := m.Format("2006-01")
		row, ok := mengen[key]
		if !ok {
			continue
		}
		mVon, mBis := m, m.AddDate(0, 1, 0).Add(-time.Second)
		if mVon.Before(von) {
			mVon = von
		}
		if mBis.After(bis) {
			mBis = bis
		}
		tageImMonat := float64(m.AddDate(0, 1, 0).Sub(m).Hours()) / 24
		tage := math.Round(mBis.Add(time.Second).Sub(mVon).Hours()/24*100) / 100
		mg := kostenvergleich.Mengen{
			VerbrauchKwh: row.WhTotalConsumption, EEGBezugKwh: row.WhCommunity,
			ErzeugungKwh: row.WhTotalGeneration, EEGEinspeisungKwh: row.WhCommunityGen,
			Monatsanteil: math.Min(tage/tageImMonat, 1), BezugZaehlpunkte: bezugZPs,
		}
		if mg.VerbrauchKwh > 0 {
			resp.Verbraucher = true
		}
		if mg.ErzeugungKwh > 0 {
			resp.Erzeuger = true
		}

		var eegBetr kostenvergleich.EEGBetraege
		if vs != nil && h.biller != nil {
			alle, err := vs.get(ctx, h.biller, eeg.ID, mVon, mBis)
			if err != nil {
				slog.Error("kostenvergleich: preview eeg", "error", err, "monat", key)
				return resp, err
			}
			eegBetr = alle[memberID]
		} else if h.biller != nil {
			res, err := h.biller.RunBilling(ctx, eeg.ID, billing.RunOptions{
				PeriodStart: mVon, PeriodEnd: mBis, MemberIDs: []uuid.UUID{memberID}, Preview: true, SkipPDF: true,
			})
			if err != nil && !errors.Is(err, billing.ErrNoReadings) {
				slog.Error("kostenvergleich: preview", "error", err, "member_id", memberID, "monat", key)
				return resp, err
			}
			if res != nil {
				for _, inv := range res.Invoices {
					if inv.MemberID == memberID {
						eegBetr.BezugEur += inv.ConsumptionNetAmount + inv.ConsumptionVatAmount
						eegBetr.GutschriftEur += inv.GenerationNetAmount + inv.GenerationVatAmount
					}
				}
			}
		}

		km := kvMonat{Monat: key, Von: mVon.Format("2006-01-02"), Bis: mBis.Format("2006-01-02"), Mengen: mg, EEG: eegBetr}
		// Kein stilles Ausweichen: Fehlen Netzwerte oder (ohne eigenen Vertrag) der
		// Lieferanten- bzw. Einspeisepreis, wird der Monat nicht gerechnet.
		tz, ohneNetz, lief := tarifMitNetz(tarife, mnetz, m.Format("2006-01-02"))
		fremdLief := liefFremd(lief, mnetz) && (vertrag.LieferantCtKwh == nil || vertrag.EinspeiseCtKwh == nil)
		if tz == nil || ohneNetz {
			netzFehlt = true
		}
		if mg.VerbrauchKwh > 0 && vertrag.LieferantCtKwh == nil && (lief == nil || lief.Tarif.LieferantCtKwh <= 0) {
			richtwertFehlt = true
			tz = nil
		}
		if mg.ErzeugungKwh > 0 && vertrag.EinspeiseCtKwh == nil && (lief == nil || lief.Tarif.EinspeiseCtKwh <= 0) {
			einspeiseFehlt = true
			tz = nil
		}
		if tz == nil || ohneNetz {
			resp.Monate = append(resp.Monate, km)
			continue
		}
		t := tz.Tarif
		// Ermäßigung: aus der Zeile (z. B. Datenquelle, neue Verordnung ab 1.1.2027), sonst aus
		// den Einstellungen, sonst die eingebaute Regel des Gemeinschaftstyps.
		regeln := ermaessigungFuer(resp.Regeln, tz.NetzReduktionPct, einst.NetzReduktionPct != nil, eeg.GemeinschaftTyp, mnetz.Ebene)
		if regeln.NetzReduktionOffen {
			km.ErmaessigungOffen = true
			ermOffen = true
		} else if !slices.Contains(ermaessigungen, regeln.NetzReduktionPct) {
			ermaessigungen = append(ermaessigungen, regeln.NetzReduktionPct)
		}
		letzteRegeln = &regeln
		if vertrag.LieferantCtKwh != nil {
			t.LieferantCtKwh = *vertrag.LieferantCtKwh
		}
		if vertrag.LieferantGrundEur != nil {
			t.LieferantGrundEur = *vertrag.LieferantGrundEur
		}
		if vertrag.EinspeiseCtKwh != nil {
			t.EinspeiseCtKwh = *vertrag.EinspeiseCtKwh
		}
		t.EinspeiseUStPct = einspUSt
		if !haushalt && t.ElAbgabeNichtHaushaltCtKwh > 0 {
			elUnklar = elUnklar || rolleUnklar
		} else if !haushalt && t.ElAbgabeCtKwh > 0 && (tz.Quelle == "manuell" || tz.NetzQuelle == "manuell") {
			elNurEinSatz = true
		}
		elAbgabeFuerMitglied(&t, haushalt)
		km.Ergebnis = kostenvergleich.Runde(kostenvergleich.Rechne(mg, t, regeln, eegBetr))
		km.Gerechnet = true
		// Quellenangaben je Baustein
		kvMerke(&resp.Quellen.Netz, netzHerkunft(tz))
		if mg.VerbrauchKwh > 0 {
			if vertrag.LieferantCtKwh != nil {
				kvMerke(&resp.Quellen.Lieferant, kvHerkunft{Art: "mitglied"})
			} else if lief != nil {
				kvMerke(&resp.Quellen.Lieferant, zeilenHerkunft(lief))
			}
		}
		if mg.ErzeugungKwh > 0 {
			if vertrag.EinspeiseCtKwh != nil {
				kvMerke(&resp.Quellen.Einspeisung, kvHerkunft{Art: "mitglied"})
			} else if lief != nil {
				kvMerke(&resp.Quellen.Einspeisung, zeilenHerkunft(lief))
			}
		}
		if lief != nil && (lief.Tarif.MarktAvgCtKwh > 0 || lief.Tarif.MarktMinCtKwh > 0 || lief.Tarif.MarktEinspAvgCtKwh > 0) {
			kvMerke(&resp.Quellen.Markt, zeilenHerkunft(lief))
		}
		if liefFremd(lief, mnetz) {
			liefAnderesNetz = true
			resp.RichtwertAnderesNetz = resp.RichtwertAnderesNetz || fremdLief
		}
		for _, d := range kvVariantenDefs {
			ct, grund, einsp := d.preis(tz.Tarif)
			if (mg.VerbrauchKwh > 0 && ct <= 0) || (mg.ErzeugungKwh > 0 && einsp <= 0) {
				varFehlt[d.key] = true
				continue
			}
			tv := tz.Tarif
			tv.LieferantCtKwh, tv.LieferantGrundEur, tv.EinspeiseCtKwh = ct, grund, einsp
			tv.EinspeiseUStPct = einspUSt
			elAbgabeFuerMitglied(&tv, haushalt)
			varSumme[d.key] = kostenvergleich.Addiere(varSumme[d.key], kostenvergleich.Runde(kostenvergleich.Rechne(mg, tv, regeln, eegBetr)))
		}
		id := tz.ID
		km.TarifID = &id
		resp.Monate = append(resp.Monate, km)
		resp.Summe = kostenvergleich.Addiere(resp.Summe, km.Ergebnis)
		resp.SummeMengen.VerbrauchKwh += mg.VerbrauchKwh
		resp.SummeMengen.EEGBezugKwh += mg.EEGBezugKwh
		resp.SummeMengen.ErzeugungKwh += mg.ErzeugungKwh
		resp.SummeMengen.EEGEinspeisungKwh += mg.EEGEinspeisungKwh
		resp.SummeMengen.Monatsanteil += mg.Monatsanteil

		for _, z := range []*repository.KVTarifZeile{tz, lief} {
			if z == nil || slices.ContainsFunc(resp.Tarife, func(x kvTarifInfo) bool { return x.ID == z.ID }) {
				continue
			}
			resp.Tarife = append(resp.Tarife, kvTarifInfo{ID: z.ID, Quelle: z.Quelle, GueltigAb: z.GueltigAb,
				Netzbetreiber: z.Netzbetreiber, Netzbereich: z.Netzbereich, Netzebene: z.Netzebene, AbgerufenAm: z.AbgerufenAm, Tarif: z.Tarif})

		}
	}
	resp.Summe = kostenvergleich.Runde(resp.Summe)
	resp.HatDaten = len(resp.Monate) > 0
	resp.Varianten, resp.Spanne = kvVariantenAntwort(resp.Summe, vertrag.LieferantCtKwh != nil || vertrag.EinspeiseCtKwh != nil, varSumme, varFehlt, !netzFehlt && !richtwertFehlt && !einspeiseFehlt)
	resp.LieferantAnderesNetz = liefAnderesNetz
	for _, l := range [][]kvHerkunft{resp.Quellen.Lieferant, resp.Quellen.Einspeisung, resp.Quellen.Markt} {
		for _, x := range l {
			resp.DatenquelleEControl = resp.DatenquelleEControl || x.Art == "econtrol"
		}
	}
	kvVariantenBeschriften(resp.Varianten, resp.Quellen.Lieferant, resp.Quellen.Einspeisung, resp.Quellen.Markt, liefAnderesNetz)
	if liefAnderesNetz {
		resp.hinweis("Für den Netzbereich dieses Mitglieds sind keine Lieferantenwerte hinterlegt. "+
			"Landesversorger, Durchschnitt und günstigstes Angebot stammen aus einem anderen Netzbereich der EEG (Ersatzwert). "+
			"Lieferantenwerte für den eigenen Netzbereich abrufen oder eintragen (Einstellungen › Kostenvergleich › Lieferant und Einspeisung).",
			"Für Ihre Region liegen keine eigenen Vergleichspreise vor. Verglichen wird mit Strompreisen aus einer anderen Region der Gemeinschaft.")
	}
	resp.Von, resp.Bis = von.Format("2006-01-02"), bis.Format("2006-01-02")

	// Annahmen für die Anzeige: Richtwert des neuesten verwendeten Tarifs.
	var ref *repository.KVTarifZeile
	if n := len(resp.Monate); n > 0 {
		ref, _, _ = tarifMitNetz(tarife, mnetz, resp.Monate[n-1].Monat+"-01")
	}
	resp.Lieferant = kvAnnahmeLieferant{Quelle: "fehlt"}
	if vertrag.LieferantCtKwh != nil {
		resp.Lieferant = kvAnnahmeLieferant{Quelle: "mitglied", Name: vertrag.LieferantName, Produkt: vertrag.ProduktName, CtKwh: *vertrag.LieferantCtKwh}
		if vertrag.LieferantGrundEur != nil {
			resp.Lieferant.GrundEur = *vertrag.LieferantGrundEur
		} else if ref != nil {
			resp.Lieferant.GrundEur = ref.Tarif.LieferantGrundEur
		}
	} else if ref != nil && ref.Tarif.LieferantCtKwh > 0 {
		resp.Lieferant = kvAnnahmeLieferant{Quelle: "richtwert", Name: ref.LieferantName, Produkt: ref.ProduktName,
			CtKwh: ref.Tarif.LieferantCtKwh, GrundEur: ref.Tarif.LieferantGrundEur}
	}
	resp.Einspeisung = kvAnnahmeEinspeisung{Quelle: "fehlt"}
	if vertrag.EinspeiseCtKwh != nil {
		resp.Einspeisung = kvAnnahmeEinspeisung{Quelle: "mitglied", CtKwh: *vertrag.EinspeiseCtKwh}
	} else if ref != nil && ref.Tarif.EinspeiseCtKwh > 0 {
		resp.Einspeisung = kvAnnahmeEinspeisung{Quelle: "richtwert", CtKwh: ref.Tarif.EinspeiseCtKwh}
	}

	// Angezeigte Regel: die des neuesten gerechneten Monats.
	if letzteRegeln != nil {
		resp.Regeln = *letzteRegeln
	}
	if ermOffen {
		resp.hinweis(kvHinweisErmaessigungOffen(eeg.GemeinschaftTyp, mnetz.Ebene),
			"Wie stark das Netzentgelt für Strom aus der Gemeinschaft ermäßigt ist, ist hier noch nicht hinterlegt. "+
				"Die mit * markierten Monate sind ohne Ermäßigung gerechnet; Ihr tatsächlicher Vorteil kann höher sein.")
	}
	if elUnklar {
		resp.hinweis("Elektrizitätsabgabe: Ob für die Rolle „"+member.BusinessRole+"“ der Haushaltssatz gilt "+
			"(nur Lieferungen an natürliche Personen für den Haushalt), ist nicht eindeutig. Gerechnet mit dem allgemeinen Satz.",
			"Die Elektrizitätsabgabe ist mit dem allgemeinen Satz gerechnet, nicht mit dem niedrigeren Satz für Haushalte.")
	}
	if elNurEinSatz {
		resp.hinweis("Elektrizitätsabgabe: Die eigenen Werte nennen nur einen Satz. Ist es der Haushaltssatz, "+
			"gilt er nicht für dieses Mitglied; den Satz für Nicht-Haushalte in den eigenen Werten ergänzen (Einstellungen › Kostenvergleich › Netz und Abgaben).",
			"Die Elektrizitätsabgabe ist mit einem einheitlichen Satz gerechnet. Für Unternehmen und Vereine kann ein höherer Satz gelten.")
	}
	if len(ermaessigungen) > 1 {
		txt := make([]string, len(ermaessigungen))
		for i, v := range ermaessigungen {
			txt[i] = strings.ReplaceAll(strconv.FormatFloat(v, 'f', -1, 64), ".", ",") + " %"
		}
		resp.hinweis("Die Ermäßigung auf den Netz-Arbeitspreis ändert sich im Zeitraum ("+strings.Join(txt, ", ")+
			"); jeder Monat ist mit seinem Wert gerechnet.",
			"Die Ermäßigung auf das Netzentgelt für Strom aus der Gemeinschaft ändert sich im Jahr ("+strings.Join(txt, ", ")+
				"). Jeder Monat ist mit seinem Wert gerechnet.")
	}
	if netzFehlt {
		was := mnetz.Fehlt
		if was == "" {
			was = "Netzentgelte übernehmen"
		}
		resp.hinweis("Für einzelne Monate fehlen Netzentgelte und Abgaben; diese Monate sind nicht gerechnet. Erst "+was+
			" (Einstellungen › Kostenvergleich › Netzentgelte).",
			"Für einzelne Monate fehlen der Energiegemeinschaft noch die Netztarife. Diese Monate sind nicht gerechnet.")
	}
	if richtwertFehlt {
		resp.hinweis("Für einzelne Monate fehlt ein Lieferantenpreis; diese Monate sind nicht gerechnet. Erst Lieferantenwerte abrufen (Einstellungen › Kostenvergleich › Lieferant und Einspeisung) oder einen eigenen Vertrag eintragen.",
			"Für einzelne Monate fehlt ein Vergleichspreis für den Strom. Diese Monate sind nicht gerechnet. Wenn Sie Ihren eigenen Vertrag eintragen, wird mit diesem gerechnet.")
	}
	if einspeiseFehlt {
		resp.hinweis("Für einzelne Monate fehlt ein Einspeisepreis; diese Monate sind nicht gerechnet. Erst Lieferantenwerte abrufen (Einstellungen › Kostenvergleich › Lieferant und Einspeisung) oder einen eigenen Vertrag eintragen.",
			"Für einzelne Monate fehlt ein Vergleichspreis für Ihre Einspeisung. Diese Monate sind nicht gerechnet. Wenn Sie die Vergütung Ihres Abnehmers eintragen, wird mit dieser gerechnet.")
	}
	if eeg.FeeBillingMode == "per_invoice" {
		resp.hinweis("Die EEG verrechnet Fixgebühren einmal je Abrechnungslauf; im Vergleich sind sie je Monat angesetzt.",
			"Ihre Energiegemeinschaft verrechnet feste Gebühren einmal je Abrechnung. Im Vergleich sind sie auf die Monate verteilt.")
	}
	return resp, nil
}

func kvJahr(r *http.Request) (int, bool) {
	now := time.Now().In(viennaLoc)
	s := r.URL.Query().Get("jahr")
	if s == "" {
		return now.Year(), true
	}
	j, err := strconv.Atoi(s)
	if err != nil || j < 2000 || j > now.Year() {
		return 0, false
	}
	return j, true
}

func writeKV(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

// ---------------------------------------------------------------------------
// Verwaltung

// GetMemberKostenvergleich: GET /eegs/{eegID}/members/{memberID}/kostenvergleich?jahr=
func (h *KostenvergleichHandler) GetMemberKostenvergleich(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	memberID, err := uuid.Parse(chi.URLParam(r, "memberID"))
	if err != nil {
		jsonError(w, "invalid member ID", http.StatusBadRequest)
		return
	}
	jahr, ok := kvJahr(r)
	if !ok {
		jsonError(w, "invalid jahr", http.StatusBadRequest)
		return
	}
	resp, err := h.rechne(r.Context(), eeg, memberID, jahr, nil)
	if errors.Is(err, errKVMemberFremd) {
		jsonError(w, "member not found", http.StatusNotFound)
		return
	}
	if err != nil {
		slog.Error("kostenvergleich", "error", err, "member_id", memberID)
		jsonError(w, "calculation error", http.StatusInternalServerError)
		return
	}
	writeKV(w, resp)
}

type kvVertragBody struct {
	LieferantName     string   `json:"lieferant_name"`
	ProduktName       string   `json:"produkt_name"`
	LieferantCtKwh    *float64 `json:"lieferant_ct_kwh"`
	LieferantGrundEur *float64 `json:"lieferant_grund_eur_jahr"`
	EinspeiseCtKwh    *float64 `json:"einspeise_ct_kwh"`
}

func (b kvVertragBody) pruefe() (repository.KVMitglied, string) {
	inRange := func(p *float64, max float64) bool { return p == nil || (*p >= 0 && *p <= max && !math.IsNaN(*p)) }
	if !inRange(b.LieferantCtKwh, 200) || !inRange(b.EinspeiseCtKwh, 200) || !inRange(b.LieferantGrundEur, 2000) {
		return repository.KVMitglied{}, "Preise: ct/kWh zwischen 0 und 200, Grundpreis zwischen 0 und 2000 €"
	}
	name, prod := strings.TrimSpace(b.LieferantName), strings.TrimSpace(b.ProduktName)
	if len([]rune(name)) > 100 || len([]rune(prod)) > 150 {
		return repository.KVMitglied{}, "Name zu lang"
	}
	return repository.KVMitglied{LieferantName: name, ProduktName: prod, LieferantCtKwh: b.LieferantCtKwh,
		LieferantGrundEur: b.LieferantGrundEur, EinspeiseCtKwh: b.EinspeiseCtKwh}, ""
}

// PutMemberVertrag: PUT /eegs/{eegID}/members/{memberID}/kostenvergleich/vertrag
func (h *KostenvergleichHandler) PutMemberVertrag(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	memberID, err := uuid.Parse(chi.URLParam(r, "memberID"))
	if err != nil {
		jsonError(w, "invalid member ID", http.StatusBadRequest)
		return
	}
	member, err := h.memberRepo.GetByID(r.Context(), memberID)
	if err != nil || member == nil || member.EegID != eeg.ID {
		jsonError(w, "member not found", http.StatusNotFound)
		return
	}
	var body kvVertragBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid request body", http.StatusBadRequest)
		return
	}
	v, msg := body.pruefe()
	if msg != "" {
		jsonError(w, msg, http.StatusBadRequest)
		return
	}
	v.GeaendertVon = "verwaltung"
	if err := h.repo.SetMitglied(r.Context(), memberID, v); err != nil {
		jsonError(w, "failed to save", http.StatusInternalServerError)
		return
	}
	saved, _ := h.repo.GetMitglied(r.Context(), memberID)
	jsonOK(w, saved)
}

type kvEinstellungenAntwort struct {
	Einstellungen repository.KVEinstellungen `json:"einstellungen"`
	Abgeleitet    kostenvergleich.Regeln     `json:"abgeleitet"`
	Wirksam       kostenvergleich.Regeln     `json:"wirksam"`
	Gemeinschaft  string                     `json:"gemeinschaft_typ"`
	ShareType     string                     `json:"share_type"`
	Tarife        []repository.KVTarifZeile  `json:"tarife"`
	EControl      kvEControlStatus           `json:"econtrol"`
	// PortalSperre: Grund, warum der Portal-Tab nicht eingeschaltet werden kann ("" = keiner).
	PortalSperre string `json:"portal_sperre"`
}

// portalSperre: Der Portal-Tab bleibt gesperrt, solange die EEG Lieferantenwerte aus dem
// E-Control-Tarifkalkulator verwendet und diese aus der Testumgebung stammen oder die
// Organisation nur einen Zugang zur Testumgebung hat. Die Testumgebung ist laut
// Nutzungsbedingungen nur zum Entwickeln und Testen da; ihre Daten sind nicht zugesagt
// aktuell. Ohne E-Control-Werte (alles von Hand) gibt es keine Sperre.
func (h *KostenvergleichHandler) portalSperre(ctx context.Context, eeg *domain.EEG) (string, error) {
	tarife, err := h.repo.ListTarife(ctx, eeg.ID)
	if err != nil {
		return "", err
	}
	econtrolWerte := false
	for _, z := range tarife {
		if z.Quelle != "econtrol" || !hatLieferant(z) {
			continue
		}
		econtrolWerte = true
		if z.Testumgebung {
			return "Gespeicherte Lieferantenwerte (gültig ab " + z.GueltigAb + ") stammen aus der Testumgebung des E-Control-Tarifkalkulators. " +
				"Erst mit dem Produktivzugang neu abrufen oder die Zeile löschen, dann lässt sich der Portal-Tab einschalten.", nil
		}
	}
	if !econtrolWerte {
		return "", nil
	}
	info, err := h.zugangInfo(ctx, eeg.OrganizationID)
	if err != nil {
		return "", err
	}
	if info.Umgebung == "test" {
		return "Der E-Control-Zugang der Organisation ist nur für die Testumgebung eingerichtet. " +
			"Der Portal-Tab lässt sich erst mit dem Produktivzugang einschalten.", nil
	}
	return "", nil
}

type kvEControlStatus struct {
	Konfiguriert bool                      `json:"konfiguriert"`
	Testumgebung bool                      `json:"testumgebung"`
	Quelle       string                    `json:"quelle"` // "einstellungen" (Zugang der Organisation) | "" (keiner)
	Abrufe       []repository.KVAbrufMonat `json:"abrufe"`
}

func (h *KostenvergleichHandler) einstellungenAntwort(ctx context.Context, eeg *domain.EEG) (kvEinstellungenAntwort, error) {
	e, err := h.repo.GetEinstellungen(ctx, eeg.ID)
	if err != nil {
		return kvEinstellungenAntwort{}, err
	}
	wirksam, share := h.regelnFuer(ctx, eeg, e)
	tarife, err := h.repo.ListTarife(ctx, eeg.ID)
	if err != nil {
		return kvEinstellungenAntwort{}, err
	}
	st := kvEControlStatus{Abrufe: []repository.KVAbrufMonat{}}
	if info, err := h.zugangInfo(ctx, eeg.OrganizationID); err == nil {
		st.Konfiguriert = info.Konfiguriert
		st.Testumgebung = info.Umgebung == "test"
		st.Quelle = info.Quelle
	}
	if a, err := h.repo.EControlAbrufe(ctx, eeg.OrganizationID); err == nil {
		st.Abrufe = a
	}
	sperre, err := h.portalSperre(ctx, eeg)
	if err != nil {
		return kvEinstellungenAntwort{}, err
	}
	return kvEinstellungenAntwort{Einstellungen: e, Abgeleitet: kostenvergleich.StandardRegeln(eeg.GemeinschaftTyp, share),
		Wirksam: wirksam, Gemeinschaft: eeg.GemeinschaftTyp, ShareType: share, Tarife: tarife, EControl: st, PortalSperre: sperre}, nil
}

// GetEinstellungen: GET /eegs/{eegID}/kostenvergleich/einstellungen
func (h *KostenvergleichHandler) GetEinstellungen(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	resp, err := h.einstellungenAntwort(r.Context(), eeg)
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	}
	writeKV(w, resp)
}

// PutEinstellungen: PUT /eegs/{eegID}/kostenvergleich/einstellungen (nur Admins).
func (h *KostenvergleichHandler) PutEinstellungen(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireAdminEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	var body repository.KVEinstellungen
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if p := body.NetzReduktionPct; p != nil && (*p < 0 || *p > 100 || math.IsNaN(*p)) {
		jsonError(w, "netz_reduktion_pct muss zwischen 0 und 100 liegen", http.StatusBadRequest)
		return
	}
	cur, err := h.repo.GetEinstellungen(r.Context(), eeg.ID)
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	}
	if body.PortalEnabled && !cur.PortalEnabled { // nur beim Einschalten prüfen; die Anzeige im Portal prüft immer
		sperre, err := h.portalSperre(r.Context(), eeg)
		if err != nil {
			jsonError(w, "query error", http.StatusInternalServerError)
			return
		}
		if sperre != "" {
			jsonError(w, sperre, http.StatusConflict)
			return
		}
	}
	if err := h.repo.SetEinstellungen(r.Context(), eeg.ID, body); err != nil {
		jsonError(w, "failed to save", http.StatusInternalServerError)
		return
	}
	resp, err := h.einstellungenAntwort(r.Context(), eeg)
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	}
	writeKV(w, resp)
}

type kvTarifBody struct {
	Netzbetreiber string `json:"netzbetreiber"`
	Netzbereich   string `json:"netzbereich"` // '' = alle; sonst nur für diesen Netzbereich
	// Netzebene/Tarifart: 0/'' = Vorgabe; sonst nur für Zählpunkte mit dieser Netzebene (braucht netzbereich).
	Netzebene     int                   `json:"netzebene"`
	Tarifart      string                `json:"tarifart"`
	GueltigAb     string                `json:"gueltig_ab"`
	PLZ           string                `json:"plz"`
	LieferantName string                `json:"lieferant_name"`
	ProduktName   string                `json:"produkt_name"`
	Tarif         kostenvergleich.Tarif `json:"tarif"`
	// Ermäßigung auf den Netz-Arbeitspreis ab dieser Zeile (leer = allgemeine Regel).
	NetzReduktionPct *float64 `json:"netz_reduktion_pct"`
	// Aus einem Vorschlag der Datenquelle vorbefüllt („Eigene Werte eintragen“).
	NetzentgelteFingerprint string `json:"netzentgelte_fingerprint"`
	// Nur: "lieferant" oder "netz" ändert nur diese Werte; die übrigen Werte einer bestehenden
	// Zeile mit demselben Schlüssel bleiben erhalten (neue Zeile: übrige Werte 0). '' = ganze Zeile.
	Nur string `json:"nur"`
}

// teilZeile übernimmt aus neu nur die Werte der Gruppe nur ("lieferant" oder "netz") in die
// bestehende Zeile alt (nil = neue Zeile, übrige Werte 0 bzw. USt 20 %).
func teilZeile(alt *repository.KVTarifZeile, neu repository.KVTarifZeile, nur string) repository.KVTarifZeile {
	z := neu
	if alt == nil {
		t := kostenvergleich.Tarif{UStPct: neu.Tarif.UStPct}
		if t.UStPct == 0 {
			t.UStPct = 20
		}
		z.Tarif = t
		z.NetzReduktionPct = nil
		z.NetzQuelle = ""
		if nur == "netz" {
			z.LieferantName, z.ProduktName = "", ""
		}
	} else {
		z.Tarif = alt.Tarif
		z.Quelle, z.PLZ, z.LieferantName, z.ProduktName = alt.Quelle, alt.PLZ, alt.LieferantName, alt.ProduktName
		z.NetzReduktionPct, z.NetzQuelle, z.AbgerufenAm, z.Rohdaten = alt.NetzReduktionPct, alt.NetzQuelle, alt.AbgerufenAm, alt.Rohdaten
	}
	n, t := neu.Tarif, &z.Tarif
	switch nur {
	case "lieferant":
		t.LieferantCtKwh, t.LieferantGrundEur, t.EinspeiseCtKwh = n.LieferantCtKwh, n.LieferantGrundEur, n.EinspeiseCtKwh
		t.MarktMinCtKwh, t.MarktMinGrundEur, t.MarktAvgCtKwh, t.MarktAvgGrundEur = n.MarktMinCtKwh, n.MarktMinGrundEur, n.MarktAvgCtKwh, n.MarktAvgGrundEur
		t.MarktEinspMaxCtKwh, t.MarktEinspAvgCtKwh = n.MarktEinspMaxCtKwh, n.MarktEinspAvgCtKwh
		z.LieferantName, z.ProduktName = neu.LieferantName, neu.ProduktName
		if alt != nil && alt.Quelle == "econtrol" {
			// Lieferantenwerte jetzt von Hand: die Zeile ist keine E-Control-Zeile mehr (Quellenangabe);
			// die Herkunft ihrer Netzwerte bleibt in netz_quelle erhalten.
			z.Quelle = "manuell"
			if z.NetzQuelle == "" {
				z.NetzQuelle = kvNetzQuelleEControl
			}
		}
	case "netz":
		t.NetzArbeitCtKwh, t.NetzVerlustCtKwh, t.NetzFixEurJahr = n.NetzArbeitCtKwh, n.NetzVerlustCtKwh, n.NetzFixEurJahr
		t.ElAbgabeCtKwh, t.FoerderbeitragCtKwh, t.FoerderpauschaleEur = n.ElAbgabeCtKwh, n.FoerderbeitragCtKwh, n.FoerderpauschaleEur
		t.ElAbgabeNichtHaushaltCtKwh = n.ElAbgabeNichtHaushaltCtKwh
		t.WeitereCtKwh, t.WeitereEurJahr, t.SonstigeAbgabenPct, t.UStPct = n.WeitereCtKwh, n.WeitereEurJahr, n.SonstigeAbgabenPct, n.UStPct
		z.NetzReduktionPct = neu.NetzReduktionPct
		if alt != nil && alt.Quelle != "manuell" {
			z.NetzQuelle = "manuell" // Netzwerte jetzt von Hand, auch in einer Zeile aus E-Control/Datenquelle
		}
	}
	return z
}

func pruefeTarif(t kostenvergleich.Tarif) bool {
	for _, v := range []float64{t.LieferantCtKwh, t.NetzArbeitCtKwh, t.NetzVerlustCtKwh, t.ElAbgabeCtKwh, t.ElAbgabeNichtHaushaltCtKwh, t.FoerderbeitragCtKwh, t.EinspeiseCtKwh, t.WeitereCtKwh,
		t.MarktMinCtKwh, t.MarktAvgCtKwh, t.MarktEinspMaxCtKwh, t.MarktEinspAvgCtKwh} {
		if v < 0 || v > 200 || math.IsNaN(v) {
			return false
		}
	}
	for _, v := range []float64{t.LieferantGrundEur, t.NetzFixEurJahr, t.FoerderpauschaleEur, t.WeitereEurJahr,
		t.MarktMinGrundEur, t.MarktAvgGrundEur} {
		if v < 0 || v > 5000 || math.IsNaN(v) {
			return false
		}
	}
	return t.SonstigeAbgabenPct >= 0 && t.SonstigeAbgabenPct <= 50 && t.UStPct >= 0 && t.UStPct <= 30
}

func normNetzbetreiber(s string) (string, bool) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "" {
		return "", true
	}
	if len(s) != 8 || !strings.HasPrefix(s, "AT") {
		return "", false
	}
	return s, true
}

// PostTarif: POST /eegs/{eegID}/kostenvergleich/tarife — Referenzwerte von Hand (nur Admins).
func (h *KostenvergleichHandler) PostTarif(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireAdminEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	var body kvTarifBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if _, err := time.Parse("2006-01-02", body.GueltigAb); err != nil {
		jsonError(w, "gueltig_ab muss YYYY-MM-DD sein", http.StatusBadRequest)
		return
	}
	nb, ok := normNetzbetreiber(body.Netzbetreiber)
	if !ok {
		jsonError(w, "netzbetreiber: leer oder 8 Zeichen wie AT008100", http.StatusBadRequest)
		return
	}
	body.Netzbereich = strings.TrimSpace(body.Netzbereich)
	if body.Netzbereich != "" && (!reNetzbereich.MatchString(body.Netzbereich) || nb != "") {
		jsonError(w, "netzbereich ungültig (nicht zusammen mit netzbetreiber)", http.StatusBadRequest)
		return
	}
	body.Tarifart = strings.TrimSpace(body.Tarifart)
	if body.Netzebene < 0 || body.Netzebene > 7 || len(body.Tarifart) > 80 ||
		((body.Netzebene != 0 || body.Tarifart != "") && (body.Netzbereich == "" || body.Netzebene == 0)) {
		jsonError(w, "netzebene ungültig (1 bis 7, nur zusammen mit netzbereich)", http.StatusBadRequest)
		return
	}
	if !pruefeTarif(body.Tarif) {
		jsonError(w, "Werte außerhalb des zulässigen Bereichs", http.StatusBadRequest)
		return
	}
	if p := body.NetzReduktionPct; p != nil && (*p < 0 || *p > 100 || math.IsNaN(*p)) {
		jsonError(w, "netz_reduktion_pct muss zwischen 0 und 100 liegen", http.StatusBadRequest)
		return
	}
	neu := repository.KVTarifZeile{
		EegID: eeg.ID, Netzbetreiber: nb, Netzbereich: body.Netzbereich, Netzebene: body.Netzebene, Tarifart: body.Tarifart, GueltigAb: body.GueltigAb, Quelle: "manuell", PLZ: strings.TrimSpace(body.PLZ),
		LieferantName: strings.TrimSpace(body.LieferantName), ProduktName: strings.TrimSpace(body.ProduktName), Tarif: body.Tarif,
		NetzReduktionPct: body.NetzReduktionPct,
	}
	switch body.Nur {
	case "":
	case "lieferant", "netz":
		alle, err := h.repo.ListTarife(r.Context(), eeg.ID)
		if err != nil {
			slog.Error("kostenvergleich: tarife laden", "error", err)
			jsonError(w, "failed to load", http.StatusInternalServerError)
			return
		}
		var alt *repository.KVTarifZeile
		for i := range alle {
			a := alle[i]
			if a.GueltigAb == neu.GueltigAb && a.Netzbetreiber == neu.Netzbetreiber && a.Netzbereich == neu.Netzbereich && a.Netzebene == neu.Netzebene && a.Tarifart == neu.Tarifart {
				alt = &alle[i]
				break
			}
		}
		neu = teilZeile(alt, neu, body.Nur)
	default:
		jsonError(w, `nur: "", "lieferant" oder "netz"`, http.StatusBadRequest)
		return
	}
	z, err := h.repo.UpsertTarif(r.Context(), neu)
	if err != nil {
		slog.Error("kostenvergleich: tarif speichern", "error", err)
		jsonError(w, "failed to save", http.StatusInternalServerError)
		return
	}
	if body.NetzentgelteFingerprint != "" {
		h.merkeEigene(r, eeg.ID, body.NetzentgelteFingerprint, body.GueltigAb)
	}
	jsonOK(w, z)
}

// DeleteTarif: DELETE /eegs/{eegID}/kostenvergleich/tarife/{tarifID} (nur Admins).
func (h *KostenvergleichHandler) DeleteTarif(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireAdminEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "tarifID"))
	if err != nil {
		jsonError(w, "invalid id", http.StatusBadRequest)
		return
	}
	found, err := h.repo.DeleteTarif(r.Context(), eeg.ID, id)
	if err != nil {
		jsonError(w, "failed to delete", http.StatusInternalServerError)
		return
	}
	if !found {
		jsonError(w, "not found", http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------------------
// Portal

func (h *KostenvergleichHandler) portalEEG(w http.ResponseWriter, r *http.Request) (uuid.UUID, *domain.EEG, bool) {
	memberID, eegID, ok := h.portal.portalAuth(r)
	if !ok {
		jsonError(w, "unauthorized", http.StatusUnauthorized)
		return uuid.Nil, nil, false
	}
	e, err := h.repo.GetEinstellungen(r.Context(), eegID)
	if err != nil || !e.PortalEnabled {
		jsonError(w, "not found", http.StatusNotFound)
		return uuid.Nil, nil, false
	}
	eeg, err := h.eegRepo.GetByIDInternal(r.Context(), eegID)
	if err != nil || eeg == nil {
		jsonError(w, "not found", http.StatusNotFound)
		return uuid.Nil, nil, false
	}
	// Auch wenn der Tab eingeschaltet ist: nachträglich gespeicherte Werte aus der
	// Testumgebung sperren ihn wieder.
	if sperre, err := h.portalSperre(r.Context(), eeg); err != nil || sperre != "" {
		jsonError(w, "not found", http.StatusNotFound)
		return uuid.Nil, nil, false
	}
	return memberID, eeg, true
}

// PortalSettings: GET /api/v1/public/portal/kostenvergleich/settings → {enabled}
// Steuert den Tab; kein 404, damit das Portal ohne Fehler im Log prüfen kann.
func (h *KostenvergleichHandler) PortalSettings(w http.ResponseWriter, r *http.Request) {
	_, eegID, ok := h.portal.portalAuth(r)
	if !ok {
		jsonError(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	e, err := h.repo.GetEinstellungen(r.Context(), eegID)
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	}
	enabled := e.PortalEnabled
	if enabled {
		if eeg, err := h.eegRepo.GetByIDInternal(r.Context(), eegID); err != nil || eeg == nil {
			enabled = false
		} else if sperre, err := h.portalSperre(r.Context(), eeg); err != nil || sperre != "" {
			enabled = false
		}
	}
	writeKV(w, map[string]bool{"enabled": enabled})
}

// PortalGet: GET /api/v1/public/portal/kostenvergleich?jahr=
func (h *KostenvergleichHandler) PortalGet(w http.ResponseWriter, r *http.Request) {
	memberID, eeg, ok := h.portalEEG(w, r)
	if !ok {
		return
	}
	jahr, ok := kvJahr(r)
	if !ok {
		jsonError(w, "invalid jahr", http.StatusBadRequest)
		return
	}
	if h.portalLimit != nil && !h.portalLimit.Allow(memberID.String()) {
		jsonError(w, "Zu viele Berechnungen in kurzer Zeit. Bitte in einer Minute noch einmal versuchen.", http.StatusTooManyRequests)
		return
	}
	resp, err := h.rechne(r.Context(), eeg, memberID, jahr, nil)
	if err != nil {
		slog.Error("kostenvergleich portal", "error", err, "member_id", memberID)
		jsonError(w, "calculation error", http.StatusInternalServerError)
		return
	}
	writeKV(w, resp.fuerPortal())
}

// PortalPutVertrag: PUT /api/v1/public/portal/kostenvergleich/vertrag
func (h *KostenvergleichHandler) PortalPutVertrag(w http.ResponseWriter, r *http.Request) {
	memberID, _, ok := h.portalEEG(w, r)
	if !ok {
		return
	}
	var body kvVertragBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		jsonError(w, "invalid request body", http.StatusBadRequest)
		return
	}
	v, msg := body.pruefe()
	if msg != "" {
		jsonError(w, msg, http.StatusBadRequest)
		return
	}
	v.GeaendertVon = "mitglied"
	if err := h.repo.SetMitglied(r.Context(), memberID, v); err != nil {
		jsonError(w, "failed to save", http.StatusInternalServerError)
		return
	}
	saved, _ := h.repo.GetMitglied(r.Context(), memberID)
	writeKV(w, saved)
}

// verfügbare Jahre (für die Auswahl): vom ersten Messwert bis heute.
func kvJahre(first *time.Time) []int {
	now := time.Now().In(viennaLoc).Year()
	start := now
	if first != nil {
		start = first.In(viennaLoc).Year()
	}
	var out []int
	for y := now; y >= start && y >= now-10; y-- {
		out = append(out, y)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(out)))
	return out
}

// TarifkalkulatorClient ist die Anbindung an den E-Control-Tarifkalkulator
// (internal/econtrol). nil oder nicht konfiguriert = nur Referenzwerte von Hand.
type TarifkalkulatorClient interface {
	Konfiguriert() bool
	Testumgebung() bool
	GridOperators(ctx context.Context, plz int) ([]econtrol.GridOperator, error)
	RateBezug(ctx context.Context, plz int, g econtrol.GridOperator, kwh float64) (*econtrol.ProductsRating, error)
	RateEinspeisung(ctx context.Context, plz int, g econtrol.GridOperator, kwh, kwp float64) (*econtrol.ProductsRating, error)
}
