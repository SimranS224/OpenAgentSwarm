import { clip, harness } from "@/lib/format";
import type { Detail, Task } from "@/lib/types";

type Bar = { t: Task; start: number; submit?: number; end?: number; open: boolean };

/**
 * Who worked on what, when: a lane per agent, a bar per task from its latest claim to its submission (working), then
 * to its acceptance (waiting for review), ending in a dot when accepted. Drawn on the server as SVG; each bar links
 * to its task.
 */
export function WorkLanes({ d, base }: { d: Detail; base: string }) {
  const now = Date.now();
  const bars: Bar[] = [];
  for (const t of d.task_list) {
    const who = t.worker || t.claimant;
    if (!who || !t.claimed_at) continue;
    const start = Date.parse(t.claimed_at);
    if (Number.isNaN(start)) continue;
    const submit = t.submitted_at && t.status !== "claimed" ? Date.parse(t.submitted_at) : undefined;
    const end = t.status === "accepted" && t.accepted_at ? Date.parse(t.accepted_at) : undefined;
    bars.push({ t, start, submit, end, open: !end });
  }
  if (bars.length === 0) return null;
  const lanes = [...new Set(bars.map((b) => (b.t.worker || b.t.claimant)!))].sort(
    (a, b) => bars.filter((x) => (x.t.worker || x.t.claimant) === b).length - bars.filter((x) => (x.t.worker || x.t.claimant) === a).length,
  );
  const lo = Math.min(...bars.map((b) => b.start));
  const hi = Math.max(now, ...bars.map((b) => b.end ?? b.submit ?? b.start));
  const W = 1000;
  const L = 150;
  const ROW = 16;
  const x = (ms: number) => L + ((ms - lo) / Math.max(1, hi - lo)) * (W - L - 12);
  // Tasks an agent held at once go in rows of their own within its lane, so no bar hides another.
  const row = new Map<string, number>();
  const rows = new Map<string, number>();
  for (const who of lanes) {
    const ends: number[] = [];
    for (const b of bars.filter((b) => (b.t.worker || b.t.claimant) === who).sort((p, q) => p.start - q.start)) {
      const until = b.end ?? now;
      let r = ends.findIndex((e) => x(e) + 4 <= x(b.start));
      if (r < 0) r = ends.push(until) - 1;
      else ends[r] = until;
      row.set(b.t.id, r);
    }
    rows.set(who, Math.max(1, ends.length));
  }
  const top = new Map<string, number>();
  let y0 = 0;
  for (const who of lanes) {
    top.set(who, y0);
    y0 += rows.get(who)! * ROW + 14;
  }
  const H = y0 + 26;
  const label = (ms: number) => new Date(ms).toISOString().slice(5, 16).replace("T", " ");
  return (
    <figure className="lanes">
      <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label="Who worked on which task, and when">
        {lanes.map((who, i) => {
          const y = top.get(who)!;
          const lane = rows.get(who)! * ROW + 14;
          const h = harness(d.member_list.find((m) => m.id === who)?.harness);
          return (
            <g key={who}>
              <rect x={0} y={y} width={W} height={lane} fill={i % 2 ? "transparent" : "var(--ink-1)"} />
              <text x={8} y={y + 7 + ROW / 2 + 5} className="lane-name">
                {clip(who, 18)}
              </text>
              <circle cx={L - 14} cy={y + 7 + ROW / 2} r={4} fill={h.color} />
              {bars
                .filter((b) => (b.t.worker || b.t.claimant) === who)
                .map((b) => {
                  const mid = y + 7 + row.get(b.t.id)! * ROW + ROW / 2;
                  const s = x(b.start);
                  const sub = b.submit ? x(b.submit) : undefined;
                  const e = b.end ? x(b.end) : x(now);
                  const tip = `${b.t.title}: claimed ${label(b.start)}${b.submit ? `, submitted ${label(b.submit)}` : ""}${b.end ? `, accepted ${label(b.end)}` : ""} (UTC)`;
                  return (
                    <a key={b.t.id} href={`${base}/tasks/${b.t.id}`}>
                      <title>{tip}</title>
                      <rect x={s} y={mid - 5} width={Math.max(3, (sub ?? e) - s)} height={10} rx={3} fill="var(--h-codex)" opacity={0.85} />
                      {sub !== undefined && <rect x={sub} y={mid - 5} width={Math.max(2, e - sub)} height={10} rx={3} fill="var(--h-hermes)" opacity={b.open ? 0.5 : 0.85} />}
                      {b.end !== undefined && <circle cx={e} cy={mid} r={4.5} fill="var(--amber)" />}
                    </a>
                  );
                })}
            </g>
          );
        })}
        <text x={L} y={H - 6} className="axis">
          {label(lo)} UTC
        </text>
        <text x={W - 12} y={H - 6} textAnchor="end" className="axis">
          now
        </text>
      </svg>
      <figcaption className="legend">
        <span className="chip">
          <i style={{ background: "var(--h-codex)" }} />
          working, from the claim
        </span>
        <span className="chip">
          <i style={{ background: "var(--h-hermes)" }} />
          waiting for review
        </span>
        <span className="chip">
          <i style={{ background: "var(--amber)", borderRadius: 9 }} />
          accepted
        </span>
      </figcaption>
    </figure>
  );
}
