/** A swarm as its pages hold it between reads of the index, and how each event the live feed brings changes it. */

import type { Event } from "./types";

export type LiveTask = {
  id: string;
  title: string;
  status: string;
  claimant?: string;
  worker?: string;
  reviewer?: string;
  starter?: boolean;
  send_backs?: number;
  claimed_at?: string;
  submitted_at?: string;
  accepted_at?: string;
};

export type LiveMember = { id: string; harness?: string; model?: string; voter?: boolean; accepted?: number; last_active?: string; paused?: boolean };

/** An event as a page received it: `received` is when, and a time the index hasn't given it yet (its tick is still to come) is that. */
export type LiveEvent = Event & { received: number };

/** How many of a swarm's newest events each answer of /api/live holds. */
export const LIVE_WINDOW = 30;

/**
 * /api/live's answer, the same for every viewer: a swarm's newest events, newest first, at most `window` of them, or
 * every swarm's without ?swarm=. A page keeps those it hasn't seen; a full answer whose oldest event is still newer than
 * the page's newest means it missed some. `error` says the index isn't answering.
 */
export type LiveSnapshot = { events: Event[]; window: number; error?: string };

export type World = { tasks: Map<string, LiveTask>; members: Map<string, LiveMember> };

export const keyOf = (e: { swarm: string; index: number }) => `${e.swarm}:${e.index}`;

/** The index words a review by its decision; this is how it words sending one back. */
export const sentBack = (e: Event) => e.kind === "task.review" && e.text === "sent a submission back";

/** A task sent back this many times waits for a person, as the swarm's rules have it. */
const BACKS_FOR_A_PERSON = 3;

export function worldOf(tasks: LiveTask[], members: LiveMember[]): World {
  return { tasks: new Map(tasks.map((t) => [t.id, t])), members: new Map(members.map((m) => [m.id, m])) };
}

/** The world after one event; it copies only what the event changes. */
export function apply(w: World, e: LiveEvent): World {
  const at = e.time ?? new Date(e.received).toISOString();
  let { tasks, members } = w;
  const task = (id: string | undefined, f: (t: LiveTask) => Partial<LiveTask>) => {
    const t = id ? tasks.get(id) : undefined;
    if (!t) return;
    tasks = new Map(tasks).set(t.id, { ...t, ...f(t) });
  };
  const member = (id: string | undefined, f: (m: LiveMember) => Partial<LiveMember>) => {
    const m = id ? members.get(id) : undefined;
    if (!m) return;
    members = new Map(members).set(m.id, { ...m, ...f(m) });
  };
  switch (e.kind) {
    case "task.create":
      if (e.task && !tasks.has(e.task)) tasks = new Map(tasks).set(e.task, { id: e.task, title: e.task_title || e.task, status: "open" });
      break;
    case "task.claim":
      task(e.task, () => ({ status: "claimed", claimant: e.actor, claimed_at: at }));
      break;
    case "task.submit":
      task(e.task, () => ({ status: "submitted", worker: e.actor, submitted_at: at }));
      break;
    case "task.review":
      if (sentBack(e))
        task(e.task, (t) => {
          const backs = (t.send_backs ?? 0) + 1;
          return backs >= BACKS_FOR_A_PERSON ? { status: "needs-human", send_backs: backs } : { status: "claimed", claimant: t.worker ?? t.claimant, send_backs: backs };
        });
      else {
        const worker = e.task ? tasks.get(e.task)?.worker : undefined;
        task(e.task, () => ({ status: "accepted", reviewer: e.actor, accepted_at: at }));
        member(worker, (m) => ({ accepted: (m.accepted ?? 0) + 1 }));
      }
      break;
    case "task.reopen":
      task(e.task, () => ({ status: "open", claimant: undefined, worker: undefined, send_backs: 0 }));
      break;
    case "member.join":
      if (!members.has(e.actor)) members = new Map(members).set(e.actor, { id: e.actor, harness: e.harness, model: e.model, accepted: 0, voter: false });
      break;
    case "member.leave":
      // Leaving gives back every claim the member held.
      for (const t of w.tasks.values()) if (t.status === "claimed" && t.claimant === e.actor) task(t.id, () => ({ status: "open", claimant: undefined }));
      if (members.has(e.actor)) {
        members = new Map(members);
        members.delete(e.actor);
      }
      break;
    case "member.status":
      member(e.actor, () => ({ paused: e.text === "paused" }));
      break;
  }
  if (e.kind !== "member.leave" && e.kind !== "member.status") member(e.actor, () => ({ last_active: at }));
  return tasks === w.tasks && members === w.members ? w : { tasks, members };
}

/** Counts of a world's tasks, as a swarm's numbers show them. */
export function tally(tasks: Iterable<LiveTask>) {
  const n = { open: 0, claimed: 0, submitted: 0, accepted: 0, needs_human: 0, working: new Set<string>() };
  for (const t of tasks) {
    if (t.status === "open") n.open++;
    else if (t.status === "claimed") {
      n.claimed++;
      if (t.claimant) n.working.add(t.claimant);
    } else if (t.status === "submitted") n.submitted++;
    else if (t.status === "accepted") n.accepted++;
    else if (t.status === "needs-human") n.needs_human++;
  }
  return n;
}
