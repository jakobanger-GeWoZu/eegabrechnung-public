package handler

// Echtzeit, Prognose und Steuersignal (nur mit ECHTZEIT_ENABLED=true registriert).
// Rechenregeln stehen in internal/echtzeit; hier nur HTTP.
//
//	Verwaltung:  GET/PUT  /api/v1/eegs/{eegID}/echtzeit
//	             POST     /api/v1/eegs/{eegID}/echtzeit/berechnen
//	             DELETE   /api/v1/eegs/{eegID}/echtzeit/geraete/{geraetID}
//	Portal:      GET      /api/v1/public/portal/echtzeit
//	             POST     /api/v1/public/portal/echtzeit/geraete
//	             DELETE   /api/v1/public/portal/echtzeit/geraete/{geraetID}
//	Geräte:      GET      /api/v1/public/echtzeit/signal   (Authorization: Bearer <Token>)
//	             POST     /api/v1/public/echtzeit/live

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/lutzerb/eegabrechnung/internal/echtzeit"
	"github.com/lutzerb/eegabrechnung/internal/repository"
)

type portalKeyLimiterEchtzeit = portalKeyLimiter

// EchtzeitHandler bedient Verwaltung, Portal und Geräte.
type EchtzeitHandler struct {
	dienst     *echtzeit.Dienst
	eegRepo    *repository.EEGRepository
	memberRepo *repository.MemberRepository
	portalAuth func(r *http.Request) (memberID, eegID uuid.UUID, ok bool)
	limit      portalKeyLimiterEchtzeit
	// GeraeteLimit begrenzt Abrufe und Meldungen je Token (nil = keine Grenze).
	GeraeteLimit portalKeyLimiterEchtzeit
	// MQTTHinweis: öffentliche Adresse des Brokers für die Kopiervorlage, leer = nicht anzeigen.
	MQTTHinweis string
}

func NewEchtzeitHandler(d *echtzeit.Dienst, eegRepo *repository.EEGRepository, memberRepo *repository.MemberRepository, portal *MemberPortalHandler, limit portalKeyLimiterEchtzeit) *EchtzeitHandler {
	return &EchtzeitHandler{dienst: d, eegRepo: eegRepo, memberRepo: memberRepo, portalAuth: portal.portalAuth, limit: limit}
}

type echtzeitPunkt struct {
	Von         time.Time `json:"von"`
	Erzeugung   *float64  `json:"erzeugung_kw"`
	Verbrauch   *float64  `json:"verbrauch_kw"`
	Mittel      *float64  `json:"mittel_kw"`
	Gesichert90 *float64  `json:"gesichert_90_kw"`
	Gesichert99 *float64  `json:"gesichert_99_kw"`
}

type echtzeitGeraet struct {
	ID            uuid.UUID        `json:"id"`
	Name          string           `json:"name"`
	Pseudonym     string           `json:"pseudonym"`
	WunschKW      float64          `json:"wunsch_kw"`
	CreatedAt     time.Time        `json:"created_at"`
	LetzterAbruf  *time.Time       `json:"letzter_abruf"`
	LetzteMeldung *time.Time       `json:"letzte_meldung"`
	Mitglied      string           `json:"mitglied,omitempty"`
	Signal        *echtzeit.Signal `json:"signal,omitempty"`
}

type echtzeitUebersicht struct {
	Enabled      bool                   `json:"enabled"`
	Zustand      string                 `json:"zustand"`
	Hinweis      string                 `json:"hinweis"`
	BerechnetAm  *time.Time             `json:"berechnet_am"`
	Lat          *float64               `json:"lat,omitempty"`
	Lon          *float64               `json:"lon,omitempty"`
	Gemeinschaft string                 `json:"gemeinschaft,omitempty"`
	MQTT         string                 `json:"mqtt,omitempty"`
	Vorschau     []echtzeitPunkt        `json:"vorschau"`
	Zeitfenster  []echtzeit.Zeitfenster `json:"zeitfenster"`
	Geraete      []echtzeitGeraet       `json:"geraete"`
}

func runde2(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := math.Round(*p*100) / 100
	return &v
}

