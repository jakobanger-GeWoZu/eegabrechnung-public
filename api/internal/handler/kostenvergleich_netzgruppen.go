package handler

// Netzbereich, Netzebene und Tarifart je Zählpunkt für den Kostenvergleich.
//
// Den Netzbereich liefert die Netzbetreiber-Kennung der Zählpunktnummer, Netzebene und
// Tarifart stehen am Zählpunkt (kostenvergleich_zaehlpunkt; leer = Vorgabe des
// Netzbereichs, ohne Vorgabe Netzebene 7 mit der Standard-Tarifart der Datenquelle).
// Referenzwerte gelten je Geltungsbereich (kvScope): allgemein, je Netzbereich oder genau
// für eine Netzebene/Tarifart in einem Netzbereich.

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/lutzerb/eegabrechnung/internal/domain"
	"github.com/lutzerb/eegabrechnung/internal/netzentgelte"
	"github.com/lutzerb/eegabrechnung/internal/repository"
)

// kvScope: für welche Zählpunkte eine Referenzwert-Zeile ohne Netzbetreiber gilt.
// {"",0,""} = allgemein (Hauptnetzbereich), {b,0,""} = Vorgabe des Netzbereichs b,
// {b,n,t} = nur Zählpunkte im Netzbereich b mit Netzebene n und Tarifart t.
type kvScope struct {
	Bereich  string
	Ebene    int
	Tarifart string
}

func scopeVon(z repository.KVTarifZeile) kvScope {
	return kvScope{Bereich: z.Netzbereich, Ebene: z.Netzebene, Tarifart: z.Tarifart}
}

func (s kvScope) genau() bool { return s.Ebene != 0 || s.Tarifart != "" }

// kvMitgliedNetz: womit die Zeilen für ein Mitglied gewählt werden.
type kvMitgliedNetz struct {
	NB       []string // Netzbetreiber-Kennungen der Zählpunkte
	Bereiche []string // Netzbereiche der Zählpunkte
	Genau    *kvScope // Zeilen genau für Netzebene/Tarifart (nil = Vorgabe)
}

// tarifFuerMonat: die neueste Zeile mit gueltig_ab ≤ Monatsbeginn. Vorrang: Zeile für
// einen Netzbetreiber des Mitglieds, dann genau für seine Netzebene/Tarifart (oder von Hand
// für die ganze Netzebene), dann für
// einen seiner Netzbereiche, dann die allgemeine Zeile.
func tarifFuerMonat(tarife []repository.KVTarifZeile, m kvMitgliedNetz, monatsbeginn string) *repository.KVTarifZeile {
	passt := func(t *repository.KVTarifZeile) int {
		switch {
		case t.Netzbetreiber != "":
			if slices.Contains(m.NB, t.Netzbetreiber) {
				return 8
			}
			return 0
		case scopeVon(*t).genau():
			g := m.Genau
			switch {
			case g == nil || t.Netzbereich != g.Bereich || t.Netzebene != g.Ebene:
				return 0
			case t.Tarifart == g.Tarifart:
				return 7
			case t.Tarifart == "": // von Hand für die ganze Netzebene
				return 6
			}
			return 0
		case t.Netzbereich != "":
			if slices.Contains(m.Bereiche, t.Netzbereich) {
				return 4
			}
			return 0
		}
		return 2
	}
	var best *repository.KVTarifZeile
	for i := range tarife {
		t := &tarife[i]
		p := passt(t)
		if p == 0 || t.GueltigAb > monatsbeginn {
			continue
		}
		if best == nil || p > passt(best) || (p == passt(best) && t.GueltigAb > best.GueltigAb) {
			best = t
		}
	}
	return best
}

// netzZeileFuer: die Zeile ohne Netzbetreiber, die am Tag für den Geltungsbereich gilt
// (genau dieser, sonst Vorgabe des Netzbereichs, sonst allgemein).
// netzAutoritativ: Die Netzwerte und Abgaben der Zeile gelten. Nicht so bei Werten aus
// dem E-Control-Tarifkalkulator (nur heute, nur Netzebene 7, aus Jahressummen
// zurückgerechnet): Die dienen nur als Notbehelf, solange keine Zeile aus der
// Datenquelle oder von Hand existiert. Alte E-Control-Zeilen haben netz_quelle ''.
func netzAutoritativ(z repository.KVTarifZeile) bool {
	if z.NetzQuelle == kvNetzQuelleEControl {
		return false
	}
	return !(z.Quelle == "econtrol" && z.NetzQuelle == "")
}

