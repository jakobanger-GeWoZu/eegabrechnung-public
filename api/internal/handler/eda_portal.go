package handler

// EDA-Portal-Abruf: Energiedaten (DATEN_CRMSG) über die inoffizielle Web-API des
// EDA-Portals holen. Nur mit EDA_PORTAL_ENABLED=true registriert; je EEG zusätzlich
// abschaltbar. Logik in internal/edaportal, Speicher in repository/eda_portal.go.

import (
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/lutzerb/eegabrechnung/internal/edaportal"
	"github.com/lutzerb/eegabrechnung/internal/repository"
)

type EDAPortalHandler struct {
	repo           *repository.EDAPortalRepository
	eegRepo        *repository.EEGRepository
	meterPointRepo *repository.MeterPointRepository
	dienst         *edaportal.Dienst
}

func NewEDAPortalHandler(repo *repository.EDAPortalRepository, eegRepo *repository.EEGRepository, meterPointRepo *repository.MeterPointRepository, dienst *edaportal.Dienst) *EDAPortalHandler {
	return &EDAPortalHandler{repo: repo, eegRepo: eegRepo, meterPointRepo: meterPointRepo, dienst: dienst}
}

type edaPortalZugangJSON struct {
	Eingerichtet    bool   `json:"eingerichtet"`
	Aktiv           bool   `json:"aktiv"`
	Email           string `json:"email"`
	PasswortGesetzt bool   `json:"passwort_gesetzt"`
	// PasswortUnlesbar: gespeichertes Passwort nicht entschlüsselbar, bitte neu eingeben.
	PasswortUnlesbar bool       `json:"passwort_unlesbar"`
	PortalID         string     `json:"portal_id"`
	PortalIDManuell  bool       `json:"portal_id_manuell"`
	AutoAbruf        bool       `json:"auto_abruf"`
	AktualisiertAm   *time.Time `json:"aktualisiert_am,omitempty"`
}

// Get handles GET /eegs/{eegID}/eda-portal — Zugang (ohne Passwort), letzte Abrufe.
func (h *EDAPortalHandler) Get(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	z, err := h.repo.Zugang(r.Context(), eeg.ID)
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	}
	zj := edaPortalZugangJSON{}
	if z != nil {
		zj = edaPortalZugangJSON{
			Eingerichtet: z.Email != "" && z.PasswortGesetzt, Aktiv: z.Aktiv, Email: z.Email,
			PasswortGesetzt: z.PasswortGesetzt, PasswortUnlesbar: z.PasswortUnlesbar, PortalID: z.PortalID, PortalIDManuell: z.PortalIDManuell,
			AutoAbruf: z.AutoAbruf, AktualisiertAm: &z.AktualisiertAm,
		}
	}
	abrufe, err := h.repo.Abrufe(r.Context(), eeg.ID, 10)
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	}
	var laufend *repository.EDAPortalAbruf
	if len(abrufe) > 0 && abrufe[0].Status == "laeuft" {
		laufend = &abrufe[0]
	}
	von, _, err := h.dienst.Zeitraum(r.Context(), eeg.ID, nil)
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	}
	var umstieg *string
	if eeg.EdaTransitionDate != nil {
		s := eeg.EdaTransitionDate.Format("2006-01-02")
		umstieg = &s
	}
	w.Header().Set("Cache-Control", "no-store")
	jsonOK(w, map[string]any{
		"zugang":         zj,
		"rc_nummer":      eeg.EdaMarktpartnerID,
		"umstiegsdatum":  umstieg,
		"abrufe":         abrufe,
		"laufend":        laufend,
		"vorschlag_von":  von.Format("2006-01-02"),
		"fruehester_tag": edaportal.FruehesterTag.Format("2006-01-02"),
	})
}

