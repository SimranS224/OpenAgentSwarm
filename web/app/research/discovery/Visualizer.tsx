"use client";

// Adapted from ER-Visualizer/Visualizer at 7aa0f88, Node.jsx, Queue.js,
// PatientBox.js and reducers.js. MIT notice in public/research/flow/LICENSE.txt.
import {useEffect,useState} from "react";
import model from "./visualizer.json";
import s from "./Visualizer.module.css";

const colors=["#781A03","#A02304","#C82C05","#D35637","#DE8069"];
const levels:Record<number,number>=model.levels;
const {stations,frames}=model;
const end=frames[frames.length-1].time;

function PatientBox({id,selected,select}:{id:number;selected:number;select:(id:number)=>void}){
  const level=levels[id];
  return <button type="button" className={s.Patient} style={{background:colors[level-1],color:level>=4?"#160b09":"white"}}
    aria-pressed={id===selected} aria-label={`Patient ${id}, acuity ${level}`} onClick={()=>select(id)}>{id}</button>;
}

function Queue({patients,label,selected,select}:{patients:number[];label:string;selected:number;select:(id:number)=>void}){
  return <div className={s.QueueContainer}>
    <div className={s.title}>{label} <span className={s.Counter}>{patients.length}</span></div>
    <div className={s.Queue}>
      {[...patients].sort((a,b)=>levels[a]-levels[b]).map(id=>
        <PatientBox key={id} id={id} selected={selected} select={select}/>)}
    </div>
  </div>;
}

export function Visualizer(){
  const [minute,setMinute]=useState(18);
  const [playing,setPlaying]=useState(false);
  const [selected,select]=useState(6);
  const frame=frames.filter(f=>f.time<=minute).at(-1)!;
  useEffect(()=>{
    if(!playing)return;
    if(minute===end){setPlaying(false);return}
    const timer=setTimeout(()=>setMinute(t=>Math.min(end,t+1)),650);
    return ()=>clearTimeout(timer);
  },[minute,playing]);
  const active=frame.states.findIndex(s=>s.active.includes(selected));
  const waiting=frame.states.findIndex(s=>s.waiting.includes(selected));
  const status=[active>=0&&(active===2?"Seeing doctor":"At "+stations[active].name.toLowerCase()),waiting>=0&&"Waiting for "+stations[waiting].name.toLowerCase()].filter(Boolean).join(" · ");
  return <section id="visualizer" className={s.demo} aria-label="Original visualizER replay">
    <h2>Watch nine patients move through the ER</h2>
    <p>Replay the original visualizER demo. Select a patient number to follow it through the stations. A patient can join the X-ray queue while seeing the doctor.</p>
    <div className={s.canvas}>
      <div className={s.controls}>
        <b>visualizER</b>
        <button onClick={()=>{if(minute===end)setMinute(0);setPlaying(!playing)}}>{playing?"Pause":minute===end?"Replay":"▶ Run"}</button>
        <input aria-label="Simulation minute" type="range" min="0" max={end} value={minute} onChange={e=>{setPlaying(false);setMinute(+e.target.value)}}/>
        <span>{minute} / {end} min</span>
      </div>
      <div className={s.nodes}>
        {stations.map(({name,actors,distribution},i)=>{
          const {waiting,active}=frame.states[i];
          return <div className={s.Station} key={name}>
            <h3>{name}</h3>
            <div className={s.infoBox}>{distribution}</div>
            <div className={s.infoBox}>Priority queue</div>
            <div className={s.infoBox}>{actors} actor{actors>1?"s":""}</div>
            <Queue label="Waiting" patients={waiting} selected={selected} select={select}/>
            <Queue label="Processing" patients={active} selected={selected} select={select}/>
          </div>;
        })}
        <svg className={s.branch} viewBox="0 0 400 32" aria-hidden="true">
          <path d="M4 0 V10 Q4 27 21 27 H379 Q396 27 396 10 V2" fill="none" stroke="#66859a" strokeWidth="2"/>
          <path d="M390 8 L396 0 402 8" fill="#66859a"/>
        </svg>
      </div>
      <div className={s.legend}>Acuity {colors.map((color,i)=><span key={color} style={{background:color,color:i>=3?"#160b09":"white"}}>{i+1}</span>)}</div>
      <div className={s.log}><strong>Patient {selected}</strong> · {status||"Finished"}</div>
    </div>
    <p className={s.source}>Simulated visits from the <a href="https://github.com/ER-Visualizer/Visualizer/tree/7aa0f88b91dce04b3811e4fe8d6cfa5004579c77">original visualizER project</a> (<a href="/research/flow/LICENSE.txt">MIT</a>). The Québec forecast uses aggregate counts only.</p>
  </section>;
}
