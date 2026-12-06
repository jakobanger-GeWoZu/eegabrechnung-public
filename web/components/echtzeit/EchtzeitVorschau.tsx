"use client";

// Balken je Viertelstunde für die nächsten 48 Stunden: hell der mittlere Überschuss
// (nur zur Einordnung), kräftig der gesicherte Überschuss (90 %), dunkel der sehr
// sichere (99 %). Ein Defizit wird als 0 gezeigt.

import { frei, kw, tagName, uhrzeit, type EchtzeitPunkt } from "@/lib/echtzeit";

const W = 960;
const H = 220;
const L = 44;
const R = 8;
const T = 10;
const B = 34;

export default function EchtzeitVorschau({ punkte }: { punkte: EchtzeitPunkt[] }) {
  if (punkte.length === 0) return null;
  const max = Math.max(1, ...punkte.map((p) => Math.max(frei(p.mittel_kw), frei(p.gesichert_90_kw))));
  const schritt = max <= 2 ? 0.5 : max <= 5 ? 1 : max <= 12 ? 2 : max <= 30 ? 5 : max <= 60 ? 10 : 20;
  const oben = Math.ceil(max / schritt) * schritt;
  const bw = (W - L - R) / punkte.length;
  const y = (v: number) => T + (H - T - B) * (1 - v / oben);
  const linien: number[] = [];
  for (let v = 0; v <= oben + 1e-9; v += schritt) linien.push(v);
  const wien = (iso: string) => {
    const [h, m] = uhrzeit(iso).split(":").map(Number);
    return { h, m };
  };
  return (
    <div>
      <svg viewBox={`0 0 ${W} ${H}`} className="w-full h-auto" role="img" aria-label="Gesicherter Überschuss der nächsten 48 Stunden">
        {linien.map((v) => (
          <g key={v}>
            <line x1={L} x2={W - R} y1={y(v)} y2={y(v)} stroke="#e2e8f0" strokeWidth={1} />
            <text x={L - 6} y={y(v) + 4} textAnchor="end" fontSize={11} fill="#64748b">
              {v.toLocaleString("de-AT")}
            </text>
          </g>
        ))}
        {punkte.map((p, i) => {
          const x = L + i * bw;
          const { h, m } = wien(p.von);
          const mittel = frei(p.mittel_kw);
          const g90 = frei(p.gesichert_90_kw);
          const g99 = Math.min(frei(p.gesichert_99_kw), g90);
          return (
            <g key={p.von}>
              {m === 0 && h === 0 && <line x1={x} x2={x} y1={T} y2={H - B + 16} stroke="#94a3b8" strokeWidth={1} strokeDasharray="3 3" />}
              {m === 0 && h % 6 === 0 && (
                <text x={x} y={H - B + 14} textAnchor="middle" fontSize={11} fill="#64748b">
                  {String(h).padStart(2, "0")}:00
                </text>
              )}
              {m === 0 && h === 12 && (
                <text x={x} y={H - 4} textAnchor="middle" fontSize={11} fill="#334155" fontWeight={600}>
                  {tagName(p.von)}
                </text>
              )}
              {mittel > 0 && <rect x={x} y={y(mittel)} width={Math.max(bw - 0.6, 1)} height={y(0) - y(mittel)} fill="#bbf7d0" />}
              {g90 > 0 && <rect x={x} y={y(g90)} width={Math.max(bw - 0.6, 1)} height={y(0) - y(g90)} fill="#22c55e" />}
              {g99 > 0 && <rect x={x} y={y(g99)} width={Math.max(bw - 0.6, 1)} height={y(0) - y(g99)} fill="#15803d" />}
              <title>{`${tagName(p.von)} ${uhrzeit(p.von)} · gesichert ${kw(g90)} · sehr sicher ${kw(g99)} · im Mittel ${kw(mittel)}`}</title>
            </g>
          );
        })}
        <text x={4} y={T + 2} fontSize={11} fill="#64748b">kW</text>
      </svg>
      <div className="flex flex-wrap gap-x-5 gap-y-1 text-xs text-slate-600 mt-1">
        <span className="inline-flex items-center gap-1.5"><span className="inline-block w-3 h-3 rounded-sm" style={{ background: "#22c55e" }} /> gesichert (in 9 von 10 Fällen mindestens so viel)</span>
        <span className="inline-flex items-center gap-1.5"><span className="inline-block w-3 h-3 rounded-sm" style={{ background: "#15803d" }} /> sehr sicher (99 %)</span>
        <span className="inline-flex items-center gap-1.5"><span className="inline-block w-3 h-3 rounded-sm" style={{ background: "#bbf7d0" }} /> im Mittel erwartet, nicht gesichert</span>
      </div>
    </div>
  );
}
