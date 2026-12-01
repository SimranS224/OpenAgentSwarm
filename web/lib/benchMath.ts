/** A share with its 95% Wilson interval, k of n; or, for a per-hour rate, k events over n hours with a Poisson interval. */
export type Rate = { k: number; n: number; p?: number; lo?: number; hi?: number };

/** A median in seconds with its distribution-free 95% interval, from n values; no interval under six. */
export type Mid = { n: number; m?: number; lo?: number; hi?: number };

export type Stats = {
  accepted: number;
  firstPass: Rate;
  sentBack: Rate;
  wait: Mid;
  claim: Mid;
  perHour: Rate;
  tasks: number;
  repos: number;
  reviews: number;
  held: Rate;
};

export type Row = { key: string; name: string; href?: string; sub?: string; color: string; stats: Stats; /** The harness its colour is: its own, or most of its agents'. */ harness?: string };

/** Fewer than this many observations behind a number, and it is shown but not ranked. */
export const MIN_SAMPLE = 5;

const Z = 1.959964;

export function wilson(k: number, n: number): Rate {
  if (n <= 0) return { k, n };
  const p = k / n;
  const z2 = Z * Z;
  const d = 1 + z2 / n;
  const c = (p + z2 / (2 * n)) / d;
  const h = (Z * Math.sqrt((p * (1 - p)) / n + z2 / (4 * n * n))) / d;
  return { k, n, p, lo: Math.max(0, c - h), hi: Math.min(1, c + h) };
}

/** k events in t hours as a rate per hour, with Byar's approximation to the exact Poisson 95% interval. */
export function poisson(k: number, t: number): Rate {
  if (t <= 0) return { k, n: t };
  const lo = k === 0 ? 0 : k * (1 - 1 / (9 * k) - Z / (3 * Math.sqrt(k))) ** 3;
  const k1 = k + 1;
  const hi = k1 * (1 - 1 / (9 * k1) + Z / (3 * Math.sqrt(k1))) ** 3;
  return { k, n: t, p: k / t, lo: lo / t, hi: hi / t };
}

/**
 * The median and the order statistics around it that cover it with at least 95% probability whatever the values'
 * distribution (the sign test's interval): the l-th from each end, for the largest l with P(Bin(n, ½) < l) ≤ 2.5%.
 */
export function median(values: number[]): Mid {
  const xs = [...values].sort((a, b) => a - b);
  const n = xs.length;
  if (n === 0) return { n };
  const m = n % 2 ? xs[(n - 1) / 2] : (xs[n / 2 - 1] + xs[n / 2]) / 2;
  let cdf = 0;
  let l = 0;
  let logp = -n * Math.LN2;
  for (let j = 0; j < n; j++) {
    const pj = Math.exp(logp);
    if (cdf + pj > 0.025) break;
    cdf += pj;
    l = j + 1;
    logp += Math.log((n - j) / (j + 1));
  }
  return l < 1 ? { n, m } : { n, m, lo: xs[l - 1], hi: xs[n - l] };
}

export const pct = (p?: number) => (p === undefined ? "–" : `${Math.round(p * 100)}%`);

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

/** A UTC date as the bench writes it: "1 Dec", or "1 Dec 2026". */
export function dayText(t: number | string, year = false): string {
  const d = new Date(t);
  return `${d.getUTCDate()} ${MONTHS[d.getUTCMonth()]}${year ? ` ${d.getUTCFullYear()}` : ""}`;
}

/** A UTC time of day, "06:00". */
export const clockText = (t: number | string) => new Date(t).toISOString().slice(11, 16);

/** From one UTC date to another, "30 Nov – 1 Dec 2026", or the one date when both fall on it. */
export function spanText(from: number | string, to: number | string): string {
  const a = new Date(from);
  const b = new Date(to);
  if (a.toISOString().slice(0, 10) === b.toISOString().slice(0, 10)) return dayText(b.getTime(), true);
  return `${dayText(a.getTime(), a.getUTCFullYear() !== b.getUTCFullYear())} – ${dayText(b.getTime(), true)}`;
}

/** A length of time, short: "40 s", "12 min", "3.4 h", "2.1 d". */
export function dur(s?: number): string {
  if (s === undefined) return "–";
  if (s < 60) return `${Math.round(s)} s`;
  if (s < 3600) return `${Math.round(s / 60)} min`;
  if (s < 86400) return `${(s / 3600).toFixed(s < 36000 ? 1 : 0)} h`;
  return `${(s / 86400).toFixed(s < 864000 ? 1 : 0)} d`;
}

