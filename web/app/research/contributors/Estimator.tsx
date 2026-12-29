"use client";

import { useState } from "react";
import { categories, categoryFor, progress, queue } from "@/lib/researchCredits";
import st from "@/components/research/ResearchWorkspace.module.css";

export function Estimator() {
  const [category, choose] = useState("task");
  const [team, setTeam] = useState("1");
  const count = Number(team);
  const valid = Number.isInteger(count) && count >= 1 && count <= 100;
  const item = categoryFor(category);
  const share = valid ? progress([{ category, count }]).earned : 0;
  const issue = new URLSearchParams({title: "[Credit request] " + item.label, body:
    `Contribution: ${item.label}\nTeam size: ${count}\nArtifact (PR or review URL): \nEvidence of acceptance or impact: \nContributors and individual roles: \nRelated awards or conflicts: \nOptional DOI: \n\nPlease confirm the split and public attribution with each contributor before recording credit.`});
  return <section className={st.sourceCard} id="estimate">
    <h2>Estimate your share</h2>
    <div className={st.submissionForm}>
      <label className={st.formField}>Contribution
        <select value={category} onChange={e => choose(e.target.value)}>{categories.map(c => <option key={c.id} value={c.id}>{c.label}</option>)}</select>
      </label>
      <label className={st.formField}>People sharing this work
        <input type="number" min="1" max="100" step="1" value={team} onChange={e => setTeam(e.target.value)} />
      </label>
      <div className={st.creditResult} aria-live="polite">
        {valid ? <><strong>{Number(share.toFixed(4))}</strong> {share===1 ? "credit" : "credits"} per person
          <progress aria-label="Share of one credit" value={share} max={1} />
          <span>{item.units / 4} ÷ {count} · {item.role}</span></> : "Enter a whole number from 1 to 100."}
      </div>
      {valid && <a className="btn primary" href={queue + "/new?" + issue}>Draft a credit request ↗</a>}
    </div>
    <p>Estimates stay local. Add evidence and names with permission in the GitHub draft. Only a reviewed decision changes the ledger.</p>
  </section>;
}
