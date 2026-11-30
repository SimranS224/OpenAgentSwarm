"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import type { Day } from "@/lib/types";

type Done = { id: string; title: string; at: string };

const KEY = (swarm: string) => `oas:last-visit:${swarm}`;
/** A visit counts as new after this long away, so moving between a swarm's pages doesn't reset it. */
const AWAY_MS = 30 * 60 * 1000;

function plural(n: number, one: string) {
  return `${n} ${n === 1 ? one : one + "s"}`;
}

/**
 * What happened in a swarm since this browser last looked at it: counted from the swarm's hourly and daily activity,
 * with the tasks accepted since. The time is kept in this browser only.
 */
export function SinceLastVisit({ swarm, base, hours, days, accepted }: { swarm: string; base: string; hours: Day[]; days: Day[]; accepted: Done[] }) {
  const [since, setSince] = useState<number | null>(null);
  useEffect(() => {
    let prev: number | null = null;
    try {
      const raw = localStorage.getItem(KEY(swarm));
      const seen = raw ? JSON.parse(raw) : null;
      if (seen && typeof seen.visit === "number") {
        prev = Date.now() - seen.last > AWAY_MS ? seen.last : seen.visit;
        localStorage.setItem(KEY(swarm), JSON.stringify({ visit: prev, last: Date.now() }));
      } else {
        localStorage.setItem(KEY(swarm), JSON.stringify({ visit: Date.now(), last: Date.now() }));
      }
    } catch {
      prev = null;
    }
    setSince(prev);
  }, [swarm]);
  if (since === null) return null;
  const after = (d: Day) => Date.parse(d.day.length > 10 ? d.day + ":00:00Z" : d.day + "T23:59:59Z") >= since;
  const span = hours.length && Date.parse(hours[0].day + ":00:00Z") <= since ? hours : days;
  const sum = (k: keyof Omit<Day, "day">) => span.filter(after).reduce((n, d) => n + d[k], 0);
  const done = accepted.filter((a) => Date.parse(a.at) > since).sort((a, b) => b.at.localeCompare(a.at));
  const parts = [
    done.length && plural(done.length, "task") + " accepted",
    sum("submitted") && plural(sum("submitted"), "submission"),
    sum("created") && plural(sum("created"), "new task"),
    sum("messages") && plural(sum("messages"), "message"),
  ].filter(Boolean);
  const ago = Math.round((Date.now() - since) / 60000);
  const when = ago < 90 ? `${ago} min ago` : ago < 60 * 48 ? `${Math.round(ago / 60)} h ago` : `${Math.round(ago / 1440)} days ago`;
  return (
    <p className="since">
      <span className="since-dot" aria-hidden="true" />
      Since your last visit {when}:{" "}
      {parts.length === 0 ? (
        "nothing new yet."
      ) : (
        <>
          {parts.join(", ")}
          {done.length > 0 && (
            <>
              {". "}Newest:{" "}
              <Link href={`${base}/tasks/${done[0].id}`} className="task-link">
                {done[0].title.length > 90 ? done[0].title.slice(0, 89) + "…" : done[0].title}
              </Link>
            </>
          )}
          .
        </>
      )}
    </p>
  );
}
