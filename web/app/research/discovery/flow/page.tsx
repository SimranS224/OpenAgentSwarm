import Capacity from "./Capacity";
import {Visualizer} from "../Visualizer";
import s from "../Flow.module.css";

export const metadata={title:"Where do 72 minutes go? · PatientFlowBench",description:"Compare 35 simulated ER layouts and see how two tied plans affect individual patients."};

export default function FlowStudy(){
  return <article className={s.page}>
    <nav><span>PatientFlowBench · Simulation</span><a href="/research/discovery">Québec forecast</a><a href="#visualizer">Original replay</a></nav>
    <h1>Two ER layouts saved 72 minutes. Who waited longer?</h1>
    <p>Nine patients arrived together. Of 35 ways to split eight service slots, two cut total waiting from 180 to 108 minutes. That’s a 40% reduction. Switch between A and B and follow patient 1.</p>
    <Capacity/>
    <h2>Why the tie matters</h2>
    <p>Both layouts added a second reception slot. The 43-minute layout moved a triage slot to the doctor station. Patient 1 then waited three minutes for triage while another patient with the same priority went first. The 44-minute layout kept both triage slots. Nobody waited longer than in the original allocation.</p>
    <p>Space arrivals five minutes apart and the original layout already has zero waiting. The improvement depends on the burst of arrivals.</p>
    <h2>What we held constant</h2>
    <p>Every visit has 5 minutes at reception, 3 in triage, 10 with a doctor and 1 in X-ray. Waiting excludes those 19 minutes. Each station has at least one slot. Slots are abstract capacity units. Staff qualifications and costs are outside this model.</p>
    <p>We used the <a href="https://github.com/ER-Visualizer/Visualizer/tree/7aa0f88b91dce04b3811e4fe8d6cfa5004579c77">visualizER engine</a> and its nine sample patients. We removed the direct triage-to-X-ray branch for this comparison so each patient receives each step exactly once. Equal-priority ordering can affect individual results. This is a toy simulation, separate from the Québec data.</p>
    <a href="/research/flow/capacity.zip" download>Download all 70 runs and reproduction scripts ↓</a>
    <Visualizer/>
    <a href="/research/discovery/queues">Explore the separate 840-visit simulation →</a>
  </article>;
}
