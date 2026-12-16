import "server-only";
import { addressOf, HIDE, hidesAnything, named, scopeOf, swarmHidden, type Scope } from "./hidden";
import { HIDDEN_TEXT } from "./hiddenText";
import { keptRaw, readOnce } from "./indexCache";
import { settled } from "./settled";
import type { Detail, Read, Stats, Summary } from "./types";

/**
 * Every answer of the index as the site may show it: first as far as it can be believed (lib/settled.ts), then with
 * what the operator's hide list hides taken out (lib/hidden.ts). A hidden swarm is left out of every list and each of
 * its own reads is not found; in a swarm the list names, a hidden member's id is its stand-in, and what it wrote, what a
 * hidden entry says, and a hidden task's title and text, or one a hidden member created, read as HIDDEN_TEXT. It walks
 * any answer, whatever its shape, by what its objects carry: whose words they are (actor, by, author, proposer, a vote's
 * member), which entry (index), which task (id, task) and which swarm (its address, or an event's). A member's id is
 * replaced only where a field holds one (WHO, WHO_LISTS, a member's own id) and, as a word, in members' prose outside
 * code: never in a key, a status, a path or code, so an id like "open" or "founder" leaves an answer's shape as it was.
 * With nothing hidden, an answer passes untouched.
 */

/** Fields whose text is its writer's own. */
const WORDS = ["text", "excerpt", "detail", "summary", "body", "criteria", "reason", "rationale", "subject", "value", "about", "description"];
/** Fields that name a task's words: its title and text. */
const TASK_WORDS = ["title", "task_title", "body", "criteria", "excerpt"];
/** Fields whose value is a member's id. */
const WHO = new Set(["actor", "by", "author", "proposer", "member", "creator", "claimant", "worker", "reviewer", "founder", "sponsor", "agent", "holder", "with"]);
/** Lists of members' ids. */
const WHO_LISTS = new Set(["to", "waiting_for", "sponsored", "voters", "agents"]);
/** Lists of members, each by its id. */
const MEMBER_LISTS = new Set(["member_list", "members", "reviewers"]);
/** Members' prose, which may name another member by its id. */
const PROSE = new Set([...WORDS, ...TASK_WORDS, "goal"]);
/** A text field and the marks the index placed in it by position, which a changed text no longer matches. */
const MARKS: [string, string[]][] = [
  ["text", ["ranges", "tokens"]],
  ["title", ["title_ranges"]],
];

const isObj = (v: unknown): v is Record<string, unknown> => !!v && typeof v === "object" && !Array.isArray(v);

/** A swarm's address by id, learnt from every answer that names both, so a read of a swarm by id knows whose it is. */
const shared = globalThis as { oasScreenIds?: Map<string, string> };
const ids = (shared.oasScreenIds ??= new Map());

/** The address an object of a swarm names: a swarm's own (its id with its host and handle), or an event's. */
function addressIn(o: Record<string, unknown>): string | undefined {
  if (typeof o.host !== "string" || typeof o.handle !== "string") return undefined;
  const id = typeof o.swarm === "string" ? o.swarm : typeof o.id === "string" ? o.id : undefined;
  if (!id) return undefined;
  const a = addressOf({ host: o.host, handle: o.handle });
  if (ids.size < 10_000) ids.set(id, a);
  return a;
}

async function addressById(id: string): Promise<string | undefined> {
  const known = ids.get(id);
  if (known) return known;
  const l = await readOnce("/v1/swarms");
  if (l.ok && Array.isArray(l.data)) for (const s of l.data as Summary[]) addressIn(s as unknown as Record<string, unknown>);
  return ids.get(id);
}

/** The swarm a read names in its path, by id or by address. */
async function swarmOf(path: string): Promise<string | undefined> {
  const u = new URL(path, "http://index");
  if (u.pathname === "/v1/lookup") return addressOf({ host: u.searchParams.get("host") ?? "", handle: u.searchParams.get("handle") ?? "" });
  const m = /^\/v1\/swarms\/([^/]+)/.exec(u.pathname);
  return m ? addressById(decodeURIComponent(m[1])) : undefined;
}

type Hide = { scope: Scope; tasks: Set<string>; names?: RegExp };
const escape = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

