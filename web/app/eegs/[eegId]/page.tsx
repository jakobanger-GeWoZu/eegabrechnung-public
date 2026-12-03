import { auth } from "@/lib/auth";
import { redirect } from "next/navigation";
import { getEEG, getStats, listMembers, listEDAProcesses, listBillingRuns, countSepaReturns, listGapAlerts, listOnboardingRequests, type EEGStats } from "@/lib/api";
import { ladeFunktionen, standAus } from "@/lib/funktionen";
import { isOverdueProcess, isUrgentProcess } from "@/lib/eda-process-state";
import Link from "next/link";
import { eegDisplayName } from "@/lib/eeg-display-name";

interface Props {
  params: Promise<{ eegId: string }>;
}

function AlertCard({
  color,
  title,
  description,
  linkHref,
  linkLabel,
}: {
  color: "orange" | "yellow" | "red" | "blue";
  title: string;
  description: string;
  linkHref: string;
  linkLabel: string;
}) {
  const colors = {
    orange: "bg-orange-50 border-orange-200 text-orange-800",
    yellow: "bg-yellow-50 border-yellow-200 text-yellow-800",
    red: "bg-red-50 border-red-200 text-red-800",
    blue: "bg-blue-50 border-blue-200 text-blue-800",
  };
  const dotColors = {
    orange: "bg-orange-400",
    yellow: "bg-yellow-400",
    red: "bg-red-500",
    blue: "bg-blue-400",
  };
  const linkColors = {
    orange: "text-orange-700 hover:text-orange-900 underline",
    yellow: "text-yellow-700 hover:text-yellow-900 underline",
    red: "text-red-700 hover:text-red-900 underline",
    blue: "text-blue-700 hover:text-blue-900 underline",
  };
  return (
    <div className={`rounded-lg border p-4 flex items-start gap-3 ${colors[color]}`}>
      <span className={`w-2 h-2 rounded-full mt-1.5 flex-shrink-0 ${dotColors[color]}`} />
      <div className="flex-1 min-w-0">
        <p className="font-medium text-sm">{title}</p>
        <p className="text-sm mt-0.5 opacity-80">{description}</p>
        <Link href={linkHref} className={`text-xs mt-1 inline-block font-medium ${linkColors[color]}`}>
          {linkLabel} →
        </Link>
      </div>
    </div>
  );
}

function Kennzahl({ label, value }: { label: string; value: React.ReactNode }) {
  return (
    <div className="bg-white rounded-xl border border-slate-200 p-5">
      <p className="text-xs text-slate-500 font-medium uppercase tracking-wide">{label}</p>
      <p className="text-2xl font-bold text-slate-900 mt-1">{value}</p>
    </div>
  );
}

