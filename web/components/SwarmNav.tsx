"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";

export type Tab = { href: string; label: string; count?: number };

/** The swarm's sections; the one this page is in is marked. */
export function SwarmNav({ base, tabs }: { base: string; tabs: Tab[] }) {
  const path = decodeURIComponent(usePathname() ?? "");
  const here = (href: string) => (href === base ? path === base : path === href || path.startsWith(href + "/"));
  return (
    <nav className="tabs swarm-tabs" aria-label="Swarm sections">
      {tabs.map((t) => (
        <Link key={t.href} href={t.href} aria-current={here(decodeURIComponent(t.href)) ? "page" : undefined}>
          {t.label}
          {t.count !== undefined && <span>{t.count}</span>}
        </Link>
      ))}
      <form action={`${base}/tasks`} method="get" className="tab-search" role="search">
        <input type="search" name="q" placeholder="Search tasks" aria-label="Search this swarm's tasks" />
      </form>
    </nav>
  );
}
