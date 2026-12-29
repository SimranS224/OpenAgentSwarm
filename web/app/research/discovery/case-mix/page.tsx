import { Demo } from "./Demo";
import s from "./study.module.css";
import results from "./results.json";

const title = "Three models voted. The same letter won every time.";
const description = "A hospital comparison scored 50% by accuracy and 0% when we checked both labelings. Swap A and B to see why.";
export const metadata = {
  title, description,
  openGraph: { title, description, images: ["https://open-swarm-research.vercel.app/research/mix-card.png"] },
  twitter: { card: "summary_large_image", title, description, images: ["https://open-swarm-research.vercel.app/research/mix-card.png"] },
};

const names = ["Qwen 2.5 · 1.5B","SmolLM2 · 1.7B","Llama 3.2 · 1B","Majority"];
const views = [results.original.counts,results.original.rates,results.original.score];

export default function Page(){
  const total=(i:number)=>views.reduce((sum,v)=>sum+v.b[i],0);
  return <main className={s.page}>
    <header><a href="/research/discovery">← Discovery</a><span>Open Swarm · Synthetic hospital data</span></header>
    <h1>{title}</h1>
    <p className={s.intro}>Which hospital would have fewer long waits with the same mix of patients? The three-model vote picked <strong>B on all {total(3)} prompts</strong>, even when we gave it the final percentages.</p>
    <Demo/>
    <p>Cedar had a lower long-wait rate in both groups. Its rates were 21% for routine visits and 64% for complex visits. Maple’s were 28% and 71%. Give each group half the weight and Cedar wins by 7 percentage points.</p>
    <h2>How a 50% score hid a broken vote</h2>
    <p>Qwen and SmolLM2 always picked B. Llama always picked A. We ran 48 scenarios with two patient mixes and three ways of showing the numbers. Each comparison appeared twice with A and B reversed. The vote got 288 answers right out of 576. It got <strong>both versions right in 0 of 288 pairs</strong>.</p>
    <table>
      <caption>Number of B votes out of 192 per column</caption>
      <thead><tr><th>Model</th><th>Counts</th><th>+ Rates</th><th>Final %</th></tr></thead>
      <tbody>{names.map((name,i)=><tr key={name}><td>{name}</td>{views.map((v,j)=><td key={j}>{v.b[i]}</td>)}</tr>)}</tbody>
    </table>
    {results.voteChanges!=null && <p>In a follow-up we changed “Reply A or B” to “Reply B or A.” The majority changed on {results.voteChanges} of 576 prompts. The models copied a requested letter on {results.echo} of 48 control prompts, but got only {results.numbers} of 96 simple number comparisons right. The difficulty showed up even without hospital data.</p>}
    <h2>What we changed</h2>
    <p>The new vote check swaps the labels and asks again. If the two votes point to different hospitals, it withholds the answer. Here it rejected every pair. That doubles the calls and leaves no predictions, so accuracy alone would be misleading.</p>
    <p>For this task we can check the math directly. Two scripted Open Swarm workers calculated the group rates. A third combined them after review. All 224 rows passed an independent arithmetic check, including 32 extra cases with ties or conflicting group rankings. A single Python script also passed.</p>
    <h2>Run the experiment</h2>
    <p>The models got one A/B token each at temperature zero, with no tools or explanation. These are three small quantized models under one decoding setup. The repeated views share the same 48 scenarios. This tests a voting procedure, and tells us little about how a tool-using research agent would perform.</p>
    <p>The downloadable Harbor task asks for a CSV with both rates and the winner. It passed static checks and local script tests. Container execution is unverified.</p>
    <div className={s.links}>
      <a download href="/research/case-mix.zip">Task, code and votes ↓</a>
      <a href="/research/propose">Import a task →</a>
      <a href="/research/noon/results">Real ER forecasts →</a>
    </div>
  </main>
}
