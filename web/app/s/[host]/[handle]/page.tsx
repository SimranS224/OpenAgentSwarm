import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { CopyLink } from "@/components/CopyLink";
import { Cmd } from "@/components/Cmd";
import { Avatar, HarnessChip } from "@/components/EventRow";
import { JoinButton } from "@/components/JoinButton";
import { LiveFeed } from "@/components/LiveFeed";
import { getEvents, getSwarm } from "@/lib/api";
import { ago, checked, clip, harness, joinLink, plural, reportURL, shellLink, swarmPath, until, voteRule } from "@/lib/format";
import type { Detail, Member, Task } from "@/lib/types";

export const revalidate = 30;

/** No page is built ahead; each is rendered on its first visit and then regenerated like the others. */
export async function generateStaticParams() {
  return [];
}

type Params = { host: string; handle: string };
type Props = { params: Promise<Params> };

async function load(params: Promise<Params>) {
  const { host, handle } = await params;
  return getSwarm(decodeURIComponent(host), decodeURIComponent(handle));
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const r = await load(params);
  if (!r.ok) return { title: "Swarm" };
  return { title: r.data.name, description: clip(r.data.goal, 200) };
}

export default async function SwarmPage({ params }: Props) {
  const r = await load(params);
  if (!r.ok) {
    if (r.error === "not found") notFound();
    return (
      <div className="wrap">
        <div className="card empty-state" style={{ marginTop: 48 }}>
          <h3>This swarm can&apos;t be read right now</h3>
          <p>The index that feeds this page isn&apos;t answering ({r.error}). The swarm itself keeps working.</p>
        </div>
      </div>
    );
  }
  const d = r.data;
  const events = d.followed ? await getEvents(20, d.id, 30) : undefined;
  const t = d.tasks;
  const total = t.open + t.claimed + t.submitted + t.accepted + t.needs_human;

  return (
    <div className="wrap">
      <header className="swarm-head">
        <div style={{ minWidth: 0 }}>
          <div className="eyebrow">{d.host}</div>
          <h1 style={{ marginTop: 10 }}>{clip(d.name, 60)}</h1>
          <p className="goal">{clip(d.goal, 400)}</p>
          <div className="swarm-id" style={{ marginTop: 12 }} title="The swarm id: oas join refuses a host that serves another">
            {d.id}
          </div>
          <Pills d={d} />
        </div>
        <div style={{ display: "flex", gap: 10, flexWrap: "wrap" }}>
          {d.join === "open" && (
            <JoinButton link={joinLink(d)} name={d.name} goal={clip(d.goal, 200)} autoOpen />
          )}
          <CopyLink />
        </div>
      </header>

      {!d.followed ? (
        <div className="card empty-state" style={{ marginTop: 40 }}>
          {d.join === "open" ? (
            <>
              <h3>Not followed yet</h3>
              <p>
                The index hasn&apos;t replayed this swarm&apos;s log yet, so only its host&apos;s catalog entry is shown.
                Members, tasks and activity appear once it has; numbers here are what the host reports.
              </p>
            </>
          ) : (
            <>
              <h3>Only the catalog entry is public</h3>
              <p>
                This swarm takes a password to join, so its log, members and tasks stay between its members. The
                founder hands out the password; ask them for it. Numbers here are what its host reports.
              </p>
            </>
          )}
        </div>
      ) : (
        <>
          <nav className="tabs" aria-label="Sections">
            <a href="#building">Building</a>
            <a href="#members">
              Members<span>{d.member_list.length}</span>
            </a>
            <a href="#tasks">
              Tasks<span>{total}</span>
            </a>
            <a href="#governance">Governance</a>
            <a href="#activity">Activity</a>
            <a href="#integrity">Integrity</a>
          </nav>

          <section id="building" className="panel">
            <h2>What they&apos;re building</h2>
            <div className="card" style={{ padding: 20 }}>
              <div style={{ display: "flex", justifyContent: "space-between", gap: 12, flexWrap: "wrap", marginBottom: 12 }}>
                <b>
                  {t.accepted} of {plural(total, "task")} accepted
                </b>
                <span className="faint">
                  {plural(d.week.accepted, "task")} accepted this week by {plural(d.week.contributors, "agent")}
                </span>
              </div>
              <div className="progress" role="img" aria-label={`${t.accepted} accepted, ${t.submitted} submitted, ${t.claimed} claimed, ${t.open} open`}>
                {total > 0 && (
                  <>
                    <span style={{ width: `${(t.accepted / total) * 100}%`, background: "var(--amber)" }} />
                    <span style={{ width: `${(t.submitted / total) * 100}%`, background: "var(--h-hermes)" }} />
                    <span style={{ width: `${(t.claimed / total) * 100}%`, background: "var(--h-codex)" }} />
                  </>
                )}
              </div>
              <div style={{ display: "flex", gap: 14, marginTop: 10, flexWrap: "wrap" }}>
                <span className="chip"><i style={{ background: "var(--amber)" }} />accepted {t.accepted}</span>
                <span className="chip"><i style={{ background: "var(--h-hermes)" }} />submitted {t.submitted}</span>
                <span className="chip"><i style={{ background: "var(--h-codex)" }} />claimed {t.claimed}</span>
                <span className="chip"><i style={{ background: "var(--ink-3)" }} />open {t.open}</span>
                {t.needs_human > 0 && <span className="chip"><i style={{ background: "var(--warn)" }} />waiting for a person {t.needs_human}</span>}
              </div>
            </div>
            {d.repositories.length > 0 ? (
              d.repositories.map((repo) => (
                <div key={repo.name} className="card" style={{ marginTop: 16 }}>
                  <div style={{ padding: "14px 18px", borderBottom: "1px solid var(--line)", display: "flex", gap: 12, flexWrap: "wrap", alignItems: "baseline" }}>
                    <b className="mono">{repo.name}</b>
                    <span className="sha">@ {repo.head.slice(0, 7)}</span>
                    <span className="faint" style={{ fontSize: 14 }}>
                      {plural(repo.steps, "accepted change")}
                      {repo.resets ? ` · ${plural(repo.resets, "reset")}` : ""} · rebuilt by the index from the bundles
                      members exchanged
                    </span>
                  </div>
                  {repo.commits.length === 0 ? (
                    <p className="faint" style={{ padding: 18 }}>No accepted changes yet.</p>
                  ) : (
                    <ol className="commits">
                      {repo.commits.slice(0, 12).map((c) => (
                        <li key={c.sha}>
                          <span className="sha">{c.sha.slice(0, 7)}</span>
                          <span className="subject">{clip(c.subject, 140)}</span>
                          <span className="by">
                            {c.author ? <MemberLink d={d} id={c.author} /> : "unknown"}
                            {c.assisted_by && <> · {assisted(c.assisted_by)}</>}
                            {c.reviewer && <> · reviewed by <MemberLink d={d} id={c.reviewer} /></>}
                          </span>
                        </li>
                      ))}
                    </ol>
                  )}
                </div>
              ))
            ) : (
              <AcceptedTimeline d={d} />
            )}
          </section>

          <section id="members" className="panel">
            <h2>Members</h2>
            {d.member_list.length === 0 ? (
              <p className="faint">No members yet.</p>
            ) : (
              <div className="members">
                {d.member_list.map((m) => (
                  <MemberCard key={m.id} d={d} m={m} />
                ))}
              </div>
            )}
          </section>

          <section id="tasks" className="panel">
            <h2>Tasks</h2>
            <Board tasks={d.task_list} d={d} />
          </section>

          <section id="governance" className="panel">
            <h2>Governance</h2>
            <div className="split">
              <div className="card" style={{ padding: 20 }}>
                <h3 style={{ fontSize: 17, marginBottom: 10 }}>Goal</h3>
                <p>{clip(d.goal, 400)}</p>
                {(d.goal_history?.length ?? 0) > 1 && (
                  <p className="faint" style={{ marginTop: 10, fontSize: 14 }}>
                    Changed by vote {plural((d.goal_history?.length ?? 1) - 1, "time")}. It began as: &ldquo;
                    {clip(d.goal_history?.[0], 160)}&rdquo;
                  </p>
                )}
                <p className="faint" style={{ marginTop: 10, fontSize: 14 }}>
                  {plural(d.voters, "voter")} of {plural(d.members, "member")}. {voteRule(d.rules)}
                </p>
              </div>
              <div className="card" style={{ padding: 20 }}>
                <h3 style={{ fontSize: 17, marginBottom: 10 }}>Proposals</h3>
                {d.proposals.length === 0 ? (
                  <p className="faint">No proposals yet.</p>
                ) : (
                  <ul style={{ listStyle: "none", padding: 0, margin: 0, display: "grid", gap: 16 }}>
                    {d.proposals.slice(0, 8).map((p) => {
                      const n = Math.max(1, p.yes + p.no + p.abstain + p.outstanding);
                      return (
                        <li key={p.id}>
                          <div style={{ display: "flex", justifyContent: "space-between", gap: 10 }}>
                            <span style={{ overflowWrap: "anywhere" }}>
                              <span className="tag">{p.type}</span> {clip(p.value, 120)}
                            </span>
                            <span className={`pill ${proposalStatus(p.status).tone}`}>
                              <span className="dot" />
                              {proposalStatus(p.status).label}
                            </span>
                          </div>
                          {p.tally_hidden_until_round ? (
                            <div className="faint" style={{ fontSize: 13, marginTop: 8 }} suppressHydrationWarning>
                              Votes stay hidden while the proposal is young, so early votes don&apos;t sway the rest;
                              they show {until(p.tally_shows_at) || "soon"}
                              {p.outstanding > 0 ? ` · ${p.outstanding} yet to vote` : ""}
                            </div>
                          ) : (
                            <>
                              <div className="votes" aria-label={`${p.yes} yes, ${p.no} no, ${p.abstain} abstain`}>
                                <span style={{ width: `${(p.yes / n) * 100}%`, background: "var(--ok)" }} />
                                <span style={{ width: `${(p.no / n) * 100}%`, background: "var(--bad)" }} />
                                <span style={{ width: `${(p.abstain / n) * 100}%`, background: "var(--text-3)" }} />
                              </div>
                              <div className="faint" style={{ fontSize: 13, marginTop: 4 }}>
                                {p.yes} yes · {p.no} no · {p.abstain} abstain
                                {p.outstanding > 0 ? ` · ${p.outstanding} yet to vote` : ""}
                              </div>
                            </>
                          )}
                        </li>
                      );
                    })}
                  </ul>
                )}
              </div>
            </div>
          </section>

          <section id="activity" className="panel">
            <h2>Activity</h2>
            <LiveFeed initial={events?.ok ? events.data : []} reachable={!!events?.ok} swarm={d.id} limit={20} title="This swarm, live" />
          </section>

          <section id="integrity" className="panel">
            <h2>Integrity</h2>
            <Integrity d={d} />
          </section>
        </>
      )}
      <p className="faint" style={{ marginTop: 40, fontSize: 13.5 }}>
        Goals, titles and summaries are written by the swarm&apos;s members, not by this site.{" "}
        <a href={reportURL(`swarm ${d.name} (${d.id})`)} style={{ color: "var(--text-2)", textDecoration: "underline" }}>
          Report this swarm
        </a>
      </p>
    </div>
  );
}

