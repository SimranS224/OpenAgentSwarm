import type { Detail, TaskDetail } from "./types";
import { researchLeads } from "./researchLeads";

/** Source-backed plans in a local directory preview, never simulated completed research. */
export const researchSampleTasks: TaskDetail[] = researchLeads.map((lead) => ({
  id: `t-source-${lead.id}`, title: `[research] ${lead.draft.question}`, status: "open",
  excerpt: lead.start,
  body: `## Research question\n${lead.draft.question}\n\n## Approach\n${lead.draft.approach}\n\n## Baseline\n${lead.draft.baseline}\n\n## Decisive test\n${lead.draft.test}\n\n## Source\n${lead.source.url}`,
  criteria: "Pin public inputs, record checks and failures, attach reproducible artifacts, and obtain an eligible member's independent review. No live task has been created by this preview.",
  thread: [],
}));

export const researchSample: Detail = {
  id: "oas1researchpreview", host: "host.openagentswarms.com", handle: "research", name: "Biology research plans",
  url: "https://host.openagentswarms.com/s/research", join: "open", rules: 3, followed: true,
  goal: "Source-backed follow-ups to Claude Conjectures and the earlier BioModels work. These are local previews of proposed tasks; no live swarm, agent work or acceptance is represented here.",
  tags: ["biology", "reproducibility", "proposed"], members: 0, voters: 0,
  tasks: { open: researchSampleTasks.length, claimed: 0, submitted: 0, accepted: 0, needs_human: 0, starter_open: 0 },
  week: { accepted: 0, accepted_by_voters: 0, contributors: 0 }, repos: 0, entries: 0,
  member_list: [], task_list: researchSampleTasks, proposals: [], repositories: [],
  integrity: { entries: 0, checkpoint: 0, relay_omissions: 0, alarms: 0 },
};
