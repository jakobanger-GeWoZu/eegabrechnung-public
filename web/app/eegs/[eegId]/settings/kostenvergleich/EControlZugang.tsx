"use client";

// Zugang zum E-Control-Tarifkalkulator der Organisation. Jeder Betreiber braucht einen
// eigenen Zugang (tarifkalkulator@e-control.at); die Zugangsdaten dürfen laut
// Nutzungsbedingungen nicht weitergegeben werden. Das Passwort wird verschlüsselt
// gespeichert und nie angezeigt.

import { useCallback, useEffect, useState } from "react";
import type { KVZugang } from "@/lib/kostenvergleich";

const inp = "mt-1 w-full rounded border border-slate-300 px-2 py-1 text-sm";

async function api(path: string, init?: RequestInit) {
  const res = await fetch(path, { cache: "no-store", ...init, headers: { "Content-Type": "application/json", ...(init?.headers || {}) } });
  const j = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(j.error || `Fehler ${res.status}`);
  return j;
}

export default function EControlZugang({ eegId, onGeaendert }: { eegId: string; onGeaendert: () => void }) {
  const base = `/api/eegs/${eegId}/kostenvergleich/econtrol-zugang`;
  const [z, setZ] = useState<KVZugang | null>(null);
  const [umgebung, setUmgebung] = useState<"test" | "produktiv">("test");
  const [benutzer, setBenutzer] = useState("");
  const [passwort, setPasswort] = useState("");
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);

  const uebernehmen = (v: KVZugang) => {
    setZ(v);
    if (v.quelle === "einstellungen") {
      setUmgebung(v.umgebung === "produktiv" ? "produktiv" : "test");
      setBenutzer(v.benutzer);
    }
  };
  const laden = useCallback(async () => {
    try { uebernehmen(await api(base)); } catch (e) { setErr((e as Error).message); }
  }, [base]);
  useEffect(() => { laden(); }, [laden]);

  async function speichern() {
    setErr(null); setMsg(null); setBusy(true);
    try {
      uebernehmen(await api(base, { method: "PUT", body: JSON.stringify({ umgebung, benutzer, passwort }) }));
      setPasswort("");
      setMsg("Zugang gespeichert.");
      onGeaendert();
    } catch (e) { setErr((e as Error).message); } finally { setBusy(false); }
  }
  async function entfernen() {
    if (!confirm("Den hier eingetragenen E-Control-Zugang entfernen?")) return;
    setErr(null); setMsg(null); setBusy(true);
    try {
      uebernehmen(await api(base, { method: "DELETE" }));
      setBenutzer(""); setPasswort("");
      setMsg("Zugang entfernt."); onGeaendert();
    } catch (e) { setErr((e as Error).message); } finally { setBusy(false); }
  }
  async function pruefen() {
    setErr(null); setMsg(null); setBusy(true);
    try {
      const r = await api(`${base}/pruefen`, { method: "POST", body: JSON.stringify({}) });
      setMsg(`Verbindung in Ordnung (${r.testumgebung ? "Testumgebung" : "Produktivumgebung"}). Netzbetreiber für PLZ ${r.plz}: ${(r.netzbetreiber as string[]).join(", ") || "keiner"}.`);
      onGeaendert();
    } catch (e) { setErr((e as Error).message); } finally { setBusy(false); }
  }

  return (
    <section className="rounded-xl border border-slate-200 bg-white p-6">
      <h2 className="text-base font-semibold text-slate-900">Zugang zum E-Control-Tarifkalkulator</h2>
      <p className="mt-1 text-xs text-slate-500">
        Gilt für alle EEGs dieser Organisation. Den Zugang beantragt jeder Betreiber selbst bei tarifkalkulator@e-control.at; er darf nicht
        weitergegeben werden. Zuerst gibt es nur die Testumgebung, den Produktivzugang erst nach Abnahme der Darstellung durch E-Control.
      </p>
      {z && (
        <p className="mt-3 text-sm text-slate-700">
          Status:{" "}
          {z.quelle === "einstellungen" && <strong>eingerichtet ({z.umgebung === "produktiv" ? "Produktiv" : "Test"}, Benutzer {z.benutzer})</strong>}
          {z.quelle === "server" && <strong>Zugang vom Server ({z.umgebung === "produktiv" ? "Produktiv" : "Test"}, Benutzer {z.benutzer})</strong>}
          {z.quelle === "" && <strong>nicht eingerichtet</strong>}
          {z.quelle === "server" && <span className="block text-xs text-slate-500">Eingetragen in der Server-Konfiguration. Ein Zugang hier hat Vorrang.</span>}
        </p>
      )}
      <div className="mt-4 grid gap-3 sm:grid-cols-3">
        <label className="text-sm text-slate-700">Umgebung
          <select className={inp} value={umgebung} onChange={(e) => setUmgebung(e.target.value as "test" | "produktiv")}>
            <option value="test">Test (api-dev.e-control.at)</option>
            <option value="produktiv">Produktiv (api.e-control.at)</option>
          </select>
        </label>
        <label className="text-sm text-slate-700">Benutzer
          <input className={inp} value={benutzer} onChange={(e) => setBenutzer(e.target.value)} autoComplete="off" maxLength={100} />
        </label>
        <label className="text-sm text-slate-700">Passwort
          <input className={inp} type="password" value={passwort} onChange={(e) => setPasswort(e.target.value)} autoComplete="new-password"
            placeholder={z?.quelle === "einstellungen" ? "unverändert lassen" : ""} maxLength={200} />
        </label>
      </div>
      {umgebung === "produktiv" && (
        <p className="mt-2 text-xs text-amber-700">Produktiv nur nach Abnahme durch E-Control und nie zum Testen oder Entwickeln verwenden (Nutzungsbedingungen).</p>
      )}
      <div className="mt-4 flex flex-wrap items-center gap-2">
        <button disabled={busy || !benutzer.trim()} onClick={speichern} className="rounded bg-blue-600 px-3 py-1.5 text-sm text-white hover:bg-blue-700 disabled:opacity-50">Speichern</button>
        <button disabled={busy || !z?.konfiguriert} onClick={pruefen} className="rounded border border-slate-300 px-3 py-1.5 text-sm hover:bg-slate-50 disabled:opacity-50">Verbindung prüfen</button>
        {z?.quelle === "einstellungen" && (
          <button disabled={busy} onClick={entfernen} className="rounded border border-red-200 px-3 py-1.5 text-sm text-red-700 hover:bg-red-50 disabled:opacity-50">Entfernen</button>
        )}
        {msg && <span className="text-sm text-green-700">{msg}</span>}
        {err && <span className="text-sm text-red-600">{err}</span>}
      </div>
    </section>
  );
}
