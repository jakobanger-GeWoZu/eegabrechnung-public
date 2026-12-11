# Kostenvergleich mit und ohne EEG

Der Kostenvergleich zeigt je Mitglied und Kalenderjahr, Monat für Monat, was Lieferant, Netzbetreiber (inkl. Abgaben) und Energiegemeinschaft verrechnen *sollten*, und was ohne EEG angefallen wäre:

- **Bezug:** ohne EEG kommt der gesamte Verbrauch vom Lieferanten und trägt das volle Netzentgelt. Mit EEG kommt der EEG-Anteil von der Gemeinschaft, mit reduziertem Netz-Arbeitspreis (Ermäßigung siehe „Hinweise zur Rechnung“) und je nach Gemeinschaftstyp ohne Elektrizitätsabgabe bzw. Förderbeitrag.
- **Einspeisung:** ohne EEG geht alles an den Abnehmer, mit EEG geht der Rest an den Abnehmer und der EEG-Anteil wird von der Gemeinschaft gutgeschrieben. Beide Seiten werden mit derselben Umsatzsteuer gerechnet, nämlich der des Mitglieds als Verkäufer (wie auf der Gutschrift der EEG: pauschalierter Landwirt 13 %, mit UID 20 %, sonst 0 %). Die eingetragenen Einspeisetarife gelten als netto.

Die EEG-Beträge stammen aus einem Probelauf der Abrechnung (wie „Offener Betrag“), die Mengen aus den Energiedaten. Das Ergebnis ist eine Schätzung, keine Rechnung.

## Einschalten

Der Kostenvergleich ist standardmäßig **aus**. Eingeschaltet wird er für die ganze Installation mit `KOSTENVERGLEICH_ENABLED=true` (`.env`, danach API neu starten). Ohne den Schalter gibt es die Routen nicht (404), die Oberfläche zeigt weder Karte noch Einstellungen noch Dashboard-Hinweis, das Portal keinen Tab, und die Datenquelle der Netzentgelte wird nie abgerufen. Mit dem Schalter sieht jede EEG die Karte und die Einstellungen; der Portal-Tab „Kosten“ bleibt je EEG aus, bis ein Admin ihn einschaltet.

## Wo es zu finden ist

| Ort | Inhalt |
|-----|--------|
| Mitgliedsseite › Karte „Kostenvergleich“ | Vergleich eines Mitglieds, eigener Vertrag des Mitglieds |
| `/eegs/<id>/kostenvergleich` „Ersparnis der Gemeinschaft“ | Summe aller Mitglieder, Schwankungsbreite, Liste je Mitglied |
| Einstellungen › System › Kostenvergleich | Drei Reiter: „Übersicht“ (Stand heute je Baustein, Einrichtung in drei Schritten, Portal-Schalter), „Netz und Abgaben“ (Meldungen der Datenquelle, gespeicherte Netzwerte), „Lieferant und Einspeisung“ (E-Control-Abfrage mit einem Knopf „Übernehmen“, gespeicherte Lieferantenwerte, E-Control-Zugang) |
| Mitgliederportal › Tab „Kosten“ | nur wenn eingeschaltet (Standard: aus) |

## Schwankungsbreite

Weil die Ersparnis stark vom Vergleichstarif abhängt, wird sie gegen bis zu drei Tarife gerechnet:

| Variante | Bezug | Einspeisung |
|----------|-------|-------------|
| Örtlicher Landesversorger (nur mit E-Control-Werten für den eigenen Netzbereich) | günstigstes rechenbares Produkt der Marke des örtlichen Landesversorgers im eigenen Netzbereich – nicht unbedingt dessen Standardprodukt | Einspeisetarif dieser Marke |
| Durchschnitt aller Angebote | Mittel aller rechenbaren Produkte | Mittel aller Einspeisetarife |
| Günstigstes Angebot | billigstes rechenbares Produkt | höchste Einspeisevergütung |

Stammen die Werte nicht aus dem E-Control-Tarifkalkulator (von Hand eingetragen), heißt die Variante „Richtwert der EEG (laut Eingabe der Verwaltung)“. Gibt es für den Netzbereich des Mitglieds keine eigene Lieferantenzeile, wird mit der Zeile eines anderen Netzbereichs gerechnet; die Variante heißt dann „Ersatzwert aus einem anderen Netzbereich“, und ein Hinweis erscheint. Hat ein Mitglied seinen eigenen Vertrag eingetragen, kommt „Ihr eigener Vertrag“ dazu. Die Spanne nennt den kleinsten und größten Vorteil über alle Varianten, die für jeden Monat Werte haben.

