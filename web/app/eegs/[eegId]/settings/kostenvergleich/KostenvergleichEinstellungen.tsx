"use client";

import { useCallback, useEffect, useState } from "react";
import type { KVRegeln, KVTarif } from "@/lib/kostenvergleich";
import { ct, eur, quartale } from "@/lib/kostenvergleich";
import EControlZugang from "./EControlZugang";
import NetzentgelteHinweis, { type EigeneZiel, type NetzPaket } from "./NetzentgelteHinweis";

interface TarifZeile {
  id: string; netzbetreiber: string; netzbereich: string; netzebene: number; tarifart: string; gueltig_ab: string; quelle: "econtrol" | "manuell" | "netzentgelte"; plz: string;
  lieferant_name: string; produkt_name: string; tarif: KVTarif; abgerufen_am?: string;
  netz_reduktion_pct: number | null; netz_quelle: string;
}
interface Einstellungen {
  einstellungen: { portal_enabled: boolean; netz_reduktion_pct: number | null; elektrizitaetsabgabe_befreit: boolean | null; foerderbeitrag_befreit: boolean | null };
  abgeleitet: KVRegeln; wirksam: KVRegeln; gemeinschaft_typ: string; share_type: string;
  tarife: TarifZeile[];
  econtrol: { konfiguriert: boolean; testumgebung: boolean; quelle: string; abrufe: { monat: string; anzahl: number }[] };
}
interface Produkt { id: number; name: string; marke: string; ct_kwh: number; grund_eur_jahr: number; brutto_jahr_eur: number }
interface Vorschau {
  plz: string;
  netzbetreiber: { id: number; name: string; gridAreaId: number; brandHome: number }[];
  gewaehlt: { id: number; name: string };
  netz_abgaben: Record<string, number>;
  bezug_produkte: Produkt[]; einspeise_produkte: Produkt[];
  vorschlag_bezug_id: number; vorschlag_einspeisung_id: number; testumgebung: boolean;
  markt: { anzahl: number; min_name: string; min_marke: string; min_ct_kwh: number; min_grund_eur_jahr: number; avg_ct_kwh: number; avg_grund_eur_jahr: number };
  markt_einspeise_max_ct_kwh: number; markt_einspeise_avg_ct_kwh: number;
}

const LEER: KVTarif = {
  lieferant_ct_kwh: 0, lieferant_grund_eur_jahr: 0, netz_arbeit_ct_kwh: 0, netz_verlust_ct_kwh: 0, netz_fix_eur_jahr: 0,
  elektrizitaetsabgabe_ct_kwh: 0, foerderbeitrag_ct_kwh: 0, foerderpauschale_eur_jahr: 0, sonstige_abgaben_pct: 0, ust_pct: 20,
  einspeise_ct_kwh: 0,
};
const FELDER: { key: keyof KVTarif; label: string }[] = [
  { key: "netz_arbeit_ct_kwh", label: "Netznutzungsentgelt, Arbeitspreis (ct/kWh)" },
  { key: "netz_verlust_ct_kwh", label: "Netzverlustentgelt (ct/kWh)" },
  { key: "netz_fix_eur_jahr", label: "Netz fix: Grundpauschale + Messentgelt (€/Jahr)" },
  { key: "elektrizitaetsabgabe_ct_kwh", label: "Elektrizitätsabgabe (ct/kWh)" },
  { key: "foerderbeitrag_ct_kwh", label: "Erneuerbaren-Förderbeitrag (ct/kWh)" },
  { key: "foerderpauschale_eur_jahr", label: "Erneuerbaren-Förderpauschale (€/Jahr)" },
  { key: "weitere_abgaben_ct_kwh", label: "Weitere Abgaben (ct/kWh)" },
  { key: "weitere_abgaben_eur_jahr", label: "Weitere fixe Abgaben, z. B. Grundanteil Förderbeitrag (€/Jahr)" },
  { key: "sonstige_abgaben_pct", label: "Gebrauchsabgabe o. ä. (% auf Energie + Netz)" },
  { key: "ust_pct", label: "Umsatzsteuer (%)" },
  { key: "lieferant_ct_kwh", label: "Richtwert Lieferant: Energiepreis (ct/kWh)" },
  { key: "lieferant_grund_eur_jahr", label: "Richtwert Lieferant: Grundpreis (€/Jahr)" },
  { key: "einspeise_ct_kwh", label: "Richtwert Einspeisevergütung (ct/kWh)" },
  { key: "markt_min_ct_kwh", label: "Günstigstes Angebot: Energiepreis (ct/kWh, optional)" },
  { key: "markt_min_grund_eur_jahr", label: "Günstigstes Angebot: Grundpreis (€/Jahr, optional)" },
  { key: "markt_avg_ct_kwh", label: "Durchschnitt aller Angebote: Energiepreis (ct/kWh, optional)" },
  { key: "markt_avg_grund_eur_jahr", label: "Durchschnitt aller Angebote: Grundpreis (€/Jahr, optional)" },
  { key: "markt_einspeise_max_ct_kwh", label: "Höchste Einspeisevergütung am Markt (ct/kWh, optional)" },
  { key: "markt_einspeise_avg_ct_kwh", label: "Durchschnittliche Einspeisevergütung (ct/kWh, optional)" },
];

