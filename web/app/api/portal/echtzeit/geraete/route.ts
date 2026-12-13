import { cookies } from "next/headers";

const API = process.env.API_INTERNAL_URL || "http://localhost:8080";

// Gerät anlegen. Die Antwort enthält das Token nur dieses eine Mal.
export async function POST(request: Request) {
  const sessionToken = (await cookies()).get("portal_session")?.value;
  if (!sessionToken) return Response.json({ error: "Unauthorized" }, { status: 401 });
  const res = await fetch(`${API}/api/v1/public/portal/echtzeit/geraete`, {
    method: "POST",
    headers: { "X-Portal-Session": sessionToken, "Content-Type": "application/json" },
    body: await request.text(),
  });
  const data = await res.json().catch(() => ({ error: "invalid response" }));
  return Response.json(data, { status: res.status, headers: { "Cache-Control": "no-store" } });
}
