"use client";

// Netzentgelte und Abgaben aus der gemeinsamen Datenquelle „netzentgelte-at“ (API: handler/kostenvergleich_netzentgelte.go).
// Neue Werte werden nur gemeldet: die EEG übernimmt sie, trägt eigene Werte ein oder verschiebt die Meldung.
// Je Netzbereich der EEG (aus der Netzbetreiber-Kennung der Zählpunktnummern) eine eigene Auswahl und eigene Meldungen.

import { useCallback, useEffect, useState } from "react";
import type { KVTarif } from "@/lib/kostenvergleich";
import { ct, eur } from "@/lib/kostenvergleich";

interface Quelle { titel: string; bgbl?: string; fundstelle: string; url: string }
export interface NetzPaket {
  fingerprint: string; gueltig_ab: string; status: "in_kraft" | "entwurf";
  netz_arbeit_ct_kwh: number | null; netz_verlust_ct_kwh: number | null; pauschale_eur_jahr: number | null;
  leistungspreis_ct_kw: number | null; leistungspreis_zeitraum?: string; netz_reduktion_pct: number | null;
  elektrizitaetsabgabe_ct_kwh: number | null; elektrizitaetsabgabe_nicht_haushalt_ct_kwh?: number | null; foerderbeitrag_ct_kwh: number | null; foerderpauschale_eur_jahr: number | null;
  quellen: Quelle[]; anmerkungen: string[];
  zustand: "offen" | "spaeter" | "uebernommen" | "eigene" | "abgedeckt" | "entwurf";
  entscheidung?: { entscheidung: string; spaeter_bis?: string; von: string; am: string };
  bisher: {
    gueltig_ab?: string; netzbereich: string; netz_arbeit_ct_kwh: number; netz_verlust_ct_kwh: number; netz_fix_eur_jahr: number; netz_reduktion_pct: number;
    elektrizitaetsabgabe_ct_kwh: number; elektrizitaetsabgabe_nicht_haushalt_ct_kwh?: number; foerderbeitrag_ct_kwh: number; foerderpauschale_eur_jahr: number;
  } | null;
  vorlage: KVTarif; vorlage_netz_reduktion_pct: number | null; vorlage_lieferant_name: string; vorlage_produkt_name: string;
  hinweise: string[];
}
interface Option { wert: string; label: string }
interface Auswahl { netzbereich: string; netzebene: number; tarifart: string }
interface Bereich {
  netzbereich: string; label: string; haupt: boolean; zeilen_netzbereich: string;
  abweichend: boolean; zeilen_netzebene: number; zeilen_tarifart: string;
  auswahl: Auswahl; wirksam: Auswahl; netzebenen: number[]; tarifarten: Option[];
  netzbetreiber: { kennung: string; name: string; zaehlpunkte: number; eigene_zuordnung: boolean }[];
  zaehlpunkte: number; pakete: NetzPaket[]; offen_anzahl: number;
  kontrolle?: string[];
}
interface Antwort {
  quelle: {
    aktiv: boolean; url: string; version: string; geladen_am?: string; versucht_am?: string; fehler: string;
    zuletzt_geprueft?: string; letzte_aenderung?: string; hinweis: string;
    offene_verordnungen: { bgbl: string; titel: string; datum: string; url: string }[];
  };
  auswahl: Auswahl; vorschlag_netzbereich: string; gemeinschaft: string;
  netzbereiche: Option[]; bereiche: Bereich[];
  unbekannte_netzbetreiber: { kennung: string; zaehlpunkte: number; vorschlag: string }[];
  offen_anzahl: number;
}
/** Ziel für „Eigene Werte eintragen“: Netzbereich der Referenzwert-Zeile ('' = allgemein) und sein Name. */
export interface EigeneZiel { netzbereich: string; netzebene: number; tarifart: string; label: string }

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
  offen: "offen", spaeter: "später", uebernommen: "übernommen", eigene: "eigene Werte", abgedeckt: "bereits erfasst", entwurf: "Entwurf",
};
const GEMEINSCHAFT: Record<string, string> = { lokal: "EEG lokal", regional: "EEG regional" };

