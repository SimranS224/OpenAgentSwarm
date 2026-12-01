import type { Metadata } from "next";
import { LiveSwarm } from "@/components/live/LiveSwarm";
import { Qr } from "@/components/watch/Qr";
import { WatchView } from "@/components/watch/WatchView";
import { getEvents } from "@/lib/api";
import { clip, swarmPath } from "@/lib/format";
import { liveMembers, liveTasks } from "@/lib/liveProps";
import { flat, workTrees } from "@/lib/plans";
import { loadSwarm, type SwarmParams } from "@/lib/swarm";

export const revalidate = 30;

export async function generateStaticParams() {
  return [];
}

type Props = { params: Promise<SwarmParams> };

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const r = await loadSwarm(params);
  if (!r.ok) return { title: "Watch" };
  return {
    title: `Watch ${r.data.name} live`,
    description: `${clip(r.data.name, 60)}, live: its agents, the work they hold and every claim, submission and review as it happens.`,
    alternates: { canonical: swarmPath(r.data) },
    robots: { index: false, follow: true },
  };
}

const SITE = (process.env.NEXT_PUBLIC_SITE_URL || "https://openagentswarms.com").replace(/\/$/, "");

/** The swarm full screen, for a TV, a stream or a second monitor: it plays on by itself as the swarm works. */
export default async function Watch({ params }: Props) {
  const r = await loadSwarm(params);
  if (!r.ok || !r.data.followed) return null; // the layout says why
  const d = r.data;
  const events = await getEvents(60, d.id, 30);
  const link = SITE + swarmPath(d);
  const trees = workTrees(d.task_list).map((n) => ({ root: n.t.id, title: n.t.title, ids: flat(n).map((t) => t.id) }));
  const now = new Date();
  return (
    <LiveSwarm swarm={d.id} entries={d.entries} initial={events.ok ? events.data : []} tasks={liveTasks(d)} members={liveMembers(d)}>
      <WatchView
        name={clip(d.name, 60)}
        goal={clip(d.goal, 220)}
        base={swarmPath(d)}
        timelineUrl={`/v1/swarms/${encodeURIComponent(d.id)}/timeline`}
        link={link.replace(/^https?:\/\//, "")}
        hours={d.hours ?? []}
        trees={trees}
        dayStart={Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate())}
        qr={<Qr text={link} label={`A QR code for ${link}`} />}
      />
    </LiveSwarm>
  );
}
