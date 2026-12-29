/** Public contribution suggestions. Authorization lives in the separate PR review policy. */
export const researchRoles: { id: string; label: string; summary: string; work: Record<string, string> }[] = [
  { id: "author", label: "Task author", summary: "Turn a question into a testable proposal.", work: {
    "biomodels-holdout": "Draft a holdout selection rule and decide how to score missing curves before anyone inspects results.",
    "shark-denominator": "Define the comparison, required inputs and stopping rule if the processed tables remain unavailable.",
  } },
  { id: "curator", label: "Data curator", summary: "Find missing inputs and document their origin.", work: {
    "shark-metadata": "Submit a crosswalk for the two unresolved runs with archive links and any fields that remain unknown.",
    "shark-denominator": "Locate the published tables and document versions and access conditions. Report missing files explicitly.",
    "biomodels-holdout": "List previously inspected models and document the provenance of a proposed holdout.",
  } },
  { id: "analyst", label: "Analyst", summary: "Run a baseline and report what the evidence supports.", work: {
    "shark-metadata": "Compare the saved archive responses and report which missing fields prevent a definitive match.",
    "copepod-spacing": "Audit the published record identifiers and report missing or ambiguous annotations before analysis.",
  } },
  { id: "verifier", label: "Verifier developer", summary: "Build a checker with examples of correct and incorrect results.", work: {
    "shark-metadata": "Create a manifest with controls for an exact match, a changed field and a missing source. State when the checker abstains.",
    "biomodels-holdout": "Use synthetic tables to test whether the checker catches a missing curve even when the remaining curves match.",
  } },
  { id: "reproducer", label: "Independent reproducer", summary: "Repeat someone else’s work and document disagreements.", work: {
    "shark-metadata": "Replay the saved audit offline in a clean checkout. Report the exit code, resolved count and any differences from the archived report.",
  } },
];
