"use client";

// Netzentgelte aus der gemeinsamen Datenquelle „netzentgelte-at“ (API: handler/kostenvergleich_netzentgelte.go).
// Neue Werte werden nur gemeldet: die EEG übernimmt sie, trägt eigene Werte ein oder verschiebt die Meldung.

import { useCallback, useEffect, useState } from "react";
import type { KVTarif } from "@/lib/kostenvergleich";
import { ct, eur } from "@/lib/kostenvergleich";

interface Quelle { titel: string; bgbl?: string; fundstelle: string; url: string }
export interface NetzPaket {
  fingerprint: string; gueltig_ab: string; status: "in_kraft" | "entwurf";
  netz_arbeit_ct_kwh: number | null; netz_verlust_ct_kwh: number | null; pauschale_eur_jahr: number | null;
  leistungspreis_ct_kw: number | null; leistungspreis_zeitraum?: string; netz_reduktion_pct: number | null;
  quellen: Quelle[]; anmerkungen: string[];
  zustand: "offen" | "spaeter" | "uebernommen" | "eigene" | "abgedeckt";
  entscheidung?: { entscheidung: string; spaeter_bis?: string; von: string; am: string };
  bisher: { gueltig_ab?: string; netz_arbeit_ct_kwh: number; netz_verlust_ct_kwh: number; netz_fix_eur_jahr: number; netz_reduktion_pct: number } | null;
  vorlage: KVTarif; vorlage_netz_reduktion_pct: number | null; vorlage_lieferant_name: string; vorlage_produkt_name: string;
  hinweise: string[];
}
interface Option { wert: string; label: string }
interface Antwort {
  quelle: {
    aktiv: boolean; url: string; version: string; geladen_am?: string; versucht_am?: string; fehler: string;
    zuletzt_geprueft?: string; letzte_aenderung?: string; hinweis: string;
    offene_verordnungen: { bgbl: string; titel: string; datum: string; url: string }[];
  };
  auswahl: { netzbereich: string; netzebene: number; tarifart: string };
  wirksam: { netzbereich: string; netzebene: number; tarifart: string };
  vorschlag_netzbereich: string; gemeinschaft: string;
  netzbereiche: Option[]; netzebenen: number[]; tarifarten: Option[];
  pakete: NetzPaket[]; offen_anzahl: number;
}

async function api(path: string, init?: RequestInit) {
  const res = await fetch(path, { cache: "no-store", ...init, headers: { "Content-Type": "application/json", ...(init?.headers || {}) } });
  const j = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(j.error || `Fehler ${res.status}`);
  return j;
}

const inp = "mt-1 w-full rounded border border-slate-300 px-2 py-1 text-sm";
const datum = (s?: string) => (s ? new Date(s.length === 10 ? s + "T12:00:00" : s).toLocaleDateString("de-AT") : "–");
const zeit = (s?: string) => (s ? new Date(s).toLocaleString("de-AT", { dateStyle: "short", timeStyle: "short" }) : "–");
const pct = (v: number | null | undefined) => (v == null ? "–" : `${String(v).replace(".", ",")} %`);
const ZUSTAND: Record<NetzPaket["zustand"], string> = {
  offen: "offen", spaeter: "später", uebernommen: "übernommen", eigene: "eigene Werte", abgedeckt: "bereits erfasst",
};
const GEMEINSCHAFT: Record<string, string> = { lokal: "EEG lokal", regional: "EEG regional" };

