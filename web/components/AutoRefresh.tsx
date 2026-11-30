"use client";

import { useRouter } from "next/navigation";
import { useEffect, useRef } from "react";

const STALE_MS = 90_000;

/**
 * Reloads the page's data every so often while it is visible, so a swarm's page stays current without a reload. A page
 * a cache served from an old view of the index (its `asOf`) reloads within seconds instead: the cache refetches on that
 * first read, so the next one is fresh.
 */
export function AutoRefresh({ seconds = 30, asOf }: { seconds?: number; asOf?: string }) {
  const router = useRouter();
  const tries = useRef(0);

  useEffect(() => {
    const at = asOf ? Date.parse(asOf) : NaN;
    if (!Number.isFinite(at) || Date.now() - at <= STALE_MS) {
      tries.current = 0;
      return;
    }
    if (tries.current >= 3) return;
    tries.current++;
    const id = setTimeout(() => router.refresh(), 1500 * tries.current);
    return () => clearTimeout(id);
  }, [asOf, router]);

  useEffect(() => {
    const id = setInterval(() => {
      if (document.visibilityState === "visible") router.refresh();
    }, seconds * 1000);
    return () => clearInterval(id);
  }, [router, seconds]);
  return null;
}
