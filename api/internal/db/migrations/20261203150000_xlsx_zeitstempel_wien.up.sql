-- Messwerte aus dem Excel-Export des EDA-Portals (source = 'xlsx') auf den echten
-- Zeitpunkt setzen.
--
-- Der Export steht in Wiener Ortszeit. Der Import hat diese Uhrzeit bisher als UTC
-- gespeichert, also 1 Stunde (Winter) bzw. 2 Stunden (Sommer) zu spät. Folgen: falsche
-- Uhrzeiten (Lastspitze, 15-Minuten-Ansicht), die letzten 1–2 Stunden eines Monats im
-- Folgemonat, und EDA-Werte derselben Viertelstunde lagen auf einem anderen Zeitpunkt
-- und wurden zusätzlich gezählt. Der Import rechnet seit diesem Release richtig um
-- (importer.viennaInstant); hier werden die vorhandenen Werte einmalig verschoben.
--
-- Liegt am richtigen Zeitpunkt schon ein Wert aus einer anderen Quelle (EDA, Service-API),
-- bleibt dieser stehen und der verschobene Excel-Wert entfällt — das waren genau die
-- doppelt gezählten Viertelstunden.
--
-- Die doppelte Stunde bei der Umstellung auf Winterzeit ist in den alten Daten schon beim
-- Import zu einem Wert je Uhrzeit zusammengefallen; sie lässt sich nicht mehr trennen.
--
-- Über eine Zwischentabelle, weil eine direkte UPDATE-Verschiebung unterwegs mit dem
-- Eindeutigkeitsindex (meter_point_id, ts) kollidieren würde.

CREATE TEMP TABLE xlsx_zeitstempel_wien (LIKE energy_readings INCLUDING DEFAULTS);

WITH entfernt AS (
    DELETE FROM energy_readings WHERE source = 'xlsx' RETURNING *
)
INSERT INTO xlsx_zeitstempel_wien SELECT * FROM entfernt;

UPDATE xlsx_zeitstempel_wien SET ts = (ts AT TIME ZONE 'UTC') AT TIME ZONE 'Europe/Vienna';

INSERT INTO energy_readings SELECT * FROM xlsx_zeitstempel_wien
ON CONFLICT (meter_point_id, ts) DO NOTHING;

DROP TABLE xlsx_zeitstempel_wien;
