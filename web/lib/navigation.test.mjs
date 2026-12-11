// Tests für lib/navigation.ts. Ausführen mit:
//   node --experimental-strip-types --test lib/navigation.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { readdirSync, readFileSync, statSync } from "node:fs";
import { dirname, join, relative, sep } from "node:path";
import { fileURLToPath } from "node:url";
import {
  BEREICHE, EINSTELLUNGEN, FUNKTIONEN, findeOrt, findeEinstellung, istEinstellungsseite,
  ausgeschalteteFunktion, bereichHref, sichtbareReiter, BENUTZERVERWALTUNG_REITER,
} from "./navigation.ts";

const alle = Object.fromEntries(FUNKTIONEN.map((f) => [f.key, true]));
const keine = {};

test("Reiter und Bereiche werden gefunden", () => {
  assert.equal(findeOrt("").bereich.key, "uebersicht");
  assert.equal(findeOrt("members").reiter.label, "Mitglieder");
  assert.equal(findeOrt("members/123/meter-points/4/edit").bereich.key, "mitglieder");
  assert.equal(findeOrt("onboarding").reiter.label, "Beitritte");
  assert.equal(findeOrt("reports").reiter.label, "Auswertungen");
  assert.equal(findeOrt("reports/annual").reiter.label, "Jahresbericht");
  assert.equal(findeOrt("ea").reiter.label, "E/A-Übersicht");
  assert.equal(findeOrt("ea/buchungen/neu").reiter.label, "Journal");
  const kb = findeOrt("ea/kontenblatt/7");
  assert.equal(kb.bereich.key, "buchhaltung");
  assert.equal(kb.reiter, null);
  assert.equal(findeOrt("settings/email-log").bereich.key, "emails");
});

test("Einstellungsseiten gehören nicht zu einem Bereich", () => {
  for (const rest of ["settings", "settings/funktionen", "settings/readings-debug", "documents", "ea/settings"]) {
    assert.equal(findeOrt(rest), null, rest);
    assert.ok(istEinstellungsseite(rest), rest);
  }
  assert.ok(!istEinstellungsseite("settings/email-log"));
  assert.ok(!istEinstellungsseite("members"));
  assert.equal(findeEinstellung("settings", null).label, "Allgemein");
  assert.equal(findeEinstellung("settings", "eda").label, "EDA");
  assert.equal(findeEinstellung("settings", "eda-portal").label, "EDA-Portal");
  assert.equal(findeEinstellung("settings", "auswertungen").label, "Diagrammfarben");
  assert.equal(findeEinstellung("settings/funktionen", null).label, "Funktionen");
  assert.equal(findeEinstellung("ea/settings", null).label, "Buchhaltung (E/A)");
  assert.equal(findeEinstellung("documents", null).label, "Dokumente");
});

test("Ausgeschaltete Funktionen blenden Reiter, Bereiche und Einstellungen aus", () => {
  const mitglieder = BEREICHE.find((b) => b.key === "mitglieder");
  assert.deepEqual(sichtbareReiter(mitglieder, keine).map((r) => r.label), ["Mitglieder"]);
  assert.equal(sichtbareReiter(mitglieder, alle).length, 4);
  const eda = BEREICHE.find((b) => b.key === "eda");
  assert.equal(bereichHref("x", eda, keine), null);
  assert.equal(bereichHref("x", eda, alle), "/eegs/x/eda");
  const emails = BEREICHE.find((b) => b.key === "emails");
  assert.equal(bereichHref("x", emails, keine), "/eegs/x/settings/email-log");

  assert.equal(ausgeschalteteFunktion("eda", null, keine), "eda");
  assert.equal(ausgeschalteteFunktion("ea/kontenblatt/1", null, keine), "buchhaltung");
  assert.equal(ausgeschalteteFunktion("onboarding", null, keine), "beitritte");
  assert.equal(ausgeschalteteFunktion("settings", "eda", keine), "eda");
  assert.equal(ausgeschalteteFunktion("ea/settings", null, keine), "buchhaltung");
  assert.equal(ausgeschalteteFunktion("members", null, keine), null);
  assert.equal(ausgeschalteteFunktion("settings", "rechnungen", keine), null);
  assert.equal(ausgeschalteteFunktion("eda", null, alle), null);
});

test("Grenzen aus docs/navigation.md", () => {
  assert.ok(BEREICHE.length + 1 <= 12, "höchstens 12 Menüpunkte je EEG");
  for (const b of BEREICHE) assert.ok(b.reiter.length <= 12, b.key);
  const pfade = BEREICHE.flatMap((b) => b.reiter.map((r) => r.pfad));
  assert.equal(new Set(pfade).size, pfade.length, "jeder Reiterpfad nur einmal");
  const labels = EINSTELLUNGEN.flatMap((g) => g.eintraege.map((e) => e.label));
  assert.equal(new Set(labels).size, labels.length);
});

// Jede Seite unter app/eegs/[eegId] muss über die Navigation erreichbar sein: als Reiter
// (auch Detailseiten darunter, z. B. members/[memberId]) oder als Einstellungs-Eintrag.
// Schlägt dieser Test fehl, fehlt eine neue Seite in navigation.ts.
const webDir = join(dirname(fileURLToPath(import.meta.url)), "..");

/** Verzeichnisse mit page.tsx unter basis, relativ zu basis ("" = basis selbst). */
function seiten(basis, dir = basis) {
  const out = [];
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) out.push(...seiten(basis, p));
    else if (name === "page.tsx") out.push(relative(basis, dir).split(sep).join("/"));
  }
  return out;
}

test("Jede EEG-Seite ist in der Navigation eingeordnet", () => {
  const basis = join(webDir, "app/eegs/[eegId]");
  const pfade = seiten(basis);
  assert.ok(pfade.length > 30, "Seiten gefunden");
  for (const p of pfade) {
    // Platzhalter wie [memberId] durch einen Beispielwert ersetzen
    const rest = p.replace(/\[[^\]]+\]/g, "x");
    assert.ok(findeOrt(rest) !== null || istEinstellungsseite(rest), `Seite ${p || "(Übersicht)"} fehlt in navigation.ts`);
  }
});

test("Jeder Reiter der Einstellungsseite hat einen Eintrag in der Seitenleiste", () => {
  const src = readFileSync(join(webDir, "app/eegs/[eegId]/settings/page.tsx"), "utf8");
  const block = src.slice(src.indexOf("const TABS = ["), src.indexOf("] as const"));
  const tabs = [...block.matchAll(/key: "([^"]+)"/g)].map((m) => m[1]);
  assert.ok(tabs.length >= 10, "Reiter gefunden");
  const eingetragen = EINSTELLUNGEN.flatMap((g) => g.eintraege).filter((e) => e.pfad === "settings").map((e) => e.tab);
  for (const t of tabs) assert.ok(eingetragen.includes(t), `Einstellungs-Reiter ${t} fehlt in navigation.ts`);
});

test("Jede Seite unter app/admin hat einen Reiter der Benutzerverwaltung", () => {
  const basis = join(webDir, "app/admin");
  for (const p of seiten(basis)) {
    const href = "/admin/" + p;
    assert.ok(BENUTZERVERWALTUNG_REITER.some((r) => href === r.href || href.startsWith(r.href + "/")), `Seite ${href} fehlt`);
  }
});
