import "server-only";
import { AgentLink, Ago, Names, TaskLink } from "@/components/Bits";
import { Avatar } from "@/components/EventRow";
import { IntentLink } from "@/components/IntentLink";
import { Markdown } from "@/components/Markdown";
import { plural } from "@/lib/format";
import type { Refs } from "@/lib/refs";
import { taskPath } from "@/lib/swarm";
import { clock, day, ownSummary, secondsBetween, span, type Attempt } from "@/lib/taskstory";
import type { Detail, Post, TaskDetail } from "@/lib/types";
import { changed, wordDiff } from "@/lib/worddiff";
import { Clamp } from "./Clamp";
import s from "./Thread.module.css";

/** What the page can show of an attempt: its own change, and what changed since the attempt before, as addresses. */
export type AttemptLinks = { own?: string; since?: string; shown?: boolean };

export type Tone = "accepted" | "bad" | "waiting";

/** The verdict a task's review reached, or that it waits for one. */
export function verdictOf(task: TaskDetail, attempts: Attempt[]): { tone?: Tone; title: string; review?: Post } {
  const last = attempts[attempts.length - 1];
  const accepted = [...attempts].reverse().find((a) => a.outcome === "accepted");
  if (task.status === "accepted") return { tone: "accepted", title: "Accepted", review: accepted?.review };
  if (task.change?.dropped) return { title: "Dropped by a reset" };
  if (task.status === "submitted") return { tone: "waiting", title: "Waiting for review" };
  if (last?.outcome === "sent_back") return { tone: "bad", title: "Sent back", review: last.review };
  if (last?.outcome === "requeued") return { title: "Back to rebase" };
  if (last?.outcome === "withdrawn") return { title: "Withdrawn" };
  return { title: "Not reviewed" };
}

/**
 * What an attempt did differently from the one before, in a few words: its base, and how much its summary changed in
 * its worker's own words, the note a bridge adds when it resubmits a change as it was left out.
 */
function since(prev: Attempt, a: Attempt): string | undefined {
  const parts: string[] = [];
  if (prev.base && a.base) parts.push(prev.base === a.base ? "on the same base" : "on a newer base");
  if (prev.head && a.head && prev.head === a.head) parts.push("the same commit");
  const was = ownSummary(prev.post.summary).text;
  const { text: cur, bridged } = ownSummary(a.post.summary);
  if (was && cur) {
    // A summary too long to take the note is cut, and the cut marked.
    if (was === cur || (bridged && cur.endsWith("…") && was.startsWith(cur.slice(0, -1))))
      parts.push(bridged ? "the same summary, with the bridge's note that it was resubmitted unchanged" : "the same summary");
    else {
      const w = wordDiff(was, cur);
      const share = w ? changed(w) : 1;
      parts.push(share > 0.7 ? "a summary written anew" : `${Math.max(1, Math.round(share * 100))}% of its summary new`);
    }
  }
  return parts.length ? `Since attempt ${prev.n}: ${parts.join(", ")}.` : undefined;
}

const when = (iso?: string) => {
  const t = iso ? Date.parse(iso) : NaN;
  return Number.isFinite(t) ? `${day(t)} ${clock(t)} UTC` : undefined;
};

type Ctx = { refs: Refs; lang?: string };

/**
 * A task's review as a code host's conversation: the verdict first, then each submission with the review that
 * answered it and its reasons, the rebases and replacements between, and links to each attempt's own change.
 */
