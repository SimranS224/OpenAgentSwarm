"use client";

import {useState} from "react";
import examples from "@/data/research/rectangles/examples.json";
import task from "@/data/research/rectangles/mission.json";
import runs from "@/data/research/rectangles/search.json";
import {Cmd} from "@/components/Cmd";
import {queue} from "@/lib/researchCredits";
import {check,type Pattern} from "./geometry";
import s from "./Discovery.module.css";

const file=(data:unknown)=>"data:application/json;charset=utf-8,"+encodeURIComponent(JSON.stringify(data,null,2));
const colors=["#e3a134","#39b3a4","#9581f5","#ed8162","#518fea"];
const gallery=[...examples].sort((a,b)=>a.n-b.n);

function Board({pattern}:{pattern:Pattern}){
  const {n,points}=pattern;
  const boxes=points.flatMap(([x,y])=>{
    const right=points.find(([u,v])=>v===y&&u>x);
    const below=points.find(([u,v])=>u===x&&v>y);
    return right&&below?[{x,y,w:right[0]-x,h:below[1]-y}]:[];
  });
  return <svg viewBox={[-0.8,-0.8,n+0.6,n+0.6].join(" ")} role="img" aria-label={n+" by "+n+" grid with "+points.length+" points forming "+boxes.length+" rectangles"}>
    {Array.from({length:n},(_,i)=><path key={i} d={`M0 ${i}H${n-1} M${i} 0V${n-1}`} stroke="var(--line-2)" strokeWidth=".75" vectorEffect="non-scaling-stroke"/>)}
    {boxes.map(({x,y,w,h},i)=>{
      const color=colors[i%colors.length];
      return <g key={x} fill={color}>
        <rect x={x} y={y} width={w} height={h} fillOpacity=".05" stroke={color} strokeWidth="1.75" vectorEffect="non-scaling-stroke"/>
        {[x,x+w].flatMap(u=>[y,y+h].map(v=><circle key={u+"-"+v} cx={u} cy={v} r={Math.min(.28,.019*n)} stroke="var(--ink-1)" strokeWidth="1.5" vectorEffect="non-scaling-stroke"/>))}
      </g>;
    })}
  </svg>;
}

