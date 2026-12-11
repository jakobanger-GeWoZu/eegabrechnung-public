"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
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
  portal_sperre?: string;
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
const NETZ_FELDER: { key: keyof KVTarif; label: string }[] = [
  { key: "netz_arbeit_ct_kwh", label: "Netznutzungsentgelt, Arbeitspreis (ct/kWh)" },
  { key: "netz_verlust_ct_kwh", label: "Netzverlustentgelt (ct/kWh)" },
  { key: "netz_fix_eur_jahr", label: "Netz fix: Grundpauschale + Messentgelt (€/Jahr)" },
  { key: "elektrizitaetsabgabe_ct_kwh", label: "Elektrizitätsabgabe, Haushalte bzw. für alle (ct/kWh)" },
  { key: "elektrizitaetsabgabe_nicht_haushalt_ct_kwh", label: "Elektrizitätsabgabe für Unternehmen, Vereine u. ä., falls anders (ct/kWh, leer = wie oben)" },
  { key: "foerderbeitrag_ct_kwh", label: "Erneuerbaren-Förderbeitrag (ct/kWh)" },
  { key: "foerderpauschale_eur_jahr", label: "Erneuerbaren-Förderpauschale (€/Jahr)" },
  { key: "weitere_abgaben_ct_kwh", label: "Weitere Abgaben (ct/kWh)" },
  { key: "weitere_abgaben_eur_jahr", label: "Weitere fixe Abgaben, z. B. Grundanteil Förderbeitrag (€/Jahr)" },
  { key: "sonstige_abgaben_pct", label: "Gebrauchsabgabe o. ä. (% auf Energie + Netz)" },
  { key: "ust_pct", label: "Umsatzsteuer (%)" },
];
const LIEF_FELDER: { key: keyof KVTarif; label: string }[] = [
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

type Reiter = "uebersicht" | "netz" | "lieferant";
type Teil = "netz" | "lieferant";
interface NetzKurz {
  offen_anzahl: number;
  unbekannte_netzbetreiber: { kennung: string }[];
  bereiche: { label: string; haupt: boolean; abweichend: boolean; zeilen_netzbereich: string; zeilen_netzebene: number; zeilen_tarifart: string; offen_anzahl: number }[];
}
interface Dialog {
  teil: Teil; ab: string; nb: string; bereich: string; ebene: number; art: string;
  lief: string; prod: string; red: string; form: Record<string, string>; fingerprint: string; hinweis: string;
}

const isoHeute = () => {
  const d = new Date();
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
};
const datumAT = (s: string) => (s ? new Date(s + "T12:00:00").toLocaleDateString("de-AT") : "–");
const hatNetz = (z: TarifZeile) => !netzNurEC(z) && (z.tarif.netz_arbeit_ct_kwh > 0 || z.tarif.netz_verlust_ct_kwh > 0 || z.tarif.netz_fix_eur_jahr > 0);
const hatLief = (z: TarifZeile) => z.tarif.lieferant_ct_kwh > 0 || z.tarif.einspeise_ct_kwh > 0;
const zahl = (v: number | undefined | null) => String(v ?? 0).replace(".", ",");

// Lieferantenwerte aus dem Tarifkalkulator je Browser und Tag zwischenspeichern: jeder Abruf zählt
// für die Quartalsmeldung an E-Control, deshalb nicht bei jedem Öffnen des Reiters neu abrufen.
function cacheLesen(key: string): Vorschau | null {
  try { const s = localStorage.getItem(key); return s ? (JSON.parse(s) as Vorschau) : null; } catch { return null; }
}
function cacheSchreiben(key: string, v: Vorschau) {
  try {
    for (let i = localStorage.length - 1; i >= 0; i--) { const k = localStorage.key(i); if (k?.startsWith("kv-ec-") && k !== key) localStorage.removeItem(k); }
    localStorage.setItem(key, JSON.stringify(v));
  } catch { /* ohne Speicher eben neu abrufen */ }
}

export default function KostenvergleichEinstellungen({ eegId, plz, isAdmin }: { eegId: string; plz: string; isAdmin: boolean }) {
  const base = `/api/eegs/${eegId}/kostenvergleich`;
  const [d, setD] = useState<Einstellungen | null>(null);
  const [nk, setNk] = useState<NetzKurz | null>(null);
  const [msg, setMsg] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [reiter, setReiterState] = useState<Reiter>("uebersicht");
  const [netzNeu, setNetzNeu] = useState(0);
  const [bereiche, setBereiche] = useState<{ wert: string; label: string }[]>([]);

  const laden = useCallback(async () => {
    try { setD(await api(`${base}/einstellungen`)); } catch (e) { setErr((e as Error).message); }
    try { setNk(await api(`${base}/netzentgelte`)); } catch { setNk(null); }
  }, [base]);
  useEffect(() => { laden(); }, [laden, netzNeu]);

  useEffect(() => {
    const t = new URLSearchParams(window.location.search).get("reiter");
    if (t === "netz" || t === "lieferant") setReiterState(t);
  }, []);
  function setReiter(t: Reiter) {
    setReiterState(t); setMsg(null); setErr(null);
    const u = new URL(window.location.href);
    if (t === "uebersicht") u.searchParams.delete("reiter"); else u.searchParams.set("reiter", t);
    window.history.replaceState(null, "", u.toString());
  }

  // Portal-Schalter (Regeln bleiben, wie sie sind)
  const [portal, setPortal] = useState(false);
  useEffect(() => { if (d) setPortal(d.einstellungen.portal_enabled); }, [d]);
  async function portalSpeichern() {
    if (!d) return;
    setErr(null); setMsg(null);
    const e = d.einstellungen;
    try {
      setD(await api(`${base}/einstellungen`, { method: "PUT", body: JSON.stringify({
        portal_enabled: portal, netz_reduktion_pct: e.netz_reduktion_pct, elektrizitaetsabgabe_befreit: e.elektrizitaetsabgabe_befreit, foerderbeitrag_befreit: e.foerderbeitrag_befreit,
      }) }));
      setMsg("Gespeichert.");
    } catch (x) { setErr((x as Error).message); }
  }

  // E-Control: Vorschau automatisch (einmal je Tag und Browser), ein Knopf „Übernehmen“
  const heute = isoHeute();
  const [ecPlz, setEcPlz] = useState(plz);
  const [gid, setGid] = useState<number>(0);
  const [vs, setVs] = useState<Vorschau | null>(null);
  const [bezugId, setBezugId] = useState(0); const [einspId, setEinspId] = useState(0);
  const [ecAb, setEcAb] = useState("");
  const [ecNb, setEcNb] = useState("");
  const [busy, setBusy] = useState(false);
  const cacheKey = `kv-ec-${eegId}-${ecPlz}-${gid}-${heute}`;

  function vorschauSetzen(v: Vorschau) { setVs(v); setGid(v.gewaehlt.id); setBezugId(v.vorschlag_bezug_id); setEinspId(v.vorschlag_einspeisung_id); }
  async function vorschau(erzwingen = false) {
    setErr(null); setMsg(null);
    if (!erzwingen) { const c = cacheLesen(cacheKey); if (c) { vorschauSetzen(c); return; } }
    setBusy(true);
    try {
      const v: Vorschau = await api(`${base}/econtrol?plz=${encodeURIComponent(ecPlz)}${gid ? `&grid_operator_id=${gid}` : ""}`);
      vorschauSetzen(v); cacheSchreiben(`kv-ec-${eegId}-${ecPlz}-${gid}-${heute}`, v);
      if (!gid) cacheSchreiben(`kv-ec-${eegId}-${ecPlz}-0-${heute}`, v);
    } catch (e) { setErr((e as Error).message); } finally { setBusy(false); }
  }
  const ecBereit = !!d?.econtrol.konfiguriert && isAdmin && /^\d{4}$/.test(plz);
  useEffect(() => {
    if (reiter === "lieferant" && ecBereit && !vs && !busy) vorschau();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [reiter, ecBereit]);

  // Gültig ab: Gibt es noch keine Lieferantenwerte, ab 1.1. des Jahres (sonst rechnet das Jahr bis heute nicht), sonst ab dem 1. des Monats.
  const liefZeilen = useMemo(() => (d?.tarife ?? []).filter(hatLief), [d]);
  const vorschlagAb = liefZeilen.length === 0 ? `${heute.slice(0, 4)}-01-01` : `${heute.slice(0, 7)}-01`;
  useEffect(() => { setEcAb(vorschlagAb); }, [vorschlagAb]);

  async function uebernehmen() {
    setErr(null); setMsg(null); setBusy(true);
    try {
      await api(`${base}/econtrol`, { method: "POST", body: JSON.stringify({
        plz: ecPlz, grid_operator_id: gid, gueltig_ab: ecAb, netzbetreiber: ecNb, bezug_produkt_id: bezugId, einspeise_produkt_id: einspId,
      }) });
      setMsg(`Lieferant und Einspeisung ab ${datumAT(ecAb)} gespeichert.`); await laden();
    } catch (e) { setErr((e as Error).message); } finally { setBusy(false); }
  }

  // „Eigene Werte eintragen“ als Fenster, vorbefüllt mit den aktuell gültigen Werten
  const [dlg, setDlg] = useState<Dialog | null>(null);
  function formAus(t: KVTarif, teil: Teil) {
    const f: Record<string, string> = {};
    for (const x of teil === "netz" ? NETZ_FELDER : LIEF_FELDER) f[x.key] = zahl((t as unknown as Record<string, number>)[x.key]);
    return f;
  }
  function aktuelleZeile(teil: Teil, bereich = "", ebene = 0, art = ""): TarifZeile | undefined {
    return (d?.tarife ?? []).find((z) => z.gueltig_ab <= heute && !z.netzbetreiber && z.netzbereich === bereich && z.netzebene === ebene && z.tarifart === art
      && (teil === "netz" ? hatNetz(z) : hatLief(z)));
  }
  function eigeneOeffnen(teil: Teil) {
    const z = aktuelleZeile(teil);
    setDlg({
      teil, ab: teil === "lieferant" ? vorschlagAb : heute, nb: "", bereich: "", ebene: 0, art: "",
      lief: teil === "lieferant" ? z?.lieferant_name ?? "" : "", prod: teil === "lieferant" ? z?.produkt_name ?? "" : "",
      red: z?.netz_reduktion_pct == null ? "" : zahl(z.netz_reduktion_pct),
      form: formAus(z?.tarif ?? LEER, teil), fingerprint: "", hinweis: z ? `Vorbefüllt mit den Werten ab ${datumAT(z.gueltig_ab)}.` : "",
    });
  }
  function zeileBearbeiten(z: TarifZeile, teil: Teil) {
    setDlg({
      teil, ab: z.gueltig_ab, nb: z.netzbetreiber, bereich: z.netzbereich, ebene: z.netzebene, art: z.tarifart,
      lief: z.lieferant_name, prod: z.produkt_name, red: z.netz_reduktion_pct == null ? "" : zahl(z.netz_reduktion_pct),
      form: formAus(z.tarif, teil), fingerprint: "", hinweis: "Gleiches „gültig ab“ überschreibt diese Werte; ein anderes Datum legt neue an.",
    });
  }
  function eigeneWerte(p: NetzPaket, ziel: EigeneZiel) {
    setDlg({
      teil: "netz", ab: p.gueltig_ab, nb: "", bereich: ziel.netzbereich, ebene: ziel.netzebene, art: ziel.tarifart,
      lief: "", prod: "", red: p.vorlage_netz_reduktion_pct == null ? "" : zahl(p.vorlage_netz_reduktion_pct),
      form: formAus(p.vorlage, "netz"), fingerprint: p.fingerprint,
      hinweis: `Vorbefüllt mit den neuen Netzentgelten für ${ziel.label} ab ${datumAT(p.gueltig_ab)}. Prüfen, anpassen, speichern; die Meldung gilt dann als erledigt.`,
    });
  }
  async function dialogSpeichern() {
    if (!dlg) return;
    setErr(null); setMsg(null);
    const tarif: Record<string, number> = { ...(LEER as unknown as Record<string, number>) };
    for (const x of dlg.teil === "netz" ? NETZ_FELDER : LIEF_FELDER) {
      const v = (dlg.form[x.key] ?? "").trim();
      if (v !== "") {
        const z = n(v);
        if (!Number.isFinite(z)) { setErr(`Keine Zahl: ${x.label}`); return; }
        tarif[x.key] = z;
      }
    }
    let red: number | null = null;
    if (dlg.teil === "netz" && dlg.red.trim() !== "") {
      red = n(dlg.red);
      if (!Number.isFinite(red) || red < 0 || red > 100) { setErr("Ermäßigung muss zwischen 0 und 100 % liegen."); return; }
    }
    if (dlg.nb.trim() !== "" && dlg.bereich !== "") { setErr("Entweder Netzbetreiber oder Netzbereich angeben, nicht beides."); return; }
    try {
      await api(`${base}/tarife`, { method: "POST", body: JSON.stringify({
        nur: dlg.teil, gueltig_ab: dlg.ab, netzbetreiber: dlg.nb, netzbereich: dlg.bereich, netzebene: dlg.bereich ? dlg.ebene : 0,
        tarifart: dlg.bereich && dlg.ebene ? dlg.art : "", lieferant_name: dlg.lief, produkt_name: dlg.prod, tarif, netz_reduktion_pct: red,
        netzentgelte_fingerprint: dlg.fingerprint,
      }) });
      setDlg(null); setMsg("Eigene Werte gespeichert."); setNetzNeu((x) => x + 1);
    } catch (e) { setErr((e as Error).message); }
  }
  async function loeschen(z: TarifZeile) {
    const beides = hatNetz(z) && hatLief(z);
    if (!confirm(beides ? "Diese Zeile enthält Netz- UND Lieferantenwerte. Ganze Zeile löschen?" : "Diese Werte löschen?")) return;
    try { await api(`${base}/tarife/${z.id}`, { method: "DELETE" }); setNetzNeu((x) => x + 1); } catch (e) { setErr((e as Error).message); }
  }

  if (!d) return <p className="text-sm text-slate-500">{err ?? "Lade…"}</p>;
  const card = "rounded-xl border border-slate-200 bg-white p-6";
  const giltFuer = (z: TarifZeile) => (
    <>
      {z.netzbetreiber ? `Netzbetreiber ${z.netzbetreiber}` : z.netzbereich ? `${bereiche.find((o) => o.wert === z.netzbereich)?.label ?? z.netzbereich}` : "alle"}
      {z.netzebene > 0 && <span className="block text-xs text-slate-500">nur Netzebene {z.netzebene}{z.tarifart ? `, ${z.tarifart.replace(/_/g, " ").replace("|", ", ")}` : ""}</span>}
    </>
  );
  const quelleText = (z: TarifZeile) => (z.quelle === "econtrol" ? "E-Control" : z.quelle === "netzentgelte" ? "Datenquelle" : "eigene Werte");

  // Stand heute für die Übersicht
  const netzZeilen = d.tarife.filter(hatNetz);
  const netzStand = (nk?.bereiche ?? []).map((b) => {
    const bereich = b.haupt && !b.abweichend ? "" : b.zeilen_netzbereich;
    const passend = netzZeilen.filter((z) => !z.netzbetreiber && (z.netzbereich === bereich || (b.haupt && z.netzbereich === b.zeilen_netzbereich))
      && z.netzebene === (b.abweichend ? b.zeilen_netzebene : 0) && (!b.abweichend || z.tarifart === b.zeilen_tarifart));
    const jetzt = passend.find((z) => z.gueltig_ab <= heute);
    const kuenftig = passend.filter((z) => z.gueltig_ab > heute).map((z) => z.gueltig_ab).sort()[0];
    return { label: b.abweichend ? `${b.label}, Netzebene ${b.zeilen_netzebene}` : b.label, jetzt, kuenftig, offen: b.offen_anzahl };
  });
  const netzOk = netzStand.length > 0 && netzStand.every((s) => s.jetzt) && (nk?.unbekannte_netzbetreiber.length ?? 0) === 0;
  const liefJetzt = liefZeilen.find((z) => z.gueltig_ab <= heute && z.tarif.lieferant_ct_kwh > 0);
  const einspJetzt = liefZeilen.find((z) => z.gueltig_ab <= heute && z.tarif.einspeise_ct_kwh > 0);
  const liefKuenftig = liefZeilen.filter((z) => z.gueltig_ab > heute).map((z) => z.gueltig_ab).sort()[0];
  const ecOk = d.econtrol.konfiguriert;
  const schritte = [
    { ok: netzOk, reiter: "netz" as Reiter,
      text: (nk?.unbekannte_netzbetreiber.length ?? 0) > 0
        ? `Netzbetreiber ${nk!.unbekannte_netzbetreiber.map((u) => u.kennung).join(", ")} einem Netzbereich zuordnen (die Datenquelle kennt ${nk!.unbekannte_netzbetreiber.length === 1 ? "ihn" : "sie"} nicht, die Zählpunkte haben sonst keine Netztarife), dann Netzentgelte und Abgaben übernehmen`
        : "Netzentgelte und Abgaben übernehmen" },
    { ok: ecOk || !!liefJetzt, text: "E-Control-Zugang eintragen", reiter: "lieferant" as Reiter },
    { ok: !!liefJetzt && !!einspJetzt, text: "Lieferant und Einspeisung übernehmen", reiter: "lieferant" as Reiter },
  ];
  const einrichten = schritte.some((s) => !s.ok);

  const Status = ({ ok, children }: { ok: boolean; children: React.ReactNode }) => (
    <li className="flex gap-2 py-2">
      <span className={`mt-0.5 inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-full text-xs font-bold ${ok ? "bg-green-100 text-green-700" : "bg-amber-100 text-amber-700"}`}>{ok ? "✓" : "!"}</span>
      <div className="text-sm text-slate-800">{children}</div>
    </li>
  );
  const ReiterKnopf = ({ t, label }: { t: Reiter; label: string }) => (
    <button onClick={() => setReiter(t)}
      className={`-mb-px border-b-2 px-4 py-2 text-sm font-medium ${reiter === t ? "border-blue-600 text-blue-700" : "border-transparent text-slate-500 hover:text-slate-800"}`}>{label}</button>
  );
  const eigeneLink = (teil: Teil) => isAdmin && (
    <button onClick={() => eigeneOeffnen(teil)} className="text-xs text-slate-500 underline hover:text-slate-800">Eigene Werte eintragen</button>
  );

  const bezug = vs?.bezug_produkte.find((p) => p.id === bezugId);
  const einsp = vs?.einspeise_produkte.find((p) => p.id === einspId);

  return (
    <div className="space-y-6">
      <div className="flex border-b border-slate-200">
        <ReiterKnopf t="uebersicht" label="Übersicht" />
        <ReiterKnopf t="netz" label="Netz und Abgaben" />
        <ReiterKnopf t="lieferant" label="Lieferant und Einspeisung" />
      </div>
      {(msg || err) && !dlg && <p className={`text-sm ${err ? "text-red-600" : "text-green-700"}`}>{err ?? msg}</p>}

      {reiter === "uebersicht" && (
        <>
          {einrichten && (
            <section className="rounded-xl border border-blue-200 bg-blue-50 p-6">
              <h2 className="text-base font-semibold text-slate-900">Einrichten in drei Schritten</h2>
              <ol className="mt-3 space-y-2">
                {schritte.map((s, i) => (
                  <li key={i} className="flex items-center gap-3 text-sm">
                    <span className={`inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-full text-xs font-bold ${s.ok ? "bg-green-600 text-white" : "bg-white text-slate-700 ring-1 ring-slate-300"}`}>{s.ok ? "✓" : i + 1}</span>
                    <span className={s.ok ? "text-slate-500 line-through" : "text-slate-900"}>{s.text}</span>
                    {!s.ok && <button onClick={() => setReiter(s.reiter)} className="text-blue-700 underline">los</button>}
                  </li>
                ))}
              </ol>
            </section>
          )}
          <section className={card}>
            <h2 className="text-base font-semibold text-slate-900">Stand heute</h2>
            <p className="mt-1 text-xs text-slate-500">Fehlt ein Wert, rechnet der Kostenvergleich für die betroffenen Monate nicht.</p>
            <ul className="mt-2 divide-y divide-slate-100">
              {netzStand.length === 0 && <Status ok={false}>Netz und Abgaben: noch kein Netzbereich. <button onClick={() => setReiter("netz")} className="text-blue-700 underline">Öffnen</button></Status>}
              {netzStand.map((s) => (
                <Status key={s.label} ok={!!s.jetzt}>
                  <strong>Netz und Abgaben, {s.label}:</strong>{" "}
                  {s.jetzt ? `gelten seit ${datumAT(s.jetzt.gueltig_ab)} (${ct(s.jetzt.tarif.netz_arbeit_ct_kwh)} Arbeitspreis)` : "fehlen"}
                  {s.kuenftig && `, neue Werte ab ${datumAT(s.kuenftig)} gespeichert`}
                  {s.offen > 0 && <>, <button onClick={() => setReiter("netz")} className="text-blue-700 underline">neue Werte zum Übernehmen</button></>}
                </Status>
              ))}
              {(nk?.unbekannte_netzbetreiber.length ?? 0) > 0 && (
                <Status ok={false}>{nk!.unbekannte_netzbetreiber.length} Netzbetreiber noch keinem Netzbereich zugeordnet. <button onClick={() => setReiter("netz")} className="text-blue-700 underline">Zuordnen</button></Status>
              )}
              <Status ok={!!liefJetzt}>
                <strong>Lieferant:</strong>{" "}
                {liefJetzt ? `${liefJetzt.lieferant_name || "Richtwert"} ${liefJetzt.produkt_name}, ${ct(liefJetzt.tarif.lieferant_ct_kwh)} + ${eur(liefJetzt.tarif.lieferant_grund_eur_jahr)}/Jahr, seit ${datumAT(liefJetzt.gueltig_ab)}` : "fehlt"}
                {liefKuenftig && `, neue Werte ab ${datumAT(liefKuenftig)} gespeichert`}
              </Status>
              <Status ok={!!einspJetzt}>
                <strong>Einspeisung:</strong> {einspJetzt ? `${ct(einspJetzt.tarif.einspeise_ct_kwh)}, seit ${datumAT(einspJetzt.gueltig_ab)}` : "fehlt (nur nötig, wenn Mitglieder einspeisen)"}
              </Status>
            </ul>
            <p className="mt-3 text-xs text-slate-500">
              Ergebnis für alle Mitglieder: <a href={`/eegs/${eegId}/kostenvergleich`} className="underline">Ersparnis der Gemeinschaft</a>. Je Mitglied: Karte „Kostenvergleich“ auf der Mitgliedsseite.
            </p>
          </section>
          <section className={card}>
            <h2 className="text-base font-semibold text-slate-900">Mitgliederportal</h2>
            <label className="mt-3 flex items-start gap-2 text-sm text-slate-800">
              <input type="checkbox" checked={portal} onChange={(e) => setPortal(e.target.checked)}
                disabled={!isAdmin || (!!d.portal_sperre && !portal)} className="mt-1" />
              <span>
                Tab „Kosten“ im Mitgliederportal anzeigen
                <span className="block text-xs text-amber-700">Erst einschalten, wenn E-Control die Darstellung abgenommen hat (Nutzungsbedingungen 3.1.6), sofern Werte aus dem Tarifkalkulator verwendet werden.</span>
              </span>
            </label>
            {d.portal_sperre && (
              <p className="mt-2 rounded bg-amber-50 px-3 py-2 text-sm text-amber-800">
                Gesperrt: {d.portal_sperre}{d.einstellungen.portal_enabled && " Der Tab ist eingeschaltet, wird Mitgliedern aber nicht angezeigt, solange die Sperre gilt."}
              </p>
            )}
            {isAdmin && portal !== d.einstellungen.portal_enabled && (
              <button onClick={portalSpeichern} className="mt-3 rounded bg-blue-600 px-3 py-1.5 text-sm text-white hover:bg-blue-700">Speichern</button>
            )}
          </section>
        </>
      )}

      {reiter === "netz" && (
        <>
          <NetzentgelteHinweis eegId={eegId} isAdmin={isAdmin} neuLaden={netzNeu} onGeaendert={() => setNetzNeu((x) => x + 1)} onEigeneWerte={eigeneWerte} onNetzbereiche={setBereiche} />
          <section className={card}>
            <div className="flex flex-wrap items-baseline justify-between gap-2">
              <h2 className="text-base font-semibold text-slate-900">Gespeicherte Netzentgelte und Abgaben</h2>
              {eigeneLink("netz")}
            </div>
            {netzZeilen.length === 0 ? <p className="mt-2 text-sm text-slate-600">Noch keine. Oben „Übernehmen“ wählen.</p> : (
              <div className="mt-3 overflow-x-auto">
                <table className="w-full min-w-[720px] text-sm [&_td]:pr-3 [&_th]:pr-3">
                  <thead><tr className="text-left text-xs text-slate-500"><th className="py-1">Gültig ab</th><th>Gilt für</th><th>Quelle</th><th className="text-right">Arbeit</th><th className="text-right">Verlust</th><th className="text-right">Fix/Jahr</th><th className="text-right">El.-Abgabe</th><th className="text-right">Ermäßigung</th><th /></tr></thead>
                  <tbody className="divide-y divide-slate-100">
                    {netzZeilen.map((z) => (
                      <tr key={z.id}>
                        <td className="py-1">{datumAT(z.gueltig_ab)}</td>
                        <td>{giltFuer(z)}</td>
                        <td title={z.netz_quelle || undefined}>{z.netz_quelle === "manuell" ? "eigene Werte" : z.netz_quelle.startsWith("netzentgelte") ? "Datenquelle" : quelleText(z)}</td>
                        <td className="text-right">{ct(z.tarif.netz_arbeit_ct_kwh)}</td>
                        <td className="text-right">{ct(z.tarif.netz_verlust_ct_kwh)}</td>
                        <td className="text-right">{eur(z.tarif.netz_fix_eur_jahr)}</td>
                        <td className="text-right" title="Haushalte / Unternehmen u. ä.">{ct(z.tarif.elektrizitaetsabgabe_ct_kwh)}{z.tarif.elektrizitaetsabgabe_nicht_haushalt_ct_kwh ? <span className="block text-xs text-slate-500">sonst {ct(z.tarif.elektrizitaetsabgabe_nicht_haushalt_ct_kwh)}</span> : null}</td>
                        <td className="text-right">{z.netz_reduktion_pct == null ? <span className="text-slate-400">Regel</span> : `${zahl(z.netz_reduktion_pct)} %`}</td>
                        <td className="whitespace-nowrap text-right">
                          {isAdmin && <><button onClick={() => zeileBearbeiten(z, "netz")} className="text-blue-600 hover:underline">ändern</button>{" · "}
                            <button onClick={() => loeschen(z)} className="text-red-600 hover:underline">löschen</button></>}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </section>
        </>
      )}

      {reiter === "lieferant" && (
        <>
          <section className={card}>
            <div className="flex flex-wrap items-baseline justify-between gap-2">
              <h2 className="text-base font-semibold text-slate-900">Lieferant und Einspeisung aus dem E-Control-Tarifkalkulator</h2>
              {eigeneLink("lieferant")}
            </div>
            <p className="mt-1 text-xs text-slate-500">Für PLZ {ecPlz || "–"} (Adresse der EEG). Netzentgelte und Abgaben kommen nicht von hier, sondern aus dem Reiter „Netz und Abgaben“.</p>
            {!isAdmin ? <p className="mt-2 text-sm text-slate-600">Nur für Admins.</p>
              : !d.econtrol.konfiguriert ? <p className="mt-3 rounded bg-amber-50 px-3 py-2 text-sm text-amber-800">Zuerst unten den E-Control-Zugang eintragen. Danach erscheinen hier die Werte.</p>
              : !/^\d{4}$/.test(ecPlz) ? <p className="mt-3 text-sm text-amber-700">In den Einstellungen der EEG fehlt die PLZ. Bitte dort ergänzen oder unter „Anderes Produkt wählen“ eingeben.</p>
              : null}
            {busy && !vs && <p className="mt-3 text-sm text-slate-500">Frage den Tarifkalkulator ab…</p>}
            {d.econtrol.testumgebung && vs && (
              <p className="mt-3 rounded bg-amber-50 px-3 py-2 text-xs text-amber-800">Testumgebung: E-Control sagt nicht zu, dass die Daten dort aktuell sind. Vor dem Übernehmen mit dem öffentlichen Tarifkalkulator vergleichen.</p>
            )}
            {vs && (
              <div className="mt-4 space-y-4 text-sm">
                <table className="w-full text-sm">
                  <tbody className="divide-y divide-slate-100">
                    <tr><td className="py-1.5">Landesversorger{bezug ? ` (${bezug.marke}: ${bezug.name})` : ""}</td><td className="text-right font-medium">{bezug ? `${ct(bezug.ct_kwh)} + ${eur(bezug.grund_eur_jahr)}/Jahr` : "kein Produkt"}</td></tr>
                    {vs.markt.anzahl > 0 && <>
                      <tr><td className="py-1.5">Günstigstes Angebot ({vs.markt.min_marke}: {vs.markt.min_name})</td><td className="text-right">{ct(vs.markt.min_ct_kwh)} + {eur(vs.markt.min_grund_eur_jahr)}/Jahr</td></tr>
                      <tr><td className="py-1.5">Durchschnitt aller {vs.markt.anzahl} Angebote</td><td className="text-right">{ct(vs.markt.avg_ct_kwh)} + {eur(vs.markt.avg_grund_eur_jahr)}/Jahr</td></tr>
                    </>}
                    <tr><td className="py-1.5">Einspeisung Landesversorger{einsp ? ` (${einsp.name})` : ""}</td><td className="text-right font-medium">{einsp ? ct(einsp.ct_kwh) : "kein Produkt"}</td></tr>
                    {vs.markt_einspeise_max_ct_kwh > 0 && (
                      <tr><td className="py-1.5">Einspeisung am Markt: höchste / durchschnittliche</td><td className="text-right">{ct(vs.markt_einspeise_max_ct_kwh)} / {ct(vs.markt_einspeise_avg_ct_kwh)}</td></tr>
                    )}
                  </tbody>
                </table>
                <div className="flex flex-wrap items-center gap-3">
                  <button disabled={busy || (!bezugId && !einspId)} onClick={uebernehmen} className="rounded bg-blue-600 px-4 py-2 text-white hover:bg-blue-700 disabled:opacity-50">
                    Übernehmen (gültig ab {datumAT(ecAb)})
                  </button>
                  <button disabled={busy} onClick={() => vorschau(true)} className="text-xs text-slate-500 underline disabled:opacity-50">neu abfragen</button>
                </div>
                {liefZeilen.length === 0 && <p className="text-xs text-slate-500">Erste Werte gelten ab 1.1., damit das laufende Jahr gerechnet werden kann. Der Tarifkalkulator kennt nur heutige Preise.</p>}
                <details className="text-sm">
                  <summary className="cursor-pointer text-slate-600">Anderes Produkt oder Datum wählen</summary>
                  <div className="mt-3 grid gap-3 sm:grid-cols-2">
                    <label className="text-slate-700">Lieferant
                      <select className={inp} value={bezugId} onChange={(e) => setBezugId(Number(e.target.value))}>
                        {vs.bezug_produkte.length === 0 && <option value={0}>kein berechenbares Produkt</option>}
                        {vs.bezug_produkte.map((p) => <option key={p.id} value={p.id}>{p.marke}: {p.name} – {ct(p.ct_kwh)}, {eur(p.grund_eur_jahr)}/Jahr</option>)}
                      </select>
                    </label>
                    <label className="text-slate-700">Einspeisung
                      <select className={inp} value={einspId} onChange={(e) => setEinspId(Number(e.target.value))}>
                        {vs.einspeise_produkte.length === 0 && <option value={0}>kein berechenbares Produkt</option>}
                        {vs.einspeise_produkte.map((p) => <option key={p.id} value={p.id}>{p.marke}: {p.name} – {ct(p.ct_kwh)}</option>)}
                      </select>
                    </label>
                    <label className="text-slate-700">Gültig ab<input type="date" className={inp} value={ecAb} onChange={(e) => setEcAb(e.target.value)} /></label>
                    <label className="text-slate-700">Nur für Netzbetreiber (optional, z. B. AT008100)<input className={inp} value={ecNb} onChange={(e) => setEcNb(e.target.value)} maxLength={8} /></label>
                    <label className="text-slate-700">PLZ<input className={inp} value={ecPlz} onChange={(e) => { setEcPlz(e.target.value); setVs(null); setGid(0); }} maxLength={4} /></label>
                    {vs.netzbetreiber.length > 1 && (
                      <label className="text-slate-700">Netzgebiet
                        <select className={inp} value={gid} onChange={(e) => { setGid(Number(e.target.value)); setVs(null); }}>
                          {vs.netzbetreiber.map((g) => <option key={g.id} value={g.id}>{g.name}</option>)}
                        </select>
                      </label>
                    )}
                  </div>
                  <details className="mt-3 text-xs text-slate-600">
                    <summary className="cursor-pointer">Kontrollwerte Netz und Abgaben laut Tarifkalkulator (nur zur Kontrolle)</summary>
                    <table className="mt-2 w-full text-sm">
                      <tbody className="divide-y divide-slate-100">
                        <tr><td className="py-1">Netznutzungsentgelt, Arbeitspreis</td><td className="text-right">{ct(vs.netz_abgaben.netz_arbeit_ct_kwh)}</td></tr>
                        <tr><td className="py-1">Netzverlustentgelt</td><td className="text-right">{ct(vs.netz_abgaben.netz_verlust_ct_kwh)}</td></tr>
                        <tr><td className="py-1">Grundpauschale + Messentgelt</td><td className="text-right">{eur(vs.netz_abgaben.netz_fix_eur_jahr)}/Jahr</td></tr>
                        <tr><td className="py-1">Elektrizitätsabgabe</td><td className="text-right">{ct(vs.netz_abgaben.elektrizitaetsabgabe_ct_kwh)}</td></tr>
                        <tr><td className="py-1">Erneuerbaren-Förderbeitrag</td><td className="text-right">{ct(vs.netz_abgaben.foerderbeitrag_ct_kwh)}</td></tr>
                        <tr><td className="py-1">Erneuerbaren-Förderpauschale</td><td className="text-right">{eur(vs.netz_abgaben.foerderpauschale_eur_jahr)}/Jahr</td></tr>
                      </tbody>
                    </table>
                  </details>
                </details>
              </div>
            )}
            {!vs && ecBereit && !busy && (
              <button onClick={() => vorschau(true)} className="mt-3 rounded border border-slate-300 px-3 py-1.5 text-sm hover:bg-slate-50">Werte abfragen</button>
            )}
            <p className="mt-4 text-xs text-slate-500">
              Datenquelle: <a href="https://www.e-control.at/tarifkalkulator" target="_blank" rel="noreferrer" className="underline">E-Control Tarifkalkulator</a>.
              Vorgeschlagen wird das günstigste Produkt bzw. die höchste Einspeisevergütung der Marke des örtlichen Versorgers.
            </p>
          </section>

          <section className={card}>
            <h2 className="text-base font-semibold text-slate-900">Gespeicherte Lieferanten- und Einspeisewerte</h2>
            {liefZeilen.length === 0 ? <p className="mt-2 text-sm text-slate-600">Noch keine.</p> : (
              <div className="mt-3 overflow-x-auto">
                <table className="w-full min-w-[720px] text-sm [&_td]:pr-3 [&_th]:pr-3">
                  <thead><tr className="text-left text-xs text-slate-500"><th className="py-1">Gültig ab</th><th>Gilt für</th><th>Quelle</th><th>Lieferant</th><th className="text-right">Preis</th><th className="text-right">Einspeisung</th><th className="text-right">Markt (günstigst / Ø)</th><th /></tr></thead>
                  <tbody className="divide-y divide-slate-100">
                    {liefZeilen.map((z) => (
                      <tr key={z.id}>
                        <td className="py-1">{datumAT(z.gueltig_ab)}</td>
                        <td>{giltFuer(z)}</td>
                        <td>{quelleText(z)}</td>
                        <td>{z.lieferant_name} <span className="text-xs text-slate-500">{z.produkt_name}</span></td>
                        <td className="whitespace-nowrap text-right">{ct(z.tarif.lieferant_ct_kwh)} + {eur(z.tarif.lieferant_grund_eur_jahr)}</td>
                        <td className="text-right">{ct(z.tarif.einspeise_ct_kwh)}</td>
                        <td className="text-right">{z.tarif.markt_min_ct_kwh ? `${ct(z.tarif.markt_min_ct_kwh)} / ${ct(z.tarif.markt_avg_ct_kwh ?? 0)}` : "–"}</td>
                        <td className="whitespace-nowrap text-right">
                          {isAdmin && <><button onClick={() => zeileBearbeiten(z, "lieferant")} className="text-blue-600 hover:underline">ändern</button>{" · "}
                            <button onClick={() => loeschen(z)} className="text-red-600 hover:underline">löschen</button></>}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
            {d.econtrol.abrufe.length > 0 && (
              <details className="mt-4 text-sm">
                <summary className="cursor-pointer text-slate-600">Abrufe je Quartal (Meldung an E-Control)</summary>
                <table className="mt-1 text-sm"><tbody>
                  {quartale(d.econtrol.abrufe).map((q) => <tr key={q.quartal}><td className="py-0.5 pr-6">{q.quartal}</td><td className="text-right">{q.anzahl}</td></tr>)}
                </tbody></table>
                <p className="mt-1 text-xs text-slate-500">Alle Abrufe dieser Organisation (alle EEGs).</p>
              </details>
            )}
          </section>

          {isAdmin && (
            <details open={!d.econtrol.konfiguriert} className="rounded-xl border border-slate-200 bg-white">
              <summary className="cursor-pointer px-6 py-4 text-sm font-semibold text-slate-900">
                E-Control-Zugang {d.econtrol.konfiguriert ? <span className="font-normal text-green-700">eingerichtet</span> : <span className="font-normal text-amber-700">fehlt</span>}
              </summary>
              <div className="px-2 pb-2"><EControlZugang eegId={eegId} onGeaendert={laden} /></div>
            </details>
          )}
        </>
      )}

      {dlg && (
        <div className="fixed inset-0 z-50 flex items-start justify-center overflow-y-auto bg-black/40 p-4" onClick={() => setDlg(null)}>
          <div className="mt-10 w-full max-w-2xl rounded-xl bg-white p-6 shadow-xl" onClick={(e) => e.stopPropagation()}>
            <h2 className="text-base font-semibold text-slate-900">Eigene Werte: {dlg.teil === "netz" ? "Netz und Abgaben" : "Lieferant und Einspeisung"}</h2>
            <p className="mt-1 text-xs text-slate-500">Alle Werte netto. Es werden nur die Werte dieses Reiters gespeichert; die übrigen Werte bleiben unverändert.</p>
            {dlg.hinweis && <p className="mt-2 rounded bg-blue-50 px-3 py-2 text-sm text-blue-800">{dlg.hinweis}</p>}
            <div className="mt-4 grid gap-3 sm:grid-cols-2">
              <label className="text-sm text-slate-700">Gültig ab<input type="date" className={inp} value={dlg.ab} onChange={(e) => setDlg({ ...dlg, ab: e.target.value })} /></label>
              {dlg.teil === "netz" ? (
                <label className="text-sm text-slate-700">Gilt für
                  <select className={inp} value={dlg.bereich} onChange={(e) => setDlg({ ...dlg, bereich: e.target.value, ebene: 0, art: "" })}>
                    <option value="">alle bzw. Hauptnetzbereich</option>
                    {bereiche.map((o) => <option key={o.wert} value={o.wert}>{o.label}</option>)}
                    {dlg.bereich && !bereiche.some((o) => o.wert === dlg.bereich) && <option value={dlg.bereich}>{dlg.bereich}</option>}
                  </select>
                  {dlg.ebene > 0 && <span className="mt-1 block text-xs text-slate-500">nur Netzebene {dlg.ebene}{dlg.art ? `, ${dlg.art.replace(/_/g, " ").replace("|", ", ")}` : ""}</span>}
                </label>
              ) : (
                <>
                  <label className="text-sm text-slate-700">Lieferant<input className={inp} value={dlg.lief} onChange={(e) => setDlg({ ...dlg, lief: e.target.value })} /></label>
                  <label className="text-sm text-slate-700">Produkt<input className={inp} value={dlg.prod} onChange={(e) => setDlg({ ...dlg, prod: e.target.value })} /></label>
                </>
              )}
              {dlg.teil === "netz" && (
                <label className="text-sm text-slate-700">EEG-Ermäßigung Netz-Arbeitspreis (%, optional)
                  <input className={inp} inputMode="decimal" value={dlg.red} placeholder="leer = Regel nach Gemeinschaftstyp" onChange={(e) => setDlg({ ...dlg, red: e.target.value })} />
                </label>
              )}
              {(dlg.teil === "netz" ? NETZ_FELDER : LIEF_FELDER).map((x) => (
                <label key={x.key} className="text-sm text-slate-700">{x.label}
                  <input className={inp} inputMode="decimal" value={dlg.form[x.key] ?? ""} placeholder={x.key === "ust_pct" ? "20" : "0"}
                    onChange={(e) => setDlg({ ...dlg, form: { ...dlg.form, [x.key]: e.target.value } })} />
                </label>
              ))}
            </div>
            {err && <p className="mt-3 text-sm text-red-600">{err}</p>}
            <div className="mt-5 flex gap-2">
              <button onClick={dialogSpeichern} className="rounded bg-blue-600 px-3 py-1.5 text-sm text-white hover:bg-blue-700">Speichern</button>
              <button onClick={() => { setDlg(null); setErr(null); }} className="rounded border border-slate-300 px-3 py-1.5 text-sm hover:bg-slate-50">Abbrechen</button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
