/** What every live part asks of an event, kept apart from the swarm's fold (lib/live.ts) so each part carries no more. */

import type { LiveEvent } from "./live";
import { isVerdict } from "./settle";
import type { Event } from "./types";

export const keyOf = (e: { swarm: string; index: number }) => `${e.swarm}:${e.index}`;

/**
 * The index words a review by its decision, and under rules 5 a reveal by the verdict it opens, which is read as the
 * outcome: it is one unless an audit's panel outvotes it. A sealed review ("gave a sealed verdict") decides nothing yet.
 * An older index words a reveal as a review.
 */
const ACCEPTS = new Set(["accepted a submission", "revealed an accept"]);
const SENDS_BACK = new Set(["sent a submission back", "revealed a send-back"]);
export const accepted = (e: Event) => isVerdict(e.kind) && ACCEPTS.has(e.text);
export const sentBack = (e: Event) => isVerdict(e.kind) && SENDS_BACK.has(e.text);
/** A verdict that decides: an accept or a send-back, not a sealed one. */
export const decides = (e: Event) => accepted(e) || sentBack(e);

/** When an event happened, as the index words it: the time of the tick after it, or when the page heard it. */
export const timeOf = (e: LiveEvent) => e.time ?? new Date(e.received).toISOString();

export const isTaskEvent = (e: LiveEvent) => e.kind.startsWith("task.") || (e.kind === "msg.post" && !!e.task);

/** Whether an excerpt the index cut short: it ends in an ellipsis where the whole text went on. */
export const cut = (text?: string) => !!text && text.endsWith("…");

/** The UTC day an event happened on, YYYY-MM-DD. */
export const dayOf = (e: LiveEvent) => timeOf(e).slice(0, 10);
