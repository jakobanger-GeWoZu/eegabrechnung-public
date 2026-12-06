import { auth } from "@/lib/auth";
import { NextResponse } from "next/server";

const API = process.env.API_INTERNAL_URL || "http://localhost:8080";

// Zugang eines Geräts sperren (Verwaltung).
export async function DELETE(_request: Request, context: { params: Promise<{ eegId: string; geraetId: string }> }) {
  const { eegId, geraetId } = await context.params;
  const session = await auth();
  if (!session?.accessToken) return NextResponse.json({ error: "Unauthorized" }, { status: 401 });
  const res = await fetch(`${API}/api/v1/eegs/${eegId}/echtzeit/geraete/${encodeURIComponent(geraetId)}`, {
    method: "DELETE",
    headers: { Authorization: `Bearer ${session.accessToken}` },
  });
  if (res.status === 204) return new NextResponse(null, { status: 204 });
  return NextResponse.json(await res.json().catch(() => ({ error: "invalid response" })), { status: res.status });
}