const kvNetzQuelleEControl = "econtrol"

// tarifMitNetz: wie tarifFuerMonat, aber Netzwerte, EEG-Ermäßigung und Abgaben stammen
// aus der passendsten Zeile mit gültigen Netzwerten (Datenquelle oder von Hand), Lieferant,
// Einspeisung und Markt aus der passendsten Zeile überhaupt. ecNetz = es gibt keine solche
// Zeile und gerechnet wird mit den Netzwerten aus dem Tarifkalkulator.
func tarifMitNetz(tarife []repository.KVTarifZeile, m kvMitgliedNetz, tag string) (z *repository.KVTarifZeile, ecNetz bool) {
	r := tarifFuerMonat(tarife, m, tag)
	if r == nil || netzAutoritativ(*r) {
		return r, false
	}
	n := tarifFuerMonat(slices.DeleteFunc(slices.Clone(tarife), func(t repository.KVTarifZeile) bool { return !netzAutoritativ(t) }), m, tag)
	if n == nil {
		return r, true
	}
	c := *r
	c.Tarif.NetzArbeitCtKwh, c.Tarif.NetzVerlustCtKwh, c.Tarif.NetzFixEurJahr = n.Tarif.NetzArbeitCtKwh, n.Tarif.NetzVerlustCtKwh, n.Tarif.NetzFixEurJahr
	c.Tarif.ElAbgabeCtKwh, c.Tarif.FoerderbeitragCtKwh, c.Tarif.FoerderpauschaleEur = n.Tarif.ElAbgabeCtKwh, n.Tarif.FoerderbeitragCtKwh, n.Tarif.FoerderpauschaleEur
	c.NetzReduktionPct, c.NetzQuelle = n.NetzReduktionPct, n.NetzQuelle
	if c.NetzQuelle == "" {
		c.NetzQuelle = n.Quelle
	}
	// Geltungsbereich der Netzwerte (für Hinweise und die Zuordnung je Netzbereich).
	c.Netzbetreiber, c.Netzbereich, c.Netzebene, c.Tarifart = n.Netzbetreiber, n.Netzbereich, n.Netzebene, n.Tarifart
	return &c, false
}

func netzZeileFuer(tarife []repository.KVTarifZeile, s kvScope, tag string) *repository.KVTarifZeile {
	m := kvMitgliedNetz{}
	if s.Bereich != "" {
		m.Bereiche = []string{s.Bereich}
	}
	if s.genau() {
		m.Genau = &s
	}
	z, _ := tarifMitNetz(tarife, m, tag)
	return z
}

// kvNetzKontext: Datenquelle, Zuordnungen und Zählpunkte einer EEG.
type kvNetzKontext struct {
	d            *netzentgelte.Stand
	los          func(string) (string, string, bool)
	haupt        netzentgelte.Auswahl // gespeicherte Auswahl des Hauptnetzbereichs
	hauptBereich string               // gespeichert, sonst der mit den meisten Zählpunkten
	weitere      map[string]netzentgelte.Auswahl
	zps          []repository.ZPNetz
	anzahl       map[string]int // Zählpunkte je Netzbereich
}

func zpKennung(zp string) string {
	k := strings.ToUpper(zp)
	if len(k) > 8 {
		k = k[:8]
	}
	if !reNBKennung.MatchString(k) {
		return ""
	}
	return k
}

