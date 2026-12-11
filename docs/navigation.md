# Richtlinie: Neue Elemente in die Menüführung einfügen

Diese Datei legt fest, wo neue Seiten, Ansichten, Aktionen und Einstellungen in der Plattform ihren Platz bekommen. Ziel: Die Plattform darf wachsen, ohne dass die Menüführung wieder verschachtelt oder unübersichtlich wird.

## 1. Die drei Ebenen

| Ebene | Wofür | Grenze |
|---|---|---|
| **Seitenleiste** | Arbeitsbereiche, die man regelmäßig aufsucht | höchstens 12 Punkte je EEG, in Gruppen |
| **Reiter** | Unterseiten eines Bereichs (Listen, Ansichten, Berichte) | höchstens 12 je Bereich, eine Zeile |
| **Detailseite** | ein einzelner Datensatz (Mitglied, Zählpunkt, Rechnung, Lauf) | erreichbar über die Liste, nie über das Menü |

Es gibt **keine aufklappbaren Untermenüs** und höchstens drei Klicks bis zu jeder Seite (Bereich › Reiter › Datensatz).

Gruppen der Seitenleiste:

- **Gemeinschaft:** Mitglieder, E-Mails
- **Energie:** Daten importieren, EDA, Auswertungen
- **Abrechnung:** Abrechnung, Tarifpläne, Buchhaltung
- **Einstellungen** (eigene Seitenleiste, siehe 4.)
- **Organisation:** Alle Gemeinschaften, Benutzerverwaltung (EEG-übergreifend)

Die Übersicht steht immer ganz oben und gehört zu keiner Gruppe.

## 2. Wohin gehört etwas Neues? (der Reihe nach prüfen)

1. **Ist es eine Einstellung?** → Einstellungen (siehe 4.). Nie als eigener Menüpunkt und nie als Schalter auf einer Arbeitsseite.
2. **Ist es eine Handlung** (anlegen, starten, exportieren, importieren)? → Schaltfläche auf der Seite, auf der man sie braucht. Kein Menüpunkt und kein Reiter. Beispiel: „Buchung erfassen“ ist eine Schaltfläche im Journal.
3. **Betrifft es einen einzelnen Datensatz?** → auf dessen Detailseite, als Karte oder Abschnitt. Beispiel: Mehrfachteilnahme eines Zählpunkts wird am Zählpunkt bearbeitet.
4. **Ist es eine Ansicht oder Liste zu einem bestehenden Bereich?** → neuer **Reiter** in diesem Bereich. Beispiel: Jahresbericht ist ein Reiter unter Auswertungen.
5. **Ist es ein neuer Arbeitsbereich**, der regelmäßig gebraucht wird und in keinen Bereich passt? → erst dann ein neuer **Menüpunkt** in der passenden Gruppe. Im Pull Request begründen, warum 1. bis 4. nicht passen.
6. **Ist es ein Hinweis, um den man sich kümmern muss?** → zusätzlich ein Eintrag unter „Zu tun“ auf der Übersicht, mit Link zur passenden Seite.

Hat ein Bereich nur noch einen sichtbaren Reiter, wird die Reiterleiste nicht angezeigt.

## 3. Optionale Funktionen (Schalter je EEG)

Jede Funktion, die nicht jede Gemeinschaft braucht, bekommt einen Schalter unter **Einstellungen › Gemeinschaft › Funktionen**.

