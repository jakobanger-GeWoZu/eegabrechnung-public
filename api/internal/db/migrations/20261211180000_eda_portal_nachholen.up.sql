-- EDA-Portal-Abruf: offene Nachrichten gezielt nachholen.
-- - Status „teilweise“: Werte nur zum Teil einem angemeldeten Zählpunkt zuordenbar;
--   der Rest wird nachgeholt, sobald sich der Zählpunkt in der Plattform ändert.
-- - zp_stand: Prüfsumme der Zählpunkt-Zeilen (ID, Registriert seit, Abgemeldet am) beim
--   letzten Versuch. Nur wenn sie sich seitdem geändert hat, wird eine Nachricht mit
--   Status ohne_zaehlpunkt/teilweise erneut über ihre ID geholt — auch wenn sie nicht
--   mehr im Abrufzeitraum liegt.
ALTER TABLE eda_portal_nachrichten DROP CONSTRAINT IF EXISTS eda_portal_nachrichten_status_check;
ALTER TABLE eda_portal_nachrichten ADD CONSTRAINT eda_portal_nachrichten_status_check
    CHECK (status IN ('eingelesen', 'teilweise', 'ohne_zaehlpunkt', 'uebersprungen', 'fehler'));
ALTER TABLE eda_portal_nachrichten ADD COLUMN IF NOT EXISTS zp_stand text NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_eda_portal_nachrichten_offen
    ON eda_portal_nachrichten (eeg_id, portal_erstellt)
    WHERE status IN ('ohne_zaehlpunkt', 'teilweise', 'fehler');
CREATE INDEX IF NOT EXISTS idx_eda_portal_nachrichten_zp
    ON eda_portal_nachrichten (eeg_id, zaehlpunkt, portal_erstellt)
    WHERE status IN ('eingelesen', 'teilweise');

-- Abruf: Zahl der außerhalb des Zeitraums nachgeholten Nachrichten.
ALTER TABLE eda_portal_abrufe ADD COLUMN IF NOT EXISTS nachgeholt integer NOT NULL DEFAULT 0;
