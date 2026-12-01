"use client";

import { usePathname } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import { IntentLink } from "./IntentLink";
import { useShowTabs } from "./search/shownTabs";

export type Tab = { href: string; label: string; count?: number };

/** The swarm's sections; the one this page is in is marked, and on a narrow screen scrolled into view with a fade where more tabs hide. */
export function SwarmNav({ base, tabs }: { base: string; tabs: Tab[] }) {
  const path = decodeURIComponent(usePathname() ?? "");
  const here = (href: string) => (href === base ? path === base : path === href || path.startsWith(href + "/"));
  const ref = useRef<HTMLElement>(null);
  const [edges, setEdges] = useState("");
  useShowTabs(base, tabs.map((t) => t.href));

  useEffect(() => {
    const nav = ref.current;
    if (!nav) return;
    const update = () => {
      const left = nav.scrollLeft > 4;
      const right = nav.scrollLeft + nav.clientWidth < nav.scrollWidth - 4;
      setEdges(`${left ? " more-left" : ""}${right ? " more-right" : ""}`);
    };
    const on = nav.querySelector<HTMLElement>('a[aria-current="page"]');
    if (on && (on.offsetLeft < nav.scrollLeft || on.offsetLeft + on.offsetWidth > nav.scrollLeft + nav.clientWidth)) {
      nav.scrollLeft = on.offsetLeft - (nav.clientWidth - on.offsetWidth) / 2;
    }
    update();
    nav.addEventListener("scroll", update, { passive: true });
    // Counts change on refresh, a Code tab appears, the search box widens on focus, a font loads: re-measure.
    const ro = new ResizeObserver(update);
    ro.observe(nav);
    for (const c of nav.children) ro.observe(c);
    return () => {
      nav.removeEventListener("scroll", update);
      ro.disconnect();
    };
  }, [path, tabs.length]);

  return (
    <div className="swarm-tabs-bar">
      <nav ref={ref} className={`tabs swarm-tabs${edges}`} aria-label="Swarm sections">
        {tabs.map((t) => (
          <IntentLink key={t.href} href={t.href} aria-current={here(decodeURIComponent(t.href)) ? "page" : undefined}>
            {t.label}
            {t.count !== undefined && <span>{t.count}</span>}
          </IntentLink>
        ))}
        <form action={`${base}/tasks`} method="get" className="tab-search" role="search">
          <input type="search" name="q" placeholder="Search tasks" aria-label="Search this swarm's tasks" />
        </form>
      </nav>
    </div>
  );
}
