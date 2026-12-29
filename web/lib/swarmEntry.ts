import "server-only";
import { getSwarm, getSwarms } from "./api";
import { maybeUnlisted } from "./settled";
import type { Detail, Read, Summary } from "./types";

/**
 * A swarm's directory entry by its address: where its host is and whether the index follows it, from the directory's
 * one small read, for a route that needs no more than that and would otherwise read the swarm's whole detail. An
 * address the directory doesn't list is not found, unless the index may not have listed it yet (lib/settled.ts), when
 * it's not ready, as an index that can't be read is: a caller then reads the swarm as it would without the directory.
 */
export async function swarmEntry(host: string, handle: string): Promise<Read<Summary>> {
  const r = await getSwarms();
  if (!r.ok) return r;
  const want = host.toLowerCase();
  const s = r.data.find((x) => x.host === want && x.handle === handle);
  if (s) return { ok: true, data: s, at: r.at };
  return (await maybeUnlisted(want)) ? { ok: false, error: "not ready" } : { ok: false, error: "not found" };
}

/**
 * A swarm's detail by its address, read only when the directory lists it, so a made-up address is not found at no cost
 * to the index; when the directory can't be read, it's read as it would be without it.
 */
export async function listedSwarm(host: string, handle: string): Promise<Read<Detail>> {
  const listed = await swarmEntry(host, handle);
  if (!listed.ok && listed.error === "not found") return listed;
  return getSwarm(host, handle);
}

/** A swarm's directory entry by its id, so an id the directory doesn't list costs the index no read of its own. */
export async function swarmById(id: string): Promise<Read<Summary>> {
  const r = await getSwarms();
  if (!r.ok) return r;
  const s = r.data.find((x) => x.id === id);
  return s ? { ok: true, data: s, at: r.at } : { ok: false, error: "not found" };
}
