package edaportal

// Art der Gemeinschaft (lokal/regional) und Verteilungsmodell aus den ECMPList-Nachrichten
// des Netzbetreibers im Prozessmonitor lesen, wenn die Stammdaten des Portals sie nicht
// liefern. Die ECMPList (SENDEN_ECP, ABSCHLUSS_ECON) trägt ECType (RC_L, RC_R, GC, CC)
// und ECDisModel (S, D) der Gemeinschaft.

import (
	"bytes"
	"context"
	"sort"
	"strings"
	"time"

	edaxml "github.com/lutzerb/eegabrechnung/internal/eda/xml"
)

// Message-Codes der ECMPList-Nachrichten im Eingang.
var messageCodesECMPList = []string{"ABSCHLUSS_ECON", "SENDEN_ECP"}

// maxECMPListNachrichten begrenzt, wie viele Nachrichten dafür geladen werden.
const maxECMPListNachrichten = 4

// ArtAusNachrichten liest ECType und ECDisModel aus der neuesten lesbaren ECMPList der
// Gemeinschaft. ecid prüft (wenn gesetzt), dass die Nachricht zur Gemeinschaft gehört.
// Ergebnis "" = nicht gefunden; Fehler des Portals werden nicht weitergegeben, weil die
// Angabe nur vorausfüllt.
func (c *Client) ArtAusNachrichten(ctx context.Context, portalID, ecid string, heute time.Time) (ecType, disModel string) {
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
		t, d := artAusECMPList(roh, ecid)
		if t != "" {
			return t, d
		}
	}
	return "", ""
}

// artAusECMPList liest ECType/ECDisModel aus einer ECMPList ("" = unlesbar oder fremd).
func artAusECMPList(roh []byte, ecid string) (ecType, disModel string) {
	if len(roh) > MaxXMLBytes || verboteneDTD.Match(roh) {
		return "", ""
	}
	roh = bytes.TrimPrefix(roh, []byte("\xef\xbb\xbf"))
	if !edaxml.IsECMPList(string(roh)) {
		return "", ""
	}
	res, err := edaxml.ParseECMPList(string(roh))
	if err != nil || res.DocumentMode == "SIMU" {
		return "", ""
	}
	if ecid != "" && res.ECID != "" && !strings.EqualFold(strings.TrimSpace(res.ECID), ecid) {
		return "", ""
	}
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
