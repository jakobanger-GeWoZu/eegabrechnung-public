package handler

// Schalter je EEG für optionale Funktionen (Einstellungen › Funktionen).
// Ausgeschaltet heißt nur ausgeblendet (Menü, Reiter, Einstellungs-Eintrag);
// Daten, API und Abrechnung bleiben unverändert. Regeln: docs/navigation.md.

import (
	"encoding/json"
	"net/http"
	"os"

	"github.com/google/uuid"
)

// funktionDef describes one switch. Standard gilt, solange für die EEG keine Zeile in
// eeg_funktionen steht (neue EEGs). Werbeprämien und Zusatzzähler liegen in eigenen
// Spalten der eegs-Tabelle und haben deshalb keinen Standard hier.
// NurMitEDAPortal: nur in der Liste, wenn die Installation den EDA-Portal-Abruf
// enthält (Tabelle eda_portal_zugang vorhanden) und eingeschaltet hat
// (EDA_PORTAL_ENABLED=true), sonst gibt es den Schalter nicht.
type funktionDef struct {
	Key             string
	Standard        bool
	NurMitEDAPortal bool
}

// funktionenDefs ist die Liste aller Schalter. Neue optionale Funktion: hier eintragen
// (Standard aus) und in web/lib/navigation.ts mit demselben Schlüssel verknüpfen.
var funktionenDefs = []funktionDef{
	{Key: "beitritte", Standard: true},
	{Key: "mehrfachteilnahme", Standard: false},
	{Key: "werbepraemien"},
	{Key: "zusatzzaehler"},
	// EDA: Datenaustausch mit dem Netzbetreiber (edanet-Postfach oder PONTON X/P):
	// Prozesse, Nachrichten, Messdaten.
	{Key: "eda", Standard: false},
	// EDA-Portal (inoffiziell): Energiedaten über die Web-API des EDA-Portals abholen.
	// Der Abruf selbst ist ein eigener Beitrag (Tabelle eda_portal_zugang, EDA_PORTAL_ENABLED);
	// ohne ihn fehlt der Schalter. Excel-Import und Stammdaten sind immer verfügbar und haben
	// keinen Schalter.
	{Key: "eda_portal", Standard: false, NurMitEDAPortal: true},
	{Key: "buchhaltung", Standard: false},
	{Key: "aussendungen", Standard: true},
}

const edaGesperrtGrund = "EDA lässt sich nur ausschalten, solange keine EDA-Zugangsdaten gespeichert sind und der Übertragungsweg E-Mail ist (Einstellungen › EDA)."
const edaPortalGesperrtGrund = "Das EDA-Portal lässt sich erst ausschalten, wenn der Abruf unter Einstellungen › EDA-Portal ausgeschaltet ist."

// funktionsLage sind die Werte außerhalb von eeg_funktionen, die in die Schalter einfließen.
type funktionsLage struct {
	Werbepraemien, Zusatzzaehler bool
	EDAZugang                    bool // EDA-Zugangsdaten (IMAP/SMTP) gespeichert oder Übertragungsweg PONTON
	EDAPortalVerfuegbar          bool // EDA-Portal-Abruf installiert (Tabelle) und EDA_PORTAL_ENABLED=true
	EDAPortalZugang              bool // Portal-Zugang der EEG aktiv
}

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
// EDA mit gespeicherten Zugangsdaten oder PONTON und das EDA-Portal mit aktivem Zugang
// gelten immer als eingeschaltet und sind gesperrt, damit nichts im Hintergrund läuft,
// das man nicht mehr sieht.
func berechneFunktionen(gespeichert map[string]bool, l funktionsLage) []funktionStatus {
	out := make([]funktionStatus, 0, len(funktionenDefs))
	for _, d := range funktionenDefs {
		if d.NurMitEDAPortal && !l.EDAPortalVerfuegbar {
			continue
		}
		s := funktionStatus{Key: d.Key}
		switch d.Key {
		case "werbepraemien":
			s.Aktiv = l.Werbepraemien
		case "zusatzzaehler":
			s.Aktiv = l.Zusatzzaehler
		default:
			aktiv, ok := gespeichert[d.Key]
			if !ok {
				aktiv = d.Standard
			}
			s.Aktiv = aktiv
		}
		if d.Key == "eda" && l.EDAZugang {
			s.Aktiv, s.Gesperrt, s.Grund = true, true, edaGesperrtGrund
		}
		if d.Key == "eda_portal" && l.EDAPortalZugang {
			s.Aktiv, s.Gesperrt, s.Grund = true, true, edaPortalGesperrtGrund
		}
		out = append(out, s)
	}
	return out
}

func istFunktion(key string, l funktionsLage) bool {
	for _, d := range funktionenDefs {
		if d.Key == key && (!d.NurMitEDAPortal || l.EDAPortalVerfuegbar) {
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
	lage, err := h.funktionsLage(r, eeg.ID)
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	}
	jsonOK(w, funktionenAntwort{
		Funktionen:        berechneFunktionen(gespeichert, lage),
		NowcastVerfuegbar: os.Getenv("NOWCAST_ENABLED") == "true",
	})
}

func (h *EEGHandler) funktionsLage(r *http.Request, eegID uuid.UUID) (funktionsLage, error) {
	var l funktionsLage
	var err error
	l.Werbepraemien, l.Zusatzzaehler, l.EDAZugang, err = h.eegRepo.FunktionsSpalten(r.Context(), eegID)
	if err != nil || os.Getenv("EDA_PORTAL_ENABLED") != "true" {
		return l, err
	}
	// Den Schalter gibt es nur, wenn der EDA-Portal-Abruf auch wirklich installiert ist;
	// die Umgebungsvariable allein reicht nicht (sonst zeigte das Menü einen toten Eintrag).
	if l.EDAPortalVerfuegbar, err = h.eegRepo.EDAPortalVorhanden(r.Context()); err != nil || !l.EDAPortalVerfuegbar {
		return l, err
	}
	l.EDAPortalZugang, err = h.eegRepo.EDAPortalZugangAktiv(r.Context(), eegID)
	return l, err
}

// PutFunktion handles PUT /api/v1/eegs/{eegID}/funktionen — same access as the EEG
// settings form. Body {"key": "eda", "aktiv": false}; answers like GET.
// EDA kann nicht ausgeschaltet werden, solange EDA-Zugangsdaten gespeichert sind oder die
// EEG über PONTON sendet (409).
func (h *EEGHandler) PutFunktion(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	var body struct {
		Key   string `json:"key"`
		Aktiv *bool  `json:"aktiv"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Aktiv == nil {
		jsonError(w, `invalid request body, expected {"key": "<funktion>", "aktiv": true|false}`, http.StatusBadRequest)
		return
	}
	lage, err := h.funktionsLage(r, eeg.ID)
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	}
	if !istFunktion(body.Key, lage) {
		jsonError(w, `invalid request body, expected {"key": "<funktion>", "aktiv": true|false}`, http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	switch body.Key {
	case "werbepraemien":
		err = h.eegRepo.SetWerbepraemienAktiv(ctx, eeg.ID, *body.Aktiv)
	case "zusatzzaehler":
		err = h.eegRepo.SetZusatzzaehlerAktiv(ctx, eeg.ID, *body.Aktiv)
	default:
		if !*body.Aktiv {
			if body.Key == "eda" && lage.EDAZugang {
				jsonError(w, edaGesperrtGrund, http.StatusConflict)
				return
			}
			if body.Key == "eda_portal" && lage.EDAPortalZugang {
				jsonError(w, edaPortalGesperrtGrund, http.StatusConflict)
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
