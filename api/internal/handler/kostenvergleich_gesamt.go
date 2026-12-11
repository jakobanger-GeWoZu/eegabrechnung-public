package handler

// Kostenvergleich für die ganze EEG: Summe der Vergleiche aller Mitglieder eines
// Kalenderjahres, mit Schwankungsbreite (Landesversorger, Durchschnitt, günstigstes
// Angebot). Die EEG-Beträge kommen aus einem EEG-weiten Probelauf je Monat
// (kvVorschauCache), nicht aus einem Lauf je Mitglied.

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/lutzerb/eegabrechnung/internal/domain"
	"github.com/lutzerb/eegabrechnung/internal/kostenvergleich"
)

type kvGesamtMitglied struct {
	MemberID    uuid.UUID          `json:"member_id"`
	MitgliedsNr string             `json:"mitglieds_nr"`
	Name        string             `json:"name"`
	Verbraucher bool               `json:"verbraucher"`
	Erzeuger    bool               `json:"erzeuger"`
	Gerechnet   bool               `json:"gerechnet"` // mindestens ein Monat mit Referenzwerten
	Vorteil     float64            `json:"vorteil_eur"`
	Varianten   map[string]float64 `json:"varianten"` // key → Vorteil €
}

type kvGesamtAntwort struct {
	Jahr                int                      `json:"jahr"`
	Mitglieder          []kvGesamtMitglied       `json:"mitglieder"`
	AnzahlGerechnet     int                      `json:"anzahl_gerechnet"`
	Summe               kostenvergleich.Ergebnis `json:"summe"`
	SummeMengen         kostenvergleich.Mengen   `json:"summe_mengen"`
	Varianten           []kvVariante             `json:"varianten"`
	Spanne              *kvSpanne                `json:"spanne,omitempty"`
	DatenquelleEControl bool                     `json:"datenquelle_econtrol"`
	Quellen             kvQuellen                `json:"quellen"`
	BerechnetAm         *time.Time               `json:"berechnet_am,omitempty"`
	Hinweise            []string                 `json:"hinweise"`
}

// kvGesamtJob: EEG-weite Berechnung im Hintergrund. Sie macht einen Probelauf der
// Abrechnung je Monat für alle Mitglieder und kann bei großen EEGs länger dauern als der
// WriteTimeout der API (60 s). Deshalb läuft sie losgelöst von der Anfrage (höchstens
// kvGesamtMaxDauer), je EEG höchstens eine gleichzeitig, und das Ergebnis bleibt
// kvGesamtGueltig im Speicher. Die Anfrage wartet kurz (kvGesamtWarten); ist die
// Berechnung bis dahin nicht fertig, antwortet sie 202 und die Oberfläche fragt nach.
type kvGesamtJob struct {
	mu        sync.Mutex
	jahr      int
	laeuft    bool
	fertig    chan struct{}
	gestartet time.Time
	am        time.Time
	resp      *kvGesamtAntwort
	fehler    bool
}

var (
	kvGesamtJobs     sync.Map // eegID → *kvGesamtJob
	kvGesamtWarten   = 20 * time.Second
	kvGesamtGueltig  = 30 * time.Minute
	kvGesamtMaxDauer = 15 * time.Minute
)

