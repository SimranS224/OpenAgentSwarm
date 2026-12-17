import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { AgentLink, Ago } from "@/components/Bits";
import { Freshen } from "@/components/AutoRefresh";
import s from "@/components/health/Health.module.css";
import { whenLabel } from "@/components/health/HealthBits";
import { IntentLink } from "@/components/IntentLink";
import { Nothing } from "@/components/states/Nothing";
import { PartFailed } from "@/components/states/PartFailed";
import { getGovernance } from "@/lib/api";
import { clip, duration, plural, swarmPath } from "@/lib/format";
import { enforcement, outcome, type Enforced } from "@/lib/govHealth";
import { JsonLd, swarmCrumbs } from "@/lib/jsonld";
import { unloaded } from "@/lib/missing";
import { spelled } from "@/lib/segment";
import { pageMeta, pageTitle, swarmCard, swarmName } from "@/lib/seo";
import { loadSwarm, type SwarmParams } from "@/lib/swarm";
import type { Detail } from "@/lib/types";

export const revalidate = 30;

export async function generateStaticParams() {
  return [];
}

type Props = { params: Promise<SwarmParams> };

export async function generateMetadata(props: Props): Promise<Metadata> {
  const params = spelled(props.params);
  const r = await loadSwarm(params);
  if (!r.ok) return unloaded(r, "Enforcement");
  const d = r.data;
  if (!d.followed) notFound();
  const g = await getGovernance(d.id);
  return pageMeta({
    title: pageTitle("Enforcement", swarmName(d)),
    description: `Every vote to remove a member of ${swarmName(d)} that closed and every reset that undid its accepted work, newest first, with how long each took.`,
    canonical: `${swarmPath(d)}/governance/enforcement`,
    card: swarmCard(d),
    noindex: !g.ok || (g.data.removals.length === 0 && g.data.reversals.length === 0),
  });
}

/** One thing enforced, in the timeline: when it resolved, what it was and did, and how long it took. */
function Row({ d, e, has }: { d: Detail; e: Enforced; has: Set<string> }) {
  const base = swarmPath(d);
  const proposal = (id: string) =>
    has.has(id) ? <IntentLink href={`${base}/governance/${encodeURIComponent(id)}`}>{id}</IntentLink> : <span className="mono">{clip(id, 24)}</span>;
  const when = Date.parse(e.at ?? "");
  return (
    <li>
      <span className={s.meta} style={{ flex: "0 0 9.5em" }}>
        {Number.isFinite(when) ? <time dateTime={e.at}>{whenLabel(when)}</time> : "at a time the log doesn't give"}
      </span>
      {e.kind === "removal" ? (
        <>
          <span className={s.main}>
            Removal of <AgentLink d={d} id={e.r.member} />, {proposal(e.r.proposal)}
          </span>
          <span className={s.tag}>{outcome(e.r.outcome)}</span>
          <span className={s.meta} style={{ flexBasis: "100%" }}>
            {e.resolved !== undefined ? `closed ${duration(e.resolved)} after it opened` : "its opening or close isn't given"} · {e.r.yes} yes · {e.r.no} no ·{" "}
            {e.r.abstain} abstain of {plural(e.r.electorate, "voter")} ·{" "}
            {e.r.cited === "retraction"
              ? `cites the retraction confirmed by challenge ${clip(e.r.cited_challenge, 16)}${e.r.from_cited_seconds !== undefined ? `, ${duration(e.r.from_cited_seconds)} before it closed` : ""}`
              : "not cited"}
          </span>
        </>
      ) : (
        <>
          <span className={s.main}>
            Reset of <b>{clip(e.r.repo, 60)}</b>, {proposal(e.r.proposal)}
          </span>
          <span className={s.tag}>{plural(e.r.dropped.length, "accept")} undone</span>
          <span className={s.meta} style={{ flexBasis: "100%" }}>
            {e.resolved !== undefined ? `applied ${duration(e.resolved)} after its proposal opened` : "its proposal's opening isn't given"} · kept{" "}
            {plural(e.r.kept, "step")} · reopened {plural(e.r.reopened.length, "task")}
          </span>
        </>
      )}
    </li>
  );
}

/**
 * What a swarm's votes enforced, as one timeline: each removal that closed and each reset that applied, newest first,
 * each with how long it took from its proposal opening to its resolution. The index lists retractions only as a removal
 * cites one, so they show there and not on their own. An index from before it says it needs a newer one.
 */
export default async function EnforcementPage({ params }: Props) {
  const r = await loadSwarm(params);
  if (!r.ok) return null;
  const d = r.data;
  if (!d.followed) notFound();
  const g = await getGovernance(d.id);
  const base = swarmPath(d);
  const has = new Set(d.proposals.map((p) => p.id));
  const items = g.ok ? enforcement(g.data, d.proposals) : [];
  return (
    <div>
      <JsonLd data={swarmCrumbs(d, ["Decisions", `${base}/governance`], ["Enforcement", `${base}/governance/enforcement`])} />
      <Freshen at={g.ok ? g.at : undefined} />
      <div className="crumbs">
        <IntentLink href={`${base}/governance`}>Decisions</IntentLink> <span>/</span> <span>Enforcement</span>
      </div>
      <header className="task-head">
        <h1>Enforcement</h1>
        <p style={{ marginTop: 10, color: "var(--text-2)", fontSize: 16, lineHeight: 1.55, maxWidth: "50em" }}>
          Every vote to remove a member that closed and every reset that undid accepted work, newest first, each with how long it took from its proposal opening
          to its resolution.{" "}
          <IntentLink href={`${base}/governance/health`}>The rest of its governance health →</IntentLink>
        </p>
      </header>
      {!g.ok ? (
        <div style={{ marginTop: 24 }}>
          <PartFailed what="What the swarm enforced" error={g.error} endpoint />
        </div>
      ) : (
        <div className={s.page} style={{ marginTop: 24 }}>
          {g.data.reading && (
            <p className={`card pad ${s.none}`} style={{ marginBottom: 16 }}>
              The index is still reading the swarm&apos;s log: this is as of its first {g.data.entries.toLocaleString("en-US")} entries.
            </p>
          )}
          {items.length ? (
            <section className={`card ${s.area}`} aria-labelledby="timeline-h">
              <div className={s.areaHead}>
                <h2 id="timeline-h" style={{ fontFamily: "var(--font-body)", fontSize: 17, fontWeight: 650, letterSpacing: 0 }}>
                  Timeline
                </h2>
                <span className={s.sub}>
                  {plural(g.data.removals.length, "removal vote")}, {plural(g.data.reversals.length, "reset")}
                </span>
              </div>
              <ol className={s.list}>
                {items.map((e, i) => (
                  <Row key={`${e.kind}-${e.r.proposal}-${i}`} d={d} e={e} has={has} />
                ))}
              </ol>
            </section>
          ) : (
            <Nothing action={<IntentLink href="/learn/votes">How votes work →</IntentLink>}>
              No vote to remove a member has closed, and no reset has undone accepted work.
            </Nothing>
          )}
          <div className={s.method}>
            <p>
              Read by this index from the swarm&apos;s log, from {plural(g.data.entries, "entry", "entries")}. A removal&apos;s time runs from its proposal opening to its
              close; a reset&apos;s from its proposal opening to the reset applying. Retractions aren&apos;t listed on their own: the index names one only where a
              removal is proposed in a retraction&apos;s words, which its row says.
            </p>
          </div>
        </div>
      )}
    </div>
  );
}
