package edaportal

// Angaben aus den ECMPList-Nachrichten des Netzbetreibers im Prozessmonitor lesen: Art der
// Gemeinschaft (ECType RC_L, RC_R, GC, CC), Verteilungsmodell (ECDisModel S, D) und je
// Zählpunkt die ConsentId (nötig für Widerruf/Austritt) und die Anlagenart (PlantCategory).
// SENDEN_ECP ist die ganze Zählpunktliste, ABSCHLUSS_ECON die Bestätigung einer Anmeldung.

import (
	"bytes"
	"context"
	"regexp"
	"sort"
	"strings"
	"time"

	edaxml "github.com/lutzerb/eegabrechnung/internal/eda/xml"
)

// Message-Codes der ECMPList-Nachrichten im Eingang.
var messageCodesECMPList = []string{"ABSCHLUSS_ECON", "SENDEN_ECP"}

// maxECMPListNachrichten begrenzt, wie viele Nachrichten dafür geladen werden.
const maxECMPListNachrichten = 6

// ZaehlpunktNB sind Angaben des Netzbetreibers zu einem Zählpunkt.
type ZaehlpunktNB struct {
	ConsentID string
	Anlage    string // PV, Windkraft, Wasserkraft oder ""
	von       time.Time
}

// NBListe ist, was die ECMPList-Nachrichten über die Gemeinschaft sagen.
type NBListe struct {
	ECType      string // RC_L, RC_R, GC, CC oder ""
	DisModel    string // S, D oder ""
	Zaehlpunkte map[string]ZaehlpunktNB
}

// anlageAusKategorie übersetzt die PlantCategory (beobachtete Werte) in generation_type.
var anlageAusKategorie = map[string]string{"SONNE": "PV", "WIND": "Windkraft", "WASSER": "Wasserkraft"}

// ListeAusNachrichten liest die neuesten ECMPList-Nachrichten der Gemeinschaft. ecid
// prüft (wenn gesetzt), dass eine Nachricht zur Gemeinschaft gehört. Art und Modell kommen
// aus der neuesten lesbaren Nachricht, je Zählpunkt gilt die neueste Angabe. Fehler des
// Portals werden nicht weitergegeben, weil die Angaben nur ergänzen.
func (c *Client) ListeAusNachrichten(ctx context.Context, portalID, ecid string, heute time.Time) NBListe {
	out := NBListe{Zaehlpunkte: map[string]ZaehlpunktNB{}}
	var kandidaten []Nachricht
	for _, code := range messageCodesECMPList {
		seite, err := c.NachrichtenMitCode(ctx, portalID, code, 1, FruehesterTag, heute)
		if err != nil {
			continue
		}
		kandidaten = append(kandidaten, seite.Nachrichten...)
		// Die Reihenfolge der Liste ist nicht belegt: auch die letzte Seite ansehen.
		if seite.LetzteSeite > 1 {
			if letzte, err := c.NachrichtenMitCode(ctx, portalID, code, seite.LetzteSeite, FruehesterTag, heute); err == nil {
				kandidaten = append(kandidaten, letzte.Nachrichten...)
			}
		}
	}
	// Neueste zuerst.
	sort.SliceStable(kandidaten, func(i, j int) bool {
		a, b := kandidaten[i].Erstellt, kandidaten[j].Erstellt
		if a == nil || b == nil {
			return a != nil
		}
		return a.After(*b)
	})
	gesehen := map[string]bool{}
	geladen := 0
	for _, n := range kandidaten {
		if gesehen[n.MessageID] || geladen >= maxECMPListNachrichten {
			continue
		}
		gesehen[n.MessageID] = true
		geladen++
		roh, err := c.Payload(ctx, portalID, n.MessageID)
		if err != nil {
			continue
		}
		res := leseECMPList(roh, ecid)
		if res == nil {
			continue
		}
		if out.ECType == "" {
			out.ECType, out.DisModel = artAusErgebnis(res)
		}
		// Neueste Nachricht zuerst: vorhandene Zählpunkte nicht überschreiben.
		neu := map[string]ZaehlpunktNB{}
		for _, e := range res.Entries {
			zp := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(e.MeteringPoint), " ", ""))
			if !ZaehlpunktGueltig(zp) {
				continue
			}
			if _, schon := out.Zaehlpunkte[zp]; schon {
				continue
			}
			alt, ok := neu[zp]
			if ok && !e.DateFrom.After(alt.von) {
				continue
			}
			z := ZaehlpunktNB{ConsentID: strings.TrimSpace(e.ConsentID), Anlage: anlageAusKategorie[strings.ToUpper(strings.TrimSpace(e.PlantCategory))], von: e.DateFrom}
			if ok && z.ConsentID == "" {
				z.ConsentID = alt.ConsentID
			}
			if !consentMuster.MatchString(z.ConsentID) {
				z.ConsentID = ""
			}
			neu[zp] = z
		}
		for zp, z := range neu {
			out.Zaehlpunkte[zp] = z
		}
	}
	return out
}

var consentMuster = regexp.MustCompile(`^[A-Za-z0-9]{10,64}$`)

// leseECMPList prüft und parst eine ECMPList (nil = unlesbar, Test oder fremd).
func leseECMPList(roh []byte, ecid string) *edaxml.ECMPListResult {
	if len(roh) > MaxXMLBytes || verboteneDTD.Match(roh) {
		return nil
	}
	roh = bytes.TrimPrefix(roh, []byte("\xef\xbb\xbf"))
	if !edaxml.IsECMPList(string(roh)) {
		return nil
	}
	res, err := edaxml.ParseECMPList(string(roh))
	if err != nil || res.DocumentMode == "SIMU" {
		return nil
	}
	if ecid != "" && res.ECID != "" && !strings.EqualFold(strings.TrimSpace(res.ECID), ecid) {
		return nil
	}
	return res
}

// artAusECMPList liest ECType/ECDisModel aus einer ECMPList ("" = unlesbar oder fremd).
func artAusECMPList(roh []byte, ecid string) (ecType, disModel string) {
	res := leseECMPList(roh, ecid)
	if res == nil {
		return "", ""
	}
	return artAusErgebnis(res)
}

func artAusErgebnis(res *edaxml.ECMPListResult) (ecType, disModel string) {
	switch t := strings.ToUpper(strings.TrimSpace(res.ECType)); t {
	case "RC_L", "RC_R", "GC", "CC":
		ecType = t
	default:
		return "", ""
	}
	switch d := strings.ToUpper(strings.TrimSpace(res.ECDisModel)); d {
	case "S", "D":
		disModel = d
	}
	return ecType, disModel
}
