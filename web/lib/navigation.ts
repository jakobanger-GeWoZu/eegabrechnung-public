// Zentrale Liste der Menüführung (Regeln: docs/navigation.md).
//
// Seitenleiste, Reiterleisten, Einstellungs-Seitenleiste, die Seite „Funktionen“ und die
// Hinweisseite für ausgeschaltete Funktionen werden aus diesen Listen erzeugt. Eine neue
// Seite wird nur hier eingetragen, nie von Hand in nav.tsx.
//
// Reine Daten und Funktionen ohne React, damit sie mit `node --test` prüfbar bleiben
// (lib/navigation.test.mjs).

/** Schlüssel der Schalter je EEG, gleich wie in api/internal/handler/funktionen.go. */
export type FunktionKey =
  | "beitritte"
  | "mehrfachteilnahme"
  | "werbepraemien"
  | "zusatzzaehler"
  | "eda"
  | "eda_portal"
  | "buchhaltung"
  | "aussendungen";

/** Stand der Schalter einer EEG; fehlt ein Schlüssel, gilt die Funktion als aus. */
export type FunktionenStand = Partial<Record<FunktionKey, boolean>>;

export interface Funktion {
  key: FunktionKey;
  label: string;
  gruppe: "Mitglieder" | "Energie" | "Abrechnung" | "Kommunikation";
  beschreibung: string;
}

/** Reihenfolge und Texte der Seite Einstellungen › Funktionen. */
export const FUNKTIONEN: Funktion[] = [
  { key: "beitritte", label: "Beitritte", gruppe: "Mitglieder",
    beschreibung: "Liste der Beitrittsanträge (Reiter Mitglieder › Beitritte) mit der Zahl wartender Anträge. Ausschalten blendet nur aus: Das öffentliche Beitrittsformular bleibt über seinen Link erreichbar und nimmt weiter Anträge an. Lässt sich erst ausschalten, wenn kein Antrag mehr in Bearbeitung ist." },
  { key: "mehrfachteilnahme", label: "Mehrfachteilnahme", gruppe: "Mitglieder",
    beschreibung: "Zählpunkte, die gleichzeitig an mehreren Gemeinschaften teilnehmen (Reiter Mitglieder › Mehrfachteilnahme)." },
  { key: "werbepraemien", label: "Werbeprämien", gruppe: "Mitglieder",
    beschreibung: "Mitglieder werben Mitglieder: Empfehlungscodes im Portal und Prämien auf der Rechnung (Reiter Mitglieder › Werbeprämien). Wirkt nicht nur auf das Menü: Ausgeschaltet verschwindet der Reiter im Mitgliederportal, Empfehlungscodes beim Beitritt werden ignoriert und es entstehen keine neuen Prämien; bereits vergebene Prämien werden weiter verrechnet." },
  { key: "zusatzzaehler", label: "Zusatzzähler", gruppe: "Mitglieder",
    beschreibung: "Manuell abgelesene Nebenzähler (z. B. Wärmepumpe) je Mitglied, als eigene Zeile auf der Rechnung. Wirkt auf die Abrechnung: Ausgeschaltet werden Zusatzzähler in neuen Rechnungen nicht mehr berechnet; erfasste Zähler und Ablesungen bleiben gespeichert." },
  { key: "eda", label: "EDA (Datenaustausch mit dem Netzbetreiber)", gruppe: "Energie",
    beschreibung: "Offizieller Datenaustausch mit dem Netzbetreiber über das edanet-Postfach oder den PONTON X/P Messenger: An- und Abmeldung, Teilnahmefaktor, Messdaten (Menüpunkt EDA, Einstellungen › EDA). Lässt sich nur ausschalten, solange keine EDA-Zugangsdaten gespeichert sind, die Gemeinschaft nicht über PONTON sendet und kein EDA-Vorgang mehr läuft. Hinweis: Ist der EDA-Dienst des Servers insgesamt auf PONTON gestellt (EDA_TRANSPORT=PONTON), laufen alle Gemeinschaften über den Messenger, auch wenn dieser Schalter aus ist." },
  // Vorbereitung für den separaten Beitrag „EDA-Portal-Abruf“: nur sichtbar, wenn die API den
  // Schalter liefert (Abruf installiert und EDA_PORTAL_ENABLED=true). Im Kern nie sichtbar.
  { key: "eda_portal", label: "EDA-Portal (inoffiziell)", gruppe: "Energie",
    beschreibung: "Energiedaten mit den Zugangsdaten der Gemeinschaft direkt aus dem EDA-Portal abholen, ohne Excel-Download (Karte unter Daten importieren, Einstellungen › EDA-Portal). Nutzt eine nicht offiziell dokumentierte Schnittstelle des Portals." },
  { key: "buchhaltung", label: "Buchhaltung", gruppe: "Abrechnung",
    beschreibung: "Buchhaltungsexport (DATEV/XLSX) und Einnahmen-Ausgaben-Rechnung mit UVA (Menüpunkt Buchhaltung). Ausschalten blendet nur aus." },
  { key: "aussendungen", label: "Aussendungen", gruppe: "Kommunikation",
    beschreibung: "E-Mails an ausgewählte oder alle Mitglieder schreiben (Reiter E-Mails › Aussendungen). Ausschalten blendet nur aus; Mails, die gerade in der Warteschlange stehen, werden noch versendet." },
];

