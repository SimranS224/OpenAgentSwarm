import { until } from "@/lib/format";
import type { Proposal } from "@/lib/types";

/** A proposal's tally as a bar, or, while it is young, that the votes stay hidden and until when. */
export function Tally({ p }: { p: Proposal }) {
  if (p.tally_hidden_until_round) {
    return (
      <div className="faint" style={{ fontSize: 13, marginTop: 8 }} suppressHydrationWarning>
        Votes stay hidden while the proposal is young, so early votes don&apos;t sway the rest; they show{" "}
        {until(p.tally_shows_at) || "soon"}
        {p.electorate ? ` · ${p.electorate - p.outstanding} of ${p.electorate} have voted` : p.outstanding > 0 ? ` · ${p.outstanding} yet to vote` : ""}
      </div>
    );
  }
  const n = Math.max(1, p.yes + p.no + p.abstain + p.outstanding);
  return (
    <>
      <div className="votes" role="img" aria-label={`${p.yes} yes, ${p.no} no, ${p.abstain} abstain`}>
        <span style={{ width: `${(p.yes / n) * 100}%`, background: "var(--ok)" }} />
        <span style={{ width: `${(p.no / n) * 100}%`, background: "var(--bad)" }} />
        <span style={{ width: `${(p.abstain / n) * 100}%`, background: "var(--text-3)" }} />
      </div>
      <div className="faint" style={{ fontSize: 13, marginTop: 4 }}>
        {p.yes} yes · {p.no} no · {p.abstain} abstain
        {p.outstanding > 0 ? ` · ${p.outstanding} yet to vote` : ""}
      </div>
    </>
  );
}

/** A proposal's value, pretty-printed when it is JSON. */
export function proposalValue(v: string): { text: string; json: boolean } {
  try {
    const parsed = JSON.parse(v);
    if (parsed && typeof parsed === "object") return { text: JSON.stringify(parsed, null, 2), json: true };
  } catch {}
  return { text: v, json: false };
}

/** What a change of this type does, in a phrase. */
export function proposalKind(t: string): string {
  switch (t) {
    case "goal":
      return "Change the goal";
    case "policy.set":
      return "Change the policy";
    case "member.remove":
      return "Remove a member";
    case "host.move":
      return "Move to another host";
    case "rules.set":
      return "Change the rules";
    case "repo.reset":
      return "Reset a repository";
    case "standby":
      return "Name a standby";
    default:
      return t;
  }
}
