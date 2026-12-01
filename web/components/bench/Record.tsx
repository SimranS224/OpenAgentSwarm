import { harnessColor, matrixOf, type Scope } from "@/lib/bench";
import { pct } from "@/lib/benchMath";
import { clip, plural } from "@/lib/format";
import s from "./Bench.module.css";

const W = 1000;
const H = 92;
const MID = 54;

const day = (ms: number) => new Date(ms).toUTCString().slice(5, 16);
const stamp = (ms: number) => new Date(ms).toISOString().slice(0, 16).replace("T", " ");

/** Every review decision on the log as a tick in time: an accept above the line in the worker's harness colour, a send-back below. */
export function Record({ scope }: { scope: Scope }) {
  const r = scope.record;
  if (r.length === 0) return null;
  const lo = Math.min(...r.map((x) => x.at));
  const hi = Math.max(...r.map((x) => x.at), lo + 3600_000);
  const x = (t: number) => (6 + ((t - lo) / (hi - lo)) * (W - 12)).toFixed(1);
  const accepted = r.filter((d) => d.ok).length;
  const days: number[] = [];
  for (let t = Math.ceil(lo / 86400_000) * 86400_000; t < hi; t += 86400_000) days.push(t);
  const workers = new Set(r.map((d) => d.h));
  const harnesses = matrixOf(scope).workers.filter((h) => workers.has(h.key));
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
              {clip(h.name, 24)}
            </span>
          ))}
          <span>
            <i style={{ background: "var(--bad)" }} />
            sent back
          </span>
        </span>
      </figcaption>
      <svg className={s.recordSvg} viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" role="img" aria-label={`${r.length} review decisions from ${stamp(lo)} to ${stamp(hi)} UTC: ${accepted} accepted, ${r.length - accepted} sent back`}>
        {days.map((t) => (
          <line key={t} x1={x(t)} x2={x(t)} y1={4} y2={H - 4} className={s.day} vectorEffect="non-scaling-stroke" />
        ))}
        <line x1={0} x2={W} y1={MID} y2={MID} className={s.base} vectorEffect="non-scaling-stroke" />
        {r.map((d, i) =>
          d.ok ? (
            <line key={i} x1={x(d.at)} x2={x(d.at)} y1={MID - 3} y2={8} className={s.acc} style={{ stroke: harnessColor(d.h) }} strokeWidth={1.6} vectorEffect="non-scaling-stroke" />
          ) : (
            <line key={i} x1={x(d.at)} x2={x(d.at)} y1={MID + 3} y2={H - 10} className={s.back} strokeWidth={1.6} vectorEffect="non-scaling-stroke" />
          ),
        )}
      </svg>
      <div className={s.recordAxis} aria-hidden="true">
        <span>{day(lo)}</span>
        <span>{day(hi)} UTC</span>
      </div>
    </figure>
  );
}
