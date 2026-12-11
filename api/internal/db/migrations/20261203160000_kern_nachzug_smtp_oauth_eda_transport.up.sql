-- Nachzug zweier Kern-Migrationen (Lutzner), die älter sind als Migrationen dieses Forks.
--
-- golang-migrate merkt sich nur die höchste ausgeführte Version. Auf Datenbanken, die schon
-- 20261201120000_kostenvergleich bzw. 20261203150000_xlsx_zeitstempel_wien haben, würden
--   20261201100000_smtp_oauth          (Release 2026-12-01)
--   20261203100000_eeg_eda_transport   (Release 2026-12-04)
-- still übersprungen. Der Code liest die Spalten aber (EEG-Scan, EDA-Worker) → ohne sie
-- schlägt jede EEG-Abfrage fehl. Diese Datei legt dieselben Spalten an, falls sie fehlen.
-- Inhalt 1:1 aus den Kern-Dateien; die Kern-Dateien selbst bleiben unverändert, damit der
-- nächste Abgleich mit dem Original konfliktfrei bleibt. Auf frischen Datenbanken laufen
-- die Kern-Dateien zuerst, dann ist diese Datei wirkungslos (IF NOT EXISTS).

ALTER TABLE eegs
    ADD COLUMN IF NOT EXISTS smtp_auth_mode text NOT NULL DEFAULT 'password',
    ADD COLUMN IF NOT EXISTS smtp_oauth_tenant_id text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS smtp_oauth_client_id text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS smtp_oauth_client_secret_enc text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS smtp_oauth_secret_expires_at date;

ALTER TABLE eegs
    ADD COLUMN IF NOT EXISTS eda_transport text NOT NULL DEFAULT 'MAIL'
        CHECK (eda_transport IN ('MAIL', 'PONTON'));
