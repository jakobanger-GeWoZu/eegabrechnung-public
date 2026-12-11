import { adminProxy } from "@/lib/kostenvergleich-proxy";
type Ctx = { params: Promise<{ eegId: string }> };
// Kostenvergleich der ganzen EEG (Summe aller Mitglieder, mit Schwankungsbreite).
export async function GET(request: Request, ctx: Ctx) {
  const { eegId } = await ctx.params;
  return adminProxy(request, `/eegs/${eegId}/kostenvergleich/gesamt`, "GET");
}
