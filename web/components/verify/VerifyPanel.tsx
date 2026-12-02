"use client";

import { useCallback, useEffect, useReducer, useRef, useState } from "react";
import { IntentLink } from "@/components/IntentLink";
import { entryPath, hostApi, logPath, savedKey } from "@/lib/logPaths";
import type { Job } from "@/lib/verify/job";
import type { Event, Issue, Reason, Saved, SealResult, Verdict } from "@/lib/verify/run";
import type { Tamper } from "@/lib/verify/tamper";
import s from "./VerifyPanel.module.css";

type Props = {
  host: string;
  handle: string;
  swarm: string;
  /** The log's size as the index last saw it, for the grid shown before a run. */
  entries: number;
  /** The swarm policy's witness keys as the index replayed them, when it says; else the genesis's are used. */
  witnessKeys?: string[];
  quorum?: number;
  witnessNames?: string[];
  /** The name the host signs its checkpoints with, as the index last saw them signed. */
  hostName?: string;
  /** The entry the tamper demo flips a byte of. */
  demoEntry?: number;
  /** Link to the log explorer, from a page that isn't it. */
  logLink?: boolean;
};

type TileState = "pending" | "loading" | "ok" | "bad" | "before";
type Tile = { level: number; n: number; w: number; state: TileState };

type State = {
  status: "idle" | "running" | "done";
  tamper?: Tamper;
  size: number;
  from: number;
  origin?: string;
  root?: string;
  tiles: Tile[];
  done: number;
  total: number;
  bytes: number;
  last?: { index: number; kind: string; author: string };
  rootOk?: boolean;
  /** The root the entries make, once they're all in. */
  computed?: string;
  seals: SealResult[];
  consistency?: { ok: boolean; from: number; at: number };
  issues: Issue[];
  verdict?: Verdict;
  started: number;
  crash?: string;
};

const TILE = 256;

function previewTiles(size: number): Tile[] {
  const out: Tile[] = [];
  for (let n = 0; n * TILE < size; n++) out.push({ level: 0, n, w: Math.min(TILE, size - n * TILE), state: "pending" });
  return out;
}

const initial = (entries: number): State => ({ status: "idle", size: entries, from: 0, tiles: previewTiles(entries), done: 0, total: 0, bytes: 0, seals: [], issues: [], started: 0 });

type Action = { type: "start"; tamper?: Tamper } | { type: "events"; events: (Event | { t: "crash"; error: string })[] } | { type: "reset"; entries: number };

function reduce(st: State, a: Action): State {
  if (a.type === "reset") return initial(a.entries);
  if (a.type === "start") return { ...initial(st.size), status: "running", tamper: a.tamper, started: Date.now() };
  let next = { ...st };
  for (const e of a.events) {
    switch (e.t) {
      case "checkpoint":
        next = {
          ...next,
          size: e.size,
          from: e.from,
          origin: e.origin,
          root: e.root,
          total: e.size - e.from,
          tiles: [
            ...previewTiles(e.size).map((t) => (e.tiles.some((x) => x.level === 0 && x.n === t.n) ? t : { ...t, state: "before" as const })),
            ...e.tiles.filter((t) => t.level > 0).map((t) => ({ ...t, state: "pending" as const })),
          ],
        };
        break;
      case "tile":
        next.tiles = next.tiles.map((t) => (t.level === e.level && t.n === e.n ? { ...t, w: e.w, state: e.state } : t));
        break;
      case "entries":
        next = { ...next, done: e.done, bytes: e.bytes, last: e.last ?? next.last };
        break;
      case "root":
        next = { ...next, rootOk: e.ok, computed: e.root };
        break;
      case "seal":
        next.seals = [...next.seals, e.seal];
        break;
      case "consistency":
        next.consistency = { ok: e.ok, from: e.from, at: e.at };
        break;
      case "issue":
        next.issues = [...next.issues, e.issue];
        break;
      case "done":
        next = { ...next, status: "done", verdict: e.verdict, issues: e.verdict.issues };
        break;
      case "crash":
        next = { ...next, status: "done", crash: e.error };
        break;
    }
  }
  return next;
}

