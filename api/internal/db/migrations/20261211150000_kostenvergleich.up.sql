-- Kostenvergleich mit und ohne EEG je Mitglied, Netzentgelte aus der Datenquelle
-- „netzentgelte-at“ je Netzbereich und Netzebene (docs/17-kostenvergleich.md).
--
-- Alles nur „falls noch nicht vorhanden“: In einem Fork lief eine frühere Fassung
-- (20261201120000_kostenvergleich) schon, dort gibt es einen Teil der Tabellen und
-- Spalten bereits samt Daten. Was diese Migration selbst anlegt, bekommt den Kommentar
-- 'kostenvergleich:20261211150000'; die Down-Migration entfernt nur so markierte
-- Tabellen und Spalten, Vorhandenes bleibt mit seinen Daten stehen.

-- Hilfsfunktionen nur für diese Migration (pg_temp: verschwinden mit der Sitzung).
CREATE FUNCTION pg_temp.kv_tabelle(tab text, ddl text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    IF to_regclass(tab) IS NULL THEN
        EXECUTE format('CREATE TABLE %I (%s)', tab, ddl);
        EXECUTE format('COMMENT ON TABLE %I IS %L', tab, 'kostenvergleich:20261211150000');
    END IF;
END $$;

CREATE FUNCTION pg_temp.kv_spalte(tab text, spalte text, def text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_schema = current_schema() AND table_name = tab AND column_name = spalte) THEN
        EXECUTE format('ALTER TABLE %I ADD COLUMN %I %s', tab, spalte, def);
        EXECUTE format('COMMENT ON COLUMN %I.%I IS %L', tab, spalte, 'kostenvergleich:20261211150000');
    END IF;
END $$;

-- kostenvergleich_tarife: Referenzwerte je EEG (netto), mit denen ein Monat gerechnet
--   wird: Netzentgelte, Abgaben, Lieferanten-Richtwert, Einspeisung, Marktwerte. Gilt ab
--   gueltig_ab bis zur nächsten Zeile. netzbetreiber = erste 8 Zeichen der Zählpunktnummer
--   ('' = alle), netzbereich ('' = alle bzw. Hauptnetzbereich), netzebene/tarifart
--   (0/'' = Vorgabe). quelle: 'econtrol' | 'manuell' | 'netzentgelte'.
SELECT pg_temp.kv_tabelle('kostenvergleich_tarife', $ddl$
    id                          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    eeg_id                      uuid NOT NULL REFERENCES eegs(id) ON DELETE CASCADE,
    netzbetreiber               text NOT NULL DEFAULT '',
    gueltig_ab                  date NOT NULL,
    quelle                      text NOT NULL DEFAULT 'manuell',
    plz                         text NOT NULL DEFAULT '',
    lieferant_name              text NOT NULL DEFAULT '',
    produkt_name                text NOT NULL DEFAULT '',
    lieferant_ct_kwh            numeric(10,4) NOT NULL DEFAULT 0,
    lieferant_grund_eur_jahr    numeric(10,2) NOT NULL DEFAULT 0,
    netz_arbeit_ct_kwh          numeric(10,4) NOT NULL DEFAULT 0,
    netz_verlust_ct_kwh         numeric(10,4) NOT NULL DEFAULT 0,
    netz_fix_eur_jahr           numeric(10,2) NOT NULL DEFAULT 0,
    elektrizitaetsabgabe_ct_kwh numeric(10,4) NOT NULL DEFAULT 0,
    foerderbeitrag_ct_kwh       numeric(10,4) NOT NULL DEFAULT 0,
    foerderpauschale_eur_jahr   numeric(10,2) NOT NULL DEFAULT 0,
    sonstige_abgaben_pct        numeric(6,3)  NOT NULL DEFAULT 0,
    weitere_abgaben_ct_kwh      numeric(10,4) NOT NULL DEFAULT 0,
    weitere_abgaben_eur_jahr    numeric(10,2) NOT NULL DEFAULT 0,
    ust_pct                     numeric(5,2)  NOT NULL DEFAULT 20,
    einspeise_ct_kwh            numeric(10,4) NOT NULL DEFAULT 0,
    markt_min_ct_kwh            numeric(10,4) NOT NULL DEFAULT 0,
    markt_min_grund_eur_jahr    numeric(10,2) NOT NULL DEFAULT 0,
    markt_avg_ct_kwh            numeric(10,4) NOT NULL DEFAULT 0,
    markt_avg_grund_eur_jahr    numeric(10,2) NOT NULL DEFAULT 0,
    markt_einspeise_max_ct_kwh  numeric(10,4) NOT NULL DEFAULT 0,
    markt_einspeise_avg_ct_kwh  numeric(10,4) NOT NULL DEFAULT 0,
    abgerufen_am                timestamptz,
    rohdaten                    jsonb,
    created_at                  timestamptz NOT NULL DEFAULT now(),
    updated_at                  timestamptz NOT NULL DEFAULT now()
$ddl$);
-- EEG-Ermäßigung je Zeile (NULL = Regel aus den Einstellungen) und Herkunft der Netzwerte.
SELECT pg_temp.kv_spalte('kostenvergleich_tarife', 'netz_reduktion_pct', 'numeric(5,2)');
SELECT pg_temp.kv_spalte('kostenvergleich_tarife', 'netz_quelle', $d$text NOT NULL DEFAULT ''$d$);
SELECT pg_temp.kv_spalte('kostenvergleich_tarife', 'netzbereich', $d$text NOT NULL DEFAULT ''$d$);
SELECT pg_temp.kv_spalte('kostenvergleich_tarife', 'netzebene', 'integer NOT NULL DEFAULT 0 CHECK (netzebene BETWEEN 0 AND 7)');
SELECT pg_temp.kv_spalte('kostenvergleich_tarife', 'tarifart', $d$text NOT NULL DEFAULT '' CHECK (length(tarifart) <= 80)$d$);
ALTER TABLE kostenvergleich_tarife DROP CONSTRAINT IF EXISTS kostenvergleich_tarife_quelle_chk;
ALTER TABLE kostenvergleich_tarife ADD CONSTRAINT kostenvergleich_tarife_quelle_chk
    CHECK (quelle IN ('econtrol', 'manuell', 'netzentgelte'));
DROP INDEX IF EXISTS kostenvergleich_tarife_uidx;
CREATE UNIQUE INDEX kostenvergleich_tarife_uidx
    ON kostenvergleich_tarife (eeg_id, netzbetreiber, netzbereich, netzebene, tarifart, gueltig_ab);

-- Vertrag des Mitglieds (netto). NULL = Richtwert der EEG.
SELECT pg_temp.kv_tabelle('kostenvergleich_mitglied', $ddl$
    member_id                uuid PRIMARY KEY REFERENCES members(id) ON DELETE CASCADE,
    lieferant_name           text NOT NULL DEFAULT '',
    produkt_name             text NOT NULL DEFAULT '',
    lieferant_ct_kwh         numeric(10,4),
    lieferant_grund_eur_jahr numeric(10,2),
    einspeise_ct_kwh         numeric(10,4),
    geaendert_von            text NOT NULL DEFAULT '',
    updated_at               timestamptz NOT NULL DEFAULT now()
$ddl$);

-- Einstellungen je EEG. kostenvergleich_portal_enabled schaltet den Portal-Tab „Kosten“
-- (Standard aus; erst nach Abnahme der Darstellung durch E-Control einschalten).
-- NULL bei Reduktion/Befreiungen = aus Gemeinschaftstyp und ECType abgeleitet.
-- Netzbereich/Netzebene/Tarifart: Auswahl des Hauptnetzbereichs (Datenquelle).
SELECT pg_temp.kv_spalte('eegs', 'kostenvergleich_portal_enabled', 'boolean NOT NULL DEFAULT false');
SELECT pg_temp.kv_spalte('eegs', 'kostenvergleich_netz_reduktion_pct', 'numeric(5,2)');
SELECT pg_temp.kv_spalte('eegs', 'kostenvergleich_elabgabe_befreit', 'boolean');
SELECT pg_temp.kv_spalte('eegs', 'kostenvergleich_foerderbeitrag_befreit', 'boolean');
SELECT pg_temp.kv_spalte('eegs', 'kostenvergleich_netzbereich', $d$text NOT NULL DEFAULT ''$d$);
SELECT pg_temp.kv_spalte('eegs', 'kostenvergleich_netzebene', 'smallint NOT NULL DEFAULT 7');
SELECT pg_temp.kv_spalte('eegs', 'kostenvergleich_netz_tarifart', $d$text NOT NULL DEFAULT ''$d$);

-- Zugang zum E-Control-Tarifkalkulator je Organisation (jeder Betreiber braucht einen
-- eigenen; Weitergabe laut Nutzungsbedingungen verboten). Passwort mit
-- CREDENTIAL_ENCRYPTION_KEY verschlüsselt.
SELECT pg_temp.kv_tabelle('kostenvergleich_econtrol_zugang', $ddl$
    organization_id uuid PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    umgebung        text NOT NULL DEFAULT 'test',
    benutzer        text NOT NULL,
    passwort_enc    text NOT NULL,
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT kostenvergleich_econtrol_zugang_umgebung_chk CHECK (umgebung IN ('test', 'produktiv'))
$ddl$);

-- Abrufe der E-Control-Schnittstelle je Organisation und Monat (Quartalsmeldung).
SELECT pg_temp.kv_tabelle('kostenvergleich_econtrol_abrufe', $ddl$
    organization_id uuid NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    monat           text NOT NULL,
    anzahl          integer NOT NULL DEFAULT 0,
    PRIMARY KEY (organization_id, monat)
$ddl$);

-- Zuletzt geladener Inhalt der Datenquelle „netzentgelte-at“ (eine Zeile, id = 1).
-- fehler: letzter Abruffehler (leer = in Ordnung); daten bleibt dann der letzte gute Stand.
SELECT pg_temp.kv_tabelle('netzentgelte_stand', $ddl$
    id           smallint PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    url          text NOT NULL DEFAULT '',
    version      text NOT NULL DEFAULT '',
    daten        jsonb,
    geladen_am   timestamptz,
    versucht_am  timestamptz,
    fehler       text NOT NULL DEFAULT ''
$ddl$);

-- Entscheidung der EEG zu einem Vorschlag der Datenquelle (fingerprint ändert sich mit
-- jedem Wert, Status oder der Auswahl; dann erscheint der Vorschlag erneut).
SELECT pg_temp.kv_tabelle('kostenvergleich_netz_entscheidungen', $ddl$
    eeg_id       uuid NOT NULL REFERENCES eegs(id) ON DELETE CASCADE,
    fingerprint  text NOT NULL,
    gueltig_ab   date NOT NULL,
    entscheidung text NOT NULL,
    spaeter_bis  date,
    user_id      uuid REFERENCES users(id) ON DELETE SET NULL,
    am           timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (eeg_id, fingerprint),
    CONSTRAINT kostenvergleich_netz_entscheidungen_chk CHECK (entscheidung IN ('uebernommen', 'eigene', 'spaeter'))
$ddl$);

-- Netzbereich für Netzbetreiber, die die Datenquelle (noch) nicht kennt, je Organisation.
SELECT pg_temp.kv_tabelle('netzbetreiber_netzbereich', $ddl$
    organization_id uuid NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    netzbetreiber   text NOT NULL CHECK (netzbetreiber ~ '^AT[0-9]{6}$'),
    netzbereich     text NOT NULL CHECK (netzbereich <> '' AND length(netzbereich) <= 40),
    user_id         uuid REFERENCES users(id) ON DELETE SET NULL,
    am              timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, netzbetreiber)
$ddl$);

