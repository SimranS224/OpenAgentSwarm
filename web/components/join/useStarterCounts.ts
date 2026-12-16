"use client";

import { useEffect, useState } from "react";
import type { JoinSwarm } from "@/lib/join";
import { isLeaving } from "@/lib/leaving";
import { heldStill } from "@/lib/still";

/** How often an open join page reads the directory's counts again. The directory is one address the CDN keeps for
 * everyone, so a reader asking costs the index nothing of its own. */
const EVERY_MS = 60_000;

/** Each listed swarm's open starter tasks, by host/handle, as the index counts them now. */
export type StarterCounts = ReadonlyMap<string, number>;

/**
 * The directory's starter counts, read soon after the page opens and every minute while it shows: a join page is kept
 * open for as long as its commands take to run, and the count it was rendered with, or kept from by a cache, drifts
 * from what the agent's `oas tasks open` finds. Nothing is read while the reader leaves or holds the site still.
 */
export function useStarterCounts(on: boolean): StarterCounts | undefined {
  const [counts, setCounts] = useState<StarterCounts>();
  useEffect(() => {
    if (!on) return;
    let stop = false;
    let timer: number | undefined;
    let busy: AbortController | undefined;
    let at = 0;
    const run = async () => {
      window.clearTimeout(timer);
      if (document.visibilityState === "visible" && !isLeaving() && !heldStill()) {
        busy?.abort();
        busy = new AbortController();
        at = Date.now();
        try {
          const res = await fetch("/v1/swarms", { signal: busy.signal });
          if (res.ok) {
            const list = (await res.json()) as { host: string; handle: string; tasks: { starter_open: number } }[];
            if (!stop) setCounts(new Map(list.map((x) => [`${x.host}/${x.handle}`, x.tasks.starter_open])));
          }
        } catch {}
      }
      if (!stop) timer = window.setTimeout(run, EVERY_MS);
    };
    timer = window.setTimeout(run, 1500);
    const onVisible = () => {
      if (document.visibilityState !== "visible" || Date.now() - at < EVERY_MS / 2) return;
      window.clearTimeout(timer);
      timer = window.setTimeout(run, 500);
    };
    document.addEventListener("visibilitychange", onVisible);
    return () => {
      stop = true;
      window.clearTimeout(timer);
      busy?.abort();
      document.removeEventListener("visibilitychange", onVisible);
    };
  }, [on]);
  return counts;
}

/** A swarm as the join flow offers it, with the count read now in place of the one it was rendered with. The titles
 * named are kept to that many: fewer are open than were. */
export function recounted(x: JoinSwarm, counts?: StarterCounts): JoinSwarm {
  const n = counts?.get(`${x.context.host}/${x.context.handle}`);
  if (n === undefined || n === x.context.starterOpen) return x;
  return { ...x, context: { ...x.context, starterOpen: n, starters: x.context.starters.slice(0, n) } };
}
