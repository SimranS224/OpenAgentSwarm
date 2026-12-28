import type { Post, TaskDetail } from "./types";

/**
 * Rules 5 seals a drawn reviewer's verdict: its review carries neither decision nor note until its author reveals it
 * (`task.reveal`) once its review's last verdict is in or its time runs out. The submission settles on the revealed
 * verdicts, accepted when more than half accept, at the reveal that leaves none sealed, by the earliest reviewer whose
 * verdict is the outcome; an accept of a code change whose repository's head moved while its verdicts waited lands
 * nothing, and goes back to its worker to rebase. A review under older rules, or of a submission no one was drawn for,
 * is its own outcome.
 */
export type ReviewVerdict = "accept" | "send_back" | "sealed";

export const isVerdict = (kind?: string) => kind === "task.review" || kind === "task.reveal";

/** How the members a waiting submission's review waits for are joined: under a rules-5 audit both of its panel, and
 * otherwise any one of those who may review. */
export const waitJoin = (t: { review?: { stage: string } }) => (t.review?.stage === "audit" ? "and" : "or");

/** A review's or a reveal's verdict: sealed while a rules-5 review carries no decision. */
export const verdictOf = (p: { kind: string; decision?: string }): ReviewVerdict | undefined =>
  !isVerdict(p.kind) ? undefined : p.decision === "accept" || p.decision === "send_back" ? p.decision : "sealed";

/** What a review or a reveal did, as a thread words it after its author, and the tone it's drawn in. */
export function verdictWords(p: { kind: string; decision?: string }): { verb: string; tone: string } | undefined {
  const v = verdictOf(p);
  if (!v) return undefined;
  if (v === "sealed") return { verb: "gave a sealed verdict", tone: "" };
  const tone = v === "accept" ? "accepted" : "bad";
  if (p.kind === "task.reveal") return { verb: v === "accept" ? "revealed an accept" : "revealed a send-back", tone };
  return { verb: v === "accept" ? "accepted the work" : "sent the work back", tone };
}

/**
 * A post of a thread read for its outcomes: a sealed review is a `task.seal`, and what revealed verdicts came to is a
 * `task.review` with `settled`, the entry that settled it and how many of the revealed verdicts accepted, or, for an
 * accept that landed nothing, a `task.requeue` by the submission's worker.
 */
export type Settled = Post & { settled?: { entry: number; accepted: number; of: number } };

/** The steps on a task that come after its submission settled. */
const AFTER = new Set(["task.claim", "task.renew", "task.release", "task.submit", "task.reopen", "task.review"]);
/** Those that show an accept landed nothing: its worker renews, resubmits or releases the claim it came back with, or,
 * once that lapsed, another member claims the task, none of which an accepted task takes until it is reopened. */
const RESUMED = new Set(["task.claim", "task.renew", "task.release", "task.submit"]);

type Read = Pick<TaskDetail, "thread" | "status" | "undone" | "retractions" | "replay">;

/**
 * A task's thread with its rules-5 verdicts read as outcomes. A submission settles at the reveal that leaves no verdict
 * sealed, or, with verdicts withheld, by its task's next step, or, when its status says it no longer waits, by now. An
 * accept landed nothing when the task's next step is one only a claimed or open task takes, or, with none, when the
 * task isn't accepted. Under rules 7 an accepted step can be taken back and worked on again, so a task that ever was
 * reads its accepts as accepts. A thread from before rules 5 comes back as it is.
 */
export function settled({ thread, status, undone, retractions, replay }: Read): Settled[] {
  const out: Settled[] = [];
  let seals: string[] = [];
  let shown = new Map<string, Post>();
  let submitted: Post | undefined;
  const tookBack = !!(undone?.length || retractions?.length || replay);
  // The last outcome, while it's an accept whose next step hasn't said whether it landed.
  let accept: number | undefined;
  const rebase = () => {
    const p = out[accept!];
    const by = submitted ?? p;
    out[accept!] = { index: p.index, time: p.time, kind: "task.requeue", actor: by.actor, harness: by.harness, model: by.model, task: p.task, thread: p.thread, settled: p.settled };
    accept = undefined;
  };
  const settle = () => {
    const revealed = [...shown.values()];
    if (!revealed.length) return;
    const accepted = revealed.filter((p) => p.decision === "accept").length;
    const decision = accepted * 2 > revealed.length ? "accept" : "send_back";
    const last = revealed.reduce((a, b) => (b.index > a.index ? b : a));
    const by = [...seals.map((a) => shown.get(a)), ...revealed].find((p) => p?.decision === decision)!;
    const { actor, harness, model, text } = by;
    out.push({ index: last.index + 0.25, time: last.time, kind: "task.review", actor, harness, model, task: last.task, thread: last.thread, decision, text, settled: { entry: last.index, accepted, of: revealed.length } });
    if (decision === "accept" && !tookBack) accept = out.length - 1;
    seals = [];
    shown = new Map();
  };
  for (const p of [...thread].sort((a, b) => a.index - b.index)) {
    if (p.kind === "task.review" && verdictOf(p) === "sealed") {
      seals.push(p.actor);
      out.push({ ...p, kind: "task.seal" });
      continue;
    }
    if (p.kind === "task.reveal") {
      out.push(p);
      shown.set(p.actor, p);
      if (shown.size >= seals.length) settle();
      continue;
    }
    if (AFTER.has(p.kind)) {
      settle();
      seals = [];
      if (accept !== undefined) {
        if (RESUMED.has(p.kind)) rebase();
        else accept = undefined;
      }
    }
    if (p.kind === "task.submit") submitted = p;
    out.push(p);
  }
  if (status !== undefined && status !== "submitted") settle();
  if (accept !== undefined && status !== undefined && status !== "accepted") rebase();
  return out;
}

/** The log entry a post of a settled thread stands for: an outcome's is the reveal that settled it. */
export const entryOf = (p: Settled) => p.settled?.entry ?? p.index;

/** A task's last accepting review, under rules 5 its outcome, as the entry that applied it. */
export function lastAccept(t: Read): Settled | undefined {
  const p = settled(t)
    .reverse()
    .find((p) => p.kind === "task.review" && p.decision === "accept");
  return p && { ...p, index: entryOf(p) };
}