func (h *KostenvergleichHandler) netzKontext(ctx context.Context, eeg *domain.EEG, st *repository.NetzStand) (*kvNetzKontext, error) {
	k := &kvNetzKontext{anzahl: map[string]int{}}
	if st == nil {
		s, err := h.repo.GetNetzStand(ctx)
		if err != nil {
			return nil, err
		}
		st = &s
	}
	k.d = st.Daten
	zu, err := h.repo.NetzbetreiberZuordnung(ctx, eeg.OrganizationID)
	if err != nil {
		return nil, err
	}
	k.los = netzbereichAufloeser(k.d, zu)
	if k.haupt, err = h.repo.GetNetzAuswahl(ctx, eeg.ID); err != nil {
		return nil, err
	}
	if k.weitere, err = h.repo.ListNetzAuswahlWeitere(ctx, eeg.ID); err != nil {
		return nil, err
	}
	if k.zps, err = h.repo.ListZaehlpunkteNetz(ctx, eeg.ID, nil); err != nil {
		return nil, err
	}
	var reihenfolge []string
	for _, z := range k.zps {
		if b := k.bereichVon(z.Zaehlpunkt); b != "" {
			if k.anzahl[b] == 0 {
				reihenfolge = append(reihenfolge, b)
			}
			k.anzahl[b]++
		}
	}
	slices.SortStableFunc(reihenfolge, func(a, b string) int {
		if k.anzahl[a] != k.anzahl[b] {
			return k.anzahl[b] - k.anzahl[a]
		}
		return strings.Compare(a, b)
	})
	k.hauptBereich = k.haupt.Netzbereich
	if k.hauptBereich == "" && len(reihenfolge) > 0 {
		k.hauptBereich = reihenfolge[0]
	}
	return k, nil
}

// bereichVon: Netzbereich eines Zählpunkts ("" = Netzbetreiber unbekannt).
func (k *kvNetzKontext) bereichVon(zaehlpunkt string) string {
	kn := zpKennung(zaehlpunkt)
	if kn == "" {
		return ""
	}
	b, _, _ := k.los(kn)
	return b
}

func (k *kvNetzKontext) standardTarifart(b string, ebene int) string {
	if k.d == nil || b == "" {
		return ""
	}
	return netzentgelte.StandardTarifart(*k.d, b, ebene)
}

// vorgabe: gespeicherte Auswahl eines Netzbereichs (Netzebene mindestens gesetzt).
func (k *kvNetzKontext) vorgabe(b string) netzentgelte.Auswahl {
	a := netzentgelte.Auswahl{Netzbereich: b, Netzebene: 7}
	if b == k.hauptBereich {
		a = k.haupt
		a.Netzbereich = b
	} else if w, ok := k.weitere[b]; ok {
		a = w
	}
	if a.Netzebene == 0 {
		a.Netzebene = 7
	}
	return a
}

// vorgabeWirksam: Vorgabe mit eingesetzter Standard-Tarifart.
func (k *kvNetzKontext) vorgabeWirksam(b string) netzentgelte.Auswahl {
	a := k.vorgabe(b)
	if a.Tarifart == "" {
		a.Tarifart = k.standardTarifart(b, a.Netzebene)
	}
	return a
}

// gruppe: Netzbereich, wirksame Netzebene/Tarifart eines Zählpunkts und ob sie von der
// Vorgabe des Netzbereichs abweichen.
func (k *kvNetzKontext) gruppe(z repository.ZPNetz) (string, netzentgelte.Auswahl, bool) {
	b := k.bereichVon(z.Zaehlpunkt)
	if b == "" {
		return "", netzentgelte.Auswahl{}, false
	}
	v := k.vorgabeWirksam(b)
	a := v
	if z.Netzebene != nil && *z.Netzebene != v.Netzebene {
		a.Netzebene = *z.Netzebene
		a.Tarifart = k.standardTarifart(b, a.Netzebene)
	}
	if z.Tarifart != "" {
		a.Tarifart = z.Tarifart
	}
	return b, a, a.Netzebene != v.Netzebene || a.Tarifart != v.Tarifart
}

// zeilen: Geltungsbereich der Referenzwert-Zeilen für eine Gruppe.
func (k *kvNetzKontext) zeilen(b string, a netzentgelte.Auswahl, abweichend bool) kvScope {
	switch {
	case abweichend:
		return kvScope{Bereich: b, Ebene: a.Netzebene, Tarifart: a.Tarifart}
	case b == k.hauptBereich:
		return kvScope{}
	}
	return kvScope{Bereich: b}
}

