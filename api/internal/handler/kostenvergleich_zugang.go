package handler

// Zugang zum E-Control-Tarifkalkulator je Organisation. Jeder Betreiber braucht einen
// eigenen Zugang (Nutzungsbedingungen: keine Weitergabe der Zugangsdaten), deshalb
// trägt ihn die Verwaltung in Einstellungen › Kostenvergleich ein; gespeichert
// verschlüsselt mit CREDENTIAL_ENCRYPTION_KEY, das Passwort geht nie zurück an den
// Browser. Ohne eigenen Zugang gelten ECONTROL_RC_URL/_USER/_PASSWORD am Server.
//
// Jeder Aufruf der Schnittstelle wird je Organisation und Monat gezählt
// (kostenvergleich_econtrol_abrufe), für die quartalsweise Meldung an E-Control.

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/lutzerb/eegabrechnung/internal/crypto"
	"github.com/lutzerb/eegabrechnung/internal/econtrol"
	"github.com/lutzerb/eegabrechnung/internal/repository"
)

func standardClient(cfg econtrol.Config, zaehler func(context.Context)) TarifkalkulatorClient {
	c := econtrol.NewFromConfig(cfg)
	c.Zaehler = zaehler
	return c
}

func umgebungURL(u string) string {
	if u == "produktiv" {
		return econtrol.URLProduktiv
	}
	return econtrol.URLTest
}

// kvZugangInfo beschreibt den wirksamen Zugang, ohne Passwort.
type kvZugangInfo struct {
	Konfiguriert    bool       `json:"konfiguriert"`
	Quelle          string     `json:"quelle"`   // "einstellungen" | "server" | ""
	Umgebung        string     `json:"umgebung"` // "test" | "produktiv" | "" (Server: aus der URL)
	Benutzer        string     `json:"benutzer"`
	PasswortGesetzt bool       `json:"passwort_gesetzt"`
	Geaendert       *time.Time `json:"geaendert_am,omitempty"`
	ServerZugang    bool       `json:"server_zugang"` // ECONTROL_RC_* am Server gesetzt (Ersatz)
}

func (h *KostenvergleichHandler) zugangInfo(ctx context.Context, orgID uuid.UUID) (kvZugangInfo, error) {
	info := kvZugangInfo{ServerZugang: h.envZugang != nil}
	z, err := h.repo.GetEControlZugang(ctx, orgID)
	if err != nil {
		return info, err
	}
	if z != nil {
		info.Konfiguriert, info.Quelle, info.Umgebung, info.Benutzer, info.PasswortGesetzt = true, "einstellungen", z.Umgebung, z.Benutzer, true
		t := z.UpdatedAt
		info.Geaendert = &t
		return info, nil
	}
	if h.envZugang != nil {
		info.Konfiguriert, info.Quelle, info.Benutzer, info.PasswortGesetzt = true, "server", h.envZugang.User, true
		info.Umgebung = "produktiv"
		if strings.Contains(h.envZugang.Base, "api-dev.") {
			info.Umgebung = "test"
		}
	}
	return info, nil
}

// clientFuer liefert den Client der Organisation, nil wenn kein Zugang eingerichtet ist.
func (h *KostenvergleichHandler) clientFuer(ctx context.Context, orgID uuid.UUID) (TarifkalkulatorClient, error) {
	var cfg econtrol.Config
	z, err := h.repo.GetEControlZugang(ctx, orgID)
	switch {
	case err != nil:
		return nil, err
	case z != nil:
		pass, err := crypto.Decrypt(h.encKey, z.PasswortEnc)
		if err != nil {
			return nil, errors.New("E-Control-Passwort nicht lesbar (CREDENTIAL_ENCRYPTION_KEY geändert?)")
		}
		cfg = econtrol.Config{Base: umgebungURL(z.Umgebung), User: z.Benutzer, Pass: pass}
	case h.envZugang != nil:
		cfg = *h.envZugang
	default:
		return nil, nil
	}
	zaehler := func(ctx context.Context) {
		if err := h.repo.ZaehleEControlAbruf(context.WithoutCancel(ctx), orgID, time.Now().In(viennaLoc).Format("2006-01")); err != nil {
			slog.Warn("kostenvergleich: e-control abruf zählen", "error", err)
		}
	}
	return h.neuerClient(cfg, zaehler), nil
}

// ecBereit liefert den Client oder schreibt 503.
func (h *KostenvergleichHandler) ecBereit(w http.ResponseWriter, ctx context.Context, orgID uuid.UUID) (TarifkalkulatorClient, bool) {
	ec, err := h.clientFuer(ctx, orgID)
	if err != nil {
		slog.Error("kostenvergleich: e-control zugang", "error", err)
		jsonError(w, err.Error(), http.StatusServiceUnavailable)
		return nil, false
	}
	if ec == nil || !ec.Konfiguriert() {
		jsonError(w, "E-Control-Tarifkalkulator ist nicht eingerichtet (Einstellungen › Kostenvergleich › Zugang)", http.StatusServiceUnavailable)
		return nil, false
	}
	return ec, true
}

