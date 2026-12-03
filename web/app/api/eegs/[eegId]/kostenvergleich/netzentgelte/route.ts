import { adminProxy } from "@/lib/kostenvergleich-proxy";
type Ctx = { params: Promise<{ eegId: string }> };
// Vorschläge aus der Datenquelle „netzentgelte-at“ für diese EEG.
export async function GET(request: Request, ctx: Ctx) {
  const { eegId } = await ctx.params;
  return adminProxy(request, `/eegs/${eegId}/kostenvergleich/netzentgelte`, "GET");
}