export default function Campaign(){
  const [index,setIndex]=useState(8);
  const [candidate,setCandidate]=useState<Pattern|null>(null);
  const [message,setMessage]=useState("");
  const [part,setPart]=useState("0");
  const pattern=candidate??gallery[index];
  const valid=/^(?:[0-9]|1[0-5])$/.test(part);
  const command="python3 scripts/research/rectangles.py --search 28 --parts 16 --part "+part;
  function move(delta:number){
    setCandidate(null);setMessage("");setIndex(i=>(i+delta+gallery.length)%gallery.length);
  }
  async function inspect(f:File){
    setCandidate(null);
    try{
      if(f.size>100000) throw Error("Use a JSON file under 100 KB.");
      const result=check(JSON.parse(await f.text()));
      setCandidate(result.pattern);
      setMessage(result.known?"Valid pattern. This matches one of the 15 examples.":"Valid pattern outside this catalogue. Request independent review before claiming a discovery.");
    }catch(e){setMessage(e instanceof SyntaxError?"Invalid JSON. Try the example file.":e instanceof Error?e.message:"Cannot read this file.")}
  }
  const draft=new URLSearchParams({title:"Hidden Lemma 01 · Rectangle search",body:"Grid size and symmetry assumptions\n\nCommand or proof\n\nEvidence and reproducible files\n\nIndependent checks and limitations\n"});
  return <div className={s.page}>
    <header className={s.head}><h1>Discovery</h1><a href="/research/benchmarks">AI benchmarks →</a></header>
    <section className={s.hero}>
      <div>
        <p className={s.kicker}>Hidden Lemma Project · Geometry</p>
        <h2>Can you find a 16th pattern?</h2>
        <p>Place two dots in every row and column of a square grid. No three dots can lie on a straight line, even at a shallow angle.</p>
        <p>Now connect each dot to its neighbors in the same row and column. Every loop must be a rectangle.</p>
        <p>Achim Flammenkamp’s June 2026 note lists <strong>15 patterns</strong> after counting rotations and reflections only once. A different valid pattern would disprove his proposed count.</p>
        <div className={s.sourceLinks}><a className={s.action} href="#check">Check a pattern</a><a href="#search">Join the search ↓</a></div>
      </div>
      <figure className={s.gallery}>
        <Board pattern={pattern}/>
        <figcaption>
          <button type="button" aria-label="Previous pattern" onClick={()=>move(-1)}>←</button>
          <span aria-live="polite">{candidate?"Your pattern":"Example "+(index+1)+" of "+gallery.length}<br/><small>{pattern.n} × {pattern.n} · {pattern.n/2} rectangles</small></span>
          <button type="button" aria-label="Next pattern" onClick={()=>move(1)}>→</button>
        </figcaption>
      </figure>
    </section>
    <section id="check" className={s.block}>
      <h2>Check a pattern</h2>
      <p>Download an example and edit the coordinates, starting at zero. Your file stays in this browser. The checker tests the geometry and all eight rotations and reflections.</p>
      <div className={s.sourceLinks}>
        <a href={file({n:pattern.n,points:pattern.points})} download="pattern.json">Download example ↓</a>
        <label className={s.choose}>Check JSON file<input type="file" accept=".json,application/json" onChange={e=>{const f=e.target.files?.[0];e.target.value="";if(f)void inspect(f)}}/></label>
        <a href={queue+"/new?"+draft}>Draft a result on GitHub ↗</a>
      </div>
      <p role="status">{message}</p>
    </section>
    <section className={s.block}>
      <h2>How two ideas narrow the search</h2>
      <p><a href={task.sources[0].url}>Flammenkamp’s note</a> turns the dots into rectangles. <a href={task.sources[1].url}>Thomas Prellberg’s paper</a> uses rotation to reduce the search for grid patterns. We combined those ideas to study patterns that look the same after a quarter turn.</p>
      <h3>Why a 26 × 26 grid needs a centered square</h3>
      <p>There are 52 dots, hence 13 rectangles. Rotating the board groups rectangles into sets of one, two or four. Since 13 is odd, at least one rectangle must rotate onto itself. That requires a square centered on the board.</p>
      <p>Two centered squares would put four dots on one diagonal. So there must be <strong>exactly one</strong>. This argument only applies to patterns with quarter-turn symmetry.</p>
    </section>
    <section className={s.block} id="search">
      <h2>Join the search</h2>
      <p>Our code checked all 15 examples and searched every even grid size from 2 to {runs[runs.length-1].n} under quarter-turn symmetry. It found {runs.reduce((sum,r)=>sum+r.classes,0)} known patterns and no additional ones. The known 26 × 26 and 28 × 28 examples have reflection symmetry. They fall outside this search.</p>
      <p>The next run tests 28 × 28 grids with quarter-turn symmetry. Choose one of 16 search partitions. Download the kit, unzip it and run the command in the <code>open-swarm</code> folder with Python 3.9 or later.</p>
      <label>Partition (0–15) <input className={s.part} type="number" min="0" max="15" value={part} onChange={e=>setPart(e.target.value)}/></label>
      {valid?<Cmd key={part} lines={[command]} name="Copy search command"/>:<p>Choose a whole number from 0 to 15.</p>}
      <div className={s.sourceLinks}>
        <a href="/research/research-kit.zip" download>Download research kit ↓</a>
        {valid&&<a href={file({...task,command,partition:Number(part),parts:16})} download="hidden-lemma.json">Agent task ↓</a>}
        <a href={file(runs)} download="search.json">Search results ↓</a>
      </div>
      <p className={s.note}>Choosing a partition doesn’t reserve it. Report the command, output and any incomplete work. A candidate needs a second check and a search for prior work.</p>
    </section>
  </div>;
}
