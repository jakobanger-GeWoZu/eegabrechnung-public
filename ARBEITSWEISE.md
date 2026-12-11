# Arbeitsweise in diesem Fork (Jakob)

Dieser Fork (`jakobanger-GeWoZu/eegabrechnung-public`) baut auf dem Original
`lutzerb/eegabrechnung-public` auf. Das `main` des Originals heißt hier „Kern“.
Diese Regeln gelten für jede Arbeit am Code, egal wer sie macht (Mensch oder Claude).

## Regeln

1. **Jede neue Idee bekommt einen eigenen Zweig – ab dem Kern** (`lutzerb/main`),
   nicht ab Jakobs `main`.
2. **Ausnahme:** Baut eine Idee wirklich auf einer anderen eigenen Idee auf, darf
   ihr Zweig ab dem Zweig dieser Idee starten. Das steht dann offen im PR.
3. **Der Zweig kommt per PR in Jakobs `main`.** Jakob mergt selbst.
4. **Jede Idee muss einzeln an Lutzner gehen können.** Keine Idee ist fix „nur für
   uns“ – das gilt auch für Kostenvergleich, Menüführung und alles Künftige.
   Deshalb Ideen nicht vermischen und jede für sich vom Kern ablösbar halten.
5. **Jeder PR nennt ganz oben seine Basis**, z. B.:
   `Basis: Lutzner-Kern (lutzerb/main, Stand 03.12.2026)`
   oder `Basis: Zweig <name> (baut auf Idee X auf)`.
6. **Beim „Sync fork“ nie „Discard commits“ wählen.** Und **nie Force-Push auf `main`.**
7. **Beiträge fürs Original:** zusätzlich ein Zweig `<idee>-fuer-original` ab
   `lutzerb/main`. Dafür wird **kein PR ans Original** geöffnet, nur ein
   Vergleichs-Link weitergegeben – außer Jakob will es ausdrücklich anders.
8. **Diese Datei (und der Verweis darauf in `CLAUDE.md`; `AGENTS.md` ist nur ein Link darauf) kommt nicht in
   die `*-fuer-original`-Zweige.** Sie betrifft nur diesen Fork.

## Kurz: so startet eine neue Idee

```bash
git remote add upstream https://github.com/lutzerb/eegabrechnung-public.git  # einmalig
git fetch upstream main
git checkout -b <idee> upstream/main
# … arbeiten, committen, pushen …
# PR: <idee> → jakobanger-GeWoZu/main, oben „Basis: Lutzner-Kern (…, Stand <Datum>)“
```