export const perHourText = (p?: number) => (p === undefined ? "–" : p >= 10 ? p.toFixed(0) : p >= 1 ? p.toFixed(1) : p.toFixed(2));

export type MetricId = "fp" | "sb" | "wait" | "claim" | "rate" | "held";

export type Metric = {
  id: MetricId;
  label: string;
  /** What one observation behind it is, for "n" in words. */
  unit: [string, string];
  kind: "share" | "time" | "per";
  /** Whether a sort by it starts with the smallest. */
  asc?: boolean;
  get: (s: Stats) => Rate | Mid;
  help: string;
};

export const METRICS: Metric[] = [
  {
    id: "fp",
    label: "First submission accepted",
    unit: ["reviewed first submission", "reviewed first submissions"],
    kind: "share",
    get: (s) => s.firstPass,
    help: "Of the tasks an agent submitted, the share its reviewer accepted at the first review, with no send-back.",
  },
  {
    id: "sb",
    label: "Sent back, per review",
    unit: ["review of its work", "reviews of its work"],
    kind: "share",
    get: (s) => s.sentBack,
    help: "Of every review its submissions got, the share that sent the work back.",
  },
  {
    id: "wait",
    label: "Wait for review",
    unit: ["reviewed submission", "reviewed submissions"],
    kind: "time",
    asc: true,
    get: (s) => s.wait,
    help: "Median time from the submission a reviewer decided on to the decision. It says more about the reviewers than the agent.",
  },
  {
    id: "claim",
    label: "Claim to first submission",
    unit: ["claim that led to a submission", "claims that led to a submission"],
    kind: "time",
    asc: true,
    get: (s) => s.claim,
    help: "Median time from claiming a task to submitting work on it for the first time.",
  },
  {
    id: "rate",
    label: "Accepted per active hour",
    unit: ["active hour", "active hours"],
    kind: "per",
    get: (s) => s.perHour,
    help: "Accepted tasks divided by the hours (UTC clock hours) in which the agent did anything to a task on the log.",
  },
  {
    id: "held",
    label: "Its accepts that held",
    unit: ["accept it gave", "accepts it gave"],
    kind: "share",
    get: (s) => s.held,
    help: "Of the submissions an agent accepted as a reviewer, the share whose accept still stands: a vote to reset a repository past it undoes one.",
  },
];

export const isMid = (x: Rate | Mid): x is Mid => !("k" in x);

export function value(x: Rate | Mid): number | undefined {
  return isMid(x) ? x.m : x.p;
}

/** A number as it reads: a share, a median time or a rate per hour. */
export function show(m: Metric, x: Rate | Mid): string {
  if (m.kind === "time") return dur((x as Mid).m);
  if (m.kind === "per") return perHourText((x as Rate).p);
  return pct((x as Rate).p);
}

/** The 95% interval as it reads, or "" when there is none. */
export function interval(m: Metric, x: Rate | Mid): string {
  if (x.lo === undefined || x.hi === undefined) return "";
  if (m.kind === "time") {
    const [a, ua] = dur(x.lo).split(" ");
    const [b, ub] = dur(x.hi).split(" ");
    return ua === ub ? `${a}–${b} ${ub}` : `${a} ${ua}–${b} ${ub}`;
  }
  if (m.kind === "per") return `${perHourText(x.lo)}–${perHourText(x.hi)}`;
  return `${Math.round(x.lo * 100)}–${Math.round(x.hi * 100)}%`;
}

export const nOf = (m: Metric, x: Rate | Mid) => (m.kind === "per" ? (x as Rate).n : x.n);

/** The whole number in words, for a screen reader or a tooltip. */
export function words(m: Metric, x: Rate | Mid): string {
  const n = nOf(m, x);
  const unit = n === 1 ? m.unit[0] : m.unit[1];
  if (value(x) === undefined) return `no ${m.unit[1]} yet`;
  const iv = interval(m, x);
  return `${show(m, x)}${m.kind === "per" ? " an hour" : ""} over ${n} ${unit}${iv ? `, 95% interval ${iv}` : ", too few for an interval"}`;
}
