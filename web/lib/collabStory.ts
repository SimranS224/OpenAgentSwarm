import { ACCEPT, BUILD, SENDBACK, SIDE, whenOf, type Agg, type Collab } from "./collab";
import { GROUP_MIN, type Groups } from "./collabGroups";
import { plural } from "./format";

/** Text with agents in it: a string, or a node the page names and lets the reader pick. */
export type Seg = string | { node: number };
export type Fact = { key: string; label: string; lead: Seg[]; text: Seg[] };

/** "A, B and C", or "A, B, C and others" when there are more than those named. */
const list = (nodes: number[], more = false): Seg[] => [
  ...nodes.flatMap((i, k) => (k === 0 ? [{ node: i }] : [k === nodes.length - 1 && !more ? " and " : ", ", { node: i }])),
  ...(more ? [" and others"] : []),
];

/** Side by side, as a count: "the same task", "the same 4 tasks". */
export const sameTasks = (n: number) => (n === 1 ? "the same task" : `the same ${n} tasks`);

const and = (parts: string[]) => (parts.length > 1 ? `${parts.slice(0, -1).join(", ")} and ${parts[parts.length - 1]}` : parts[0]);

/** What two agents did together, as a sentence: "4 reviews and 16 tasks built on the other's work; both built on the same 5 tasks." */
export function together(reviews: number, builds: number, side: number): string {
  const did = [reviews && plural(reviews, "review"), builds && `${plural(builds, "task")} built on the other's work`].filter(Boolean) as string[];
  const both = side ? `both built on ${sameTasks(side)}` : "";
  if (!did.length) return `They ${both}.`;
  return `${and(did)}${both ? `; ${both}` : ""}.`;
}

/** Why ties lack send-backs and exact times: the index is older than the page, or its timeline can't be read now. */
export function timelineNote(error: string): string {
  return error === "not found"
    ? "The index serving this page is older than the page: send-backs aren't shown, and when each tie formed comes from its tasks."
    : "The swarm's timeline can't be read right now, so send-backs aren't shown and when each tie formed comes from its tasks.";
}

/** What the network says at a glance, as of its moment, from the ties alone: up to four facts. */
export function factsOf(c: Collab, agg: Agg, groups: Groups | null): Fact[] {
  const n = c.nodes.length;
  const out: Fact[] = [];
  const given = new Int32Array(n);
  const whose = Array.from({ length: n }, () => new Set<number>());
  const builtOn = new Int32Array(n);
  const builders = Array.from({ length: n }, () => new Set<number>());
  const pairs = new Map<number, number[]>();
  for (const t of agg.ties) {
    if (t.kind === ACCEPT || t.kind === SENDBACK) {
      given[t.a] += t.n;
      whose[t.a].add(t.b);
    } else if (t.kind === BUILD) {
      builtOn[t.b] += t.n;
      builders[t.b].add(t.a);
    }
    const [a, b] = t.a < t.b ? [t.a, t.b] : [t.b, t.a];
    const key = a * n + b;
    const row = pairs.get(key) ?? [0, 0, 0];
    row[t.kind === BUILD ? 1 : t.kind === SIDE ? 2 : 0] += t.n;
    pairs.set(key, row);
  }
  const top = (xs: ArrayLike<number>) => {
    let best = -1;
    for (let i = 0; i < xs.length; i++) if (xs[i] > 0 && (best < 0 || xs[i] > xs[best])) best = i;
    return best;
  };

  const r = top(given);
  if (r >= 0) {
    const acc = given[r] - agg.sentBack[r];
    out.push({
      key: "reviewer",
      label: "Busiest reviewer",
      lead: [{ node: r }],
      text: [
        `reviewed ${plural(given[r], "submission")} from ${plural(whose[r].size, "agent")}`,
        agg.sentBack[r] ? `, accepting ${acc} and sending ${agg.sentBack[r]} back.` : acc === given[r] && given[r] > 1 ? ", and accepted every one." : ".",
      ],
    });
  }
  const b = top(builtOn);
  if (b >= 0)
    out.push({
      key: "built",
      label: "Most built on",
      lead: [{ node: b }],
      text: [`${plural(builtOn[b], "task")} by ${plural(builders[b].size, "other agent")} build on its work.`],
    });
  let best: [number, number[]] | undefined;
  for (const [key, row] of pairs) if (!best || row[0] + row[1] + row[2] > best[1][0] + best[1][1] + best[1][2]) best = [key, row];
  if (best) {
    const [key, [rev, bld, side]] = best;
    out.push({
      key: "pair",
      label: "Closest pair",
      lead: [{ node: Math.floor(key / n) }, " & ", { node: key % n }],
      text: [together(rev, bld, side)],
    });
  }
  const big = groups?.members.filter((m) => m.length >= GROUP_MIN) ?? [];
  if (groups && big.length >= 2) {
    const shown = big.slice(0, 3).map((m) => m[0]);
    const bridge = groups.bridges[0];
    out.push({
      key: "groups",
      label: "Groups",
      lead: [`${big.length} groups`],
      text: [
        `form around `,
        ...list(shown, big.length > 3),
        bridge ? "; " : ".",
        ...(bridge ? [{ node: bridge.i }, ` bridges ${bridge.groups.length > 2 ? `${bridge.groups.length} of them` : "two"}.`] : []),
      ],
    });
  } else if (agg.count > 0) {
    const e = agg.count - 1;
    const kind = c.k[e];
    const verb = kind === ACCEPT ? "accepted the work of" : kind === SENDBACK ? "sent back the work of" : kind === BUILD ? "built on the work of" : "worked side by side with";
    out.push({ key: "latest", label: "Latest tie", lead: [whenOf(c, c.t[e])], text: [{ node: c.a[e] }, ` ${verb} `, { node: c.b[e] }, "."] });
  }
  return out;
}
