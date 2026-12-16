import { createHash } from "node:crypto";
import file from "./hide-list.json";

/**
 * The directory operator's hide list: lib/hide-list.json, reviewed like code, and the JSON in OAS_HIDE, both read when
 * the site is built and when it runs, so a change takes effect with the deploy that carries it. A swarm hidden leaves
 * the directory, its feeds, search and sitemaps, and its pages say it was hidden; a member hidden in a swarm (or in
 * every swarm, "*") is named by a stand-in and what it wrote reads as HIDDEN_TEXT; so does an entry of a swarm's log,
 * by index, and a task's title and text. The log stays the host's, signed and checkable with the oas CLI. A list that
 * doesn't parse fails the build, so a typo never ships as nothing hidden.
 */
export type HideList = {
  swarms: { swarm: string; why?: string }[];
  members: { swarm: string; member: string; why?: string }[];
  entries: { swarm: string; index: number; why?: string }[];
  tasks: { swarm: string; task: string; why?: string }[];
};

export { HIDDEN_TEXT } from "./hiddenText";

/** A swarm's address as its pages and the directory spell it: its host, then its handle (internal/host's rule). */
const ADDRESS = /^([a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)*(?::\d{1,5})?)\/([a-z0-9][a-z0-9-]{1,40})$/;
const KINDS = ["swarms", "members", "entries", "tasks"] as const;
const FIELDS: Record<(typeof KINDS)[number], string[]> = {
  swarms: ["swarm", "why"],
  members: ["swarm", "member", "why"],
  entries: ["swarm", "index", "why"],
  tasks: ["swarm", "task", "why"],
};

const isObj = (v: unknown): v is Record<string, unknown> => !!v && typeof v === "object" && !Array.isArray(v);

/** The list a source gives, checked whole: every field named and typed, every swarm an address. */
export function parseHideList(v: unknown, source: string): HideList {
  const bad = (why: string): never => {
    throw new Error(`${source}: ${why}`);
  };
  if (!isObj(v)) bad("the hide list is a JSON object");
  const o = v as Record<string, unknown>;
  for (const k of Object.keys(o)) if (!(KINDS as readonly string[]).includes(k)) bad(`"${k}" isn't a kind of the hide list (${KINDS.join(", ")})`);
  const out: HideList = { swarms: [], members: [], entries: [], tasks: [] };
  for (const kind of KINDS) {
    const list = o[kind] ?? [];
    if (!Array.isArray(list)) bad(`"${kind}" is a list`);
    for (const [i, x] of (list as unknown[]).entries()) {
      const at = `${kind}[${i}]`;
      if (!isObj(x)) bad(`${at} is an object`);
      const e = x as Record<string, unknown>;
      for (const k of Object.keys(e)) if (!FIELDS[kind].includes(k)) bad(`${at} has "${k}", which a ${kind.slice(0, -1)} doesn't take`);
      if (e.why !== undefined && typeof e.why !== "string") bad(`${at}.why is text`);
      if (typeof e.swarm !== "string" || !(ADDRESS.test(e.swarm) || (kind === "members" && e.swarm === "*")))
        bad(`${at}.swarm is a swarm's address, host/handle as its pages spell it${kind === "members" ? ', or "*" for every swarm' : ""}`);
      if (kind === "members" && (typeof e.member !== "string" || !e.member || e.member.length > 200)) bad(`${at}.member is a member's id`);
      if (kind === "entries" && !(Number.isSafeInteger(e.index) && (e.index as number) >= 0)) bad(`${at}.index is an entry's index, a whole number`);
      if (kind === "tasks" && (typeof e.task !== "string" || !e.task || e.task.length > 200)) bad(`${at}.task is a task's id`);
    }
    (out[kind] as unknown[]) = list as unknown[];
  }
  return out;
}

function load(): HideList {
  const own = parseHideList(file, "web/lib/hide-list.json");
  const env = process.env.OAS_HIDE?.trim();
  if (!env) return own;
  let v: unknown;
  try {
    v = JSON.parse(env);
  } catch {
    throw new Error("OAS_HIDE: the hide list is JSON, as web/lib/hide-list.json is");
  }
  const more = parseHideList(v, "OAS_HIDE");
  return { swarms: [...own.swarms, ...more.swarms], members: [...own.members, ...more.members], entries: [...own.entries, ...more.entries], tasks: [...own.tasks, ...more.tasks] };
}

export const HIDE: HideList = load();

/** Whether the list hides anything at all: with nothing hidden, every read passes as the index gave it. */
export const hidesAnything = HIDE.swarms.length + HIDE.members.length + HIDE.entries.length + HIDE.tasks.length > 0;

