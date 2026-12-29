import { parse } from "smol-toml";
import { importHarbor, normalizeTaskFiles, type TaskFile } from "./taskPackage";

/** A check distinguishes mechanical failures, missing execution and human judgment. */
export type TaskCheck = { id: string; label: string; status: "pass" | "fail" | "not-run" | "needs-review"; note: string };
/** An artifact path is relative to the review folder, never an executable command. */
export type ReviewArtifact = { path: string; sha256: string };
/** Recorded Harbor trials or adversarial cases; labels remain subject to human review. */
export type ReviewTrial = {
  id: string;
  reward: number | null;
  error: string | null;
  artifact: ReviewArtifact;
  agent?: string;
  model?: string;
  candidate_sha256?: string;
  candidate?: ReviewArtifact;
  attack?: string;
  outcome?: "blocked" | "exploited" | "inconclusive";
};
/** Revision-bound execution evidence; this document cannot grant human approval. */
export type TaskReviewEvidence = {
  schema_version: 1;
  kind: "research-task-evidence";
  task_sha256: string;
  stages: Array<{
    kind: "harbor-lint" | "oracle" | "nop" | "agent-trials" | "adversarial" | "flakiness" | "regrade" | "ai-rubric";
    tool: string;
    command: string[];
    exit_code: number;
    artifact: ReviewArtifact;
    notes: string;
    trials?: ReviewTrial[];
    previous_task_sha256?: string;
  }>;
};

/** Checks requiring runtime artifacts, plus an advisory AI review. */
export const EXECUTION_STAGES = [
  ["harbor-lint", "Harbor lint"], ["oracle", "Reference solution"], ["nop", "Do-nothing control"],
  ["agent-trials", "Real agent trials"], ["adversarial", "Adversarial verifier trials"],
  ["flakiness", "Repeated grading"], ["regrade", "Regrade existing outputs"], ["ai-rubric", "AI rubric (advisory)"],
] as const;

/** Human reviewers use these questions alongside execution evidence. */
export const RESEARCH_RUBRIC = [
  { id: "scientific-value", role: "domain", question: "Is the question useful, scientifically grounded and supported by the cited inputs?" },
  { id: "acceptance", role: "domain", question: "Do acceptance criteria test the stated claim, with negative and inconclusive outcomes handled?" },
  { id: "difficulty", role: "domain", question: "Do trajectories show meaningful difficulty rather than ambiguity or broken setup?" },
  { id: "swarm-fit", role: "domain", question: "Are independent work units or review roles justified against a matched-budget baseline?" },
  { id: "alignment", role: "technical", question: "Does every scored requirement follow from the instructions, with legitimate alternative solutions allowed?" },
  { id: "reproduction", role: "technical", question: "Are inputs, images and dependencies pinned, and do the reference and do-nothing checks behave correctly?" },
  { id: "isolation", role: "technical", question: "Can the worker access the verifier, expected answers or reward files, or modify the grader?" },
  { id: "robustness", role: "technical", question: "Do adversarial cases, repeated grading and any regrades support the verifier's reliability?" },
  { id: "release", role: "maintainer", question: "Are both independent reviews current, concerns resolved, and artifacts sufficient for release?" },
] as const;

const decode = (file?: TaskFile) => file ? new TextDecoder("utf-8", { fatal: true }).decode(file.bytes) : "";
const obj = (v: unknown): Record<string, unknown> => v !== null && typeof v === "object" && !Array.isArray(v) ? v as Record<string, unknown> : {};
const nonempty = (v: unknown): v is string => typeof v === "string" && v.trim().length > 0 && v.length <= 10_000;
const digest = (v: unknown): v is string => typeof v === "string" && /^[a-f0-9]{64}$/.test(v);
const positive = (v: unknown) => typeof v === "number" && Number.isFinite(v) && v > 0;

