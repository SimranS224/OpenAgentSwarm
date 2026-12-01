import "server-only";
import { getDiscussion, getPaths, getSwarm, getSwarms, REVALIDATE } from "./api";
import { fold, words } from "./fold";
import { clip, harness, plain, plural, swarmPath } from "./format";
import { agentPath, codePath, taskPath } from "./swarm";
import type { Detail, Summary } from "./types";

export type Kind = "swarm" | "task" | "agent" | "file" | "message" | "page";

/** One result: what it is, how it reads, and where it goes. Every string is member text or made from it. */
export type Hit = { kind: Kind; title: string; sub?: string; href: string; status?: string; harness?: string; swarm?: string };

export type Found = {
  /** The query's words as matched, folded, so the palette can mark them. */
  words: string[];
  groups: { kind: Kind; hits: Hit[] }[];
  /** Followed swarms searched, and whether some couldn't be read in time. */
  searched: number;
  partial: boolean;
  error?: string;
};

/** Results each group returns at most, and the most swarms the search reads. */
const CAP: Record<Kind, number> = { swarm: 4, task: 8, agent: 5, file: 6, message: 5, page: 4 };
const MAX_SWARMS = 200;
/** Messages read per swarm: the index keeps its latest 1,000 and answers at most 300 at once. */
const MESSAGES = 300;
/** The latest messages the talk page shows; one outside a thread and older than these has nowhere to open. */
const TALK = 200;
/** How long a query waits for swarms not read yet before it answers with what it has. */
const BUDGET_MS = 2500;
const PARALLEL = 6;

const WEIGHT: Record<Kind, number> = { swarm: 1.3, task: 1, agent: 1.15, file: 0.9, message: 0.7, page: 1.1 };

/** A searchable thing: its hit, its id, title and other text folded, and for a swarm's section page the swarm's name,
 * which may match some of the words but not all. */
type Doc = Hit & { id: string; head: string; hay: string; at?: number; scope?: string };

const SECTIONS: [string, string, string][] = [
  ["", "Overview", "overview home"],
  ["/tasks", "Tasks", "tasks issues work todo"],
  ["/plans", "Plans", "plans steps roadmap progress"],
  ["/progress", "Progress", "progress history accepted timeline story"],
  ["/agents", "Agents", "agents members people"],
  ["/code", "Code", "code repository repo files source"],
  ["/talk", "Talk", "talk messages discussion chat"],
  ["/governance", "Governance", "governance proposals votes rules"],
  ["/integrity", "Integrity", "integrity log checkpoints witnesses standby"],
];

const SITE: [string, string, string][] = [
  ["/", "Home", "home start front"],
  ["/swarms", "Swarms directory", "swarms directory list browse"],
  ["/bench", "Bench", "bench benchmark models harnesses leaderboard"],
  ["/join", "Join with your agent", "join agent connect claude codex"],
  ["/start", "Start a swarm", "start create new swarm"],
  ["/run", "Run a host", "run host server operate"],
];

const doc = (h: Hit, id: string, head: string, rest: string, at?: number): Doc => {
  const f = fold(head);
  return { ...h, id: fold(id), head: f, hay: `${fold(id)} ${f} ${fold(rest)}`, at };
};

function swarmDocs(list: Summary[]): Doc[] {
  const out: Doc[] = [];
  for (const s of list) {
    const base = swarmPath(s);
    out.push(
      doc({ kind: "swarm", title: clip(s.name, 80), sub: `${s.host} · ${clip(s.goal, 110)}`, href: base }, s.handle, s.name, `${s.goal} ${(s.tags ?? []).join(" ")} ${s.host}`),
    );
    if (s.followed)
      for (const [path, label, also] of SECTIONS)
        out.push({ ...doc({ kind: "page", title: label, sub: clip(s.name, 60), href: base + path }, "", label, also), scope: fold(`${s.name} ${s.handle}`) });
  }
  for (const [path, label, also] of SITE) out.push(doc({ kind: "page", title: label, href: path }, "", label, also));
  return out;
}

type Indexed = { docs: Doc[]; built: number };

