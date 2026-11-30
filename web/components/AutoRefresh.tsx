"use client";

import { usePathname, useRouter } from "next/navigation";
import { useEffect } from "react";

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
let timer: ReturnType<typeof setTimeout> | undefined;
let tries = 0;
let triedOn = "";

/**
 * Reloads within seconds a page a cache served from an old read of the index (`at`, when the index answered it): the
 * cache refetches on that first read, so the next one is fresh. A few tries a page, one at a time however many reads
 * the page hands in.
 */
export function Freshen({ at }: { at?: string }) {
  const router = useRouter();
  const path = usePathname();
  useEffect(() => {
    if (path !== triedOn) {
      triedOn = path;
      tries = 0;
    }
    const t = at ? Date.parse(at) : NaN;
    if (!Number.isFinite(t) || Date.now() - t <= STALE_MS || timer || tries >= 3) return;
    tries++;
    timer = setTimeout(() => {
      timer = undefined;
      router.refresh();
    }, 1500 * tries);
  }, [at, path, router]);
  return null;
}
