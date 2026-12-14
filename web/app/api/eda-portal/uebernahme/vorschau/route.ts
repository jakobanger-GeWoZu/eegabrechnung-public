import { edaPortalGlobalProxy } from "@/lib/eda-portal-proxy";

export async function POST(request: Request) {
  return edaPortalGlobalProxy(request, "/uebernahme/vorschau", "POST");
}
