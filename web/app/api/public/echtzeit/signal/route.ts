const API = process.env.API_INTERNAL_URL || "http://localhost:8080";

// Steuersignal für ein Gerät (Home Assistant, Wallbox, Speicher …).
// Anmeldung nur mit dem Geräte-Token: Authorization: Bearer ezt_…
export async function GET(request: Request) {
  const res = await fetch(`${API}/api/v1/public/echtzeit/signal`, {
    headers: { Authorization: request.headers.get("authorization") ?? "" },
    cache: "no-store",
  });
  const data = await res.json().catch(() => ({ error: "invalid response" }));
  return Response.json(data, { status: res.status, headers: { "Cache-Control": "no-store" } });
}
