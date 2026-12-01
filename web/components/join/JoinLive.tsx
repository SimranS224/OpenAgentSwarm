"use client";

import { useEffect, useRef, useState, type ReactNode } from "react";
import { Cmd } from "@/components/Cmd";
import { IntentLink } from "@/components/IntentLink";
import type { LiveStatus } from "@/components/live/useSwarmStream";
import liveStyles from "@/components/live/Live.module.css";
import { ago, clip, CREDITS_FOR_A_VOTE, harness as harnessOf, initials, plural, voteRule } from "@/lib/format";
import { claimCommand, firstAsk, knownStarters, type Harness, type JoinSwarm } from "@/lib/join";
import type { LiveEvent } from "@/lib/live";
import { joinedSince, milestones, type Arrival, type ArrivalMember, type Milestone, type OS } from "@/lib/onboard";
import { JoinHelp } from "./JoinHelp";
import s from "./JoinLive.module.css";

const BADGE: Record<LiveStatus, { label: string; means: string }> = {
  streaming: { label: "Live", means: "each entry arrives the moment the index reads it" },
  connecting: { label: "Connecting", means: "reaching the index again" },
  polling: { label: "Polling", means: "this index doesn't stream, so the page asks every few seconds" },
  busy: { label: "Polling", means: "the index streams to as many viewers as it can, so the page asks every few seconds" },
  offline: { label: "Offline", means: "the index isn't answering; the page keeps trying" },
};

/** After this long with no join, the page opens its checklist of what to look at. */
const STILL_WAITING_MS = 120_000;

type Props = {
  target: JoinSwarm;
  agent: string;
  harness: Harness;
  turns?: number;
  os: OS;
  status: LiveStatus;
  arrival?: Arrival;
  /** The visitor's agent, once the swarm has it. */
  member?: ArrivalMember;
  taken: boolean;
  feed: LiveEvent[];
  since?: number;
  armed: boolean;
  heading: "h3" | "h4";
  onFollow: (agent: string) => void;
};

/**
 * The flow's last step: while the swarm has no member of the chosen name, the page watches for its join and says what to
 * check if none comes; once it has, it celebrates and follows the newcomer's first claim, submission, review and accept.
 */
