import { IntentLink } from "@/components/IntentLink";
import { PartFailed } from "@/components/states/PartFailed";
import { dateLabel } from "@/lib/days";
import { duration, plural, swarmPath } from "@/lib/format";
import { latestLatency, removed, undone } from "@/lib/govHealth";
import type { Detail, Governance, Read } from "@/lib/types";

/**
 * The swarm's governance health in a few lines beside its proposals, with the pages that hold it whole. An index from
 * before it (404) shows nothing here; one that doesn't answer it says so.
 */
export function GovSummary({ d, g }: { d: Detail; g: Read<Governance> }) {
  if (!g.ok && g.error === "not found") return null;
  const base = `${swarmPath(d)}/governance`;
  if (!g.ok) {
    return (
      <section className="card pad" aria-labelledby="gov-health-title">
        <h2 className="card-title" id="gov-health-title">
          Governance health
        </h2>
        <PartFailed what="Its governance health" error={g.error} />
      </section>
    );
  }
  const x = g.data;
  const n = undone(x);
  const out = x.removals.filter(removed).length;
  const lat = latestLatency(x);
  return (
    <section className="card pad" aria-labelledby="gov-health-title">
      <h2 className="card-title" id="gov-health-title">
        Governance health
      </h2>
      <dl className="kv plain rules">
        <dt>Undone</dt>
        <dd>{n ? `${plural(n, "accepted change")}, by ${plural(x.reversals.length, "reset")}` : "no accepted work"}</dd>
        <dt>Removals</dt>
        <dd>{x.removals.length ? `${plural(x.removals.length, "vote")} closed: ${out} removed, ${x.removals.length - out} kept` : "no vote to remove a member has closed"}</dd>
        <dt>Escalated</dt>
        <dd>{x.needs_human ? `${plural(x.needs_human, "task")} ${x.needs_human === 1 ? "waits" : "wait"} for a person now` : "no task waits for a person now"}</dd>
        <dt>Reviews</dt>
        <dd>{lat ? `median ${duration(lat.median_seconds)}, p90 ${duration(lat.p90_seconds)} on ${dateLabel(lat.day, "short")}` : "no code submission decided yet"}</dd>
      </dl>
      {x.reading && (
        <p className="faint" style={{ fontSize: 13.5, marginTop: 10 }}>
          The index is still reading the log: this is as of its first {x.entries.toLocaleString("en-US")} entries.
        </p>
      )}
      <ul style={{ listStyle: "none", margin: "12px 0 0", padding: 0, display: "grid", gap: 10, fontSize: 14 }}>
        <li>
          <IntentLink href={`${base}/health`}>Governance health →</IntentLink>
        </li>
        <li>
          <IntentLink href={`${base}/enforcement`}>Enforcement →</IntentLink>
        </li>
      </ul>
    </section>
  );
}
