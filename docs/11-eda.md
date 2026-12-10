# EDA-Prozesse

EDA (Elektronischer Datenaustausch) ist der standardisierte XML-basierte Nachrichtenaustausch im österreichischen Energiemarkt (MaKo). Über CPRequest- und CPDocument-Nachrichten werden An- und Abmeldungen von Zählpunkten sowie Änderungen des Teilnahmefaktors mit dem zuständigen Netzbetreiber abgewickelt.

**Seite:** `/eegs/{eegId}/eda`

![EDA-Prozesse](screenshots/eda.png)

---

## EDA-Seite: Tabs

| Tab | Inhalt |
|-----|--------|
| **Prozesse** | Liste aller EDA-Vorgänge mit aktuellem Status, Zählpunkt, Prozesstyp und Fristen |
| **Nachrichten** | Rohes Nachrichtenprotokoll — alle ein- und ausgehenden XML-Nachrichten |

---

## Prozesstypen

| Typ | Beschreibung | API-Endpunkt |
|-----|-------------|-------------|
| `EC_REQ_ONL` | Anmeldung eines Zählpunkts bei der EEG | `POST /eda/anmeldung` |
| `CM_REV_SP` | Widerruf/Abmeldung eines Zählpunkts | `POST /eda/widerruf` |
| `EC_PRTFACT_CHG` | Änderung des Teilnahmefaktors eines Zählpunkts | `POST /eda/teilnahmefaktor` |
| `CR_REQ_PT` | Datenanforderung (historische Verbrauchsdaten) | `POST /eda/zaehlerstandsgang` |
| `EC_PODLIST` | Zählpunktliste vom Netzbetreiber | intern |

---

## Prozess-Lebenszyklus

```
pending → sent → first_confirmed → confirmed → completed
                                ↘ rejected
                                ↘ error
```

| Status | Bedeutung |
|--------|----------|
| `pending` | Prozess angelegt, noch nicht an Netzbetreiber übermittelt |
| `sent` | CPRequest-XML erfolgreich versendet |
| `first_confirmed` | Erste Bestätigung (technische Eingangsbestätigung) erhalten |
| `confirmed` | Inhaltliche Bestätigung erhalten |
| `completed` | Prozess vollständig abgeschlossen |
| `rejected` | Netzbetreiber hat den Antrag abgelehnt |
| `error` | Technischer Fehler; Nachricht in `eda_errors` Dead-Letter-Table |

<div class="tip">Abgelehnte Prozesse (`rejected`) enthalten in der Regel eine Fehlerbeschreibung des Netzbetreibers, die im Nachrichten-Tab eingesehen werden kann. Häufige Ursachen: falsches Datum, bereits aktive Anmeldung, ungültige Marktpartner-ID.</div>

---

## Widerruf (CM_REV_SP)

Der Widerruf meldet einen Zählpunkt vom EDA-System ab. Er wird ausgelöst durch:
- **Manuell:** Button auf der Zählpunkt-Detailseite (nur wenn `consent_id` gespeichert ist)
- **Automatisch beim Austritt:** `POST .../members/{id}/austritt` triggert CM_REV_SP für alle aktiven Zählpunkte mit consent_id

**Voraussetzung:** Der Zählpunkt muss eine `consent_id` haben (wird vom Netzbetreiber bei erfolgreicher Anmeldung übermittelt).

**Gültigkeitsdatum (`valid_from`):** Muss mindestens morgen und maximal 30 österreichische Arbeitstage in der Zukunft liegen.

**Endpunkt:** `POST /api/v1/eegs/{eegId}/eda/widerruf`
**Body:** `{ "meter_point_id": "...", "valid_from": "YYYY-MM-DD" }`

**Nach Bestätigung (CM_REV_CUS / CM_REV_IMP):** Der Worker setzt automatisch `meter_point.abgemeldet_am` aus dem ECMPList ConsentEnd-Datum.

---

## Automatische Aktionen nach Bestätigung (ABSCHLUSS_ECON)

