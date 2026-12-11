"use client";

// Reiterleiste des aktuellen Bereichs und Hinweis für ausgeschaltete Funktionen.
// Wird einmal im EEG-Layout eingebunden; die Seiten selbst bleiben unverändert.
// Einträge kommen aus lib/navigation.ts (Regeln: docs/navigation.md).

import Link from "next/link";
import { usePathname, useSearchParams } from "next/navigation";
import clsx from "clsx";
import {
  ausgeschalteteFunktion, eegHref, eegRestpfad, findeOrt, FUNKTIONEN, funktionLabel,
  sichtbareReiter, type FunktionenStand,
} from "@/lib/navigation";
import { useOffeneBeitritte, ZahlMarke } from "@/lib/offene-beitritte";

export function Reiterleiste({ reiter }: { reiter: { href: string; label: string; aktiv: boolean; marke?: React.ReactNode }[] }) {
  if (reiter.length < 2) return null;
  return (
    <div className="px-4 sm:px-8 pt-6">
      <nav className="flex gap-1 border-b border-slate-200 overflow-x-auto" aria-label="Reiter">
        {reiter.map((r) => (
          <Link
            key={r.href}
            href={r.href}
            aria-current={r.aktiv ? "page" : undefined}
            className={clsx(
              "inline-flex items-center gap-2 px-4 py-2 text-sm font-medium rounded-t-lg transition-colors border-b-2 -mb-px whitespace-nowrap",
              r.aktiv
                ? "border-blue-600 text-blue-700 bg-white"
                : "border-transparent text-slate-500 hover:text-slate-700 hover:bg-slate-50"
            )}
          >
            {r.label}
            {r.marke}
          </Link>
        ))}
      </nav>
    </div>
  );
}

export default function BereichRahmen({
  stand,
  children,
}: {
  stand: FunktionenStand;
  children: React.ReactNode;
}) {
  const pathname = usePathname();
  const tab = useSearchParams().get("tab");
  const ort = eegRestpfad(pathname);
  const bereich = ort ? findeOrt(ort.rest) : null;
  // Zahl am Reiter "Beitritte" (nur im Bereich Mitglieder geladen).
  const offeneBeitritte = useOffeneBeitritte(
    ort?.eegId ?? null,
    bereich?.bereich.key === "mitglieder" && stand.beitritte !== false,
    pathname,
  );
  if (!ort) return <>{children}</>;

  const aus = ausgeschalteteFunktion(ort.rest, tab, stand);
  if (aus) {
    return (
      <div className="p-8">
        <div className="max-w-xl p-6 bg-white rounded-xl border border-slate-200">
          <h1 className="text-lg font-semibold text-slate-900">„{funktionLabel(aus)}“ ist ausgeschaltet</h1>
          <p className="text-sm text-slate-600 mt-2">
            Diese Funktion ist für diese Gemeinschaft ausgeschaltet. Gespeicherte Daten bleiben erhalten.
          </p>
          <p className="text-sm text-slate-500 mt-2">{FUNKTIONEN.find((f) => f.key === aus)?.beschreibung}</p>
          <Link
            href={eegHref(ort.eegId, "settings/funktionen")}
            className="inline-block mt-4 px-4 py-2 bg-blue-700 text-white text-sm font-medium rounded-lg hover:bg-blue-800"
          >
            Unter Einstellungen › Funktionen einschalten
          </Link>
        </div>
      </div>
    );
  }

  const reiter = bereich
    ? sichtbareReiter(bereich.bereich, stand).map((r) => ({
        href: eegHref(ort.eegId, r.pfad),
        label: r.label,
        aktiv: bereich.reiter?.pfad === r.pfad,
        marke: r.funktion === "beitritte"
          ? <ZahlMarke anzahl={offeneBeitritte} titel={`${offeneBeitritte} Beitritt(e) warten auf Prüfung`} />
          : undefined,
      }))
    : [];

  return (
    <>
      <Reiterleiste reiter={reiter} />
      {children}
    </>
  );
}