func (h *KostenvergleichHandler) rechneGesamt(ctx context.Context, eeg *domain.EEG, jahr int) (kvGesamtAntwort, error) {
	resp := kvGesamtAntwort{Jahr: jahr, Mitglieder: []kvGesamtMitglied{}, Varianten: []kvVariante{}, Hinweise: []string{}, Quellen: neueQuellen()}
	members, err := h.memberRepo.ListByEeg(ctx, eeg.ID)
	if err != nil {
		return resp, err
	}
	vs := &kvVorschauCache{}
	varSumme := map[string]kostenvergleich.Ergebnis{}
	varVoll := map[string]bool{}
	varZahl := map[string]int{}
	hinweise := map[string]bool{}
	anderesNetz := false
	marktQuellen := []kvHerkunft{}
	for _, m := range members {
		if err := ctx.Err(); err != nil {
			return resp, err
		}
		a, err := h.rechne(ctx, eeg, m.ID, jahr, vs)
		if err != nil {
			return resp, err
		}
		if !a.HatDaten {
			continue
		}
		gm := kvGesamtMitglied{MemberID: m.ID, MitgliedsNr: m.MitgliedsNr, Name: kvName(m), Verbraucher: a.Verbraucher,
			Erzeuger: a.Erzeuger, Vorteil: a.Summe.VorteilEur, Varianten: map[string]float64{}}
		for _, mo := range a.Monate {
			if mo.Gerechnet {
				gm.Gerechnet = true
				break
			}
		}
		for _, h := range a.Hinweise {
			hinweise[h] = true
		}
		if a.DatenquelleEControl {
			resp.DatenquelleEControl = true
		}
		anderesNetz = anderesNetz || a.LieferantAnderesNetz
		for _, q := range a.Quellen.Markt {
			kvMerke(&marktQuellen, q)
		}
		for _, q := range a.Quellen.Lieferant {
			kvMerke(&resp.Quellen.Lieferant, q)
		}
		for _, q := range a.Quellen.Einspeisung {
			kvMerke(&resp.Quellen.Einspeisung, q)
		}
		for _, q := range a.Quellen.Netz {
			kvMerke(&resp.Quellen.Netz, q)
		}
		if gm.Gerechnet {
			resp.AnzahlGerechnet++
			resp.Summe = kostenvergleich.Addiere(resp.Summe, a.Summe)
			resp.SummeMengen.VerbrauchKwh += a.SummeMengen.VerbrauchKwh
			resp.SummeMengen.EEGBezugKwh += a.SummeMengen.EEGBezugKwh
			resp.SummeMengen.ErzeugungKwh += a.SummeMengen.ErzeugungKwh
			resp.SummeMengen.EEGEinspeisungKwh += a.SummeMengen.EEGEinspeisungKwh
			// Varianten: „wie gerechnet“ (eigener Vertrag oder Richtwert) plus Marktvarianten.
			vorhanden := map[string]bool{}
			for _, v := range a.Varianten {
				if v.Key == "vertrag" {
					continue
				}
				vorhanden[v.Key] = true
				gm.Varianten[v.Key] = v.VorteilEur
				e := varSumme[v.Key]
				e.BezugOhneEEG.SummeEur += v.OhneEEGEur
				e.BezugMitEEG.SummeEur += v.MitEEGEur
				e.ErsparnisEur += v.ErsparnisEur
				e.MehrerloesEur += v.MehrerloesEur
				e.VorteilEur += v.VorteilEur
				varSumme[v.Key] = e
				varZahl[v.Key]++
				if _, ok := varVoll[v.Key]; !ok {
					varVoll[v.Key] = true
				}
				if !v.Vollstaendig {
					varVoll[v.Key] = false
				}
			}
			for _, d := range kvVariantenDefs {
				if !vorhanden[d.key] {
					varVoll[d.key] = false
				}
			}
		}
		resp.Mitglieder = append(resp.Mitglieder, gm)
	}
	resp.Summe = kostenvergleich.Runde(resp.Summe)
	sort.SliceStable(resp.Mitglieder, func(i, j int) bool { return resp.Mitglieder[i].Vorteil > resp.Mitglieder[j].Vorteil })

	fehlt := map[string]bool{}
	for k := range varSumme {
		fehlt[k] = !varVoll[k] || varZahl[k] != resp.AnzahlGerechnet
	}
	resp.Varianten, resp.Spanne = kvVariantenAntwort(resp.Summe, false, varSumme, fehlt, true)
	resp.Quellen.Markt = marktQuellen
	kvVariantenBeschriften(resp.Varianten, resp.Quellen.Lieferant, resp.Quellen.Einspeisung, marktQuellen, anderesNetz)
	// „Wie gerechnet“ (je Mitglied eigener Vertrag oder Richtwert) als erste Zeile.
	if resp.AnzahlGerechnet > 0 {
		haupt := kvVariante{Key: "gerechnet", Label: "Wie gerechnet (eigener Vertrag des Mitglieds, sonst Richtwert der EEG)",
			Vollstaendig: true, OhneEEGEur: resp.Summe.BezugOhneEEG.SummeEur, MitEEGEur: resp.Summe.BezugMitEEG.SummeEur,
			ErsparnisEur: resp.Summe.ErsparnisEur, MehrerloesEur: resp.Summe.MehrerloesEur, VorteilEur: resp.Summe.VorteilEur}
		resp.Varianten = append([]kvVariante{haupt}, resp.Varianten...)
	}
	for h := range hinweise {
		resp.Hinweise = append(resp.Hinweise, h)
	}
	sort.Strings(resp.Hinweise)
	return resp, nil
}