| Prozesstyp | Bestätigt durch | Automatische Aktion |
|-----------|----------------|---------------------|
| `EC_REQ_ONL` | Netzbetreiber (ECMPList) | `registriert_seit` aus DateFrom setzen; `consent_id` speichern; Bestätigungs-E-Mail an Mitglied; Onboarding-Status aktivieren |
| `CM_REV_SP` | CM_REV_CUS / CM_REV_IMP | `abgemeldet_am` aus ConsentEnd-Datum setzen |

---

## CMRequest Schema-Version

Die EDA-Anmeldung (`EC_REQ_ONL`) verwendet **CMRequest Schema 01.30**, aktiv auf edanet seit 12.04.2026 (entspricht `EC_REQ_ONL_02.30`, `EC_REQ_OFF_02.20`).

<div class="warning">Vor dem 12.04.2026 gibt edanet die Fehlermeldung "No activated XML Schema for MessageType:null Version:null" zurück — das ist kein Bug in der Software, sondern ein Timing-Problem des Schema-Aktivierungsdatums.</div>

---

## EDA-Konfiguration

Die EDA-Stammdaten werden in den **EEG-Einstellungen → Tab EDA** hinterlegt.

![EDA-Einstellungen](screenshots/settings-eda.png)

| Feld | Beschreibung |
|------|-------------|
| EDA Marktpartner-ID | Eigene Marktpartner-ID der EEG (wird als Absender in CPRequest eingetragen) |
| EDA Netzbetreiber-ID | Marktpartner-ID des zuständigen Netzbetreibers (Empfänger) |
| EDA Übergangs-Datum | Stichtag für Mehrfachteilnahme-Umstellung (§ 16a EAG, April 2024) |

<div class="warning">Die Marktpartner-IDs müssen exakt mit den Stammdaten des Netzbetreibers übereinstimmen. Fehlerhafte IDs führen zu abgelehnten Nachrichten ohne Rückmeldung.</div>

---

## EDA Worker

Der EDA Worker ist ein separates Binary, das unabhängig vom API-Server läuft. Er übernimmt den Poll/Send-Loop: ausgehende EDA-Jobs werden aus der `jobs`-Tabelle abgearbeitet, eingehende Nachrichten werden empfangen und geparst.

**Aktivierung:**
```bash
docker compose --profile eda up
```

### Transport-Modi

| Modus | Aktivierung | Verwendungszweck |
|-------|-------------|-----------------|
| `MAIL` | `EDA_TRANSPORT=MAIL` (Standard) | Produktion — IMAP-Polling + SMTP-Versand |
| `PONTON` | `EDA_TRANSPORT=PONTON` | Alle EEGs über den PONTON X/P Messenger (siehe unten) |
| `FILE` | `EDA_TRANSPORT=FILE` | Lokales Testen — liest/schreibt XML-Dateien |

### PONTON X/P (AS4) als zusätzlicher Übertragungsweg

Das edanet-E-Mail-Gateway erlaubt höchstens 2.500 Nachrichten pro Monat. Wer darüber liegt, muss
über einen eigenen AS4-Zugang (PONTON X/P) mit der EDA-Marktplattform kommunizieren. PONTON X/P
läuft **neben** dem E-Mail-Weg: Der Übertragungsweg wird **je EEG** gewählt, alle anderen EEGs
bleiben unverändert auf E-Mail.

**Architektur**

```
Worker ──POST /httpadapter/outbound──▶ PONTON X/P Messenger ──AS4──▶ Marktplattform / Netzbetreiber
Worker ◀─GET  /httpadapter/inbound───  Messenger ◀──AS4── Listener (öffentlich, 443)
```

Der Messenger übernimmt AS4-Verpackung, Signatur/Verschlüsselung (Energylink) und Zertifikate. Der
Worker spricht ausschließlich den **Http Adapter** des Messengers (HTTP Basic, Benutzer mit der Rolle
„HTTP-Adapter“) und übergibt bzw. holt reines MaKo-XML — derselbe XML-Inhalt wie bei E-Mail.