/** Hinweise ohne Schalter auf der Seite Funktionen, je Gruppe unter den Schaltern. */
export const FESTE_FUNKTIONEN: { gruppe: Funktion["gruppe"]; label: string; stand: string; beschreibung: string }[] = [
  { gruppe: "Energie", label: "Excel-Import und Stammdaten", stand: "immer an",
    beschreibung: "Energiedaten aus dem Excel-Export des EDA-Portals und Stammdaten (XLSX) einlesen (Menüpunkt Daten importieren)." },
];

export function funktionLabel(key: FunktionKey): string {
  return FUNKTIONEN.find((f) => f.key === key)?.label ?? key;
}

/** Symbole als SVG-Pfad (24×24, stroke), gezeichnet in nav.tsx. */
export const ICONS = {
  uebersicht: "M3 12l2-2m0 0l7-7 7 7M5 10v10a1 1 0 001 1h3m10-11l2 2m-2-2v10a1 1 0 01-1 1h-3m-6 0a1 1 0 001-1v-4a1 1 0 011-1h2a1 1 0 011 1v4a1 1 0 001 1m-6 0h6",
  mitglieder: "M17 20h5v-2a3 3 0 00-5.356-1.857M17 20H7m10 0v-2c0-.656-.126-1.283-.356-1.857M7 20H2v-2a3 3 0 015.356-1.857M7 20v-2c0-.656.126-1.283.356-1.857m0 0a5.002 5.002 0 019.288 0M15 7a3 3 0 11-6 0 3 3 0 016 0z",
  emails: "M3 8l7.89 5.26a2 2 0 002.22 0L21 8M5 19h14a2 2 0 002-2V7a2 2 0 00-2-2H5a2 2 0 00-2 2v10a2 2 0 002 2z",
  import: "M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-8l-4-4m0 0L8 8m4-4v12",
  eda: "M8 10h.01M12 10h.01M16 10h.01M9 16H5a2 2 0 01-2-2V6a2 2 0 012-2h14a2 2 0 012 2v8a2 2 0 01-2 2h-5l-5 5v-5z",
  auswertungen: "M9 19v-6a2 2 0 00-2-2H5a2 2 0 00-2 2v6a2 2 0 002 2h2a2 2 0 002-2zm0 0V9a2 2 0 012-2h2a2 2 0 012 2v10m-6 0a2 2 0 002 2h2a2 2 0 002-2m0 0V5a2 2 0 012-2h2a2 2 0 012 2v14a2 2 0 01-2 2h-2a2 2 0 01-2-2z",
  abrechnung: "M9 14l6-6m-5.5.5h.01m4.99 5h.01M19 21V5a2 2 0 00-2-2H7a2 2 0 00-2 2v16l3.5-2 3.5 2 3.5-2 3.5 2z",
  tarife: "M7 7h.01M7 3h5c.512 0 1.024.195 1.414.586l7 7a2 2 0 010 2.828l-7 7a2 2 0 01-2.828 0l-7-7A1.994 1.994 0 013 12V7a4 4 0 014-4z",
  buchhaltung: "M3 10h18M7 15h1m4 0h1m-7 4h12a3 3 0 003-3V8a3 3 0 00-3-3H6a3 3 0 00-3 3v8a3 3 0 003 3z",
  einstellungen: "M10.325 4.317c.426-1.756 2.924-1.756 3.35 0a1.724 1.724 0 002.573 1.066c1.543-.94 3.31.826 2.37 2.37a1.724 1.724 0 001.065 2.572c1.756.426 1.756 2.924 0 3.35a1.724 1.724 0 00-1.066 2.573c.94 1.543-.826 3.31-2.37 2.37a1.724 1.724 0 00-2.572 1.065c-.426 1.756-2.924 1.756-3.35 0a1.724 1.724 0 00-2.573-1.066c-1.543.94-3.31-.826-2.37-2.37a1.724 1.724 0 00-1.065-2.572c-1.756-.426-1.756-2.924 0-3.35a1.724 1.724 0 001.066-2.573c-.94-1.543.826-3.31 2.37-2.37.996.608 2.296.07 2.572-1.065zM15 12a3 3 0 11-6 0 3 3 0 016 0z",
  liste: "M4 6h16M4 10h16M4 14h16M4 18h16",
  benutzer: "M12 4.354a4 4 0 110 5.292M15 21H3v-1a6 6 0 0112 0v1zm0 0h6v-1a6 6 0 00-9-5.197M13 7a4 4 0 11-8 0 4 4 0 018 0z",
  zurueck: "M15 19l-7-7 7-7",
} as const;

