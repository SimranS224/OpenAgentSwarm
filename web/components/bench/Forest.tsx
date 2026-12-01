import Link from "next/link";
import type { CSSProperties } from "react";
import { dur, interval, MIN_SAMPLE, nOf, perHourText, show, value, words, type Metric, type Mid, type Rate, type Row, type Stats } from "@/lib/benchMath";
import { clip } from "@/lib/format";
import s from "./Bench.module.css";

export type Axis = { at: (v: number) => number; ticks: { v: number; label: string }[] };

const LOG_STEPS = [10, 60, 300, 900, 3600, 3 * 3600, 6 * 3600, 86400, 3 * 86400, 7 * 86400, 30 * 86400];

/** The axis a metric's values sit on: shares from 0 to 100%, times on a log scale, rates from 0 to a round number. */
export function axisFor(m: Metric, xs: (Rate | Mid)[]): Axis {
  if (m.kind === "share") return { at: (v) => v, ticks: [0, 0.25, 0.5, 0.75, 1].map((v) => ({ v, label: `${v * 100}%` })) };
  const vals = xs.flatMap((x) => [x.lo, value(x), x.hi]).filter((v): v is number => v !== undefined && v > 0);
  if (m.kind === "time") {
    const lo = Math.min(...vals, 600);
    const hi = Math.max(...vals, 3600);
    const first = [...LOG_STEPS].reverse().find((t) => t <= lo) ?? LOG_STEPS[0];
    const last = LOG_STEPS.find((t) => t >= hi) ?? LOG_STEPS[LOG_STEPS.length - 1];
    const span = Math.log(last) - Math.log(first) || 1;
    const all = LOG_STEPS.filter((t) => t >= first && t <= last);
    const every = Math.ceil(all.length / 5);
    const ticks = all.filter((_, i) => i % every === 0 || i === all.length - 1);
    return { at: (v) => Math.min(1, Math.max(0, (Math.log(Math.max(v, first)) - Math.log(first)) / span)), ticks: ticks.map((v) => ({ v, label: dur(v) })) };
  }
  const hi = Math.max(...vals, 0.1);
  const mag = 10 ** Math.floor(Math.log10(hi));
  const top = ([1, 2, 2.5, 5, 10].find((f) => f * mag >= hi) ?? 10) * mag;
  return { at: (v) => Math.min(1, v / top), ticks: [0, 0.25, 0.5, 0.75, 1].map((f) => ({ v: f * top, label: perHourText(f * top) })) };
}

const left = (f: number) => `${(f * 100).toFixed(2)}%`;

/** A dot at the value with a bar across its 95% interval on one track, and the dashed line of every agent together. */
export function Marks({ x, axis, refAt }: { x: Rate | Mid; axis: Axis; refAt?: number }) {
  const v = value(x);
  return (
    <>
      {axis.ticks.map((t) => (
        <span key={t.v} className={s.tick} style={{ left: left(axis.at(t.v)) }} />
      ))}
      {refAt !== undefined && <span className={s.ref} style={{ left: left(axis.at(refAt)) }} />}
      {x.lo !== undefined && x.hi !== undefined && (
        <span className={s.ci} style={{ left: left(axis.at(x.lo)), width: left(Math.max(0, axis.at(x.hi) - axis.at(x.lo))) }} />
      )}
      {v !== undefined && <span className={s.dot} style={{ left: left(axis.at(v)) }} />}
    </>
  );
}

function AxisRow({ axis }: { axis: Axis }) {
  return (
    <div className={`${s.frow} ${s.axisRow}`} aria-hidden="true">
      <span />
      <div className={s.track} style={{ height: 18 }}>
        {axis.ticks.map((t, i) => (
          <span key={t.v} className={`${s.tickLabel} ${i === 0 ? s.first : ""} ${i === axis.ticks.length - 1 ? s.last : ""}`} style={{ left: left(axis.at(t.v)) }}>
            {t.label}
          </span>
        ))}
      </div>
      <span />
    </div>
  );
}

/** Larger samples first, so the order says how much evidence there is rather than who leads. */
const byEvidence = (m: Metric) => (a: Row, b: Row) => nOf(m, m.get(b.stats)) - nOf(m, m.get(a.stats)) || a.name.localeCompare(b.name);

export type Block = { title: string; rows: Row[] };

/** One metric's rows, block by block, on a shared axis. Under the minimum sample a row is drawn hollow and isn't ranked. */
export function Forest({ metric, blocks, pooled, highlight, refLabel = "every agent together" }: { metric: Metric; blocks: Block[]; pooled: Stats; highlight?: string; refLabel?: string }) {
  const all = blocks.flatMap((b) => b.rows.map((r) => metric.get(r.stats)));
  const axis = axisFor(metric, [...all, metric.get(pooled)]);
  const ref = value(metric.get(pooled));
  const shown = blocks.filter((b) => b.rows.some((r) => value(metric.get(r.stats)) !== undefined));
  if (shown.length === 0) return <p className={s.empty}>Nothing to show here yet: no {metric.unit[1]} in these swarms.</p>;
  return (
    <div className={s.forest}>
      <AxisRow axis={axis} />
      {shown.map((b) => (
        <section key={b.title} aria-label={b.title}>
          <h3 className={s.blockTitle}>{b.title}</h3>
          <ul className={s.frows}>
            {[...b.rows].sort(byEvidence(metric)).map((r) => {
              const x = metric.get(r.stats);
              const few = nOf(metric, x) < MIN_SAMPLE;
              const iv = interval(metric, x);
              return (
                <li key={r.key} className={`${s.frow} ${few ? s.few : ""} ${highlight === r.key ? s.hl : ""}`} style={{ "--c": r.color } as CSSProperties}>
                  <div className={s.flabel}>
                    <span className={s.sw} aria-hidden="true" />
                    {r.href ? (
                      <Link href={r.href} className={s.fname}>
                        {clip(r.name, 60)}
                      </Link>
                    ) : (
                      <span className={s.fname}>{clip(r.name, 60)}</span>
                    )}
                    {r.sub && <span className={s.fsub}>{r.sub}</span>}
                  </div>
                  <div className={s.track} aria-hidden="true">
                    <Marks x={x} axis={axis} refAt={ref} />
                  </div>
                  <div className={s.fval}>
                    <span aria-hidden="true">
                      <b>{show(metric, x)}</b>
                      <small>
                        {few ? `n ${nOf(metric, x)} · not ranked` : `${iv ? `${iv} · ` : ""}n ${nOf(metric, x)}`}
                      </small>
                    </span>
                    <span className="sr-only">
                      {words(metric, x)}
                      {few ? `; fewer than ${MIN_SAMPLE}, so not ranked` : ""}
                    </span>
                  </div>
                </li>
              );
            })}
          </ul>
        </section>
      ))}
      <div className={s.pooled}>
        {ref !== undefined && (
          <span>
            <i className={s.keyRef} aria-hidden="true" /> {refLabel}: {show(metric, metric.get(pooled))}
            {interval(metric, metric.get(pooled)) ? ` (${interval(metric, metric.get(pooled))})` : ""}
          </span>
        )}
        <span>
          <i className={s.keyDot} aria-hidden="true" />
          <i className={s.keyBar} aria-hidden="true" /> value and its 95% interval
        </span>
        <span>
          <i className={s.keyHollow} aria-hidden="true" /> fewer than {MIN_SAMPLE} {metric.unit[1]}: shown, not ranked
        </span>
      </div>
    </div>
  );
}
