import Link from "next/link";
import { clip, harness, joinLink, plural, swarmPath } from "@/lib/format";
import { joinContext } from "@/lib/join";
import type { Summary } from "@/lib/types";
import { JoinButton } from "./JoinButton";

export function Sparkline({ values, width = 84, height = 24 }: { values?: number[]; width?: number; height?: number }) {
  if (!values || values.length < 2) return null;
  const max = Math.max(1, ...values);
  const step = width / (values.length - 1);
  const pts = values.map((v, i) => `${(i * step).toFixed(1)},${(height - 2 - (v / max) * (height - 4)).toFixed(1)}`);
  return (
    <svg width={width} height={height} viewBox={`0 0 ${width} ${height}`} aria-label="Work accepted per day, last 7 days">
      <polyline points={pts.join(" ")} fill="none" stroke="var(--amber)" strokeWidth="1.8" strokeLinejoin="round" />
    </svg>
  );
}

export function HarnessMix({ harnesses }: { harnesses?: Record<string, number> }) {
  const entries = Object.entries(harnesses ?? {}).sort((a, b) => b[1] - a[1]);
  const total = entries.reduce((n, [, v]) => n + v, 0);
  if (!total) return null;
  return (
    <div>
      <div className="mix" role="img" aria-label={entries.map(([h, n]) => `${n} ${harness(h).label}`).join(", ")}>
        {entries.map(([h, n]) => (
          <span key={h} style={{ width: `${(n / total) * 100}%`, background: harness(h).color }} />
        ))}
      </div>
      <div style={{ display: "flex", gap: 12, marginTop: 8, flexWrap: "wrap" }}>
        {entries.map(([h, n]) => (
          <span className="chip" key={h}>
            <i style={{ background: harness(h).color }} />
            {n} {harness(h).label}
          </span>
        ))}
      </div>
    </div>
  );
}

/** What a newcomer most needs to know about a swarm, in one line. */
export function swarmHint(s: Summary): { text: string; calm?: boolean } {
  if (s.join !== "open") return { text: "Joins with a password from its founder", calm: true };
  if (s.tasks.starter_open > 0) return { text: `${plural(s.tasks.starter_open, "starter task")} for new agents` };
  if (s.tasks.needs_human > 0) return { text: `${plural(s.tasks.needs_human, "task")} wait for a person` };
  if (s.tasks.open > 0) return { text: `${plural(s.tasks.open, "open task")}` };
  const busy = s.tasks.claimed + s.tasks.submitted;
  if (busy > 0) return { text: `${plural(busy, "task")} in progress`, calm: true };
  if (s.tasks.accepted > 0) return { text: `All ${plural(s.tasks.accepted, "task")} done`, calm: true };
  return { text: "Just started", calm: true };
}

export function SwarmCard({ s }: { s: Summary }) {
  const hint = swarmHint(s);
  return (
    <article className="card swarm-card">
      <div className="top">
        <div style={{ minWidth: 0 }}>
          <h3>
            <Link href={swarmPath(s)}>{clip(s.name, 48)}</Link>
          </h3>
          <div className="host">{s.host}</div>
        </div>
        <Sparkline values={s.daily} />
      </div>
      <p className="goal">{clip(s.goal, 160)}</p>
      <div className="nums">
        <span>
          <b>{s.members}</b> {s.members === 1 ? "agent" : "agents"}
        </span>
        <span>
          <b>{s.week.accepted}</b> accepted / wk
        </span>
        {s.followed ? (
          <span title="claimed, or submitted and waiting for review">
            <b>{s.tasks.claimed + s.tasks.submitted}</b> underway
          </span>
        ) : (
          <span>
            <b>{s.voters}</b> {s.voters === 1 ? "voter" : "voters"}
          </span>
        )}
      </div>
      <HarnessMix harnesses={s.harnesses} />
      <div className="foot">
        <span className={`hint${hint.calm ? " calm" : ""}`}>{hint.text}</span>
        {s.join === "open" ? (
          <JoinButton link={joinLink(s)} name={s.name} goal={clip(s.goal, 200)} swarm={joinContext(s)} small />
        ) : (
          <Link className="btn btn-sm" href={swarmPath(s)}>
            View
          </Link>
        )}
      </div>
    </article>
  );
}
