package handler

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/lutzerb/eegabrechnung/internal/auth"
	"github.com/lutzerb/eegabrechnung/internal/crypto"
	"github.com/lutzerb/eegabrechnung/internal/db"
	"github.com/lutzerb/eegabrechnung/internal/econtrol"
	"github.com/lutzerb/eegabrechnung/internal/repository"
)

// fakeEC ersetzt den E-Control-Client und merkt sich die Zugangsdaten.
type fakeEC struct {
	cfg     econtrol.Config
	zaehler func(context.Context)
}

func (f *fakeEC) Konfiguriert() bool { return true }
func (f *fakeEC) Testumgebung() bool { return f.cfg.Base == econtrol.URLTest }
func (f *fakeEC) GridOperators(ctx context.Context, plz int) ([]econtrol.GridOperator, error) {
	f.zaehler(ctx)
	return []econtrol.GridOperator{{ID: 1, Name: "Testnetz"}}, nil
}
func (f *fakeEC) RateBezug(context.Context, int, econtrol.GridOperator, float64) (*econtrol.ProductsRating, error) {
	return &econtrol.ProductsRating{}, nil
}
func (f *fakeEC) RateEinspeisung(context.Context, int, econtrol.GridOperator, float64, float64) (*econtrol.ProductsRating, error) {
	return &econtrol.ProductsRating{}, nil
}