// GetEControlZugang: GET /eegs/{eegID}/kostenvergleich/econtrol-zugang (nur Admins).
func (h *KostenvergleichHandler) GetEControlZugang(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireAdminEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	info, err := h.zugangInfo(r.Context(), eeg.OrganizationID)
	if err != nil {
		jsonError(w, "query error", http.StatusInternalServerError)
		return
	}
	writeKV(w, info)
}

// PutEControlZugang: PUT /eegs/{eegID}/kostenvergleich/econtrol-zugang (nur Admins).
// Body {umgebung: "test"|"produktiv", benutzer, passwort}; passwort leer = unverändert.
// Gilt für die ganze Organisation.
func (h *KostenvergleichHandler) PutEControlZugang(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireAdminEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	var body struct {
		Umgebung string `json:"umgebung"`
		Benutzer string `json:"benutzer"`
		Passwort string `json:"passwort"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		jsonError(w, "invalid request body", http.StatusBadRequest)
		return
	}
	body.Benutzer = strings.TrimSpace(body.Benutzer)
	if body.Umgebung != "test" && body.Umgebung != "produktiv" {
		jsonError(w, "umgebung: test oder produktiv", http.StatusBadRequest)
		return
	}
	if body.Benutzer == "" || utf8.RuneCountInString(body.Benutzer) > 100 || strings.ContainsAny(body.Benutzer, ":\r\n") {
		jsonError(w, "Benutzer: 1 bis 100 Zeichen, ohne Doppelpunkt", http.StatusBadRequest)
		return
	}
	if utf8.RuneCountInString(body.Passwort) > 200 || strings.ContainsAny(body.Passwort, "\r\n") {
		jsonError(w, "Passwort: höchstens 200 Zeichen", http.StatusBadRequest)
		return
	}
	enc := ""
	if body.Passwort != "" {
		var err error
		if enc, err = crypto.Encrypt(h.encKey, body.Passwort); err != nil {
			jsonError(w, "encrypt error", http.StatusInternalServerError)
			return
		}
	}
	if err := h.repo.SetEControlZugang(r.Context(), eeg.OrganizationID, body.Umgebung, body.Benutzer, enc); err != nil {
		if errors.Is(err, repository.ErrKVKeinPasswort) {
			jsonError(w, "Passwort fehlt", http.StatusBadRequest)
			return
		}
		jsonError(w, "failed to save", http.StatusInternalServerError)
		return
	}
	slog.Info("kostenvergleich: e-control-zugang gespeichert", "org", eeg.OrganizationID, "umgebung", body.Umgebung)
	h.GetEControlZugang(w, r)
}

// DeleteEControlZugang: DELETE /eegs/{eegID}/kostenvergleich/econtrol-zugang (nur Admins).
// Danach gilt wieder der Zugang am Server (falls gesetzt).
func (h *KostenvergleichHandler) DeleteEControlZugang(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireAdminEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	if err := h.repo.DeleteEControlZugang(r.Context(), eeg.OrganizationID); err != nil {
		jsonError(w, "failed to delete", http.StatusInternalServerError)
		return
	}
	h.GetEControlZugang(w, r)
}

// PruefeEControlZugang: POST /eegs/{eegID}/kostenvergleich/econtrol-zugang/pruefen
// (nur Admins). Ein Abruf der Netzbetreiber für eine PLZ (Body {plz}, Standard 1010).
func (h *KostenvergleichHandler) PruefeEControlZugang(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireAdminEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	var body struct {
		PLZ string `json:"plz"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body)
	plz := 1010
	if p := strings.TrimSpace(body.PLZ); len(p) == 4 {
		if n, err := parsePLZ(p); err == nil {
			plz = n
		}
	}
	ec, ok := h.ecBereit(w, r.Context(), eeg.OrganizationID)
	if !ok {
		return
	}
	ops, err := ec.GridOperators(r.Context(), plz)
	if err != nil {
		ecFehler(w, http.StatusBadGateway, err)
		return
	}
	namen := make([]string, 0, len(ops))
	for _, o := range ops {
		namen = append(namen, o.Name)
	}
	writeKV(w, map[string]any{"ok": true, "plz": plz, "netzbetreiber": namen, "testumgebung": ec.Testumgebung()})
}

func parsePLZ(s string) (int, error) {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, errors.New("plz")
		}
		n = n*10 + int(c-'0')
	}
	return n, nil
}
