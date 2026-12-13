# EDA-Portal-Abruf und Übernahme (inoffizielle Schnittstelle)

Die Plattform kann Energiedaten und Stammdaten direkt aus dem EDA-Portal (eda-portal.at, Prozessmonitor) holen, statt dass jemand Excel-Berichte herunterlädt. Sie nutzt dafür die interne Web-API des Portals. Diese ist nicht dokumentiert und kann sich ohne Ankündigung ändern.

## Einschalten

- An der API `EDA_PORTAL_ENABLED=true` setzen (docker-compose: `${EDA_PORTAL_ENABLED:-false}`). Ohne den Schalter gibt es die Routen nicht (404), und die Oberfläche blendet Reiter, Karte und Übernahme aus.
- Je EEG unter EEG-Einstellungen › EDA-Portal: E-Mail und Passwort des Portal-Kontos, Portal-ID (leer = automatisch über die RC-Nummer `eda_marktpartner_id`), „Täglich automatisch abholen“.
- Voraussetzung: Der Excel-Import liest Wiener Ortszeit (Migration `20261203150000`). Sonst liegen Excel-Werte 1–2 h versetzt und ergeben neben Portal- und Mail-Werten Doppelzeilen.

## Zugang

- Je EEG eine Zeile `eda_portal_zugang` (aktiv, E-Mail, Passwort mit `CREDENTIAL_ENCRYPTION_KEY` verschlüsselt und nie ausgegeben, Portal-ID automatisch oder manuell, `auto_abruf`).
- Lässt sich das gespeicherte Passwort nicht entschlüsseln (Schlüssel gewechselt), liefert `GET …/eda-portal` den Zugang mit `passwort_unlesbar`, und die Oberfläche bittet um ein neues Passwort; Abruf und Prüfen antworten 409.
- Nicht im Backup, für die Demo gesperrt (DemoGuard).

## Portal-Anbindung

- Alle Adressen, Pfade und Feldnamen des Portals stehen nur in `internal/edaportal/endpunkte.go`. Ändert das Portal etwas, wird dort repariert.
- 0,3 s Pause je Aufruf, keine Weiterleitungen, bei 401 einmal neu anmelden.
- Einzelne Störungen (Netz, 429, 5xx) wiederholt der Client nach 5 s, 30 s und 90 s (`Wartezeiten`); erst dann bricht der Abruf ab.

## Ablauf eines Abrufs

Ablauf in `edaportal.Dienst`, asynchron, ein Lauf je EEG; jeder Lauf ist eine Zeile in `eda_portal_abrufe` mit Zählern.

1. **Zeitraum:** Die Nachrichtenliste wird nach Eingangsdatum gelesen. `von` = letzter Erfolg − 7 Tage, sonst 01.01.2024.
2. **Monatsabschnitte** (Migration `20261211140000`):
   - Liste, Sortieren und Bearbeiten laufen je Kalendermonat. Danach wird `fertig_bis` = Abschnittsende gespeichert (`abschnitt`, `abschnitte`, `abschnitt_nachrichten`).
   - Ein neuer Abruf ohne `von` setzt nach Abbruch oder Fehler beim spätesten `fertig_bis` seit dem letzten Erfolg fort (`Fortsetzung`, der Tag wird wiederholt), statt wieder bei 2024 zu beginnen.
   - `MaxSeiten` gilt je Abschnitt. Innerhalb eines Abschnitts wird nach `createdAt` aufsteigend gearbeitet.
3. **Was nicht geladen wird:** Bekannte Nachrichten (`eda_portal_nachrichten`, ohne gespeichertes XML) und solche für Zählpunkte, die in der EEG fehlen. `fehler` wird höchstens 3-mal versucht.
4. **Nachholen** (Migration `20261211180000`): Nach den Abschnitten holt der Abruf offene Nachrichten direkt über ihre ID, auch außerhalb des Zeitraums.
   - Funktion `OffeneNachrichten`, älteste zuerst, höchstens `MaxNachholen` = 2000 je Abruf, Zähler `nachgeholt`.
   - Erfasst werden `fehler` unter 3 Versuchen sowie `ohne_zaehlpunkt` und `teilweise`. `teilweise` heißt: Die Werte ließen sich nur zum Teil einem angemeldeten Zählpunkt zuordnen; das gilt nicht als vollständig eingelesen.
   - Nachgeholt wird nur, wenn sich die Zählpunkt-Zeilen seit dem letzten Versuch geändert haben. Prüfgröße ist `zp_stand` = md5 über ID, `registriert_seit` und `abgemeldet_am` aller Zeilen dieser Nummer, beim Merken gespeichert.
   - So kostet ein unveränderter fehlender Zählpunkt keinen Portal-Aufruf. Nach dem Anlegen des Zählpunkts oder einer Korrektur von „Registriert seit“ kommen die Werte beim nächsten Abruf.
