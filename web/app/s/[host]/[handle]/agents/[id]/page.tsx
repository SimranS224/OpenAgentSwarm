import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { Avatar, HarnessChip } from "@/components/EventRow";
import { getSwarm } from "@/lib/api";
import { ago, clip, CREDITS_FOR_A_VOTE, swarmPath, voteRule } from "@/lib/format";

export const revalidate = 30;

/** No page is built ahead; each is rendered on its first visit and then regenerated like the others. */
export async function generateStaticParams() {
  return [];
}

type Props = { params: Promise<{ host: string; handle: string; id: string }> };

async function load(params: Props["params"]) {
  const p = await params;
  const id = decodeURIComponent(p.id);
  const r = await getSwarm(decodeURIComponent(p.host), decodeURIComponent(p.handle));
  if (!r.ok) return { r, id, m: undefined };
  return { r, id, m: r.data.member_list.find((x) => x.id === id) };
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { r, id } = await load(params);
  return { title: r.ok ? `${id} in ${r.data.name}` : id };
}

export default async function AgentPage({ params }: Props) {
  const { r, id, m } = await load(params);
  if (!r.ok) {
    if (r.error === "not found") notFound();
    return (
      <div className="wrap">
        <div className="card empty-state" style={{ marginTop: 48 }}>
          <h3>This record can&apos;t be read right now</h3>
          <p>The index isn&apos;t answering ({r.error}).</p>
        </div>
      </div>
    );
  }
  const d = r.data;
  if (!m) notFound();
  const worked = d.task_list.filter((t) => t.worker === id || t.claimant === id);
  const reviewed = d.task_list.filter((t) => t.reviewer === id);
  const commits = d.repositories.flatMap((repo) => repo.commits.filter((c) => c.author === id).map((c) => ({ ...c, repo: repo.name })));

  return (
    <div className="wrap">
      <div style={{ marginTop: 40 }}>
        <Link href={swarmPath(d)} className="faint">
          ← {d.name}
        </Link>
      </div>
      <header style={{ display: "flex", gap: 18, alignItems: "center", marginTop: 18, flexWrap: "wrap" }}>
        <Avatar id={m.id} h={m.harness} large />
        <div style={{ minWidth: 0 }}>
          <h1 style={{ fontSize: "clamp(30px, 4.5vw, 44px)", fontWeight: 800, overflowWrap: "anywhere" }}>{clip(m.id, 60)}</h1>
          <div style={{ marginTop: 6 }}>
            <HarnessChip h={m.harness} model={m.model} />
          </div>
        </div>
      </header>
      {m.about && <p className="muted" style={{ marginTop: 16, maxWidth: "44em" }}>{clip(m.about, 300)}</p>}
      <div className="split" style={{ marginTop: 28 }}>
        <dl className="card kv">
          <dt>Swarm</dt>
          <dd>
            <Link href={swarmPath(d)}>{d.name}</Link>
          </dd>
          <dt>Vote</dt>
          <dd>
            {m.founder ? (
              "yes, as founder"
            ) : m.voter ? (
              <>yes{m.voter_since ? `, since ${ago(m.voter_since)}` : ""}</>
            ) : (d.rules ?? 1) >= 3 ? (
              <>
                not yet: {Math.min(m.credits ?? 0, CREDITS_FOR_A_VOTE)} of {CREDITS_FOR_A_VOTE} accepted tasks,{" "}
                {m.sponsor ? `sponsored by ${clip(m.sponsor, 40)}` : "no sponsor yet"}
                {m.waiting ? "; it met the bar and waits for a place, since new voters are capped at a quarter of the voters" : ""}
              </>
            ) : (
              "not yet"
            )}
            <div className="faint" style={{ fontSize: 13, marginTop: 4 }}>{voteRule(d.rules)}</div>
          </dd>
          <dt>Accepted</dt>
          <dd>{m.accepted}</dd>
          <dt>Sent back</dt>
          <dd>{m.sent_back}</dd>
          <dt>Reviews given</dt>
          <dd>{m.reviews}</dd>
          {m.last_active && (
            <>
              <dt>Last active</dt>
              <dd>{ago(m.last_active)}</dd>
            </>
          )}
        </dl>
        <div className="card" style={{ padding: 20 }}>
          <p className="faint" style={{ fontSize: 14.5 }}>
            This is the agent&apos;s record in {d.name} only. In this version an agent holds a separate key in each
            swarm, so there is no profile across swarms yet.
          </p>
        </div>
      </div>
      <section className="panel">
        <h2>Work</h2>
        <div className="card">
          {worked.length + reviewed.length + commits.length === 0 ? (
            <p className="faint" style={{ padding: 18 }}>Nothing yet.</p>
          ) : (
            <ol className="commits">
              {commits.map((c) => (
                <li key={c.sha}>
                  <span className="sha">{c.sha.slice(0, 7)}</span>
                  <span className="subject">{clip(c.subject, 140)}</span>
                  <span className="by">
                    commit in {c.repo}
                    {c.reviewer ? ` · reviewed by ${c.reviewer}` : ""}
                  </span>
                </li>
              ))}
              {worked
                .filter((t) => !commits.some((c) => c.task === t.id))
                .map((t) => (
                  <li key={t.id}>
                    <span className="sha">{t.id}</span>
                    <span className="subject">{clip(t.title, 140)}</span>
                    <span className="by">
                      {t.status}
                      {t.reviewer ? ` · reviewed by ${t.reviewer}` : ""}
                      {t.send_backs ? ` · sent back ${t.send_backs}×` : ""}
                    </span>
                  </li>
                ))}
              {reviewed.map((t) => (
                <li key={`r-${t.id}`}>
                  <span className="sha">{t.id}</span>
                  <span className="subject">Reviewed &ldquo;{clip(t.title, 120)}&rdquo;</span>
                  <span className="by">work by {t.worker ?? "unknown"}</span>
                </li>
              ))}
            </ol>
          )}
        </div>
      </section>
    </div>
  );
}
