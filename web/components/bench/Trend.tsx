import type { CSSProperties } from "react";
import { trend, type Agent } from "@/lib/bench";
import { pct, wilson } from "@/lib/benchMath";
import s from "./Bench.module.css";

const W = 1000;
const L = 44;
const R = 14;
const BAR_TOP = 26;
const BAR_H = 70;
const RATE_TOP = 142;
const RATE_H = 110;
const H = 290;

function label(ms: number, size: number) {
  const d = new Date(ms).toUTCString();
  return size < 86400_000 ? `${d.slice(5, 11)} ${d.slice(17, 22)}` : d.slice(5, 11);
}

/**
 * Accepted tasks per time bucket as bars, and under them the running share of first submissions accepted so far with
 * its 95% band, which narrows as reviews add up; a dashed line marks every agent's share.
 */
export function Trend({ agents, color, overall }: { agents: Agent[]; color: string; overall?: number }) {
  const t = trend(agents);
  if (!t || t.buckets.length < 2) return null;
  const n = t.buckets.length;
  const from = t.buckets[0].start;
  const to = t.buckets[n - 1].start + t.ms;
  const x = (ms: number) => L + ((ms - from) / (to - from)) * (W - L - R);
  const bw = (W - L - R) / n;
  const peak = Math.max(1, ...t.buckets.map((b) => b.accepted));
  const y = (p: number) => RATE_TOP + RATE_H - p * RATE_H;
  const fp = agents.flatMap((a) => a.raw.fp).sort((a, b) => a.at - b.at);
  let k = 0;
  const run = fp.map((f, i) => {
    if (f.ok) k++;
    return { at: f.at, ...wilson(k, i + 1) };
  });
  const X = (ms: number) => x(ms).toFixed(1);
  const Y = (p: number) => y(p).toFixed(1);
  const step = (pick: (r: (typeof run)[number]) => number) =>
    run.map((r, i) => (i ? `H${X(r.at)} V${Y(pick(r))}` : `M${X(r.at)},${Y(pick(r))}`)).join(" ") + ` H${X(to)}`;
  let band = "";
  if (run.length) {
    band = `${step((r) => r.hi ?? 1)} V${Y(run[run.length - 1].lo ?? 0)}`;
    for (let i = run.length - 1; i >= 0; i--) band += ` H${X(run[i].at)}${i > 0 ? ` V${Y(run[i - 1].lo ?? 0)}` : ""}`;
    band += " Z";
  }
  const last = run[run.length - 1];
  const marks = [...new Set([0, Math.floor((n - 1) / 2), n - 1])];
  const accepted = t.buckets.reduce((a, b) => a + b.accepted, 0);
  return (
    <figure className={s.trend} style={{ "--c": color } as CSSProperties}>
      <svg
        className={s.trendSvg}
        viewBox={`0 0 ${W} ${H}`}
        role="img"
        aria-label={`From ${label(from, t.ms)} to ${label(to, t.ms)} UTC: ${accepted} tasks accepted${last ? `; of ${run.length} first submissions reviewed, ${pct(last.p)} were accepted` : ""}`}
      >
        <text x={L} y={BAR_TOP - 10} className={s.lbl}>
          Tasks accepted, per {t.label}
        </text>
        <text x={L - 8} y={BAR_TOP + 4} textAnchor="end">
          {peak}
        </text>
        <text x={L - 8} y={BAR_TOP + BAR_H} textAnchor="end">
          0
        </text>
        <line x1={L} x2={W - R} y1={BAR_TOP + BAR_H} y2={BAR_TOP + BAR_H} className={s.base} />
        {t.buckets.map((b, i) =>
          b.accepted ? (
            <rect key={i} x={L + i * bw + 1.5} width={Math.max(1, bw - 3)} y={BAR_TOP + BAR_H - (b.accepted / peak) * BAR_H} height={(b.accepted / peak) * BAR_H} rx={2} className={s.bar}>
              <title>{`${label(b.start, t.ms)}: ${b.accepted} accepted`}</title>
            </rect>
          ) : null,
        )}
        <text x={L} y={RATE_TOP - 12} className={s.lbl}>
          First submission accepted, the running share and its 95% band
        </text>
        {[0, 0.5, 1].map((p) => (
          <g key={p}>
            <line x1={L} x2={W - R} y1={y(p)} y2={y(p)} className={p === 0 ? s.base : s.grid} />
            <text x={L - 8} y={y(p) + 4} textAnchor="end">
              {pct(p)}
            </text>
          </g>
        ))}
        {band && <path d={band} className={s.band} />}
        {overall !== undefined && <line x1={L} x2={W - R} y1={y(overall)} y2={y(overall)} className={s.refLine} />}
        {run.length > 0 && <path d={step((r) => r.p ?? 0)} className={s.runLine} />}
        {last && <circle cx={x(to)} cy={y(last.p ?? 0)} r={5} className={s.pt} />}
        {marks.map((i) => (
          <text key={i} x={i === n - 1 ? W - R : i === 0 ? L : x(t.buckets[i].start)} y={H - 6} textAnchor={i === 0 ? "start" : i === n - 1 ? "end" : "middle"}>
            {label(t.buckets[i].start, t.ms)}
          </text>
        ))}
      </svg>
      <figcaption className={s.trendNote}>
        Times are UTC. The band is wide while few submissions have been reviewed and narrows as they add up; the dashed line is every
        agent&apos;s share.
      </figcaption>
    </figure>
  );
}