async function api(path: string, init?: RequestInit) {
  const res = await fetch(path, { cache: "no-store", ...init, headers: { "Content-Type": "application/json", ...(init?.headers || {}) } });
  if (res.status === 204) return null;
  const j = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(j.error || `Fehler ${res.status}`);
  return j;
}

const n = (s: string) => Number(s.replace(",", "."));
const inp = "mt-1 w-full rounded border border-slate-300 px-2 py-1 text-sm";

// Netzwerte einer Zeile stammen nur aus dem E-Control-Tarifkalkulator (Kontrollwert, kein Rechenwert).
function netzNurEC(z: { quelle: string; netz_quelle: string }) {
  return z.netz_quelle === "econtrol" || (z.quelle === "econtrol" && !z.netz_quelle);
}

export default function KostenvergleichEinstellungen({ eegId, plz, isAdmin }: { eegId: string; plz: string; isAdmin: boolean }) {
  const base = `/api/eegs/${eegId}/kostenvergleich`;
  const [d, setD] = useState<Einstellungen | null>(null);
  const [msg, setMsg] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);

  const laden = useCallback(async () => {
    try { setD(await api(`${base}/einstellungen`)); } catch (e) { setErr((e as Error).message); }
  }, [base]);
  useEffect(() => { laden(); }, [laden]);

  // Regeln
  const [red, setRed] = useState(""); const [elab, setElab] = useState(""); const [foer, setFoer] = useState(""); const [portal, setPortal] = useState(false);
  useEffect(() => {
    if (!d) return;
    const e = d.einstellungen;
    setPortal(e.portal_enabled);
    setRed(e.netz_reduktion_pct == null ? "" : String(e.netz_reduktion_pct));
    setElab(e.elektrizitaetsabgabe_befreit == null ? "" : String(e.elektrizitaetsabgabe_befreit));
    setFoer(e.foerderbeitrag_befreit == null ? "" : String(e.foerderbeitrag_befreit));
  }, [d]);

  async function regelnSpeichern() {
    setErr(null); setMsg(null);
    try {
      setD(await api(`${base}/einstellungen`, { method: "PUT", body: JSON.stringify({
        portal_enabled: portal,
        netz_reduktion_pct: red.trim() === "" ? null : n(red),
        elektrizitaetsabgabe_befreit: elab === "" ? null : elab === "true",
        foerderbeitrag_befreit: foer === "" ? null : foer === "true",
      }) }));
      setMsg("Einstellungen gespeichert.");
    } catch (e) { setErr((e as Error).message); }
  }

  // E-Control
  const heute = new Date();
  const [ecPlz, setEcPlz] = useState(plz);
  const [gid, setGid] = useState<number>(0);
  const [vs, setVs] = useState<Vorschau | null>(null);
  const [bezugId, setBezugId] = useState(0); const [einspId, setEinspId] = useState(0);
  const [ecAb, setEcAb] = useState(`${heute.getFullYear()}-01-01`);
  const [ecNb, setEcNb] = useState("");
  const [busy, setBusy] = useState(false);

  async function vorschau() {
    setErr(null); setMsg(null); setBusy(true);
    try {
      const v: Vorschau = await api(`${base}/econtrol?plz=${encodeURIComponent(ecPlz)}${gid ? `&grid_operator_id=${gid}` : ""}`);
      setVs(v); setGid(v.gewaehlt.id); setBezugId(v.vorschlag_bezug_id); setEinspId(v.vorschlag_einspeisung_id);
    } catch (e) { setErr((e as Error).message); } finally { setBusy(false); }
  }
  async function uebernehmen() {
    setErr(null); setMsg(null); setBusy(true);
    try {
      await api(`${base}/econtrol`, { method: "POST", body: JSON.stringify({
        plz: ecPlz, grid_operator_id: gid, gueltig_ab: ecAb, netzbetreiber: ecNb, bezug_produkt_id: bezugId, einspeise_produkt_id: einspId,
      }) });
      setMsg("Werte aus dem E-Control-Tarifkalkulator gespeichert."); setVs(null); await laden();
    } catch (e) { setErr((e as Error).message); } finally { setBusy(false); }
  }

  // Von Hand
  const [form, setForm] = useState<Record<string, string>>({});
  const [mAb, setMAb] = useState(`${heute.getFullYear()}-01-01`);
  const [mNb, setMNb] = useState(""); const [mLief, setMLief] = useState(""); const [mProd, setMProd] = useState("");
  const [mRed, setMRed] = useState("");
  // Netzbereich der Zeile ('' = allgemein bzw. Hauptnetzbereich); Auswahl aus der Datenquelle.
  const [mBereich, setMBereich] = useState("");
  const [mEbene, setMEbene] = useState(0); // 0 = Vorgabe des Netzbereichs
  const [mArt, setMArt] = useState("");
  const [bereiche, setBereiche] = useState<{ wert: string; label: string }[]>([]);
  // Aus einem Vorschlag der Datenquelle vorbefüllt („Eigene Werte eintragen“).
  const [mVorschlag, setMVorschlag] = useState<{ fingerprint: string; gueltig_ab: string } | null>(null);
  const [netzNeu, setNetzNeu] = useState(0);
  function vorbefuellen(t: KVTarif, ab: string, nb: string, lief: string, prod: string, red: number | null) {
    const f: Record<string, string> = {};
    for (const x of FELDER) f[x.key] = String((t as unknown as Record<string, number>)[x.key] ?? 0).replace(".", ",");
    setForm(f); setMAb(ab); setMNb(nb); setMLief(lief); setMProd(prod);
    setMRed(red == null ? "" : String(red).replace(".", ","));
    document.getElementById("referenzwerte-von-hand")?.scrollIntoView({ behavior: "smooth" });
  }
  function bearbeiten(z: TarifZeile) {
    setMVorschlag(null);
    setMBereich(z.netzbereich || ""); setMEbene(z.netzebene || 0); setMArt(z.tarifart || "");
    vorbefuellen(z.tarif, z.gueltig_ab, z.netzbetreiber, z.lieferant_name, z.produkt_name, z.netz_reduktion_pct);
  }
  function eigeneWerte(p: NetzPaket, ziel: EigeneZiel) {
    setMBereich(ziel.netzbereich); setMEbene(ziel.netzebene); setMArt(ziel.tarifart);
    setMVorschlag({ fingerprint: p.fingerprint, gueltig_ab: p.gueltig_ab });
    vorbefuellen(p.vorlage, p.gueltig_ab, "", p.vorlage_lieferant_name, p.vorlage_produkt_name, p.vorlage_netz_reduktion_pct);
  }
  async function manuellSpeichern() {
    setErr(null); setMsg(null);
    const tarif: Record<string, number> = { ...(LEER as unknown as Record<string, number>) };
    for (const x of FELDER) {
      const v = (form[x.key] ?? "").trim();
      if (v !== "") {
        const z = n(v);
        if (!Number.isFinite(z)) { setErr(`Keine Zahl: ${x.label}`); return; }
        tarif[x.key] = z;
      }
    }
    let red: number | null = null;
    if (mRed.trim() !== "") {
      red = n(mRed);
      if (!Number.isFinite(red) || red < 0 || red > 100) { setErr("Ermäßigung muss zwischen 0 und 100 % liegen."); return; }
    }
    if (mNb.trim() !== "" && mBereich !== "") { setErr("Entweder Netzbetreiber oder Netzbereich angeben, nicht beides."); return; }
    try {
      await api(`${base}/tarife`, { method: "POST", body: JSON.stringify({
        gueltig_ab: mAb, netzbetreiber: mNb, netzbereich: mBereich, netzebene: mBereich ? mEbene : 0, tarifart: mBereich && mEbene ? mArt : "", lieferant_name: mLief, produkt_name: mProd, tarif, netz_reduktion_pct: red,
        netzentgelte_fingerprint: mVorschlag?.fingerprint ?? "",
      }) });
      setMsg("Referenzwerte gespeichert."); setForm({}); setMRed(""); setMBereich(""); setMEbene(0); setMArt(""); setMVorschlag(null); setNetzNeu((x) => x + 1); await laden();
    } catch (e) { setErr((e as Error).message); }
  }
  async function loeschen(id: string) {
    if (!confirm("Diese Referenzwerte löschen?")) return;
    try { await api(`${base}/tarife/${id}`, { method: "DELETE" }); setNetzNeu((x) => x + 1); await laden(); } catch (e) { setErr((e as Error).message); }
  }

  if (!d) return <p className="text-sm text-slate-500">{err ?? "Lade…"}</p>;
  const ab = d.abgeleitet;
  const card = "rounded-xl border border-slate-200 bg-white p-6";

  return (
    <div className="space-y-6">
      {(msg || err) && <p className={`text-sm ${err ? "text-red-600" : "text-green-700"}`}>{err ?? msg}</p>}

      <NetzentgelteHinweis eegId={eegId} isAdmin={isAdmin} neuLaden={netzNeu} onGeaendert={laden} onEigeneWerte={eigeneWerte} onNetzbereiche={setBereiche} />

      <section className={card}>
        <h2 className="text-base font-semibold text-slate-900">Mitgliederportal und Regeln für den EEG-Anteil</h2>
        <label className="mt-4 flex items-start gap-2 text-sm text-slate-800">
          <input type="checkbox" checked={portal} onChange={(e) => setPortal(e.target.checked)} disabled={!isAdmin} className="mt-1" />
          <span>
            Tab „Kosten“ im Mitgliederportal anzeigen
            <span className="block text-xs text-amber-700">
              Erst einschalten, wenn E-Control die Darstellung abgenommen hat (Nutzungsbedingungen 3.1.6), sofern Werte aus dem Tarifkalkulator verwendet werden.
            </span>
          </span>
        </label>
        <div className="mt-4 grid gap-4 sm:grid-cols-3">
          <label className="text-sm text-slate-700">Ermäßigung Netz-Arbeitspreis für EEG-Strom (%)
            <input className={inp} value={red} onChange={(e) => setRed(e.target.value)} placeholder={`automatisch: ${ab.netz_reduktion_pct}`} disabled={!isAdmin} />
          </label>
          <label className="text-sm text-slate-700">Elektrizitätsabgabe für EEG-Strom
            <select className={inp} value={elab} onChange={(e) => setElab(e.target.value)} disabled={!isAdmin}>
              <option value="">automatisch ({ab.elektrizitaetsabgabe_befreit ? "entfällt" : "fällt an"})</option>
              <option value="true">entfällt</option><option value="false">fällt an</option>
            </select>
          </label>
          <label className="text-sm text-slate-700">Erneuerbaren-Förderbeitrag für EEG-Strom
            <select className={inp} value={foer} onChange={(e) => setFoer(e.target.value)} disabled={!isAdmin}>
              <option value="">automatisch ({ab.foerderbeitrag_befreit ? "entfällt" : "fällt an"})</option>
              <option value="true">entfällt</option><option value="false">fällt an</option>
            </select>
          </label>
        </div>
        <p className="mt-2 text-xs text-slate-500">
          Automatisch aus Gemeinschaftstyp {d.gemeinschaft_typ} und ECType {d.share_type}: EEG lokal (RC_L) 57 %, regional (RC_R) 28 %, andere Typen 0 %.
          Elektrizitätsabgabe entfällt bei EEG und GEA, nicht bei BEG. Hat eine Zeile der Referenzwerte eine eigene Ermäßigung
          (z. B. aus einer neuen Verordnung), gilt diese ab ihrem Datum.
        </p>
        {isAdmin && <button onClick={regelnSpeichern} className="mt-4 rounded bg-blue-600 px-3 py-1.5 text-sm text-white hover:bg-blue-700">Speichern</button>}
      </section>

      {isAdmin && <EControlZugang eegId={eegId} onGeaendert={laden} />}

      <section className={card}>
        <h2 className="text-base font-semibold text-slate-900">Werte aus dem E-Control-Tarifkalkulator</h2>
        {!d.econtrol.konfiguriert ? (
          <p className="mt-2 text-sm text-slate-600">Noch kein Zugang eingerichtet (siehe oben). Bis dahin Werte unten von Hand eintragen.</p>
        ) : (
          <>
            {d.econtrol.testumgebung && (
              <p className="mt-2 rounded bg-amber-50 px-3 py-2 text-sm text-amber-800">Testumgebung (api-dev): E-Control sagt nicht zu, dass die Daten dort aktuell und vollständig sind. Vor dem Übernehmen mit dem öffentlichen Tarifkalkulator vergleichen.</p>
            )}
            <div className="mt-4 flex flex-wrap items-end gap-3">
              <label className="text-sm text-slate-700">PLZ<input className={inp + " w-24"} value={ecPlz} onChange={(e) => setEcPlz(e.target.value)} maxLength={4} /></label>
              {vs && vs.netzbetreiber.length > 1 && (
                <label className="text-sm text-slate-700">Netzbetreiber
                  <select className={inp} value={gid} onChange={(e) => setGid(Number(e.target.value))}>
                    {vs.netzbetreiber.map((g) => <option key={g.id} value={g.id}>{g.name}</option>)}
                  </select>
                </label>
              )}
              <button disabled={busy || !isAdmin} onClick={vorschau} className="rounded border border-slate-300 px-3 py-1.5 text-sm hover:bg-slate-50 disabled:opacity-50">{busy ? "Frage ab…" : "Werte abfragen"}</button>
            </div>
            {vs && (
              <div className="mt-4 space-y-4 text-sm">
                <p className="text-slate-700">Netzgebiet: <strong>{vs.gewaehlt.name}</strong></p>
                <p className="text-xs text-slate-500">Übernommen werden Lieferant, Einspeisung und Marktwerte. Netzentgelte und Abgaben unten sind nur ein Kontrollwert (Netzebene 7, heute): Gerechnet wird mit den Netzentgelten aus der Datenquelle (oben) oder von Hand; nur wenn es davon noch keine gibt, behelfsweise mit diesen.</p>
                <table className="w-full text-sm">
                  <tbody className="divide-y divide-slate-100">
                    <tr><td className="py-1">Netznutzungsentgelt, Arbeitspreis</td><td className="text-right">{ct(vs.netz_abgaben.netz_arbeit_ct_kwh)}</td></tr>
                    <tr><td className="py-1">Netzverlustentgelt</td><td className="text-right">{ct(vs.netz_abgaben.netz_verlust_ct_kwh)}</td></tr>
                    <tr><td className="py-1">Grundpauschale + Messentgelt</td><td className="text-right">{eur(vs.netz_abgaben.netz_fix_eur_jahr)}/Jahr</td></tr>
                    <tr><td className="py-1">Elektrizitätsabgabe</td><td className="text-right">{ct(vs.netz_abgaben.elektrizitaetsabgabe_ct_kwh)}</td></tr>
                    <tr><td className="py-1">Erneuerbaren-Förderbeitrag</td><td className="text-right">{ct(vs.netz_abgaben.foerderbeitrag_ct_kwh)}</td></tr>
                    <tr><td className="py-1">Erneuerbaren-Förderpauschale</td><td className="text-right">{eur(vs.netz_abgaben.foerderpauschale_eur_jahr)}/Jahr</td></tr>
                    {(vs.netz_abgaben.weitere_abgaben_ct_kwh || vs.netz_abgaben.weitere_abgaben_eur_jahr) ? (
                      <tr><td className="py-1">Weitere Abgaben</td><td className="text-right">{ct(vs.netz_abgaben.weitere_abgaben_ct_kwh)} + {eur(vs.netz_abgaben.weitere_abgaben_eur_jahr)}/Jahr</td></tr>
                    ) : null}
                    {vs.markt.anzahl > 0 && <>
                      <tr><td className="py-1">Günstigstes Angebot im Netzgebiet ({vs.markt.min_marke}: {vs.markt.min_name})</td><td className="text-right">{ct(vs.markt.min_ct_kwh)} + {eur(vs.markt.min_grund_eur_jahr)}/Jahr</td></tr>
                      <tr><td className="py-1">Durchschnitt aller {vs.markt.anzahl} Angebote mit festem Preis</td><td className="text-right">{ct(vs.markt.avg_ct_kwh)} + {eur(vs.markt.avg_grund_eur_jahr)}/Jahr</td></tr>
                    </>}
                    {vs.markt_einspeise_max_ct_kwh > 0 && (
                      <tr><td className="py-1">Einspeisung am Markt: höchste / durchschnittliche Vergütung</td><td className="text-right">{ct(vs.markt_einspeise_max_ct_kwh)} / {ct(vs.markt_einspeise_avg_ct_kwh)}</td></tr>
                    )}
                    <tr className="text-slate-500"><td className="py-1">Netz + Abgaben brutto bei {vs.netz_abgaben.verbrauch_kwh} kWh laut Tarifkalkulator</td><td className="text-right">{eur(vs.netz_abgaben.brutto_jahr_eur)}/Jahr</td></tr>
                  </tbody>
                </table>
                <label className="block text-slate-700">Richtwert Lieferant (örtlicher Landesversorger)
                  <select className={inp} value={bezugId} onChange={(e) => setBezugId(Number(e.target.value))}>
                    {vs.bezug_produkte.length === 0 && <option value={0}>kein berechenbares Produkt gefunden</option>}
                    {vs.bezug_produkte.map((p) => <option key={p.id} value={p.id}>{p.marke}: {p.name} – {ct(p.ct_kwh)}, Grundpreis {eur(p.grund_eur_jahr)} (netto)</option>)}
                  </select>
                </label>
                <label className="block text-slate-700">Richtwert Einspeisung (örtlicher Landesversorger)
                  <select className={inp} value={einspId} onChange={(e) => setEinspId(Number(e.target.value))}>
                    {vs.einspeise_produkte.length === 0 && <option value={0}>kein berechenbares Produkt gefunden</option>}
                    {vs.einspeise_produkte.map((p) => <option key={p.id} value={p.id}>{p.marke}: {p.name} – {ct(p.ct_kwh)}</option>)}
                  </select>
                </label>
                <div className="flex flex-wrap items-end gap-3">
                  <label className="text-slate-700">Gültig ab<input type="date" className={inp} value={ecAb} onChange={(e) => setEcAb(e.target.value)} /></label>
                  <label className="text-slate-700">Nur für Netzbetreiber (optional, z. B. AT008100)<input className={inp} value={ecNb} onChange={(e) => setEcNb(e.target.value)} maxLength={8} /></label>
                  <button disabled={busy} onClick={uebernehmen} className="rounded bg-blue-600 px-3 py-1.5 text-white hover:bg-blue-700 disabled:opacity-50">Übernehmen</button>
                </div>
                <p className="text-xs text-slate-500">Datenquelle: E-Control Tarifkalkulator. Die Schnittstelle kennt kein „Standardprodukt“; vorgeschlagen wird das günstigste Bezugsprodukt bzw. die höchste Einspeisevergütung der Marke des örtlichen Versorgers.</p>
              </div>
            )}
          </>
        )}
        {d.econtrol.abrufe.length > 0 && (
          <div className="mt-4">
            <h3 className="text-sm font-semibold text-slate-800">Abrufe je Quartal (Meldung an E-Control)</h3>
            <table className="mt-1 text-sm">
              <tbody>
                {quartale(d.econtrol.abrufe).map((q) => (
                  <tr key={q.quartal}><td className="pr-6 py-0.5">{q.quartal}</td><td className="text-right">{q.anzahl}</td></tr>
                ))}
              </tbody>
            </table>
            <p className="mt-1 text-xs text-slate-500">Alle Abrufe dieser Organisation (alle EEGs), gezählt je Aufruf der Schnittstelle.</p>
          </div>
        )}
      </section>

      <section className={card}>
        <h2 className="text-base font-semibold text-slate-900">Gespeicherte Referenzwerte</h2>
        {d.tarife.length === 0 ? <p className="mt-2 text-sm text-slate-600">Noch keine. Ohne Referenzwerte rechnet der Vergleich nicht.</p> : (
          <div className="mt-3 overflow-x-auto">
            <table className="w-full min-w-[640px] text-sm">
              <thead><tr className="text-left text-xs text-slate-500"><th className="py-1">Gültig ab</th><th>Gilt für</th><th>Quelle</th><th className="text-right">Netz Arbeit</th><th className="text-right">Ermäßigung</th><th className="text-right">Lieferant</th><th className="text-right">Einspeisung</th><th className="text-right">Markt (günstigst / Ø)</th><th /></tr></thead>
              <tbody className="divide-y divide-slate-100">
                {d.tarife.map((z) => (
                  <tr key={z.id}>
                    <td className="py-1">{z.gueltig_ab}</td>
                    <td>
                      {z.netzbetreiber ? `Netzbetreiber ${z.netzbetreiber}` : z.netzbereich ? `Netzbereich ${bereiche.find((o) => o.wert === z.netzbereich)?.label ?? z.netzbereich}` : "alle"}
                      {z.netzebene > 0 && <span className="block text-xs text-slate-500">nur Netzebene {z.netzebene}{z.tarifart ? `, ${z.tarifart.replace(/_/g, " ").replace("|", ", ")}` : ""}</span>}
                    </td>
                    <td title={z.netz_quelle || undefined}>
                      {z.quelle === "econtrol" ? `E-Control${z.plz ? ` (PLZ ${z.plz})` : ""}` : z.quelle === "netzentgelte" ? "Datenquelle Netzentgelte" : "von Hand"}
                      {netzNurEC(z)
                        ? <span className="block text-xs text-amber-700">Netz: nur Kontrollwert</span>
                        : z.netz_quelle && z.quelle !== "netzentgelte" && <span className="block text-xs text-slate-500">Netz: {z.netz_quelle === "manuell" ? "von Hand" : "Datenquelle"}</span>}
                    </td>
                    <td className={`text-right ${netzNurEC(z) ? "text-slate-400" : ""}`} title={netzNurEC(z) ? "Wert aus dem Tarifkalkulator; gerechnet wird mit den Netzentgelten aus der Datenquelle bzw. von Hand" : undefined}>{ct(z.tarif.netz_arbeit_ct_kwh)}</td>
                    <td className="text-right">{z.netz_reduktion_pct == null ? <span className="text-slate-400">Regel</span> : `${String(z.netz_reduktion_pct).replace(".", ",")} %`}</td>
                    <td className="text-right" title={`${z.lieferant_name} ${z.produkt_name}`}>{ct(z.tarif.lieferant_ct_kwh)}</td>
                    <td className="text-right">{ct(z.tarif.einspeise_ct_kwh)}</td>
                    <td className="text-right">{z.tarif.markt_min_ct_kwh ? `${ct(z.tarif.markt_min_ct_kwh)} / ${ct(z.tarif.markt_avg_ct_kwh ?? 0)}` : "–"}</td>
                    <td className="whitespace-nowrap text-right">
                      {isAdmin && <>
                        <button onClick={() => bearbeiten(z)} className="text-blue-600 hover:underline">als Vorlage</button>{" · "}
                        <button onClick={() => loeschen(z.id)} className="text-red-600 hover:underline">löschen</button>
                      </>}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      {isAdmin && (
        <section id="referenzwerte-von-hand" className={card}>
          <h2 className="text-base font-semibold text-slate-900">Referenzwerte von Hand</h2>
          <p className="mt-1 text-xs text-slate-500">Alle Werte netto. Gleiche Kombination aus „gültig ab“, Netzbetreiber, Netzbereich und Netzebene überschreibt die bestehende Zeile.</p>
          {mVorschlag && (
            <p className="mt-2 rounded bg-blue-50 px-3 py-2 text-sm text-blue-800">
              Vorbefüllt mit den neuen Netzentgelten ab {mVorschlag.gueltig_ab}. Werte prüfen, anpassen und speichern; die Meldung gilt dann als erledigt.{" "}
              <button onClick={() => { setMVorschlag(null); setForm({}); setMRed(""); setMBereich(""); setMEbene(0); setMArt(""); }} className="underline">Verwerfen</button>
            </p>
          )}
          <div className="mt-4 grid gap-3 sm:grid-cols-2">
            <label className="text-sm text-slate-700">Gültig ab<input type="date" className={inp} value={mAb} onChange={(e) => setMAb(e.target.value)} /></label>
            <label className="text-sm text-slate-700">Nur für Netzbereich (optional)
              <select className={inp} value={mBereich} onChange={(e) => setMBereich(e.target.value)}>
                <option value="">alle bzw. Hauptnetzbereich</option>
                {bereiche.map((o) => <option key={o.wert} value={o.wert}>{o.label}</option>)}
                {mBereich && !bereiche.some((o) => o.wert === mBereich) && <option value={mBereich}>{mBereich}</option>}
              </select>
            </label>
            {mBereich && (
              <label className="text-sm text-slate-700">Nur für Zählpunkte mit Netzebene (optional)
                <select className={inp} value={mEbene} onChange={(e) => { setMEbene(Number(e.target.value)); setMArt(""); }}>
                  <option value={0}>Vorgabe des Netzbereichs</option>
                  {[1, 2, 3, 4, 5, 6, 7].map((n) => <option key={n} value={n}>Netzebene {n}</option>)}
                </select>
                {mEbene > 0 && mArt && <span className="mt-1 block text-xs text-slate-500">Tarifart: {mArt.replace(/_/g, " ").replace("|", ", ")}</span>}
              </label>
            )}
            <label className="text-sm text-slate-700">Nur für Netzbetreiber (optional, z. B. AT002000)<input className={inp} value={mNb} onChange={(e) => setMNb(e.target.value)} maxLength={8} /></label>
            <label className="text-sm text-slate-700">Richtwert: Lieferant<input className={inp} value={mLief} onChange={(e) => setMLief(e.target.value)} /></label>
            <label className="text-sm text-slate-700">Richtwert: Produkt<input className={inp} value={mProd} onChange={(e) => setMProd(e.target.value)} /></label>
            <label className="text-sm text-slate-700">EEG-Ermäßigung Netz-Arbeitspreis ab diesem Datum (%, optional)
              <input className={inp} inputMode="decimal" value={mRed} placeholder="leer = Regel oben" onChange={(e) => setMRed(e.target.value)} />
            </label>
            {FELDER.map((x) => (
              <label key={x.key} className="text-sm text-slate-700">{x.label}
                <input className={inp} inputMode="decimal" value={form[x.key] ?? ""} placeholder={x.key === "ust_pct" ? "20" : "0"}
                  onChange={(e) => setForm({ ...form, [x.key]: e.target.value })} />
              </label>
            ))}
          </div>
          <button onClick={manuellSpeichern} className="mt-4 rounded bg-blue-600 px-3 py-1.5 text-sm text-white hover:bg-blue-700">Speichern</button>
        </section>
      )}
    </div>
  );
}
