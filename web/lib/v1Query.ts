/**
 * The one address each read of the Index API has through this site (app/v1): what the CDN keys its copy by, so that
 * addresses which ask the index the same thing share one copy, and an address made up to miss it (a parameter the
 * index ignores, one repeated or empty, a limit past its bound, a name spelled with escapes, a host in capitals, a path
 * between slashes) is sent to that one rather than to the index. Each rule is the index's own reading of a query
 * (internal/index): a parameter's first value counts and an empty one is none; a limit past its documented maximum is
 * that maximum; where an integer the index can't read falls back to its default, it's left out, and where the index
 * refuses it (a read that documents a 400), it becomes the one value it refuses, 0. proxy.ts redirects there, where
 * the address is still seen as it was sent. Pure, so a test loads it as the proxy does.
 */

type Rule = { kind: "string"; same?: (v: string) => string } | { kind: "flag" } | { kind: "int"; max?: bigint; strict: boolean };

export type Op = {
  /** The template as a pattern over the address as sent. */
  re: RegExp;
  /** It reads a repository or the search index: it documents a 500, or a 503 past Loading. */
  heavy: boolean;
  /** Its query parameters, by name. */
  params: Map<string, Rule>;
};

type Param = { name: string; in: string; schema?: { type?: string; maximum?: number } };
type Reply = { $ref?: string; "x-responses"?: string[] };
type Doc = { paths: Record<string, { get: { parameters?: Param[]; responses: Record<string, Reply> } }> };

/** One segment of an address as it was sent: RFC 3986's path characters, and never a dot segment however spelled. */
const SEGMENT = "(?!(?:\\.|%2[eE]){1,2}(?:/|$))[A-Za-z0-9._~!$&'()*+,;=:@%-]+";

/** Parameters that mean something only as "1" (the index reads `q.Get(name) == "1"`). */
const FLAGS = new Set(["all", "slim"]);

/** Values the index reads the same however they're spelled, in their one spelling: a host in any case (lookup), and a
 * repository path with the slashes around it trimmed, a search's from the left alone, since it's the start of one. */
const lower = (v: string) => v.toLowerCase();
const trimmed = (v: string) => v.replace(/^\/+|\/+$/g, "");
const fromLeft = (v: string) => v.replace(/^\/+/, "");

/** A search's parameters that narrow its declarations alone, which the index reads for no other kind of search. */
const DECLS_ONLY = ["decl_kind", "holder"];

/** The errors a documented answer names: its own, or each of those that share its status. */
const named = (r: Reply) => r["x-responses"] ?? (r.$ref ? [r.$ref.split("/").pop() ?? ""] : []);

/** Every read the document describes but the event stream, which next.config.ts passes on as it comes. */
export function readOps(doc: Doc): Op[] {
  return Object.entries(doc.paths)
    .filter(([path]) => !path.endsWith("/stream"))
    .map(([path, item]) => {
      const strict = "400" in item.get.responses;
      const params = new Map<string, Rule>();
      for (const p of item.get.parameters ?? []) {
        if (p.in !== "query") continue;
        params.set(
          p.name,
          p.schema?.type === "integer"
            ? { kind: "int", max: p.schema.maximum === undefined ? undefined : BigInt(p.schema.maximum), strict }
            : FLAGS.has(p.name)
              ? { kind: "flag" }
              : { kind: "string", same: p.name === "host" ? lower : p.name === "path" ? (path.endsWith("/search") ? fromLeft : trimmed) : undefined },
        );
      }
      return {
        re: new RegExp(`^${path.replace(/\./g, "\\.").replace(/\{[^}]+\}/g, SEGMENT)}$`),
        // Loading is the 503 every read of a swarm answers while the index starts, which costs it nothing.
        heavy: Object.entries(item.get.responses).some(([status, r]) => (status === "500" || status === "503") && named(r).some((n) => n !== "Loading")),
        params,
      };
    });
}

/** An integer as Go's strconv reads one: an optional sign, decimal digits, within 64 bits; undefined for anything else. */
function goInt(v: string): bigint | undefined {
  if (!/^[+-]?[0-9]+$/.test(v)) return undefined;
  const n = BigInt(v);
  return n > 9223372036854775807n || n < -9223372036854775808n ? undefined : n;
}

