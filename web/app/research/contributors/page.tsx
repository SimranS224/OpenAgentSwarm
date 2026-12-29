import { IntentLink } from "@/components/IntentLink";
import { portfolio, queue } from "@/lib/researchCredits";
import st from "@/components/research/ResearchWorkspace.module.css";
import { Estimator } from "./Estimator";
import { ledger } from "./ledger";

export const metadata = { title: "Research contributors" };
export default function Contributors() {
  const people = ledger.profiles.map(p => portfolio(ledger, p.login)!).filter(p => p.awards.length).sort((a,b) => a.profile.name.localeCompare(b.profile.name));
  return <div className="wrap"><article className={st.workspace}>
    <header className={st.hero}><div><p className={st.eyebrow}>Research / Credit pilot</p>
      <h1>Contributors</h1><p className={st.intro}>Follow the work behind each result. Every recorded contribution links to an artifact, a credit decision and the people who did the work.</p>
    </div><IntentLink className="btn" href="/research/contributors/policy">Credit policy →</IntentLink></header>
    <div className={st.deskGrid}>
      <div><section className={st.sourceCard}>
        <h2>Contribution ledger</h2>
        {people.length ? <ul className={st.roleTasks}>{people.map(({profile,earned}) => <li key={profile.login}>
          <IntentLink href={"/research/contributors/people/" + profile.login}>{profile.name} · @{profile.login} · {Number(earned.toFixed(4))} credits →</IntentLink>
        </li>)}</ul> : <><p>No reviewed credits yet. Profiles appear here once maintainers record the first award. Demo swarm activity earns no credit.</p>
        <IntentLink className={st.taskAction} href="/research/roles">Find a contribution →</IntentLink></>}
      </section>
      <div className={st.manual}><section>
        <h2>Path to the project paper</h2>
        <p><strong>1 credit</strong> is the pilot threshold for a manuscript invitation. A shared task earns half a credit each for two contributors. An independent replication can earn another half.</p>
        <p>Authors must contribute intellectually, draft or revise the paper, approve the final text and accept responsibility. Each discovery paper has its own author list.</p>
        <a href={queue}>Browse public review requests ↗</a>
      </section></div></div>
      <Estimator />
    </div>
  </article></div>;
}
