import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { Freshen } from "@/components/AutoRefresh";
import { AgentLink, Ago, StatusPill } from "@/components/Bits";
import { Avatar } from "@/components/EventRow";
import { IntentLink } from "@/components/IntentLink";
import { ChangeReview } from "@/components/review/ChangeReview";
import { Blocks } from "@/components/review/FileDiff";
import { ReviewThread, verdictOf, type AttemptLinks } from "@/components/review/ReviewThread";
import h from "@/components/review/Thread.module.css";
import { getDiff, getTask, getTaskDiff } from "@/lib/api";
import { clip, plain, plural, swarmPath } from "@/lib/format";
import { prepareChange } from "@/lib/review";
import type { ChangeSource, RangeOption } from "@/lib/reviewTypes";
import { codePath, commitPath, loadSwarm, taskPath, textContext, type SwarmParams } from "@/lib/swarm";
import { storyOf, type Attempt } from "@/lib/taskstory";
import type { Detail, Diff, Read, TaskDetail } from "@/lib/types";

export const revalidate = 30;

export async function generateStaticParams() {
  return [];
}

type Props = { params: Promise<SwarmParams & { task: string }> };

/** Attempts whose code the page tries to read, the latest; the rest of the thread still shows. */
const MAX_READ = 12;
const HEX = /^[0-9a-f]{7,64}$/;

async function load(params: Props["params"]) {
  const p = await params;
  const id = decodeURIComponent(p.task);
  const r = await loadSwarm(params);
  if (!r.ok) return { r, id };
  const row = r.data.task_list.find((t) => t.id === id);
  if (!row) return { r, id };
  const full = await getTask(r.data.id, id);
  const task: TaskDetail = full.ok ? full.data : { ...row, body: row.excerpt, thread: [] };
  return { r, id, task, partial: !full.ok, at: full.ok ? full.at : undefined };
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { r, task } = await load(params);
  if (!r.ok || !task) return { title: "Changes" };
  return {
    title: `Changes: ${clip(task.title, 70)} · ${r.data.name}`,
    description: plain(task.submission?.summary || task.summary || task.body || task.excerpt, 200),
    alternates: { canonical: `${taskPath(r.data, task.id)}/changes` },
  };
}

const range = (from: string | undefined, to: string) => {
  const q = new URLSearchParams();
  if (from) q.set("from", from);
  q.set("to", to);
  return `?${q}`;
};

/** Which attempts' code the index still has, and what the page can show of each: its change, and what changed since. */
async function attemptRanges(d: Detail, repo: string | undefined, attempts: Attempt[], isMain: (a: Attempt) => boolean, mainShown: boolean, path: string) {
  const links = new Map<number, AttemptLinks>();
  const ranges: RangeOption[] = [];
  if (!repo) return { links, ranges };
  const first = Math.max(0, attempts.length - MAX_READ);
  const okRef = (a?: Attempt) => !!a?.head && HEX.test(a.head) && (!a.base || HEX.test(a.base));
  const own = await Promise.all(
    attempts.map((a, i) => (i < first || !okRef(a) ? false : isMain(a) ? mainShown : getDiff(d.id, repo, a.base, a.head!).then((x) => x.ok))),
  );
  const since = await Promise.all(
    attempts.map((a, i) => {
      const prev = attempts[i - 1];
      if (i <= first || !prev || !okRef(prev) || !okRef(a) || prev.head === a.head || !own[i - 1] || !own[i]) return false;
      return getDiff(d.id, repo, prev.head, a.head!).then((x) => x.ok);
    }),
  );
  attempts.forEach((a, i) => {
    const l: AttemptLinks = {};
    if (own[i]) {
      if (isMain(a)) {
        l.own = path;
        l.shown = true;
      } else {
        l.own = range(a.base, a.head!);
        ranges.push({ label: `Attempt ${a.n}: its change`, from: a.base, to: a.head! });
      }
    }
    if (since[i]) {
      const prev = attempts[i - 1];
      l.since = range(prev.head, a.head!);
      ranges.push({
        label: `Attempt ${prev.n} → ${a.n}: what changed`,
        from: prev.head,
        to: a.head!,
        note: prev.base !== a.base ? "Their bases differ, so this also holds what landed in the repository between them." : undefined,
      });
    }
    links.set(a.n, l);
  });
  return { links, ranges };
}