func kvName(m domain.Member) string {
	n := m.Name1
	if m.Name2 != "" {
		n = m.Name2 + " " + m.Name1
	}
	return n
}

// GetGesamt: GET /eegs/{eegID}/kostenvergleich/gesamt?jahr=[&neu=1] — Summe aller Mitglieder.
// 200 mit Ergebnis (aus dem Zwischenspeicher, solange jünger als kvGesamtGueltig und nicht
// neu=1), 202 {status: "laeuft"} solange die Berechnung im Hintergrund läuft.
func (h *KostenvergleichHandler) GetGesamt(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	jahr, ok := kvJahr(r)
	if !ok {
		jsonError(w, "invalid jahr", http.StatusBadRequest)
		return
	}
	v, _ := kvGesamtJobs.LoadOrStore(eeg.ID, &kvGesamtJob{})
	job := v.(*kvGesamtJob)
	job.mu.Lock()
	switch {
	case job.laeuft && job.jahr != jahr:
		job.mu.Unlock()
		jsonError(w, "Für diese EEG läuft gerade die Berechnung eines anderen Jahres, bitte kurz warten.", http.StatusConflict)
		return
	case job.laeuft:
	case job.resp != nil && job.jahr == jahr && r.URL.Query().Get("neu") != "1" && time.Since(job.am) < kvGesamtGueltig:
		resp := *job.resp
		job.mu.Unlock()
		writeKV(w, resp)
		return
	default:
		job.jahr, job.laeuft, job.fertig, job.gestartet, job.resp, job.fehler = jahr, true, make(chan struct{}), time.Now(), nil, false
		go h.gesamtImHintergrund(job, eeg, jahr)
	}
	fertig := job.fertig
	job.mu.Unlock()

	select {
	case <-fertig:
	case <-time.After(kvGesamtWarten):
	case <-r.Context().Done():
		return
	}
	job.mu.Lock()
	defer job.mu.Unlock()
	switch {
	case job.laeuft:
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "laeuft", "gestartet": job.gestartet})
	case job.fehler || job.resp == nil:
		jsonError(w, "calculation error", http.StatusInternalServerError)
	default:
		writeKV(w, *job.resp)
	}
}

func (h *KostenvergleichHandler) gesamtImHintergrund(job *kvGesamtJob, eeg *domain.EEG, jahr int) {
	ctx, cancel := context.WithTimeout(context.Background(), kvGesamtMaxDauer)
	defer cancel()
	var resp kvGesamtAntwort
	var err error
	func() {
		defer func() { // ein Fehler im Probelauf darf den Job nicht auf „läuft“ stehen lassen
			if p := recover(); p != nil {
				err = fmt.Errorf("panic: %v", p)
			}
		}()
		resp, err = h.rechneGesamt(ctx, eeg, jahr)
	}()
	job.mu.Lock()
	defer job.mu.Unlock()
	job.laeuft = false
	job.am = time.Now()
	if err != nil {
		slog.Error("kostenvergleich gesamt", "error", err, "eeg_id", eeg.ID, "jahr", jahr)
		job.fehler = true
	} else {
		am := job.am.UTC()
		resp.BerechnetAm = &am
		job.resp = &resp
	}
	close(job.fertig)
}