/** A parameter's value as the index reads it, in its one spelling; undefined where the index reads none. */
function value(rule: Rule, v: string): string | undefined {
  if (rule.kind === "string") return rule.same ? rule.same(v) : v;
  if (rule.kind === "flag") return v === "1" ? "1" : undefined;
  const n = goInt(v);
  if (n === undefined || n < 1n) return rule.strict ? "0" : undefined;
  return String(rule.max !== undefined && n > rule.max ? rule.max : n);
}

/** The path in its one spelling: each segment decoded and encoded again; undefined for one that doesn't decode. */
export function canonicalPath(path: string): string | undefined {
  try {
    return path
      .split("/")
      .map((s) => encodeURIComponent(decodeURIComponent(s)))
      .join("/");
  } catch {
    return undefined;
  }
}

/** The query in its one spelling: the read's own parameters, each at its first value as the index reads it (an empty
 * one is none), sorted by name; nothing else. */
export function canonicalQuery(op: Op, q: URLSearchParams): string {
  const kept = new Map<string, string>();
  for (const [name, rule] of op.params) {
    const v = q.get(name);
    const c = v === null || v === "" ? undefined : value(rule, v);
    if (c) kept.set(name, c);
  }
  if (op.params.has("kind") && kept.get("kind") !== "decls") for (const name of DECLS_ONLY) kept.delete(name);
  return new URLSearchParams([...kept].sort((a, b) => (a[0] < b[0] ? -1 : 1))).toString();
}

/** A read's one address, for an address as it was sent; undefined for one that names no read, or a path that doesn't
 * decode, which the route answers 404. */
export function oneAddress(ops: Op[], pathname: string, q: URLSearchParams): { op: Op; path: string; query: string; address: string } | undefined {
  const op = ops.find((o) => o.re.test(pathname));
  const path = op && canonicalPath(pathname);
  if (!op || !path) return undefined;
  const query = canonicalQuery(op, q);
  return { op, path, query, address: path + (query ? `?${query}` : "") };
}

/** CORS as every answer of the Index API here carries it: open to any page, which may read when to try again. */
export const CORS = { "Access-Control-Allow-Origin": "*", "Access-Control-Expose-Headers": "Retry-After" };

/** The redirect from an address spelled another way to its read's one address, there: the same for everyone, kept a
 * day. */
export const sentOn = (address: string) =>
  new Response(null, {
    status: 308,
    headers: { Location: address, "Cache-Control": "public, max-age=3600, s-maxage=86400", "Vercel-CDN-Cache-Control": "max-age=86400", ...CORS },
  });

/**
 * What a browser and the CDN keep of an answer, by its read's class: Cache-Control for browsers and shared caches
 * (s-maxage, stale-while-revalidate), and Vercel-CDN-Cache-Control for the CDN in front of this site. Nothing of a 503,
 * a 5xx or a 429: a degraded answer is never kept.
 */
export function keeping(status: number, said: string | null, heavy: boolean): { cacheControl: string; cdn?: string } {
  if (status !== 200 && status !== 400 && status !== 404) return { cacheControl: "no-store" };
  const keep = (browser: number, shared: number, stale?: number) => ({
    cacheControl: `public, max-age=${browser}, s-maxage=${shared}${stale ? `, stale-while-revalidate=${stale}` : ""}`,
    cdn: `max-age=${shared}${stale ? `, stale-while-revalidate=${stale}` : ""}`,
  });
  // A refusal, or nothing there, stands until the thing appears: kept briefly, and never served stale.
  if (status !== 200) return keep(5, 5);
  const age = Number(/max-age=(\d+)/.exec(said ?? "")?.[1] ?? 5);
  // One the index names by a commit (an hour) never changes; one it says to keep less than its five seconds (a search
  // still counting, its readiness) is kept that long and never served stale.
  if (age >= 3600) return keep(3600, 3600, 86400);
  if (age < 5) return keep(age, age);
  // A repository's or the search index's read is costly and changes only when a change is accepted: shared caches keep
  // it half a minute, as the pages keep theirs; a read from memory five seconds, as the index says.
  return heavy ? keep(5, 30, 300) : keep(5, 5, 30);
}
