package edaportal

// Übernahme einer ganzen Gemeinschaft aus dem EDA-Portal beim Anlegen einer neuen EEG:
// aus den Stammdaten des Portals (Zählpunkte, Teilnehmer, Teilnahmefaktor-Verlauf) eine
// Vorschau mit Mitgliedern und Zählpunkten bauen. Reine Funktionen ohne Datenbank; das
// Anlegen selbst macht handler/eda_portal_uebernahme.go.

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Grenzen gegen übergroße Antworten.
const (
	MaxUebernahmeZaehlpunkte = 5000
)

// UebernahmeZaehlpunkt ist ein Zählpunkt der Vorschau.
type UebernahmeZaehlpunkt struct {
	Zaehlpunkt      string          `json:"zaehlpunkt"`
	Richtung        string          `json:"richtung"` // CONSUMPTION | GENERATION
	Faktor          float64         `json:"faktor"`   // Teilnahmefaktor in Prozent (aktuell oder zuletzt gültig)
	FaktorVerlauf   []FaktorEintrag `json:"faktor_verlauf,omitempty"`
	RegistriertSeit string          `json:"registriert_seit,omitempty"` // YYYY-MM-DD
	AbgemeldetAm    string          `json:"abgemeldet_am,omitempty"`    // YYYY-MM-DD, letzter Tag
	StatusPortal    string          `json:"status_portal,omitempty"`
	Strasse         string          `json:"strasse,omitempty"`
	Plz             string          `json:"plz,omitempty"`
	Ort             string          `json:"ort,omitempty"`
	Anlage          string          `json:"anlage,omitempty"` // PV, Windkraft, Wasserkraft
	ZustimmungDa    bool            `json:"zustimmung_da"`    // ConsentId vom Netzbetreiber vorhanden
	ConsentID       string          `json:"-"`
	Hinweise        []string        `json:"hinweise"`
}

// UebernahmeMitglied ist ein Mitglied der Vorschau: alle Zählpunkte desselben Teilnehmers.
type UebernahmeMitglied struct {
	Schluessel     string                 `json:"schluessel"`
	Name1          string                 `json:"name1"` // Vorname bzw. Firma
	Name2          string                 `json:"name2"` // Nachname
	Titel          string                 `json:"titel,omitempty"`
	Email          string                 `json:"email"`
	Telefon        string                 `json:"telefon,omitempty"`
	Strasse        string                 `json:"strasse"`
	Plz            string                 `json:"plz"`
	Ort            string                 `json:"ort"`
	Firma          bool                   `json:"firma"`
	NameAusPortal  bool                   `json:"name_aus_portal"`
	BeitrittsDatum string                 `json:"beitritts_datum,omitempty"`
	AustrittsDatum string                 `json:"austritts_datum,omitempty"`
	Aktiv          bool                   `json:"aktiv"`
	Zaehlpunkte    []UebernahmeZaehlpunkt `json:"zaehlpunkte"`
}

// Vorschau ist alles, was aus dem Portal übernommen würde.
type Vorschau struct {
	PortalID string `json:"portal_id"`
	RC       string `json:"rc"`
	ECID     string `json:"ecid"`
	Name     string `json:"name"`
	Typ      string `json:"gemeinschaft_typ"`
	// Nur bei Typ EEG: RC_L (lokal) / RC_R (regional) laut Portal, "" = nicht geliefert.
	EdaShareType string `json:"eda_share_type"`
	// Verteilungsmodell laut Netzbetreiber (S/D), "" = unbekannt (dann gilt dynamisch).
	DisModel         string               `json:"eda_dis_model"`
	NetzbetreiberIDs []string             `json:"netzbetreiber_ids"`
	Mitglieder       []UebernahmeMitglied `json:"mitglieder"`
	Zaehlpunkte      int                  `json:"zaehlpunkte"`
	Hinweise         []string             `json:"hinweise"`
}

// TypAusRC leitet den Gemeinschaftstyp aus dem Präfix der Marktpartner-ID ab
// (RC = EEG, GC = GEA, CC = BEG, PP = P2P, SC = EVA); "" = unbekannt.
func TypAusRC(rc string) string {
	if len(rc) < 2 {
		return ""
	}
	switch strings.ToUpper(rc[:2]) {
	case "RC":
		return "EEG"
	case "GC":
		return "GEA"
	case "CC":
		return "BEG"
	case "PP":
		return "P2P"
	case "SC":
		return "EVA"
	}
	return ""
}

