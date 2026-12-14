-- EDA-Portal-Abruf: Energiedaten (DATEN_CRMSG) über die inoffizielle Web-API des
-- EDA-Portals (eda-portal.at) abholen. Eigene Tabellen, nicht Teil des EEG-Scans und
-- nicht im Backup (Zugangsdaten gehören nicht in eine Sicherung).

-- Zugang je EEG. Das Passwort liegt mit CREDENTIAL_ENCRYPTION_KEY verschlüsselt vor.
CREATE TABLE IF NOT EXISTS eda_portal_zugang (
    eeg_id            uuid PRIMARY KEY REFERENCES eegs(id) ON DELETE CASCADE,
    aktiv             boolean     NOT NULL DEFAULT false,
    email             text        NOT NULL DEFAULT '',
    passwort_enc      text        NOT NULL DEFAULT '',
    -- Kennung der Gemeinschaft im Portal ({id} in den Pfaden). Leer = über die
    -- RC-Nummer (eegs.eda_marktpartner_id) suchen; portal_id_manuell = vom Admin
    -- eingetragen statt gefunden.
    portal_id         text        NOT NULL DEFAULT '',
    portal_id_manuell boolean     NOT NULL DEFAULT false,
    auto_abruf        boolean     NOT NULL DEFAULT false,
    aktualisiert_am   timestamptz NOT NULL DEFAULT now(),
    aktualisiert_von  uuid
);

-- Ein Abruf (manuell oder automatisch) mit Fortschritt und Ergebnis.
CREATE TABLE IF NOT EXISTS eda_portal_abrufe (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    eeg_id             uuid        NOT NULL REFERENCES eegs(id) ON DELETE CASCADE,
    status             text        NOT NULL DEFAULT 'laeuft'
                       CHECK (status IN ('laeuft', 'fertig', 'fehler', 'abgebrochen')),
    ausloeser          text        NOT NULL DEFAULT 'manuell'
                       CHECK (ausloeser IN ('manuell', 'automatisch')),
    gestartet_von      uuid,
    von                date        NOT NULL,
    bis                date        NOT NULL,
    gestartet_am       timestamptz NOT NULL DEFAULT now(),
    beendet_am         timestamptz,
    seiten             integer     NOT NULL DEFAULT 0,
    nachrichten        integer     NOT NULL DEFAULT 0, -- in der Liste des Portals
    bekannt            integer     NOT NULL DEFAULT 0, -- schon früher eingelesen
    eingelesen         integer     NOT NULL DEFAULT 0, -- in diesem Abruf eingelesen
    ohne_zaehlpunkt    integer     NOT NULL DEFAULT 0, -- Zählpunkt (zu der Zeit) nicht in der Plattform
    uebersprungen      integer     NOT NULL DEFAULT 0, -- SIMU, fremde Gemeinschaft …
    fehlerhaft         integer     NOT NULL DEFAULT 0, -- nicht lesbar, beim nächsten Abruf erneut
    werte              integer     NOT NULL DEFAULT 0, -- geschriebene Viertelstundenwerte
    werte_l3           integer     NOT NULL DEFAULT 0, -- davon mit Qualität L3 (nicht abgerechnet)
    werte_behalten     integer     NOT NULL DEFAULT 0, -- nicht geschrieben, weil schon bessere Qualität da
    erster_tag         date,
    letzter_tag        date,
    zaehlpunkte_fehlen text[]      NOT NULL DEFAULT '{}',
    meldung            text        NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_eda_portal_abrufe_eeg ON eda_portal_abrufe (eeg_id, gestartet_am DESC);
-- Höchstens ein laufender Abruf je EEG.
CREATE UNIQUE INDEX IF NOT EXISTS idx_eda_portal_abrufe_laeuft
    ON eda_portal_abrufe (eeg_id) WHERE status = 'laeuft';

-- Jede Nachricht des Prozessmonitors, die die Plattform gesehen hat (ohne XML).
-- Verhindert doppeltes Abholen; Nachrichten mit Status ohne_zaehlpunkt/fehler werden
-- bei einem späteren Abruf erneut versucht.
CREATE TABLE IF NOT EXISTS eda_portal_nachrichten (
    eeg_id          uuid        NOT NULL REFERENCES eegs(id) ON DELETE CASCADE,
    message_id      text        NOT NULL,
    conversation_id text        NOT NULL DEFAULT '',
    zaehlpunkt      text        NOT NULL DEFAULT '',
    portal_erstellt timestamptz,
    status          text        NOT NULL
                    CHECK (status IN ('eingelesen', 'ohne_zaehlpunkt', 'uebersprungen', 'fehler')),
    werte           integer     NOT NULL DEFAULT 0,
    erster_wert     timestamptz,
    letzter_wert    timestamptz,
    versuche        integer     NOT NULL DEFAULT 1,
    meldung         text        NOT NULL DEFAULT '',
    abruf_id        uuid        REFERENCES eda_portal_abrufe(id) ON DELETE SET NULL,
    aktualisiert_am timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (eeg_id, message_id)
);