export type IconKey = keyof typeof ICONS;

export interface Reiter {
  /** Pfad unter /eegs/{eegId}, ohne führenden Schrägstrich ("" = Übersicht). */
  pfad: string;
  label: string;
  funktion?: FunktionKey;
  /** Nur genau dieser Pfad macht den Reiter aktiv (Unterseiten gehören zum Bereich, nicht zum Reiter). */
  exakt?: boolean;
}

export type Gruppe = "Gemeinschaft" | "Energie" | "Abrechnung";

export interface Bereich {
  key: string;
  label: string;
  /** null = ohne Gruppe (Übersicht oben). */
  gruppe: Gruppe | null;
  icon: IconKey;
  reiter: Reiter[];
  /** Der ganze Bereich ist eine optionale Funktion. */
  funktion?: FunktionKey;
}

/** Seitenleiste einer EEG (ohne Einstellungen und Organisation). */
export const BEREICHE: Bereich[] = [
  { key: "uebersicht", label: "Übersicht", gruppe: null, icon: "uebersicht",
    reiter: [{ pfad: "", label: "Übersicht", exakt: true }] },
  { key: "mitglieder", label: "Mitglieder", gruppe: "Gemeinschaft", icon: "mitglieder",
    reiter: [
      { pfad: "members", label: "Mitglieder" },
      { pfad: "onboarding", label: "Beitritte", funktion: "beitritte" },
      { pfad: "participations", label: "Mehrfachteilnahme", funktion: "mehrfachteilnahme" },
      { pfad: "referrals", label: "Werbeprämien", funktion: "werbepraemien" },
    ] },
  { key: "emails", label: "E-Mails", gruppe: "Gemeinschaft", icon: "emails",
    reiter: [
      { pfad: "communications", label: "Aussendungen", funktion: "aussendungen" },
      { pfad: "settings/email-log", label: "E-Mail-Protokoll" },
    ] },
  { key: "import", label: "Daten importieren", gruppe: "Energie", icon: "import",
    reiter: [{ pfad: "import", label: "Daten importieren" }] },
  { key: "eda", label: "EDA", gruppe: "Energie", icon: "eda", funktion: "eda",
    reiter: [{ pfad: "eda", label: "EDA" }] },
  { key: "auswertungen", label: "Auswertungen", gruppe: "Energie", icon: "auswertungen",
    reiter: [
      { pfad: "reports", label: "Auswertungen", exakt: true },
      { pfad: "reports/annual", label: "Jahresbericht" },
    ] },
  { key: "abrechnung", label: "Abrechnung", gruppe: "Abrechnung", icon: "abrechnung",
    reiter: [{ pfad: "billing", label: "Abrechnung" }] },
  { key: "tarife", label: "Tarifpläne", gruppe: "Abrechnung", icon: "tarife",
    reiter: [{ pfad: "tariffs", label: "Tarifpläne" }] },
  { key: "buchhaltung", label: "Buchhaltung", gruppe: "Abrechnung", icon: "buchhaltung", funktion: "buchhaltung",
    reiter: [
      { pfad: "accounting", label: "Export" },
      { pfad: "ea", label: "E/A-Übersicht", exakt: true },
      { pfad: "ea/buchungen", label: "Journal" },
      { pfad: "ea/konten", label: "Kontenplan" },
      { pfad: "ea/saldenliste", label: "Saldenliste" },
      { pfad: "ea/jahresabschluss", label: "Jahresabschluss" },
      { pfad: "ea/uva", label: "UVA" },
      { pfad: "ea/erklaerungen", label: "Jahreserklärungen" },
      { pfad: "ea/import", label: "Rechnungsimport" },
      { pfad: "ea/bank", label: "Bankimport" },
      { pfad: "ea/changelog", label: "Audit-Trail" },
    ] },
];