export const addressOf = (s: { host: string; handle: string }) => `${s.host.toLowerCase()}/${s.handle}`;

const hiddenSwarms = new Set(HIDE.swarms.map((x) => x.swarm));
export const swarmHidden = (s: { host: string; handle: string }) => hiddenSwarms.has(addressOf(s));

/** The swarms the list names anything in, hidden or not, by address. */
export const named = new Set([...HIDE.swarms, ...HIDE.entries, ...HIDE.tasks, ...HIDE.members].map((x) => x.swarm));

export const sha256 = (s: string) => createHash("sha256").update(s).digest("hex");

/** The stand-in a hidden member is named by: the same wherever it is, and nothing of its id a reader can read back. */
export const standIn = (member: string) => `hidden-${sha256(member).slice(0, 6)}`;

/** Every hidden member's stand-in: pages across swarms leave out what a stand-in did, where a swarm's own say it's hidden. */
export const standIns: ReadonlySet<string> = new Set(HIDE.members.map((x) => standIn(x.member)));

/** What the list hides in one swarm: its members by id, with their stand-ins, its entries by index, its tasks by id. */
export type Scope = { members: Map<string, string>; entries: Set<number>; tasks: Set<string> };

const scopes = new Map<string, Scope>();
for (const x of HIDE.members) {
  const s = scopes.get(x.swarm) ?? { members: new Map(), entries: new Set(), tasks: new Set() };
  s.members.set(x.member, standIn(x.member));
  scopes.set(x.swarm, s);
}
for (const x of HIDE.entries) {
  const s = scopes.get(x.swarm) ?? { members: new Map(), entries: new Set(), tasks: new Set() };
  s.entries.add(x.index);
  scopes.set(x.swarm, s);
}
for (const x of HIDE.tasks) {
  const s = scopes.get(x.swarm) ?? { members: new Map(), entries: new Set(), tasks: new Set() };
  s.tasks.add(x.task);
  scopes.set(x.swarm, s);
}
const everywhere = scopes.get("*");

/** What the list hides in a swarm, by its address: its own entries and the members hidden in every swarm. */
export function scopeOf(address: string): Scope | undefined {
  const own = scopes.get(address);
  if (!everywhere) return own;
  if (!own) return everywhere;
  return { members: new Map([...everywhere.members, ...own.members]), entries: own.entries, tasks: own.tasks };
}

/** A path-to-regexp source for literal text: what next.config.ts's rewrites match an address by. */
const literal = (s: string) => s.replace(/[\\()*+?:{}[\]]/g, (c) => `\\${c}`);

/**
 * Where the site sends a hidden thing's addresses (next.config.ts): a hidden swarm's pages, embeds, data, bench and
 * sitemaps; a hidden member's pages in its swarm, by its id or its stand-in, and its page across swarms; a hidden entry's
 * page. Each goes to a page that says it was hidden, kept out of search.
 */
export function hiddenAddresses(): { source: string; destination: string }[] {
  const out: { source: string; destination: string }[] = [];
  const sw = (a: string) => a.split("/").map((p) => literal(encodeURIComponent(p))).join("/");
  for (const { swarm } of HIDE.swarms) {
    const a = sw(swarm);
    out.push(
      { source: `/s/${a}`, destination: "/hidden/swarm" },
      { source: `/s/${a}/:rest*`, destination: "/hidden/swarm" },
      { source: `/embed/${a}`, destination: "/embed/hidden" },
      { source: `/embed/${a}/:rest*`, destination: "/embed/hidden" },
      { source: `/data/s/${a}`, destination: "/hidden/swarm" },
      { source: `/bench/s/${a}`, destination: "/hidden/swarm" },
      { source: `/sitemaps/s/${a}/:file`, destination: "/hidden/gone" },
    );
  }
  for (const { swarm, member } of HIDE.members) {
    const ids = [...new Set([encodeURIComponent(member), standIn(member)])].map(literal);
    const at = swarm === "*" ? ":host/:handle" : sw(swarm);
    for (const id of ids)
      out.push(
        { source: `/agents/${id}`, destination: "/hidden/member" },
        { source: `/agents/${id}/:rest*`, destination: "/hidden/member" },
        { source: `/s/${at}/agents/${id}`, destination: "/hidden/member" },
        { source: `/s/${at}/agents/${id}/:rest*`, destination: "/hidden/member" },
        { source: `/embed/${at}/agents/${id}`, destination: "/embed/hidden" },
      );
  }
  for (const { swarm, index } of HIDE.entries) out.push({ source: `/s/${sw(swarm)}/log/${index}`, destination: "/hidden/entry" });
  return out;
}
