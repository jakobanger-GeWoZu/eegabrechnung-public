"use client";

import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { signOut, useSession } from "next-auth/react";
import type { Session } from "next-auth";
import clsx from "clsx";
import { useState, useEffect, useRef } from "react";
import { SearchOverlay } from "@/components/search-overlay";
import { eegDisplayName } from "@/lib/eeg-display-name";
import {
  BEREICHE, EINSTELLUNGEN, GRUPPEN, ICONS, bereichHref, eegHref, eegRestpfad, findeEinstellung,
  findeOrt, istEinstellungsseite, istSichtbar, type FunktionenStand, type IconKey,
} from "@/lib/navigation";
import { FUNKTIONEN_GEAENDERT, standAus, type FunktionenAntwort } from "@/lib/funktionen";
import { useOffeneBeitritte, ZahlMarke } from "@/lib/offene-beitritte";
import { sortItems } from "@/lib/sort";

interface NavProps {
  session: Session;
}

interface EEG {
  id: string;
  name: string;
  display_name?: string;
}

// Menüpunkte, Gruppen und Einstellungs-Einträge stehen in lib/navigation.ts (Regeln: docs/navigation.md).

function Icon({ name, className = "w-4 h-4" }: { name: IconKey; className?: string }) {
  return (
    <svg className={className} fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
      <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d={ICONS[name]} />
    </svg>
  );
}

function NavLink({ href, label, icon, active, muted, marke }: {
  href: string;
  label: string;
  icon?: IconKey;
  active: boolean;
  muted?: boolean;
  marke?: React.ReactNode;
}) {
  return (
    <Link
      href={href}
      aria-current={active ? "page" : undefined}
      className={clsx(
        "flex items-center gap-2.5 px-3 py-2 rounded-lg text-sm font-medium transition-colors",
        active
          ? "bg-blue-50 text-blue-700"
          : muted
            ? "text-slate-500 hover:bg-slate-50 hover:text-slate-900"
            : "text-slate-600 hover:bg-slate-50 hover:text-slate-900"
      )}
    >
      {icon && (
        <span className={clsx("flex-shrink-0", active ? "text-blue-600" : "text-slate-400")}>
          <Icon name={icon} />
        </span>
      )}
      {label}
      {marke}
    </Link>
  );
}

function GroupLabel({ children }: { children: React.ReactNode }) {
  return (
    <p className="px-3 pt-3 pb-1 text-[11px] font-semibold uppercase tracking-wider text-slate-400">{children}</p>
  );
}

