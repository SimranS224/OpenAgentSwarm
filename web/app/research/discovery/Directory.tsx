"use client";

import {useEffect,useState,type ReactNode} from "react";
import Papers,{usePapers} from "./Papers";
import Lab,{tasks} from "./Lab";
import graph from "@/data/research/discovery/graph.json";
import s from "./Discovery.module.css";

type Study = {id:string;title:string;description:string;keywords:string;metric:string;total:number;
  values:[string,number][];method:string;evidence:ReactNode};

const briefs = [
  {id:"forecast", title:"Predict the outcome of a later paper",text:"Use two 2024 papers to predict how writing out an answer affects accuracy."},
  {id:"agreement",title:"Test whether reviewers catch shared mistakes",text:"Predict how often two versus six reviewers agree on the wrong file."}
];
const file=(data:unknown)=>"data:application/json;charset=utf-8,"+encodeURIComponent(JSON.stringify(data,null,2));

export default function Directory({studies}:{studies:Study[]}) {
  const [query,setQuery]=useState("");
  const feed=usePapers();
  useEffect(()=>{
    const params=new URLSearchParams(location.search);
    setQuery(params.get("q")??"");
    const type=params.get("type");
    if(type && !location.hash) document.getElementById(type==="Papers"?"paper-heading":type.toLowerCase())?.scrollIntoView();
  },[]);
  function update(text:string){
    const url=new URL(location.pathname,location.origin);
    if(text) url.searchParams.set("q",text);
    window.history.replaceState(null,"",url);
    setQuery(text);
  }
  const words=query.trim().toLowerCase().split(/\s+/);
  const match=(text:string)=>words.every(w=>text.toLowerCase().includes(w));
  const visible=studies.filter(e=>match(["studies",e.title,e.description,e.keywords].join(" ")));
  const jobs=briefs.map((item,i)=>({...item,index:i,packet:tasks[i]})).filter(e=>match(["tasks",e.title,e.text,e.packet.track,e.packet.question,e.packet.task].join(" ")));
  const papers=feed.papers.filter(p=>match([p.title,p.date,p.journal,p.id,"papers"].join(" ")));
  const count=visible.length+jobs.length+papers.length;
  return <div className={s.page} id="discovery">
    <header className={s.head}>
      <h1>Benchmarks</h1>
      <div className={s.search}>
        <svg aria-hidden="true" viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" strokeWidth="2"><circle cx="10" cy="10" r="7"/><path d="m15 15 6 6"/></svg>
        <input type="search" aria-label="Search benchmarks" placeholder="Search studies, tasks and papers" value={query} onChange={e=>update(e.target.value)}/>
      </div>
    </header>
    <span className={s.announce} role="status">{count} results</span>
    {visible.length>0 && <section id="studies" className={s.group}>
      <h2>Pilot studies</h2>
      {visible.map(item=><article className={s.result} id={item.id} key={item.id}>
        <div><h3>{item.title}</h3><p>{item.description}</p>
          <a href={"#"+item.method}>Data and methods ↓</a></div>
        <figure><figcaption>{item.metric}</figcaption>
          {item.values.map(([label,value])=><div className={s.measure} key={label}>
            <span>{label}</span><div aria-hidden="true"><i style={{width:100*value/item.total+"%"}}/></div><b>{value}</b>
          </div>)}
        </figure>
      </article>)}
      <p className={s.note}>These ARC-Challenge results are preliminary. The differences were statistically inconclusive.</p>
    </section>}
    {jobs.length>0 && <section className={s.group} id="tasks">
      <h2>Agent tasks</h2>
      {jobs.map(({id,title,text,packet})=><article key={id} id={id} className={s.job}>
        <div><h3>{title}</h3><p>{text}</p></div>
        <a className={s.download} aria-label={"Download agent task for "+title} download={packet.track.toLowerCase()+".json"} href={file(packet)}>Task JSON ↓</a>
      </article>)}
      <p className={s.note}>Give the JSON to your agent. Save its reply as <code>answer.json</code>, then <a href="#grading">check the answer ↓</a></p>
    </section>}
    {papers.length>0 && <Papers feed={{...feed,papers}}/>}
    {count===0 && <div className={s.empty}><h2>No matches</h2><button onClick={()=>update("")}>Clear search</button></div>}
    {(visible.length>0||jobs.length>0) && <div className={s.methods}>
      <h2>Data and methods</h2>
      <p><a href="/research/research-kit.zip" download>Download the research kit ↓</a> and run the commands from the extracted <code>open-swarm</code> folder.</p>
      {visible.map(item=><div key={item.id}>{item.evidence}</div>)}
      {jobs.length>0 && <section id="grading"><h2>Task scoring and sources</h2>
        {jobs.map(job=><Lab index={job.index} key={job.id}/>)}
        <a download="evidence-graph.json" href={file(graph)}>Evidence graph ↓</a>
      </section>}
    </div>}
    <div className={s.sourceLinks}><a href="#discovery">Back to top ↑</a><a href="/research/propose">Propose a follow-up →</a></div>
  </div>;
}
