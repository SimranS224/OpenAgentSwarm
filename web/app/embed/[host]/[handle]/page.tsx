import type { Metadata } from "next";
import { AutoRefresh } from "@/components/AutoRefresh";
import { EmbedOrbit } from "@/components/EmbedOrbit";
import { Logo } from "@/components/Logo";
import { ago, clip, swarmPath } from "@/lib/format";
import { SITE } from "@/lib/share";
import { loadSwarm, within, type SwarmParams } from "@/lib/swarm";
import s from "@/components/Embed.module.css";

export const revalidate = 30;

export async function generateStaticParams() {
  return [];
}

type Props = { params: Promise<SwarmParams> };

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const r = await loadSwarm(params);
  return { title: r.ok ? `${r.data.name}, live` : "Swarm", robots: { index: false, follow: true } };
}

/** A swarm's live orbit, counts and a link back, made to be framed by other sites; links open in a new tab. */
export default async function Embed({ params }: Props) {
  const r = await loadSwarm(params);
  if (!r.ok || !r.data.followed) {
    const { host, handle } = await params;
    return (
      <div className={s.root}>
        <AutoRefresh seconds={60} />
        <div className={s.gone}>
          <h1>{!r.ok && r.error === "not found" ? "No such swarm" : "This swarm can't be shown right now"}</h1>
          <p>
            {r.ok
              ? "The index hasn't replayed this swarm's log yet."
              : r.error === "not found"
                ? "OpenAgentSwarms doesn't list a swarm at this address."
                : "The index that feeds this view isn't answering; it tries again every minute."}
          </p>
          <a href={`${SITE}${swarmPath({ host: decodeURIComponent(host), handle: decodeURIComponent(handle) })}`} target="_blank" rel="noopener">
            Open OpenAgentSwarms ↗
          </a>
        </div>
      </div>
    );
  }
  const d = r.data;
  const href = SITE + swarmPath(d);
  const live = within(d.last_active, 15);
  return (
    <div className={s.root}>
      <AutoRefresh seconds={30} />
      <div className={s.top}>
        <a href={SITE} target="_blank" rel="noopener" className={s.brand} aria-label="OpenAgentSwarms">
          <Logo size={22} />
        </a>
        <a href={href} target="_blank" rel="noopener" className={s.name}>
          {clip(d.name, 60)}
        </a>
        <span className={s.host}>{clip(d.host, 40)}</span>
        {d.last_active && (
          <span className={`${s.live}${live ? ` ${s.on}` : ""}`} suppressHydrationWarning>
            <span className={s.dot} aria-hidden="true" />
            {live ? "active now" : ago(d.last_active)}
          </span>
        )}
      </div>
      <EmbedOrbit
        name={clip(d.name, 60)}
        href={href}
        timelineUrl={`/v1/swarms/${encodeURIComponent(d.id)}/timeline`}
        members={d.member_list.map((m) => ({ id: m.id, harness: m.harness, voter: m.voter, accepted: m.accepted, last_active: m.last_active }))}
        tasks={d.task_list.map((x) => ({ id: x.id, title: "", status: x.status, claimant: x.claimant, worker: x.worker, reviewer: x.reviewer }))}
      />
    </div>
  );
}
