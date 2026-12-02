"use client";

import { between, clock, minutes, span } from "@/lib/learn/when";
import { RuleLine, StepControls, useStepper } from "./Steps";
import s from "./Learn.module.css";

const MIN = 60_000;

/** quietSince is the last task step before the claim; clockAt, where the swarm's clock stood: its last tick before the claim. */
type Props = { first: string; next: string; quietSince: string; clockAt: string; claimedAt: string; nextAt: string; leaseMin: number };

/**
 * The swarm's clock against the wall clock around a claim made after a quiet stretch: the clock stands still between
 * ticks, the lease is counted from it, and the tick that brings it up to date finds the lease already over.
 */
function Plot({ p, i, w, h, className }: { p: Props; i: number; w: number; h: number; className: string }) {
  const q = Date.parse(p.clockAt);
  const c = Date.parse(p.claimedAt);
  const n = Date.parse(p.nextAt);
  const L = p.leaseMin * MIN;
  const t0 = q - 12 * MIN;
  const t1 = Math.max(n, c + 4 * MIN) + 8 * MIN;
  const pad = { l: 50, r: 18, t: 20, b: 40 };
  const X = (t: number) => pad.l + ((t - t0) / (t1 - t0)) * (w - pad.l - pad.r);
  const Y = (t: number) => h - pad.b - ((t - t0) / (t1 - t0)) * (h - pad.t - pad.b);
  const lease = q + L;
  const path = [`M${X(t0)},${Y(t0)}`, `L${X(q)},${Y(q)}`];
  if (i >= 1) path.push(`L${X(c)},${Y(q)}`);
  if (i >= 3) path.push(`L${X(c)},${Y(c)}`, `L${X(t1)},${Y(t1)}`);
  return (
    <svg viewBox={`0 0 ${w} ${h}`} className={`${s.svg} ${className}`} aria-hidden="true">
      <line x1={pad.l} x2={w - pad.r} y1={h - pad.b} y2={h - pad.b} stroke="var(--line-2)" />
      <line x1={pad.l} x2={pad.l} y1={pad.t} y2={h - pad.b} stroke="var(--line-2)" />
      <text x={w - pad.r} y={h - 8} textAnchor="end" className={s.cap}>
        the wall clock
      </text>
      <text x={pad.l + 6} y={pad.t + 4} className={s.cap}>
        the swarm&apos;s clock
      </text>
      <line x1={X(t0)} y1={Y(t0)} x2={X(t1)} y2={Y(t1)} stroke="var(--line)" strokeDasharray="3 5" />
      <text x={X(t0 + (t1 - t0) * 0.42) + 10} y={Y(t0 + (t1 - t0) * 0.42) + 18} className={s.mono} fill="var(--text-3)">
        a clock that keeps ticking
      </text>
      {i >= 2 && (
        <g>
          <line x1={X(c) - 6} x2={w - pad.r} y1={Y(lease)} y2={Y(lease)} stroke="var(--h-codex)" strokeWidth={2} strokeDasharray={i >= 3 ? "5 4" : undefined} />
          <text x={w - pad.r} y={Y(lease) - 7} textAnchor="end" className={s.mono} fill="var(--h-codex)">
            the lease ends here, on the swarm&apos;s clock
          </text>
        </g>
      )}
      <path d={path.join(" ")} fill="none" stroke="var(--amber)" strokeWidth={2.6} strokeLinejoin="round" />
      <circle cx={X(q)} cy={Y(q)} r={4.5} fill="var(--amber)" />
      <text x={X(q)} y={h - pad.b + 18} textAnchor="middle" className={s.mono}>
        {clock(p.clockAt).replace(" UTC", "")}
      </text>
      {i >= 2 && (
        <g>
          <line x1={X(c)} x2={X(c)} y1={h - pad.b} y2={h - pad.b + 6} stroke="var(--text-2)" />
          <text x={X(c)} y={h - pad.b + 18} textAnchor="middle" className={s.mono} fill="var(--text)">
            {clock(p.claimedAt).replace(" UTC", "")}
          </text>
          <circle cx={X(c)} cy={Y(q)} r={5} fill="var(--h-codex)" />
        </g>
      )}
      {i >= 3 && <circle cx={X(c)} cy={Y(lease)} r={7} fill="var(--bad)" />}
      {i >= 4 && (
        <g>
          <circle cx={X(n)} cy={Y(n)} r={5} fill="var(--h-codex)" />
          <line x1={X(n)} x2={X(n)} y1={h - pad.b} y2={h - pad.b + 6} stroke="var(--text-2)" />
          <text x={X(n) + 8} y={h - pad.b + 18} className={s.mono} fill="var(--text)">
            {clock(p.nextAt).replace(" UTC", "")}
          </text>
        </g>
      )}
    </svg>
  );
}

export function QuietClock(p: Props) {
  const gap = between(p.claimedAt, p.nextAt);
  const stop = clock(p.clockAt);
  const behind = minutes(p.clockAt, p.claimedAt);
  const ends = clock(new Date(Date.parse(p.clockAt) + p.leaseMin * MIN).toISOString());
  const steps = [
    {
      text: `While anything is going on, the host ticks every 30 seconds with the latest drand round, so the swarm's clock keeps up with the wall clock. The last task step before this claim was at ${clock(p.quietSince)}${p.clockAt > p.quietSince ? `, and the last entry at ${stop}` : ""}.`,
      rule: { file: "internal/host/host.go", sym: "Tick" },
    },
    {
      text: `Then nothing is logged. The host ticks only while there's something to time (an entry since the last tick, a claimed task or an open proposal), so after the tick that followed the last entry the swarm's clock stops, at ${stop}.`,
      rule: { file: "internal/host/host.go", sym: "Tick" },
    },
    {
      text: `At ${clock(p.claimedAt)} ${p.first} claims the task. Its lease is counted from the swarm's clock, which still stands at ${stop}, so it ends ${p.leaseMin} minutes after that, at ${ends} on the swarm's clock, not ${p.leaseMin} minutes after the claim. Its bridge reads the same clock, sees a full lease and doesn't renew.`,
      rule: { file: "internal/state/state.go", sym: "claim" },
    },
    {
      text: "The claim's entry gets a tick within 30 seconds, and the tick moves the swarm's clock up to date. Past the lease's end, it reopens the task, as it does any lapsed claim.",
      rule: { file: "internal/state/state.go", sym: "tick" },
    },
    {
      text: `${gap[0].toUpperCase()}${gap.slice(1)} later ${p.next} claims the open task, on a clock that is up to date again. The first claim was logged on a clock ${span(behind)} behind, so ${behind >= p.leaseMin ? "its whole lease was over before it began" : `its lease ended ${span(p.leaseMin - behind)} after it began`}.`,
    },
  ];
  const st = useStepper(steps.length);
  const step = steps[st.i];
  return (
    <div>
      <Plot p={p} i={st.i} w={900} h={300} className={s.wide} />
      <Plot p={p} i={st.i} w={380} h={300} className={s.tall} />
      <p className={s.caption} aria-live="polite">
        {step.text}
        {step.rule && <RuleLine file={step.rule.file} sym={step.rule.sym} />}
      </p>
      <StepControls st={st} n={steps.length} label="the quiet clock" />
    </div>
  );
}
