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

-- Abrufe der E-Control-Schnittstelle (für die quartalsweise Meldung an E-Control).
CREATE TABLE IF NOT EXISTS kostenvergleich_econtrol_abrufe (
    monat   text PRIMARY KEY,             -- YYYY-MM
    anzahl  integer NOT NULL DEFAULT 0
);