// mitglied: Auswahl der Zeilen für ein Mitglied. Maßgeblich sind die Bezugs-Zählpunkte
// (ohne solche alle); haben sie verschiedene Netzebenen, gilt der erste und es gibt
// einen Hinweis. unbekannt: Netzbetreiber-Kennungen ohne Netzbereich.
func (k *kvNetzKontext) mitglied(memberID uuid.UUID, nb []string, tarife []repository.KVTarifZeile) (m kvMitgliedNetz, unbekannt []string, hinweise []string) {
	m.NB = nb
	var eigene []repository.ZPNetz
	for _, z := range k.zps {
		if z.MemberID != memberID {
			continue
		}
		eigene = append(eigene, z)
		b := k.bereichVon(z.Zaehlpunkt)
		if b == "" {
			if kn := zpKennung(z.Zaehlpunkt); kn != "" && !slices.Contains(unbekannt, kn) {
				unbekannt = append(unbekannt, kn)
			}
		} else if !slices.Contains(m.Bereiche, b) {
			m.Bereiche = append(m.Bereiche, b)
		}
	}
	massgeblich := slices.DeleteFunc(slices.Clone(eigene), func(z repository.ZPNetz) bool { return z.Richtung != "CONSUMPTION" })
	if len(massgeblich) == 0 {
		massgeblich = eigene
	}
	type grp struct {
		b string
		a netzentgelte.Auswahl
		x bool
	}
	var gruppen []grp
	for _, z := range massgeblich {
		b, a, x := k.gruppe(z)
		if b == "" {
			continue
		}
		g := grp{b, a, x}
		if !slices.Contains(gruppen, g) {
			gruppen = append(gruppen, g)
		}
	}
	if len(gruppen) == 0 {
		return m, unbekannt, nil
	}
	g := gruppen[0]
	if len(gruppen) > 1 {
		hinweise = append(hinweise, "Zählpunkte mit verschiedener Netzebene oder Tarifart: gerechnet mit Netzebene "+
			itoa(g.a.Netzebene)+" (erster Bezugs-Zählpunkt).")
	}
	if g.b != k.hauptBereich && !slices.ContainsFunc(tarife, func(t repository.KVTarifZeile) bool {
		return netzAutoritativ(t) && (t.Netzbereich == g.b || (t.Netzbetreiber != "" && slices.Contains(nb, t.Netzbetreiber)))
	}) {
		hinweise = append(hinweise, "Für den Netzbereich "+netzentgelte.BereichLabel(g.b)+
			" sind noch keine Netzentgelte übernommen: gerechnet mit den allgemeinen Werten ("+
			netzentgelte.BereichLabel(k.hauptBereich)+"). Übernehmen unter Einstellungen › Kostenvergleich.")
	}
	if g.x {
		s := k.zeilen(g.b, g.a, true)
		m.Genau = &s
		if !slices.ContainsFunc(tarife, func(t repository.KVTarifZeile) bool {
			return t.Netzbetreiber == "" && t.Netzbereich == s.Bereich && t.Netzebene == s.Ebene && (t.Tarifart == s.Tarifart || t.Tarifart == "")
		}) {
			hinweise = append(hinweise, "Für Netzebene "+itoa(g.a.Netzebene)+" gibt es noch keine eigenen Referenzwerte: gerechnet mit den allgemeinen Werten. Übernehmen unter Einstellungen › Kostenvergleich.")
		}
	}
	return m, unbekannt, hinweise
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// ---------------------------------------------------------------------------
// Netzebene je Zählpunkt eines Mitglieds

type kvZPNetzInfo struct {
	repository.ZPNetz
	Netzbetreiber    string                        `json:"netzbetreiber"`
	Netzbereich      string                        `json:"netzbereich"` // "" = Netzbetreiber unbekannt
	NetzbereichLabel string                        `json:"netzbereich_label"`
	Vorgabe          netzentgelte.Auswahl          `json:"vorgabe"` // des Netzbereichs (wirksam)
	Wirksam          netzentgelte.Auswahl          `json:"wirksam"`
	Abweichend       bool                          `json:"abweichend"`
	Netzebenen       []int                         `json:"netzebenen"`
	Tarifarten       map[int][]netzentgelte.Option `json:"tarifarten"` // je Netzebene
}

func (h *KostenvergleichHandler) zpNetzListe(ctx context.Context, eeg *domain.EEG, memberID uuid.UUID) ([]kvZPNetzInfo, error) {
	k, err := h.netzKontext(ctx, eeg, nil)
	if err != nil {
		return nil, err
	}
	label := map[string]string{}
	if k.d != nil {
		for _, o := range netzentgelte.Netzbereiche(*k.d) {
			label[o.Wert] = o.Label
		}
	}
	out := []kvZPNetzInfo{}
	for _, z := range k.zps {
		if z.MemberID != memberID {
			continue
		}
		i := kvZPNetzInfo{ZPNetz: z, Netzbetreiber: zpKennung(z.Zaehlpunkt), Netzebenen: []int{}, Tarifarten: map[int][]netzentgelte.Option{}}
		b, a, x := k.gruppe(z)
		i.Netzbereich, i.Wirksam, i.Abweichend = b, a, x
		if b != "" {
			i.NetzbereichLabel = label[b]
			i.Vorgabe = k.vorgabeWirksam(b)
			if k.d != nil {
				i.Netzebenen = netzentgelte.Netzebenen(*k.d, b)
				for _, e := range i.Netzebenen {
					i.Tarifarten[e] = netzentgelte.Tarifarten(*k.d, b, e)
				}
			}
		}
		out = append(out, i)
	}
	return out, nil
}

// GetMemberZPNetz: GET /eegs/{eegID}/members/{memberID}/kostenvergleich/zaehlpunkte
func (h *KostenvergleichHandler) GetMemberZPNetz(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	memberID, ok := h.memberDerEEG(w, r, eeg)
	if !ok {
		return
	}
	liste, err := h.zpNetzListe(r.Context(), eeg, memberID)
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	}
	jsonOK(w, map[string]any{"zaehlpunkte": liste})
}

