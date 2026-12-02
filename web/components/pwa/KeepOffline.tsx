"use client";

import { useEffect, useRef } from "react";
import { useLive } from "@/components/live/LiveSwarm";

/** A page saves its swarm at most this often while events arrive, and once more as the visitor leaves. */
const EVERY_MS = 10_000;
const EVENTS = 30;

export type KeptSwarm = { id: string; host: string; handle: string; name: string; goal: string };

/**
 * Keeps the swarm as this live page holds it in the browser, for the offline page to show when the network is gone:
 * its tasks, its agents and its newest events. Only where a service worker can show that page.
 */
export function KeepOffline({ swarm }: { swarm: KeptSwarm }) {
  const live = useLive()!;
  const latest = useRef({ live, swarm });
  latest.current = { live, swarm };
  const dirty = useRef(true);
  const flush = useRef<() => void>(() => {});

  useEffect(() => {
    if (!("serviceWorker" in navigator) || !("indexedDB" in window)) return;
    let saved = 0;
    let timer: number | undefined;
    const write = () => {
      window.clearTimeout(timer);
      timer = undefined;
      if (!dirty.current) return;
      dirty.current = false;
      saved = Date.now();
      const { live, swarm } = latest.current;
      void import("@/lib/pwa/saved")
        .then((m) => m.save({ v: 1, ...swarm, at: Date.now(), tasks: [...live.world.tasks.values()], members: [...live.world.members.values()], events: live.events.slice(0, EVENTS) }))
        .catch(() => {});
    };
    flush.current = () => {
      if (timer === undefined) timer = window.setTimeout(write, Math.max(1500, EVERY_MS - (Date.now() - saved)));
    };
    const onHide = () => document.visibilityState === "hidden" && write();
    flush.current();
    document.addEventListener("visibilitychange", onHide);
    window.addEventListener("pagehide", write);
    return () => {
      write();
      document.removeEventListener("visibilitychange", onHide);
      window.removeEventListener("pagehide", write);
    };
  }, [swarm.id]);

  useEffect(() => {
    dirty.current = true;
    flush.current();
  }, [live.world, live.events]);

  return null;
}
