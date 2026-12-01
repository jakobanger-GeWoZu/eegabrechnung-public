import { auth } from "@/lib/auth";
import { redirect } from "next/navigation";
import Link from "next/link";
import { getEEG } from "@/lib/api";
import KostenvergleichEinstellungen from "./KostenvergleichEinstellungen";

interface Props {
  params: Promise<{ eegId: string }>;
}

export default async function KostenvergleichSettingsPage({ params }: Props) {
  const session = await auth();
  if (!session) redirect("/auth/signin");
  const { eegId } = await params;
  const eeg = await getEEG(session.accessToken!, eegId).catch(() => null);
  if (!eeg) redirect("/eegs");
  const isAdmin = session.role === "admin";

  return (
    <div className="mx-auto max-w-5xl space-y-6 p-6">
      <div>
        <Link href={`/eegs/${eegId}/settings?tab=system`} className="text-sm text-slate-500 hover:text-slate-700">← Einstellungen</Link>
        <h1 className="mt-2 text-xl font-semibold text-slate-900">Kostenvergleich mit und ohne EEG</h1>
        <p className="mt-1 text-sm text-slate-600">
          Grundlage für die Karte „Kostenvergleich“ auf der Mitgliedsseite und den Portal-Tab „Kosten“. Gerechnet wird je Monat mit der
          neuesten Zeile, die zu diesem Monat schon gilt. Die Summe für alle Mitglieder steht unter{" "}
          <Link href={`/eegs/${eegId}/kostenvergleich`} className="underline">Ersparnis der Gemeinschaft</Link>.
        </p>
      </div>
      <KostenvergleichEinstellungen eegId={eegId} plz={eeg.plz || ""} isAdmin={isAdmin} />
    </div>
  );
}