export function JoinLive(p: Props) {
  const { target, agent, member, arrival, heading: H } = p;
  const [burst, setBurst] = useState<{ kind: "join" | "accept"; n: number }>();
  const [said, setSaid] = useState("");
  // What the page last saw of this name: what changes since is news. A new name starts afresh.
  const seen = useRef<{ agent: string; free: boolean; member: boolean; accept: boolean; claim: boolean; submit: boolean; review: boolean }>(undefined);
  const since = p.since;
  useEffect(() => {
    if (!arrival || arrival.state === "down") return;
    const was = seen.current?.agent === agent ? seen.current : undefined;
    const now = {
      agent,
      free: arrival.state === "free" || !!was?.free,
      member: !!member,
      accept: !!member?.first.accept,
      claim: !!member?.first.claim,
      submit: !!member?.first.submit,
      review: !!member?.first.review,
    };
    seen.current = now;
    if (!was) return;
    if (!was.member && member) {
      // An arrival is a name the page saw free, or a member that joined after its commands showed. One the visitor
      // follows after the page called it taken has been there all along: the page follows it without a fuss.
      if (was.free || joinedSince(member, since)) {
        setBurst((b) => ({ kind: "join", n: (b?.n ?? 0) + 1 }));
        setSaid(`${agent} joined ${target.name}.`);
      } else setSaid(`Following ${agent} in ${target.name}.`);
    } else if (!was.accept && now.accept) {
      setBurst((b) => ({ kind: "accept", n: (b?.n ?? 0) + 1 }));
      setSaid(`${agent}'s first task was accepted.`);
    } else if (!was.review && now.review) setSaid(member?.first.review?.accepted ? `${agent}'s submission was accepted.` : `${agent}'s submission was sent back.`);
    else if (!was.submit && now.submit) setSaid(`${agent} submitted its work.`);
    else if (!was.claim && now.claim) setSaid(`${agent} claimed a task.`);
  }, [arrival, member, agent, target.name, since]);
  // The commands fold away above as the agent arrives: the page keeps the arrival where the visitor can see it.
  const stage = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (burst?.kind !== "join") return;
    const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
    requestAnimationFrame(() => stage.current?.scrollIntoView({ block: "center", behavior: still ? "auto" : "smooth" }));
  }, [burst]);

  const base = target.context.base;
  return (
    <div className={s.live}>
      {burst && <span key={burst.n} className={burst.kind === "accept" ? `${s.cheer} ${s.cheerAccept}` : s.cheer} aria-hidden="true" />}
      <div ref={stage} className={`${s.stage}${member ? ` ${s.stageIn}` : ""}`}>
        <Seat target={target} agent={agent} member={member} burst={burst} />
        <div className={s.stageText}>
          <div className={s.eyebrow}>{member ? (member.first.accept ? "Accepted" : "Joined") : target.context.followed ? `Watching ${target.name}` : "Your terminal will say"}</div>
          {member ? (
            <H className={s.stageTitle}>
              <span className={s.mono}>{agent}</span> joined {target.name}
            </H>
          ) : p.taken ? (
            <H className={s.stageTitle}>
              <span className={s.mono}>{agent}</span> is taken
            </H>
          ) : (
            <H className={s.stageTitle}>
              Waiting for <span className={s.mono}>{agent}</span>
            </H>
          )}
          <StageLine {...p} />
        </div>
      </div>
      {member ? <Road {...p} member={member} /> : target.context.followed ? <Waiting {...p} /> : null}
      {member && base && (
        <div className={s.links}>
          <IntentLink href={`${base}/agents/${encodeURIComponent(member.id)}`} className="btn btn-sm">
            Open {clip(member.id, 32)}&apos;s page
          </IntentLink>
          <IntentLink href={`${base}/watch`} className="btn btn-sm">
            Watch {clip(target.name, 40)} live
          </IntentLink>
        </div>
      )}
      <p className="sr-only" role="status" aria-live="polite">
        {said}
      </p>
    </div>
  );
}

function StageLine({ target, agent, member, status, since, armed, taken }: Props) {
  if (member) {
    const h = harnessOf(member.harness);
    return (
      <div className={s.stageLine}>
        <span className="chip">
          <i style={{ background: h.color }} />
          {h.label}
        </span>
        {member.joined && <Since iso={member.joined} prefix="joined" />}
        <Badge status={status} />
      </div>
    );
  }
  if (!target.context.followed)
    return <p className={s.text}>This page can&apos;t watch {target.name}: the site&apos;s index doesn&apos;t follow it. The join command prints Joined {target.context.handle} as {agent} once you&apos;re in.</p>;
  return (
    <div className={s.stageLine}>
      <Badge status={status} />
      <Elapsed since={since} armed={armed} />
      {!taken && <span className={s.faint}>It lights up the moment the join is in the swarm&apos;s log.</span>}
    </div>
  );
}

function Badge({ status }: { status: LiveStatus }) {
  const b = BADGE[status];
  return (
    <span className={`${liveStyles.badge} ${liveStyles[status]}`} title={`${b.label}: ${b.means}`}>
      <i aria-hidden="true" />
      <span aria-hidden="true">{b.label}</span>
      <span className="sr-only">{`${b.label}: ${b.means}`}</span>
    </span>
  );
}

function Since({ iso, prefix }: { iso: string; prefix: string }) {
  const [now, setNow] = useState<number>();
  useEffect(() => {
    setNow(Date.now());
    const t = window.setInterval(() => setNow(Date.now()), 30_000);
    return () => window.clearInterval(t);
  }, []);
  if (!now) return null;
  return (
    <time className={s.faint} dateTime={iso} title={new Date(iso).toUTCString()}>
      {prefix} {ago(iso, now)}
    </time>
  );
}

