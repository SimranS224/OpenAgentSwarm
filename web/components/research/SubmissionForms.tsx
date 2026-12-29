"use client";

import { useId, useRef, useState } from "react";
import { ReviewHandoff } from "./ReviewHandoff";
import { Cmd } from "@/components/Cmd";
import { researchLeads } from "@/lib/researchLeads";
import { reviewSwarmJob, type SwarmJob } from "@/lib/swarmFit";
import { scoreVerifier, validateVerifier, type VerifierPrediction, type VerifierSubmission } from "@/lib/verifiers";
import { exportHarbor, importHarbor, proposalDocument, readProposal, TASK_LIMITS, type HarborPackage } from "@/lib/taskPackage";
import example from "@/data/research/verifiers/record-check.json";
import st from "./ResearchWorkspace.module.css";
import { TaskReviewChecks } from "./TaskReviewChecks";

const emptyJob: SwarmJob = {
  title: "", question: "", source: "", value: "", inputs: "unknown", mode: "unknown", units: "", combine: "", baseline: "", verifier: "", controls: "", resourceBudget: "",
  measures: "Compare accepted outputs, errors, wall time, total compute/model cost and human review time under matched budgets.", maxWorkers: 0, maxMinutes: 0,
};

function download(name: string, value: unknown) {
  downloadBlob(name, new Blob([JSON.stringify(value, null, 2) + "\n"], { type: "application/json" }));
}

