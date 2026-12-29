import report from "../scores.json";
import data from "../data.json";
import s from "./Results.module.css";

export const metadata={title:"Can three models beat one simple rule? · PatientFlowBench"};
const arms=[report.morning,report.history,report.shuffled];
const entries=[
  ["baseline","Historical rule"],["qwen","Qwen 2.5 · 1.5B"],["smol","SmolLM2 · 1.7B"],["llama","Llama 3.2 · 1B"],
  ["majority","Three-model vote"],["review","Vote after review"],
] as const;
const panels=[
  ["qwenSmol","Qwen + SmolLM2"],["qwenLlama","Qwen + Llama"],["smolLlama","SmolLM2 + Llama"],["unanimous","All three"],
] as const;

export default function Results(){
  const h=report.history;
  const best=Math.max(...arms.flatMap(a=>entries.slice(1).map(([key])=>a.scores[key].hits)));
  return <article className={s.page}>
    <nav><span>Montréal · 19 mornings · 17 ERs</span><a href="/research/noon">Try the challenge →</a></nav>
    <h1>Can three models beat one simple rule?</h1>
    <p>The task was to pick the ER whose waiting count would grow most from 8 am to noon. Always picking the site with the largest average increase over 85 earlier mornings scored <strong>{h.scores.baseline.hits} out of 19</strong>. The best model or voting result across all three tests was <strong>{best} out of 19</strong>.</p>
    <h2>Correct picks out of 19</h2>
    <table>
      <thead><tr><th scope="col">Method</th><th scope="col">8 am only</th><th scope="col">With history</th><th scope="col">Shuffled</th></tr></thead>
      <tbody>{entries.map(([key,label])=><tr key={key}><th scope="row">{label}</th>{arms.map((a,i)=><td key={i}>
        {a.scores[key].hits}<span className={s.track}><i style={{width:(100*a.scores[key].hits/19)+"%"}}/></span>
      </td>)}</tr>)}</tbody>
    </table>
    <p>Every model saw the date, site names and 8 am counts. The second test added each site’s historical average increase. The third shuffled those same rows. The historical rule always used the training data. Any site tied for the largest increase counted as correct.</p>
    <h2>Review increased agreement. Did it help?</h2>
    <p>With historical averages, at least two models agreed on <strong>{data.days.length-h.ties} of 19</strong> mornings before review and <strong>{data.days.length-h.reviewTies} of 19</strong> afterward. Correct group predictions fell from {h.scores.majority.hits} to {h.scores.review.hits}.</p>
    <p>With history, all three models picked different sites on <strong>{h.ties} mornings</strong>. When that happened, the vote defaulted to Qwen. In a second round each model saw the anonymous first votes, including its own, and voted again. The models split three ways {h.reviewTies} times after review.</p>
    <p>Review corrected {h.fixed} mistake and turned {h.lost} correct picks into misses. The first vote used three calls per date and the second round brought the total to six. The first vote was never unanimous in any of the three tests.</p>
    <h2>What if a panel only answers when everyone agrees?</h2>
    <p>Each cell shows correct picks divided by dates answered. A dash means the panel skipped every date.</p>
    <table><thead><tr><th scope="col">Panel</th><th scope="col">8 am only</th><th scope="col">With history</th><th scope="col">Shuffled</th></tr></thead>
    <tbody>{panels.map(([key,name])=><tr key={key}><th scope="row">{name}</th>{arms.map((a,i)=>{
      const v=a.scores[key];
      return <td key={i}>{v.answered?v.hits+" / "+v.answered:"—"}</td>;
    })}</tr>)}</tbody></table>
    <h2>Replay the scores</h2>
    <p>We ran three local 4-bit instruction models with llama.cpp. Each returned one letter, with no tools or written reasoning. The voting simulation used 342 calls across the same 19 dates. This small public test cannot establish how other models or tool-using agents would perform.</p>
    <a href="/research/flow/noon-results.zip" download>Download prompts, votes, data and scorer ↓</a>
    <p>After unzipping, use Python 3.9 or later to score the recorded answers offline.</p>
    <pre>python3 grade_noon.py recordings montreal.csv</pre>
    <p>Source · Québec MSSS via <a href={"https://github.com/Arephan/quebec-er-wait-times/tree/"+data.revision}>the Arephan archive</a>, <a href="https://creativecommons.org/licenses/by/4.0/">CC BY 4.0</a>. Open Swarm paired the counts and scored the predictions.</p>
  </article>;
}