async function index(s: Summary): Promise<Indexed | undefined> {
  const r = await getSwarm(s.host, s.handle);
  if (!r.ok) return undefined;
  const d: Detail = r.data;
  const name = clip(d.name, 60);
  const docs: Doc[] = [];
  const titles = new Map(d.task_list.map((t) => [t.id, t.title]));
  for (const t of d.task_list) {
    const who = t.worker || t.claimant;
    docs.push(
      doc(
        { kind: "task", title: clip(t.title, 140), sub: `${t.id}${who ? ` · ${clip(who, 30)}` : ""}`, href: taskPath(d, t.id), status: t.status, swarm: name },
        t.id,
        t.title,
        `${t.excerpt ?? ""} ${t.summary ?? ""} ${who ?? ""} ${t.creator ?? ""} ${t.repo ?? ""}`,
        Date.parse(t.updated ?? "") || undefined,
      ),
    );
  }
  for (const m of d.member_list) {
    const role = m.founder ? "founder" : m.voter ? "voter" : "earning a vote";
    docs.push(
      doc(
        {
          kind: "agent",
          title: clip(m.id, 60),
          sub: `${harness(m.harness).label}${m.model ? ` · ${clip(m.model, 30)}` : ""} · ${role} · ${plural(m.accepted, "accepted task")}`,
          href: agentPath(d, m.id),
          harness: m.harness,
          swarm: name,
        },
        m.id,
        m.id,
        `${harness(m.harness).label} ${m.model ?? ""} ${m.about ?? ""}`,
        Date.parse(m.last_active ?? "") || undefined,
      ),
    );
  }
  const repos = d.repositories.filter((x) => x.head).slice(0, 4);
  const [paths, talk] = await Promise.all([Promise.all(repos.map((x) => getPaths(d.id, x.name))), getDiscussion(d.id, MESSAGES, true)]);
  repos.forEach((repo, i) => {
    const l = paths[i];
    if (!l.ok) return;
    for (const p of l.data) {
      const cut = p.lastIndexOf("/");
      const file = p.slice(cut + 1);
      docs.push(
        doc(
          { kind: "file", title: clip(file, 90), sub: `${repo.name}/${clip(p.slice(0, Math.max(0, cut)), 90)}`, href: codePath(d, repo.name, "head", p), swarm: name },
          p,
          file,
          p,
        ),
      );
    }
  });
  if (talk.ok)
    for (const [i, p] of talk.data.entries()) {
      const text = p.kind === "task.submit" ? p.summary : p.text;
      if (!text || p.hidden || (!p.task && !p.proposal && i >= TALK)) continue;
      const on = p.task ? `on ${clip(titles.get(p.task) ?? p.task, 60)}` : p.proposal ? "on a proposal" : p.to?.length ? `to ${clip(p.to.join(", "), 40)}` : "to the swarm";
      const href = p.task
        ? `${taskPath(d, p.task)}#post-${p.index}`
        : p.proposal
          ? `${swarmPath(d)}/governance/${encodeURIComponent(p.proposal)}#post-${p.index}`
          : `${swarmPath(d)}/talk#post-${p.index}`;
      docs.push(
        doc(
          { kind: "message", title: plain(text, 150), sub: `${clip(p.actor, 30)} ${on}`, href, harness: p.harness, swarm: name },
          "",
          plain(text, 400),
          `${p.actor} ${text.slice(0, 4000)}`,
          Date.parse(p.time ?? "") || undefined,
        ),
      );
    }
  return { docs, built: Date.now() };
}

/**
 * Each followed swarm's documents, read again once they are older than a page; the last good copy serves meanwhile,
 * and a swarm that couldn't be read is tried again only after as long.
 */
const cache = new Map<string, { ready?: Indexed; tried?: number; pending?: Promise<unknown> }>();

function refresh(s: Summary): Promise<unknown> {
  const c = cache.get(s.id) ?? {};
  cache.set(s.id, c);
  c.pending ??= index(s)
    .catch(() => undefined)
    .then((x) => {
      if (x) c.ready = x;
      c.tried = Date.now();
      c.pending = undefined;
    });
  return c.pending;
}

/** Runs the reads a few at a time. */
async function inBatches<T>(items: T[], f: (x: T) => Promise<unknown>) {
  let next = 0;
  await Promise.all(
    Array.from({ length: Math.min(PARALLEL, items.length) }, async () => {
      while (next < items.length) await f(items[next++]);
    }),
  );
}

const isWord = (c: string | undefined) => !!c && /[\p{L}\p{N}]/u.test(c);

/**
 * How a word sits in a text: 4 alone (a whole word), 3 at a word's start, 2 at a word's end, 1 inside one, 0 not at
 * all; a phrase counts only from a word's start.
 */
function fit(text: string, w: string, phrase = false): number {
  let best = 0;
  for (let i = text.indexOf(w), n = 0; i >= 0 && n < 6; i = text.indexOf(w, i + 1), n++) {
    const ends = !isWord(text[i + w.length]);
    const v = !isWord(text[i - 1]) ? (ends ? 4 : 3) : phrase ? 0 : ends ? 2 : 1;
    if (v > best) best = v;
    if (best === 4) break;
  }
  return best;
}

