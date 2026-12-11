"use client";

// Darstellung des Kostenvergleichs mit und ohne EEG — gemeinsam für die Karte auf der
// Mitgliedsseite (Verwaltung) und den Portal-Tab „Kosten“.

import { Fragment, useState } from "react";
import {
  KVAntwort, KVKosten, KVVertrag, KVVariante, KVSpanne, KVQuellen, ECONTROL_HAFTUNG, VARIANTE_KURZ, eur, kwh, ct, monatName,
  herkunftText, nurEControl,
} from "@/lib/kostenvergleich";

// Quellenangaben je Baustein: woher Lieferant, Einspeisung, Netz und Marktwerte stammen und
// was eigene Berechnung ist. Bei Werten aus dem Tarifkalkulator zusätzlich der von E-Control
// verlangte Hinweis mit Link und Haftungsausschluss.
export function QuellenAngaben({ quellen, econtrol, erzeuger, verbraucher, wir }: {
  quellen?: KVQuellen; econtrol: boolean; erzeuger: boolean; verbraucher: boolean; wir?: boolean;
}) {
  const eigen = wir ? "Vertrag des Mitglieds" : "Ihre eigene Angabe";
  const zeilen: [string, string][] = [];
  if (verbraucher) zeilen.push(["Stromlieferant", herkunftText(quellen?.lieferant, eigen)]);
  if (erzeuger) zeilen.push(["Einspeisung (Abnehmer)", herkunftText(quellen?.einspeisung, eigen)]);
  zeilen.push(["Netzentgelte und Abgaben", herkunftText(quellen?.netz, eigen)]);
  if (quellen && quellen.markt.length > 0) {
    zeilen.push(["Durchschnitt und günstigstes Angebot", `eigene Berechnung auf Grundlage: ${herkunftText(quellen.markt, eigen)}`]);
  }
  zeilen.push(["Aufteilung, Ersparnis und Vergleich", "eigene Berechnung der Energiegemeinschaft auf Grundlage dieser Werte, der Messdaten und der eigenen Abrechnung"]);
  const test = quellen && [...quellen.lieferant, ...quellen.einspeisung, ...quellen.markt].some((h) => h.testumgebung);
  return (
    <div className="space-y-1">
      <p className="font-medium text-slate-600">Quellen</p>
      <ul className="space-y-0.5">
        {zeilen.filter(([, t]) => t).map(([k, t]) => <li key={k}><span className="text-slate-600">{k}:</span> {t}</li>)}
      </ul>
      {test && <p className="text-amber-700">Werte aus der Testumgebung des Tarifkalkulators: nur zum Ausprobieren, nicht für Mitglieder.</p>}
      {econtrol && (
        <>
          <p>
            <a href="https://www.e-control.at/tarifkalkulator" target="_blank" rel="noopener noreferrer" className="font-medium text-slate-700 underline">
              Datenquelle: E-Control Tarifkalkulator
            </a>
          </p>
          <p>{ECONTROL_HAFTUNG}</p>
        </>
      )}
    </div>
  );
}

