"use client";

// Einstellungen › Mitgliederportal › „Echtzeit und Steuersignal“: Schalter je EEG,
// Zustand der Prognose, Vorschau und die angemeldeten Geräte. Die Verwaltung sieht
// Zusagen und wann ein Gerät zuletzt da war, aber keine Verbräuche einzelner Mitglieder.
// Ohne ECHTZEIT_ENABLED an der API antwortet die Abfrage mit 404 und die Karte fehlt.

import { useCallback, useEffect, useState } from "react";
import EchtzeitVorschau from "@/components/echtzeit/EchtzeitVorschau";
import { kw, tagName, uhrzeit, vorWieLange, type EchtzeitUebersicht } from "@/lib/echtzeit";

const inputClass =
  "w-full px-3 py-2 border border-slate-300 rounded-lg text-slate-900 placeholder-slate-400 focus:outline-none focus:ring-2 focus:ring-blue-500 focus:border-transparent";

const zustandText: Record<string, { text: string; farbe: string }> = {
  "": { text: "Wird zum ersten Mal berechnet …", farbe: "bg-slate-100 text-slate-700" },
  ok: { text: "Prognose läuft", farbe: "bg-green-100 text-green-800" },
  zu_wenig_daten: { text: "Zu wenig Messwerte", farbe: "bg-amber-100 text-amber-800" },
  kein_standort: { text: "Standort fehlt", farbe: "bg-amber-100 text-amber-800" },
  fehler: { text: "Fehler", farbe: "bg-red-100 text-red-800" },
};

