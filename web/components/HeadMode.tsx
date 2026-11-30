"use client";

import { usePathname } from "next/navigation";

/** The swarm's header in full on its overview, and compact on its other pages, so their content starts higher. */
export function HeadMode({ base, children }: { base: string; children: React.ReactNode }) {
  const path = decodeURIComponent(usePathname() ?? "");
  return <div className={path === decodeURIComponent(base) ? "head-full" : "head-compact"}>{children}</div>;
}
