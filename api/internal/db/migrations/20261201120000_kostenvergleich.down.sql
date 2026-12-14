DROP TABLE IF EXISTS kostenvergleich_econtrol_zugang;
DROP TABLE IF EXISTS kostenvergleich_econtrol_abrufe;
ALTER TABLE eegs DROP COLUMN IF EXISTS kostenvergleich_foerderbeitrag_befreit;
ALTER TABLE eegs DROP COLUMN IF EXISTS kostenvergleich_elabgabe_befreit;
ALTER TABLE eegs DROP COLUMN IF EXISTS kostenvergleich_netz_reduktion_pct;
ALTER TABLE eegs DROP COLUMN IF EXISTS kostenvergleich_portal_enabled;
DROP TABLE IF EXISTS kostenvergleich_mitglied;
DROP TABLE IF EXISTS kostenvergleich_tarife;