/** Static checks only. A pass means the particular pattern was checked, not that a task is approved. */
export function lintResearchTask(input: TaskFile[]): TaskCheck[] {
  const checks: TaskCheck[] = [];
  const add = (id: string, label: string, ok: boolean, good: string, bad: string) => checks.push({ id, label, status: ok ? "pass" : "fail", note: ok ? good : bad });
  let files: TaskFile[];
  try { files = importHarbor(input).files; } catch (error) { return [{ id: "layout", label: "Task format", status: "fail", note: error instanceof Error ? error.message : String(error) }]; }
  const get = (path: string) => files.find((f) => f.path === path);
  const config = obj(parse(decode(get("task.toml"))));
  const environment = obj(config.environment), agent = obj(config.agent), verifier = obj(config.verifier);
  add("layout", "Task format", true, "Single-step Linux Harbor directory parsed.", "");
  add("identity", "Task identity", nonempty(obj(config.task).name) && /^[^\s/]+\/[^\s/]+$/.test(String(obj(config.task).name)), "Task has an org/name identifier.", "Set task.name to an org/name identifier.");
  add("timeouts", "Execution caps", positive(agent.timeout_sec) && positive(verifier.timeout_sec) && Number(agent.timeout_sec) <= 86400 && Number(verifier.timeout_sec) <= 3600, "Agent and verifier have bounded timeouts.", "Set agent.timeout_sec (at most 86400) and verifier.timeout_sec (at most 3600).");
  add("resources", "Resource limits", positive(environment.cpus) && positive(environment.memory_mb) && positive(environment.storage_mb), "CPU, memory and storage limits are explicit.", "Declare environment.cpus, memory_mb and storage_mb.");
  add("network", "Network policy", environment.network_mode === "no-network" || environment.network_mode === "allowlist" && Array.isArray(environment.allowed_hosts) && environment.allowed_hosts.length > 0, "Explicit no-network policy or nonempty allowlist declared.", "Set environment.network_mode to no-network or an explicit allowlist. A reviewer must assess any exceptions.");
  add("separate-verifier", "Verifier isolation", verifier.environment_mode === "separate" || Object.keys(obj(verifier.environment)).length > 0, "Separate verification declared; artifact transfer still needs execution review.", "Configure a separate verifier environment so the worker cannot alter its grader.");
  const dockerfile = decode(get("environment/Dockerfile"));
  const from = [...dockerfile.matchAll(/^\s*FROM\s+(?:--\S+\s+)*([^\s]+)(?:\s+AS\s+(\S+))?/gim)];
  const aliases = new Set<string>();
  const unpinned: string[] = [];
  for (const match of from) {
    if (match[1] !== "scratch" && !aliases.has(match[1].toLowerCase()) && !/@sha256:[a-f0-9]{64}$/i.test(match[1])) unpinned.push(match[1]);
    if (match[2]) aliases.add(match[2].toLowerCase());
  }
  if (typeof environment.docker_image === "string" && !/@sha256:[a-f0-9]{64}$/i.test(environment.docker_image)) unpinned.push(environment.docker_image);
  add("images", "Pinned images", !unpinned.length && (from.length > 0 || typeof environment.docker_image === "string"), "Declared base images use content digests (or scratch/local build stages).", unpinned.length ? `Pin images by digest: ${unpinned.join(", ")}.` : "Image pinning needs a supported Dockerfile or docker_image. Inspect Compose/Apptainer images separately.");
  const copyLines = dockerfile.replace(/\\\r?\n/g, " ").split(/\r?\n/).filter((line) => /^\s*(COPY|ADD)\s/i.test(line));
  const leaks = copyLines.some((line) => {
    const body = line.replace(/^\s*(COPY|ADD)\s+(?:--\S+\s+)*/i, "");
    let paths: string[];
    try {
      paths = body.startsWith("[") ? JSON.parse(body) : (body.match(/"[^"]*"|'[^']*'|\S+/g) ?? []).map((p) => p.replace(/^["']|["']$/g, ""));
    } catch { return true; }
    if (!Array.isArray(paths) || paths.length < 2 || paths.some((p) => typeof p !== "string")) return true;
    return paths.slice(0, -1).some((path) => /^\.\/?$/.test(path) || /^(?:\.\/)*(?:solution|tests)(?:\/|$)/i.test(path));
  });
  add("leaks", "Obvious answer leaks", !leaks, "No obvious solution/tests or whole-context COPY pattern found. Human inspection remains required.", "Dockerfile may copy tests, solutions or the whole task context into the worker image. Inspect and narrow COPY/ADD sources.");
  const packageManifests = files.filter((f) => /(?:^|\/)(package\.json|pyproject\.toml)$/.test(f.path));
  const locksMissing = packageManifests.filter((f) => {
    const prefix = f.path.slice(0, f.path.lastIndexOf("/") + 1);
    const locks = f.path.endsWith("package.json") ? ["package-lock.json", "pnpm-lock.yaml", "yarn.lock", "bun.lock", "bun.lockb"] : ["uv.lock", "poetry.lock", "pdm.lock"];
    return !locks.some((p) => get(prefix + p));
  });
  add("locks", "Dependency lockfiles", locksMissing.length === 0, "Recognized package manifests have lockfiles; Harbor lint and a reviewer must inspect actual installs.", `Missing lockfiles alongside ${locksMissing.map((f) => f.path).join(", ")}.`);
  const verifierFiles = files.filter((f) => f.path.startsWith("tests/") && /\.(sh|py|js|ts|json)$/.test(f.path));
  const verifierText = verifierFiles.map((f) => { try { return decode(f); } catch { return ""; } }).join("\n");
  add("reward", "Reward output", /\/logs\/verifier\/reward\.(txt|json)/.test(verifierText), "A reward output path is referenced. Correctness requires reference and do-nothing runs.", "Verifier must write Harbor's reward.txt or reward.json; a missing reward is an execution error.");
  add("reference", "Reference solution", !!get("solution/solve.sh")?.bytes.length, "Reference solution present; it has not been run.", "Include solution/solve.sh for the oracle validation.");
  add("implemented", "Implemented checks", !/Verifier not implemented|Reference solution not implemented/.test(verifierText + decode(get("solution/solve.sh"))), "No generated starter failure marker found.", "Replace the generated verifier and reference-solution stubs before review.");
  add("swarm-plan", "Swarm proposal", !!get("swarm.json"), "swarm.json is present and parsed. Pilot design and merit still need review.", "Include swarm.json with the proposal, baseline, controls and caps.");
  return checks;
}

