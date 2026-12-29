"use client";

import { useId, useState } from "react";
import { Cmd } from "@/components/Cmd";
import { type SwarmJob } from "@/lib/swarmFit";
import { taskFilesForExport, type HarborPackage } from "@/lib/taskPackage";
import { emptyTaskEvidence, evaluateTaskEvidence, lintResearchTask, readTaskEvidence, RESEARCH_RUBRIC, taskPackageDigest, type TaskCheck, type TaskReviewEvidence } from "@/lib/taskChecks";
import st from "./ResearchWorkspace.module.css";

/** Browser-local static lint and recorded evidence. Authenticated human approvals happen on the PR. */
export function TaskReviewChecks({ job, taskPackage }: { job: SwarmJob; taskPackage?: HarborPackage }) {
  const id = useId();
  const [result, setResult] = useState<{ digest: string; lint: TaskCheck[] }>();
  const [evidence, setEvidence] = useState<TaskReviewEvidence>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const run = async () => {
    setBusy(true); setError(""); setResult(undefined); setEvidence(undefined);
    try {
      const files = taskFilesForExport(job, taskPackage);
      setResult({ digest: await taskPackageDigest(files), lint: lintResearchTask(files) });
    } catch (e) { setError(e instanceof Error ? e.message : String(e)); }
    finally { setBusy(false); }
  };
  const download = (name: string, value: unknown) => {
    const url = URL.createObjectURL(new Blob([JSON.stringify(value, null, 2) + "\n"], { type: "application/json" }));
    const link = document.createElement("a"); link.href = url; link.download = name; document.body.append(link); link.click(); link.remove(); setTimeout(() => URL.revokeObjectURL(url), 1000);
  };
  const execution = result ? evaluateTaskEvidence(evidence ?? emptyTaskEvidence(result.digest), result.digest) : [];
  const table = (checks: TaskCheck[]) => <ul className={st.checkList}>{checks.map((c) => <li key={c.id}><div><strong>{c.label}</strong><span className={st.status} data-status={c.status}>{c.status === "not-run" ? "Not run" : c.status === "needs-review" ? "Needs review" : c.status === "pass" ? "Pass" : "Fail"}</span></div><p>{c.note}</p></li>)}</ul>;
  return <section className={st.submissionForm} aria-labelledby={`${id}-title`}>
    <h2 id={`${id}-title`}>Task review checks</h2>
    <p>Check task files, then collect execution evidence and independent reviews. These checks apply to the ZIP exported above; export it before running validation.</p>
    <button className="btn" type="button" disabled={busy} onClick={() => void run()}>{busy ? "Checking task…" : "Check task files"}</button>
    {error && <p role="alert">{error}</p>}
    {result && <>
      <p role="status">{result.lint.filter((c) => c.status === "fail").length} static findings · Human approval pending</p>
      <p className={st.digest}>Task revision: {result.digest}</p>
      <details className={st.disclosure} open><summary>Static file checks</summary>{table(result.lint)}</details>
      <div className={st.formField}><label htmlFor={`${id}-evidence`}>Execution evidence JSON (optional)</label><input id={`${id}-evidence`} type="file" accept=".json,application/json" onChange={async (e) => {
        const file = e.target.files?.[0]; e.target.value = ""; setError(""); setEvidence(undefined);
        if (!file) return;
        try { if (file.size > 1_000_000) throw new Error("Evidence must be smaller than 1 MB."); setEvidence(readTaskEvidence(JSON.parse(await file.text()))); }
        catch (err) { setError(err instanceof Error ? err.message : String(err)); }
      }} /></div>
      <details className={st.disclosure} open><summary>Recorded execution checks</summary>{table(execution)}</details>
      <p className={st.muted}>Uploaded results are claims, not authenticated approvals. This browser does not check artifact bytes or run code. The CLI checks artifact digests and recorded trial rewards; reviewers inspect the logs.</p>
      <div className={st.sourceLinks}>
        <button type="button" className="btn" onClick={() => download("evidence.json", emptyTaskEvidence(result.digest))}>Download evidence template</button>
        <button type="button" className="btn" onClick={() => download("task-checks.json", { task_sha256: result.digest, static_checks: result.lint, recorded_execution_checks: execution, artifact_digests_checked: false, human_approval: "pending" })}>Download task checks</button>
      </div>
      <details className={st.disclosure}><summary>Run validation on a review machine</summary>
        <p>Extract the <a href="/research/research-kit.zip" download>research kit</a>. From <code>open-swarm</code>, replace the example path with your extracted task folder. The commands install pinned dependencies, lint files and preview a validation plan. Only inspect trusted packages on an isolated review machine before opting into execution.</p>
        <Cmd lines={["npm ci --ignore-scripts", "npm run check-task -- path/to/task", "npm run validate-task -- path/to/task --out path/to/new-review"]} name="Copy task validation commands" />
        <p>Real-agent and adversarial trials also require an explicit agent/model selection. Classify adversarial outcomes from trajectories; recorded attempts are initially inconclusive. Regrade previous outputs when an existing verifier changes.</p>
      </details>
    </>}
    <details className={st.disclosure}><summary>Human review checklist</summary>
      <p>A domain reviewer and a different technical reviewer approve the current PR revision. An authorized maintainer signs off after both. Self-review, stale approvals and supplied JSON approval claims do not count.</p>
      <ul className={st.checkList}>{RESEARCH_RUBRIC.map((r) => <li key={r.id}><strong>{r.role === "domain" ? "Domain" : r.role === "technical" ? "Technical" : "Maintainer"}</strong><p>{r.question}</p></li>)}</ul>
    </details>
  </section>;
}
