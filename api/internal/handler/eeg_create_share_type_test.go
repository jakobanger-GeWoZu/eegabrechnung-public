package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/lutzerb/eegabrechnung/internal/auth"
	"github.com/lutzerb/eegabrechnung/internal/db"
	"github.com/lutzerb/eegabrechnung/internal/repository"
)

// Anlegen einer EEG: lokal/regional ist Pflicht und landet in eegs.eda_share_type;
// daraus ergibt sich der ECType für EDA-Meldungen (ResolveShareType).
// Needs a scratch PostgreSQL (migrations are applied): TEST_DATABASE_URL=postgres://…
func TestCreateEEGShareType(t *testing.T) {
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

	org := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO organizations (id, name, slug, portal_base_url) VALUES ($1, $2, $2, '')`, org, org.String()); err != nil {
		t.Fatal(err)
	}
	eegRepo := repository.NewEEGRepository(pool, nil)
	h := NewEEGHandler(eegRepo, nil, nil, nil, nil)

	create := func(body string) (int, map[string]any) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/eegs", strings.NewReader(body))
		req = req.WithContext(auth.ContextWithClaims(req.Context(), &auth.Claims{OrganizationID: org, Role: "admin"}))
		rec := httptest.NewRecorder()
		h.CreateEEG(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	gid := func() string { return "AT" + strings.ToUpper(strings.ReplaceAll(uuid.NewString(), "-", ""))[:31] }

	cases := []struct {
		name, typ, shareType string
		wantCode             int
		wantECType           string
	}{
		{"lokale EEG", "EEG", "RC_L", http.StatusCreated, "RC_L"},
		{"regionale EEG", "EEG", "RC_R", http.StatusCreated, "RC_R"},
		{"EEG ohne Angabe", "EEG", "", http.StatusBadRequest, ""},
		{"Typ leer = EEG, ohne Angabe", "", "", http.StatusBadRequest, ""},
		{"EEG mit GC", "EEG", "GC", http.StatusBadRequest, ""},
		{"GEA", "GEA", "", http.StatusCreated, "GC"},
		{"GEA mit RC_L", "GEA", "RC_L", http.StatusBadRequest, ""},
		{"BEG", "BEG", "", http.StatusCreated, "CC"},
	}
	for _, c := range cases {
		body, _ := json.Marshal(map[string]string{
			"name": c.name, "gemeinschaft_typ": c.typ, "eda_share_type": c.shareType,
			"gemeinschaft_id": gid(), "netzbetreiber": "Testnetz",
		})
		code, out := create(string(body))
		if code != c.wantCode {
			t.Errorf("%s: status %d, want %d (%v)", c.name, code, c.wantCode, out)
			continue
		}
		if code != http.StatusCreated {
			continue
		}
		id := uuid.MustParse(out["id"].(string))
		eeg, err := eegRepo.GetByID(ctx, id, org)
		if err != nil {
			t.Fatal(err)
		}
		if got := eegRepo.ResolveShareType(ctx, eeg); got != c.wantECType {
			t.Errorf("%s: ECType %q, want %q", c.name, got, c.wantECType)
		}
	}

	// Alt-EEG ohne gespeicherten Wert bleibt wie bisher regional (nichts geht kaputt).
	old := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO eegs (id, organization_id, gemeinschaft_id, netzbetreiber, name) VALUES ($1,$2,$3,'NB','alt')`,
		old, org, old.String()); err != nil {
		t.Fatal(err)
	}
	eeg, err := eegRepo.GetByID(ctx, old, org)
	if err != nil {
		t.Fatal(err)
	}
	if got := eegRepo.ResolveShareType(ctx, eeg); got != "RC_R" {
		t.Errorf("Alt-EEG: ECType %q, want RC_R", got)
	}
}
