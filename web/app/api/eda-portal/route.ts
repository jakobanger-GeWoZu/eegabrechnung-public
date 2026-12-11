import { edaPortalGlobalProxy } from "@/lib/eda-portal-proxy";

// 404, solange der EDA-Portal-Abruf an der API ausgeschaltet ist.
export async function GET(request: Request) {
  return edaPortalGlobalProxy(request, "", "GET");
}
