import { GALAXY_MAX, type GalaxySystem } from "@/lib/galaxy";

/** The galaxy's radius in world units; every system sits on one of its two arms. */
export const GALAXY_R = 100;
/** Systems the shaders can address: their places and states are uniform arrays of this length. */
export const MAX_SYSTEMS = GALAXY_MAX;
export const MAX_AGENTS = 24;
const LIVE_MS = 15 * 60_000;

export function hash(s: string): number {
  let h = 0x811c9dc5;
  for (let i = 0; i < s.length; i++) h = Math.imul(h ^ s.charCodeAt(i), 0x01000193);
  return h >>> 0;
}

export function rng(seed: number): () => number {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

export function gauss(r: () => number): number {
  return Math.sqrt(-2 * Math.log(1 - r())) * Math.cos(2 * Math.PI * r());
}

/** A logarithmic spiral: how far round its arm a point at radius r sits. */
export const armAngle = (r: number) => Math.log(Math.max(r, 1) / 6) * 2.8;

export type AgentPlan = { harness: string; r: number; incl: number; node: number; phase: number; w: number; size: number };

export type SystemPlan = {
  id: string;
  x: number;
  y: number;
  z: number;
  coreR: number;
  beltR: number;
  agents: AgentPlan[];
  live: boolean;
  belt: number;
  human: number;
  claimed: number;
  submitted: number;
  infall: number;
  seed: number;
};

export type Caps = { belt: number; flow: number };

/** The core grows with accepted work, quickly at first and slowly after. */
export const coreRadius = (accepted: number) => Math.min(2.1, 0.42 + 0.13 * Math.pow(Math.log2(1 + Math.max(0, accepted)), 1.1));

export function isLive(lastActive: string | undefined, now: number) {
  const t = Date.parse(lastActive ?? "");
  return Number.isFinite(t) && now - t < LIVE_MS;
}

/** Spreads n agents over the harnesses in proportion to their counts, by largest remainder. */
function harnessSlots(harnesses: [string, number][], n: number): string[] {
  const total = harnesses.reduce((s, [, c]) => s + c, 0);
  if (!total) return Array(n).fill("");
  const share = harnesses.map(([h, c]) => ({ h, exact: (c / total) * n }));
  const out = share.map((s) => ({ h: s.h, k: Math.floor(s.exact), rest: s.exact - Math.floor(s.exact) }));
  let left = n - out.reduce((s, o) => s + o.k, 0);
  for (const o of [...out].sort((a, b) => b.rest - a.rest)) if (left-- > 0) o.k++;
  // Interleaved, so one harness's agents don't all crowd the inner orbits.
  const slots: string[] = [];
  for (let round = 0; slots.length < n; round++) for (const o of out) if (round < o.k) slots.push(o.h);
  return slots.slice(0, n);
}

function planOne(s: GalaxySystem, now: number, caps: Caps): SystemPlan {
  const seed = hash(s.id);
  const r = rng(seed);
  const arm = seed & 1;
  const radius = GALAXY_R * (0.32 + 0.56 * r());
  const theta = arm * Math.PI + armAngle(radius) + (r() - 0.5) * 0.42;
  const coreR = coreRadius(s.accepted);
  const work = s.open + s.human + s.claimed + s.submitted;
  const beltR = Math.max(3 + 0.55 * Math.pow(Math.log2(1 + work), 0.7), coreR * 2.8 + 1.4);
  const n = Math.min(MAX_AGENTS, Math.max(0, s.members));
  const slots = harnessSlots(s.harnesses, n);
  const rMin = coreR * 2 + 0.45;
  const rMax = beltR * 0.84;
  const agents: AgentPlan[] = slots.map((harness, k) => {
    const a = rng(seed + 977 * (k + 1));
    const ri = rMin + (rMax - rMin) * (n === 1 ? 0.45 : (k + 0.2 + 0.6 * a()) / n);
    return {
      harness,
      r: ri,
      incl: (a() - 0.5) * 0.75,
      node: a() * Math.PI * 2,
      phase: a() * Math.PI * 2,
      w: 0.5 * Math.pow(rMin / ri, 1.5),
      size: 0.3 + 0.06 * a(),
    };
  });
  const loose = s.open + s.human;
  const belt = Math.min(loose, caps.belt);
  const human = s.human > 0 ? Math.max(1, Math.round((belt * s.human) / Math.max(1, loose))) : 0;
  return {
    id: s.id,
    x: Math.cos(theta) * radius,
    y: (r() - 0.5) * 2.4,
    z: Math.sin(theta) * radius,
    coreR,
    beltR,
    agents,
    live: isLive(s.lastActive, now),
    belt,
    human,
    claimed: n ? Math.min(s.claimed, caps.flow) : 0,
    submitted: n ? Math.min(s.submitted, caps.flow) : 0,
    infall: s.week > 0 ? Math.min(26, Math.round(2 + Math.sqrt(s.week) * 1.6)) : 0,
    seed,
  };
}

/**
 * Each system at the place its id gives it; a system that lands on another is pushed aside, the pair taken in id order
 * so the same directory always draws the same galaxy. Past ten systems each needs less room, since the engine then
 * draws them smaller, so a crowded galaxy keeps its arms rather than piling into a ball.
 */
export function planSystems(systems: GalaxySystem[], now: number, caps: Caps): SystemPlan[] {
  const plans = systems.slice(0, MAX_SYSTEMS).map((s) => planOne(s, now, caps));
  const room = 2.6 * Math.min(1, Math.sqrt(10 / Math.max(1, plans.length)));
  const order = [...plans].sort((a, b) => (a.id < b.id ? -1 : a.id > b.id ? 1 : 0));
  for (let pass = 0; pass < 40; pass++) {
    let moved = false;
    for (let i = 0; i < order.length; i++)
      for (let j = i + 1; j < order.length; j++) {
        const a = order[i];
        const b = order[j];
        const need = (a.beltR + b.beltR) * room;
        let dx = b.x - a.x;
        let dz = b.z - a.z;
        let d = Math.hypot(dx, dz);
        if (d >= need) continue;
        if (d < 1e-3) {
          dx = 1;
          dz = 0;
          d = 1;
        }
        const push = (need - d) / 2 / d;
        a.x -= dx * push;
        a.z -= dz * push;
        b.x += dx * push;
        b.z += dz * push;
        moved = true;
      }
    if (!moved) break;
  }
  return plans;
}
