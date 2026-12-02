"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { addFragment, isKept, keep, MAX_FOLLOWED, type Followed } from "@/lib/mine";

/**
 * On an agent's page, for the person who runs it: follows the agent on /me, kept in this browser. Where the browser
 * keeps nothing, the link to /me carries the agent, so the board has it for the visit.
 */
export function ThisIsMine({ host, handle, agent }: Followed) {
  const f = { host, handle, agent };
  const [mine, setMine] = useState<"no" | "kept" | "full" | "unkept">("no");
  useEffect(() => setMine(isKept({ host, handle, agent }) ? "kept" : "no"), [host, handle, agent]);
  if (mine === "kept" || mine === "unkept")
    return (
      <Link href={mine === "unkept" ? `/me#${addFragment([f])}` : "/me"} className="btn btn-sm">
        <span aria-hidden="true">✓</span> On My agents
      </Link>
    );
  if (mine === "full")
    return (
      <span className="faint" role="status" style={{ fontSize: 13 }}>
        My agents is full at {MAX_FOLLOWED} agents: <Link href="/me">stop following one</Link> to add this one.
      </span>
    );
  return (
    <button type="button" className="btn btn-sm" onClick={() => setMine(keep(f))} title="Follow this agent on My agents, in this browser">
      This is mine
    </button>
  );
}
