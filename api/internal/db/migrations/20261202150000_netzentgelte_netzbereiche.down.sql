-- Zeilen je Netzbereich gehen verloren (sie passen nicht in den alten eindeutigen Index).
DELETE FROM kostenvergleich_tarife WHERE netzbereich <> '' OR netzebene <> 0 OR tarifart <> '';
DROP INDEX IF EXISTS kostenvergleich_tarife_uidx;
ALTER TABLE kostenvergleich_tarife DROP COLUMN IF EXISTS netzbereich;
ALTER TABLE kostenvergleich_tarife DROP COLUMN IF EXISTS netzebene;
ALTER TABLE kostenvergleich_tarife DROP COLUMN IF EXISTS tarifart;
CREATE UNIQUE INDEX IF NOT EXISTS kostenvergleich_tarife_uidx
    ON kostenvergleich_tarife (eeg_id, netzbetreiber, gueltig_ab);
DROP TABLE IF EXISTS kostenvergleich_netz_auswahl;
DROP TABLE IF EXISTS kostenvergleich_zaehlpunkt;
DROP TABLE IF EXISTS netzbetreiber_netzbereich;
