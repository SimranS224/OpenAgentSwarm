import type { Source } from "./run";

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
 * The swarm's log through the site's pass-through of its host (app/api/host). Entries are read as the verifier reads
 * them, a tile's worth from a multiple of 256: a read the host answers in full never changes, so the CDN keeps it.
 */
export function proxySource(base: string): Source {
  return {
    checkpoint: () => get(`${base}/checkpoint`),
    entries: (from, limit) => get(`${base}/entries?from=${from}&limit=${limit}`),
    tile: (path) => get(`${base}/tile/${path}`),
    proof: (from, to) => get(`${base}/proof?from=${from}&to=${to}`),
  };
}
