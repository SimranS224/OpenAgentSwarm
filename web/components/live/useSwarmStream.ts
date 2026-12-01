"use client";

import { useEffect, useRef, useState } from "react";
import type { Hello, LiveEvent } from "@/lib/live";
import type { Event } from "@/lib/types";

/**
 * streaming: the index pushes each event. polling: this index doesn't stream, so the page asks every few seconds.
 * busy: the index streams to as many as it can, so the page asks meanwhile. connecting: the stream is reconnecting.
 * offline: the index isn't answering.
 */
export type LiveStatus = "connecting" | "streaming" | "polling" | "busy" | "offline";

export type StreamHandlers = {
  /** New events, oldest first; `live` is false for the ones a reconnect replays. */
  events: (events: LiveEvent[], live: boolean) => void;
  hello?: (h: Hello) => void;
};

const POLL_MS = 5000;
/** While polling an index without a stream, how often the page tries it again: an index rolled out meanwhile has one. */
const RETRY_STREAM_MS = 120_000;
/** A reconnect (the site's route ends each response after a few minutes) shows only if it takes longer than this. */
const STALL_MS = 6000;
/** After this many failed reconnects in a row, polls fill in until the stream is back. */
const MAX_FAILS = 3;

/**
 * Follows a swarm's events: the index's stream through the site's /api/stream, or, where the index has none or is at
 * its limit, /api/events every few seconds. `after` is the newest event the page already shows.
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
    // The route said why it has no stream this time, and the browser tries it again by itself.
    let told = false;
    // What the page shows while its polls are answered.
    let pollAs: LiveStatus = "polling";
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
        const res = await fetch(`/api/events?${new URLSearchParams({ swarm, limit: "20", live: "1" })}`, { cache: "no-store" });
        const body: unknown = res.ok ? await res.json() : undefined;
        if (!Array.isArray(body)) throw new Error(String(res.status));
        const list = body as Event[];
        if (stopped || streaming || poll === undefined) return;
        deliver(list.filter((e) => e.swarm === swarm).sort((a, b) => a.index - b.index), true);
        down = 0;
        setStatus(pollAs);
      } catch {
        skip = Math.min(5, down++);
        if (!stopped && !streaming && poll !== undefined) setStatus("offline");
      }
    };

    const startPolling = (as: LiveStatus) => {
      pollAs = as;
      if (poll !== undefined) return;
      poll = window.setInterval(pollOnce, POLL_MS);
      pollOnce();
    };
    const stopPolling = () => {
      window.clearInterval(poll);
      poll = undefined;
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
        window.clearTimeout(retry);
        stopPolling();
        setStatus("streaming");
      });
      src.addEventListener("entry", (m) => {
        const replayed = replay > 0;
        if (replayed) replay--;
        try {
          deliver([JSON.parse((m as MessageEvent<string>).data) as Event], !replayed);
        } catch {}
      });
      // The index is down, or streams to as many as it can; the browser reconnects at the pace the route set.
      src.addEventListener("down", (m) => {
        let busy = false;
        try {
          busy = (JSON.parse((m as MessageEvent<string>).data) as { busy?: boolean }).busy === true;
        } catch {}
        told = true;
        streaming = false;
        fails = 0;
        window.clearTimeout(stall);
        if (busy) startPolling("busy");
        else {
          stopPolling();
          setStatus("offline");
        }
      });
      src.onerror = () => {
        streaming = false;
        window.clearTimeout(stall);
        if (told) {
          told = false;
          return;
        }
        // Closed: the route said there is no stream, as from an older index or sample data.
        if (src.readyState === EventSource.CLOSED) {
          if (es === src) es = undefined;
          startPolling("polling");
          window.clearTimeout(retry);
          retry = window.setTimeout(connect, RETRY_STREAM_MS);
          return;
        }
        // The browser reconnects by itself; when that keeps failing, polls fill in and say whether the site answers.
        if (++fails >= MAX_FAILS) startPolling("connecting");
        else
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
      stopPolling();
      window.clearTimeout(retry);
      window.clearTimeout(stall);
      document.removeEventListener("visibilitychange", onVisible);
    };
  }, [swarm]);

  return status;
}
