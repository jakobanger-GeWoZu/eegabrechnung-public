-- Schalter je EEG für optionale Funktionen (Einstellungen › Funktionen, docs/navigation.md).
-- Ausgeschaltet heißt nur ausgeblendet: Menüpunkt, Reiter und Einstellungs-Eintrag
-- verschwinden, Daten, API und Abrechnung bleiben unverändert.
-- Fehlt eine Zeile, gilt der Standard aus handler/funktionen.go (bei neuen EEGs meist aus).
-- Werbeprämien und Zusatzzähler haben schon eigene Spalten (referral_enabled,
-- extra_meters_enabled) und stehen deshalb nicht in dieser Tabelle.
CREATE TABLE IF NOT EXISTS eeg_funktionen (
    eeg_id       uuid        NOT NULL REFERENCES eegs(id) ON DELETE CASCADE,
    funktion     text        NOT NULL,
    aktiv        boolean     NOT NULL,
    geaendert_am timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (eeg_id, funktion)
);

-- Bestehende Gemeinschaften sehen nach dem Update alles wie bisher.
INSERT INTO eeg_funktionen (eeg_id, funktion, aktiv)
SELECT e.id, f.funktion, true
FROM eegs e
CROSS JOIN (VALUES ('beitritte'), ('mehrfachteilnahme'), ('eda'), ('buchhaltung'), ('aussendungen')) AS f(funktion)
ON CONFLICT DO NOTHING;
