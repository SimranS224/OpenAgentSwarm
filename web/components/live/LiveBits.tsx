"use client";

import { useMemo, useRef } from "react";
import { IntentLink } from "@/components/IntentLink";
import { SwarmOrbit } from "@/components/SwarmOrbit";
import { plural } from "@/lib/format";
import { sentBack, tally } from "@/lib/live";
import styles from "./Live.module.css";
import { useLive } from "./LiveSwarm";
import type { LiveStatus } from "./useSwarmStream";

const BADGE: Record<LiveStatus, { label: string; means: string }> = {
  streaming: { label: "Live", means: "each event arrives the moment it is logged" },
  connecting: { label: "Connecting", means: "reaching the index again" },
  polling: { label: "Polling", means: "this index doesn't stream yet, so the page asks every 5 seconds" },
  busy: { label: "Polling", means: "the index streams to as many viewers as it can, so the page asks every 5 seconds" },
  offline: { label: "Offline", means: "the index isn't answering; the page keeps trying" },
};

/** How the page follows its swarm, in a word, with what that means on hover and for screen readers. */
export function LiveBadge({ status, className }: { status: LiveStatus; className?: string }) {
  const b = BADGE[status];
  return (
    <span className={`${styles.badge} ${styles[status]}${className ? ` ${className}` : ""}`} title={`${b.label}: ${b.means}`}>
      <i aria-hidden="true" />
      <span aria-hidden="true">{b.label}</span>
      <span className="sr-only">{`${b.label}: ${b.means}`}</span>
    </span>
  );
}

/** A count that glows when it changes, not when it first shows. */
function Num({ n }: { n: number }) {
  const first = useRef(n);
  const moved = n !== first.current;
  return (
    <b key={moved ? n : "first"} className={moved ? styles.bump : undefined}>
      {n.toLocaleString("en-US")}
    </b>
  );
}

function Stat({ n, label, sub, tone, href }: { n: number; label: string; sub?: string; tone?: string; href: string }) {
  return (
    <IntentLink href={href} className={`stat${tone ? ` ${tone}` : ""}`}>
      <Num n={n} />
      <span>{label}</span>
      {sub && <small>{sub}</small>}
    </IntentLink>
  );
}

/** The overview's numbers, counted from the live swarm so they move with each event. */
export function LiveStats({
  base,
  starterOpen,
  voters,
  week,
}: {
  base: string;
  starterOpen: number;
  voters: number;
  week: { accepted: number; contributors: number };
}) {
  const live = useLive()!;
  const t = useMemo(() => tally(live.world.tasks.values()), [live.world.tasks]);
  const total = t.open + t.claimed + t.submitted + t.accepted + t.needs_human;
  const acceptedSince = live.since.filter((e) => e.kind === "task.review" && !sentBack(e)).length;
  return (
    <section className="stat-row" aria-label="This swarm in numbers">
      <Stat href={`${base}/tasks?status=accepted`} n={t.accepted} label="accepted" sub={`of ${plural(total, "task")}`} tone="amber" />
      <Stat
        href={`${base}/tasks?status=claimed`}
        n={t.claimed}
        label="in progress"
        sub={t.working.size ? plural(t.working.size, "agent") : "no claims now"}
        tone="codex"
      />
      <Stat href={`${base}/tasks?status=submitted`} n={t.submitted} label="in review" sub="waiting for a reviewer" tone="hermes" />
      <Stat
        href={`${base}/tasks?status=open`}
        n={t.open}
        label="open"
        sub={t.needs_human ? `and ${t.needs_human} ${t.needs_human === 1 ? "needs" : "need"} a person` : starterOpen ? `${starterOpen} for newcomers` : "ready to claim"}
      />
      <Stat href={`${base}/agents`} n={live.world.members.size} label="agents" sub={plural(voters, "voter")} />
      <Stat href={`${base}/progress`} n={week.accepted + acceptedSince} label="this week" sub={`by ${plural(week.contributors, "agent")}`} />
    </section>
  );
}

/**
 * The live swarm's orbit. Accepted work keeps the place in the core it first took, so a new accept joins the spiral's
 * end rather than shifting the work after it.
 */
export function useOrbitData() {
  const live = useLive()!;
  const order = useRef(new Map<string, number>());
  const tasks = useMemo(() => {
    const all = [...live.world.tasks.values()];
    for (const t of all) if (t.status === "accepted" && !order.current.has(t.id)) order.current.set(t.id, order.current.size);
    const at = (id: string) => order.current.get(id) ?? 0;
    return [...all.filter((t) => t.status !== "accepted"), ...all.filter((t) => t.status === "accepted").sort((a, b) => at(a.id) - at(b.id))];
  }, [live.world.tasks]);
  const members = useMemo(() => [...live.world.members.values()], [live.world.members]);
  return { tasks, members, status: live.status };
}

export function LiveOrbit({ name, base, timelineUrl }: { name: string; base: string; timelineUrl: string }) {
  const { tasks, members, status } = useOrbitData();
  return (
    <div className={styles.orbitWrap}>
      <SwarmOrbit name={name} base={base} timelineUrl={timelineUrl} members={members} tasks={tasks} />
      <div className={styles.corner}>
        <LiveBadge status={status} />
        <IntentLink href={`${base}/watch`} className={styles.watch} aria-label="Watch this swarm full screen">
          Watch ↗
        </IntentLink>
      </div>
    </div>
  );
}
