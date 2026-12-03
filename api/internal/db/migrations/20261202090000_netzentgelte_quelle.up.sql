-- Netzentgelte aus der gemeinsamen Datenquelle „netzentgelte-at“ (Kostenvergleich).
--
-- netzentgelte_stand: zuletzt geladener Inhalt der Datenquelle (eine Zeile, id = 1).
--   fehler: letzter Abruffehler (leer = in Ordnung); daten bleibt dann der letzte gute Stand.
CREATE TABLE IF NOT EXISTS netzentgelte_stand (
    id           smallint PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    url          text NOT NULL DEFAULT '',
    version      text NOT NULL DEFAULT '',
    daten        jsonb,
    geladen_am   timestamptz,           -- letzter erfolgreicher Abruf
    versucht_am  timestamptz,           -- letzter Abrufversuch
    fehler       text NOT NULL DEFAULT ''
);

-- Auswahl je EEG: welche Netzentgelte gelten (Netzbereich, Netzebene, Tarifart = messart[|variante]).
ALTER TABLE eegs ADD COLUMN IF NOT EXISTS kostenvergleich_netzbereich text NOT NULL DEFAULT '';
ALTER TABLE eegs ADD COLUMN IF NOT EXISTS kostenvergleich_netzebene smallint NOT NULL DEFAULT 7;
ALTER TABLE eegs ADD COLUMN IF NOT EXISTS kostenvergleich_netz_tarifart text NOT NULL DEFAULT '';

-- Referenzwerte: EEG-Ermäßigung je Zeile (NULL = Regel aus den Einstellungen) und Herkunft der
-- Netzwerte (z. B. „netzentgelte-at 1a2b3c4d5e6f, Entwurf“), unabhängig von quelle.
ALTER TABLE kostenvergleich_tarife ADD COLUMN IF NOT EXISTS netz_reduktion_pct numeric(5,2);
ALTER TABLE kostenvergleich_tarife ADD COLUMN IF NOT EXISTS netz_quelle text NOT NULL DEFAULT '';
ALTER TABLE kostenvergleich_tarife DROP CONSTRAINT IF EXISTS kostenvergleich_tarife_quelle_chk;
ALTER TABLE kostenvergleich_tarife ADD CONSTRAINT kostenvergleich_tarife_quelle_chk
    CHECK (quelle IN ('econtrol', 'manuell', 'netzentgelte'));

-- Entscheidung der EEG zu einem Vorschlag. fingerprint ändert sich mit jedem Wert, Status
-- oder der Auswahl; dann erscheint der Vorschlag erneut.
-- entscheidung: uebernommen | eigene (eigene Werte eingetragen) | spaeter (bis spaeter_bis ausgeblendet)
CREATE TABLE IF NOT EXISTS kostenvergleich_netz_entscheidungen (
    eeg_id       uuid NOT NULL REFERENCES eegs(id) ON DELETE CASCADE,
    fingerprint  text NOT NULL,
    gueltig_ab   date NOT NULL,
    entscheidung text NOT NULL,
    spaeter_bis  date,
    user_id      uuid REFERENCES users(id) ON DELETE SET NULL,
    am           timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (eeg_id, fingerprint),
    CONSTRAINT kostenvergleich_netz_entscheidungen_chk CHECK (entscheidung IN ('uebernommen', 'eigene', 'spaeter'))
);
