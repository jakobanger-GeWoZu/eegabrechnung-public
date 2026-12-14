package edaportal

import (
	"strings"
	"testing"
	"time"
)

func TestTypAusRC(t *testing.T) {
	for rc, typ := range map[string]string{"RC105970": "EEG", "GC100001": "GEA", "CC100001": "BEG", "PP1": "P2P", "SC1": "EVA", "XX1": "", "": ""} {
		if got := TypAusRC(rc); got != typ {
			t.Errorf("%q: %q, erwartet %q", rc, got, typ)
		}
	}
}

func TestBaueVorschau(t *testing.T) {
	ja, nein := true, false
	heute := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	st := &GemeinschaftStamm{Name: "Sonnenstrom Testdorf", Zaehlpunkte: []PortalZaehlpunkt{
		// Hans: zwei Zählpunkte, Faktor geändert
		{Zaehlpunkt: "AT0020000000000000000000020089835", Erzeuger: &nein, ECState: "accepted",
			Person:   Teilnehmer{Vorname: "Hans", Nachname: "Muster", Email: "hans@example.org", Strasse: "Dorfstraße 1", Plz: "2700"},
			Faktoren: []FaktorEintrag{{Von: "2026-08-01", Faktor: 50}, {Von: "2026-05-01", Bis: "2026-07-31", Faktor: 100}}},
		{Zaehlpunkt: "AT0020000000000000000000020089836", Erzeuger: &ja, ECState: "accepted",
			Person:   Teilnehmer{Vorname: "Hans", Nachname: "Muster", Email: "HANS@example.org", Strasse: "Dorfstraße  1", Plz: "2700"},
			Faktoren: []FaktorEintrag{{Von: "2026-05-01", Faktor: 100}}},
		// Firma, ausgetreten
		{Zaehlpunkt: "AT0020000000000000000000020089837", Erzeuger: &nein, ECState: "accepted",
			Person:   Teilnehmer{Firma: "Hof GmbH"},
			Faktoren: []FaktorEintrag{{Von: "2026-05-01", Bis: "2026-10-31", Faktor: 100}}},
		// ohne Teilnehmer, Anmeldung läuft
		{Zaehlpunkt: "AT0030000000000000000000000000001", ECState: "requested"},
	}}
	v := BaueVorschau(Gemeinschaft{PortalID: "AbCd", RC: "RC105970", ECID: "AT00200000000RC105970000000001289"}, st, heute)
	if v.Typ != "EEG" || v.Name != "Sonnenstrom Testdorf" || v.Zaehlpunkte != 4 {
		t.Fatalf("Kopf falsch: %+v", v)
	}
	if len(v.Mitglieder) != 3 {
		t.Fatalf("%d Mitglieder, erwartet 3: %+v", len(v.Mitglieder), v.Mitglieder)
	}
	if len(v.NetzbetreiberIDs) != 2 || v.NetzbetreiberIDs[0] != "AT002000" {
		t.Errorf("Netzbetreiber: %v", v.NetzbetreiberIDs)
	}
	var hans, hof, ohne *UebernahmeMitglied
	for i := range v.Mitglieder {
		m := &v.Mitglieder[i]
		switch {
		case m.Name2 == "Muster":
			hans = m
		case m.Firma:
			hof = m
		default:
			ohne = m
		}
	}
	if hans == nil || hof == nil || ohne == nil {
		t.Fatalf("Gruppierung falsch: %+v", v.Mitglieder)
	}
	if len(hans.Zaehlpunkte) != 2 || hans.BeitrittsDatum != "2026-05-01" || !hans.Aktiv || hans.Name1 != "Hans" {
		t.Errorf("Hans: %+v", hans)
	}
	bezug := hans.Zaehlpunkte[0]
	if bezug.Richtung != "CONSUMPTION" || bezug.Faktor != 50 || bezug.RegistriertSeit != "2026-05-01" || bezug.AbgemeldetAm != "" {
		t.Errorf("Bezug Hans: %+v", bezug)
	}
	if hans.Zaehlpunkte[1].Richtung != "GENERATION" {
		t.Errorf("Einspeisung Hans: %+v", hans.Zaehlpunkte[1])
	}
	if hof.Aktiv || hof.AustrittsDatum != "2026-10-31" || hof.Zaehlpunkte[0].AbgemeldetAm != "2026-10-31" || hof.Name1 != "Hof GmbH" {
		t.Errorf("Hof: %+v", hof)
	}
	if ohne.NameAusPortal || ohne.Zaehlpunkte[0].RegistriertSeit != "" || len(ohne.Zaehlpunkte[0].Hinweise) < 2 {
		t.Errorf("ohne Teilnehmer: %+v", ohne)
	}
	if v.Mitglieder[len(v.Mitglieder)-1].Aktiv {
		t.Errorf("Ausgetretene sollen am Ende stehen: %+v", v.Mitglieder)
	}
	if len(v.Hinweise) < 2 {
		t.Errorf("Hinweise fehlen: %v", v.Hinweise)
	}
}

