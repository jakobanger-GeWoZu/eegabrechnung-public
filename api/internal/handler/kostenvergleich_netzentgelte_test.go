package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/lutzerb/eegabrechnung/internal/auth"
	"github.com/lutzerb/eegabrechnung/internal/db"
	"github.com/lutzerb/eegabrechnung/internal/repository"
)

// Vorschläge aus der Datenquelle, Übernehmen/Später/Eigene Werte und Mandantentrennung.
// Braucht eine leere PostgreSQL: TEST_DATABASE_URL=postgres://…
func TestNetzentgelteVorschlaege(t *testing.T) {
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

	// Datenquelle: v1 mit Entwurf 2027, v2 kundgemacht.
	var mu sync.Mutex
	ne2027 := `{"id":"noe-2027","netzbereich":"niederoesterreich","netzebene":7,"messart":"nicht_leistungsgemessen","gueltig_ab":"2027-01-01","status":"entwurf",
		"arbeitspreis_ct_kwh":7.53,"netzverlust_ct_kwh":0.265,"pauschale_eur_jahr":82.8,"quelle":{"titel":"SNT-V 2027","fundstelle":"§ 5","url":"https://example.org/e.pdf"}}`
	red2027 := `{"id":"reg-2027","gemeinschaft":"regional","netzebenen":[6,7],"reduktion_pct":22,"gilt_fuer":["netznutzung_arbeitspreis"],"gueltig_ab":"2027-01-01","status":"entwurf",
		"quelle":{"titel":"SNT-V 2027","fundstelle":"§ 9","url":"https://example.org/e.pdf"}}`
	version := "v1"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/v1/index.json":
			w.Write([]byte(`{"version":"` + version + `","dateien":{},"offene_verordnungen":[]}`))
		case "/v1/netzentgelte.json":
			w.Write([]byte(`{"eintraege":[
				{"id":"noe-2026","netzbereich":"niederoesterreich","netzebene":7,"messart":"nicht_leistungsgemessen","gueltig_ab":"2026-01-01","gueltig_bis":"2026-12-31",
				 "status":"in_kraft","arbeitspreis_ct_kwh":8.1,"netzverlust_ct_kwh":0.3,"pauschale_eur_jahr":40,
				 "quelle":{"titel":"SNE-V","bgbl":"BGBl. II Nr. 1/2026","fundstelle":"§ 5","url":"https://example.org/a.pdf"}},` + ne2027 + `]}`))
		case "/v1/eeg-reduktionen.json":
			w.Write([]byte(`{"eintraege":[
				{"id":"reg-2024","gemeinschaft":"regional","netzebenen":[6,7],"reduktion_pct":28,"gilt_fuer":["netznutzung_arbeitspreis"],"gueltig_ab":"2024-01-01","gueltig_bis":"2026-12-31","status":"in_kraft",
				 "quelle":{"titel":"SNE-V","bgbl":"BGBl. II Nr. 1/2026","fundstelle":"§ 5","url":"https://example.org/a.pdf"}},` + red2027 + `]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	orgA, orgB := uuid.New(), uuid.New()
	eegA, eegB := uuid.New(), uuid.New()
	admin, user, adminB := uuid.New(), uuid.New(), uuid.New()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, o := range []uuid.UUID{orgA, orgB} {
		exec(`INSERT INTO organizations (id, name, slug, portal_base_url) VALUES ($1, $2, $2, '')`, o, o.String())
	}
	for _, e := range []struct{ id, org uuid.UUID }{{eegA, orgA}, {eegB, orgB}} {
		exec(`INSERT INTO eegs (id, organization_id, gemeinschaft_id, netzbetreiber, name, plz) VALUES ($1,$2,$3,'NB','x','2700')`, e.id, e.org, e.id.String())
	}
	for _, u := range []struct {
		id, org uuid.UUID
		role    string
	}{{admin, orgA, "admin"}, {user, orgA, "user"}, {adminB, orgB, "admin"}} {
		exec(`INSERT INTO users (id, organization_id, email, password_hash, name, role) VALUES ($1,$2,$3,'x','x',$4)`, u.id, u.org, u.id.String()+"@example.invalid", u.role)
	}
	exec(`INSERT INTO user_eeg_assignments (user_id, eeg_id) VALUES ($1,$2)`, user, eegA)
	// Bestehende Referenzwerte der EEG ab 2026 (von Hand).
	exec(`INSERT INTO kostenvergleich_tarife (eeg_id, gueltig_ab, quelle, lieferant_name, lieferant_ct_kwh, netz_arbeit_ct_kwh, netz_fix_eur_jahr, ust_pct)
		VALUES ($1, '2026-01-01', 'manuell', 'Landesversorger', 20, 9, 60, 20)`, eegA)

	key := make([]byte, 32)
	kvRepo := repository.NewKostenvergleichRepository(pool)
	h := NewKostenvergleichHandler(kvRepo, repository.NewEEGRepository(pool, key), repository.NewMemberRepository(pool), repository.NewReadingRepository(pool), nil, nil, key, nil)
	h.SetNetzentgelteQuelle(srv.URL, srv.Client())
	if err := h.AktualisiereNetzentgelte(ctx); err != nil {
		t.Fatal(err)
	}

	r := chi.NewRouter()
	r.Get("/eegs/{eegID}/kostenvergleich/netzentgelte", h.GetNetzentgelte)
	r.Put("/eegs/{eegID}/kostenvergleich/netzentgelte/auswahl", h.PutNetzAuswahl)
	r.Post("/eegs/{eegID}/kostenvergleich/netzentgelte/{fingerprint}/uebernehmen", h.PostNetzUebernehmen)
	r.Post("/eegs/{eegID}/kostenvergleich/netzentgelte/{fingerprint}/spaeter", h.PostNetzSpaeter)
	r.Post("/eegs/{eegID}/kostenvergleich/tarife", h.PostTarif)
	call := func(method, path, body string, who, org uuid.UUID, role string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		cl := &auth.Claims{OrganizationID: org, Role: role}
		cl.Subject = who.String()
		req = req.WithContext(auth.ContextWithClaims(req.Context(), cl))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	base := "/eegs/" + eegA.String() + "/kostenvergleich"
	asAdmin := func(m, p, b string) *httptest.ResponseRecorder { return call(m, base+p, b, admin, orgA, "admin") }
	lese := func(rec *httptest.ResponseRecorder) kvNetzAntwort {
		t.Helper()
		var a kvNetzAntwort
		if rec.Code != 200 {
			t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil {
			t.Fatal(err)
		}
		return a
	}
	paket := func(a kvNetzAntwort, ab string) kvNetzPaket {
		t.Helper()
		for _, p := range a.Pakete {
			if p.GueltigAb == ab {
				return p
			}
		}
		t.Fatalf("kein Paket ab %s: %+v", ab, a.Pakete)
		return kvNetzPaket{}
	}

	// Zugriff.
	for name, c := range map[string]struct {
		rec  *httptest.ResponseRecorder
		want int
	}{
		"fremde org lesen":      {call("GET", base+"/netzentgelte", "", adminB, orgB, "admin"), 404},
		"fremde org auswahl":    {call("PUT", base+"/netzentgelte/auswahl", `{"netzbereich":"wien","netzebene":7}`, adminB, orgB, "admin"), 404},
		"user lesen":            {call("GET", base+"/netzentgelte", "", user, orgA, "user"), 200},
		"user auswahl":          {call("PUT", base+"/netzentgelte/auswahl", `{"netzbereich":"niederoesterreich","netzebene":7}`, user, orgA, "user"), 403},
		"user übernehmen":       {call("POST", base+"/netzentgelte/abc/uebernehmen", "", user, orgA, "user"), 403},
		"netzebene ungültig":    {asAdmin("PUT", "/netzentgelte/auswahl", `{"netzbereich":"niederoesterreich","netzebene":9}`), 400},
		"netzbereich unbekannt": {asAdmin("PUT", "/netzentgelte/auswahl", `{"netzbereich":"mars","netzebene":7}`), 400},
	} {
		if c.rec.Code != c.want {
			t.Errorf("%s: got %d, want %d (%s)", name, c.rec.Code, c.want, c.rec.Body.String())
		}
	}

	// Ohne Auswahl: nur Vorschlag aus der PLZ, keine Pakete.
	a := lese(asAdmin("GET", "/netzentgelte", ""))
	if a.Vorschlag != "niederoesterreich" || len(a.Pakete) != 0 || a.Quelle.Version != "v1" || a.Gemeinschaft != "regional" {
		t.Fatalf("ohne Auswahl: %+v", a)
	}

	a = lese(asAdmin("PUT", "/netzentgelte/auswahl", `{"netzbereich":"niederoesterreich","netzebene":7,"tarifart":""}`))
	if a.Wirksam.Tarifart != "nicht_leistungsgemessen" || len(a.Pakete) != 3 || a.OffenAnzahl != 3 {
		t.Fatalf("nach Auswahl: offen=%d %+v", a.OffenAnzahl, a.Pakete)
	}
	// Werte ab 2026 decken den Zeitraum 2024–2025 nicht ab: 2024 bleibt angeboten
	// (Kostenvergleich für vergangene Jahre).
	if p := paket(a, "2024-01-01"); p.Zustand != "offen" {
		t.Errorf("2024 muss offen sein (EEG hat erst Werte ab 2026): %s", p.Zustand)
	}
	p26, p27 := paket(a, "2026-01-01"), paket(a, "2027-01-01")
	if p26.Zustand != "offen" || p26.Bisher == nil || p26.Bisher.NetzArbeitCtKwh != 9 || p26.Bisher.ReduktionPct != 28 {
		t.Errorf("2026: %+v bisher %+v", p26, p26.Bisher)
	}
	if p27.Status != "entwurf" || p27.Vorlage.NetzArbeitCtKwh != 7.53 || p27.Vorlage.LieferantCtKwh != 20 || *p27.VorlageReduktion != 22 {
		t.Errorf("2027 Vorlage: %+v", p27)
	}

	// Entwurf: nicht übernehmen.
	if rec := asAdmin("POST", "/netzentgelte/"+p27.Fingerprint+"/uebernehmen", ""); rec.Code != 409 {
		t.Errorf("Entwurf übernehmen: %d", rec.Code)
	}
	// 2026 übernehmen: bestehende Zeile ab 2026, nur Netzwerte.
	a = lese(asAdmin("POST", "/netzentgelte/"+p26.Fingerprint+"/uebernehmen", ""))
	if p := paket(a, "2026-01-01"); p.Zustand != "uebernommen" || p.Entscheidung == nil || !strings.HasPrefix(p.Entscheidung.Von, admin.String()) {
		t.Errorf("2026 nach Übernehmen: %+v", p)
	}
	tarife, _ := kvRepo.ListTarife(ctx, eegA)
	if len(tarife) != 1 || tarife[0].Tarif.NetzArbeitCtKwh != 8.1 || tarife[0].Tarif.NetzFixEurJahr != 40 || tarife[0].Tarif.LieferantCtKwh != 20 ||
		tarife[0].Quelle != "manuell" || tarife[0].NetzReduktionPct == nil || *tarife[0].NetzReduktionPct != 28 || tarife[0].NetzQuelle != "netzentgelte-at v1" {
		t.Fatalf("Zeile 2026 nach Übernehmen: %+v", tarife)
	}

	// Später: 2027 ausgeblendet.
	a = lese(asAdmin("POST", "/netzentgelte/"+p27.Fingerprint+"/spaeter", ""))
	// (2024 bleibt in allen folgenden Schritten offen, daher je eine Meldung mehr.)
	if p := paket(a, "2027-01-01"); p.Zustand != "spaeter" || a.OffenAnzahl != 1 {
		t.Errorf("2027 nach Später: %s, offen %d", p.Zustand, a.OffenAnzahl)
	}
	// Eigene Werte aus der Vorlage: Formular speichert mit Fingerprint.
	body := `{"gueltig_ab":"2027-01-01","netz_reduktion_pct":22,"netzentgelte_fingerprint":"` + p27.Fingerprint + `",
		"lieferant_name":"Landesversorger","tarif":{"lieferant_ct_kwh":21,"netz_arbeit_ct_kwh":7.5,"netz_fix_eur_jahr":82.8,"ust_pct":20}}`
	if rec := asAdmin("POST", "/tarife", body); rec.Code != 200 {
		t.Fatalf("eigene Werte: %d %s", rec.Code, rec.Body.String())
	}
	a = lese(asAdmin("GET", "/netzentgelte", ""))
	if p := paket(a, "2027-01-01"); p.Zustand != "eigene" {
		t.Errorf("2027 nach eigenen Werten: %s", p.Zustand)
	}

	// Verordnung kundgemacht: neuer Fingerprint, wieder offen, jetzt übernehmbar.
	mu.Lock()
	version = "v2"
	ne2027 = strings.Replace(strings.Replace(ne2027, `"entwurf"`, `"in_kraft"`, 1), "7.53", "7.6", 1)
	red2027 = strings.Replace(red2027, `"entwurf"`, `"in_kraft"`, 1)
	mu.Unlock()
	if err := h.AktualisiereNetzentgelte(ctx); err != nil {
		t.Fatal(err)
	}
	a = lese(asAdmin("GET", "/netzentgelte", ""))
	p27b := paket(a, "2027-01-01")
	if p27b.Fingerprint == p27.Fingerprint || p27b.Zustand != "offen" || p27b.Status != "in_kraft" || a.OffenAnzahl != 2 {
		t.Fatalf("2027 kundgemacht: %+v offen %d", p27b, a.OffenAnzahl)
	}
	a = lese(asAdmin("POST", "/netzentgelte/"+p27b.Fingerprint+"/uebernehmen", ""))
	if a.OffenAnzahl != 1 {
		t.Errorf("offen nach Übernehmen: %d", a.OffenAnzahl)
	}
	tarife, _ = kvRepo.ListTarife(ctx, eegA)
	if len(tarife) != 2 || tarife[0].GueltigAb != "2027-01-01" || tarife[0].Tarif.NetzArbeitCtKwh != 7.6 || tarife[0].Tarif.LieferantCtKwh != 21 ||
		*tarife[0].NetzReduktionPct != 22 || tarife[0].NetzQuelle != "netzentgelte-at v2" {
		t.Fatalf("Zeile 2027 nach Übernehmen: %+v", tarife[0])
	}

	// Abruffehler: letzter guter Stand bleibt, Fehler wird angezeigt.
	h.SetNetzentgelteQuelle(srv.URL+"/fehlt", srv.Client())
	if err := h.AktualisiereNetzentgelte(ctx); err == nil {
		t.Fatal("Fehler erwartet")
	}
	a = lese(asAdmin("GET", "/netzentgelte", ""))
	if a.Quelle.Version != "v2" || a.Quelle.Fehler == "" || len(a.Pakete) == 0 {
		t.Errorf("nach Abruffehler: %+v", a.Quelle)
	}
}