// BaueVorschau fasst die Zählpunkte des Portals zu Mitgliedern zusammen. heute ist der
// Wiener Kalendertag (nur das Datum zählt).
func BaueVorschau(g Gemeinschaft, st *GemeinschaftStamm, heute time.Time) Vorschau {
	tag := heute.Format("2006-01-02")
	v := Vorschau{
		PortalID: g.PortalID,
		RC:       g.RC,
		ECID:     g.ECID,
		Typ:      TypAusRC(g.RC),
		Hinweise: []string{},
	}
	if st == nil {
		st = &GemeinschaftStamm{}
	}
	v.Name = st.Name
	if v.Name == "" {
		v.Name = g.Name
	}
	if v.Typ == "EEG" {
		v.EdaShareType = st.Art
		if v.EdaShareType == "" {
			v.EdaShareType = g.Art
		}
		if v.EdaShareType == "" {
			v.Hinweise = append(v.Hinweise, "Das Portal liefert nicht, ob die EEG lokal oder regional ist. Bitte unten auswählen.")
		}
	}
	v.DisModel = st.DisModel

	gesehen := map[string]bool{}
	nb := map[string]int{}
	index := map[string]int{}
	ohneName := 0
	for _, p := range st.Zaehlpunkte {
		if v.Zaehlpunkte >= MaxUebernahmeZaehlpunkte {
			break
		}
		zp := p.Zaehlpunkt
		schluesselZP := zp
		if gesehen[zp] {
			// Derselbe Zählpunkt zweimal (z. B. nach Mieterwechsel): eigener Eintrag.
			schluesselZP = fmt.Sprintf("%s#%d", zp, len(v.Mitglieder))
		}
		gesehen[zp] = true
		nb[zp[:8]]++
		z := bauZaehlpunkt(p, tag)
		v.Zaehlpunkte++

		schluessel := mitgliedsSchluessel(p.Person, schluesselZP)
		i, ok := index[schluessel]
		if !ok {
			m := neuesMitglied(schluessel, p.Person)
			if !m.NameAusPortal {
				ohneName++
				m.Name1 = "Teilnehmer"
				m.Name2 = "…" + zp[len(zp)-6:]
			}
			v.Mitglieder = append(v.Mitglieder, m)
			i = len(v.Mitglieder) - 1
			index[schluessel] = i
		}
		v.Mitglieder[i].Zaehlpunkte = append(v.Mitglieder[i].Zaehlpunkte, z)
	}

	for i := range v.Mitglieder {
		schliesseMitgliedAb(&v.Mitglieder[i], tag)
	}
	sort.SliceStable(v.Mitglieder, func(a, b int) bool {
		ma, mb := v.Mitglieder[a], v.Mitglieder[b]
		if ma.Aktiv != mb.Aktiv {
			return ma.Aktiv
		}
		return strings.ToLower(ma.Name2+" "+ma.Name1) < strings.ToLower(mb.Name2+" "+mb.Name1)
	})

	for id := range nb {
		v.NetzbetreiberIDs = append(v.NetzbetreiberIDs, id)
	}
	sort.Slice(v.NetzbetreiberIDs, func(a, b int) bool {
		if nb[v.NetzbetreiberIDs[a]] != nb[v.NetzbetreiberIDs[b]] {
			return nb[v.NetzbetreiberIDs[a]] > nb[v.NetzbetreiberIDs[b]]
		}
		return v.NetzbetreiberIDs[a] < v.NetzbetreiberIDs[b]
	})

	if v.Typ == "" {
		v.Hinweise = append(v.Hinweise, "Die Art der Gemeinschaft lässt sich aus der Marktpartner-ID nicht ableiten. Bitte prüfen.")
	}
	if v.Zaehlpunkte == 0 {
		v.Hinweise = append(v.Hinweise, "Das Portal liefert für diese Gemeinschaft keine Zählpunkte.")
	}
	if len(st.Zaehlpunkte) > MaxUebernahmeZaehlpunkte {
		v.Hinweise = append(v.Hinweise, fmt.Sprintf("Es werden höchstens %d Zählpunkte übernommen.", MaxUebernahmeZaehlpunkte))
	}
	if ohneName > 0 {
		text := fmt.Sprintf("Für %d Zählpunkte liefert das Portal keinen Teilnehmer-Namen. Sie sind als eigene Mitglieder „Teilnehmer …“ vorgesehen; bitte Namen vor dem Anlegen eintragen oder später ergänzen.", ohneName)
		if ohneName == 1 {
			text = "Für 1 Zählpunkt liefert das Portal keinen Teilnehmer-Namen. Er ist als eigenes Mitglied „Teilnehmer …“ vorgesehen; bitte Namen vor dem Anlegen eintragen oder später ergänzen."
		}
		v.Hinweise = append(v.Hinweise, text)
	}
	ohneZustimmung, aktiv := 0, 0
	for _, m := range v.Mitglieder {
		for _, z := range m.Zaehlpunkte {
			if z.RegistriertSeit != "" && z.AbgemeldetAm == "" {
				aktiv++
				if z.ConsentID == "" {
					ohneZustimmung++
				}
			}
		}
	}
	if ohneZustimmung > 0 {
		v.Hinweise = append(v.Hinweise, fmt.Sprintf("Für %d von %d angemeldeten Zählpunkten fand sich im Prozessmonitor keine Zustimmungs-ID (ConsentId) des Netzbetreibers. Ohne sie geht ein Austritt nicht über EDA. Abhilfe: nach dem Einrichten der EDA-Anbindung die Zählpunktliste anfordern, dann werden sie nachgetragen.", ohneZustimmung, aktiv))
	}
	for _, m := range v.Mitglieder {
		if m.Firma {
			v.Hinweise = append(v.Hinweise, "Alle Mitglieder werden steuerlich als „Privat“ angelegt, weil das Portal dazu nichts liefert. Bei Firmen bitte die Rolle (z. B. Kleinunternehmer, regelbesteuert) danach je Mitglied einstellen.")
			break
		}
	}
	if len(v.NetzbetreiberIDs) > 1 && (v.Typ == "EEG" || v.Typ == "GEA") {
		v.Hinweise = append(v.Hinweise, "Die Zählpunkte gehören zu mehreren Netzbetreibern. Bei einer EEG oder GEA ist das ungewöhnlich; bitte prüfen.")
	}
	return v
}

