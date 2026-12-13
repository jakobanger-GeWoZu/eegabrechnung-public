"use client";

// Karte „Energiedaten aus dem EDA-Portal“ auf der Import-Seite. Ohne EDA_PORTAL_ENABLED an
// der API (404) wird nichts angezeigt. Der Abruf läuft auf dem Server im Hintergrund; die
// Karte fragt nur den Fortschritt ab.

import { useCallback, useEffect, useRef, useState } from "react";
import Link from "next/link";
import {
  type EdaPortalAbgleichZeile,
  type EdaPortalAbruf,
  type EdaPortalStand,
  STATUS_TEXT,
  datumText,
  fortschrittAnteil,
  fortschrittText,
  richtungText,
  tageSeitErfolg,
  zahl,
  zaehlpunktKurz,
  zeitpunktText,
} from "@/lib/eda-portal";

const knopf =
  "px-4 py-2 text-sm font-medium rounded-lg transition-colors disabled:opacity-50 disabled:cursor-not-allowed";

function Hinweis({ farbe, children }: { farbe: "amber" | "red" | "green" | "slate"; children: React.ReactNode }) {
  const klassen = {
    amber: "bg-amber-50 border-amber-200 text-amber-900",
    red: "bg-red-50 border-red-200 text-red-800",
    green: "bg-green-50 border-green-200 text-green-800",
    slate: "bg-slate-50 border-slate-200 text-slate-700",
  }[farbe];
  return <div className={`p-3 border rounded-lg text-sm ${klassen}`}>{children}</div>;
}

function Ergebnis({ a }: { a: EdaPortalAbruf }) {
  const farbe = a.status === "fertig" ? "green" : a.status === "fehler" ? "red" : "amber";
  return (
    <div className="space-y-2">
      <Hinweis farbe={farbe}>
        <p className="font-medium">
          Letzter Abruf {zeitpunktText(a.gestartet_am)}
          {a.ausloeser === "automatisch" ? " (automatisch)" : ""}: {STATUS_TEXT[a.status]}
        </p>
        {a.meldung && <p className="mt-0.5">{a.meldung}</p>}
        {a.werte > 0 && (
          <p className="mt-0.5">
            {zahl(a.werte)} Viertelstundenwerte gespeichert
            {a.erster_tag && a.letzter_tag ? ` (${datumText(a.erster_tag)} bis ${datumText(a.letzter_tag)})` : ""}.
          </p>
        )}
      </Hinweis>
      {a.werte_l3 > 0 && (
        <Hinweis farbe="slate">
          {zahl(a.werte_l3)} Werte hat der Netzbetreiber als vorläufig (L3) gemeldet. Sie werden nicht abgerechnet; die
          gemessenen Werte ersetzen sie beim nächsten Abruf, sobald der Netzbetreiber sie schickt.
        </Hinweis>
      )}
      {a.zaehlpunkte_fehlen.length > 0 && (
        <Hinweis farbe="amber">
          <p>
            Für {a.zaehlpunkte_fehlen.length === 1 ? "diesen Zählpunkt" : `diese ${a.zaehlpunkte_fehlen.length} Zählpunkte`} gibt
            es Daten im Portal, aber keinen passenden Zählpunkt mit „Registriert seit“ in der Plattform. Bitte anlegen bzw.
            das Datum ergänzen und erneut abholen; die Nachrichten werden dann nachgeholt.
          </p>
          <ul className="mt-1 font-mono text-xs space-y-0.5">
            {a.zaehlpunkte_fehlen.slice(0, 20).map((zp) => (
              <li key={zp}>{zp}</li>
            ))}
            {a.zaehlpunkte_fehlen.length > 20 && <li>… und {a.zaehlpunkte_fehlen.length - 20} weitere</li>}
          </ul>
        </Hinweis>
      )}
    </div>
  );
}

