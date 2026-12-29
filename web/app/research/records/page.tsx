import type { Metadata } from "next";
import { Cmd } from "@/components/Cmd";
import { IntentLink } from "@/components/IntentLink";
import brief from "@/data/research/consensus/brief.json";
import replay from "@/data/research/consensus/result.json";
import audit from "@/data/research/shark-olfaction/report.json";
import st from "@/components/research/ResearchWorkspace.module.css";

export const metadata: Metadata = { title: "Research records" };

export default function Records() {
  return <div className={st.workspace}>
    <h1>Research records</h1>
    <section className={st.field} aria-labelledby="consensus-heading">
      <p className={st.eyebrow}>Paper to hypothesis · BioModels pilot</p>
      <h2 id="consensus-heading">Do reviewers agree because they see the same file first?</h2>
      <p className={st.intro}>One model picked the first file in {replay.first_slot} of {replay.calls} calls. We paired six prompt styles on the same six figures, then shifted the second voter’s menu by one position using the recorded calls.</p>
      <div className={st.tableScroll}><table className={st.evidenceTable}>
        <caption>Pairs that chose the same file, graded against the saved results</caption>
        <thead><tr><th scope="col">Menu order</th><th scope="col">Both right</th><th scope="col">Both wrong, same file</th><th scope="col">Disagree</th></tr></thead>
        <tbody>{Object.entries(replay.totals).map(([arm, r]) => <tr key={arm}><th scope="row">{arm === "shared" ? "Same" : "Rotated"}</th><td>{r.correct}</td><td>{r.wrong}</td><td>{r.pairs - r.correct - r.wrong}</td></tr>)}</tbody>
      </table></div>
      <p className={st.notice}>Rotation removed almost all agreement, including most correct decisions. These pairs reuse calls. Two figures had no correct file.</p>
      <div className={st.disclosure}><h3>Trace the reasoning and test another explanation</h3>
        {brief.premises.map(p => <p key={p.url}><a href={p.url}>{p.title} ↗</a> · {p.observation} {p.transfer}</p>)}
        <p>{brief.deduction}</p><h3>Next experiment</h3><p>{brief.next_test}</p>
        <p>From the extracted research kit, generate a source-linked brief for your agent.</p>
        <Cmd lines={["python3 scripts/research/consensus.py > agent-brief.json"]} name="Copy agent brief command" />
        <div className={st.sourceLinks}><a href="/research/research-kit.zip" download>Download research kit ↓</a><IntentLink href="/research/benchmarks#tasks">Try both discovery tracks →</IntentLink><a href={brief.source}>Recorded choices ↗</a></div>
      </div>
    </section>

    <section className={st.field} aria-labelledby="audit-heading">
      <p className={st.eyebrow}>Latest recorded check</p>
      <h2 id="audit-heading">Shark RNA-seq metadata</h2>
      <p className={st.intro}>{audit.resolved} of {audit.requested} cited runs resolved through ENA on {audit.retrieved_at.slice(0, 10)}: {audit.tissue_counts["olfactory annotation"]} olfactory annotations, {audit.tissue_counts["other tissue annotation"]} other tissue annotations, {audit.tissue_counts["not reported"]} without a tissue field.</p>
      <p className={st.notice}>This checks metadata availability, not the receptor hypothesis. The source already discusses tissue reassignment from marker expression.</p>
      <div className={st.sourceLinks} style={{ marginTop: 16 }}><a href="/research/research-kit.zip" download>Download research kit ↓</a><a href={audit.source}>Conjecture #22 ↗</a><a href="/research/evidence?file=report" download="shark-metadata-report.json">Report JSON</a><a href="/research/evidence?file=provenance" download="shark-metadata-provenance.json">Source URLs and hashes</a></div>
      <div className={st.disclosure}><h3>Run records and retrieval gaps</h3>
        <div className={st.tableScroll}><table className={st.evidenceTable}>
          <caption>Literal tissue annotations in the saved ENA records</caption>
          <thead><tr><th scope="col">Run</th><th scope="col">Species</th><th scope="col">Tissue field</th></tr></thead>
          <tbody>{audit.rows.map((r) => <tr key={r.run_accession}><th scope="row"><a href={`https://www.ebi.ac.uk/ena/browser/view/${r.run_accession}`}>{r.run_accession}</a></th><td>{r.scientific_name}</td><td>{r.tissues.map((t) => t.value).join("; ") || "Not reported"}</td></tr>)}</tbody>
        </table></div>
        <h3>Unresolved by ENA</h3><p>{audit.errors.map((e) => e.run_accession).join(", ")}. Both have public NCBI experiment records. Reconciling them is the first open task.</p>
        <div className={st.sourceLinks}><a href="https://www.ncbi.nlm.nih.gov/sra/SRX28531678%5Baccn%5D">SRR33286451 at NCBI ↗</a><a href="https://www.ncbi.nlm.nih.gov/sra/SRX28531664%5Baccn%5D">SRR33286464 at NCBI ↗</a></div>
        <p>Runs and BioSample records are not independent animals. Archive labels alone do not establish tissue identity.</p>
      </div>
      <div className={st.disclosure}><h3>Replay the check</h3>
        <p>Extract the research kit and run this from <code>open-swarm</code> with Python 3.9 or newer. A matching replay includes two unresolved records. No network connection is needed.</p>
        <Cmd lines={["python3 scripts/research/shark_audit.py --check"]} name="Copy metadata audit command" />
      </div>
    </section>

    <div className={st.disclosure}><h3>Methods and earlier work</h3>
      <p>The BioModels studies used pinned inputs, conventional baselines, full-trace comparisons and artifact retrieval through OpenAgentSwarm. Their review handoffs were scripted roles operated by one team.</p>
      <div className={st.sourceLinks}>
        <a href="https://github.com/earakely-scale/OpenAgentSwarm/pull/20">Submission retrieval ↗</a>
        <a href="https://github.com/SimranS224/swarmbench/blob/main/research/reviews/README.md">Review records ↗</a>
        <a href="https://github.com/SimranS224/swarmbench/blob/main/findings/coverage.json">Reference-coverage study ↗</a>
      </div>
    </div>
  </div>;
}
