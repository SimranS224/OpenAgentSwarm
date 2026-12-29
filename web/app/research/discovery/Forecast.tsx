"use client";

import {useEffect,useState} from "react";
import {queue} from "@/lib/researchCredits";
import report from "./scores.json";
import {SiteChart} from "./SiteChart";
import {Visualizer} from "./Visualizer";
import s from "./Flow.module.css";

const {mae,vsBlend,vsRecent,vsFixed,sites}=report;
const models=[
  ["blend","Original",vsBlend,"Average the current count with last week’s count at the target hour."],
  ["recentBlend","Recent average",vsRecent,"Average the current count with the usual count at the target hour over the past week."],
  ["hourly","Hourly model",vsFixed,"Learn a separate adjustment for each hour instead of using one number across the day."],
] as const;
const draft=new URLSearchParams({title:"PatientFlowBench · Four-hour forecast",body:"Model and weights\n\nTraining data and any test-set tuning\n\nMean absolute error and per-site changes\n\nReproduction steps and limitations\n"});
export default function Forecast(){
  useEffect(()=>{
    const hash=location.hash;
    if(hash==="#check" || hash==="#search") location.replace("/research/discovery/geometry"+hash);
    else if(["#voters","#order-study","#tasks","#paper-heading","#agreement","#grading","#forecast","#studies"].includes(hash)||new URLSearchParams(location.search).has("type"))
      location.replace("/research/benchmarks"+location.search+hash);
  },[]);
  const [index,setIndex]=useState(0);
  const [key,,comparison,description]=models[index];
  const change=mae[key]-mae.fixed;
  const interval=key==="hourly"?[-vsFixed.interval[1],-vsFixed.interval[0]]:comparison.interval;
  const wins=Object.values(report.bySite).filter(row=>row.fixed<row[key]).length;
  const percent=(100*change/mae[key]).toFixed(1);
  return <article className={s.page}>
    <nav><span>PatientFlowBench · Québec</span><a href="/research/discovery/case-mix">Label swap test</a><a href="/research/discovery/flow">Patient journeys</a><a href="/research/discovery/queues">Queue simulator</a></nav>
    <h1>Can one rule forecast ER queues across Québec?</h1>
    <p>We learned a rule from {report.trainSites} emergency departments and tested it at {sites} others. It beat our original four-hour forecast at every site and a stronger recent-average baseline at {vsRecent.wins} of {sites}.</p>
    <section className={s.comparison}>
      <h2>Compare forecasts</h2>
      <div className={s.choices}>{models.map((m,i)=><button key={m[0]} onClick={()=>setIndex(i)} aria-pressed={i===index}>{m[1]}</button>)}</div>
      <div aria-live="polite">
        <p>{description}</p>
        <div className={s.metrics}>
          <div><strong>{wins} / {sites}</strong><span>Sites with lower error</span></div>
          <div><strong>{Math.abs(change)<.001?"<0.1%":percent+"%"}</strong><span>{Math.abs(change)<.001?"Almost identical errors":"Less error overall"}</span></div>
          <div><strong>{mae[key].toFixed(3)} → {mae.fixed.toFixed(3)}</strong><span>Average error in people</span></div>
        </div>
      </div>
      <SiteChart baseline={key}/>
      <p className={s.note}>One rule won at {wins} of {sites} sites. The estimated reduction in error was {change.toFixed(4)} people (95% bootstrap interval across sites, {interval[0].toFixed(3)} to {interval[1].toFixed(3)}).</p>
    </section>
    <h2>What made the difference?</h2>
    <p>If 10 more people than usual are waiting now, the rule adds {(10*report.fixed).toFixed(1)} people to the usual queue four hours later.</p>
    <p>Each site has its own daily rhythm. We used the past week to estimate its usual queue now and four hours ahead. We then carried forward {(100*report.fixed).toFixed(1)}% of the difference between the actual and usual queue now, even when it was below average.</p>
    <p>Using recent daily averages alone in the baseline blend closed most of the gap. The rule beat that stronger comparison at {vsRecent.wins} of {sites} sites. Fitting 24 hourly adjustments barely changed the average error.</p>
    <h2>Where could waiting time fall?</h2>
    <p>In a separate nine-patient simulation, two layouts tied for the lowest total wait. Only one avoided making anyone wait longer.</p>
    <a href="/research/discovery/flow">Compare all 35 layouts →</a>
    <Visualizer/>
    <a href="/research/discovery/queues">Try the separate 840-visit queue simulator →</a>
    <h2>How we tested it</h2>
    <p>We fit the rule on {report.trainRows.toLocaleString("en-US")} examples from {report.trainSites} sites before December 2026. We tested {report.rows.toLocaleString("en-US")} forecasts at {sites} different sites from December 1–25. Each site counts equally. The score is mean absolute error.</p>
    <p>Gaps left {report.dates} dates with forecasts starting from 7 am to 7 pm local time. We required five matching days in the past week. The four hours run from the recorded snapshot, so reporting delays could shorten the warning time.</p>
    <p>This is an exploratory backtest. An earlier pilot included these dates. The interval captures variation across sites only. Queue counts cannot tell us which patients waited or whether changing staffing would help.</p>
    <h2>Try to beat {mae.fixed.toFixed(4)}</h2>
    <p>Unzip the kit, edit the 24 hourly weights in <code>weights.json</code> and run the scorer with Python 3.9 or newer. It includes the frozen data and runs offline. Check which sites lose ground and report any tuning on these public test results.</p>
    <pre>python3 forecast.py weights.json</pre>
    <div className={s.actions}>
      <a href="/research/flow/quebec.zip" download>Download benchmark · 2.1 MB</a>
      <a href={queue+"/new?"+draft}>Draft a result on GitHub ↗</a>
    </div>
    <p>Source · Québec <a href="https://www.donneesquebec.ca/recherche/dataset/fichier-horaire-des-donnees-de-la-situation-a-l-urgence">MSSS</a> via the <a href={"https://github.com/Arephan/quebec-er-wait-times/tree/"+report.revision}>Arephan archive</a> under <a href="https://creativecommons.org/licenses/by/4.0/">CC BY 4.0</a>. Open Swarm calculated the forecasts.</p>
  </article>;
}
