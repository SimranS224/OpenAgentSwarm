import { IntentLink } from "@/components/IntentLink";
import { categories, queue } from "@/lib/researchCredits";
import st from "@/components/research/ResearchWorkspace.module.css";

export const metadata = { title: "Contributor credit policy" };
export default function Policy() {
  const compute = new URLSearchParams({title:"[Compute request] ",body:"Task link: \nBaseline: \nExpected output and verification: \nHardware and hours: \nMaximum cost: \nAvailable sponsor, if any: \n"});
  return <div className="wrap"><article className={st.workspace}>
    <header className={st.hero}><div><p className={st.eyebrow}>Research / Pilot v1</p><h1>Contributor credit policy</h1>
      <p className={st.intro}>Credit follows reviewed work. Share an artifact that someone else can check, including when a result contradicts the original claim.</p>
    </div><IntentLink className="btn" href="/research/contributors#estimate">Estimate a share →</IntentLink></header>
    <div className={st.manual}>
      <section><h2>What qualifies</h2>
        <div className={st.tableScroll}><table className={st.evidenceTable}>
          <thead><tr><th scope="col">Accepted contribution</th><th scope="col">CRediT role</th><th scope="col">Credits</th></tr></thead>
          <tbody>{categories.map(c=><tr key={c.id}><th scope="row">{c.label}</th><td>{c.role}</td><td>{c.units/4}</td></tr>)}</tbody>
        </table></div>
        <p>Ideas, ordinary submissions, automated runs and routine approvals earn zero. A substantive review documents a specific issue or independent check that changes the evidence or decision. Review credit applies whether the recommendation is acceptance or rejection.</p>
        <p>Each distinct deliverable earns one award, divided equally among its contributors. A task’s bundled verifier, minor revisions and duplicate reports cannot earn a second award. A reusable data pipeline must independently recreate the release from documented sources.</p>
      </section>
      <section><h2>From request to public record</h2>
        <ol className={st.steps}>
          <li>Use the <IntentLink href="/research/contributors#estimate">credit request form</IntentLink> after review. Link the PR or substantive review. Confirm names, roles, equal split and consent to public attribution. ORCID and DOI links are optional.</li>
          <li>An independent reviewer checks the artifact, prior awards and conflicts. A maintainer outside the credited team records a reasoned decision. The directory updates after the ledger change is reviewed and published.</li>
          <li>Dispute a split or request a correction in the <a href={queue}>issue queue</a>. Link the decision and evidence. A different maintainer should handle the appeal. Corrected or withdrawn awards change the totals.</li>
        </ol>
        <p>Formal approvals are pending reviewer appointments. Public requests can be drafted now. Contributions are described with <a href="https://credit.niso.org/">CRediT roles</a>. Profiles link existing identifiers and do not issue DOIs.</p>
      </section>
      <section><h2>Two paths to authorship</h2>
        <p><strong>Project paper.</strong> Credits accumulate across releases. At one credit, the team should invite you to help analyze results and write or critically revise the manuscript. Maintain your contribution through submission and help investigate failures.</p>
        <p><strong>Discovery papers.</strong> Each team assesses intellectual contributions to that finding separately. Discuss author order early. A contributor who made a substantial contribution may request participation at any credit level.</p>
        <p>For both paths, follow the venue’s rules. Our starting point is the <a href="https://www.icmje.org/recommendations/browse/roles-and-responsibilities/defining-the-role-of-authors-and-contributors.html">ICMJE criteria</a>. Authors contribute substantially, write or critically revise the paper, approve the final version and accept accountability. No score guarantees authorship, ordering or publication.</p>
      </section>
      <section><h2>Reviewer roles and compute</h2>
        <p>Demonstrate relevant expertise with a public review and a calibration example. Consistent reviews can support a senior reviewer nomination. Maintainers appoint reviewers separately. Credits cannot grant voting rights, approve work or be redeemed for money.</p>
        <p>Compute requests help identify demand. No funding pool or automatic allocation is active. Wait for explicit sponsorship before incurring costs.</p>
        <a href={queue+"/new?"+compute}>Draft a compute request ↗</a>
      </section>
    </div>
  </article></div>;
}
