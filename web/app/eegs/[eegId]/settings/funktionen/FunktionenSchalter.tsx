"use client";

import { useState } from "react";
import { useRouter } from "next/navigation";
import { FESTE_FUNKTIONEN, FUNKTIONEN, type Funktion } from "@/lib/navigation";
import { FUNKTIONEN_GEAENDERT, type FunktionStatus } from "@/lib/funktionen";

export default function FunktionenSchalter({ eegId, start }: { eegId: string; start: FunktionStatus[] }) {
  const router = useRouter();
  const [stand, setStand] = useState<FunktionStatus[]>(start);
  const [laeuft, setLaeuft] = useState<string | null>(null);
  const [fehler, setFehler] = useState<string | null>(null);

  async function schalten(key: string, aktiv: boolean) {
    setLaeuft(key);
    setFehler(null);
    try {
      const res = await fetch(`/api/eegs/${eegId}/funktionen`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ key, aktiv }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        setFehler(data.error || `Speichern fehlgeschlagen (HTTP ${res.status}).`);
        return;
      }
      setStand(data.funktionen ?? stand);
      window.dispatchEvent(new Event(FUNKTIONEN_GEAENDERT));
      router.refresh();
    } catch {
      setFehler("Speichern fehlgeschlagen. Bitte erneut versuchen.");
    } finally {
      setLaeuft(null);
    }
  }

  const gruppen = Array.from(new Set(FUNKTIONEN.map((f) => f.gruppe)));

  return (
    <div className="max-w-2xl space-y-6">
      {fehler && (
        <div className="p-4 rounded-lg bg-red-50 border border-red-200 text-sm text-red-800">{fehler}</div>
      )}
      {gruppen.map((g) => (
        <div key={g} className="bg-white rounded-xl border border-slate-200 p-6">
          <h2 className="text-base font-semibold text-slate-900 mb-2">{g}</h2>
          <div className="divide-y divide-slate-100">
            {/* Schalter, die der Server nicht liefert (z. B. EDA-Portal, wenn der Abruf nicht installiert ist), fehlen. */}
            {FUNKTIONEN.filter((f) => f.gruppe === g && stand.some((x) => x.key === f.key)).map((f) => (
              <Zeile
                key={f.key}
                f={f}
                s={stand.find((x) => x.key === f.key)}
                laeuft={laeuft === f.key}
                onChange={(aktiv) => schalten(f.key, aktiv)}
              />
            ))}
            {FESTE_FUNKTIONEN.filter((h) => h.gruppe === g).map((h) => (
              <div key={h.label} className="flex items-start justify-between gap-4 py-3">
                <p className="text-sm text-slate-800">
                  <span className="font-medium">{h.label}</span>
                  <span className="block text-xs text-slate-500 mt-0.5">{h.beschreibung}</span>
                </p>
                <span className="flex-shrink-0 mt-0.5 px-2 py-0.5 rounded text-xs font-medium bg-slate-100 text-slate-600">{h.stand}</span>
              </div>
            ))}
          </div>
        </div>
      ))}
    </div>
  );
}

function Zeile({ f, s, laeuft, onChange }: {
  f: Funktion;
  s?: FunktionStatus;
  laeuft: boolean;
  onChange: (aktiv: boolean) => void;
}) {
  const aktiv = s?.aktiv ?? false;
  const gesperrt = s?.gesperrt ?? false;
  const id = `funktion-${f.key}`;
  return (
    <div className="flex items-start justify-between gap-4 py-3">
      <label htmlFor={id} className="text-sm text-slate-800">
        <span className="font-medium">{f.label}</span>
        <span className="block text-xs text-slate-500 mt-0.5">{f.beschreibung}</span>
        {gesperrt && s?.grund && <span className="block text-xs text-amber-700 mt-1">{s.grund}</span>}
      </label>
      <button
        id={id}
        type="button"
        role="switch"
        aria-checked={aktiv}
        disabled={gesperrt || laeuft}
        onClick={() => onChange(!aktiv)}
        className={`relative flex-shrink-0 mt-0.5 h-6 w-11 rounded-full transition-colors focus:outline-none focus:ring-2 focus:ring-blue-500 focus:ring-offset-2 disabled:opacity-50 disabled:cursor-not-allowed ${
          aktiv ? "bg-blue-700" : "bg-slate-300"
        }`}
      >
        <span
          className={`absolute top-0.5 left-0.5 h-5 w-5 rounded-full bg-white shadow transition-transform ${
            aktiv ? "translate-x-5" : ""
          }`}
        />
        <span className="sr-only">{aktiv ? "eingeschaltet" : "ausgeschaltet"}</span>
      </button>
    </div>
  );
}
