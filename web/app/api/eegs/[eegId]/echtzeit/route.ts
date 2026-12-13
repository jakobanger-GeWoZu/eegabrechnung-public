import { auth } from "@/lib/auth";
import { NextResponse } from "next/server";

const API = process.env.API_INTERNAL_URL || "http://localhost:8080";

// Echtzeit-Funktion der EEG: Schalter, Zustand, Vorschau und Geräte (404 ohne ECHTZEIT_ENABLED).
async function weiter(eegId: string, init: RequestInit & { method: string }) {
  const session = await auth();
  if (!session?.accessToken) return NextResponse.json({ error: "Unauthorized" }, { status: 401 });
  const res = await fetch(`${API}/api/v1/eegs/${eegId}/echtzeit`, {
    ...init,
    headers: { Authorization: `Bearer ${session.accessToken}`, "Content-Type": "application/json" },
    cache: "no-store",
  });
  return NextResponse.json(await res.json().catch(() => ({ error: "invalid response" })), {
    status: res.status,
    headers: { "Cache-Control": "no-store" },
  });
}

export async function GET(_request: Request, context: { params: Promise<{ eegId: string }> }) {
  return weiter((await context.params).eegId, { method: "GET" });
}

export async function PUT(request: Request, context: { params: Promise<{ eegId: string }> }) {
  return weiter((await context.params).eegId, { method: "PUT", body: await request.text() });
}
