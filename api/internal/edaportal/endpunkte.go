// Package edaportal holt Energiedaten über die interne Web-API des EDA-Portals
// (eda-portal.at), dieselbe Schnittstelle, die die Seite des Portals im Browser nutzt.
//
// Die API ist NICHT offiziell dokumentiert und nicht zugesagt; sie kann sich jederzeit
// ohne Ankündigung ändern. Alle Adressen, Pfade und Feldnamen stehen deshalb in dieser
// Datei. Ändert das Portal etwas, wird nur hier repariert.
//
// Quelle: Messungen am echten Portal (PWA v3.9.69, November 2026) aus dem Desktop-Tool
// „EEG-Abrechnung“ (ADR 0013/0041 dort). Bestätigt: Anmeldung, Liste der Gemeinschaften,
// Stammdaten mit meterpoints[], Prozessmonitor (Nachrichtenliste + XML je Nachricht).
// Die Werte der DATEN_CRMSG im Prozessmonitor sind Viertelstunde für Viertelstunde
// gleich wie im Excel-Detailreport des Portals.
package edaportal

import (
	"regexp"
	"time"
)

const (
	// LoginBasis ist der Host für die Anmeldung, APIBasis der für alle Datenabrufe.
	LoginBasis = "https://prod.eda-portal.at"
	APIBasis   = "https://prod-api.eda-portal.at"

	// POST {"email","password"} → {"token": "<JWT>", "exp": …, "user": {…}}. Kein zweiter Faktor.
	// Das Token gilt etwa eine Woche. renew_login ist unzuverlässig: bei 401 einmal neu anmelden.
	pfadLogin = "/api/login"

	// GET → {"data": [{"id", "name" (= RC-Nummer), "energy_community_id", "ecid", …}]}
	pfadGemeinschaften = "/api/pwa/energycommunities"
	// GET → Stammdaten mit meterpoints[{id, name (= Zählpunkt), isGenerator, participant,
	// ecState, history[{dateFrom, dateTo, participationFactor}]}]
	pfadGemeinschaft = "/api/pwa/energycommunities/%s"
	// GET ?page=&messageCode=DATEN_CRMSG&from=&to= → {"data": [{messageId, conversationId,
	// messageCode, meterPoint, sender, receiver, createdAt}], "meta": {current_page,
	// last_page, per_page (50), total}}. from/to filtern nach dem EINGANG der Nachricht
	// (createdAt), nicht nach dem Tag der Werte.
	pfadNachrichten = "/api/pwa/processMonitor/energycommunities/%s/messagesIn"
	// GET → die Nachricht als XML (ebUtilities ConsumptionRecord 01.41, etwa 60 KB,
	// bei Monatsnachrichten bis wenige MB).
	pfadPayload = "/api/pwa/processMonitor/energycommunities/%s/messagesIn/payload/%s"

	// MessageCodeDaten: je Zählpunkt und Tag eine Nachricht des Netzbetreibers mit den
	// Viertelstundenwerten des Vortags.
	MessageCodeDaten = "DATEN_CRMSG"
)

// Betrieb: schonend abfragen.
const (
	// Pause zwischen zwei Aufrufen (bestätigt: etwa 0,3 s sind unauffällig).
	Pause = 300 * time.Millisecond
	// Zeitlimit je Aufruf.
	Zeitlimit = 30 * time.Second
	// Größte Antwort, die gelesen wird (eine Monatsnachricht hat wenige MB).
	MaxAntwortBytes = 20 << 20
	// Größte XML-Nachricht, die geparst wird.
	MaxXMLBytes = 16 << 20
	// Höchstens so viele Seiten der Nachrichtenliste je Abruf (50 Einträge je Seite).
	MaxSeiten = 2000
	// MaxSeiten gilt je Abschnitt (Kalendermonat), siehe abruf.go.
	// UserAgent: erkennbar, ohne Mailadresse oder Rechnernamen.
	UserAgent = "eegabrechnung (EDA-Portal-Abruf)"
)

// Wartezeiten vor erneuten Versuchen bei einer Störung des Portals (zusammen gut 2 Minuten).
var Wartezeiten = []time.Duration{5 * time.Second, 30 * time.Second, 90 * time.Second}

// FruehesterTag: Das Portal hält das laufende Jahr und zwei Vorjahre, frühestens ab
// 01.01.2024. Im Prozessmonitor wurden Nachrichten ab Mai 2026 gesehen; wie lange sie
// bleiben, ist unbekannt. Deshalb holt die Plattform regelmäßig ab und ist selbst das Archiv.
var FruehesterTag = time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)

// Kennungen, die in einen Pfad eingesetzt werden, dürfen ihn nie verändern (kein / ? # % ..).
var (
	portalIDMuster   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	nachrichtMuster  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)
	zaehlpunktMuster = regexp.MustCompile(`^AT[0-9A-Z]{31}$`)
)

// PortalIDGueltig prüft eine Portal-ID (bestätigt: 16 Buchstaben und Ziffern; erlaubt wird
// etwas mehr, aber nichts, was einen Pfad verändern könnte).
func PortalIDGueltig(id string) bool { return portalIDMuster.MatchString(id) }

// ZaehlpunktGueltig prüft das Muster einer Zählpunktnummer (AT und 31 Zeichen).
func ZaehlpunktGueltig(zp string) bool { return zaehlpunktMuster.MatchString(zp) }

func nachrichtGueltig(id string) bool {
	return nachrichtMuster.MatchString(id) && id != "." && id != ".."
}
