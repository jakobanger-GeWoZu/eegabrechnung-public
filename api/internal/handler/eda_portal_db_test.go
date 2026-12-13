package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lutzerb/eegabrechnung/internal/auth"
	"github.com/lutzerb/eegabrechnung/internal/db"
	"github.com/lutzerb/eegabrechnung/internal/edaportal"
	"github.com/lutzerb/eegabrechnung/internal/repository"
)

// Schein-Portal für die Handler-Tests: Anmeldung, Gemeinschaftsliste, Stammdaten und
// eine leere Nachrichtenliste.
type portalFuerHandler struct {
	portalID, rc, ecid string
	zaehlpunkte        []map[string]any
}

func (p *portalFuerHandler) server(t *testing.T) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/login", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["password"] != "geheim" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"token": "tok1", "exp": 1, "user": map[string]any{}})
	})
	mux.HandleFunc("GET /api/pwa/energycommunities", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{
			{"id": p.portalID, "name": p.rc, "energy_community_id": p.rc, "ecid": p.ecid},
		}})
	})
	mux.HandleFunc("GET /api/pwa/energycommunities/{id}", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"name": p.rc, "meterpoints": p.zaehlpunkte})
	})
	mux.HandleFunc("GET /api/pwa/processMonitor/energycommunities/{id}/messagesIn", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}, "meta": map[string]any{"last_page": 1, "total": 0}})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

type edaPortalTest struct {
	pool                 *pgxpool.Pool
	router               chi.Router
	orgA, orgB           uuid.UUID
	eegA, eegB           uuid.UUID
	admin, user, fremder uuid.UUID
	repo                 *repository.EDAPortalRepository
	portal               *portalFuerHandler
	dienst               *edaportal.Dienst
	participRepo         *repository.ParticipationRepository
	meterPointRepo       *repository.MeterPointRepository
	encKey               []byte
	zpA, zpB, zpDoppelt  string
}

func zufallsZP(t *testing.T) string {
	return fmt.Sprintf("AT0020000000000000000%012d", rand.Int63n(1e12))
}

