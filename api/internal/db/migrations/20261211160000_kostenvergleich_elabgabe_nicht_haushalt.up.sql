-- Kostenvergleich: zweiter Satz der Elektrizitätsabgabe je Referenzwert-Zeile.
-- elektrizitaetsabgabe_ct_kwh ist der Satz für Haushalte (natürliche Personen),
-- elektrizitaetsabgabe_nicht_haushalt_ct_kwh der Satz für alle anderen (Unternehmen,
-- Vereine, Gemeinden …); 0 = es gilt für alle derselbe Satz. 2026 laut
-- Elektrizitätsabgabegesetz § 7 Abs. 16: 0,1 ct (Z 1, Haushalte) bzw. 0,82 ct (Z 2).
ALTER TABLE kostenvergleich_tarife
    ADD COLUMN IF NOT EXISTS elektrizitaetsabgabe_nicht_haushalt_ct_kwh numeric(10,4) NOT NULL DEFAULT 0;