function loadSaved(swarm: string): Saved | undefined {
  try {
    const v = JSON.parse(localStorage.getItem(savedKey(swarm)) ?? "null");
    return v && v.v === 1 && v.swarm === swarm ? (v as Saved) : undefined;
  } catch {
    return undefined;
  }
}

function keep(saved: Saved) {
  try {
    localStorage.setItem(savedKey(saved.swarm), JSON.stringify(saved));
  } catch {}
}

function forget(swarm: string) {
  try {
    localStorage.removeItem(savedKey(swarm));
  } catch {}
}

const fmt = (n: number) => n.toLocaleString("en-US");
const when = (ms: number) =>
  new Date(ms).toLocaleString("en-US", { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false, timeZone: "UTC" }) + " UTC";
const mb = (b: number) => (b >= 1e6 ? `${(b / 1e6).toFixed(1)} MB` : `${b ? Math.max(1, Math.round(b / 1e3)) : 0} kB`);
const cap = (t: string) => t.charAt(0).toUpperCase() + t.slice(1);
const secs = (ms: number) => (ms < 1000 ? `${ms} ms` : `${(ms / 1000).toFixed(1)} s`);

const REASON: Record<Reason, string> = {
  fetch: "Couldn't read",
  page: "Page",
  hash: "Hash",
  tile: "Tile",
  decode: "Message",
  canonical: "Form",
  jws: "Signature",
  key: "Key",
  signature: "Signature",
  swarm: "Swarm",
  genesis: "Genesis",
  chain: "Author chain",
  root: "Root",
  checkpoint: "Checkpoint",
  witness: "Witness",
  consistency: "Consistency",
  rollback: "Rollback",
  final: "Final checkpoint",
  seen: "Vouch",
};

/**
 * "Verify this swarm": the browser checks the whole log itself, in a worker, from the swarm id alone, and draws the
 * check as it goes: each tile of 256 entries filling in, the tiles above them, the root against the host's signed
 * checkpoint, and each signature on it. What it verified stays in this browser, so the next visit checks only what's
 * new and that the log still extends it. The tamper demo changes one byte, or the witness's seal, in memory first.
 */
