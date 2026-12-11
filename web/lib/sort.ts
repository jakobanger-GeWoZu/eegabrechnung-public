// Sortierung von Listen in der Oberfläche (Gemeinschaften, Mitglieder, Benutzer …).
// Vergleicht deutsch (ä wie a, Groß-/Kleinschreibung egal) und Zahlen im Text der
// Größe nach („W17HER0002“ vor „W17HER0010“), echte Zahlen (Beträge) numerisch.
// Leere Werte stehen immer am Ende.

export type SortDir = "asc" | "desc";

const collator = new Intl.Collator("de-AT", { numeric: true, sensitivity: "base" });

export function compareText(a?: string | null, b?: string | null): number {
  return collator.compare((a ?? "").trim(), (b ?? "").trim());
}

/** Liest Sortierspalte und Richtung aus den URL-Parametern; Unbekanntes fällt auf den Standard zurück. */
export function parseSort<K extends string>(
  sort: string | undefined,
  dir: string | undefined,
  keys: readonly K[],
  defaultKey: K,
  defaultDir: SortDir = "asc",
): { key: K; dir: SortDir } {
  const key = (keys as readonly string[]).includes(sort ?? "") ? (sort as K) : defaultKey;
  const d: SortDir = dir === "asc" || dir === "desc" ? dir : defaultDir;
  return { key, dir: d };
}

/** Wert einer Sortierspalte: Text, Zahl oder Datum (ISO-Text sortiert ohnehin richtig). */
export type SortValue = string | number | null | undefined;

const isEmpty = (v: SortValue) => v === null || v === undefined || (typeof v === "string" && v.trim() === "") || (typeof v === "number" && Number.isNaN(v));

function compareValues(a: SortValue, b: SortValue): number {
  if (typeof a === "number" && typeof b === "number") return a - b;
  return compareText(String(a ?? ""), String(b ?? ""));
}

/**
 * Sortiert eine Kopie von items nach dem Wert, den value liefert. Bei Gleichstand
 * entscheiden die tieBreakers (immer aufsteigend). Leere Werte kommen in beiden
 * Richtungen ans Ende.
 */
export function sortItems<T>(
  items: readonly T[],
  value: (item: T) => SortValue,
  dir: SortDir,
  ...tieBreakers: ((item: T) => SortValue)[]
): T[] {
  const sign = dir === "desc" ? -1 : 1;
  return [...items].sort((a, b) => {
    const va = value(a);
    const vb = value(b);
    const ea = isEmpty(va);
    const eb = isEmpty(vb);
    if (ea !== eb) return ea ? 1 : -1;
    if (!ea) {
      const c = compareValues(va, vb);
      if (c !== 0) return sign * c;
    }
    for (const tie of tieBreakers) {
      const ta = tie(a);
      const tb = tie(b);
      if (isEmpty(ta) !== isEmpty(tb)) return isEmpty(ta) ? 1 : -1;
      const t = compareValues(ta, tb);
      if (t !== 0) return t;
    }
    return 0;
  });
}

/** Nächster Sortierzustand nach einem Klick auf key (aktive Spalte: Richtung umdrehen, sonst aufsteigend). */
export function nextSort<K extends string>(current: { key: K; dir: SortDir }, key: K): { key: K; dir: SortDir } {
  return { key, dir: current.key === key && current.dir === "asc" ? "desc" : "asc" };
}

/**
 * Baut eine URL mit geänderten Sortier-Parametern; übrige Parameter (Suche, Filter) bleiben erhalten.
 * names erlaubt eigene Parameternamen, wenn eine Seite schon „sort“ für etwas anderes nutzt.
 */
export function sortHref(
  basePath: string,
  params: Record<string, string | undefined>,
  key: string,
  current: { key: string; dir: SortDir },
  names: { sort: string; dir: string } = { sort: "sort", dir: "dir" },
): string {
  const next = nextSort(current, key);
  const sp = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v && k !== names.sort && k !== names.dir && k !== "success" && k !== "error") sp.set(k, v);
  }
  sp.set(names.sort, next.key);
  sp.set(names.dir, next.dir);
  return `${basePath}?${sp.toString()}`;
}