// fensterSchwelleKW: ab so viel gesichertem Überschuss zählt eine Viertelstunde
// zu einem Zeitfenster.
const fensterSchwelleKW = 0.5

func (h *EchtzeitHandler) uebersicht(ctx context.Context, eegID uuid.UUID) (echtzeitUebersicht, error) {
	e, err := h.dienst.Einstellungen(ctx, eegID)
	if err != nil {
		return echtzeitUebersicht{}, err
	}
	u := echtzeitUebersicht{Enabled: e.Enabled, Zustand: e.Zustand, Hinweis: e.Hinweis, BerechnetAm: e.BerechnetAm,
		Vorschau: []echtzeitPunkt{}, Zeitfenster: []echtzeit.Zeitfenster{}, Geraete: []echtzeitGeraet{}}
	if !e.Enabled {
		return u, nil
	}
	ps, err := h.dienst.Vorschau(ctx, eegID)
	if err != nil {
		return u, err
	}
	for _, p := range ps {
		u.Vorschau = append(u.Vorschau, echtzeitPunkt{p.Intervall, runde2(p.Erzeugung), runde2(p.Verbrauch), runde2(p.Mittel), runde2(p.Gesichert90), runde2(p.Gesichert99)})
	}
	u.Zeitfenster = echtzeit.Fenster(ps, fensterSchwelleKW)
	return u, nil
}

func geraetAntwort(g echtzeit.Geraet) echtzeitGeraet {
	return echtzeitGeraet{ID: g.ID, Name: g.Name, Pseudonym: g.Pseudonym, WunschKW: g.WunschKW, CreatedAt: g.CreatedAt,
		LetzterAbruf: g.LetzterAbruf, LetzteMeldung: g.LetzteMeldung}
}

// ---- Verwaltung ----

// GetAdmin handles GET /api/v1/eegs/{eegID}/echtzeit.
func (h *EchtzeitHandler) GetAdmin(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	u, err := h.uebersicht(r.Context(), eeg.ID)
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	}
	e, _ := h.dienst.Einstellungen(r.Context(), eeg.ID)
	u.Lat, u.Lon, u.Gemeinschaft = e.Lat, e.Lon, e.Gemeinschaft
	gs, err := h.dienst.Geraete(r.Context(), eeg.ID, nil)
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	}
	namen := map[uuid.UUID]string{}
	for _, g := range gs {
		a := geraetAntwort(g)
		if _, ok := namen[g.MemberID]; !ok {
			if m, err := h.memberRepo.GetByID(r.Context(), g.MemberID); err == nil && m != nil {
				namen[g.MemberID] = strings.TrimSpace(m.Name1 + " " + m.Name2)
			}
		}
		a.Mitglied = namen[g.MemberID]
		// Die Verwaltung sieht Zusagen, aber keine Live-Verbräuche einzelner Mitglieder.
		if u.Enabled {
			if s, err := h.dienst.SignalFuerGeraet(r.Context(), g); err == nil {
				s.Vorschau = nil
				a.Signal = &s
			}
		}
		u.Geraete = append(u.Geraete, a)
	}
	jsonOK(w, u)
}

