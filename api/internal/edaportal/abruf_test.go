package edaportal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lutzerb/eegabrechnung/internal/domain"
	"github.com/lutzerb/eegabrechnung/internal/repository"
)

const (
	zpBezug    = "AT0020000000000000000000020089835"
	zpErzeuger = "AT0020000000000000000000020089836"
	zpFremd    = "AT0020000000000000000000099999999"
	ecid       = "AT00200000000RC105970000000001289"
	portalID   = "AbCdEf0123456789"
)

// crXML baut einen ConsumptionRecord mit zwei Viertelstunden ab 00:00 Wiener Winterzeit.
func crXML(msgID, zp, mode, mm string, codes map[string][2]float64) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<?xml version="1.0" encoding="UTF-8"?>
<cr:ConsumptionRecord xmlns:cr="http://www.ebutilities.at/schemata/customerprocesses/consumptionrecord/01p41" xmlns:ct="http://www.ebutilities.at/schemata/customerprocesses/common/types/01p20">
<cr:MarketParticipantDirectory DocumentMode="%s"><ct:RoutingHeader>
<ct:Sender><ct:MessageAddress>AT002000</ct:MessageAddress></ct:Sender>
<ct:Receiver><ct:MessageAddress>RC105970</ct:MessageAddress></ct:Receiver>
</ct:RoutingHeader><cr:MessageCode>DATEN_CRMSG</cr:MessageCode></cr:MarketParticipantDirectory>
<cr:ProcessDirectory><ct:MessageId>%s</ct:MessageId><ct:ConversationId>C1</ct:ConversationId>
<ct:MeteringPoint>%s</ct:MeteringPoint><cr:ECID>%s</cr:ECID>
<cr:Energy><cr:MeteringPeriodStart>2026-11-10T00:00:00+01:00</cr:MeteringPeriodStart>
<cr:MeteringPeriodEnd>2026-11-10T00:30:00+01:00</cr:MeteringPeriodEnd>
<cr:MeteringIntervall>QH</cr:MeteringIntervall><cr:NumberOfMeteringIntervall>2</cr:NumberOfMeteringIntervall>`, mode, msgID, zp, ecid)
	for code, v := range codes {
		fmt.Fprintf(&b, `<cr:EnergyData MeterCode="%s" UOM="KWH">