func edaPortalAufbau(t *testing.T) *edaPortalTest {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	et := &edaPortalTest{pool: pool, orgA: uuid.New(), orgB: uuid.New(), eegA: uuid.New(), eegB: uuid.New(),
		admin: uuid.New(), user: uuid.New(), fremder: uuid.New(), encKey: make([]byte, 32)}
	for _, o := range []uuid.UUID{et.orgA, et.orgB} {
		if _, err := pool.Exec(ctx, `INSERT INTO organizations (id, name, slug, portal_base_url) VALUES ($1, $2, $2, '')`, o, o.String()); err != nil {
			t.Fatal(err)
		}
	}
	for _, e := range []struct{ id, org uuid.UUID }{{et.eegA, et.orgA}, {et.eegB, et.orgB}} {
		if _, err := pool.Exec(ctx, `INSERT INTO eegs (id, organization_id, gemeinschaft_id, netzbetreiber, name) VALUES ($1,$2,$3,'NB','x')`, e.id, e.org, e.id.String()); err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range []struct {
		id   uuid.UUID
		role string
	}{{et.admin, "admin"}, {et.user, "user"}, {et.fremder, "user"}} {
		if _, err := pool.Exec(ctx, `INSERT INTO users (id, organization_id, email, password_hash, name, role) VALUES ($1,$2,$3,'x','x',$4)`,
			u.id, et.orgA, u.id.String(), u.role); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_eeg_assignments (user_id, eeg_id) VALUES ($1,$2)`, et.user, et.eegA); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Exec(ctx, `DELETE FROM users WHERE organization_id = ANY($1)`, []uuid.UUID{et.orgA, et.orgB})
		pool.Exec(ctx, `DELETE FROM eegs WHERE organization_id = ANY($1)`, []uuid.UUID{et.orgA, et.orgB})
		pool.Exec(ctx, `DELETE FROM organizations WHERE id = ANY($1)`, []uuid.UUID{et.orgA, et.orgB})
		pool.Close()
	})

	rc := fmt.Sprintf("RC%06d", rand.Intn(1e6))
	et.zpA, et.zpB, et.zpDoppelt = zufallsZP(t), zufallsZP(t), zufallsZP(t)
	et.portal = &portalFuerHandler{portalID: "Portal" + strings.ReplaceAll(uuid.NewString(), "-", "")[:10], rc: rc,
		ecid: "AT00200000000" + rc + "000000001289",
		zaehlpunkte: []map[string]any{
			// 60 %, mit Verlauf 100 → 60
			{"name": et.zpA, "isGenerator": false, "ecState": "accepted",
				"participant": map[string]any{"firstName": "Anna", "lastName": "Alt"},
				"history": []map[string]any{
					{"dateFrom": "2026-05-01", "dateTo": "2026-07-31", "participationFactor": 100},
					{"dateFrom": "2026-08-01", "dateTo": "9999-12-31", "participationFactor": 60}}},
			// noch nicht angemeldet
			{"name": et.zpB, "isGenerator": true, "ecState": "requested",
				"participant": map[string]any{"firstName": "Anna", "lastName": "Alt"}},
			// derselbe Zählpunkt bei zwei Teilnehmern aktiv
			{"name": et.zpDoppelt, "isGenerator": false, "ecState": "accepted",
				"participant": map[string]any{"firstName": "Bernd", "lastName": "Neu"},
				"history":     []map[string]any{{"dateFrom": "2026-05-01", "dateTo": "9999-12-31", "participationFactor": 100}}},
			{"name": et.zpDoppelt, "isGenerator": false, "ecState": "accepted",
				"participant": map[string]any{"firstName": "Clara", "lastName": "Doppel"},
				"history":     []map[string]any{{"dateFrom": "2026-06-01", "dateTo": "9999-12-31", "participationFactor": 100}}},
		}}
	srv := et.portal.server(t)

	eegRepo := repository.NewEEGRepository(pool, et.encKey)
	et.meterPointRepo = repository.NewMeterPointRepository(pool)
	et.participRepo = repository.NewParticipationRepository(pool)
	et.repo = repository.NewEDAPortalRepository(pool, et.encKey)
	et.dienst = &edaportal.Dienst{
		Speicher: et.repo,
		EEG:      eegRepo.GetByIDInternal,
		NeuerClient: func(email, pw string) *edaportal.Client {
			c := edaportal.NewClient(email, pw)
			c.LoginBasis, c.APIBasis, c.Pause, c.Wartezeiten = srv.URL, srv.URL, 0, nil
			c.HTTP = edaportal.NeuerHTTPClient()
			return c
		},
	}
	h := NewEDAPortalHandler(et.repo, eegRepo, et.meterPointRepo, et.dienst)
	r := chi.NewRouter()
	r.Get("/eegs/{eegID}/eda-portal", h.Get)
	r.Put("/eegs/{eegID}/eda-portal", h.Put)
	r.Delete("/eegs/{eegID}/eda-portal", h.Delete)
	r.Post("/eegs/{eegID}/eda-portal/abrufe", h.StarteAbruf)
	et.router = r
	return et
}

// aufruf schickt eine Anfrage als Benutzer (Rolle admin/user) der Organisation org.
func (et *edaPortalTest) aufruf(t *testing.T, user uuid.UUID, rolle string, org uuid.UUID, methode, pfad, body string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(methode, pfad, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
		req.ContentLength = int64(len(body))
	}
	cl := &auth.Claims{OrganizationID: org, Role: rolle}
	cl.Subject = user.String()
	req = req.WithContext(auth.ContextWithClaims(req.Context(), cl))
	rec := httptest.NewRecorder()
	et.router.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

// Rechte: Lesen für alle mit Zugriff auf die EEG, Ändern nur Admins, fremde Organisation
// und nicht zugewiesene Benutzer sehen nichts. Abruf ohne Zugang 409, laufender Abruf 409,
// unlesbares Passwort liefert den Zugang mit Hinweis.
func TestEDAPortalHandlerRechte(t *testing.T) {
	et := edaPortalAufbau(t)
	ctx := context.Background()
	pfad := "/eegs/" + et.eegA.String() + "/eda-portal"
	for _, c := range []struct {
		name  string
		user  uuid.UUID
		rolle string
		org   uuid.UUID
		want  int
	}{
		{"Admin", et.admin, "admin", et.orgA, 200},
		{"zugewiesener Benutzer", et.user, "user", et.orgA, 200},
		{"nicht zugewiesen", et.fremder, "user", et.orgA, 404},
		{"Admin fremder Organisation", et.admin, "admin", et.orgB, 404},
	} {
		if rec, _ := et.aufruf(t, c.user, c.rolle, c.org, "GET", pfad, ""); rec.Code != c.want {
			t.Errorf("GET %s: %d, erwartet %d (%s)", c.name, rec.Code, c.want, rec.Body.String())
		}
	}
	// Abruf ohne eingerichteten Zugang: 409.
	if rec, _ := et.aufruf(t, et.user, "user", et.orgA, "POST", pfad+"/abrufe", ""); rec.Code != http.StatusConflict {
		t.Errorf("Abruf ohne Zugang: %d", rec.Code)
	}
	body := `{"aktiv": true, "email": "konto@beispiel.at", "passwort": "geheim", "auto_abruf": false}`
	if rec, _ := et.aufruf(t, et.user, "user", et.orgA, "PUT", pfad, body); rec.Code != http.StatusForbidden {
		t.Errorf("PUT als Benutzer: %d, erwartet 403", rec.Code)
	}
	if rec, _ := et.aufruf(t, et.admin, "admin", et.orgB, "PUT", pfad, body); rec.Code != http.StatusNotFound {
		t.Errorf("PUT fremde Organisation: %d, erwartet 404", rec.Code)
	}
	rec, out := et.aufruf(t, et.admin, "admin", et.orgA, "PUT", pfad, body)
	if rec.Code != 200 {
		t.Fatalf("PUT als Admin: %d %s", rec.Code, rec.Body.String())
	}
	if z := out["zugang"].(map[string]any); z["eingerichtet"] != true || z["passwort_gesetzt"] != true || strings.Contains(rec.Body.String(), "geheim") {
		t.Fatalf("Zugang nach PUT: %v", out["zugang"])
	}
	// Läuft schon ein Abruf: 409.
	if _, err := et.pool.Exec(ctx, `INSERT INTO eda_portal_abrufe (eeg_id, von, bis) VALUES ($1, '2026-01-01', '2026-12-11')`, et.eegA); err != nil {
		t.Fatal(err)
	}
	if rec, _ := et.aufruf(t, et.user, "user", et.orgA, "POST", pfad+"/abrufe", ""); rec.Code != http.StatusConflict {
		t.Errorf("Abruf läuft schon: %d", rec.Code)
	}
	if _, err := et.pool.Exec(ctx, `DELETE FROM eda_portal_abrufe WHERE eeg_id = $1`, et.eegA); err != nil {
		t.Fatal(err)
	}

	// Passwort mit anderem Schlüssel gespeichert: GET 200 mit Hinweis, Abruf 409.
	anderer := make([]byte, 32)
	anderer[0] = 7
	pw := "geheim"
	if err := repository.NewEDAPortalRepository(et.pool, anderer).SpeichereZugang(ctx, et.eegA, et.admin, repository.EDAPortalZugangAenderung{Passwort: &pw}); err != nil {
		t.Fatal(err)
	}
	rec, out = et.aufruf(t, et.user, "user", et.orgA, "GET", pfad, "")
	if rec.Code != 200 {
		t.Fatalf("GET mit unlesbarem Passwort: %d %s", rec.Code, rec.Body.String())
	}
	if z := out["zugang"].(map[string]any); z["passwort_unlesbar"] != true || z["passwort_gesetzt"] != false {
		t.Fatalf("Zugang: %v", z)
	}
	rec, out = et.aufruf(t, et.user, "user", et.orgA, "POST", pfad+"/abrufe", "")
	if rec.Code != http.StatusConflict || !strings.Contains(fmt.Sprint(out["error"]), "neu eingeben") {
		t.Errorf("Abruf mit unlesbarem Passwort: %d %v", rec.Code, out)
	}
	// Löschen nur Admins.
	if rec, _ := et.aufruf(t, et.user, "user", et.orgA, "DELETE", pfad, ""); rec.Code != http.StatusForbidden {
		t.Errorf("DELETE als Benutzer: %d", rec.Code)
	}
	if rec, _ := et.aufruf(t, et.admin, "admin", et.orgA, "DELETE", pfad, ""); rec.Code != http.StatusNoContent {
		t.Errorf("DELETE als Admin: %d", rec.Code)
	}
}
