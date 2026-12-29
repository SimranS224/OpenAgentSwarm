import { notFound } from "next/navigation";
import { IntentLink } from "@/components/IntentLink";
import { categoryFor, portfolio, queue } from "@/lib/researchCredits";
import st from "@/components/research/ResearchWorkspace.module.css";
import { ledger } from "../../ledger";

export default async function Portfolio({params}: {params: Promise<{login:string}>}) {
  const entry = portfolio(ledger, (await params).login);
  if (!entry?.awards.length) notFound();
  const {profile, earned, eligible, awards} = entry;
  const request = new URLSearchParams({ title: "Project paper participation", body: `Contributor: ${profile.login}\nEvidence of intellectual contribution: \nProposed manuscript section or revision: \n` });
  return <div className="wrap"><article className={st.workspace}>
    <IntentLink className={st.taskAction} href="/research/contributors">← Contributors</IntentLink>
    <header className={st.hero}><div><h1>{profile.name}</h1>
      <div className={st.sourceLinks}><a href={"https://github.com/" + profile.login}>@{profile.login} ↗</a>
      {profile.orcid && <a href={"https://orcid.org/" + profile.orcid}>ORCID {profile.orcid} ↗</a>}</div></div>
      <a className="btn" download={profile.login + "-contributions.json"} href={"data:application/json;charset=utf-8," + encodeURIComponent(JSON.stringify({policy:"pilot-v1",profile,awards:awards.map(a=>({...a,role:categoryFor(a.category).role,credit:categoryFor(a.category).units/4/a.people.length}))},null,2))}>Download record</a>
    </header>
    <section className={st.sourceCard}>
      <h2>Project paper · {Number(earned.toFixed(4))} credits</h2>
      <progress className={st.creditBar} aria-label="Project paper invitation threshold" max={1} value={Math.min(earned,1)} />
      <p>{eligible ? "Invitation threshold reached. Contact the writing team to coordinate manuscript work." : "Working toward the one-credit invitation threshold."} Authorship requires a separate review.</p>
      <div className={st.sourceLinks}><IntentLink className={st.taskAction} href="/research/contributors/policy">Authorship criteria →</IntentLink>
      <a className={st.taskAction} href={queue + "/new?" + request}>Request manuscript participation ↗</a></div>
    </section>
    <div className={st.deskGrid}>{awards.map(a => {
      const category = categoryFor(a.category);
      return <section key={a.artifact} className={st.sourceCard}>
        <p className={st.eyebrow}>{category.label}</p><h2>{a.title}</h2>
        <p>CRediT · {category.role}</p><p>{category.units / 4} credits shared by {a.people.map(p=>"@"+p).join(", ")}</p>
        <ul className={st.roleTasks}><li><a href={a.artifact}>Artifact ↗</a></li><li><a href={a.decision}>Credit decision ↗</a></li>
        {a.doi && <li><a href={"https://doi.org/"+a.doi}>DOI {a.doi} ↗</a></li>}</ul>
      </section>;
    })}</div>
  </article></div>;
}
