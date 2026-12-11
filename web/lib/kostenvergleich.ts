// Typen und Helfer für den Kostenvergleich mit und ohne EEG (API: handler/kostenvergleich.go).

export interface KVKosten { lieferant_eur: number; netz_eur: number; abgaben_eur: number; eeg_eur: number; summe_eur: number }
export interface KVErloes { abnehmer_eur: number; eeg_eur: number; summe_eur: number }
export interface KVErgebnis {
  bezug_ohne_eeg: KVKosten;
  bezug_mit_eeg: KVKosten;
  ersparnis_eur: number;
  einspeisung_ohne_eeg: KVErloes;
  einspeisung_mit_eeg: KVErloes;
  mehrerloes_eur: number;
  vorteil_eur: number;
}
export interface KVMengen {
  verbrauch_kwh: number; eeg_bezug_kwh: number; erzeugung_kwh: number; eeg_einspeisung_kwh: number; monatsanteil: number;
}
export interface KVMonat {
  monat: string; von: string; bis: string; mengen: KVMengen; eeg: { bezug_eur: number; gutschrift_eur: number };
  ergebnis: KVErgebnis; gerechnet: boolean; ermaessigung_offen?: boolean;
}
export interface KVTarif {
  lieferant_ct_kwh: number; lieferant_grund_eur_jahr: number;
  netz_arbeit_ct_kwh: number; netz_verlust_ct_kwh: number; netz_fix_eur_jahr: number;
  elektrizitaetsabgabe_ct_kwh: number; elektrizitaetsabgabe_nicht_haushalt_ct_kwh?: number; foerderbeitrag_ct_kwh: number; foerderpauschale_eur_jahr: number;
  sonstige_abgaben_pct: number; ust_pct: number; einspeise_ct_kwh: number;
  weitere_abgaben_ct_kwh?: number; weitere_abgaben_eur_jahr?: number;
  markt_min_ct_kwh?: number; markt_min_grund_eur_jahr?: number; markt_avg_ct_kwh?: number; markt_avg_grund_eur_jahr?: number;
  markt_einspeise_max_ct_kwh?: number; markt_einspeise_avg_ct_kwh?: number;
}
export interface KVVertrag {
  lieferant_name: string; produkt_name: string;
  lieferant_ct_kwh: number | null; lieferant_grund_eur_jahr: number | null; einspeise_ct_kwh: number | null;
  geaendert_von?: string; updated_at?: string;
}
export interface KVRegeln {
  netz_reduktion_pct: number; netz_reduktion_offen?: boolean; elektrizitaetsabgabe_befreit: boolean; foerderbeitrag_befreit: boolean;
}
export interface KVAntwort {
  jahr: number; von?: string; bis?: string; hat_daten: boolean; verbraucher: boolean; erzeuger: boolean;
  summe: KVErgebnis; summe_mengen: KVMengen; monate: KVMonat[]; regeln: KVRegeln;
  gemeinschaft_typ: string; share_type: string;
  lieferant: { quelle: "mitglied" | "richtwert" | "fehlt"; name: string; produkt: string; ct_kwh: number; grund_eur_jahr: number };
  einspeisung: { quelle: "mitglied" | "richtwert" | "fehlt"; ct_kwh: number };
  tarife: { id: string; quelle: string; gueltig_ab: string; netzbetreiber: string; abgerufen_am?: string; tarif: KVTarif }[];
  vertrag: KVVertrag; plz: string; netzbetreiber: string[]; datenquelle_econtrol: boolean; hinweise: string[];
  richtwert_anderes_netz?: boolean; lieferant_anderes_netz?: boolean; quellen?: KVQuellen;
  varianten: KVVariante[]; spanne?: KVSpanne;
}

// Herkunft der Werte eines Bausteins (API: kvHerkunft).
export interface KVHerkunft { art: "econtrol" | "manuell" | "mitglied" | "datenquelle"; abgerufen_am?: string; stand?: string; testumgebung?: boolean }
export interface KVQuellen { lieferant: KVHerkunft[]; einspeisung: KVHerkunft[]; markt: KVHerkunft[]; netz: KVHerkunft[] }

const datumKurz = (iso?: string) => (iso ? new Date(iso).toLocaleDateString("de-AT") : "");

