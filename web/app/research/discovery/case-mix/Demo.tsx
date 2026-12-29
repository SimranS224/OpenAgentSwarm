"use client";

import { useState } from "react";
import s from "./study.module.css";

const sites = [
  { name: "Cedar", routine: 21, complex: 64, pooled: 59.7, share: 90 },
  { name: "Maple", routine: 28, complex: 71, pooled: 32.3, share: 10 },
];

export function Demo() {
  const [swap, setSwap] = useState(false);
  const [equal, setEqual] = useState(true);
  const labels = swap ? ["B", "A"] : ["A", "B"];
  return (
    <section className={s.demo} aria-label="Try the first comparison">
      <div className={s.tools}>
        <strong>{equal?"50/50 mix":"Observed mix"} · Waits over 4 hours</strong>
        <button type="button" onClick={()=>setSwap(!swap)} aria-pressed={swap}>⇄ Swap A and B</button>
      </div>
      <p>Lower is better. Only the letters change when you swap.</p>
      {sites.map((site,i)=>{
        const rate = equal ? (site.routine+site.complex)/2 : site.pooled;
        return <div className={s.site} key={site.name}>
          <div><b>{labels[i]}</b> {site.name}</div>
          <div className={s.track}><span style={{width:rate+"%"}} /></div>
          <strong>{rate.toFixed(1)}%</strong>
        </div>
      })}
      <div className={s.verdict} aria-live="polite">
        <div>Correct at 50/50<strong>{labels[0]} · Cedar</strong></div>
        <div>Vote at 50/50<strong>B · {swap?"Cedar":"Maple"}</strong></div>
      </div>
      <button className={s.mode} type="button" onClick={()=>setEqual(!equal)}>
        {equal?"Show unadjusted rates":"Restore the 50/50 mix"}
      </button>
      <p>{equal?"Both hospitals get equal weight for routine and complex cases.":"Complex cases make up 90% of Cedar’s visits and 10% of Maple’s. Pooling the counts makes Maple look faster."}</p>
    </section>
  );
}
