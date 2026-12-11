package edaportal

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const ecmplistLokal = `<?xml version="1.0" encoding="UTF-8"?><ns0:ECMPList xmlns:ns0="http://www.ebutilities.at/schemata/customerprocesses/ecmplist/01p10" xmlns:ns1="http://www.ebutilities.at/schemata/customerprocesses/common/types/01p20"><ns0:MarketParticipantDirectory DocumentMode="PROD" Duplicate="false" SchemaVersion="01.10"><ns1:RoutingHeader><ns1:Sender AddressType="ECNumber"><ns1:MessageAddress>AT002000</ns1:MessageAddress></ns1:Sender><ns1:Receiver AddressType="ECNumber"><ns1:MessageAddress>RC100001</ns1:MessageAddress></ns1:Receiver><ns1:DocumentCreationDateTime>2026-03-02T03:00:51Z</ns1:DocumentCreationDateTime></ns1:RoutingHeader><ns1:Sector>01</ns1:Sector><ns0:MessageCode>SENDEN_ECP</ns0:MessageCode></ns0:MarketParticipantDirectory><ns0:ProcessDirectory><ns0:MessageId>AT002000202603020400505337687382069</ns0:MessageId><ns0:ConversationId>RC100001202603020300454170000000001</ns0:ConversationId><ns0:ProcessDate>2026-03-02</ns0:ProcessDate><ns0:ECID>AT00200000000RC100001000000000001</ns0:ECID><ns0:ECType>RC_L</ns0:ECType><ns0:ECDisModel>S</ns0:ECDisModel></ns0:ProcessDirectory></ns0:ECMPList>`

func TestArtAusECMPList(t *testing.T) {
	typ, dis := artAusECMPList([]byte(ecmplistLokal), "AT00200000000RC100001000000000001")
	if typ != "RC_L" || dis != "S" {
		t.Fatalf("got %q %q, want RC_L S", typ, dis)
	}
	// fremde Gemeinschaft
	if typ, _ := artAusECMPList([]byte(ecmplistLokal), "AT00200000000RC999999000000000001"); typ != "" {
		t.Fatalf("fremde ECID gelesen: %q", typ)
	}
	// DTD abgelehnt
	if typ, _ := artAusECMPList([]byte(`<!DOCTYPE x>`+ecmplistLokal), ""); typ != "" {
		t.Fatal("DTD nicht abgelehnt")
	}
	// kein ECMPList
	if typ, _ := artAusECMPList([]byte(`<ConsumptionRecord/>`), ""); typ != "" {
		t.Fatal("falscher Dokumenttyp gelesen")
	}
}

func TestArtAusFeldern(t *testing.T) {
	faelle := []struct {
		m    map[string]any
		want string
	}{
		{map[string]any{"ecType": "RC_L"}, "RC_L"},
		{map[string]any{"type": "regional"}, "RC_R"},
		{map[string]any{"shareType": "RC_R"}, "RC_R"},
		{map[string]any{"isLocal": true}, "RC_L"},
		{map[string]any{"isLocal": false}, "RC_R"},
		{map[string]any{"energyCommunity": map[string]any{"art": "Lokale EEG"}}, "RC_L"},
		{map[string]any{"name": "Regional"}, ""}, // ein Name sagt nichts über die Art
		{map[string]any{"name": "RC100001"}, ""},
		{map[string]any{}, ""},
	}
	for i, f := range faelle {
		if got := artAusFeldern(f.m); got != f.want {
			t.Errorf("Fall %d: %q, want %q", i, got, f.want)
		}
	}
}

func TestGemeinschaftsName(t *testing.T) {
	if got := gemeinschaftsName(map[string]any{"name": "RC100001", "title": "RC100001", "communityName": "EEG Sonnenhang"}); got != "EEG Sonnenhang" {
		t.Errorf("got %q", got)
	}
	if got := gemeinschaftsName(map[string]any{"energyCommunity": map[string]any{"displayName": "EEG Nord"}}); got != "EEG Nord" {
		t.Errorf("verschachtelt: got %q", got)
	}
	if got := gemeinschaftsName(map[string]any{"label": "AT00200000000RC100001000000000001"}); got != "" {
		t.Errorf("ECID als Name: %q", got)
	}
}

func TestBaueVorschauArtUndName(t *testing.T) {
	heute := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	g := Gemeinschaft{PortalID: "abc", RC: "RC100001", Name: "EEG aus Liste", Art: "RC_L"}
	v := BaueVorschau(g, &GemeinschaftStamm{DisModel: "D"}, heute)
	if v.Name != "EEG aus Liste" || v.EdaShareType != "RC_L" || v.DisModel != "D" {
		t.Fatalf("got name=%q art=%q dis=%q", v.Name, v.EdaShareType, v.DisModel)
	}
	v = BaueVorschau(Gemeinschaft{PortalID: "abc", RC: "RC100001"}, &GemeinschaftStamm{}, heute)
	if v.EdaShareType != "" {
		t.Fatalf("art erfunden: %q", v.EdaShareType)
	}
	gefunden := false
	for _, h := range v.Hinweise {
		if h == "Das Portal liefert nicht, ob die EEG lokal oder regional ist. Bitte unten auswählen." {
			gefunden = true
		}
	}
	if !gefunden {
		t.Fatal("Hinweis lokal/regional fehlt")
	}
	// GEA: keine Art
	v = BaueVorschau(Gemeinschaft{PortalID: "abc", RC: "GC100001", Art: "RC_L"}, &GemeinschaftStamm{}, heute)
	if v.EdaShareType != "" {
		t.Fatalf("GEA mit Art: %q", v.EdaShareType)
	}
}

