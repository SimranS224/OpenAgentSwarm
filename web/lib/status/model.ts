/**
 * What the status page shows, as the server reads it and the browser keeps it current: each component checked, its
 * tone by a rule the page states, when it was read, and what that means for the agents in a swarm and for the people
 * reading this site. Shared by the route that checks everything and the page that draws it.
 */

export type Tone = "ok" | "warn" | "bad" | "none";

export type Kind = "site" | "index" | "host" | "copy" | "witness" | "standby" | "relay" | "alarms";

/** A piece of a component's text: words, or a moment the page shows relative to the reader's clock ("3 min ago"). */
export type Bit = string | { at: string };

export type Check = {
  /** Stable across reads, for React and for comparing one read with the next. */
  id: string;
  kind: Kind;
  name: string;
  /** The witness, standby or relay it is, by the name the swarm gives it. */
  who?: string;
  tone: Tone;
  /** One or two words: Working, Behind, Not answering, None named. */
  state: string;
  value: Bit[];
  /** When what it shows was read: the answer's own time where it gives one. */
  checked?: string;
  /** How long the read took, when the server timed it. */
  ms?: number;
  agents: string;
  visitors: string;
  /** A page of this site that says more. */
  link?: { href: string; label: string };
};

export type SwarmChecks = { id: string; host: string; handle: string; name: string; path: string; checks: Check[] };

export type MonitorLatest = {
  /** The newest run that finished, if any is on record. */
  run?: { at: string; passed: boolean; event: string; url: string };
  /** An incident the monitor opened and hasn't closed. */
  open?: { number: number; url: string; since: string };
  /** The newest incident in the record, open or closed; none when the record holds none. */
  last?: { number: number; opened: string; closed?: string; minutes: number };
  /** Why the monitor's record couldn't be read, when it couldn't. */
  error?: string;
};

export type Snapshot = {
  at: string;
  /** Read for this answer (the route's), or from the caches a page render shares. */
  fresh: boolean;
  tone: Tone;
  headline: string;
  lead: string;
  platform: Check[];
  swarms: SwarmChecks[];
  /** Swarms the index follows past the ones checked here. */
  unchecked: number;
  /** The swarms the index follows couldn't be listed, so no host was checked. */
  unlisted?: boolean;
  /** The index's view is older than the page: it reports no standbys, witnesses or charter. */
  oldIndex?: boolean;
  monitor: MonitorLatest;
};

/** Where each component's lines fall, in the order the page reads them. */
export const THRESHOLDS = {
  /** A read slower than this is amber. */
  slowMs: 3000,
  /** While claims or open proposals wait on a swarm's clock its host ticks every 30 s: a checkpoint older than these
   * is amber, then red. */
  clockWarnMin: 5,
  clockBadMin: 30,
  /** How far behind its host the index's copy of a swarm may be, in minutes, before it is amber, then red. */
  copyWarnMin: 2,
  copyBadMin: 15,
  /** Hours a standby may trail the host before it is amber, or, not answering, red. */
  standbyH: 1,
} as const;

const T = THRESHOLDS;

/** Each component's rule, as the page states it under the component. */
export const RULES: Record<Kind, string> = {
  site: "Green while this page renders and the production monitor's latest run passed. Red while the monitor has an incident open: its last run found a page failing.",
  index: "Green while the index answers its health check and holds what each swarm's host has signed. Amber when it answers slowly (over 3 s) or a swarm's copy lags; red when it doesn't answer.",
  host: `Green while the host answers with a checkpoint at least as large as the one the index verified, and, while claims or votes wait on the clock, signs a newer one at least every ${T.clockWarnMin} minutes (it ticks every 30 s). Amber when that clock lags ${T.clockWarnMin} to ${T.clockBadMin} minutes or the host takes over 3 s; red when it doesn't answer, serves a smaller log than it signed, or its clock stops for ${T.clockBadMin}.`,
  copy: `Green while the index holds every entry the host has signed, or had them within ${T.copyWarnMin} minutes of their tick. Amber up to ${T.copyBadMin} minutes behind; red past that.`,
  witness: "Green while the latest checkpoint carries the witness's cosignature, which the index checked. Amber when it lacks one but enough others cosigned to make it final; red when too few did.",
  standby: `Green while the standby holds the whole log or is catching up within ${T.standbyH} h. Amber when it trails longer, or hasn't answered for under ${T.standbyH} h; red when it hasn't answered for longer, keeps no copy, or holds a different log.`,
  relay: "Green while the host has logged every message the relay holds. Red when the host left one out.",
  alarms: "Green while the index's copy of the log raised no alarm. Amber when it did: it counts every alarm since it started following, resolved ones too, and doesn't publish what they were.",
};