export default async function EEGOverviewPage({ params }: Props) {
  const session = await auth();
  if (!session) redirect("/auth/signin");

  const { eegId } = await params;

  let eeg = null;
  let stats: EEGStats | null = null;
  let error: string | null = null;

  // Fetch additional data for alerts
  const now = new Date();
  const currentYear = now.getFullYear();
  const currentMonth = now.getMonth(); // 0-indexed

  // Übersicht nach docs/navigation.md: „Zu tun“, „Stand der Gemeinschaft“, „Schnell starten“.
  // Hinweise ausgeschalteter Funktionen (Einstellungen › Funktionen) erscheinen nicht.
  const stand = standAus(await ladeFunktionen(session.accessToken!, eegId));

  const [eegResult, statsResult, membersResult, edaProcessesResult, billingRunsResult, sepaReturnsResult, gapAlertsResult, onboardingResult] =
    await Promise.allSettled([
      getEEG(session.accessToken!, eegId),
      getStats(session.accessToken!, eegId),
      listMembers(session.accessToken!, eegId),
      listEDAProcesses(session.accessToken!, eegId),
      listBillingRuns(session.accessToken!, eegId),
      countSepaReturns(session.accessToken!, eegId),
      listGapAlerts(session.accessToken!, eegId),
      stand.beitritte ? listOnboardingRequests(session.accessToken!, eegId) : Promise.resolve([]),
    ]);

  if (eegResult.status === "fulfilled") {
    eeg = eegResult.value;
  } else {
    error = (eegResult.reason as { message?: string })?.message || "Fehler beim Laden.";
  }
  if (statsResult.status === "fulfilled") stats = statsResult.value;

  const members = membersResult.status === "fulfilled" ? membersResult.value : [];
  const edaProcesses = edaProcessesResult.status === "fulfilled" ? edaProcessesResult.value : [];
  const billingRuns = billingRunsResult.status === "fulfilled" ? billingRunsResult.value : [];
  const sepaReturnCount = sepaReturnsResult.status === "fulfilled" ? sepaReturnsResult.value : 0;
  const gapAlerts = gapAlertsResult.status === "fulfilled" ? gapAlertsResult.value : [];
  const pendingOnboarding = onboardingResult.status === "fulfilled"
    ? onboardingResult.value.filter((o) => o.status === "pending").length
    : 0;

  if (error && !eeg) {
    return (
      <div className="p-8">
        <div className="p-4 bg-red-50 border border-red-200 rounded-lg text-red-700">
          <p className="font-medium">Fehler</p>
          <p className="text-sm mt-1">{error}</p>
        </div>
      </div>
    );
  }

  // ── Compute alerts ──────────────────────────────────────────────────────────

  // 1. Members without IBAN
  const membersWithoutIban = members.filter((m) => !m.iban || m.iban.trim() === "");

  // 2. Open EDA processes with deadline < 7 days — Definition siehe lib/eda-process-state.
  const urgentEdaProcesses = edaProcesses.filter((p) => isUrgentProcess(p, now));

  // 3. Last billing run age
  const activeBillingRuns = billingRuns.filter((r) => r.status !== "cancelled");
  const lastRun = activeBillingRuns.length > 0
    ? activeBillingRuns.reduce((a, b) =>
        new Date(a.created_at || 0) > new Date(b.created_at || 0) ? a : b
      )
    : null;
  const lastRunDaysAgo = lastRun?.created_at
    ? (now.getTime() - new Date(lastRun.created_at).getTime()) / (1000 * 60 * 60 * 24)
    : null;

  const alerts: React.ReactNode[] = [];

  if (membersWithoutIban.length > 0) {
    alerts.push(
      <AlertCard
        key="iban"
        color="orange"
        title={`${membersWithoutIban.length} Mitglied${membersWithoutIban.length !== 1 ? "er" : ""} ohne IBAN`}
        description="Diese Mitglieder können nicht per SEPA-Lastschrift abgerechnet werden."
        linkHref={`/eegs/${eegId}/members`}
        linkLabel="Zu den Mitgliedern"
      />
    );
  }

  if (pendingOnboarding > 0) {
    alerts.push(
      <AlertCard
        key="onboarding"
        color="blue"
        title={pendingOnboarding === 1 ? "1 Beitrittsantrag wartet auf Prüfung" : `${pendingOnboarding} Beitrittsanträge warten auf Prüfung`}
        description="Anträge prüfen und als Mitglied übernehmen."
        linkHref={`/eegs/${eegId}/onboarding`}
        linkLabel="Beitritte öffnen"
      />
    );
  }

  if (stand.eda && urgentEdaProcesses.length > 0) {
    const overdue = urgentEdaProcesses.filter((p) => isOverdueProcess(p, now));
    const color = overdue.length > 0 ? "red" : "yellow";
    alerts.push(
      <AlertCard
        key="eda"
        color={color}
        title={`${urgentEdaProcesses.length} offene EDA-Prozesse mit ablaufender Frist`}
        description={overdue.length > 0
          ? `${overdue.length} Prozess${overdue.length !== 1 ? "e" : ""} bereits überfällig.`
          : "Frist in weniger als 7 Tagen."}
        linkHref={`/eegs/${eegId}/eda`}
        linkLabel="EDA-Prozesse öffnen"
      />
    );
  }

  if (!lastRun) {
    alerts.push(
      <AlertCard
        key="billing-none"
        color="blue"
        title="Noch kein Abrechnungslauf vorhanden"
        description="Starten Sie die erste Abrechnung für diese Energiegemeinschaft."
        linkHref={`/eegs/${eegId}/billing`}
        linkLabel="Zur Abrechnung"
      />
    );
  } else if (lastRunDaysAgo !== null && lastRunDaysAgo > 35) {
    alerts.push(
      <AlertCard
        key="billing-old"
        color="blue"
        title="Letzter Abrechnungslauf vor mehr als 35 Tagen"
        description={`Letzter Lauf: ${new Date(lastRun.created_at!).toLocaleDateString("de-AT", { day: "2-digit", month: "2-digit", year: "numeric" })}`}
        linkHref={`/eegs/${eegId}/billing`}
        linkLabel="Neue Abrechnung starten"
      />
    );
  }

  if (sepaReturnCount > 0) {
    alerts.push(
      <AlertCard
        key="sepa-returns"
        color="orange"
        title={`${sepaReturnCount} offene Rücklastschrift${sepaReturnCount !== 1 ? "en" : ""}`}
        description="Es gibt Rechnungen mit SEPA-Rücklastschriften, die noch bearbeitet werden müssen."
        linkHref={`/eegs/${eegId}/billing`}
        linkLabel="Zur Abrechnung"
      />
    );
  }

  if (gapAlerts.length > 0) {
    alerts.push(
      <AlertCard
        key="gap-alerts"
        color="orange"
        title={`${gapAlerts.length} Zählpunkt${gapAlerts.length !== 1 ? "e" : ""} ohne aktuelle Readings`}
        description={`${gapAlerts.map((g) => g.member_name).filter((v, i, a) => a.indexOf(v) === i).slice(0, 3).join(", ")}${gapAlerts.length > 3 ? " u.a." : ""} — Datenlücke erkannt.`}
        linkHref={`/eegs/${eegId}/members`}
        linkLabel="Zu den Mitgliedern"
      />
    );
  }

  return (
    <div className="p-8">
      {/* Breadcrumb */}
      <div className="mb-6">
        <Link
          href="/eegs"
          className="text-sm text-slate-500 hover:text-slate-700"
        >
          Energiegemeinschaften
        </Link>
        <span className="text-slate-400 mx-2">/</span>
        <span className="text-sm text-slate-900 font-medium">
          {eeg ? eegDisplayName(eeg) : eegId}
        </span>
      </div>

      {/* Header */}
      <div className="mb-8">
        <h1 className="text-2xl font-bold text-slate-900">{eeg && eegDisplayName(eeg)}</h1>
        <div className="flex gap-4 mt-2 flex-wrap">
          <span className="text-sm text-slate-500">
            <span className="font-medium">Gemeinschafts-ID:</span>{" "}
            {eeg?.gemeinschaft_id}
          </span>
          <span className="text-slate-300">|</span>
          <span className="text-sm text-slate-500">
            <span className="font-medium">Netzbetreiber:</span>{" "}
            {eeg?.netzbetreiber}
          </span>
          <span className="text-slate-300">|</span>
          <span className="text-sm text-slate-500">
            <span className="font-medium">Abrechnungsperiode:</span>{" "}
            {eeg?.billing_period
              ? ({ monthly: "Monatlich", quarterly: "Vierteljährlich", semiannual: "Halbjährlich", annual: "Jährlich" } as Record<string,string>)[eeg.billing_period] ?? eeg.billing_period
              : "—"}
          </span>
        </div>
      </div>

      {/* Zu tun */}
      <div className="mb-8 bg-white rounded-xl border border-slate-200 overflow-hidden">
        <div className="px-6 py-4 border-b border-slate-200">
          <h2 className="text-base font-semibold text-slate-900">Zu tun</h2>
        </div>
        <div className="p-4 space-y-3">
          {alerts.length > 0 ? alerts : (
            <p className="text-sm text-slate-500 px-2 py-1">Im Moment ist nichts offen.</p>
          )}
        </div>
      </div>

      {/* Stand der Gemeinschaft */}
      <h2 className="text-base font-semibold text-slate-900 mb-3">Stand der Gemeinschaft</h2>
      <div className="grid grid-cols-2 md:grid-cols-3 lg:grid-cols-6 gap-4 mb-8">
        <Kennzahl label="Mitglieder" value={stats?.member_count ?? "—"} />
        <Kennzahl label="Zählpunkte" value={stats?.meter_point_count ?? "—"} />
        <Kennzahl label="Abrechnungen" value={stats?.billing_run_count ?? "—"} />
        <Kennzahl label="Rechnungen" value={stats?.invoice_count ?? "—"} />
        <Kennzahl
          label="Ausgetauschte Energie"
          value={stats ? (stats.total_kwh >= 1000
            ? `${(stats.total_kwh / 1000).toFixed(1)} MWh`
            : `${stats.total_kwh.toFixed(0)} kWh`)
          : "—"}
        />
        <Kennzahl label="Umsatz (€)" value={stats ? `€ ${stats.total_revenue.toFixed(2)}` : "—"} />
      </div>

      {/* Schnell starten (höchstens vier häufige Handlungen) */}
      <h2 className="text-base font-semibold text-slate-900 mb-3">Schnell starten</h2>
      <div className="flex flex-wrap gap-3">
        <Link href={`/eegs/${eegId}/billing`} className="px-4 py-2 text-sm font-medium text-white bg-blue-700 rounded-lg hover:bg-blue-800 transition-colors">
          Abrechnung starten
        </Link>
        <Link href={`/eegs/${eegId}/import`} className="px-4 py-2 text-sm font-medium text-slate-700 bg-white border border-slate-300 rounded-lg hover:bg-slate-50 transition-colors">
          Daten importieren
        </Link>
        <Link href={`/eegs/${eegId}/members/new`} className="px-4 py-2 text-sm font-medium text-slate-700 bg-white border border-slate-300 rounded-lg hover:bg-slate-50 transition-colors">
          Mitglied anlegen
        </Link>
        {stand.aussendungen && (
          <Link href={`/eegs/${eegId}/communications`} className="px-4 py-2 text-sm font-medium text-slate-700 bg-white border border-slate-300 rounded-lg hover:bg-slate-50 transition-colors">
            E-Mail an Mitglieder
          </Link>
        )}
      </div>
    </div>
  );
}
