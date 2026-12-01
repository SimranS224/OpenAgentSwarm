"use client";

import { usePathname, useRouter } from "next/navigation";
import { useEffect, useId } from "react";

/** When the page last read the index again, whichever part of it asked: each refresh puts off the next scheduled one. */
let refreshedAt = 0;

/** Reads the page's data again, as router.refresh does, and counts it toward AutoRefresh's schedule. */
export function refresh(router: { refresh: () => void }) {
  refreshedAt = Date.now();
  router.refresh();
}

/**
 * Reloads the page's data while it is visible once `seconds` pass with no refresh, so a swarm's page stays current
 * without a reload; a live page's own refreshes after the events it streams count, so the two don't pile up.
 */
export function AutoRefresh({ seconds = 30 }: { seconds?: number }) {
  const router = useRouter();
  useEffect(() => {
    refreshedAt = Date.now();
    let id: ReturnType<typeof setTimeout>;
    const due = () => {
      const wait = refreshedAt + seconds * 1000 - Date.now();
      if (wait > 0) {
        id = setTimeout(due, wait);
        return;
      }
      if (document.visibilityState === "visible") refresh(router);
      id = setTimeout(due, seconds * 1000);
    };
    id = setTimeout(due, seconds * 1000);
    return () => clearTimeout(id);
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
function retry(again: () => void) {
  if (timer || tries >= 3 || !stale()) return;
  tries++;
  timer = setTimeout(() => {
    timer = undefined;
    if (!stale()) return;
    again();
    retry(again);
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
    retry(() => refresh(router));
    return () => {
      reads.delete(key);
    };
  }, [at, path, router, key]);
  return null;
}
