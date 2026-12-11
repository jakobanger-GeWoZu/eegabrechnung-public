// Tests für lib/navigation.ts. Ausführen mit:
//   node --experimental-strip-types --test lib/navigation.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  BEREICHE, EINSTELLUNGEN, FUNKTIONEN, findeOrt, findeEinstellung, istEinstellungsseite,
  ausgeschalteteFunktion, bereichHref, sichtbareReiter,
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
  assert.equal(findeEinstellung("settings", "eda").label, "EDA über E-Mail");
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