- Ausgehend: Absender (`X-BackendSenderId`) = Marktpartner-ID der EEG (`RC…`/`GC…`/`CC…`), Empfänger
  (`X-BackendReceiverId`) = Netzbetreiber (`AT…`); `X-MessageId` = Job-UUID (Wiederholungen behalten die ID).
  `204` = vom Messenger angenommen, `400` = abgelehnt (Text wird als Fehler gespeichert, Retry mit Backoff).
- Eingehend: Der Worker holt Dokumente mit `X-DeleteAfterConfirmation: true` und bestätigt jedes erst mit
  dem **nächsten** Abruf (`X-LastId`) — ein Absturz führt höchstens zu einer erneuten Zustellung, die über die
  `message_id`-Deduplizierung verworfen wird. Die Auswertung (CR_MSG, CPDocument, ECMPList …) ist dieselbe wie bei E-Mail.
- Die AS4-Quittungen (ACKs) behandelt der Messenger selbst; der Worker ruft `/httpadapter/ack` nicht ab.

#### Eigenen PONTON X/P aufsetzen — Schritt für Schritt

Stand: Messenger/Listener 5.3.0. Die Schritte sind durchgespielt und **im Betrieb erprobt** (2026-12-10):
Eine Nachricht (`EC_PODLIST`) ging über den Messenger an den Netzbetreiber, wurde quittiert, und die Antwort kam
über den Http Adapter zurück in den Worker. Schritt 9 (Partner, Agreements, Http Adapter) ist mit eigenen
Beobachtungen ergänzt; die Abschnitte zu Listener-Variante und Zertifikatsanträgen folgen weitgehend den
PONTON-Handbüchern. `example.at` durch die eigene Domain ersetzen.

**Vorab besorgen**

- Vertrag mit der EDA GmbH, PONTON-Lizenz (Produktivbetrieb; Konditionen bei EDA/PONTON erfragen)
- EDA-Config-Patch (enthält die SchemaSets und die Agreement-Vorlage „EDA“) und ggf. EDA-Webservice-Adapter;
  beides ist nicht im Docker-Image
- Server mit öffentlicher IP, freiem Port 443 und eigenem DNS-Namen

**1. Container starten**

```bash
# .env
PONTON_DB_PASSWORD=<openssl rand -hex 24>
COMPOSE_PROFILES=ponton          # ggf. an vorhandene Profile anhängen: cloudflare,ponton

docker compose up -d ponton-postgres ponton-xp
# separater Listener (Schritt 4, Variante A): zusätzlich
docker compose --profile ponton-listener up -d ponton-listener
```

Solange die Lizenz fehlt und Messenger und Listener nicht verbunden sind, zeigen beide Container „unhealthy“.
Das ist erwartet (Health-Check: `Activation Invalid` bzw. HTTP 503).

**2. Oberfläche öffnen**

Sie hört nur auf `127.0.0.1:8443` des Servers. Vom eigenen Rechner:

```bash
ssh -L 8443:127.0.0.1:8443 <benutzer>@<server>
```

Dann `https://127.0.0.1:8443`. Fragt der Browser nach einem **Client-Zertifikat**: *Abbrechen*. Die Warnung zum
selbstsignierten Zertifikat bestätigen. Erster Login `xpadmin` / `xppass`; das Passwort **sofort ändern**.

**3. EDA-Patches installieren**

Der Patcher des Messengers (`patch.jar` nach `update/`) scheitert im Container, weil `addons/` ein Volume ist
(er will das Verzeichnis beim Backup löschen). Stattdessen die Signatur prüfen (`jarsigner -verify patch.jar`,
Signierer PONTON GmbH), in `META-INF/diff` bestätigen, dass nur Dateien hinzugefügt werden (`ADD`), und je Patch:

```bash
unzip patch.jar 'dist/addons/*' -d patch
C=$(docker compose ps -q ponton-xp)
docker cp patch/dist/addons/. $C:/dist-messenger/addons/
docker exec -u 0 $C chown -R 10001:10001 /dist-messenger/addons
docker restart $C
```

