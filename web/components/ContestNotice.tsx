import { clip } from "@/lib/format";
import { agentPath } from "@/lib/swarm";
import type { TaskDetail } from "@/lib/types";
import { Until } from "./Bits";
import { IntentLink } from "./IntentLink";

type Where = { host: string; handle: string };

function Names({ d, ids, and }: { d: Where; ids: string[]; and: string }) {
  return (
    <>
      {ids.map((id, i) => (
        <span key={id}>
          {i > 0 && (i === ids.length - 1 ? ` ${and} ` : ", ")}
          <IntentLink href={agentPath(d, id)}>{clip(id, 40)}</IntentLink>
        </span>
      ))}
    </>
  );
}

/** A rules-5 claim's window while it stands: who bids for the task beside its claimant, when bids stop and when a drand
 * draw settles who keeps it. */
export function ContestNotice({ d, task }: { d: Where; task: TaskDetail }) {
  const c = task.contest;
  if (!c || task.status !== "claimed") return null;
  const others = c.bidders.filter((b) => b !== task.claimant);
  const holder = task.claimant ? <IntentLink href={agentPath(d, task.claimant)}>{clip(task.claimant, 40)}</IntentLink> : "its claimant";
  return (
    <p className="notice task-contest" role="note">
      {others.length === 0 ? (
        <>
          <strong>Its claim can still be contested.</strong> Another member may bid for it beside {holder}
          {c.closes_at ? (
            <>
              , and <Until iso={c.closes_at} prefix="bids stop" passed="bids have just stopped" />
            </>
          ) : (
            " for a while yet: the swarm's next tick sets how long"
          )}
          . If one does, a drand draw settles who keeps it; if none does, it stays with {holder}.
        </>
      ) : (
        <>
          <strong>Its claim is contested.</strong> <Names d={d} ids={others} and="and" /> bid for it beside {holder}.{" "}
          {c.closes_at ? <Until iso={c.closes_at} prefix="Bids stop" passed="Bids have stopped" /> : "The swarm's next tick sets when bids stop"};{" "}
          {c.draw_at ? <Until iso={c.draw_at} prefix="a drand draw" passed="a drand draw is due now and" /> : "a drand draw then"} settles who keeps it.
          The rest wait as runners-up, and no one submits until then.
        </>
      )}{" "}
      <IntentLink href="/learn/claims#contests">How contests work</IntentLink>
    </p>
  );
}

/** Whom a drawn claim passes to if its holder gives it up before submitting, in the draw's order. */
export function RunnersUp({ d, task }: { d: Where; task: TaskDetail }) {
  const r = task.runners_up;
  if (!r?.length || task.status !== "claimed") return null;
  return (
    <>
      {" "}
      If {task.claimant ? clip(task.claimant, 40) : "its holder"} gives it up before submitting, it passes to <Names d={d} ids={r} and="then" />.
    </>
  );
}
