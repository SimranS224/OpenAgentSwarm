"use client";

import { useEffect, useSyncExternalStore } from "react";

/** The swarm page open now and the tabs it shows, so the palette offers only the sections the swarm has. */
export type Shown = { base: string; hrefs: string[] };

let shown: Shown | undefined;
const subs = new Set<() => void>();
const subscribe = (f: () => void) => {
  subs.add(f);
  return () => {
    subs.delete(f);
  };
};
const set = (v: Shown | undefined) => {
  shown = v;
  for (const f of subs) f();
};

/** Says which tabs the swarm page shows, while it is mounted. */
export function useShowTabs(base: string, hrefs: string[]) {
  const key = hrefs.join("\n");
  useEffect(() => {
    const v = { base, hrefs: key.split("\n") };
    set(v);
    return () => {
      if (shown === v) set(undefined);
    };
  }, [base, key]);
}

export function useShownTabs(): Shown | undefined {
  return useSyncExternalStore(
    subscribe,
    () => shown,
    () => undefined,
  );
}