Im Log erscheinen dann `Found XP AddOn …` und `Found agreement template 'EDA'`. Der Webservice-Adapter (`eda.jar`)
wird von eegabrechnung **nicht gebraucht** (wir nutzen den Http Adapter). Ohne Konfiguration meldet er beim Start
einen Fehler; soll er laufen, `eda.properties` unter *Pluggable Adapter Settings* hochladen und neu starten.

> Offen: Das Config-Patch 3.7.29 kennt `CR_REQ_PT` nur in Version 03.00, eegabrechnung verwendet 04.10/04.30.
> Vor dem Produktivbetrieb mit PONTON/EDA klären.

**4. Messenger mit dem Listener verbinden**

*Messenger › Settings › Listener connection*: aktiviert, Adresse `ponton-listener`, Port `9000`,
Data connection count `3`, SSL an. Zeitnah erledigen: Der Listener akzeptiert die erste Messenger-Instanz, die sich
verbindet. Kontrolle (`totalDataConnections` > 0):

```bash
docker compose exec ponton-listener sh -c 'curl -sk https://localhost:9000/api/health'
```

Der Messenger übernimmt dabei die Listener-Zertifikate in seine Datenbank.

> **Variante A (oben): separater Listener**, Compose-Profil `ponton-listener`.
> **Variante B: ohne Listener** (alles auf einem Host). Statt Schritt 4: *Messenger Settings › Connectors* neuer
> Connector **HTTPS**, Port **4443**, Service **nur `LISTENERS`**; die Listener connection deaktivieren; in `.env`
> `PONTON_INBOUND_BIND=0.0.0.0` (Host-Port `PONTON_INBOUND_PORT`, Standard 4443); `docker compose up -d ponton-xp`.
> Empfangsadresse ist dann `https://as4.example.at:4443/pontonxp/SoapListener`, in der Firewall 4443 statt 443
> öffnen, und das SSL-Zertifikat wird unter **Server certificate** beantragt (nicht unter Listener Certificates).
> Geprüft: Port antwortet, Verwaltung ist dort nicht erreichbar. Der Connector hat standardmäßig
> `ClientAuthentication none`, verlangt also **kein Client-Zertifikat**; mit PONTON/EDA klären.

**5. Öffentliche Erreichbarkeit**

- DNS: `A`-Record `as4.example.at` → Server-IP. Bei Cloudflare **DNS only** (graue Wolke). Kein AAAA-Record,
  solange IPv6 nicht getestet ist.
- **Kein Cloudflare-Tunnel/-Proxy für den Listener:** TLS muss am Listener enden, weil er das Client-Zertifikat der
  Gegenstelle prüft und sein eigenes, von PONTON ausgestelltes Zertifikat zeigen muss.
- Firewall: nur **TCP 443 eingehend**. 8443, 9000 und der Port des Http Adapters bleiben zu. Wer eine Firewall neu
  anlegt, darf SSH (22) nicht vergessen.
- Test **von außerhalb** (ein Test vom Server selbst durchläuft die Firewall nicht):
  `openssl s_client -connect as4.example.at:443 </dev/null | grep subject` bzw. unter Windows
  `Test-NetConnection as4.example.at -Port 443`. Anfangs erscheint `CN=localhost`.

**6. Lizenz aktivieren**

Die Aktivierung läuft gegen `https://sia.edanet.at/webactivation/HttpListener`; derselbe Host nimmt später auch
die AS4-Nachrichten an (`https://sia.edanet.at/<Netzbetreiber-ID>/SoapListener`). Das Zertifikat stammt aus einer
eigenen CA, nicht öffentlich signiert.

**Voraussetzung: Die öffentliche IP des Servers, auf dem der Messenger läuft, muss die Firma PONTON in ihrer
Firewall freischalten.** Ohne Freischaltung kommt zwar die TCP/TLS-Verbindung auf Port 443 zustande (`curl` und ein
Port-Test sind erfolgreich), der Messenger bekommt aber nur eine HTML-Fehlerseite und meldet
`Problem while contacting activation server … HTTP(S) transmission failed` bzw. `Could not download activation`.
Ein erreichbarer Port 443 ist daher **kein** Beleg für eine freigeschaltete IP. Die IP bei PONTON frühzeitig melden
(sie ändert sich mit dem Server) und nach einem Serverumzug erneut freischalten lassen. Ausgehend genügt 443,
eingehend ist für die Aktivierung nichts nötig.

