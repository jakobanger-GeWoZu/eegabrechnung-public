const API = process.env.API_INTERNAL_URL || "http://localhost:8080";

// Live-Meldung eines Geräts: {"e_wh": -142} (Netto-Energie seit Beginn der Viertelstunde,
// plus = Bezug, minus = Einspeisung) oder {"p_w": 850} (momentane Netto-Leistung).
export async function POST(request: Request) {
  const res = await fetch(`${API}/api/v1/public/echtzeit/live`, {
    method: "POST",
    headers: { Authorization: request.headers.get("authorization") ?? "", "Content-Type": "application/json" },
    body: (await request.text()).slice(0, 4096),
  });
  if (res.status === 204) return new Response(null, { status: 204 });
  return Response.json(await res.json().catch(() => ({ error: "invalid response" })), { status: res.status });
}
