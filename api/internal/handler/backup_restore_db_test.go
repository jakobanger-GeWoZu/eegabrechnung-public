package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/lutzerb/eegabrechnung/internal/auth"
	"github.com/lutzerb/eegabrechnung/internal/db"
	"github.com/lutzerb/eegabrechnung/internal/domain"
	"github.com/lutzerb/eegabrechnung/internal/repository"
)

// Restores manipulated backup files into one EEG of an organization and checks that a second EEG of
// the same organization stays untouched. Needs a scratch PostgreSQL: TEST_DATABASE_URL=postgres://…
func TestRestoreManipulatedBackup(t *testing.T) {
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

	org, target, victim := uuid.New(), uuid.New(), uuid.New()
	victimMember := uuid.New()
	mustExec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO organizations (id, name, slug, portal_base_url) VALUES ($1,$2,$2,'')`, org, org.String())
	for _, e := range []uuid.UUID{target, victim} {
		mustExec(`INSERT INTO eegs (id, organization_id, gemeinschaft_id, netzbetreiber, name) VALUES ($1,$2,$3,'NB','x')`, e, org, e.String())
	}
	mustExec(`INSERT INTO members (id, eeg_id, mitglieds_nr, name1, email) VALUES ($1,$2,'V1','Opfer','')`, victimMember, victim)

	repo := repository.NewEEGRepository(pool, make([]byte, 32))
	h := NewBackupHandler(pool, repo, nil, nil, nil, nil, nil, nil, nil)

	restore := func(role string, b EEGBackup) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(b)
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		fw, _ := mw.CreateFormFile("file", "backup.json")
		fw.Write(raw)
		mw.Close()
		req := httptest.NewRequest("POST", "/api/v1/eegs/"+target.String()+"/restore", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		rc := chi.NewRouteContext()
		rc.URLParams.Add("eegID", target.String())
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rc))
		req = req.WithContext(auth.ContextWithClaims(req.Context(), &auth.Claims{OrganizationID: org, Role: role}))
		rec := httptest.NewRecorder()
		h.Restore(rec, req)
		return rec
	}
	base := func(included ...string) EEGBackup {
		return EEGBackup{Version: "1", CreatedAt: time.Now(), Included: included, EEG: domain.EEG{ID: target}}
	}

	t.Run("non-admin", func(t *testing.T) {
		if rec := restore("user", base("members")); rec.Code != http.StatusForbidden {
			t.Fatalf("status %d", rec.Code)
		}
	})

	t.Run("member ID of another EEG", func(t *testing.T) {
		b := base("members")
		b.Members = []domain.Member{{ID: victimMember, EegID: target, MitgliedsNr: "X", Name1: "Angreifer"}}
		rec := restore("admin", b)
		if rec.Code == http.StatusOK {
			t.Fatalf("restore accepted: %s", rec.Body)
		}
		var eeg uuid.UUID
		var name string
		if err := pool.QueryRow(ctx, `SELECT eeg_id, name1 FROM members WHERE id=$1`, victimMember).Scan(&eeg, &name); err != nil {
			t.Fatal(err)
		}
		if eeg != victim || name != "Opfer" {
			t.Fatalf("victim member changed: eeg=%s name=%s", eeg, name)
		}
	})

	t.Run("foreign eeg_id in rows", func(t *testing.T) {
		b := base("members")
		b.Members = []domain.Member{{ID: uuid.New(), EegID: victim, MitgliedsNr: "Y", Name1: "Fremd"}}
		if rec := restore("admin", b); rec.Code != http.StatusBadRequest {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
	})

	t.Run("invoice pdf path outside invoice dir", func(t *testing.T) {
		mid, iid := uuid.New(), uuid.New()
		b := base("members", "invoices")
		b.Members = []domain.Member{{ID: mid, EegID: target, MitgliedsNr: "Z", Name1: "Neu"}}
		b.Invoices = []domain.Invoice{{ID: iid, MemberID: mid, EegID: target,
			PeriodStart: time.Now(), PeriodEnd: time.Now(), Status: "draft",
			PdfPath: "/proc/self/environ", StornoPdfPath: "../../etc/passwd"}}
		rec := restore("admin", b)
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
		var p, sp string
		if err := pool.QueryRow(ctx, `SELECT coalesce(pdf_path,''), coalesce(storno_pdf_path,'') FROM invoices WHERE id=$1`, iid).Scan(&p, &sp); err != nil {
			t.Fatal(err)
		}
		if p != "" || sp != "" {
			t.Fatalf("paths kept: %q %q", p, sp)
		}
	})
	// Sicherungen von vor dem Zeitzonen-Fix (ohne xlsx_zeit_wien) tragen Excel-Werte mit der
	// Wiener Wanduhrzeit als UTC; der Restore verschiebt sie wie die Migration. Liegt am
	// Zielzeitpunkt ein Wert einer anderen Quelle, bleibt dieser.
	t.Run("readings: xlsx-Zeitpunkte alter Sicherungen", func(t *testing.T) {
		mid, mp := uuid.New(), uuid.New()
		mustExec(`INSERT INTO members (id, eeg_id, mitglieds_nr, name1, email) VALUES ($1,$2,'R1','Zeit','')`, mid, target)
		mustExec(`INSERT INTO meter_points (id, member_id, eeg_id, zaehlpunkt, energierichtung) VALUES ($1,$2,$3,'AT0010000000000000000000000099999','CONSUMPTION')`, mp, mid, target)
		utc := func(s string) time.Time {
			ts, err := time.Parse(time.RFC3339, s)
			if err != nil {
				t.Fatal(err)
			}
			return ts
		}
		readings := []domain.EnergyReading{
			{MeterPointID: mp, Ts: utc("2026-01-15T12:00:00Z"), WhTotal: 1, Source: "xlsx"}, // kollidiert mit EDA
			{MeterPointID: mp, Ts: utc("2026-01-15T11:00:00Z"), WhTotal: 2, Source: "eda"},
			{MeterPointID: mp, Ts: utc("2026-07-01T00:00:00Z"), WhTotal: 3, Source: ""}, // leer = xlsx
			// 25.10.2026 02:15 gibt es zweimal; der alte Import behielt den Sommerzeit-Wert.
			{MeterPointID: mp, Ts: utc("2026-10-25T02:15:00Z"), WhTotal: 4, Source: "xlsx"},
			// 29.03.2026 02:15 gibt es in Wien nicht und fiele auf 03:15; der Wert mit der
			// echten Uhrzeit 03:15 bleibt, obwohl er in der Datei später steht.
			{MeterPointID: mp, Ts: utc("2026-03-29T02:15:00Z"), WhTotal: 5, Source: "xlsx"},
			{MeterPointID: mp, Ts: utc("2026-03-29T03:15:00Z"), WhTotal: 6, Source: "xlsx"},
		}
		got := func() map[string]float64 {
			rows, err := pool.Query(ctx, `SELECT ts, wh_total FROM energy_readings WHERE meter_point_id=$1`, mp)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			m := map[string]float64{}
			for rows.Next() {
				var ts time.Time
				var v float64
				if err := rows.Scan(&ts, &v); err != nil {
					t.Fatal(err)
				}
				m[ts.UTC().Format(time.RFC3339)] = v
			}
			return m
		}

		b := base("readings")
		b.Readings = readings
		if rec := restore("admin", b); rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
		want := map[string]float64{"2026-01-15T11:00:00Z": 2, "2026-06-30T22:00:00Z": 3, "2026-10-25T00:15:00Z": 4,
			"2026-03-29T01:15:00Z": 6}
		if m := got(); len(m) != len(want) || m["2026-01-15T11:00:00Z"] != 2 || m["2026-06-30T22:00:00Z"] != 3 ||
			m["2026-10-25T00:15:00Z"] != 4 || m["2026-03-29T01:15:00Z"] != 6 {
			t.Fatalf("alte Sicherung: %v, want %v", m, want)
		}

		b.XlsxZeitWien = true
		if rec := restore("admin", b); rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
		if m := got(); len(m) != 6 || m["2026-01-15T12:00:00Z"] != 1 || m["2026-07-01T00:00:00Z"] != 3 {
			t.Fatalf("neue Sicherung: %v", m)
		}
	})
}
