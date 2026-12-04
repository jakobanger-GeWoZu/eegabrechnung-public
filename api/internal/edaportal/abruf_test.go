package edaportal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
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
	mu             sync.Mutex
	nachrichten    []portalNachricht // Reihenfolge wie im Portal: neueste zuerst
	logins         int
	payloadAbrufe  map[string]int
	tokenUngueltig bool // nächster Datenaufruf antwortet 401
	passwort       string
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
		const proSeite = 2
		letzte := (len(p.nachrichten) + proSeite - 1) / proSeite
		var data []map[string]any
		for i := (seite - 1) * proSeite; i < seite*proSeite && i < len(p.nachrichten); i++ {
			n := p.nachrichten[i]
			data = append(data, map[string]any{"messageId": n.id, "conversationId": "C1", "messageCode": MessageCodeDaten,
				"meterPoint": n.zp, "createdAt": n.erstellt})
		}
		if data == nil {
			data = []map[string]any{}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data, "meta": map[string]any{
			"current_page": seite, "last_page": letzte, "per_page": proSeite, "total": len(p.nachrichten)}})
	})
	mux.HandleFunc("GET /api/pwa/processMonitor/energycommunities/{id}/messagesIn/payload/{msg}", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		p.mu.Lock()
		p.payloadAbrufe[r.PathValue("msg")]++
		p.mu.Unlock()
		for _, n := range p.nachrichten {
			if n.id == r.PathValue("msg") {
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
func (s *speicherImSpeicher) BekannteNachrichten(_ context.Context, _ uuid.UUID, ids []string) (map[string]repository.EDAPortalNachrichtStand, error) {
	out := map[string]repository.EDAPortalNachrichtStand{}
	for _, id := range ids {
		if n, ok := s.nachrichten[id]; ok {
			out[id] = repository.EDAPortalNachrichtStand{Status: n.Status, Versuche: s.versuche[id]}
		}
	}
	return out, nil
}
func (s *speicherImSpeicher) MerkeNachricht(_ context.Context, _, _ uuid.UUID, n repository.EDAPortalNachricht) error {
	s.nachrichten[n.MessageID] = n
	s.versuche[n.MessageID]++
	return nil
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
	mu    sync.Mutex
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
	}
	ta.dienst = &Dienst{
		Speicher: ta.speicher,
		EEG:      func(context.Context, uuid.UUID) (*domain.EEG, error) { return ta.eeg, nil },
		ZaehlpunktZurZeit: func(_ context.Context, _ uuid.UUID, zp string, _ time.Time) (*domain.MeterPoint, error) {
			id, ok := ta.speicher.zaehlpunkte[zp]
			if !ok {
				return nil, errors.New("not found")
			}
			return &domain.MeterPoint{ID: id, Zaehlpunkt: zp}, nil
		},
		Schreibe: func(_ context.Context, r []domain.EnergyReading) (int, error) {
			ta.mu.Lock()
			defer ta.mu.Unlock()
			ta.werte = append(ta.werte, r...)
			return len(r), nil
		},
		NeuerClient: func(email, pw string) *Client {
			c := NewClient(email, pw)
			c.LoginBasis, c.APIBasis, c.Pause = srv.URL, srv.URL, 0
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
		{"M3", zpFremd, "2026-11-11T08:00:00.000000Z", crXML("M3", zpFremd, "PROD", "L1", map[string][2]float64{"1-1:1.9.0 G.01": {1, 1}})},
		{"M2", zpErzeuger, "2026-11-11T07:00:00.000000Z", crXML("M2", zpErzeuger, "PROD", "L1", map[string][2]float64{
			"1-1:2.9.0 G.01": {2, 4}, "1-1:2.9.0 G.01T": {1.5, 3}, "1-1:2.9.0 P.01T": {0.5, 1}})},
		{"M1", zpBezug, "2026-11-11T06:00:00.000000Z", crXML("M1", zpBezug, "PROD", "L1", map[string][2]float64{
			"1-1:1.9.0 G.01": {0.4, 0.6}, "1-1:2.9.0 G.02": {0.3, 0.3}, "1-1:2.9.0 G.03": {0.2, 0.25}})},
	}
	a := ta.lauf(t, nil)
	if a.Status != "fertig" {
		t.Fatalf("Status %q, Meldung %q", a.Status, a.Meldung)
	}
	if a.Nachrichten != 3 || a.Eingelesen != 2 || a.OhneZaehlpunkt != 1 || a.Seiten != 2 {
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
	ta.portal.nachrichten = []portalNachricht{{"M1", zpBezug, "2026-11-11T06:00:00Z", crXML("M1", zpBezug, "PROD", "L1", map[string][2]float64{"1-1:1.9.0 G.01": {1, 1}})}}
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
		{"M1", zpBezug, "2026-11-11T06:00:00Z", crXML("M1", zpBezug, "SIMU", "L1", map[string][2]float64{"1-1:1.9.0 G.01": {1, 1}})},
		{"M2", zpBezug, "2026-11-11T07:00:00Z", boese},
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
	ta.portal.nachrichten = []portalNachricht{{"M1", zpBezug, "2026-11-11T06:00:00Z", crXML("M1", zpBezug, "PROD", "L1", map[string][2]float64{"1-1:1.9.0 G.01": {1, 1}})}}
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
