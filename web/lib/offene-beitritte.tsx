"use client";

// Anzahl der Beitrittsanträge, die auf die Prüfung durch die Verwaltung warten (Status "pending",
// wie in "Zu tun" auf der Übersicht). Für die Zahl neben "Mitglieder" und am Reiter "Beitritte".
import { useEffect, useState } from "react";

export function useOffeneBeitritte(eegId: string | null, aktiv: boolean, neuLadenBei: string): number {
  const [stand, setStand] = useState<{ eegId: string; anzahl: number } | null>(null);
  useEffect(() => {
    if (!eegId || !aktiv) return;
    let abgebrochen = false;
    fetch(`/api/eegs/${eegId}/onboarding`, { cache: "no-store" })
      .then((r) => (r.ok ? r.json() : null))
      .catch(() => null)
      .then((liste: { status?: string }[] | null) => {
        if (abgebrochen) return;
        const anzahl = Array.isArray(liste) ? liste.filter((o) => o.status === "pending").length : 0;
        setStand({ eegId, anzahl });
      });
    return () => {
      abgebrochen = true;
    };
  }, [eegId, aktiv, neuLadenBei]);
  return aktiv && stand && stand.eegId === eegId ? stand.anzahl : 0;
}

export function ZahlMarke({ anzahl, titel }: { anzahl: number; titel: string }) {
  if (anzahl <= 0) return null;
  return (
    <span
      title={titel}
      aria-label={titel}
      className="ml-auto inline-flex min-w-5 h-5 items-center justify-center rounded-full bg-amber-100 px-1.5 text-[11px] font-semibold text-amber-800"
    >
      {anzahl}
    </span>
  );
}