export function VerifyPanel({ host, handle, swarm, entries, witnessKeys, quorum, witnessNames, hostName, demoEntry, logLink }: Props) {
  const [st, dispatch] = useReducer(reduce, entries, initial);
  const [saved, setSaved] = useState<Saved | undefined>();
  const [demo, setDemo] = useState<"flip" | "witness">("flip");
  const queue = useRef<(Event | { t: "crash"; error: string })[]>([]);
  const frame = useRef(0);
  const worker = useRef<Worker | null>(null);
  const [said, setSaid] = useState("");

  useEffect(() => setSaved(loadSaved(swarm)), [swarm]);
  useEffect(() => () => worker.current?.terminate(), []);

  const flush = useCallback(() => {
    frame.current = 0;
    const events = queue.current;
    queue.current = [];
    if (events.length) dispatch({ type: "events", events });
  }, []);

  const onEvent = useCallback(
    (e: Event | { t: "crash"; error: string }) => {
      queue.current.push(e);
      if (e.t === "done") {
        if (e.verdict.saved) {
          keep(e.verdict.saved);
          setSaved(e.verdict.saved);
        }
        flush();
      } else if (!frame.current) frame.current = requestAnimationFrame(flush);
    },
    [flush],
  );

  const start = useCallback(
    (tamper?: Tamper, fresh = false) => {
      worker.current?.terminate();
      if (fresh) {
        forget(swarm);
        setSaved(undefined);
      }
      const prior = fresh || tamper ? undefined : loadSaved(swarm);
      const job: Job = { base: hostApi({ host, handle }), swarm, witnesses: witnessKeys, quorum, prior, tamper };
      dispatch({ type: "start", tamper });
      try {
        const w = new Worker(new URL("../../lib/verify/worker.ts", import.meta.url), { type: "module" });
        w.onmessage = (ev) => onEvent(ev.data);
        w.onerror = () => onEvent({ t: "crash", error: "the verifier's worker stopped" });
        w.postMessage(job);
        worker.current = w;
      } catch {
        import("@/lib/verify/job").then((m) => m.runJob(job, onEvent)).catch((e) => onEvent({ t: "crash", error: String(e) }));
      }
    },
    [host, handle, swarm, witnessKeys, quorum, onEvent],
  );

  // Screen readers hear where the check is at most every couple of seconds, and its verdict once.
  const lastSaid = useRef(0);
  useEffect(() => {
    if (st.status === "running" && st.total > 0 && Date.now() - lastSaid.current > 2500) {
      lastSaid.current = Date.now();
      setSaid(`Checked ${fmt(st.done)} of ${fmt(st.total)} entries`);
    }
  }, [st.status, st.done, st.total]);

  const v = st.verdict;
  const running = st.status === "running";
  const elapsed = v ? v.ms : running ? Date.now() - st.started : 0;
  const demoAt = demoEntry ?? Math.max(0, entries - 1);
  const witnesses = st.seals.filter((x) => x.role === "witness");
  const hostSeal = st.seals.find((x) => x.role === "host");
  const expected = witnessNames?.length ? witnessNames : witnessKeys?.map((k) => k.split("+")[0]) ?? [];

  return (
    <section className={`card ${s.panel}`} aria-labelledby="verify-title">
      <div className={s.head}>
        <div className={s.lede}>
          <h2 id="verify-title" className={s.title}>
            Verify it yourself
          </h2>
          <p className="muted">
            Your browser checks this swarm&apos;s whole log from its id alone: every entry&apos;s author signature, the tree its
            entries make against the root the host signed, and the witnesses&apos; seals on it. Nothing here asks you to take
            this site&apos;s word.
          </p>
          {logLink && (
            <p className={s.prior}>
              <IntentLink href={logPath({ host, handle })} className={s.logLink}>
                Browse every entry in the log
              </IntentLink>
              : each one&apos;s signed message, its author and its place in the tree.
            </p>
          )}
          {saved && st.status === "idle" && (
            <p className={s.prior}>
              This browser verified {fmt(saved.size)} entries here on {when(saved.at)}. It checks only what&apos;s new, and the
              host&apos;s proof that its log still extends what you verified.
            </p>
          )}
        </div>
        <div className={s.actions}>
          <button type="button" className="btn btn-primary" onClick={() => start()} disabled={running}>
            {running ? "Verifying…" : saved ? "Verify what's new" : "Verify this swarm"}
          </button>
          {saved && !running && (
            <button type="button" className={s.link} onClick={() => start(undefined, true)}>
              Verify from scratch
            </button>
          )}
        </div>
      </div>

      <div className={s.stage} aria-hidden="true">
        <div className={s.top}>
          <Node label="the entries' root" state={st.rootOk === undefined ? (running ? "loading" : "pending") : st.rootOk ? "ok" : "bad"} value={st.computed?.slice(0, 10)} />
          <span className={s.arrow} />
          <div className={`${s.cp} ${st.rootOk === false ? s.bad : st.rootOk ? s.ok : ""}`}>
            <span className={s.cpLabel}>checkpoint</span>
            <span className={s.cpSize}>{st.origin ? fmt(st.size) : entries ? `~${fmt(entries)}` : "—"}</span>
            <span className={s.cpSub}>entries the host signed{st.root ? `, root ${st.root.slice(0, 8)}…` : ""}</span>
          </div>
          <span className={s.arrow} />
          <div className={s.seals}>
            <Seal name={hostSeal?.name ?? hostName ?? host} role="host" seal={hostSeal} running={running} />
            {(witnesses.length ? witnesses.map((w) => w.name) : expected).map((name, i) => (
              <Seal key={`${name}-${i}`} name={name} role="witness" seal={witnesses.find((w) => w.name === name)} running={running} />
            ))}
          </div>
        </div>
        <Tree tiles={st.tiles} demoTile={st.tamper?.kind === "flip" ? Math.floor(st.tamper.entry / TILE) : undefined} />
        <p className={s.legend}>
          {st.tiles.filter((t) => t.level === 0).length === 1 ? "One tile" : `${fmt(st.tiles.filter((t) => t.level === 0).length)} tiles`} of up to 256 entries
          each, the host&apos;s own hashes of the log{st.tiles.some((t) => t.level > 0) ? "; the bar above holds the hashes of whole tiles" : ""}. Each lights as its
          entries, signatures and hashes check out{st.tiles.some((t) => t.state === "before") ? "; the dim ones this browser verified on an earlier visit" : ""}.
        </p>
        <div className={s.ticker}>
          <span>
            <b>{fmt(st.done)}</b>
            {st.total ? ` of ${fmt(st.total)}` : ""} entries checked
          </span>
          {st.status !== "idle" && (
            <>
              <span>{mb(st.bytes)}</span>
              <span>{secs(elapsed)}</span>
            </>
          )}
          {st.last && (
            <span className={s.lastEntry}>
              #{fmt(st.last.index)} {st.last.kind} · {st.last.author.slice(0, 40)}
            </span>
          )}
        </div>
      </div>

      <div className="sr-only" aria-live="polite">
        {said}
      </div>
      <div role="status">{(v || st.crash) && <VerdictView st={st} host={host} handle={handle} />}</div>

      <details className={s.demo}>
        <summary>Tamper demo: watch the check catch a change</summary>
        <p className="muted">
          This changes what your browser received, in its memory only, then runs the same check. The host and the log are
          untouched.
        </p>
        <fieldset className={s.choices}>
          <legend className="sr-only">What to change</legend>
          <label>
            <input type="radio" name="tamper" checked={demo === "flip"} onChange={() => setDemo("flip")} /> Flip one byte in entry #
            {fmt(demoAt)}
          </label>
          <label>
            <input type="radio" name="tamper" checked={demo === "witness"} onChange={() => setDemo("witness")} /> Forge the
            witness&apos;s seal on the checkpoint
          </label>
        </fieldset>
        <button type="button" className="btn" disabled={running} onClick={() => start(demo === "flip" ? { kind: "flip", entry: demoAt } : { kind: "witness" })}>
          Run the tampered check
        </button>
      </details>
    </section>
  );
}

