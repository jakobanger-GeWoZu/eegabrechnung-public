# Mitglieder-Self-Service-Portal

Das Mitgliederportal bietet Mitgliedern der EEG eine Self-Service-Oberfläche. Angemeldet wird mit einem zeitlich begrenzten Magic Link per E-Mail; wer möchte, setzt nach der ersten Anmeldung im Portal zusätzlich ein Passwort und meldet sich danach mit E-Mail-Adresse und Passwort an. Ein Benutzerkonto in der Verwaltung braucht es dafür nicht. Mitglieder können ihre Energiedaten einsehen und Rechnungen als PDF herunterladen.

<div class="tip">Das Mitgliederportal ist vollständig von der Admin-Oberfläche getrennt. Mitglieder sehen ausschließlich ihre eigenen Daten.</div>

---

## Magic-Link-Authentifizierung

![Portal-Login](screenshots/portal-login.png)

### Ablauf

```
1. Mitglied öffnet /portal
   Gibt registrierte E-Mail-Adresse ein
        ↓
   POST /api/v1/public/portal/request-link
        ↓
2. System erstellt ein einmaliges Link-Token (30 Minuten gültig)
   und sendet E-Mail mit Link zu /portal/{token}
        ↓
3. Mitglied klickt Link; die Seite /portal/{token} zeigt eine
   Schaltfläche zum Anmelden und löst das Token erst dann ein
   POST /api/v1/public/portal/exchange
   (ein POST, kein GET: Mail-Scanner und Link-Vorschauen, die den
   Link nur abrufen, verbrauchen ihn so nicht)
        ↓
4. Token wird geprüft → HTTP-Only-Session-Cookie wird gesetzt
        ↓
5. Weiterleitung zu /portal/dashboard
```

<div class="warning">Magic Links sind zeitlich begrenzt. Klickt das Mitglied den Link nicht innerhalb der Gültigkeitsdauer, muss ein neuer Link angefordert werden.</div>

### Sicherheitshinweise

- Jeder Token ist **einmalig verwendbar** — nach der Aktivierung wird er ungültig.
- Die Session läuft nach dem konfigurierten `expires_at`-Zeitstempel automatisch ab.
- Es wird **kein Bearer-Token** verwendet — die Authentifizierung basiert auf dem Session-Cookie.
- Mitglieder haben keinen Zugriff auf Verwaltungsfunktionen oder Daten anderer Mitglieder.

---

## Dashboard

**URL**: `/portal/dashboard`

Das Dashboard zeigt dem Mitglied:

| Bereich | Inhalt |
|---------|--------|
| Energieaufschlüsselung | Monatliche Übersicht: Verbrauch, Einspeisung, Eigenverbrauch (in kWh) |
| Rechnungsliste | Alle Rechnungen des Mitglieds mit Betrag, Zeitraum und Status |
| PDF-Download | Einzelne Rechnung als PDF herunterladen |

<div class="tip">Alle Energiewerte werden in kWh angezeigt. Werte über 100.000 kWh werden automatisch als MWh dargestellt.</div>

---

## Anzeige der EEG-Gesamtenergie

Die Einstellung **„Gesamtverbrauch und Reststrom anzeigen"** (`portal_show_full_energy`) in den EEG-Einstellungen (Tab „Mitgliederportal") steuert, ob das Mitglieder-Self-Service-Portal die **gesamte Einspeise- und Bezugsmenge der EEG** oder nur den **persönlichen Mitgliedsanteil** anzeigt.

| Wert | Anzeige im Portal |
|------|-----------------|
| Ein (Standard) | Energie-Dashboard zeigt neben dem EEG-Anteil auch Gesamtbezug, Restbezug, Gesamteinspeisung und Resteinspeisung des Mitglieds |
| Aus | Energie-Dashboard zeigt ausschließlich die über die Energiegemeinschaft verrechneten Anteile des Mitglieds |

<div class="tip">Für Energiegemeinschaften, die Transparenz über die Gesamtproduktion fördern wollen, empfiehlt sich der Standardwert (Ein). Die Einstellung kann jederzeit unter EEG-Einstellungen → Tab „Mitgliederportal" geändert werden.</div>

