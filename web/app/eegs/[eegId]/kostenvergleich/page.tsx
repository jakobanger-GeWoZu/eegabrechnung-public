import { auth } from "@/lib/auth";
import { notFound, redirect } from "next/navigation";
import Link from "next/link";
import { getEEG, kostenvergleichVerfuegbar } from "@/lib/api";
import KostenvergleichGesamt from "./KostenvergleichGesamt";

interface Props {
  params: Promise<{ eegId: string }>;
}

export default async function KostenvergleichGesamtPage({ params }: Props) {
  const session = await auth();
  if (!session) redirect("/auth/signin");
  const { eegId } = await params;
  const eeg = await getEEG(session.accessToken!, eegId).catch(() => null);
  if (!eeg) redirect("/eegs");
  if (!(await kostenvergleichVerfuegbar(session.accessToken!, eegId))) notFound();

  return (
    <div className="mx-auto max-w-5xl space-y-6 p-6">
      <div>
        <Link href={`/eegs/${eegId}/settings/kostenvergleich`} className="text-sm text-slate-500 hover:text-slate-700">← Einstellungen › Kostenvergleich</Link>
        <h1 className="mt-2 text-xl font-semibold text-slate-900">Ersparnis der Gemeinschaft</h1>
        <p className="mt-1 text-sm text-slate-600">
          Kostenvergleich mit und ohne EEG für alle Mitglieder zusammen, mit der Schwankungsbreite je nach Vergleichstarif
          (Landesversorger, Durchschnitt aller Angebote, günstigstes Angebot).
        </p>
      </div>
      <KostenvergleichGesamt eegId={eegId} />
    </div>
  );
}
