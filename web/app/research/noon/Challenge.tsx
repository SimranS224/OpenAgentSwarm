"use client";

import {useState,useRef,useEffect} from "react";
import data from "./data.json";
import s from "./Noon.module.css";

const sites=["Maisonneuve-Rosemont","Verdun","Sainte-Justine","Montréal Children’s","Royal Victoria","LaSalle","Lakeshore","Lachine","Douglas","Mental Health Institute","Santa Cabrini","CHUM","Notre-Dame","Cardiology Institute","Montréal General","St. Mary’s","Jewish General"];
const signed=(v:number)=>v>0?"+"+v:String(v);
function changes(day:typeof data.days[number]){return day.noon.map((n,i)=>n-day.am[i])}
function wins(i:number,d:number){
  const diff=changes(data.days[d]);
  return diff[i]===Math.max(...diff);
}

export default function Challenge(){
  const header=useRef<HTMLDivElement>(null);
  const [answers,save]=useState<number[]>([]);
  const [d,show]=useState(0);
  useEffect(()=>{
    if(header.current && header.current.getBoundingClientRect().top<100)
      header.current.scrollIntoView({block:"start",behavior:"instant"});
  },[answers,d]);
  const day=data.days[d], delta=changes(day), pick=answers[d];
  const revealed=pick!==undefined;
  const order=sites.map((_,i)=>i).sort((a,b)=>day.am[b]-day.am[a]);
  const best=order.filter(i=>wins(i,d));
  const score=answers.filter(wins).length;
  const max=Math.max(...day.am,...(revealed?day.noon:[]),1);
  return <article className={s.page}>
    <nav><span>Montréal · December 2026</span><a href="/research/noon/results">Model results</a><a href="/research/discovery">Forecast study</a><a href="/research/discovery/flow">Patient journeys</a></nav>
    <h1>Which ER queue will grow the most by noon?</h1>
    <p>It’s 8 am. Pick one of 17 emergency departments. You get a point if its waiting count rises the most by noon. Ties count.</p>
    <div ref={header} className={s.top}><strong>December {Number(day.date.slice(-2))} · Day {d+1} of {data.days.length}</strong><span>{score} correct in {answers.length} picks</span></div>
    {revealed&&<div className={s.result} role="status">
      <strong>{wins(pick,d)?"Correct. ":""}{best.map(i=>sites[i]).join(" and ")} had the biggest increase ({signed(delta[best[0]])}).</strong>
      <p>Your pick, {sites[pick]}, went from {day.am[pick]} to {day.noon[pick]} waiting ({signed(delta[pick])}).</p>
      {d+1<data.days.length?<button onClick={()=>show(d+1)}>Next morning →</button>:<><p>You scored {score}/{data.days.length}. Always picking {sites[data.usual]} scored {data.wins}/{data.days.length}.</p><button onClick={()=>{save([]);show(0)}}>Play again</button></>}
    </div>}
    <div className={s.header}><span>{revealed?"People waiting":"Pick an ER"}</span><span>8 am</span><span>Noon</span><span>Change</span></div>
    {order.map(i=><button key={i} disabled={revealed} data-win={revealed&&wins(i,d)} data-pick={pick===i} className={s.row} onClick={()=>save([...answers,i])}>
      <span title={data.names[i]}>{sites[i]}{pick===i?" ✓":""}
        <i style={{width:day.am[i]/max*100+"%"}}/>{revealed&&<i style={{width:day.noon[i]/max*100+"%"}}/>}
      </span>
      <span>{day.am[i]}</span><span>{revealed?day.noon[i]:"–"}</span><strong>{revealed?signed(delta[i]):"?"}</strong>
    </button>)}
    <h2>Can you beat {data.wins} out of {data.days.length}?</h2>
    <p>A simple strategy picks the same ER every morning, the one with the largest average increase on {data.training} earlier dates. Can a different morning signal tell you when to switch?</p>
    <p>We kept dates with both counts for all 17 sites. The score uses 19 December mornings. We excluded December 12 because all 17 counts were identical at both times, making every pick a winner. These public records show changes in queue size. They cannot tell us how long an individual waited.</p>
    <a href="/research/flow/montreal.csv" download>Download all 104 mornings ↓</a>
    <p>Source · Québec MSSS, <a href={"https://github.com/Arephan/quebec-er-wait-times/tree/"+data.revision}>Arephan archive</a>, <a href="https://creativecommons.org/licenses/by/4.0/">CC BY 4.0</a>. Open Swarm paired the morning and noon readings.</p>
  </article>;
}
