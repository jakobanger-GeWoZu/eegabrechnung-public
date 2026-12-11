ALTER TABLE eda_portal_abrufe DROP COLUMN IF EXISTS nachgeholt;
DROP INDEX IF EXISTS idx_eda_portal_nachrichten_zp;
DROP INDEX IF EXISTS idx_eda_portal_nachrichten_offen;
ALTER TABLE eda_portal_nachrichten DROP COLUMN IF EXISTS zp_stand;
UPDATE eda_portal_nachrichten SET status = 'eingelesen' WHERE status = 'teilweise';
ALTER TABLE eda_portal_nachrichten DROP CONSTRAINT IF EXISTS eda_portal_nachrichten_status_check;
ALTER TABLE eda_portal_nachrichten ADD CONSTRAINT eda_portal_nachrichten_status_check
    CHECK (status IN ('eingelesen', 'ohne_zaehlpunkt', 'uebersprungen', 'fehler'));
