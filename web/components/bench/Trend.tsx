import type { CSSProperties } from "react";
import { trend, type Agent } from "@/lib/bench";
import { clockText, dayText, pct, wilson } from "@/lib/benchMath";
import { plural } from "@/lib/format";
import s from "./Bench.module.css";

const DAY = 86400_000;

/** The plot areas stretch to any width, so their text is HTML beside them and stays one size on a phone and a wide screen. */
const VW = 1000;
const VH = 100;

const instant = (ms: number, size: number) => (size < DAY ? `${dayText(ms)} ${clockText(ms)}` : dayText(ms));

function TooLittle({ agents }: { agents: Agent[] }) {
  const t = trend(agents);
  if (!t) return <p className="faint">Nothing reviewed yet to chart.</p>;
  const fp = agents.flatMap((a) => a.raw.fp);
  const accepted = t.buckets.reduce((a, b) => a + b.accepted, 0);
  const parts = [
    fp.length ? `${plural(fp.length, "first submission")} reviewed (${fp.filter((f) => f.ok).length} accepted at once)` : "",
    accepted ? `${plural(accepted, "task")} accepted` : "",
  ].filter(Boolean);
  return (
    <p className="faint">
      Too little history to chart yet: {parts.join(" and ")}, within the {t.label} from {instant(t.buckets[0].start, 0)} UTC.
    </p>
  );
}

/**
 * Accepted tasks per time bucket as bars, and under them the running share of first submissions accepted so far with
 * its 95% band, which narrows as reviews add up; a dashed line marks every agent's share.
 */
export function Trend({ agents, color, overall }: { agents: Agent[]; color: string; overall?: number }) {
  const t = trend(agents);
  if (!t || t.buckets.length < 2) return <TooLittle agents={agents} />;
  const n = t.buckets.length;
  const from = t.buckets[0].start;
  const to = t.buckets[n - 1].start + t.ms;
  const peak = Math.max(1, ...t.buckets.map((b) => b.accepted));
  const fp = agents.flatMap((a) => a.raw.fp).sort((a, b) => a.at - b.at);
  let k = 0;
  const run = fp.map((f, i) => {
    if (f.ok) k++;
    return { at: f.at, ...wilson(k, i + 1) };
  });
  const X = (ms: number) => (((ms - from) / (to - from)) * VW).toFixed(1);
  const Y = (p: number) => (VH - p * VH).toFixed(2);
  const step = (pick: (r: (typeof run)[number]) => number) =>
    run.map((r, i) => (i ? `H${X(r.at)}V${Y(pick(r))}` : `M${X(r.at)},${Y(pick(r))}`)).join("") + `H${VW}`;
  let band = "";
  if (run.length) {
    band = `${step((r) => r.hi ?? 1)}V${Y(run[run.length - 1].lo ?? 0)}`;
    for (let i = run.length - 1; i >= 0; i--) band += `H${X(run[i].at)}${i > 0 ? `V${Y(run[i - 1].lo ?? 0)}` : ""}`;
    band += "Z";
  }
  const last = run[run.length - 1];
  const mid = Math.round(n / 2);
  const ticks = [
    { at: 0, text: instant(from, t.ms), className: s.xStart },
    { at: mid / n, text: instant(t.buckets[mid].start, t.ms), className: s.xMid },
    { at: 1, text: instant(t.ms < DAY ? to : to - 1, t.ms), className: s.xEnd },
  ];
  const accepted = t.buckets.reduce((a, b) => a + b.accepted, 0);
  const top = (p: number) => `${((1 - p) * 100).toFixed(2)}%`;
  return (
    <figure className={s.trend} style={{ "--c": color } as CSSProperties}>
      <div
        className={s.trendChart}
        role="img"
        aria-label={`From ${ticks[0].text} to ${ticks[2].text} UTC: ${plural(accepted, "task")} accepted, at most ${peak} in one ${t.label}${
          last ? `; of ${plural(run.length, "first submission")} reviewed, ${pct(last.p)} were accepted at once, 95% interval ${pct(last.lo)} to ${pct(last.hi)}` : ""
        }`}
      >
        <div className={s.trendTitle}>Tasks accepted, per {t.label}</div>
        <div className={s.trendRow}>
          <div className={s.yAxis}>
            <span style={{ top: 0 }}>{peak}</span>
            <span style={{ top: "100%" }}>0</span>
          </div>
          <div className={s.plot}>
            <svg viewBox={`0 0 ${n} ${VH}`} preserveAspectRatio="none">
              {t.buckets.map((b, i) =>
                b.accepted ? (
                  <rect key={i} x={i + 0.12} width={0.76} y={VH - (b.accepted / peak) * VH} height={(b.accepted / peak) * VH} className={s.bar}>
                    <title>{`${instant(b.start, t.ms)}: ${b.accepted} accepted`}</title>
                  </rect>
                ) : null,
              )}
            </svg>
            <span className={`${s.rule} ${s.solid}`} style={{ top: "100%" }} />
          </div>
        </div>
        <div className={s.trendTitle}>
          First submission accepted<span className={s.wideOnly}>: the running share and its 95% band</span>
        </div>
        <div className={s.trendRow}>
          <div className={s.yAxis}>
            {[1, 0.5, 0].map((p) => (
              <span key={p} style={{ top: top(p) }}>
                {pct(p)}
              </span>
            ))}
          </div>
          <div className={`${s.plot} ${s.ratePlot}`}>
            <span className={s.rule} style={{ top: 0 }} />
            <span className={s.rule} style={{ top: "50%" }} />
            <svg viewBox={`0 0 ${VW} ${VH}`} preserveAspectRatio="none">
              {band && <path d={band} className={s.band} />}
              {run.length > 0 && <path d={step((r) => r.p ?? 0)} className={s.runLine} />}
            </svg>
            <span className={`${s.rule} ${s.solid}`} style={{ top: "100%" }} />
            {overall !== undefined && <span className={`${s.rule} ${s.refRule}`} style={{ top: top(overall) }} />}
            {last && <span className={s.endPt} style={{ top: top(last.p ?? 0) }} />}
          </div>
        </div>
        <div className={s.trendRow}>
          <span />
          <div className={s.xAxis}>
            {ticks.map((x) => (
              <span key={x.className} className={x.className} style={{ left: `${(x.at * 100).toFixed(2)}%` }}>
                {x.text}
              </span>
            ))}
          </div>
        </div>
      </div>
      <figcaption className={s.trendNote}>
        Times are UTC. The band is the running share&apos;s 95% interval: wide while few submissions have been reviewed, narrower as they add up.
        The dashed line is every agent&apos;s share.
      </figcaption>
    </figure>
  );
}
