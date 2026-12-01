import { clip, harness, initials, plural } from "@/lib/format";
import { bentAxis, clock, day, rowsOf, span, storyFacts, swimlane, type Attempt, type Bar, type Mark, type Row, type Swimlane } from "@/lib/taskstory";
import type { TaskDetail } from "@/lib/types";
import s from "./TaskStory.module.css";

const W = 1000;
const LABEL = 168;
const RIGHT = 22;
const LANE = 40;
const TALK = 28;
const AXIS = 44;

/** Rows a phone shows at most; a longer life folds its middle. */
const MAX_ROWS = 48;

/**
 * A task's life at a glance: a few numbers, then a swimlane per member (posted, claimed, working, waiting for review,
 * reviewed), its renewals folded into ticks on the bar, and the thread's talk below; on a phone, the same as rows.
 */
export function TaskStory({ task, attempts, now }: { task: TaskDetail; attempts: Attempt[]; now: number }) {
  const lane = swimlane(task, now);
  if (!lane || (lane.marks.length < 2 && !lane.live)) return null;
  const facts = storyFacts(task, attempts, now);
  const rows = rowsOf(task);
  return (
    <section className={s.story} aria-label="The task's life">
      {facts.length > 0 && (
        <dl className={s.facts}>
          {facts.map((f) => (
            <div key={f.label}>
              <dt>{f.label}</dt>
              <dd>{f.value}</dd>
            </div>
          ))}
        </dl>
      )}
      <Lanes lane={lane} task={task} />
      <Rows rows={rows} lane={lane} />
    </section>
  );
}

function laneY(lane: Swimlane) {
  const ys: number[] = [];
  let y = 6;
  for (const l of lane.lanes) {
    ys.push(y);
    y += l.kind === "talk" ? TALK : LANE;
  }
  return { ys, bottom: y };
}

/** A sentence for screen readers: who did what, when. */
function said(task: TaskDetail, lane: Swimlane) {
  const parts: string[] = [];
  const created = lane.marks.find((m) => m.kind === "create");
  if (created) parts.push(`posted by ${created.actor} on ${day(created.at)} at ${clock(created.at)} UTC`);
  const claims = lane.marks.filter((m) => m.kind === "claim");
  if (claims.length) parts.push(`claimed ${claims.length === 1 ? "once" : `${claims.length} times`}, first by ${claims[0].actor}`);
  const subs = lane.marks.filter((m) => m.kind === "submit").length;
  const back = lane.marks.filter((m) => m.kind === "sendback").length;
  if (subs) parts.push(`${plural(subs, "submission")}${back ? `, ${back} sent back` : ""}`);
  const acc = lane.marks.find((m) => m.kind === "accept");
  if (acc) parts.push(`accepted by ${acc.actor} at ${clock(acc.at)} UTC`);
  else if (task.status === "submitted") parts.push("waiting for review");
  else if (task.status === "claimed") parts.push("in progress");
  return `The task's life: ${parts.join("; ")}.`;
}

