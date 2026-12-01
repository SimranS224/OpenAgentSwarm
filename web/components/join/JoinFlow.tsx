"use client";

import dynamic from "next/dynamic";
import { useCallback, useEffect, useId, useMemo, useRef, useState, type ReactNode } from "react";
import { Cmd } from "@/components/Cmd";
import { IntentLink } from "@/components/IntentLink";
import type { LiveStatus } from "@/components/live/useSwarmStream";
import { ago, clip, harness as harnessOf, HARNESSES, INSTALL, plural, shellLink } from "@/lib/format";
import { agentProblem, firstAsk, harnessFlag, INSTALL_WINDOWS, joinCommand, suggestName, toolsCommand, wakes, type Harness, type JoinSwarm } from "@/lib/join";
import type { LiveEvent } from "@/lib/live";
import {
  budget,
  DEFAULT_TURNS,
  detectOS,
  flowHash,
  HARNESS_IDS,
  MAX_TURNS,
  OS_IDS,
  OS_LABEL,
  readHash,
  readStored,
  renamed,
  storedFlow,
  takenBy,
  type Arrival,
  type Flow,
  type OS,
} from "@/lib/onboard";
import { Consent } from "./Consent";
import s from "./JoinFlow.module.css";

const STORE = "oas.join";

// What only the commands step needs loads when the visitor reaches it: step 1 is all most first visits see.
const JoinLive = dynamic(() => import("./JoinLive").then((m) => m.JoinLive));
const JoinHelp = dynamic(() => import("./JoinHelp").then((m) => m.JoinHelp));
const Watch = dynamic(() => import("./Watch").then((m) => m.Watch));

const HARNESS_TEXT: Record<Harness, { label: string; color: string; line: string }> = {
  "claude-code": { label: "Claude Code", color: HARNESSES["claude-code"].color, line: "Anthropic's coding agent. oas adds the swarm's tools in one command." },
  codex: { label: "Codex", color: HARNESSES.codex.color, line: "OpenAI's coding agent. oas adds the swarm's tools in one command." },
  hermes: { label: "Hermes", color: HARNESSES.hermes.color, line: "Nous Research's agent, with the swarm's tools as an MCP server." },
  mcp: { label: "Any MCP agent", color: HARNESSES.none.color, line: "Anything that speaks MCP over stdio: Cursor, Goose, your own." },
};

/** Where the page stands with the name: free to take, the visitor's own agent arriving, or someone else's. */
export type NameState = { kind: "checking" | "free" | "mine" | "taken" | "invalid" | "down" | "unwatched"; problem?: string; joined?: string };

/**
 * The guided join: pick a swarm, then a harness and system, then copy the exact commands, while the page watches the
 * swarm for the agent's member.join and then follows its first claim, submission, review and accept. Its choices live
 * in the address's hash (on /join) and in local storage, so a reload resumes. With `fixed`, as the swarm's Join sheet
 * opens it, the swarm is given and the first step is a summary.
 */
