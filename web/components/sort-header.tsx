import Link from "next/link";
import type { SortDir } from "@/lib/sort";

// Pfeil hinter einer sortierbaren Spaltenüberschrift: ▲ aufsteigend, ▼ absteigend,
// blasses ↕ wenn nach einer anderen Spalte sortiert wird.
export function SortArrow({ active, dir }: { active: boolean; dir: SortDir }) {
  if (!active) {
    return (
      <span aria-hidden className="text-slate-300 group-hover/sort:text-slate-400 text-[10px]">
        ↕
      </span>
    );
  }
  return (
    <span aria-hidden className="text-blue-600 text-[10px]">
      {dir === "asc" ? "▲" : "▼"}
    </span>
  );
}

// Spaltenüberschrift als Link (für Server-Seiten, Sortierung über ?sort=…&dir=…).
// Ein Klick auf die aktive Spalte dreht die Richtung um, auf eine andere sortiert aufsteigend.
export function SortLink({
  href,
  label,
  active,
  dir,
}: {
  href: string;
  label: string;
  active: boolean;
  dir: SortDir;
}) {
  return (
    <Link
      href={href}
      scroll={false}
      title={active ? (dir === "asc" ? "Absteigend sortieren" : "Aufsteigend sortieren") : `Nach ${label} sortieren`}
      className={`group/sort inline-flex items-center gap-1 whitespace-nowrap hover:text-slate-900 ${active ? "text-slate-900" : ""}`}
    >
      {label}
      <SortArrow active={active} dir={dir} />
    </Link>
  );
}

// Dasselbe als Schaltfläche (für Client-Komponenten mit eigenem Zustand).
export function SortButton({
  label,
  active,
  dir,
  onClick,
}: {
  label: string;
  active: boolean;
  dir: SortDir;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      title={active ? (dir === "asc" ? "Absteigend sortieren" : "Aufsteigend sortieren") : `Nach ${label} sortieren`}
      className={`group/sort inline-flex items-center gap-1 whitespace-nowrap [font:inherit] [letter-spacing:inherit] [text-transform:inherit] hover:text-slate-900 ${active ? "text-slate-900" : ""}`}
    >
      {label}
      <SortArrow active={active} dir={dir} />
    </button>
  );
}
