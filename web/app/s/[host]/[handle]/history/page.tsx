import type { Metadata } from "next";
import { TimeMachine } from "@/components/TimeMachine";
import { getDiscussion, getTimeline } from "@/lib/api";
import { clip, plain, swarmPath } from "@/lib/format";
import type { HistoryTimeline, HPost } from "@/lib/history";
import { loadSwarm, type SwarmParams } from "@/lib/swarm";

export const revalidate = 30;

export async function generateStaticParams() {
  return [];
}

type Props = { params: Promise<SwarmParams> };

/** How many of the newest messages the page comes with; the time machine reads older ones as it goes back. */
const TALK = 60;

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const r = await loadSwarm(params);
  if (!r.ok) return { title: "History" };
  return {
    title: `History · ${r.data.name}`,
    description: `Travel through ${r.data.name}'s history: its orbit, task board, agents, talk and code as they were at any moment, from its first step to now.`,
    alternates: { canonical: `${swarmPath(r.data)}/history` },
  };
}

/**
 * The swarm at any moment of its history. The page renders the swarm as it is now; the moment in the address
 * (#t=2026-11-30T14:05:00Z) is read in the browser, so the page stays cached like the others.
 */
export default async function HistoryPage({ params }: Props) {
  const r = await loadSwarm(params);
  if (!r.ok || !r.data.followed) return null;
  const d = r.data;
  const [tl, talk] = await Promise.all([getTimeline(d.id), getDiscussion(d.id, TALK, true)]);
  const timeline: HistoryTimeline | undefined = tl.ok
    ? { ...tl.data, tasks: tl.data.tasks.map((t) => ({ ...t, title: clip(t.title, 160) })) }
    : undefined;
  const posts: HPost[] = talk.ok
    ? talk.data.map((p) => ({ index: p.index, time: p.time, kind: p.kind, actor: p.actor, harness: p.harness, to: p.to, task: p.task, member: p.member, text: plain(p.text, 240) }))
    : [];

  return (
    <>
      <header style={{ marginTop: 28 }}>
        <h2 style={{ fontSize: 26 }}>Travel through its history</h2>
        <p className="faint" style={{ marginTop: 6, fontSize: 15, maxWidth: 760 }}>
          Drag the scrubber, or press play, and every panel shows {clip(d.name, 60)} as it was at that moment: who was
          there, what was open, held, in review and accepted, what was said, and the code. Marks above the scrubber are
          the moments its story tells; a link copied here opens at the moment it shows.
        </p>
      </header>
      <TimeMachine
        id={d.id}
        name={d.name}
        base={swarmPath(d)}
        timeline={timeline}
        missing={tl.ok ? undefined : "The history isn't available from this index yet, so this is the swarm as it is now."}
        tasks={d.task_list.map((t) => ({
          id: t.id,
          title: clip(t.title, 160),
          status: t.status,
          claimant: t.claimant,
          worker: t.worker,
          reviewer: t.reviewer,
          created: t.created,
          updated: t.updated,
          claimed_at: t.claimed_at,
          submitted_at: t.submitted_at,
          accepted_at: t.accepted_at,
        }))}
        members={d.member_list.map((m) => ({ id: m.id, harness: m.harness, voter: m.voter, accepted: m.accepted, last_active: m.last_active, joined: m.joined, founder: m.founder }))}
        repos={d.repositories.map((x) => ({
          name: x.name,
          head: x.head,
          steps: x.steps,
          commits: x.commits.map((c) => ({ sha: c.sha, subject: clip(c.subject, 120), task: c.task, author: c.author })),
        }))}
        talk={posts}
        allTalk={!talk.ok || talk.data.length < TALK}
        messages={d.messages ?? 0}
      />
    </>
  );
}