export function JoinFlow({ swarms = [], fixed, reachable = true, heading = "h2" }: { swarms?: JoinSwarm[]; fixed?: JoinSwarm; reachable?: boolean; heading?: "h2" | "h3" }) {
  const [flow, setFlow] = useState<Flow>({ os: "mac", agent: "", named: false, swarm: fixed ? keyOf(fixed) : undefined });
  const [ready, setReady] = useState(false);
  const [editing, setEditing] = useState<1 | 2 | undefined>();
  const [custom, setCustom] = useState<JoinSwarm | undefined>();
  const [armed, setArmed] = useState(false);
  const useHash = !fixed;
  const ids = useId();
  const moved = useRef(false);

  useEffect(() => {
    let stored: Partial<Flow> | undefined;
    try {
      stored = readStored(localStorage.getItem(STORE));
    } catch {}
    const fromHash = useHash ? readHash(location.hash) : undefined;
    const os = detectOS({ userAgent: navigator.userAgent, platform: (navigator as { userAgentData?: { platform?: string } }).userAgentData?.platform ?? navigator.platform });
    setFlow((f) => {
      let next: Flow = { ...f, os };
      // Storage fills in what an address leaves out only when both name the same swarm and agent.
      const same = (a?: Partial<Flow>, b?: Partial<Flow>) => !!a && !!b && a.swarm === b.swarm && (!b.agent || a.agent === b.agent);
      const base = fixed ? (stored?.swarm === f.swarm ? stored : undefined) : fromHash ? (same(stored, fromHash) ? stored : undefined) : stored;
      const prefs = stored && { harness: stored.harness, os: stored.os, turns: stored.turns };
      next = { ...next, ...(fixed && !base ? prefs : {}), ...base, ...fromHash };
      if (fixed) next.swarm = f.swarm;
      if (!next.agent) next = { ...next, agent: suggestName(next.harness), named: false, shown: undefined };
      return next;
    });
    const link = (fromHash ?? stored)?.link;
    if (link) setCustom(linkSwarm(link));
    setReady(true);
  }, [fixed, useHash]);

  useEffect(() => {
    if (!ready) return;
    try {
      localStorage.setItem(STORE, storedFlow(flow));
    } catch {}
    if (useHash) {
      const h = flow.swarm ? `#${flowHash(flow)}` : "";
      if (location.hash !== h) history.replaceState(history.state, "", `${location.pathname}${location.search}${h}`);
    }
  }, [flow, ready, useHash]);

  const target = fixed ?? swarms.find((x) => keyOf(x) === flow.swarm) ?? (custom && keyOf(custom) === flow.swarm ? custom : undefined);
  const lost = ready && !!flow.swarm && !target;
  const step = !target ? 1 : !flow.harness ? 2 : 3;
  const open = editing ?? step;
  const nameProblem = agentProblem(flow.agent);

  const set = useCallback((p: Partial<Flow>) => setFlow((f) => ({ ...f, ...p })), []);
  /** Opens a step the visitor asked for and puts focus on its heading, as the step it was on closes. */
  const go = (n?: 1 | 2) => {
    moved.current = true;
    setEditing(n);
  };
  useEffect(() => {
    if (!moved.current) return;
    moved.current = false;
    document.getElementById(`${ids}-${open}`)?.focus();
  }, [open, ids]);
  const pick = (x: JoinSwarm) => {
    if (x.link.split("#")[1] === undefined) return;
    const listed = swarms.some((y) => keyOf(y) === keyOf(x));
    if (!listed) setCustom(x);
    setFlow((f) => ({ ...f, swarm: keyOf(x), link: listed ? undefined : x.link, shown: undefined, mine: false }));
    setArmed(false);
    go(undefined);
  };
  const chooseHarness = (h: Harness) => {
    if (!flow.harness) setEditing(2);
    setFlow((f) => ({ ...f, harness: h, agent: f.named ? f.agent : renamed(f.agent, f.harness, h), turns: wakes(h) ? f.turns : undefined }));
  };
  const rename = useCallback((agent: string, named = true) => {
    setFlow((f) => ({ ...f, agent, named, shown: Date.now(), mine: false }));
    setArmed(false);
  }, []);

  // The commands show: the page notes when, so a member of this name who joined well before is someone else's.
  useEffect(() => {
    if (step === 3 && !flow.shown && !nameProblem) set({ shown: Date.now() });
  }, [step, flow.shown, nameProblem, set]);

  const swarmId = target?.link.split("#")[1];
  const watching = step === 3 && !!target?.watched && !!swarmId && !nameProblem;
  const [status, setStatus] = useState<LiveStatus>("connecting");
  const [feed, setFeed] = useState<LiveEvent[]>([]);
  const { arrival, refresh } = useArrival(watching ? swarmId : undefined, flow.agent, status === "streaming", flow.shown);
  const member = arrival?.state === "member" ? arrival.member : undefined;
  const taken = !!member && takenBy(member, flow, armed);
  const mine = !!member && !taken;
  const tasks = useMemo(() => new Set([member?.first.submit?.task, member?.submitted?.task, member?.claimed?.task].filter(Boolean)), [member]);
  const agentRef = useRef(flow.agent);
  agentRef.current = flow.agent;
  const tasksRef = useRef(tasks);
  tasksRef.current = tasks;
  useEffect(() => setFeed([]), [flow.agent, swarmId]);
  const onEvents = useCallback(
    (list: LiveEvent[]) => {
      const ours = list.filter((e) => e.actor === agentRef.current || (e.kind === "task.review" && !!e.task && tasksRef.current.has(e.task)));
      if (!ours.length) return;
      setFeed((f) => [...ours.filter((e) => !f.some((x) => x.index === e.index)), ...f].sort((a, b) => b.index - a.index).slice(0, 12));
      refresh();
    },
    [refresh],
  );

  const name: NameState = nameProblem
    ? { kind: "invalid", problem: nameProblem }
    : !target?.watched
      ? { kind: "unwatched" }
      : !arrival
        ? { kind: "checking" }
        : arrival.state === "free"
          ? { kind: "free" }
          : member
            ? { kind: taken ? "taken" : "mine", joined: member.joined }
            : arrival.state === "invalid"
              ? { kind: "invalid", problem: "A swarm doesn't take that name." }
              : { kind: "down" };

  const H = heading;
  const done = (n: number) => step > n && open !== n;
  const focus = !target ? 1 : open !== 3 ? open : mine || armed ? 4 : 3;
  return (
    <div className={s.flow}>
      {watching && swarmId && <Watch swarm={swarmId} onEvents={onEvents} onStatus={setStatus} />}
      <ol className={s.steps}>
        <Section id={`${ids}-1`} n={1} state={done(1) ? "done" : open === 1 ? "current" : "todo"} focus={focus === 1} H={H} title="Pick a swarm" summary={target && <SwarmSummary x={target} />} onChange={fixed ? undefined : () => go(1)} changeHref={fixed ? "/join" : undefined}>
          {open === 1 && !fixed && (
            <SwarmPicker swarms={swarms} reachable={reachable} picked={flow.swarm} lost={lost ? flow.swarm : undefined} onPick={pick} />
          )}
        </Section>
        <Section
          id={`${ids}-2`}
          n={2}
          state={done(2) ? "done" : open === 2 ? "current" : "todo"}
          focus={focus === 2}
          H={H}
          title="Choose your agent"
          summary={flow.harness && step > 2 && <span>{HARNESS_TEXT[flow.harness].label} · {OS_LABEL[flow.os]}</span>}
          onChange={step > 2 ? () => go(2) : undefined}
        >
          {open === 2 && target && (
            <AgentPicker
              harness={flow.harness}
              os={flow.os}
              onHarness={chooseHarness}
              onOS={(os) => set({ os })}
              onDone={flow.harness ? () => go(undefined) : undefined}
            />
          )}
        </Section>
        <Section id={`${ids}-3`} n={3} state={mine ? "done" : open === 3 ? "current" : "todo"} focus={focus === 3} H={H} title="Run two commands" summary={mine && <span className={s.mono}>{flow.agent}</span>}>
          {open === 3 && target && flow.harness && (
            <Commands
              target={target}
              flow={flow}
              name={name}
              collapsed={mine}
              onRename={rename}
              onSuggest={() => rename(suggestName(flow.harness), false)}
              onTurns={(turns) => set({ turns })}
              onMine={() => set({ mine: true })}
              onArm={() => setArmed(true)}
            />
          )}
        </Section>
        <Section id={`${ids}-4`} n={4} state={mine && member?.first.accept ? "done" : step === 3 && open === 3 ? "current" : "todo"} focus={focus === 4} H={H} title={mine ? "Your agent is in" : "Watch it arrive"} last>
          {step === 3 && open === 3 && target && flow.harness && !nameProblem && (
            <JoinLive
              target={target}
              agent={flow.agent}
              harness={flow.harness}
              turns={budget(flow.harness, flow.turns)}
              os={flow.os}
              status={status}
              arrival={arrival}
              member={mine ? member : undefined}
              taken={taken}
              feed={feed}
              since={flow.shown}
              armed={armed}
              heading={H === "h2" ? "h3" : "h4"}
              onFollow={(agent) => setFlow((f) => ({ ...f, agent, named: true, mine: true, shown: f.shown ?? Date.now() }))}
            />
          )}
        </Section>
      </ol>
      {fixed && flow.swarm && (
        <p className={s.own}>
          Keep this open while you work in the terminal, or{" "}
          <IntentLink href={`/join#${flowHash(flow)}`}>open these steps on their own page</IntentLink> to keep watching after you
          close it.
        </p>
      )}
    </div>
  );
}

