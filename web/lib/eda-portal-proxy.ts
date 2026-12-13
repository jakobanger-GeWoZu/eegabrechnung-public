import { auth } from "@/lib/auth";
import { NextResponse } from "next/server";

const API = process.env.API_INTERNAL_URL || "http://localhost:8080";

// Gemeinsamer Proxy für die EDA-Portal-Routen (EDA-Portal-Abruf).
export async function edaPortalProxy(request: Request, eegId: string, pfad: string, methode: string) {
  const session = await auth();
  if (!session?.accessToken) return NextResponse.json({ error: "Unauthorized" }, { status: 401 });
  const headers: Record<string, string> = { Authorization: `Bearer ${session.accessToken}` };
  let body: string | undefined;
  if (methode === "PUT" || methode === "POST") {
    body = await request.text();
    if (body) headers["Content-Type"] = "application/json";
  }
  const res = await fetch(`${API}/api/v1/eegs/${encodeURIComponent(eegId)}/eda-portal${pfad}`, {
    method: methode,
    headers,
    body: body || undefined,
    cache: "no-store",
  });
  if (res.status === 204) return new Response(null, { status: 204 });
  return NextResponse.json(await res.json().catch(() => ({ error: "invalid response" })), {
    status: res.status,
    headers: { "Cache-Control": "no-store" },
  });
}

// Proxy für die EEG-unabhängigen Routen /api/v1/eda-portal… (Übernahme einer Gemeinschaft).
export async function edaPortalGlobalProxy(request: Request, pfad: string, methode: string) {
  const session = await auth();
  if (!session?.accessToken) return NextResponse.json({ error: "Unauthorized" }, { status: 401 });
  const headers: Record<string, string> = { Authorization: `Bearer ${session.accessToken}` };
  let body: string | undefined;
  if (methode === "POST") {
    body = await request.text();
    if (body) headers["Content-Type"] = "application/json";
  }
  const res = await fetch(`${API}/api/v1/eda-portal${pfad}`, {
    method: methode,
    headers,
    body: body || undefined,
    cache: "no-store",
  });
  const leer = res.status === 404
    ? { error: "Das EDA-Portal ist an der API nicht eingeschaltet (EDA_PORTAL_ENABLED=true in der .env fehlt)." }
    : res.status === 401
      ? { error: "Anmeldung abgelaufen. Bitte ab- und wieder anmelden." }
      : { error: "invalid response" };
  return NextResponse.json(await res.json().catch(() => leer), {
    status: res.status,
    headers: { "Cache-Control": "no-store" },
  });
}