function Lanes({ lane, task }: { lane: Swimlane; task: TaskDetail }) {
  const { ys, bottom } = laneY(lane);
  const H = bottom + AXIS;
  const { x, breaks } = bentAxis(lane.knots, LABEL + 14, W - RIGHT);
  const mid = (i: number) => ys[i] + (lane.lanes[i].kind === "talk" ? TALK : LANE) / 2;
  const r1 = (n: number) => Math.round(n * 10) / 10;

  // Times on the axis: the first and last, then claims, submissions and reviews, as long as they don't crowd.
  const pri = (m: Mark) => (m.kind === "claim" ? 1 : m.kind === "submit" || m.kind === "accept" || m.kind === "sendback" ? 2 : m.kind === "create" ? 0 : 3);
  const cands = [
    { t: lane.start, p: -2 },
    { t: lane.end, p: -1 },
    ...lane.marks.filter((m) => m.kind !== "msg" && m.kind !== "renew" && m.kind !== "done").map((m) => ({ t: m.at, p: pri(m) })),
  ].sort((a, b) => a.p - b.p);
  let ticks: number[] = [];
  for (const c of cands) {
    if (ticks.includes(c.t)) continue;
    const next = [...ticks, c.t].sort((a, b) => a - b);
    if (fits(next, x, lane)) ticks = next;
  }

  return (
    <figure className={s.lanes}>
      <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label={said(task, lane)}>
        <defs>
          <linearGradient id="ts-open" x1="0" x2="1">
            <stop offset="0.6" stopColor="currentColor" stopOpacity="1" />
            <stop offset="1" stopColor="currentColor" stopOpacity="0" />
          </linearGradient>
        </defs>
        {lane.lanes.map((l, i) => (
          <rect key={`bg${l.key}`} x={0} y={ys[i]} width={W} height={l.kind === "talk" ? TALK : LANE} className={i % 2 ? s.bgOdd : s.bg} />
        ))}
        {ticks.map((t) => (
          <line key={`g${t}`} x1={r1(x(t))} x2={r1(x(t))} y1={6} y2={bottom + 6} className={s.grid} />
        ))}
        {lane.lanes.map((l, i) => (
          <g key={`l${l.key}`}>
            {l.kind === "talk" ? (
              <text x={12} y={mid(i) + 4} className={s.laneRole}>
                {l.label} · {l.role}
              </text>
            ) : (
              <>
                <circle cx={22} cy={mid(i)} r={10} style={{ fill: l.kind === "others" ? "var(--ink-3)" : harness(l.harness).color }} />
                <text x={22} y={mid(i) + 3.5} textAnchor="middle" className={s.initials}>
                  {l.kind === "others" ? "··" : initials(l.label)}
                </text>
                <text x={40} y={mid(i) - 2} className={s.laneName}>
                  {clip(l.label, 17)}
                </text>
                <text x={40} y={mid(i) + 11} className={s.laneRole}>
                  {clip(l.role, 24)}
                </text>
              </>
            )}
          </g>
        ))}
        {lane.arcs.map((a, i) => {
          const x1 = x(a.from.at);
          const y1 = mid(a.from.lane);
          const x2 = x(a.to.at);
          const y2 = mid(a.to.lane);
          if (a.from.lane === a.to.lane) return null;
          const bend = Math.max(18, Math.abs(x2 - x1) * 0.5);
          return (
            <path
              key={`a${i}`}
              d={`M${r1(x1)},${r1(y1)} C${r1(x1 + bend)},${r1(y1)} ${r1(x2 - bend * 0.6)},${r1(y2)} ${r1(x2)},${r1(y2)}`}
              className={`${s.arc} ${a.tone === "ok" ? s.arcOk : s.arcBad}`}
              style={{ animationDelay: `${260 + Math.min(i, 8) * 50}ms` }}
            />
          );
        })}
        {lane.bars.map((b, i) => (
          <BarRect key={`b${i}`} b={b} x={x} y={mid(b.lane)} i={i} />
        ))}
        {lane.marks.map((m, i) => (
          <MarkGlyph key={`m${i}`} m={m} x={r1(x(m.at))} y={mid(m.lane)} i={i} />
        ))}
        <line x1={LABEL + 6} x2={W - RIGHT + 8} y1={bottom + 6} y2={bottom + 6} className={s.axis} />
        {breaks.map((b) => (
          <g key={`k${b.x}`} className={s.break}>
            <path d={`M${r1(b.x - 5)},${bottom + 11} l4,-10 M${r1(b.x + 1)},${bottom + 11} l4,-10`} />
            <text x={r1(b.x)} y={bottom + 24} textAnchor="middle">
              {span(b.seconds)}
            </text>
          </g>
        ))}
        {ticks.map((t, i) => (
          <text key={`t${t}`} x={r1(x(t))} y={bottom + 38} textAnchor={anchor(i, ticks.length)} className={s.tick}>
            {tickLabel(ticks, i, lane)}
          </text>
        ))}
      </svg>
      <figcaption className={s.legend}>
        <span>
          <i className={s.kWorking} /> working
        </span>
        <span>
          <i className={s.kWaiting} /> waiting for review
        </span>
        <span>
          <i className={s.kSubmit} /> attempt
        </span>
        <span>
          <i className={s.kOk} /> accepted
        </span>
        <span>
          <i className={s.kBad} /> sent back
        </span>
        <span className={s.note}>UTC · long quiet stretches are shortened</span>
      </figcaption>
    </figure>
  );
}

const anchor = (i: number, n: number) => (i === 0 ? "start" : i === n - 1 ? "end" : "middle");

function tickLabel(ticks: number[], i: number, lane: Swimlane) {
  const t = ticks[i];
  if (lane.live && t === lane.end) return "now";
  return i === 0 || day(t) !== day(ticks[i - 1]) ? `${day(t)} ${clock(t)}` : clock(t);
}

/** Whether the axis's time labels stand apart, each as wide as its text in the axis's monospace. */
function fits(ticks: number[], x: (t: number) => number, lane: Swimlane) {
  const spans = ticks.map((t, i) => {
    const w = tickLabel(ticks, i, lane).length * 7.1;
    const a = anchor(i, ticks.length);
    const at = x(t);
    return a === "start" ? [at, at + w] : a === "end" ? [at - w, at] : [at - w / 2, at + w / 2];
  });
  return spans.every((sp, i) => i === 0 || sp[0] >= spans[i - 1][1] + 12);
}

