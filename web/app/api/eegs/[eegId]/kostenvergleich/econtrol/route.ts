import { adminProxy } from "@/lib/kostenvergleich-proxy";
type Ctx = { params: Promise<{ eegId: string }> };
// Vorschau (Produkte des örtlichen Versorgers) und Übernahme der Werte aus dem E-Control-Tarifkalkulator.
export async function GET(request: Request, ctx: Ctx) {
  const { eegId } = await ctx.params;
  return adminProxy(request, `/eegs/${eegId}/kostenvergleich/econtrol`, "GET");
}
export async function POST(request: Request, ctx: Ctx) {
  const { eegId } = await ctx.params;
  return adminProxy(request, `/eegs/${eegId}/kostenvergleich/econtrol`, "POST");
}