// Schwankungsbreite: Vorteil durch die EEG gegenüber verschiedenen Vergleichstarifen.
export function SpanneAnzeige({ varianten, spanne, erzeuger, verbraucher, wir, quellen }: {
  varianten: KVVariante[]; spanne?: KVSpanne; erzeuger: boolean; verbraucher: boolean; wir?: boolean; quellen?: KVQuellen;
}) {
  const marktEC = nurEControl(quellen?.markt);
  if (varianten.length === 0) return null;
  const nurEine = !spanne || spanne.min_vorteil_eur === spanne.max_vorteil_eur;
  return (
    <section className="space-y-3">
      <h3 className="text-base font-semibold text-slate-900">Schwankungsbreite je nach Vergleichstarif</h3>
      {spanne && !nurEine && (
        <p className="rounded-lg bg-emerald-50 px-4 py-3 text-sm text-slate-800">
          {wir ? "Vorteil der Mitglieder" : "Ihr Vorteil"} durch die EEG liegt je nach Vergleichstarif zwischen{" "}
          <strong>{eur(spanne.min_vorteil_eur)}</strong> ({VARIANTE_KURZ[spanne.min_key] ?? spanne.min_key}) und{" "}
          <strong>{eur(spanne.max_vorteil_eur)}</strong> ({VARIANTE_KURZ[spanne.max_key] ?? spanne.max_key}).
        </p>
      )}
      <div className="overflow-x-auto">
        <table className="w-full min-w-[520px] text-sm">
          <thead>
            <tr className="text-left text-xs text-slate-500">
              <th className="py-1 font-medium">Verglichen mit</th>
              {verbraucher && <><th className="py-1 text-right font-medium">ohne EEG</th><th className="py-1 text-right font-medium">mit EEG</th><th className="py-1 text-right font-medium">Ersparnis</th></>}
              {erzeuger && <th className="py-1 text-right font-medium">Mehrerlös</th>}
              <th className="py-1 text-right font-medium">Vorteil</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-100">
            {varianten.map((v) => (
              <tr key={v.key} className={v.vollstaendig ? "" : "text-slate-400"}>
                <td className="py-1">{v.label}{!v.vollstaendig && " (nicht für alle Monate)"}</td>
                {verbraucher && <><td className="text-right">{eur(v.bezug_ohne_eeg_eur)}</td><td className="text-right">{eur(v.bezug_mit_eeg_eur)}</td><td className="text-right">{eur(v.ersparnis_eur)}</td></>}
                {erzeuger && <td className="text-right">{eur(v.mehrerloes_eur)}</td>}
                <td className="text-right font-semibold">{eur(v.vorteil_eur)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className="text-xs text-slate-500">
        {marktEC ? (
          <>
            Durchschnitt und günstigstes Angebot: eigene Berechnung aus allen im E-Control Tarifkalkulator berechenbaren Produkten im
            Netzgebiet (Abfrage für einen Haushalt mit 3.500 kWh im Jahr; ohne Produkte, deren Preis sich nicht berechnen lässt, etwa
            an den Börsenpreis gebundene). Bei der Einspeisung die höchste bzw. durchschnittliche Vergütung.{" "}
          </>
        ) : (
          <>Durchschnitt und günstigstes Angebot: Werte, die die Energiegemeinschaft eingetragen hat. </>
        )}
        Je günstiger der Vergleichstarif, desto kleiner die Ersparnis.
      </p>
    </section>
  );
}

const FARBEN = {
  lieferant: "bg-orange-200 border-orange-400",
  netz: "bg-emerald-200 border-emerald-400",
  abgaben: "bg-slate-300 border-slate-500",
  eeg: "bg-blue-200 border-blue-500",
  abnehmer: "bg-amber-200 border-amber-400",
};

function Balken({ label, k, max }: { label: string; k: KVKosten; max: number }) {
  const teile: { key: keyof typeof FARBEN; name: string; v: number }[] = [
    { key: "lieferant", name: "Lieferant", v: k.lieferant_eur },
    { key: "netz", name: "Netz", v: k.netz_eur },
    { key: "abgaben", name: "Abgaben", v: k.abgaben_eur },
    { key: "eeg", name: "EEG", v: k.eeg_eur },
  ];
  return (
    <div className="flex items-center gap-3">
      <div className="w-20 shrink-0 text-sm text-slate-700">{label}</div>
      <div className="flex h-7 flex-1 overflow-hidden rounded">
        {teile.filter((t) => t.v > 0).map((t) => {
          const pct = max > 0 ? (t.v / max) * 100 : 0;
          return (
            <div
              key={t.key}
              className={`${FARBEN[t.key]} flex items-center justify-center border text-xs text-slate-800`}
              style={{ width: `${pct}%` }}
              title={`${t.name}: ${eur(t.v)}`}
            >
              {pct > 14 ? `${t.name} ${eur(t.v)}` : pct > 6 ? t.name : ""}
            </div>
          );
        })}
      </div>
      <div className="w-24 shrink-0 text-right text-sm font-semibold text-slate-900">{eur(k.summe_eur)}</div>
    </div>
  );
}

function Kachel({ titel, wert, betont, unter }: { titel: string; wert: string; betont?: boolean; unter?: string }) {
  return (
    <div className={`rounded-lg border p-4 ${betont ? "border-blue-500 bg-blue-50" : "border-slate-200 bg-white"}`}>
      <div className="text-xs text-slate-500">{titel}</div>
      <div className="mt-1 text-2xl font-semibold text-slate-900">{wert}</div>
      {unter && <div className="mt-1 text-xs text-slate-500">{unter}</div>}
    </div>
  );
}

const QUELLE: Record<string, string> = {
  mitglied: "eigene Angabe",
  richtwert: "Richtwert",
  fehlt: "fehlt",
};

function zahl(s: string): number | null {
  const t = s.trim().replace(",", ".");
  if (t === "") return null;
  const n = Number(t);
  return Number.isFinite(n) ? n : NaN;
}

function VertragFormular({
  vertrag, erzeuger, onSave,
}: { vertrag: KVVertrag; erzeuger: boolean; onSave: (v: KVVertrag) => Promise<string | null> }) {
  const f = (v: number | null) => (v == null ? "" : String(v).replace(".", ","));
  const [name, setName] = useState(vertrag.lieferant_name);
  const [produkt, setProdukt] = useState(vertrag.produkt_name);
  const [preis, setPreis] = useState(f(vertrag.lieferant_ct_kwh));
  const [grund, setGrund] = useState(f(vertrag.lieferant_grund_eur_jahr));
  const [einsp, setEinsp] = useState(f(vertrag.einspeise_ct_kwh));
  const [msg, setMsg] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function speichern(leeren = false) {
    const p = leeren ? null : zahl(preis), g = leeren ? null : zahl(grund), e = leeren ? null : zahl(einsp);
    if ([p, g, e].some((x) => Number.isNaN(x))) { setMsg("Bitte Zahlen eingeben, z. B. 24,5"); return; }
    setBusy(true);
    const err = await onSave({
      lieferant_name: leeren ? "" : name, produkt_name: leeren ? "" : produkt,
      lieferant_ct_kwh: p, lieferant_grund_eur_jahr: g, einspeise_ct_kwh: e,
    });
    setBusy(false);
    setMsg(err ?? "Gespeichert.");
    if (leeren && !err) { setName(""); setProdukt(""); setPreis(""); setGrund(""); setEinsp(""); }
  }

  const inp = "mt-1 w-full rounded border border-slate-300 px-2 py-1 text-sm";
  return (
    <div className="space-y-3">
      <p className="text-xs text-slate-500">Alle Preise netto (ohne Umsatzsteuer), wie sie im Vertrag bzw. Preisblatt stehen. Leer lassen = Richtwert verwenden.</p>
      <div className="grid gap-3 sm:grid-cols-2">
        <label className="text-sm text-slate-700">Lieferant<input className={inp} value={name} onChange={(e) => setName(e.target.value)} maxLength={100} /></label>
        <label className="text-sm text-slate-700">Produkt<input className={inp} value={produkt} onChange={(e) => setProdukt(e.target.value)} maxLength={150} /></label>
        <label className="text-sm text-slate-700">Energiepreis (ct/kWh netto)<input className={inp} inputMode="decimal" value={preis} onChange={(e) => setPreis(e.target.value)} /></label>
        <label className="text-sm text-slate-700">Grundpreis (€/Jahr netto)<input className={inp} inputMode="decimal" value={grund} onChange={(e) => setGrund(e.target.value)} /></label>
        {erzeuger && (
          <label className="text-sm text-slate-700">Einspeisevergütung Ihres Abnehmers (ct/kWh)<input className={inp} inputMode="decimal" value={einsp} onChange={(e) => setEinsp(e.target.value)} /></label>
        )}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <button disabled={busy} onClick={() => speichern()} className="rounded bg-blue-600 px-3 py-1.5 text-sm text-white hover:bg-blue-700 disabled:opacity-50">Speichern</button>
        <button disabled={busy} onClick={() => speichern(true)} className="rounded border border-slate-300 px-3 py-1.5 text-sm text-slate-700 hover:bg-slate-50 disabled:opacity-50">Zurück auf Richtwert</button>
        {msg && <span className="text-sm text-slate-600">{msg}</span>}
      </div>
    </div>
  );
}

export default function KostenvergleichAnsicht({
  data, jahre, onJahr, onVertrag, verwaltung,
}: {
  data: KVAntwort;
  jahre: number[];
  onJahr: (j: number) => void;
  onVertrag: (v: KVVertrag) => Promise<string | null>;
  verwaltung?: boolean;
}) {
  const [offen, setOffen] = useState<string | null>(null);
  const [formOffen, setFormOffen] = useState(false);
  const s = data.summe;
  const maxBezug = Math.max(s.bezug_ohne_eeg.summe_eur, s.bezug_mit_eeg.summe_eur);

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <label className="text-sm font-semibold text-slate-800">
          Jahr{" "}
          <select className="ml-1 rounded border border-slate-300 px-2 py-1 text-sm" value={data.jahr} onChange={(e) => onJahr(Number(e.target.value))}>
            {jahre.map((j) => <option key={j} value={j}>{j}</option>)}
          </select>
        </label>
        {data.von && data.bis && (
          <span className="text-xs text-slate-500">
            Zeitraum {new Date(data.von).toLocaleDateString("de-AT")} bis {new Date(data.bis).toLocaleDateString("de-AT")} (letzter vollständig gelieferter Tag)
          </span>
        )}
      </div>

      {!data.hat_daten ? (
        <p className="text-sm text-slate-600">Für dieses Jahr liegen noch keine Messdaten vor.</p>
      ) : (
        <>
          {data.verbraucher && (
            <section className="space-y-4">
              <h3 className="text-base font-semibold text-slate-900">Stromkosten (Bezug)</h3>
              <div className="grid gap-3 sm:grid-cols-3">
                <Kachel titel="Ohne EEG hätten Sie gezahlt" wert={eur(s.bezug_ohne_eeg.summe_eur)} />
                <Kachel titel="Mit EEG zahlen Sie" wert={eur(s.bezug_mit_eeg.summe_eur)} />
                <Kachel titel={s.ersparnis_eur >= 0 ? "Ihre Ersparnis durch die EEG" : "Mehrkosten mit EEG"} wert={eur(Math.abs(s.ersparnis_eur))} betont
                  unter={`${kwh(data.summe_mengen.eeg_bezug_kwh)} von ${kwh(data.summe_mengen.verbrauch_kwh)} aus der EEG`} />
              </div>
              <div className="space-y-2">
                <Balken label="Ohne EEG" k={s.bezug_ohne_eeg} max={maxBezug} />
                <Balken label="Mit EEG" k={s.bezug_mit_eeg} max={maxBezug} />
                <div className="flex flex-wrap gap-4 pl-[5.75rem] text-xs text-slate-600">
                  <span><span className={`mr-1 inline-block h-3 w-3 border align-middle ${FARBEN.lieferant}`} />Lieferant</span>
                  <span><span className={`mr-1 inline-block h-3 w-3 border align-middle ${FARBEN.netz}`} />Netzbetreiber</span>
                  <span><span className={`mr-1 inline-block h-3 w-3 border align-middle ${FARBEN.abgaben}`} />Steuern und Abgaben</span>
                  <span><span className={`mr-1 inline-block h-3 w-3 border align-middle ${FARBEN.eeg}`} />EEG</span>
                </div>
              </div>
              <table className="w-full text-sm">
                <thead><tr className="text-left text-xs text-slate-500"><th className="py-1 font-medium">Wer verrechnet</th><th className="py-1 text-right font-medium">ohne EEG</th><th className="py-1 text-right font-medium">mit EEG (sollte)</th></tr></thead>
                <tbody className="divide-y divide-slate-100">
                  <tr><td className="py-1">Stromlieferant</td><td className="text-right">{eur(s.bezug_ohne_eeg.lieferant_eur)}</td><td className="text-right">{eur(s.bezug_mit_eeg.lieferant_eur)}</td></tr>
                  <tr><td className="py-1">Netzbetreiber (Netzentgelte)</td><td className="text-right">{eur(s.bezug_ohne_eeg.netz_eur)}</td><td className="text-right">{eur(s.bezug_mit_eeg.netz_eur)}</td></tr>
                  <tr><td className="py-1">Steuern und Abgaben (auf der Netzrechnung)</td><td className="text-right">{eur(s.bezug_ohne_eeg.abgaben_eur)}</td><td className="text-right">{eur(s.bezug_mit_eeg.abgaben_eur)}</td></tr>
                  <tr><td className="py-1">Energiegemeinschaft</td><td className="text-right">–</td><td className="text-right">{eur(s.bezug_mit_eeg.eeg_eur)}</td></tr>
                  <tr className="font-semibold"><td className="py-1">Gesamt (brutto)</td><td className="text-right">{eur(s.bezug_ohne_eeg.summe_eur)}</td><td className="text-right">{eur(s.bezug_mit_eeg.summe_eur)}</td></tr>
                </tbody>
              </table>
            </section>
          )}

          {data.erzeuger && (
            <section className="space-y-4">
              <h3 className="text-base font-semibold text-slate-900">Einspeisung</h3>
              <div className="grid gap-3 sm:grid-cols-3">
                <Kachel titel="Ohne EEG hätten Sie erhalten" wert={eur(s.einspeisung_ohne_eeg.summe_eur)} unter="alles an Ihren Abnehmer" />
                <Kachel titel="Mit EEG erhalten Sie" wert={eur(s.einspeisung_mit_eeg.summe_eur)}
                  unter={`EEG ${eur(s.einspeisung_mit_eeg.eeg_eur)} + Abnehmer ${eur(s.einspeisung_mit_eeg.abnehmer_eur)}`} />
                <Kachel titel={s.mehrerloes_eur >= 0 ? "Mehrerlös durch die EEG" : "Mindererlös mit EEG"} wert={eur(Math.abs(s.mehrerloes_eur))} betont
                  unter={`${kwh(data.summe_mengen.eeg_einspeisung_kwh)} von ${kwh(data.summe_mengen.erzeugung_kwh)} an die EEG`} />
              </div>
            </section>
          )}

          {data.verbraucher && data.erzeuger && (
            <p className="rounded-lg bg-blue-50 px-4 py-3 text-sm text-slate-800">
              Insgesamt {s.vorteil_eur >= 0 ? "Vorteil" : "Nachteil"} durch die EEG: <strong>{eur(Math.abs(s.vorteil_eur))}</strong>
            </p>
          )}

          <SpanneAnzeige varianten={data.varianten ?? []} spanne={data.spanne} erzeuger={data.erzeuger} verbraucher={data.verbraucher} quellen={data.quellen} />

          <section>
            <h3 className="mb-2 text-base font-semibold text-slate-900">Je Monat</h3>
            <div className="overflow-x-auto">
              <table className="w-full min-w-[560px] text-sm">
                <thead>
                  <tr className="text-left text-xs text-slate-500">
                    <th className="py-1 font-medium">Monat</th>
                    {data.verbraucher && <><th className="py-1 text-right font-medium">Verbrauch</th><th className="py-1 text-right font-medium">aus EEG</th><th className="py-1 text-right font-medium">ohne EEG</th><th className="py-1 text-right font-medium">mit EEG</th></>}
                    {data.erzeuger && <th className="py-1 text-right font-medium">Einspeisung</th>}
                    <th className="py-1 text-right font-medium">Vorteil</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100">
                  {data.monate.map((m) => (
                    <Fragment key={m.monat}>
                      <tr className="cursor-pointer hover:bg-slate-50" onClick={() => setOffen(offen === m.monat ? null : m.monat)}>
                        <td className="py-1">
                          {offen === m.monat ? "▾" : "▸"} {monatName(m.monat)}
                          {m.ermaessigung_offen && <span className="ml-1 text-amber-700" title="Ohne Ermäßigung auf das Netzentgelt gerechnet, weil keine hinterlegt ist">*</span>}
                        </td>
                        {data.verbraucher && <>
                          <td className="text-right">{kwh(m.mengen.verbrauch_kwh)}</td>
                          <td className="text-right">{kwh(m.mengen.eeg_bezug_kwh)}</td>
                          <td className="text-right">{m.gerechnet ? eur(m.ergebnis.bezug_ohne_eeg.summe_eur) : "–"}</td>
                          <td className="text-right">{m.gerechnet ? eur(m.ergebnis.bezug_mit_eeg.summe_eur) : "–"}</td>
                        </>}
                        {data.erzeuger && <td className="text-right">{kwh(m.mengen.erzeugung_kwh)}</td>}
                        <td className="text-right font-medium">{m.gerechnet ? eur(m.ergebnis.vorteil_eur) : "nicht gerechnet"}</td>
                      </tr>
                      {offen === m.monat && m.gerechnet && (
                        <tr key={m.monat + "-d"} className="bg-slate-50 text-xs text-slate-600">
                          <td colSpan={7} className="px-2 py-2">
                            Lieferant {eur(m.ergebnis.bezug_ohne_eeg.lieferant_eur)} → {eur(m.ergebnis.bezug_mit_eeg.lieferant_eur)} ·
                            Netz {eur(m.ergebnis.bezug_ohne_eeg.netz_eur)} → {eur(m.ergebnis.bezug_mit_eeg.netz_eur)} ·
                            Abgaben {eur(m.ergebnis.bezug_ohne_eeg.abgaben_eur)} → {eur(m.ergebnis.bezug_mit_eeg.abgaben_eur)} ·
                            EEG {eur(m.ergebnis.bezug_mit_eeg.eeg_eur)}
                            {data.erzeuger && <> · Einspeisung: EEG {eur(m.ergebnis.einspeisung_mit_eeg.eeg_eur)}, Abnehmer {eur(m.ergebnis.einspeisung_ohne_eeg.abnehmer_eur)} → {eur(m.ergebnis.einspeisung_mit_eeg.abnehmer_eur)}</>}
                            {m.mengen.monatsanteil < 0.999 && <> · Teilmonat ({m.von} bis {m.bis})</>}
                          </td>
                        </tr>
                      )}
                    </Fragment>
                  ))}
                </tbody>
              </table>
            </div>
          </section>
        </>
      )}

      <section className="rounded-lg border border-slate-200 bg-slate-50 p-4 text-sm text-slate-700">
        <div className="flex flex-wrap items-start justify-between gap-2">
          <div className="space-y-1">
            <div>
              <strong>Lieferantenpreis:</strong>{" "}
              {data.lieferant.quelle === "fehlt" ? "fehlt" : <>{ct(data.lieferant.ct_kwh)}, Grundpreis {eur(data.lieferant.grund_eur_jahr)}/Jahr (netto) – {QUELLE[data.lieferant.quelle]}{data.lieferant.name ? `, ${data.lieferant.name}` : ""}{data.lieferant.produkt ? ` „${data.lieferant.produkt}“` : ""}</>}
            </div>
            {data.erzeuger && (
              <div><strong>Einspeisevergütung Abnehmer:</strong> {data.einspeisung.quelle === "fehlt" ? "fehlt" : `${ct(data.einspeisung.ct_kwh)} – ${QUELLE[data.einspeisung.quelle]}`}</div>
            )}
            <div>
              <strong>Für den EEG-Anteil:</strong>{" "}
              {data.regeln.netz_reduktion_offen
                ? "Ermäßigung auf das Netznutzungsentgelt noch nicht hinterlegt (ohne Ermäßigung gerechnet, Monate mit * markiert)"
                : <>Netznutzungsentgelt (Arbeitspreis) −{data.regeln.netz_reduktion_pct.toLocaleString("de-AT")} %</>}
              {data.regeln.elektrizitaetsabgabe_befreit && ", keine Elektrizitätsabgabe"}
              {data.regeln.foerderbeitrag_befreit && ", kein Erneuerbaren-Förderbeitrag"}
            </div>
            {data.lieferant.quelle === "richtwert" && (
              <div className="text-xs text-slate-500">
                {data.richtwert_anderes_netz
                  ? "Richtwert: Strompreis aus einer anderen Region der Gemeinschaft, weil für Ihre Region keiner hinterlegt ist."
                  : nurEControl(data.quellen?.lieferant)
                    ? "Richtwert: ein Produkt der Marke des örtlichen Landesversorgers laut E-Control Tarifkalkulator, von der Energiegemeinschaft ausgewählt (vorgeschlagen wird das günstigste berechenbare Produkt dieser Marke)."
                    : "Richtwert: von der Energiegemeinschaft eingetragener Strompreis."}
                {" "}Ihr Vertrag kann abweichen – tragen Sie ihn ein, dann wird der Vergleich genau.
              </div>
            )}
          </div>
          <button onClick={() => setFormOffen(!formOffen)} className="rounded border border-slate-300 bg-white px-3 py-1.5 text-sm hover:bg-slate-100">
            {formOffen ? "Schließen" : verwaltung ? "Vertrag des Mitglieds ändern" : "Meinen Vertrag eintragen"}
          </button>
        </div>
        {formOffen && <div className="mt-4"><VertragFormular vertrag={data.vertrag} erzeuger={data.erzeuger} onSave={onVertrag} /></div>}
      </section>

      {data.hinweise.length > 0 && (
        <ul className="list-disc space-y-1 pl-5 text-sm text-amber-700">
          {data.hinweise.map((h) => <li key={h}>{h}</li>)}
        </ul>
      )}

      {verwaltung && data.tarife.length > 0 && (
        <div className="text-xs text-slate-500">
          Verwendete Referenzwerte: {data.tarife.map((t) => `ab ${t.gueltig_ab}${t.netzbetreiber ? ` (${t.netzbetreiber})` : ""}, ${t.quelle === "econtrol" ? "E-Control" : "von Hand"}`).join("; ")}
          {data.plz && <> · PLZ {data.plz}</>}
        </div>
      )}

      <footer className="space-y-2 border-t border-slate-200 pt-3 text-xs text-slate-500">
        <p>
          Schätzung zum Nachrechnen, keine Rechnung. Beträge brutto inkl. Umsatzsteuer. „Mit EEG“ zeigt, was Lieferant, Netzbetreiber und
          Energiegemeinschaft verrechnen <em>sollten</em>; die EEG-Beträge stammen aus der Abrechnung der Gemeinschaft. Für Störungen dieser
          Anzeige und für Abweichungen von Ihren tatsächlichen Rechnungen wird keine Haftung übernommen.
        </p>
        <QuellenAngaben quellen={data.quellen} econtrol={data.datenquelle_econtrol} erzeuger={data.erzeuger} verbraucher={data.verbraucher} wir={verwaltung} />
      </footer>
    </div>
  );
}