// PutAdmin handles PUT /api/v1/eegs/{eegID}/echtzeit — {"enabled": bool, "lat": 48.2|null, "lon": 16.4|null}.
func (h *EchtzeitHandler) PutAdmin(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	var body struct {
		Enabled *bool    `json:"enabled"`
		Lat     *float64 `json:"lat"`
		Lon     *float64 `json:"lon"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Enabled == nil {
		jsonError(w, `invalid request body, expected {"enabled": true|false}`, http.StatusBadRequest)
		return
	}
	if (body.Lat == nil) != (body.Lon == nil) ||
		(body.Lat != nil && (math.IsNaN(*body.Lat) || math.Abs(*body.Lat) > 90 || math.IsNaN(*body.Lon) || math.Abs(*body.Lon) > 180)) {
		jsonError(w, "lat and lon must both be set or both be empty", http.StatusBadRequest)
		return
	}
	if body.Lat != nil {
		la, lo := math.Round(*body.Lat*100)/100, math.Round(*body.Lon*100)/100
		body.Lat, body.Lon = &la, &lo
	}
	if err := h.dienst.SetzeEinstellungen(r.Context(), eeg.ID, *body.Enabled, body.Lat, body.Lon); err != nil {
		jsonError(w, "save failed", http.StatusInternalServerError)
		return
	}
	if *body.Enabled {
		h.berechneImHintergrund(eeg.ID)
	}
	h.GetAdmin(w, r)
}

func (h *EchtzeitHandler) berechneImHintergrund(eegID uuid.UUID) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		_ = h.dienst.Berechne(ctx, eegID)
	}()
}

// PostBerechnen handles POST /api/v1/eegs/{eegID}/echtzeit/berechnen — rechnet sofort neu.
func (h *EchtzeitHandler) PostBerechnen(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	e, err := h.dienst.Einstellungen(r.Context(), eeg.ID)
	if err != nil || !e.Enabled {
		jsonError(w, "not enabled for this community", http.StatusConflict)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 50*time.Second)
	defer cancel()
	// Fehler stehen danach in zustand/hinweis.
	_ = h.dienst.Berechne(ctx, eeg.ID)
	h.GetAdmin(w, r)
}

// DeleteAdminGeraet handles DELETE /api/v1/eegs/{eegID}/echtzeit/geraete/{geraetID} — Zugang sperren.
func (h *EchtzeitHandler) DeleteAdminGeraet(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	h.sperre(w, r, eeg.ID, nil)
}

func (h *EchtzeitHandler) sperre(w http.ResponseWriter, r *http.Request, eegID uuid.UUID, memberID *uuid.UUID) {
	id, err := uuid.Parse(chi.URLParam(r, "geraetID"))
	if err != nil {
		jsonError(w, "not found", http.StatusNotFound)
		return
	}
	switch err := h.dienst.GeraetSperren(r.Context(), eegID, memberID, id); {
	case errors.Is(err, echtzeit.ErrNichtGefunden):
		jsonError(w, "not found", http.StatusNotFound)
	case err != nil:
		jsonError(w, "delete failed", http.StatusInternalServerError)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// ---- Portal ----

func (h *EchtzeitHandler) portal(w http.ResponseWriter, r *http.Request) (memberID, eegID uuid.UUID, ok bool) {
	memberID, eegID, ok = h.portalAuth(r)
	if !ok {
		jsonError(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	e, err := h.dienst.Einstellungen(r.Context(), eegID)
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return memberID, eegID, false
	}
	if !e.Enabled {
		jsonError(w, "not enabled for this community", http.StatusNotFound)
		return memberID, eegID, false
	}
	return memberID, eegID, true
}

// GetPortal handles GET /api/v1/public/portal/echtzeit (404, wenn die EEG die Funktion nicht nutzt).
func (h *EchtzeitHandler) GetPortal(w http.ResponseWriter, r *http.Request) {
	memberID, eegID, ok := h.portal(w, r)
	if !ok {
		return
	}
	u, err := h.uebersicht(r.Context(), eegID)
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	}
	e, _ := h.dienst.Einstellungen(r.Context(), eegID)
	u.Gemeinschaft, u.MQTT = e.Gemeinschaft, h.MQTTHinweis
	gs, err := h.dienst.Geraete(r.Context(), eegID, &memberID)
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	}
	for _, g := range gs {
		a := geraetAntwort(g)
		if s, err := h.dienst.SignalFuerGeraet(r.Context(), g); err == nil {
			a.Signal = &s
		}
		u.Geraete = append(u.Geraete, a)
	}
	w.Header().Set("Cache-Control", "no-store")
	jsonOK(w, u)
}

// PostPortalGeraet handles POST /api/v1/public/portal/echtzeit/geraete —
// {"name": "...", "wunsch_kw": 2} → {"geraet": {...}, "token": "ezt_…"} (Token nur dieses eine Mal).
func (h *EchtzeitHandler) PostPortalGeraet(w http.ResponseWriter, r *http.Request) {
	memberID, eegID, ok := h.portal(w, r)
	if !ok {
		return
	}
	if h.limit != nil && !h.limit.Allow(memberID.String()) {
		jsonError(w, "too many requests", http.StatusTooManyRequests)
		return
	}
	if m, err := h.memberRepo.GetByID(r.Context(), memberID); err != nil || m == nil || m.Status == "INACTIVE" {
		jsonError(w, "not available", http.StatusForbidden)
		return
	}
	var body struct {
		Name     string  `json:"name"`
		WunschKW float64 `json:"wunsch_kw"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid request body", http.StatusBadRequest)
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" || len([]rune(body.Name)) > 60 || strings.ContainsAny(body.Name, "<>\"\r\n\t") {
		jsonError(w, "name: 1 bis 60 Zeichen", http.StatusBadRequest)
		return
	}
	if math.IsNaN(body.WunschKW) || body.WunschKW < 0.1 || body.WunschKW > 100 {
		jsonError(w, "wunsch_kw: 0,1 bis 100", http.StatusBadRequest)
		return
	}
	g, token, err := h.dienst.GeraetAnlegen(r.Context(), eegID, memberID, body.Name, math.Round(body.WunschKW*100)/100)
	switch {
	case errors.Is(err, echtzeit.ErrZuVieleGeraete):
		jsonError(w, "Höchstens 5 Geräte je Mitglied", http.StatusConflict)
		return
	case err != nil:
		jsonError(w, "save failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusCreated)
	jsonOK(w, map[string]any{"geraet": geraetAntwort(g), "token": token})
}

// DeletePortalGeraet handles DELETE /api/v1/public/portal/echtzeit/geraete/{geraetID}.
func (h *EchtzeitHandler) DeletePortalGeraet(w http.ResponseWriter, r *http.Request) {
	memberID, eegID, ok := h.portal(w, r)
	if !ok {
		return
	}
	h.sperre(w, r, eegID, &memberID)
}

// ---- Geräte ----

func bearer(r *http.Request) string {
	a := r.Header.Get("Authorization")
	if len(a) > 7 && strings.EqualFold(a[:7], "Bearer ") {
		return strings.TrimSpace(a[7:])
	}
	return ""
}

// GetSignal handles GET /api/v1/public/echtzeit/signal. Ohne gültiges Token 401.
func (h *EchtzeitHandler) GetSignal(w http.ResponseWriter, r *http.Request) {
	token := bearer(r)
	if token == "" {
		jsonError(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if h.GeraeteLimit != nil && !h.GeraeteLimit.Allow(echtzeit.TokenHash(token)) {
		jsonError(w, "too many requests", http.StatusTooManyRequests)
		return
	}
	if h.GeraeteLimit != nil && !h.GeraeteLimit.Allow(echtzeit.TokenHash(token)) {
		jsonError(w, "too many requests", http.StatusTooManyRequests)
		return
	}
	s, err := h.dienst.SignalPerToken(r.Context(), token)
	switch {
	case errors.Is(err, echtzeit.ErrNichtGefunden):
		jsonError(w, "unauthorized", http.StatusUnauthorized)
		return
	case err != nil:
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	jsonOK(w, s)
}

// PostLive handles POST /api/v1/public/echtzeit/live — {"e_wh": -142} oder {"p_w": 850}.
func (h *EchtzeitHandler) PostLive(w http.ResponseWriter, r *http.Request) {
	token := bearer(r)
	if token == "" {
		jsonError(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if h.GeraeteLimit != nil && !h.GeraeteLimit.Allow(echtzeit.TokenHash(token)) {
		jsonError(w, "too many requests", http.StatusTooManyRequests)
		return
	}
	if h.GeraeteLimit != nil && !h.GeraeteLimit.Allow(echtzeit.TokenHash(token)) {
		jsonError(w, "too many requests", http.StatusTooManyRequests)
		return
	}
	g, err := h.dienst.GeraetPerToken(r.Context(), token)
	if err != nil {
		jsonError(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var m echtzeit.Meldung
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&m); err != nil {
		jsonError(w, "invalid request body", http.StatusBadRequest)
		return
	}
	switch err := h.dienst.Melde(r.Context(), g, m); {
	case errors.Is(err, echtzeit.ErrMeldung):
		jsonError(w, err.Error(), http.StatusBadRequest)
	case err != nil:
		jsonError(w, "save failed", http.StatusInternalServerError)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
