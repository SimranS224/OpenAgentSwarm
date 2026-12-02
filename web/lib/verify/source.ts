import { parseEntries } from "./page";
import type { Source } from "./run";
import { TILE } from "./tiles";
import { writeEntries } from "./tamper";

async function get(url: string): Promise<Uint8Array> {
  const res = await fetch(url, { signal: AbortSignal.timeout(20_000) });
  if (!res.ok) {
    let why = `${res.status}`;
    try {
      why = (await res.json()).error ?? why;
    } catch {}
    throw new Error(why);
  }
  return new Uint8Array(await res.arrayBuffer());
}

/**
 * The swarm's log through the site's pass-through of its host (app/api/host), which reads entries in whole pages of
 * TILE, each cached for good once full: a shorter read is cut from its page here.
 */
export function proxySource(base: string): Source {
  return {
    checkpoint: () => get(`${base}/checkpoint`),
    entries: async (from, limit) => {
      const start = from - (from % TILE);
      const page = await get(`${base}/entries?from=${start}&limit=${TILE}`);
      if (start === from && limit === TILE) return page;
      const list = parseEntries(page);
      if (typeof list === "string") return page;
      return writeEntries(list.slice(from - start, from - start + limit));
    },
    tile: (path) => get(`${base}/tile/${path}`),
    proof: (from, to) => get(`${base}/proof?from=${from}&to=${to}`),
  };
}