Test (bis 60 Tage): *Messenger › Activation › Mail Activation Request*, Text samt BEGIN/END-Zeilen an
`activation@ponton.de`, Antwort über *Install Activation/License* einfügen. Die Frist erst starten, wenn
Zertifikate und Zugang absehbar sind. Produktivlizenzen werden über denselben Dialog installiert.

**7. Backup vor den Zertifikatsanträgen**

Die privaten Schlüssel liegen in der Messenger-Datenbank. `scripts/backup-eeg.sh` sichert Datenbank und Volumes mit
(Containernamen und Borg-Pfad ggf. anpassen). `.env` und Schlüsselpasswörter getrennt aufbewahren.

**8. Zwei verschiedene Zertifikate**

| | SSL (Listener) | Partner |
|---|---|---|
| Zweck | HTTPS-Empfang | Signieren/Verschlüsseln der Nachrichten |
| Beantragen unter | *Listener › Listener Certificates* | beim lokalen Partner |
| Common Name | FQDN bzw. IP (`as4.example.at`) | Partner-ID (`AT…`) |

Listener-Antrag: beim `CN=localhost`-Eintrag *Request certificate*; Certificate name und SAN = DNS-Name,
Organisation = rechtlicher Name, dauerhaft gelesene E-Mail, Land, RSA 4096, neues Passwort (Passwortmanager). Den
CSR als Ticket im PONTON Service Desk einreichen (der Messenger verschickt ihn nicht selbst), danach **nicht erneut
beantragen** und den Eintrag nicht löschen. Das ausgestellte Zertifikat über *Install Certificate* einspielen.
Welche Partner-ID für das Partner-Zertifikat gilt, vorab mit EDA/PONTON klären.

**9. Partner, Agreements, Http Adapter**

1. **Lokaler Partner je EEG**: **Backend Partner ID = Marktpartner-ID der EEG** (z. B. `RC123456`), dazu die
   Partner-ID und das Partner-Zertifikat.
2. **Remote-Partner / Agreements**: Netzbetreiber (`AT…`) bzw. Marktplattform mit Agreement (Vorlage „EDA“),
   „Create/Process Energylink XML format“ aktivieren.