## Referenzwerte

Je EEG gibt es Zeilen mit „gültig ab“ (optional je Netzbetreiber): Netzentgelte, Abgaben, Lieferanten- und Einspeisepreis sowie die Marktwerte für die Schwankungsbreite. Gerechnet wird je Monat mit der neuesten Zeile, die zu diesem Monat schon gilt. Netz und Abgaben kommen aus der Datenquelle (Reiter „Netz und Abgaben“), Lieferant und Einspeisung aus dem E-Control-Tarifkalkulator (Reiter „Lieferant und Einspeisung“). Beide Reiter haben einen kleinen Link „Eigene Werte eintragen“: Das Fenster ist mit den aktuell gültigen Werten vorbefüllt und speichert nur die Werte seines Reiters (`POST …/tarife` mit `nur: "netz"|"lieferant"`); die übrigen Werte einer Zeile mit demselben „gültig ab“ bleiben erhalten. Die Lieferantenwerte fragt der Reiter beim Öffnen selbst ab (PLZ aus der Adresse der EEG, je Browser und Tag zwischengespeichert, weil jeder Abruf für die Meldung an E-Control zählt); gibt es noch keine, gelten die ersten ab 1.1. des laufenden Jahres, sonst ab dem 1. des Monats.

## Netzentgelte aus der gemeinsamen Datenquelle

