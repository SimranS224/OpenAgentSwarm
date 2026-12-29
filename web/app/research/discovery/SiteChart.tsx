import {useState} from "react";
import report from "./scores.json";
import names from "./facilities.json";
import s from "./SiteChart.module.css";

const sites = (Object.keys(names) as (keyof typeof names)[]).map(id=>({
  id, name:names[id], scores:report.bySite[id],
})).sort((a,b)=>a.scores.fixed/a.scores.blend-b.scores.fixed/b.scores.blend);

export function SiteChart({baseline}:{baseline:"blend"|"recentBlend"|"hourly"}) {
  const [index,setIndex]=useState(0);
  const values=sites.map(({scores})=>100*(1-scores.fixed/scores[baseline]));
  const selected=sites[index];
  const gain=values[index];
  const hourly=baseline==="hourly";
  const zero=hourly?50:75;
  const scale=hourly?100/3:2.5;
  const note=(Math.abs(gain)<.005?"<0.01":Math.abs(gain).toFixed(2))+"% "+(gain>=0?"lower":"higher")+" error";
  return <figure className={s.figure}>
    <figcaption>Change in error by site <span>↑ Lower error · ↓ Higher error</span></figcaption>
    <div className={s.chart}>
    <div aria-hidden className={s.axis}>{(hourly?[1.5,.75,0,-.75,-1.5]:[30,20,10,0,-10]).map(n=><span key={n}>{n}%</span>)}</div>
    <div className={s.plot} data-hourly={hourly} onPointerMove={e=>{
      if(e.pointerType!=="mouse") return;
      const rect=e.currentTarget.getBoundingClientRect();
      setIndex(Math.max(0,Math.min(sites.length-1,Math.floor((e.clientX-rect.left)*sites.length/rect.width))));
    }}>
      {values.map((v,i)=><div key={sites[i].id} data-active={i===index} className={s.column}>
        <i style={{height:Math.abs(v)*scale+"%",...(v>=0?{bottom:(100-zero)+"%"}:{top:zero+"%",background:"var(--warn)"})}}/>
      </div>)}
      <input type="range" min="0" max={sites.length-1} value={index} aria-label="Explore emergency departments" aria-valuetext={selected.name+", "+note} onChange={e=>setIndex(Number(e.target.value))}/>
    </div>
    </div>
    <div className={s.readout}>
      <strong lang="fr-CA">{selected.name}</strong>
      <span>{note} · {selected.scores[baseline].toFixed(3)} → {selected.scores.fixed.toFixed(3)} people</span>
    </div>
    <small>Slide across the bars or use the arrow keys. Each bar represents one site.</small>
  </figure>;
}
