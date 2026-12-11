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
-- Nur einmal: Die Tabelle xlsx_zeitstempel_wien_erledigt ist der Merker. Fehlt sie, wird
-- verschoben und der Merker angelegt; gibt es sie schon (die Migration lief bereits unter
-- einer anderen Versionsnummer, z. B. als Nachzieh-Kopie), passiert nichts. Achtung:
-- Datenbanken, auf denen eine frühere Fassung dieser Migration OHNE Merker lief, brauchen
-- vor einer Kopie mit anderer Nummer eine Migration, die nur den Merker anlegt.
--
-- Liegt am richtigen Zeitpunkt schon ein Wert aus einer anderen Quelle (EDA, Service-API),
-- bleibt dieser stehen und der verschobene Excel-Wert entfällt — das waren genau die
-- doppelt gezählten Viertelstunden.
--
-- Die doppelte Stunde bei der Umstellung auf Winterzeit (02:00–02:45) ist in den alten
-- Daten schon beim Import zu einem Wert je Uhrzeit zusammengefallen. Seit dem Release
-- 2026-08-31 behält der Import dabei die erste Zeile, also den Sommerzeit-Wert. Deshalb
-- werden mehrdeutige Uhrzeiten hier als Sommerzeit gelesen (PostgreSQL allein nähme
-- Winterzeit); die Winterzeit-Stunde bleibt leer. Vor dem Release 2026-08-31 schrieb der
-- Import jede Zeile einzeln; im Modus „überschreiben“ (Standard) gewann dabei die letzte,
-- also der Winterzeit-Wert. Ein so importierter Oktober-Tag (etwa der 26.10.2025) liegt
-- nach dieser Migration in dieser einen Stunde eine Stunde zu früh; Tages- und
-- Monatssummen stimmen. Abhilfe: den Tag neu importieren. Uhrzeiten, die es in Wien nicht gibt (02:00–02:45 am Tag
-- der Umstellung auf Sommerzeit; kommen in Exporten des EDA-Portals nicht vor), liest
-- PostgreSQL als Winterzeit, sie fallen damit auf 03:00–03:45 Sommerzeit; liegt dort
-- schon ein Wert, bleibt dieser (er hatte eine echte Uhrzeit) und der andere entfällt.
--
-- Über eine Zwischentabelle, weil eine direkte UPDATE-Verschiebung unterwegs mit dem
-- Eindeutigkeitsindex (meter_point_id, ts) kollidieren würde.

DO $$
DECLARE
    n_gesamt   bigint;
    n_bleiben  bigint;
    n_luecke   bigint;
BEGIN
    IF to_regclass('xlsx_zeitstempel_wien_erledigt') IS NOT NULL THEN
        RAISE NOTICE 'xlsx_zeitstempel_wien: schon erledigt, nichts verschoben';
        RETURN;
    END IF;

    CREATE TEMP TABLE xlsx_zeitstempel_wien (LIKE energy_readings INCLUDING DEFAULTS);
    CREATE TEMP TABLE xlsx_zeitstempel_wien_luecke (LIKE energy_readings INCLUDING DEFAULTS);

    WITH entfernt AS (
        DELETE FROM energy_readings WHERE source = 'xlsx' RETURNING *
    )
    INSERT INTO xlsx_zeitstempel_wien SELECT * FROM entfernt;
    GET DIAGNOSTICS n_gesamt = ROW_COUNT;

    -- Uhrzeiten, die es in Wien nicht gibt, getrennt halten und zuletzt einfügen.
    WITH luecke AS (
        DELETE FROM xlsx_zeitstempel_wien
        WHERE ((ts AT TIME ZONE 'UTC') AT TIME ZONE 'Europe/Vienna') AT TIME ZONE 'Europe/Vienna'
              <> (ts AT TIME ZONE 'UTC')
        RETURNING *
    )
    INSERT INTO xlsx_zeitstempel_wien_luecke SELECT * FROM luecke;

    -- Gespeichert ist die Wanduhrzeit als UTC: ts AT TIME ZONE 'UTC' holt sie zurück.
    -- Gibt es eine Stunde früher dieselbe Wanduhrzeit (mehrdeutige Uhrzeit im Oktober),
    -- gilt die frühere Lesart (Sommerzeit).
    UPDATE xlsx_zeitstempel_wien SET ts = CASE
            WHEN (((ts AT TIME ZONE 'UTC') AT TIME ZONE 'Europe/Vienna') - interval '1 hour')
                     AT TIME ZONE 'Europe/Vienna' = (ts AT TIME ZONE 'UTC')
            THEN ((ts AT TIME ZONE 'UTC') AT TIME ZONE 'Europe/Vienna') - interval '1 hour'
            ELSE (ts AT TIME ZONE 'UTC') AT TIME ZONE 'Europe/Vienna'
        END;
    UPDATE xlsx_zeitstempel_wien_luecke SET ts = (ts AT TIME ZONE 'UTC') AT TIME ZONE 'Europe/Vienna';

    INSERT INTO energy_readings SELECT * FROM xlsx_zeitstempel_wien
    ON CONFLICT (meter_point_id, ts) DO NOTHING;
    GET DIAGNOSTICS n_bleiben = ROW_COUNT;
    INSERT INTO energy_readings SELECT * FROM xlsx_zeitstempel_wien_luecke
    ON CONFLICT (meter_point_id, ts) DO NOTHING;
    GET DIAGNOSTICS n_luecke = ROW_COUNT;

    RAISE NOTICE 'xlsx_zeitstempel_wien: % Excel-Werte, % verschoben, % entfallen',
        n_gesamt, n_bleiben + n_luecke, n_gesamt - n_bleiben - n_luecke;

    DROP TABLE xlsx_zeitstempel_wien;
    DROP TABLE xlsx_zeitstempel_wien_luecke;

    CREATE TABLE xlsx_zeitstempel_wien_erledigt (
        erledigt_am timestamptz NOT NULL DEFAULT now()
    );
    INSERT INTO xlsx_zeitstempel_wien_erledigt DEFAULT VALUES;
END
$$;
