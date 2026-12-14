-- Kostenvergleich mit und ohne EEG je Mitglied.
--
-- kostenvergleich_tarife: Referenzwerte je EEG (netto), mit denen ein Monat gerechnet
--   wird: Netzentgelte, Abgaben, Standardprodukt des örtlichen Landesversorgers als
--   Richtwert für den Lieferantenpreis und ein Richtwert für die Einspeisung. Gilt ab
--   gueltig_ab bis zur nächsten Zeile. netzbetreiber = erste 8 Zeichen der
--   Zählpunktnummer (z. B. AT008100), '' = für alle Zählpunkte der EEG.
--   quelle: 'econtrol' (E-Control-Tarifkalkulator) oder 'manuell'.
CREATE TABLE IF NOT EXISTS kostenvergleich_tarife (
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
    markt_min_ct_kwh            numeric(10,4) NOT NULL DEFAULT 0,   -- günstigstes Produkt im Netzgebiet (0 = unbekannt)
    markt_min_grund_eur_jahr    numeric(10,2) NOT NULL DEFAULT 0,
    markt_avg_ct_kwh            numeric(10,4) NOT NULL DEFAULT 0,   -- Durchschnitt aller rechenbaren Produkte
    markt_avg_grund_eur_jahr    numeric(10,2) NOT NULL DEFAULT 0,
    markt_einspeise_max_ct_kwh  numeric(10,4) NOT NULL DEFAULT 0,   -- höchste Einspeisevergütung im Netzgebiet
    markt_einspeise_avg_ct_kwh  numeric(10,4) NOT NULL DEFAULT 0,
    abgerufen_am                timestamptz,
    rohdaten                    jsonb,
    created_at                  timestamptz NOT NULL DEFAULT now(),
    updated_at                  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT kostenvergleich_tarife_quelle_chk CHECK (quelle IN ('econtrol', 'manuell'))
);
CREATE UNIQUE INDEX IF NOT EXISTS kostenvergleich_tarife_uidx
    ON kostenvergleich_tarife (eeg_id, netzbetreiber, gueltig_ab);

-- kostenvergleich_mitglied: Vertrag des Mitglieds (netto). NULL = Richtwert der EEG.
CREATE TABLE IF NOT EXISTS kostenvergleich_mitglied (
    member_id                uuid PRIMARY KEY REFERENCES members(id) ON DELETE CASCADE,
    lieferant_name           text NOT NULL DEFAULT '',
    produkt_name             text NOT NULL DEFAULT '',
    lieferant_ct_kwh         numeric(10,4),
    lieferant_grund_eur_jahr numeric(10,2),
    einspeise_ct_kwh         numeric(10,4),
    geaendert_von            text NOT NULL DEFAULT '',   -- 'mitglied' | 'verwaltung'
    updated_at               timestamptz NOT NULL DEFAULT now()
);

-- Einstellungen je EEG. kostenvergleich_portal_enabled schaltet den Portal-Tab „Kosten“
-- (Standard aus, erst nach Freigabe durch E-Control einschalten).
-- kostenvergleich_netz_reduktion_pct: NULL = aus Gemeinschaftstyp/ECType abgeleitet.
-- kostenvergleich_foerderbeitrag_befreit / _elabgabe_befreit: NULL = abgeleitet.
ALTER TABLE eegs ADD COLUMN IF NOT EXISTS kostenvergleich_portal_enabled boolean NOT NULL DEFAULT false;
ALTER TABLE eegs ADD COLUMN IF NOT EXISTS kostenvergleich_netz_reduktion_pct numeric(5,2);
ALTER TABLE eegs ADD COLUMN IF NOT EXISTS kostenvergleich_elabgabe_befreit boolean;
ALTER TABLE eegs ADD COLUMN IF NOT EXISTS kostenvergleich_foerderbeitrag_befreit boolean;

-- Zugang zum E-Control-Tarifkalkulator je Organisation (jede Installation bzw. jeder
-- Betreiber braucht einen eigenen Zugang; Weitergabe ist laut Nutzungsbedingungen
-- verboten). Passwort mit CREDENTIAL_ENCRYPTION_KEY verschlüsselt. Ohne Zeile gelten
-- ECONTROL_RC_URL/_USER/_PASSWORD aus der Umgebung.
CREATE TABLE IF NOT EXISTS kostenvergleich_econtrol_zugang (
    organization_id uuid PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    umgebung        text NOT NULL DEFAULT 'test',
    benutzer        text NOT NULL,
    passwort_enc    text NOT NULL,
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT kostenvergleich_econtrol_zugang_umgebung_chk CHECK (umgebung IN ('test', 'produktiv'))
);

-- Abrufe der E-Control-Schnittstelle je Organisation und Monat (für die
-- quartalsweise Meldung an E-Control).
CREATE TABLE IF NOT EXISTS kostenvergleich_econtrol_abrufe (
    organization_id uuid NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    monat           text NOT NULL,             -- YYYY-MM
    anzahl          integer NOT NULL DEFAULT 0,
    PRIMARY KEY (organization_id, monat)
);
