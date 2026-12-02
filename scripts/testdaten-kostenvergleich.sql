-- Testdaten für den Kostenvergleich (NUR für lokale Test-/Entwicklungsumgebungen).
--
-- Legt in der Standard-Organisation (admin@…) die EEG „Test-EEG Kostenvergleich“
-- an: lokale EEG (RC_L) in Wiener Neustadt, Demo-Modus (kein Mailversand),
-- 7 Mitglieder mit Zählpunkten bei Netz NÖ, einem bei Wiener Netze und einem
-- bei einem in der Netzbetreiber-Liste unbekannten Netzbetreiber (AT999000),
-- Viertelstundenwerte 01.01.–30.11.2026 (dynamische Aufteilung) und einen
-- Standardtarif. Für den Kostenvergleich ist eine Referenzzeile mit Lieferanten-
-- und Einspeisepreis ab 01.01.2026 hinterlegt; Netzentgelte und Abgaben fehlen
-- absichtlich, damit „Übernehmen“ getestet werden kann.
--
-- Wiederholbar: löscht zuerst die Test-EEG (feste ID) samt allen Daten.
-- Nie auf einem Server mit echten Daten ausführen.
--
--   docker compose exec -T eegabrechnung-postgres \
--     psql -U eegabrechnung -d eegabrechnung < scripts/testdaten-kostenvergleich.sql

BEGIN;

DO $$
DECLARE
  eeg uuid := 'cccc0000-0000-4000-8000-000000000001';
  org uuid := '00000000-0000-0000-0000-000000000001';
  tarif uuid := 'cccc0000-0000-4000-8000-000000000002';