export const GRUPPEN: Gruppe[] = ["Gemeinschaft", "Energie", "Abrechnung"];

export interface EinstellungEintrag {
  label: string;
  /** Pfad unter /eegs/{eegId}. */
  pfad: string;
  /** Reiter der Einstellungsseite (?tab=…), nur bei pfad "settings". */
  tab?: string;
  funktion?: FunktionKey;
  /** Nur sichtbar, wenn der Server Now-Cast eingeschaltet hat (NOWCAST_ENABLED). */
  nurNowcast?: boolean;
}

export interface EinstellungGruppe {
  label: string;
  eintraege: EinstellungEintrag[];
}

/** Seitenleiste der Einstellungen. Neue optionale Funktionen bekommen einen Eintrag unter „Zusatzfunktionen“. */
export const EINSTELLUNGEN: EinstellungGruppe[] = [
  { label: "Gemeinschaft", eintraege: [
    { label: "Allgemein", pfad: "settings", tab: "allgemein" },
    { label: "Funktionen", pfad: "settings/funktionen" },
  ] },
  { label: "Abrechnung", eintraege: [
    { label: "Rechnungen", pfad: "settings", tab: "rechnungen" },
    { label: "Rechnungsdesign", pfad: "settings", tab: "rechnungsdesign" },
    { label: "SEPA", pfad: "settings", tab: "sepa" },
    { label: "Auto-Abrechnung", pfad: "settings", tab: "abrechnung" },
    { label: "Lücken-Alarm", pfad: "settings", tab: "luecken" },
  ] },
  { label: "Kommunikation", eintraege: [
    { label: "Rechnungs-E-Mail", pfad: "settings", tab: "email" },
    { label: "Beitritte", pfad: "settings", tab: "onboarding" },
    { label: "Dokumente", pfad: "documents" },
    { label: "Mitgliederportal", pfad: "settings", tab: "portal" },
  ] },
  { label: "Zusatzfunktionen", eintraege: [
    { label: "EDA", pfad: "settings", tab: "eda", funktion: "eda" },
    // Vorbereitung für den separaten Beitrag „EDA-Portal-Abruf“ (?tab=eda-portal gibt es erst mit ihm).
    { label: "EDA-Portal", pfad: "settings", tab: "eda-portal", funktion: "eda_portal" },
    { label: "Buchhaltung (E/A)", pfad: "ea/settings", funktion: "buchhaltung" },
    { label: "Now-Cast", pfad: "settings", tab: "nowcast", nurNowcast: true },
  ] },
  { label: "System", eintraege: [
    { label: "System", pfad: "settings", tab: "system" },
    { label: "Diagrammfarben", pfad: "settings", tab: "auswertungen" },
    { label: "Messwerte-Debug", pfad: "settings/readings-debug" },
  ] },
];

export function istSichtbar(funktion: FunktionKey | undefined, stand: FunktionenStand): boolean {
  return !funktion || stand[funktion] === true;
}

export function sichtbareReiter(b: Bereich, stand: FunktionenStand): Reiter[] {
  if (!istSichtbar(b.funktion, stand)) return [];
  return b.reiter.filter((r) => istSichtbar(r.funktion, stand));
}

export function eegHref(eegId: string, pfad: string, tab?: string): string {
  const base = `/eegs/${eegId}${pfad ? `/${pfad}` : ""}`;
  return tab ? `${base}?tab=${tab}` : base;
}

/** Ziel eines Menüpunkts: der erste sichtbare Reiter; null = Bereich ausgeblendet. */
export function bereichHref(eegId: string, b: Bereich, stand: FunktionenStand): string | null {
  const r = sichtbareReiter(b, stand)[0];
  return r ? eegHref(eegId, r.pfad) : null;
}