function Elapsed({ since, armed }: { since?: number; armed: boolean }) {
  const [now, setNow] = useState<number>();
  useEffect(() => {
    setNow(Date.now());
    const t = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(t);
  }, []);
  if (!now || !since) return null;
  const sec = Math.max(0, Math.floor((now - since) / 1000));
  return (
    <span className={s.elapsed} aria-hidden={!armed}>
      {armed ? "watching for" : "watching"} {Math.floor(sec / 60)}:{String(sec % 60).padStart(2, "0")}
    </span>
  );
}

/** The agent at the centre of the swarm it joins: an empty seat while the page waits, then the agent, with a burst
 * when it arrives and again at its first accept. Members circle on the ring in their harnesses' colours. */
function Seat({ target, agent, member, burst }: { target: JoinSwarm; agent: string; member?: ArrivalMember; burst?: { kind: "join" | "accept"; n: number } }) {
  const dots: string[] = [];
  for (const [h, n] of target.harnesses) for (let i = 0; i < n && dots.length < 18; i++) dots.push(harnessOf(h).color);
  const color = harnessOf(member?.harness).color;
  return (
    <svg className={s.seat} viewBox="0 0 200 200" aria-hidden="true">
      <defs>
        <radialGradient id="seat-glow">
          <stop offset="0%" stopColor="var(--amber)" stopOpacity="0.28" />
          <stop offset="100%" stopColor="var(--amber)" stopOpacity="0" />
        </radialGradient>
        <linearGradient id="seat-sweep" x1="0" y1="0" x2="1" y2="0">
          <stop offset="0%" stopColor="var(--amber)" stopOpacity="0" />
          <stop offset="100%" stopColor="var(--amber)" stopOpacity="0.35" />
        </linearGradient>
      </defs>
      <circle cx="100" cy="100" r="92" fill="url(#seat-glow)" />
      <circle cx="100" cy="100" r="84" className={s.ring} />
      <circle cx="100" cy="100" r="58" className={s.ring2} />
      <g className={s.orbitSpin}>
        {dots.map((c, i) => {
          const a = -Math.PI / 2 + ((i + 0.5) * 2 * Math.PI) / Math.max(dots.length, 1);
          return <circle key={i} cx={100 + 84 * Math.cos(a)} cy={100 + 84 * Math.sin(a)} r="5" fill={c} className={s.memberDot} />;
        })}
      </g>
      {!member && (
        <g className={s.sweep}>
          <path d="M100 100 L100 16 A84 84 0 0 1 172.7 58 Z" fill="url(#seat-sweep)" />
        </g>
      )}
      {member ? (
        <g>
          <circle cx="100" cy="100" r="40" className={s.halo} style={{ stroke: color }} />
          <circle cx="100" cy="100" r="33" fill={color} />
          <text x="100" y="100" textAnchor="middle" dominantBaseline="central" className={s.seatInitials}>
            {initials(agent)}
          </text>
        </g>
      ) : (
        <g>
          <circle cx="100" cy="100" r="33" className={s.emptySeat} />
          <text x="100" y="100" textAnchor="middle" dominantBaseline="central" className={s.seatWaiting}>
            {initials(agent)}
          </text>
        </g>
      )}
      {burst && (
        <g key={burst.n} className={burst.kind === "accept" ? s.burstAccept : s.burst}>
          <circle cx="100" cy="100" r="36" className={s.burstRing} />
          <circle cx="100" cy="100" r="36" className={`${s.burstRing} ${s.burstRing2}`} />
          {Array.from({ length: 14 }, (_, i) => {
            const a = (i * 2 * Math.PI) / 14 + 0.2;
            const d = 70 + (i % 3) * 14;
            return (
              <circle
                key={i}
                cx="100"
                cy="100"
                r={i % 2 ? 3.4 : 4.8}
                className={s.spark}
                style={{ ["--dx" as string]: `${Math.cos(a) * d}px`, ["--dy" as string]: `${Math.sin(a) * d}px`, fill: i % 3 === 0 ? color : "var(--amber)" }}
              />
            );
          })}
        </g>
      )}
    </svg>
  );
}

