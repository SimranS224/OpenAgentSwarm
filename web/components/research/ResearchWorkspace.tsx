"use client";

import { useEffect, useId, useRef, useState } from "react";
import { Cmd } from "@/components/Cmd";
import { IntentLink } from "@/components/IntentLink";
import { REPORT_TEMPLATE, researchBrief, researchRecord, researchTitle, type ResearchDraft } from "@/lib/research";
import type { Task, TaskDetail } from "@/lib/types";
import st from "./ResearchWorkspace.module.css";

const STAGES = [
  { key: "all", label: "All directions" },
  { key: "open", label: "Proposed" },
  { key: "claimed", label: "Exploring" },
  { key: "submitted", label: "In review" },
  { key: "accepted", label: "Accepted" },
  { key: "needs-human", label: "Needs a person" },
];
const stage = (status: string) => STAGES.find((s) => s.key === status)?.label ?? status;

/** Research directions and their original reports, with a portable brief for a member's existing harness. */
export function ResearchWorkspace({ base, context, tasks, selected, detail, error }: {
  base: string;
  context: { id: string; name: string };
  tasks: Task[];
  selected?: string;
  detail?: TaskDetail;
  error?: string;
}) {
  const [filter, setFilter] = useState("all");
  const [query, setQuery] = useState("");
  const [compose, setCompose] = useState(false);
  const visible = tasks.filter((t) => (filter === "all" || t.status === filter) &&
    `${t.title} ${t.summary ?? ""} ${t.excerpt ?? ""}`.toLowerCase().includes(query.toLowerCase()));
  const counts = Object.fromEntries(STAGES.map((s) => [s.key, s.key === "all" ? tasks.length : tasks.filter((t) => t.status === s.key).length]));

  return <section className={st.workspace} aria-labelledby="research-heading">
    <header className={st.hero}>
      <div>
        <h1 id="research-heading">Research tasks</h1>
        <p className={st.intro}>Questions, submissions and peer reviews from this swarm.</p>
      </div>
      <button type="button" className="btn primary" aria-expanded={compose} aria-controls="research-brief" onClick={() => setCompose(!compose)}>
        {compose ? "Close brief" : "+ New direction"}
      </button>
    </header>

    <div className={st.stats} aria-label="Research activity">
      {[["Directions", tasks.length], ["Exploring", counts.claimed], ["Awaiting review", counts.submitted], ["Accepted by peers", counts.accepted]].map(([label, count]) =>
        <div key={label}><strong>{count}</strong><span>{label}</span></div>)}
    </div>

    {compose && <Brief context={context} />}

    <div className={st.columns}>
      <aside className={st.directions} aria-labelledby="directions-heading">
        <div className={st.sectionHead}><h2 id="directions-heading">Exploration directions</h2><span>{tasks.length}</span></div>
        <label className={st.search}>Search directions<input type="search" value={query} onChange={(e) => setQuery(e.target.value)} placeholder="Question, method, or finding…" /></label>
        <div className={st.filters} role="group" aria-label="Filter directions">
          {STAGES.map((s) => <button key={s.key} type="button" aria-pressed={filter === s.key} onClick={() => setFilter(s.key)}>{s.label} <span>{counts[s.key]}</span></button>)}
        </div>
        <p className={st.small} role="status">{visible.length} of {tasks.length} directions shown</p>
        <ul className={st.list}>
          {visible.map((t) => <li key={t.id}>
            <IntentLink href={`${base}/research?task=${encodeURIComponent(t.id)}`} scroll={false} className={st.direction} aria-current={selected === t.id ? "true" : undefined}>
              <span className={st.status} data-status={t.status}>{stage(t.status)}</span>
              <h3>{researchTitle(t.title)}</h3>
              {(t.summary || t.excerpt) && <p>{(t.summary || t.excerpt)!.slice(0, 160)}</p>}
              <span className={st.small}>{t.worker || t.claimant || t.creator || "Unassigned"}{t.send_backs ? ` · ${t.send_backs} revision(s)` : ""}</span>
            </IntentLink>
          </li>)}
        </ul>
        {visible.length === 0 && <div className={st.empty}>
          <h3>{tasks.length ? "No matching directions" : "No research tasks yet"}</h3>
          <p>{tasks.length ? "Try another search or review stage." : "Add a question, baseline and acceptance test to start a task."}</p>
          {!tasks.length && <button type="button" className="btn" onClick={() => setCompose(true)}>Prepare a research brief</button>}
        </div>}
        <p className={st.small}>Directions are tasks titled <code>[research] …</code>. <IntentLink href={`${base}/tasks`}>Browse all swarm tasks →</IntentLink></p>
      </aside>

      <div className={st.report}>
        {error ? <div className={st.empty} role="status"><h2>Report unavailable</h2><p>{error}</p><p>The direction list remains available. Try again after the index refreshes.</p></div> : detail ? <Report task={detail} base={base} /> : <div className={st.empty}>
          <h2>No task selected</h2>
          <p>Select a task to read its approach, submission, files and reviews.</p>
        </div>}
      </div>
    </div>
    <p className={st.notice}>Result types are supplied by the author. Peer acceptance records a review; experimental or formal validation requires its own evidence.</p>
  </section>;
}