func ecmpListMit(code, ecType string, eintraege string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><ns0:ECMPList xmlns:ns0="http://www.ebutilities.at/schemata/customerprocesses/ecmplist/01p10" xmlns:ns1="http://www.ebutilities.at/schemata/customerprocesses/common/types/01p20"><ns0:MarketParticipantDirectory DocumentMode="PROD" Duplicate="false" SchemaVersion="01.10"><ns1:RoutingHeader><ns1:Sender AddressType="ECNumber"><ns1:MessageAddress>AT002000</ns1:MessageAddress></ns1:Sender><ns1:Receiver AddressType="ECNumber"><ns1:MessageAddress>RC100001</ns1:MessageAddress></ns1:Receiver><ns1:DocumentCreationDateTime>2026-03-02T03:00:51Z</ns1:DocumentCreationDateTime></ns1:RoutingHeader><ns1:Sector>01</ns1:Sector><ns0:MessageCode>` + code + `</ns0:MessageCode></ns0:MarketParticipantDirectory><ns0:ProcessDirectory><ns0:MessageId>X1</ns0:MessageId><ns0:ConversationId>X2</ns0:ConversationId><ns0:ProcessDate>2026-03-02</ns0:ProcessDate><ns0:ECID>AT00200000000RC100001000000000001</ns0:ECID><ns0:ECType>` + ecType + `</ns0:ECType><ns0:ECDisModel>D</ns0:ECDisModel>` + eintraege + `</ns0:ProcessDirectory></ns0:ECMPList>`
}

func mpEintrag(zp, consent, von, richtung, kat string) string {
	k := ""
	if kat != "" {
		k = "<ns0:PlantCategory>" + kat + "</ns0:PlantCategory>"
	}
	return `<ns0:MPListData><ns0:MeteringPoint>` + zp + `</ns0:MeteringPoint><ns0:ConsentId>` + consent + `</ns0:ConsentId><ns0:MPTimeData><ns0:DateFrom>` + von + `</ns0:DateFrom><ns0:DateTo>9999-12-31</ns0:DateTo><ns0:EnergyDirection>` + richtung + `</ns0:EnergyDirection><ns0:ECPartFact>100</ns0:ECPartFact>` + k + `</ns0:MPTimeData></ns0:MPListData>`
}

func TestListeAusNachrichten(t *testing.T) {
	zpA := "AT0020000000000000000000100000001"
	zpB := "AT0020000000000000000000020000002"
	nachrichten := map[string]string{
		// ältere Gesamtliste
		"E1": ecmpListMit("SENDEN_ECP", "RC_R", mpEintrag(zpA, "AT002000ALTALTALTALT1", "2025-01-01", "GENERATION", "SONNE")+mpEintrag(zpB, "AT002000BBBBBBBBBBBBB2", "2025-01-01", "CONSUMPTION", "")),
		// neuere Bestätigung für A (neue Zustimmung)
		"E2": ecmpListMit("ABSCHLUSS_ECON", "RC_L", mpEintrag(zpA, "AT002000NEUNEUNEUNEU1", "2026-01-01", "GENERATION", "WIND")),
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/messagesIn"):
			code := r.URL.Query().Get("messageCode")
			var data []map[string]any
			if code == "SENDEN_ECP" {
				data = append(data, map[string]any{"messageId": "E1", "messageCode": code, "createdAt": "2026-03-02T05:00:00Z"})
			}
			if code == "ABSCHLUSS_ECON" {
				data = append(data, map[string]any{"messageId": "E2", "messageCode": code, "createdAt": "2026-06-02T05:00:00Z"})
			}
			if data == nil {
				data = []map[string]any{}
			}
			json.NewEncoder(w).Encode(map[string]any{"data": data, "meta": map[string]any{"last_page": 1, "total": len(data)}})
		case strings.Contains(r.URL.Path, "/payload/"):
			id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
			w.Write([]byte(nachrichten[id]))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c := NewClient("a@b.at", "x")
	c.APIBasis, c.LoginBasis, c.Pause, c.token = srv.URL, srv.URL, 0, "t"
	nb := c.ListeAusNachrichten(context.Background(), "abc", "AT00200000000RC100001000000000001", time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC))
	if nb.ECType != "RC_L" || nb.DisModel != "D" {
		t.Fatalf("Art aus neuester Nachricht: %q %q", nb.ECType, nb.DisModel)
	}
	if z := nb.Zaehlpunkte[zpA]; z.ConsentID != "AT002000NEUNEUNEUNEU1" || z.Anlage != "Windkraft" {
		t.Fatalf("A: %+v", z)
	}
	if z := nb.Zaehlpunkte[zpB]; z.ConsentID != "AT002000BBBBBBBBBBBBB2" || z.Anlage != "" {
		t.Fatalf("B: %+v", z)
	}
}