function Abgleich({ zeilen }: { zeilen: EdaPortalAbgleichZeile[] }) {
  const auffaellig = zeilen.filter((z) => z.hinweise.length > 0).length;
  return (
    <div className="space-y-2">
      <p className="text-sm text-slate-600">
        {zeilen.length} Zählpunkte verglichen,{" "}
        {auffaellig === 0 ? "keine Abweichungen." : `${auffaellig} mit Hinweis (gelb markiert).`} Es wird nichts geändert.
      </p>
      <div className="overflow-x-auto border border-slate-200 rounded-lg">
        <table className="w-full text-xs">
          <thead className="bg-slate-50 text-slate-600">
            <tr>
              <th className="text-left px-2 py-1.5">Zählpunkt</th>
              <th className="text-left px-2 py-1.5">Richtung (Portal / Plattform)</th>
              <th className="text-left px-2 py-1.5">Faktor (Portal / Plattform)</th>
              <th className="text-left px-2 py-1.5">Beginn (Portal / Registriert seit)</th>
              <th className="text-left px-2 py-1.5">Hinweis</th>
            </tr>
          </thead>
          <tbody>
            {zeilen.map((z) => (
              <tr key={z.zaehlpunkt} className={`border-t border-slate-100 ${z.hinweise.length ? "bg-amber-50/60" : ""}`}>
                <td className="px-2 py-1.5 font-mono" title={z.zaehlpunkt}>
                  {zaehlpunktKurz(z.zaehlpunkt)}
                  {z.teilnehmer && <div className="font-sans text-slate-500">{z.teilnehmer}</div>}
                </td>
                <td className="px-2 py-1.5">
                  {z.im_portal ? richtungText(z.richtung_portal) : "–"} / {z.in_plattform ? richtungText(z.richtung_plattform) : "–"}
                </td>
                <td className="px-2 py-1.5">
                  {z.faktor_portal != null ? `${z.faktor_portal} %` : "–"} / {z.faktor_plattform != null ? `${z.faktor_plattform} %` : "–"}
                </td>
                <td className="px-2 py-1.5">
                  {datumText(z.angemeldet_portal) || "–"} / {datumText(z.registriert_seit) || "–"}
                </td>
                <td className="px-2 py-1.5 text-amber-900">{z.hinweise.join(" ")}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

export default function EdaPortalAbrufKarte({ eegId, onFertig }: { eegId: string; onFertig?: () => void }) {
  const [stand, setStand] = useState<EdaPortalStand | null>(null);
  const [aus, setAus] = useState(false);
  const [laufend, setLaufend] = useState<EdaPortalAbruf | null>(null);
  const [fehler, setFehler] = useState("");
  const [beschaeftigt, setBeschaeftigt] = useState(false);
  const [von, setVon] = useState("");
  const [zeitraumOffen, setZeitraumOffen] = useState(false);
  const [verlaufOffen, setVerlaufOffen] = useState(false);
  const [abgleich, setAbgleich] = useState<EdaPortalAbgleichZeile[] | null>(null);
  const [abgleichLaedt, setAbgleichLaedt] = useState(false);
  const onFertigRef = useRef(onFertig);
  onFertigRef.current = onFertig;

  const laden = useCallback(async () => {
    // Schalter „EDA-Portal (inoffiziell)“ unter Einstellungen › Funktionen. Diese Schalter
    // gibt es nur in Installationen mit der Menüführung (Fork), im Kern nicht: Dort antwortet
    // die Route mit 404, das ist erwartet und wird still übergangen. Nur ein ausdrücklich
    // ausgeschalteter Eintrag blendet die Karte aus; jede andere Antwort (404, Fehler, kein
    // Eintrag) lässt sie sichtbar, entscheidend ist dann /eda-portal selbst.
    const f = await fetch(`/api/eegs/${eegId}/funktionen`, { cache: "no-store" }).catch(() => null);
    if (f?.ok) {
      const a: { funktionen?: { key: string; aktiv: boolean }[] } = await f.json().catch(() => ({}));
      if (a.funktionen?.find((x) => x.key === "eda_portal")?.aktiv === false) {
        setAus(true);
        return;
      }
    }
    const res = await fetch(`/api/eegs/${eegId}/eda-portal`, { cache: "no-store" });
    if (res.status === 404) {
      setAus(true);
      return;
    }
    if (!res.ok) {
      setFehler("Der Stand des EDA-Portal-Abrufs konnte nicht geladen werden.");
      return;
    }
    const s: EdaPortalStand = await res.json();
    setStand(s);
    setLaufend(s.laufend);
    setVon((v) => v || s.vorschlag_von);
  }, [eegId]);

  useEffect(() => {
    laden();
  }, [laden]);

  // Fortschritt abfragen, solange ein Abruf läuft.
  useEffect(() => {
    if (!laufend || laufend.status !== "laeuft") return;
    let aktiv = true;
    const timer = setInterval(async () => {
      const res = await fetch(`/api/eegs/${eegId}/eda-portal/abrufe/${laufend.id}`, { cache: "no-store" });
      if (!aktiv || !res.ok) return;
      const a: EdaPortalAbruf = await res.json();
      if (a.status === "laeuft") {
        setLaufend(a);
      } else {
        setLaufend(null);
        await laden();
        if (a.werte > 0) onFertigRef.current?.();
      }
    }, 2000);
    return () => {
      aktiv = false;
      clearInterval(timer);
    };
  }, [laufend?.id, laufend?.status, eegId, laden]); // eslint-disable-line react-hooks/exhaustive-deps

  async function starten(mitDatum: boolean) {
    setFehler("");
    setBeschaeftigt(true);
    try {
      const res = await fetch(`/api/eegs/${eegId}/eda-portal/abrufe`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(mitDatum && von ? { von } : {}),
      });
      const daten = await res.json().catch(() => ({}));
      if (!res.ok) {
        setFehler(daten.error || "Der Abruf konnte nicht gestartet werden.");
        if (res.status === 409) await laden();
        return;
      }
      setLaufend(daten as EdaPortalAbruf);
      setZeitraumOffen(false);
    } finally {
      setBeschaeftigt(false);
    }
  }

  async function abbrechen() {
    await fetch(`/api/eegs/${eegId}/eda-portal/abrufe/abbrechen`, { method: "POST" });
  }

  async function abgleichen() {
    setFehler("");
    setAbgleichLaedt(true);
    try {
      const res = await fetch(`/api/eegs/${eegId}/eda-portal/abgleich`, { cache: "no-store" });
      const daten = await res.json().catch(() => ({}));
      if (!res.ok) {
        setFehler(daten.error || "Der Abgleich ist fehlgeschlagen.");
        return;
      }
      setAbgleich(daten.zaehlpunkte || []);
    } finally {
      setAbgleichLaedt(false);
    }
  }

  if (aus) return null;
  if (!stand) {
    return fehler ? <Hinweis farbe="red">{fehler}</Hinweis> : null;
  }

  const kopf = (
    <div className="flex items-start gap-3 mb-4">
      <div className="w-10 h-10 rounded-lg bg-emerald-50 flex items-center justify-center flex-shrink-0">
        <svg className="w-5 h-5 text-emerald-700" fill="none" viewBox="0 0 24 24" stroke="currentColor">
          <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M4 4v5h.582m15.356 2A8.001 8.001 0 004.582 9m0 0H9m11 11v-5h-.581m0 0a8.003 8.003 0 01-15.357-2m15.357 2H15" />
        </svg>
      </div>
      <div className="flex-1">
        <div className="flex flex-wrap items-center gap-2">
          <h3 className="font-semibold text-slate-900">Energiedaten aus dem EDA-Portal abholen</h3>
          <span className="text-xs font-medium text-amber-800 bg-amber-100 border border-amber-200 rounded px-2 py-0.5">
            inoffizielle Schnittstelle
          </span>
        </div>
        <p className="text-sm text-slate-500 mt-0.5">
          Holt die Viertelstundenwerte je Zählpunkt aus dem Prozessmonitor des EDA-Portals – dieselben Werte wie im
          Excel-Detailreport, ohne Download.
        </p>
      </div>
    </div>
  );

  const z = stand.zugang;
  if (!z.eingerichtet || !z.aktiv) {
    return (
      <div className="bg-white rounded-xl border border-slate-200 p-6">
        {kopf}
        <p className="text-sm text-slate-600">
          {z.passwort_unlesbar
            ? "Das gespeicherte Passwort lässt sich nicht mehr lesen; bitte neu eingeben."
            : z.eingerichtet
              ? "Der Abruf ist für diese Gemeinschaft ausgeschaltet."
              : "Noch nicht eingerichtet."}{" "}
          Zugang
          eintragen und einschalten unter{" "}
          <Link href={`/eegs/${eegId}/settings?tab=eda-portal`} className="text-blue-700 hover:underline">
            Einstellungen › EDA-Portal
          </Link>
          .
        </p>
      </div>
    );
  }

  const tage = tageSeitErfolg(stand.abrufe);
  const letzter = stand.abrufe.find((a) => a.status !== "laeuft");
  const anteil = laufend ? fortschrittAnteil(laufend) : null;

  return (
    <div className="bg-white rounded-xl border border-slate-200 p-6 space-y-4">
      {kopf}

      <div className="text-sm text-slate-600 space-y-1">
        <p>
          {tage === null
            ? "Noch kein erfolgreicher Abruf. Der erste Abruf holt alles, was das Portal noch hält."
            : `Zuletzt erfolgreich abgeholt ${tage === 0 ? "heute" : tage === 1 ? "gestern" : `vor ${tage} Tagen`}.`}{" "}
          {z.auto_abruf ? "Täglicher automatischer Abruf ist eingeschaltet." : "Kein täglicher Abruf eingestellt."}
        </p>
        {stand.umstiegsdatum && (
          <p className="text-xs text-slate-500">
            Wie beim EDA-Mail-Import werden nur Werte ab dem EDA-Umstiegsdatum {datumText(stand.umstiegsdatum)} übernommen.
          </p>
        )}
      </div>

      {tage !== null && tage > 7 && !laufend && (
        <Hinweis farbe="amber">
          Der letzte Abruf ist {tage} Tage her. Wie lange das Portal die Nachrichten aufbewahrt, ist nicht bekannt – bitte
          regelmäßig abholen oder den täglichen Abruf einschalten.
        </Hinweis>
      )}

      {laufend ? (
        <div className="space-y-2">
          <div className="h-2 bg-slate-100 rounded-full overflow-hidden">
            <div
              className={`h-full bg-emerald-600 ${anteil === null ? "w-1/3 animate-pulse" : ""}`}
              style={anteil === null ? undefined : { width: `${Math.max(3, anteil * 100)}%` }}
            />
          </div>
          <div className="flex items-center justify-between gap-3">
            <p className="text-sm text-slate-700">{fortschrittText(laufend)}</p>
            <button onClick={abbrechen} className={`${knopf} border border-slate-300 text-slate-700 hover:bg-slate-50`}>
              Abbrechen
            </button>
          </div>
          <p className="text-xs text-slate-500">
            Der Abruf läuft auf dem Server weiter, auch wenn Sie die Seite verlassen. Zwischen zwei Aufrufen wird bewusst
            kurz gewartet, um das Portal zu schonen.
          </p>
        </div>
      ) : (
        <div className="space-y-3">
          <div className="flex flex-wrap gap-2">
            <button
              onClick={() => starten(false)}
              disabled={beschaeftigt}
              className={`${knopf} bg-emerald-700 text-white hover:bg-emerald-800`}
            >
              {beschaeftigt ? "Wird gestartet …" : "Neue Daten abholen"}
            </button>
            <button
              onClick={() => setZeitraumOffen((o) => !o)}
              className={`${knopf} border border-slate-300 text-slate-700 hover:bg-slate-50`}
            >
              Älteren Zeitraum abholen …
            </button>
          </div>
          {zeitraumOffen && (
            <div className="p-3 bg-slate-50 border border-slate-200 rounded-lg space-y-2">
              <label className="block text-sm text-slate-700" htmlFor="eda-portal-von">
                Nachrichten abholen, die das Portal ab diesem Tag erhalten hat:
              </label>
              <div className="flex flex-wrap items-center gap-2">
                <input
                  id="eda-portal-von"
                  type="date"
                  value={von}
                  min={stand.fruehester_tag}
                  max={new Date().toISOString().slice(0, 10)}
                  onChange={(e) => setVon(e.target.value)}
                  className="px-3 py-1.5 border border-slate-300 rounded-lg text-sm"
                />
                <button
                  onClick={() => starten(true)}
                  disabled={beschaeftigt || !von}
                  className={`${knopf} bg-slate-800 text-white hover:bg-slate-700`}
                >
                  Ab diesem Tag abholen
                </button>
              </div>
              <p className="text-xs text-slate-500">
                Schon eingelesene Nachrichten werden übersprungen. Die Werte eines Tages schickt der Netzbetreiber frühestens
                am Folgetag; Korrekturen kommen oft später. Ältere Monate, die der Prozessmonitor nicht mehr hält, bitte als
                Excel-Detailreport importieren.
              </p>
            </div>
          )}
        </div>
      )}

      {fehler && <Hinweis farbe="red">{fehler}</Hinweis>}
      {!laufend && letzter && <Ergebnis a={letzter} />}

      <div className="flex flex-wrap gap-4 text-sm">
        <button onClick={abgleichen} disabled={abgleichLaedt} className="text-blue-700 hover:underline disabled:opacity-50">
          {abgleichLaedt ? "Zählpunkte werden verglichen …" : "Zählpunkte mit dem Portal abgleichen"}
        </button>
        {stand.abrufe.length > 1 && (
          <button onClick={() => setVerlaufOffen((o) => !o)} className="text-blue-700 hover:underline">
            {verlaufOffen ? "Bisherige Abrufe ausblenden" : "Bisherige Abrufe anzeigen"}
          </button>
        )}
      </div>

      {abgleich && <Abgleich zeilen={abgleich} />}

      {verlaufOffen && (
        <div className="overflow-x-auto border border-slate-200 rounded-lg">
          <table className="w-full text-xs">
            <thead className="bg-slate-50 text-slate-600">
              <tr>
                <th className="text-left px-2 py-1.5">Gestartet</th>
                <th className="text-left px-2 py-1.5">Art</th>
                <th className="text-left px-2 py-1.5">Status</th>
                <th className="text-right px-2 py-1.5">Nachrichten</th>
                <th className="text-right px-2 py-1.5">neu</th>
                <th className="text-right px-2 py-1.5">Werte</th>
              </tr>
            </thead>
            <tbody>
              {stand.abrufe.map((a) => (
                <tr key={a.id} className="border-t border-slate-100" title={a.meldung}>
                  <td className="px-2 py-1.5">{zeitpunktText(a.gestartet_am)}</td>
                  <td className="px-2 py-1.5">{a.ausloeser}</td>
                  <td className="px-2 py-1.5">{STATUS_TEXT[a.status]}</td>
                  <td className="px-2 py-1.5 text-right">{zahl(a.nachrichten)}</td>
                  <td className="px-2 py-1.5 text-right">{zahl(a.eingelesen)}</td>
                  <td className="px-2 py-1.5 text-right">{zahl(a.werte)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <p className="text-xs text-slate-400">
        Die Schnittstelle des EDA-Portals ist nicht offiziell dokumentiert und kann sich jederzeit ändern. Der Import des
        Excel-Detailreports weiter unten funktioniert unabhängig davon immer.
      </p>
    </div>
  );
}