3. **Http Adapter** (am 2026-12-10 so eingerichtet, Login und Leerabruf geprüft):
   1. *Server Connector* mit Service `HTTP_ADAPTER` und Port `8081` anlegen (Protokoll HTTP genügt, der Port
      ist nicht nach außen gemappt, der Worker erreicht ihn im Docker-Netz). Keinen weiteren Service (vor allem nicht
      `LISTENERS`) mitauswählen.
   2. *Http Adapter*: Adapter-ID frei wählbar (hier `eegabrechnung`, der Worker nutzt sie nicht), **Port wie am
      Connector (`8081`)**. Die vier Ordner (Arbeits-, Eingangs-, Ausgangs-, Bestätigungsordner) stehen standardmäßig
      unter `$PONTONXP_HOME/httpadapter_8081/…`. `$PONTONXP_HOME` ist im Container nicht gesetzt; diese Ordner
      liegen dann **nicht in einem Volume** (gemountet sind nur `config`, `data`, `addons`) und gehen beim
      Neuerstellen des Containers samt unzugestellten Nachrichten verloren. Deshalb unter `data` ablegen, hier
      `/dist-messenger/data/httpadapter_8081/{work,inbound,outbound,ack}` (der Messenger legt die Ordner selbst an).
   3. **Eigenen Benutzer** mit der Rolle „HTTP-Adapter“ anlegen (nicht `xpadmin`, siehe Tabelle unten). Passwort
      ohne `'` und `"` wählen; enthält es `#`, in der `.env` in einfache Anführungszeichen setzen.
   4. **Messenger neu starten.** Beim Start steht im Log `HTTP Adapter '<id>' loaded on port 8081.`
   Swagger: `http://<host>:8081/httpadapter/swagger-ui/index.html` (nur aus dem Docker-Netz).
   Test aus dem Worker-Container (BusyBox-`wget` kennt kein `--password`, daher Header):
   ```bash
   AUTH=$(python3 -I -c "import base64;print(base64.b64encode(b'<user>:<passwort>').decode())")
   docker exec eegabrechnung-eegabrechnung-eda-worker-1 sh -c \
     "wget -S -qO- -T5 --header 'Authorization: Basic $AUTH' http://ponton-xp:8081/httpadapter/inbound"
   ```
   **404 = angemeldet, keine Dokumente** (Soll-Ergebnis im Leerlauf, der Transport wertet 404 als „leer“).

   | Antwort | Bedeutung |
   |---|---|
   | `Connection refused` | Server Connector/Http Adapter fehlt oder Messenger nach dem Anlegen nicht neu gestartet |
   | `401` | Benutzer/Passwort falsch **oder Passwort abgelaufen**. Der Grund steht im Messenger-Log: `docker logs eegabrechnung-ponton-xp-1 \| grep AuthenticationEvents` (`Password is expired`, `Password was incorrect`) |
   | `403` | Anmeldung gültig, aber Rolle „HTTP-Adapter“ fehlt (so bei `xpadmin`) |
   | `404` | Anmeldung und Rolle in Ordnung, keine Dokumente bereit |

   **Stolperstein Passwortablauf:** Vom Admin gesetzte Passwörter laufen **sofort** ab (Ablaufzeit = Zeitpunkt des
   Setzens, `Login failed: Password is expired`). Jedes in der GUI neu vergebene Passwort ist damit unbrauchbar, bis
   der Benutzer es selbst ändert bzw. die Ablaufzeit am Benutzer zurückgenommen wird. Am 2026-12-10 half es erst, den
   Ablauf in der Benutzerverwaltung abzustellen; danach reagierte der Adapter mit 404.
4. Öffentliche Empfangsadresse (`https://as4.example.at`) bei EDA/den Partnern hinterlegen.

**10. Worker umstellen** (siehe unten). Zuerst mit einer einzelnen EEG beginnen.

**Worker aktivieren** (`.env`):

```bash
EDA_TRANSPORT=MAIL                           # Standard: je EEG wählbar; PONTON = alle EEGs über den Messenger
EDA_PONTON_URL=http://ponton-xp:8081/httpadapter
EDA_PONTON_USER=<Messenger-Benutzer mit HTTP-Adapter-Rolle>
EDA_PONTON_PASSWORD=<…>
# optional: zusätzlich X-MessageType/-Version (z. B. CM_REV_SP / 01.30) senden
EDA_PONTON_SEND_TYPE_HEADERS=false
```

Danach `docker compose build eegabrechnung-eda-worker && docker compose up -d --force-recreate eegabrechnung-eda-worker`
und in den **EEG-Einstellungen › EDA** den „Übertragungsweg der EDA-Nachrichten“ der gewünschten EEG auf
*PONTON X/P Messenger* stellen (`PUT /api/v1/eegs/{eegID}/eda-transport`, braucht die Marktpartner-ID der EEG).
Für EEGs auf PONTON wird das IMAP-Postfach nicht mehr abgefragt; Nachrichten, die danach noch per E-Mail eintreffen,
werden nicht mehr verarbeitet. Zum Zurückstellen auf *E-Mail* genügt dieselbe Einstellung.

Der Worker pollt den Messenger nur, wenn mindestens eine EEG auf PONTON steht (Hybrid). Stand 2026-12-10: Zugangsdaten
in der `.env` eingetragen, zwei EEGs (Wiener Neustadt Ost und Nord) auf PONTON, der Rest auf `MAIL`. Der Roundtrip ist
an Ost belegt. Neue EEGs zuerst einzeln umstellen, die Produktiv-EEG (eegwn) erst danach.