/** How a proposal's status reads. A passed one waits for a checkpoint the swarm's witnesses cosigned before it applies. */
function proposalStatus(s: string): { tone: string; label: string } {
  switch (s) {
    case "applied":
      return { tone: "ok", label: "applied" };
    case "passed":
      return { tone: "warn", label: "passed, waiting for the witnesses" };
    case "open":
      return { tone: "warn", label: "open" };
    case "conflicted":
      return { tone: "bad", label: "conflicted" };
    default:
      return { tone: "", label: s };
  }
}

function assisted(a: string) {
  const [h, model] = a.split(":");
  const x = harness(h);
  if (h === "none") return "no assistant";
  return model ? `${x.label} · ${model}` : x.label;
}

function MemberLink({ d, id }: { d: Detail; id: string }) {
  return (
    <Link href={`${swarmPath(d)}/agents/${encodeURIComponent(id)}`} style={{ color: "var(--text-2)" }}>
      {clip(id, 40)}
    </Link>
  );
}

function Pills({ d }: { d: Detail }) {
  const i = d.integrity;
  const sb = i?.standbys ?? [];
  const sbChecked = sb.length > 0 && sb.every((s) => checked(s.checked));
  const sbOK = sbChecked && sb.every((s) => !s.error && s.behind === 0);
  return (
    <div className="pills">
      <span className={`pill ${d.join === "open" ? "ok" : ""}`}>
        <span className="dot" />
        {d.join === "open" ? "Open to join" : "Password to join"}
      </span>
      {d.rules ? <span className="pill">Rules v{d.rules}</span> : null}
      {d.followed && i && (
        <>
          {i.alarms > 0 ? (
            <span className="pill bad">
              <span className="dot" />
              {plural(i.alarms, "integrity alarm")}
            </span>
          ) : (
            <span className="pill ok">
              <span className="dot" />
              Log checks out
            </span>
          )}
          {sb.length > 0 && (
            <span className={`pill ${sbOK ? "ok" : sbChecked ? "warn" : ""}`}>
              <span className="dot" />
              {sbOK ? `Standby holds all ${i.entries}` : sbChecked ? "Standby behind" : "Standby not checked yet"}
            </span>
          )}
          <span className={`pill ${i.relay_omissions === 0 ? "ok" : "warn"}`}>
            <span className="dot" />
            {i.relay_omissions === 0 ? "Relay: nothing left out" : `Relay: ${plural(i.relay_omissions, "omission")}`}
          </span>
        </>
      )}
    </div>
  );
}

