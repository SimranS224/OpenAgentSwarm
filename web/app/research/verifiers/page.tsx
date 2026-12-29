import type { Metadata } from "next";
import { IntentLink } from "@/components/IntentLink";
import { VerifierSubmissionForm } from "@/components/research/SubmissionForms";
import st from "@/components/research/ResearchWorkspace.module.css";

export const metadata: Metadata = { title: "Submit a verifier", alternates: { canonical: "/research/verifiers" } };

/** Prepare a verifier package for repository review, without running public code. */
export default function Verifiers() {
  return <div className="wrap"><section className={st.workspace}>
    <header className={st.hero}><div><p className={st.eyebrow}><IntentLink href="/research">Research</IntentLink> / Verifiers</p><h1>Submit a verifier</h1><p className={st.intro}>Check a verifier manifest and optional verdicts locally. Start with an example or upload your own JSON.</p></div></header>
    <p className={st.notice}>Files stay in your browser. No verifier code runs here.</p>
    <VerifierSubmissionForm />
  </section></div>;
}
