import { edaPortalProxy } from "@/lib/eda-portal-proxy";

type Ctx = { params: Promise<{ eegId: string }> };

// Zugang zum EDA-Portal (ohne Passwort) und letzte Abrufe; Ändern/Löschen nur Admins.
export async function GET(request: Request, context: Ctx) {
  const { eegId } = await context.params;
  return edaPortalProxy(request, eegId, "", "GET");
}

export async function PUT(request: Request, context: Ctx) {
  const { eegId } = await context.params;
  return edaPortalProxy(request, eegId, "", "PUT");
}

export async function DELETE(request: Request, context: Ctx) {
  const { eegId } = await context.params;
  return edaPortalProxy(request, eegId, "", "DELETE");
}
