package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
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
			w.Write([]byte(`{"version":"` + version + `","dateien":{"netzbetreiber":"v1/netzbetreiber.json","abgaben":"v1/abgaben.json"},"offene_verordnungen":[]}`))
		case "/v1/netzbetreiber.json":
			w.Write([]byte(`{"eintraege":[{"id":"AT002000","name":"Netz NÖ","netzbereich":"niederoesterreich"}]}`))
		case "/v1/abgaben.json":
			w.Write([]byte(`{"eintraege":[
				{"id":"ea-2026","art":"elektrizitaetsabgabe","wert":0.1,"einheit":"ct_kwh","variante":"haushalt","gueltig_ab":"2026-01-01","gueltig_bis":"2026-12-31","status":"in_kraft","quelle":{"titel":"EAG","fundstelle":"§ 7","url":"https://example.org/ea"}},
				{"id":"fb-2026","art":"foerderbeitrag_arbeit","wert":0.583,"einheit":"ct_kwh","netzebene":7,"messart":"nicht_leistungsgemessen","gueltig_ab":"2026-01-01","gueltig_bis":"2026-12-31","status":"in_kraft","quelle":{"titel":"EFB","fundstelle":"§ 1","url":"https://example.org/fb"}},
				{"id":"fp-2025","art":"foerderpauschale","wert":19.02,"einheit":"eur_zaehlpunkt_jahr","netzebene":7,"gueltig_ab":"2025-01-01","gueltig_bis":"2027-12-31","status":"in_kraft","quelle":{"titel":"EFP","fundstelle":"§ 1","url":"https://example.org/fp"}}]}`))
		case "/v1/netzentgelte.json":
			w.Write([]byte(`{"eintraege":[
				{"id":"noe-2026","netzbereich":"niederoesterreich","netzebene":7,"messart":"nicht_leistungsgemessen","gueltig_ab":"2026-01-01","gueltig_bis":"2026-12-31",
				 "status":"in_kraft","arbeitspreis_ct_kwh":8.1,"netzverlust_ct_kwh":0.3,"pauschale_eur_jahr":40,
				 "quelle":{"titel":"SNE-V","bgbl":"BGBl. II Nr. 1/2026","fundstelle":"§ 5","url":"https://example.org/a.pdf"}},
				{"id":"noe-2026-ne6","netzbereich":"niederoesterreich","netzebene":6,"messart":"leistungsgemessen","gueltig_ab":"2026-01-01","status":"in_kraft",
				 "arbeitspreis_ct_kwh":2.56,"netzverlust_ct_kwh":0.349,"quelle":{"titel":"SNE-V","fundstelle":"§ 5","url":"https://example.org/a.pdf"}},
				{"id":"wien-2026","netzbereich":"wien","netzebene":7,"messart":"nicht_leistungsgemessen","gueltig_ab":"2026-01-01","status":"in_kraft",
				 "arbeitspreis_ct_kwh":6.98,"netzverlust_ct_kwh":0.4,"pauschale_eur_jahr":50,"quelle":{"titel":"SNE-V","fundstelle":"§ 5","url":"https://example.org/a.pdf"}},` + ne2027 + `]}`))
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
	r.Put("/eegs/{eegID}/kostenvergleich/netzentgelte/netzbetreiber", h.PutNetzbetreiberZuordnung)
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
	bereich := func(a kvNetzAntwort, b string) kvNetzBereich {
		t.Helper()
		for _, x := range a.Bereiche {
			if x.Netzbereich == b && !x.Abweichend {
				return x
			}
		}
		t.Fatalf("kein Netzbereich %s: %+v", b, a.Bereiche)
		return kvNetzBereich{}
	}
	paketIn := func(a kvNetzAntwort, b, ab string) kvNetzPaket {
		t.Helper()
		for _, p := range bereich(a, b).Pakete {
			if p.GueltigAb == ab {
				return p
			}
		}
		t.Fatalf("kein Paket %s ab %s: %+v", b, ab, a.Bereiche)
		return kvNetzPaket{}
	}
	paket := func(a kvNetzAntwort, ab string) kvNetzPaket { t.Helper(); return paketIn(a, "niederoesterreich", ab) }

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
	if a.Vorschlag != "niederoesterreich" || len(a.Bereiche) != 0 || a.Quelle.Version != "v1" || a.Gemeinschaft != "regional" {
		t.Fatalf("ohne Auswahl: %+v", a)
	}

	a = lese(asAdmin("PUT", "/netzentgelte/auswahl", `{"netzbereich":"niederoesterreich","netzebene":7,"tarifart":""}`))
	if len(a.Bereiche) != 1 || !a.Bereiche[0].Haupt || a.Bereiche[0].Wirksam.Tarifart != "nicht_leistungsgemessen" ||
		len(a.Bereiche[0].Pakete) != 2 || a.OffenAnzahl != 1 {
		t.Fatalf("nach Auswahl: offen=%d %+v", a.OffenAnzahl, a.Bereiche)
	}
	p26, p27 := paket(a, "2026-01-01"), paket(a, "2027-01-01")
	if p26.Zustand != "offen" || p27.Zustand != "entwurf" || p26.Bisher == nil || p26.Bisher.NetzArbeitCtKwh != 9 || p26.Bisher.ReduktionPct != 28 {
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
	if tt := tarife[0].Tarif; tt.ElAbgabeCtKwh != 0.1 || tt.FoerderbeitragCtKwh != 0.583 || tt.FoerderpauschaleEur != 19.02 {
		t.Fatalf("Abgaben 2026 nach Übernehmen: %+v", tt)
	}

	// Später: 2027 ausgeblendet.
	a = lese(asAdmin("POST", "/netzentgelte/"+p27.Fingerprint+"/spaeter", ""))
	if p := paket(a, "2027-01-01"); p.Zustand != "spaeter" || a.OffenAnzahl != 0 {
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
	if p27b.Fingerprint == p27.Fingerprint || p27b.Zustand != "offen" || p27b.Status != "in_kraft" || a.OffenAnzahl != 1 {
		t.Fatalf("2027 kundgemacht: %+v offen %d", p27b, a.OffenAnzahl)
	}
	a = lese(asAdmin("POST", "/netzentgelte/"+p27b.Fingerprint+"/uebernehmen", ""))
	if a.OffenAnzahl != 0 {
		t.Errorf("offen nach Übernehmen: %d", a.OffenAnzahl)
	}
	tarife, _ = kvRepo.ListTarife(ctx, eegA)
	if len(tarife) != 2 || tarife[0].GueltigAb != "2027-01-01" || tarife[0].Tarif.NetzArbeitCtKwh != 7.6 || tarife[0].Tarif.LieferantCtKwh != 21 ||
		*tarife[0].NetzReduktionPct != 22 || tarife[0].NetzQuelle != "netzentgelte-at v2" {
		t.Fatalf("Zeile 2027 nach Übernehmen: %+v", tarife[0])
	}

	// Weitere Netzbereiche aus den Zählpunkten (z. B. BEG über mehrere Netzbetreiber).
	memberA := uuid.New()
	exec(`INSERT INTO members (id, eeg_id, mitglieds_nr, name1, email) VALUES ($1,$2,'1','A','a@example.invalid')`, memberA, eegA)
	exec(`INSERT INTO meter_points (member_id, eeg_id, zaehlpunkt, energierichtung, plz) VALUES
		($1,$2,'AT0020000000000000000000000000001','CONSUMPTION','2700'), ($1,$2,'AT0090000000000000000000000000002','CONSUMPTION','1010')`, memberA, eegA)
	a = lese(asAdmin("GET", "/netzentgelte", ""))
	if len(a.Bereiche) != 1 || len(a.Unbekannt) != 1 || a.Unbekannt[0].Kennung != "AT009000" || a.Unbekannt[0].Vorschlag != "wien" ||
		bereich(a, "niederoesterreich").Zaehlpunkte != 1 || bereich(a, "niederoesterreich").Netzbetreiber[0].Name != "Netz NÖ" {
		t.Fatalf("Zählpunkte: %+v unbekannt %+v", a.Bereiche, a.Unbekannt)
	}
	for name, c := range map[string]struct {
		rec  *httptest.ResponseRecorder
		want int
	}{
		"fremde org zuordnen":   {call("PUT", base+"/netzentgelte/netzbetreiber", `{"kennung":"AT009000","netzbereich":"wien"}`, adminB, orgB, "admin"), 404},
		"user zuordnen":         {call("PUT", base+"/netzentgelte/netzbetreiber", `{"kennung":"AT009000","netzbereich":"wien"}`, user, orgA, "user"), 403},
		"kennung ungültig":      {asAdmin("PUT", "/netzentgelte/netzbetreiber", `{"kennung":"AT9","netzbereich":"wien"}`), 400},
		"netzbereich unbekannt": {asAdmin("PUT", "/netzentgelte/netzbetreiber", `{"kennung":"AT009000","netzbereich":"mars"}`), 400},
	} {
		if c.rec.Code != c.want {
			t.Errorf("%s: got %d, want %d (%s)", name, c.rec.Code, c.want, c.rec.Body.String())
		}
	}
	a = lese(asAdmin("PUT", "/netzentgelte/netzbetreiber", `{"kennung":"at009000","netzbereich":"wien"}`))
	wien := bereich(a, "wien")
	if wien.Haupt || wien.Zeilen != "wien" || len(a.Unbekannt) != 0 || len(wien.Pakete) != 2 || wien.OffenAnzahl != 2 || !wien.Netzbetreiber[0].Eigene {
		t.Fatalf("Wien nach Zuordnung: %+v", wien)
	}
	// Übernehmen für Wien: eigene Zeile nur mit Netzwerten (Lieferant bleibt in seinen Zeilen); NÖ bleibt unberührt.
	a = lese(asAdmin("POST", "/netzentgelte/"+wien.Pakete[0].Fingerprint+"/uebernehmen", ""))
	if bereich(a, "wien").OffenAnzahl != 1 || bereich(a, "niederoesterreich").OffenAnzahl != 0 {
		t.Errorf("nach Übernehmen Wien: %+v", a.Bereiche)
	}
	tarife, _ = kvRepo.ListTarife(ctx, eegA)
	var zw *repository.KVTarifZeile
	for i := range tarife {
		if tarife[i].Netzbereich == "wien" {
			zw = &tarife[i]
		}
	}
	if zw == nil || zw.GueltigAb != "2026-01-01" || zw.Tarif.NetzArbeitCtKwh != 6.98 || zw.Tarif.LieferantCtKwh != 0 || zw.Quelle != "netzentgelte" || *zw.NetzReduktionPct != 28 {
		t.Fatalf("Zeile Wien: %+v", zw)
	}
	// Mitglieder: Zählpunkt in Wien → Zeile Wien, in NÖ → allgemeine Zeile.
	memberW, memberN := uuid.New(), uuid.New()
	exec(`INSERT INTO members (id, eeg_id, mitglieds_nr, name1, email) VALUES ($1,$3,'2','W','w@example.invalid'), ($2,$3,'3','N','n@example.invalid')`, memberW, memberN, eegA)
	exec(`INSERT INTO meter_points (member_id, eeg_id, zaehlpunkt, energierichtung, plz) VALUES
		($1,$3,'AT0090000000000000000000000000003','CONSUMPTION','1010'), ($2,$3,'AT0020000000000000000000000000004','CONSUMPTION','2700')`, memberW, memberN, eegA)
	eA, _ := repository.NewEEGRepository(pool, key).GetByID(ctx, eegA, orgA)
	k, err := h.netzKontext(ctx, eA, nil)
	if err != nil {
		t.Fatal(err)
	}
	mw, unb, hw := k.mitglied(memberW, []string{"AT009000"}, tarife)
	if len(mw.Bereiche) != 1 || mw.Bereiche[0] != "wien" || len(unb) != 0 || mw.Genau != nil || len(hw) != 0 {
		t.Fatalf("Netzbereiche Wien: %+v %v %v", mw, unb, hw)
	}
	// Ohne Zeilen für Wien: nicht mit den allgemeinen Werten rechnen, sondern sagen, was fehlt.
	ohneWien := slices.DeleteFunc(slices.Clone(tarife), func(t repository.KVTarifZeile) bool { return t.Netzbereich == "wien" })
	if _, ohneNetz, _ := tarifMitNetz(ohneWien, mw, "2026-06-01"); !ohneNetz || !strings.Contains(mw.Fehlt, "Wien") {
		t.Errorf("fehlender Netzbereich Wien: %v %q", ohneNetz, mw.Fehlt)
	}
	if z := tarifFuerMonat(tarife, mw, "2026-06-01"); z == nil || z.Netzbereich != "wien" {
		t.Errorf("Mitglied Wien rechnet mit %+v", z)
	}
	mn, _, _ := k.mitglied(memberN, []string{"AT002000"}, tarife)
	if z := tarifFuerMonat(tarife, mn, "2026-06-01"); z == nil || z.Netzbereich != "" || z.Tarif.NetzArbeitCtKwh != 8.1 {
		t.Errorf("Mitglied NÖ rechnet mit %+v", z)
	}
	// Die Zuordnung gilt nur für die eigene Organisation.
	eB, _ := repository.NewEEGRepository(pool, key).GetByID(ctx, eegB, orgB)
	kB, err := h.netzKontext(ctx, eB, nil)
	if err != nil {
		t.Fatal(err)
	}
	if b := kB.bereichVon("AT0090000000000000000000000000003"); b != "" {
		t.Errorf("Organisation B sieht Zuordnung von A: %q", b)
	}

	// Netzebene je Zählpunkt: Mitglied N auf Netzebene 6 → eigene Meldung und eigene Zeile.
	r.Get("/eegs/{eegID}/members/{memberID}/kostenvergleich/zaehlpunkte", h.GetMemberZPNetz)
	r.Put("/eegs/{eegID}/members/{memberID}/kostenvergleich/zaehlpunkte", h.PutMemberZPNetz)
	zpBase := "/eegs/" + eegA.String() + "/members/" + memberN.String() + "/kostenvergleich/zaehlpunkte"
	rec := call("GET", zpBase, "", user, orgA, "user")
	var zl struct {
		Zaehlpunkte []kvZPNetzInfo `json:"zaehlpunkte"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &zl) != nil || len(zl.Zaehlpunkte) != 1 ||
		zl.Zaehlpunkte[0].Netzbereich != "niederoesterreich" || zl.Zaehlpunkte[0].Wirksam.Netzebene != 7 || zl.Zaehlpunkte[0].Abweichend {
		t.Fatalf("Zählpunkte N: %d %s", rec.Code, rec.Body.String())
	}
	mpN := zl.Zaehlpunkte[0].MeterPointID
	for name, c := range map[string]struct {
		rec  *httptest.ResponseRecorder
		want int
	}{
		"user ändert":       {call("PUT", zpBase, `{"meter_point_id":"`+mpN.String()+`","netzebene":6}`, user, orgA, "user"), 403},
		"fremde org":        {call("PUT", zpBase, `{"meter_point_id":"`+mpN.String()+`","netzebene":6}`, adminB, orgB, "admin"), 404},
		"netzebene 8":       {call("PUT", zpBase, `{"meter_point_id":"`+mpN.String()+`","netzebene":8}`, admin, orgA, "admin"), 400},
		"fremder zählpunkt": {call("PUT", zpBase, `{"meter_point_id":"`+uuid.NewString()+`","netzebene":6}`, admin, orgA, "admin"), 404},
		"tarifart falsch":   {call("PUT", zpBase, `{"meter_point_id":"`+mpN.String()+`","netzebene":6,"tarifart":"nicht_leistungsgemessen"}`, admin, orgA, "admin"), 400},
	} {
		if c.rec.Code != c.want {
			t.Errorf("%s: got %d, want %d (%s)", name, c.rec.Code, c.want, c.rec.Body.String())
		}
	}
	rec = call("PUT", zpBase, `{"meter_point_id":"`+mpN.String()+`","netzebene":6}`, admin, orgA, "admin")
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &zl) != nil || !zl.Zaehlpunkte[0].Abweichend ||
		zl.Zaehlpunkte[0].Wirksam.Netzebene != 6 || zl.Zaehlpunkte[0].Wirksam.Tarifart != "leistungsgemessen" {
		t.Fatalf("Netzebene 6: %d %s", rec.Code, rec.Body.String())
	}
	a = lese(asAdmin("GET", "/netzentgelte", ""))
	var ne6 *kvNetzBereich
	for i := range a.Bereiche {
		if a.Bereiche[i].Abweichend {
			ne6 = &a.Bereiche[i]
		}
	}
	if ne6 == nil || ne6.Netzbereich != "niederoesterreich" || ne6.ZeilenEbene != 6 || ne6.Zaehlpunkte != 1 || len(ne6.Pakete) != 2 || ne6.OffenAnzahl != 2 ||
		ne6.Pakete[0].Vorlage.NetzFixEurJahr != 0 || ne6.Pakete[0].Vorlage.ElAbgabeCtKwh != 0 || ne6.Pakete[0].Vorlage.LieferantCtKwh != 20 {
		t.Fatalf("Gruppe Netzebene 6: %+v", ne6)
	}
	tarife, _ = kvRepo.ListTarife(ctx, eegA)
	k, _ = h.netzKontext(ctx, eA, nil)
	mn, _, hw = k.mitglied(memberN, []string{"AT002000"}, tarife)
	if mn.Genau == nil || len(hw) != 0 || !strings.Contains(mn.Fehlt, "Netzebene 6") {
		t.Errorf("vor Übernehmen NE6: %+v %v", mn, hw)
	}
	if _, ohneNetz, _ := tarifMitNetz(tarife, mn, "2026-06-01"); !ohneNetz {
		t.Error("ohne NE6-Zeile darf nicht mit den allgemeinen Werten gerechnet werden")
	}
	a = lese(asAdmin("POST", "/netzentgelte/"+ne6.Pakete[0].Fingerprint+"/uebernehmen", ""))
	tarife, _ = kvRepo.ListTarife(ctx, eegA)
	mn, _, hw = k.mitglied(memberN, []string{"AT002000"}, tarife)
	if z := tarifFuerMonat(tarife, mn, "2026-06-01"); z == nil || z.Netzebene != 6 || z.Netzbereich != "niederoesterreich" || z.Tarif.NetzArbeitCtKwh != 2.56 || len(hw) != 0 {
		t.Errorf("mit NE6-Zeile: %+v %v", z, hw)
	}
	// Mitglied A (NE7, gleicher Netzbereich) rechnet weiter mit der allgemeinen Zeile.
	ma, _, _ := k.mitglied(memberA, []string{"AT002000", "AT009000"}, tarife)
	if z := tarifFuerMonat(tarife, ma, "2026-06-01"); z == nil || z.Netzebene != 0 {
		t.Errorf("Mitglied A: %+v", z)
	}
	// Zurück auf die Vorgabe: Gruppe verschwindet.
	rec = call("PUT", zpBase, `{"meter_point_id":"`+mpN.String()+`","netzebene":null}`, admin, orgA, "admin")
	a = lese(asAdmin("GET", "/netzentgelte", ""))
	if rec.Code != 200 || slices.ContainsFunc(a.Bereiche, func(b kvNetzBereich) bool { return b.Abweichend }) {
		t.Errorf("nach Zurücksetzen: %d %+v", rec.Code, a.Bereiche)
	}

	// Auswahl für einen weiteren Netzbereich ändert den Hauptnetzbereich nicht.
	a = lese(asAdmin("PUT", "/netzentgelte/auswahl", `{"netzbereich":"wien","netzebene":6,"tarifart":"","haupt":false}`))
	if bereich(a, "wien").Auswahl.Netzebene != 6 || a.Auswahl.Netzbereich != "niederoesterreich" || !bereich(a, "niederoesterreich").Haupt {
		t.Errorf("Auswahl Wien: %+v", a.Bereiche)
	}

	// Abruffehler: letzter guter Stand bleibt, Fehler wird angezeigt.
	h.SetNetzentgelteQuelle(srv.URL+"/fehlt", srv.Client())
	if err := h.AktualisiereNetzentgelte(ctx); err == nil {
		t.Fatal("Fehler erwartet")
	}
	a = lese(asAdmin("GET", "/netzentgelte", ""))
	if a.Quelle.Version != "v2" || a.Quelle.Fehler == "" || len(a.Bereiche) == 0 || len(a.Bereiche[0].Pakete) == 0 {
		t.Errorf("nach Abruffehler: %+v", a.Quelle)
	}
}
