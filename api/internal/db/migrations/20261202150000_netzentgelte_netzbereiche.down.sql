-- Zeilen je Netzbereich gehen verloren (sie passen nicht in den alten eindeutigen Index).
DELETE FROM kostenvergleich_tarife WHERE netzbereich <> '';
DROP INDEX IF EXISTS kostenvergleich_tarife_uidx;
ALTER TABLE kostenvergleich_tarife DROP COLUMN IF EXISTS netzbereich;
CREATE UNIQUE INDEX IF NOT EXISTS kostenvergleich_tarife_uidx
    ON kostenvergleich_tarife (eeg_id, netzbetreiber, gueltig_ab);
DROP TABLE IF EXISTS kostenvergleich_netz_auswahl;
DROP TABLE IF EXISTS netzbetreiber_netzbereich;
