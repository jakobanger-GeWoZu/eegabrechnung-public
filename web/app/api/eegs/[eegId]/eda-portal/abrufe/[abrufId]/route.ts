import { edaPortalProxy } from "@/lib/eda-portal-proxy";

// Fortschritt eines Abrufs.
export async function GET(request: Request, context: { params: Promise<{ eegId: string; abrufId: string }> }) {
  const { eegId, abrufId } = await context.params;
  if (!/^[0-9a-f-]{36}$/i.test(abrufId)) return Response.json({ error: "not found" }, { status: 404 });
  return edaPortalProxy(request, eegId, `/abrufe/${abrufId}`, "GET");
}
