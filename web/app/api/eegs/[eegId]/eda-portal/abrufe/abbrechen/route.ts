import { edaPortalProxy } from "@/lib/eda-portal-proxy";

// Laufenden Abruf abbrechen.
export async function POST(request: Request, context: { params: Promise<{ eegId: string }> }) {
  const { eegId } = await context.params;
  return edaPortalProxy(request, eegId, "/abrufe/abbrechen", "POST");
}