BEGIN
  DELETE FROM eegs WHERE id = eeg;

  INSERT INTO eegs (
    id, organization_id, gemeinschaft_id, netzbetreiber, name, gemeinschaft_typ, eda_share_type,
    energy_price, producer_price, use_vat, vat_pct, meter_fee_eur, free_kwh, discount_pct,
    participation_fee_eur, billing_period, invoice_number_prefix, invoice_number_digits,
    invoice_number_start, strasse, plz, ort, is_demo
  ) VALUES (
    eeg, org, 'RC999001', 'Netz Niederösterreich GmbH', 'Test-EEG Kostenvergleich', 'EEG', 'RC_L',
    12, 9, false, 0, 1, 0, 0,
    0, 'monthly', 'T', 5,
    1, 'Hauptplatz 1', '2700', 'Wiener Neustadt', true
  );

  INSERT INTO members (id, eeg_id, mitglieds_nr, name1, name2, email, strasse, plz, ort, business_role, status, beitritt_datum) VALUES
    ('cccc0000-0000-4000-8000-000000000101', eeg, 'T01', 'Anna',      'Bauer',         'anna@test.invalid',   'Lindenweg 3',    '2700', 'Wiener Neustadt', 'privat',      'ACTIVE', '2025-12-01'),
    ('cccc0000-0000-4000-8000-000000000102', eeg, 'T02', 'Familie',   'Gruber',        'gruber@test.invalid', 'Ahornweg 8',     '2700', 'Wiener Neustadt', 'privat',      'ACTIVE', '2025-12-01'),
    ('cccc0000-0000-4000-8000-000000000103', eeg, 'T03', 'Peter',     'Huber',         'huber@test.invalid',  'Sonnenstraße 2', '2721', 'Bad Fischau',     'privat',      'ACTIVE', '2025-12-01'),
    ('cccc0000-0000-4000-8000-000000000104', eeg, 'T04', 'Sabine',    'Wagner',        'wagner@test.invalid', 'Praterstraße 9', '1020', 'Wien',            'privat',      'ACTIVE', '2025-12-01'),
    ('cccc0000-0000-4000-8000-000000000105', eeg, 'T05', 'Bäckerei',  'Steiner GmbH',  'steiner@test.invalid','Marktgasse 4',   '2700', 'Wiener Neustadt', 'unternehmen', 'ACTIVE', '2025-12-01'),
    ('cccc0000-0000-4000-8000-000000000106', eeg, 'T06', 'Landwirt',  'Fuchs',         'fuchs@test.invalid',  'Feldweg 12',     '2722', 'Winzendorf',      'landwirt',    'ACTIVE', '2025-12-01'),
    ('cccc0000-0000-4000-8000-000000000107', eeg, 'T07', 'Karl',      'Neumann',       'neumann@test.invalid','Bahnstraße 6',   '2700', 'Wiener Neustadt', 'privat',      'ACTIVE', '2025-12-01');

  -- Zählpunkte: AT + 6-stellige Netzbetreiber-Nummer + 25 Stellen (33 Zeichen).
  INSERT INTO meter_points (id, eeg_id, member_id, zaehlpunkt, energierichtung, verteilungsmodell, zugeteilte_menge_pct, generation_type, status, registriert_seit) VALUES
    ('cccc0000-0000-4000-8000-000000000201', eeg, 'cccc0000-0000-4000-8000-000000000101', 'AT0020000000000000000000000100001', 'CONSUMPTION', 'DYNAMIC', 100, NULL, 'ACTIVATED', '2025-12-01'),
    ('cccc0000-0000-4000-8000-000000000202', eeg, 'cccc0000-0000-4000-8000-000000000102', 'AT0020000000000000000000000100002', 'CONSUMPTION', 'DYNAMIC', 100, NULL, 'ACTIVATED', '2025-12-01'),
    ('cccc0000-0000-4000-8000-000000000203', eeg, 'cccc0000-0000-4000-8000-000000000103', 'AT0020000000000000000000000100003', 'CONSUMPTION', 'DYNAMIC', 100, NULL, 'ACTIVATED', '2025-12-01'),
    ('cccc0000-0000-4000-8000-000000000204', eeg, 'cccc0000-0000-4000-8000-000000000103', 'AT0020000000000000000000000200003', 'GENERATION',  'DYNAMIC', 100, 'PV', 'ACTIVATED', '2025-12-01'),
    ('cccc0000-0000-4000-8000-000000000205', eeg, 'cccc0000-0000-4000-8000-000000000104', 'AT0010000000000000000000000100004', 'CONSUMPTION', 'DYNAMIC', 100, NULL, 'ACTIVATED', '2025-12-01'),
    ('cccc0000-0000-4000-8000-000000000206', eeg, 'cccc0000-0000-4000-8000-000000000105', 'AT0020000000000000000000000100005', 'CONSUMPTION', 'DYNAMIC', 100, NULL, 'ACTIVATED', '2025-12-01'),
    ('cccc0000-0000-4000-8000-000000000207', eeg, 'cccc0000-0000-4000-8000-000000000106', 'AT0020000000000000000000000200006', 'GENERATION',  'DYNAMIC', 100, 'PV', 'ACTIVATED', '2025-12-01'),
    ('cccc0000-0000-4000-8000-000000000208', eeg, 'cccc0000-0000-4000-8000-000000000107', 'AT9990000000000000000000000100007', 'CONSUMPTION', 'DYNAMIC', 100, NULL, 'ACTIVATED', '2025-12-01');

  -- Standardtarif 2026: Bezug 12 ct/kWh, Einspeisung 9 ct/kWh (Grenzen Wiener Mitternacht).
  INSERT INTO tariff_schedules (id, eeg_id, name, granularity, is_active, is_default)
  VALUES (tarif, eeg, 'Standard 2026', 'annual', true, true);
  INSERT INTO tariff_entries (schedule_id, valid_from, valid_until, energy_price, producer_price)
  VALUES (tarif, '2025-12-31 23:00+00', '2026-12-31 23:00+00', 12, 9);

  -- Viertelstundenwerte (kWh je 15 min). Verbrauch: Grundlast × Tagesprofil × Saison.
  -- Erzeugung: kWp × Sonnenbogen × Saison × Wetter des Tages (deterministisch).
  INSERT INTO energy_readings (meter_point_id, ts, wh_total, wh_self, wh_community, source, quality)
  SELECT mp, ts,
    round(CASE WHEN art = 'C' THEN
        grund * (0.7 + 0.5 * exp(-power(hf - 7.5, 2) / 2) + 0.8 * exp(-power(hf - 19, 2) / 4)
                     + CASE WHEN gewerbe THEN 1.2 * (hf BETWEEN 4 AND 14)::int ELSE 0 END)
              * (1 + 0.25 * cos(2 * pi() * (doy - 15) / 365))
      ELSE
        kwp * 0.25 * greatest(0, sin(pi() * (hf - (12.5 - tl / 2)) / tl))
            * (0.55 + 0.45 * sin(2 * pi() * (doy - 80) / 365) + 0.1)
            * (0.35 + 0.65 * abs(sin(doy * 12.9898)))
      END::numeric, 5),
    0, 0, 'xlsx', 'L0'
  FROM generate_series('2026-01-01 00:00 Europe/Vienna'::timestamptz,
                       '2026-11-30 23:45 Europe/Vienna'::timestamptz, '15 min') ts
  CROSS JOIN (VALUES
    ('cccc0000-0000-4000-8000-000000000201'::uuid, 'C', 0.075, 0, false),
    ('cccc0000-0000-4000-8000-000000000202'::uuid, 'C', 0.110, 0, false),
    ('cccc0000-0000-4000-8000-000000000203'::uuid, 'C', 0.060, 0, false),
    ('cccc0000-0000-4000-8000-000000000204'::uuid, 'G', 0,     8, false),
    ('cccc0000-0000-4000-8000-000000000205'::uuid, 'C', 0.060, 0, false),
    ('cccc0000-0000-4000-8000-000000000206'::uuid, 'C', 0.350, 0, true),
    ('cccc0000-0000-4000-8000-000000000207'::uuid, 'G', 0,    30, false),
    ('cccc0000-0000-4000-8000-000000000208'::uuid, 'C', 0.090, 0, false)
  ) v(mp, art, grund, kwp, gewerbe)
  CROSS JOIN LATERAL (SELECT
      extract(hour FROM ts AT TIME ZONE 'Europe/Vienna') + extract(minute FROM ts AT TIME ZONE 'Europe/Vienna') / 60.0 + 0.125 AS hf,
      extract(doy FROM ts AT TIME ZONE 'Europe/Vienna') AS doy) z
  CROSS JOIN LATERAL (SELECT 12 + 3.5 * sin(2 * pi() * (z.doy - 80) / 365) AS tl) d;

  -- Dynamische Aufteilung je Viertelstunde: Bezug bekommt Anteil min(1, G/C),
  -- Erzeugung gibt Anteil min(1, C/G) an die Gemeinschaft.
  UPDATE energy_readings r SET
    wh_self      = CASE WHEN mp.energierichtung = 'CONSUMPTION' AND s.c > 0 THEN round(r.wh_total * least(1, s.g / s.c), 5) ELSE 0 END,
    wh_community = CASE WHEN mp.energierichtung = 'GENERATION'  AND s.g > 0 THEN round(r.wh_total * least(1, s.c / s.g), 5) ELSE 0 END
  FROM meter_points mp,
       (SELECT r2.ts,
               sum(r2.wh_total) FILTER (WHERE m2.energierichtung = 'CONSUMPTION') AS c,
               sum(r2.wh_total) FILTER (WHERE m2.energierichtung = 'GENERATION')  AS g
          FROM energy_readings r2 JOIN meter_points m2 ON m2.id = r2.meter_point_id
         WHERE m2.eeg_id = eeg
         GROUP BY r2.ts) s
  WHERE mp.id = r.meter_point_id AND mp.eeg_id = eeg AND s.ts = r.ts;

  -- Referenzwerte Kostenvergleich ab 01.01.2026: nur Lieferant und Einspeisung
  -- (Beispielwerte). Netz und Abgaben kommen über „Übernehmen“ aus der Datenquelle.
  INSERT INTO kostenvergleich_tarife (eeg_id, gueltig_ab, quelle, plz, lieferant_name, produkt_name,
      lieferant_ct_kwh, lieferant_grund_eur_jahr, einspeise_ct_kwh, ust_pct)
  VALUES (eeg, '2026-01-01', 'manuell', '2700', 'Beispiel-Lieferant', 'Beispiel-Standardprodukt',
      14.5, 48, 6, 20);
END $$;

COMMIT;
