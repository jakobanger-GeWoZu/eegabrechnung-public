package echtzeit

import (
	"math"
	"math/rand"
	"testing"
	"time"
)

// Die Kernzusage: Egal wie viele Geräte wie viel wollen, die Summe der Zusagen
// übersteigt nie den gesicherten Überschuss.
func TestZuteilenSummeNieUeberUeberschuss(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for lauf := 0; lauf < 2000; lauf++ {
		frei := rng.Float64() * 20
		if lauf%10 == 0 {
			frei = 0
		}
		var ts []Teilnehmer
		wunsch := map[string]float64{}
		for i := 0; i < rng.Intn(40); i++ {
			id := string(rune('a'+i%26)) + string(rune('a'+i/26))
			w := 0.1 + rng.Float64()*22
			ts = append(ts, Teilnehmer{ID: id, WunschKW: w})
			wunsch[id] = w
		}
		z := Zuteilen(frei, Reihenfolge(ts, "eeg|2026-12-06"))
		summe := 0.0
		for id, kw := range z {
			if kw < 0 || kw > wunsch[id]+1e-9 {
				t.Fatalf("Zusage %v außerhalb 0..Wunsch %v", kw, wunsch[id])
			}
			if kw > 0 && kw < kleinsteZuteilung {
				t.Fatalf("Zusage %v unter der kleinsten Zuteilung", kw)
			}
			summe += kw
		}
		if summe > frei+1e-9 {
			t.Fatalf("Summe %v über dem Überschuss %v", summe, frei)
		}
	}
}

func TestZuteilenBeispiel100kWBei5kW(t *testing.T) {
	// 20 Wallboxen zu je 5 kW wollen zusammen 100 kW, frei sind 5 kW.
	var ts []Teilnehmer
	for i := 0; i < 20; i++ {
		ts = append(ts, Teilnehmer{ID: string(rune('A' + i)), WunschKW: 5})
	}
	z := Zuteilen(5, Reihenfolge(ts, "x"))
	summe, mit := 0.0, 0
	for _, kw := range z {
		summe += kw
		if kw > 0 {
			mit++
		}
	}
	if summe != 5 || mit != 1 {
		t.Fatalf("erwartet genau ein Gerät mit 5 kW, bekommen Summe %v auf %d Geräte", summe, mit)
	}
	if z2 := Zuteilen(math.NaN(), ts); z2["A"] != 0 {
		t.Fatal("NaN darf nichts zuteilen")
	}
	if z3 := Zuteilen(-3, ts); z3["A"] != 0 {
		t.Fatal("Defizit darf nichts zuteilen")
	}
}

func TestReihenfolgeWechseltJeTagUndBleibtImTag(t *testing.T) {
	var ts []Teilnehmer
	for i := 0; i < 12; i++ {
		ts = append(ts, Teilnehmer{ID: string(rune('A' + i)), WunschKW: 1})
	}
	a1, a2 := Reihenfolge(ts, "eeg|2026-12-06"), Reihenfolge(ts, "eeg|2026-12-06")
	gleich, erste := true, map[string]bool{}
	for i := range a1 {
		gleich = gleich && a1[i].ID == a2[i].ID
	}
	if !gleich {
		t.Fatal("Reihenfolge muss innerhalb eines Tages gleich bleiben")
	}
	for tag := 1; tag <= 28; tag++ {
		erste[Reihenfolge(ts, "eeg|2026-12-"+time.Date(2026, 12, tag, 0, 0, 0, 0, time.UTC).Format("02"))[0].ID] = true
	}
	if len(erste) < 6 {
		t.Fatalf("in 28 Tagen waren nur %d von 12 Geräten einmal zuerst dran", len(erste))
	}
}

// Künstliche Gemeinschaft: Erzeugung folgt der Strahlung, Verbrauch der Temperatur.
func kunstHistorie(tage int, rng *rand.Rand) ([]Viertelstunde, []Wetter) {
	start := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	var hs []Viertelstunde
	var ws []Wetter
	for d := 0; d < tage; d++ {
		wolke := 0.2 + 0.8*rng.Float64()
		kalt := rng.Float64() * 20
		for h := 0; h < 24; h++ {
			z := start.Add(time.Duration(d*24+h) * time.Hour)
			str := math.Max(0, 800*math.Sin(math.Pi*float64(h-4)/14)) * wolke
			if h < 4 || h > 18 {
				str = 0
			}
			ws = append(ws, Wetter{Zeit: z, Strahlung: str, Temperatur: kalt})
			for q := 0; q < 4; q++ {
				hs = append(hs, Viertelstunde{Zeit: z.Add(time.Duration(q) * Viertel),
					Erzeugung: str / 1000 * 50 * (0.9 + 0.2*rng.Float64()),
					Verbrauch: (3 + (20-kalt)*0.3) * (0.8 + 0.4*rng.Float64())})
			}
		}
	}
	return hs, ws
}

