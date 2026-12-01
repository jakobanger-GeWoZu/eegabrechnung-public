import { adminProxy } from "@/lib/kostenvergleich-proxy";
type Ctx = { params: Promise<{ eegId: string; tarifId: string }> };
export async function DELETE(request: Request, ctx: Ctx) {
  const { eegId, tarifId } = await ctx.params;
  return adminProxy(request, `/eegs/${eegId}/kostenvergleich/tarife/${tarifId}`, "DELETE");
}
