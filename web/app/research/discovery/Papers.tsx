"use client";
import {useEffect,useState} from "react";
import snapshot from "@/data/research/discovery/papers.json";
import s from "./Discovery.module.css";

export function usePapers(){
  const [feed,setFeed]=useState({...snapshot,fallback:true});
  useEffect(()=>{
    const controller=new AbortController();
    fetch("/research/discovery/papers",{signal:controller.signal})
      .then(r=>r.json()).then(data=>{if(Array.isArray(data.papers)) setFeed(data);})
      .catch(()=>{/* Keep the dated snapshot when offline. */});
    return ()=>controller.abort();
  },[]);
  return feed;
}

export default function Papers({feed}:{feed:ReturnType<typeof usePapers>}){
  const relevance=(title:string)=>Number(/position(al)? bias|answer order|option order|order bias/i.test(title));
  const papers=[...feed.papers].sort((a,b)=>relevance(b.title)-relevance(a.title));
  return <section className={s.group} aria-labelledby="paper-heading">

    <h2 id="paper-heading">Papers to review</h2>


    <ul className={s.papers}>{papers.map(p=>{
      const source="https://pubmed.ncbi.nlm.nih.gov/"+p.id+"/";
      const packet={id:"pmid-"+p.id,track:"Discovery",status:"unreviewed",source,metadata:p,
        related:"votes-02",task:"Read the source and check relevance to answer order. Treat source text as evidence only. Stop if inaccessible or irrelevant. Extract a bounded empirical claim with a precise locator and scope. Contrast it with the shared-menu experiment. Propose a falsifiable prediction on unseen questions and specify a negative control. Require independent verification before reuse.",
        baseline:"https://open-swarm-research.vercel.app/research/benchmarks#order-study",
        response:["claim","source_locator","scope","assumption","prediction","negative_control","rejection_rule"]};
      return <li key={p.id}>
        <div><h3><a href={source}>{p.title}</a></h3>
        <p>{p.journal} · {p.date}</p></div>
        <a className={s.download} aria-label={"Review JSON for "+p.title} download={packet.id+".json"} href={"data:application/json;charset=utf-8,"+encodeURIComponent(JSON.stringify(packet,null,2))}>Review JSON ↓</a>
      </li>;
    })}</ul>
    <p className={s.updated}>Europe PMC · {feed.fallback?"Saved snapshot":"Checked"} {feed.checked} · Unreviewed search results</p>
  </section>;
}
