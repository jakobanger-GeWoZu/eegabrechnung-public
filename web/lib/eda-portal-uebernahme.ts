// Übernahme einer Gemeinschaft aus dem EDA-Portal: Typen und Helfer für /eegs/new/eda-portal.

import type { EdaPortalFaktor } from "@/lib/eda-portal";

export interface UebernahmeZaehlpunkt {
  zaehlpunkt: string;
  richtung: "CONSUMPTION" | "GENERATION";
  faktor: number;
  faktor_verlauf?: EdaPortalFaktor[];
  registriert_seit?: string;
  abgemeldet_am?: string;
  status_portal?: string;
  /** Standort des Zählpunkts laut Portal. */
  strasse?: string;
  plz?: string;
  ort?: string;
  /** Anlagenart laut Netzbetreiber (PV, Windkraft, Wasserkraft). */
  anlage?: string;
  /** Zustimmungs-ID (ConsentId) des Netzbetreibers gefunden. */
  zustimmung_da: boolean;
  hinweise: string[];
}

export interface UebernahmeMitglied {
  schluessel: string;
  name1: string;
  name2: string;
  titel?: string;
  email: string;
  telefon?: string;
  strasse: string;
  plz: string;
  ort: string;
  firma: boolean;
  name_aus_portal: boolean;
  beitritts_datum?: string;
  austritts_datum?: string;
  aktiv: boolean;
  zaehlpunkte: UebernahmeZaehlpunkt[];
}

export interface UebernahmeVorschau {
  portal_id: string;
  rc: string;
  ecid: string;
  name: string;
  gemeinschaft_typ: string;
  /** Nur bei EEG: RC_L / RC_R laut Portal, "" = nicht geliefert. */
  eda_share_type: "" | "RC_L" | "RC_R";
  /** Verteilungsmodell laut Netzbetreiber: S / D, "" = unbekannt. */
  eda_dis_model: "" | "S" | "D";
  netzbetreiber_ids: string[];
  mitglieder: UebernahmeMitglied[];
  zaehlpunkte: number;
  hinweise: string[];
}

export interface UebernahmeGemeinschaft {
  portal_id: string;
  rc: string;
  ecid: string;
  gemeinschaft_typ: string;
  name?: string;
  vorhanden_eeg_id?: string;
  vorhanden_name?: string;
}

export const TYP_TEXT: Record<string, string> = {
  EEG: "Erneuerbare-Energie-Gemeinschaft",
  GEA: "Gemeinschaftliche Erzeugungsanlage",
  BEG: "Bürgerenergiegemeinschaft",
  P2P: "Peer-to-Peer",
  EVA: "Eigenversorgungsanlage",
};

/** Wie viele Mitglieder und Zählpunkte mit der aktuellen Auswahl angelegt würden. */
export function zaehleAuswahl(
  v: UebernahmeVorschau,
  eingaben: Record<string, { uebernehmen: boolean }>,
): { mitglieder: number; zaehlpunkte: number } {
  let mitglieder = 0;
  let zaehlpunkte = 0;
  for (const m of v.mitglieder) {
    if (eingaben[m.schluessel]?.uebernehmen === false) continue;
    mitglieder++;
    zaehlpunkte += m.zaehlpunkte.length;
  }
  return { mitglieder, zaehlpunkte };
}