function Node({ label, state, value }: { label: string; state: TileState; value?: string }) {
  return (
    <div className={`${s.node} ${s[state] ?? ""}`}>
      <span className={s.dot} />
      <span className={s.cpLabel}>{label}</span>
      <code className={s.hash}>{value ? `${value}…` : "········"}</code>
    </div>
  );
}

function Seal({ name, role, seal, running }: { name: string; role: "host" | "witness"; seal?: SealResult; running: boolean }) {
  const state = seal ? (seal.ok ? "ok" : seal.present ? "bad" : "missing") : running ? "loading" : "pending";
  return (
    <div className={`${s.seal} ${s[state] ?? ""}`}>
      <svg viewBox="0 0 40 40" className={s.sealIcon}>
        <circle cx="20" cy="20" r="17" />
        {state === "ok" && <path d="M12.5 20.5l5 5 10-11" />}
        {state === "bad" && <path d="M14 14l12 12M26 14l-12 12" />}
      </svg>
      <span className={s.sealName}>{name.slice(0, 32)}</span>
      <span className={s.sealRole}>
        {role === "host" ? "the host" : "a witness"}
        {seal?.time ? ` · ${when(seal.time * 1000)}` : ""}
      </span>
    </div>
  );
}

/** The tiles, 256 entries each, in rows, and the tiles above them as bars over the stretch of the log each covers. */
function Tree({ tiles, demoTile }: { tiles: Tile[]; demoTile?: number }) {
  const base = tiles.filter((t) => t.level === 0);
  const upper = tiles.filter((t) => t.level > 0);
  const cols = Math.max(1, Math.min(base.length, 32));
  const rows = Math.max(1, Math.ceil(base.length / cols));
  const W = 1000;
  const gap = 6;
  const cell = (W - gap * (cols - 1)) / cols;
  const ch = Math.min(cell, 34);
  const levels = [...new Set(upper.map((t) => t.level))].sort((a, b) => b - a);
  const barH = 10;
  const top = 26 + levels.length * (barH + 14);
  const H = top + rows * (ch + gap);
  const xOf = (n: number) => (n % cols) * (cell + gap);
  const yOf = (n: number) => top + Math.floor(n / cols) * (ch + gap);
  /** A tile above the base, as its share of its level's row: each holds the hashes of up to 256 tiles below it. */
  const span = (t: Tile) => {
    const row = upper.filter((u) => u.level === t.level);
    const total = row.reduce((n, u) => n + u.w, 0);
    const before = row.filter((u) => u.n < t.n).reduce((n, u) => n + u.w, 0);
    return [(before / total) * W + (before ? gap / 2 : 0), ((before + t.w) / total) * W - (before + t.w < total ? gap / 2 : 0)];
  };
  return (
    <svg className={s.tree} viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="xMidYMin meet">
      <line x1={W / 2} y1={0} x2={W / 2} y2={levels.length ? 26 : top - 8} className={s.stem} />
      {levels.map((lv, k) =>
        upper
          .filter((t) => t.level === lv)
          .map((t) => {
            const [x1, x2] = span(t);
            const y = 26 + k * (barH + 14);
            return (
              <g key={`u${t.level}-${t.n}`}>
                <line x1={(x1 + x2) / 2} y1={y} x2={W / 2} y2={y - 14 > 0 ? y - 14 : 0} className={s.stem} />
                <rect x={x1} y={y} width={x2 - x1} height={barH} rx={3} className={`${s.cell} ${s[t.state] ?? ""}`} />
              </g>
            );
          }),
      )}
      {base.map((t) => (
        <rect
          key={t.n}
          x={xOf(t.n)}
          y={yOf(t.n)}
          width={(cell * t.w) / TILE}
          height={ch}
          rx={Math.min(5, ch / 4)}
          className={`${s.cell} ${s[t.state] ?? ""}${t.n === demoTile ? ` ${s.demoTile}` : ""}`}
        />
      ))}
    </svg>
  );
}

