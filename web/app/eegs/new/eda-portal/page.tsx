"use client";

// Neue Gemeinschaft aus dem EDA-Portal übernehmen: anmelden, Gemeinschaft wählen,
// Vorschau prüfen und anpassen, anlegen. Danach läuft der erste Abruf der Energiedaten
// auf der Seite „Datenimport“ weiter.

import { useEffect, useMemo, useState } from "react";
import { useRouter } from "next/navigation";
import Link from "next/link";
import NetzbetreiberSelect, { NETZBETREIBER_LIST } from "@/components/netzbetreiber-select";
import { datumText, richtungText, zaehlpunktKurz } from "@/lib/eda-portal";
import {
  type UebernahmeGemeinschaft,
  type UebernahmeMitglied,
  type UebernahmeVorschau,
  TYP_TEXT,
  zaehleAuswahl,
} from "@/lib/eda-portal-uebernahme";

const inputClass =
  "w-full px-3 py-2 border border-slate-300 rounded-lg text-slate-900 placeholder-slate-400 focus:outline-none focus:ring-2 focus:ring-blue-500 focus:border-transparent";
const kleinInput =
  "w-full px-2 py-1 border border-slate-300 rounded text-sm text-slate-900 focus:outline-none focus:ring-2 focus:ring-blue-500";
const labelClass = "block text-sm font-medium text-slate-700 mb-1.5";
const knopf =
  "px-4 py-2 text-sm font-medium rounded-lg transition-colors disabled:opacity-50 disabled:cursor-not-allowed";

type Eingabe = { uebernehmen: boolean; name1: string; name2: string; email: string; strasse: string; plz: string; ort: string };

