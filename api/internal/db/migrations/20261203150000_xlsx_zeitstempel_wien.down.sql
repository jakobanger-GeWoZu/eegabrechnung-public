-- Verschiebt die Excel-Werte zurück auf die alte (falsche) Speicherung als UTC-Wanduhrzeit.
-- Beim Hochschieben entfallene Doppelwerte kommen nicht zurück.

CREATE TEMP TABLE xlsx_zeitstempel_wien (LIKE energy_readings INCLUDING DEFAULTS);

WITH entfernt AS (
    DELETE FROM energy_readings WHERE source = 'xlsx' RETURNING *
)
INSERT INTO xlsx_zeitstempel_wien SELECT * FROM entfernt;

UPDATE xlsx_zeitstempel_wien SET ts = (ts AT TIME ZONE 'Europe/Vienna') AT TIME ZONE 'UTC';

INSERT INTO energy_readings SELECT * FROM xlsx_zeitstempel_wien
ON CONFLICT (meter_point_id, ts) DO NOTHING;

DROP TABLE xlsx_zeitstempel_wien;