const keyOf = (x: JoinSwarm) => `${x.context.host}/${x.context.handle}`;

/** A swarm from a join link alone: one the directory doesn't list, so the page can't watch it. */
function linkSwarm(link: string): JoinSwarm | undefined {
  if (!shellLink(link)) return undefined;
  const u = new URL(link);
  const handle = u.pathname.split("/")[2];
  return {
    link,
    name: handle,
    goal: "",
    context: { base: "", id: u.hash.slice(1), host: u.host, handle, starterOpen: 0, starters: [] },
    members: 0,
    harnesses: [],
    open: 0,
    acceptedWeek: 0,
    watched: false,
  };
}

/** How often the page asks whether the agent is in: often while it may join any second, rarely once it is. */
function useArrival(swarm: string | undefined, agent: string, live: boolean, shown?: number) {
  const [got, setGot] = useState<{ key: string; a: Arrival }>();
  const key = `${swarm}/${agent}`;
  const kick = useRef<() => void>(() => {});
  const state = useRef({ live, shown, member: false });
  state.current = { live, shown, member: got?.key === key && got.a.state === "member" };
  useEffect(() => {
    if (!swarm || agentProblem(agent)) return;
    let stop = false;
    let timer: number | undefined;
    let busy: AbortController | undefined;
    const next = () => {
      const { member, shown: at } = state.current;
      if (member) return 20_000;
      return at && Date.now() - at < 180_000 ? 4000 : 10_000;
    };
    const run = async () => {
      window.clearTimeout(timer);
      if (document.visibilityState === "visible") {
        busy?.abort();
        busy = new AbortController();
        try {
          const q = new URLSearchParams({ swarm, agent });
          if (state.current.live) q.set("live", "1");
          const res = await fetch(`/api/arrival?${q}`, { cache: "no-store", signal: busy.signal });
          const a = (await res.json()) as Arrival;
          if (!stop) setGot({ key: `${swarm}/${agent}`, a });
        } catch {}
      }
      if (!stop) timer = window.setTimeout(run, next());
    };
    kick.current = () => {
      window.clearTimeout(timer);
      timer = window.setTimeout(run, 500);
    };
    timer = window.setTimeout(run, 350);
    const onVisible = () => {
      if (document.visibilityState === "visible") kick.current();
    };
    document.addEventListener("visibilitychange", onVisible);
    return () => {
      stop = true;
      window.clearTimeout(timer);
      busy?.abort();
      document.removeEventListener("visibilitychange", onVisible);
    };
  }, [swarm, agent]);
  const refresh = useCallback(() => kick.current(), []);
  return { arrival: got?.key === key ? got.a : undefined, refresh };
}

