// Schalter je EEG (GET/PUT /api/v1/eegs/{eegID}/funktionen). Bewusst nicht in lib/api.ts,
// damit die Menüführung als eigener Block vom Kern ablösbar bleibt.
import { FUNKTIONEN, type FunktionKey, type FunktionenStand } from "./navigation";

export interface FunktionStatus {
  key: FunktionKey;
  aktiv: boolean;
  gesperrt: boolean;
  grund?: string;
}

export interface FunktionenAntwort {
  funktionen: FunktionStatus[];
  nowcast_verfuegbar: boolean;
  /** Nur Admins dürfen Schalter ändern. Fehlt bei älterer API. */
  darf_aendern?: boolean;
}

/** Schalter, die es nur gibt, wenn die API sie liefert. eda_portal: Vorbereitung für den separaten
 *  Beitrag „EDA-Portal-Abruf“, im Kern nie geliefert und damit unsichtbar. */
const NUR_VOM_SERVER: FunktionKey[] = ["eda_portal"];

/** Ohne Antwort (API alt oder nicht erreichbar) wird nichts ausgeblendet, außer Funktionen,
 *  die die Installation vielleicht gar nicht hat (sonst zeigte das Menü tote Einträge). */
export function standAus(a: FunktionenAntwort | null): FunktionenStand {
  const out: FunktionenStand = {};
  if (!a) {
    for (const f of FUNKTIONEN) out[f.key] = !NUR_VOM_SERVER.includes(f.key);
    return out;
  }
  for (const f of a?.funktionen ?? []) out[f.key] = f.aktiv;
  return out;
}

/** Serverseitig (Layouts, Seiten). null, wenn die API die Schalter nicht kennt oder nicht erreichbar ist. */
export async function ladeFunktionen(token: string, eegId: string): Promise<FunktionenAntwort | null> {
  const base = process.env.API_INTERNAL_URL || "http://localhost:8080";
  try {
    const res = await fetch(`${base}/api/v1/eegs/${eegId}/funktionen`, {
      headers: { Authorization: `Bearer ${token}` },
      cache: "no-store",
    });
    if (!res.ok) return null;
    return (await res.json()) as FunktionenAntwort;
  } catch {
    return null;
  }
}

/** Ereignis, mit dem die Seitenleiste nach einer Änderung neu lädt. */
export const FUNKTIONEN_GEAENDERT = "eeg-funktionen-geaendert";
