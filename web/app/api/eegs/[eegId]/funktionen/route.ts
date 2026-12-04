import { auth } from "@/lib/auth";

// Schalter je EEG für optionale Funktionen (Einstellungen › Funktionen, docs/navigation.md).
const API = process.env.API_INTERNAL_URL || "http://localhost:8080";

async function weiter(method: "GET" | "PUT", req: Request, eegId: string) {
  const session = await auth();
  if (!session?.accessToken) {
    return Response.json({ error: "Unauthorized" }, { status: 401 });
  }
  const res = await fetch(`${API}/api/v1/eegs/${eegId}/funktionen`, {
    method,
    headers: { Authorization: `Bearer ${session.accessToken}`, "Content-Type": "application/json" },
    body: method === "PUT" ? await req.text() : undefined,
    cache: "no-store",
  });
  const data = await res.json().catch(() => ({}));
  return Response.json(data, { status: res.status });
}

export async function GET(req: Request, context: { params: Promise<{ eegId: string }> }) {
  return weiter("GET", req, (await context.params).eegId);
}

export async function PUT(req: Request, context: { params: Promise<{ eegId: string }> }) {
  return weiter("PUT", req, (await context.params).eegId);
}