// PutMemberZPNetz: PUT /eegs/{eegID}/members/{memberID}/kostenvergleich/zaehlpunkte (nur Admins).
// Body {meter_point_id, netzebene (1–7 oder null = Vorgabe), tarifart ("" = Standard)}.
func (h *KostenvergleichHandler) PutMemberZPNetz(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireAdminEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	memberID, ok := h.memberDerEEG(w, r, eeg)
	if !ok {
		return
	}
	var body struct {
		MeterPointID uuid.UUID `json:"meter_point_id"`
		Netzebene    *int      `json:"netzebene"`
		Tarifart     string    `json:"tarifart"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid request body", http.StatusBadRequest)
		return
	}
	body.Tarifart = strings.TrimSpace(body.Tarifart)
	if (body.Netzebene != nil && (*body.Netzebene < 1 || *body.Netzebene > 7)) || len(body.Tarifart) > 80 {
		jsonError(w, "netzebene muss 1 bis 7 sein", http.StatusBadRequest)
		return
	}
	liste, err := h.zpNetzListe(r.Context(), eeg, memberID)
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	}
	i := slices.IndexFunc(liste, func(z kvZPNetzInfo) bool { return z.MeterPointID == body.MeterPointID })
	if i < 0 {
		jsonError(w, "meter point not found", http.StatusNotFound)
		return
	}
	if body.Tarifart != "" {
		ebene := liste[i].Vorgabe.Netzebene
		if body.Netzebene != nil {
			ebene = *body.Netzebene
		}
		if !slices.ContainsFunc(liste[i].Tarifarten[ebene], func(o netzentgelte.Option) bool { return o.Wert == body.Tarifart }) {
			jsonError(w, "tarifart passt nicht zur Netzebene", http.StatusBadRequest)
			return
		}
	}
	if err := h.repo.SetZaehlpunktNetz(r.Context(), body.MeterPointID, body.Netzebene, body.Tarifart, claimUser(r)); err != nil {
		jsonError(w, "failed to save", http.StatusInternalServerError)
		return
	}
	h.GetMemberZPNetz(w, r)
}

func (h *KostenvergleichHandler) memberDerEEG(w http.ResponseWriter, r *http.Request, eeg *domain.EEG) (uuid.UUID, bool) {
	memberID, err := uuid.Parse(chi.URLParam(r, "memberID"))
	if err != nil {
		jsonError(w, "invalid member ID", http.StatusBadRequest)
		return uuid.Nil, false
	}
	member, err := h.memberRepo.GetByID(r.Context(), memberID)
	if err != nil || member == nil || member.EegID != eeg.ID {
		jsonError(w, "member not found", http.StatusNotFound)
		return uuid.Nil, false
	}
	return memberID, true
}
