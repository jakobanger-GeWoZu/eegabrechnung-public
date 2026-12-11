-- Verschiebt die Excel-Werte zurück auf die alte (falsche) Speicherung als UTC-Wanduhrzeit
-- und entfernt den Merker. Das stellt den alten Zustand nur ungefähr her, mit möglichen
-- Verlusten:
--   - Beim Hochschieben entfallene Doppelwerte kommen nicht zurück.
--   - Nach dem Update importierte Excel-Werte: Beide Durchgänge der doppelten Stunde im
--     Oktober fallen wieder auf dieselbe Uhrzeit, nur einer bleibt. Liegt an der alten
--     (falschen) Position eines Excel-Werts ein EDA- oder Service-API-Wert, bleibt dieser
--     und der Excel-Wert entfällt.
--   - Werte von Uhrzeiten, die es in Wien nicht gibt, kommen nicht auf 02:xx zurück,
--     sondern bleiben bei 03:xx (und kollidieren dort mit dem echten 03:xx-Wert).
-- Ohne Merker (Migration hat nichts verschoben) passiert nichts.

DO $$
BEGIN
    IF to_regclass('xlsx_zeitstempel_wien_erledigt') IS NULL THEN
        RETURN;
    END IF;

    CREATE TEMP TABLE xlsx_zeitstempel_wien (LIKE energy_readings INCLUDING DEFAULTS);

    WITH entfernt AS (
        DELETE FROM energy_readings WHERE source = 'xlsx' RETURNING *
    )
    INSERT INTO xlsx_zeitstempel_wien SELECT * FROM entfernt;

    UPDATE xlsx_zeitstempel_wien SET ts = (ts AT TIME ZONE 'Europe/Vienna') AT TIME ZONE 'UTC';

    INSERT INTO energy_readings SELECT * FROM xlsx_zeitstempel_wien
    ON CONFLICT (meter_point_id, ts) DO NOTHING;

    DROP TABLE xlsx_zeitstempel_wien;
    DROP TABLE xlsx_zeitstempel_wien_erledigt;
END
$$;
