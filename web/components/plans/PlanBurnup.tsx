import type { BurnPoint } from "@/lib/planmap";
import s from "./Plans.module.css";

const W = 1000;
const day = (ms: number) => new Date(ms).toUTCString().slice(5, 11);
const stamp = (ms: number) => new Date(ms).toISOString().slice(0, 16).replace("T", " ");

/** The point each stretch of `n` across the chart ends on: a step chart drawn finer than its pixels only adds bytes. */
function thin(pts: BurnPoint[], x: (ms: number) => number, n: number): BurnPoint[] {
  const out: BurnPoint[] = [];
  let at = -1;
  for (const p of pts) {
    const k = Math.min(n - 1, Math.floor((x(p.at) / W) * n));
    if (k === at) out[out.length - 1] = { ...p, at: out[out.length - 1].at };
    else out.push(p);
    at = k;
  }
  return out;
}

/** A step line through the points, as an SVG path in the chart's own units; a point that doesn't move it is left out. */
function line(pts: BurnPoint[], x: (ms: number) => number, y: (n: number) => number, v: (p: BurnPoint) => number, end: number) {
  let cur = y(v(pts[0]));
  let d = `M${x(pts[0].at)} ${cur}`;
  for (let i = 1; i < pts.length; i++) {
    const next = y(v(pts[i]));
    if (next === cur) continue;
    d += `H${x(pts[i].at)}V${next}`;
    cur = next;
  }
  return `${d}H${x(end)}`;
}

/** The area between two step lines, the upper first. */
function band(pts: BurnPoint[], x: (ms: number) => number, y: (n: number) => number, hi: (p: BurnPoint) => number, lo: (p: BurnPoint) => number, end: number) {
  let cur = y(lo(pts[pts.length - 1]));
  let back = `V${cur}`;
  for (let i = pts.length - 1; i > 0; i--) {
    const next = y(lo(pts[i - 1]));
    if (next === cur) continue;
    back += `H${x(pts[i].at)}V${next}`;
    cur = next;
  }
  return `${line(pts, x, y, hi, end)}${back}H${x(pts[0].at)}Z`;
}

/**
 * A plan's burn-up: how many steps it had over time (the line), how many were accepted (amber) and waiting for review
 * (violet) below it. The shapes stretch to any width; the labels are HTML beside them, so they stay legible on a phone.
 */
export function PlanBurnup({ points: all, now, height = 200, mini, label }: { points: BurnPoint[]; now: number; height?: number; mini?: boolean; label: string }) {
  if (all.length === 0) return mini ? null : <p className="faint">No steps have a time yet.</p>;
  const H = height;
  const t0 = all[0].at;
  const end = Math.max(now, all[all.length - 1].at);
  const span = Math.max(1, end - t0);
  const peak = Math.max(1, ...all.map((p) => p.scope));
  const pad = mini ? 2 : 8;
  // A card's chart is about 120 px wide and the full one at most about 1,100: a point per 2 px, in whole units.
  const x = (ms: number) => Math.round(((ms - t0) / span) * W);
  const y = (n: number) => Math.round((H - pad - (n / peak) * (H - pad * 2)) * 10) / 10;
  const points = thin(all, x, mini ? 60 : 500);
  const last = all[all.length - 1];
  const summary = `${label}: ${last.accepted} of ${last.scope} steps accepted${last.review ? `, ${last.review} in review` : ""}, from ${stamp(t0)} UTC to now.`;
  const shapes = (
    <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" className={mini ? s.miniSvg : s.burnSvg} role="img" aria-label={summary}>
      {!mini && [0.25, 0.5, 0.75].map((f) => <line key={f} x1={0} x2={W} y1={y(peak * f)} y2={y(peak * f)} className={s.grid} />)}
      <path d={band(points, x, y, (p) => p.scope, () => 0, end)} className={s.scopeArea} />
      <path d={band(points, x, y, (p) => p.accepted + p.review, (p) => p.accepted, end)} className={s.reviewArea} />
      <path d={band(points, x, y, (p) => p.accepted, () => 0, end)} className={s.doneArea} />
      <path d={line(points, x, y, (p) => p.scope, end)} className={s.scopeLine} vectorEffect="non-scaling-stroke" />
      <path d={line(points, x, y, (p) => p.accepted, end)} className={s.doneLine} vectorEffect="non-scaling-stroke" />
      {!mini && <Columns points={all} t0={t0} end={end} x={x} H={H} />}
    </svg>
  );
  if (mini) return shapes;
  return (
    <figure className={s.burn}>
      <div className={s.burnPlot}>
        <div className={s.yAxis} aria-hidden="true">
          <span>{peak}</span>
          {peak % 2 === 0 && <span>{peak / 2}</span>}
          <span>0</span>
        </div>
        <div className={s.burnBox}>{shapes}</div>
      </div>
      <div className={s.xAxis} aria-hidden="true">
        <span>{day(t0)}</span>
        {span > 2 * 86400_000 && <span>{day(t0 + span / 2)}</span>}
        <span>now</span>
      </div>
      <figcaption className={s.burnKey}>
        <span><i className={s.keyScope} />steps {last.scope}</span>
        <span><i className={s.keyDone} />accepted {last.accepted}</span>
        <span><i className={s.keyReview} />in review {last.review}</span>
        <span className="sr-only">{summary}</span>
      </figcaption>
    </figure>
  );
}

/** Hover targets: a column per stretch of time, each naming where the plan stood at its end. */
function Columns({ points, t0, end, x, H }: { points: BurnPoint[]; t0: number; end: number; x: (ms: number) => number; H: number }) {
  const n = Math.min(60, Math.max(8, points.length));
  const step = (end - t0) / n;
  const cols = [];
  let k = 0;
  for (let i = 0; i < n; i++) {
    const to = t0 + step * (i + 1);
    while (k + 1 < points.length && points[k + 1].at <= to) k++;
    const p = points[k];
    cols.push(
      <rect key={i} x={x(t0 + step * i)} y={0} width={Math.max(0.5, x(to) - x(t0 + step * i))} height={H} className={s.col}>
        <title>{`${stamp(to)} UTC: ${p.accepted} of ${p.scope} accepted${p.review ? `, ${p.review} in review` : ""}`}</title>
      </rect>,
    );
  }
  return <g>{cols}</g>;
}
