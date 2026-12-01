"use client";

import { useEffect } from "react";
import { useSwarmStream, type LiveStatus } from "@/components/live/useSwarmStream";
import type { LiveEvent } from "@/lib/live";

/** The swarm's stream, mounted only while the page watches, reporting what it hears to the flow. */
export function Watch({ swarm, onEvents, onStatus }: { swarm: string; onEvents: (e: LiveEvent[]) => void; onStatus: (s: LiveStatus) => void }) {
  const status = useSwarmStream(swarm, -1, { events: onEvents });
  useEffect(() => onStatus(status), [status, onStatus]);
  return null;
}
