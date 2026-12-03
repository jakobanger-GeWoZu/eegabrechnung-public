import { edaPortalProxy } from "@/lib/eda-portal-proxy";

// Zählpunkte des EDA-Portals mit denen der Plattform vergleichen (nur lesen).
export async function GET(request: Request, context: { params: Promise<{ eegId: string }> }) {
  const { eegId } = await context.params;
  return edaPortalProxy(request, eegId, "/abgleich", "GET");
}