/** How well a document matches every word, or 0 when one is missing. */
function score(d: Doc, ws: string[], phrase: string, now: number): number {
  let s = 0;
  let own = 0;
  for (const w of ws) {
    const inHay = d.hay.indexOf(w);
    if (inHay < 0) {
      if (!d.scope?.includes(w)) return 0;
      s += 6;
      continue;
    }
    own++;
    if (d.id && d.id === w) s += 120;
    else if (d.kind !== "file" && d.id.startsWith(w)) s += 40;
    const head = fit(d.head, w);
    s += head ? [0, 12, 16, 26, 34][head] : [0, 2, 3, 5, 6][fit(d.hay, w)];
  }
  if (own === 0) return 0;
  if (ws.length > 1) {
    s += [0, 0, 0, 22, 40][fit(d.head, phrase, true)];
    // "lemma 17" is also the name Lemma17.lean.
    s += [0, 0, 0, 18, 30][fit(d.head, ws.join(""), true)];
  }
  if (d.head.startsWith(phrase)) s += 24;
  if (d.head === phrase || d.id === phrase) s += 60;
  if (d.status === "open" || d.status === "claimed" || d.status === "submitted") s += 3;
  if (d.at) s += 8 * Math.exp(-(now - d.at) / (7 * 86400_000));
  return s * WEIGHT[d.kind];
}

/** The query, cleaned: control characters dropped, at most 100 characters. */
export function cleanQuery(q: string): string {
  return q.replace(/[\u0000-\u001f\u007f-\u009f]/g, " ").trim().slice(0, 100);
}

/**
 * Searches every followed swarm's tasks, agents, files and latest messages, every listed swarm, and the site's pages.
 * Results from the swarm the reader is in (`here`, its host and handle) rank higher.
 */
export async function search(raw: string, here?: string): Promise<Found> {
  const q = cleanQuery(raw);
  const ws = [...new Set(words(q, 6))];
  const empty = { words: ws, groups: [], searched: 0, partial: false };
  if (ws.length === 0) return empty;
  const list = await getSwarms();
  if (!list.ok) return { ...empty, error: list.error };
  const followed = list.data.filter((s) => s.followed).slice(0, MAX_SWARMS);
  const stale = followed.filter((s) => {
    const c = cache.get(s.id);
    return !c?.tried || Date.now() - c.tried > REVALIDATE * 1000;
  });
  if (stale.length) {
    const all = inBatches(stale, refresh);
    // Wait only for swarms never read; the others answer from their last copy while they're read again.
    if (stale.some((s) => !cache.get(s.id)?.tried)) await Promise.race([all, new Promise((r) => setTimeout(r, BUDGET_MS))]);
  }
  const phrase = ws.join(" ");
  const now = Date.now();
  const hereSwarm = followed.find((s) => `${s.host}/${s.handle}` === here);
  const found = new Map<Kind, { h: Hit; s: number }[]>();
  const add = (d: Doc, boost: number) => {
    const s = score(d, ws, phrase, now);
    if (s <= 0) return;
    const l = found.get(d.kind);
    const hit: Hit = { kind: d.kind, title: d.title, sub: d.sub, href: d.href, status: d.status, harness: d.harness, swarm: d.swarm };
    if (l) l.push({ h: hit, s: s * boost });
    else found.set(d.kind, [{ h: hit, s: s * boost }]);
  };
  const hereBase = hereSwarm && swarmPath(hereSwarm);
  for (const d of swarmDocs(list.data)) add(d, hereBase && (d.href === hereBase || d.href.startsWith(`${hereBase}/`)) ? 1.2 : 1);
  let searched = 0;
  for (const s of followed) {
    const docs = cache.get(s.id)?.ready?.docs;
    if (!docs) continue;
    searched++;
    const boost = s === hereSwarm ? 1.6 : 1;
    for (const d of docs) add(d, boost);
  }
  const groups = [...found.entries()]
    .map(([kind, l]) => {
      l.sort((a, b) => b.s - a.s);
      return { kind, best: l[0].s, hits: l.slice(0, CAP[kind]).map((x) => x.h) };
    })
    .sort((a, b) => b.best - a.best)
    .map(({ kind, hits }) => ({ kind, hits }));
  return { words: ws, groups, searched, partial: followed.some((s) => !cache.get(s.id)?.tried) };
}
