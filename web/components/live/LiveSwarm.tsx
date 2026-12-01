"use client";

import { useRouter } from "next/navigation";
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";
import { apply, keyOf, worldOf, type Hello, type LiveEvent, type LiveMember, type LiveTask, type World } from "@/lib/live";
import type { Event } from "@/lib/types";
import { useSwarmStream, type LiveStatus } from "./useSwarmStream";

/** A batch of events as it arrived, with the swarm as it stood just before it, which a play-by-play words them against. */
export type Arrival = { events: LiveEvent[]; before: World; live: boolean };

type Live = {
  status: LiveStatus;
  /** Every event the page knows, newest first. */
  events: LiveEvent[];
  /** The events of the latest arrival, by key. */
  fresh: Set<string>;
  /** The swarm as the page's last read of the index had it, with every event since applied. */
  world: World;
  /** The events since that read, oldest first. */
  since: LiveEvent[];
  /** Calls f with each arrival from now on; returns how to stop. */
  listen: (f: (a: Arrival) => void) => () => void;
};

const LiveContext = createContext<Live | null>(null);

/** The live swarm around a component, or null outside one: a component then reads the index on its own. */
export const useLive = () => useContext(LiveContext);

const KEEP = 500;
const SHOWN = 80;
/** How soon after new events the page reads the index again, so what it doesn't stream (leases, counts) catches up. */
const REFRESH_AFTER_MS = 2500;
/** A refresh can come back from a cache older than the stream: try again a few times, further apart each. */
const REFRESH_TRIES = 5;

/**
 * A swarm's page, live: it follows the swarm's events and applies each to the snapshot the server rendered, so counts,
 * the orbit and the feed change the moment something happens, and reads the index again soon after to catch up.
 */
export function LiveSwarm({
  swarm,
  entries,
  initial,
  tasks,
  members,
  children,
}: {
  swarm: string;
  /** How many entries of the log the snapshot reflects: events from this index on aren't in it. */
  entries: number;
  initial: Event[];
  tasks: LiveTask[];
  members: LiveMember[];
  children: React.ReactNode;
}) {
  const router = useRouter();
  const [got, setGot] = useState<LiveEvent[]>([]);
  const [fresh, setFresh] = useState<Set<string>>(() => new Set());

  const [mountedAt] = useState(() => Date.now());
  // The page's events and its snapshot are separate reads of the index, either the newer: an event the snapshot
  // lacks counts whether the stream brought it or the page did.
  const all = useMemo(() => {
    const byIndex = new Map<number, LiveEvent>();
    for (const e of got) byIndex.set(e.index, e);
    // The index's own copy wins: it carries the time of the tick that followed the event.
    for (const e of initial) byIndex.set(e.index, { ...e, received: byIndex.get(e.index)?.received ?? mountedAt });
    return [...byIndex.values()].sort((a, b) => a.index - b.index);
  }, [got, initial, mountedAt]);
  const snapshot = useMemo(() => worldOf(tasks, members), [tasks, members]);
  const since = useMemo(() => all.filter((e) => e.index >= entries), [all, entries]);
  const world = useMemo(() => since.reduce(apply, snapshot), [since, snapshot]);
  const worldRef = useRef(world);
  worldRef.current = world;
  const entriesRef = useRef(entries);
  entriesRef.current = entries;

  const listeners = useRef(new Set<(a: Arrival) => void>());
  const listen = useCallback((f: (a: Arrival) => void) => {
    listeners.current.add(f);
    return () => {
      listeners.current.delete(f);
    };
  }, []);

  const timer = useRef<number | undefined>(undefined);
  const tries = useRef(0);
  const refreshIn = useCallback(
    (ms: number) => {
      if (timer.current !== undefined) return;
      timer.current = window.setTimeout(() => {
        timer.current = undefined;
        if (document.visibilityState === "visible") router.refresh();
      }, ms);
    },
    [router],
  );
  useEffect(() => () => window.clearTimeout(timer.current), []);

  // Each new snapshot that still lacks streamed events is followed by another read, a few times.
  useEffect(() => {
    if (since.length === 0) {
      tries.current = 0;
      return;
    }
    if (tries.current < REFRESH_TRIES) refreshIn(REFRESH_AFTER_MS * 2 ** tries.current++);
  }, [entries, since.length, refreshIn]);

  const onEvents = useCallback(
    (list: LiveEvent[], live: boolean) => {
      const before = worldRef.current;
      worldRef.current = list.filter((e) => e.index >= entriesRef.current).reduce(apply, before);
      setGot((g) => [...[...list].reverse(), ...g].slice(0, KEEP));
      setFresh(new Set(list.map(keyOf)));
      for (const f of listeners.current) f({ events: list, before, live });
      refreshIn(REFRESH_AFTER_MS);
    },
    [refreshIn],
  );
  // More was missed than a stream replays: only a fresh read has it all.
  const onHello = useCallback(
    (h: Hello) => {
      if (h.gap) refreshIn(1200);
    },
    [refreshIn],
  );

  const after = useMemo(() => initial.reduce((n, e) => Math.max(n, e.index), -1), [initial]);
  const status = useSwarmStream(swarm, after, { events: onEvents, hello: onHello });

  const events = useMemo(() => all.slice(-SHOWN).reverse(), [all]);

  const value = useMemo<Live>(() => ({ status, events, fresh, world, since, listen }), [status, events, fresh, world, since, listen]);
  return <LiveContext.Provider value={value}>{children}</LiveContext.Provider>;
}
