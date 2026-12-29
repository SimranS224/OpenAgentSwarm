import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { ResultReport } from "@/components/research/ReviewHandoff";
import { Cmd } from "@/components/Cmd";
import { IntentLink } from "@/components/IntentLink";
import { researchLeadBrief, researchLeads } from "@/lib/researchLeads";
import { researchRoles } from "@/lib/researchRoles";
import st from "@/components/research/ResearchWorkspace.module.css";

export const metadata: Metadata = { title: "Contribute to research", alternates: { canonical: "/research/contribute" } };

export default async function Contribute({ searchParams }: { searchParams: Promise<{ task?: string | string[]; role?: string | string[] }> }) {
  const query = await searchParams;
  const selected = typeof query.task === "string" ? researchLeads.find((t) => t.id === query.task) : undefined;
  if (query.task && !selected) notFound();
  const role = researchRoles.find(item => item.id === query.role);
  if (query.role !== undefined && (!selected || !role || !Object.hasOwn(role.work, selected.id))) notFound();
  const work = selected && role ? role.work[selected.id] : undefined;
  const issue = selected && role && work ? new URLSearchParams({
    title: `[Research] ${role.label} — ${selected.title}`,
    body: `Task: ${selected.id}\nRole: ${role.label}\nSource: ${selected.source.url}\n\nPlanned contribution\n${work}\n\nHow I will check it\n`,
  }) : undefined;
  return <div className="wrap"><section className={st.workspace} aria-labelledby="contribute-heading">
    <header className={st.hero}><div><p className={st.eyebrow}><IntentLink href="/research">Research</IntentLink> / Contribute</p>
      <h1 id="contribute-heading">{selected ? selected.title : "Contribute an analysis"}</h1>
      <p className={st.intro}>{selected ? selected.start : "Start with a question another contributor can check. Negative results and failed replications are welcome."}</p>
      {selected && !role && <><h2 style={{marginTop:24,fontSize:20}}>How would you like to help?</h2>
        <div className={st.sourceLinks} style={{marginTop:12}}>{researchRoles.filter(r=>Object.hasOwn(r.work,selected.id)).map(r=>
          <IntentLink className="btn" key={r.id} href={`/research/contribute?task=${selected.id}&role=${r.id}`}>{r.label} →</IntentLink>)}</div></>}
    </div></header>

    {role && work && issue && <section className={st.sourceCard}>
      <p className={st.eyebrow}>Your contribution</p><h2>{role.label}</h2><p>{work}</p>
      <div className={st.sourceLinks}>
        <a className={st.taskAction} href={`https://github.com/SimranS224/OpenAgentSwarm/issues/new?${issue}`}>Draft an issue on GitHub ↗</a>
        <IntentLink className={st.taskAction} href={`/research/contribute?task=${selected?.id}`}>Change role →</IntentLink>
      </div>
      <p>Check for overlapping work before posting. Opening a draft does not reserve the task. The full project brief follows.</p>
    </section>}
    {selected && <section className={st.sourceCard} aria-labelledby="selected-task"><span className={st.status} data-status={selected.status}>{selected.status}</span>
      <h2 id="selected-task">Task brief</h2><a className={st.source} href={selected.source.url}>{selected.source.label} ↗</a>
      <dl className={st.taskMeta}><div><dt>Skills</dt><dd>{selected.skills}</dd></div><div><dt>Compute</dt><dd>{selected.compute}</dd></div></dl>
      {selected.id==="shark-metadata" && <a className={st.taskAction} href="/research/research-kit.zip" download>Download snapshot, tests and replay scripts ↓</a>}
      <h3>Inputs</h3><p>{selected.inputs}</p><h3>Files to submit</h3><ul className={st.deliverables}>{selected.deliverables.map((item) => <li key={item}>{item}</li>)}</ul>
      <h3>Acceptance criteria</h3><p>{selected.draft.test}</p>
      <h3>Swarm fit: {selected.swarmFit.label}</h3><p>{selected.swarmFit.reason}</p><IntentLink className={st.taskAction} href={`/research/propose?task=${selected.id}`}>Review job design →</IntentLink>
      <ResultReport key={selected.id} task={selected.id} title={selected.title} source={selected.source.url} role={role?.label}/>
      <details className={st.disclosure}><summary>Copy the task brief</summary><Cmd lines={[role && work ? `## ${role.label}\n${work}\n\n${researchLeadBrief(selected)}` : researchLeadBrief(selected)]} plain name="Copy contribution brief" /></details>
    </section>}

    {selected ? <div className={st.sourceLinks}><IntentLink className={st.taskAction} href="/research">← All tasks</IntentLink>
      <IntentLink className={st.taskAction} href="/research/contribute">Submission guide →</IntentLink>
      <IntentLink className={st.taskAction} href="/research/contributors">Contribution credit →</IntentLink></div> : <>
    <section id="cli" className={st.sourceCard} aria-labelledby="cli-heading">
      <h2 id="cli-heading">Submit from the terminal</h2>
      <p>Preview a proposal, verifier or Harbor task locally, then request public review through GitHub.</p>
      <IntentLink className={st.taskAction} href="/research/cli">Download the CLI and see examples →</IntentLink>
    </section>
    <section className={st.field} aria-labelledby="submission-heading"><h2 id="submission-heading">How to submit</h2>
      <ol className={st.steps}>
        <li><strong>Coordinate.</strong> Check issues and pull requests for overlapping work. Name the task in an issue or draft PR before doing substantial work. In a live swarm, claim the matching task.</li>
        <li><strong>Pin the inputs.</strong> Record source URLs, accession or version identifiers, retrieval dates and checksums. Keep refreshed data separate from the original snapshot.</li>
        <li><strong>Run the comparison.</strong> State the baseline and acceptance criteria first. Save commands, environment versions, outputs and failed checks.</li>
        <li><strong>Report your result.</strong> Open the task brief, choose “Report a result” and link your evidence. Use the <a href="https://github.com/SimranS224/OpenAgentSwarm/issues">research fork’s issue queue</a>. Include code and files in a follow-up PR to that fork.</li>
        <li><strong>Get a review.</strong> Another contributor reruns the decisive check. Record discrepancies and revise the submission when needed.</li>
      </ol>
      <p className={st.notice}>A missing dataset is a blocker; a completed analysis with no support for a hypothesis can be a useful negative result.</p>
    </section>

    <section className={st.field} aria-labelledby="replay-heading"><h2 id="replay-heading">Try the existing audit</h2>
      <p className={st.intro}>Download the <a href="/research/research-kit.zip" download>research kit (ZIP)</a>. Extract it and open a terminal in the <code>open-swarm</code> folder. Use Python 3.9 or newer.</p>
      <Cmd lines={["python3 scripts/research/shark_audit.py --check", "python3 -m unittest discover -s scripts/research -p 'test_*.py'"]} name="Copy audit replay commands" />
      <p className={st.notice}>The offline replay should match the saved report, including two unresolved runs. All tests should pass. The kit includes public metadata, a verifier example and the standalone CLI.</p>
    </section>
    <section className={st.field} aria-labelledby="new-question-heading"><h2 id="new-question-heading">Propose a task</h2>
      <p className={st.intro}>Prepare a proposal and copy it into a GitHub issue. Include a source, question, available inputs, baseline, deliverables and a check someone else can reproduce.</p>
      <IntentLink className={st.taskAction} href="/research/propose">Check a job proposal →</IntentLink>
      <IntentLink className={st.taskAction} href="/research">Browse research tasks →</IntentLink>
    </section>
    <section className={st.field}><h2>Submit a verifier</h2><p className={st.intro}>Include implementation source, a digest, runtime limits, valid and invalid controls, and expected verdicts. Deterministic and model-assisted checkers are welcome.</p><IntentLink className={st.taskAction} href="/research/verifiers">Prepare a verifier submission →</IntentLink></section>
    </>}
  </section></div>;
}
