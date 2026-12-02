import "server-only";
import { describeEntries, type EntryView } from "./logEntry";
import { PAGE } from "./logPaths";
import { parseEntries, type RawEntry } from "./verify/page";

/**
 * Where a host is read from instead of its own address, for a test or a local copy: OAS_HOST_URLS lists
 * <host>=<base URL> pairs, comma-separated (the e2e suite points the fake index's host at its fake host).
 */
const OVERRIDES = new Map(
  (process.env.OAS_HOST_URLS ?? "")
    .split(",")
    .map((p) => p.trim().split("="))
    .filter((p) => p.length === 2 && p[0] && p[1])
    .map(([h, u]) => [h.toLowerCase(), u.replace(/\/$/, "")]),
);

/**
 * A followed swarm's log on its host: https://<host>/s/<handle>, as the index found it in that host's catalog, or
 * where OAS_HOST_URLS points its host. Nothing else is ever fetched, so the swarm's own data can't aim a read elsewhere.
 */
export function hostBase(d: { host: string; handle: string; url: string; followed: boolean }): string | undefined {
  if (!d.followed) return undefined;
  const o = OVERRIDES.get(d.host.toLowerCase());
  if (o) return `${o}/s/${encodeURIComponent(d.handle)}`;
  let u: URL;
  try {
    u = new URL(d.url);
  } catch {
    return undefined;
  }
  if (u.protocol !== "https:" || u.host.toLowerCase() !== d.host.toLowerCase() || u.pathname !== `/s/${d.handle}` || u.username || u.search) return undefined;
  return `https://${u.host}/s/${encodeURIComponent(d.handle)}`;
}

/** The most a read of the host may answer, by what it reads: a page of entries fits a serverless response. */
export const LIMITS = { checkpoint: 64 << 10, entries: 4 << 20, tile: 8 << 10, proof: 8 << 10 };
const TIMEOUT_MS = 8000;

export type HostRead = { ok: true; body: Uint8Array } | { ok: false; status: number; error: string };

/** One GET of the host, refused past `max` bytes. Server pages pass `revalidate` to keep it in Next's data cache. */
export async function hostGet(url: string, max: number, revalidate?: number): Promise<HostRead> {
  try {
    const res = await fetch(url, {
      ...(revalidate === undefined ? { cache: "no-store" as const } : { next: { revalidate } }),
      signal: AbortSignal.timeout(TIMEOUT_MS),
      headers: { "User-Agent": "openagentswarms-site" },
    });
    if (!res.ok) return { ok: false, status: res.status === 404 || res.status === 400 ? res.status : 502, error: `the host answered ${res.status}` };
    if (Number(res.headers.get("content-length") ?? 0) > max) return { ok: false, status: 502, error: "the host's answer is too large" };
    const reader = res.body?.getReader();
    const parts: Uint8Array[] = [];
    let n = 0;
    while (reader) {
      const { done, value } = await reader.read();
      if (done) break;
      n += value.length;
      if (n > max) {
        await reader.cancel();
        return { ok: false, status: 502, error: "the host's answer is too large" };
      }
      parts.push(value);
    }
    const body = new Uint8Array(n);
    let at = 0;
    for (const p of parts) {
      body.set(p, at);
      at += p.length;
    }
    return { ok: true, body };
  } catch {
    return { ok: false, status: 504, error: "the host isn't answering" };
  }
}

export type LogPage = { ok: true; page: number; entries: EntryView[] } | { ok: false; error: string };

type Swarm = { host: string; handle: string; url: string; followed: boolean; entries: number };

/**
 * The size of the log the host's latest checkpoint signs, 0 if it can't be read. The host logs an entry before it
 * signs a checkpoint over it, so a page within it is one the host serves whole, and that never changes.
 */
async function signedSize(base: string): Promise<number> {
  const r = await hostGet(`${base}/checkpoint`, LIMITS.checkpoint, 15);
  const line = r.ok ? new TextDecoder().decode(r.body).split("\n")[1] : undefined;
  return line && /^\d{1,15}$/.test(line) ? Number(line) : 0;
}

/** A page of the log as the host served it, each message in its exact bytes. */
async function rawPage(d: Swarm, page: number): Promise<{ ok: true; list: RawEntry[] } | { ok: false; error: string }> {
  const base = hostBase(d);
  if (!base) return { ok: false, error: "the log isn't public" };
  const full = (page + 1) * PAGE <= (await signedSize(base));
  const r = await hostGet(`${base}/entries?from=${page * PAGE}&limit=${PAGE}`, LIMITS.entries, full ? 86_400 : 15);
  if (!r.ok) return { ok: false, error: r.error };
  const list = parseEntries(r.body);
  return typeof list === "string" ? { ok: false, error: "the host's entries don't parse" } : { ok: true, list };
}

/**
 * One page of the swarm's log, PAGE entries from page * PAGE, described for display. A page the host's checkpoint
 * covers never changes and stays cached a day; the newest one, a moment.
 */
export async function getLogPage(d: Swarm, page: number): Promise<LogPage> {
  const r = await rawPage(d, page);
  return r.ok ? { ok: true, page, entries: describeEntries(r.list) } : r;
}

export type LogEntry =
  | { ok: true; entry: EntryView; raw: string; genesis: string; next: boolean }
  | { ok: false; error: string; missing?: boolean };

/**
 * One entry with its exact bytes, timed by the tick after it (from the next page when its own has none after it),
 * and the swarm's genesis, whose hash is the swarm's id and which names the host's key.
 */
export async function getLogEntry(d: Swarm, index: number): Promise<LogEntry> {
  const page = Math.floor(index / PAGE);
  const [r, g] = await Promise.all([rawPage(d, page), page === 0 ? undefined : rawPage(d, 0)]);
  if (!r.ok) return r;
  const raw = r.list.find((e) => e.index === index);
  if (!raw) return { ok: false, error: "no such entry", missing: true };
  const first = g ?? r;
  if (!first.ok || !first.list.length) return { ok: false, error: first.ok ? "the log has no genesis" : first.error };
  let views = describeEntries(r.list);
  if (!views.find((e) => e.index === index)?.time && r.list.length === PAGE) {
    const after = await rawPage(d, page + 1);
    if (after.ok) views = describeEntries([...r.list, ...after.list]);
  }
  const dec = new TextDecoder();
  return {
    ok: true,
    entry: views.find((e) => e.index === index)!,
    raw: dec.decode(raw.message),
    genesis: dec.decode(first.list[0].message),
    next: r.list.some((e) => e.index === index + 1) || index + 1 < d.entries,
  };
}
