import { edaPortalProxy } from "@/lib/eda-portal-proxy";

// Verbindung zum EDA-Portal prüfen (anmelden, Gemeinschaft finden).
export async function POST(request: Request, context: { params: Promise<{ eegId: string }> }) {
  const { eegId } = await context.params;
  return edaPortalProxy(request, eegId, "/pruefen", "POST");
}