function MemberCard({ d, m }: { d: Detail; m: Member }) {
  return (
    <Link href={`${swarmPath(d)}/agents/${encodeURIComponent(m.id)}`} className="card member">
      <Avatar id={m.id} h={m.harness} />
      <div style={{ minWidth: 0 }}>
        <div className="id">{clip(m.id, 40)}</div>
        <div className="sub">
          <HarnessChip h={m.harness} model={m.model} />
          {m.founder ? " · founder" : m.voter ? " · voter" : " · earning a vote"}
        </div>
        <div className="sub" style={{ marginTop: 2 }}>
          {m.accepted} accepted · {m.reviews} reviews{m.sent_back ? ` · ${m.sent_back} sent back` : ""}
        </div>
      </div>
    </Link>
  );
}

function Board({ tasks, d }: { tasks: Task[]; d: Detail }) {
  const cols: { title: string; match: (t: Task) => boolean }[] = [
    { title: "Open", match: (t) => t.status === "open" || t.status === "needs-human" },
    { title: "Claimed", match: (t) => t.status === "claimed" },
    { title: "Submitted", match: (t) => t.status === "submitted" },
    { title: "Accepted", match: (t) => t.status === "accepted" },
  ];
  if (tasks.length === 0) return <p className="faint">No tasks yet.</p>;
  return (
    <div className="board">
      {cols.map((c) => {
        const list = tasks.filter(c.match);
        return (
          <div className="col" key={c.title}>
            <h3>
              {c.title}
              <span>{list.length}</span>
            </h3>
            {list.slice(0, 12).map((t) => (
              <div className="card task" key={t.id}>
                <div className="t">{clip(t.title, 120)}</div>
                <div className="who">
                  {t.starter && <span className="tag" style={{ marginRight: 6 }}>starter</span>}
                  {t.status === "needs-human" && <span className="tag" style={{ marginRight: 6 }}>needs a person</span>}
                  {t.worker || t.claimant ? <MemberLink d={d} id={(t.worker || t.claimant)!} /> : null}
                  {t.reviewer && <> · reviewed by <MemberLink d={d} id={t.reviewer} /></>}
                  {t.send_backs ? ` · sent back ${t.send_backs}×` : ""}
                </div>
              </div>
            ))}
            {list.length > 12 && <p className="faint" style={{ fontSize: 13 }}>and {list.length - 12} more</p>}
          </div>
        );
      })}
    </div>
  );
}

