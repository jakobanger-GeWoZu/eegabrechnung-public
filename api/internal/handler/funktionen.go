package handler

// Schalter je EEG für optionale Funktionen (Einstellungen › Funktionen).
// Ausgeschaltet heißt nur ausgeblendet (Menü, Reiter, Einstellungs-Eintrag);
// Daten, API und Abrechnung bleiben unverändert. Regeln: docs/navigation.md.

import (
	"encoding/json"
	"net/http"
	"os"
)

// funktionDef describes one switch. Standard gilt, solange für die EEG keine Zeile in
// eeg_funktionen steht (neue EEGs). Werbeprämien und Zusatzzähler liegen in eigenen
// Spalten der eegs-Tabelle und haben deshalb keinen Standard hier.
type funktionDef struct {
	Key      string
	Standard bool
}

// funktionenDefs ist die Liste aller Schalter. Neue optionale Funktion: hier eintragen
// (Standard aus) und in web/lib/navigation.ts mit demselben Schlüssel verknüpfen.
var funktionenDefs = []funktionDef{
	{Key: "beitritte", Standard: true},
	{Key: "mehrfachteilnahme", Standard: false},
	{Key: "werbepraemien"},
	{Key: "zusatzzaehler"},
	{Key: "eda", Standard: false},
	{Key: "buchhaltung", Standard: false},
	{Key: "aussendungen", Standard: true},
}

const edaGesperrtGrund = "EDA lässt sich nur ausschalten, solange keine EDA-Zugangsdaten gespeichert sind (Einstellungen › EDA)."

type funktionStatus struct {
	Key      string `json:"key"`
	Aktiv    bool   `json:"aktiv"`
	Gesperrt bool   `json:"gesperrt"`
	Grund    string `json:"grund,omitempty"`
}

type funktionenAntwort struct {
	Funktionen        []funktionStatus `json:"funktionen"`
	NowcastVerfuegbar bool             `json:"nowcast_verfuegbar"`
}

// berechneFunktionen fasst gespeicherte Schalter, eigene Spalten und Standards zusammen.
// EDA mit gespeicherten Zugangsdaten gilt immer als eingeschaltet und ist gesperrt,
// damit nichts im Hintergrund läuft, das man nicht mehr sieht.
func berechneFunktionen(gespeichert map[string]bool, werbepraemien, zusatzzaehler, edaZugang bool) []funktionStatus {
	out := make([]funktionStatus, 0, len(funktionenDefs))
	for _, d := range funktionenDefs {
		s := funktionStatus{Key: d.Key}
		switch d.Key {
		case "werbepraemien":
			s.Aktiv = werbepraemien
		case "zusatzzaehler":
			s.Aktiv = zusatzzaehler
		default:
			aktiv, ok := gespeichert[d.Key]
			if !ok {
				aktiv = d.Standard
			}
			s.Aktiv = aktiv
		}
		if d.Key == "eda" && edaZugang {
			s.Aktiv = true
			s.Gesperrt = true
			s.Grund = edaGesperrtGrund
		}
		out = append(out, s)
	}
	return out
}

func istFunktion(key string) bool {
	for _, d := range funktionenDefs {
		if d.Key == key {
			return true
		}
	}
	return false
}

// GetFunktionen handles GET /api/v1/eegs/{eegID}/funktionen →
// {"funktionen": [{key, aktiv, gesperrt, grund}], "nowcast_verfuegbar": bool}.
func (h *EEGHandler) GetFunktionen(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	gespeichert, err := h.eegRepo.FunktionenGespeichert(r.Context(), eeg.ID)
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	}
	werbe, zusatz, edaZugang, err := h.eegRepo.FunktionsSpalten(r.Context(), eeg.ID)
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	}
	jsonOK(w, funktionenAntwort{
		Funktionen:        berechneFunktionen(gespeichert, werbe, zusatz, edaZugang),
		NowcastVerfuegbar: os.Getenv("NOWCAST_ENABLED") == "true",
	})
}

// PutFunktion handles PUT /api/v1/eegs/{eegID}/funktionen — same access as the EEG
// settings form. Body {"key": "eda", "aktiv": false}; answers like GET.
// EDA kann nicht ausgeschaltet werden, solange EDA-Zugangsdaten gespeichert sind (409).
func (h *EEGHandler) PutFunktion(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	var body struct {
		Key   string `json:"key"`
		Aktiv *bool  `json:"aktiv"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Aktiv == nil || !istFunktion(body.Key) {
		jsonError(w, `invalid request body, expected {"key": "<funktion>", "aktiv": true|false}`, http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	var err error
	switch body.Key {
	case "werbepraemien":
		err = h.eegRepo.SetWerbepraemienAktiv(ctx, eeg.ID, *body.Aktiv)
	case "zusatzzaehler":
		err = h.eegRepo.SetZusatzzaehlerAktiv(ctx, eeg.ID, *body.Aktiv)
	default:
		if body.Key == "eda" && !*body.Aktiv {
			_, _, edaZugang, qerr := h.eegRepo.FunktionsSpalten(ctx, eeg.ID)
			if qerr != nil {
				jsonError(w, "query error", http.StatusInternalServerError)
				return
			}
			if edaZugang {
				jsonError(w, edaGesperrtGrund, http.StatusConflict)
				return
			}
		}
		err = h.eegRepo.SetFunktion(ctx, eeg.ID, body.Key, *body.Aktiv)
	}
	if err != nil {
		jsonError(w, "failed to save", http.StatusInternalServerError)
		return
	}
	h.GetFunktionen(w, r)
}
