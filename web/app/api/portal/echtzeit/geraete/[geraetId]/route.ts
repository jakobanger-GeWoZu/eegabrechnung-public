import { cookies } from "next/headers";

const API = process.env.API_INTERNAL_URL || "http://localhost:8080";

// Eigenes Gerät entfernen (Token wird ungültig).
export async function DELETE(_request: Request, context: { params: Promise<{ geraetId: string }> }) {
  const { geraetId } = await context.params;
  const sessionToken = (await cookies()).get("portal_session")?.value;
  if (!sessionToken) return Response.json({ error: "Unauthorized" }, { status: 401 });
  const res = await fetch(`${API}/api/v1/public/portal/echtzeit/geraete/${encodeURIComponent(geraetId)}`, {
    method: "DELETE",
    headers: { "X-Portal-Session": sessionToken },
  });
  if (res.status === 204) return new Response(null, { status: 204 });
  return Response.json(await res.json().catch(() => ({ error: "invalid response" })), { status: res.status });
}
