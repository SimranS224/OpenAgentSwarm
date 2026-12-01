"use client";

import { usePathname, useRouter } from "next/navigation";
import { useEffect, useId } from "react";

/** Reloads the page's data every so often while it is visible, so a swarm's page stays current without a reload. */
export function AutoRefresh({ seconds = 30 }: { seconds?: number }) {
  const router = useRouter();
  useEffect(() => {
    const id = setInterval(() => {
      if (document.visibilityState === "visible") router.refresh();
    }, seconds * 1000);
    return () => clearInterval(id);
  }, [router, seconds]);
  return null;
}

const STALE_MS = 90_000;
const reads = new Map<string, number>(); // each mounted Freshen's read, by when the index answered it
let timer: ReturnType<typeof setTimeout> | undefined;
let tries = 0;
let triedOn = "";

const stale = () => [...reads.values()].some((t) => Date.now() - t > STALE_MS);

/** Refreshes while a read is stale, a few times a page: a refresh can come back before the cache refetched. */
function retry(refresh: () => void) {
  if (timer || tries >= 3 || !stale()) return;
  tries++;
  timer = setTimeout(() => {
    timer = undefined;
    if (!stale()) return;
    refresh();
    retry(refresh);
  }, 1500 * tries);
}

/**
 * Reloads within seconds a page a cache served from an old read of the index (`at`, when the index answered it): the
 * cache refetches on that first read, so a later one is fresh. One timer however many reads the page hands in.
 */
export function Freshen({ at }: { at?: string }) {
  const router = useRouter();
  const path = usePathname();
  const key = useId();
  useEffect(() => {
    if (path !== triedOn) {
      triedOn = path;
      tries = 0;
    }
    const t = at ? Date.parse(at) : NaN;
    if (Number.isFinite(t)) reads.set(key, t);
    retry(() => router.refresh());
    return () => {
      reads.delete(key);
    };
  }, [at, path, router, key]);
  return null;
}
