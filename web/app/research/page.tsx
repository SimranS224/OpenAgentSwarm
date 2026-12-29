import type { Metadata } from "next";
import { IntentLink } from "@/components/IntentLink";
import { TaskIndex } from "@/components/research/TaskIndex";
import audit from "@/data/research/shark-olfaction/report.json";
import st from "@/components/research/ResearchWorkspace.module.css";

export const metadata: Metadata = {
  title: "Research tasks",
  description: "Simulation and biology tasks with published sources, available inputs, deliverables and review criteria.",
  alternates: { canonical: "/research" },
};

export default function ResearchDesk() {
  return <div className="wrap"><section className={st.workspace} aria-labelledby="desk-heading">
    <header className={st.hero}><div>
      <h1 id="desk-heading">Research tasks</h1>
      <p className={st.intro}>Pick a task to see the inputs and review criteria.</p>
    </div><IntentLink className="btn primary" href="/research/propose">+ Propose a task</IntentLink></header>
    <TaskIndex />
    <p className={st.intro}>Shark RNA-seq audit · {audit.resolved} of {audit.requested} cited runs resolved. <IntentLink href="/research/records#audit-heading">See run records →</IntentLink></p>
  </section></div>;
}
