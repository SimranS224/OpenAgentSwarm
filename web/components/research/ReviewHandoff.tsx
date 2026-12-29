"use client";

import {useState} from "react";
import {queue} from "@/lib/researchCredits";
import st from "./ResearchWorkspace.module.css";

/** Keep submitted text out of navigation URLs. Only the researcher can publish a GitHub issue. */
export function ReviewHandoff({title, body}: {title:string;body:string}) {
  const [copied,setCopied]=useState("");
  const [error,setError]=useState(false);
  const fits = new TextEncoder().encode(body).length <= 65000;
  return <div className={st.handoff}>
    <h3>Request feedback</h3>
    <p>Public discussion is open. Formal approvals are pending reviewer appointments.</p>
    {fits ? <>
      <p>Check the text for private data. Copy it into an <a href={queue}>existing issue</a> or open a new draft. You decide what to publish on GitHub.</p>
      <details className={st.disclosure}><summary>Preview issue text</summary><pre tabIndex={0}>{body}</pre></details>
      <div className={st.sourceLinks}>
        <button type="button" className="btn" onClick={async()=>{
          setError(false);
          try {await navigator.clipboard.writeText(body);setCopied(body);}
          catch {setError(true);}
        }}>{copied===body ? "Issue text copied" : "Copy issue text"}</button>
        <a className="btn" href={queue+"/new?"+new URLSearchParams({title})} target="_blank" rel="noreferrer">Open GitHub draft ↗</a>
      </div>
      {error && <p role="alert">Clipboard unavailable. Select the text in the preview and copy it manually.</p>}
    </> : <p>This exceeds the GitHub issue size limit. Share a short summary and link a public, versioned copy of the file instead.</p>}
  </div>;
}

export function ResultReport({task, title, source, role}: {task:string;title:string;source:string;role?:string}) {
  const [outcome,setOutcome]=useState("Inconclusive");
  const [fields,edit]=useState(["","","",""]);
  const labels=["Inputs and versions","Commands and environment","Result, baseline and limitations","Evidence link or reproduction steps"];
  const report = [
    "## "+title, "Task: "+task, "Source: "+source, role ? "Role: "+role : "",
    "Reported outcome: "+outcome, "Awaiting independent review.",
    ...labels.map((label,i)=>"### "+label+"\n"+fields[i].trim()),
  ].filter(Boolean).join("\n\n");
  return <details className={st.disclosure}>
    <summary>Report a result</summary>
    <div className={st.submissionForm}>
      <p>Record what you ran and what someone else can verify. Save a copy before leaving this page.</p>
      <label className={st.formField}>Outcome
        <select value={outcome} onChange={e=>setOutcome(e.target.value)}>
          {["Inconclusive","Reproduced","Failed to reproduce","Negative result","Missing input","New finding"].map(v=><option key={v}>{v}</option>)}
        </select>
      </label>
      {labels.map((label,i)=><label className={st.formField} key={label}>{label}
        <textarea rows={3} maxLength={12000} value={fields[i]} onChange={e=>edit(fields.map((v,j)=>j===i?e.target.value:v))}/>
      </label>)}
      <div><a className="btn" download={task+"-report.md"} href={"data:text/markdown;charset=utf-8,"+encodeURIComponent(report)}>Download report</a></div>
      {fields.every(v=>v.trim()) ? <ReviewHandoff title={"[Result] "+title} body={report}/> : <p>Complete all four fields to prepare a public review request.</p>}
    </div>
  </details>;
}