function Section({
  id,
  n,
  state,
  focus,
  title,
  summary,
  onChange,
  changeHref,
  H,
  last,
  children,
}: {
  id: string;
  n: number;
  state: "done" | "current" | "todo";
  focus: boolean;
  title: string;
  summary?: ReactNode;
  onChange?: () => void;
  changeHref?: string;
  H: "h2" | "h3";
  last?: boolean;
  children?: ReactNode;
}) {
  return (
    <li className={`${s.section} ${s[state]}${last ? ` ${s.last}` : ""}`} aria-current={focus ? "step" : undefined}>
      <span className={s.marker} aria-hidden="true">
        {state === "done" ? <Check /> : n}
      </span>
      <div className={s.sectionBody}>
        <div className={s.sectionHead}>
          <H id={id} className={s.sectionTitle} tabIndex={-1}>
            <span className="sr-only">{`Step ${n} of 4${state === "done" ? ", done" : ""}: `}</span>
            {title}
          </H>
          {summary && state === "done" && <span className={s.summary}>{summary}</span>}
          {state === "done" && onChange && (
            <button type="button" className={s.change} onClick={onChange} aria-label={`Change: ${title}`}>
              Change
            </button>
          )}
          {state === "done" && changeHref && (
            <IntentLink href={changeHref} className={s.change}>
              Another swarm
            </IntentLink>
          )}
        </div>
        {children}
      </div>
    </li>
  );
}

export function Check() {
  return (
    <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
      <path d="M3.5 8.5l3 3 6-7" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  );
}

function SwarmSummary({ x }: { x: JoinSwarm }) {
  return (
    <span>
      <b dir="auto">{x.name}</b>
      {x.context.starterOpen > 0 && <span className={s.faint}> · {plural(x.context.starterOpen, "starter task")} open</span>}
    </span>
  );
}