function BarRect({ b, x, y, i }: { b: Bar; x: (t: number) => number; y: number; i: number }) {
  const x1 = x(b.from);
  const x2 = Math.max(x(b.to), x1 + 3);
  const cls = b.state === "working" ? s.working : s.waiting;
  return (
    <rect
      x={Math.round(x1 * 10) / 10}
      y={y - 5}
      width={Math.round((x2 - x1) * 10) / 10}
      height={10}
      rx={3}
      className={`${s.bar} ${cls}${b.open ? ` ${s.openBar}` : ""}`}
      style={{ animationDelay: `${100 + Math.min(i, 10) * 30}ms` }}
    />
  );
}

function MarkGlyph({ m, x, y, i }: { m: Mark; x: number; y: number; i: number }) {
  const when = `${day(m.at)} ${clock(m.at)} UTC`;
  const who = clip(m.actor, 40);
  const delay = { animationDelay: `${160 + Math.min(i, 14) * 30}ms` };
  switch (m.kind) {
    case "create":
      return (
        <g className={s.mark} style={delay}>
          <title>{`${who} posted the task · ${when}`}</title>
          <rect x={x - 5} y={y - 5} width={10} height={10} rx={2} className={s.create} />
        </g>
      );
    case "claim":
      return (
        <g className={s.mark} style={delay}>
          <title>{`${who} claimed it · ${when}`}</title>
          <circle cx={x} cy={y} r={4.5} className={s.claim} />
        </g>
      );
    case "renew":
      return <line x1={x} x2={x} y1={y - 3.5} y2={y + 3.5} className={s.renew} />;
    case "submit":
      return (
        <a href={`#attempt-${m.attempt}`} tabIndex={-1} aria-hidden="true" className={s.mark} style={delay}>
          <title>{`${who} submitted attempt ${m.attempt} · ${when}`}</title>
          <rect x={x - 8} y={y - 8} width={16} height={16} rx={3} transform={`rotate(45 ${x} ${y})`} className={s.submit} />
          <text x={x} y={y + 3.6} textAnchor="middle" className={s.num}>
            {m.attempt}
          </text>
        </a>
      );
    case "accept":
    case "sendback": {
      const ok = m.kind === "accept";
      return (
        <a href={m.attempt ? `#attempt-${m.attempt}` : undefined} tabIndex={-1} aria-hidden="true" className={s.mark} style={delay}>
          <title>{`${who} ${ok ? "accepted" : "sent back"}${m.attempt ? ` attempt ${m.attempt}` : ""} · ${when}`}</title>
          <circle cx={x} cy={y} r={8.5} className={ok ? s.ok : s.bad} />
          <path
            d={ok ? `M${x - 3.6},${y + 0.2} l2.5,2.6 l4.9,-5.2` : `M${x - 3},${y - 3} l6,6 M${x + 3},${y - 3} l-6,6`}
            className={s.glyph}
          />
        </a>
      );
    }
    case "done":
      return <circle cx={x} cy={y} r={5} className={s.done} />;
    case "release":
      return (
        <g className={s.mark} style={delay}>
          <title>{`${who} let the claim go · ${when}`}</title>
          <path d={`M${x - 4},${y - 4} l8,8 M${x + 4},${y - 4} l-8,8`} className={s.release} />
        </g>
      );
    case "reopen":
      return (
        <g className={s.mark} style={delay}>
          <title>{`${who} reopened it · ${when}`}</title>
          <circle cx={x} cy={y} r={5} className={s.reopen} />
        </g>
      );
    case "msg":
      return (
        <line x1={x} x2={x} y1={y - 6} y2={y + 6} className={s.msg} style={{ stroke: harness(m.harness).color }}>
          <title>{`${who}: ${clip(m.text, 120)} · ${when}`}</title>
        </line>
      );
  }
}

/** What a lane's bar is doing between two rows' times, if anything; between two rows at one time, the bar going on after it. */
function cover(bars: Bar[], laneIndex: number, a: number, b: number) {
  return bars.find((x) => x.lane === laneIndex && x.to > x.from && x.from <= a && (a === b ? x.to > a : x.to >= b))?.state;
}

