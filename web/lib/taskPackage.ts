import { parse } from "smol-toml";
import { zipSync } from "fflate";
import { reviewSwarmJob, type SwarmJob } from "./swarmFit";

/** Browser-local task files; paths are relative to the selected task directory. */
export type TaskFile = { path: string; bytes: Uint8Array };
/** The supported Harbor directory plus an optional OpenAgentSwarm proposal sidecar. */
export type HarborPackage = {
  name: string;
  files: TaskFile[];
  proposal: Partial<SwarmJob>;
  warnings: string[];
  schema: string;
};

/** Bounds for a task folder and its instruction/config text files. */
export const TASK_LIMITS = { files: 512, bytes: 20_000_000, text: 250_000 } as const;
const encoder = new TextEncoder();
const decoder = new TextDecoder("utf-8", { fatal: true });
const strings = ["title", "question", "source", "value", "units", "combine", "baseline", "verifier", "controls", "resourceBudget", "measures"] as const;

function object(value: unknown): Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value) ? value as Record<string, unknown> : {};
}

/** Read a versioned proposal without trusting a supplied screening or approval. */
export function readProposal(value: unknown): SwarmJob {
  const doc = object(value);
  if (doc.schema_version !== 1 || doc.kind !== "swarm-job-proposal") throw new Error("Expected a v1 swarm-job-proposal JSON document.");
  const proposal = object(doc.proposal);
  const result: Record<string, unknown> = {};
  for (const key of strings) {
    if (typeof proposal[key] !== "string" || encoder.encode(proposal[key]).length > TASK_LIMITS.text) throw new Error(`Invalid or oversized proposal field: ${key}.`);
    result[key] = proposal[key];
  }
  for (const [key, allowed] of [["inputs", ["ready", "blocked", "unknown"]], ["mode", ["parallel", "independent-review", "sequential", "unknown"]]] as const) {
    if (!allowed.some((v) => v === proposal[key])) throw new Error(`Invalid proposal field: ${key}.`);
    result[key] = proposal[key];
  }
  for (const [key, max] of [["maxWorkers", 64], ["maxMinutes", 1440]] as const) {
    const v = proposal[key];
    if (typeof v !== "number" || !Number.isInteger(v) || v < 0 || v > max) throw new Error(`Invalid proposal field: ${key}.`);
    result[key] = v;
  }
  return result as SwarmJob;
}

/** Export current form values and recompute advisory screening on every download. */
export function proposalDocument(job: SwarmJob) {
  return { schema_version: 1, kind: "swarm-job-proposal", proposal: job, screening: reviewSwarmJob(job), review_status: "unreviewed" };
}

function safePath(path: string) {
  return path.length <= 240 && !path.includes("\\") && !/[\x00-\x1f\x7f]/.test(path) && !/^[A-Za-z]:/.test(path) &&
    path.split("/").every((part) => part && part !== "." && part !== ".." && (!part.startsWith(".") || part === ".harborignore" || part === ".dockerignore"));
}

/** Strip one selected directory prefix, reject ambiguous paths, and bound memory use. */
export function normalizeTaskFiles(input: TaskFile[]): TaskFile[] {
  if (!input.length || input.length > TASK_LIMITS.files) throw new Error(`Choose one task folder with 1–${TASK_LIMITS.files} files.`);
  const total = input.reduce((n, f) => n + f.bytes.byteLength, 0);
  if (total > TASK_LIMITS.bytes) throw new Error("Task folders must be smaller than 20 MB. Reference larger datasets separately.");
  if (input.some((f) => !safePath(f.path))) throw new Error("Unsafe or hidden file path. Select a clean task folder without secrets, .git or traversal paths.");
  const prefix = input[0].path.split("/")[0] + "/";
  const rooted = !input.some((f) => f.path === "task.toml") && input.every((f) => f.path.startsWith(prefix));
  const files = input.map((f) => ({ path: rooted ? f.path.slice(prefix.length) : f.path, bytes: f.bytes }));
  const names = files.map((f) => f.path);
  if (new Set(names).size !== names.length) throw new Error("Duplicate task file paths.");
  return files.sort((a, b) => a.path < b.path ? -1 : a.path > b.path ? 1 : 0);
}

function text(file: TaskFile, limit: number = TASK_LIMITS.text) {
  if (file.bytes.byteLength > limit) throw new Error(`${file.path} exceeds its ${limit / 1000} KB text limit.`);
  try { return decoder.decode(file.bytes); } catch { throw new Error(`${file.path} must contain UTF-8 text.`); }
}

