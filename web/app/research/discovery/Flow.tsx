"use client";

import {useMemo,useState} from "react";
import {queue} from "@/lib/researchCredits";
import {compare,validate,type Policy} from "./simulation";
import {Replay} from "./Replay";
import s from "./Flow.module.css";

const options = [[5],[3,2],[2,1,1,1],[1,1,1,1,1]];
const fmt=(v:number)=>v.toFixed(1);
const data=(obj:unknown)=>"data:application/json;charset=utf-8,"+encodeURIComponent(JSON.stringify(obj,null,2));

export default function Flow(){
  const [policy,setPolicy]=useState<Policy>({pools:[5]});
  const [error,setError]=useState("");
  const [seed,setSeed]=useState(1);
  const [index,setIndex]=useState(0);
  const result=useMemo(()=>compare(policy,seed),[policy,seed]);
  const current=result.cases[index];
  const draft=new URLSearchParams({title:"PatientFlowBench · Queue policy",body:
    "Policy\n"+JSON.stringify(policy)+"\n\nRun\nnode verify.mjs policy.json "+seed+
    "\n\nWhy might this work?\n\nWhich groups waited longer?\n\nIndependent replay and limitations\n"});
  return <article className={s.page}>
    <nav><span>PatientFlowBench · Simulation</span><a href="/research/discovery">Queue forecast</a><a href="/research/benchmarks">AI benchmarks</a></nav>
    <h1>Can five clinicians shorten the longest waits?</h1>
    <p>Compare five separate lines with a shared queue for the same 840 simulated ER visits. Can you cut waits without leaving any group worse off?</p>
    <h2>Choose a queue layout</h2>
    <div className={s.layouts}>
      {options.map((pools,i)=><button key={i} aria-pressed={!policy.prefer && String(policy.pools)===String(pools)} onClick={()=>{setError("");setPolicy({pools})}}>
        <span className={s.diagram} aria-hidden>{pools.map((n,j)=><span key={j}>{"●".repeat(n)}</span>)}</span>
        {["One shared line","Two lines","Four lines","Five separate"][i]}
      </button>)}
    </div>
    <Replay policy={policy} seed={seed} scenario={index}/>
    <p>New arrivals join the shortest line per clinician, including visits in progress. Switch layouts to compare the same moment in each simulation.</p>
    <section aria-live="polite">
      <h2>Wait at the 95th percentile</h2>
      <p>95% of visits began within the time shown, in minutes. Choose a scenario to see who waited longer.</p>
      <div className={s.grid}><span>Scenario</span><span>Five lines</span><span>Your layout</span></div>
      {result.cases.map(({name,rows},i)=><button key={name} className={s.grid} aria-pressed={index===i} onClick={()=>setIndex(i)}>
        <span>{name}</span><span>{fmt(rows[0].before.p95)}</span><strong>{fmt(rows[0].after.p95)}</strong>
      </button>)}
      <p className={s.status}>{result.passes?"Passed all three scenarios on these seeds.":"This layout falls short on these seeds."} To pass, reduce the overall 95th percentile in every scenario without increasing it for any priority group.</p>
      <h2>{current.name}</h2>
      <p>{current.worse.length?"Longer waits at the 95th percentile for group "+current.worse.join(", ")+".":"No priority group had a higher 95th percentile."} All 840 visits completed in each run.</p>
      <table><thead><tr><th>Group</th><th>Visits</th><th>Five lines</th><th>Your layout</th></tr></thead>
        <tbody>{current.rows.map(({before,after},i)=><tr key={i}><th>{i||"All"}</th><td>{before.n}</td><td>{fmt(before.p95)}</td><td>{fmt(after.p95)} {after.p95>before.p95?"↑":after.p95<before.p95?"↓":"–"}</td></tr>)}</tbody>
      </table>
      <p>Median wait across all visits went from {fmt(current.rows[0].before.median)} to {fmt(current.rows[0].after.median)} minutes.</p>
    </section>
    <h2>Test your own layout</h2>
    <p>Download the policy and edit the JSON. The numbers in <code>pools</code> must add up to five. To break ties by priority group, add <code>prefer</code> with five line numbers, starting at 1. Otherwise the first tied line wins.</p>
    <pre>{JSON.stringify(policy)}</pre>
    <div className={s.actions}>
      <a href={data(policy)} download="policy.json">Download policy</a>
      <label>Load policy<input type="file" accept=".json" onChange={async e=>{
        const file=e.target.files?.[0];
        e.target.value="";
        if(!file)return;
        try{
          if(file.size>4096)throw Error("Choose a policy under 4 KB.");
          setPolicy(validate(JSON.parse(await file.text())));
          setError("");
        }catch(err){setError((err as Error).message)}
      }}/></label>
      <button onClick={()=>setSeed(seed===1?101:1)}>Use seeds {seed===1?"101–112":"1–12"}</button>
    </div>
    {error&&<p role="alert">Policy unchanged. {error}</p>}
    <p>Running seeds {seed}–{seed+11}. Try both sets before sharing. Scores use unrounded times. Use Node.js 20+ to reproduce locally. A failed policy returns exit code 1. Invalid files return 2.</p>
    <pre>node verify.mjs policy.json {seed}</pre>
    <div className={s.actions}>
      <a href="/research/flow/verify.mjs" download>Download verifier</a>
      <a href={data(result)} download="report.json">Save report</a>
      <a href={queue+"/new?"+draft}>Draft a result on GitHub ↗</a>
    </div>
    <h2>What the simulation assumes</h2>
    <p>We use arrival times rounded to seconds and priority labels from the three-day <a href="https://github.com/ER-Visualizer/Visualizer/blob/7aa0f88b91dce04b3811e4fe8d6cfa5004579c77/backend/app/patient_csv/sample_ED_input_3days.csv">visualizER sample</a> (<a href="/research/flow/LICENSE.txt">MIT license</a>). Waits are simulated. This single-stage model has no imaging, admissions or shift changes.</p>
    <p>Five identical clinicians work continuously. Each line serves group 1 first through group 5 last, then breaks ties by arrival. Visits run to completion. Each visit gets the same random duration in both layouts, uniformly drawn from 10 to 34 minutes before stress adjustments.</p>
    <p>Each scenario pools 12 runs. Faster arrivals compress the entire timeline by 20%. Longer visits multiply durations by 1.2. Sustained overload can produce waits of many hours. These tests reuse the same arrivals and cannot establish clinical benefit.</p>
  </article>;
}
