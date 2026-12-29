"use client";

import {useEffect,useMemo,useState} from "react";
import {scenarios,trace,type Policy} from "./simulation";
import s from "./Replay.module.css";

const shared={pools:[5]};
// Open during a busy period on day two.
const initial=27*3600+42*60;
const clock=(time:number)=>Math.floor(time/3600)+"h "+String(Math.floor(time/60)%60).padStart(2,"0")+"m";
const y=(lane:number)=>27+lane*51;
const mid=y(2);
const path=(x1:number,y1:number,x2:number,y2:number)=>{
  const x=(x1+x2)/2;
  return `M${x1} ${y1} C${x} ${y1} ${x} ${y2} ${x2} ${y2}`;
};

export function Replay({policy=shared,seed=1,scenario=0}:{policy?:Policy;seed?:number;scenario?:number}) {
  const {events,end}=useMemo(()=>trace(policy,seed,scenario),[policy,seed,scenario]);
  const [position,seek]=useState(initial);
  const [playing,play]=useState(false);
  const time=Math.min(position,end);
  useEffect(()=>{
    if(!playing)return;
    let frame=0,last=performance.now();
    function step(now:number){
      const delta=Math.min(100,now-last)*.12;
      last=now;
      seek(previous=>Math.min(end,previous+delta));
      frame=requestAnimationFrame(step);
    }
    frame=requestAnimationFrame(step);
    return ()=>cancelAnimationFrame(frame);
  },[playing,end]);
  useEffect(()=>{if(time>=end)play(false)},[time,end]);
  const waiting=events.filter(v=>v.at<=time && v.start>time).sort((a,b)=>a.level-b.level||a.at-b.at);
  const active=events.filter(v=>v.start<=time && v.finish>time);
  const done=events.filter(v=>v.finish<=time).length;
  const arrived=done+waiting.length+active.length;
  const centers=policy.pools.map((size,i)=>y(policy.pools.slice(0,i).reduce((a,b)=>a+b,0)+(size-1)/2));
  const owners=policy.pools.flatMap((size,i)=>Array<number>(size).fill(i));
  const recent=events.filter(v=>v.finish<=time && time-v.finish<100);
  const stats=[["Arrived",arrived],["Waiting",waiting.length],["In care",active.length],["Finished",done]] as const;
  return <div className={s.frame} role="group" aria-label="Simulated patient flow">
    <div className={s.head}><strong>Simulated patient flow</strong><span>{scenarios[scenario]} · Seed {seed}</span></div>
    <div className={s.stats}>{stats.map(([label,count])=><div key={label}>{label}<b>{count}</b></div>)}</div>
    <svg viewBox="0 0 550 258" aria-hidden="true">
      <g fill="none" stroke="var(--line-2)" strokeWidth="2.5">
        {centers.map(c=><path key={c} d={path(40,mid,125,c)}/>)}
        {owners.map((owner,i)=><g key={i}>
          <path d={path(261,centers[owner],351,y(i))}/>
          <path d={path(411,y(i),510,mid)}/>
        </g>)}
      </g>
      <g strokeWidth="2.5" stroke="var(--text-2)" fill="var(--ink-1)">
        <circle cx="28" cy={mid} r="20"/><path d="M17 129h21m-8-8 8 8-8 8"/>
        <circle cx="522" cy={mid} r="20" stroke="var(--ok)"/><path d="M511 129l8 8 14-16" stroke="var(--ok)"/>
      </g>
      {centers.map((cy,i)=>{
        const line=waiting.filter(v=>v.pool===i);
        return <g key={cy}>
          <rect x="125" y={cy-19} width="136" height="38" rx="19" fill="var(--ink-2)" stroke="var(--line-2)" strokeWidth="2"/>
          {line.slice(0,5).map((_,j)=><circle key={j} fill="var(--amber)" cx={242-17*j} cy={cy} r="6.5"/>)}
          <text x="148" y={cy+6} fontSize="17" fontWeight="600" textAnchor="middle" fill="var(--text)">{line.length}</text>
        </g>;
      })}
      {owners.map((_,i)=>{
        const v=active.find(v=>v.lane===i);
        return <g key={i} transform={`translate(381,${y(i)})`}>
          <rect x="-30" y="-19" width="60" height="38" rx="10" fill="var(--ink-2)" stroke={v?"var(--ok)":"var(--line-2)"} strokeWidth="2"/>
          <path d="M-21 0h14m-7-7V7" stroke="var(--text-2)" strokeWidth="3"/>
          {v&&<><circle cx="11" r="7" fill="var(--ok)"/>
            <path d="M-22 14h44" pathLength="1" strokeDasharray={[(time-v.start)/v.duration,1].join(" ")} stroke="var(--ok)" strokeWidth="3"/></>}
        </g>;
      })}
      {events.filter(v=>v.at<=time && time-v.at<Math.min(90,v.start-v.at)).map(v=>
        <Dot key={v.at+"-"+v.lane} x1={48} y1={mid} x2={125} y2={centers[v.pool]} t={(time-v.at)/Math.min(90,v.start-v.at)}/>)}
      {active.filter(v=>time-v.start<100).map(v=>{
        const t=(time-v.start)/100;
        const direct=v.start===v.at;
        if(direct && t<.5) return <Dot key={v.lane} x1={48} y1={mid} x2={125} y2={centers[v.pool]} t={t*2}/>;
        return <Dot key={v.lane} x1={261} y1={centers[v.pool]} x2={351} y2={y(v.lane)} t={direct?t*2-1:t}/>;
      })}
      {recent.map(v=><Dot key={v.finish+"-"+v.lane} x1={411} y1={y(v.lane)} x2={502} y2={mid} t={(time-v.finish)/100}/>)}
    </svg>
    <div className={s.controls}>
      <button onClick={()=>{if(time===end)seek(0);play(!playing)}}>{playing?"Pause":time===end?"Replay":"Play"}</button>
      <input aria-label="Elapsed simulation time" aria-valuetext={clock(time)} type="range" min={0} max={end} step="1" value={Math.floor(time)} onChange={e=>{play(false);seek(+e.target.value)}}/>
      <span>{clock(time)}</span>
    </div>
    <small>Each line shows its count and up to five waiting patients. Green dots mark busy clinicians. One second plays two simulated minutes.</small>
  </div>;
}

function Dot({x1,y1,x2,y2,t}:{x1:number;y1:number;x2:number;y2:number;t:number}){
  return <circle cx={x1+(x2-x1)*(1.5*t-1.5*t*t+t*t*t)} cy={y1+(y2-y1)*t*t*(3-2*t)} fill="var(--amber)" r="6"/>;
}