export default function EdaPortalUebernahmePage() {
  const router = useRouter();
  const [verfuegbar, setVerfuegbar] = useState<boolean | null>(null);
  const [email, setEmail] = useState("");
  const [passwort, setPasswort] = useState("");
  const [portalId, setPortalId] = useState("");
  const [liste, setListe] = useState<UebernahmeGemeinschaft[] | null>(null);
  const [vorschau, setVorschau] = useState<UebernahmeVorschau | null>(null);
  const [vorhanden, setVorhanden] = useState<{ id: string; name: string } | null>(null);
  const [name, setName] = useState("");
  const [netzbetreiber, setNetzbetreiber] = useState("");
  const [shareType, setShareType] = useState<"" | "RC_R" | "RC_L">("");
  const [eingaben, setEingaben] = useState<Record<string, Eingabe>>({});
  const [energiedaten, setEnergiedaten] = useState(true);
  const [autoAbruf, setAutoAbruf] = useState(true);
  const [laedt, setLaedt] = useState<"" | "vorschau" | "anlegen">("");
  const [fehler, setFehler] = useState("");

  useEffect(() => {
    fetch("/api/eda-portal", { cache: "no-store" })
      .then((r) => setVerfuegbar(r.ok))
      .catch(() => setVerfuegbar(false));
  }, []);

  const auswahl = useMemo(() => (vorschau ? zaehleAuswahl(vorschau, eingaben) : { mitglieder: 0, zaehlpunkte: 0 }), [vorschau, eingaben]);

  async function vorschauLaden(id: string) {
    setFehler("");
    setLaedt("vorschau");
    try {
      const res = await fetch("/api/eda-portal/uebernahme/vorschau", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ email, passwort, portal_id: id }),
      });
      const d = await res.json().catch(() => ({}));
      if (!res.ok) {
        setFehler(d.error || "Das EDA-Portal konnte nicht gelesen werden.");
        return;
      }
      if (d.gemeinschaften) {
        setListe(d.gemeinschaften);
        setVorschau(null);
        return;
      }
      const v: UebernahmeVorschau = d.vorschau;
      setVorschau(v);
      setPortalId(v.portal_id);
      setVorhanden(d.vorhanden_eeg_id ? { id: d.vorhanden_eeg_id, name: d.vorhanden_name } : null);
      setName(v.name || "");
      setShareType(v.eda_share_type || "");
      const nb = NETZBETREIBER_LIST.find((n) => n.ecNummer === v.netzbetreiber_ids[0]);
      setNetzbetreiber(nb?.name || "");
      const e: Record<string, Eingabe> = {};
      for (const m of v.mitglieder) {
        e[m.schluessel] = { uebernehmen: true, name1: m.name1, name2: m.name2, email: m.email, strasse: m.strasse, plz: m.plz, ort: m.ort };
      }
      setEingaben(e);
    } finally {
      setLaedt("");
    }
  }

  async function anlegen() {
    if (!vorschau) return;
    setFehler("");
    if (!name.trim()) {
      setFehler("Bitte einen Namen für die Gemeinschaft eintragen.");
      return;
    }
    if (vorschau.gemeinschaft_typ === "EEG" && !shareType) {
      setFehler("Bitte angeben, ob die EEG lokal oder regional ist.");
      return;
    }
    setLaedt("anlegen");
    try {
      const res = await fetch("/api/eda-portal/uebernahme", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          email,
          passwort,
          portal_id: portalId,
          name,
          netzbetreiber,
          eda_share_type: vorschau.gemeinschaft_typ === "EEG" ? shareType : "",
          energiedaten,
          auto_abruf: autoAbruf,
          mitglieder: vorschau.mitglieder.map((m) => ({ schluessel: m.schluessel, ...eingaben[m.schluessel] })),
        }),
      });
      const d = await res.json().catch(() => ({}));
      if (!res.ok) {
        setFehler(d.error || "Die Übernahme ist fehlgeschlagen.");
        return;
      }
      setPasswort("");
      router.push(`/eegs/${d.eeg_id}/import`);
    } finally {
      setLaedt("");
    }
  }

  function setze(schluessel: string, feld: keyof Eingabe, wert: string | boolean) {
    setEingaben((alt) => ({ ...alt, [schluessel]: { ...alt[schluessel], [feld]: wert } }));
  }

  const kopf = (
    <div className="mb-6">
      <Link href="/eegs/new" className="text-sm text-slate-500 hover:text-slate-700 mb-4 inline-block">
        ← Zurück zum leeren Anlegen
      </Link>
      <div className="flex flex-wrap items-center gap-2">
        <h1 className="text-2xl font-bold text-slate-900">Gemeinschaft aus dem EDA-Portal übernehmen</h1>
        <span className="text-xs font-medium text-amber-800 bg-amber-100 border border-amber-200 rounded px-2 py-0.5">
          inoffizielle Schnittstelle
        </span>
      </div>
      <p className="text-slate-500 mt-1">
        Für Gemeinschaften, die schon im EDA-Portal laufen: Stammdaten, Mitglieder, Zählpunkte, Teilnahmefaktoren und alle
        Energiedaten, die das Portal noch hält, in einem Schritt übernehmen.
      </p>
    </div>
  );

  if (verfuegbar === false) {
    return (
      <div className="p-8">
        {kopf}
        <p className="text-sm text-slate-600 max-w-2xl">
          Der EDA-Portal-Abruf ist auf dieser Installation nicht eingeschaltet (<code>EDA_PORTAL_ENABLED</code>).
        </p>
      </div>
    );
  }

  return (
    <div className="p-8">
      {kopf}

      {/* Schritt 1: Zugang */}
      <div className="max-w-2xl bg-white rounded-xl border border-slate-200 p-6 space-y-4">
        <h2 className="text-base font-semibold text-slate-900">1. Anmeldung beim EDA-Portal</h2>
        <div className="p-3 bg-amber-50 border border-amber-200 rounded-lg text-sm text-amber-900 space-y-1">
          <p>
            Die Plattform nutzt dieselbe Schnittstelle wie die Webseite des Portals. Sie ist nicht offiziell dokumentiert und
            kann sich ändern. Wir empfehlen, den Zugriff vorab mit der EDA GmbH abzustimmen.
          </p>
          <p>
            Es wird nur gelesen. Das Passwort wird nach dem Anlegen verschlüsselt bei der Gemeinschaft gespeichert, damit
            später neue Energiedaten abgeholt werden können, und nie wieder angezeigt.
          </p>
        </div>
        <div className="grid sm:grid-cols-2 gap-4">
          <div>
            <label className={labelClass} htmlFor="u-email">E-Mail-Adresse (Portal-Anmeldung)</label>
            <input id="u-email" type="email" autoComplete="off" value={email} onChange={(e) => setEmail(e.target.value)} className={inputClass} />
          </div>
          <div>
            <label className={labelClass} htmlFor="u-passwort">Passwort</label>
            <input id="u-passwort" type="password" autoComplete="new-password" value={passwort} onChange={(e) => setPasswort(e.target.value)} className={inputClass} />
          </div>
        </div>
        {!vorschau && !liste && (
          <button
            onClick={() => vorschauLaden("")}
            disabled={laedt !== "" || !email || !passwort}
            className={`${knopf} bg-emerald-700 text-white hover:bg-emerald-800`}
          >
            {laedt === "vorschau" ? "Daten werden aus dem Portal gelesen …" : "Gemeinschaft im Portal suchen"}
          </button>
        )}
      </div>

      {/* Schritt 2: Auswahl, wenn das Konto mehrere Gemeinschaften sieht */}
      {liste && !vorschau && (
        <div className="max-w-2xl mt-6 bg-white rounded-xl border border-slate-200 p-6 space-y-3">
          <h2 className="text-base font-semibold text-slate-900">2. Gemeinschaft auswählen</h2>
          <p className="text-sm text-slate-600">Das Portal-Konto sieht {liste.length} Gemeinschaften.</p>
          {liste.map((g) => (
            <label key={g.portal_id} className="flex items-start gap-3 p-3 border border-slate-200 rounded-lg cursor-pointer hover:bg-slate-50">
              <input type="radio" name="gemeinschaft" checked={portalId === g.portal_id} onChange={() => setPortalId(g.portal_id)} className="mt-1" />
              <span className="text-sm">
                {g.name && <span className="block font-medium text-slate-900">{g.name}</span>}
                <span className="font-medium text-slate-900">{g.rc}</span>{" "}
                <span className="text-slate-500">{TYP_TEXT[g.gemeinschaft_typ] || ""}</span>
                <span className="block font-mono text-xs text-slate-500">{g.ecid}</span>
                {g.vorhanden_eeg_id && (
                  <span className="block text-xs text-amber-800">Schon in der Plattform: {g.vorhanden_name}</span>
                )}
              </span>
            </label>
          ))}
          <button
            onClick={() => vorschauLaden(portalId)}
            disabled={laedt !== "" || !portalId}
            className={`${knopf} bg-emerald-700 text-white hover:bg-emerald-800`}
          >
            {laedt === "vorschau" ? "Daten werden gelesen …" : "Weiter"}
          </button>
        </div>
      )}

      {fehler && <div className="max-w-2xl mt-6 p-3 bg-red-50 border border-red-200 rounded-lg text-sm text-red-800">{fehler}</div>}

      {/* Schritt 3: Vorschau */}
      {vorschau && (
        <div className="mt-6 space-y-6">
          {vorhanden ? (
            <div className="max-w-2xl p-4 bg-amber-50 border border-amber-200 rounded-xl text-sm text-amber-900">
              Diese Gemeinschaft gibt es in der Plattform schon:{" "}
              <Link href={`/eegs/${vorhanden.id}/settings?tab=eda-portal`} className="font-medium underline">
                {vorhanden.name}
              </Link>
              . Dort den Portal-Zugang eintragen; die Energiedaten kommen dann über „Datenimport“. Fehlende Zählpunkte zeigt
              der Abgleich auf derselben Seite.
            </div>
          ) : (
            <>
              <div className="max-w-2xl bg-white rounded-xl border border-slate-200 p-6 space-y-4">
                <h2 className="text-base font-semibold text-slate-900">{liste ? "3" : "2"}. Gemeinschaft</h2>
                <dl className="grid grid-cols-2 gap-x-4 gap-y-1 text-sm">
                  <dt className="text-slate-500">Art</dt>
                  <dd className="text-slate-900">{vorschau.gemeinschaft_typ} {TYP_TEXT[vorschau.gemeinschaft_typ] ? `(${TYP_TEXT[vorschau.gemeinschaft_typ]})` : ""}</dd>
                  <dt className="text-slate-500">Marktpartner-ID</dt>
                  <dd className="font-mono text-slate-900">{vorschau.rc}</dd>
                  <dt className="text-slate-500">Gemeinschafts-ID</dt>
                  <dd className="font-mono text-xs text-slate-900 break-all">{vorschau.ecid || "–"}</dd>
                  {vorschau.eda_dis_model && (
                    <>
                      <dt className="text-slate-500">Verteilungsmodell</dt>
                      <dd className="text-slate-900">{vorschau.eda_dis_model === "S" ? "statisch" : "dynamisch"} (laut Netzbetreiber)</dd>
                    </>
                  )}
                </dl>
                <div>
                  <label className={labelClass} htmlFor="u-name">Name der Gemeinschaft *</label>
                  <input id="u-name" value={name} onChange={(e) => setName(e.target.value)} className={inputClass} placeholder="z. B. EEG Sonnenkraft Graz" />
                  <p className="text-xs text-slate-500 mt-1">
                    {vorschau.name ? "Aus dem EDA-Portal übernommen, bei Bedarf ändern." : "Das Portal liefert keinen Namen, bitte eintragen."}
                  </p>
                </div>
                {vorschau.gemeinschaft_typ === "EEG" && (
                  <div>
                    <span className={labelClass}>Lokal oder regional? *</span>
                    <div className="flex gap-3">
                      {(["RC_R", "RC_L"] as const).map((t) => (
                        <label key={t} className={`flex-1 px-3 py-2 border rounded-lg cursor-pointer text-sm ${shareType === t ? "border-blue-500 bg-blue-50" : "border-slate-300"}`}>
                          <input type="radio" checked={shareType === t} onChange={() => setShareType(t)} className="mr-2" />
                          {t === "RC_R" ? "Regionale EEG" : "Lokale EEG"}
                        </label>
                      ))}
                    </div>
                    <p className="text-xs text-slate-500 mt-1">
                      {vorschau.eda_share_type
                        ? "Aus dem EDA-Portal übernommen (so beim Netzbetreiber gemeldet)."
                        : "Das Portal liefert diese Angabe nicht. Bitte wie beim Netzbetreiber gemeldet wählen."}
                    </p>
                  </div>
                )}
                {!["BEG", "P2P", "EVA"].includes(vorschau.gemeinschaft_typ) && (
                  <div>
                    <label className={labelClass}>Netzbetreiber *</label>
                    <NetzbetreiberSelect required value={netzbetreiber} ecNummer={vorschau.netzbetreiber_ids[0] || ""} onChange={(n) => setNetzbetreiber(n)} />
                    {vorschau.netzbetreiber_ids[0] && (
                      <p className="text-xs text-slate-500 mt-1">Aus den Zählpunkten: {vorschau.netzbetreiber_ids.join(", ")}</p>
                    )}
                  </div>
                )}
                {vorschau.hinweise.length > 0 && (
                  <ul className="p-3 bg-amber-50 border border-amber-200 rounded-lg text-sm text-amber-900 list-disc pl-8 space-y-1">
                    {vorschau.hinweise.map((h) => <li key={h}>{h}</li>)}
                  </ul>
                )}
              </div>

              <div className="bg-white rounded-xl border border-slate-200 p-6 space-y-3">
                <h2 className="text-base font-semibold text-slate-900">
                  {liste ? "4" : "3"}. Mitglieder und Zählpunkte ({vorschau.mitglieder.length} Mitglieder, {vorschau.zaehlpunkte} Zählpunkte)
                </h2>
                <p className="text-sm text-slate-600">
                  Zählpunkte desselben Teilnehmers sind zu einem Mitglied zusammengefasst. Namen und Kontaktdaten können Sie hier
                  korrigieren; Richtung, Teilnahmefaktor und Daten kommen aus dem Portal. IBAN und SEPA-Mandat liefert das Portal
                  nicht, die bitte später je Mitglied ergänzen.
                </p>
                <div className="overflow-x-auto border border-slate-200 rounded-lg">
                  <table className="w-full text-sm">
                    <thead className="bg-slate-50 text-slate-600 text-xs">
                      <tr>
                        <th className="px-2 py-2 text-left">Übern.</th>
                        <th className="px-2 py-2 text-left">Vorname / Firma</th>
                        <th className="px-2 py-2 text-left">Nachname</th>
                        <th className="px-2 py-2 text-left">E-Mail</th>
                        <th className="px-2 py-2 text-left">Zählpunkte</th>
                      </tr>
                    </thead>
                    <tbody>
                      {vorschau.mitglieder.map((m: UebernahmeMitglied) => {
                        const e = eingaben[m.schluessel];
                        if (!e) return null;
                        return (
                          <tr key={m.schluessel} className={`border-t border-slate-100 align-top ${e.uebernehmen ? "" : "opacity-50"}`}>
                            <td className="px-2 py-2">
                              <input type="checkbox" checked={e.uebernehmen} onChange={(x) => setze(m.schluessel, "uebernehmen", x.target.checked)} />
                            </td>
                            <td className="px-2 py-2 min-w-36">
                              <input className={kleinInput} value={e.name1} onChange={(x) => setze(m.schluessel, "name1", x.target.value)} />
                              {!m.aktiv && <span className="text-xs text-slate-500">ausgetreten {datumText(m.austritts_datum)}</span>}
                            </td>
                            <td className="px-2 py-2 min-w-32">
                              <input className={kleinInput} value={e.name2} onChange={(x) => setze(m.schluessel, "name2", x.target.value)} />
                            </td>
                            <td className="px-2 py-2 min-w-44">
                              <input className={kleinInput} type="email" value={e.email} onChange={(x) => setze(m.schluessel, "email", x.target.value)} />
                            </td>
                            <td className="px-2 py-2 text-xs">
                              {m.zaehlpunkte.map((z) => (
                                <div key={z.zaehlpunkt} className="mb-1">
                                  <span className="font-mono" title={z.zaehlpunkt}>{zaehlpunktKurz(z.zaehlpunkt)}</span>{" "}
                                  {richtungText(z.richtung)}, {z.faktor} %
                                  {z.registriert_seit && <>, seit {datumText(z.registriert_seit)}</>}
                                  {z.abgemeldet_am && <> bis {datumText(z.abgemeldet_am)}</>}
                                  {z.anlage && <>, {z.anlage}</>}
                                  {(z.strasse || z.ort) && (
                                    <div className="text-slate-500">Standort: {[z.strasse, [z.plz, z.ort].filter(Boolean).join(" ")].filter(Boolean).join(", ")}</div>
                                  )}
                                  {z.hinweise.map((h) => (
                                    <div key={h} className="text-amber-800">{h}</div>
                                  ))}
                                </div>
                              ))}
                            </td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                </div>
              </div>

              <div className="max-w-2xl bg-white rounded-xl border border-slate-200 p-6 space-y-4">
                <h2 className="text-base font-semibold text-slate-900">{liste ? "5" : "4"}. Energiedaten</h2>
                <label className="flex items-start gap-3 cursor-pointer">
                  <input type="checkbox" checked={energiedaten} onChange={(e) => setEnergiedaten(e.target.checked)} className="mt-1" />
                  <span>
                    <span className="block text-sm font-medium text-slate-700">Gleich alle verfügbaren Energiedaten abholen</span>
                    <span className="block text-xs text-slate-500">
                      Alles, was der Prozessmonitor des Portals noch hält. Das kann je nach Größe einige Minuten bis Stunden dauern
                      und läuft im Hintergrund weiter; den Fortschritt sehen Sie auf der Seite „Datenimport“. Ältere Monate bitte als
                      Excel-Detailreport importieren.
                    </span>
                  </span>
                </label>
                <label className="flex items-start gap-3 cursor-pointer">
                  <input type="checkbox" checked={autoAbruf} onChange={(e) => setAutoAbruf(e.target.checked)} className="mt-1" />
                  <span>
                    <span className="block text-sm font-medium text-slate-700">Danach täglich automatisch abholen</span>
                    <span className="block text-xs text-slate-500">Einmal am Tag zwischen 6 und 21 Uhr; jederzeit unter Einstellungen › EDA-Portal änderbar.</span>
                  </span>
                </label>
                <button
                  onClick={anlegen}
                  disabled={laedt !== "" || auswahl.mitglieder === 0}
                  className={`${knopf} bg-emerald-700 text-white hover:bg-emerald-800`}
                >
                  {laedt === "anlegen"
                    ? "Gemeinschaft wird angelegt …"
                    : `Gemeinschaft mit ${auswahl.mitglieder} Mitgliedern und ${auswahl.zaehlpunkte} Zählpunkten anlegen`}
                </button>
              </div>
            </>
          )}
        </div>
      )}
    </div>
  );
}