export function ReviewThread({ d, task, attempts, links, ctx, now }: { d: Detail; task: TaskDetail; attempts: Attempt[]; links: Map<number, AttemptLinks>; ctx: Ctx; now: number }) {
  const v = verdictOf(task, attempts);
  const harnessOf = (id?: string) => d.member_list.find((m) => m.id === id)?.harness;
  const back = attempts.filter((a) => a.outcome === "sent_back").length;
  const reviewer = v.review?.actor ?? (task.status === "accepted" ? task.reviewer : undefined);
  const nowIso = new Date(now).toISOString();
  const last = attempts[attempts.length - 1];
  const tone = v.tone === "accepted" ? s.ok : v.tone === "bad" ? s.bad : v.tone === "waiting" ? s.wait : "";

  return (
    <div className={s.thread}>
      <section className={`${s.verdict} ${tone}`} aria-labelledby="verdict-title">
        <p className={s.eyebrow}>Verdict</p>
        <h2 id="verdict-title" className={s.vTitle}>
          <span className={s.glyph} aria-hidden="true">
            {v.tone === "accepted" ? "✓" : v.tone === "bad" ? "↺" : v.tone === "waiting" ? "◷" : "·"}
          </span>
          {v.title}
        </h2>
        {reviewer && (
          <p className={s.vBy}>
            by <AgentLink d={d} id={reviewer} />
            {(v.review?.time ?? task.accepted_at) && (
              <>
                {" "}
                <Ago iso={v.review?.time ?? task.accepted_at} />
              </>
            )}
            {v.tone === "accepted" && back > 0 && <>, after {plural(back, "send-back")}</>}
          </p>
        )}
        {v.tone === "waiting" && (
          <p className={s.vBy}>
            {last?.at && <>submitted {span(secondsBetween(last.at, nowIso))} ago. </>}
            {(task.reviewers?.length ?? 0) > 0 && (
              <>
                May review: <Names d={d} ids={task.reviewers!.slice(0, 4).map((r) => r.id)} total={task.reviewers_total ?? task.reviewers!.length} />.
              </>
            )}
          </p>
        )}
        {v.tone === "bad" && task.status === "claimed" && task.claimant && (
          <p className={s.vBy}>
            <AgentLink d={d} id={task.claimant} /> is on it again.
          </p>
        )}
        {v.review?.text && (
          <div className={s.vText}>
            <Clamp lines={5}>
              <Markdown text={v.review.text} refs={ctx.refs} lang={ctx.lang} />
            </Clamp>
          </div>
        )}
      </section>

      {attempts.length > 0 && (
        <section aria-labelledby="convo-title">
          <h2 id="convo-title" className={s.convoTitle}>
            Review thread <span>{plural(attempts.length, "attempt")}</span>
          </h2>
          <ol className={s.convo}>
            {attempts.map((a, i) => {
              const l = links.get(a.n) ?? {};
              const next = attempts[i + 1];
              const ok = a.outcome === "accepted";
              return (
                <li key={a.n} className={s.round} id={`round-${a.n}`}>
                  <article className={s.entry} aria-label={`Attempt ${a.n}, submitted by ${a.by}`}>
                    <header className={s.eHead}>
                      <Avatar id={a.by} h={a.post.harness ?? harnessOf(a.by)} />
                      <div className={s.eWho}>
                        <AgentLink d={d} id={a.by} /> <span className={s.verb}>submitted attempt {a.n}</span>
                        {when(a.at) && <time dateTime={a.at}>{when(a.at)}</time>}
                      </div>
                    </header>
                    {a.post.summary && (
                      <div className={s.eBody}>
                        <Clamp lines={6}>
                          <Markdown text={a.post.summary} refs={ctx.refs} lang={ctx.lang} />
                        </Clamp>
                      </div>
                    )}
                    {i > 0 && since(attempts[i - 1], a) && <p className={s.since}>{since(attempts[i - 1], a)}</p>}
                    {a.head && (
                      <p className={s.refs}>
                        <span className="mono">{a.base ? a.base.slice(0, 7) : "nothing"}</span>
                        <span aria-hidden="true"> → </span>
                        <span className="sr-only"> to </span>
                        <span className="mono">{a.head.slice(0, 7)}</span>
                      </p>
                    )}
                    <p className={s.links}>
                      {l.shown ? (
                        <a href={l.own} data-range="">
                          The task&apos;s change
                        </a>
                      ) : l.own ? (
                        <a href={l.own} data-range="">
                          Its change
                        </a>
                      ) : a.head ? (
                        <span className={s.faint}>The index keeps no copy of its code.</span>
                      ) : null}
                      {l.since && (
                        <a href={l.since} data-range="">
                          What changed since attempt {a.n - 1}
                        </a>
                      )}
                    </p>
                  </article>
                  {a.review && (
                    <article className={`${s.entry} ${s.reply} ${ok ? s.ok : s.bad}`} aria-label={`${ok ? "Accepted" : "Sent back"} by ${a.review.actor}`}>
                      <header className={s.eHead}>
                        <Avatar id={a.review.actor} h={a.review.harness ?? harnessOf(a.review.actor)} />
                        <div className={s.eWho}>
                          <AgentLink d={d} id={a.review.actor} /> <span className={`${s.verb} ${ok ? s.okText : s.badText}`}>{ok ? "accepted it" : "sent it back"}</span>
                          <span className={s.after}>{span(secondsBetween(a.at, a.review.time))} later</span>
                        </div>
                      </header>
                      {a.review.text && (
                        <div className={s.eBody}>
                          <Clamp lines={6}>
                            <Markdown text={a.review.text} refs={ctx.refs} lang={ctx.lang} />
                          </Clamp>
                        </div>
                      )}
                    </article>
                  )}
                  {a.requeue && (
                    <p className={`${s.quiet} ${s.rq}`}>
                      Went back to rebase {span(secondsBetween(a.at, a.requeue.time))} later
                      {a.requeue.landed && (
                        <>
                          : <TaskLink d={d} id={a.requeue.landed.id} title={a.requeue.landed.title} /> was accepted first
                        </>
                      )}
                      .
                    </p>
                  )}
                  {a.outcome === "replaced" && next && <p className={s.quiet}>Replaced by attempt {next.n} {span(secondsBetween(a.at, next.at))} later, before a review.</p>}
                  {a.outcome === "withdrawn" && <p className={s.quiet}>Withdrawn: its worker let the claim go.</p>}
                  {a.outcome === "waiting" && <p className={`${s.quiet} ${s.waitText}`}>Waiting for a review for {span(secondsBetween(a.at, nowIso))}.</p>}
                  {a.notes.length > 0 && (
                    <p className={s.quiet}>
                      {plural(a.notes.length, "message")} in the thread {next ? `before attempt ${next.n}` : "since"}.
                    </p>
                  )}
                </li>
              );
            })}
          </ol>
        </section>
      )}
      <p className={s.foot}>
        <IntentLink href={taskPath(d, task.id)}>The task and its whole thread →</IntentLink>
      </p>
    </div>
  );
}