func TestAnalogModellGesichertHaelt(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	hs, ws := kunstHistorie(90, rng)
	m := NeuesAnalogModell(hs, ws)
	if m.HistorieTage() < 89 {
		t.Fatalf("HistorieTage = %d", m.HistorieTage())
	}
	// Sonniger Mittag: klarer Überschuss, gesichert unter Mittel, 99 unter 90.
	mittag := time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)
	p := m.Vorhersage(mittag, Wetter{Strahlung: 700, Temperatur: 18})
	if p.Gesichert90 == nil || *p.Gesichert90 <= 5 {
		t.Fatalf("sonniger Mittag sollte gesicherten Überschuss haben: %+v", p.Gesichert90)
	}
	if !(*p.Gesichert99 <= *p.Gesichert90 && *p.Gesichert90 <= *p.Mittel) {
		t.Fatalf("Reihenfolge 99 ≤ 90 ≤ Mittel verletzt: %v %v %v", *p.Gesichert99, *p.Gesichert90, *p.Mittel)
	}
	// Nacht: nie Überschuss.
	nacht := m.Vorhersage(time.Date(2026, 8, 1, 23, 0, 0, 0, time.UTC), Wetter{Strahlung: 0, Temperatur: 5})
	if nacht.Gesichert90 == nil || *nacht.Gesichert90 >= 0 {
		t.Fatalf("nachts darf kein Überschuss gesichert sein: %+v", nacht.Gesichert90)
	}
	// Trefferquote auf neuen Tagen derselben Art: „gesichert 90 %“ soll in etwa 9 von 10 Fällen halten.
	neu, neuW := kunstHistorie(40, rand.New(rand.NewSource(99)))
	wj := map[time.Time]Wetter{}
	for _, w := range neuW {
		wj[w.Zeit] = w
	}
	n, gehalten := 0, 0
	for _, v := range neu {
		w := wj[stunde(v.Zeit)]
		if w.Strahlung < 100 {
			continue
		}
		p := m.Vorhersage(v.Zeit, w)
		if p.Gesichert90 == nil {
			continue
		}
		n++
		if v.Erzeugung-v.Verbrauch >= *p.Gesichert90 {
			gehalten++
		}
	}
	if quote := float64(gehalten) / float64(n); n < 500 || quote < 0.84 {
		t.Fatalf("Trefferquote %.2f bei %d Viertelstunden, erwartet rund 0,90", quote, n)
	}
}

func TestAnalogModellZuWenigDaten(t *testing.T) {
	hs, ws := kunstHistorie(5, rand.New(rand.NewSource(3)))
	p := NeuesAnalogModell(hs, ws).Vorhersage(time.Date(2026, 5, 3, 10, 0, 0, 0, time.UTC), Wetter{Strahlung: 500, Temperatur: 10})
	if p.Gesichert90 != nil {
		t.Fatal("mit 5 Tagen Historie darf es keine Aussage geben")
	}
}

func TestFenster(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	t0 := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	werte := []*float64{f(0.2), f(1), f(2), f(1.5), f(-3), nil, f(0.8)}
	var ps []GespeichertePrognose
	for i, w := range werte {
		ps = append(ps, GespeichertePrognose{Prognose: Prognose{Intervall: t0.Add(time.Duration(i) * Viertel), Gesichert90: w}})
	}
	fs := Fenster(ps, 0.5)
	if len(fs) != 2 {
		t.Fatalf("erwartet 2 Zeitfenster, bekommen %d: %+v", len(fs), fs)
	}
	if !fs[0].Von.Equal(t0.Add(Viertel)) || !fs[0].Bis.Equal(t0.Add(4*Viertel)) || fs[0].MittelKW != 1.5 {
		t.Fatalf("erstes Fenster falsch: %+v", fs[0])
	}
}

func TestVollstaendigeTage(t *testing.T) {
	type z struct {
		t time.Time
		n int
	}
	t0 := time.Date(2026, 11, 1, 11, 0, 0, 0, time.UTC)
	var alle []z
	for d := 0; d < 5; d++ {
		n := 10
		if d == 4 {
			n = 3 // letzter Tag erst teilweise geliefert
		}
		alle = append(alle, z{t0.AddDate(0, 0, d), n}, z{t0.AddDate(0, 0, d).Add(Viertel), n})
	}
	alle[1].n = 6 // einzelne Viertelstunde mit Lücke
	out := vollstaendigeTage(alle, func(x z) (time.Time, int) { return x.t, x.n }, func(x z) Viertelstunde { return Viertelstunde{Zeit: x.t} })
	if len(out) != 7 {
		t.Fatalf("erwartet 7 brauchbare Viertelstunden, bekommen %d", len(out))
	}
}
