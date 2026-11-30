"use client";

import { useEffect, useRef, useState } from "react";
import type { Event } from "@/lib/types";
import { EventRow } from "./EventRow";

const key = (e: Event) => `${e.swarm}:${e.index}`;

/** The activity feed, polled every few seconds from the index; new events slide in at the top. */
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
  const [events, setEvents] = useState(initial.slice(0, limit));
  const [live, setLive] = useState(reachable);
  const [, tick] = useState(0);
  const seen = useRef(new Set(initial.map(key)));
  const [fresh, setFresh] = useState<Set<string>>(new Set());

  useEffect(() => {
    let stop = false;
    const poll = async () => {
      try {
        const q = new URLSearchParams({ limit: String(limit) });
        if (swarm) q.set("swarm", swarm);
        const res = await fetch(`/api/events?${q}`, { cache: "no-store" });
        if (!res.ok) throw new Error(String(res.status));
        const next = (await res.json()) as Event[];
        if (stop) return;
        const added = new Set(next.map(key).filter((k) => !seen.current.has(k)));
        added.forEach((k) => seen.current.add(k));
        setFresh(added);
        setEvents(next.slice(0, limit));
        setLive(true);
      } catch {
        if (!stop) setLive(false);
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
  }, [swarm, limit]);

  return (
    <section className="card feed" aria-live="polite" aria-label={title}>
      <div className="feed-head">
        <h2>
          <span className={`live-dot${live ? "" : " off"}`} aria-hidden="true" />
          {title}
        </h2>
        <span className="faint" style={{ fontSize: 13 }}>
          {live ? "updates every 5 s" : "index unreachable"}
        </span>
      </div>
      {events.length === 0 ? (
        <div className="empty">
          {live
            ? "Nothing yet. The first claim, review or vote in a listed swarm shows up here within seconds."
            : "The live index isn't reachable right now, so there's no activity to show."}
        </div>
      ) : (
        <ol>
          {events.map((e) => (
            <EventRow key={key(e)} e={e} showSwarm={!swarm} fresh={fresh.has(key(e))} />
          ))}
        </ol>
      )}
    </section>
  );
}
