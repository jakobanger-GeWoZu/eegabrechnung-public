// Tests für lib/eda-portal.ts. Ausführen mit:
//   node --experimental-strip-types --test lib/eda-portal.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { datumText, fortschrittAnteil, fortschrittText, tageSeitErfolg, zaehlpunktKurz } from "./eda-portal.ts";

const basis = {
  id: "x", status: "laeuft", ausloeser: "manuell", von: "2026-11-01", bis: "2026-12-03",
  gestartet_am: "2026-12-03T10:00:00Z", seiten: 0, nachrichten: 0, bekannt: 0, eingelesen: 0,
  ohne_zaehlpunkt: 0, uebersprungen: 0, fehlerhaft: 0, werte: 0, werte_l3: 0, werte_behalten: 0,
  zaehlpunkte_fehlen: [], meldung: "",
};

test("datumText", () => {
  assert.equal(datumText("2026-12-03"), "03.12.2026");
  assert.equal(datumText(""), "");
  assert.equal(datumText(null), "");
});

test("Fortschritt: erst Anmeldung, dann Liste, dann Nachrichten", () => {
  assert.match(fortschrittText(basis), /Anmeldung/);
  assert.equal(fortschrittAnteil(basis), null);
  const liste = { ...basis, seiten: 3, nachrichten: 150 };
  assert.match(fortschrittText(liste), /Seite 3/);
  const mitte = { ...liste, bekannt: 50, eingelesen: 25 };
  assert.match(fortschrittText(mitte), /75 von 150/);
  assert.equal(fortschrittAnteil(mitte), 0.5);
});

test("tageSeitErfolg nimmt den neuesten fertigen Abruf", () => {
  const abrufe = [
    { ...basis, status: "fehler", gestartet_am: "2026-12-03T08:00:00Z" },
    { ...basis, status: "fertig", gestartet_am: "2026-11-30T08:00:00Z" },
  ];
  assert.equal(tageSeitErfolg(abrufe, new Date("2026-12-03T09:00:00Z")), 3);
  assert.equal(tageSeitErfolg([], new Date()), null);
});

test("zaehlpunktKurz", () => {
  assert.equal(zaehlpunktKurz("AT0020000000000000000000020089835"), "…0000020089835");
  assert.equal(zaehlpunktKurz("AT1"), "AT1");
});

test("zaehleAuswahl zählt nur gewählte Mitglieder", async () => {
  const { zaehleAuswahl } = await import("./eda-portal-uebernahme.ts");
  const v = { mitglieder: [
    { schluessel: "a", zaehlpunkte: [{}, {}] },
    { schluessel: "b", zaehlpunkte: [{}] },
  ] };
  assert.deepEqual(zaehleAuswahl(v, { a: { uebernehmen: true }, b: { uebernehmen: false } }), { mitglieder: 1, zaehlpunkte: 2 });
  assert.deepEqual(zaehleAuswahl(v, {}), { mitglieder: 2, zaehlpunkte: 3 });
});

test("Fortschritt in Abschnitten", () => {
  const a = {
    status: "laeuft", seiten: 30, nachrichten: 300, bekannt: 0, eingelesen: 250, ohne_zaehlpunkt: 0, uebersprungen: 0,
    fehlerhaft: 0, abschnitt: 3, abschnitte: 4, abschnitt_nachrichten: 100,
  };
  assert.match(fortschrittText(a), /Abschnitt 3 von 4: 250 von 300/);
  // 2 Abschnitte fertig, im dritten 50 von 100 → (2 + 0,5) / 4
  assert.equal(fortschrittAnteil(a), 0.625);
});

test("Fortschritt beim Nachholen offener Nachrichten", () => {
  const a = { ...basis, nachrichten: 10, bekannt: 10, abschnitt: 2, abschnitte: 2, nachgeholt: 3 };
  assert.match(fortschrittText(a), /3 ältere offene Nachrichten/);
});