// Put handles PUT /eegs/{eegID}/eda-portal (nur Admins). Weggelassene Felder bleiben;
// "passwort" nur mitschicken, wenn es sich ändert; "portal_id": "" = automatisch suchen.
func (h *EDAPortalHandler) Put(w http.ResponseWriter, r *http.Request) {
	claims, eeg, ok := requireAdminEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	var body struct {
		Aktiv     *bool   `json:"aktiv"`
		Email     *string `json:"email"`
		Passwort  *string `json:"passwort"`
		PortalID  *string `json:"portal_id"`
		AutoAbruf *bool   `json:"auto_abruf"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		jsonError(w, "Ungültige Anfrage.", http.StatusBadRequest)
		return
	}
	if body.Email != nil {
		e := strings.ToLower(strings.TrimSpace(*body.Email))
		if e != "" && (len(e) > 254 || !strings.Contains(e, "@") || strings.ContainsAny(e, " \t\r\n")) {
			jsonError(w, "Bitte eine gültige E-Mail-Adresse eintragen.", http.StatusBadRequest)
			return
		}
		body.Email = &e
	}
	if body.Passwort != nil {
		if *body.Passwort == "" {
			body.Passwort = nil // leer = unverändert
		} else if len(*body.Passwort) > 200 {
			jsonError(w, "Das Passwort ist zu lang.", http.StatusBadRequest)
			return
		}
	}
	if body.PortalID != nil {
		p := strings.TrimSpace(*body.PortalID)
		if p != "" && !edaportal.PortalIDGueltig(p) {
			jsonError(w, "Die Portal-ID darf nur Buchstaben und Ziffern enthalten.", http.StatusBadRequest)
			return
		}
		body.PortalID = &p
	}
	userID, _ := uuid.Parse(claims.Subject)
	if err := h.repo.SpeichereZugang(r.Context(), eeg.ID, userID, repository.EDAPortalZugangAenderung{
		Aktiv: body.Aktiv, Email: body.Email, Passwort: body.Passwort, PortalID: body.PortalID, AutoAbruf: body.AutoAbruf,
	}); err != nil {
		jsonError(w, "Speichern fehlgeschlagen.", http.StatusInternalServerError)
		return
	}
	h.Get(w, r)
}

// Delete handles DELETE /eegs/{eegID}/eda-portal (nur Admins): Zugangsdaten löschen.
func (h *EDAPortalHandler) Delete(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireAdminEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	h.dienst.Abbrechen(eeg.ID)
	if err := h.repo.LoescheZugang(r.Context(), eeg.ID); err != nil {
		jsonError(w, "Löschen fehlgeschlagen.", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// verbinden meldet sich mit dem gespeicherten Zugang an und bestimmt die Portal-ID.
func (h *EDAPortalHandler) verbinden(r *http.Request, eegID uuid.UUID, rc string) (*edaportal.Client, string, int, error) {
	z, err := h.repo.Zugang(r.Context(), eegID)
	if err != nil {
		return nil, "", http.StatusInternalServerError, errors.New("Zugang nicht lesbar.")
	}
	if z != nil && z.PasswortUnlesbar {
		return nil, "", http.StatusConflict, edaportal.ErrPasswortUnlesbar
	}
	if z == nil || z.Email == "" || z.Passwort == "" {
		return nil, "", http.StatusConflict, errors.New("Bitte zuerst E-Mail-Adresse und Passwort des EDA-Portals speichern.")
	}
	c := edaportal.NewClient(z.Email, z.Passwort)
	if h.dienst.NeuerClient != nil {
		c = h.dienst.NeuerClient(z.Email, z.Passwort)
	}
	if err := c.Anmelden(r.Context()); err != nil {
		return nil, "", http.StatusBadGateway, err
	}
	portalID := z.PortalID
	if portalID == "" {
		if strings.TrimSpace(rc) == "" {
			return nil, "", http.StatusConflict, errors.New("Anmeldung im Portal erfolgreich. Für die Suche der Gemeinschaft fehlt aber die RC-Nummer (Marktpartner-ID) im EDA-Tab. Alternativ die Portal-ID eintragen.")
		}
		g, err := c.FindePortalID(r.Context(), rc)
		if err != nil {
			return nil, "", http.StatusBadGateway, err
		}
		portalID = g.PortalID
		_ = h.repo.MerkePortalID(r.Context(), eegID, portalID)
	}
	return c, portalID, 0, nil
}

// Pruefen handles POST /eegs/{eegID}/eda-portal/pruefen (nur Admins): anmelden,
// Gemeinschaft finden, Zählpunkte zählen. Ruft nur lesende Adressen auf.
func (h *EDAPortalHandler) Pruefen(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireAdminEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	c, portalID, status, err := h.verbinden(r, eeg.ID, eeg.EdaMarktpartnerID)
	if err != nil {
		jsonError(w, err.Error(), status)
		return
	}
	zps, err := c.Zaehlpunkte(r.Context(), portalID)
	if err != nil {
		jsonError(w, err.Error(), http.StatusBadGateway)
		return
	}
	jsonOK(w, map[string]any{"ok": true, "portal_id": portalID, "zaehlpunkte": len(zps)})
}

// StarteAbruf handles POST /eegs/{eegID}/eda-portal/abrufe — Body optional {"von": "YYYY-MM-DD"}
// (Eingangsdatum der Nachrichten). 202 mit dem angelegten Abruf, 409 wenn schon einer läuft.
func (h *EDAPortalHandler) StarteAbruf(w http.ResponseWriter, r *http.Request) {
	claims, eeg, ok := requireEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	var body struct {
		Von string `json:"von"`
	}
	if r.ContentLength != 0 {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil {
			jsonError(w, "Ungültige Anfrage.", http.StatusBadRequest)
			return
		}
	}
	var von *time.Time
	if body.Von != "" {
		t, err := time.Parse("2006-01-02", body.Von)
		if err != nil {
			jsonError(w, "Ungültiges Datum.", http.StatusBadRequest)
			return
		}
		von = &t
	}
	var userID *uuid.UUID
	if id, err := uuid.Parse(claims.Subject); err == nil {
		userID = &id
	}
	a, err := h.dienst.Starte(r.Context(), eeg.ID, "manuell", userID, von)
	switch {
	case errors.Is(err, edaportal.ErrLaeuftSchon):
		jsonError(w, err.Error(), http.StatusConflict)
		return
	case errors.Is(err, edaportal.ErrNichtEingerichtet), errors.Is(err, edaportal.ErrPasswortUnlesbar):
		jsonError(w, err.Error(), http.StatusConflict)
		return
	case errors.Is(err, edaportal.ErrZeitraum):
		jsonError(w, "Das Datum darf nicht in der Zukunft liegen.", http.StatusBadRequest)
		return
	case err != nil:
		jsonError(w, "Abruf konnte nicht gestartet werden.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(a)
}

// GetAbruf handles GET /eegs/{eegID}/eda-portal/abrufe/{abrufID} (Fortschritt).
func (h *EDAPortalHandler) GetAbruf(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "abrufID"))
	if err != nil {
		jsonError(w, "not found", http.StatusNotFound)
		return
	}
	a, err := h.repo.Abruf(r.Context(), eeg.ID, id)
	if err != nil {
		jsonError(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	jsonOK(w, a)
}

// AbbrechenAbruf handles POST /eegs/{eegID}/eda-portal/abrufe/abbrechen.
func (h *EDAPortalHandler) AbbrechenAbruf(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	jsonOK(w, map[string]bool{"abgebrochen": h.dienst.Abbrechen(eeg.ID)})
}

type edaPortalAbgleichZeile struct {
	Zaehlpunkt        string                    `json:"zaehlpunkt"`
	ImPortal          bool                      `json:"im_portal"`
	InPlattform       bool                      `json:"in_plattform"`
	RichtungPortal    string                    `json:"richtung_portal,omitempty"`
	RichtungPlattform string                    `json:"richtung_plattform,omitempty"`
	StatusPortal      string                    `json:"status_portal,omitempty"`
	FaktorPortal      *float64                  `json:"faktor_portal,omitempty"`
	FaktorPlattform   *float64                  `json:"faktor_plattform,omitempty"`
	FaktorVerlauf     []edaportal.FaktorEintrag `json:"faktor_verlauf,omitempty"`
	AngemeldetPortal  string                    `json:"angemeldet_portal,omitempty"`
	RegistriertSeit   string                    `json:"registriert_seit,omitempty"`
	Teilnehmer        string                    `json:"teilnehmer,omitempty"`
	Hinweise          []string                  `json:"hinweise"`
}

// Abgleich handles GET /eegs/{eegID}/eda-portal/abgleich: Zählpunkte des Portals mit denen
// der Plattform vergleichen (nur lesen, nichts wird geändert).
func (h *EDAPortalHandler) Abgleich(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	c, portalID, status, err := h.verbinden(r, eeg.ID, eeg.EdaMarktpartnerID)
	if err != nil {
		jsonError(w, err.Error(), status)
		return
	}
	portal, err := c.Zaehlpunkte(r.Context(), portalID)
	if err != nil {
		jsonError(w, err.Error(), http.StatusBadGateway)
		return
	}
	mps, err := h.meterPointRepo.ListByEeg(r.Context(), eeg.ID)
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	}
	heute := time.Now().In(viennaLoc).Format("2006-01-02")
	zeilen := map[string]*edaPortalAbgleichZeile{}
	for _, mp := range mps {
		if mp.AbgemeldetAm != nil && mp.AbgemeldetAm.Format("2006-01-02") < heute {
			continue // nur heute aktive Zählpunkte vergleichen
		}
		z := &edaPortalAbgleichZeile{Zaehlpunkt: mp.Zaehlpunkt, InPlattform: true, RichtungPlattform: mp.Energierichtung, Hinweise: []string{}}
		if mp.ZugeteilteMenugePct > 0 {
			f := mp.ZugeteilteMenugePct
			z.FaktorPlattform = &f
		}
		if mp.RegistriertSeit != nil {
			z.RegistriertSeit = mp.RegistriertSeit.Format("2006-01-02")
		}
		zeilen[mp.Zaehlpunkt] = z
	}
	for _, p := range portal {
		z, vorhanden := zeilen[p.Zaehlpunkt]
		if !vorhanden {
			z = &edaPortalAbgleichZeile{Zaehlpunkt: p.Zaehlpunkt, Hinweise: []string{}, Teilnehmer: p.Teilnehmer}
			zeilen[p.Zaehlpunkt] = z
		}
		z.ImPortal = true
		z.StatusPortal = p.ECState
		if p.Erzeuger != nil {
			z.RichtungPortal = "CONSUMPTION"
			if *p.Erzeuger {
				z.RichtungPortal = "GENERATION"
			}
		}
		z.FaktorVerlauf = p.Faktoren
		for _, f := range p.Faktoren {
			if f.Von <= heute && (f.Bis == "" || f.Bis >= heute) {
				v := f.Faktor
				z.FaktorPortal = &v
			}
			if z.AngemeldetPortal == "" || (f.Von != "" && f.Von < z.AngemeldetPortal) {
				z.AngemeldetPortal = f.Von
			}
		}
	}
	out := make([]edaPortalAbgleichZeile, 0, len(zeilen))
	for _, z := range zeilen {
		switch {
		case z.ImPortal && !z.InPlattform:
			z.Hinweise = append(z.Hinweise, "Zählpunkt fehlt in der Plattform – seine Werte werden nicht eingelesen.")
		case !z.ImPortal && z.InPlattform:
			z.Hinweise = append(z.Hinweise, "Zählpunkt steht nicht in der Gemeinschaft im EDA-Portal.")
		default:
			if z.RichtungPortal != "" && z.RichtungPortal != z.RichtungPlattform {
				z.Hinweise = append(z.Hinweise, "Energierichtung unterscheidet sich.")
			}
			if z.RegistriertSeit == "" {
				z.Hinweise = append(z.Hinweise, "In der Plattform fehlt „Registriert seit“ – Werte können nicht zugeordnet werden.")
			} else if z.AngemeldetPortal != "" && z.RegistriertSeit > z.AngemeldetPortal {
				z.Hinweise = append(z.Hinweise, "„Registriert seit“ liegt nach dem Beginn laut Portal – frühere Werte werden nicht eingelesen.")
			}
			if z.FaktorPortal != nil && z.FaktorPlattform != nil && abs(*z.FaktorPortal-*z.FaktorPlattform) > 0.0001 {
				z.Hinweise = append(z.Hinweise, "Teilnahmefaktor unterscheidet sich.")
			}
		}
		out = append(out, *z)
	}
	sort.Slice(out, func(i, j int) bool {
		if (len(out[i].Hinweise) > 0) != (len(out[j].Hinweise) > 0) {
			return len(out[i].Hinweise) > 0
		}
		return out[i].Zaehlpunkt < out[j].Zaehlpunkt
	})
	w.Header().Set("Cache-Control", "no-store")
	jsonOK(w, map[string]any{"zaehlpunkte": out})
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}
