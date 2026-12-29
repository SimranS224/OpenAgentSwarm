"use client";

import { useState } from "react";
import history from "@/data/research/discovery/rediscovery.json";
import open from "@/data/research/discovery/discovery.json";
import results from "@/data/research/discovery/results.json";
import { Cmd } from "@/components/Cmd";
import s from "./Discovery.module.css";

const pct = (a: number, b: number) => (100*a/b).toFixed(1) + "%";
function Evidence() {
  const [solvable, setSolvable] = useState(false);
  return <div className={s.field}>
    <h3>Unanimity on identical menus</h3>
    <label><input type="checkbox" checked={solvable} onChange={e=>setSolvable(e.target.checked)} /> Only figures with a passing file</label>
    <div className={s.tableScroll}><table className={s.evidenceTable}>
      <caption>All prompt combinations for each recorded menu</caption>
      <thead><tr><th>Votes</th><th>Approved</th><th>Coverage</th><th>Wrong among approvals</th></tr></thead>
      <tbody>{results.map(row=>{
        const excluded = solvable ? [row.cases["79"],row.cases["720"]] : [];
        const count = (key:"wrong"|"total"|"approved") => row[key]-excluded.reduce((sum,item)=>sum+item[key],0);
        return <tr key={row.k}><th scope="row">{row.k}</th><td data-label="Approved">{count("approved")} / {count("total")}</td><td data-label="Coverage">{pct(count("approved"),count("total"))}</td><td data-label="Wrong among approvals">{count("wrong")} · {pct(count("wrong"),count("approved"))}</td></tr>;
      })}</tbody>
    </table></div>
    <p>Only figures 793 and 839 had dissenting votes. On 793 the dissenting vote was correct. On 839 it was wrong. The apparent trend comes from those two calls. Each row reuses the same six figures and one model. A three-file figure contributes six orderings, a two-file figure contributes two.</p>
    <h3 style={{marginTop:20}}>One figure changes the direction</h3>
    <p>Removing figure 839 reverses the difference from +1.86 to −2.30 percentage points. The trend is too fragile to recommend a voting rule.</p>
    <p className={s.notice}>Next test · Randomize position and labels separately on unseen figures. Compare independent models against a single model at equal cost and coverage. Allow rejection of every file.</p>
  </div>;
}

export const tasks = [history,open];

export default function Lab({index}:{index:number}) {
  const packet = tasks[index];
  const track = packet.track.toLowerCase();
  return <section id={track+"-key"} className={s.field}>
    <h3>{index===0?"Paper forecast":"Reviewer agreement"}</h3>
    <p>{packet.task}</p>
    <ul className={s.list}>{packet.premises.map(p=><li key={p.id}>
      <a href={p.url}>{p.id} · {p.title} ↗</a>
      <p>{p.claim}</p>
    </li>)}</ul>
    <Cmd lines={["python3 scripts/research/discovery.py "+track+" answer.json"]} name="Copy grading command"/>
    {index===1 ? <Evidence/> : <div className={s.finding}>
      <h3>Lower variance and slightly lower mean accuracy</h3>
      <p>The later study reported a threefold reduction in mean accuracy variance and a small performance loss. The grader checks each direction separately.</p>
      <a href="https://proceedings.mlr.press/v306/nowak26a.html">Nowak et al. · ICML 2026 ↗</a>
    </div>}
    <p>DeepSeek R1 Qwen3 8B {index===1?"predicted a lower error share. The replay went in the opposite direction.":"predicted both directions correctly. Training data could contain later work."} We retried once with a fixed format. The explanation was incomplete and remains unreviewed.</p>
  </section>;
}
