package handler

import "testing"

func funktionAus(t *testing.T, list []funktionStatus, key string) funktionStatus {
	t.Helper()
	for _, f := range list {
		if f.Key == key {
			return f
		}
	}
	t.Fatalf("Funktion %q fehlt", key)
	return funktionStatus{}
}

func TestBerechneFunktionenStandardsFuerNeueEEG(t *testing.T) {
	got := berechneFunktionen(map[string]bool{}, funktionsLage{})
	want := map[string]bool{
		"beitritte": true, "mehrfachteilnahme": false, "werbepraemien": false,
		"zusatzzaehler": false, "eda": false, "buchhaltung": false, "aussendungen": true,
	}
	if len(got) != len(want) {
		t.Fatalf("got %d Funktionen, want %d", len(got), len(want))
	}
	for k, v := range want {
		if f := funktionAus(t, got, k); f.Aktiv != v || f.Gesperrt {
			t.Errorf("%s: aktiv=%v gesperrt=%v, want aktiv=%v", k, f.Aktiv, f.Gesperrt, v)
		}
	}
}

func TestBerechneFunktionenGespeichertUndSpalten(t *testing.T) {
	got := berechneFunktionen(map[string]bool{"beitritte": false, "buchhaltung": true}, funktionsLage{Werbepraemien: true, Zusatzzaehler: true})
	if funktionAus(t, got, "beitritte").Aktiv {
		t.Error("beitritte: gespeichertes aus muss gelten")
	}
	if !funktionAus(t, got, "buchhaltung").Aktiv {
		t.Error("buchhaltung: gespeichertes an muss gelten")
	}
	if !funktionAus(t, got, "werbepraemien").Aktiv || !funktionAus(t, got, "zusatzzaehler").Aktiv {
		t.Error("Werbeprämien/Zusatzzähler kommen aus den eigenen Spalten")
	}
}

func TestBerechneFunktionenEDAMitZugangGesperrt(t *testing.T) {
	got := berechneFunktionen(map[string]bool{"eda": false}, funktionsLage{EDAZugang: true})
	f := funktionAus(t, got, "eda")
	if !f.Aktiv || !f.Gesperrt || f.Grund == "" {
		t.Errorf("EDA mit Zugangsdaten: %+v, want aktiv+gesperrt mit Grund", f)
	}
}

func TestBerechneFunktionenEDAPortal(t *testing.T) {
	for _, f := range berechneFunktionen(map[string]bool{"eda_portal": true}, funktionsLage{}) {
		if f.Key == "eda_portal" {
			t.Fatal("ohne EDA-Portal-Abruf darf es den Schalter nicht geben")
		}
	}
	got := berechneFunktionen(map[string]bool{}, funktionsLage{EDAPortalVerfuegbar: true})
	if f := funktionAus(t, got, "eda_portal"); f.Aktiv || f.Gesperrt {
		t.Errorf("EDA-Portal neu: %+v, want aus", f)
	}
	if f := funktionAus(t, got, "eda"); f.Aktiv {
		t.Error("EDA und EDA-Portal sind getrennte Schalter")
	}
	got = berechneFunktionen(map[string]bool{"eda_portal": false}, funktionsLage{EDAPortalVerfuegbar: true, EDAPortalZugang: true})
	if f := funktionAus(t, got, "eda_portal"); !f.Aktiv || !f.Gesperrt || f.Grund == "" {
		t.Errorf("EDA-Portal mit aktivem Zugang: %+v, want aktiv+gesperrt", f)
	}
}

func TestIstFunktion(t *testing.T) {
	if istFunktion("eda_portal", funktionsLage{}) {
		t.Error("eda_portal ohne installierten EDA-Portal-Abruf")
	}
	if !istFunktion("eda_portal", funktionsLage{EDAPortalVerfuegbar: true}) {
		t.Error("eda_portal mit EDA-Portal-Abruf")
	}
	l := funktionsLage{}
	if !istFunktion("eda", l) || istFunktion("kostenvergleich", l) || istFunktion("", l) {
		t.Error("istFunktion kennt nur die Liste")
	}
}

func TestBerechneFunktionenOffeneVorgaengeSperren(t *testing.T) {
	got := berechneFunktionen(map[string]bool{"eda": false, "beitritte": false}, funktionsLage{EDAOffen: true, BeitritteOffen: true})
	for _, k := range []string{"eda", "beitritte"} {
		if f := funktionAus(t, got, k); !f.Aktiv || !f.Gesperrt || f.Grund == "" {
			t.Errorf("%s mit offenen Vorgängen: %+v, want aktiv+gesperrt mit Grund", k, f)
		}
	}
	if g := sperrGrund("eda", funktionsLage{EDAZugang: true, EDAOffen: true}); g != edaGesperrtGrund {
		t.Errorf("Zugangsdaten gehen als Grund vor: %q", g)
	}
	if g := sperrGrund("buchhaltung", funktionsLage{EDAOffen: true, BeitritteOffen: true}); g != "" {
		t.Errorf("buchhaltung hat keine Sperre: %q", g)
	}
}
