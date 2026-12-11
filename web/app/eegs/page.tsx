import { auth } from "@/lib/auth";
import { redirect } from "next/navigation";
import { listEEGs, type EEG } from "@/lib/api";
import Link from "next/link";
import EEGTable, { EEG_SORT_KEYS } from "@/components/eeg-table";
import { parseSort } from "@/lib/sort";

interface Props {
  searchParams: Promise<{ sort?: string; dir?: string }>;
}

export default async function EEGsPage({ searchParams }: Props) {
  const session = await auth();
  if (!session) redirect("/auth/signin");
  const sp = await searchParams;
  const sort = parseSort(sp.sort, sp.dir, EEG_SORT_KEYS, "name");

  let eegs: EEG[] = [];
  let error: string | null = null;

  try {
    eegs = await listEEGs(session.accessToken!);
  } catch (err: unknown) {
    const apiError = err as { message?: string };
    error = apiError.message || "Fehler beim Laden der Gemeinschaften.";
  }

  return (
    <div className="p-8">
      <div className="mb-6 flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-bold text-slate-900">
            Gemeinschaften
          </h1>
          <p className="text-slate-500 mt-1">
            Alle EEGs und GEAs im System
          </p>
        </div>
        <Link
          href="/eegs/new"
          className="px-4 py-2 text-sm font-medium bg-blue-700 text-white rounded-lg hover:bg-blue-800 transition-colors"
        >
          + Neue Gemeinschaft anlegen
        </Link>
      </div>

      {error && (
        <div className="mb-6 p-4 bg-red-50 border border-red-200 rounded-lg text-red-700">
          <p className="font-medium">Fehler beim Laden</p>
          <p className="text-sm mt-1">{error}</p>
        </div>
      )}

      <EEGTable eegs={eegs} sort={sort} params={sp} />
    </div>
  );
}