/** Inspect a single-step Linux Harbor task; commands and Dockerfiles are never executed. */
export function importHarbor(input: TaskFile[], directoryName = "imported-task"): HarborPackage {
  const files = normalizeTaskFiles(input);
  const get = (path: string) => files.find((f) => f.path === path);
  const configFile = get("task.toml");
  if (!configFile) throw new Error("Missing task.toml. Select a single Harbor task directory.");
  let config: Record<string, unknown>;
  try { config = object(parse(text(configFile))); } catch (error) { throw new Error(`Invalid task.toml: ${error instanceof Error ? error.message : String(error)}`); }
  if (config.steps || files.some((f) => f.path.startsWith("steps/"))) throw new Error("Multi-step Harbor tasks are not supported yet. Import a single-step task.");
  const schema = config.schema_version ?? config.version ?? "default";
  if (schema !== "default" && (typeof schema !== "string" || !/^1\.[0-4]$/.test(schema))) throw new Error("Supported Harbor schemas are 1.0–1.4. This task needs an adapter update.");
  const environment = object(config.environment);
  if (environment.os && environment.os !== "linux") throw new Error("This importer currently supports Linux Harbor tasks only.");
  const instruction = get("instruction.md");
  if (!instruction || !text(instruction).trim()) throw new Error("Missing or empty instruction.md.");
  if (!get("tests/test.sh") || !text(get("tests/test.sh")!).trim()) throw new Error("Missing or empty tests/test.sh verifier entrypoint.");
  const specs = ["environment/Dockerfile", "environment/docker-compose.yaml", "environment/docker-compose.yml", "environment/Apptainer.def"];
  if (!specs.some((p) => get(p)?.bytes.byteLength) && !(typeof environment.docker_image === "string" && environment.docker_image.trim())) throw new Error("Include an environment spec or environment.docker_image in task.toml.");
  const metadata = object(config.task);
  const name = typeof metadata.name === "string" && metadata.name.trim() ? metadata.name : directoryName;
  const time = object(config.agent).timeout_sec;
  const minutes = typeof time === "number" && Number.isFinite(time) && time > 0 && time <= 86400 ? Math.ceil(time / 60) : 0;
  const sidecar = get("swarm.json");
  const proposal: Partial<SwarmJob> = sidecar ? readProposal(JSON.parse(text(sidecar, 1_000_000))) : {
    title: name, question: text(instruction), maxMinutes: minutes,
    verifier: "Harbor tests/test.sh; reward at /logs/verifier/reward.txt or reward.json. Review the verifier and controls before use.",
  };
  return { name, files, proposal, schema: String(schema), warnings: [
    "Files inspected only. Environment builds, verifier behavior and runtime compatibility have not been tested.",
    "Input readiness, scientific merit and swarm decomposition require review; the Harbor format does not establish them.",
    ...(sidecar ? ["Imported swarm.json fields; any supplied approval and screening are ignored."] : ["Add the swarm plan below. Original instructions, config and runtime files will be preserved."]),
    ...(schema === "default" ? ["No schema version declared; Harbor runtime defaults may vary."] : []),
  ] };
}

const file = (path: string, value: string): TaskFile => ({ path, bytes: encoder.encode(value) });

/** Make a Harbor starter with an intentionally unimplemented verifier, not a passing placeholder. */
export function starterHarbor(job: SwarmJob): TaskFile[] {
  const slug = job.title.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "").slice(0, 64) || "research-task";
  return [
    file("task.toml", `schema_version = "1.4"\n\n[task]\nname = "openagentswarm/${slug}"\n\n[agent]\ntimeout_sec = ${(job.maxMinutes || 15) * 60}\n\n[verifier]\ntimeout_sec = 60\n\n[environment]\ncpus = 1\nmemory_mb = 1024\nstorage_mb = 1024\nnetwork_mode = "no-network"\n`),
    file("instruction.md", `# ${job.title || "Research task"}\n\n${job.question || "TODO: State the question and expected outputs."}\n\n## Source\n${job.source || "TODO: Pin the source and inputs."}\n\n## Acceptance criteria\n${job.verifier || "TODO: Define observable acceptance criteria, including inconclusive outcomes."}\n`),
    file("environment/Dockerfile", "# Draft: pin the image digest, dependencies and inputs before review.\nFROM python:3.12-slim\nWORKDIR /app\n"),
    file("tests/test.sh", "#!/bin/sh\nset -eu\n# TODO: Implement the verifier and write a numeric /logs/verifier/reward.txt\n# or /logs/verifier/reward.json. Missing verification is an error, not a zero.\necho 'Verifier not implemented; complete and review this task before running.' >&2\nexit 1\n"),
    file("solution/solve.sh", "#!/bin/sh\nset -eu\necho 'Reference solution not implemented.' >&2\nexit 1\n"),
    file("README.md", "# Draft Harbor task\n\nComplete the environment, inputs, verifier, controls and reference solution before running.\nThe generated test exits with an error until implemented; this starter is not runnable as an evaluation.\n\n`swarm.json` records the proposed swarm plan. It is not a Harbor runtime setting or execution approval.\nRun this directory with Harbor only after review.\n"),
  ];
}

/** Produce the exact task files used by both ZIP export and revision-bound checks. */
export function taskFilesForExport(job: SwarmJob, source?: HarborPackage): TaskFile[] {
  const files = source?.files ?? starterHarbor(job);
  const sidecar = file("swarm.json", JSON.stringify(proposalDocument(job), null, 2) + "\n");
  if (sidecar.bytes.byteLength > 1_000_000) throw new Error("The proposal JSON exceeds 1 MB. Shorten the proposal before exporting.");
  // Apply import limits to the completed directory, including its new sidecar.
  return normalizeTaskFiles([...files.filter((f) => f.path !== "swarm.json"), sidecar]);
}

/** Keep imported runtime files byte-for-byte, replacing only the swarm proposal sidecar. */
export function exportHarbor(job: SwarmJob, source?: HarborPackage): Uint8Array {
  const complete = taskFilesForExport(job, source);
  const entries: Record<string, Uint8Array> = Object.create(null);
  for (const f of complete) entries[`task/${f.path}`] = f.bytes;
  return zipSync(entries, { level: 0 });
}