func bauZaehlpunkt(p PortalZaehlpunkt, tag string) UebernahmeZaehlpunkt {
	z := UebernahmeZaehlpunkt{
		Zaehlpunkt:   p.Zaehlpunkt,
		Richtung:     "CONSUMPTION",
		Faktor:       100,
		StatusPortal: p.ECState,
		Hinweise:     []string{},
		Strasse:      kurzText(p.Strasse, 200),
		Plz:          kurzText(p.Plz, 20),
		Ort:          kurzText(p.Ort, 100),
		ConsentID:    p.ConsentID,
		ZustimmungDa: p.ConsentID != "",
	}
	if p.Erzeuger != nil && *p.Erzeuger {
		z.Richtung = "GENERATION"
		z.Anlage = p.Anlage
	} else if p.Erzeuger == nil {
		z.Hinweise = append(z.Hinweise, "Richtung im Portal nicht angegeben, als Bezug übernommen.")
	}

	verlauf := make([]FaktorEintrag, 0, len(p.Faktoren))
	for _, f := range p.Faktoren {
		if len(f.Von) == 10 {
			verlauf = append(verlauf, f)
		}
	}
	sort.SliceStable(verlauf, func(a, b int) bool { return verlauf[a].Von < verlauf[b].Von })
	z.FaktorVerlauf = verlauf

	if len(verlauf) == 0 {
		z.Hinweise = append(z.Hinweise, "Im Portal noch nicht angemeldet (Stand: "+statusText(p.ECState)+"). Ohne „Registriert seit“ werden keine Energiedaten zugeordnet; das Datum nach Abschluss der Anmeldung eintragen.")
		return z
	}
	z.RegistriertSeit = verlauf[0].Von
	aktuell := -1
	for i, f := range verlauf {
		if f.Von <= tag && (f.Bis == "" || f.Bis >= tag) {
			aktuell = i
		}
	}
	letzter := verlauf[len(verlauf)-1]
	switch {
	case aktuell >= 0:
		z.Faktor = verlauf[aktuell].Faktor
	case letzter.Bis != "" && letzter.Bis < tag:
		z.Faktor = letzter.Faktor
		z.AbgemeldetAm = letzter.Bis
		z.Hinweise = append(z.Hinweise, "Nicht mehr in der Gemeinschaft (letzter Tag "+datumDE(letzter.Bis)+").")
	default:
		// Beginn liegt in der Zukunft.
		z.Faktor = verlauf[0].Faktor
		z.Hinweise = append(z.Hinweise, "Teilnahme beginnt erst am "+datumDE(verlauf[0].Von)+".")
	}
	if len(verlauf) > 1 {
		z.Hinweise = append(z.Hinweise, fmt.Sprintf("Teilnahmefaktor hat sich %d-mal geändert; übernommen wird der aktuelle Wert, der Verlauf steht im Portal.", len(verlauf)-1))
	}
	if z.Faktor < 0 || z.Faktor > 100 {
		z.Hinweise = append(z.Hinweise, "Teilnahmefaktor außerhalb 0–100 %, auf 100 % gesetzt.")
		z.Faktor = 100
	}
	return z
}