- **Standard für neue EEGs: aus.** Ausnahmen sind Funktionen, die fast jede Gemeinschaft braucht; derzeit Beitritte und Aussendungen (Standard an). Was zum Kern gehört (Mitglieder, Daten, Abrechnung, Tarifpläne), hat gar keinen Schalter.
- **Ändern dürfen nur Admins** (wie die übrigen Einstellungen mit Wirkung auf Mitglieder); normale Benutzer sehen die Schalter nur lesend.
- Der Schalter steht in der Gruppe, zu der die Funktion in der Seitenleiste gehört (Mitglieder, Energie, Abrechnung, Kommunikation), mit einem Satz, was sie tut.
- **Ausgeschaltet heißt in der Regel nur ausgeblendet:** Menüpunkt, Reiter, Einstellungs-Eintrag, Hinweise unter „Zu tun“ und Elemente auf Detailseiten verschwinden. Daten bleiben, die API bleibt. **Ausnahmen**, weil sie bestehende Schalter des Kerns verwenden: „Werbeprämien“ (`referral_enabled`: Portal-Reiter weg, Empfehlungscodes beim Beitritt werden ignoriert, keine neuen Prämien; vergebene Prämien werden weiter verrechnet) und „Zusatzzähler“ (`extra_meters_enabled`: Zusatzzähler werden in neuen Rechnungen nicht mehr berechnet). Die Beschreibung jedes Schalters sagt, was er bewirkt.
- „Beitritte“ ausschalten blendet nur die Liste aus; das öffentliche Beitrittsformular bleibt über seinen Link erreichbar und nimmt weiter Anträge an.
- Wer eine ausgeblendete Seite direkt aufruft, sieht einen Hinweis „ausgeschaltet“ mit Link zum Einschalten, keine Fehlerseite.
- **Ausschalten nur erlauben, wenn im Hintergrund nichts weiterläuft**, das man dann nicht mehr sieht. „EDA“ lässt sich nur ausschalten, solange keine EDA-Zugangsdaten gespeichert sind, die EEG nicht über PONTON sendet und kein EDA-Prozess mehr läuft (pending, sent, first_confirmed). „Beitritte“ nur, solange kein Antrag in Bearbeitung ist (pending, admin_created, approved, eda_sent). „EDA-Portal (inoffiziell)“ (falls installiert) nur, solange der Portal-Zugang nicht aktiv ist. Ist das nicht erfüllt, gilt die Funktion als eingeschaltet, der Schalter ist gesperrt und sagt, warum; die API antwortet auf das Ausschalten mit 409. Nicht abgedeckt: Steht der EDA-Dienst des Servers insgesamt auf `EDA_TRANSPORT=PONTON`, laufen alle EEGs über den Messenger, auch solche mit ausgeschaltetem Schalter (die Beschreibung des Schalters sagt das).
- Funktionen ohne Bedeutung für eine einzelne EEG (z. B. App-Schnittstelle) bleiben Server-Schalter (Umgebungsvariable) und erscheinen dann nicht unter „Funktionen“.
- Ein Bereich verschwindet nur dann ganz aus der Seitenleiste, wenn alle seine Reiter ausgeblendet sind oder der Bereich selbst eine Funktion ist (z. B. EDA, Buchhaltung).

## 4. Einstellungen

Beim Klick auf „Einstellungen“ zeigt die Seitenleiste nur die Einstellungen, oben mit „← Zurück zur Gemeinschaft“. Gruppen:

| Gruppe | Inhalt | Wächst? |
|---|---|---|
| Gemeinschaft | Allgemein, Funktionen | selten |
| Abrechnung | Rechnungen, Rechnungsdesign, SEPA, Auto-Abrechnung, Lücken-Alarm | selten |
| Kommunikation | Rechnungs-E-Mail, Beitritte, Dokumente, Mitgliederportal | selten |
| **Zusatzfunktionen** | je eingeschaltete Funktion ein Eintrag (EDA, Buchhaltung (E/A), Now-Cast, …) | **ja, hier kommt Neues hin** |
| System | System, Diagrammfarben, Messwerte-Debug | selten |

Regeln:

- Neue Einstellungen einer optionalen Funktion gehören in deren eigenen Eintrag unter **Zusatzfunktionen**, nicht in einen bestehenden Eintrag.
- Neue Einstellungen des Kerns gehören in den passenden bestehenden Eintrag.
- **Jeder Eintrag speichert für sich**, mit eigenem API-Endpunkt (Muster: `GET/PUT /eegs/{eegID}/<thema>/settings`, wie bei Werbeprämien, Lastspitze, Grußformel). Neue Felder nicht in das große EEG-Formular mit versteckten Feldern einbauen: Ein vergessenes Feld wird dort beim Speichern eines anderen Reiters still zurückgesetzt.
- Hat die Seite „Funktionen“ später mehr als etwa 15 Schalter, werden ihre Gruppen zu Reitern.

## 5. Übersicht

- Oben **„Zu tun“**: nur Dinge, um die sich jemand kümmern muss, jeweils mit Link. Neue Funktionen dürfen hier einen Hinweis beisteuern, wenn sie eingeschaltet sind.
- Darunter **„Stand der Gemeinschaft“**: wenige Kennzahlen.
- Unten **„Schnell starten“**: höchstens vier häufige Handlungen.
- **Keine Kacheln, die das Menü wiederholen.**

## 6. Benennung

- Deutsch und aus Sicht der Anwender, nicht aus dem Code (z. B. „Beitritte“ statt „Onboarding“, „Werbeprämien“ statt „Referrals“).
- Menüpunkte und Reiter sind Substantive, Schaltflächen sind Verben („Abrechnung starten“).
- Dieselbe Bezeichnung in Seitenleiste, Reiter, Brotkrumen-Pfad und Seitenüberschrift.
- Rechtlich belegte Begriffe meiden (z. B. nie „Sozialtarif“).

## 7. Technische Umsetzung

