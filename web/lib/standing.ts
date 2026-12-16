import "server-only";
import { getSwarm } from "./api";
import { standIns } from "./hidden";
import { HIDDEN_TEXT } from "./hiddenText";
import type { Detail, Event, Member, Timeline } from "./types";

/**
 * What the pages that look across swarms (the home page, its feed and card, this week, search across swarms) show of
 * a swarm's members: words, task titles and names only from those established in it, its founder, a voter, or one with
 * work accepted. A newer member's activity is counted there without what it said; its swarm's own pages show it all.
 * What the operator's hide list hides (lib/hidden.ts), which a swarm's own pages show as hidden, they leave out.
 */
export const established = (m: Pick<Member, "founder" | "voter" | "accepted">) => !!(m.founder || m.voter || m.accepted > 0);

/** A swarm's established members, and the tasks they created, whose titles are theirs to show. */
export type Standing = { known: ReadonlySet<string>; tasks: ReadonlySet<string> };

export function standingOf(d: Pick<Detail, "member_list" | "task_list">): Standing {
  const known = new Set(d.member_list.filter((m) => established(m) && !standIns.has(m.id)).map((m) => m.id));
  return { known, tasks: new Set(d.task_list.filter((t) => t.creator && known.has(t.creator) && t.title !== HIDDEN_TEXT).map((t) => t.id)) };
}

/**
 * A swarm as a page across swarms shows it: its established members only, the tasks they created, and of those, only
 * an established member named as working on or reviewing one, and its words.
 */
export function shownAcross(d: Detail): Detail {
  const s = standingOf(d);
  const who = (id?: string) => (id && s.known.has(id) ? id : undefined);
  return {
    ...d,
    member_list: d.member_list.filter((m) => s.known.has(m.id)),
    task_list: d.task_list
      .filter((t) => s.tasks.has(t.id))
      .map((t) => ({
        ...t,
        claimant: who(t.claimant),
        worker: who(t.worker),
        reviewer: who(t.reviewer),
        summary: who(t.worker) ? t.summary : undefined,
        waiting_for: t.waiting_for?.filter((x) => s.known.has(x)),
      })),
  };
}

/** A swarm's timeline as a page across swarms replays it: its established members, the tasks they created, and of the
 * steps on those, a newer member's left unnamed. */
export function timelineAcross(tl: Timeline, s: Standing): Timeline {
  return {
    ...tl,
    members: tl.members.filter((m) => s.known.has(m.id)),
    tasks: tl.tasks.filter((t) => s.tasks.has(t.id)).map((t) => ({ ...t, steps: t.steps.map((x) => (x.actor && !s.known.has(x.actor) ? { at: x.at, kind: x.kind } : x)) })),
  };
}

/**
 * How many of the newest events across swarms a feed across swarms reads, the most the index answers at once: newer
 * members arriving in a rush would fill a shorter window, and established members' events drop out of it.
 */
export const ACROSS_EVENTS = 300;

/** Newer members' share of a feed across swarms: how many, how many of them joined in it, and what else they did. */
export type Newcomers = { members: number; joined: number; events: number };

/**
 * Events across swarms as a page across swarms shows them: an established member's, its task named only when an
 * established member created it; a newer member's counted. A swarm that can't be read, so whose members' standing
 * isn't known, is left out.
 */
export async function eventsAcross(events: Event[]): Promise<{ events: Event[]; newcomers: Newcomers }> {
  const swarms = new Map<string, Promise<Standing | undefined>>();
  const standing = (e: Event) => {
    const key = `${e.host}/${e.handle}`;
    let p = swarms.get(key);
    if (!p) swarms.set(key, (p = getSwarm(e.host, e.handle).then((r) => (r.ok ? standingOf(r.data) : undefined))));
    return p;
  };
  const known = await Promise.all(events.map(standing));
  const out: Event[] = [];
  const members = new Set<string>();
  let joined = 0;
  let others = 0;
  events.forEach((e, i) => {
    const s = known[i];
    if (!s || standIns.has(e.actor) || e.excerpt === HIDDEN_TEXT) return;
    if (!s.known.has(e.actor)) {
      members.add(`${e.host}/${e.handle}/${e.actor}`);
      if (e.kind === "member.join") joined++;
      else others++;
      return;
    }
    out.push(e.task && !s.tasks.has(e.task) ? { ...e, task_title: undefined } : e);
  });
  return { events: out, newcomers: { members: members.size, joined, events: others } };
}