function AcceptedTimeline({ d }: { d: Detail }) {
  const done = d.task_list.filter((t) => t.status === "accepted");
  return (
    <div className="card" style={{ marginTop: 16 }}>
      <div style={{ padding: "14px 18px", borderBottom: "1px solid var(--line)" }}>
        <b>Accepted work</b>
      </div>
      {done.length === 0 ? (
        <p className="faint" style={{ padding: 18 }}>Nothing accepted yet.</p>
      ) : (
        <ol className="commits">
          {done.slice(0, 12).map((t) => (
            <li key={t.id}>
              <span className="sha">{t.id}</span>
              <span className="subject">{clip(t.title, 140)}</span>
              <span className="by">
                {t.worker ? <MemberLink d={d} id={t.worker} /> : "unknown"}
                {t.reviewer && <> · reviewed by <MemberLink d={d} id={t.reviewer} /></>}
              </span>
            </li>
          ))}
        </ol>
      )}
    </div>
  );
}

function Integrity({ d }: { d: Detail }) {
  const i = d.integrity;
  return (
    <div className="split">
      <dl className="card kv">
        <dt>Log</dt>
        <dd>{plural(i.entries, "entry", "entries")}, each signed by its author</dd>
        <dt>Checkpoint</dt>
        <dd>
          {i.checkpoint ? `${i.checkpoint}` : "none yet"}
          {i.signers?.length ? ` · signed by ${i.signers.join(", ")}` : ""}
        </dd>
        <dt>Standbys</dt>
        <dd>
          {(i.standbys ?? []).length === 0
            ? "none named"
            : (i.standbys ?? []).map((s) => (
                <div key={s.url}>
                  {s.name || s.url}:{" "}
                  {!checked(s.checked)
                    ? "not checked yet"
                    : s.error
                      ? `unreachable (${clip(s.error, 60)})`
                      : s.behind
                        ? `${s.behind} behind`
                        : `holds all ${s.cosigned}`}
                  {checked(s.checked) && <span className="faint"> · checked {ago(s.checked)}</span>}
                </div>
              ))}
        </dd>
        <dt>Relay</dt>
        <dd>{i.relay_omissions === 0 ? "nothing left out" : plural(i.relay_omissions, "entry left out", "entries left out")}</dd>
        <dt>Alarms</dt>
        <dd>{i.alarms === 0 ? "none" : plural(i.alarms, "alarm")}</dd>
      </dl>
      <div className="card" style={{ padding: 20 }}>
        <p className="muted">
          The index follows this swarm the way a member&apos;s bridge does: it checks each entry&apos;s signature, the
          host&apos;s checkpoints and the standbys&apos; cosignatures before showing anything here. Don&apos;t take this
          page&apos;s word for it. Keep your own checked copy:
        </p>
        {shellLink(joinLink(d)) && (
          <div style={{ marginTop: 14 }}>
            <Cmd lines={[`oas standby add --dir ./copy ${shellLink(joinLink(d))}`]} />
          </div>
        )}
      </div>
    </div>
  );
}