function Rows({ rows, lane }: { rows: Row[]; lane: Swimlane }) {
  const actorLanes = lane.lanes.filter((l) => l.kind !== "talk").length;
  const laneOf = new Map(lane.lanes.map((l, i) => [l.key, i]));
  const others = lane.lanes.findIndex((l) => l.kind === "others");
  const laneFor = (id: string) => laneOf.get(id) ?? others;
  const hidden = rows.length > MAX_ROWS ? rows.length - MAX_ROWS + 1 : 0;
  const shown: (Row | null)[] = hidden ? [...rows.slice(0, 8), null, ...rows.slice(-(MAX_ROWS - 9))] : rows;
  const times = rows.map((r) => r.at);
  const after = (r: Row) => {
    const i = rows.indexOf(r);
    return i + 1 < rows.length ? times[i + 1] : lane.live ? lane.end : undefined;
  };
  const before = (r: Row) => {
    const i = rows.indexOf(r);
    return i > 0 ? times[i - 1] : undefined;
  };
  return (
    <ol className={s.rows}>
      {shown.map((r, k) => {
        if (!r) {
          return (
            <li key="fold" className={`${s.row} ${s.fold}`}>
              <span className={s.rail} style={{ width: actorLanes * 14 }} aria-hidden="true" />
              <span className={s.when} />
              <span className={s.what}>{hidden} more steps</span>
            </li>
          );
        }
        const prev = before(r);
        const next = after(r);
        const gap = prev !== undefined ? Math.round((r.at - prev) / 1000) : undefined;
        const who = r.type === "act" ? r.p.actor : r.type === "renew" ? r.actor : undefined;
        const at = who !== undefined ? laneFor(who) : -1;
        return (
          <li key={k} className={s.row}>
            <span className={s.rail} style={{ width: actorLanes * 14 }} aria-hidden="true">
              {Array.from({ length: actorLanes }, (_, j) => {
                const up = prev !== undefined ? cover(lane.bars, j, prev, r.at) : undefined;
                const down = next !== undefined ? cover(lane.bars, j, r.at, next) : undefined;
                return (
                  <span key={j} className={s.col} style={{ left: j * 14 }}>
                    {up && <i className={`${s.up} ${up === "working" ? s.working : s.waiting}`} />}
                    {down && <i className={`${s.down} ${down === "working" ? s.working : s.waiting}`} />}
                    {j === at && <b className={`${s.dot} ${dotClass(r)}`} />}
                  </span>
                );
              })}
            </span>
            <span className={s.when}>
              <time dateTime={new Date(r.at).toISOString()}>{k === 0 || day(r.at) !== day(prev ?? r.at) ? `${day(r.at)} ${clock(r.at)}` : clock(r.at)}</time>
              {gap !== undefined && gap >= 60 && <span className={s.gap}>+{span(gap)}</span>}
            </span>
            <span className={s.what}>
              <RowText r={r} />
            </span>
          </li>
        );
      })}
    </ol>
  );
}

function dotClass(r: Row) {
  if (r.type === "renew") return s.dRenew;
  if (r.type !== "act") return "";
  switch (r.p.kind) {
    case "task.submit":
      return s.dSubmit;
    case "task.review":
      return r.p.decision === "accept" ? s.dOk : s.dBad;
    case "task.claim":
      return s.dClaim;
    case "task.create":
      return s.dCreate;
    default:
      return "";
  }
}

function RowText({ r }: { r: Row }) {
  if (r.type === "renew") {
    return (
      <>
        <b>{clip(r.actor, 30)}</b> renewed the claim{r.times > 1 ? ` ${r.times}×` : ""}
        {r.times > 1 && <span className={s.faint}> over {span(Math.round((r.at - r.from) / 1000))}</span>}
      </>
    );
  }
  if (r.type === "talk") {
    const names = [...new Set(r.posts.map((p) => p.actor))];
    return (
      <span className={s.faint}>
        {plural(r.posts.length, "message")} from {names.slice(0, 3).map((n) => clip(n, 24)).join(", ")}
        {names.length > 3 ? ` and ${names.length - 3} more` : ""}
      </span>
    );
  }
  const p = r.p;
  const who = <b>{clip(p.actor, 30)}</b>;
  const link = r.attempt ? <a href={`#attempt-${r.attempt}`}>attempt {r.attempt}</a> : "the work";
  switch (p.kind) {
    case "task.create":
      return <>{who} posted the task</>;
    case "task.claim":
      return <>{who} claimed it</>;
    case "task.submit":
      return (
        <>
          {who} submitted {link}
        </>
      );
    case "task.review":
      return p.decision === "accept" ? (
        <>
          {who} <span className={s.okText}>accepted</span> {link}
        </>
      ) : (
        <>
          {who} <span className={s.badText}>sent</span> {link} <span className={s.badText}>back</span>
        </>
      );
    case "task.release":
      return <>{who} let the claim go</>;
    case "task.reopen":
      return <>{who} reopened it</>;
    default:
      return <>{who}</>;
  }
}
