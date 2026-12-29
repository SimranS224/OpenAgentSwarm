import study from "@/data/research/discovery/reviewers.json";
import { Cmd } from "@/components/Cmd";
import s from "./Discovery.module.css";

export default function Voters() {
  const {fixed,broken,ties,scores,paired_p} = study.result;
  const pair = scores["Qwen + SmolLM2"];
  const all = scores.Unanimous;
  return <section id="voting-method" className={s.field}>
    <h3>Model voting</h3>
    <div className={s.tableScroll}>
      <table className={s.evidenceTable}>
        <caption>“Deferred” means the models disagreed and the group gave no answer.</caption>
        <thead><tr><th scope="col">Decision rule</th><th scope="col">Right</th><th scope="col">Wrong</th><th scope="col">Deferred</th><th scope="col">Accuracy on answers</th></tr></thead>
        <tbody>{Object.entries(scores).map(([rule,r])=>
          <tr key={rule}><th scope="row">{rule}</th><td data-label="Right">{r.right}</td><td data-label="Wrong">{r.wrong}</td><td data-label="Deferred">{r.deferred}</td>
            <td data-label="Accuracy on answers">{r.right+r.wrong ? (100*r.right/(r.right+r.wrong)).toFixed(1)+"%" : "—"}</td></tr>
        )}</tbody>
      </table>
    </div>
    <div className={s.finding}>
      <h3>What unanimity costs</h3>
      <p>Adding Llama to the Qwen and SmolLM2 pair blocked {pair.wrong-all.wrong} wrong answers and {pair.right-all.right} correct ones. The three models still agreed on {all.wrong} wrong answers.</p>
    </div>
    <p>Voting corrected {fixed} of Qwen’s mistakes and overturned {broken} correct answers. We used Qwen’s answer for the {ties} three-way ties.</p>
    <p>Each model picked one of four answers. All three saw the choices in the same order. We rotated the choices across questions so that each order appeared 25 times. The questions are public and may have appeared in training.</p>
      <p>The exact paired test for majority versus Qwen gives p = {paired_p.toFixed(3)}. The majority rule uses three calls per question. This experiment compares voting rules at different costs. It has not been independently replicated.</p>
      <div className={s.sourceLinks}>
        <a href={study.source}>Original questions ↗</a>
        <a download="reviewers.json" href={"data:application/json;charset=utf-8,"+encodeURIComponent(JSON.stringify(study,null,2))}>Download all 300 votes ↓</a>
        <a href="/research/research-kit.zip" download>Download replication kit ↓</a>
      </div>
      <Cmd lines={["python3 scripts/research/reviewers.py"]} name="Copy three-model replay command"/>
  </section>;
}