**Neuer lokaler Partner, neues Zertifikat:** Der Messenger fordert das Partner-Zertifikat eines lokalen Partners beim
Anlegen automatisch an. Solange die EDA es nicht kennt, bleibt die Nachricht im Messenger und wird jede Minute
erneut versucht (Messenger-Log: `Transmission failed due to authorisation problems: Unknown client certificate for
EDA: /CN=<Marktpartner-ID>…`). Der Prozess steht in eegabrechnung bis dahin auf `sent`. Es braucht dann keine
Aktion im Worker: sobald die EDA das Zertifikat kennt, geht die Nachricht von selbst raus.

Hinweis: Solange keine EEG auf PONTON steht, ist der Worker ohne Messenger-Verkehr — eine gesetzte `EDA_PONTON_URL`
verursacht dann weder Abrufe noch Fehler.

### FILE Transport (lokales Testen)

```bash
# Worker mit FILE Transport starten
docker compose --profile eda run --rm -e EDA_TRANSPORT=FILE eda-worker

# Eingehende XML ablegen (z.B. CPDocument-Bestätigung):
#   test/eda-inbox/<datei>.xml
# Verarbeitete Dateien werden verschoben nach:
#   test/eda-inbox/processed/
# Ausgehende XML werden geschrieben nach:
#   test/eda-outbox/<timestamp>_<prozess>.xml
```

<div class="tip">Der FILE-Transport eignet sich ideal für die Entwicklung und für Integrationstests mit dem Netzbetreiber. Einfach die vom Netzbetreiber erhaltene CPDocument-XML in das Inbox-Verzeichnis legen — der Worker verarbeitet sie beim nächsten Poll-Intervall.</div>

---

## Worker-Betrieb: Hinweise und Fallstricke

### Worker-Status überwachen

Die Tabelle `eda_worker_status` (Singleton) enthält den Gesundheitszustand des Workers:
- `last_poll_at` — wann der letzte Poll-Zyklus abgeschlossen wurde
- `last_error` — letzter Fehler (null wenn gesund)

### BODY.PEEK[] ist Pflicht

Der Worker fetcht IMAP-Nachrichten mit `BODY.PEEK[]` (Peek=true). Ohne Peek würde IMAP die Nachrichten automatisch als `\Seen` markieren. Falls der Worker danach abstürzt oder ein Timeout auftritt, bevor er die Nachrichten explizit als gelesen markiert hat, gehen diese Nachrichten **dauerhaft verloren** — der nächste Poll findet keine ungelesenen Nachrichten und Prozesse bleiben auf „sent" stecken.

### „Gelesen" erst nach dem Speichern

Der Abruf (`MailTransport.Poll`) markiert nichts. Der Worker speichert jede Nachricht und markiert danach genau jene als `\Seen`, die in der Datenbank stehen (`MailTransport.MarkSeen`): neu in `eda_messages` gespeichert, dort schon vorhanden (Duplikat nach `message_id`) oder, wenn das Speichern scheiterte, zumindest samt Inhalt in `eda_errors` abgelegt. Alles andere bleibt im Postfach ungelesen und kommt mit dem nächsten Abruf wieder. Wird der Worker mitten in einem Stapel beendet, verliert er die Datenbank oder läuft das Zeitbudget des Abrufs (120 s) ab, geht deshalb keine Nachricht verloren.

Scheitert nur das Markieren (etwa weil das Postfach kurz nicht erreichbar ist), holt der nächste Abruf die Nachrichten erneut; die Duplikatprüfung überspringt sie und markiert sie dann. Im Log steht dazu `failed to mark stored messages as seen` bzw. `inbound messages not stored — left unread for the next poll`. Eine Nachricht, die die Datenbank in beiden Tabellen ablehnt, bleibt ungelesen und erscheint bei jedem Abruf wieder im Log, statt still zu verschwinden.

### Test-Worker-Konflikt (FILE-Modus)

<div class="warning">Der Test-Worker (`eegabrechnung-eegabrechnung-eda-worker-test-1`, FILE-Modus) teilt dieselbe PostgreSQL-Datenbank mit dem Produktions-MAIL-Worker. Beide benutzen `FOR UPDATE SKIP LOCKED` — wer zuerst pollt, bekommt den Job. Symptom: Prozesse als "sent" markiert, leeres Subject, kein SMTP-Versand, keine edanet-Antwort. **Test-Worker immer stoppen bevor der MAIL-Worker gestartet wird:**

