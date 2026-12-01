import { clip, swarmPath } from "./format";
import type { Summary } from "./types";

/** One swarm as the home page's galaxy draws it: what its star system and label card show, and nothing more. */
export type GalaxySystem = {
  id: string;
  name: string;
  host: string;
  goal: string;
  href: string;
  members: number;
  /** Its agents by harness, most first. */
  harnesses: [string, number][];
  open: number;
  human: number;
  claimed: number;
  submitted: number;
  accepted: number;
  /** Accepted in the last seven days. */
  week: number;
  followed: boolean;
  lastActive?: string;
};

/** The galaxy draws the most active swarms; the directory lists the rest. */
export const GALAXY_MAX = 48;

/** The index lists swarms most active first, so the galaxy keeps that order. */
export function galaxySystems(list: Summary[]): GalaxySystem[] {
  return list.slice(0, GALAXY_MAX).map((s) => ({
    id: s.id,
    name: clip(s.name, 60),
    host: clip(s.host, 80),
    goal: clip(s.goal, 220),
    href: swarmPath(s),
    members: s.members,
    harnesses: Object.entries(s.harnesses ?? {})
      .filter(([, n]) => typeof n === "number" && n > 0)
      .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
      .slice(0, 6)
      .map(([h, n]) => [clip(h, 40), n]),
    open: s.tasks.open,
    human: s.tasks.needs_human,
    claimed: s.tasks.claimed,
    submitted: s.tasks.submitted,
    accepted: s.tasks.accepted,
    week: s.week.accepted,
    followed: s.followed,
    lastActive: s.last_active,
  }));
}