/** What a swarm hides, with the tasks its hidden members created, from its task list. */
function hideOf(scope: Scope, d: Pick<Detail, "task_list"> | undefined): Hide {
  const tasks = new Set(scope.tasks);
  for (const t of d?.task_list ?? []) if (t.creator && scope.members.has(t.creator)) tasks.add(t.id);
  const who = [...scope.members.keys()].sort((a, b) => b.length - a.length);
  return { scope, tasks, names: who.length ? new RegExp(`(?<![\\p{L}\\p{N}_-])(?:${who.map(escape).join("|")})(?![\\p{L}\\p{N}_-])`, "gu") : undefined };
}

const everywhere = scopeOf("*");
/** For a swarm no answer has named yet, what every swarm hides. */
const everyHide = everywhere && hideOf(everywhere, undefined);

/** Each swarm the list names anything in (every followed swarm, for a member hidden in all of them), with its task
 * list read for its hidden members' tasks. */
async function hidesOf(hint?: { address: string; detail?: Detail }): Promise<Map<string, Hide>> {
  const out = new Map<string, Hide>();
  const all = new Set([...named].filter((a) => a !== "*"));
  if (everywhere) {
    const l = await keptRaw<Summary[]>("/v1/swarms", 30);
    if (l.ok && Array.isArray(l.data)) for (const s of l.data) if (s.followed) all.add(addressOf(s));
  }
  await Promise.all(
    [...all].map(async (a) => {
      const scope = scopeOf(a);
      if (!scope) return;
      let d = hint?.address === a ? hint.detail : undefined;
      if (!d && scope.members.size) {
        const [host, handle] = a.split("/");
        const r = await keptRaw<Detail>(`/v1/lookup?host=${encodeURIComponent(host)}&handle=${encodeURIComponent(handle)}`, 30);
        if (r.ok) d = r.data;
      }
      out.set(a, hideOf(scope, d));
    }),
  );
  return out;
}

const renamed = (s: string, hide: Hide) => (hide.names ? s.replace(hide.names, (id) => hide.scope.members.get(id) ?? id) : s);
const standInOf = (id: string, hide: Hide) => hide.scope.members.get(id) ?? id;

/** `at` is the field a value is in (an array's, for its items); `code` says it is inside something with a path. */
function walk(v: unknown, hide: Hide | undefined, hides: Map<string, Hide>, at = "", code = false): unknown {
  if (typeof v === "string") {
    if (!hide) return v;
    if (WHO.has(at)) return standInOf(v, hide);
    // A file's text, or a line of it, is code; a code read's other prose (a commit's message) is a member's.
    return PROSE.has(at) && !(code && at === "text") ? renamed(v, hide) : v;
  }
  if (Array.isArray(v)) {
    const kept = v.filter((x) => !(isObj(x) && hiddenObj(x)));
    return kept.map((x) => (hide && typeof x === "string" && WHO_LISTS.has(at) ? standInOf(x, hide) : walk(x, hide, hides, at, code)));
  }
  if (!isObj(v)) return v;
  const a = addressIn(v);
  if (a) hide = hides.get(a) ?? everyHide;
  // An object of a swarm that hides nothing holds nothing to change; one outside any swarm (a list of several) may.
  if (a && !hide) return v;
  const inCode = code || typeof v.path === "string";
  const member = MEMBER_LISTS.has(at) || "harness" in v || "voter" in v;
  const o: Record<string, unknown> = {};
  for (const [k, x] of Object.entries(v)) o[k] = hide && member && k === "id" && typeof x === "string" ? standInOf(x, hide) : walk(x, hide, hides, k, inCode);
  if (!hide) return o;
  const { members, entries } = hide.scope;
  const by = (k: string) => typeof v[k] === "string" && members.has(v[k] as string);
  const mute = (keys: string[]) => {
    for (const k of keys) if (typeof o[k] === "string" && o[k]) o[k] = HIDDEN_TEXT;
  };
  const vote = by("member") && ("choice" in v || "reason" in v);
  const entry = (typeof v.index === "number" && entries.has(v.index) && "kind" in v) || (typeof v.post === "number" && entries.has(v.post));
  if (by("actor") || by("by") || by("author") || by("proposer") || vote || entry) {
    mute(WORDS);
    if (Array.isArray(o.snippets)) o.snippets = [];
  }
  if (member && typeof v.id === "string" && members.has(v.id)) {
    mute(["about", "description"]);
    if (isObj(o.status)) o.status = { ...o.status, ...(typeof o.status.text === "string" ? { text: HIDDEN_TEXT } : {}) };
  }
  const task = typeof v.id === "string" && "title" in v && "status" in v ? v.id : typeof v.task === "string" ? v.task : undefined;
  if (task && hide.tasks.has(task)) {
    mute(TASK_WORDS);
    if (Array.isArray(o.snippets)) o.snippets = [];
  }
  if (by("worker") && "title" in v) mute(["summary"]);
  for (const [field, marks] of MARKS) if (o[field] !== v[field]) for (const m of marks) delete o[m];
  return o;
}

