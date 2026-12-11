package handler

// Schalter je EEG für optionale Funktionen (Einstellungen › Funktionen).
// Die eigenen Schalter (eeg_funktionen) blenden nur aus (Menü, Reiter, Einstellungs-Eintrag);
// Daten und API bleiben unverändert. Werbeprämien und Zusatzzähler schalten dagegen ihre
// bestehenden Spalten referral_enabled / extra_meters_enabled und wirken damit auch auf
// Beitritte bzw. Abrechnung. Ändern dürfen nur Admins. Regeln: docs/navigation.md.

import (
	"encoding/json"
	"net/http"
	"os"

	"github.com/google/uuid"
)

// funktionDef describes one switch. Standard gilt, solange für die EEG keine Zeile in
// eeg_funktionen steht (neue EEGs). Werbeprämien und Zusatzzähler liegen in eigenen
// Spalten der eegs-Tabelle und haben deshalb keinen Standard hier.
// NurMitEDAPortal: Vorbereitung für den separaten Beitrag „EDA-Portal-Abruf“. Der Schalter
// steht nur in der Liste, wenn die Installation diesen Abruf enthält (Tabelle
// eda_portal_zugang vorhanden) und eingeschaltet hat (EDA_PORTAL_ENABLED=true); im Kern
// gibt es ihn nicht.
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
	// EDA-Portal (inoffiziell): Vorbereitung für den separaten Beitrag „EDA-Portal-Abruf“
	// (Energiedaten über die Web-API des EDA-Portals abholen). Der Abruf selbst ist ein eigener Beitrag (Tabelle eda_portal_zugang, EDA_PORTAL_ENABLED);
	// ohne ihn fehlt der Schalter. Excel-Import und Stammdaten sind immer verfügbar und haben
	// keinen Schalter.
	{Key: "eda_portal", Standard: false, NurMitEDAPortal: true},
	{Key: "buchhaltung", Standard: false},
	{Key: "aussendungen", Standard: true},
}

const edaGesperrtGrund = "EDA lässt sich nur ausschalten, solange keine EDA-Zugangsdaten gespeichert sind und der Übertragungsweg E-Mail ist (Einstellungen › EDA)."
const edaProzesseGrund = "EDA lässt sich erst ausschalten, wenn alle laufenden EDA-Vorgänge (Anmeldung, Abmeldung, Teilnahmefaktor, Datenanforderung) abgeschlossen sind."
const beitritteGesperrtGrund = "Beitritte lassen sich erst ausschalten, wenn kein Beitrittsantrag mehr in Bearbeitung ist (Mitglieder › Beitritte: offene, genehmigte und beim Netzbetreiber angemeldete Anträge abschließen oder ablehnen)."
const edaPortalGesperrtGrund = "Das EDA-Portal lässt sich erst ausschalten, wenn der Abruf unter Einstellungen › EDA-Portal ausgeschaltet ist."

// funktionsLage sind die Werte außerhalb von eeg_funktionen, die in die Schalter einfließen.
type funktionsLage struct {
	Werbepraemien, Zusatzzaehler bool
	EDAZugang                    bool // EDA-Zugangsdaten (IMAP/SMTP) gespeichert oder Übertragungsweg PONTON
	EDAOffen                     bool // EDA-Prozesse in pending/sent/first_confirmed
	BeitritteOffen               bool // Beitrittsanträge in pending/admin_created/approved/eda_sent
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
	// DarfAendern: nur Admins dürfen Schalter ändern; andere sehen sie nur lesend.
	DarfAendern bool `json:"darf_aendern"`
}

// berechneFunktionen fasst gespeicherte Schalter, eigene Spalten und Standards zusammen.
// EDA mit gespeicherten Zugangsdaten oder PONTON und das EDA-Portal mit aktivem Zugang
// gelten immer als eingeschaltet und sind gesperrt, damit nichts im Hintergrund läuft,
// das man nicht mehr sieht. Ebenso EDA mit laufenden Prozessen und Beitritte mit Anträgen
// in Bearbeitung (sonst verschwänden sie aus Menü und „Zu tun“).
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
		if g := sperrGrund(d.Key, l); g != "" {
			s.Aktiv, s.Gesperrt, s.Grund = true, true, g
		}
		if d.Key == "eda_portal" && l.EDAPortalZugang {
			s.Aktiv, s.Gesperrt, s.Grund = true, true, edaPortalGesperrtGrund
		}
		out = append(out, s)
	}
	return out
}

// sperrGrund liefert, warum sich eine Funktion gerade nicht ausschalten lässt ("" = frei).
func sperrGrund(key string, l funktionsLage) string {
	switch {
	case key == "eda" && l.EDAZugang:
		return edaGesperrtGrund
	case key == "eda" && l.EDAOffen:
		return edaProzesseGrund
	case key == "beitritte" && l.BeitritteOffen:
		return beitritteGesperrtGrund
	case key == "eda_portal" && l.EDAPortalZugang:
		return edaPortalGesperrtGrund
	}
	return ""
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
	claims, eeg, ok := requireEEGAccess(w, r, h.eegRepo)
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
		DarfAendern:       claims.Role == "admin",
	})
}

func (h *EEGHandler) funktionsLage(r *http.Request, eegID uuid.UUID) (funktionsLage, error) {
	var l funktionsLage
	var err error
	ctx := r.Context()
	if l.Werbepraemien, l.Zusatzzaehler, l.EDAZugang, err = h.eegRepo.FunktionsSpalten(ctx, eegID); err != nil {
		return l, err
	}
	if l.EDAOffen, err = h.eegRepo.OffeneEDAProzesse(ctx, eegID); err != nil {
		return l, err
	}
	if l.BeitritteOffen, err = h.eegRepo.OffeneBeitritte(ctx, eegID); err != nil {
		return l, err
	}
	// EDA-Portal: Vorbereitung für den separaten Beitrag „EDA-Portal-Abruf“, im Kern immer aus.
	if os.Getenv("EDA_PORTAL_ENABLED") != "true" {
		return l, nil
	}
	// Den Schalter gibt es nur, wenn der EDA-Portal-Abruf auch wirklich installiert ist;
	// die Umgebungsvariable allein reicht nicht (sonst zeigte das Menü einen toten Eintrag).
	if l.EDAPortalVerfuegbar, err = h.eegRepo.EDAPortalVorhanden(r.Context()); err != nil || !l.EDAPortalVerfuegbar {
		return l, err
	}
	l.EDAPortalZugang, err = h.eegRepo.EDAPortalZugangAktiv(r.Context(), eegID)
	return l, err
}

// PutFunktion handles PUT /api/v1/eegs/{eegID}/funktionen — nur Admins (wie
// PUT .../referrals/settings). Body {"key": "eda", "aktiv": false}; answers like GET.
// Ausschalten wird mit 409 abgelehnt, solange sperrGrund etwas meldet (EDA-Zugangsdaten
// oder PONTON, laufende EDA-Prozesse, Beitrittsanträge in Bearbeitung, aktiver Portal-Zugang).
func (h *EEGHandler) PutFunktion(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireAdminEEGAccess(w, r, h.eegRepo)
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
		if g := sperrGrund(body.Key, lage); !*body.Aktiv && g != "" {
			jsonError(w, g, http.StatusConflict)
			return
		}
		err = h.eegRepo.SetFunktion(ctx, eeg.ID, body.Key, *body.Aktiv)
	}
	if err != nil {
		jsonError(w, "failed to save", http.StatusInternalServerError)
		return
	}
	h.GetFunktionen(w, r)
}
