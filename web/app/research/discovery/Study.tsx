import study from "@/data/research/discovery/order-study.json";
import s from "./Discovery.module.css";
import { Cmd } from "@/components/Cmd";

const percent=(n:number,d:number)=>d?(100*n/d).toFixed(1)+"%":"—";
export default function Study(){
  const {arms,interval,delta,changed,correct}=study.scores;
  return <section id="order-method" className={s.field}>
    <h3>Answer order</h3>
    <div className={s.tableScroll}><table className={s.evidenceTable}>
      <caption>We paired the same answers two ways. Each question appeared in four orders.</caption>
      <thead><tr><th>Order</th><th>Both right</th><th>Same mistake</th><th>Disagree</th><th>Error rate when agreed</th></tr></thead>
      <tbody>{Object.entries(arms).map(([arm,r])=><tr key={arm}>
        <th scope="row">{arm==="shared"?"Shared":"Rotated"}</th><td data-label="Both right">{r.approved-r.wrong}</td><td data-label="Same mistake">{r.wrong}</td>
        <td data-label="Disagree">{r.total-r.approved}</td><td data-label="Error rate when agreed">{percent(r.wrong,r.approved)}</td>
      </tr>)}</tbody>
    </table></div>
    <div className={s.finding}>
      <h3>{delta>0?"+":""}{delta.toFixed(1)} percentage points in wrong approvals</h3>
      <p>Rotated minus shared, across all comparisons. The 95% bootstrap interval runs from {interval[0].toFixed(1)} to {interval[1].toFixed(1)} points. {interval[0]<=0 && interval[1]>=0 ? "These observations are consistent with no difference." : "This estimate applies to the sampled questions."}</p>
    </div>
      {study.models.map((model,i)=><p key={model}>{model} answered {correct[i]} of 192 correctly and changed choices on {changed[i]} of 48 questions.</p>)}
      <p>We used the first 48 four-choice questions from the test split. Each model had to choose one letter. We shifted the second model’s menu one step for the rotated pairing. The interval resamples whole questions 10,000 times. Training overlap is possible. This checks order sensitivity in a different setting and leaves the effect of increasing reviewer count open.</p>
      <div className={s.sourceLinks}>
        <a href="https://huggingface.co/datasets/allenai/ai2_arc">ARC dataset ↗</a>
        <a download="order-study.json" href={"data:application/json;charset=utf-8,"+encodeURIComponent(JSON.stringify(study,null,2))}>Download choices ↓</a>
        <a download href="/research/research-kit.zip">Replay kit ↓</a>
      </div>
      <Cmd lines={["python3 scripts/research/order_study.py"]} name="Copy answer order replay command"/>
  </section>;
}
