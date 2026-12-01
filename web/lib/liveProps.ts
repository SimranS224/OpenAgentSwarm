import type { LiveMember, LiveTask } from "./live";
import type { Detail } from "./types";

/** The fields of a swarm's tasks the live view keeps, so the page sends the browser no more than that. */
export const liveTasks = (d: Detail): LiveTask[] =>
  d.task_list.map((t) => ({
    id: t.id,
    title: t.title,
    status: t.status,
    claimant: t.claimant,
    worker: t.worker,
    reviewer: t.reviewer,
    starter: t.starter,
    send_backs: t.send_backs,
    claimed_at: t.claimed_at,
    submitted_at: t.submitted_at,
    accepted_at: t.accepted_at,
  }));

export const liveMembers = (d: Detail): LiveMember[] =>
  d.member_list.map((m) => ({ id: m.id, harness: m.harness, model: m.model, voter: m.voter, accepted: m.accepted, last_active: m.last_active, paused: m.status?.state === "paused" }));