function EEGSwitcher({ currentId, currentName, eegs, loading }: {
  currentId: string;
  currentName: string;
  eegs: EEG[];
  loading: boolean;
}) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  const router = useRouter();

  useEffect(() => {
    function handleClick(e: MouseEvent) {
      if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false);
    }
    document.addEventListener("mousedown", handleClick);
    return () => document.removeEventListener("mousedown", handleClick);
  }, []);

  return (
    <div ref={ref} className="relative px-3 mb-2">
      <button
        onClick={() => setOpen((o) => !o)}
        className="w-full flex items-center gap-2 px-3 py-2 rounded-lg bg-blue-50 border border-blue-200 hover:bg-blue-100 transition-colors group"
      >
        <div className="w-6 h-6 rounded bg-blue-700 flex items-center justify-center flex-shrink-0">
          <svg className="w-3 h-3 text-white" fill="none" viewBox="0 0 24 24" stroke="currentColor">
            <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M13 10V3L4 14h7v7l9-11h-7z" />
          </svg>
        </div>
        <span className="flex-1 text-left text-sm font-semibold text-blue-900 truncate min-w-0">
          {loading ? "..." : currentName}
        </span>
        <svg className={clsx("w-4 h-4 text-blue-500 flex-shrink-0 transition-transform", open && "rotate-180")}
          fill="none" viewBox="0 0 24 24" stroke="currentColor">
          <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M19 9l-7 7-7-7" />
        </svg>
      </button>

      {open && (
        <div className="absolute left-3 right-3 top-full mt-1 bg-white border border-slate-200 rounded-lg shadow-lg z-50 overflow-hidden">
          <div className="py-1 max-h-56 overflow-y-auto">
            {eegs.map((eeg) => (
              <button
                key={eeg.id}
                onClick={() => { router.push(`/eegs/${eeg.id}`); setOpen(false); }}
                className={clsx(
                  "w-full text-left px-3 py-2 text-sm transition-colors flex items-center gap-2",
                  eeg.id === currentId
                    ? "bg-blue-50 text-blue-700 font-medium"
                    : "text-slate-700 hover:bg-slate-50"
                )}
              >
                {eeg.id === currentId && (
                  <svg className="w-3.5 h-3.5 flex-shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor">
                    <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2.5} d="M5 13l4 4L19 7" />
                  </svg>
                )}
                <span className={clsx("truncate", eeg.id !== currentId && "ml-5")}>{eegDisplayName(eeg)}</span>
              </button>
            ))}
            <div className="border-t border-slate-100 mt-1 pt-1">
              <Link
                href="/eegs"
                onClick={() => setOpen(false)}
                className="w-full block px-3 py-2 text-xs text-slate-500 hover:bg-slate-50 transition-colors"
              >
                Alle Energiegemeinschaften →
              </Link>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

export default function Nav({ session }: NavProps) {
  const pathname = usePathname();
  const { data: clientSession } = useSession();
  const isAdmin = session.role === "admin";
  const [searchOpen, setSearchOpen] = useState(false);
  const [mobileOpen, setMobileOpen] = useState(false);

  const userName = session.user?.name || session.user?.email || "Benutzer";
  const userInitials = userName
    .split(" ")
    .map((n: string) => n[0])
    .join("")
    .toUpperCase()
    .slice(0, 2);

  // Detect current EEG from path
  const searchParams = useSearchParams();
  const eegOrt = eegRestpfad(pathname);
  const currentEegId = eegOrt ? eegOrt.eegId : null;
  const rest = eegOrt?.rest ?? "";
  const inSettings = !!eegOrt && istEinstellungsseite(rest);
  const aktiverBereich = eegOrt ? findeOrt(rest)?.bereich.key : undefined;
  const aktiveEinstellung = inSettings ? findeEinstellung(rest, searchParams.get("tab")) : null;

  // Schalter je EEG (Einstellungen › Funktionen); bis sie geladen sind, bleiben optionale Punkte verborgen.
  const [funktionen, setFunktionen] = useState<{ eegId: string; stand: FunktionenStand; nowcast: boolean } | null>(null);
  useEffect(() => {
    if (!currentEegId) return;
    let abgebrochen = false;
    const laden = () =>
      fetch(`/api/eegs/${currentEegId}/funktionen`, { cache: "no-store" })
        .then((r) => (r.ok ? r.json() : null))
        .catch(() => null)
        .then((a: FunktionenAntwort | null) => {
          if (!abgebrochen) setFunktionen({ eegId: currentEegId, stand: standAus(a), nowcast: a?.nowcast_verfuegbar ?? false });
        });
    laden();
    window.addEventListener(FUNKTIONEN_GEAENDERT, laden);
    return () => {
      abgebrochen = true;
      window.removeEventListener(FUNKTIONEN_GEAENDERT, laden);
    };
  }, [currentEegId]);
  const stand: FunktionenStand = funktionen?.eegId === currentEegId ? funktionen.stand : {};
  const nowcast = funktionen?.eegId === currentEegId ? funktionen.nowcast : false;
  // Wartende Beitritte neben "Mitglieder"; nach jedem Seitenwechsel neu gezählt (z. B. nach dem Aufnehmen).
  const offeneBeitritte = useOffeneBeitritte(currentEegId, stand.beitritte === true, pathname);

  // Mobiles Menü schließen, sobald sich Pfad oder Suchparameter ändern (z. B. ?tab= in den
  // Einstellungen); Klicks auf Links im Menü schließen es zusätzlich direkt (onClickCapture unten),
  // auch wenn das Ziel die aktuelle Seite ist.
  const suchParameter = searchParams.toString();
  useEffect(() => {
    setMobileOpen(false);
  }, [pathname, suchParameter]);

  // Open search with '/' key
  useEffect(() => {
    function handleKeyDown(e: KeyboardEvent) {
      if (e.key === "/" && !e.ctrlKey && !e.metaKey && !e.altKey) {
        const tag = (e.target as HTMLElement)?.tagName?.toLowerCase();
        if (tag === "input" || tag === "textarea" || tag === "select") return;
        if (currentEegId) {
          e.preventDefault();
          setSearchOpen(true);
        }
      }
    }
    document.addEventListener("keydown", handleKeyDown);
    return () => document.removeEventListener("keydown", handleKeyDown);
  }, [currentEegId]);

  // Load EEG list for switcher
  const [eegs, setEegs] = useState<EEG[]>([]);
  const [loadingEegs, setLoadingEegs] = useState(false);

  useEffect(() => {
    if (!currentEegId || !clientSession?.accessToken) return;
    setLoadingEegs(true);
    fetch("/api/eegs", { headers: { Authorization: `Bearer ${clientSession.accessToken}` } })
      .then((r) => r.json())
      // Umschalter alphabetisch A–Z nach angezeigtem Namen
      .then((data) => setEegs(Array.isArray(data) ? sortItems(data as EEG[], eegDisplayName, "asc") : []))
      .catch(() => {})
      .finally(() => setLoadingEegs(false));
  }, [currentEegId, clientSession?.accessToken]);

  const currentEeg = eegs.find((e) => e.id === currentEegId);

  return (
    <>
    {searchOpen && currentEegId && (
      <SearchOverlay eegId={currentEegId} onClose={() => setSearchOpen(false)} />
    )}

    {/* Mobile top bar */}
    <div className="sm:hidden fixed top-0 left-0 right-0 z-20 h-14 bg-white border-b border-slate-200 flex items-center px-4 gap-3">
      <button
        onClick={() => setMobileOpen((o) => !o)}
        className="w-8 h-8 flex items-center justify-center rounded-lg hover:bg-slate-100 transition-colors"
        aria-label="Menü öffnen"
      >
        <svg className="w-5 h-5 text-slate-600" fill="none" viewBox="0 0 24 24" stroke="currentColor">
          <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M4 6h16M4 12h16M4 18h16" />
        </svg>
      </button>
      <Link href="/dashboard" className="flex items-center gap-2">
        <div className="w-7 h-7 rounded-md bg-blue-700 flex items-center justify-center flex-shrink-0">
          <svg className="w-3.5 h-3.5 text-white" fill="none" viewBox="0 0 24 24" stroke="currentColor">
            <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M13 10V3L4 14h7v7l9-11h-7z" />
          </svg>
        </div>
        <span className="font-bold text-slate-900 text-sm">EEG Abrechnung</span>
      </Link>
    </div>

    {/* Mobile overlay backdrop */}
    {mobileOpen && (
      <div
        className="sm:hidden fixed inset-0 z-20 bg-black/40"
        onClick={() => setMobileOpen(false)}
      />
    )}

    <aside
      onClickCapture={(e) => { if ((e.target as HTMLElement).closest("a")) setMobileOpen(false); }}
      className={`fixed top-0 left-0 h-full w-64 bg-white border-r border-slate-200 flex flex-col z-30 transition-transform duration-200 ${mobileOpen ? "translate-x-0" : "-translate-x-full sm:translate-x-0"}`}>
      {/* Brand */}
      <div className="px-5 py-4 border-b border-slate-200 flex-shrink-0">
        <Link href="/dashboard" className="flex items-center gap-3">
          <div className="w-8 h-8 rounded-lg bg-blue-700 flex items-center justify-center flex-shrink-0">
            <svg className="w-4 h-4 text-white" fill="none" viewBox="0 0 24 24" stroke="currentColor">
              <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M13 10V3L4 14h7v7l9-11h-7z" />
            </svg>
          </div>
          <div>
            <p className="font-bold text-slate-900 text-sm leading-tight">EEG Abrechnung</p>
            <p className="text-xs text-slate-400 leading-tight">Österreich</p>
          </div>
        </Link>
      </div>

      <nav className="flex-1 py-3 overflow-y-auto flex flex-col gap-0">
        {currentEegId ? (
          <>
            {/* EEG switcher */}
            <EEGSwitcher
              currentId={currentEegId}
              currentName={currentEeg ? eegDisplayName(currentEeg) : (loadingEegs ? "..." : currentEegId.slice(0, 8) + "…")}
              eegs={eegs}
              loading={loadingEegs}
            />

            {/* Search button */}
            <div className="px-3 mb-1">
              <button
                onClick={() => setSearchOpen(true)}
                className="w-full flex items-center gap-2 px-3 py-1.5 rounded-lg text-sm text-slate-500 hover:bg-slate-50 hover:text-slate-700 transition-colors border border-slate-200"
              >
                <svg className="w-3.5 h-3.5 text-slate-400 flex-shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor">
                  <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M21 21l-6-6m2-5a7 7 0 11-14 0 7 7 0 0114 0z" />
                </svg>
                <span className="flex-1 text-left text-xs">Suchen…</span>
                <kbd className="text-xs text-slate-300 font-mono">/</kbd>
              </button>
            </div>

            {inSettings ? (
              /* Einstellungen: eigene Seitenleiste */
              <div className="px-3 space-y-0.5">
                <Link
                  href={eegHref(currentEegId, "")}
                  className="flex items-center gap-2 px-3 py-2 rounded-lg text-sm font-medium text-slate-500 hover:bg-slate-50 hover:text-slate-900 transition-colors"
                >
                  <Icon name="zurueck" className="w-3.5 h-3.5" />
                  Zurück zur Gemeinschaft
                </Link>
                <p className="px-3 pt-2 text-sm font-semibold text-slate-900">Einstellungen</p>
                {EINSTELLUNGEN.map((g) => {
                  const eintraege = g.eintraege.filter(
                    (e) => istSichtbar(e.funktion, stand) && (!e.nurNowcast || nowcast)
                  );
                  if (eintraege.length === 0) return null;
                  return (
                    <div key={g.label}>
                      <GroupLabel>{g.label}</GroupLabel>
                      {eintraege.map((e) => (
                        <NavLink
                          key={e.label}
                          href={eegHref(currentEegId, e.pfad, e.tab)}
                          label={e.label}
                          active={aktiveEinstellung === e}
                        />
                      ))}
                    </div>
                  );
                })}
              </div>
            ) : (
              <>
                <div className="px-3 space-y-0.5">
                  {[null, ...GRUPPEN].map((gruppe) => {
                    const punkte = BEREICHE.filter((b) => b.gruppe === gruppe)
                      .map((b) => ({ b, href: bereichHref(currentEegId, b, stand) }))
                      .filter((x): x is { b: typeof x.b; href: string } => x.href !== null);
                    if (punkte.length === 0) return null;
                    return (
                      <div key={gruppe ?? "oben"}>
                        {gruppe && <GroupLabel>{gruppe}</GroupLabel>}
                        {punkte.map(({ b, href }) => (
                          <NavLink
                            key={b.key}
                            href={href}
                            label={b.label}
                            icon={b.icon}
                            active={aktiverBereich === b.key}
                            marke={b.key === "mitglieder" ? (
                              <ZahlMarke anzahl={offeneBeitritte} titel={`${offeneBeitritte} Beitritt(e) warten auf Prüfung`} />
                            ) : undefined}
                          />
                        ))}
                      </div>
                    );
                  })}
                  <div className="pt-3">
                    <NavLink
                      href={eegHref(currentEegId, "settings")}
                      label="Einstellungen"
                      icon="einstellungen"
                      active={false}
                    />
                  </div>
                </div>

                {/* Organisation (EEG-übergreifend) */}
                <div className="mx-3 my-3 border-t border-slate-100" />
                <div className="px-3 space-y-0.5">
                  <GroupLabel>Organisation</GroupLabel>
                  <NavLink href="/eegs" label="Alle Gemeinschaften" icon="liste" active={pathname === "/eegs"} muted />
                  {isAdmin && (
                    <NavLink href="/admin/users" label="Benutzerverwaltung" icon="benutzer" active={pathname.startsWith("/admin")} muted />
                  )}
                </div>
              </>
            )}
          </>
        ) : (
          /* Global nav (not inside an EEG) */
          <div className="px-3 space-y-0.5">
            {[
              {
                href: "/dashboard",
                label: "Dashboard",
                icon: (
                  <svg className="w-5 h-5" fill="none" viewBox="0 0 24 24" stroke="currentColor">
                    <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2}
                      d="M3 12l2-2m0 0l7-7 7 7M5 10v10a1 1 0 001 1h3m10-11l2 2m-2-2v10a1 1 0 01-1 1h-3m-6 0a1 1 0 001-1v-4a1 1 0 011-1h2a1 1 0 011 1v4a1 1 0 001 1m-6 0h6" />
                  </svg>
                ),
                show: true,
              },
              {
                href: "/eegs",
                label: "Energiegemeinschaften",
                icon: (
                  <svg className="w-5 h-5" fill="none" viewBox="0 0 24 24" stroke="currentColor">
                    <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M13 10V3L4 14h7v7l9-11h-7z" />
                  </svg>
                ),
                show: true,
              },
              {
                href: "/admin/users",
                label: "Benutzerverwaltung",
                icon: (
                  <svg className="w-5 h-5" fill="none" viewBox="0 0 24 24" stroke="currentColor">
                    <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2}
                      d="M12 4.354a4 4 0 110 5.292M15 21H3v-1a6 6 0 0112 0v1zm0 0h6v-1a6 6 0 00-9-5.197M13 7a4 4 0 11-8 0 4 4 0 018 0z" />
                  </svg>
                ),
                show: isAdmin,
              },
            ]
              .filter((l) => l.show)
              .map((link) => {
                const isActive =
                  link.href === "/dashboard"
                    ? pathname === "/dashboard"
                    : link.href === "/admin/users"
                      ? pathname.startsWith("/admin")
                      : pathname.startsWith(link.href);
                return (
                  <Link
                    key={link.href}
                    href={link.href}
                    className={clsx(
                      "flex items-center gap-3 px-3 py-2.5 rounded-lg text-sm font-medium transition-colors",
                      isActive
                        ? "bg-blue-50 text-blue-700"
                        : "text-slate-600 hover:bg-slate-50 hover:text-slate-900"
                    )}
                  >
                    <span className={clsx(isActive ? "text-blue-700" : "text-slate-400")}>{link.icon}</span>
                    {link.label}
                  </Link>
                );
              })}
          </div>
        )}
      </nav>

      {/* User section */}
      <div className="px-3 py-4 border-t border-slate-200 flex-shrink-0">
        <div className="flex items-center gap-3 px-3 py-2">
          <div className="w-8 h-8 rounded-full bg-blue-100 flex items-center justify-center flex-shrink-0">
            <span className="text-xs font-semibold text-blue-700">{userInitials}</span>
          </div>
          <div className="flex-1 min-w-0">
            <p className="text-sm font-medium text-slate-900 truncate">{userName}</p>
            <p className="text-xs text-slate-400">{isAdmin ? "Administrator" : "Benutzer"}</p>
          </div>
        </div>
        <button
          onClick={() => signOut({ callbackUrl: "/auth/signin" })}
          className="mt-1 w-full flex items-center gap-3 px-3 py-2 rounded-lg text-sm font-medium text-slate-600 hover:bg-slate-50 hover:text-slate-900 transition-colors"
        >
          <svg className="w-5 h-5 text-slate-400" fill="none" viewBox="0 0 24 24" stroke="currentColor">
            <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2}
              d="M17 16l4-4m0 0l-4-4m4 4H7m6 4v1a3 3 0 01-3 3H6a3 3 0 01-3-3V7a3 3 0 013-3h4a3 3 0 013 3v1" />
          </svg>
          Abmelden
        </button>
        {process.env.NEXT_PUBLIC_GIT_COMMIT && process.env.NEXT_PUBLIC_GIT_COMMIT !== "dev" && (
          <p className="mt-2 px-3 text-xs text-slate-300 font-mono">
            {process.env.NEXT_PUBLIC_GIT_COMMIT}
          </p>
        )}
      </div>
    </aside>
    </>
  );
}
