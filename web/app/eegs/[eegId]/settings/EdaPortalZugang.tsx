"use client";

// Einstellungen › EDA-Portal (eigener Reiter): Zugang zum EDA-Portal je Gemeinschaft.
// Eigene Abfragen, nicht Teil des großen Einstellungsformulars. Ohne EDA_PORTAL_ENABLED an
// der API (404) wird nichts angezeigt. Das Passwort kommt nie zurück in den Browser.

import { useEffect, useState } from "react";
import Link from "next/link";
import type { EdaPortalStand } from "@/lib/eda-portal";
import { zeitpunktText } from "@/lib/eda-portal";

const inputClass =
  "w-full px-3 py-2 border border-slate-300 rounded-lg text-slate-900 placeholder-slate-400 focus:outline-none focus:ring-2 focus:ring-blue-500 focus:border-transparent disabled:bg-slate-50 disabled:text-slate-500";
const labelClass = "block text-sm font-medium text-slate-700 mb-1.5";
const knopf =
  "px-4 py-2 text-sm font-medium rounded-lg transition-colors disabled:opacity-50 disabled:cursor-not-allowed";

type Meldung = { art: "ok" | "fehler"; text: string } | null;

export default function EdaPortalZugang({ eegId, istAdmin }: { eegId: string; istAdmin: boolean }) {
  const [stand, setStand] = useState<EdaPortalStand | null>(null);
  const [aus, setAus] = useState(false);
  const [aktiv, setAktiv] = useState(false);
  const [email, setEmail] = useState("");
  const [passwort, setPasswort] = useState("");
  const [portalId, setPortalId] = useState("");
  const [autoAbruf, setAutoAbruf] = useState(false);
  const [beschaeftigt, setBeschaeftigt] = useState<"" | "speichern" | "pruefen" | "loeschen">("");
  const [meldung, setMeldung] = useState<Meldung>(null);

  function uebernehmen(s: EdaPortalStand) {
    setStand(s);
    setAktiv(s.zugang.aktiv);
    setEmail(s.zugang.email);
    setPortalId(s.zugang.portal_id_manuell ? s.zugang.portal_id : "");
    setAutoAbruf(s.zugang.auto_abruf);
    setPasswort("");
  }

  useEffect(() => {
    (async () => {
      const res = await fetch(`/api/eegs/${eegId}/eda-portal`, { cache: "no-store" });
      if (res.status === 404) {
        setAus(true);
        return;
      }
      if (res.ok) uebernehmen(await res.json());
      else setMeldung({ art: "fehler", text: "Der Zugang konnte nicht geladen werden." });
    })();
  }, [eegId]);

  if (aus) return null;
  if (!stand) {
    return meldung ? <p className="mt-6 max-w-2xl text-sm text-red-700">{meldung.text}</p> : null;
  }

  const z = stand.zugang;

  async function speichern(e: React.FormEvent) {
    e.preventDefault();
    setMeldung(null);
    if (aktiv && !email.trim()) {
      setMeldung({ art: "fehler", text: "Zum Einschalten bitte die E-Mail-Adresse des Portals eintragen." });
      return;
    }
    if (aktiv && !z.passwort_gesetzt && !passwort) {
      setMeldung({ art: "fehler", text: "Zum Einschalten bitte das Passwort des Portals eintragen." });
      return;
    }
    setBeschaeftigt("speichern");
    try {
      const res = await fetch(`/api/eegs/${eegId}/eda-portal`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ aktiv, email, passwort, portal_id: portalId, auto_abruf: autoAbruf }),
      });
      const daten = await res.json().catch(() => ({}));
      if (!res.ok) {
        setMeldung({ art: "fehler", text: daten.error || "Speichern fehlgeschlagen." });
        return;
      }
      uebernehmen(daten as EdaPortalStand);
      setMeldung({ art: "ok", text: "Gespeichert." });
    } finally {
      setBeschaeftigt("");
    }
  }

  async function pruefen() {
    setMeldung(null);
    setBeschaeftigt("pruefen");
    try {
      const res = await fetch(`/api/eegs/${eegId}/eda-portal/pruefen`, { method: "POST" });
      const daten = await res.json().catch(() => ({}));
      if (!res.ok) {
        setMeldung({ art: "fehler", text: daten.error || "Die Verbindung konnte nicht geprüft werden." });
        return;
      }
      const neu = await fetch(`/api/eegs/${eegId}/eda-portal`, { cache: "no-store" });
      if (neu.ok) uebernehmen(await neu.json());
      setMeldung({
        art: "ok",
        text: `Verbindung in Ordnung: Gemeinschaft im Portal gefunden (Portal-ID ${daten.portal_id}), ${daten.zaehlpunkte} Zählpunkte.`,
      });
    } finally {
      setBeschaeftigt("");
    }
  }

  async function loeschen() {
    if (!window.confirm("Zugangsdaten zum EDA-Portal für diese Gemeinschaft löschen? Bereits abgeholte Energiedaten bleiben erhalten.")) return;
    setMeldung(null);
    setBeschaeftigt("loeschen");
    try {
      const res = await fetch(`/api/eegs/${eegId}/eda-portal`, { method: "DELETE" });
      if (!res.ok) {
        const daten = await res.json().catch(() => ({}));
        setMeldung({ art: "fehler", text: daten.error || "Löschen fehlgeschlagen." });
        return;
      }
      const neu = await fetch(`/api/eegs/${eegId}/eda-portal`, { cache: "no-store" });
      if (neu.ok) uebernehmen(await neu.json());
      setMeldung({ art: "ok", text: "Zugangsdaten gelöscht." });
    } finally {
      setBeschaeftigt("");
    }
  }

  const gesperrt = !istAdmin || beschaeftigt !== "";

  return (
    <div className="mt-6 max-w-2xl bg-white rounded-xl border border-slate-200 p-6 space-y-5">
      <div>
        <div className="flex flex-wrap items-center gap-2">
          <h2 className="text-base font-semibold text-slate-900">EDA-Portal-Abruf</h2>
          <span className="text-xs font-medium text-amber-800 bg-amber-100 border border-amber-200 rounded px-2 py-0.5">
            inoffizielle Schnittstelle
          </span>
        </div>
        <p className="text-xs text-slate-500 mt-1">
          Holt die Viertelstundenwerte aus dem Prozessmonitor des EDA-Portals (eda-portal.at) – mit den Zugangsdaten, mit
          denen Sie sich auch im Browser dort anmelden. Gestartet wird auf der Seite{" "}
          <Link href={`/eegs/${eegId}/import`} className="text-blue-700 hover:underline">
            Datenimport
          </Link>
          .
        </p>
      </div>

      <div className="p-3 bg-amber-50 border border-amber-200 rounded-lg text-sm text-amber-900 space-y-1.5">
        <p>
          <strong>Bitte vor dem Einschalten beachten:</strong> Die Plattform nutzt dieselbe Schnittstelle wie die Webseite
          des Portals. Sie ist nicht offiziell dokumentiert, kann sich jederzeit ändern und dann bis zu einer Anpassung
          ausfallen. Es wird nur gelesen, schonend und mit Pausen zwischen den Aufrufen.
        </p>
        <p>
          Ob die EDA GmbH diese Art des Zugriffs erlaubt, ist nicht geklärt. Wir empfehlen, das vorab mit der EDA
          abzustimmen. Der Excel-Import bleibt immer als Weg verfügbar.
        </p>
        <p>
          Das Passwort wird verschlüsselt gespeichert und nie wieder angezeigt. Ein eigenes Portal-Konto nur für die
          Plattform ist besser als ein persönliches.
        </p>
      </div>

      {!istAdmin && <p className="text-sm text-slate-500">Nur Administratoren können den Zugang ändern.</p>}

      <form onSubmit={speichern} className="space-y-4">
        <label className="flex items-start gap-3 cursor-pointer">
          <input
            type="checkbox"
            checked={aktiv}
            disabled={gesperrt}
            onChange={(e) => setAktiv(e.target.checked)}
            className="mt-0.5 h-4 w-4 rounded border-slate-300"
          />
          <span>
            <span className="block text-sm font-medium text-slate-700">Abruf aus dem EDA-Portal für diese Gemeinschaft einschalten</span>
            <span className="block text-xs text-slate-500">Ausgeschaltet bleibt der Zugang gespeichert, es wird aber nichts abgeholt.</span>
          </span>
        </label>

        <div className="grid sm:grid-cols-2 gap-4">
          <div>
            <label className={labelClass} htmlFor="eda-portal-email">E-Mail-Adresse (Portal-Anmeldung)</label>
            <input
              id="eda-portal-email"
              type="email"
              autoComplete="off"
              value={email}
              disabled={gesperrt}
              onChange={(e) => setEmail(e.target.value)}
              className={inputClass}
            />
          </div>
          <div>
            <label className={labelClass} htmlFor="eda-portal-passwort">Passwort</label>
            <input
              id="eda-portal-passwort"
              type="password"
              autoComplete="new-password"
              value={passwort}
              disabled={gesperrt}
              placeholder={z.passwort_gesetzt ? "gespeichert (leer = unverändert)" : ""}
              onChange={(e) => setPasswort(e.target.value)}
              className={inputClass}
            />
            {z.passwort_unlesbar && (
              <p className="text-xs text-red-700 mt-1">
                Das gespeicherte Passwort lässt sich nicht mehr lesen (z. B. weil der Schlüssel des Servers gewechselt
                hat). Bitte das Passwort neu eingeben und speichern.
              </p>
            )}
          </div>
        </div>

        <div>
          <label className={labelClass} htmlFor="eda-portal-id">Portal-ID der Gemeinschaft (optional)</label>
          <input
            id="eda-portal-id"
            value={portalId}
            disabled={gesperrt}
            placeholder={z.portal_id && !z.portal_id_manuell ? `automatisch gefunden: ${z.portal_id}` : "leer = automatisch über die RC-Nummer"}
            onChange={(e) => setPortalId(e.target.value)}
            className={inputClass}
          />
          <p className="text-xs text-slate-500 mt-1">
            Normalerweise leer lassen: Die Gemeinschaft wird über die RC-Nummer
            {stand.rc_nummer ? ` ${stand.rc_nummer}` : " (Marktpartner-ID der Gemeinschaft)"} gefunden. Nur nötig, wenn das Konto mehrere
            Gemeinschaften sieht und die Suche nicht eindeutig ist.
          </p>
        </div>

        <label className="flex items-start gap-3 cursor-pointer">
          <input
            type="checkbox"
            checked={autoAbruf}
            disabled={gesperrt}
            onChange={(e) => setAutoAbruf(e.target.checked)}
            className="mt-0.5 h-4 w-4 rounded border-slate-300"
          />
          <span>
            <span className="block text-sm font-medium text-slate-700">Täglich automatisch abholen</span>
            <span className="block text-xs text-slate-500">
              Einmal am Tag zwischen 6 und 21 Uhr werden neue Nachrichten geholt. Empfohlen, weil nicht bekannt ist, wie lange
              das Portal die Nachrichten aufbewahrt.
            </span>
          </span>
        </label>

        {meldung && (
          <div
            className={`p-3 rounded-lg text-sm border ${
              meldung.art === "ok" ? "bg-green-50 border-green-200 text-green-800" : "bg-red-50 border-red-200 text-red-800"
            }`}
          >
            {meldung.text}
          </div>
        )}

        {istAdmin && (
          <div className="flex flex-wrap gap-2">
            <button type="submit" disabled={gesperrt} className={`${knopf} bg-blue-600 text-white hover:bg-blue-700`}>
              {beschaeftigt === "speichern" ? "Wird gespeichert …" : "Zugang speichern"}
            </button>
            <button
              type="button"
              onClick={pruefen}
              disabled={gesperrt || !z.eingerichtet || !z.passwort_gesetzt}
              title={!z.passwort_gesetzt ? "Zuerst E-Mail-Adresse und Passwort speichern" : undefined}
              className={`${knopf} border border-slate-300 text-slate-700 hover:bg-slate-50`}
            >
              {beschaeftigt === "pruefen" ? "Verbindung wird geprüft …" : "Verbindung prüfen"}
            </button>
            {z.eingerichtet && (
              <button
                type="button"
                onClick={loeschen}
                disabled={gesperrt}
                className={`${knopf} text-red-700 hover:bg-red-50 ml-auto`}
              >
                Zugangsdaten löschen
              </button>
            )}
          </div>
        )}
        {z.aktualisiert_am && (
          <p className="text-xs text-slate-400">Zuletzt geändert {zeitpunktText(z.aktualisiert_am)}.</p>
        )}
      </form>
    </div>
  );
}