5. **Automatisch:** täglicher Auto-Abruf je EEG mit `auto_abruf` zwischen 6 und 22 Uhr Wien, 20 h nach einem Erfolg, 3 h nach jedem Versuch.

## Einlesen

- **Wie beim EDA-Mail-Import:** `edaxml.ParseCRMsg` + `eda.ReadingsFromCRMsg`, also dieselbe OBIS-Zuordnung wie im Worker.
- **Zählpunkt-Zuordnung:** über `GetByZaehlpunktAtTime`; braucht `registriert_seit`.
- **Grenzen:** `eda_transition_date` ist die Untergrenze. SIMU und fremde ECID werden verworfen, DTD abgelehnt. Quelle `eda`, Zeitstempel echt UTC aus dem XML-Offset.
- **Qualitätsregel:** Geschrieben wird mit `ReadingRepository.UpsertBessereQualitaet` (L1 > L2 > L0 > L3, bei Gleichstand gewinnt der neuere Wert).
  - Das ist bewusst anders als beim Mail-Weg (`BulkUpsert`, die zuletzt verarbeitete Nachricht gewinnt immer).
  - Grund: Der Portal-Abruf liest ganze Zeiträume nach und holt alte Nachrichten erneut. Ohne die Regel würde ein Nachlesen gemessene Werte durch alte Schätzungen ersetzen.
- **Ältere Nachrichten:** Ist für den Zählpunkt schon eine später im Portal erstellte Nachricht mit überschneidendem Zeitraum eingelesen (`NeuereNachricht`, über `portal_erstellt`, `erster_wert`/`letzter_wert`), schreibt eine ältere Nachricht mit `nurEchtBesser`. Ein Beispiel ist eine Nachricht, die nach einem Fehler erst jetzt nachgeholt wird. Bei gleicher Qualität füllt sie dann nur Lücken, damit sie keine spätere Korrektur des Netzbetreibers verdrängt.
- **Nicht abgedeckt:** Mail- und Portal-Weg vergleichen sich untereinander nicht. Bei gleicher Qualität gewinnt, wer zuletzt schreibt.

## Routen (Abruf)

`GET/PUT/DELETE /eegs/{eegID}/eda-portal` (Ändern nur Admins), `POST …/pruefen`, `GET …/abgleich`, `POST …/abrufe` (`{von?}`, 202/409), `POST …/abrufe/abbrechen`, `GET …/abrufe/{abrufID}`.

`…/abgleich` vergleicht die Zählpunkte von Portal und Plattform: fehlende Zählpunkte, Richtung, Beginn und Teilnahmefaktor. Er ändert nichts.

**Oberfläche:**
- Karte auf der Import-Seite (`components/eda-portal-abruf.tsx`).
- Zugang im Reiter EEG-Einstellungen › EDA-Portal (`settings/EdaPortalZugang.tsx`). Der Reiter erscheint nur, wenn die API die Route kennt.
- Mit der Menüführung (Funktionen-Schalter `eda_portal`) blendet sich die Karte aus, wenn der Schalter aus ist. Ohne die Schalter-Route bleibt alles wie bisher.

## Neue Gemeinschaft aus dem Portal übernehmen

Seite `/eegs/new/eda-portal`. Ein grüner Hinweis auf `/eegs/new` führt dorthin (`components/eda-portal-uebernahme-hinweis.tsx`); er erscheint nur, wenn `GET /api/v1/eda-portal` antwortet.

### Ablauf

1. **Anmeldung:** E-Mail und Passwort des Portal-Kontos.
2. **Vorschau:** `POST /api/v1/eda-portal/uebernahme/vorschau`, nur Admins. Sieht das Konto mehrere Gemeinschaften, kommt erst die Liste `gemeinschaften`, dann die Vorschau mit `portal_id`.
3. **Anlegen:** `POST /api/v1/eda-portal/uebernahme` legt in einem Schritt an:
   - die EEG: Typ aus dem RC-Präfix (`edaportal.TypAusRC`), Gemeinschafts-ID = ECID, Marktpartner-ID = RC, Netzbetreiber aus `zp[:8]`; bei Typ EEG Pflicht lokal/regional → `eda_share_type`;
   - Mitglieder und Zählpunkte;
   - den Portal-Zugang (aktiv, Passwort verschlüsselt).

   Auf Wunsch startet danach sofort der erste Abruf (`von` = 01.01.2024, also alles, was das Portal noch hält).

