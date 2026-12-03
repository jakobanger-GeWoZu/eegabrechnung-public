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
	got := berechneFunktionen(map[string]bool{}, false, false, false)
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
	got := berechneFunktionen(map[string]bool{"beitritte": false, "buchhaltung": true}, true, true, false)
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
	got := berechneFunktionen(map[string]bool{"eda": false}, false, false, true)
	f := funktionAus(t, got, "eda")
	if !f.Aktiv || !f.Gesperrt || f.Grund == "" {
		t.Errorf("EDA mit Zugangsdaten: %+v, want aktiv+gesperrt mit Grund", f)
	}
}

func TestIstFunktion(t *testing.T) {
	if !istFunktion("eda") || istFunktion("kostenvergleich") || istFunktion("") {
		t.Error("istFunktion kennt nur die Liste")
	}
}
