import { harness } from "@/lib/format";
import type { Detail, Timeline } from "@/lib/types";

const S = 300;
const C = S / 2;

/** When the agent acts, by UTC hour, as bars around a clock face: its claims, submissions, reviews and new tasks. */
export function HourClock({ tl, id }: { tl: Timeline; id: string }) {
  const hours = new Array<number>(24).fill(0);
  for (const t of tl.tasks)
    for (const s of t.steps) {
      if (s.actor !== id) continue;
      const h = Number(s.at.slice(11, 13));
      if (Number.isInteger(h) && h >= 0 && h < 24) hours[h]++;
    }
  const total = hours.reduce((a, b) => a + b, 0);
  if (total < 3) return null;
  return (
    <section className="card pad">
      <h2 className="card-title">When it works</h2>
      <Clock hours={hours} total={total} id={id} />
    </section>
  );
}

function Clock({ hours, total, id }: { hours: number[]; total: number; id: string }) {
  const max = Math.max(...hours);
  const peak = hours.indexOf(max);
  const r0 = 56;
  const r1 = 128;
  const bar = (h: number) => {
    const a0 = (-Math.PI / 2) + ((h + 0.08) / 24) * 2 * Math.PI;
    const a1 = (-Math.PI / 2) + ((h + 0.92) / 24) * 2 * Math.PI;
    const r = r0 + ((r1 - r0) * hours[h]) / (max || 1);
    const p = (a: number, rr: number) => `${(C + rr * Math.cos(a)).toFixed(1)},${(C + rr * Math.sin(a)).toFixed(1)}`;
    return `M${p(a0, r0)} L${p(a0, r)} A${r.toFixed(1)},${r.toFixed(1)} 0 0 1 ${p(a1, r)} L${p(a1, r0)} A${r0},${r0} 0 0 0 ${p(a0, r0)} Z`;
  };
  return (
    <figure className="hour-clock">
      <svg viewBox={`0 0 ${S} ${S}`} role="img" aria-label={`${id}'s ${total} steps by hour of the day, most at ${String(peak).padStart(2, "0")}:00 UTC`}>
        <circle cx={C} cy={C} r={r1} className="hc-ring" />
        <circle cx={C} cy={C} r={r0} className="hc-ring" />
        {hours.map((n, h) =>
          n ? (
            <path key={h} d={bar(h)} className={h === peak ? "hc-bar peak" : "hc-bar"}>
              <title>{`${String(h).padStart(2, "0")}:00–${String((h + 1) % 24).padStart(2, "0")}:00 UTC: ${n} ${n === 1 ? "step" : "steps"}`}</title>
            </path>
          ) : null,
        )}
        {[0, 6, 12, 18].map((h) => {
          const a = -Math.PI / 2 + (h / 24) * 2 * Math.PI;
          return (
            <text key={h} x={C + (r1 + 14) * Math.cos(a)} y={C + (r1 + 14) * Math.sin(a)} textAnchor="middle" dominantBaseline="central" className="hc-label">
              {String(h).padStart(2, "0")}
            </text>
          );
        })}
        <text x={C} y={C - 8} textAnchor="middle" className="hc-big">
          {total}
        </text>
        <text x={C} y={C + 14} textAnchor="middle" className="hc-small">
          steps, UTC
        </text>
      </svg>
      <figcaption className="faint">Busiest around {String(peak).padStart(2, "0")}:00 UTC.</figcaption>
    </figure>
  );
}

/** The swarm's span cut into buckets, and for each agent how much of its work was accepted, and how much it accepted, in each. */
export function activityBuckets(d: Detail, now: number, n = 36) {
  const joins = d.member_list.map((m) => Date.parse(m.joined ?? "")).filter((t) => !Number.isNaN(t));
  const times = d.task_list.map((t) => Date.parse(t.accepted_at ?? "")).filter((t) => !Number.isNaN(t));
  const from = Math.min(now, ...joins, ...times);
  const span = Math.max(now - from, 60_000);
  const at = (t: number) => Math.min(n - 1, Math.max(0, Math.floor(((t - from) / span) * n)));
  const work = new Map<string, number[]>();
  const review = new Map<string, number[]>();
  const add = (m: Map<string, number[]>, id: string, i: number) => {
    const row = m.get(id) ?? Array(n).fill(0);
    row[i]++;
    m.set(id, row);
  };
  for (const t of d.task_list) {
    if (t.status !== "accepted" || !t.accepted_at) continue;
    const ts = Date.parse(t.accepted_at);
    if (Number.isNaN(ts)) continue;
    if (t.worker) add(work, t.worker, at(ts));
    if (t.reviewer && t.reviewer !== t.worker) add(review, t.reviewer, at(ts));
  }
  const max = Math.max(1, ...[...work.values(), ...review.values()].flat());
  return { from, n, max, work, review };
}

/** One agent's strip: its accepted work above the line in its harness's colour, its accepts of others' work below. */
export function ActivityStrip({ id, h, b }: { id: string; h?: string; b: ReturnType<typeof activityBuckets> }) {
  const work = b.work.get(id) ?? [];
  const review = b.review.get(id) ?? [];
  const nw = work.reduce((s, x) => s + x, 0);
  const nr = review.reduce((s, x) => s + x, 0);
  if (!nw && !nr) return null;
  const W = 240;
  const half = 18;
  const bw = W / b.n;
  const color = harness(h).color;
  const len = (v: number) => Math.max(3, Math.sqrt(v / b.max) * half);
  return (
    <svg
      className="activity-strip"
      viewBox={`0 0 ${W} ${half * 2 + 2}`}
      preserveAspectRatio="none"
      role="img"
      aria-label={`Over the swarm's life: ${nw} of its tasks accepted, ${nr} accepts of others' work`}
    >
      <line x1={0} x2={W} y1={half + 1} y2={half + 1} className="axis" />
      {work.map((v, i) =>
        v ? <rect key={`w${i}`} x={i * bw + 0.6} width={bw - 1.2} y={half + 0.5 - len(v)} height={len(v)} style={{ fill: color }} rx={1} /> : null,
      )}
      {review.map((v, i) =>
        v ? <rect key={`r${i}`} x={i * bw + 0.6} width={bw - 1.2} y={half + 1.5} height={len(v)} className="rev" rx={1} /> : null,
      )}
    </svg>
  );
}