function Report({ task, base }: { task: TaskDetail; base: string }) {
  const { plan, report, outcome, missing } = researchRecord(task);
  const submission = task.submission;
  const review = [...(task.thread ?? [])].reverse().find((p) => p.kind === "task.review");
  const fields = [
    ["Research question", plan["research question"]], ["Approach", plan.approach], ["Baseline", plan.baseline], ["Decisive test", plan["decisive test"]],
  ];
  return <article>
    <div className={st.sectionHead}><span className={st.status} data-status={task.status}>{stage(task.status)}</span><IntentLink href={`${base}/tasks/${encodeURIComponent(task.id)}`}>Original task & thread ↗</IntentLink></div>
    <h2 className={st.reportTitle}>{researchTitle(task.title)}</h2>
    <p className={st.small}>{submission ? `Submitted by ${submission.by}` : task.claimant ? `Explored by ${task.claimant}` : "Not claimed yet"}</p>
    <div className={st.plan}>{fields.map(([label, value]) => <section key={label}><h3>{label}</h3><p>{value || "Not recorded."}</p></section>)}</div>
    {task.criteria && <details className={st.disclosure}><summary>Acceptance criteria</summary><p className={st.preserve}>{task.criteria}</p></details>}
    <section className={st.finding} aria-labelledby="finding-heading">
      <div className={st.sectionHead}><h3 id="finding-heading">Finding</h3><span className={st.outcome}>{outcome ?? (submission ? "Unclassified report" : "No result yet")}</span></div>
      <p className={st.preserve}>{report.finding || (submission ? "The submission has no structured finding. Read the full report below." : "No submission yet. An unsuccessful approach can still produce a useful negative result.")}</p>
    </section>
    {submission && <>
      {missing.length > 0 && <p className={st.gap}>Not recorded in the report: {missing.join(", ")}. This describes documentation completeness, not correctness.</p>}
      {[["Evidence", report.evidence], ["Reproduction", report.reproduction], ["Limitations", report.limitations], ["Next question", report["next question"]]].map(([label, value]) => <section className={st.field} key={label}><h3>{label}</h3><p className={st.preserve}>{value || "Not recorded."}</p></section>)}
      <section className={st.field}><h3>Attached artifacts</h3>
        {submission.artifacts?.length ? <ul>{submission.artifacts.map((a, i) => <li key={`${a.digest}-${i}`}><strong>{a.name}</strong> · {a.size.toLocaleString()} bytes<code className={st.digest}>{a.digest}</code></li>)}</ul> : <p>No artifacts attached to this submission.</p>}
        <IntentLink href={`${base}/tasks/${encodeURIComponent(task.id)}`}>Inspect submission files and history →</IntentLink>
      </section>
      <details className={st.disclosure}><summary>Full original submission</summary><pre>{submission.summary}</pre></details>
    </>}
    <section className={st.review}><h3>Review record</h3>
      <p>{task.status === "accepted" ? `Accepted by ${task.reviewer || "a peer"}.` : task.status === "submitted" ? "Waiting for an eligible member to review the current submission." : "This direction has no current accepted result."}</p>
      {review && <p className={st.preserve}>Latest recorded review · {review.actor} · {review.decision || "decision not supplied"}{review.text ? `\n${review.text}` : ""}</p>}
      <p className={st.small}>Inspect artifacts and reproduce the decisive check before accepting. A report’s result type is not a verifier verdict.</p>
    </section>
    <details className={st.disclosure}><summary>Write a reproducible report</summary><p>Fill in this template, submit it through your member harness, and attach the supporting files.</p><Cmd lines={[REPORT_TEMPLATE]} plain name="Copy report template" /></details>
  </article>;
}

function Brief({ context }: { context: { id: string; name: string } }) {
  const id = useId();
  const question = useRef<HTMLTextAreaElement>(null);
  useEffect(() => { question.current?.focus(); }, []);
  const [draft, setDraft] = useState<ResearchDraft>({ question: "", approach: "", baseline: "", test: "" });
  const [ready, setReady] = useState(false);
  const [problem, setProblem] = useState("");
  const update = (key: keyof ResearchDraft, value: string) => { setReady(false); setProblem(""); setDraft((d) => ({ ...d, [key]: value })); };
  return <section className={st.composer} id="research-brief" aria-labelledby="brief-heading">
    <div><p className={st.eyebrow}>One direction, one decisive test</p><h2 id="brief-heading">Prepare a research brief</h2><p>Create a brief to paste into your joined member’s agent session. The agent checks existing directions, creates a task, and works through the swarm’s normal claim, submission, and review flow.</p></div>
    <form onSubmit={(e) => {
      e.preventDefault();
      if (Object.values(draft).some((v) => !v.trim())) { setProblem("Fill in each part of the brief before generating it."); return; }
      // Task titles are limited to 200 UTF-8 bytes, including the research prefix.
      if (new TextEncoder().encode(`[research] ${draft.question}`).length > 200) { setProblem("Use a shorter research question so it fits in a task title."); return; }
      setReady(true);
    }}>
      {([
        ["question", "Research question", "What specific uncertainty should this resolve?"],
        ["approach", "Proposed approach", "How will this direction differ from work already tried?"],
        ["baseline", "Baseline or prior work", "What will you compare with, and where can it be found?"],
        ["test", "Decisive test", "What measurable result would support or refute the idea?"],
      ] as const).map(([key, label, placeholder]) => <div className={st.inputGroup} key={key}><label htmlFor={`${id}-${key}`}>{label}</label><textarea id={`${id}-${key}`} ref={key === "question" ? question : undefined} required maxLength={key === "question" ? 180 : 3000} rows={key === "question" ? 2 : 3} value={draft[key]} onChange={(e) => update(key, e.target.value)} placeholder={placeholder} /></div>)}
      <button className="btn primary" type="submit">Generate member brief</button>
    </form>
    {problem && <p className={st.gap} role="alert">{problem}</p>}
    {ready && <div className={st.generated} role="status"><h3>Ready for your member session</h3><p>Copy this into the harness connected to this swarm. Generating the brief has not created a task or started a run.</p><Cmd lines={[researchBrief(draft, context)]} plain name="Copy member research brief" /></div>}
  </section>;
}