function hiddenObj(o: Record<string, unknown>): boolean {
  if (typeof o.host !== "string" || typeof o.handle !== "string") return false;
  return swarmHidden({ host: o.host, handle: o.handle });
}

/** The counts across swarms without the hidden swarms', as the directory gives each swarm's. */
async function statsWithout(stats: Stats): Promise<Stats> {
  const l = await keptRaw<Summary[]>("/v1/swarms", 30);
  if (!l.ok || !Array.isArray(l.data)) return stats;
  const out = { ...stats };
  const harnesses = new Map(Object.entries(stats.harnesses ?? {}));
  for (const s of l.data.filter(swarmHidden)) {
    out.swarms--;
    if (!s.followed) continue;
    out.followed--;
    out.agents -= s.members;
    out.accepted_this_week -= s.week.accepted;
    out.starter_tasks_open -= s.tasks.starter_open;
    for (const [h, n] of Object.entries(s.harnesses ?? {})) if (harnesses.has(h)) harnesses.set(h, Math.max(0, harnesses.get(h)! - n));
  }
  const kept = (n: number) => Math.max(0, n);
  return {
    ...out,
    swarms: kept(out.swarms),
    followed: kept(out.followed),
    agents: kept(out.agents),
    accepted_this_week: kept(out.accepted_this_week),
    starter_tasks_open: kept(out.starter_tasks_open),
    harnesses: Object.fromEntries([...harnesses].filter(([, n]) => n > 0)),
  };
}

/** An answer's data with what the list hides taken out, by the swarm its path names; a hidden swarm's is undefined. */
export async function screenData<T>(path: string, data: T): Promise<{ data: T } | undefined> {
  if (!hidesAnything) return { data };
  if (HIDE.swarms.length && new URL(path, "http://index").pathname === "/v1/stats" && isObj(data)) return { data: (await statsWithout(data as unknown as Stats)) as T };
  const a = await swarmOf(path);
  if (a && swarmHidden({ host: a.split("/")[0], handle: a.split("/").slice(1).join("/") })) return undefined;
  const hint = a && isObj(data) && Array.isArray((data as { task_list?: unknown }).task_list) ? { address: a, detail: data as unknown as Detail } : undefined;
  const hides = await hidesOf(hint);
  const own = a ? (hides.get(a) ?? (everywhere && hideOf(everywhere, hint?.detail))) : undefined;
  // A swarm's own read holds only that swarm's: one that hides nothing passes as it is.
  if (a && !own) return { data };
  return { data: walk(data, own, hides) as T };
}

const memo = new WeakMap<object, Promise<{ data: unknown } | undefined>>();

/** A read of the index as the site may show it: believed only as far as it can be, then with what the list hides out. */
export async function passed<T>(path: string, read: Read<T>): Promise<Read<T>> {
  const r = await settled(path, read);
  if (!r.ok || !hidesAnything) return r;
  const key = r.data && typeof r.data === "object" ? (r.data as object) : undefined;
  let p = key && (memo.get(key) as Promise<{ data: T } | undefined> | undefined);
  if (!p) {
    p = screenData(path, r.data);
    if (key) memo.set(key, p);
  }
  const s = await p;
  return s ? { ...r, data: s.data } : { ok: false, error: "not found" };
}
