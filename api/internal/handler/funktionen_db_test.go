package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/lutzerb/eegabrechnung/internal/auth"
	"github.com/lutzerb/eegabrechnung/internal/db"
	"github.com/lutzerb/eegabrechnung/internal/repository"
)

// Needs a scratch PostgreSQL (migrations are applied): TEST_DATABASE_URL=postgres://…
func TestPutFunktionRechteUndSperren(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	org, eeg, user := uuid.New(), uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO organizations (id, name, slug, portal_base_url) VALUES ($1, $2, $2, '')`, org, org.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO eegs (id, organization_id, gemeinschaft_id, netzbetreiber, name) VALUES ($1,$2,$3,'NB','x')`, eeg, org, eeg.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, organization_id, email, password_hash, name, role) VALUES ($1,$2,$3,'x','x','user')`, user, org, user.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_eeg_assignments (user_id, eeg_id) VALUES ($1,$2)`, user, eeg); err != nil {
		t.Fatal(err)
	}

	h := NewEEGHandler(repository.NewEEGRepository(pool, make([]byte, 32)), nil, nil, nil, nil)
	call := func(method, role, body string) (*httptest.ResponseRecorder, funktionenAntwort) {
		req := httptest.NewRequest(method, "/api/v1/eegs/"+eeg.String()+"/funktionen", bytes.NewBufferString(body))
		rc := chi.NewRouteContext()
		rc.URLParams.Add("eegID", eeg.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rc))
		cl := &auth.Claims{OrganizationID: org, Role: role}
		cl.Subject = user.String()
		req = req.WithContext(auth.ContextWithClaims(req.Context(), cl))
		rec := httptest.NewRecorder()
		if method == "PUT" {
			h.PutFunktion(rec, req)
		} else {
			h.GetFunktionen(rec, req)
		}
		var a funktionenAntwort
		_ = json.Unmarshal(rec.Body.Bytes(), &a)
		return rec, a
	}

	// Normale Benutzer sehen die Schalter, dürfen aber keinen ändern.
	rec, a := call("GET", "user", "")
	if rec.Code != 200 || a.DarfAendern {
		t.Fatalf("GET als Benutzer: %d darf_aendern=%v", rec.Code, a.DarfAendern)
	}
	for _, key := range []string{"werbepraemien", "zusatzzaehler", "buchhaltung", "beitritte"} {
		if rec, _ := call("PUT", "user", `{"key":"`+key+`","aktiv":true}`); rec.Code != http.StatusForbidden {
			t.Errorf("PUT %s als Benutzer: got %d, want 403", key, rec.Code)
		}
	}
	var referral bool
	if err := pool.QueryRow(ctx, `SELECT referral_enabled FROM eegs WHERE id=$1`, eeg).Scan(&referral); err != nil || referral {
		t.Fatalf("referral_enabled darf sich nicht geändert haben (err=%v, wert=%v)", err, referral)
	}
	if rec, a := call("PUT", "admin", `{"key":"werbepraemien","aktiv":true}`); rec.Code != 200 || !funktionAus(t, a.Funktionen, "werbepraemien").Aktiv || !a.DarfAendern {
		t.Errorf("PUT werbepraemien als Admin: %d %+v", rec.Code, a)
	}

	// Beitrittsantrag in Bearbeitung sperrt das Ausschalten.
	if _, err := pool.Exec(ctx, `INSERT INTO onboarding_requests (eeg_id, status) VALUES ($1, 'eda_sent')`, eeg); err != nil {
		t.Fatal(err)
	}
	if rec, _ := call("PUT", "admin", `{"key":"beitritte","aktiv":false}`); rec.Code != http.StatusConflict {
		t.Errorf("beitritte mit offenem Antrag: got %d, want 409", rec.Code)
	}
	if _, err := pool.Exec(ctx, `UPDATE onboarding_requests SET status='active' WHERE eeg_id=$1`, eeg); err != nil {
		t.Fatal(err)
	}
	if rec, _ := call("PUT", "admin", `{"key":"beitritte","aktiv":false}`); rec.Code != 200 {
		t.Errorf("beitritte ohne offenen Antrag: got %d, want 200", rec.Code)
	}

	// Laufender EDA-Prozess sperrt EDA, auch ohne Zugangsdaten.
	if rec, _ := call("PUT", "admin", `{"key":"eda","aktiv":true}`); rec.Code != 200 {
		t.Fatalf("eda einschalten: %d", rec.Code)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO eda_processes (eeg_id, process_type, status, zaehlpunkt) VALUES ($1,'EC_REQ_ONL','sent','AT0000000000000000000000000000001')`, eeg); err != nil {
		t.Fatal(err)
	}
	rec, a = call("PUT", "admin", `{"key":"eda","aktiv":false}`)
	if rec.Code != http.StatusConflict {
		t.Errorf("eda mit offenem Prozess: got %d, want 409", rec.Code)
	}
	if _, a = call("GET", "admin", ""); !funktionAus(t, a.Funktionen, "eda").Gesperrt {
		t.Error("eda mit offenem Prozess muss gesperrt angezeigt werden")
	}
	if _, err := pool.Exec(ctx, `UPDATE eda_processes SET status='completed' WHERE eeg_id=$1`, eeg); err != nil {
		t.Fatal(err)
	}
	if rec, _ := call("PUT", "admin", `{"key":"eda","aktiv":false}`); rec.Code != 200 {
		t.Errorf("eda ohne offenen Prozess: got %d, want 200", rec.Code)
	}

	// Das große Einstellungsformular schickt extra_meters_enabled nicht mehr mit; fehlt das
	// Feld, bleibt der Schalter unverändert.
	if _, err := pool.Exec(ctx, `UPDATE eegs SET extra_meters_enabled = true WHERE id=$1`, eeg); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("PUT", "/api/v1/eegs/"+eeg.String(), bytes.NewBufferString(`{"name":"x","netzbetreiber":"NB"}`))
	rc := chi.NewRouteContext()
	rc.URLParams.Add("eegID", eeg.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rc))
	req = req.WithContext(auth.ContextWithClaims(req.Context(), &auth.Claims{OrganizationID: org, Role: "admin"}))
	rec = httptest.NewRecorder()
	h.UpdateEEG(rec, req)
	if rec.Code != 200 {
		t.Fatalf("UpdateEEG: %d %s", rec.Code, rec.Body.String())
	}
	var zusatz bool
	if err := pool.QueryRow(ctx, `SELECT extra_meters_enabled FROM eegs WHERE id=$1`, eeg).Scan(&zusatz); err != nil || !zusatz {
		t.Errorf("extra_meters_enabled nach Speichern ohne Feld: %v (err=%v), want true", zusatz, err)
	}
}
