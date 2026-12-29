/** A proposed pilot, not a claim that a swarm has improved its outcome. */
export type SwarmJob = {
  title: string;
  question: string;
  source: string;
  value: string;
  inputs: "ready" | "blocked" | "unknown";
  mode: "parallel" | "independent-review" | "sequential" | "unknown";
  units: string;
  combine: string;
  baseline: string;
  verifier: string;
  controls: string;
  resourceBudget: string;
  measures: string;
  maxWorkers: number;
  maxMinutes: number;
};

/** Structural review only. Scientific merit and measured benefit still need a reviewer and a pilot. */
export function reviewSwarmJob(job: SwarmJob) {
  const missing: string[] = [];
  for (const [key, label] of [
    ["title", "title"], ["question", "question"], ["source", "source"], ["value", "reason to do the work"],
    ["units", "separate work units"], ["combine", "how outputs are combined"], ["baseline", "single-worker or conventional baseline"],
    ["verifier", "verification method"], ["controls", "valid and invalid controls"], ["resourceBudget", "compute/model budget"], ["measures", "pilot measurements"],
  ] as const) if (typeof job[key] !== "string" || !job[key].trim()) missing.push(label);
  if (!["ready", "blocked", "unknown"].includes(job.inputs)) missing.push("input availability");
  if (!["parallel", "independent-review", "sequential", "unknown"].includes(job.mode) || job.mode === "unknown") missing.push("work structure");
  try { if (new URL(job.source).protocol !== "https:") missing.push("HTTPS source URL"); } catch { missing.push("HTTPS source URL"); }
  if (!Number.isInteger(job.maxWorkers) || job.maxWorkers < 1 || job.maxWorkers > 64) missing.push("worker cap (1–64)");
  if (!Number.isInteger(job.maxMinutes) || job.maxMinutes < 1 || job.maxMinutes > 1440) missing.push("wall-time cap (1–1440 minutes)");
  const status = job.inputs === "blocked" ? "Blocked on inputs" : job.mode === "sequential" ? "Single worker first" :
    job.inputs !== "ready" || missing.length ? "Needs pilot design" : "Ready for pilot review";
  const next = status === "Blocked on inputs" ? "Resolve the input gaps before allocating workers." :
    status === "Single worker first" ? "Run the conventional or single-worker baseline. Add agents only for a separately testable review or comparison." :
    status === "Needs pilot design" ? "Complete the missing design details and confirm access to the inputs." :
    "Have a maintainer review the question and verifier, then compare the pilot with the baseline under matched budgets.";
  return { status, missing: [...new Set(missing)], next, benefit: "Not measured" as const };
}
