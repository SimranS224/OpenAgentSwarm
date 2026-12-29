"use client";

import { useState } from "react";
import { Cmd } from "@/components/Cmd";
import { IntentLink } from "@/components/IntentLink";
import st from "@/components/research/ResearchWorkspace.module.css";

const examples = [
  { label: "Proposal", args: "proposal swarm-job-proposal.json", help: <>Download the completed JSON from <IntentLink href="/research/propose">Propose</IntentLink>. The CLI checks the plan and recalculates swarm fit.</> },
  { label: "Verifier", args: "verifier manifest.json", help: <>Use the filename of your <IntentLink href="/research/verifiers">verifier manifest</IntentLink>. The preview includes the full manifest and public controls. It checks their format without running the verifier.</> },
  { label: "Harbor task", args: "task ./task --source https://github.com/OWNER/REPO/tree/COMMIT/task", help: <>Extract the package first. Point to the folder containing task.toml and swarm.json. Replace OWNER, REPO, COMMIT and the path with your public GitHub location and full 40-character commit ID. The CLI lints local files and includes their digest. Reviewers check the linked source separately.</> },
];

export function SubmissionExample() {
  const [selected, select] = useState(examples[0]);
  return <section>
    <h2>2. Preview offline</h2>
    <div role="group" aria-label="Submission type" className={st.sourceLinks}>{examples.map(item =>
      <button type="button" key={item.label} aria-pressed={item === selected} className={item === selected ? "btn primary" : "btn"} onClick={() => select(item)}>{item.label}</button>)}</div>
    <div aria-live="polite"><p>{selected.help}</p>
      <Cmd key={selected.label} lines={["node swarm-submit.mjs " + selected.args]} name="Copy offline preview" /></div>
    <p>Previewing sends nothing. The CLI never uploads a directory or starts agents.</p>
  </section>;
}