- **Zentrale Liste:** `web/lib/navigation.ts` beschreibt alle Bereiche (Schlüssel, Bezeichnung, Gruppe, Symbol, Reiter, zugehöriger Schalter), die Einstellungs-Einträge und die Schalter der Seite „Funktionen“. Daraus entstehen die Seitenleiste (`web/components/nav.tsx`), die Reiterleisten (`web/components/bereich-rahmen.tsx`, einmal im EEG-Layout eingebunden) und die Seite Einstellungen › Funktionen. Eine neue Seite wird **nur dort** eingetragen. Tests: `node --experimental-strip-types --test web/lib/navigation.test.mjs` (auch in der CI); sie prüfen unter anderem, dass jede Seite unter `app/eegs/[eegId]` und `app/admin` sowie jeder Reiter der Einstellungsseite eingeordnet ist.
- **Schalter je EEG:** Tabelle `eeg_funktionen` (Migration `20261211094853`), `GET/PUT /api/v1/eegs/{eegID}/funktionen` (`api/internal/handler/funktionen.go`, Liste `funktionenDefs`), nicht im großen EEG-Update. Fehlt eine Zeile, gilt der Standard aus `funktionenDefs` (bei neuen EEGs aus, außer Beitritte und Aussendungen); die Migration hat für bestehende EEGs alles eingeschaltet, `scripts/reset-demo.sql` schaltet für die Demo-EEG alles ein. `PUT` nur für Admins (sonst 403), `GET` liefert `darf_aendern`. Werbeprämien und Zusatzzähler nutzen ihre bestehenden Spalten `referral_enabled` und `extra_meters_enabled`.
- **Neue optionale Funktion:** Schlüssel in `funktionenDefs` (Go) und in `FunktionKey`/`FUNKTIONEN` (TypeScript) ergänzen, Reiter oder Bereich in `navigation.ts` mit `funktion` verknüpfen. Soll sie bei bestehenden EEGs eingeschaltet sein, trägt eine eigene Migration die Zeilen nach.
- **Ausgeblendete Seiten:** `bereich-rahmen.tsx` zeigt bei Direktaufruf den Hinweis „ausgeschaltet“ mit Link zum Einschalten, statt der Seite. Die Seiten selbst brauchen dafür nichts.
- **Elemente auf Detailseiten:** Die Seite fragt den Stand selbst ab (`standAus(await ladeFunktionen(token, eegId))` aus `lib/funktionen.ts`) und blendet ihre Abschnitte aus, z. B. die EDA-Abschnitte auf den Zählpunkt-Seiten.
- **Zahlen im Menü:** Etwas, das wartet, darf als kleine Zahl neben Menüpunkt und Reiter stehen (`ZahlMarke`, Beispiel wartende Beitritte in `lib/offene-beitritte.tsx`), nur solange die Funktion eingeschaltet ist.
- Ausblenden ist nur Darstellung: Die API prüft die eigenen Schalter nicht (Sperren beim Ausschalten → 409, siehe Abschnitt 3). Werbeprämien und Zusatzzähler wirken über ihre Spalten wie bisher.
- Das große Einstellungsformular schickt `extra_meters_enabled` nicht mehr mit; `PUT /eegs/{eegID}` lässt den Wert unverändert, wenn das Feld fehlt.
- **Wege zu den Energiedaten** stehen unter Funktionen › Energie getrennt: Excel-Import und Stammdaten immer an (kein Schalter, Hinweis aus `FESTE_FUNKTIONEN`), „EDA“ (edanet-Postfach oder PONTON, der Übertragungsweg wird unter Einstellungen › EDA gewählt) ein Schalter. Der Schalter „EDA-Portal (inoffiziell)“ gehört zu einem eigenen Beitrag: Die API liefert ihn nur, wenn dessen Tabelle `eda_portal_zugang` existiert und `EDA_PORTAL_ENABLED=true` gesetzt ist; sonst fehlt er überall (auch der Einstellungs-Eintrag „EDA-Portal“). Alle `eda_portal`-Bezüge in diesem Zweig sind Vorbereitung für diesen Beitrag und im Kern unsichtbar.

## 8. Checkliste für jeden Pull Request mit neuer Seite oder Funktion

- [ ] Platz nach Abschnitt 2 bestimmt und im PR genannt (Menüpunkt, Reiter, Detailseite, Schaltfläche oder Einstellung)
- [ ] In `web/lib/navigation.ts` eingetragen, nicht von Hand in der Seitenleiste
- [ ] Optional? Dann Schalter unter Funktionen, Standard aus, Hinweisseite bei Direktaufruf
- [ ] Einstellungen im richtigen Eintrag, mit eigener Speicherung
- [ ] Höchstens 3 Klicks von der Übersicht, keine aufklappbaren Untermenüs
- [ ] Bezeichnung deutsch, gleich in Menü, Reiter und Überschrift
- [ ] Bei Bedarf Hinweis unter „Zu tun“
