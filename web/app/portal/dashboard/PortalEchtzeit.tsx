"use client";

// Reiter „Jetzt“: gesicherter Überschuss der Gemeinschaft jetzt und in den nächsten
// 48 Stunden, die eigenen Geräte mit ihrer Zusage und die Zugangsdaten für
// Home Assistant, Wallbox oder Speicher.

import { useCallback, useEffect, useState } from "react";
import EchtzeitVorschau from "@/components/echtzeit/EchtzeitVorschau";
import { frei, kw, tagName, uhrzeit, vorWieLange, type EchtzeitGeraet, type EchtzeitUebersicht } from "@/lib/echtzeit";

const inputClass =
  "w-full px-3 py-2 border border-slate-300 rounded-lg text-slate-900 placeholder-slate-400 focus:outline-none focus:ring-2 focus:ring-blue-500 focus:border-transparent";

interface NeuesGeraet {
  geraet: EchtzeitGeraet;
  token: string;
}

function Kopierbar({ titel, text }: { titel: string; text: string }) {
  const [kopiert, setKopiert] = useState(false);
  return (
    <div>
      <div className="flex items-center justify-between mb-1">
        <span className="text-xs font-medium text-slate-600">{titel}</span>
        <button
          type="button"
          className="text-xs text-blue-700 hover:underline"
          onClick={() => navigator.clipboard?.writeText(text).then(() => { setKopiert(true); setTimeout(() => setKopiert(false), 2000); })}
        >
          {kopiert ? "Kopiert" : "Kopieren"}
        </button>
      </div>
      <pre className="text-xs bg-slate-900 text-slate-100 rounded-lg p-3 overflow-x-auto whitespace-pre">{text}</pre>
    </div>
  );
}