export default function EchtzeitEinstellungen({ eegId }: { eegId: string }) {
  const [daten, setDaten] = useState<EchtzeitUebersicht | null>(null);
  const [fehlt, setFehlt] = useState(false);
  const [lat, setLat] = useState("");
  const [lon, setLon] = useState("");
  const [arbeitet, setArbeitet] = useState(false);
  const [meldung, setMeldung] = useState<{ ok: boolean; text: string } | null>(null);
  const [sperren, setSperren] = useState<string | null>(null);

  const uebernehmen = useCallback((d: EchtzeitUebersicht, felder: boolean) => {
    setDaten(d);
    if (felder) {
      setLat(d.lat != null ? String(d.lat).replace(".", ",") : "");
      setLon(d.lon != null ? String(d.lon).replace(".", ",") : "");
    }
  }, []);

  const laden = useCallback(
    async (felder: boolean) => {
      const res = await fetch(`/api/eegs/${eegId}/echtzeit`, { cache: "no-store" }).catch(() => null);
      if (!res || res.status === 404) return setFehlt(true);
      if (res.ok) uebernehmen((await res.json()) as EchtzeitUebersicht, felder);
    },
    [eegId, uebernehmen],
  );

  useEffect(() => {
    laden(true);
    const t = setInterval(() => laden(false), 30_000);
    return () => clearInterval(t);
  }, [laden]);

  async function senden(url: string, method: string, body?: unknown, erfolg?: string) {
    setArbeitet(true);
    setMeldung(null);
    try {
      const res = await fetch(url, {
        method,
        headers: body ? { "Content-Type": "application/json" } : undefined,
        body: body ? JSON.stringify(body) : undefined,
      });
      const antwort = res.status === 204 ? null : await res.json().catch(() => null);
      if (!res.ok) throw new Error(antwort?.error || `Fehler ${res.status}`);
      if (antwort) uebernehmen(antwort as EchtzeitUebersicht, true);
      else await laden(false);
      if (erfolg) setMeldung({ ok: true, text: erfolg });
    } catch (err) {
      setMeldung({ ok: false, text: err instanceof Error ? err.message : "Fehlgeschlagen." });
    } finally {
      setArbeitet(false);
    }
  }

  function speichern(enabled: boolean) {
    const zahl = (s: string) => (s.trim() === "" ? null : Number(s.replace(",", ".")));
    const la = zahl(lat);
    const lo = zahl(lon);
    if ((la === null) !== (lo === null) || (la !== null && (Number.isNaN(la) || Number.isNaN(lo as number)))) {
      return setMeldung({ ok: false, text: "Breite und Länge bitte beide als Zahl angeben oder beide leer lassen." });
    }
    senden(`/api/eegs/${eegId}/echtzeit`, "PUT", { enabled, lat: la, lon: lo }, enabled ? "Gespeichert. Die Prognose wird im Hintergrund berechnet." : "Gespeichert.");
  }

  if (fehlt || !daten) return null;
  const z = zustandText[daten.zustand] ?? zustandText.fehler;
  const fenster = daten.zeitfenster.slice(0, 4);

  return (
    <div className="mt-8 max-w-4xl bg-white rounded-xl border border-slate-200 p-6">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 className="text-lg font-semibold text-slate-900">Echtzeit und Steuersignal</h2>
          <p className="text-sm text-slate-600 mt-1 max-w-2xl">
            Zeigt den Mitgliedern im Portal (Reiter „Jetzt“), wann in der Gemeinschaft gesichert Strom übrig ist, und gibt ein Signal an ihre Geräte.
            Der Überschuss wird der Reihe nach auf die angemeldeten Geräte verteilt. Die Summe der Zusagen ist nie größer als der gesicherte Überschuss.
          </p>
        </div>
        {daten.enabled && <span className={`px-2.5 py-1 rounded-md text-xs font-medium ${z.farbe}`}>{z.text}</span>}
      </div>

      <div className="mt-4 flex flex-wrap items-end gap-3">
        <div className="w-36">
          <label className="block text-sm font-medium text-slate-700 mb-1.5">Breite (optional)</label>
          <input className={inputClass} value={lat} onChange={(e) => setLat(e.target.value)} placeholder="z. B. 48,20" inputMode="decimal" />
        </div>
        <div className="w-36">
          <label className="block text-sm font-medium text-slate-700 mb-1.5">Länge (optional)</label>
          <input className={inputClass} value={lon} onChange={(e) => setLon(e.target.value)} placeholder="z. B. 15,63" inputMode="decimal" />
        </div>
        {daten.enabled ? (
          <>
            <button type="button" disabled={arbeitet} onClick={() => speichern(true)} className="px-4 py-2 bg-blue-700 text-white text-sm font-medium rounded-lg hover:bg-blue-800 disabled:opacity-50">Standort speichern</button>
            <button type="button" disabled={arbeitet} onClick={() => senden(`/api/eegs/${eegId}/echtzeit/berechnen`, "POST", undefined, "Neu berechnet.")} className="px-4 py-2 border border-slate-300 text-sm font-medium rounded-lg text-slate-700 hover:bg-slate-50 disabled:opacity-50">Jetzt neu berechnen</button>
            <button type="button" disabled={arbeitet} onClick={() => speichern(false)} className="px-4 py-2 text-sm font-medium text-red-700 hover:underline disabled:opacity-50">Ausschalten</button>
          </>
        ) : (
          <button type="button" disabled={arbeitet} onClick={() => speichern(true)} className="px-4 py-2 bg-blue-700 text-white text-sm font-medium rounded-lg hover:bg-blue-800 disabled:opacity-50">Einschalten</button>
        )}
      </div>
      <p className="text-xs text-slate-500 mt-2">
        Der Standort bestimmt die Wettervorhersage (Gemeindeebene reicht). Bleibt er leer, wird der Ort der EEG verwendet.
      </p>
      {meldung && <p className={`text-sm mt-2 ${meldung.ok ? "text-green-700" : "text-red-700"}`}>{meldung.text}</p>}

      {daten.enabled && (
        <>
          <p className="text-sm text-slate-600 mt-4">
            {daten.hinweis} {daten.berechnet_am && <>Zuletzt berechnet {vorWieLange(daten.berechnet_am)}.</>}
          </p>
          {daten.zustand === "ok" && (
            <div className="mt-4">
              <h3 className="text-sm font-semibold text-slate-900 mb-2">Gesicherter Überschuss der Gemeinschaft, nächste 48 Stunden</h3>
              <EchtzeitVorschau punkte={daten.vorschau} />
              {fenster.length > 0 && (
                <p className="text-sm text-slate-600 mt-2">
                  Nächste Zeitfenster:{" "}
                  {fenster.map((f, i) => (
                    <span key={f.von}>
                      {i > 0 && " · "}
                      {tagName(f.von)} {uhrzeit(f.von)}–{uhrzeit(f.bis)} ({kw(f.mittel_kw)})
                    </span>
                  ))}
                </p>
              )}
            </div>
          )}

          <h3 className="text-sm font-semibold text-slate-900 mt-6 mb-2">Angemeldete Geräte ({daten.geraete.length})</h3>
          {daten.geraete.length === 0 ? (
            <p className="text-sm text-slate-500">Noch kein Mitglied hat ein Gerät angelegt. Mitglieder machen das selbst im Portal, Reiter „Jetzt“.</p>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-sm">
                <thead>
                  <tr className="text-left text-xs text-slate-500 border-b border-slate-200">
                    <th className="py-2 pr-3 font-medium">Mitglied</th>
                    <th className="py-2 pr-3 font-medium">Gerät</th>
                    <th className="py-2 pr-3 font-medium">Leistung bis</th>
                    <th className="py-2 pr-3 font-medium">Zusage jetzt</th>
                    <th className="py-2 pr-3 font-medium">Signal abgerufen</th>
                    <th className="py-2 pr-3 font-medium">Live-Daten</th>
                    <th className="py-2" />
                  </tr>
                </thead>
                <tbody>
                  {daten.geraete.map((g) => (
                    <tr key={g.id} className="border-b border-slate-100">
                      <td className="py-2 pr-3 text-slate-900">{g.mitglied || "–"}</td>
                      <td className="py-2 pr-3">{g.name}</td>
                      <td className="py-2 pr-3">{kw(g.wunsch_kw)}</td>
                      <td className="py-2 pr-3">{kw(g.signal?.frei_kw_90 ?? 0)}</td>
                      <td className="py-2 pr-3 text-slate-600">{vorWieLange(g.letzter_abruf)}</td>
                      <td className="py-2 pr-3 text-slate-600">{vorWieLange(g.letzte_meldung)}</td>
                      <td className="py-2 text-right whitespace-nowrap">
                        {sperren === g.id ? (
                          <>
                            <button className="text-xs text-red-700 font-medium mr-2" onClick={() => { setSperren(null); senden(`/api/eegs/${eegId}/echtzeit/geraete/${g.id}`, "DELETE", undefined, "Zugang gesperrt."); }}>Wirklich sperren</button>
                            <button className="text-xs text-slate-500" onClick={() => setSperren(null)}>Abbrechen</button>
                          </>
                        ) : (
                          <button className="text-xs text-slate-500 hover:text-red-700" onClick={() => setSperren(g.id)}>Zugang sperren</button>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </>
      )}
    </div>
  );
}
