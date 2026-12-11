package edaportal

import (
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