export default function NetzentgelteHinweis({ eegId, isAdmin, neuLaden, onGeaendert, onEigeneWerte, onNetzbereiche }: {
  eegId: string; isAdmin: boolean; neuLaden: number;
  onGeaendert: () => void;
  onEigeneWerte: (p: NetzPaket, ziel: EigeneZiel) => void;
  onNetzbereiche?: (o: Option[]) => void;
}) {
  const base = `/api/eegs/${eegId}/kostenvergleich/netzentgelte`;
  const [d, setD] = useState<Antwort | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  // Hauptnetzbereich, solange es noch keine Zählpunkte gibt.
  const [bereich, setBereich] = useState("");
  const [zuordnung, setZuordnung] = useState<Record<string, string>>({});

  const laden = useCallback(async () => {
    try { setD(await api(base)); } catch (e) { setErr((e as Error).message); }
  }, [base]);
  useEffect(() => { laden(); }, [laden, neuLaden]);
  useEffect(() => {
    if (!d) return;
    setBereich(d.auswahl.netzbereich || d.vorschlag_netzbereich || "");
    setZuordnung(Object.fromEntries(d.unbekannte_netzbetreiber.map((u) => [u.kennung, u.vorschlag])));
    onNetzbereiche?.(d.netzbereiche);
  }, [d, onNetzbereiche]);

  async function aktion(fn: () => Promise<Antwort>, geaendert = false) {
    setErr(null); setBusy(true);
    try { setD(await fn()); if (geaendert) onGeaendert(); } catch (e) { setErr((e as Error).message); } finally { setBusy(false); }
  }
  const auswahlSpeichern = (a: Auswahl, haupt: boolean) =>
    aktion(() => api(`${base}/auswahl`, { method: "PUT", body: JSON.stringify({ ...a, haupt }) }));
  const zuordnen = (kennung: string, netzbereich: string) =>
    aktion(() => api(`${base}/netzbetreiber`, { method: "PUT", body: JSON.stringify({ kennung, netzbereich }) }), true);
  const uebernehmen = (p: NetzPaket) => aktion(() => api(`${base}/${p.fingerprint}/uebernehmen`, { method: "POST" }), true);
  const spaeter = (p: NetzPaket) => aktion(() => api(`${base}/${p.fingerprint}/spaeter`, { method: "POST" }));
  const aktualisieren = () => aktion(() => api(`${base}/aktualisieren`, { method: "POST" }));

  if (!d) return err ? <p className="text-sm text-red-600">{err}</p> : null;
  const q = d.quelle;
  const card = "rounded-xl border border-slate-200 bg-white p-6";
  const mehrere = d.bereiche.length > 1;

  return (
    <section className={card}>
      <h2 className="text-base font-semibold text-slate-900">Netzentgelte und Abgaben aus der gemeinsamen Datenquelle</h2>
      <p className="mt-1 text-xs text-slate-500">
        Werte aus den Verordnungen, mit „gültig ab“ und Quelle. Neue Werte werden hier gemeldet und erst übernommen, wenn die EEG das bestätigt.
        Den Netzbereich erkennt das Tool an der Zählpunktnummer (Netzbetreiber).
      </p>

      {!q.aktiv && <p className="mt-3 text-sm text-slate-600">Am Server abgeschaltet (NETZENTGELTE_URL=off). Werte über „Eigene Werte eintragen“ erfassen.</p>}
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
          Bis dahin gelten die bisher übernommenen Werte.
        </div>
      )}

      {d.unbekannte_netzbetreiber.length > 0 && (
        <div className="mt-4 rounded-lg border border-amber-300 bg-amber-50 px-4 py-3">
          <p className="text-sm font-semibold text-slate-900">Netzbetreiber ohne Netzbereich</p>
          <p className="text-xs text-slate-600">
            Diese Netzbetreiber kennt die Datenquelle noch nicht. Bitte einmal den Netzbereich wählen, das gilt dann für alle EEGs der Organisation.
            Bis dahin rechnet der Kostenvergleich für Mitglieder mit diesen Zählpunkten nicht.
          </p>
          <div className="mt-2 space-y-2">
            {d.unbekannte_netzbetreiber.map((u) => (
              <div key={u.kennung} className="flex flex-wrap items-end gap-2 text-sm">
                <span className="min-w-[12rem] font-mono">{u.kennung} <span className="font-sans text-slate-500">({u.zaehlpunkte} Zählpunkt{u.zaehlpunkte === 1 ? "" : "e"})</span></span>
                <select className="rounded border border-slate-300 px-2 py-1 text-sm" value={zuordnung[u.kennung] ?? ""} disabled={!isAdmin}
                  onChange={(e) => setZuordnung({ ...zuordnung, [u.kennung]: e.target.value })}>
                  <option value="">bitte wählen</option>
                  {d.netzbereiche.map((o) => <option key={o.wert} value={o.wert}>{o.label}{o.wert === u.vorschlag ? " (laut PLZ)" : ""}</option>)}
                </select>
                {isAdmin && (
                  <button disabled={busy || !zuordnung[u.kennung]} onClick={() => zuordnen(u.kennung, zuordnung[u.kennung])}
                    className="rounded bg-blue-600 px-3 py-1 text-sm text-white hover:bg-blue-700 disabled:opacity-50">Zuordnen</button>
                )}
              </div>
            ))}
          </div>
        </div>
      )}

      {q.version && d.bereiche.length === 0 && (
        <div className="mt-4">
          <p className="text-sm text-slate-700">Noch keine Zählpunkte mit bekanntem Netzbetreiber. Netzbereich der EEG wählen:</p>
          <div className="mt-2 flex flex-wrap items-end gap-2">
            <select className="rounded border border-slate-300 px-2 py-1 text-sm" value={bereich} onChange={(e) => setBereich(e.target.value)} disabled={!isAdmin}>
              <option value="">bitte wählen</option>
              {d.netzbereiche.map((o) => <option key={o.wert} value={o.wert}>{o.label}{o.wert === d.vorschlag_netzbereich ? " (laut PLZ)" : ""}</option>)}
            </select>
            {isAdmin && (
              <button disabled={busy || !bereich} onClick={() => auswahlSpeichern({ netzbereich: bereich, netzebene: 7, tarifart: "" }, true)}
                className="rounded bg-blue-600 px-3 py-1 text-sm text-white hover:bg-blue-700 disabled:opacity-50">Speichern</button>
            )}
          </div>
        </div>
      )}

      {d.bereiche.map((b) => (
        <BereichAbschnitt key={`${b.netzbereich}|${b.zeilen_netzebene}|${b.zeilen_tarifart}`} b={b} d={d} mehrere={mehrere} isAdmin={isAdmin} busy={busy}
          onAuswahl={(a) => auswahlSpeichern(a, b.haupt)}
          onHaupt={(neu) => auswahlSpeichern({ netzbereich: neu, netzebene: 7, tarifart: "" }, true)}
          onUebernehmen={uebernehmen} onSpaeter={spaeter}
          onEigene={(p) => onEigeneWerte(p, { netzbereich: b.zeilen_netzbereich, netzebene: b.zeilen_netzebene, tarifart: b.zeilen_tarifart, label: b.abweichend ? `${b.label}, Netzebene ${b.zeilen_netzebene}` : b.label })} />
      ))}
      {err && <p className="mt-3 text-sm text-red-600">{err}</p>}

      {q.version && d.bereiche.length > 0 && (
        <p className="mt-4 text-xs text-slate-500">
          {d.gemeinschaft ? `Ermäßigung für ${GEMEINSCHAFT[d.gemeinschaft]} (aus Gemeinschaftstyp und ECType).` : "Für diesen Gemeinschaftstyp gibt es keine Ermäßigung auf das Netzentgelt."}
          {mehrere && " Die Werte des Hauptnetzbereichs gelten allgemein; jeder weitere Netzbereich und jede eigene Netzebene bekommt eigene Referenzwerte, mit denen die betroffenen Mitglieder gerechnet werden."}
        </p>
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

function BereichAbschnitt({ b, d, mehrere, isAdmin, busy, onAuswahl, onHaupt, onUebernehmen, onSpaeter, onEigene }: {
  b: Bereich; d: Antwort; mehrere: boolean; isAdmin: boolean; busy: boolean;
  onAuswahl: (a: Auswahl) => void; onHaupt: (netzbereich: string) => void;
  onUebernehmen: (p: NetzPaket) => void; onSpaeter: (p: NetzPaket) => void; onEigene: (p: NetzPaket) => void;
}) {
  const [hauptNeu, setHauptNeu] = useState(b.netzbereich);
  const [ebene, setEbene] = useState(b.auswahl.netzebene || 7);
  const [art, setArt] = useState(b.auswahl.tarifart);
  const [alleZeigen, setAlleZeigen] = useState(false);
  useEffect(() => { setHauptNeu(b.netzbereich); setEbene(b.auswahl.netzebene || 7); setArt(b.auswahl.tarifart); }, [b]);

  const offen = b.pakete.filter((p) => p.zustand === "offen");
  const entwuerfe = b.pakete.filter((p) => p.zustand === "entwurf");
  const uebrige = b.pakete.filter((p) => p.zustand !== "offen" && p.zustand !== "entwurf").slice().reverse();
  const geaendert = ebene !== b.auswahl.netzebene || art !== b.auswahl.tarifart;
  const ebeneGleich = ebene === b.auswahl.netzebene;

  return (
    <div className={mehrere ? "mt-5 border-t border-slate-200 pt-4" : "mt-4"}>
      <div className="flex flex-wrap items-baseline gap-x-2">
        <h3 className="text-sm font-semibold text-slate-900">
          Netzbereich {b.label}{b.abweichend && `, Netzebene ${b.zeilen_netzebene}`}
        </h3>
        {b.abweichend ? (
          <span className="text-xs text-slate-500">
            {b.zaehlpunkte} Zählpunkt{b.zaehlpunkte === 1 ? "" : "e"} mit eigener Netzebene ({b.tarifarten.find((o) => o.wert === b.wirksam.tarifart)?.label ?? b.wirksam.tarifart}), eigene Referenzwerte. Festgelegt beim Mitglied.
          </span>
        ) : mehrere && <span className="text-xs text-slate-500">{b.haupt ? "Hauptnetzbereich, allgemeine Referenzwerte" : "eigene Referenzwerte"}</span>}
      </div>
      {b.netzbetreiber.length > 0 && (
        <p className="text-xs text-slate-500">
          {b.netzbetreiber.map((n, i) => (
            <span key={n.kennung}>{i > 0 && "; "}{n.name || n.kennung} ({n.kennung}, {n.zaehlpunkte} Zählpunkt{n.zaehlpunkte === 1 ? "" : "e"}{n.eigene_zuordnung ? ", von Hand zugeordnet" : ""})</span>
          ))}
        </p>
      )}

      {offen.map((p) => <PaketKarte key={p.fingerprint} p={p} isAdmin={isAdmin} busy={busy}
        onUebernehmen={() => onUebernehmen(p)} onSpaeter={() => onSpaeter(p)} onEigene={() => onEigene(p)} gemeinschaft={d.gemeinschaft} />)}

      {entwuerfe.map((p) => (
        <p key={p.fingerprint} className="mt-3 rounded bg-slate-50 px-3 py-2 text-sm text-slate-700">
          Entwurf der Verordnung für Werte ab {datum(p.gueltig_ab)} liegt vor
          {p.quellen[0] && <> (<a href={p.quellen[0].url} target="_blank" rel="noreferrer" className="underline">{p.quellen[0].bgbl || p.quellen[0].titel}</a>)</>}.
          {" "}Die Werte erscheinen hier zum Übernehmen, sobald die Verordnung kundgemacht ist.
        </p>
      ))}

      {(b.kontrolle?.length ?? 0) > 0 && (
        <div className="mt-3 rounded bg-amber-50 px-3 py-2 text-sm text-amber-800">
          Kontrolle mit dem letzten Abruf aus dem E-Control-Tarifkalkulator (Netzebene 7):
          <ul className="mt-1 list-disc pl-5">{b.kontrolle!.map((k) => <li key={k}>{k}</li>)}</ul>
        </div>
      )}

      {!b.abweichend && <div className="mt-3 grid gap-3 sm:grid-cols-3">
        {b.haupt && (
          <label className="text-sm text-slate-700">Hauptnetzbereich
            <select className={inp} value={hauptNeu} onChange={(e) => setHauptNeu(e.target.value)} disabled={!isAdmin}>
              {d.netzbereiche.map((o) => <option key={o.wert} value={o.wert}>{o.label}</option>)}
            </select>
          </label>
        )}
        <label className="text-sm text-slate-700">Netzebene (Vorgabe)
          <select className={inp} value={ebene} onChange={(e) => { setEbene(Number(e.target.value)); setArt(""); }} disabled={!isAdmin}>
            {[1, 2, 3, 4, 5, 6, 7].map((n) => <option key={n} value={n}>Netzebene {n}{n === 7 ? " (Haushalte)" : ""}</option>)}
          </select>
        </label>
        <label className="text-sm text-slate-700">Tarifart (Vorgabe)
          <select className={inp} value={art} onChange={(e) => setArt(e.target.value)} disabled={!isAdmin || !ebeneGleich}>
            <option value="">automatisch{b.wirksam.tarifart && ebeneGleich ? ` (${b.tarifarten.find((o) => o.wert === b.wirksam.tarifart)?.label ?? b.wirksam.tarifart})` : ""}</option>
            {ebeneGleich && b.tarifarten.map((o) => <option key={o.wert} value={o.wert}>{o.label}</option>)}
          </select>
        </label>
        <p className="text-xs text-slate-500 sm:col-span-3">Netzebene und Tarifart gelten für alle Zählpunkte dieses Netzbereichs, die beim Mitglied keine eigene Netzebene haben.</p>
      </div>}
      {isAdmin && b.haupt && hauptNeu !== b.netzbereich && (
        <button disabled={busy} onClick={() => onHaupt(hauptNeu)} className="mt-2 rounded bg-blue-600 px-3 py-1.5 text-sm text-white hover:bg-blue-700 disabled:opacity-50">Hauptnetzbereich ändern</button>
      )}
      {isAdmin && geaendert && hauptNeu === b.netzbereich && (
        <button disabled={busy} onClick={() => onAuswahl({ netzbereich: b.netzbereich, netzebene: ebene, tarifart: art })}
          className="mt-2 rounded bg-blue-600 px-3 py-1.5 text-sm text-white hover:bg-blue-700 disabled:opacity-50">Auswahl speichern</button>
      )}
      {offen.length === 0 && <p className="mt-2 text-sm text-green-700">Keine neuen Werte für diese Auswahl.</p>}

      {uebrige.length > 0 && (
        <div className="mt-3">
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
                      {isAdmin && p.zustand === "spaeter" && <> · <button onClick={() => onEigene(p)} className="text-blue-600 hover:underline">jetzt bearbeiten</button></>}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      )}
    </div>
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
  const jahr = (v: number) => `${eur(v)}/Jahr`;
  add("Netznutzung, Arbeitspreis", b?.netz_arbeit_ct_kwh, p.netz_arbeit_ct_kwh, ct);
  add("Netzverlust", b?.netz_verlust_ct_kwh, p.netz_verlust_ct_kwh, ct);
  add("Pauschale (fix)", b?.netz_fix_eur_jahr, p.pauschale_eur_jahr, jahr);
  add(`Ermäßigung ${GEMEINSCHAFT[gemeinschaft] ?? "EEG"} auf den Arbeitspreis`, b?.netz_reduktion_pct, p.netz_reduktion_pct, (v) => pct(v));
  add(p.elektrizitaetsabgabe_nicht_haushalt_ct_kwh != null ? "Elektrizitätsabgabe, Haushalte" : "Elektrizitätsabgabe",
    b?.elektrizitaetsabgabe_ct_kwh, p.elektrizitaetsabgabe_ct_kwh, ct);
  add("Elektrizitätsabgabe, Unternehmen u. ä.", b?.elektrizitaetsabgabe_nicht_haushalt_ct_kwh || undefined, p.elektrizitaetsabgabe_nicht_haushalt_ct_kwh ?? null, ct);
  add("Erneuerbaren-Förderbeitrag", b?.foerderbeitrag_ct_kwh, p.foerderbeitrag_ct_kwh, ct);
  add("Förderpauschale und Förderbeitrag je Zählpunkt", b?.foerderpauschale_eur_jahr, p.foerderpauschale_eur_jahr, jahr);
  return (
    <div className="mt-3 rounded-lg border border-amber-300 bg-amber-50 px-4 py-3">
      <p className="text-sm font-semibold text-slate-900">
        Neue Werte ab {datum(p.gueltig_ab)}
      </p>
      <p className="text-xs text-slate-600">
        Quelle: {p.quellen.map((q, i) => (
          <span key={i}>{i > 0 && "; "}<a href={q.url} target="_blank" rel="noreferrer" className="underline">{q.bgbl || q.titel}</a>, {q.fundstelle}</span>
        ))}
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
          <button disabled={busy} onClick={onUebernehmen} className="rounded bg-blue-600 px-3 py-1.5 text-sm text-white hover:bg-blue-700 disabled:opacity-50">Übernehmen</button>
          <button disabled={busy} onClick={onEigene} className="rounded border border-slate-300 bg-white px-3 py-1.5 text-sm hover:bg-slate-50 disabled:opacity-50">Eigene Werte eintragen</button>
          <button disabled={busy} onClick={onSpaeter} className="rounded border border-slate-300 bg-white px-3 py-1.5 text-sm hover:bg-slate-50 disabled:opacity-50">Später</button>
        </div>
      ) : (
        <p className="mt-2 text-xs text-slate-500">Übernehmen können Administratoren.</p>
      )}
      <p className="mt-2 text-xs text-slate-500">
        „Übernehmen“ legt ab diesem Tag eine Zeile mit Netzentgelten und Abgaben an; Lieferant und Einspeisung bleiben in ihren eigenen Zeilen. Ohne übernommene Werte rechnet der Kostenvergleich ab diesem Tag nicht. „Später“ blendet die Meldung 7 Tage aus, höchstens bis zum Stichtag.
      </p>
    </div>
  );
}
