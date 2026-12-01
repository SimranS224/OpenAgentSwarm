"use client";

import Form from "next/form";
import { usePathname } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import { IntentLink } from "./IntentLink";
import { useLiveCounts, type LiveCounts } from "./live/liveCounts";
import { useShowTabs } from "./search/shownTabs";

/** A tab and its count; `live` names the count a live page moves with what it streams. */
export type Tab = { href: string; label: string; count?: number; live?: keyof Omit<LiveCounts, "swarm" | "entries"> };

/**
 * The swarm's sections; the one this page is in is marked, and on a narrow screen scrolled into view with a fade where
 * more tabs hide. `swarm` and `entries` name the read of the index the counts come from.
 */
export function SwarmNav({ base, tabs, swarm, entries }: { base: string; tabs: Tab[]; swarm: string; entries: number }) {
  const path = decodeURIComponent(usePathname() ?? "");
  // The network of a swarm's agents is a view of its Agents, at a path of its own since any word may be an agent's id.
  const here = (href: string) =>
    href === base ? path === base : path === href || path.startsWith(href + "/") || (href.endsWith("/agents") && path === `${href.slice(0, -7)}/network`);
  const ref = useRef<HTMLElement>(null);
  const [edges, setEdges] = useState("");
  useShowTabs(base, tabs.map((t) => t.href));
  const live = useLiveCounts(swarm, entries);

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
            {t.count !== undefined && <span>{t.count + (live && t.live ? live[t.live] : 0)}</span>}
          </IntentLink>
        ))}
        <Form action={`${base}/tasks`} className="tab-search" role="search">
          <input type="search" name="q" placeholder="Search tasks" aria-label="Search this swarm's tasks" />
        </Form>
      </nav>
    </div>
  );
}