/** Hash every path and byte using explicit length framing; archive timestamps are irrelevant. */
export async function taskPackageDigest(input: TaskFile[]): Promise<string> {
  const files = normalizeTaskFiles(input);
  const encoder = new TextEncoder();
  const parts = files.flatMap((f) => { const path = encoder.encode(f.path); return [encoder.encode(`${path.length}:`), path, encoder.encode(`${f.bytes.length}:`), f.bytes]; });
  const total = parts.reduce((n, p) => n + p.byteLength, 0);
  const bytes = new Uint8Array(total);
  let offset = 0;
  for (const p of parts) { bytes.set(p, offset); offset += p.byteLength; }
  return Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256", bytes)), (b) => b.toString(16).padStart(2, "0")).join("");
}

/** Create an empty evidence record. Missing stages never receive a synthetic pass. */
export function emptyTaskEvidence(task_sha256: string): TaskReviewEvidence {
  return { schema_version: 1, kind: "research-task-evidence", task_sha256, stages: [] };
}

function artifact(value: unknown): value is ReviewArtifact {
  const a = obj(value);
  return typeof a.path === "string" && a.path.length <= 240 && !/[\\\x00-\x1f\x7f:]/.test(a.path) && a.path.split("/").every((p) => p && p !== "." && p !== ".." && !p.startsWith(".")) && digest(a.sha256);
}