```bash
docker stop eegabrechnung-eegabrechnung-eda-worker-test-1
```
</div>

### Anmeldung valid_from Regeln

EC_REQ_ONL `valid_from` muss **mindestens morgen und maximal 30 Tage in der Zukunft** liegen (serverseitig validiert). Das Onboarding-Convert klemmt ein gespeichertes `beitritts_datum` automatisch auf diesen Bereich.

---

## Wichtige Quelldateien

| Datei | Funktion |
|-------|---------|
| `api/internal/eda/transport/file.go` | FILE-Transport-Implementierung |
| `api/internal/eda/transport/mail.go` | MAIL-Transport (IMAP-Polling + SMTP-Versand) |
| `api/internal/eda/xml/cmrequest_builder.go` | Aufbau der ausgehenden CMRequest-XML (EC_REQ_ONL) |
| `api/internal/eda/xml/cprequest_builder.go` | Aufbau der ausgehenden CPRequest-XML (CR_REQ_PT, EC_PODLIST) |
| `api/internal/eda/xml/ecmplist_builder.go` | Aufbau der ausgehenden ECMPList-XML (EC_PRTFACT_CHG) |
| `api/internal/eda/xml/cmrevoke_builder.go` | Aufbau der ausgehenden CMRevoke-XML (CM_REV_SP) |
| `api/internal/eda/xml/cpdocument_parser.go` | Parsing eingehender CPDocument-Bestätigungen |
| `api/internal/handler/eda.go` | HTTP-Handler für Anmeldung/Widerruf/Teilnahmefaktor |
| `api/internal/repository/eda_process.go` | Prozess-CRUD und Lifecycle-Queries |
| `api/internal/repository/job.go` | `EnqueueEDA` — schreibt Job in `jobs`-Tabelle |
| `api/internal/eda/worker.go` | Poll/Send-Loop des Workers |

---

## Fehlerbehandlung: eda_errors Dead-Letter-Table

Nachrichten, die nicht verarbeitet werden können (Parse-Fehler, unbekannter Prozess, Datenbankfehler), werden in die Tabelle `eda_errors` geschrieben (seit Migration 016). Dadurch gehen keine Nachrichten verloren.

| Spalte | Inhalt |
|--------|--------|
| `raw_message` | Originale XML-Nachricht |
| `error` | Fehlerbeschreibung |
| `created_at` | Zeitpunkt des Fehlers |

Zusätzlich pflegt `eda_worker_status` (Singleton-Tabelle) den Timestamp des letzten Worker-Laufs — nützlich zur Überwachung, ob der Worker aktiv ist.

<div class="danger">Die `eda_errors`-Tabelle sollte regelmäßig geprüft werden, insbesondere nach dem erstmaligen Betrieb mit einem neuen Netzbetreiber. Einträge dort weisen auf strukturelle Probleme hin, die manuellen Eingriff erfordern können.</div>

---

## Nachrichtenprotokoll

![EDA-Nachrichten](screenshots/eda-messages.png)

Der Tab **Nachrichten** zeigt das vollständige Rohprotokoll aller EDA-Nachrichten:

| Spalte | Inhalt |
|--------|--------|
| Typ | Nachrichtentyp (z.B. `CPRequest`, `CPDocument`, `CMNotification`) |
| Betreff | Subject der Nachricht |
| Body | XML-Inhalt (einklappbar) |
| Status | Verarbeitungsstatus |
| Zeitstempel | Empfangs- bzw. Sendezeitpunkt |

**Technische Eigenschaften:**
- Deduplizierung über `message_id` — doppelt empfangene Nachrichten werden nicht mehrfach verarbeitet
- Scope: Gefiltert pro EEG über die konfigurierte `eda_marktpartner_id`
- Alle Nachrichten bleiben dauerhaft im Protokoll erhalten (kein automatisches Löschen)
