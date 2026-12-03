"use client";

// Netzebene und Tarifart je Zählpunkt für den Kostenvergleich (API: handler/kostenvergleich_netzgruppen.go).
// Leer = Vorgabe des Netzbereichs (Einstellungen › Kostenvergleich), sonst Netzebene 7.

import { useCallback, useEffect, useState } from "react";
import { zaehlpunktLabel } from "@/lib/zaehlpunkt-label";

interface Option { wert: string; label: string }
interface Auswahl { netzbereich: string; netzebene: number; tarifart: string }
interface ZP {
  meter_point_id: string; zaehlpunkt: string; anlagenname: string; energierichtung: string;
  netzebene: number | null; tarifart: string;
  netzbetreiber: string; netzbereich: string; netzbereich_label: string;
  vorgabe: Auswahl; wirksam: Auswahl; abweichend: boolean;
  netzebenen: number[]; tarifarten: Record<string, Option[]>;
}

export default function ZPNetzebenen({ eegId, memberId, onGeaendert }: { eegId: string; memberId: string; onGeaendert?: () => void }) {
  const url = `/api/eegs/${eegId}/members/${memberId}/kostenvergleich/zaehlpunkte`;
  const [zps, setZps] = useState<ZP[] | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const laden = useCallback(async () => {
    try {
      const res = await fetch(url, { cache: "no-store" });
      const j = await res.json();
      if (!res.ok) throw new Error(j.error || `Fehler ${res.status}`);
      setZps(j.zaehlpunkte);
    } catch (e) { setErr((e as Error).message); }
  }, [url]);
  useEffect(() => { laden(); }, [laden]);

  async function speichern(z: ZP, netzebene: number | null, tarifart: string) {
    setErr(null); setBusy(true);
    try {
      const res = await fetch(url, { method: "PUT", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ meter_point_id: z.meter_point_id, netzebene, tarifart }) });
      const j = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(res.status === 403 ? "Ändern können Administratoren." : j.error || `Fehler ${res.status}`);
      setZps(j.zaehlpunkte);
      onGeaendert?.();
    } catch (e) { setErr((e as Error).message); } finally { setBusy(false); }
  }

  if (!zps || zps.length === 0) return err ? <p className="text-sm text-red-600">{err}</p> : null;
  const sel = "rounded border border-slate-300 px-2 py-1 text-sm disabled:opacity-50";
  return (
    <div>
      <h3 className="text-sm font-semibold text-slate-900">Netzebene je Zählpunkt</h3>
      <p className="text-xs text-slate-500">
        Für die Netzentgelte im Kostenvergleich. Standard ist die Vorgabe des Netzbereichs (Haushalte: Netzebene 7).
        Bei Zählpunkten mit eigener Netzebene meldet Einstellungen › Kostenvergleich eigene Werte zum Übernehmen.
      </p>
      <div className="mt-2 overflow-x-auto">
        <table className="w-full min-w-[560px] text-sm">
          <thead><tr className="text-left text-xs text-slate-500"><th className="py-1">Zählpunkt</th><th>Netzbereich</th><th>Netzebene</th><th>Tarifart</th></tr></thead>
          <tbody className="divide-y divide-slate-100">
            {zps.map((z) => {
              const ebene = z.netzebene ?? z.vorgabe.netzebene;
              const arten = z.tarifarten[String(ebene)] ?? [];
              const ohne = !z.netzbereich;
              return (
                <tr key={z.meter_point_id}>
                  <td className="py-1 pr-2">
                    <span className="font-mono text-xs">{zaehlpunktLabel(z.zaehlpunkt, z.anlagenname)}</span>
                    <span className="block text-xs text-slate-500">{z.energierichtung === "GENERATION" ? "Einspeisung" : "Bezug"}</span>
                  </td>
                  <td className="pr-2">{ohne ? <span className="text-amber-700">unbekannt ({z.netzbetreiber || "keine Kennung"})</span> : z.netzbereich_label || z.netzbereich}</td>
                  <td className="pr-2">
                    <select className={sel} disabled={busy || ohne} value={z.netzebene ?? ""}
                      onChange={(e) => speichern(z, e.target.value === "" ? null : Number(e.target.value), "")}>
                      <option value="">Vorgabe (Netzebene {z.vorgabe.netzebene || 7})</option>
                      {[1, 2, 3, 4, 5, 6, 7].map((n) => (
                        <option key={n} value={n} disabled={z.netzebenen.length > 0 && !z.netzebenen.includes(n)}>Netzebene {n}</option>
                      ))}
                    </select>
                  </td>
                  <td>
                    <select className={sel} disabled={busy || ohne || arten.length === 0} value={z.tarifart}
                      onChange={(e) => speichern(z, z.netzebene, e.target.value)}>
                      <option value="">automatisch{z.wirksam.tarifart ? ` (${arten.find((o) => o.wert === z.wirksam.tarifart)?.label ?? z.wirksam.tarifart})` : ""}</option>
                      {arten.map((o) => <option key={o.wert} value={o.wert}>{o.label}</option>)}
                    </select>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      {err && <p className="mt-2 text-sm text-red-600">{err}</p>}
    </div>
  );
}