// Quellenangabe eines Bausteins in Worten. mitgliedWort: wie die eigene Angabe heißt.
export function herkunftText(l: KVHerkunft[] | undefined, mitgliedWort: string): string {
  if (!l || l.length === 0) return "";
  const teile = l.map((h) => {
    switch (h.art) {
      case "econtrol": return `E-Control Tarifkalkulator${h.abgerufen_am ? ` (abgerufen am ${datumKurz(h.abgerufen_am)})` : ""}${h.testumgebung ? ", Testumgebung" : ""}`;
      case "datenquelle": return `Verordnungen und Gesetze laut Datenquelle netzentgelte-at${h.stand ? ` (Stand ${h.stand})` : ""}`;
      case "mitglied": return mitgliedWort;
      default: return "von der Energiegemeinschaft eingetragen";
    }
  });
  return [...new Set(teile)].join("; ");
}

// nurEControl: alle Werte des Bausteins stammen aus dem Tarifkalkulator.
export const nurEControl = (l: KVHerkunft[] | undefined) => !!l && l.length > 0 && l.every((h) => h.art === "econtrol");

// Ergebnis mit anderen Lieferanten-/Einspeisepreisen (Schwankungsbreite).
export interface KVVariante {
  key: "vertrag" | "landesversorger" | "durchschnitt" | "guenstigster" | "gerechnet";
  label: string; vollstaendig: boolean;
  bezug_ohne_eeg_eur: number; bezug_mit_eeg_eur: number; ersparnis_eur: number; mehrerloes_eur: number; vorteil_eur: number;
}
export interface KVSpanne { min_vorteil_eur: number; max_vorteil_eur: number; min_key: string; max_key: string }

export interface KVGesamt {
  jahr: number; anzahl_gerechnet: number; summe: KVErgebnis; summe_mengen: KVMengen;
  mitglieder: { member_id: string; mitglieds_nr: string; name: string; verbraucher: boolean; erzeuger: boolean; gerechnet: boolean;
    vorteil_eur: number; varianten: Record<string, number> }[];
  varianten: KVVariante[]; spanne?: KVSpanne; datenquelle_econtrol: boolean; hinweise: string[]; quellen?: KVQuellen;
  berechnet_am?: string;
}

export interface KVZugang {
  konfiguriert: boolean; quelle: "einstellungen" | ""; umgebung: "test" | "produktiv" | "";
  benutzer: string; passwort_gesetzt: boolean; geaendert_am?: string;
}

// Kurzbezeichnungen der Varianten für Tabellen.
export const VARIANTE_KURZ: Record<string, string> = {
  vertrag: "Eigener Vertrag", landesversorger: "Landesversorger", durchschnitt: "Durchschnitt", guenstigster: "Günstigstes Angebot",
  gerechnet: "Wie gerechnet",
};

// Quartale aus Monatszählern (YYYY-MM → YYYY Qn), neueste zuerst.
export function quartale(abrufe: { monat: string; anzahl: number }[]): { quartal: string; anzahl: number }[] {
  const m = new Map<string, number>();
  for (const a of abrufe) {
    const q = `${a.monat.slice(0, 4)} Q${Math.floor((Number(a.monat.slice(5, 7)) - 1) / 3) + 1}`;
    m.set(q, (m.get(q) ?? 0) + a.anzahl);
  }
  return [...m.entries()].sort((a, b) => b[0].localeCompare(a[0])).map(([quartal, anzahl]) => ({ quartal, anzahl }));
}

export const eur = (v: number) =>
  new Intl.NumberFormat("de-AT", { style: "currency", currency: "EUR" }).format(v || 0);
export const kwh = (v: number) =>
  `${new Intl.NumberFormat("de-AT", { maximumFractionDigits: 0 }).format(v || 0)} kWh`;
export const ct = (v: number) =>
  `${new Intl.NumberFormat("de-AT", { minimumFractionDigits: 2, maximumFractionDigits: 2 }).format(v || 0)} ct/kWh`;
export const MONATE = ["Jänner", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"];
export const monatName = (ym: string) => MONATE[Number(ym.slice(5, 7)) - 1] ?? ym;

// Wörtlich aus den Nutzungsbedingungen der Schnittstelle (Stand 25.03.2026, Punkt 3.1.5).
export const ECONTROL_HAFTUNG =
  "Die Dateneingaben der angegebenen Preise und sonstigen Konditionen in den Tarifkalkulator der E-Control werden in der Regel durch die Elektrizitäts- und Erdgasunternehmen direkt und selbst vorgenommen. Diese Unternehmen haben die Möglichkeit, die Konditionen tagesaktuell zu halten. Für die Richtigkeit, Vollständigkeit und Aktualität, der von den Elektrizitäts- und Erdgasunternehmen selbst vorgenommenen Angaben, wird keine Haftung übernommen. Für Schäden, die sich aus fehlerhaften Inhalten oder Handlungen ergeben, welche im Vertrauen auf die Richtigkeit des Inhaltes gemacht wurden, übernimmt die E-Control keine Haftung";
