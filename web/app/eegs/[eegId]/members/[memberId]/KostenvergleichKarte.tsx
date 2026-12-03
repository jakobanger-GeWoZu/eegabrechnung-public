"use client";

// Karte „Kostenvergleich mit und ohne EEG“ auf der Mitgliedsseite (Verwaltung).
// Wird erst auf Klick geladen, weil die Berechnung je Monat einen Probelauf der
// Abrechnung macht.

import { useCallback, useState } from "react";
import Link from "next/link";
import KostenvergleichAnsicht from "@/components/kostenvergleich-ansicht";
import type { KVAntwort, KVVertrag } from "@/lib/kostenvergleich";
import ZPNetzebenen from "./ZPNetzebenen";

export default function KostenvergleichKarte({ eegId, memberId }: { eegId: string; memberId: string }) {
  const jetzt = new Date().getFullYear();
  const jahre = Array.from({ length: 6 }, (_, i) => jetzt - i);
  const [data, setData] = useState<KVAntwort | null>(null);
  const [laedt, setLaedt] = useState(false);
  const [fehler, setFehler] = useState<string | null>(null);

  const laden = useCallback(async (jahr: number) => {
    setLaedt(true);
    setFehler(null);
    try {
      const res = await fetch(`/api/eegs/${eegId}/members/${memberId}/kostenvergleich?jahr=${jahr}`, { cache: "no-store" });
      const j = await res.json();
      if (!res.ok) throw new Error(j.error || `Fehler ${res.status}`);
      setData(j);
    } catch (e) {
      setFehler(e instanceof Error ? e.message : "Fehler beim Laden");
    } finally {
      setLaedt(false);
    }
  }, [eegId, memberId]);

  async function vertrag(v: KVVertrag): Promise<string | null> {
    const res = await fetch(`/api/eegs/${eegId}/members/${memberId}/kostenvergleich/vertrag`, {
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
    <div className="bg-white rounded-xl border border-slate-200 overflow-hidden">
      <div className="px-6 py-4 border-b border-slate-200 flex items-center justify-between gap-3">
        <div>
          <h2 className="text-base font-semibold text-slate-900">Kostenvergleich mit und ohne EEG</h2>
          <p className="text-xs text-slate-500 mt-0.5">
            Was Lieferant, Netzbetreiber und EEG verrechnen sollten, und was es ohne EEG gekostet hätte. Referenzwerte unter{" "}
            <Link href={`/eegs/${eegId}/settings/kostenvergleich`} className="underline">Einstellungen › Kostenvergleich</Link>. Summe aller Mitglieder:{" "}
            <Link href={`/eegs/${eegId}/kostenvergleich`} className="underline">Ersparnis der Gemeinschaft</Link>.
          </p>
        </div>
        {!data && (
          <button onClick={() => laden(jetzt)} disabled={laedt}
            className="shrink-0 rounded bg-blue-600 px-3 py-1.5 text-sm text-white hover:bg-blue-700 disabled:opacity-50">
            {laedt ? "Rechne…" : "Berechnen"}
          </button>
        )}
      </div>
      <div className="px-6 py-4 border-b border-slate-100">
        <ZPNetzebenen eegId={eegId} memberId={memberId} onGeaendert={() => { if (data) laden(data.jahr); }} />
      </div>
      {(data || fehler) && (
        <div className="px-6 py-5">
          {fehler && <p className="mb-3 text-sm text-red-600">{fehler}</p>}
          {data && (
            <div className={laedt ? "opacity-50" : ""}>
              <KostenvergleichAnsicht data={data} jahre={jahre} onJahr={laden} onVertrag={vertrag} verwaltung />
            </div>
          )}
        </div>
      )}
    </div>
  );
}
