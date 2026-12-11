-- Entfernt nur, was die Up-Migration selbst angelegt hat (Kommentar
-- 'kostenvergleich:20261211150000'). Tabellen und Spalten, die schon vorher da waren
-- (z. B. aus der Fork-Migration 20261201120000_kostenvergleich), bleiben samt Daten stehen.
DO $$
DECLARE
    marke   constant text := 'kostenvergleich:20261211150000';
    tab     text;
    spalte  text;
    weg     text[] := '{}';   -- Spalten von kostenvergleich_tarife, die entfernt werden
    bleibt  text[] := '{}';
BEGIN
    -- Spalten von kostenvergleich_tarife, falls die Tabelle selbst bleibt: Zeilen, die nur
    -- mit den neuen Spalten unterscheidbar sind bzw. nur dazu gehören, werden vorher
    -- gelöscht (sie entstanden erst nach der Up-Migration), dann Index und Prüfung wie vorher.
    IF to_regclass('kostenvergleich_tarife') IS NOT NULL
       AND coalesce(obj_description('kostenvergleich_tarife'::regclass, 'pg_class'), '') <> marke THEN
        FOREACH spalte IN ARRAY ARRAY['netzbereich', 'netzebene', 'tarifart', 'netz_quelle', 'netz_reduktion_pct'] LOOP
            IF coalesce(col_description('kostenvergleich_tarife'::regclass,
                   (SELECT attnum FROM pg_attribute WHERE attrelid = 'kostenvergleich_tarife'::regclass
                     AND attname = spalte AND NOT attisdropped)), '') = marke THEN
                weg := weg || spalte;
            END IF;
        END LOOP;
        IF 'netzbereich' = ANY (weg) THEN DELETE FROM kostenvergleich_tarife WHERE netzbereich <> ''; END IF;
        IF 'netzebene'   = ANY (weg) THEN DELETE FROM kostenvergleich_tarife WHERE netzebene <> 0; END IF;
        IF 'tarifart'    = ANY (weg) THEN DELETE FROM kostenvergleich_tarife WHERE tarifart <> ''; END IF;
        IF 'netz_quelle' = ANY (weg) THEN
            DELETE FROM kostenvergleich_tarife WHERE quelle = 'netzentgelte';
            ALTER TABLE kostenvergleich_tarife DROP CONSTRAINT IF EXISTS kostenvergleich_tarife_quelle_chk;
            ALTER TABLE kostenvergleich_tarife ADD CONSTRAINT kostenvergleich_tarife_quelle_chk
                CHECK (quelle IN ('econtrol', 'manuell'));
        END IF;
        DROP INDEX IF EXISTS kostenvergleich_tarife_uidx;
        FOREACH spalte IN ARRAY weg LOOP
            EXECUTE format('ALTER TABLE kostenvergleich_tarife DROP COLUMN %I', spalte);
        END LOOP;
        -- eindeutiger Index über die verbliebenen Schlüsselspalten (wie vor der Up-Migration)
        FOREACH spalte IN ARRAY ARRAY['netzbereich', 'netzebene', 'tarifart'] LOOP
            IF NOT (spalte = ANY (weg)) AND EXISTS (SELECT 1 FROM pg_attribute
                   WHERE attrelid = 'kostenvergleich_tarife'::regclass AND attname = spalte AND NOT attisdropped) THEN
                bleibt := bleibt || spalte;
            END IF;
        END LOOP;
        EXECUTE format('CREATE UNIQUE INDEX kostenvergleich_tarife_uidx ON kostenvergleich_tarife (%s)',
            array_to_string(ARRAY['eeg_id', 'netzbetreiber'] || bleibt || ARRAY['gueltig_ab'], ', '));
    END IF;

    -- eigene Spalten an eegs
    FOREACH spalte IN ARRAY ARRAY['kostenvergleich_portal_enabled', 'kostenvergleich_netz_reduktion_pct',
            'kostenvergleich_elabgabe_befreit', 'kostenvergleich_foerderbeitrag_befreit',
            'kostenvergleich_netzbereich', 'kostenvergleich_netzebene', 'kostenvergleich_netz_tarifart'] LOOP
        IF coalesce(col_description('eegs'::regclass,
               (SELECT attnum FROM pg_attribute WHERE attrelid = 'eegs'::regclass
                 AND attname = spalte AND NOT attisdropped)), '') = marke THEN
            EXECUTE format('ALTER TABLE eegs DROP COLUMN %I', spalte);
        END IF;
    END LOOP;

    -- eigene Tabellen
    FOREACH tab IN ARRAY ARRAY['kostenvergleich_zaehlpunkt', 'kostenvergleich_netz_auswahl', 'netzbetreiber_netzbereich',
            'kostenvergleich_netz_entscheidungen', 'netzentgelte_stand', 'kostenvergleich_econtrol_abrufe',
            'kostenvergleich_econtrol_zugang', 'kostenvergleich_mitglied', 'kostenvergleich_tarife'] LOOP
        IF to_regclass(tab) IS NOT NULL
           AND coalesce(obj_description(to_regclass(tab), 'pg_class'), '') = marke THEN
            EXECUTE format('DROP TABLE %I', tab);
        END IF;
    END LOOP;
END $$;
