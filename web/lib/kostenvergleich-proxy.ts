// Proxy-Helfer für die Kostenvergleich-Routen (Verwaltung: Bearer, Portal: Sitzung).
import { auth } from "@/lib/auth";
import { cookies } from "next/headers";

const API = process.env.API_INTERNAL_URL || "http://localhost:8080";

async function weiter(res: Response): Promise<Response> {
  if (res.status === 204) return new Response(null, { status: 204 });
  const data = await res.json().catch(() => ({ error: "invalid response" }));
  return Response.json(data, { status: res.status, headers: { "Cache-Control": "no-store" } });
}

export async function adminProxy(request: Request, path: string, method: string): Promise<Response> {
  const session = await auth();
  if (!session?.accessToken) return Response.json({ error: "Unauthorized" }, { status: 401 });
  const qs = new URL(request.url).search;
  const init: RequestInit = {
    method,
    headers: { Authorization: `Bearer ${session.accessToken}`, "Content-Type": "application/json" },
    cache: "no-store",
  };
  if (method !== "GET" && method !== "DELETE") init.body = await request.text();
  return weiter(await fetch(`${API}/api/v1${path}${qs}`, init));
}

export async function portalProxy(request: Request, path: string, method: string): Promise<Response> {
  const cookieStore = await cookies();
  const sessionToken = cookieStore.get("portal_session")?.value;
  if (!sessionToken) return Response.json({ error: "Unauthorized" }, { status: 401 });
  const qs = new URL(request.url).search;
  const init: RequestInit = {
    method,
    headers: { "X-Portal-Session": sessionToken, "Content-Type": "application/json" },
    cache: "no-store",
  };
  if (method !== "GET") init.body = await request.text();
  return weiter(await fetch(`${API}/api/v1/public/portal${path}${qs}`, init));
}
