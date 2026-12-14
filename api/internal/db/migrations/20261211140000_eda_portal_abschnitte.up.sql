-- EDA-Portal-Abruf in Abschnitten (Kalendermonate nach Eingang): Fortschritt je Abschnitt
-- und letzter vollständig bearbeiteter Tag, damit ein abgebrochener Abruf dort fortsetzt.
ALTER TABLE eda_portal_abrufe
    ADD COLUMN IF NOT EXISTS abschnitt             integer NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS abschnitte            integer NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS abschnitt_nachrichten integer NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS fertig_bis            date;
