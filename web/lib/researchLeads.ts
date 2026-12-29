import type { ResearchDraft } from "./research";

/** A research task with input requirements and review criteria. */
export type ResearchLead = {
  id: string;
  title: string;
  source: { label: string; url: string };
  status: "Ready" | "Needs data" | "Needs holdout";
  skills: string;
  compute: string;
  start: string;
  inputs: string;
  deliverables: string[];
  swarmFit: {
    label: "Single worker first" | "Blocked" | "Needs pilot";
    reason: string;
    inputs: "ready" | "blocked" | "unknown";
    mode: "parallel" | "independent-review" | "sequential";
    units: string;
    combine: string;
  };
  draft: ResearchDraft;
};

/** Published sources and concrete tasks; assignment happens in the contributor's issue or swarm. */
export const researchLeads: ResearchLead[] = [
  {
    id: "shark-metadata", title: "Resolve two shark RNA-seq records",
    source: { label: "Claude Conjectures #22", url: "https://conjectures.claude.com/genome-gazing/22" },
    status: "Ready", skills: "Python, archive metadata", compute: "CPU; no sequence downloads",
    swarmFit: { label: "Single worker first", reason: "Two unresolved records are a small deterministic lookup. Run the script baseline before adding agents.", inputs: "ready", mode: "sequential", units: "Reconcile each unresolved accession, then check the crosswalk independently.", combine: "One crosswalk keyed by run accession, preserving archive labels and unresolved fields." },
    start: "Match SRR33286451 and SRR33286464 to their NCBI experiment and BioSample records. Explain why the saved ENA query returned no rows.",
    inputs: "The research kit includes the replay script and ten accessions with eight resolved samples. The raw ENA responses are in data/research/shark-olfaction/raw/.",
    deliverables: ["An accession crosswalk with source URLs and retrieval dates.", "A script and saved responses that reproduce the crosswalk.", "An updated report preserving the original tissue labels and any unresolved fields."],
    draft: {
      question: "Can all ten cited shark RNA-seq runs be matched to archive records?",
      approach: "Replay the ENA snapshot, then check the two unresolved runs against NCBI. Keep archive labels separate from marker-based tissue assignments.",
      baseline: "The saved ten-run manifest and ENA snapshot. From the extracted open-swarm folder, run python3 scripts/research/shark_audit.py --check.",
      test: "Account for each accession with a saved record or a documented gap. A reviewer must reproduce the crosswalk. Count runs and samples separately; do not infer animal counts or receptor function.",
    },
  },
  {
    id: "shark-denominator", title: "Reproduce the shark receptor comparison",
    source: { label: "Claude Conjectures #22", url: "https://conjectures.claude.com/genome-gazing/22" },
    status: "Needs data", skills: "RNA-seq, tabular analysis", compute: "CPU once processed tables are available",
    swarmFit: { label: "Blocked", reason: "The processed abundance tables are missing. A swarm cannot substitute for the baseline inputs.", inputs: "blocked", mode: "parallel", units: "Reproduce each sample's receptor-family totals using a frozen inclusion rule.", combine: "Combine per-sample tables only after their schema, units and family definitions agree." },
    start: "Locate the processed abundance tables and receptor-family assignments. Record their access conditions and versions before starting the comparison.",
    inputs: "The conjecture and run list are linked. Processed abundance tables have not been added to this checkout.",
    deliverables: ["A manifest of the processed tables, or a precise account of missing inputs.", "A script reproducing the published comparison from those tables.", "A sensitivity table varying sample and receptor-family inclusion one rule at a time."],
    draft: {
      question: "How does receptor-family inclusion change the reported abundance comparison?",
      approach: "Reproduce the published calculation first. Fix alternative inclusion rules before evaluating them, then change one rule at a time.",
      baseline: "The sample and receptor-family definitions in Claude Conjectures #22.",
      test: "Trace every reported ratio to input rows and reproduce the baseline. Missing tables are a blocker, not a negative result. Abundance alone does not establish receptor function.",
    },
  },
  {
    id: "copepod-spacing", title: "Test the mirrored-cysteine pattern",
    source: { label: "Claude Conjectures #294", url: "https://conjectures.claude.com/genome-gazing/294" },
    status: "Ready", skills: "Python, protein sequence analysis", compute: "CPU; structure prediction is out of scope",
    swarmFit: { label: "Needs pilot", reason: "Sequence and control analyses can run separately, but inputs, budgets and verifier controls must be pinned first.", inputs: "unknown", mode: "parallel", units: "Analyze independent sequence sets and matched controls with a frozen spacing method.", combine: "Return one table keyed by accession, region and control seed; review all prespecified cases." },
    start: "Fetch and pin the natural protein records listed in the conjecture, beginning with A0A553NCY7. Record the exact region used for the spacing comparison.",
    inputs: "The source lists protein and assembly accessions. Sequence files still need to be downloaded and versioned.",
    deliverables: ["A sequence manifest with accession, version, source URL and checksum.", "A spacing calculation with explicit boundaries and matched controls.", "Results for the published example and sensitivity to boundary choices."],
    draft: {
      question: "Does mirrored cysteine spacing differ from matched repetitive-sequence controls?",
      approach: "Reproduce the spacing measurement on published natural sequences. Compare with length- and composition-matched controls using thresholds fixed before evaluation.",
      baseline: "The sequence-pattern analysis in Claude Conjectures #294.",
      test: "A second implementation must reproduce the spacing result from the same inputs. Report control and boundary sensitivity. This task tests a sequence pattern, not the physical fold.",
    },
  },
  {
    id: "biomodels-holdout", title: "Check a held-out BioModels export",
    source: { label: "BioModels coverage study", url: "https://github.com/SimranS224/swarmbench/blob/main/findings/coverage.json" },
    status: "Needs holdout", skills: "SBML, SED-ML, numerical validation", compute: "CPU; record solver and package versions",
    swarmFit: { label: "Blocked", reason: "Select an unseen accession and freeze the comparison before testing a worker/reviewer pilot.", inputs: "blocked", mode: "independent-review", units: "One worker reproduces the full traces; another checks plot-to-report coverage independently.", combine: "Review the same pinned model, conditions and tolerance; retain disagreements and missing curves." },
    start: "List the accessions used in the earlier study and propose one uninspected accession from the public curation collection.",
    inputs: "The coverage study and review method are public. A held-out accession and its figure-specific tolerance have not been selected.",
    deliverables: ["The holdout selection and a protocol written before running it.", "A plot-to-report inventory covering every condition.", "Full simulation traces, comparison code and a review of missing or ungradable conditions."],
    draft: {
      question: "Does the numerical export cover every plotted condition in a held-out model?",
      approach: "Pin the archive revision, enumerate plot conditions and compare them with exported series. Keep the conventional recipe unchanged for the baseline.",
      baseline: "The existing coverage and review method: https://github.com/SimranS224/swarmbench/blob/main/research/reviews/README.md",
      test: "A reviewer must reproduce the condition inventory and trace comparison under the recorded tolerance. Previously inspected cases cannot count as holdouts. Report simulation fidelity, not clinical outcomes.",
    },
  },
];

/** A Markdown brief for contributors working directly or through a swarm. */
export function researchLeadBrief(lead: ResearchLead) {
  return `# ${lead.title}\n\nSource: ${lead.source.url}\nStatus: ${lead.status}\nSkills: ${lead.skills}\nCompute: ${lead.compute}\n\n` +
    `## Question\n${lead.draft.question}\n\n## Start here\n${lead.start}\n\n## Inputs\n${lead.inputs}\n\n` +
    `## Method\n${lead.draft.approach}\n\n## Baseline\n${lead.draft.baseline}\n\n` +
    `## Files to submit\n${lead.deliverables.map((x) => `- ${x}`).join("\n")}\n\n## Acceptance criteria\n${lead.draft.test}\n\n` +
    `Use “Report a result” on the task page. Include commands, environment versions and a link to the code. Send implementation files in a follow-up pull request to SimranS224/OpenAgentSwarm. Include failed checks and unresolved inputs. A reviewer should be able to rerun the analysis from the saved inputs. If working through a live swarm, claim the matching task before starting and submit the same files for review.`;
}
