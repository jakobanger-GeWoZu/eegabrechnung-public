import { adminProxy } from "@/lib/kostenvergleich-proxy";
type Ctx = { params: Promise<{ eegId: string }> };
export async function PUT(request: Request, ctx: Ctx) {
  const { eegId } = await ctx.params;
  return adminProxy(request, `/eegs/${eegId}/kostenvergleich/netzentgelte/netzbetreiber`, "PUT");
}
