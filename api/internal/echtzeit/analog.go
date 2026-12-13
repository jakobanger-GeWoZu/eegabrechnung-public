package echtzeit

import (
	"math"
	"sort"
	"time"

	// Zeitzonendaten einbetten: das Alpine-Image hat keine, und das Werkzeug
	// echtzeit-testdaten bindet kein anderes Paket ein, das sie mitbringt.
	_ "time/tzdata"
)

// Wien ist die Zeitzone, in der Tageszeit und Kalendertag gerechnet werden.
var Wien = mustLoc("Europe/Vienna")

func mustLoc(name string) *time.Location {
	l, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return l
}

// Viertelstunde ist ein gemessener Wert der Gemeinschaft (Leistungen in kW).
type Viertelstunde struct {
	Zeit      time.Time
	Erzeugung float64
	Verbrauch float64
}

// Wetter ist ein Stundenwert am Standort.
type Wetter struct {
	Zeit       time.Time
	Strahlung  float64 // W/m²
	Temperatur float64 // °C
}

// Prognose ist das Ergebnis für eine Viertelstunde. Zeiger sind nil, wenn die
// Datenlage nicht reicht; dann darf kein Überschuss zugesagt werden.
type Prognose struct {
	Intervall   time.Time
	Erzeugung   *float64
	Verbrauch   *float64
	Mittel      *float64 // mittlerer Überschuss, nur zur Anzeige
	Gesichert90 *float64 // in 9 von 10 Fällen mindestens so viel Überschuss
	Gesichert99 *float64
	Stuetzwerte int
}

const (
	// Aus den Kandidaten (gleiche Tageszeit, ähnliche Jahreszeit) bildet das ähnlichste
	// Sechstel das Band, mindestens 20 und höchstens 60 Viertelstunden.
	nachbarnMin    = 20
	nachbarnMax    = 60
	mindestNachbar = 60  // weniger Kandidaten (rund 3 Wochen Historie): keine Aussage
	jahreszeitTage = 45  // ± Tage im Jahr
	kurzeHistorie  = 120 // unter so vielen Tagen Historie zählt die Jahreszeit nicht
)

type stuetze struct {
	slot, tag  int
	strahlung  float64
	temperatur float64
	erz, verbr float64
}

// AnalogModell sagt den Überschuss aus ähnlichen Viertelstunden der Vergangenheit
// vorher: gleiche Tageszeit, ähnliche Jahreszeit, ähnliche Strahlung und Temperatur.
// Aus der Streuung dieser Nachbarn kommen die gesicherten Werte.
type AnalogModell struct {
	jeSlot       [96][]stuetze
	historieTage int
}

func slotUndTag(t time.Time) (int, int) {
	l := t.In(Wien)
	return l.Hour()*4 + l.Minute()/15, l.YearDay()
}

func stunde(t time.Time) time.Time { return t.UTC().Truncate(time.Hour) }

// NeuesAnalogModell verbindet Messwerte mit dem Wetter derselben Stunde.
// Viertelstunden ohne Wetter fallen weg.
func NeuesAnalogModell(historie []Viertelstunde, wetter []Wetter) *AnalogModell {
	w := make(map[time.Time]Wetter, len(wetter))
	for _, x := range wetter {
		w[stunde(x.Zeit)] = x
	}
	m := &AnalogModell{}
	tage := map[string]bool{}
	for _, v := range historie {
		wx, ok := w[stunde(v.Zeit)]
		if !ok {
			continue
		}
		slot, tag := slotUndTag(v.Zeit)
		m.jeSlot[slot] = append(m.jeSlot[slot], stuetze{slot, tag, wx.Strahlung, wx.Temperatur, v.Erzeugung, v.Verbrauch})
		tage[v.Zeit.In(Wien).Format("2006-01-02")] = true
	}
	m.historieTage = len(tage)
	return m
}

// HistorieTage: Anzahl der Tage mit Messwerten und Wetter.
func (m *AnalogModell) HistorieTage() int { return m.historieTage }

func tagAbstand(a, b int) int {
	d := a - b
	if d < 0 {
		d = -d
	}
	if d > 183 {
		d = 366 - d
	}
	return d
}

// Vorhersage für die Viertelstunde ab t bei dem angegebenen Wetter.
func (m *AnalogModell) Vorhersage(t time.Time, wx Wetter) Prognose {
	slot, tag := slotUndTag(t)
	type kand struct {
		abstand float64
		s       stuetze
	}
	var ks []kand
	for _, sl := range []int{(slot + 95) % 96, slot, (slot + 1) % 96} {
		for _, s := range m.jeSlot[sl] {
			if m.historieTage >= kurzeHistorie && tagAbstand(s.tag, tag) > jahreszeitTage {
				continue
			}
			// 100 W/m² Strahlung zählen so viel wie 5 °C Temperatur.
			d := math.Abs(s.strahlung-wx.Strahlung)/100 + math.Abs(s.temperatur-wx.Temperatur)/5
			ks = append(ks, kand{d, s})
		}
	}
	p := Prognose{Intervall: t, Stuetzwerte: len(ks)}
	if len(ks) < mindestNachbar {
		return p
	}
	sort.Slice(ks, func(i, j int) bool { return ks[i].abstand < ks[j].abstand })
	k := len(ks) / 6
	if k < nachbarnMin {
		k = nachbarnMin
	}
	if k > nachbarnMax {
		k = nachbarnMax
	}
	ks = ks[:k]
	p.Stuetzwerte = len(ks)
	erz := make([]float64, len(ks))
	verbr := make([]float64, len(ks))
	ueber := make([]float64, len(ks))
	for i, k := range ks {
		erz[i], verbr[i], ueber[i] = k.s.erz, k.s.verbr, k.s.erz-k.s.verbr
	}
	e, v, mi := quantil(erz, 0.5), quantil(verbr, 0.5), quantil(ueber, 0.5)
	g90, g99 := quantil(ueber, 0.10), quantil(ueber, 0.01)
	p.Erzeugung, p.Verbrauch, p.Mittel, p.Gesichert90, p.Gesichert99 = &e, &v, &mi, &g90, &g99
	return p
}

// quantil mit linearer Zwischenrechnung; q zwischen 0 und 1.
func quantil(werte []float64, q float64) float64 {
	s := append([]float64(nil), werte...)
	sort.Float64s(s)
	if len(s) == 0 {
		return math.NaN()
	}
	pos := q * float64(len(s)-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	return s[lo] + (s[hi]-s[lo])*(pos-float64(lo))
}
