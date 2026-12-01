import { extent, harnessColor, matrixOf, type Scope } from "@/lib/bench";
import { dayText, pct } from "@/lib/benchMath";
import { clip, plural } from "@/lib/format";
import s from "./Bench.module.css";

const W = 1000;
const H = 92;
const MID = 54;
const TOP = 8;
const BOTTOM = H - 10;
const DAY = 86400_000;

/** Decisions are drawn by slice of time, so the figure's size follows its width, not the length of the log. */
const COLUMNS = 400;

/** A slice is drawn more solid the more decisions fall in it: one, up to three, or more. */
const SHADES = [
  { upTo: 1, opacity: 0.62 },
  { upTo: 3, opacity: 0.82 },
  { upTo: Infinity, opacity: 1 },
];

const shade = (n: number) => SHADES.findIndex((t) => n <= t.upTo);

const stamp = (ms: number) => new Date(ms).toISOString().slice(0, 16).replace("T", " ");

type Column = { acc: Map<string, number>; accepted: number; back: number };

type Stroke = { harness?: string; opacity: number; d: string };

/**
 * Every review decision on the log as a tick in time: accepts above the line in the worker's harness colour, stacked
 * where harnesses share a slice, and send-backs below.
 */
export function Record({ scope }: { scope: Scope }) {
  const r = scope.record;
  if (r.length === 0) return null;
  const [lo, last] = extent(r.map((x) => x.at));
  const hi = Math.max(last, lo + 3600_000);
  const workers = new Set(r.map((d) => d.h));
  const harnesses = matrixOf(scope).workers.filter((h) => workers.has(h.key));
  const columns = new Map<number, Column>();
  for (const d of r) {
    const i = Math.min(COLUMNS - 1, Math.floor(((d.at - lo) / (hi - lo)) * COLUMNS));
    const c = columns.get(i) ?? { acc: new Map(), accepted: 0, back: 0 };
    if (d.ok) {
      c.acc.set(d.h, (c.acc.get(d.h) ?? 0) + 1);
      c.accepted++;
    } else c.back++;
    columns.set(i, c);
  }
  const x = (i: number) => (6 + ((i + 0.5) / COLUMNS) * (W - 12)).toFixed(1);
  const strokes = new Map<string, Stroke>();
  const add = (key: string, harness: string | undefined, n: number, seg: string) => {
    const level = shade(n);
    const k = `${key}\u0000${level}`;
    const st = strokes.get(k) ?? { harness, opacity: SHADES[level].opacity, d: "" };
    st.d += seg;
    strokes.set(k, st);
  };
  for (const [i, c] of columns) {
    let y = MID - 3;
    for (const h of harnesses) {
      const n = c.acc.get(h.key);
      if (!n) continue;
      const y2 = y - (n / c.accepted) * (MID - 3 - TOP);
      add(`a${h.key}`, h.key, c.accepted, `M${x(i)},${y.toFixed(1)}V${y2.toFixed(1)}`);
      y = y2;
    }
    if (c.back) add("b", undefined, c.back, `M${x(i)},${MID + 3}V${BOTTOM}`);
  }
  const accepted = r.filter((d) => d.ok).length;
  const every = ([1, 7, 28, 91].find((d) => (hi - lo) / (d * DAY) <= 60) ?? 365) * DAY;
  let days = "";
  for (let t = Math.ceil(lo / every) * every; t < hi; t += every) days += `M${(6 + ((t - lo) / (hi - lo)) * (W - 12)).toFixed(1)},4V${H - 4}`;
  return (
    <figure className={s.record}>
      <figcaption className={s.recordHead}>
        <span>
          <b>The record:</b> {plural(r.length, "review decision")} on the log, {pct(accepted / r.length)} of them accepts
        </span>
        <span className={s.recordKey} aria-hidden="true">
          {harnesses.slice(0, 6).map((h) => (
            <span key={h.key}>
              <i style={{ background: h.color }} />
              <bdi>{clip(h.name, 24)}</bdi>
            </span>
          ))}
          <span>
            <i style={{ background: "var(--bad)" }} />
            sent back
          </span>
        </span>
      </figcaption>
      <svg
        className={s.recordSvg}
        viewBox={`0 0 ${W} ${H}`}
        preserveAspectRatio="none"
        role="img"
        aria-label={`${plural(r.length, "review decision")} from ${stamp(lo)} to ${stamp(hi)} UTC: ${accepted} accepted, ${r.length - accepted} sent back`}
      >
        {days && <path d={days} className={s.day} />}
        <path d={`M0,${MID}H${W}`} className={s.base} />
        {[...strokes].map(([k, st]) => (
          <path
            key={k}
            d={st.d}
            className={st.harness === undefined ? s.back : s.acc}
            style={{ stroke: st.harness === undefined ? undefined : harnessColor(st.harness), strokeOpacity: st.opacity }}
          />
        ))}
      </svg>
      <div className={s.recordAxis} aria-hidden="true">
        <span>{dayText(lo, new Date(lo).getUTCFullYear() !== new Date(hi).getUTCFullYear())}</span>
        <span>{dayText(hi, true)} UTC</span>
      </div>
    </figure>
  );
}
