import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { IntentLink } from "@/components/IntentLink";
import { JobProposal } from "@/components/research/SubmissionForms";
import { researchLeads } from "@/lib/researchLeads";
import st from "@/components/research/ResearchWorkspace.module.css";

export const metadata: Metadata = { title: "Review a swarm job", alternates: { canonical: "/research/propose" } };

/** Screen the work plan before a maintainer approves a pilot. */
export default async function Propose({ searchParams }: { searchParams: Promise<{ task?: string | string[] }> }) {
  const { task } = await searchParams;
  if (task && (typeof task !== "string" || !researchLeads.some((l) => l.id === task))) notFound();
  return <div className="wrap"><section className={st.workspace}>
    <header className={st.hero}><div><p className={st.eyebrow}><IntentLink href="/research">Research</IntentLink> / Job proposals</p><h1>Is this a swarm job?</h1><p className={st.intro}>Describe the question and how to check the answer. Save a draft at any point or check your plan before submitting.</p></div></header>
    <JobProposal key={typeof task === "string" ? task : "new"} task={typeof task === "string" ? task : undefined} />
  </section></div>;
}