function downloadBlob(name: string, blob: Blob) {
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url; link.download = name; document.body.append(link); link.click(); link.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

/** Prepare a proposal for human review; the page does not allocate workers. */
export function JobProposal({ task }: { task?: string }) {
  const id = useId();
  const lead = researchLeads.find((l) => l.id === task);
  const [job, setJob] = useState<SwarmJob>(() => lead ? {
    ...emptyJob, title: lead.title, question: lead.draft.question, source: lead.source.url,
    inputs: lead.swarmFit.inputs, mode: lead.swarmFit.mode, units: lead.swarmFit.units, combine: lead.swarmFit.combine,
    baseline: lead.draft.baseline, verifier: lead.draft.test,
  } : emptyJob);
  const [review, setReview] = useState<ReturnType<typeof reviewSwarmJob>>();
  const [taskPackage, setTaskPackage] = useState<HarborPackage>();
  const [importError, setImportError] = useState("");
  const [importNotice, setImportNotice] = useState("");
  const [exportError, setExportError] = useState("");
  const [importing, setImporting] = useState(false);
  const [taskVersion, setTaskVersion] = useState(0);
  const importVersion = useRef(0);
  const loadTask = async (files: FileList | null, format: "harbor" | "proposal") => {
    if (!files?.length) return;
    const version = ++importVersion.current;
    setImportError(""); setImportNotice(""); setExportError(""); setReview(undefined); setImporting(true);
    try {
      const selected = Array.from(files);
      if (selected.length > TASK_LIMITS.files || selected.reduce((n, f) => n + f.size, 0) > TASK_LIMITS.bytes) throw new Error("Choose a task folder with at most 512 files and 20 MB. Reference larger datasets separately.");
      if (format === "proposal") {
        if (selected.length !== 1 || selected[0].size > 1_000_000) throw new Error("Choose one proposal JSON smaller than 1 MB.");
        const proposal = readProposal(JSON.parse(await selected[0].text()));
        if (version !== importVersion.current) return;
        setJob(proposal); setTaskPackage(undefined); setTaskVersion((v) => v + 1); setImportNotice("Proposal imported as unreviewed. Standalone JSON does not include runtime files.");
      } else {
        const entries = await Promise.all(selected.map(async (f) => ({ path: f.webkitRelativePath || f.name, bytes: new Uint8Array(await f.arrayBuffer()) })));
        const imported = importHarbor(entries, selected[0].webkitRelativePath.split("/")[0] || "imported-task");
        if (version !== importVersion.current) return;
        setTaskPackage(imported); setJob({ ...emptyJob, ...imported.proposal }); setTaskVersion((v) => v + 1);
      }
    } catch (error) { if (version === importVersion.current) setImportError(error instanceof Error ? error.message : String(error)); }
    finally { if (version === importVersion.current) setImporting(false); }
  };
  const update = <K extends keyof SwarmJob>(key: K, value: SwarmJob[K]) => { setReview(undefined); setExportError(""); setTaskVersion((v) => v + 1); setJob((j) => ({ ...j, [key]: value })); };
  const downloadTask = () => {
    setExportError("");
    try { downloadBlob("harbor-task.zip", new Blob([exportHarbor(job, taskPackage).slice().buffer as ArrayBuffer], { type: "application/zip" })); }
    catch (error) { setExportError(error instanceof Error ? error.message : String(error)); }
  };
  return <>
    <details className={st.disclosure}>
      <summary>Import a Harbor folder or proposal JSON</summary>
    <section className={st.submissionForm} aria-labelledby={`${id}-files`}>
      <h2 id={`${id}-files`}>Task files</h2>
      <p>Import a single-step Linux <a href="https://docs.harborframework.com/tasks/overview">Harbor task</a>. The swarm plan lives in <code>swarm.json</code>.</p>
      <div className={st.formField}><label htmlFor={`${id}-folder`}>Import Harbor task folder</label><input id={`${id}-folder`} type="file" {...{ webkitdirectory: "" }} disabled={importing} onChange={(e) => { void loadTask(e.target.files, "harbor"); e.target.value = ""; }} /></div>
      <div className={st.formField}><label htmlFor={`${id}-proposal`}>Import proposal JSON</label><input id={`${id}-proposal`} type="file" accept=".json,application/json" disabled={importing} onChange={(e) => { void loadTask(e.target.files, "proposal"); e.target.value = ""; }} /></div>
      <p className={st.muted}>Files stay in this browser. Limit: 512 files / 20 MB; use references for large datasets. Extract ZIPs before importing. No code is run.</p>
      {importing && <p role="status">Reading task files…</p>}
      {importNotice && <p role="status">{importNotice}</p>}
      {importError && <p role="alert">Import failed: {importError} The current form is unchanged.</p>}
      {taskPackage && <div className={st.review}>
        <h3>Imported {taskPackage.name}</h3><p>{taskPackage.files.length} files · Harbor schema {taskPackage.schema}</p>
        {taskPackage.warnings.map((warning) => <p key={warning}>{warning}</p>)}
        <details className={st.disclosure}><summary>Included files</summary><ul>{taskPackage.files.map((f) => <li key={f.path}><code>{f.path}</code> ({f.bytes.byteLength} bytes)</li>)}</ul></details>
        <button className="btn" type="button" onClick={() => { setTaskPackage(undefined); setJob(emptyJob); setTaskVersion((v) => v + 1); setReview(undefined); setImportError(""); setExportError(""); setImportNotice(""); }}>Start a new task</button>
      </div>}
      <details className={st.disclosure}><summary>Task format and downloads</summary>
        <pre className={st.packageTree}>{"task/\n  instruction.md\n  task.toml\n  environment/Dockerfile\n  tests/test.sh\n  solution/solve.sh\n  swarm.json"}</pre>
        <p><code>instruction.md</code> describes the work; <code>task.toml</code> configures Harbor. <code>environment/</code> defines the sandbox, <code>tests/</code> checks outputs, and <code>solution/</code> holds the reference solution. <code>swarm.json</code> adds decomposition, baseline, controls and pilot caps.</p>
        <p>Imported runtime files are kept byte-for-byte; editing the form updates only <code>swarm.json</code>. Caps here are a proposed pilot budget and do not override Harbor runtime settings.</p>
        <p><a href="/research/swarm-job.schema.json" download>Download the proposal JSON Schema</a>. Standalone proposal JSON carries the plan; the ZIP also carries runtime files.</p>
      </details>
    </section></details>

    <form className={st.submissionForm} onSubmit={(e) => { e.preventDefault(); setReview(reviewSwarmJob(job)); }}>
      <h2>Question</h2>
      {([["title", "Job title"], ["question", "Research question"], ["source", "Source URL"], ["value", "Why is this worth doing?"]] as const).map(([key, label]) =>
        <div className={st.formField} key={key}><label htmlFor={`${id}-${key}`}>{label}</label>{key === "question" ? <textarea id={`${id}-${key}`} required rows={3} maxLength={TASK_LIMITS.text} value={job[key]} onChange={(e) => update(key, e.target.value)} /> : <input id={`${id}-${key}`} required={key !== "value"} maxLength={key === "source" ? 2000 : 1000} type={key === "source" ? "url" : "text"} value={job[key]} onChange={(e) => update(key, e.target.value)} />}</div>)}
      <h2>Work plan</h2>
      <div className={st.taskMeta}>
        <div className={st.formField}><label htmlFor={`${id}-inputs`}>Inputs</label><select id={`${id}-inputs`} value={job.inputs} onChange={(e) => update("inputs", e.target.value as SwarmJob["inputs"])}><option value="unknown">Not confirmed</option><option value="ready">Available and pinned</option><option value="blocked">Missing or inaccessible</option></select></div>
        <div className={st.formField}><label htmlFor={`${id}-mode`}>Work structure</label><select id={`${id}-mode`} value={job.mode} onChange={(e) => update("mode", e.target.value as SwarmJob["mode"])}><option value="unknown">Not specified</option><option value="parallel">Independent parallel units</option><option value="independent-review">Worker and independent reviewer</option><option value="sequential">Mostly sequential work</option></select></div>
      </div>
      <div className={st.planFields}>{([
        ["units", "Separate work units"], ["combine", "How are outputs combined?"], ["baseline", "Conventional or single-worker baseline"],
        ["verifier", "How will results be checked?"], ["controls", "Valid and invalid controls"], ["resourceBudget", "Compute/model budget"], ["measures", "How will the pilot be compared?"],
      ] as const).map(([key, label]) => <div className={st.formField} key={key}><label htmlFor={`${id}-${key}`}>{label}</label><textarea id={`${id}-${key}`} rows={3} maxLength={8000} value={job[key]} onChange={(e) => update(key, e.target.value)} /></div>)}
      </div>
      <h2>Worker and time limits</h2>
      <div className={st.taskMeta}><div className={st.formField}><label htmlFor={`${id}-workers`}>Maximum workers</label><input id={`${id}-workers`} type="number" min={1} max={64} value={job.maxWorkers || ""} onChange={(e) => update("maxWorkers", Number(e.target.value))} /></div><div className={st.formField}><label htmlFor={`${id}-minutes`}>Maximum wall time (minutes)</label><input id={`${id}-minutes`} type="number" min={1} max={1440} value={job.maxMinutes || ""} onChange={(e) => update("maxMinutes", Number(e.target.value))} /></div></div>
      <div className={st.sourceLinks}>
        <button type="submit" className="btn primary">Check proposal</button>
      <button className="btn" type="button" disabled={importing} onClick={downloadTask}>{taskPackage ? "Download Harbor task + swarm plan" : "Download Harbor starter"}</button>
      <button className="btn" type="button" disabled={importing} onClick={() => download("swarm-job-proposal.json", proposalDocument(job))}>Save draft JSON</button>
      </div>
      {exportError && <p role="alert">Export failed · {exportError}</p>}
      {!taskPackage && <p className={st.muted}>Harbor starters include unfinished test and solution files. Complete them before evaluation.</p>}
    </form>
    {review && <section className={st.review} aria-labelledby="fit-result"><h2 id="fit-result">{review.status}</h2>
      <p>{review.next}</p>{review.missing.length > 0 && <p>Still needed: {review.missing.join(", ")}.</p>}
      <p>Swarm benefit: {review.benefit.toLowerCase()}. This checks the plan’s completeness, not scientific merit or permission to run.</p>
      <button className="btn" type="button" onClick={() => download("swarm-job-proposal.json", proposalDocument(job))}>Download proposal</button>
      {review.missing.length ? <p>Complete the missing fields before requesting review. You can still save your draft.</p> : <>
        <ReviewHandoff title="[Research proposal]" body={"Unreviewed proposal\n\n    "+JSON.stringify(proposalDocument(job),null,2).replaceAll("\n","\n    ")}/>
        <p>Or download your proposal and <a href="/research/cli">send it with the CLI</a>.</p>
      </>}
    </section>}
    <TaskReviewChecks key={taskVersion} job={job} taskPackage={taskPackage} />
  </>;
}

/** Validate and package verifier submissions. Source commands remain text, never executable input. */
export function VerifierSubmissionForm() {
  const id = useId();
  const [manifest, setManifest] = useState("");
  const [predictions, setPredictions] = useState("");
  const [error, setError] = useState<string[]>([]);
  const [packet, setPacket] = useState<{ submission: VerifierSubmission; verdicts?: VerifierPrediction[]; public_controls?: ReturnType<typeof scoreVerifier>; review_status: "unreviewed" }>();
  const fileVersion = useRef(0);
  const change = () => { fileVersion.current++; setError([]); setPacket(undefined); };
  const loadFile = async (file?: File) => {
    change();
    if (!file) return;
    if (file.size > 1_000_000) { setError(["Submission must be smaller than 1 MB."]); return; }
    const version = fileVersion.current;
    try {
      const text = await file.text();
      if (version !== fileVersion.current) return;
      change(); setManifest(text); setPredictions("");
    } catch { if (version === fileVersion.current) setError(["The selected file could not be read."]); }
  };
  return <>
    <div className={st.sourceLinks}><button type="button" className="btn" onClick={() => { change(); setPredictions(""); setManifest(JSON.stringify(example, null, 2)); }}>Load reference example</button></div>
    <form className={st.submissionForm} onSubmit={(e) => {
      e.preventDefault(); setError([]); setPacket(undefined);
      try {
        if (new TextEncoder().encode(manifest).length > 1_000_000 || new TextEncoder().encode(predictions).length > 1_000_000) throw new Error("Each JSON document must be smaller than 1 MB.");
        const checked = validateVerifier(JSON.parse(manifest));
        if (!checked.ok) { setError(checked.errors); return; }
        const hasPredictions = predictions.trim().length > 0;
        const supplied = hasPredictions ? JSON.parse(predictions) : undefined;
        const score = hasPredictions ? scoreVerifier(checked.data, supplied) : undefined;
        const verdicts = score ? (supplied as VerifierPrediction[]).map((r) => ({ id: r.id, verdict: r.verdict })) : undefined;
        setPacket({ submission: checked.data, ...(score ? { public_controls: score, verdicts } : {}), review_status: "unreviewed" });
      } catch (err) { setError([err instanceof Error ? err.message : String(err)]); }
    }}>
      <div className={st.formField}><label htmlFor={`${id}-file`}>Upload verifier manifest</label><input id={`${id}-file`} type="file" accept="application/json,.json" onChange={(e) => { void loadFile(e.target.files?.[0]); e.target.value=""; }} /></div>
      <div className={st.formField}><label htmlFor={`${id}-manifest`}>Verifier manifest JSON</label><textarea id={`${id}-manifest`} required className={st.jsonEditor} rows={16} maxLength={1_000_000} value={manifest} onChange={(e) => { change(); setManifest(e.target.value); }} spellCheck={false} /></div>
      <div className={st.formField}><label htmlFor={`${id}-verdicts`}>Verdicts JSON (optional)</label><textarea id={`${id}-verdicts`} className={st.jsonEditor} rows={5} maxLength={1_000_000} value={predictions} onChange={(e) => { change(); setPredictions(e.target.value); }} placeholder={'[{"id":"control-id","verdict":"accept"}]'} spellCheck={false} /></div>
      <button type="submit" className="btn primary">Check verifier submission</button>
    </form>
    {error.length > 0 && <div className={st.review} role="alert"><h2>Fix the submission</h2><ul>{error.map((item, i) => <li key={i}>{item}</li>)}</ul></div>}
    {packet && <section className={st.review} aria-labelledby="verifier-result"><h2 id="verifier-result">Metadata valid · unreviewed</h2>
      <p>The implementation has not been executed and its source digest has not been checked in this browser.</p>
      {packet.public_controls && <><h3>Public control score</h3><dl className={st.taskMeta}>
        <div><dt>Expected verdicts matched</dt><dd>{packet.public_controls.matched_expected}/{packet.public_controls.fixtures}</dd></div>
        <div><dt>False accepts / invalid controls</dt><dd>{packet.public_controls.false_accepts}/{packet.public_controls.negative_controls}</dd></div>
        <div><dt>False rejects / valid controls</dt><dd>{packet.public_controls.false_rejects}/{packet.public_controls.positive_controls}</dd></div>
        <div><dt>Abstentions</dt><dd>{packet.public_controls.abstentions}</dd></div>
        <div><dt>Complete paired groups</dt><dd>{packet.public_controls.complete_control_groups}/{packet.public_controls.paired_control_groups}</dd></div>
      </dl><p>These labels are public and supplied with the submission. This is a contract check, not an independent evaluation.</p></>}
      <div className={st.sourceLinks}><button className="btn" type="button" onClick={() => download(`${packet.submission.id}.json`, packet.submission)}>Download verifier manifest</button>
      {packet.verdicts && <button className="btn" type="button" onClick={() => download(`${packet.submission.id}-verdicts.json`, packet.verdicts)}>Download verdicts</button>}
      <button className="btn" type="button" onClick={() => download(`${packet.submission.id}-review.json`, { review_status: packet.review_status, source_digest_checked: false, public_controls: packet.public_controls ?? null })}>Download check report</button></div>
      <ReviewHandoff title="[Research verifier]" body={"Unreviewed verifier manifest\n\n    "+JSON.stringify(packet,null,2).replaceAll("\n","\n    ")}/>
      <p>Add the manifest, source, dependencies and replay instructions under <code>verifiers/{packet.submission.id}/</code> in a PR. Implementation paths in contributed manifests are relative to the repository root. A reviewer checks the code and controls before running it.</p>
    </section>}
    <details className={st.disclosure}><summary>Run the included reference locally</summary>
      <p>Extract the <a href="/research/research-kit.zip" download>research kit</a>. From <code>open-swarm</code>, use Python 3.9+ and Node.js 20.9+. The first command installs pinned dependencies. Expect five matching public controls.</p>
      <Cmd lines={["npm ci --ignore-scripts", "python3 scripts/research/reference_verifier.py data/research/verifiers/record-check.json verdicts.json", "npm run check-verifier -- data/research/verifiers/record-check.json --check-source --results verdicts.json"]} name="Copy reference verifier commands" />
    </details>
  </>;
}
