import { adminProxy } from "@/lib/kostenvergleich-proxy";
type Ctx = { params: Promise<{ eegId: string; fingerprint: string; aktion: string }> };
// „Übernehmen“ oder „Später“ für einen Vorschlag.
export async function POST(request: Request, ctx: Ctx) {
  const { eegId, fingerprint, aktion } = await ctx.params;
  if (!/^[0-9a-f]{24}$/.test(fingerprint) || (aktion !== "uebernehmen" && aktion !== "spaeter")) {
    return Response.json({ error: "not found" }, { status: 404 });
  }
  return adminProxy(request, `/eegs/${eegId}/kostenvergleich/netzentgelte/${fingerprint}/${aktion}`, "POST");
}