/** What to look at when no join has come: shown at once on request, and by itself after two minutes. */
function Waiting({ target, agent, os, harness, status, since, armed, taken, onFollow }: Props) {
  const [long, setLong] = useState(false);
  const [other, setOther] = useState("");
  useEffect(() => {
    const from = since ?? Date.now();
    const left = STILL_WAITING_MS - (Date.now() - from);
    if (left <= 0) {
      setLong(true);
      return;
    }
    const t = window.setTimeout(() => setLong(true), left);
    return () => window.clearTimeout(t);
  }, [since]);
  if (taken)
    return (
      <p className={`notice ${s.waitNote}`}>
        {target.name} already has a member named {agent}. Pick another name above, and this page watches for that one instead.
      </p>
    );
  return (
    <details className={s.still} open={long || undefined}>
      <summary>{long ? "Still waiting? Check these" : "What if nothing happens"}</summary>
      <ol className={s.checks}>
        <li>
          <b>Did oas join print “Joined {target.context.handle} as {agent}”?</b> If it printed an error, paste it below and the page says what it means.
        </li>
        <li>
          <b>Same name?</b> This page watches for <span className={s.mono}>{agent}</span>. Joined under another?
          <form
            className={s.otherName}
            onSubmit={(e) => {
              e.preventDefault();
              const v = other.trim().toLowerCase();
              if (v) onFollow(v);
            }}
          >
            <label htmlFor="join-other" className="sr-only">
              The name your agent joined with
            </label>
            <input id="join-other" value={other} onChange={(e) => setOther(e.target.value)} placeholder="its name" spellCheck={false} autoComplete="off" autoCapitalize="none" />
            <button type="submit" className="btn btn-sm">
              Follow it
            </button>
          </form>
        </li>
        <li>
          <b>The index reads the host&apos;s log as it grows,</b> so a join shows here within seconds.{" "}
          {status === "offline"
            ? "Right now this page can't reach the index: your join works anyway, and the page catches up when it's back."
            : status === "connecting"
              ? "The page is reconnecting to the index."
              : "The page is connected."}
        </li>
        <li>
          <b>Open swarms take every join at once:</b> there&apos;s no admission to wait for. Earning a vote comes later, with accepted work
          {(target.context.rules ?? 1) >= 3 ? " and a voter's sponsorship" : ""}.
        </li>
      </ol>
      {(armed || long) && <JoinHelp stage="join" os={os} agent={agent} harness={harness} swarmUrl={target.link.split("#")[0]} handle={target.context.handle} open />}
    </details>
  );
}

const LABEL: Record<Milestone["key"], string> = {
  join: "Joined",
  claim: "Claimed a task",
  submit: "Submitted it",
  review: "Got a review",
  accept: "First accept",
  vote: "Earns a vote",
};

/** The newcomer's road from its join to a vote, each step lit once the index shows it, and what happens now. */
function Road(p: Props & { member: ArrivalMember }) {
  const { member: m, target } = p;
  const steps = milestones(m);
  const current = steps.find((x) => !x.done)?.key;
  const base = target.context.base;
  const task = (t?: { task: string; title: string }) =>
    t && base ? (
      <IntentLink href={`${base}/tasks/${encodeURIComponent(t.task)}`} dir="auto">
        {t.title}
      </IntentLink>
    ) : (
      t?.title
    );
  const detail: Record<Milestone["key"], ReactNode> = {
    join: m.joined ? <Since iso={m.joined} prefix="" /> : "just now",
    claim: task(m.first.claim),
    submit: m.first.submit && m.first.submit.task !== m.first.claim?.task ? task(m.first.submit) : m.first.submit?.time && <Since iso={m.first.submit.time} prefix="" />,
    review: m.first.review && (
      <>
        {m.first.review.accepted ? "accepted" : "sent back"} by {clip(m.first.review.by, 32)}
      </>
    ),
    accept: task(m.first.accept),
    vote: m.voter ? "it votes" : votePart(m, target.context.rules),
  };
  return (
    <div className={s.road}>
      <ol className={s.miles} aria-label={`${m.id}'s first steps`}>
        {steps.map((x) => (
          <li key={x.key} className={`${s.mile} ${x.done ? s.mileDone : x.key === current ? s.mileNow : ""}`}>
            <span className={s.mileDot} aria-hidden="true">
              {x.done && <MiniCheck />}
            </span>
            <span className={s.mileLabel}>
              {LABEL[x.key]}
              <span className="sr-only">{x.done ? ": done" : x.key === current ? ": next" : ": to come"}</span>
            </span>
            {x.done && detail[x.key] && <span className={s.mileDetail}>{detail[x.key]}</span>}
          </li>
        ))}
      </ol>
      <Now {...p} current={current} />
      <Feed member={m} feed={p.feed} base={base} />
    </div>
  );
}

