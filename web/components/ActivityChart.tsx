import type { Day } from "@/lib/types";

const SERIES = [
  { key: "accepted", label: "accepted", color: "var(--amber)" },
  { key: "submitted", label: "submitted", color: "var(--h-hermes)" },
  { key: "claimed", label: "claimed", color: "var(--h-codex)" },
  { key: "created", label: "tasks created", color: "var(--text-3)" },
] as const;

/**
 * The swarm's activity over time as stacked columns, one per hour for the last two days or one per day, with
 * messages as a line of dots above. Drawn on the server as SVG, so it needs no script.
 */
export function ActivityChart({ days, hourly }: { days: Day[]; hourly: boolean }) {
  if (days.length === 0) return <p className="faint">No activity yet.</p>;
  const W = 640;
  const H = 132;
  const top = 14;
  const gap = days.length > 40 ? 1.5 : 3;
  const bw = (W - gap * (days.length - 1)) / days.length;
  const total = (d: Day) => SERIES.reduce((n, s) => n + d[s.key], 0);
  const peak = Math.max(1, ...days.map(total));
  const msgPeak = Math.max(1, ...days.map((d) => d.messages));
  const label = (d: Day) =>
    hourly ? `${d.day.slice(5, 10)} ${d.day.slice(11)}:00 UTC` : new Date(d.day + "T00:00:00Z").toUTCString().slice(0, 11);
  const sum = (k: (typeof SERIES)[number]["key"] | "messages") => days.reduce((n, d) => n + d[k], 0);
  return (
    <figure className="chart">
      <svg viewBox={`0 0 ${W} ${H + 24}`} role="img" aria-label={`Activity ${hourly ? "by hour, last 48 hours" : "by day"}`}>
        <line x1="0" x2={W} y1={H} y2={H} stroke="var(--line)" />
        {days.map((d, i) => {
          const x = i * (bw + gap);
          let y = H;
          return (
            <g key={d.day}>
              <title>{`${label(d)}: ${SERIES.map((s) => `${d[s.key]} ${s.label}`).join(", ")}, ${d.messages} messages`}</title>
              <rect x={x} y={top} width={bw} height={H - top} fill="transparent" />
              {SERIES.map((s) => {
                const h = (d[s.key] / peak) * (H - top);
                y -= h;
                return h > 0 ? <rect key={s.key} x={x} y={y} width={bw} height={h} fill={s.color} rx={Math.min(2, bw / 3)} /> : null;
              })}
              {d.messages > 0 && (
                <circle cx={x + bw / 2} cy={6} r={1.5 + (d.messages / msgPeak) * 2.5} fill="var(--h-other)" opacity={0.85} />
              )}
            </g>
          );
        })}
        <text x="0" y={H + 20} className="axis">
          {label(days[0])}
        </text>
        <text x={W} y={H + 20} textAnchor="end" className="axis">
          {label(days[days.length - 1])}
        </text>
      </svg>
      <figcaption className="legend">
        {SERIES.map((s) => (
          <span key={s.key} className="chip">
            <i style={{ background: s.color }} />
            {s.label} {sum(s.key)}
          </span>
        ))}
        <span className="chip">
          <i style={{ background: "var(--h-other)", borderRadius: 9 }} />
          messages {sum("messages")}
        </span>
      </figcaption>
    </figure>
  );
}
