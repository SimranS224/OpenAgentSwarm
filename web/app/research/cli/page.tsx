import { Cmd } from "@/components/Cmd";
import { IntentLink } from "@/components/IntentLink";
import st from "@/components/research/ResearchWorkspace.module.css";
import { SubmissionExample } from "./SubmissionExample";

export const metadata = { title: "Research submission CLI", description: "Preview a research proposal, verifier or Harbor task locally and request public review." };

export default function CliPage() {
  return <div className="wrap"><article className={st.workspace}>
    <header className={st.hero}>
      <div><p className={st.eyebrow}>OpenAgentSwarm / Contributor tools</p>
        <h1>Research submission CLI</h1>
        <p className={st.intro}>Check a submission on your machine. When the preview looks right, send it to the research team for public review.</p>
      </div>
      <a className="btn primary" href="/research/swarm-submit.mjs" download>Download swarm-submit.mjs ↓</a>
    </header>
    <div className={st.manual}>
      <section><h2>1. Get the CLI</h2>
        <p>Use Node.js 20.9 or newer. Download the file above or run these commands in a fresh folder.</p>
        <Cmd lines={["curl -fsSLO https://open-swarm-research.vercel.app/research/swarm-submit.mjs", "node swarm-submit.mjs --help"]} name="Copy CLI setup" />
      </section>
      <SubmissionExample />
      <section><h2>3. Request review</h2>
        <p>Public feedback is open. Formal approvals are pending reviewer appointments. Check the preview for private data, especially prompts and test fixtures. Look for duplicates in the <a href="https://github.com/SimranS224/OpenAgentSwarm/issues">public review queue ↗</a>.</p>
        <p>Sign in with the <a href="https://cli.github.com/">GitHub CLI</a> using <code>gh auth login</code>. Repeat your preview command with <code> --send</code> at the end. GitHub creates a public issue under your account and returns its link.</p>
        <p>Include implementation files and evidence in a follow-up pull request. Reviewers still need to inspect the source and reproduce the checks.</p>
        <IntentLink href="/research/contribute">Read the contribution guide →</IntentLink>
      </section>
    </div>
  </article></div>;
}
