import { portalProxy } from "@/lib/kostenvergleich-proxy";
export async function PUT(request: Request) {
  return portalProxy(request, "/kostenvergleich/vertrag", "PUT");
}