func statusText(s string) string {
	switch strings.ToLower(s) {
	case "new":
		return "neu"
	case "requested":
		return "angefragt"
	case "accepted":
		return "angenommen"
	case "":
		return "unbekannt"
	}
	return s
}

func datumDE(iso string) string {
	if len(iso) != 10 {
		return iso
	}
	return iso[8:10] + "." + iso[5:7] + "." + iso[0:4]
}

// mitgliedsSchluessel gruppiert Zählpunkte desselben Teilnehmers. Ohne verwertbare
// Teilnehmer-Daten bleibt jeder Zählpunkt ein eigenes Mitglied.
func mitgliedsSchluessel(t Teilnehmer, zp string) string {
	if t.Kennung != "" {
		return "id:" + strings.ToLower(t.Kennung)
	}
	name := strings.ToLower(strings.Join(strings.Fields(t.Firma+" "+t.Vorname+" "+t.Nachname), " "))
	if name == "" {
		return "zp:" + zp
	}
	return "n:" + name + "|" + strings.ToLower(t.Email) + "|" + strings.ToLower(strings.Join(strings.Fields(t.Strasse+" "+t.Plz), " "))
}

func neuesMitglied(schluessel string, t Teilnehmer) UebernahmeMitglied {
	m := UebernahmeMitglied{
		Schluessel:  schluessel,
		Titel:       t.Titel,
		Email:       t.Email,
		Telefon:     t.Telefon,
		Strasse:     t.Strasse,
		Plz:         t.Plz,
		Ort:         t.Ort,
		Zaehlpunkte: []UebernahmeZaehlpunkt{},
	}
	switch {
	case t.Firma != "":
		m.Firma = true
		m.Name1 = t.Firma
	case t.Vorname != "" || t.Nachname != "":
		m.Name1 = t.Vorname
		m.Name2 = t.Nachname
		if m.Name1 == "" {
			m.Name1, m.Name2 = t.Nachname, ""
		}
	}
	m.NameAusPortal = m.Name1 != ""
	return m
}

// schliesseMitgliedAb setzt Beitritt/Austritt aus den Zählpunkten.
func schliesseMitgliedAb(m *UebernahmeMitglied, tag string) {
	alleWeg := len(m.Zaehlpunkte) > 0
	letzter := ""
	for _, z := range m.Zaehlpunkte {
		if z.RegistriertSeit != "" && (m.BeitrittsDatum == "" || z.RegistriertSeit < m.BeitrittsDatum) {
			m.BeitrittsDatum = z.RegistriertSeit
		}
		if z.AbgemeldetAm == "" {
			alleWeg = false
		} else if z.AbgemeldetAm > letzter {
			letzter = z.AbgemeldetAm
		}
	}
	m.Aktiv = !alleWeg
	if alleWeg {
		m.AustrittsDatum = letzter
	}
	sort.SliceStable(m.Zaehlpunkte, func(a, b int) bool {
		if m.Zaehlpunkte[a].Richtung != m.Zaehlpunkte[b].Richtung {
			return m.Zaehlpunkte[a].Richtung == "CONSUMPTION"
		}
		return m.Zaehlpunkte[a].Zaehlpunkt < m.Zaehlpunkte[b].Zaehlpunkt
	})
}

func kurzText(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
