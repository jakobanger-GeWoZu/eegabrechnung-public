import { redirect } from "next/navigation";
import Link from "next/link";
import { auth } from "@/lib/auth";
import { getEEG } from "@/lib/api";
import { eegDisplayName } from "@/lib/eeg-display-name";
import { ladeFunktionen } from "@/lib/funktionen";
import FunktionenSchalter from "./FunktionenSchalter";

interface Props {
  params: Promise<{ eegId: string }>;
}

// Einstellungen › Funktionen: Schalter für optionale Funktionen (docs/navigation.md).
export default async function FunktionenPage({ params }: Props) {
  const session = await auth();
  if (!session) redirect("/auth/signin");
  const { eegId } = await params;

  const [eeg, antwort] = await Promise.all([
    getEEG(session.accessToken!, eegId).catch(() => null),
    ladeFunktionen(session.accessToken!, eegId),
  ]);

  return (
    <div className="p-8">
      <div className="mb-6">
        <Link href="/eegs" className="text-sm text-slate-500 hover:text-slate-700">Energiegemeinschaften</Link>
        <span className="text-slate-400 mx-2">/</span>
        <Link href={`/eegs/${eegId}`} className="text-sm text-slate-500 hover:text-slate-700">
          {eeg ? eegDisplayName(eeg) : "…"}
        </Link>
        <span className="text-slate-400 mx-2">/</span>
        <span className="text-sm text-slate-900 font-medium">Einstellungen</span>
        <span className="text-slate-400 mx-2">/</span>
        <span className="text-sm text-slate-900 font-medium">Funktionen</span>
      </div>

      <div className="mb-6 max-w-2xl">
        <h1 className="text-2xl font-bold text-slate-900">Funktionen</h1>
        <p className="text-slate-500 mt-1">
          Hier legen Sie fest, welche Bereiche diese Gemeinschaft im Menü sieht. Gespeicherte Daten bleiben beim
          Ausschalten immer erhalten. Die meisten Schalter blenden nur aus; Werbeprämien und Zusatzzähler wirken
          auch auf Beitritte bzw. Abrechnung (siehe jeweilige Beschreibung).
        </p>
      </div>

      {antwort ? (
        <FunktionenSchalter eegId={eegId} start={antwort.funktionen} darfAendern={antwort.darf_aendern === true} />
      ) : (
        <div className="max-w-2xl p-4 rounded-lg bg-red-50 border border-red-200 text-sm text-red-800">
          Die Schalter konnten nicht geladen werden. Bitte die Seite neu laden.
        </div>
      )}
    </div>
  );
}
