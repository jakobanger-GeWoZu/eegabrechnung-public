"use client";

// Kostenvergleich für die ganze EEG: Summe aller Mitglieder und Schwankungsbreite.
// Wird erst auf Klick gerechnet (ein Probelauf der Abrechnung je Monat).

import { useCallback, useState } from "react";
import Link from "next/link";
import { QuellenAngaben, SpanneAnzeige } from "@/components/kostenvergleich-ansicht";
import { VARIANTE_KURZ, eur, kwh, type KVGesamt } from "@/lib/kostenvergleich";

const MARKT = ["landesversorger", "durchschnitt", "guenstigster"];

export default function KostenvergleichGesamt({ eegId }: { eegId: string }) {
  const jetzt = new Date().getFullYear();
  const jahre = Array.from({ length: 6 }, (_, i) => jetzt - i);
  const [jahr, setJahr] = useState(jetzt);
  const [data, setData] = useState<KVGesamt | null>(null);
  const [laedt, setLaedt] = useState(false);
  const [fehler, setFehler] = useState<string | null>(null);

  // Große EEGs rechnen länger, als eine Anfrage dauern darf: Die API rechnet dann im
  // Hintergrund weiter (202) und wir fragen alle 3 Sekunden nach. neu = Zwischenspeicher übergehen.
  const laden = useCallback(async (j: number, neu = false) => {
    setLaedt(true);
    setFehler(null);
    try {
      let url = `/api/eegs/${eegId}/kostenvergleich/gesamt?jahr=${j}${neu ? "&neu=1" : ""}`;
      for (let i = 0; ; i++) {
        const res = await fetch(url, { cache: "no-store" });
        const d = await res.json();
        if (res.status === 202 && i < 400) {
          url = `/api/eegs/${eegId}/kostenvergleich/gesamt?jahr=${j}`;
          await new Promise((r) => setTimeout(r, 3000));
          continue;
        }
        if (!res.ok) throw new Error(d.error || `Fehler ${res.status}`);
        setData(d);
        break;
      }
    } catch (e) {
      setFehler(e instanceof Error ? e.message : "Fehler beim Laden");
    } finally {
      setLaedt(false);
    }
  }, [eegId]);

  const s = data?.summe;
  const m = data?.summe_mengen;
  const spalten = data ? MARKT.filter((k) => data.varianten.some((v) => v.key === k)) : [];

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center gap-3 rounded-xl border border-slate-200 bg-white p-4">
        <label className="text-sm text-slate-700">Jahr{" "}
          <select className="ml-1 rounded border border-slate-300 px-2 py-1 text-sm" value={jahr}
            onChange={(e) => { const j = Number(e.target.value); setJahr(j); if (data) laden(j); }}>
            {jahre.map((j) => <option key={j} value={j}>{j}</option>)}
          </select>
        </label>
        <button onClick={() => laden(jahr, !!data)} disabled={laedt}
          className="rounded bg-blue-600 px-3 py-1.5 text-sm text-white hover:bg-blue-700 disabled:opacity-50">
          {laedt ? "Rechne… (kann bei vielen Mitgliedern eine Weile dauern)" : data ? "Neu berechnen" : "Berechnen"}
        </button>
        {fehler && <span className="text-sm text-red-600">{fehler}</span>}
        {data?.berechnet_am && !laedt && (
          <span className="text-xs text-slate-500">berechnet {new Date(data.berechnet_am).toLocaleString("de-AT", { dateStyle: "short", timeStyle: "short" })}</span>
        )}
      </div>

      {data && (
        <>
          {data.anzahl_gerechnet === 0 ? (
            <p className="rounded-lg bg-amber-50 px-4 py-3 text-sm text-amber-800">
              Für {data.jahr} gibt es noch keinen Monat mit Energiedaten und Referenzwerten. Referenzwerte unter{" "}
              <Link href={`/eegs/${eegId}/settings/kostenvergleich`} className="underline">Einstellungen › Kostenvergleich</Link>.
            </p>
          ) : (
            <section className="grid gap-4 sm:grid-cols-3">
              <div className="rounded-xl border border-emerald-200 bg-emerald-50 p-4">
                <div className="text-xs text-slate-600">Vorteil der Mitglieder {data.jahr}</div>
                <div className="mt-1 text-2xl font-semibold text-emerald-800">{eur(s!.vorteil_eur)}</div>
                <div className="mt-1 text-xs text-slate-600">{data.anzahl_gerechnet} Mitglieder gerechnet</div>
              </div>
              <div className="rounded-xl border border-slate-200 bg-white p-4">
                <div className="text-xs text-slate-600">Ersparnis beim Bezug</div>
                <div className="mt-1 text-xl font-semibold text-slate-900">{eur(s!.ersparnis_eur)}</div>
                <div className="mt-1 text-xs text-slate-600">{kwh(m!.eeg_bezug_kwh)} aus der EEG von {kwh(m!.verbrauch_kwh)}</div>
              </div>
              <div className="rounded-xl border border-slate-200 bg-white p-4">
                <div className="text-xs text-slate-600">Mehrerlös bei der Einspeisung</div>
                <div className="mt-1 text-xl font-semibold text-slate-900">{eur(s!.mehrerloes_eur)}</div>
                <div className="mt-1 text-xs text-slate-600">{kwh(m!.eeg_einspeisung_kwh)} an die EEG von {kwh(m!.erzeugung_kwh)}</div>
              </div>
            </section>
          )}

          <div className="rounded-xl border border-slate-200 bg-white p-6">
            <SpanneAnzeige varianten={data.varianten} spanne={data.spanne} wir quellen={data.quellen}
              verbraucher={(m?.verbrauch_kwh ?? 0) > 0} erzeuger={(m?.erzeugung_kwh ?? 0) > 0} />
          </div>

          {data.mitglieder.length > 0 && (
            <section className="overflow-x-auto rounded-xl border border-slate-200 bg-white">
              <table className="w-full text-sm">
                <thead className="bg-slate-50 text-left text-xs text-slate-500">
                  <tr>
                    <th className="px-4 py-2">Mitglied</th>
                    <th className="px-4 py-2 text-right">Vorteil wie gerechnet</th>
                    {spalten.map((k) => <th key={k} className="px-4 py-2 text-right">{VARIANTE_KURZ[k] ?? k}</th>)}
                  </tr>
                </thead>
                <tbody>
                  {data.mitglieder.map((mg) => (
                    <tr key={mg.member_id} className="border-t border-slate-100">
                      <td className="px-4 py-2">
                        <Link href={`/eegs/${eegId}/members/${mg.member_id}`} className="text-blue-700 hover:underline">{mg.name || "—"}</Link>
                        <span className="ml-2 text-xs text-slate-500">{mg.mitglieds_nr}{mg.erzeuger ? (mg.verbraucher ? " · Prosument" : " · Erzeuger") : ""}</span>
                      </td>
                      <td className="px-4 py-2 text-right">{mg.gerechnet ? eur(mg.vorteil_eur) : <span className="text-slate-400">keine Referenzwerte</span>}</td>
                      {spalten.map((k) => (
                        <td key={k} className="px-4 py-2 text-right">{mg.varianten[k] !== undefined ? eur(mg.varianten[k]) : "—"}</td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            </section>
          )}

          {data.hinweise.length > 0 && (
            <ul className="list-disc space-y-1 pl-5 text-xs text-slate-600">
              {data.hinweise.map((h) => <li key={h}>{h}</li>)}
            </ul>
          )}

          <footer className="space-y-2 border-t border-slate-200 pt-3 text-xs text-slate-500">
            <p>Schätzung, keine Rechnung. Beträge brutto inkl. Umsatzsteuer; EEG-Beträge aus einem Probelauf der Abrechnung je Monat.</p>
            <QuellenAngaben quellen={data.quellen} econtrol={data.datenquelle_econtrol} wir
              verbraucher={(m?.verbrauch_kwh ?? 0) > 0} erzeuger={(m?.erzeugung_kwh ?? 0) > 0} />
          </footer>
        </>
      )}
    </div>
  );
}
