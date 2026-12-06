// Echtzeit, Prognose und Steuersignal: gemeinsame Typen und Helfer für Portal und Verwaltung.

export interface EchtzeitPunkt {
  von: string;
  erzeugung_kw: number | null;
  verbrauch_kw: number | null;
  mittel_kw: number | null;
  gesichert_90_kw: number | null;
  gesichert_99_kw: number | null;
}

export interface EchtzeitSignal {
  zeit: string;
  intervall_ende: string;
  gueltig_bis: string;
  stufe: 0 | 1 | 2;
  frei_kw_90: number;
  frei_kw_99: number;
  wunsch_kw: number;
  gemeinschaft: { frei_kw_90: number; frei_kw_99: number; teilnehmer: number };
}

export interface EchtzeitGeraet {
  id: string;
  name: string;
  pseudonym: string;
  wunsch_kw: number;
  created_at: string;
  letzter_abruf: string | null;
  letzte_meldung: string | null;
  mitglied?: string;
  signal?: EchtzeitSignal;
}

export interface EchtzeitZeitfenster {
  von: string;
  bis: string;
  mittel_kw: number;
  energie_kwh: number;
}

export interface EchtzeitUebersicht {
  enabled: boolean;
  zustand: "" | "ok" | "zu_wenig_daten" | "kein_standort" | "fehler";
  hinweis: string;
  berechnet_am: string | null;
  lat?: number | null;
  lon?: number | null;
  gemeinschaft?: string;
  mqtt?: string;
  vorschau: EchtzeitPunkt[];
  zeitfenster: EchtzeitZeitfenster[];
  geraete: EchtzeitGeraet[];
}

const WIEN = "Europe/Vienna";

export function kw(v: number | null | undefined): string {
  if (v === null || v === undefined || Number.isNaN(v)) return "–";
  return v.toLocaleString("de-AT", { minimumFractionDigits: 1, maximumFractionDigits: 1 }) + " kW";
}

export function uhrzeit(iso: string): string {
  return new Date(iso).toLocaleTimeString("de-AT", { timeZone: WIEN, hour: "2-digit", minute: "2-digit" });
}

function tagSchluessel(d: Date): string {
  return d.toLocaleDateString("sv-SE", { timeZone: WIEN });
}

// „heute“, „morgen“ oder Wochentag mit Datum, in Wiener Zeit.
export function tagName(iso: string, jetzt: Date = new Date()): string {
  const d = new Date(iso);
  if (tagSchluessel(d) === tagSchluessel(jetzt)) return "heute";
  if (tagSchluessel(d) === tagSchluessel(new Date(jetzt.getTime() + 24 * 3600 * 1000))) return "morgen";
  return d.toLocaleDateString("de-AT", { timeZone: WIEN, weekday: "long", day: "2-digit", month: "2-digit" });
}

export function vorWieLange(iso: string | null, jetzt: Date = new Date()): string {
  if (!iso) return "noch nie";
  const s = Math.max(0, Math.round((jetzt.getTime() - new Date(iso).getTime()) / 1000));
  if (s < 90) return "gerade eben";
  if (s < 3600) return `vor ${Math.round(s / 60)} Minuten`;
  if (s < 48 * 3600) return `vor ${Math.round(s / 3600)} Stunden`;
  return `vor ${Math.round(s / 86400)} Tagen`;
}

// Gesicherter Überschuss ist nie negativ: ein Defizit zählt als 0.
export function frei(v: number | null): number {
  return v !== null && v > 0 ? v : 0;
}