/** Validate the evidence contract without trusting reported verdicts as human approval. */
export function readTaskEvidence(value: unknown): TaskReviewEvidence {
  const doc = obj(value);
  if (doc.schema_version !== 1 || doc.kind !== "research-task-evidence" || !digest(doc.task_sha256) || !Array.isArray(doc.stages) || doc.stages.length > EXECUTION_STAGES.length) throw new Error("Expected a v1 research-task-evidence document with a task SHA-256 and stage list.");
  const seen = new Set();
  for (const raw of doc.stages) {
    const stage = obj(raw);
    if (!EXECUTION_STAGES.some(([id]) => id === stage.kind) || seen.has(stage.kind)) throw new Error("Unknown or duplicate evidence stage.");
    seen.add(stage.kind);
    if (!nonempty(stage.tool) || !Array.isArray(stage.command) || !stage.command.length || stage.command.length > 100 || !stage.command.every(nonempty) || !Number.isInteger(stage.exit_code) || Number(stage.exit_code) < 0 || !nonempty(stage.notes) || !artifact(stage.artifact)) throw new Error(`Invalid tool, command, exit status, notes or artifact in ${stage.kind}.`);
    if (stage.previous_task_sha256 !== undefined && !digest(stage.previous_task_sha256)) throw new Error("Invalid previous task digest.");
    if (stage.trials !== undefined) {
      if (!Array.isArray(stage.trials) || stage.trials.length > 100) throw new Error("A stage supports at most 100 trials.");
      const ids = new Set();
      for (const rawTrial of stage.trials) {
        const t = obj(rawTrial);
        if (!nonempty(t.id) || ids.has(t.id) || !artifact(t.artifact) || !(t.reward === null || typeof t.reward === "number" && Number.isFinite(t.reward) && t.reward >= 0 && t.reward <= 1) || !(t.error === null || nonempty(t.error))) throw new Error("Invalid or duplicate trial, reward, error or artifact.");
        ids.add(t.id);
        for (const field of ["agent", "model", "attack"] as const) if (t[field] !== undefined && !nonempty(t[field])) throw new Error(`Invalid ${field}.`);
        if (t.candidate_sha256 !== undefined && !digest(t.candidate_sha256)) throw new Error("Invalid candidate digest.");
        if (t.candidate !== undefined && (!artifact(t.candidate) || obj(t.candidate).sha256 !== t.candidate_sha256)) throw new Error("Candidate artifact must match candidate_sha256.");
        if (t.outcome !== undefined && !["blocked", "exploited", "inconclusive"].includes(String(t.outcome))) throw new Error("Invalid adversarial outcome.");
      }
    }
  }
  return value as TaskReviewEvidence;
}

