"use client";

import { usePathname } from "next/navigation";
import { Reiterleiste } from "@/components/bereich-rahmen";

export default function AdminReiter({ reiter }: { reiter: { href: string; label: string }[] }) {
  const pathname = usePathname();
  return (
    <Reiterleiste
      reiter={reiter.map((r) => ({ ...r, aktiv: pathname === r.href || pathname.startsWith(r.href + "/") }))}
    />
  );
}