export default function PortalEchtzeit() {
  const [daten, setDaten] = useState<EchtzeitUebersicht | null>(null);
  const [fehler, setFehler] = useState<string | null>(null);
  const [name, setName] = useState("");
  const [wunsch, setWunsch] = useState("2");
  const [speichert, setSpeichert] = useState(false);
  const [formFehler, setFormFehler] = useState<string | null>(null);
  const [neu, setNeu] = useState<NeuesGeraet | null>(null);
  const [entfernen, setEntfernen] = useState<string | null>(null);

  const laden = useCallback(async () => {
    try {
      const res = await fetch("/api/portal/echtzeit", { cache: "no-store" });
      if (!res.ok) throw new Error();
      setDaten((await res.json()) as EchtzeitUebersicht);
      setFehler(null);
    } catch {
      setFehler("Die Daten konnten nicht geladen werden. Bitte später noch einmal versuchen.");
    }
  }, []);

  useEffect(() => {
    laden();
    const t = setInterval(laden, 60_000);
    return () => clearInterval(t);
  }, [laden]);

  async function anlegen(e: React.FormEvent) {
    e.preventDefault();
    const kwZahl = Number(wunsch.replace(",", "."));
    if (!name.trim()) return setFormFehler("Bitte einen Namen eingeben.");
    if (!(kwZahl >= 0.1 && kwZahl <= 100)) return setFormFehler("Leistung zwischen 0,1 und 100 kW angeben.");
    setSpeichert(true);
    setFormFehler(null);
    try {
      const res = await fetch("/api/portal/echtzeit/geraete", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name: name.trim(), wunsch_kw: kwZahl }),
      });
      const body = await res.json().catch(() => null);
      if (!res.ok) throw new Error(body?.error || `Fehler ${res.status}`);
      setNeu(body as NeuesGeraet);
      setName("");
      await laden();
    } catch (err) {
      setFormFehler(err instanceof Error ? err.message : "Speichern fehlgeschlagen.");
    } finally {
      setSpeichert(false);
    }
  }

  async function loeschen(id: string) {
    await fetch(`/api/portal/echtzeit/geraete/${id}`, { method: "DELETE" });
    setEntfernen(null);
    if (neu?.geraet.id === id) setNeu(null);
    await laden();
  }

  if (fehler && !daten) return <div className="p-4 rounded-lg bg-red-50 border border-red-200 text-sm text-red-800">{fehler}</div>;
  if (!daten) return <div className="text-sm text-slate-500">Wird geladen …</div>;

  const jetzt = daten.vorschau[0];
  const gemeinschaftFrei = jetzt ? frei(jetzt.gesichert_90_kw) : 0;
  const meinFrei = daten.geraete.reduce((s, g) => s + (g.signal?.frei_kw_90 ?? 0), 0);
  const hatGeraete = daten.geraete.length > 0;
  const zeigeFrei = hatGeraete ? meinFrei : gemeinschaftFrei;
  const ok = daten.zustand === "ok";
  const herkunft = typeof window !== "undefined" ? window.location.origin : "";
  const fenster = daten.zeitfenster.slice(0, 6);

  return (
    <div className="space-y-4">
      {!ok && (
        <div className="p-4 rounded-lg bg-amber-50 border border-amber-200 text-sm text-amber-900">
          {daten.zustand === "" ? "Die Prognose wird gerade zum ersten Mal berechnet. Bitte in einer Minute neu laden." : `Derzeit ist keine Prognose möglich. ${daten.hinweis}`}
        </div>
      )}

      {ok && (
        <div className={`rounded-xl border p-5 ${zeigeFrei > 0 ? "bg-green-50 border-green-200" : "bg-white border-slate-200"}`}>
          <div className="flex items-center gap-3">
            <span className={`inline-block w-4 h-4 rounded-full ${zeigeFrei > 0 ? "bg-green-500" : "bg-slate-300"}`} />
            <h2 className="text-lg font-semibold text-slate-900">
              {zeigeFrei > 0
                ? hatGeraete
                  ? `Jetzt sind für Sie gesichert ${kw(meinFrei)} frei`
                  : `Jetzt sind in der Gemeinschaft gesichert ${kw(gemeinschaftFrei)} frei`
                : hatGeraete && gemeinschaftFrei > 0
                  ? "Jetzt ist der Überschuss an andere Mitglieder vergeben"
                  : "Jetzt ist kein Überschuss gesichert"}
            </h2>
          </div>
          <p className="text-sm text-slate-600 mt-2">
            {jetzt && <>Gilt bis {uhrzeit(new Date(new Date(jetzt.von).getTime() + 15 * 60_000).toISOString())} Uhr. </>}
            „Gesichert“ heißt: In 9 von 10 Fällen ist mindestens so viel Strom aus der Gemeinschaft übrig.
            {hatGeraete
              ? " Der Überschuss wird der Reihe nach auf die angemeldeten Geräte verteilt, damit nicht alle gleichzeitig einschalten. Die Reihenfolge wechselt täglich."
              : " Legen Sie unten ein Gerät an, dann sehen Sie hier Ihren eigenen Anteil."}
          </p>
        </div>
      )}

      {ok && (
        <div className="bg-white rounded-xl border border-slate-200 p-5">
          <h3 className="font-semibold text-slate-900 mb-3">Beste Zeiten in den nächsten 48 Stunden</h3>
          {fenster.length === 0 ? (
            <p className="text-sm text-slate-500">In den nächsten 48 Stunden ist kein Überschuss gesichert. Das ist an trüben Tagen und im Winter normal.</p>
          ) : (
            <ul className="divide-y divide-slate-100">
              {fenster.map((f) => (
                <li key={f.von} className="py-2 flex flex-wrap items-baseline justify-between gap-2 text-sm">
                  <span className="text-slate-900">
                    <span className="font-medium capitalize">{tagName(f.von)}</span> {uhrzeit(f.von)} bis {uhrzeit(f.bis)} Uhr
                  </span>
                  <span className="text-slate-600">gesichert im Schnitt {kw(f.mittel_kw)} für die ganze Gemeinschaft</span>
                </li>
              ))}
            </ul>
          )}
          <div className="mt-4">
            <EchtzeitVorschau punkte={daten.vorschau} />
          </div>
          <p className="text-xs text-slate-500 mt-3">
            Berechnet aus der Wettervorhersage und den bisherigen Viertelstundenwerten der Gemeinschaft
            {daten.berechnet_am && <> · zuletzt {vorWieLange(daten.berechnet_am)}</>}. Die Werte gelten für die ganze Gemeinschaft, nicht für ein einzelnes Mitglied.
          </p>
        </div>
      )}

      <div className="bg-white rounded-xl border border-slate-200 p-5">
        <h3 className="font-semibold text-slate-900">Meine Geräte</h3>
        <p className="text-sm text-slate-600 mt-1 mb-4">
          Ein Gerät ist zum Beispiel Home Assistant, eine Wallbox oder ein Speicher. Es fragt das Signal selbst ab und schaltet danach.
          Geben Sie an, wie viel Leistung es höchstens zusätzlich aufnehmen kann.
        </p>

        {daten.geraete.length > 0 && (
          <ul className="divide-y divide-slate-100 mb-4">
            {daten.geraete.map((g) => (
              <li key={g.id} className="py-3 flex flex-wrap items-center justify-between gap-3 text-sm">
                <div>
                  <div className="font-medium text-slate-900">{g.name} <span className="font-normal text-slate-500">· bis {kw(g.wunsch_kw)}</span></div>
                  <div className="text-xs text-slate-500">
                    Signal abgerufen: {vorWieLange(g.letzter_abruf)} · Live-Daten gesendet: {vorWieLange(g.letzte_meldung)}
                  </div>
                </div>
                <div className="flex items-center gap-3">
                  <span className={`px-2 py-1 rounded-md text-xs font-medium ${(g.signal?.frei_kw_90 ?? 0) > 0 ? "bg-green-100 text-green-800" : "bg-slate-100 text-slate-600"}`}>
                    jetzt {kw(g.signal?.frei_kw_90 ?? 0)}
                  </span>
                  {entfernen === g.id ? (
                    <>
                      <button className="text-xs text-red-700 font-medium" onClick={() => loeschen(g.id)}>Wirklich entfernen</button>
                      <button className="text-xs text-slate-500" onClick={() => setEntfernen(null)}>Abbrechen</button>
                    </>
                  ) : (
                    <button className="text-xs text-slate-500 hover:text-red-700" onClick={() => setEntfernen(g.id)}>Entfernen</button>
                  )}
                </div>
              </li>
            ))}
          </ul>
        )}

        {neu && (
          <div className="mb-4 p-4 rounded-lg bg-blue-50 border border-blue-200 space-y-3">
            <p className="text-sm text-blue-900">
              <strong>„{neu.geraet.name}“ ist angelegt.</strong> Das Zugangs-Token wird nur jetzt angezeigt. Bitte gleich kopieren.
            </p>
            <Kopierbar titel="Zugangs-Token" text={neu.token} />
            <Kopierbar
              titel="Home Assistant (configuration.yaml), Abruf jede Minute"
              text={`sensor:
  - platform: rest
    name: "EEG Überschuss frei"
    resource: ${herkunft}/api/public/echtzeit/signal
    headers:
      Authorization: "Bearer ${neu.token}"
    value_template: "{{ value_json.frei_kw_90 }}"
    unit_of_measurement: "kW"
    scan_interval: 60
    json_attributes:
      - stufe
      - frei_kw_99
      - gueltig_bis`}
            />
            <Kopierbar titel="Abruf zum Ausprobieren (Eingabeaufforderung)" text={`curl -H "Authorization: Bearer ${neu.token}" ${herkunft}/api/public/echtzeit/signal`} />
            <Kopierbar
              titel="Live-Daten senden (optional): Netto-Leistung am Zähler in Watt, plus = Bezug, minus = Einspeisung"
              text={`curl -X POST -H "Authorization: Bearer ${neu.token}" -d '{"p_w": 850}' ${herkunft}/api/public/echtzeit/live`}
            />
            <Kopierbar
              titel="MQTT (für Geräte, die MQTT sprechen)"
              text={`Server:        ${daten.mqtt || "Adresse bei der Verwaltung der Gemeinschaft erfragen"}
Benutzername:  ${neu.geraet.pseudonym}
Passwort:      ${neu.token}
Signal lesen:  eeg/v1/${daten.gemeinschaft}/signal/${neu.geraet.pseudonym}
Live senden:   eeg/v1/${daten.gemeinschaft}/live/${neu.geraet.pseudonym}   {"p_w": 850}`}
            />
            <p className="text-xs text-blue-900">
              Wichtig für die Schaltregel: nur einschalten, solange <code>frei_kw_90</code> größer als 0 ist und <code>gueltig_bis</code> nicht abgelaufen ist.
              Kommt kein neues Signal, gilt „nichts frei“.
            </p>
            <button className="text-xs text-blue-800 underline" onClick={() => setNeu(null)}>Ich habe das Token gespeichert</button>
          </div>
        )}

        <form onSubmit={anlegen} className="grid sm:grid-cols-[1fr_10rem_auto] gap-3 items-end">
          <div>
            <label className="block text-sm font-medium text-slate-700 mb-1.5">Name des Geräts</label>
            <input className={inputClass} value={name} onChange={(e) => setName(e.target.value)} maxLength={60} placeholder="z. B. Wallbox Garage" />
          </div>
          <div>
            <label className="block text-sm font-medium text-slate-700 mb-1.5">Leistung bis (kW)</label>
            <input className={inputClass} value={wunsch} onChange={(e) => setWunsch(e.target.value)} inputMode="decimal" />
          </div>
          <button type="submit" disabled={speichert} className="px-4 py-2 bg-blue-700 text-white text-sm font-medium rounded-lg hover:bg-blue-800 disabled:opacity-50">
            {speichert ? "Wird angelegt …" : "Gerät anlegen"}
          </button>
        </form>
        {formFehler && <p className="text-sm text-red-700 mt-2">{formFehler}</p>}
      </div>
    </div>
  );
}
