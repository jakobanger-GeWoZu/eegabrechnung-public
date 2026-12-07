// Package echtzeit: Prognose mit gesicherten Werten, Zuteilung je Gerät und
// Steuersignal für Mitglieder. Nur aktiv mit ECHTZEIT_ENABLED=true.
package echtzeit

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"sort"
)

// Teilnehmer ist ein Gerät, das am Signal teilnimmt. WunschKW ist die Leistung,
// die es höchstens zusätzlich aufnehmen kann (z. B. Boiler 2 kW, Wallbox 3,7 kW).
type Teilnehmer struct {
	ID       string
	WunschKW float64
}

// kleinsteZuteilung: Reste darunter werden nicht vergeben, damit kein Gerät wegen
// ein paar Watt einschaltet.
const kleinsteZuteilung = 0.1

// Reihenfolge liefert die Teilnehmer in der Reihenfolge des Tages. Sie hängt nur
// vom Schlüssel (EEG + Kalendertag) ab: innerhalb eines Tages bleibt sie gleich,
// von Tag zu Tag wechselt sie, damit nicht immer dieselben zuerst drankommen.
func Reihenfolge(t []Teilnehmer, schluessel string) []Teilnehmer {
	out := append([]Teilnehmer(nil), t...)
	rang := func(id string) string {
		h := sha256.Sum256([]byte(schluessel + "|" + id))
		return hex.EncodeToString(h[:])
	}
	sort.SliceStable(out, func(i, j int) bool { return rang(out[i].ID) < rang(out[j].ID) })
	return out
}

// Zuteilen verteilt freiKW der Reihe nach auf die Teilnehmer, jeden höchstens bis
// zu seiner Wunschleistung. Die Summe des Ergebnisses ist nie größer als freiKW:
// Bei 5 kW Überschuss können nicht 100 kW Zusagen entstehen. Wer nichts mehr
// abbekommt, erhält 0.
func Zuteilen(freiKW float64, inReihenfolge []Teilnehmer) map[string]float64 {
	out := make(map[string]float64, len(inReihenfolge))
	rest := freiKW
	if math.IsNaN(rest) || rest < 0 {
		rest = 0
	}
	for _, t := range inReihenfolge {
		kw := math.Min(t.WunschKW, rest)
		if kw < kleinsteZuteilung {
			kw = 0
		}
		// Auf 10 W abrunden, nie aufrunden.
		kw = math.Floor(kw*100) / 100
		out[t.ID] = kw
		rest -= kw
	}
	return out
}