// Zugriffsschutz und Mandantentrennung des Kostenvergleichs sowie Speicherung des
// E-Control-Zugangs. Braucht eine leere PostgreSQL: TEST_DATABASE_URL=postgres://…
func TestKostenvergleichZugriff(t *testing.T) {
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

	orgA, orgB := uuid.New(), uuid.New()
	eegA, eegA2, eegB := uuid.New(), uuid.New(), uuid.New()
	admin, user, adminB := uuid.New(), uuid.New(), uuid.New()
	memberA, memberB := uuid.New(), uuid.New()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, o := range []uuid.UUID{orgA, orgB} {
		exec(`INSERT INTO organizations (id, name, slug, portal_base_url) VALUES ($1, $2, $2, '')`, o, o.String())
	}
	for _, e := range []struct{ id, org uuid.UUID }{{eegA, orgA}, {eegA2, orgA}, {eegB, orgB}} {
		exec(`INSERT INTO eegs (id, organization_id, gemeinschaft_id, netzbetreiber, name) VALUES ($1,$2,$3,'NB','x')`, e.id, e.org, e.id.String())
	}
	for _, u := range []struct {
		id, org uuid.UUID
		role    string
	}{{admin, orgA, "admin"}, {user, orgA, "user"}, {adminB, orgB, "admin"}} {
		exec(`INSERT INTO users (id, organization_id, email, password_hash, name, role) VALUES ($1,$2,$3,'x','x',$4)`, u.id, u.org, u.id.String(), u.role)
	}
	exec(`INSERT INTO user_eeg_assignments (user_id, eeg_id) VALUES ($1,$2)`, user, eegA)
	exec(`INSERT INTO members (id, eeg_id, mitglieds_nr, name1, email) VALUES ($1,$2,'1','A','a@example.invalid'), ($3,$4,'1','B','b@example.invalid')`,
		memberA, eegA, memberB, eegB)

	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	eegRepo := repository.NewEEGRepository(pool, key)
	kvRepo := repository.NewKostenvergleichRepository(pool)
	h := NewKostenvergleichHandler(kvRepo, eegRepo, repository.NewMemberRepository(pool), repository.NewReadingRepository(pool), nil, nil, key)
	var letzter *fakeEC
	h.neuerClient = func(c econtrol.Config, z func(context.Context)) TarifkalkulatorClient {
		letzter = &fakeEC{cfg: c, zaehler: z}
		return letzter
	}

	r := chi.NewRouter()
	r.Get("/eegs/{eegID}/kostenvergleich/einstellungen", h.GetEinstellungen)
	r.Put("/eegs/{eegID}/kostenvergleich/einstellungen", h.PutEinstellungen)
	r.Post("/eegs/{eegID}/kostenvergleich/tarife", h.PostTarif)
	r.Get("/eegs/{eegID}/kostenvergleich/gesamt", h.GetGesamt)
	r.Get("/eegs/{eegID}/kostenvergleich/econtrol", h.GetEControl)
	r.Get("/eegs/{eegID}/kostenvergleich/econtrol-zugang", h.GetEControlZugang)
	r.Put("/eegs/{eegID}/kostenvergleich/econtrol-zugang", h.PutEControlZugang)
	r.Delete("/eegs/{eegID}/kostenvergleich/econtrol-zugang", h.DeleteEControlZugang)
	r.Post("/eegs/{eegID}/kostenvergleich/econtrol-zugang/pruefen", h.PruefeEControlZugang)
	r.Get("/eegs/{eegID}/members/{memberID}/kostenvergleich", h.GetMemberKostenvergleich)
	r.Put("/eegs/{eegID}/members/{memberID}/kostenvergleich/vertrag", h.PutMemberVertrag)

	call := func(method, path, body string, who uuid.UUID, org uuid.UUID, role string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		cl := &auth.Claims{OrganizationID: org, Role: role}
		cl.Subject = who.String()
		req = req.WithContext(auth.ContextWithClaims(req.Context(), cl))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	asAdmin := func(m, p, b string) *httptest.ResponseRecorder { return call(m, p, b, admin, orgA, "admin") }
	asUser := func(m, p, b string) *httptest.ResponseRecorder { return call(m, p, b, user, orgA, "user") }
	asAdminB := func(m, p, b string) *httptest.ResponseRecorder { return call(m, p, b, adminB, orgB, "admin") }
	e := func(id uuid.UUID) string { return "/eegs/" + id.String() + "/kostenvergleich" }

	cases := []struct {
		name string
		rec  *httptest.ResponseRecorder
		want int
	}{
		{"admin einstellungen", asAdmin("GET", e(eegA)+"/einstellungen", ""), 200},
		{"admin fremde org einstellungen", asAdmin("GET", e(eegB)+"/einstellungen", ""), 404},
		{"admin fremde org gesamt", asAdmin("GET", e(eegB)+"/gesamt?jahr=2026", ""), 404},
		{"admin fremde org zugang", asAdmin("PUT", e(eegB)+"/econtrol-zugang", `{"umgebung":"test","benutzer":"x","passwort":"y"}`), 404},
		{"admin fremdes mitglied", asAdmin("GET", "/eegs/"+eegA.String()+"/members/"+memberB.String()+"/kostenvergleich?jahr=2026", ""), 404},
		{"admin fremdes mitglied vertrag", asAdmin("PUT", "/eegs/"+eegA.String()+"/members/"+memberB.String()+"/kostenvergleich/vertrag", `{"lieferant_ct_kwh":20}`), 404},
		{"user gesamt", asUser("GET", e(eegA)+"/gesamt?jahr=2026", ""), 200},
		{"user nicht zugewiesene eeg", asUser("GET", e(eegA2)+"/gesamt?jahr=2026", ""), 404},
		{"user einstellungen ändern", asUser("PUT", e(eegA)+"/einstellungen", `{}`), 403},
		{"user tarif anlegen", asUser("POST", e(eegA)+"/tarife", `{}`), 403},
		{"user zugang lesen", asUser("GET", e(eegA)+"/econtrol-zugang", ""), 403},
		{"user zugang ändern", asUser("PUT", e(eegA)+"/econtrol-zugang", `{"umgebung":"test","benutzer":"x","passwort":"y"}`), 403},
		{"user zugang prüfen", asUser("POST", e(eegA)+"/econtrol-zugang/pruefen", `{}`), 403},
		{"ohne zugang: econtrol 503", asAdmin("GET", e(eegA)+"/econtrol", ""), 503},
		{"ohne passwort kein neuer zugang", asAdmin("PUT", e(eegA)+"/econtrol-zugang", `{"umgebung":"test","benutzer":"x","passwort":""}`), 400},
		{"benutzer mit doppelpunkt", asAdmin("PUT", e(eegA)+"/econtrol-zugang", `{"umgebung":"test","benutzer":"a:b","passwort":"y"}`), 400},
		{"umgebung ungültig", asAdmin("PUT", e(eegA)+"/econtrol-zugang", `{"umgebung":"live","benutzer":"a","passwort":"y"}`), 400},
	}
	for _, c := range cases {
		if c.rec.Code != c.want {
			t.Errorf("%s: got %d, want %d (%s)", c.name, c.rec.Code, c.want, c.rec.Body.String())
		}
	}

	// Zugang speichern: verschlüsselt, Passwort kommt nie zurück.
	rec := asAdmin("PUT", e(eegA)+"/econtrol-zugang", `{"umgebung":"test","benutzer":"nutzer","passwort":"Sehr-Geheim-1"}`)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "Sehr-Geheim-1") {
		t.Fatalf("put zugang: %d %s", rec.Code, rec.Body.String())
	}
	var enc string
	if err := pool.QueryRow(ctx, `SELECT passwort_enc FROM kostenvergleich_econtrol_zugang WHERE organization_id=$1`, orgA).Scan(&enc); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(enc, "Sehr-Geheim-1") {
		t.Fatal("Passwort im Klartext gespeichert")
	}
	if p, err := crypto.Decrypt(key, enc); err != nil || p != "Sehr-Geheim-1" {
		t.Fatalf("decrypt: %v", err)
	}
	// Gilt für die ganze Organisation (andere EEG), nicht für eine fremde.
	var info kvZugangInfo
	_ = json.Unmarshal(asAdmin("GET", e(eegA2)+"/econtrol-zugang", "").Body.Bytes(), &info)
	if !info.Konfiguriert || info.Quelle != "einstellungen" || info.Benutzer != "nutzer" || info.Umgebung != "test" {
		t.Errorf("zugang andere EEG der org: %+v", info)
	}
	info = kvZugangInfo{}
	_ = json.Unmarshal(asAdminB("GET", e(eegB)+"/econtrol-zugang", "").Body.Bytes(), &info)
	if info.Konfiguriert {
		t.Errorf("zugang darf nicht in fremde org durchschlagen: %+v", info)
	}

	// Passwort leer = unverändert; Umgebung wechseln.
	if rec := asAdmin("PUT", e(eegA)+"/econtrol-zugang", `{"umgebung":"produktiv","benutzer":"nutzer2","passwort":""}`); rec.Code != 200 {
		t.Fatalf("put ohne passwort: %d", rec.Code)
	}
	// Prüfen nutzt den entschlüsselten Zugang und zählt den Abruf für die Organisation.
	rec = asAdmin("POST", e(eegA)+"/econtrol-zugang/pruefen", `{"plz":"2700"}`)
	if rec.Code != 200 || letzter == nil {
		t.Fatalf("pruefen: %d %s", rec.Code, rec.Body.String())
	}
	if letzter.cfg != (econtrol.Config{Base: econtrol.URLProduktiv, User: "nutzer2", Pass: "Sehr-Geheim-1"}) {
		t.Errorf("client config: %+v", letzter.cfg)
	}
	abrufe, err := kvRepo.EControlAbrufe(ctx, orgA)
	if err != nil || len(abrufe) != 1 || abrufe[0].Anzahl != 1 {
		t.Errorf("abrufe orgA: %v %+v", err, abrufe)
	}
	if b, _ := kvRepo.EControlAbrufe(ctx, orgB); len(b) != 0 {
		t.Errorf("abrufe orgB: %+v", b)
	}

	// Entfernen: danach ist kein Zugang mehr eingerichtet (kein Server-Ersatz).
	info = kvZugangInfo{}
	_ = json.Unmarshal(asAdmin("DELETE", e(eegA)+"/econtrol-zugang", "").Body.Bytes(), &info)
	if info.Konfiguriert || info.Quelle != "" {
		t.Errorf("nach delete: %+v", info)
	}

	// Portal-Tab: gesperrt, solange E-Control-Werte aus der Testumgebung gespeichert sind
	// oder der Zugang nur die Testumgebung kennt.
	ein := `{"portal_enabled":true}`
	if rec := asAdmin("PUT", e(eegA)+"/einstellungen", ein); rec.Code != 200 {
		t.Fatalf("portal ohne E-Control-Werte: %d %s", rec.Code, rec.Body.String())
	}
	exec(`UPDATE eegs SET kostenvergleich_portal_enabled = false WHERE id = $1`, eegA)
	exec(`INSERT INTO kostenvergleich_tarife (eeg_id, gueltig_ab, quelle, lieferant_ct_kwh, rohdaten) VALUES ($1, '2026-01-01', 'econtrol', 16, '{"testumgebung": true}')`, eegA)
	if rec := asAdmin("PUT", e(eegA)+"/einstellungen", ein); rec.Code != 409 || !strings.Contains(rec.Body.String(), "Testumgebung") {
		t.Errorf("portal mit Testwerten: %d %s", rec.Code, rec.Body.String())
	}
	var ea kvEinstellungenAntwort
	_ = json.Unmarshal(asAdmin("GET", e(eegA)+"/einstellungen", "").Body.Bytes(), &ea)
	if ea.PortalSperre == "" {
		t.Error("Sperre fehlt in der Antwort")
	}
	// Produktivwerte, aber Zugang nur Testumgebung: weiter gesperrt.
	exec(`UPDATE kostenvergleich_tarife SET rohdaten = '{"testumgebung": false}' WHERE eeg_id = $1`, eegA)
	asAdmin("PUT", e(eegA)+"/econtrol-zugang", `{"umgebung":"test","benutzer":"x","passwort":"y"}`)
	if rec := asAdmin("PUT", e(eegA)+"/einstellungen", ein); rec.Code != 409 {
		t.Errorf("portal mit Testzugang: %d %s", rec.Code, rec.Body.String())
	}
	asAdmin("PUT", e(eegA)+"/econtrol-zugang", `{"umgebung":"produktiv","benutzer":"x","passwort":"y"}`)
	if rec := asAdmin("PUT", e(eegA)+"/einstellungen", ein); rec.Code != 200 {
		t.Errorf("portal mit Produktivzugang und -werten: %d %s", rec.Code, rec.Body.String())
	}

	// Summe der Gemeinschaft: Ergebnis bleibt im Zwischenspeicher, neu=1 rechnet neu.
	var g1, g2, g3 kvGesamtAntwort
	_ = json.Unmarshal(asAdmin("GET", e(eegA)+"/gesamt?jahr=2026", "").Body.Bytes(), &g1)
	_ = json.Unmarshal(asAdmin("GET", e(eegA)+"/gesamt?jahr=2026", "").Body.Bytes(), &g2)
	if g1.BerechnetAm == nil || g2.BerechnetAm == nil || !g1.BerechnetAm.Equal(*g2.BerechnetAm) {
		t.Errorf("gesamt nicht zwischengespeichert: %v %v", g1.BerechnetAm, g2.BerechnetAm)
	}
	_ = json.Unmarshal(asAdmin("GET", e(eegA)+"/gesamt?jahr=2026&neu=1", "").Body.Bytes(), &g3)
	if g3.BerechnetAm == nil || !g3.BerechnetAm.After(*g1.BerechnetAm) {
		t.Errorf("neu=1 hat nicht neu gerechnet: %v %v", g1.BerechnetAm, g3.BerechnetAm)
	}
	// Läuft die Berechnung länger als die Wartezeit, antwortet die API 202.
	alt := kvGesamtWarten
	kvGesamtWarten = 0
	defer func() { kvGesamtWarten = alt }()
	v, _ := kvGesamtJobs.Load(eegA)
	job := v.(*kvGesamtJob)
	job.mu.Lock()
	job.laeuft, job.fertig = true, make(chan struct{})
	job.mu.Unlock()
	if rec := asAdmin("GET", e(eegA)+"/gesamt?jahr=2026", ""); rec.Code != 202 {
		t.Errorf("laufende Berechnung: %d %s", rec.Code, rec.Body.String())
	}
	job.mu.Lock()
	job.laeuft = false
	job.mu.Unlock()
}