### Vorausfüllen

- Name und Art kommen aus den Stammdaten bzw. der Liste des Portals (tolerant gelesen in `gemeinschaftsName`/`artAusFeldern`).
- Fehlt die Art, wird sie aus der neuesten ECMPList (`SENDEN_ECP`/`ABSCHLUSS_ECON`, `ECType`/`ECDisModel`) im Prozessmonitor genommen (`edaportal/art.go`).
- Ohne jede Angabe muss lokal/regional gewählt werden; das Verteilungsmodell ist dann standardmäßig dynamisch.
- Aus derselben ECMPList kommen je Zählpunkt außerdem:
  - `consent_id` (für Widerruf und Austritt). Fehlende meldet die Vorschau; sie kommen später über die Zählpunktliste EC_PODLIST.
  - die Anlagenart (`PlantCategory` SONNE/WIND/WASSER → `generation_type`).
- Die Standort-Adresse eines Zählpunkts wird übernommen, falls das Portal ein eigenes Adress-Objekt am Zählpunkt liefert.

### Aufbereitung

Daten aus `GET /api/pwa/energycommunities/{id}` (`edaportal.Client.Stammdaten`). Die Teilnehmer werden tolerant gelesen (`teilnehmerDaten`), da die Feldnamen nicht dokumentiert sind. Aufbereitet wird in `edaportal.BaueVorschau`:

- **Mitglieder:** Zählpunkte desselben Teilnehmers (Kennung, sonst Name + E-Mail + Adresse) ergeben ein Mitglied. Ohne Teilnehmer wird je Zählpunkt ein Mitglied „Teilnehmer …xxxxxx“ angelegt.
- **Teilnahmefaktor:** der heute gültige Eintrag am Zählpunkt. Liegt ein Abschnitt des Verlaufs unter 100 %, wird der ganze Verlauf wie beim eegfaktura-Import als Mehrfachteilnahme angelegt:
  - Funktionen `edaportal.MehrfachteilnahmeVerlauf` und `ParticipationRepository.InsertImportedHistory`;
  - alle Abschnitte mit Ende, Überlappungen enden am Vortag;
  - ShareType aus `ResolveShareType`;
  - es wird nie etwas überschrieben.
- **Registrierung:**
  - `registriert_seit` = frühester `dateFrom`.
  - Eine abgelaufene Historie setzt `abgemeldet_am`. Sind alle Zählpunkte eines Mitglieds weg, wird es `INACTIVE` mit Austritt.
  - Ohne Historie (Anmeldung offen) gibt es kein `registriert_seit`, und der Zählpunkt-Status ist `NEW` (sonst `ACTIVATED`).
- **Doppelte Zählpunkte:** Steht ein Zählpunkt bei mehreren Teilnehmern ohne Ende (`edaportal.DoppeltAktiv`), zeigt die Vorschau „Zählpunkt doppelt, bitte ein Mitglied abwählen“. Das Anlegen antwortet dann 409, bevor etwas angelegt wird.

### Grenzen und Sonderfälle

- **In der Vorschau:** Namen und E-Mail sind änderbar, Mitglieder abwählbar. Richtung, Faktor und Daten liest das Anlegen erneut aus dem Portal.
- **Was fehlt:** Die steuerliche Rolle ist immer `privat`. IBAN und SEPA liefert das Portal nicht.
- **Fehlerfälle:**
  - Gibt es RC oder ECID schon in der Organisation, antwortet das Anlegen 409; die Oberfläche verweist auf Einstellungen › EDA-Portal.
  - Bei einem Fehler wird die halb angelegte EEG wieder gelöscht.
  - Höchstens 5000 Zählpunkte.
- **Code:** Handler `handler/eda_portal_uebernahme.go`, Proxys `web/app/api/eda-portal/…`.
- **Nicht belegt:** Die Feldnamen des echten Portals für Teilnehmer, Gemeinschaftsname und Zählpunkt-Adresse; bisher nur an einem nachgebauten Portal getestet. Fehlt ein Feld, bleibt es leer.
