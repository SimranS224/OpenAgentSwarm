"use client";
import {useEffect,useState} from "react";
import data from "../capacity.json";
import s from "./Capacity.module.css";

const ids=[1,6,7,8,5,4,2,3,9];
const stations=["Reception","Triage","Doctor","X-ray"];
const duration=[5,3,10,1];
const time=(v:number)=>v+" min";
type Layout=keyof typeof data[number];
const presets:Layout[]=["1232","2141","2231"];
function summarize(rows:number[][],gap:number){
  const exits=rows.map(t=>t[3]+1);
  const waits=exits.map((end,i)=>end-i*gap-19);
  return {exits,waits,end:Math.max(...exits),total:waits.reduce((a,b)=>a+b,0)};
}
export default function Capacity(){
  const [layout,choose]=useState<Layout>("2141");
  const [stagger,space]=useState(false);
  const [selected,select]=useState(0);
  const [minute,setMinute]=useState(18);
  const [playing,play]=useState(false);
  const gap=stagger?5:0;
  const runs=data[Number(stagger)];
  const rows=runs[layout];
  const original=summarize(runs["1232"],gap);
  const plan=summarize(rows,gap);
  const rank=(Object.keys(runs) as Layout[]).sort((a,b)=>{
    const x=summarize(runs[a],gap),y=summarize(runs[b],gap);
    return x.total-y.total||x.end-y.end;
  });
  const index=rank.indexOf(layout);
  const end=Math.ceil(Math.max(plan.end,original.end)/4)*4;
  const now=Math.min(minute,end);
  useEffect(()=>{
    if(!playing)return;
    if(minute>=end){play(false);return}
    const timer=setInterval(()=>setMinute(m=>m+1),360);
    return ()=>clearInterval(timer);
  },[minute,playing,end]);
  const saved=original.total-plan.total;
  const diff=plan.waits.map((v,i)=>v-original.waits[i]);
  const worse=diff.filter(d=>d>0).length;
  const current=rows[selected].findIndex((start,j)=>now>=start&&now<start+duration[j]);
  const activity=now<gap*selected?"Not yet arrived":now>=plan.exits[selected]?"Finished":current>=0?stations[current]:"Waiting";
  return <section className={s.experiment} aria-label="Compare patient journeys">
    <div className={s.tabs}>{presets.map((key,i)=><button key={key} aria-pressed={layout===key} onClick={()=>choose(key)}>{["Original","Layout A","Layout B"][i]}</button>)}
      <label><input type="checkbox" checked={stagger} onChange={e=>space(e.target.checked)}/> Arrive 5 min apart</label>
    </div>
    <div className={s.metrics} aria-live="polite">
      <div><b>{plan.total}</b>Total wait · min</div>
      <div><b>{plan.end}</b>Last exit · min</div>
      <div data-risk={worse>0}><b>{worse} / 9</b>Waited longer</div>
    </div>
    <div className={s.map}>{stations.map((name,j)=><div key={name}>
      <span>{name}</span><div className={s.slots} aria-label={layout[j]+" slots"}>{Array.from({length:+layout[j]},(_,k)=><i key={k} data-stage={j}/>)}</div>
    </div>)}</div>
    <div className={s.order}>
      <button aria-label="Previous layout" onClick={()=>choose(rank[(index+rank.length-1)%rank.length])}>←</button>
      <span>Layout {index+1} of {rank.length} · Sorted by total wait</span>
      <button aria-label="Next layout" onClick={()=>choose(rank[(index+1)%rank.length])}>→</button>
    </div>
    <div className={s.chart}>
      <div className={s.key}><span><i/> Waiting</span><span>◇ Original exit</span><span>Change in wait</span></div>
      <div className={s.axis}><span>Patient</span><div>{[0,1,2,3,4].map(i=><span key={i}>{Math.round(end*i/4)}</span>)}</div><span>min</span></div>
      {rows.map((times,i)=><button className={s.row} key={i} aria-pressed={selected===i} onClick={()=>select(i)} aria-label={`Patient ${ids[i]}, ${plan.waits[i]} minutes waiting, ${diff[i]} minute change`}>
        <span>#{ids[i]}</span>
        <span className={s.track}>
          <i className={s.wait} style={{left:gap*i/end*100+"%",width:(plan.exits[i]-gap*i)/end*100+"%"}}/>
          {times.map((v,j)=><i key={j} data-stage={j} style={{left:v/end*100+"%",width:duration[j]/end*100+"%"}}/>)}
          <i className={s.exit} style={{left:original.exits[i]/end*100+"%"}}/>
          <i className={s.needle} style={{left:now/end*100+"%"}}/>
        </span>
        <strong data-risk={diff[i]>0}>{diff[i]>0?"+":""}{diff[i]}</strong>
      </button>)}
      <div className={s.clock}><button onClick={()=>{if(now>=end)setMinute(0);play(!playing)}}>{playing?"Pause":now===end?"Replay":"Play"}</button>
        <input type="range" aria-label="Journey minute" min={0} max={end} value={now} onChange={e=>{play(false);setMinute(+e.target.value)}}/><span>{time(now)}</span>
      </div>
      <div className={s.detail}>
        <strong>Patient {ids[selected]} · {activity}</strong>
        <span>Wait {time(original.waits[selected])} → {time(plan.waits[selected])}</span>
      </div>
    </div>
    <p>Select a row to follow one patient. {saved===0?"Total waiting matches the original layout.":`Together, the nine patients spend ${Math.abs(saved)} ${saved>0?"fewer":"more"} minutes waiting than in the original layout.`}</p>
  </section>;
}
