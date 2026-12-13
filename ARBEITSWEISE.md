# Arbeitsweise in diesem Fork (Jakob)

Dieser Fork (`jakobanger-GeWoZu/eegabrechnung-public`) baut auf dem Original
`lutzerb/eegabrechnung-public` auf. Das `main` des Originals heißt hier „Kern“.
Diese Regeln gelten für jede Arbeit am Code, egal wer sie macht (Mensch oder Claude).

## Grundsatz

Das Programm ist groß und funktioniert. Jede unnötige Änderung kostet Prüfaufwand und
kann Bestehendes brechen. Ziel: volle Funktion bei möglichst wenig, gut begründeter Änderung.

1. Nur ändern, was für die Aufgabe nötig ist. Der kleinste Diff, der sie löst, ist der beste.
2. Übriger Code bleibt exakt, wie er ist: kein Refactoring, keine Umbenennungen, keine
   Umformatierung, keine geänderten Kommentare, keine Verbesserungen nebenbei.
3. Keine neue Abhängigkeit und keine generierte Datei ohne ausdrückliches OK.
4. Vorhandenen Stil und vorhandene Muster einhalten.
5. Neue Funktionen hängen sich an (neue Dateien, eigener Schalter, Standard aus),
   statt Bestehendes umzubauen.
6. Was außerhalb der Aufgabe auffällt, wird nicht umgesetzt, sondern unter
   „Aufgefallen“ gemeldet.
7. Unklar oder nur mit größerem Umbau lösbar: nachfragen statt raten.

## Vor dem Code: Plan

Betrifft eine Änderung mehr als 2 Dateien oder etwa 50 Zeilen, wird zuerst ein Plan
vorgelegt und Jakobs OK abgewartet. Der Plan ist eine Tabelle, eine Zeile je Bestandteil:

| Stelle (Datei/Funktion) | Zeilen | nötig / empfohlen / eigener PR | Begründung mit Beleg im Code | Konfliktgefahr Kern |

Darunter beantworten:
- Verschlechtert die Änderung etwas gegenüber heute?
- Welche Annahmen stecken drin, und wie sind sie belegt? Unbelegtes gilt als offen.
- Taugt sie unverändert fürs Original?
- Empfehlung mit Begründung.

Geht beim Kürzen Funktion verloren, die jemand im Betrieb merkt, ist die größere
Lösung gerechtfertigt. Die Funktion entscheidet, nicht die Eleganz.

## Zweige und PRs

1. **Eine Idee = ein Zweig, ab dem Kern** (`lutzerb/main`). Derselbe Zweig geht in
   Jakobs `main` und, wenn gewünscht, ans Original. Keine Kopien für das Original.
2. **Ausnahme:** Baut eine Idee wirklich auf einer anderen eigenen Idee auf, startet sie
   ab deren Zweig. Das steht offen im PR.
3. **Fehlerbehebung, Folgefehler, Doku und neue Funktion kommen in getrennte PRs.**
   Nachbesserungen sind ein neuer kleiner PR, nie eine stille Änderung an einer Kopie.
4. **Jeder PR nennt ganz oben seine Basis**, z. B.
   `Basis: Lutzner-Kern (lutzerb/main, Stand 10.12.2026)`.
5. **PR-Text höchstens etwa eine Seite:** was, warum, Plan-Tabelle, wie getestet.
   Jede geänderte Datei hat dort einen Satz: welche Funktion fehlt ohne sie.
6. **Ab etwa 300 geänderten Zeilen** prüft vor dem Merge ein unabhängiger Agent, der
   nur den Code bekommt, nicht die Begründung.
7. **Höchstens ein offener PR je Idee.** Überholte PRs und Zweige werden geschlossen.
8. Jakob mergt selbst. Beim „Sync fork“ nie „Discard commits“, **nie Force-Push auf `main`.**
9. PRs ans Original öffnet Jakob selbst.

## Feste Regeln

- **Eine gemergte Migration wird nie mehr geändert.** Korrekturen nur als neue Migration.
- **`CLAUDE.md`-Einträge höchstens 3 Zeilen**; Einzelheiten gehören nach `docs/`.
- **Ausnahmen:** Kern-Abgleiche sind von der Größenregel ausgenommen. Bestellt Jakob
  bewusst einen größeren Umbau, steht diese Entscheidung im PR.
- Diese Datei (und der Verweis in `CLAUDE.md`; `AGENTS.md` ist nur ein Link darauf)
  betrifft nur diesen Fork und geht nicht ans Original.

## Abschluss jeder Arbeit

Kurze Liste: was geändert wurde, wo, und was bewusst nicht angefasst wurde.

## Kurz: so startet eine neue Idee

```bash
git remote add upstream https://github.com/lutzerb/eegabrechnung-public.git  # einmalig
git fetch upstream main
git checkout -b <idee> upstream/main
# … Plan vorlegen, OK abwarten, arbeiten, committen, pushen …
# PR: <idee> → jakobanger-GeWoZu/main, oben „Basis: Lutzner-Kern (…, Stand <Datum>)“
```