export default function NetzentgelteHinweis({ eegId, isAdmin, neuLaden, onGeaendert, onEigeneWerte }: {
  eegId: string; isAdmin: boolean; neuLaden: number;
  onGeaendert: () => void;
  onEigeneWerte: (p: NetzPaket) => void;
}) {
  const base = `/api/eegs/${eegId}/kostenvergleich/netzentgelte`;
  const [d, setD] = useState<Antwort | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [bereich, setBereich] = useState(""); const [ebene, setEbene] = useState(7); const [art, setArt] = useState("");
  const [alleZeigen, setAlleZeigen] = useState(false);

  const laden = useCallback(async () => {
    try { setD(await api(base)); } catch (e) { setErr((e as Error).message); }
  }, [base]);
  useEffect(() => { laden(); }, [laden, neuLaden]);
  useEffect(() => {
    if (!d) return;
    setBereich(d.auswahl.netzbereich || d.vorschlag_netzbereich || "");
    setEbene(d.auswahl.netzebene || 7);
    setArt(d.auswahl.tarifart);
  }, [d]);

  async function aktion(fn: () => Promise<Antwort>, geaendert = false) {
    setErr(null); setBusy(true);
    try { setD(await fn()); if (geaendert) onGeaendert(); } catch (e) { setErr((e as Error).message); } finally { setBusy(false); }
  }
  const auswahlSpeichern = () => aktion(() => api(`${base}/auswahl`, { method: "PUT", body: JSON.stringify({ netzbereich: bereich, netzebene: ebene, tarifart: art }) }));
  const uebernehmen = (p: NetzPaket) => aktion(() => api(`${base}/${p.fingerprint}/uebernehmen`, { method: "POST" }), true);
  const spaeter = (p: NetzPaket) => aktion(() => api(`${base}/${p.fingerprint}/spaeter`, { method: "POST" }));
  const aktualisieren = () => aktion(() => api(`${base}/aktualisieren`, { method: "POST" }));

  if (!d) return err ? <p className="text-sm text-red-600">{err}</p> : null;
  const q = d.quelle;
  const offen = d.pakete.filter((p) => p.zustand === "offen");
  const uebrige = d.pakete.filter((p) => p.zustand !== "offen").slice().reverse();
  const card = "rounded-xl border border-slate-200 bg-white p-6";
  const auswahlGeaendert = bereich !== d.auswahl.netzbereich || ebene !== d.auswahl.netzebene || art !== d.auswahl.tarifart;

  return (
    <section className={card}>
      <h2 className="text-base font-semibold text-slate-900">Netzentgelte aus der gemeinsamen Datenquelle</h2>
      <p className="mt-1 text-xs text-slate-500">
        Werte aus den Verordnungen, mit „gültig ab“ und Quelle. Neue Werte werden hier gemeldet und erst übernommen, wenn die EEG das bestätigt.
      </p>

      {!q.aktiv && <p className="mt-3 text-sm text-slate-600">Am Server abgeschaltet (NETZENTGELTE_URL=off). Werte unten von Hand eintragen.</p>}
      {q.aktiv && !q.version && (
        <p className="mt-3 rounded bg-amber-50 px-3 py-2 text-sm text-amber-800">
          Datenquelle noch nicht erreichbar{q.fehler ? ` (${q.fehler})` : ""}. Das Tool versucht es alle 6 Stunden erneut.
        </p>
      )}

      {q.offene_verordnungen.length > 0 && (
        <div className="mt-3 rounded bg-amber-50 px-3 py-2 text-sm text-amber-800">
          Neue Verordnung erschienen, Werte in der Datenquelle noch nicht eingetragen:
          <ul className="mt-1 list-disc pl-5">
            {q.offene_verordnungen.map((v) => (
              <li key={v.url}><a href={v.url} target="_blank" rel="noreferrer" className="underline">{v.bgbl}: {v.titel}</a> ({datum(v.datum)})</li>
            ))}
          </ul>
          Bis dahin rechnet der Kostenvergleich mit den bisherigen Werten.
        </div>
      )}

      {offen.map((p) => <PaketKarte key={p.fingerprint} p={p} isAdmin={isAdmin} busy={busy}
        onUebernehmen={() => uebernehmen(p)} onSpaeter={() => spaeter(p)} onEigene={() => onEigeneWerte(p)} gemeinschaft={d.gemeinschaft} />)}
      {err && <p className="mt-3 text-sm text-red-600">{err}</p>}

      {q.version && (
        <div className="mt-4 grid gap-3 sm:grid-cols-3">
          <label className="text-sm text-slate-700">Netzbereich
            <select className={inp} value={bereich} onChange={(e) => { setBereich(e.target.value); setArt(""); }} disabled={!isAdmin}>
              <option value="">bitte wählen</option>
              {d.netzbereiche.map((o) => <option key={o.wert} value={o.wert}>{o.label}{o.wert === d.vorschlag_netzbereich ? " (laut PLZ)" : ""}</option>)}
            </select>
          </label>
          <label className="text-sm text-slate-700">Netzebene
            <select className={inp} value={ebene} onChange={(e) => { setEbene(Number(e.target.value)); setArt(""); }} disabled={!isAdmin}>
              {[1, 2, 3, 4, 5, 6, 7].map((n) => <option key={n} value={n}>Netzebene {n}{n === 7 ? " (Haushalte)" : ""}</option>)}
            </select>
          </label>
          <label className="text-sm text-slate-700">Tarifart
            <select className={inp} value={art} onChange={(e) => setArt(e.target.value)} disabled={!isAdmin || bereich !== d.auswahl.netzbereich || ebene !== d.auswahl.netzebene}>
              <option value="">automatisch{d.wirksam.tarifart && bereich === d.auswahl.netzbereich && ebene === d.auswahl.netzebene ? ` (${d.tarifarten.find((o) => o.wert === d.wirksam.tarifart)?.label ?? d.wirksam.tarifart})` : ""}</option>
              {bereich === d.auswahl.netzbereich && ebene === d.auswahl.netzebene && d.tarifarten.map((o) => <option key={o.wert} value={o.wert}>{o.label}</option>)}
            </select>
          </label>
        </div>
      )}
      {q.version && (
        <p className="mt-2 text-xs text-slate-500">
          {d.gemeinschaft ? `Ermäßigung für ${GEMEINSCHAFT[d.gemeinschaft]} (aus Gemeinschaftstyp und ECType).` : "Für diesen Gemeinschaftstyp gibt es keine Ermäßigung auf das Netzentgelt."}
          {" "}Gilt für alle Mitglieder der EEG; Zählpunkte anderer Netzbetreiber über die Referenzwerte je Netzbetreiber.
        </p>
      )}
      {isAdmin && q.version && auswahlGeaendert && (
        <button disabled={busy || !bereich} onClick={auswahlSpeichern} className="mt-3 rounded bg-blue-600 px-3 py-1.5 text-sm text-white hover:bg-blue-700 disabled:opacity-50">Auswahl speichern</button>
      )}
      {q.version && d.auswahl.netzbereich && offen.length === 0 && (
        <p className="mt-3 text-sm text-green-700">Keine neuen Werte für diese Auswahl.</p>
      )}

      {uebrige.length > 0 && (
        <div className="mt-4">
          <button onClick={() => setAlleZeigen(!alleZeigen)} className="text-sm text-blue-600 hover:underline">
            {alleZeigen ? "Frühere Meldungen ausblenden" : `Frühere Meldungen (${uebrige.length})`}
          </button>
          {alleZeigen && (
            <table className="mt-2 w-full text-sm">
              <thead><tr className="text-left text-xs text-slate-500"><th className="py-1">Gültig ab</th><th>Status</th><th className="text-right">Arbeitspreis</th><th className="text-right">Ermäßigung</th><th>Entscheidung</th></tr></thead>
              <tbody className="divide-y divide-slate-100">
                {uebrige.map((p) => (
                  <tr key={p.fingerprint}>
                    <td className="py-1">{datum(p.gueltig_ab)}</td>
                    <td>{p.status === "entwurf" ? "Entwurf" : "in Kraft"}</td>
                    <td className="text-right">{p.netz_arbeit_ct_kwh == null ? "–" : ct(p.netz_arbeit_ct_kwh)}</td>
                    <td className="text-right">{pct(p.netz_reduktion_pct)}</td>
                    <td className="text-slate-600">
                      {ZUSTAND[p.zustand]}
                      {p.zustand === "spaeter" && p.entscheidung?.spaeter_bis ? ` bis ${datum(p.entscheidung.spaeter_bis)}` : ""}
                      {p.entscheidung && p.zustand !== "spaeter" && p.zustand !== "abgedeckt" ? ` am ${datum(p.entscheidung.am)}${p.entscheidung.von ? ` von ${p.entscheidung.von}` : ""}` : ""}
                      {isAdmin && p.zustand === "spaeter" && <> · <button onClick={() => onEigeneWerte(p)} className="text-blue-600 hover:underline">jetzt bearbeiten</button></>}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      )}

      {q.version && (
        <p className="mt-4 text-xs text-slate-500">
          Datenquelle <a href={q.url.replace(/\/?$/, "/") + "v1/index.json"} target="_blank" rel="noreferrer" className="underline">netzentgelte-at</a>,
          Stand {q.version}, zuletzt geprüft {datum(q.zuletzt_geprueft ?? undefined)}, abgerufen {zeit(q.geladen_am)}.
          {q.fehler && <span className="text-amber-700"> Letzter Abruf fehlgeschlagen ({zeit(q.versucht_am)}); es gilt der Stand davor.</span>}
          {isAdmin && <> <button disabled={busy} onClick={aktualisieren} className="text-blue-600 hover:underline disabled:opacity-50">Jetzt abrufen</button></>}
          {q.hinweis && <span className="block">{q.hinweis}</span>}
        </p>
      )}
    </section>
  );
}

function PaketKarte({ p, isAdmin, busy, onUebernehmen, onSpaeter, onEigene, gemeinschaft }: {
  p: NetzPaket; isAdmin: boolean; busy: boolean; gemeinschaft: string;
  onUebernehmen: () => void; onSpaeter: () => void; onEigene: () => void;
}) {
  const b = p.bisher;
  const zeilen: { label: string; alt: string; neu: string; geaendert: boolean }[] = [];
  const add = (label: string, alt: number | undefined, neu: number | null, fmt: (v: number) => string) => {
    if (neu == null) return;
    zeilen.push({ label, alt: alt == null ? "–" : fmt(alt), neu: fmt(neu), geaendert: alt == null || Math.abs(alt - neu) > 1e-6 });
  };
  add("Netznutzung, Arbeitspreis", b?.netz_arbeit_ct_kwh, p.netz_arbeit_ct_kwh, ct);
  add("Netzverlust", b?.netz_verlust_ct_kwh, p.netz_verlust_ct_kwh, ct);
  add("Pauschale (fix)", b?.netz_fix_eur_jahr, p.pauschale_eur_jahr, (v) => `${eur(v)}/Jahr`);
  add(`Ermäßigung ${GEMEINSCHAFT[gemeinschaft] ?? "EEG"} auf den Arbeitspreis`, b?.netz_reduktion_pct, p.netz_reduktion_pct, (v) => pct(v));
  const entwurf = p.status === "entwurf";
  return (
    <div className={`mt-4 rounded-lg border px-4 py-3 ${entwurf ? "border-slate-200 bg-slate-50" : "border-amber-300 bg-amber-50"}`}>
      <p className="text-sm font-semibold text-slate-900">
        {entwurf ? "Entwurf: " : ""}Neue Netzentgelte ab {datum(p.gueltig_ab)}
      </p>
      <p className="text-xs text-slate-600">
        Quelle: {p.quellen.map((q, i) => (
          <span key={i}>{i > 0 && "; "}<a href={q.url} target="_blank" rel="noreferrer" className="underline">{q.bgbl || q.titel}</a>, {q.fundstelle}</span>
        ))}
        {entwurf && " – noch nicht kundgemacht, nur zur Vorschau."}
      </p>
      <table className="mt-2 w-full text-sm">
        <thead><tr className="text-left text-xs text-slate-500"><th className="py-1">Wert (netto)</th><th className="text-right">bisher{b?.gueltig_ab ? ` (ab ${datum(b.gueltig_ab)})` : ""}</th><th className="text-right">neu</th></tr></thead>
        <tbody className="divide-y divide-slate-200/70">
          {zeilen.map((z) => (
            <tr key={z.label}><td className="py-1">{z.label}</td><td className="text-right text-slate-500">{z.alt}</td><td className={`text-right ${z.geaendert ? "font-semibold" : ""}`}>{z.neu}</td></tr>
          ))}
        </tbody>
      </table>
      {(p.hinweise.length > 0 || p.anmerkungen.length > 0) && (
        <ul className="mt-2 list-disc pl-5 text-xs text-slate-600">
          {p.hinweise.map((h) => <li key={h}>{h}</li>)}
          {p.anmerkungen.map((h) => <li key={h}>{h}</li>)}
        </ul>
      )}
      {isAdmin ? (
        <div className="mt-3 flex flex-wrap gap-2">
          {!entwurf && <button disabled={busy} onClick={onUebernehmen} className="rounded bg-blue-600 px-3 py-1.5 text-sm text-white hover:bg-blue-700 disabled:opacity-50">Übernehmen</button>}
          <button disabled={busy} onClick={onEigene} className="rounded border border-slate-300 bg-white px-3 py-1.5 text-sm hover:bg-slate-50 disabled:opacity-50">Eigene Werte eintragen</button>
          <button disabled={busy} onClick={onSpaeter} className="rounded border border-slate-300 bg-white px-3 py-1.5 text-sm hover:bg-slate-50 disabled:opacity-50">Später</button>
        </div>
      ) : (
        <p className="mt-2 text-xs text-slate-500">Übernehmen können Administratoren.</p>
      )}
      <p className="mt-2 text-xs text-slate-500">
        {entwurf
          ? "Bis zur Kundmachung rechnet der Kostenvergleich mit den bisherigen Werten. „Später“ blendet die Meldung 7 Tage aus."
          : "„Übernehmen“ legt ab diesem Tag eine Zeile in den Referenzwerten an (übrige Werte wie bisher). Bis dahin rechnet der Kostenvergleich mit den bisherigen Werten. „Später“ blendet die Meldung 7 Tage aus, höchstens bis zum Stichtag."}
      </p>
    </div>
  );
}
