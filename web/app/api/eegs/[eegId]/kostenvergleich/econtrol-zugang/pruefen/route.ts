import { adminProxy } from "@/lib/kostenvergleich-proxy";
type Ctx = { params: Promise<{ eegId: string }> };
// Verbindung zum E-Control-Tarifkalkulator prüfen (ein Abruf der Netzbetreiber einer PLZ).
export async function POST(request: Request, ctx: Ctx) {
  const { eegId } = await ctx.params;
  return adminProxy(request, `/eegs/${eegId}/kostenvergleich/econtrol-zugang/pruefen`, "POST");
}