-- Netzebene und Tarifart je weiterem Netzbereich der EEG (BEG, P2P).
SELECT pg_temp.kv_tabelle('kostenvergleich_netz_auswahl', $ddl$
    eeg_id      uuid NOT NULL REFERENCES eegs(id) ON DELETE CASCADE,
    netzbereich text NOT NULL CHECK (netzbereich <> '' AND length(netzbereich) <= 40),
    netzebene   integer NOT NULL DEFAULT 7 CHECK (netzebene BETWEEN 1 AND 7),
    tarifart    text NOT NULL DEFAULT '' CHECK (length(tarifart) <= 80),
    PRIMARY KEY (eeg_id, netzbereich)
$ddl$);

-- Netzebene und Tarifart je Zählpunkt (NULL/'' = Vorgabe des Netzbereichs).
SELECT pg_temp.kv_tabelle('kostenvergleich_zaehlpunkt', $ddl$
    meter_point_id uuid PRIMARY KEY REFERENCES meter_points(id) ON DELETE CASCADE,
    netzebene      integer CHECK (netzebene BETWEEN 1 AND 7),
    tarifart       text NOT NULL DEFAULT '' CHECK (length(tarifart) <= 80),
    user_id        uuid REFERENCES users(id) ON DELETE SET NULL,
    am             timestamptz NOT NULL DEFAULT now()
$ddl$);

DROP FUNCTION pg_temp.kv_tabelle(text, text);
DROP FUNCTION pg_temp.kv_spalte(text, text, text);
