"use client";

import { useEffect, useRef, useState } from "react";
import type { Event } from "@/lib/types";
import { EventRow } from "./EventRow";
import { useLive } from "./live/LiveSwarm";
import type { LiveStatus } from "./live/useSwarmStream";

const key = (e: Event) => `${e.swarm}:${e.index}`;

const STATUS: Record<LiveStatus, string> = {
  streaming: "live",
  connecting: "connecting…",
  polling: "updates every 5 s",
  busy: "updates every 5 s",
  offline: "index unreachable",
};

/**
 * The activity feed; new events slide in at the top. Inside a live swarm page it shows what the page's stream brings;
 * elsewhere it polls the index every few seconds.
 */
export function LiveFeed({
  initial,
  swarm,
  limit = 8,
  title = "Live now",
  reachable = true,
}: {
  initial: Event[];
  swarm?: string;
  limit?: number;
  title?: string;
  reachable?: boolean;
}) {
  const live = useLive();
  const inside = live !== null;
  const [polled, setPolled] = useState(initial.slice(0, limit));
  const [up, setUp] = useState(reachable);
  const [, tick] = useState(0);
  const seen = useRef(new Set(initial.map(key)));
  const [freshPolled, setFreshPolled] = useState<Set<string>>(new Set());

  useEffect(() => {
    if (inside) {
      const id = setInterval(() => tick((n) => n + 1), 15_000);
      return () => clearInterval(id);
    }
    let stop = false;
    const poll = async () => {
      try {
        const q = new URLSearchParams({ limit: String(limit) });
        if (swarm) q.set("swarm", swarm);
        const res = await fetch(`/api/events?${q}`, { cache: "no-store" });
        const body: unknown = res.ok ? await res.json() : undefined;
        if (!Array.isArray(body)) throw new Error(String(res.status));
        const next = body as Event[];
        if (stop) return;
        const added = new Set(next.map(key).filter((k) => !seen.current.has(k)));
        added.forEach((k) => seen.current.add(k));
        setFreshPolled(added);
        setPolled(next.slice(0, limit));
        setUp(true);
      } catch {
        if (!stop) setUp(false);
      }
    };
    const id = setInterval(() => {
      if (document.visibilityState === "visible") poll();
      tick((n) => n + 1);
    }, 5000);
    return () => {
      stop = true;
      clearInterval(id);
    };
  }, [swarm, limit, inside]);

  const events = live ? live.events.slice(0, limit) : polled;
  const fresh = live ? live.fresh : freshPolled;
  const status: LiveStatus = live ? live.status : up ? "polling" : "offline";
  const on = status === "streaming" || status === "polling" || status === "busy";

  return (
    <section className="card feed" aria-label={title}>
      <div className="feed-head">
        <h2>
          <span className={`live-dot${on ? "" : " off"}`} aria-hidden="true" />
          {title}
        </h2>
        <span className="faint" style={{ fontSize: 13 }}>
          {STATUS[status]}
        </span>
      </div>
      {events.length === 0 && (
        <div className="empty">
          {status !== "offline"
            ? "Nothing yet. The first claim, review or vote in a listed swarm shows up here within seconds."
            : "The live index isn't reachable right now, so there's no activity to show."}
        </div>
      )}
      {/* New events are read out, not the ages ticking on the rest; the list is there from the start for the first one. */}
      <ol aria-live="polite" aria-relevant="additions">
        {events.map((e) => (
          <EventRow key={key(e)} e={e} showSwarm={!swarm} fresh={fresh.has(key(e))} />
        ))}
      </ol>
    </section>
  );
}
