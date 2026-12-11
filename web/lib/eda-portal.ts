// EDA-Portal-Abruf: Typen und kleine Helfer für Karte (Import-Seite) und Einstellungen.

export interface EdaPortalZugang {
  eingerichtet: boolean;
  aktiv: boolean;
  email: string;
  passwort_gesetzt: boolean;
  /** Gespeichertes Passwort nicht mehr lesbar (Schlüssel geändert): bitte neu eingeben. */
  passwort_unlesbar?: boolean;
  portal_id: string;
  portal_id_manuell: boolean;
  auto_abruf: boolean;
  aktualisiert_am?: string;
}

export type EdaPortalAbrufStatus = "laeuft" | "fertig" | "fehler" | "abgebrochen";

export interface EdaPortalAbruf {
  id: string;
  status: EdaPortalAbrufStatus;
  ausloeser: "manuell" | "automatisch";
  von: string;
  bis: string;
  gestartet_am: string;
  beendet_am?: string;
  seiten: number;
  nachrichten: number;
  bekannt: number;
  eingelesen: number;
  ohne_zaehlpunkt: number;
  uebersprungen: number;
  fehlerhaft: number;
  /** Offene ältere Nachrichten, die außerhalb des Zeitraums erneut über ihre ID geholt wurden. */
  nachgeholt?: number;
  werte: number;
  werte_l3: number;
  werte_behalten: number;
  erster_tag?: string;
  letzter_tag?: string;
  zaehlpunkte_fehlen: string[];
  meldung: string;
  /** Abschnitte (Kalendermonate nach Eingang); 0 bei älteren Abrufen. */
  abschnitt?: number;
  abschnitte?: number;
  abschnitt_nachrichten?: number;
  /** Bis zu diesem Tag ist alles bearbeitet; ein neuer Abruf setzt dort fort. */
  fertig_bis?: string;
}

export interface EdaPortalStand {
  zugang: EdaPortalZugang;
  rc_nummer: string;
  umstiegsdatum: string | null;
  abrufe: EdaPortalAbruf[];
  laufend: EdaPortalAbruf | null;
  vorschlag_von: string;
  fruehester_tag: string;
}

export interface EdaPortalFaktor {
  von: string;
  bis: string;
  faktor: number;
}

export interface EdaPortalAbgleichZeile {
  zaehlpunkt: string;
  im_portal: boolean;
  in_plattform: boolean;
  richtung_portal?: string;
  richtung_plattform?: string;
  status_portal?: string;
  faktor_portal?: number;
  faktor_plattform?: number;
  faktor_verlauf?: EdaPortalFaktor[];
  angemeldet_portal?: string;
  registriert_seit?: string;
  teilnehmer?: string;
  hinweise: string[];
}

export const STATUS_TEXT: Record<EdaPortalAbrufStatus, string> = {
  laeuft: "läuft",
  fertig: "fertig",
  fehler: "Fehler",
  abgebrochen: "abgebrochen",
};

/** JJJJ-MM-TT → TT.MM.JJJJ (leer bleibt leer). */
export function datumText(iso?: string | null): string {
  if (!iso) return "";
  const [j, m, t] = iso.slice(0, 10).split("-");
  return j && m && t ? `${t}.${m}.${j}` : iso;
}

/** Zeitpunkt in Wiener Zeit, kurz. */
export function zeitpunktText(iso?: string | null): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  return d.toLocaleString("de-AT", { timeZone: "Europe/Vienna", dateStyle: "short", timeStyle: "short" });
}

/** Ganze Zahl mit Tausenderpunkten. */
export function zahl(n: number): string {
  return n.toLocaleString("de-AT", { maximumFractionDigits: 0 });
}

/** Fortschritt eines laufenden Abrufs als Satz. */
export function fortschrittText(a: EdaPortalAbruf): string {
  if ((a.nachgeholt ?? 0) > 0) {
    // Nach allen Abschnitten: offene Nachrichten (z. B. nach Korrektur eines Zählpunkts).
    return `Alle Abschnitte gelesen; ${zahl(a.nachgeholt ?? 0)} ältere offene Nachrichten erneut versucht …`;
  }
  const erledigt = a.bekannt + a.eingelesen + a.ohne_zaehlpunkt + a.uebersprungen + a.fehlerhaft;
  const teil = (a.abschnitte ?? 0) > 1 ? `Abschnitt ${zahl(a.abschnitt ?? 0)} von ${zahl(a.abschnitte ?? 0)}: ` : "";
  if (a.nachrichten === 0 || erledigt === 0) {
    if (teil) return `${teil}Liste der Nachrichten wird gelesen (${zahl(a.nachrichten)} Nachrichten bisher) …`;
    return a.seiten > 0
      ? `Liste der Nachrichten wird gelesen (Seite ${zahl(a.seiten)}, ${zahl(a.nachrichten)} Nachrichten) …`
      : "Anmeldung beim EDA-Portal …";
  }
  return `${teil}${zahl(erledigt)} von ${zahl(a.nachrichten)} Nachrichten bearbeitet, ${zahl(a.eingelesen)} neu eingelesen …`;
}

/** Anteil 0..1 für den Fortschrittsbalken (null = unbestimmt). */
export function fortschrittAnteil(a: EdaPortalAbruf): number | null {
  const erledigt = a.bekannt + a.eingelesen + a.ohne_zaehlpunkt + a.uebersprungen + a.fehlerhaft;
  const gesamt = a.abschnitte ?? 0;
  if (gesamt > 0 && (a.abschnitt ?? 0) > 0) {
    // Frühere Abschnitte sind fertig; im aktuellen fehlen noch nachrichten − erledigt.
    const imAbschnitt = a.abschnitt_nachrichten ?? 0;
    const teil = imAbschnitt > 0 ? Math.max(0, Math.min(1, 1 - (a.nachrichten - erledigt) / imAbschnitt)) : 0;
    return Math.min(1, ((a.abschnitt ?? 1) - 1 + teil) / gesamt);
  }
  if (a.nachrichten === 0 || erledigt === 0) return null;
  return Math.min(1, erledigt / a.nachrichten);
}

/** Tage seit dem letzten erfolgreichen Abruf (null = noch keiner). */
export function tageSeitErfolg(abrufe: EdaPortalAbruf[], jetzt: Date = new Date()): number | null {
  const ok = abrufe.find((a) => a.status === "fertig");
  if (!ok) return null;
  return Math.floor((jetzt.getTime() - new Date(ok.gestartet_am).getTime()) / 86_400_000);
}

/** Energierichtung lesbar. */
export function richtungText(r?: string): string {
  if (r === "CONSUMPTION") return "Bezug";
  if (r === "GENERATION") return "Einspeisung";
  return "–";
}

/** Zählpunkt gekürzt für schmale Tabellen: „…“ + die letzten 13 Zeichen. */
export function zaehlpunktKurz(zp: string): string {
  return zp.length > 13 ? `…${zp.slice(-13)}` : zp;
}
