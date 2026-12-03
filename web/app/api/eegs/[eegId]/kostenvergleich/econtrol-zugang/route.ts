import { adminProxy } from "@/lib/kostenvergleich-proxy";
type Ctx = { params: Promise<{ eegId: string }> };
// Zugang zum E-Control-Tarifkalkulator der Organisation (Passwort wird nie zurückgegeben).
export async function GET(request: Request, ctx: Ctx) {
  const { eegId } = await ctx.params;
  return adminProxy(request, `/eegs/${eegId}/kostenvergleich/econtrol-zugang`, "GET");
}
export async function PUT(request: Request, ctx: Ctx) {
  const { eegId } = await ctx.params;
  return adminProxy(request, `/eegs/${eegId}/kostenvergleich/econtrol-zugang`, "PUT");
}
export async function DELETE(request: Request, ctx: Ctx) {
  const { eegId } = await ctx.params;
  return adminProxy(request, `/eegs/${eegId}/kostenvergleich/econtrol-zugang`, "DELETE");
}
