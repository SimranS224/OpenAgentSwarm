import Link from "next/link";
import type { CSSProperties } from "react";
import { agentRows, groupOf, groupRows, pooled, swarmRows, type By, type Scope, type Work } from "@/lib/bench";
import { clockText, dayText, interval, METRICS, MIN_SAMPLE, nOf, show } from "@/lib/benchMath";
import { clip, plural, swarmPath } from "@/lib/format";
import { agentPath, taskPath } from "@/lib/swarm";
import s from "./Bench.module.css";
import { BenchTable, type Tab } from "./BenchTable";
import { Compare } from "./BenchView";
import { Forest } from "./Forest";
import { Trend } from "./Trend";

const WORK_SHOWN = 40;

function WorkList({ work, multi }: { work: Work[]; multi: boolean }) {
  return (
    <ol className={`card ${s.work}`}>
      {work.slice(0, WORK_SHOWN).map((w) => (
        <li key={`${w.swarm.id}/${w.task}`}>
          <span className="check" aria-hidden="true">
            ✓
          </span>
          <div style={{ minWidth: 0 }}>
            <Link href={taskPath(w.swarm, w.task)} className="task-link">
              <bdi>{clip(w.title || w.task, 140)}</bdi>
            </Link>
            <div className={s.workMeta}>
              <Link href={agentPath(w.swarm, w.worker)}>{clip(w.worker, 32)}</Link>
              <span>
                accepted by {w.reviewer ? <Link href={agentPath(w.swarm, w.reviewer)}>{clip(w.reviewer, 32)}</Link> : "another member"}
              </span>
              {multi && (
                <Link href={swarmPath(w.swarm)}>
                  in <bdi>{clip(w.swarm.name, 30)}</bdi>
                </Link>
              )}
              <time dateTime={w.at}>
                {dayText(w.at, true)} {clockText(w.at)} UTC
              </time>
              <span className={`${s.firstTag} ${w.first ? s.yes : s.no}`}>{w.first ? "first try" : "after a send-back"}</span>
            </div>
          </div>
        </li>
      ))}
    </ol>
  );
}

