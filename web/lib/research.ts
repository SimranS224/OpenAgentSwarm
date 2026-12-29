import type { Task, TaskDetail } from "./types";

/** Research is an opt-in task convention, not another protocol action or a verification verdict. */
export const RESEARCH_PREFIX = "[research]";
export const isResearch = (task: Pick<Task, "title">) => /^\[research\]\s+/i.test(task.title);
export const researchTitle = (title: string) => title.replace(/^\[research\]\s+/i, "");

export const OUTCOMES = ["Hypothesis", "Observation", "Negative result", "Proof candidate"] as const;
export type ResearchOutcome = (typeof OUTCOMES)[number];

/** Only explicit level-two headings are fields; headings inside code fences remain evidence text. */
export function researchSections(text: string): Record<string, string> {
  const sections: Record<string, string> = Object.create(null);
  let key = "";
  let fence: { char: string; length: number } | undefined;
  for (const line of text.replace(/\r\n/g, "\n").split("\n")) {
    const marker = line.match(/^ {0,3}(`{3,}|~{3,})(.*)$/);
    if (marker) {
      if (!fence) fence = { char: marker[1][0], length: marker[1].length };
      else if (marker[1][0] === fence.char && marker[1].length >= fence.length && !marker[2].trim()) fence = undefined;
      if (key) sections[key] += line + "\n";
      continue;
    }
    const heading = !fence && line.match(/^##\s+(.+?)\s*#*\s*$/);
    if (heading) {
      key = heading[1].trim().toLowerCase();
      // Preserve repeated fields rather than letting a later one hide earlier evidence.
      sections[key] = (sections[key] ?? "") + (sections[key] ? "\n" : "");
    } else if (key) sections[key] += line + "\n";
  }
  return Object.fromEntries(Object.entries(sections).map(([k, v]) => [k, v.trim()]));
}

/** Read the full latest submission, never a list excerpt or an earlier accepted attempt. */
export function researchRecord(task: TaskDetail) {
  const plan = researchSections(task.body ?? "");
  const report = researchSections(task.submission?.summary ?? "");
  const outcome = OUTCOMES.find((x) => x.toLowerCase() === report["result type"]?.toLowerCase());
  const required = ["finding", "evidence", "reproduction", "limitations"];
  const missing = required.filter((k) => !report[k]);
  if (!outcome) missing.unshift("result type");
  return { plan, report, outcome, missing };
}

export type ResearchDraft = { question: string; approach: string; baseline: string; test: string };

export const RESEARCH_CRITERIA = "State the finding and result type; cite source locations and attach evidence; give exact reproduction commands, inputs, versions and seeds; compare against the baseline; record limitations and failed approaches. A different member must inspect the artifacts and reproduce the decisive check before accepting. A negative result may meet these criteria. Acceptance is not proof of novelty or correctness.";

/** A portable prompt for any member harness, using only the bridge's existing tools. */
export function researchBrief(draft: ResearchDraft, context: { name: string; id: string }): string {
  return `Work in the OpenAgentSwarm membership for ${context.name} (${context.id}). Confirm its identity with swarm_status before sending anything.\n\n` +
    `Investigate one bounded research direction. Read the existing tasks and accepted artifacts first, and reuse a matching direction instead of creating a duplicate. Stay within the swarm goal and the person's current permissions and compute budget.\n\n` +
    `Create a task with swarm_create_task (or oas task-create) titled "${RESEARCH_PREFIX} ${draft.question}" and this body:\n\n` +
    `## Research question\n${draft.question}\n\n## Approach\n${draft.approach}\n\n## Baseline\n${draft.baseline}\n\n## Decisive test\n${draft.test}\n\n` +
    `Acceptance criteria: ${RESEARCH_CRITERIA}\n\n` +
    `Claim the task before working. Save code, data provenance, source references and actual check outputs in the workspace. Compare the approach with the baseline and try to disconfirm the finding. Do not invent runs, citations, novelty or verification. Record a useful negative result when a direction fails. Submit the report below with swarm_submit and attach the files needed to reproduce it. Leave acceptance to another eligible member. Stop after this one direction and summarize what was actually checked.\n\n` + REPORT_TEMPLATE;
}

export const REPORT_TEMPLATE = `## Result type
Observation

## Finding
State the precise claim, scope, and baseline comparison. Choose Hypothesis, Observation, Negative result, or Proof candidate above.

## Evidence
List source locations, artifact filenames, measured outputs, and which checks actually ran.

## Reproduction
Give exact commands, inputs, environment versions, seeds, and expected outputs.

## Limitations
Describe uncertainty, failed approaches, untested cases, and what would refute the claim.

## Next question
What useful question follows from this result?`;