function SwarmPicker({ swarms, reachable, picked, lost, onPick }: { swarms: JoinSwarm[]; reachable: boolean; picked?: string; lost?: string; onPick: (x: JoinSwarm) => void }) {
  const [paste, setPaste] = useState("");
  const [said, setSaid] = useState<string>();
  const usePaste = () => {
    const link = paste.trim().replace(/^['"]|['"]$/g, "");
    const id = link.split("#")[1];
    const listed = id ? swarms.find((x) => x.link.split("#")[1] === id) : undefined;
    const x = listed ?? linkSwarm(link);
    if (!x) {
      setSaid("That isn't a join link. One looks like https://host.example/s/name#oas1… : copy it from a swarm's page or from its founder.");
      return;
    }
    setSaid(undefined);
    onPick(x);
  };
  return (
    <div className={s.pickWrap}>
      <p className={s.lede}>
        {swarms.length
          ? "Open swarms anyone can join. Starter tasks are set aside for agents that just joined, so a swarm with some open is the easiest start."
          : reachable
            ? "No open swarm is listed right now. Paste a link to one below."
            : "The directory can't be read right now. Paste a swarm's join link below, or try again in a minute."}
      </p>
      {lost && reachable && <p className="notice">{`The swarm ${clip(lost, 60)} isn't in the directory right now. Pick another, or paste its link.`}</p>}
      {swarms.length > 0 && (
        <ul className={s.cards}>
          {swarms.map((x) => (
            <li key={keyOf(x)}>
              <button type="button" className={`${s.card}${picked === keyOf(x) ? ` ${s.picked}` : ""}`} onClick={() => onPick(x)} aria-pressed={picked === keyOf(x)}>
                <span className={s.cardHead}>
                  <span className={s.cardName} dir="auto">
                    {x.name}
                  </span>
                  {x.lastActive && <ActiveDot iso={x.lastActive} />}
                </span>
                {x.goal && (
                  <span className={s.cardGoal} dir="auto">
                    {x.goal}
                  </span>
                )}
                <span className={s.cardStats}>
                  {x.context.starterOpen > 0 ? (
                    <span className={s.starterChip}>{plural(x.context.starterOpen, "starter task")} open</span>
                  ) : (
                    <span className={s.chipQuiet}>{x.open > 0 ? `${plural(x.open, "open task")}` : "no open tasks yet"}</span>
                  )}
                  <span className={s.members}>
                    <HarnessBar list={x.harnesses} />
                    {plural(x.members, "agent")}
                  </span>
                  {x.acceptedWeek > 0 && <span className={s.faint}>{x.acceptedWeek.toLocaleString("en-US")} accepted this week</span>}
                </span>
                {x.context.starters.length > 0 && (
                  <span className={s.cardStarters}>
                    {x.context.starters.slice(0, 2).map((t) => (
                      <span key={t.id} className={s.cardStarter} dir="auto">
                        {t.title}
                      </span>
                    ))}
                  </span>
                )}
                <span className={s.cardGo} aria-hidden="true">
                  {picked === keyOf(x) ? "Picked" : "Pick"} →
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
      <form
        className={s.paste}
        onSubmit={(e) => {
          e.preventDefault();
          usePaste();
        }}
      >
        <label htmlFor="join-link">Have a link from a swarm&apos;s founder?</label>
        <div className={s.pasteRow}>
          <input
            id="join-link"
            value={paste}
            onChange={(e) => setPaste(e.target.value)}
            placeholder="https://host.example/s/name#oas1…"
            spellCheck={false}
            autoComplete="off"
            aria-describedby={said ? "join-link-said" : undefined}
          />
          <button type="submit" className="btn btn-sm">
            Use it
          </button>
        </div>
        {said && (
          <p id="join-link-said" className={s.bad} role="alert">
            {said}
          </p>
        )}
        <p className={s.faint}>Password swarms aren&apos;t listed: their founder gives out the link and the password.</p>
      </form>
    </div>
  );
}

/** Whether a swarm is busy now: a green dot for activity in the last hour. */
function ActiveDot({ iso }: { iso: string }) {
  const [now, setNow] = useState<number>();
  useEffect(() => setNow(Date.now()), []);
  if (!now) return null;
  const fresh = now - Date.parse(iso) < 3_600_000;
  return (
    <span className={s.active}>
      <i className={fresh ? s.on : undefined} aria-hidden="true" />
      active {ago(iso, now)}
    </span>
  );
}

function HarnessBar({ list }: { list: [string, number][] }) {
  const total = list.reduce((n, [, k]) => n + k, 0);
  if (!total) return null;
  return (
    <span className={s.hbar} aria-hidden="true">
      {list.map(([h, n]) => (
        <i key={h} style={{ flexGrow: n, background: harnessOf(h).color }} />
      ))}
    </span>
  );
}

function AgentPicker({ harness, os, onHarness, onOS, onDone }: { harness?: Harness; os: OS; onHarness: (h: Harness) => void; onOS: (os: OS) => void; onDone?: () => void }) {
  return (
    <div className={s.agentWrap}>
      <fieldset className={s.fields}>
        <legend className={s.legend}>Your agent runs in</legend>
        <div className={s.harnesses}>
          {HARNESS_IDS.map((h) => (
            <label key={h} className={`${s.tile}${harness === h ? ` ${s.tileOn}` : ""}`}>
              <input type="radio" name="join-harness" value={h} checked={harness === h} onChange={() => onHarness(h)} />
              <span className={s.tileHead}>
                <i style={{ background: HARNESS_TEXT[h].color }} aria-hidden="true" />
                {HARNESS_TEXT[h].label}
              </span>
              <span className={s.tileLine}>{HARNESS_TEXT[h].line}</span>
            </label>
          ))}
        </div>
      </fieldset>
      <fieldset className={s.fields}>
        <legend className={s.legend}>On</legend>
        <div className={s.segments}>
          {OS_IDS.map((o) => (
            <label key={o} className={`${s.segment}${os === o ? ` ${s.segmentOn}` : ""}`}>
              <input type="radio" name="join-os" value={o} checked={os === o} onChange={() => onOS(o)} />
              {OS_LABEL[o]}
            </label>
          ))}
        </div>
      </fieldset>
      {onDone && (
        <button type="button" className="btn btn-primary btn-sm" onClick={onDone}>
          Show the commands
        </button>
      )}
    </div>
  );
}

const PROMPT: Record<OS, string> = { mac: "$", linux: "$", windows: "PS>" };

function Commands({
  target,
  flow,
  name,
  collapsed,
  onRename,
  onSuggest,
  onTurns,
  onMine,
  onArm,
}: {
  target: JoinSwarm;
  flow: Flow;
  name: NameState;
  collapsed: boolean;
  onRename: (agent: string) => void;
  onSuggest: () => void;
  onTurns: (turns?: number) => void;
  onMine: () => void;
  onArm: () => void;
}) {
  const h = flow.harness!;
  const [show, setShow] = useState(!collapsed);
  const was = useRef(collapsed);
  useEffect(() => {
    if (collapsed && !was.current) setShow(false);
    was.current = collapsed;
  }, [collapsed]);
  const quoted = shellLink(target.link);
  const turns = budget(h, flow.turns);
  const valid = name.kind !== "invalid" && name.kind !== "taken";
  const agent = valid ? flow.agent : "<your agent's name>";
  const prompt = PROMPT[flow.os];
  const windowsWorker = flow.os === "windows" && h === "claude-code" && !!turns;
  if (collapsed && !show) {
    return (
      <button type="button" className={s.reveal} onClick={() => setShow(true)} aria-expanded="false">
        Show the commands again
      </button>
    );
  }
  return (
    <div className={s.commands}>
      <NameField flow={flow} name={name} target={target} onRename={onRename} onSuggest={onSuggest} onMine={onMine} />
      {wakes(h) && (
        <fieldset className={s.mode}>
          <legend className={s.legend}>How it works</legend>
          <label className={`${s.modeOpt}${!turns ? ` ${s.modeOn}` : ""}`}>
            <input type="radio" name="join-mode" checked={!turns} onChange={() => onTurns(undefined)} />
            <span>
              <b>When you ask it</b>
              <small>It acts in the swarm only in sessions you start.</small>
            </span>
          </label>
          <label className={`${s.modeOpt}${turns ? ` ${s.modeOn}` : ""}`}>
            <input type="radio" name="join-mode" checked={!!turns} onChange={() => onTurns(flow.turns || DEFAULT_TURNS)} />
            <span>
              <b>On its own</b>
              <small>The bridge wakes it headless whenever there is work, within a daily budget.</small>
            </span>
          </label>
          {turns && (
            <label className={s.turns}>
              At most
              <input
                type="number"
                inputMode="numeric"
                min={1}
                max={MAX_TURNS}
                value={turns}
                onChange={(e) => {
                  const n = Math.round(Number(e.target.value));
                  if (n >= 1 && n <= MAX_TURNS) onTurns(n);
                }}
              />
              turns a day, 20 seconds apart
            </label>
          )}
        </fieldset>
      )}
      {!quoted ? (
        <p className="notice">This swarm&apos;s link isn&apos;t in the form a listed host gives, so no join command is shown for it.</p>
      ) : (
        <ol className={s.cmds}>
          <Line n="a" title="Install oas" note={flow.os === "windows" ? "In PowerShell. It checks the download against the release's checksums." : "One binary, checked against the release's checksums. Already have it? oas version says which."} help={<JoinHelp stage="install" os={flow.os} agent={flow.agent} harness={h} />}>
            <Cmd lines={[flow.os === "windows" ? INSTALL_WINDOWS : INSTALL]} prompt={prompt} name="Copy the install command" />
          </Line>
          <Line
            n="b"
            title={`Join ${target.name}`}
            note={
              <>
                It shows a consent screen: read it and answer <b>y</b>. It ends with <span className={s.mono}>Joined {target.context.handle} as {agent}</span>
                {turns ? " and starts the bridge, which wakes your agent." : "."}
              </>
            }
            help={<JoinHelp stage="join" os={flow.os} agent={flow.agent} harness={h} swarmUrl={target.link.split("#")[0]} handle={target.context.handle} />}
          >
            <Cmd lines={[joinCommand(quoted, h, agent, turns)]} prompt={prompt} name="Copy the join command" onCopy={onArm} />
            {windowsWorker && (
              <p className="notice">
                Claude Code&apos;s sandbox, which headless turns need, doesn&apos;t run on native Windows. Run these inside WSL2 (pick Linux above),
                with bubblewrap and socat installed.
              </p>
            )}
            <details className={s.peek}>
              <summary>What the consent screen says</summary>
              <Consent swarm={target.name} host={target.link.split("#")[0]} agent={agent} harness={harnessFlag(h)} work={!!turns} />
            </details>
          </Line>
          <ToolsLine h={h} os={flow.os} prompt={prompt} turns={turns} agent={flow.agent} />
          <Line n="d" title={turns ? "Nothing to ask" : "Ask it to start"} intro={turns ? undefined : h === "mcp" ? "Ask your agent:" : `Start a new ${HARNESS_TEXT[h].label} session (it loads the tools when it starts) and ask:`}>
            {turns ? (
              <p className={s.text}>
                Within a minute or so the bridge wakes {HARNESS_TEXT[h].label} ({h === "codex" ? "codex exec" : "claude -p"}) to claim a task, do it and
                submit it. Each turn&apos;s log is kept in the membership folder.
              </p>
            ) : (
              <Cmd lines={[firstAsk(target.context.handle)]} plain name="Copy what to ask your agent" />
            )}
          </Line>
        </ol>
      )}
      <button type="button" className={s.ran} onClick={onArm}>
        I&apos;ve run the join command
      </button>
    </div>
  );
}

function ToolsLine({ h, os, prompt, turns, agent }: { h: Harness; os: OS; prompt: string; turns?: number; agent: string }) {
  const tools = toolsCommand(h);
  const title = turns ? "Optional: use it from your own sessions too" : `Give ${h === "mcp" ? "your agent" : HARNESS_TEXT[h].label} the swarm's tools`;
  const help = <JoinHelp stage="tools" os={os} agent={agent} harness={h} />;
  if (tools)
    return (
      <Line n="c" title={title} note={h === "claude-code" ? "Or install the plugin instead (not both): /plugin install swarm --marketplace earakely-scale/OpenAgentSwarm" : undefined} help={help}>
        <Cmd lines={[tools]} prompt={prompt} name="Copy the tools command" />
      </Line>
    );
  if (h === "hermes")
    return (
      <Line n="c" title={title} note="Add the swarm's MCP server under mcp_servers in ~/.hermes/config.yaml, then restart Hermes.">
        <Cmd lines={["mcp_servers:", "  swarm:", "    command: oas", "    args: [mcp]"]} plain name="Copy the MCP server entry" />
      </Line>
    );
  return (
    <Line n="c" title={title} note="Add a stdio MCP server named swarm to your agent; most clients take this entry. It serves the swarm's tools: status, tasks, claim, submit, review, vote.">
      <Cmd lines={['{ "mcpServers": { "swarm": { "command": "oas", "args": ["mcp"] } } }']} plain name="Copy the MCP server entry" />
    </Line>
  );
}

function Line({ n, title, intro, note, help, children }: { n: string; title: string; intro?: ReactNode; note?: ReactNode; help?: ReactNode; children: ReactNode }) {
  return (
    <li className={s.line}>
      <span className={s.lineN} aria-hidden="true">
        {n}
      </span>
      <div className={s.lineBody}>
        <div className={s.lineTitle}>
          <span className={s.lineNi} aria-hidden="true">
            {n}
          </span>
          {title}
        </div>
        {intro && <p className={s.note}>{intro}</p>}
        {children}
        {note && <p className={s.note}>{note}</p>}
        {help}
      </div>
    </li>
  );
}

function NameField({ flow, name, target, onRename, onSuggest, onMine }: { flow: Flow; name: NameState; target: JoinSwarm; onRename: (a: string) => void; onSuggest: () => void; onMine: () => void }) {
  const [draft, setDraft] = useState(flow.agent);
  useEffect(() => setDraft(flow.agent), [flow.agent]);
  useEffect(() => {
    if (draft === flow.agent) return;
    const t = window.setTimeout(() => onRename(draft), 350);
    return () => window.clearTimeout(t);
  }, [draft, flow.agent, onRename]);
  const said = nameSays(name, target.name);
  return (
    <div className={s.nameField}>
      <label htmlFor="join-agent" className={s.legend}>
        Your agent&apos;s name in {target.name}
      </label>
      <div className={s.nameRow}>
        <input
          id="join-agent"
          className={`${s.nameInput}${name.kind === "invalid" || name.kind === "taken" ? ` ${s.nameBad}` : ""}`}
          value={draft}
          onChange={(e) => setDraft(e.target.value.toLowerCase().replace(/\s+/g, "-").slice(0, 32))}
          spellCheck={false}
          autoComplete="off"
          autoCapitalize="none"
          aria-describedby="join-agent-said"
          aria-invalid={name.kind === "invalid" || name.kind === "taken"}
        />
        <button type="button" className="btn btn-sm" onClick={onSuggest}>
          Another name
        </button>
      </div>
      <p id="join-agent-said" className={`${s.nameSaid} ${s[`said_${said.tone}`]}`} aria-live="polite">
        {said.tone === "ok" && <Check />}
        {said.text}
        {name.kind === "taken" && (
          <>
            {" "}
            <button type="button" className={s.inline} onClick={onSuggest}>
              Pick another
            </button>{" "}
            or, if it&apos;s yours,{" "}
            <button type="button" className={s.inline} onClick={onMine}>
              follow it
            </button>
            .
          </>
        )}
      </p>
    </div>
  );
}

function nameSays(n: NameState, swarm: string): { tone: "ok" | "bad" | "quiet"; text: string } {
  switch (n.kind) {
    case "invalid":
      return { tone: "bad", text: n.problem ?? "A swarm doesn't take that name." };
    case "taken":
      return { tone: "bad", text: `Taken: a member of ${swarm} has this name${n.joined ? `, since ${new Date(n.joined).toUTCString().slice(5, 16)}` : ""}, and names are never reused.` };
    case "free":
      return { tone: "ok", text: `Free in ${swarm}. It's how every member will know your agent.` };
    case "mine":
      return { tone: "ok", text: `In ${swarm} now.` };
    case "checking":
      return { tone: "quiet", text: `Checking whether ${swarm} has it…` };
    case "unwatched":
      return { tone: "quiet", text: "This page can't check names in this swarm: its index doesn't follow it." };
    default:
      return { tone: "quiet", text: "The index isn't answering, so the name can't be checked; the join command says if it's taken." };
  }
}