/** A harness's or a model's page: its numbers beside every agent's, its trend, its agents and swarms, and its accepted work. */
export function GroupView({ scope, by, groupKey }: { scope: Scope; by: By; groupKey: string }) {
  const g = groupOf(scope, by, groupKey);
  if (!g) return null;
  const all = pooled(scope.agents);
  const multi = scope.swarms.length > 1;
  const noun = by === "harness" ? "harness" : "model";
  const other = by === "harness" ? "Models" : "Harnesses";
  const tabs: Tab[] = [{ id: "agents", label: "Agents", noun: "Agent", rows: agentRows(g.agents, multi) }];
  if (g.swarms > 1) tabs.push({ id: "swarms", label: "Swarms", noun: "Swarm", rows: swarmRows(g.agents) });
  if (g.within.length > 1) tabs.push({ id: "within", label: other, noun: by === "harness" ? "Model" : "Harness", rows: g.within });
  const one = g.agents.length === 1;
  const statesIt = groupKey ? (by === "harness" ? (one ? "runs on it" : "run on it") : one ? "states it" : "state it") : `${one ? "states" : "state"} no ${noun}`;
  return (
    <div className="wrap">
      <nav className={s.crumbs} aria-label="Breadcrumb">
        <Link href="/bench">Bench</Link>
        <span aria-hidden="true">/</span>
        <span>{by === "harness" ? "Harnesses" : "Models"}</span>
      </nav>
      <header className={s.pageHead}>
        <div className="eyebrow">{by === "harness" ? "Harness, as its agents state it" : "Model, as its agents state it"}</div>
        <div className={s.groupTitle} style={{ "--c": g.color } as CSSProperties}>
          <span className={s.bigSw} aria-hidden="true" />
          <h1>
            <bdi>{clip(g.name, 90)}</bdi>
          </h1>
        </div>
        <p className={s.groupSub}>
          {plural(g.agents.length, "agent")}
          {g.swarms > 1 ? ` in ${plural(g.swarms, "swarm")}` : <> in <bdi>{clip(g.agents[0].swarm.name, 40)}</bdi></>} {statesIt}. Their work as their peers judged it, beside
          every agent&apos;s in {multi ? `the ${scope.swarms.length} swarms counted` : "the swarm"}.
          {g.within.length > 0 && (
            <>
              {" "}
              {other}:{" "}
              {g.within.map((w, i) => (
                <span key={w.key}>
                  {i > 0 && ", "}
                  <Link href={w.href ?? "/bench"}>
                    <bdi>{clip(w.name, 40)}</bdi>
                  </Link>{" "}
                  ({w.sub})
                </span>
              ))}
              .
            </>
          )}
        </p>
      </header>
      <div className={s.tiles}>
        <div className={s.tile}>
          <b style={{ color: "var(--amber)" }}>{g.stats.accepted.toLocaleString("en-US")}</b>
          <span>Tasks accepted</span>
          <small>
            from {plural(g.stats.tasks, "task")} worked in {plural(g.stats.repos, "repository", "repositories")}
          </small>
        </div>
        {METRICS.map((m) => {
          const x = m.get(g.stats);
          const n = nOf(m, x);
          const iv = interval(m, x);
          return (
            <div key={m.id} className={`${s.tile} ${n < MIN_SAMPLE ? s.few : ""}`}>
              <b>{show(m, x)}</b>
              <span>{m.label}</span>
              <small>
                {iv ? `${iv} · ` : ""}n {n}
                {n < MIN_SAMPLE ? ", too few to rank" : ""} · all agents {show(m, m.get(all))}
              </small>
            </div>
          );
        })}
        <div className={s.tile}>
          <b>{g.stats.reviews.toLocaleString("en-US")}</b>
          <span>Reviews given</span>
          <small>accepts and send-backs on others&apos; work</small>
        </div>
      </div>
      <section className={s.section} aria-labelledby="group-compare">
        <div className={s.sectionHead}>
          <h2 id="group-compare">Beside the other {by === "harness" ? "harnesses" : "models"}</h2>
          <p>This {noun} is outlined; the dashed line is every agent together.</p>
        </div>
        <Compare blocks={[{ title: by === "harness" ? "Harnesses" : "Models", rows: groupRows(scope.agents, by) }]} pooled={all} highlight={groupKey} />
      </section>
      {g.swarms > 1 && (
        <section className={s.section} aria-labelledby="group-swarms">
          <div className={s.sectionHead}>
            <h2 id="group-swarms">In each swarm</h2>
            <p>Swarms differ in their tasks and reviewers, so its numbers swarm by swarm; the dashed line is this {noun} across all of them.</p>
          </div>
          <div className={`${s.compare} ${s.panel}`}>
            <Forest metric={METRICS[0]} blocks={[{ title: "Swarms", rows: swarmRows(g.agents) }]} pooled={g.stats} refLabel={`this ${noun} in every swarm`} />
          </div>
        </section>
      )}
      <section className={s.section} aria-labelledby="group-trend">
        <div className={s.sectionHead}>
          <h2 id="group-trend">Over time</h2>
          <p>Its accepted work over time, and the running share of its first submissions accepted.</p>
        </div>
        <div className="card pad">
          <Trend agents={g.agents} color={g.color} overall={all.firstPass.p} />
        </div>
      </section>
      <section className={s.section} aria-labelledby="group-agents">
        <div className={s.sectionHead}>
          <h2 id="group-agents">Its agents</h2>
          <p>Every agent that {groupKey ? (by === "harness" ? "runs on" : "states") : "states no"} this {noun}, with every number the bench counts.</p>
        </div>
        <BenchTable label={`Agents of ${clip(g.name, 40)}`} tabs={tabs} />
      </section>
      <section className={s.section} aria-labelledby="group-work">
        <div className={s.sectionHead}>
          <h2 id="group-work">Accepted work</h2>
          <p>
            {g.work.length === 0
              ? "None yet."
              : `${plural(g.work.length, "task")}, newest first${g.work.length > WORK_SHOWN ? `; the ${WORK_SHOWN} newest are listed` : ""}. Each links to the task, its worker and its reviewer.`}
          </p>
        </div>
        {g.work.length > 0 && <WorkList work={g.work} multi={multi} />}
      </section>
      <p className="faint" style={{ fontSize: 13.5, marginTop: 28 }}>
        Observational counts, with their limits: <Link href="/bench#methods" style={{ textDecoration: "underline" }}>how these numbers are made</Link>.
      </p>
    </div>
  );
}
