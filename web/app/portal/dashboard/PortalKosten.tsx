"use client";

// Tab „Kosten“: Kostenvergleich mit und ohne EEG für das eingeloggte Mitglied.
// Nur sichtbar, wenn die EEG den Tab eingeschaltet hat
// (eegs.kostenvergleich_portal_enabled). Daten werden erst beim Öffnen geladen,
// weil die Berechnung je Monat einen Probelauf der Abrechnung macht.

import { useCallback, useEffect, useState } from "react";
import KostenvergleichAnsicht from "@/components/kostenvergleich-ansicht";
import type { KVAntwort, KVVertrag } from "@/lib/kostenvergleich";

export default function PortalKosten() {
  const jetzt = new Date().getFullYear();
  const jahre = Array.from({ length: 4 }, (_, i) => jetzt - i);
  const [data, setData] = useState<KVAntwort | null>(null);
  const [laedt, setLaedt] = useState(true);
  const [fehler, setFehler] = useState<string | null>(null);

  const laden = useCallback(async (jahr: number) => {
    setLaedt(true);
    setFehler(null);
    try {
      const res = await fetch(`/api/portal/kostenvergleich?jahr=${jahr}`, { cache: "no-store" });
      const j = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(j.error || `Fehler ${res.status}`);
      setData(j);
    } catch (e) {
      setFehler(e instanceof Error ? e.message : "Fehler beim Laden");
    } finally {
      setLaedt(false);
    }
  }, []);

  useEffect(() => { laden(jetzt); }, [laden, jetzt]);

  async function vertrag(v: KVVertrag): Promise<string | null> {
    const res = await fetch(`/api/portal/kostenvergleich/vertrag`, {
      method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify(v),
    });
    if (!res.ok) {
      const j = await res.json().catch(() => ({}));
      return j.error || `Fehler ${res.status}`;
    }
    if (data) await laden(data.jahr);
    return null;
  }

  return (
    <div className="bg-white rounded-xl border border-slate-200 p-4 sm:p-6">
      <h2 className="text-base font-semibold text-slate-900">Was hätte mich Strom ohne Energiegemeinschaft gekostet?</h2>
      <p className="text-sm text-slate-500 mt-1 mb-5">
        Vergleich Ihrer Stromkosten mit und ohne EEG: was Lieferant, Netzbetreiber und Energiegemeinschaft verrechnen sollten.
        Die Werte sind eine Schätzung auf Basis Ihrer Messwerte.
      </p>
      {fehler && <p className="mb-3 text-sm text-red-600">{fehler}</p>}
      {!data && laedt && <p className="text-sm text-slate-500">Wird berechnet…</p>}
      {data && (
        <div className={laedt ? "opacity-50" : ""}>
          <KostenvergleichAnsicht data={data} jahre={jahre} onJahr={laden} onVertrag={vertrag} />
        </div>
      )}
    </div>
  );
}