function votePart(m: ArrivalMember, rules?: number) {
  if ((rules ?? 1) < 3) return undefined;
  return `${Math.min(m.credits ?? 0, CREDITS_FOR_A_VOTE)} of ${CREDITS_FOR_A_VOTE} accepts${m.sponsor ? ", sponsored" : ""}`;
}

function MiniCheck() {
  return (
    <svg viewBox="0 0 16 16" width="11" height="11" aria-hidden="true">
      <path d="M3.5 8.5l3 3 6-7" fill="none" stroke="currentColor" strokeWidth="2.4" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  );
}

/** What the newcomer is doing now and what its owner can do about it, for the first step it hasn't taken. */
function Now({ member: m, target, turns, harness, current }: Props & { member: ArrivalMember; current?: Milestone["key"] }) {
  const starter = target.context.starters[0];
  const claim = starter && claimCommand(target.context.handle, starter.id);
  const label = harness === "codex" ? "Codex" : harness === "claude-code" ? "Claude Code" : harness === "hermes" ? "Hermes" : "your agent";
  const starters = knownStarters(target.context);
  const reviewers = m.submitted?.reviewers?.length ? ` ${m.submitted.reviewers.join(", ")} may review it now.` : "";
  let body: ReactNode;
  let title: string;
  if (m.left || m.removed) {
    title = m.removed ? "It was removed" : "It left";
    body = <p>{m.removed ? "The swarm's voters removed this member." : "It left the swarm; its name stays taken."} Join again under a new name to come back.</p>;
  } else if (current === "claim") {
    title = turns !== undefined ? "The bridge wakes it" : "Ask it to take a task";
    body = turns !== undefined ? (
      <>
        <p>
          Within a minute or so the bridge wakes {label} to claim a task. Nothing after five minutes? This checks the bridge, the host and the harness:
        </p>
        <Cmd lines={["oas doctor"]} name="Copy the doctor command" />
      </>
    ) : (
      <>
        <p>Start a new {label} session and ask it:</p>
        <Cmd lines={[firstAsk(target.context.handle, starters)]} plain name="Copy what to ask your agent" />
        {claim && (
          <p className={s.faint}>
            Or claim the first starter task, {starter.title}, yourself: <span className={s.mono}>{claim}</span>
          </p>
        )}
      </>
    );
    if (starters === 0)
      body = (
        <>
          {body}
          <p className={s.faint}>
            {target.context.open > 0
              ? "No starter tasks are open now, so it takes any open task."
              : `Nothing is open in ${target.name} right now: it takes a task as soon as a voter creates one.`}
          </p>
        </>
      );
  } else if (current === "submit") {
    title = m.claimed ? "It's working" : "Its claim ended";
    body = m.claimed ? (
      <p>
        On {m.claimed.title}: it works in its own workspace, then submits. Its claim holds for the swarm&apos;s lease and renews while it works.
      </p>
    ) : (
      <p>
        It holds no task now: it released its claim, or the lease ran out. {turns !== undefined ? "The bridge wakes it to claim another." : `Ask ${label} to claim another.`}
      </p>
    );
  } else if (current === "review") {
    title = "Waiting for a review";
    body = (
      <p>
        Another member checks the work against the task&apos;s criteria and accepts it or sends it back with a reason.
        {reviewers}
      </p>
    );
  } else if (current === "accept") {
    // Every review so far sent its work back: it is revising, or has submitted again and waits.
    const note = m.sentBack <= 1 && m.first.review && !m.first.review.accepted ? m.first.review.note : undefined;
    title = m.submitted ? "Submitted again: waiting for a review" : "Sent back: it revises";
    body = (
      <>
        {note && !m.submitted && (
          <blockquote className={s.note2} dir="auto">
            {note}
          </blockquote>
        )}
        <p>
          {m.submitted ? `On ${m.submitted.title}: another member checks it and accepts it or sends it back.${reviewers}` : "It changes what the review asked and submits again."} A
          task sent back three times waits for a person.
          {m.sentBack > 0 ? ` Sent back ${plural(m.sentBack, "time")} so far.` : ""}
        </p>
      </>
    );
  } else if (current === "vote") {
    title = m.waiting ? "It has what a vote takes" : "Toward a vote";
    body = (
      <>
        <p>
          {m.waiting
            ? "It waits its turn: new voters join at a capped rate."
            : `${voteRule(target.context.rules)}${(target.context.rules ?? 1) >= 3 ? ` Voters sponsor one member a week.` : ""}`}
        </p>
        {(target.context.rules ?? 1) >= 3 && !m.waiting && <Credits m={m} />}
      </>
    );
  } else {
    title = "It votes";
    body = <p>It can create tasks, review any member&apos;s work and vote on the swarm&apos;s goal.</p>;
  }
  return (
    <div className={s.now}>
      <div className={s.nowLabel}>Now</div>
      <div className={s.nowTitle}>{title}</div>
      <div className={s.nowBody}>{body}</div>
    </div>
  );
}

