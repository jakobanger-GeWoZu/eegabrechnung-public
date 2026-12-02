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
	NetzArbeitCtKwh  float64    `json:"netz_arbeit_ct_kwh"`
	NetzVerlustCtKwh float64    `json:"netz_verlust_ct_kwh"`
	NetzFixEurJahr   float64    `json:"netz_fix_eur_jahr"`
	ReduktionPct     float64    `json:"netz_reduktion_pct"`
}

type kvNetzPaket struct {
	netzentgelte.Paket
	// Zustand: offen | spaeter | uebernommen | eigene | abgedeckt (die EEG hat schon Werte ab einem späteren Tag)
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

type kvNetzAntwort struct {
	Quelle       kvNetzQuelle          `json:"quelle"`
	Auswahl      netzentgelte.Auswahl  `json:"auswahl"`               // gespeichert
	Wirksam      netzentgelte.Auswahl  `json:"wirksam"`               // mit Standard-Tarifart
	Vorschlag    string                `json:"vorschlag_netzbereich"` // aus der PLZ der EEG
	Gemeinschaft string                `json:"gemeinschaft"`          // lokal | regional | ""
	Netzbereiche []netzentgelte.Option `json:"netzbereiche"`
	Netzebenen   []int                 `json:"netzebenen"`
	Tarifarten   []netzentgelte.Option `json:"tarifarten"`
	Pakete       []kvNetzPaket         `json:"pakete"`
	OffenAnzahl  int                   `json:"offen_anzahl"`
}

func nahe(a, b float64) bool { return math.Abs(a-b) < 1e-4 }

// netzZeileFuer: die allgemeine Zeile (ohne Netzbetreiber), die am Tag gilt.
func netzZeileFuer(tarife []repository.KVTarifZeile, tag string) *repository.KVTarifZeile {
	return tarifFuerMonat(tarife, nil, tag)
}

// netzVorlage baut die Zeile, die „Übernehmen“ ab dem Stichtag speichern würde.
func netzVorlage(p netzentgelte.Paket, basis *repository.KVTarifZeile) (kostenvergleich.Tarif, *float64, []string) {
	t := kostenvergleich.Tarif{UStPct: 20}
	var red *float64
	hinweise := []string{}
	if basis != nil {
		t, red = basis.Tarif, basis.NetzReduktionPct
	} else {
		hinweise = append(hinweise, "Noch keine Referenzwerte: Lieferant, Abgaben und Einspeisung danach von Hand ergänzen.")
	}
	if p.NetzArbeitCtKwh != nil {
		t.NetzArbeitCtKwh = *p.NetzArbeitCtKwh
	}
	if p.NetzVerlustCtKwh != nil {
		t.NetzVerlustCtKwh = *p.NetzVerlustCtKwh
	}
	if p.PauschaleEurJahr != nil {
		t.NetzFixEurJahr = *p.PauschaleEurJahr
	} else if p.NetzArbeitCtKwh != nil && basis != nil {
		hinweise = append(hinweise, "Fixe Netzkosten bleiben wie bisher; die Datenquelle nennt dafür keine Pauschale.")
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

// netzPakete berechnet Vorschläge und ihren Zustand für eine EEG.
func (h *KostenvergleichHandler) netzAntwort(ctx context.Context, eeg *domain.EEG) (kvNetzAntwort, *repository.NetzStand, error) {
	out := kvNetzAntwort{Pakete: []kvNetzPaket{}, Netzbereiche: []netzentgelte.Option{}, Netzebenen: []int{}, Tarifarten: []netzentgelte.Option{},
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
	a, err := h.repo.GetNetzAuswahl(ctx, eeg.ID)
	if err != nil {
		return out, &st, err
	}
	out.Auswahl, out.Wirksam = a, a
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
	if a.Netzbereich == "" {
		return out, &st, nil
	}
	out.Netzebenen = netzentgelte.Netzebenen(d, a.Netzbereich)
	out.Tarifarten = netzentgelte.Tarifarten(d, a.Netzbereich, a.Netzebene)
	if out.Wirksam.Tarifart == "" {
		out.Wirksam.Tarifart = netzentgelte.StandardTarifart(d, a.Netzbereich, a.Netzebene)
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

	pakete := netzentgelte.Pakete(d, out.Wirksam, out.Gemeinschaft)
	for i, p := range pakete {
		naechster := "9999-12-31" // Beginn des nächsten Stichtags = Ende dieses Pakets
		if i+1 < len(pakete) {
			naechster = pakete[i+1].GueltigAb
		}
		kp := kvNetzPaket{Paket: p, Zustand: "offen"}
		basis := netzZeileFuer(tarife, p.GueltigAb)
		if basis != nil {
			id := basis.ID
			red := regeln.NetzReduktionPct
			if basis.NetzReduktionPct != nil {
				red = *basis.NetzReduktionPct
			}
			kp.Bisher = &kvNetzWerte{TarifID: &id, GueltigAb: basis.GueltigAb, NetzArbeitCtKwh: basis.Tarif.NetzArbeitCtKwh,
				NetzVerlustCtKwh: basis.Tarif.NetzVerlustCtKwh, NetzFixEurJahr: basis.Tarif.NetzFixEurJahr, ReduktionPct: red}
			kp.VorlageLieferant, kp.VorlageProdukt = basis.LieferantName, basis.ProduktName
		}
		kp.Vorlage, kp.VorlageReduktion, kp.Hinweise = netzVorlage(p, basis)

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
		if kp.Zustand == "offen" {
			// Schon erledigt: die EEG hat für den Zeitraum dieses Pakets (bis zum nächsten
			// Stichtag) eigene Werte ab einem späteren Tag, oder die Zeile ab dem Stichtag
			// enthält genau diese Werte. Eine Zeile erst ab einem späteren Stichtag deckt
			// einen früheren Zeitraum nicht ab: Wer 2027 zuerst übernimmt, bekommt 2026
			// trotzdem angeboten (Kostenvergleich für vergangene Jahre).
			for _, z := range tarife {
				if z.Netzbetreiber == "" && z.GueltigAb > p.GueltigAb && z.GueltigAb < naechster {
					kp.Zustand = "abgedeckt"
					break
				}
			}
			if kp.Zustand == "offen" && basis != nil && basis.GueltigAb == p.GueltigAb && netzGleich(p, kp.Bisher) {
				kp.Zustand = "abgedeckt"
			}
		}
		if kp.Zustand == "offen" {
			out.OffenAnzahl++
		}
		out.Pakete = append(out.Pakete, kp)
	}
	return out, &st, nil
}

func netzGleich(p netzentgelte.Paket, b *kvNetzWerte) bool {
	if b == nil {
		return false
	}
	gleich := func(v *float64, w float64) bool { return v == nil || nahe(*v, w) }
	return gleich(p.NetzArbeitCtKwh, b.NetzArbeitCtKwh) && gleich(p.NetzVerlustCtKwh, b.NetzVerlustCtKwh) &&
		gleich(p.PauschaleEurJahr, b.NetzFixEurJahr) && gleich(p.ReduktionPct, b.ReduktionPct)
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

// PutNetzAuswahl: PUT /eegs/{eegID}/kostenvergleich/netzentgelte/auswahl (nur Admins).
func (h *KostenvergleichHandler) PutNetzAuswahl(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireAdminEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	var a netzentgelte.Auswahl
	if err := json.NewDecoder(r.Body).Decode(&a); err != nil {
		jsonError(w, "invalid request body", http.StatusBadRequest)
		return
	}
	a.Netzbereich, a.Tarifart = strings.TrimSpace(a.Netzbereich), strings.TrimSpace(a.Tarifart)
	if a.Netzebene < 1 || a.Netzebene > 7 {
		jsonError(w, "netzebene muss 1 bis 7 sein", http.StatusBadRequest)
		return
	}
	if len(a.Netzbereich) > 40 || len(a.Tarifart) > 80 {
		jsonError(w, "auswahl zu lang", http.StatusBadRequest)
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
	if err := h.repo.SetNetzAuswahl(r.Context(), eeg.ID, a); err != nil {
		jsonError(w, "failed to save", http.StatusInternalServerError)
		return
	}
	h.GetNetzentgelte(w, r)
}

// paketFuer sucht einen aktuellen Vorschlag nach Fingerprint.
func (h *KostenvergleichHandler) paketFuer(w http.ResponseWriter, r *http.Request, eeg *domain.EEG) (*kvNetzPaket, bool) {
	fp := chi.URLParam(r, "fingerprint")
	resp, _, err := h.netzAntwort(r.Context(), eeg)
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return nil, false
	}
	for i := range resp.Pakete {
		if resp.Pakete[i].Fingerprint == fp {
			return &resp.Pakete[i], true
		}
	}
	jsonError(w, "Vorschlag nicht (mehr) vorhanden; bitte neu laden", http.StatusNotFound)
	return nil, false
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
// Schreibt die Netzwerte in die Zeile ab dem Stichtag: gibt es sie schon, nur die
// Netzwerte; sonst eine neue Zeile mit den übrigen Werten der bis dahin gültigen Zeile.
func (h *KostenvergleichHandler) PostNetzUebernehmen(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireAdminEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	p, ok := h.paketFuer(w, r, eeg)
	if !ok {
		return
	}
	if p.Status != "in_kraft" {
		jsonError(w, "Entwurf: nur zur Vorschau. Übernehmen geht erst, wenn die Verordnung kundgemacht ist; bis dahin „Eigene Werte eintragen“.", http.StatusConflict)
		return
	}
	st, _ := h.repo.GetNetzStand(r.Context())
	herkunft := "netzentgelte-at " + st.Version
	tarife, err := h.repo.ListTarife(r.Context(), eeg.ID)
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	}
	basis := netzZeileFuer(tarife, p.GueltigAb)
	if basis != nil && basis.GueltigAb == p.GueltigAb {
		err = h.repo.SetNetzWerte(r.Context(), basis.ID, p.Vorlage.NetzArbeitCtKwh, p.Vorlage.NetzVerlustCtKwh, p.Vorlage.NetzFixEurJahr, p.VorlageReduktion, herkunft)
	} else {
		z := repository.KVTarifZeile{EegID: eeg.ID, GueltigAb: p.GueltigAb, Quelle: "netzentgelte", Tarif: p.Vorlage,
			NetzReduktionPct: p.VorlageReduktion, NetzQuelle: herkunft, LieferantName: p.VorlageLieferant, ProduktName: p.VorlageProdukt}
		if basis != nil {
			z.PLZ = basis.PLZ
		}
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
	p, ok := h.paketFuer(w, r, eeg)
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