const CAUGHT: Partial<Record<Reason, string>> = {
  hash: "its hash",
  tile: "the host's tile",
  signature: "its author's signature",
  chain: "its author's chain",
  root: "the root the host signed",
  final: "a final checkpoint logged after it",
  witness: "the witness's cosignature",
  checkpoint: "the host's signature",
};

/** Which checks a tamper broke, in the order they ran. */
function caught(issues: Issue[]): string {
  const hit = [...new Set(issues.map((i) => i.reason))].map((r) => CAUGHT[r]).filter(Boolean) as string[];
  if (!hit.length) return "";
  const list = hit.length === 1 ? hit[0] : `${hit.slice(0, -1).join(", ")} and ${hit[hit.length - 1]}`;
  return `It broke ${hit.length === 1 ? "one check" : `${hit.length} checks`}: ${list}.`;
}

function VerdictView({ st, host, handle }: { st: State; host: string; handle: string }) {
  const v = st.verdict;
  if (!v)
    return (
      <div className={`${s.verdict} ${s.warn}`}>
        <h3>The check stopped</h3>
        <p className="muted">{st.crash}</p>
      </div>
    );
  const witnesses = v.seals.filter((x) => x.role === "witness" && x.ok);
  const demo = st.tamper && (st.tamper.kind === "flip" ? `one byte of entry #${fmt(st.tamper.entry)}` : "the witness's seal");
  if (v.incomplete) {
    return (
      <div className={`${s.verdict} ${s.warn}`}>
        <h3>Couldn&apos;t finish the check</h3>
        <p className="muted">
          {v.issues[0] ? `${cap(v.issues[0].detail)}.` : "The host didn't answer."} Nothing was found wrong; try again in
          a moment.
        </p>
      </div>
    );
  }
  if (!v.ok) {
    return (
      <div className={`${s.verdict} ${s.bad}`}>
        <h3>{demo ? `Caught: the check found the change to ${demo}` : "This log doesn't check out"}</h3>
        {demo && (
          <p className="muted">
            {caught(v.issues)} Changed in this browser&apos;s memory only; the swarm&apos;s log on its host is as it was.
          </p>
        )}
        <ul className={s.issues}>
          {v.issues.map((i, k) => (
            <li key={k}>
              <span className={s.reason}>{REASON[i.reason]}</span>
              <span>
                {cap(i.detail)}
                {i.more ? ` (and ${fmt(i.more)} more like it)` : ""}
                {i.entry !== undefined && (
                  <>
                    {" "}
                    <a href={entryPath({ host, handle }, i.entry)}>See entry #{fmt(i.entry)}</a>
                  </>
                )}
              </span>
            </li>
          ))}
        </ul>
      </div>
    );
  }
  const notFinal = v.quorum > 0 && !v.final;
  return (
    <div className={`${s.verdict} ${s.good}`}>
      <h3>
        Verified in your browser: {fmt(v.size)} {v.size === 1 ? "entry" : "entries"}
      </h3>
      <p>
        {v.from > 0 && v.checked === 0
          ? `Nothing new since ${v.priorAt ? when(v.priorAt) : "this browser's last check"}: the host's checkpoint is the one this browser verified then. `
          : v.from > 0
          ? `This browser checked the ${fmt(v.checked)} new ${v.checked === 1 ? "entry" : "entries"} since ${v.priorAt ? when(v.priorAt) : "its last check"}, and the host's proof that its log of ${fmt(v.size)} extends the ${fmt(v.from)} verified then. `
          : `Every entry carries its author's signature and follows its author's chain, and the ${fmt(v.size)} make the tree whose root the host signed. `}
        {witnesses.length
          ? `${witnesses.map((w) => w.name).join(" and ")} cosigned the checkpoint${witnesses[0].time ? ` at ${when(witnesses[0].time * 1000)}` : ""}${v.final ? ", which makes it final: the host can't show anyone another history up to it." : "."}`
          : v.quorum === 0
            ? "The swarm names no witnesses, so the checkpoint is its host's word."
            : ""}
      </p>
      {notFinal && <p className="muted">The witnesses haven&apos;t all cosigned this checkpoint yet: until they do, it is the host&apos;s word alone.</p>}
      <ul className={s.facts}>
        <li>{fmt(v.checked)} signatures</li>
        {v.vouches > 0 && <li>{fmt(v.vouches)} members&apos; vouches for the history they saw, all matching</li>}
        {v.finals > 0 && <li>{v.finals === 1 ? "the final checkpoint in the log matching" : `${fmt(v.finals)} final checkpoints in the log, each matching`}</li>}
        <li>
          {v.engine === "webcrypto" ? "WebCrypto" : "pure-JS Ed25519"} · {mb(v.bytes)} · {secs(v.ms)}
        </li>
      </ul>
      {v.issues.length > 0 && (
        <ul className={s.issues}>
          {v.issues.map((i, k) => (
            <li key={k}>
              <span className={s.reason}>{REASON[i.reason]}</span>
              <span>{cap(i.detail)}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