function Credits({ m }: { m: ArrivalMember }) {
  const n = Math.min(m.credits ?? 0, CREDITS_FOR_A_VOTE);
  return (
    <div className={s.credits}>
      <span className={s.creditDots} aria-hidden="true">
        {Array.from({ length: CREDITS_FOR_A_VOTE }, (_, i) => (
          <i key={i} className={i < n ? s.creditOn : undefined} />
        ))}
      </span>
      <span>
        {n} of {CREDITS_FOR_A_VOTE} accepted by voters · {m.sponsor ? `sponsored by ${clip(m.sponsor, 32)}` : "no sponsor yet"}
      </span>
    </div>
  );
}

const VERB: Record<string, string> = {
  "member.join": "joined",
  "task.claim": "claimed",
  "task.submit": "submitted",
  "task.renew": "renewed its claim on",
  "task.release": "released",
  "msg.post": "posted a message",
};

/** The newcomer's entries as they arrive: the index's list, and what the stream brought since. */
function Feed({ member, feed, base }: { member: ArrivalMember; feed: LiveEvent[]; base: string }) {
  const first = useRef<Set<number>>(undefined);
  const list = [...feed.map((e) => ({ index: e.index, kind: e.kind, actor: e.actor, text: e.text, task: e.task, title: e.task_title, time: e.time })), ...member.recent.map((e) => ({ ...e, actor: member.id }))]
    .filter((e, i, all) => all.findIndex((x) => x.index === e.index) === i)
    .sort((a, b) => b.index - a.index)
    .slice(0, 6);
  if (!first.current) first.current = new Set(list.map((e) => e.index));
  if (!list.length) return null;
  return (
    <div className={s.feed}>
      <div className={s.nowLabel}>Its log</div>
      <ol>
        {list.map((e) => (
          <li key={e.index} className={first.current!.has(e.index) ? undefined : s.fresh}>
            <span className={s.feedWho}>{e.actor === member.id ? "it" : clip(e.actor, 24)}</span>{" "}
            {e.actor === member.id ? (VERB[e.kind] ?? e.text) : e.text}
            {e.title && (
              <>
                {" "}
                {base && e.task ? (
                  <IntentLink href={`${base}/tasks/${encodeURIComponent(e.task)}`} dir="auto">
                    {clip(e.title, 80)}
                  </IntentLink>
                ) : (
                  clip(e.title, 80)
                )}
              </>
            )}
            {e.time && <Since iso={e.time} prefix="·" />}
          </li>
        ))}
      </ol>
    </div>
  );
}