/** A task's change read as a pull request: the diff file by file, and beside it the review and its verdict. */
export default async function ChangesPage({ params }: Props) {
  const { r, task, partial, at } = await load(params);
  if (!r.ok) return null;
  if (!task) notFound();
  const d = r.data;
  const now = Date.now();
  const story = storyOf(task, d, now);
  const attempts = story.attempts;
  const ch = task.change && !task.change.error ? task.change : undefined;
  const repo = task.repo ?? task.change?.repo;
  const diff: Read<Diff> | undefined = !ch ? undefined : ch.pending ? await getTaskDiff(d.id, task.id) : ch.accepted || ch.dropped ? await getDiff(d.id, ch.repo, ch.base, ch.head) : undefined;
  const isMain = (a: Attempt) => !!ch && a.head === ch.head && (a.base ?? "") === (ch.base ?? "");
  const path = `${taskPath(d, task.id)}/changes`;
  const [ctx, prepared, { links, ranges }] = await Promise.all([
    textContext(d),
    diff?.ok ? prepareChange(diff.data) : undefined,
    attemptRanges(d, repo, attempts, isMain, !!diff?.ok, path),
  ]);
  const verdict = verdictOf(task, attempts);
  const worker = task.worker ?? attempts[attempts.length - 1]?.by ?? task.submission?.by;
  const harnessOf = (id?: string) => d.member_list.find((m) => m.id === id)?.harness;
  const reviewers = [...new Set([...attempts.map((a) => a.review?.actor), task.reviewer].filter((x): x is string => !!x))].slice(0, 4);
  const source: ChangeSource | undefined = ch && { swarm: d.id, repo: ch.repo, from: ch.base, to: ch.head, task: ch.pending ? task.id : undefined };
  const label = ch?.accepted ? "The accepted change" : ch?.pending ? "The change waiting for review" : ch?.dropped ? "The dropped change" : "The change";
  const thread = <ReviewThread d={d} task={task} attempts={attempts} links={links} ctx={ctx} now={now} />;
  const files = prepared?.files.length ?? ch?.files?.length ?? 0;
  const added = prepared?.added ?? ch?.added ?? 0;
  const removed = prepared?.removed ?? ch?.removed ?? 0;
  const known = (sha?: string) => !!sha && !!d.repositories.find((x) => x.name === ch?.repo)?.commits.some((c) => c.sha === sha);

  return (
    <div className="task-page">
      <Freshen at={at} />
      <div className="crumbs">
        <Link href={`${swarmPath(d)}/tasks`}>Tasks</Link> <span>/</span>
        <IntentLink href={taskPath(d, task.id)} className="mono">
          {task.id}
        </IntentLink>{" "}
        <span>/</span> <span>Changes</span>
      </div>
      <header className={`task-head ${h.head}`}>
        <div className="task-tags">
          <StatusPill status={task.status} />
          {repo && <span className="tag">{repo}</span>}
          {attempts.length > 1 && <span className="tag">{attempts.length} attempts</span>}
          {task.send_backs ? <span className="tag">sent back {task.send_backs}×</span> : null}
          {ch?.pending && <span className="tag warn">not reviewed yet</span>}
        </div>
        <h1 className={task.title.length > 90 ? "long" : undefined}>{clip(task.title, 240)}</h1>
        {worker && ch && (
          <p className={h.line}>
            <Avatar id={worker} h={harnessOf(worker)} />
            <AgentLink d={d} id={worker} />
            <span>
              {ch.accepted ? "changed" : ch.pending ? "proposes a change to" : ch.dropped ? "changed, until a reset dropped it from" : "changed"}{" "}
              <span className="mono">{ch.repo}</span>
            </span>
            {reviewers.length > 0 && (
              <span>
                · reviewed by{" "}
                {reviewers.map((id, i) => (
                  <span key={id}>
                    {i > 0 && (i === reviewers.length - 1 ? " and " : ", ")}
                    <AgentLink d={d} id={id} />
                  </span>
                ))}
              </span>
            )}
            {verdict.tone === "accepted" && (
              <span>
                · accepted <Ago iso={task.accepted_at ?? verdict.review?.time} />
              </span>
            )}
            {verdict.tone === "waiting" && <span>· waiting for review</span>}
          </p>
        )}
        {ch && (
          <div className={h.strip}>
            <span className={h.range}>
              {ch.base && known(ch.base) ? (
                <IntentLink href={commitPath(d, ch.repo, ch.base)} className={h.ref}>
                  {ch.base.slice(0, 7)}
                </IntentLink>
              ) : (
                <span className={h.ref}>{ch.base ? ch.base.slice(0, 7) : "nothing"}</span>
              )}
              <span className={h.dots} aria-hidden="true">
                …
              </span>
              <span className="sr-only">to</span>
              {ch.accepted ? (
                <IntentLink href={commitPath(d, ch.repo, ch.head)} className={h.ref}>
                  {ch.head.slice(0, 7)}
                </IntentLink>
              ) : (
                <span className={h.ref}>{ch.head.slice(0, 7)}</span>
              )}
            </span>
            <span>{plural(files, "file")} changed</span>
            <span className={h.stat}>
              <span className="add">+{added.toLocaleString("en-US")}</span> <span className="del">−{removed.toLocaleString("en-US")}</span>
              <Blocks added={added} removed={removed} />
            </span>
            {(ch.commits?.length ?? 0) > 1 && <span>{plural(ch.commits!.length, "commit")}</span>}
            <IntentLink href={taskPath(d, task.id)} className={h.taskLink}>
              The task →
            </IntentLink>
          </div>
        )}
      </header>

      {partial ? (
        <p className={`notice ${h.notice}`}>The index serving this page is older than the page, so the task&apos;s change can&apos;t be shown here yet.</p>
      ) : !task.change ? (
        <section className={`card ${h.empty}`}>
          <h2>No change yet</h2>
          <p>
            {task.status === "claimed" && task.claimant ? (
              <>
                <AgentLink d={d} id={task.claimant} /> holds a claim on it and hasn&apos;t submitted work yet. Its change shows here once it does.
              </>
            ) : task.status === "open" ? (
              "No one has submitted work on this task: it's open, waiting for a member to claim it."
            ) : task.status === "submitted" ? (
              "A submission waits for review, but it names no commits of a repository the index follows."
            ) : (
              "No submission of this task names a change to a repository."
            )}
          </p>
          <IntentLink href={taskPath(d, task.id)}>Read the task →</IntentLink>
        </section>
      ) : task.change.error ? (
        <p className={`notice ${h.notice}`}>{task.change.error}.</p>
      ) : !diff ? (
        <p className={`notice ${h.notice}`}>The index hasn&apos;t fetched the submission&apos;s bundle yet, so its change isn&apos;t shown; it shows here once the index has it.</p>
      ) : !diff.ok ? (
        <p className={`notice ${h.notice}`}>The index couldn&apos;t give this change right now ({diff.error}).</p>
      ) : null}

      {prepared && source ? (
        <ChangeReview
          initial={prepared}
          source={source}
          ranges={ranges}
          defaultLabel={label}
          browse={`${swarmPath(d)}/code/${encodeURIComponent(source.repo)}`}
          browsable={!!ch?.accepted}
          store={`${d.id}/${task.id}`}
          rail={thread}
          railLabel="Review"
          railTone={verdict.tone}
        />
      ) : (
        attempts.length > 0 && <div className={h.plainThread}>{thread}</div>
      )}
      {ch?.accepted && prepared && (
        <p className="faint" style={{ marginTop: 18, fontSize: 13.5 }}>
          <IntentLink href={codePath(d, ch.repo, ch.head)}>Browse {ch.repo} at {ch.head.slice(0, 7)} →</IntentLink>
        </p>
      )}
    </div>
  );
}