/** Restpfad nach /eegs/{eegId}/ ("" = Übersicht), null außerhalb einer EEG. */
export function eegRestpfad(pathname: string): { eegId: string; rest: string } | null {
  const m = pathname.match(/^\/eegs\/([^/]+)(?:\/(.*))?$/);
  if (!m || m[1] === "new") return null;
  return { eegId: m[1], rest: (m[2] ?? "").replace(/\/+$/, "") };
}

function passt(rest: string, pfad: string): boolean {
  if (pfad === "") return rest === "";
  return rest === pfad || rest.startsWith(pfad + "/");
}

export interface Ort {
  bereich: Bereich;
  /** Aktiver Reiter, null auf Unterseiten eines exakten Reiters (z. B. Kontenblatt). */
  reiter: Reiter | null;
}

function besterReiter(rest: string): { b: Bereich; r: Reiter } | null {
  let best: { b: Bereich; r: Reiter } | null = null;
  for (const b of BEREICHE) {
    for (const r of b.reiter) {
      if (passt(rest, r.pfad) && (!best || r.pfad.length > best.r.pfad.length)) best = { b, r };
    }
  }
  return best;
}

function besteEinstellung(rest: string, tab: string | null): EinstellungEintrag | null {
  let best: EinstellungEintrag | null = null;
  for (const g of EINSTELLUNGEN) {
    for (const e of g.eintraege) {
      if (!passt(rest, e.pfad)) continue;
      if (e.tab && rest === "settings" && (tab || "allgemein") !== e.tab) continue;
      if (!best || e.pfad.length > best.pfad.length) best = e;
    }
  }
  return best;
}

/** true, wenn der Pfad zu den Einstellungen gehört; der längere passende Pfad entscheidet
 *  (settings/email-log gehört zu E-Mails, ea/settings zu den Einstellungen). */
function gehoertZuEinstellungen(rest: string): boolean {
  const e = besteEinstellung(rest, null) ?? besteEinstellung(rest, "allgemein");
  if (!e) return false;
  const r = besterReiter(rest);
  return !r || e.pfad.length > r.r.pfad.length;
}

/** Bereich und Reiter zu einem Restpfad; null auf Einstellungsseiten. */
export function findeOrt(rest: string): Ort | null {
  if (gehoertZuEinstellungen(rest)) return null;
  const best = besterReiter(rest);
  if (!best) return null;
  const aktiv = !best.r.exakt || rest === best.r.pfad;
  return { bereich: best.b, reiter: aktiv ? best.r : null };
}

/** Eintrag der Einstellungen zu Pfad und ?tab=, null wenn keine Einstellungsseite. */
export function findeEinstellung(rest: string, tab: string | null): EinstellungEintrag | null {
  if (!gehoertZuEinstellungen(rest)) return null;
  return besteEinstellung(rest, tab);
}

export function istEinstellungsseite(rest: string): boolean {
  return gehoertZuEinstellungen(rest);
}

/** Optionale Funktion, die die Seite ausblendet (Hinweis statt Inhalt), sonst null. */
export function ausgeschalteteFunktion(rest: string, tab: string | null, stand: FunktionenStand): FunktionKey | null {
  const ort = findeOrt(rest);
  if (ort) {
    if (!istSichtbar(ort.bereich.funktion, stand)) return ort.bereich.funktion!;
    if (ort.reiter && !istSichtbar(ort.reiter.funktion, stand)) return ort.reiter.funktion!;
    return null;
  }
  const e = findeEinstellung(rest, tab);
  if (e && !istSichtbar(e.funktion, stand)) return e.funktion!;
  return null;
}

/** Reiter der Organisation (Benutzerverwaltung). */
export interface OrgReiter {
  href: string;
  label: string;
  /** Nur zeigen, wenn die App-Schnittstelle am Server eingeschaltet ist. */
  nurAppSchnittstelle?: boolean;
}

export const BENUTZERVERWALTUNG_REITER: OrgReiter[] = [
  { href: "/admin/users", label: "Benutzer" },
  { href: "/admin/kundenkonten", label: "Kundenkonten" },
  { href: "/admin/app-backends", label: "App-Backends", nurAppSchnittstelle: true },
];