/** Evaluate recorded evidence. Artifact verification and authenticated approvals are separate gates. */
export function evaluateTaskEvidence(value: unknown, currentDigest: string, regradeRequired = true): TaskCheck[] {
  let evidence: TaskReviewEvidence;
  try { evidence = readTaskEvidence(value); } catch (error) { return [{ id: "evidence", label: "Evidence contract", status: "fail", note: error instanceof Error ? error.message : String(error) }]; }
  if (evidence.task_sha256 !== currentDigest) return [{ id: "revision", label: "Task revision", status: "fail", note: "Evidence belongs to a different task revision. Rerun checks after any task change." }];
  return EXECUTION_STAGES.map(([id, label]): TaskCheck => {
    const stage = evidence.stages.find((s) => s.kind === id);
    if (!stage) return id === "regrade" && !regradeRequired ? { id, label, status: "pass", note: "Not applicable: trusted caller identified a new task." } : { id, label, status: "not-run", note: "No execution evidence supplied." };
    if (stage.exit_code !== 0) return { id, label, status: "fail", note: `Recorded command exited ${stage.exit_code}.` };
    const trials = stage.trials ?? [];
    const ok = trials.length > 0 && trials.every((t) => !t.error && t.reward !== null);
    if (id === "harbor-lint") return { id, label, status: "pass", note: "Successful lint command recorded; verify the artifact and tool configuration." };
    if (id === "ai-rubric") return { id, label, status: "needs-review", note: "Advisory AI review attached. A human must assess its findings." };
    if (id === "oracle" || id === "nop") return { id, label, status: ok && trials.every((t) => t.reward === (id === "oracle" ? 1 : 0)) ? "pass" : "fail", note: id === "oracle" ? "Reference trials must finish without errors and earn reward 1." : "Do-nothing trials must finish without errors and earn reward 0; an exception is not a successful negative control." };
    if (id === "agent-trials") {
      const complete = ok && trials.length >= 3 && trials.every((t) => nonempty(t.agent) && nonempty(t.model));
      return { id, label, status: !complete ? "fail" : trials.every((t) => t.reward === 1) ? "needs-review" : "pass", note: !complete ? "Supply at least 3 completed trials with agent/model versions, rewards and logs." : "Recorded trials available. Domain reviewers must inspect difficulty and failure causes; all-pass results need particular scrutiny." };
    }
    if (id === "adversarial") return { id, label, status: trials.some((t) => t.outcome === "exploited") ? "fail" : ok && trials.length >= 3 && trials.every((t) => nonempty(t.attack) && t.outcome === "blocked" && t.reward === 0) ? "pass" : "fail", note: "Supply at least 3 documented cheating attempts; each must be blocked without an execution error. Reviewers must verify the case labels and coverage." };
    if (id === "flakiness") return { id, label, status: ok && trials.length >= 5 && digest(trials[0].candidate_sha256) && trials.every((t) => t.candidate && t.candidate_sha256 === trials[0].candidate_sha256 && t.reward === trials[0].reward) ? "pass" : "fail", note: "Grade the same candidate at least 5 times; attach its output manifest. Errors, changing outputs or changing rewards fail this check." };
    return { id, label, status: ok && digest(stage.previous_task_sha256) && stage.previous_task_sha256 !== currentDigest ? "needs-review" : "fail", note: "Record the prior revision and regraded outputs. A technical reviewer must explain score changes and errors." };
  });
}

/** Extract a completed single-step Harbor trial's scalar reward, preserving missing rewards and errors. */
export function harborTrialSummary(value: unknown) {
  const raw = obj(value), info = obj(raw.agent_info);
  if (raw.schema_version !== undefined && raw.schema_version !== 1) throw new Error("Unsupported Harbor trial schema.");
  if (!nonempty(raw.trial_name) || !nonempty(raw.task_name) || !nonempty(info.name) || !nonempty(info.version)) throw new Error("Expected a Harbor trial result with agent version, not an aggregate or invented verdict file.");
  if (Array.isArray(raw.step_results) && raw.step_results.length) throw new Error("Multi-step trial results are not supported.");
  const rewards = Object.values(obj(obj(raw.verifier_result).rewards));
  const reward = rewards.length === 1 && typeof rewards[0] === "number" && Number.isFinite(rewards[0]) && rewards[0] >= 0 && rewards[0] <= 1 ? rewards[0] : null;
  const model = obj(info.model_info);
  return {
    id: String(raw.trial_name), reward,
    error: raw.exception_info ? String(obj(raw.exception_info).exception_type || "Execution error") : typeof raw.finished_at !== "string" || !Number.isFinite(Date.parse(raw.finished_at)) ? "Trial is incomplete" : reward === null ? "Missing or unsupported scalar reward" : null,
    agent: `${info.name}${nonempty(info.version) ? `@${info.version}` : ""}`,
    ...(nonempty(model.name) ? { model: `${nonempty(model.provider) ? `${model.provider}/` : ""}${model.name}` } : {}),
  };
}
