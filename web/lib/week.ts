import "server-only";
import { getSwarm, getSwarms } from "./api";
import { loadDays } from "./dayRead";
import { acts, DAY_MS, keyOf, topDays, type Counts, type DayFacts, type Headline } from "./days";
import { indexHealth } from "./settled";
import { standingOf, type Standing } from "./standing";
import type { Read } from "./types";

export type SwarmRef = { id: string; host: string; handle: string; name: string };
export type SwarmWeek = {
  swarm: SwarmRef;
  /** Each of the seven days' counts, zero before the swarm began. */
  daily: Counts[];
  accepted: number;
  submitted: number;
  messages: number;
  steps: number;
  agents: number;
  /** The members whose work was accepted, and the members who joined. */
  workers: number;
  joins: number;
  best?: DayFacts;
};
export type Moment = { swarm: SwarmRef; key: string; today: boolean; headline: Headline };
/** `unread` swarms failed to read just now; `untold` ones the index gives no timeline for, as an older index doesn't. */
export type Week = { keys: string[]; swarms: SwarmWeek[]; moments: Moment[]; unread: number; untold: number };

/** The most swarms the week reads, the most recently active first. */
const MAX_SWARMS = 24;
const MOMENTS = 8;
/** Headlines that only count what happened, which every busy day has, or tell one arrival: a moment is a named event. */
const PLAIN = new Set(["accepted", "submitted", "sent-back", "created", "claimed", "talk", "quiet", "busiest-hour", "posted", "join"]);
/** A founding is a moment once work came of it. */
const moment = (h: Headline) => !PLAIN.has(h.kind) && !(h.kind === "start" && h.score < 60);

/** Whether a sentence names only what a page across swarms shows: established members, and tasks they created. */
const shownAcross = (h: Headline, s: Standing) =>
  h.parts.every((p) => typeof p === "string" || ("who" in p ? s.known.has(p.who) : "task" in p ? s.tasks.has(p.task) : true));

const zero = (): Counts => ({ created: 0, claimed: 0, submitted: 0, accepted: 0, sentBack: 0, messages: 0, agents: 0, steps: 0 });

/** Whether a swarm did anything in the week: a member's arrival counts, as its founding does. */
export const busy = (x: SwarmWeek) => x.accepted + x.steps + x.messages + x.joins > 0;

/**
 * The seven days to now across the followed swarms: each one's numbers and biggest day, and the biggest moments of all.
 * An index still loading the swarms it follows, or one none of whose swarms could be read, gives no week, so a page
 * keeps its last rather than show the swarms it couldn't read as a quiet week. On a ready index, a swarm that fails to
 * read (its host down, say) is left out and counted (`unread`).
 */
export async function weekOf(now = Date.now()): Promise<Read<Week>> {
  const list = await getSwarms();
  if (!list.ok) return list;
  const keys = Array.from({ length: 7 }, (_, i) => keyOf(now - (6 - i) * DAY_MS));
  const followed = list.data
    .filter((x) => x.followed)
    .sort((a, b) => String(b.last_active ?? "").localeCompare(String(a.last_active ?? "")))
    .slice(0, MAX_SWARMS);
  let unread = 0;
  let untold = 0;
  const failed: string[] = [];
  const reads = await Promise.all(
    followed.map(async (x) => {
      const d = await getSwarm(x.host, x.handle);
      if (!d.ok) {
        failed.push(d.error);
        return "unread";
      }
      const days = await loadDays(d.data, now);
      if (days.ok) return { d: d.data, days: days.data };
      if (days.error === "not found") return "untold";
      failed.push(days.error);
      return "unread";
    }),
  );
  if (failed.length && (failed.length === followed.length || (failed.includes("not ready") && (await indexHealth()).ready !== true)))
    return { ok: false, error: failed.includes("not ready") ? "not ready" : failed[0] };
  const swarms: SwarmWeek[] = [];
  const moments: (Moment & { score: number })[] = [];
  for (const r of reads) {
    if (r === "unread" || r === "untold") {
      if (r === "unread") unread++;
      else untold++;
      continue;
    }
    const { d, days } = r;
    const swarm = { id: d.id, host: d.host, handle: d.handle, name: d.name };
    const standing = standingOf(d);
    const best = topDays(days, keys, 1)[0];
    const told = best && [best.headline, ...best.also].find((h) => shownAcross(h, standing));
    const facts = keys.map((k) => days.byKey.get(k));
    const daily = facts.map((f) => f?.counts ?? zero());
    const sum = (k: keyof Counts) => daily.reduce((n, c) => n + c[k], 0);
    const agents = new Set(facts.flatMap((f) => (f?.agents ?? []).filter((a) => acts(a) > 0).map((a) => a.id)));
    const workers = new Set(facts.flatMap((f) => (f?.accepts ?? []).flatMap((a) => (a.worker ? [a.worker] : []))));
    swarms.push({
      swarm, daily, agents: agents.size, accepted: sum("accepted"), submitted: sum("submitted"), messages: sum("messages"), steps: sum("steps"),
      workers: workers.size, joins: facts.reduce((n, f) => n + (f?.joins.length ?? 0), 0),
      best: best && told ? { ...best, headline: told } : undefined,
    });
    const own: (Moment & { score: number })[] = [];
    for (const f of facts)
      if (f) for (const h of [f.headline, ...f.also]) if (moment(h) && shownAcross(h, standing)) own.push({ swarm, key: f.key, today: f.today, headline: h, score: h.score });
    moments.push(...own.sort((a, b) => b.score - a.score).slice(0, 3));
  }
  swarms.sort((a, b) => b.accepted - a.accepted || b.steps - a.steps || (a.swarm.name < b.swarm.name ? -1 : 1));
  return {
    ok: true,
    data: { keys, swarms, unread, untold, moments: moments.sort((a, b) => b.score - a.score || b.key.localeCompare(a.key)).slice(0, MOMENTS) },
  };
}