func TestTeilnehmerDaten(t *testing.T) {
	p := teilnehmerDaten(map[string]any{
		"id": float64(42), "firstName": "Eva", "lastName": "Berg", "email": "eva@example.org",
		"address": map[string]any{"street": "Hauptplatz", "houseNumber": "3", "zipCode": "2700", "city": "Wr. Neustadt"},
	})
	if p.Kennung != "42" || p.Vorname != "Eva" || p.Strasse != "Hauptplatz 3" || p.Plz != "2700" || p.Ort != "Wr. Neustadt" {
		t.Errorf("%+v", p)
	}
	if q := teilnehmerDaten(map[string]any{"email": "kein-mail"}); q.Email != "" {
		t.Errorf("ungültige Mail übernommen: %+v", q)
	}
}

func TestECIDPasstZuRC(t *testing.T) {
	for _, c := range []struct {
		ecid, rc string
		ok       bool
	}{
		{"AT00200000000RC105970000000001289", "RC105970", true},
		{"AT00200000000RC105970000000001289", "rc105970", true},
		{"AT00200000000RC105970000000001289", "AT00200000000RC105970000000001289", true},
		{"AT00200000000RC105970000000001289", "RC10597", false},  // nur ein Teil
		{"AT00200000000RC105970000000001289", "00000000", false}, // falsche Stelle
		{"AT00200000000RC105970000000001289", "", false},
		{"", "RC105970", false},
		{"XRC105970", "RC105970", false},
	} {
		if got := ECIDPasstZuRC(c.ecid, c.rc); got != c.ok {
			t.Errorf("%q/%q: %v, erwartet %v", c.ecid, c.rc, got, c.ok)
		}
	}
}

func TestMehrfachteilnahmeVerlauf(t *testing.T) {
	// Nur 100 %: keine Mehrfachteilnahme.
	if v := MehrfachteilnahmeVerlauf(UebernahmeZaehlpunkt{FaktorVerlauf: []FaktorEintrag{{Von: "2026-05-01", Faktor: 100}}}); v != nil {
		t.Fatalf("100 %%: %v", v)
	}
	// 60 % offen.
	v := MehrfachteilnahmeVerlauf(UebernahmeZaehlpunkt{FaktorVerlauf: []FaktorEintrag{{Von: "2026-05-01", Faktor: 60}}})
	if len(v) != 1 || v[0].Faktor != 60 || v[0].Bis != "" {
		t.Fatalf("60 %%: %v", v)
	}
	// Verlauf 100 → 50, erster Abschnitt offen gemeldet und unsortiert, ungültiger Faktor fällt weg.
	v = MehrfachteilnahmeVerlauf(UebernahmeZaehlpunkt{FaktorVerlauf: []FaktorEintrag{
		{Von: "2026-08-01", Faktor: 50},
		{Von: "2026-05-01", Faktor: 100},
		{Von: "2026-04-01", Bis: "2026-04-30", Faktor: 0},
	}})
	if len(v) != 2 || v[0].Von != "2026-05-01" || v[0].Bis != "2026-07-31" || v[1].Faktor != 50 || v[1].Bis != "" {
		t.Fatalf("Verlauf: %+v", v)
	}
}

func TestBaueVorschauDoppelterZaehlpunkt(t *testing.T) {
	nein := false
	heute := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	zp := "AT0020000000000000000000020089835"
	st := &GemeinschaftStamm{Zaehlpunkte: []PortalZaehlpunkt{
		{Zaehlpunkt: zp, Erzeuger: &nein, Person: Teilnehmer{Vorname: "Anna", Nachname: "Alt"},
			Faktoren: []FaktorEintrag{{Von: "2026-05-01", Faktor: 100}}},
		{Zaehlpunkt: zp, Erzeuger: &nein, Person: Teilnehmer{Vorname: "Bernd", Nachname: "Neu"},
			Faktoren: []FaktorEintrag{{Von: "2026-06-01", Faktor: 100}}},
	}}
	v := BaueVorschau(Gemeinschaft{PortalID: "AbCd", RC: "RC105970"}, st, heute)
	if len(v.Mitglieder) != 2 {
		t.Fatalf("%d Mitglieder", len(v.Mitglieder))
	}
	d := DoppeltAktiv(v.Mitglieder)
	if len(d[zp]) != 2 {
		t.Fatalf("doppelt: %v", d)
	}
	gefunden := false
	for _, h := range v.Hinweise {
		if strings.Contains(h, zp) && strings.Contains(h, "abwählen") {
			gefunden = true
		}
	}
	if !gefunden {
		t.Fatalf("Hinweis fehlt: %v", v.Hinweise)
	}
	for _, m := range v.Mitglieder {
		if len(m.Zaehlpunkte[0].Hinweise) == 0 || !strings.Contains(strings.Join(m.Zaehlpunkte[0].Hinweise, " "), "doppelt") {
			t.Fatalf("Zählpunkt-Hinweis fehlt: %v", m.Zaehlpunkte[0].Hinweise)
		}
	}
	// Ein Mitglied abgewählt: nichts mehr doppelt.
	if d := DoppeltAktiv(v.Mitglieder[:1]); len(d) != 0 {
		t.Fatalf("nach Abwahl: %v", d)
	}
}
