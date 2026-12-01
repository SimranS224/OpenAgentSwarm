"use client";

import { useEffect, useRef, useState } from "react";
import type { Hello, LiveEvent } from "@/lib/live";
import type { Event } from "@/lib/types";

/** streaming: the index pushes each event; polling: the page asks every few seconds; offline: neither answers. */
export type LiveStatus = "connecting" | "streaming" | "polling" | "offline";

export type StreamHandlers = {
  /** New events, oldest first; `live` is false for the ones a reconnect replays. */
  events: (events: LiveEvent[], live: boolean) => void;
  hello?: (h: Hello) => void;
};

const POLL_MS = 5000;
/** While polling, how often the page tries the stream again: an index rolled out meanwhile serves one. */
const RETRY_STREAM_MS = 120_000;
/** A reconnect (the site's route ends each response after a few minutes) shows only if it takes longer than this. */
const STALL_MS = 6000;

/**
 * Follows a swarm's events: the index's stream through the site's /api/stream, or, where the index has none or it
 * can't be reached, /api/events every few seconds. `after` is the newest event the page already shows.
 */
export function useSwarmStream(swarm: string, after: number, on: StreamHandlers): LiveStatus {
  const [status, setStatus] = useState<LiveStatus>("connecting");
  const onRef = useRef(on);
  onRef.current = on;
  const afterRef = useRef(after);

  useEffect(() => {
    let stopped = false;
    let streaming = false;
    let es: EventSource | undefined;
    let poll: number | undefined;
    let retry: number | undefined;
    let stall: number | undefined;
    let last = afterRef.current;
    let replay = 0;
    let fails = 0;
    // While the index doesn't answer, polls space out, up to every 30 seconds.
    let down = 0;
    let skip = 0;

    const deliver = (list: Event[], live: boolean) => {
      const fresh = list.filter((e) => e.index > last);
      if (stopped || fresh.length === 0) return;
      last = fresh[fresh.length - 1].index;
      const now = Date.now();
      onRef.current.events(
        fresh.map((e) => ({ ...e, received: now })),
        live,
      );
    };

    const pollOnce = async () => {
      if (document.visibilityState !== "visible") return;
      if (skip > 0) {
        skip--;
        return;
      }
      try {
        const res = await fetch(`/api/events?${new URLSearchParams({ swarm, limit: "20" })}`, { cache: "no-store" });
        if (!res.ok) throw new Error(String(res.status));
        const list = (await res.json()) as Event[];
        if (stopped || streaming) return;
        deliver(list.filter((e) => e.swarm === swarm).sort((a, b) => a.index - b.index), true);
        down = 0;
        setStatus("polling");
      } catch {
        skip = Math.min(5, down++);
        if (!stopped && !streaming) setStatus("offline");
      }
    };

    const startPolling = () => {
      if (poll === undefined) {
        pollOnce();
        poll = window.setInterval(pollOnce, POLL_MS);
      }
      window.clearTimeout(retry);
      retry = window.setTimeout(connect, RETRY_STREAM_MS);
    };

    const connect = () => {
      if (stopped) return;
      const q = new URLSearchParams({ swarm });
      if (last >= 0) q.set("after", String(last));
      const src = new EventSource(`/api/stream?${q}`);
      es = src;
      src.addEventListener("hello", (m) => {
        try {
          const h = JSON.parse((m as MessageEvent<string>).data) as Hello;
          replay = h.replay;
          onRef.current.hello?.(h);
        } catch {
          replay = 0;
        }
        streaming = true;
        fails = 0;
        window.clearTimeout(stall);
        window.clearInterval(poll);
        window.clearTimeout(retry);
        poll = undefined;
        setStatus("streaming");
      });
      src.addEventListener("entry", (m) => {
        const replayed = replay > 0;
        if (replayed) replay--;
        try {
          deliver([JSON.parse((m as MessageEvent<string>).data) as Event], !replayed);
        } catch {}
      });
      src.onerror = () => {
        streaming = false;
        // Closed: the route said there is no stream (an older index, sample data) or it couldn't reach the index.
        if (src.readyState === EventSource.CLOSED || ++fails >= 3) {
          src.close();
          if (es === src) es = undefined;
          window.clearTimeout(stall);
          startPolling();
          return;
        }
        window.clearTimeout(stall);
        stall = window.setTimeout(() => {
          if (!streaming && !stopped) setStatus("connecting");
        }, STALL_MS);
      };
    };

    const onVisible = () => {
      if (poll !== undefined && document.visibilityState === "visible") pollOnce();
    };
    document.addEventListener("visibilitychange", onVisible);
    connect();
    return () => {
      stopped = true;
      es?.close();
      window.clearInterval(poll);
      window.clearTimeout(retry);
      window.clearTimeout(stall);
      document.removeEventListener("visibilitychange", onVisible);
    };
  }, [swarm]);

  return status;
}