<cr:EP><cr:DTF>2026-11-10T00:00:00+01:00</cr:DTF><cr:MM>%s</cr:MM><cr:BQ>%g</cr:BQ></cr:EP>
<cr:EP><cr:DTF>2026-11-10T00:15:00+01:00</cr:DTF><cr:MM>%s</cr:MM><cr:BQ>%g</cr:BQ></cr:EP>
</cr:EnergyData>`, code, mm, v[0], mm, v[1])
	}
	b.WriteString(`</cr:Energy></cr:ProcessDirectory></cr:ConsumptionRecord>`)
	return b.String()
}

type portalNachricht struct {
	id, zp, erstellt, xml string
}

// scheinPortal ahmt die bestätigten Adressen des EDA-Portals nach.
type scheinPortal struct {
	mu              sync.Mutex
	nachrichten     []portalNachricht // Reihenfolge wie im Portal: neueste zuerst
	logins          int
	payloadAbrufe   map[string]int
	tokenUngueltig  bool // nächster Datenaufruf antwortet 401
	passwort        string
	stoerungen      int    // so viele Nachrichten-Abrufe antworten 503
	kaputtAb        string // ab dieser Nachricht antwortet der Abruf immer 503
	ohneLetzteSeite bool
	fehlt           map[string]bool // Payload dieser Nachrichten antwortet 404   // Liste ohne meta.last_page
}

func (p *scheinPortal) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/login", func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["email"] != "konto@beispiel.at" || body["password"] != p.passwort {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		p.logins++
		_ = json.NewEncoder(w).Encode(map[string]any{"token": fmt.Sprintf("tok%d", p.logins), "exp": 1, "user": map[string]any{}})
	})
	auth := func(w http.ResponseWriter, r *http.Request) bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.tokenUngueltig || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer tok") {
			p.tokenUngueltig = false
			w.WriteHeader(http.StatusUnauthorized)
			return false
		}
		return true
	}
	mux.HandleFunc("GET /api/pwa/energycommunities", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{
			{"id": "XXXXXXXXXXXXXXXX", "name": "RC999999"},
			{"id": portalID, "name": "RC105970", "energy_community_id": "RC105970", "ecid": ecid},
		}})
	})
	mux.HandleFunc("GET /api/pwa/energycommunities/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		gen := true
		_ = json.NewEncoder(w).Encode(map[string]any{"name": "RC105970", "meterpoints": []map[string]any{
			{"id": "m1", "name": zpBezug, "isGenerator": false, "ecState": "accepted",
				"participant": map[string]any{"firstName": "Hans", "lastName": "Muster"},
				"history":     []map[string]any{{"dateFrom": "2026-05-01", "dateTo": "9999-12-31", "participationFactor": 100}}},
			{"id": "m2", "name": zpErzeuger, "isGenerator": gen, "ecState": "accepted"},
		}})
	})
	mux.HandleFunc("GET /api/pwa/processMonitor/energycommunities/{id}/messagesIn", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		if r.URL.Query().Get("messageCode") != MessageCodeDaten {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		seite := 1
		fmt.Sscan(r.URL.Query().Get("page"), &seite)
		// from/to filtern nach dem Eingangstag (wie das Portal).
		von, bis := r.URL.Query().Get("from"), r.URL.Query().Get("to")
		var passend []portalNachricht
		for _, n := range p.nachrichten {
			if tag := n.erstellt[:10]; (von == "" || tag >= von) && (bis == "" || tag <= bis) {
				passend = append(passend, n)
			}
		}
		const proSeite = 2
		letzte := (len(passend) + proSeite - 1) / proSeite
		var data []map[string]any
		for i := (seite - 1) * proSeite; i < seite*proSeite && i < len(passend); i++ {
			n := passend[i]
			data = append(data, map[string]any{"messageId": n.id, "conversationId": "C1", "messageCode": MessageCodeDaten,
				"meterPoint": n.zp, "createdAt": n.erstellt})
		}
		if data == nil {
			data = []map[string]any{}
		}
		meta := map[string]any{"current_page": seite, "last_page": letzte, "per_page": proSeite, "total": len(passend)}
		p.mu.Lock()
		if p.ohneLetzteSeite {
			delete(meta, "last_page")
		}
		p.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data, "meta": meta})
	})
	mux.HandleFunc("GET /api/pwa/processMonitor/energycommunities/{id}/messagesIn/payload/{msg}", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		p.mu.Lock()
		p.payloadAbrufe[r.PathValue("msg")]++
		stoerung := p.stoerungen > 0 || (p.kaputtAb != "" && r.PathValue("msg") >= p.kaputtAb)
		if p.stoerungen > 0 {
			p.stoerungen--
		}
		p.mu.Unlock()
		if stoerung {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		p.mu.Lock()
		weg := p.fehlt[r.PathValue("msg")]
		p.mu.Unlock()
		for _, n := range p.nachrichten {
			if n.id == r.PathValue("msg") && !weg {
				w.Header().Set("Content-Type", "application/xml")
				_, _ = w.Write([]byte(n.xml))
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	})
	return mux
}

// speicherImSpeicher ersetzt die Datenbank.
type speicherImSpeicher struct {
	mu          sync.Mutex
	zugang      *repository.EDAPortalZugang
	abrufe      map[uuid.UUID]*repository.EDAPortalAbruf
	nachrichten map[string]repository.EDAPortalNachricht
	versuche    map[string]int
	zaehlpunkte map[string]uuid.UUID
	// ab: „Registriert seit“ je Zählpunkt (fehlt = unbegrenzt).
	ab         map[string]time.Time
	stand      map[string]string    // Zählpunkt-Stand beim letzten Merken je Nachricht
	bearbeitet map[string]time.Time // aktualisiert_am je Nachricht
}

// zpStand ahmt die Prüfsumme der Zählpunkt-Zeilen nach.
func (s *speicherImSpeicher) zpStand(zp string) string {
	id, ok := s.zaehlpunkte[zp]
	if !ok {
		return "-"
	}
	return id.String() + s.ab[zp].String()
}

func (s *speicherImSpeicher) Zugang(context.Context, uuid.UUID) (*repository.EDAPortalZugang, error) {
	if s.zugang == nil {
		return nil, nil
	}
	z := *s.zugang
	return &z, nil
}
func (s *speicherImSpeicher) MerkePortalID(_ context.Context, _ uuid.UUID, id string) error {
	s.zugang.PortalID = id
	return nil
}
func (s *speicherImSpeicher) StarteAbruf(_ context.Context, eegID uuid.UUID, ausloeser string, _ *uuid.UUID, von, bis time.Time) (*repository.EDAPortalAbruf, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.abrufe {
		if a.Status == "laeuft" {
			return nil, repository.ErrEDAPortalAbrufLaeuft
		}
	}
	a := &repository.EDAPortalAbruf{ID: uuid.New(), EegID: eegID, Status: "laeuft", Ausloeser: ausloeser,
		Von: von.Format("2006-01-02"), Bis: bis.Format("2006-01-02"), GestartetAm: time.Now()}
	s.abrufe[a.ID] = a
	k := *a
	return &k, nil
}
func (s *speicherImSpeicher) AktualisiereAbruf(_ context.Context, a *repository.EDAPortalAbruf) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := *a
	s.abrufe[a.ID] = &k
	return nil
}
func (s *speicherImSpeicher) LetzterErfolg(context.Context, uuid.UUID) (*time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var t *time.Time
	for _, a := range s.abrufe {
		if a.Status == "fertig" && (t == nil || a.GestartetAm.After(*t)) {
			g := a.GestartetAm
			t = &g
		}
	}
	return t, nil
}
func (s *speicherImSpeicher) Fortsetzung(_ context.Context, _ uuid.UUID, ab time.Time, nach *time.Time) (*time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var t *time.Time
	for _, a := range s.abrufe {
		if a.FertigBis == nil || a.Von > ab.Format("2006-01-02") || (nach != nil && !a.GestartetAm.After(*nach)) {
			continue
		}
		f, _ := time.Parse("2006-01-02", *a.FertigBis)
		if t == nil || f.After(*t) {
			t = &f
		}
	}
	return t, nil
}
func (s *speicherImSpeicher) BekannteNachrichten(_ context.Context, _ uuid.UUID, ids []string) (map[string]repository.EDAPortalNachrichtStand, error) {
	out := map[string]repository.EDAPortalNachrichtStand{}
	for _, id := range ids {
		if n, ok := s.nachrichten[id]; ok {
			out[id] = repository.EDAPortalNachrichtStand{Status: n.Status, Versuche: s.versuche[id],
				Nachholen: (n.Status == "ohne_zaehlpunkt" || n.Status == "teilweise") && s.stand[id] != s.zpStand(n.Zaehlpunkt)}
		}
	}
	return out, nil
}
func (s *speicherImSpeicher) MerkeNachricht(_ context.Context, _, _ uuid.UUID, n repository.EDAPortalNachricht) error {
	if alt, ok := s.nachrichten[n.MessageID]; ok && n.Zaehlpunkt == "" {
		n.Zaehlpunkt = alt.Zaehlpunkt
	}
	s.nachrichten[n.MessageID] = n
	s.versuche[n.MessageID]++
	s.stand[n.MessageID] = s.zpStand(n.Zaehlpunkt)
	s.bearbeitet[n.MessageID] = time.Now()
	return nil
}
func (s *speicherImSpeicher) OffeneNachrichten(_ context.Context, _ uuid.UUID, vor time.Time, maxV, limit int) ([]repository.EDAPortalNachricht, error) {
	var out []repository.EDAPortalNachricht
	for id, n := range s.nachrichten {
		if !s.bearbeitet[id].Before(vor) {
			continue
		}
		offen := (n.Status == "fehler" && s.versuche[id] < maxV) ||
			((n.Status == "ohne_zaehlpunkt" || n.Status == "teilweise") && s.stand[id] != s.zpStand(n.Zaehlpunkt))
		if offen {
			n.Versuche = s.versuche[id]
			out = append(out, n)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PortalErstellt.Before(*out[j].PortalErstellt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
func (s *speicherImSpeicher) NeuereNachricht(_ context.Context, _ uuid.UUID, zp, id string, erstellt, erster, letzter time.Time) (bool, error) {
	for mid, n := range s.nachrichten {
		if mid != id && n.Zaehlpunkt == zp && (n.Status == "eingelesen" || n.Status == "teilweise") &&
			n.PortalErstellt != nil && n.PortalErstellt.After(erstellt) &&
			n.ErsterWert != nil && !n.ErsterWert.After(letzter) && !n.LetzterWert.Before(erster) {
			return true, nil
		}
	}
	return false, nil
}
func (s *speicherImSpeicher) ZaehlpunktBekannt(_ context.Context, _ uuid.UUID, zp string) (bool, error) {
	_, ok := s.zaehlpunkte[zp]
	return ok, nil
}
func (s *speicherImSpeicher) FaelligeAutoAbrufe(context.Context, time.Duration, time.Duration) ([]uuid.UUID, error) {
	return nil, nil
}

type testAufbau struct {
	portal   *scheinPortal
	speicher *speicherImSpeicher
	dienst   *Dienst
	eeg      *domain.EEG
	// geschrieben in Schreib-Reihenfolge
	werte []domain.EnergyReading
	// je Schreibaufruf: nur strikt bessere Qualität ersetzen?
	nurEchtBesser []bool
	mu            sync.Mutex
}

func aufbau(t *testing.T) *testAufbau {
	t.Helper()
	ta := &testAufbau{
		portal: &scheinPortal{payloadAbrufe: map[string]int{}, passwort: "geheim"},
		eeg:    &domain.EEG{ID: uuid.New(), EdaMarktpartnerID: "RC105970", GemeinschaftID: ecid},
	}
	srv := httptest.NewServer(ta.portal.handler())
	t.Cleanup(srv.Close)
	ta.speicher = &speicherImSpeicher{
		zugang:      &repository.EDAPortalZugang{Aktiv: true, Email: "konto@beispiel.at", Passwort: "geheim", PasswortGesetzt: true},
		abrufe:      map[uuid.UUID]*repository.EDAPortalAbruf{},
		nachrichten: map[string]repository.EDAPortalNachricht{},
		versuche:    map[string]int{},
		zaehlpunkte: map[string]uuid.UUID{zpBezug: uuid.New(), zpErzeuger: uuid.New()},
		ab:          map[string]time.Time{},
		stand:       map[string]string{},
		bearbeitet:  map[string]time.Time{},
	}
	ta.dienst = &Dienst{
		Speicher: ta.speicher,
		EEG:      func(context.Context, uuid.UUID) (*domain.EEG, error) { return ta.eeg, nil },
		ZaehlpunktZurZeit: func(_ context.Context, _ uuid.UUID, zp string, ts time.Time) (*domain.MeterPoint, error) {
			id, ok := ta.speicher.zaehlpunkte[zp]
			if !ok || ts.Before(ta.speicher.ab[zp]) {
				return nil, errors.New("not found")
			}
			return &domain.MeterPoint{ID: id, Zaehlpunkt: zp}, nil
		},
		Schreibe: func(_ context.Context, r []domain.EnergyReading, nurEchtBesser bool) (int, error) {
			ta.mu.Lock()
			defer ta.mu.Unlock()
			ta.werte = append(ta.werte, r...)
			ta.nurEchtBesser = append(ta.nurEchtBesser, nurEchtBesser)
			return len(r), nil
		},
		NeuerClient: func(email, pw string) *Client {
			c := NewClient(email, pw)
			c.LoginBasis, c.APIBasis, c.Pause, c.Wartezeiten = srv.URL, srv.URL, 0, nil
			c.HTTP = NeuerHTTPClient()
			return c
		},
	}
	return ta
}

func (ta *testAufbau) lauf(t *testing.T, von *time.Time) *repository.EDAPortalAbruf {
	t.Helper()
	a, err := ta.dienst.Starte(context.Background(), ta.eeg.ID, "manuell", nil, von)
	if err != nil {
		t.Fatalf("Starte: %v", err)
	}
	ta.dienst.Warte()
	return ta.speicher.abrufe[a.ID]
}

func nah(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestAbrufLiestNachrichtenEin(t *testing.T) {
	ta := aufbau(t)
	ta.portal.nachrichten = []portalNachricht{
		{"M3", zpFremd, heute + "T08:00:00.000000Z", crXML("M3", zpFremd, "PROD", "L1", map[string][2]float64{"1-1:1.9.0 G.01": {1, 1}})},
		{"M2", zpErzeuger, heute + "T07:00:00.000000Z", crXML("M2", zpErzeuger, "PROD", "L1", map[string][2]float64{
			"1-1:2.9.0 G.01": {2, 4}, "1-1:2.9.0 G.01T": {1.5, 3}, "1-1:2.9.0 P.01T": {0.5, 1}})},
		{"M1", zpBezug, heute + "T06:00:00.000000Z", crXML("M1", zpBezug, "PROD", "L1", map[string][2]float64{
			"1-1:1.9.0 G.01": {0.4, 0.6}, "1-1:2.9.0 G.02": {0.3, 0.3}, "1-1:2.9.0 G.03": {0.2, 0.25}})},
	}
	a := ta.lauf(t, nil)
	if a.Status != "fertig" {
		t.Fatalf("Status %q, Meldung %q", a.Status, a.Meldung)
	}
	if a.Nachrichten != 3 || a.Eingelesen != 2 || a.OhneZaehlpunkt != 1 || a.Abschnitte < 2 || a.Abschnitt != a.Abschnitte ||
		a.FertigBis == nil || *a.FertigBis != a.Bis {
		t.Fatalf("Zähler: %+v", a)
	}
	if len(a.ZaehlpunkteFehlen) != 1 || a.ZaehlpunkteFehlen[0] != zpFremd {
		t.Fatalf("fehlende Zählpunkte: %v", a.ZaehlpunkteFehlen)
	}
	if ta.portal.payloadAbrufe["M3"] != 0 {
		t.Fatal("Nachricht eines unbekannten Zählpunkts wurde geholt")
	}
	if ta.speicher.zugang.PortalID != portalID {
		t.Fatalf("Portal-ID nicht über RC-Nummer gefunden: %q", ta.speicher.zugang.PortalID)
	}
	if a.Von != FruehesterTag.Format("2006-01-02") {
		t.Fatalf("erster Abruf sollte alles holen, von=%s", a.Von)
	}
	if a.ErsterTag == nil || *a.ErsterTag != "2026-11-10" {
		t.Fatalf("erster Tag: %v", a.ErsterTag)
	}
	// Reihenfolge nach Eingang: M1 (06:00) vor M2 (07:00).
	if len(ta.werte) != 4 || ta.werte[0].MeterPointID != ta.speicher.zaehlpunkte[zpBezug] {
		t.Fatalf("Werte/Reihenfolge: %+v", ta.werte)
	}
	beginn := time.Date(2026, 11, 9, 23, 0, 0, 0, time.UTC) // 00:00 Wiener Winterzeit
	for _, r := range ta.werte {
		if r.Source != "eda" {
			t.Fatalf("Quelle %q", r.Source)
		}
		if !r.Ts.Equal(beginn) && !r.Ts.Equal(beginn.Add(15*time.Minute)) {
			t.Fatalf("Zeitstempel nicht in UTC umgerechnet: %v", r.Ts)
		}
		switch {
		case r.MeterPointID == ta.speicher.zaehlpunkte[zpBezug] && r.Ts.Equal(beginn):
			if !nah(r.WhTotal, 0.4) || !nah(r.WhSelf, 0.2) || !nah(r.WhCommunity, 0.3) {
				t.Fatalf("Bezug falsch zugeordnet: %+v", r)
			}
		case r.MeterPointID == ta.speicher.zaehlpunkte[zpErzeuger] && r.Ts.Equal(beginn):
			// Einspeisung in die Gemeinschaft = G.01T − P.01T, Rest = P.01T
			if !nah(r.WhCommunity, 1.0) || !nah(r.WhSelf, 0.5) {
				t.Fatalf("Einspeisung falsch zugeordnet: %+v", r)
			}
		}
	}

	// Zweiter Abruf: nichts Neues, keine Nachricht wird erneut geholt.
	vorher := ta.portal.payloadAbrufe["M1"] + ta.portal.payloadAbrufe["M2"]
	b := ta.lauf(t, nil)
	if b.Status != "fertig" || b.Bekannt != 2 || b.Eingelesen != 0 {
		t.Fatalf("zweiter Abruf: %+v", b)
	}
	if ta.portal.payloadAbrufe["M1"]+ta.portal.payloadAbrufe["M2"] != vorher {
		t.Fatal("bekannte Nachrichten wurden erneut geholt")
	}
	if b.Von == FruehesterTag.Format("2006-01-02") {
		t.Fatal("Folgeabruf sollte nur ab dem letzten Abruf fragen")
	}

	// Zählpunkt kommt später dazu: jetzt wird die Nachricht geholt.
	ta.speicher.zaehlpunkte[zpFremd] = uuid.New()
	c := ta.lauf(t, nil)
	if c.Eingelesen != 1 || ta.portal.payloadAbrufe["M3"] != 1 {
		t.Fatalf("nachträglich angelegter Zählpunkt: %+v", c)
	}
}

func TestAbrufNeuerAnmeldungBei401(t *testing.T) {
	ta := aufbau(t)
	ta.portal.nachrichten = []portalNachricht{{"M1", zpBezug, heute + "T06:00:00Z", crXML("M1", zpBezug, "PROD", "L1", map[string][2]float64{"1-1:1.9.0 G.01": {1, 1}})}}
	ta.portal.tokenUngueltig = true
	// Erste Anmeldung klappt, der erste Datenaufruf meldet 401 → einmal neu anmelden.
	a := ta.lauf(t, nil)
	if a.Status != "fertig" || ta.portal.logins != 2 {
		t.Fatalf("Status %q, Anmeldungen %d", a.Status, ta.portal.logins)
	}
}

func TestAbrufFalschesPasswort(t *testing.T) {
	ta := aufbau(t)
	ta.speicher.zugang.Passwort = "falsch"
	a := ta.lauf(t, nil)
	if a.Status != "fehler" || a.Meldung != ErrAnmeldung.Error() {
		t.Fatalf("Status %q, Meldung %q", a.Status, a.Meldung)
	}
}

func TestAbrufUeberspringtSIMUUndDTD(t *testing.T) {
	ta := aufbau(t)
	boese := `<?xml version="1.0"?><!DOCTYPE x [<!ENTITY a "b">]>` + crXML("M2", zpBezug, "PROD", "L1", map[string][2]float64{"1-1:1.9.0 G.01": {1, 1}})[len(`<?xml version="1.0" encoding="UTF-8"?>`):]
	ta.portal.nachrichten = []portalNachricht{
		{"M1", zpBezug, heute + "T06:00:00Z", crXML("M1", zpBezug, "SIMU", "L1", map[string][2]float64{"1-1:1.9.0 G.01": {1, 1}})},
		{"M2", zpBezug, heute + "T07:00:00Z", boese},
	}
	a := ta.lauf(t, nil)
	if a.Status != "fertig" || a.Uebersprungen != 1 || a.Fehlerhaft != 1 || len(ta.werte) != 0 {
		t.Fatalf("%+v, Werte %d", a, len(ta.werte))
	}
	// Die fehlerhafte Nachricht wird beim nächsten Abruf erneut versucht, höchstens 3-mal.
	ta.lauf(t, nil)
	ta.lauf(t, nil)
	d := ta.lauf(t, nil)
	if ta.portal.payloadAbrufe["M2"] != 3 || d.Bekannt != 2 {
		t.Fatalf("Versuche: %d, %+v", ta.portal.payloadAbrufe["M2"], d)
	}
}

func TestAbrufFremdeGemeinschaft(t *testing.T) {
	ta := aufbau(t)
	ta.eeg.GemeinschaftID = "AT00200000000RC111111000000000001"
	ta.portal.nachrichten = []portalNachricht{{"M1", zpBezug, heute + "T06:00:00Z", crXML("M1", zpBezug, "PROD", "L1", map[string][2]float64{"1-1:1.9.0 G.01": {1, 1}})}}
	a := ta.lauf(t, nil)
	if a.Uebersprungen != 1 || len(ta.werte) != 0 {
		t.Fatalf("Nachricht einer fremden Gemeinschaft eingelesen: %+v", a)
	}
}

func TestAbrufNurEinerGleichzeitig(t *testing.T) {
	ta := aufbau(t)
	ta.speicher.abrufe[uuid.New()] = &repository.EDAPortalAbruf{Status: "laeuft"}
	if _, err := ta.dienst.Starte(context.Background(), ta.eeg.ID, "manuell", nil, nil); !errors.Is(err, ErrLaeuftSchon) {
		t.Fatalf("erwartet ErrLaeuftSchon, bekommen %v", err)
	}
}

func TestAbrufOhneZugang(t *testing.T) {
	ta := aufbau(t)
	ta.speicher.zugang.Aktiv = false
	if _, err := ta.dienst.Starte(context.Background(), ta.eeg.ID, "manuell", nil, nil); !errors.Is(err, ErrNichtEingerichtet) {
		t.Fatalf("erwartet ErrNichtEingerichtet, bekommen %v", err)
	}
}

func TestClientFolgtKeinerWeiterleitung(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://example.invalid/", http.StatusFound)
	}))
	defer srv.Close()
	c := NewClient("a@b.at", "x")
	c.LoginBasis, c.APIBasis, c.Pause = srv.URL, srv.URL, 0
	if err := c.Anmelden(context.Background()); !errors.Is(err, ErrPortalGeaendert) {
		t.Fatalf("erwartet ErrPortalGeaendert, bekommen %v", err)
	}
}

func TestClientZaehlpunkteUndFaktor(t *testing.T) {
	ta := aufbau(t)
	c := ta.dienst.NeuerClient("konto@beispiel.at", "geheim")
	zps, err := c.Zaehlpunkte(context.Background(), portalID)
	if err != nil {
		t.Fatal(err)
	}
	if len(zps) != 2 || zps[0].Teilnehmer != "Hans Muster" || len(zps[0].Faktoren) != 1 ||
		zps[0].Faktoren[0].Bis != "" || zps[0].Faktoren[0].Faktor != 100 || zps[1].Erzeuger == nil || !*zps[1].Erzeuger {
		t.Fatalf("%+v", zps)
	}
	if _, err := c.Zaehlpunkte(context.Background(), "../x"); !errors.Is(err, ErrNichtGefunden) {
		t.Fatal("Pfad mit ../ wurde nicht abgelehnt")
	}
}

func TestAbschnitte(t *testing.T) {
	d := func(s string) time.Time { x, _ := time.Parse("2006-01-02", s); return x }
	ab := Abschnitte(d("2026-01-15"), d("2026-03-02"))
	if len(ab) != 3 || ab[0][0] != d("2026-01-15") || ab[0][1] != d("2026-01-31") ||
		ab[1][0] != d("2026-02-01") || ab[1][1] != d("2026-02-28") || ab[2][0] != d("2026-03-01") || ab[2][1] != d("2026-03-02") {
		t.Fatalf("%v", ab)
	}
	if ab := Abschnitte(d("2026-03-02"), d("2026-03-02")); len(ab) != 1 {
		t.Fatalf("ein Tag: %v", ab)
	}
}

func TestAbrufWiederholtBeiStoerung(t *testing.T) {
	ta := aufbau(t)
	alt := ta.dienst.NeuerClient
	ta.dienst.NeuerClient = func(e, p string) *Client {
		c := alt(e, p)
		c.Wartezeiten = []time.Duration{time.Millisecond, time.Millisecond}
		return c
	}
	ta.portal.nachrichten = []portalNachricht{{"M1", zpBezug, heute + "T06:00:00Z", crXML("M1", zpBezug, "PROD", "L1", map[string][2]float64{"1-1:1.9.0 G.01": {1, 1}})}}
	ta.portal.stoerungen = 2
	a := ta.lauf(t, nil)
	if a.Status != "fertig" || a.Eingelesen != 1 || ta.portal.payloadAbrufe["M1"] != 3 {
		t.Fatalf("Status %q, eingelesen %d, Abrufe %d", a.Status, a.Eingelesen, ta.portal.payloadAbrufe["M1"])
	}
}

func TestAbrufSetztNachAbbruchFort(t *testing.T) {
	ta := aufbau(t)
	ta.portal.nachrichten = []portalNachricht{
		{"M3", zpBezug, "2026-11-11T06:00:00Z", crXML("M3", zpBezug, "PROD", "L1", map[string][2]float64{"1-1:1.9.0 G.01": {1, 1}})},
		{"M2", zpBezug, "2026-10-11T06:00:00Z", crXML("M2", zpBezug, "PROD", "L1", map[string][2]float64{"1-1:1.9.0 G.01": {1, 1}})},
		{"M1", zpBezug, "2026-09-11T06:00:00Z", crXML("M1", zpBezug, "PROD", "L1", map[string][2]float64{"1-1:1.9.0 G.01": {1, 1}})},
	}
	// Das Portal fällt bei der November-Nachricht aus: September und Oktober sind fertig.
	ta.portal.kaputtAb = "M3"
	a := ta.lauf(t, nil)
	if a.Status != "fehler" || a.Eingelesen != 2 || a.FertigBis == nil || *a.FertigBis != "2026-10-31" {
		t.Fatalf("erster Lauf: Status %q, eingelesen %d, fertig bis %v", a.Status, a.Eingelesen, a.FertigBis)
	}
	// Der nächste Abruf beginnt beim letzten fertigen Tag, nicht wieder 2024.
	ta.portal.kaputtAb = ""
	b := ta.lauf(t, nil)
	if b.Status != "fertig" || b.Von != "2026-10-31" || b.Eingelesen != 1 || ta.portal.payloadAbrufe["M1"] != 1 {
		t.Fatalf("Fortsetzung: Status %q, von %s, eingelesen %d, M1 %d", b.Status, b.Von, b.Eingelesen, ta.portal.payloadAbrufe["M1"])
	}
}

// heute: Eingangstag der Testnachrichten (Folgeabrufe fragen nur die letzten Tage ab).
var heute = time.Now().In(wien).Format("2006-01-02")

// Fehlt meta.last_page, darf der Abruf nicht still nur die erste Seite lesen.
func TestAbrufOhneLetzteSeite(t *testing.T) {
	ta := aufbau(t)
	ta.portal.ohneLetzteSeite = true
	xml := func(id string) string {
		return crXML(id, zpBezug, "PROD", "L1", map[string][2]float64{"1-1:1.9.0 G.01": {1, 1}})
	}
	// Eine Nachricht: passt auf die erste Seite, total bestätigt die Vollständigkeit.
	ta.portal.nachrichten = []portalNachricht{{"M1", zpBezug, heute + "T08:00:00.000000Z", xml("M1")}}
	a := ta.lauf(t, nil)
	if a.Status != "fertig" || a.Eingelesen != 1 {
		t.Fatalf("eine Seite: %s %q eingelesen=%d", a.Status, a.Meldung, a.Eingelesen)
	}
	// Drei Nachrichten bei zwei je Seite: ohne Seitenzahl nicht erkennbar → Fehler.
	ta.portal.nachrichten = append(ta.portal.nachrichten,
		portalNachricht{"M2", zpBezug, heute + "T09:00:00.000000Z", xml("M2")},
		portalNachricht{"M3", zpBezug, heute + "T10:00:00.000000Z", xml("M3")})
	a = ta.lauf(t, nil)
	if a.Status != "fehler" || a.Meldung != ErrPortalGeaendert.Error() {
		t.Fatalf("mehrere Seiten ohne last_page: %s %q", a.Status, a.Meldung)
	}
}

func TestAbrufPasswortUnlesbar(t *testing.T) {
	ta := aufbau(t)
	ta.speicher.zugang.Passwort, ta.speicher.zugang.PasswortGesetzt, ta.speicher.zugang.PasswortUnlesbar = "", false, true
	if _, err := ta.dienst.Starte(context.Background(), ta.eeg.ID, "manuell", nil, nil); !errors.Is(err, ErrPasswortUnlesbar) {
		t.Fatalf("erwartet ErrPasswortUnlesbar, bekommen %v", err)
	}
}

// Offene Nachrichten werden über ihre ID nachgeholt, auch wenn sie nicht mehr im
// Abrufzeitraum liegen — sobald sich der Zählpunkt in der Plattform ändert.
func TestAbrufHoltOffeneNachrichtenAusserhalbDesZeitraums(t *testing.T) {
	ta := aufbau(t)
	alt := "2026-11-10T06:00:00Z"
	ta.portal.nachrichten = []portalNachricht{{"M1", zpFremd, alt, crXML("M1", zpFremd, "PROD", "L1", map[string][2]float64{"1-1:1.9.0 G.01": {1, 1}})}}
	a := ta.lauf(t, nil)
	if a.OhneZaehlpunkt != 1 || ta.portal.payloadAbrufe["M1"] != 0 {
		t.Fatalf("erster Abruf: %+v", a)
	}
	ab := time.Now().In(wien)
	vonHeute := time.Date(ab.Year(), ab.Month(), ab.Day(), 0, 0, 0, 0, time.UTC)

	// Ohne Änderung am Zählpunkt: nichts nachzuholen, kein Aufruf beim Portal.
	b := ta.lauf(t, &vonHeute)
	if b.Nachgeholt != 0 || ta.portal.payloadAbrufe["M1"] != 0 {
		t.Fatalf("ohne Änderung: %+v", b)
	}

	// Zählpunkt angelegt: Die Nachricht liegt außerhalb des Zeitraums und wird trotzdem geholt.
	ta.speicher.zaehlpunkte[zpFremd] = uuid.New()
	c := ta.lauf(t, &vonHeute)
	if c.Status != "fertig" || c.Nachgeholt != 1 || c.Eingelesen != 1 || ta.portal.payloadAbrufe["M1"] != 1 {
		t.Fatalf("nachgeholt: %+v, Abrufe %d", c, ta.portal.payloadAbrufe["M1"])
	}
	if ta.speicher.nachrichten["M1"].Status != "eingelesen" {
		t.Fatalf("Status %q", ta.speicher.nachrichten["M1"].Status)
	}
	// Danach ist nichts mehr offen.
	d := ta.lauf(t, &vonHeute)
	if d.Nachgeholt != 0 || ta.portal.payloadAbrufe["M1"] != 1 {
		t.Fatalf("erneut geholt: %+v", d)
	}
}

// Eine nur teilweise zuordenbare Nachricht gilt nicht als vollständig eingelesen: Nach der
// Korrektur von „Registriert seit“ wird sie nachgeholt.
func TestAbrufTeilweiseZuordenbar(t *testing.T) {
	ta := aufbau(t)
	// Erste Viertelstunde 23:00 UTC, zweite 23:15 UTC: angemeldet erst ab 23:10.
	ta.speicher.ab[zpBezug] = time.Date(2026, 11, 9, 23, 10, 0, 0, time.UTC)
	ta.portal.nachrichten = []portalNachricht{{"M1", zpBezug, "2026-11-10T06:00:00Z", crXML("M1", zpBezug, "PROD", "L1", map[string][2]float64{"1-1:1.9.0 G.01": {1, 2}})}}
	a := ta.lauf(t, nil)
	if a.Eingelesen != 1 || len(ta.werte) != 1 || len(a.ZaehlpunkteFehlen) != 1 {
		t.Fatalf("teilweise: %+v, Werte %d", a, len(ta.werte))
	}
	if st := ta.speicher.nachrichten["M1"].Status; st != "teilweise" {
		t.Fatalf("Status %q, erwartet teilweise", st)
	}
	// Ohne Änderung kein neuer Versuch.
	b := ta.lauf(t, nil)
	if ta.portal.payloadAbrufe["M1"] != 1 || b.Nachgeholt != 0 {
		t.Fatalf("ohne Änderung erneut geholt: %+v", b)
	}
	// „Registriert seit“ korrigiert: nachgeholt, jetzt vollständig (außerhalb des Zeitraums).
	ta.speicher.ab[zpBezug] = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	n := time.Now().In(wien)
	vonHeute := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
	c := ta.lauf(t, &vonHeute)
	if c.Nachgeholt != 1 || ta.portal.payloadAbrufe["M1"] != 2 || ta.speicher.nachrichten["M1"].Status != "eingelesen" {
		t.Fatalf("nach Korrektur: %+v, Status %q", c, ta.speicher.nachrichten["M1"].Status)
	}
	if len(ta.werte) != 3 {
		t.Fatalf("Werte nach Korrektur: %d, erwartet 1+2", len(ta.werte))
	}
}

// Eine ältere Nachricht, die erst nach einem Fehler eingelesen wird, ersetzt die Werte einer
// später erstellten, schon eingelesenen Nachricht bei gleicher Qualität nicht.
func TestAbrufAeltereNachrichtUeberschreibtNichtNeuere(t *testing.T) {
	ta := aufbau(t)
	ta.portal.fehlt = map[string]bool{"M1": true}
	ta.portal.nachrichten = []portalNachricht{
		{"M2", zpBezug, heute + "T07:00:00Z", crXML("M2", zpBezug, "PROD", "L1", map[string][2]float64{"1-1:1.9.0 G.01": {5, 5}})},
		{"M1", zpBezug, heute + "T06:00:00Z", crXML("M1", zpBezug, "PROD", "L1", map[string][2]float64{"1-1:1.9.0 G.01": {1, 1}})},
	}
	a := ta.lauf(t, nil)
	if a.Fehlerhaft != 1 || a.Eingelesen != 1 || len(ta.nurEchtBesser) != 1 || ta.nurEchtBesser[0] {
		t.Fatalf("erster Abruf: %+v %v", a, ta.nurEchtBesser)
	}
	ta.portal.mu.Lock()
	ta.portal.fehlt = nil
	ta.portal.mu.Unlock()
	b := ta.lauf(t, nil)
	if b.Eingelesen != 1 || len(ta.nurEchtBesser) != 2 || !ta.nurEchtBesser[1] {
		t.Fatalf("ältere Nachricht muss nur Lücken füllen: %+v %v", b, ta.nurEchtBesser)
	}
}