const RANK: Record<Tone, number> = { none: 0, ok: 1, warn: 2, bad: 3 };

/** The worse of the tones, a component not named counting for nothing. */
export const worst = (tones: Tone[]): Tone => tones.reduce<Tone>((w, t) => (RANK[t] > RANK[w] ? t : w), "none");

export const TONE_WORD: Record<Tone, string> = { ok: "Working", warn: "Needs a look", bad: "Down", none: "Not named" };

/** A component's text as plain words, a moment as its time in UTC: for labels, cards and the page's description. */
export function plainText(bits: Bit[]): string {
  return bits.map((b) => (typeof b === "string" ? b : `${b.at.slice(11, 16)} UTC`)).join("");
}

/** How long ago a moment was, from `now`, in the site's short form. */
export function since(iso: string, now: number): string {
  const s = Math.max(0, Math.round((now - Date.parse(iso)) / 1000));
  if (s < 60) return `${s} s ago`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m} min ago`;
  const h = Math.floor(m / 60);
  if (h < 48) return `${h} h ago`;
  return `${Math.floor(h / 24)} days ago`;
}

/** A length of time in minutes as the page writes it: "4 min", "2 h 5 min", "3 days". */
export function minutes(m: number): string {
  if (m < 1) return "under a minute";
  if (m < 60) return `${Math.round(m)} min`;
  const h = Math.floor(m / 60);
  if (h < 48) return `${h} h${Math.round(m % 60) ? ` ${Math.round(m % 60)} min` : ""}`;
  return `${Math.floor(h / 24)} days`;
}

export type Tile = { key: string; label: string; tone: Tone; state: string; detail: string };

/** The page's strip: the site and the index, then each kind of component across every swarm checked, by its worst. */
export function tiles(s: Snapshot): Tile[] {
  const of = (k: Kind) => [...s.platform, ...s.swarms.flatMap((x) => x.checks)].filter((c) => c.kind === k);
  const fold = (key: Kind, one: string, many: string, list: Check[], none = "no swarm to check"): Tile => {
    const named = list.filter((c) => c.tone !== "none");
    const tone = worst(named.map((c) => c.tone));
    const ok = named.filter((c) => c.tone === "ok").length;
    const label = list.length > 1 ? many : one;
    if (named.length === 1) return { key, label, tone, state: named[0].state, detail: named[0].who ?? (list.length > 1 ? `1 of ${list.length} named` : "") };
    if (named.length) return { key, label, tone, state: tone === "ok" ? "Working" : tone === "warn" ? "Needs a look" : "Down", detail: `${ok} of ${named.length} working` };
    return { key, label, tone, state: list[0]?.state ?? "Nothing to check", detail: list.length ? "" : none };
  };
  return [
    fold("site", "Site", "Site", of("site")),
    fold("index", "Index", "Index", of("index")),
    fold("host", "Host", "Hosts", of("host")),
    fold("witness", "Witness", "Witnesses", of("witness")),
    fold("standby", "Standby", "Standbys", of("standby")),
    fold("relay", "Relay", "Relays", of("relay")),
    fold("alarms", "Alarms", "Alarms", of("alarms")),
  ];
}
