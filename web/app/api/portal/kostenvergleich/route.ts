import { portalProxy } from "@/lib/kostenvergleich-proxy";
// Kostenvergleich mit und ohne EEG (Tab „Kosten“).
export async function GET(request: Request) {
  return portalProxy(request, "/kostenvergleich", "GET");
}
