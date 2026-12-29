import { IntentLink } from "@/components/IntentLink";
import { researchLeads } from "@/lib/researchLeads";
import { researchRoles } from "@/lib/researchRoles";
import st from "@/components/research/ResearchWorkspace.module.css";

export const metadata = { title: "Research roles", description: "Choose a contribution and see the tasks that need it." };

export default function Roles() {
  return <div className="wrap"><article className={st.workspace}>
    <header className={st.hero}><div><p className={st.eyebrow}>Research / Roles</p>
      <h1>Choose a contribution</h1>
      <p className={st.intro}>Pick a role to see what to deliver for a specific task. You can contribute in several ways. Leave independent reproduction to someone who did not produce the original result.</p>
    </div><IntentLink className="btn" href="/research/contributors">How credit works →</IntentLink></header>
    <h2>Open to everyone</h2>
    <div className={st.deskGrid}>{researchRoles.map(role =>
      <section key={role.id} className={st.sourceCard}>
        <h3>{role.label}</h3><p>{role.summary}</p>
        <ul className={st.roleTasks}>{researchLeads.filter(lead => Object.hasOwn(role.work, lead.id)).map(lead =>
          <li key={lead.id}><IntentLink href={`/research/contribute?task=${lead.id}&role=${role.id}`}>{lead.title} →</IntentLink></li>)}</ul>
      </section>)}
      <section className={st.sourceCard}><h3>Have a different question?</h3><p>Start with a source, a baseline and a check someone else can repeat.</p>
        <IntentLink href="/research/propose" className={st.taskAction}>Propose a task →</IntentLink></section>
    </div>
    <section className={st.field}><h2>Review and approval</h2>
      <p className={st.notice}>These roles require project authorization. Choosing a contribution here grants no approval or voting rights.</p>
      <ul className={st.steps}>
        <li><strong>Domain reviewer</strong> checks the question, evidence, difficulty and whether a swarm would help.</li>
        <li><strong>Technical reviewer</strong> checks reproducibility, test coverage, isolation and failure cases.</li>
        <li><strong>Maintainer</strong> makes the release decision after two different people complete the domain and technical reviews.</li>
      </ul>
      <p className={st.notice}>The PR author cannot approve their own submission. The research fork still needs designated reviewers before formal approvals can begin.</p>
    </section>
  </article></div>;
}
