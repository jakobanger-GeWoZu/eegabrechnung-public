-- Echtzeit, Prognose und Steuersignal für Mitglieder (Stufe 1).
-- Alles in eigenen Tabellen mit Vorsilbe echtzeit_, damit die Funktion vom Kern
-- ablösbar bleibt. Ohne ECHTZEIT_ENABLED=true an der API werden sie nicht benutzt.

-- Schalter und Standort je EEG, Zustand des letzten Laufs.
CREATE TABLE IF NOT EXISTS echtzeit_einstellungen (
    eeg_id            uuid PRIMARY KEY REFERENCES eegs(id) ON DELETE CASCADE,
    enabled           boolean NOT NULL DEFAULT false,
    lat               double precision,
    lon               double precision,
    -- Zufällige Kennung der Gemeinschaft für MQTT-Themen (kein Name, keine RC-Nummer).
    gemeinschaft      text NOT NULL UNIQUE,
    wetter_abruf_am   timestamptz,
    berechnet_am      timestamptz,
    zustand           text NOT NULL DEFAULT '',
    hinweis           text NOT NULL DEFAULT '',
    updated_at        timestamptz NOT NULL DEFAULT now(),
    CHECK ((lat IS NULL AND lon IS NULL) OR (lat BETWEEN -90 AND 90 AND lon BETWEEN -180 AND 180))
);

-- Stundenwerte des Wetters am Standort der EEG (Vergangenheit und Vorhersage).
CREATE TABLE IF NOT EXISTS echtzeit_wetter (
    eeg_id      uuid NOT NULL REFERENCES eegs(id) ON DELETE CASCADE,
    zeit        timestamptz NOT NULL,
    strahlung   double precision NOT NULL,   -- Globalstrahlung W/m²
    temperatur  double precision NOT NULL,   -- °C
    quelle      text NOT NULL,               -- archiv | vorhersage
    PRIMARY KEY (eeg_id, zeit)
);

-- Prognose je Viertelstunde. Leistungen in kW (Mittel der Viertelstunde).
-- gesichert_90: in 9 von 10 Fällen ist mindestens so viel Überschuss da (kann negativ sein).
CREATE TABLE IF NOT EXISTS echtzeit_prognose (
    eeg_id         uuid NOT NULL REFERENCES eegs(id) ON DELETE CASCADE,
    intervall      timestamptz NOT NULL,
    erzeugung_kw   double precision,
    verbrauch_kw   double precision,
    mittel_kw      double precision,
    gesichert_90   double precision,
    gesichert_99   double precision,
    stuetzwerte    integer NOT NULL DEFAULT 0,
    quelle         text NOT NULL,
    berechnet_am   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (eeg_id, intervall)
);

-- Geräte der Mitglieder (Home Assistant, Wallbox, Speicher …). Auf der Leitung
-- steht nur das Pseudonym; vom Token wird nur die Prüfsumme gespeichert.
CREATE TABLE IF NOT EXISTS echtzeit_geraete (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    eeg_id         uuid NOT NULL REFERENCES eegs(id) ON DELETE CASCADE,
    member_id      uuid NOT NULL REFERENCES members(id) ON DELETE CASCADE,
    name           text NOT NULL,
    pseudonym      text NOT NULL UNIQUE,
    token_hash     text NOT NULL UNIQUE,
    wunsch_kw      double precision NOT NULL CHECK (wunsch_kw > 0 AND wunsch_kw <= 100),
    created_at     timestamptz NOT NULL DEFAULT now(),
    letzter_abruf  timestamptz,
    letzte_meldung timestamptz,
    revoked_at     timestamptz
);
CREATE INDEX IF NOT EXISTS echtzeit_geraete_eeg_idx ON echtzeit_geraete (eeg_id) WHERE revoked_at IS NULL;

-- Zuteilung je Viertelstunde: einmal festgelegt, danach unverändert. Die Summe der
-- Zeilen einer Viertelstunde ist nie größer als frei_90 bzw. frei_99 des Laufs.
CREATE TABLE IF NOT EXISTS echtzeit_zuteilungslauf (
    eeg_id      uuid NOT NULL REFERENCES eegs(id) ON DELETE CASCADE,
    intervall   timestamptz NOT NULL,
    frei_90     double precision NOT NULL,
    frei_99     double precision NOT NULL,
    teilnehmer  integer NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (eeg_id, intervall)
);
CREATE TABLE IF NOT EXISTS echtzeit_zuteilung (
    eeg_id      uuid NOT NULL,
    intervall   timestamptz NOT NULL,
    geraet_id   uuid NOT NULL REFERENCES echtzeit_geraete(id) ON DELETE CASCADE,
    kw_90       double precision NOT NULL,
    kw_99       double precision NOT NULL,
    PRIMARY KEY (eeg_id, intervall, geraet_id),
    FOREIGN KEY (eeg_id, intervall) REFERENCES echtzeit_zuteilungslauf (eeg_id, intervall) ON DELETE CASCADE
);

-- Live-Meldungen: ein Wert je Gerät und Viertelstunde, nicht jede einzelne Meldung.
-- e_wh: Netto-Energie seit Beginn der Viertelstunde (+ Bezug, − Einspeisung).
-- p_w_summe / meldungen: Mittel der gemeldeten Momentanleistung, wenn das Gerät nur Watt sendet.
CREATE TABLE IF NOT EXISTS echtzeit_live (
    geraet_id   uuid NOT NULL REFERENCES echtzeit_geraete(id) ON DELETE CASCADE,
    intervall   timestamptz NOT NULL,
    e_wh        double precision,
    p_w_summe   double precision NOT NULL DEFAULT 0,
    meldungen   integer NOT NULL DEFAULT 0,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (geraet_id, intervall)
);