Netzentgelte und EEG-Ermäßigungen ändern sich mit jeder neuen Verordnung, manchmal auch mitten im Jahr. Dafür gibt es die öffentliche Datenquelle [netzentgelte-at](https://github.com/jakobanger-GeWoZu/netzentgelte-at): Werte aus den Verordnungen, jeder mit „gültig ab“, Status (Entwurf oder in Kraft) und Fundstelle. Ein täglicher Wächter meldet dort neue Verordnungen aus dem RIS.

Die API lädt die Datenquelle alle 6 Stunden, nur bei eingeschaltetem Kostenvergleich (`NETZENTGELTE_URL`, leer = Standardadresse, `off` = aus) und behält bei einem Fehler den letzten guten Stand. **Übernommen wird nichts automatisch.** Jede EEG wählt unter Einstellungen › Kostenvergleich › „Netzentgelte aus der gemeinsamen Datenquelle“:

- **Netzbereich**: erkennt das Tool an der Zählpunktnummer. Die ersten 8 Zeichen (z. B. `AT002000`) nennen den Netzbetreiber, die Netzbetreiber-Liste der Datenquelle ordnet ihn einem Netzbereich zu. Kennt die Liste einen Netzbetreiber nicht, erscheint er unter „Netzbetreiber ohne Netzbereich“; ein Admin wählt den Netzbereich einmal (Vorschlag aus der PLZ der Zählpunkte), das gilt für alle EEGs der Organisation.
- Je Netzbereich der EEG eine **Vorgabe** für Netzebene (Haushalte: 7) und Tarifart (automatisch: nicht leistungsgemessen, bei Netzebene 7 mit Übergangsregel, falls vorhanden).
- **Netzebene je Zählpunkt**: Auf der Mitgliedsseite in der Karte „Kostenvergleich“ unter „Netzebene je Zählpunkt“ lässt sich für jeden Zählpunkt eine eigene Netzebene und Tarifart wählen (z. B. Gewerbebetrieb auf Netzebene 6). Dann erscheint in den Einstellungen ein eigener Abschnitt „Netzbereich …, Netzebene 6“ mit eigenen Meldungen und eigenen Referenzwerten. Gerechnet wird mit den Bezugs-Zählpunkten des Mitglieds; haben sie verschiedene Netzebenen, gilt der erste und der Kostenvergleich weist darauf hin. Solange für die Netzebene nichts übernommen ist, rechnet das Mitglied mit den allgemeinen Werten (mit Hinweis).
- Der **Hauptnetzbereich** (bei lokalen und regionalen EEGs der einzige) schreibt in die allgemeinen Referenzwerte. Hat eine BEG oder P2P-Gemeinschaft Zählpunkte in mehreren Netzbereichen, bekommt jeder weitere Netzbereich eigene Referenzwert-Zeilen („Gilt für: Netzbereich …“). Jedes Mitglied wird mit dem Netzbereich seiner Zählpunkte gerechnet; Reihenfolge: Zeile für den Netzbetreiber, dann für den Netzbereich, dann allgemein.
- Die Ermäßigung ergibt sich aus Gemeinschaftstyp und ECType (EEG lokal bzw. regional; BEG ohne). Für GEA, P2P und EVA hat die Datenquelle noch keinen Wert; siehe „Hinweise zur Rechnung“.
- **Abgaben** kommen aus derselben Quelle: Elektrizitätsabgabe (bei Netzebene 7 nicht leistungsgemessen zwei Sätze: Haushalt für Privatpersonen und „sonstige“ für alle anderen; sonst nur „sonstige“), Erneuerbaren-Förderbeitrag (Arbeit + Netzverlust) und Förderpauschale samt Förderbeitrag je Zählpunkt. Ein Förderbeitrag je kW wird nur angezeigt.

Gibt es neue Werte ab einem Stichtag, erscheint dort und auf dem EEG-Dashboard eine Meldung mit „bisher“ und „neu“ und dem Link zur Verordnung:

- **Übernehmen** (nur in Kraft stehende Werte): schreibt Arbeitspreis, Netzverlust, Pauschale, Ermäßigung und Abgaben in die Referenzwerte ab dem Stichtag. Gibt es schon eine Zeile ab diesem Tag, ändern sich nur ihre Netzwerte; sonst entsteht eine neue Zeile mit den übrigen Werten (Lieferant, Abgaben, Einspeisung) der bis dahin gültigen Zeile. Wer wann übernommen hat, steht bei der Meldung.
- **Eigene Werte eintragen**: öffnet ein Fenster, vorbefüllt mit den neuen Werten. Nach dem Speichern gilt die Meldung als erledigt. So lassen sich auch Entwürfe vorab verwenden.
- **Später**: blendet die Meldung 7 Tage aus, höchstens bis zum Stichtag.

Ändert sich ein Wert oder wird ein Entwurf kundgemacht, kommt die Meldung neu. Meldungen für Zeiträume, für die die EEG schon spätere Referenzwerte hat, gelten als erfasst. Leistungspreise (ct/kW) werden angezeigt, aber nicht gerechnet, weil die Leistung je Mitglied fehlt.

Die Ermäßigung auf den Netz-Arbeitspreis steht damit je Zeile der Referenzwerte (Spalte „Ermäßigung“, leer = Regel aus den Einstellungen). Jeder Monat wird mit der Ermäßigung seiner Zeile gerechnet, also z. B. 2026 mit 28 % und ab 2027 mit 22 %.

## E-Control-Tarifkalkulator

### Zugang

1. Zugang per Mail an **tarifkalkulator@e-control.at** beantragen. Jeder Betreiber braucht einen eigenen Zugang; die Zugangsdaten dürfen nicht weitergegeben werden.
2. Zuerst gibt es nur die **Testumgebung** `https://api-dev.e-control.at/rc/1.0`. Die **Produktivumgebung** `https://api.e-control.at/rc/1.0` gibt es erst nach Abnahme der Darstellung durch E-Control. Produktiv nie zum Entwickeln oder Testen verwenden.
3. Zugang eintragen unter Einstellungen › Kostenvergleich › „Zugang zum E-Control-Tarifkalkulator“ (nur Admins): Umgebung, Benutzer, Passwort, dann „Verbindung prüfen“. Der Zugang gilt für alle EEGs der Organisation. Das Passwort wird mit `CREDENTIAL_ENCRYPTION_KEY` verschlüsselt gespeichert und nie wieder angezeigt.
4. Einen gemeinsamen Zugang für alle Organisationen einer Installation (z. B. über `.env`) gibt es bewusst nicht: Jede Organisation trägt ihren eigenen ein.

### Was abgefragt wird

Auf Knopfdruck („Vorschlag holen“) für die PLZ der EEG: Netzbetreiber, zwei Tarifvergleiche (3.500 und 2.000 kWh, daraus Netz und Abgaben in ct/kWh und €/Jahr) und die Einspeisetarife. Die Werte werden gespeichert; der Vergleich selbst ruft die Schnittstelle nicht auf. Jeder Aufruf wird je Organisation und Monat gezählt; die Einstellungsseite zeigt die Summen je Quartal.

**Aufgabenteilung:** Aus dem Tarifkalkulator kommen nur Lieferant, Einspeisung und Marktwerte (Abschnitt „Lieferant und Einspeisung (E-Control-Tarifkalkulator)“). Netzentgelte, Abgaben und EEG-Ermäßigung kommen ausschließlich aus der Datenquelle „netzentgelte-at“ (oder von Hand), weil der Tarifkalkulator nur den heutigen Stand, nur Netzebene 7 und nur Jahressummen liefert. Seine Netzwerte werden gespeichert (`netz_quelle = 'econtrol'`) und nur zur Kontrolle verwendet: Weichen sie von den Werten ab, mit denen gerechnet wird, zeigt der Abschnitt „Netzentgelte“ „Bitte prüfen“. **Kein stilles Ausweichen:** Fehlen für einen Monat Netzentgelte (nicht übernommen, auch nicht für den eigenen Netzbereich bzw. die eigene Netzebene des Mitglieds oder Netzbetreiber ohne Netzbereich) oder ohne eigenen Vertrag der Lieferanten- bzw. Einspeisepreis, wird dieser Monat nicht gerechnet und der Hinweis sagt, was zu tun ist. „Übernehmen“ schreibt nur Netzentgelte und Abgaben; Lieferant und Einspeisung bleiben in ihren eigenen Zeilen. Entwürfe einer Verordnung erscheinen nur als kurzer Hinweis, Übernehmen geht erst nach der Kundmachung.

### Pflichten laut Nutzungsbedingungen (Stand 25.03.2026)

- Vor der Freischaltung für Mitglieder die Darstellung von E-Control abnehmen lassen (Portal-Tab erst danach einschalten).
- Bei Werten aus dem Tarifkalkulator „Datenquelle: E-Control Tarifkalkulator“ mit Link und den Haftungsausschluss anzeigen (macht die Oberfläche automatisch).
- Zugriffszahlen quartalsweise an E-Control melden (Zähler auf der Einstellungsseite).
- Grenzen: 2.500 Zugriffe je Stunde, 30 gleichzeitige Zugriffe für alle Nutzer.
- Zugangsdaten nicht weitergeben.

### Offene Fragen an E-Control

- Die Nutzungsbedingungen (3.3.1, 3.3.4) verbieten, die Daten zu verändern. Der Vergleich rechnet mit den Werten weiter (Aufteilung von Netz und Abgaben, EEG-Anteil) und bildet für die Schwankungsbreite Durchschnitt und Minimum über alle Produkte. Vor dem Einschalten des Portals bei E-Control klären, ob das zulässig ist.
- Die Testumgebung liefert Testdaten. Bis zum Produktivzugang die Referenzwerte für echte Auswertungen von Hand prüfen.

## Hinweise zur Rechnung

- Bei `fee_billing_mode = per_invoice` sind die Fixgebühren im Probelauf je Monat überschätzt; die Antwort weist darauf hin.
- **Ermäßigung des Netz-Arbeitspreises** für den EEG-Anteil: aus der übernommenen Zeile der Datenquelle (je Netzebene, z. B. regional NE 6/7 28 %, NE 4/5 64 % für 2026), sonst die Regel der Einstellungen. Ohne Wert aus der Datenquelle gilt für EEG auf Netzebene 6/7 lokal 57 %, regional 28 %. Der ermäßigte Arbeitspreis wird kaufmännisch auf 2 Nachkommastellen gerundet (wie in der Verordnung). **Noch nicht hinterlegt** ist die Ermäßigung für GEA, P2P und EVA sowie für EEG auf Netzebene 1–5 ohne Wert aus der Datenquelle: Diese Monate werden ohne Ermäßigung gerechnet, mit `*` markiert, und der Hinweis „Ermäßigung für diese Gemeinschaftsart noch nicht hinterlegt“ erscheint. Die Datenquelle kennt einen „Standortbereich“ (100 %, Entwurf 2027); er wird bewusst keinem Gemeinschaftstyp zugeordnet, solange die Rechtslage das nicht eindeutig sagt. BEG: keine Ermäßigung.
- **Bekannte Grenze:** Eine in den Einstellungen eingetragene Ermäßigung gilt für alle Netzebenen gleich. Wer Mitglieder auf verschiedenen Netzebenen hat, übernimmt besser die Werte der Datenquelle je Netzebene oder trägt die Ermäßigung je Zeile ein.
- **Elektrizitätsabgabe** nach Rolle des Mitglieds: Privatpersonen (Rolle „privat“ oder leer) zahlen den Haushaltssatz (2026: 0,1 ct/kWh), Unternehmen, Vereine und Gemeinden den allgemeinen Satz (2026: 0,82 ct/kWh). Bei Kleinunternehmern und pauschalierten Landwirten ist offen, ob Haushalt oder Betrieb; gerechnet wird mit dem allgemeinen Satz und einem Hinweis. Fehlt der allgemeine Satz in den Referenzwerten, gilt der eingetragene für alle (mit Hinweis).
- **Fixkosten je Zählpunkt:** Netzpauschale, Förderpauschale und Grundgebühr des Lieferanten werden je Bezugs-Zählpunkt gerechnet. Reine Erzeuger zahlen sie im Vergleich nicht (sie fallen mit und ohne EEG gleich an). Gezählt werden die heute angemeldeten Bezugs-Zählpunkte, für das ganze Jahr (Vereinfachung).
- **Quellen je Baustein:** Unter jedem Vergleich steht, woher Lieferant, Einspeisung, Netz und Marktwerte stammen (E-Control-Tarifkalkulator, Verordnung über die Datenquelle netzentgelte-at, von Hand). Durchschnitt, günstigstes Angebot und die Aufteilung in Arbeitspreis und Pauschale sind eigene Berechnungen und so gekennzeichnet. Der Hinweis auf E-Control samt Haftungsausschluss erscheint nur, wenn wirklich E-Control-Werte verwendet werden.
- **Portal-Sperre:** Solange Lieferantenwerte aus der E-Control-Testumgebung stammen oder der eingetragene E-Control-Zugang nur für die Testumgebung gilt (und E-Control-Werte gespeichert sind), lässt sich der Portal-Tab nicht einschalten (409), und ein schon eingeschalteter Tab wird den Mitgliedern nicht gezeigt.
- **Mitgliederportal:** Mitglieder sehen eigene, verständliche Hinweise statt der Hinweise für die Verwaltung. Je Mitglied sind höchstens 6 Berechnungen pro Minute möglich (sonst 429).
- **Ganze EEG:** Die Berechnung macht einen Probelauf je Monat für alle Mitglieder und läuft im Hintergrund. Ist sie nach 20 Sekunden nicht fertig, antwortet die API mit 202 („läuft“), die Seite fragt alle 3 Sekunden nach. Das Ergebnis bleibt 30 Minuten zwischengespeichert (Anzeige „berechnet …“; „Neu berechnen“ = `neu=1`). Je EEG läuft höchstens eine Berechnung gleichzeitig (ein anderes Jahr → 409).

## API

```
GET    /api/v1/eegs/{eegID}/members/{memberID}/kostenvergleich?jahr=
PUT    /api/v1/eegs/{eegID}/members/{memberID}/kostenvergleich/vertrag
GET    /api/v1/eegs/{eegID}/kostenvergleich/gesamt?jahr=
GET    /api/v1/eegs/{eegID}/kostenvergleich/einstellungen
PUT    /api/v1/eegs/{eegID}/kostenvergleich/einstellungen           (Admin)
POST   /api/v1/eegs/{eegID}/kostenvergleich/tarife                  (Admin)
DELETE /api/v1/eegs/{eegID}/kostenvergleich/tarife/{tarifID}        (Admin)
GET    /api/v1/eegs/{eegID}/kostenvergleich/econtrol                (Admin, Vorschau)
POST   /api/v1/eegs/{eegID}/kostenvergleich/econtrol                (Admin, Vorschlag speichern)
GET    /api/v1/eegs/{eegID}/kostenvergleich/econtrol-zugang         (Admin)
PUT    /api/v1/eegs/{eegID}/kostenvergleich/econtrol-zugang         (Admin) {umgebung, benutzer, passwort}
DELETE /api/v1/eegs/{eegID}/kostenvergleich/econtrol-zugang         (Admin)
GET    /api/v1/eegs/{eegID}/kostenvergleich/netzentgelte            (Vorschläge, Stand der Datenquelle)
PUT    /api/v1/eegs/{eegID}/kostenvergleich/netzentgelte/auswahl    (Admin) {netzbereich, netzebene, tarifart, haupt}
GET/PUT /api/v1/eegs/{eegID}/members/{memberID}/kostenvergleich/zaehlpunkte (PUT Admin) {meter_point_id, netzebene|null, tarifart}
PUT    /api/v1/eegs/{eegID}/kostenvergleich/netzentgelte/netzbetreiber (Admin) {kennung, netzbereich} – Netzbereich für einen unbekannten Netzbetreiber, gilt für die Organisation; leer = Zuordnung entfernen
POST   /api/v1/eegs/{eegID}/kostenvergleich/netzentgelte/aktualisieren (Admin, höchstens 1× je Minute)
POST   /api/v1/eegs/{eegID}/kostenvergleich/netzentgelte/{fingerprint}/uebernehmen (Admin, nur in Kraft)
POST   /api/v1/eegs/{eegID}/kostenvergleich/netzentgelte/{fingerprint}/spaeter     (Admin)
POST   /api/v1/eegs/{eegID}/kostenvergleich/econtrol-zugang/pruefen (Admin) {plz}
GET    /api/v1/public/portal/kostenvergleich/settings
GET    /api/v1/public/portal/kostenvergleich?jahr=
PUT    /api/v1/public/portal/kostenvergleich/vertrag
```
