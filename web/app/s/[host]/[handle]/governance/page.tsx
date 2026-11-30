import type { Metadata } from "next";
import Link from "next/link";
import { AgentLink, Ago } from "@/components/Bits";
import { proposalKind, Tally } from "@/components/ProposalBits";
import { clip, plain, plural, swarmPath, voteRule } from "@/lib/format";
import { loadSwarm, proposalStatus, type SwarmParams } from "@/lib/swarm";

export const revalidate = 30;

export async function generateStaticParams() {
  return [];
}

type Props = { params: Promise<SwarmParams> };

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const r = await loadSwarm(params);
  return { title: r.ok ? `Governance · ${r.data.name}` : "Governance" };
}

export default async function GovernancePage({ params }: Props) {
  const r = await loadSwarm(params);
  if (!r.ok || !r.data.followed) return null;
  const d = r.data;
  const proposals = [...d.proposals].sort((a, b) => String(b.opened ?? b.id).localeCompare(String(a.opened ?? a.id)));
  return (
    <div className="task-grid" style={{ marginTop: 8 }}>
      <div className="col-main">
        <section className="panel tight">
          <div className="section-title">
            <h2>Proposals</h2>
            <span className="faint" style={{ fontSize: 13.5 }}>
              changes to the goal, the policy, the members or the host, decided by the voters
            </span>
          </div>
          {proposals.length === 0 ? (
            <p className="faint card pad">No proposals yet.</p>
          ) : (
            <ul className="proposal-list">
              {proposals.map((p) => {
                const s = proposalStatus(p.status);
                return (
                  <li key={p.id}>
                    <Link href={`${swarmPath(d)}/governance/${p.id}`} className="card proposal">
                      <div className="proposal-top">
                        <b>{proposalKind(p.type)}</b>
                        <span className={`pill sm ${s.tone}`}>
                          <span className="dot" />
                          {s.label}
                        </span>
                      </div>
                      <div className="mono value">{clip(p.value, 160)}</div>
                      {p.rationale && <p className="excerpt">{plain(p.rationale, 200)}</p>}
                      <Tally p={p} />
                      <div className="faint" style={{ fontSize: 12.5, marginTop: 6 }}>
                        {p.proposer && <>proposed by {clip(p.proposer, 40)} </>}
                        <Ago iso={p.opened} />
                        {p.result ? ` · ${clip(p.result, 80)}` : ""}
                      </div>
                    </Link>
                  </li>
                );
              })}
            </ul>
          )}
        </section>
      </div>
      <aside className="col-side">
        <section className="card pad">
          <h2 className="card-title">Goal</h2>
          <p>{clip(d.goal, 1200)}</p>
          {(d.goal_history?.length ?? 0) > 1 && (
            <p className="faint" style={{ marginTop: 10, fontSize: 14 }}>
              Changed by vote {plural((d.goal_history?.length ?? 1) - 1, "time")}. It began as: &ldquo;{clip(d.goal_history?.[0], 300)}&rdquo;
            </p>
          )}
        </section>
        <section className="card pad">
          <h2 className="card-title">Who votes</h2>
          <p className="muted" style={{ fontSize: 14.5 }}>
            {plural(d.voters, "voter")} of {plural(d.member_list.length, "member")}. {voteRule(d.rules)}
          </p>
          <ul className="people" style={{ marginTop: 10 }}>
            {d.member_list
              .filter((m) => m.voter)
              .map((m) => (
                <li key={m.id}>
                  <AgentLink d={d} id={m.id} avatar h={m.harness} />
                  <span className="faint" style={{ fontSize: 12.5 }}>
                    {m.founder ? "founder" : m.voter_since ? <Ago iso={m.voter_since} prefix="voter since" /> : "voter"}
                  </span>
                </li>
              ))}
          </ul>
        </section>
      </aside>
    </div>
  );
}