---

## API-Endpunkte

Die Portal-Endpunkte verwenden **keine Bearer-Authentifizierung**. Die öffentlichen Endpunkte (Präfix `/public/`) erfordern überhaupt keine Authentifizierung; alle übrigen Portal-Endpunkte unter `/api/v1/public/portal/` setzen eine aktive Portal-Session voraus (Kopfzeile `X-Portal-Session`, im Browser über das Session-Cookie der Weboberfläche).

| Methode | Pfad | Auth | Beschreibung |
|---------|------|------|--------------|
| `POST` | `/api/v1/public/portal/request-link` | — | Magic Link per E-Mail anfordern |
| `POST` | `/api/v1/public/portal/exchange` | — | Link-Token aus dem Magic Link gegen eine Session einlösen |
| `POST` | `/api/v1/public/portal/login-password` | — | Anmeldung mit E-Mail-Adresse und Passwort (wenn eines gesetzt ist) |
| `POST` | `/api/v1/public/portal/set-password` | Portal-Session | Passwort setzen oder ändern; es gilt für alle Mitgliedschaften mit derselben E-Mail-Adresse |
| `POST` | `/api/v1/public/portal/logout` | Portal-Session | Abmelden |
| `GET` | `/api/v1/public/portal/me` | Portal-Session | Dashboard-Daten abrufen |

### Beispiel: Magic Link anfordern

```bash
curl -X POST https://example.com/api/v1/public/portal/request-link \
  -H "Content-Type: application/json" \
  -d '{"email": "mitglied@beispiel.at"}'
```

Antwort bei Erfolg:

```json
{ "message": "Magic Link wurde per E-Mail versendet." }
```

<div class="tip">Aus Sicherheitsgründen gibt der Endpunkt auch dann eine Erfolgsantwort zurück, wenn die E-Mail-Adresse nicht bekannt ist — so können keine gültigen Adressen durch Enumeration ermittelt werden.</div>

---

## Datenbankschema

**Tabelle**: `member_portal_sessions` (Migration 030)

| Spalte | Typ | Beschreibung |
|--------|-----|--------------|
| `id` | UUID | Primärschlüssel |
| `token` | text | Einmaliger Magic-Link-Token (kryptografisch zufällig) |
| `member_id` | UUID | Zugehöriges Mitglied |
| `expires_at` | timestamptz | Ablaufzeitpunkt der Session |
| `created_at` | timestamptz | Erstellungszeitpunkt |
| `used_at` | timestamptz | Zeitpunkt der Aktivierung (null = noch nicht verwendet) |

---

## Administration

Das Mitgliederportal erfordert **keine gesonderte Konfiguration** durch den Administrator. Voraussetzungen:

1. Das Mitglied muss eine gültige E-Mail-Adresse in den Stammdaten hinterlegt haben.
2. Der SMTP-Dienst muss konfiguriert und erreichbar sein (für den E-Mail-Versand).
3. Die `BASE_URL`-Umgebungsvariable muss korrekt gesetzt sein, damit der Link in der E-Mail auf die richtige Domain zeigt.

<div class="danger">Ist kein SMTP-Dienst konfiguriert, schlägt das Anfordern eines Magic Links lautlos fehl — das Mitglied erhält keine E-Mail. Prüfen Sie die SMTP-Konfiguration im Fehlerfall in den API-Logs.</div>

---

## Häufige Fehler

| Problem | Ursache | Lösung |
|---------|---------|--------|
| „E-Mail nicht gefunden" | E-Mail-Adresse stimmt nicht mit Mitgliedsdaten überein | E-Mail-Adresse in den Mitgliedsstammdaten prüfen |
| Link abgelaufen | Token wurde nicht rechtzeitig verwendet | Neuen Magic Link anfordern |
| Dashboard leer | Keine Energiedaten für den Zeitraum vorhanden | Energiedaten für das Mitglied importieren |
| PDF-Download schlägt fehl | Rechnung noch nicht finalisiert | Abrechnung abschließen (Status: finalized) |
