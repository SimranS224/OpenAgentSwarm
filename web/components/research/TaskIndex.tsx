"use client";
import { useEffect, useState } from "react";
import { IntentLink } from "@/components/IntentLink";
import { researchLeads } from "@/lib/researchLeads";
import { researchRoles } from "@/lib/researchRoles";
import s from "./Hub.module.css";

const icons: Record<string, string> = {
  "shark-metadata":"M6 5h12v15H6z M9 9h6M9 13h6M9 17h3 M9 3h6v3H9z",
  "shark-denominator":"M4 4v16h16M8 16v-4m4 4V6m4 10V9m4 7v-5",
  "copepod-spacing":"M5 3c0 11 14 7 14 18M19 3C19 14 5 10 5 21M6 6h12M9 9h6M9 15h6M6 18h12",
  "biomodels-holdout":"M5 12a2 2 0 1 1-4 0 2 2 0 1 1 4 0M14 5a2 2 0 1 1-4 0 2 2 0 1 1 4 0M14 19a2 2 0 1 1-4 0 2 2 0 1 1 4 0M23 12a2 2 0 1 1-4 0 2 2 0 1 1 4 0M5 11l5-5m4 0 5 5m0 2-5 5m-4 0-5-5M12 7v10",
};

export function TaskIndex(){
  const [query, search]=useState("");
  const [role, choose]=useState("");
  const [status, filter]=useState("");
  const [sort, sortBy]=useState("default");
  const [saved,setSaved]=useState<string[]>([]);
  const [onlySaved,toggleSaved]=useState(false);
  const [warning,warn]=useState(false);
  const [expanded,expand]=useState(false);
  const [source,selectSource]=useState("");
  useEffect(()=>{
    try {
      const ids: unknown=JSON.parse(localStorage.getItem("saved-research") || "[]");
      if(Array.isArray(ids)) setSaved(researchLeads.filter(t=>ids.includes(t.id)).map(t=>t.id));
    } catch { warn(true); }
  },[]);
  function save(id:string) {
    const next=saved.includes(id)?saved.filter(x=>x!==id):[...saved,id];
    setSaved(next);
    try {localStorage.setItem("saved-research",JSON.stringify(next));} catch {warn(true);}
  }
  const person=researchRoles.find(r=>r.id===role);
  const visible=researchLeads.filter(t=>(!onlySaved || saved.includes(t.id)) && (!source || t.source.label.startsWith(source)) && (!person || Object.hasOwn(person.work,t.id)) &&
    (!status || (status==="ready") === (t.status==="Ready")) &&
    [t.title,t.skills,t.source.label,t.start,t.id,t.draft.question].join(" ").toLowerCase().includes(query.trim().toLowerCase()));
  if(sort==="name") visible.sort((a,b)=>a.title.localeCompare(b.title));
  if(sort==="ready") visible.sort((a,b)=>Number(b.status==="Ready")-Number(a.status==="Ready"));
  const filters=[
    {name:"Readiness", selected:status, set:filter, options:[["ready","Ready to start"],["blocked","Missing inputs"]]},
    {name:"Contributor role",selected:role,set:choose,options:researchRoles.map(r=>[r.id,r.label])},
    {name:"Source",selected:source,set:selectSource,options:[["Claude Conjectures","Claude Conjectures"],["BioModels","BioModels"]]},
  ];
  const active=filters.filter(f=>f.selected).length;
  return <section className={s.catalog} aria-label="Open tasks">
    <aside className={s.facets} data-open={expanded} id="task-filters">
      {filters.map(group=><fieldset key={group.name}><legend>{group.name}</legend>
        {group.options.map(([id,text])=><button type="button" key={id} aria-pressed={group.selected===id} onClick={()=>group.set(group.selected===id?"":id)}>{text}</button>)}
      </fieldset>)}
      <IntentLink href="/research/roles">Compare roles →</IntentLink>
    </aside>
    <div className={s.results}>
    <div className={s.filters}>
      <label className={s.search}><svg aria-hidden="true" width="18" height="18" fill="none" stroke="currentColor" strokeWidth="1.6" viewBox="0 0 24 24"><circle cx="10" cy="10" r="7"/><path d="m15 15 6 6"/></svg>
        <input type="search" aria-label="Search tasks" placeholder="Filter tasks…" value={query} onChange={e=>search(e.target.value)} /></label>
      <select aria-label="Sort tasks" value={sort} onChange={e=>sortBy(e.target.value)}><option value="default">Sort by · Featured</option><option value="ready">Ready first</option><option value="name">Name A–Z</option></select>
    </div>
    <div className={s.count}><span aria-live="polite">{visible.length} {visible.length===1?"task":"tasks"}</span>
      <button className={s.mobile} aria-controls="task-filters" aria-expanded={expanded} onClick={()=>expand(!expanded)}>Filters {active||""}</button>
      <button aria-pressed={onlySaved} onClick={()=>toggleSaved(!onlySaved)}>★ Saved {saved.length}</button>
      {(query||active>0||onlySaved)&&<button onClick={()=>{search("");choose("");filter("");selectSource("");toggleSaved(false);}}>Clear filters ×</button>}
    </div>
    {warning && <p role="status">Bookmarks are only available until this page closes.</p>}
    {!visible.length && <p className={s.empty}>No tasks match. Try another skill or clear the filters.</p>}
    {visible.map(t=>{
      const href="/research/contribute?task="+t.id+(role?"&role="+role:"");
      return <article className={s.item} key={t.id} id={t.id}>
        <span className={s.icon} data-task={t.id}><svg width="23" height="23" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d={icons[t.id]}/></svg></span>
        <div><h3><IntentLink className={s.taskTitle} href={href} aria-label={"Task instructions for "+t.title}>{t.title}</IntentLink></h3>
        <p>{person ? person.work[t.id] : t.skills}</p>
        <div className={s.meta}><span data-ready={t.status==="Ready"}>{t.status}</span><a href={t.source.url}>{t.source.label} ↗</a></div></div>
        <button className={s.save} type="button" aria-label={"Save "+t.title} title="Save on this device" aria-pressed={saved.includes(t.id)} onClick={()=>save(t.id)}>{saved.includes(t.id)?"★":"☆"}</button>
      </article>;
    })}
    </div>
  </section>;
}
