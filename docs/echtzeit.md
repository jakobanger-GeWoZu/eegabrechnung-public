# Echtzeit, Prognose und Steuersignal

Zeigt Mitgliedern, wann in der Gemeinschaft **gesichert** Strom übrig ist, und gibt ein
Signal an ihre Geräte (Home Assistant, Wallbox, Speicher). Standardmäßig aus.

## Einschalten

1. An der API `ECHTZEIT_ENABLED=true` setzen (in der `.env`), neu starten.
2. Je EEG: Einstellungen › Mitgliederportal › „Echtzeit und Steuersignal“ › Einschalten.

Ohne Schritt 1 gibt es weder Routen noch Oberfläche. Alle Daten liegen in Tabellen mit
der Vorsilbe `echtzeit_`, der Code in `api/internal/echtzeit` und `handler/echtzeit.go`.

## Wie gerechnet wird

- **Prognose** (stündlich neu, 48 Stunden voraus, je Viertelstunde): Zu jeder Viertelstunde
  werden die ähnlichsten Viertelstunden der Vergangenheit gesucht (gleiche Tageszeit,
  ähnliche Jahreszeit, ähnliche Strahlung und Temperatur). Aus ihrer Streuung kommen der
  mittlere Überschuss und die gesicherten Werte: „gesichert 90 %“ heißt, in 9 von 10
  Fällen war mindestens so viel Überschuss da. Wetter: open-meteo.com.
  Überschuss = Einspeisung aller Erzeugungs-Zählpunkte minus Bezug aller Verbrauchs-Zählpunkte.
- **Austauschbar**: `echtzeit.Prognosequelle` ist eine Schnittstelle. Eine andere Quelle
  (z. B. ein externer Now-Cast-Dienst) wird mit `Dienst.SetzeQuelle` eingesetzt; Zuteilung
  und Signal bleiben gleich.
- **Zuteilung**: Der gesicherte Überschuss wird der Reihe nach auf die Geräte verteilt,
  jedes höchstens bis zu seiner angegebenen Leistung. Die Reihenfolge wechselt täglich.
  Je Viertelstunde wird die Zuteilung einmal festgelegt (`echtzeit_zuteilung`) und nicht
  mehr geändert; wer später dazukommt, bekommt nur den Rest. Dadurch ist die Summe aller
  Zusagen nie größer als der gesicherte Überschuss.
- **Sicherheit**: Jedes Signal hat `gueltig_bis`. Eine Prognose, die älter als 6 Stunden
  ist, sagt nichts mehr zu. Kommt kein neues Signal, gilt „nichts frei“.

## Schnittstellen für Geräte

Anmeldung immer mit dem Geräte-Token aus dem Portal (Reiter „Jetzt“ › Gerät anlegen).

| Zweck | Aufruf |
|---|---|
| Signal lesen | `GET /api/public/echtzeit/signal` mit `Authorization: Bearer <Token>` |
| Live-Daten senden | `POST /api/public/echtzeit/live` mit `{"p_w": 850}` (Netto-Leistung in Watt) oder `{"e_wh": -142}` (Netto-Energie seit Beginn der Viertelstunde); plus = Bezug, minus = Einspeisung |
| MQTT Signal | Thema `eeg/v1/<gemeinschaft>/signal/<pseudonym>`, bleibt am Broker liegen, jede Minute neu |
| MQTT Live | Thema `eeg/v1/<gemeinschaft>/live/<pseudonym>`, Inhalt wie oben |

MQTT: Benutzername = Pseudonym, Passwort = Token. Jedes Gerät sieht nur seine eigenen Themen.

Wichtigste Felder des Signals: `frei_kw_90` (Zusage für dieses Gerät in kW), `frei_kw_99`
(sehr sicher), `stufe` (0/1/2), `gueltig_bis`, `vorschau` (nächste 12 Stunden, unverbindlich).

Live-Daten werden in Stufe 1 nur gespeichert (ein Wert je Gerät und Viertelstunde, 90 Tage).
In die Prognose der laufenden Viertelstunde fließen sie erst in Stufe 2 ein.

## MQTT-Broker

Der Broker ist in die API eingebaut (`ECHTZEIT_MQTT_ADDR`, Standard `:1883` im Container).
Compose gibt den Port nur an `127.0.0.1` frei. Für Geräte im eigenen Netz
`ECHTZEIT_MQTT_BIND=0.0.0.0` setzen. **Unverschlüsselt nicht ins Internet stellen.** Für den
Zugang von außen `ECHTZEIT_MQTT_WS_ADDR=:1884` setzen und im Reverse Proxy einen Pfad
(z. B. `/mqtt`) per HTTPS auf diesen Port leiten; die Adresse für die Mitglieder kommt in
`ECHTZEIT_MQTT_PUBLIC`. REST funktioniert ohne all das über die normale Web-Adresse.

## Testdaten

`docker compose exec eegabrechnung-api ./echtzeit-testdaten` legt die EEG „Echtzeit-Test“
mit 11 erfundenen Mitgliedern und 150 Tagen Viertelstundenwerten an, die zum echten Wetter
passen, und schaltet die Funktion dort ein. Nur für Testumgebungen.

## Grenzen von Stufe 1

- Braucht etwa drei Wochen Viertelstundenwerte; darunter gibt es keine Aussage.
- Die Unsicherheit der Wettervorhersage selbst ist noch nicht eingerechnet, und eine
  Auswertung „wie oft hat gesichert gehalten“ fehlt noch. Bis dahin das Signal nur für
  unkritische Verbraucher nutzen.
- Wächst die Gemeinschaft stark, hinkt die Prognose einige Wochen nach.
- Mitglieder ohne Gerät sehen nur die Werte der ganzen Gemeinschaft.
