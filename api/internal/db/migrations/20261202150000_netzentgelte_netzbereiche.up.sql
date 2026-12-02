-- Netzentgelte je Netzbereich (Kostenvergleich, Datenquelle „netzentgelte-at“).
--
-- Eine EEG kann Zählpunkte in mehreren Netzbereichen haben (BEG, P2P; bei EEG/GEA
-- meist einer). Den Netzbereich eines Zählpunkts liefert die Netzbetreiber-Kennung
-- aus der Zählpunktnummer (Stellen 1–8) über netzbetreiber.json der Datenquelle.

-- Zuordnung für Netzbetreiber, die die Datenquelle (noch) nicht kennt, je Organisation.
-- Hat Vorrang vor der Datenquelle.
CREATE TABLE IF NOT EXISTS netzbetreiber_netzbereich (
    organization_id uuid NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    netzbetreiber   text NOT NULL CHECK (netzbetreiber ~ '^AT[0-9]{6}$'),
    netzbereich     text NOT NULL CHECK (netzbereich <> '' AND length(netzbereich) <= 40),
    user_id         uuid REFERENCES users(id) ON DELETE SET NULL,
    am              timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, netzbetreiber)
);

-- Netzebene und Tarifart je weiterem Netzbereich der EEG. Der Hauptnetzbereich bleibt
-- in eegs.kostenvergleich_netzbereich/_netzebene/_netz_tarifart; seine übernommenen
-- Werte liegen in den allgemeinen Zeilen der Referenzwerte (netzbereich = '').
CREATE TABLE IF NOT EXISTS kostenvergleich_netz_auswahl (
    eeg_id      uuid NOT NULL REFERENCES eegs(id) ON DELETE CASCADE,
    netzbereich text NOT NULL CHECK (netzbereich <> '' AND length(netzbereich) <= 40),
    netzebene   integer NOT NULL DEFAULT 7 CHECK (netzebene BETWEEN 1 AND 7),
    tarifart    text NOT NULL DEFAULT '' CHECK (length(tarifart) <= 80),
    PRIMARY KEY (eeg_id, netzbereich)
);

-- Referenzwerte je Netzbereich ('' = alle Netzbereiche bzw. Hauptnetzbereich).
ALTER TABLE kostenvergleich_tarife ADD COLUMN IF NOT EXISTS netzbereich text NOT NULL DEFAULT '';
DROP INDEX IF EXISTS kostenvergleich_tarife_uidx;
CREATE UNIQUE INDEX IF NOT EXISTS kostenvergleich_tarife_uidx
    ON kostenvergleich_tarife (eeg_id, netzbetreiber, netzbereich, gueltig_ab);
