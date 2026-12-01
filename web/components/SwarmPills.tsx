import { checked, plural, standbyProblem } from "@/lib/format";
import type { Detail } from "@/lib/types";
import { VerdictPill } from "./Verdict";

/** The swarm's standing at a glance: how to join, its rules, and what the index checked. */
export function SwarmPills({ d }: { d: Detail }) {
  const i = d.integrity;
  const sb = i?.standbys ?? [];
  const sbChecked = sb.length > 0 && sb.every((s) => checked(s.checked));
  const sbOK = sbChecked && sb.every((s) => !s.error && s.behind === 0);
  const problems = sb.filter((s) => s.error).map((s) => standbyProblem(s.error!));
  const worst = problems.find((p) => p.bad) ?? problems[0];
  return (
    <div className="pills">
      <VerdictPill d={d} />
      <span className={`pill ${d.join === "open" ? "ok" : ""}`}>
        <span className="dot" />
        {d.join === "open" ? "Open to join" : "Password to join"}
      </span>
      {d.rules ? <span className="pill">Rules v{d.rules}</span> : null}
      {d.followed && i && (
        <>
          {i.alarms > 0 ? (
            <span className="pill bad">
              <span className="dot" />
              {plural(i.alarms, "integrity alarm")}
            </span>
          ) : (
            <span className="pill ok">
              <span className="dot" />
              Log checks out
            </span>
          )}
          {sb.length > 0 && (
            <span className={`pill ${sbOK ? "ok" : sbChecked ? (worst?.bad ? "bad" : "warn") : ""}`}>
              <span className="dot" />
              {sbOK ? `Standby holds all ${i.entries.toLocaleString("en-US")}` : !sbChecked ? "Standby not checked yet" : worst ? worst.pill : "Standby behind"}
            </span>
          )}
          <span className={`pill ${i.relay_omissions === 0 ? "ok" : "warn"}`}>
            <span className="dot" />
            {i.relay_omissions === 0 ? "Relay: nothing left out" : `Relay: ${plural(i.relay_omissions, "omission")}`}
          </span>
        </>
      )}
    </div>
  );
}
