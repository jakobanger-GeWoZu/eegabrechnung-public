"use client";

// Hinweis auf /eegs/new: bestehende Gemeinschaft aus dem EDA-Portal übernehmen.
// Nur sichtbar, wenn die API den EDA-Portal-Abruf kennt (EDA_PORTAL_ENABLED=true).

import { useEffect, useState } from "react";
import Link from "next/link";

export default function EdaPortalUebernahmeHinweis() {
  const [an, setAn] = useState(false);
  useEffect(() => {
    fetch("/api/eda-portal", { cache: "no-store" })
      .then((r) => setAn(r.ok))
      .catch(() => setAn(false));
  }, []);
  if (!an) return null;
  return (
    <div className="mb-6 p-4 bg-emerald-50 border border-emerald-200 rounded-xl flex flex-wrap items-center justify-between gap-3">
      <div>
        <p className="font-medium text-emerald-900">Gemeinschaft läuft schon im EDA-Portal?</p>
        <p className="text-sm text-emerald-800 mt-0.5">
          Stammdaten, Mitglieder, Zählpunkte, Teilnahmefaktoren und Energiedaten direkt aus dem EDA-Portal übernehmen.
        </p>
      </div>
      <Link
        href="/eegs/new/eda-portal"
        className="px-4 py-2 text-sm font-medium rounded-lg bg-emerald-700 text-white hover:bg-emerald-800"
      >
        Aus dem EDA-Portal übernehmen
      </Link>
    </div>
  );
}
