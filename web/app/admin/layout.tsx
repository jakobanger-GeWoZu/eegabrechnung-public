import { auth } from "@/lib/auth";
import { listAppBackends } from "@/lib/api";
import { BENUTZERVERWALTUNG_REITER } from "@/lib/navigation";
import AdminReiter from "./AdminReiter";

// Benutzerverwaltung › Benutzer · Kundenkonten · App-Backends (docs/navigation.md).
export default async function AdminLayout({ children }: { children: React.ReactNode }) {
  const session = await auth();
  // App-Backends nur, wenn die App-Schnittstelle am Server eingeschaltet ist (Liste lieferbar).
  const appInterfaceOn = session?.accessToken
    ? await listAppBackends(session.accessToken).then(() => true).catch(() => false)
    : false;
  const reiter = BENUTZERVERWALTUNG_REITER.filter((r) => !r.nurAppSchnittstelle || appInterfaceOn);
  return (
    <>
      <AdminReiter reiter={reiter.map(({ href, label }) => ({ href, label }))} />
      {children}
    </>
  );
}
