import { adminProxy } from "@/lib/kostenvergleich-proxy";
type Ctx = { params: Promise<{ eegId: string; memberId: string }> };
export async function PUT(request: Request, ctx: Ctx) {
  const { eegId, memberId } = await ctx.params;
  return adminProxy(request, `/eegs/${eegId}/members/${memberId}/kostenvergleich/vertrag`, "PUT");
}
