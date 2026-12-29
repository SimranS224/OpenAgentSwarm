/** Public controls exercise a verifier's contract; they are not a hidden evaluation. */
export type VerifierSubmission = {
  schema_version: 1;
  id: string;
  task_id: string;
  description: string;
  kind: "deterministic" | "model-assisted";
  implementation: { path: string; sha256: string; command: string; license: string; environment: string };
  model?: { revision: string; prompt: string; tools: string; token_limit: number };
  input_description: string;
  scope: string;
  limits: { timeout_seconds: number; memory_mb: number; network: "none" | "required" };
  fixtures: { id: string; group: string; input: unknown; expected: Verdict; reason: string }[];
};

export type Verdict = "accept" | "reject" | "abstain";
export type VerifierPrediction = { id: string; verdict: Verdict };
const object = (x: unknown): x is Record<string, unknown> => !!x && typeof x === "object" && !Array.isArray(x);
const text = (x: unknown, max = 8000): x is string => typeof x === "string" && !!x.trim() && x.length <= max;
const integer = (x: unknown, min: number, max: number) => Number.isInteger(x) && Number(x) >= min && Number(x) <= max;
const verdict = (x: unknown): x is Verdict => x === "accept" || x === "reject" || x === "abstain";

function boundedJSON(value: unknown) {
  const stack: { value: unknown; depth: number }[] = [{ value, depth: 0 }];
  let nodes = 0;
  while (stack.length) {
    const item = stack.pop()!;
    if (++nodes > 10000 || item.depth > 16) return false;
    if (item.value === null || typeof item.value === "string" || typeof item.value === "boolean") continue;
    if (typeof item.value === "number") { if (!Number.isFinite(item.value)) return false; continue; }
    if (!Array.isArray(item.value) && !object(item.value)) return false;
    for (const child of Object.values(item.value)) stack.push({ value: child, depth: item.depth + 1 });
  }
  return true;
}

/** Reject absolute paths, traversal and shell-special path syntax; commands remain uninterpreted text. */
export const verifierPath = (path: unknown): path is string => typeof path === "string" &&
  path.length <= 240 && /^[a-zA-Z0-9_./-]+$/.test(path) && !path.startsWith("/") &&
  path.split("/").every((part) => part !== "" && !part.startsWith("."));

/** Validate metadata without fetching a source URL or executing any submitted command. */
export function validateVerifier(value: unknown): { ok: true; data: VerifierSubmission } | { ok: false; errors: string[] } {
  const errors: string[] = [];
  if (!object(value)) return { ok: false, errors: ["Submission must be a JSON object."] };
  if (!boundedJSON(value)) return { ok: false, errors: ["Submission JSON exceeds 16 nesting levels or 10000 values."] };
  if (value.schema_version !== 1) errors.push("schema_version must be 1.");
  if (typeof value.id !== "string" || !/^[a-z][a-z0-9-]{2,63}$/.test(value.id)) errors.push("id must be a lowercase slug, 3–64 characters.");
  for (const key of ["task_id", "description", "input_description", "scope"] as const) if (!text(value[key])) errors.push(`${key} is required (maximum 8000 characters).`);
  if (value.kind !== "deterministic" && value.kind !== "model-assisted") errors.push("kind must be deterministic or model-assisted.");
  const implementation = object(value.implementation) ? value.implementation : {};
  if (!verifierPath(implementation.path)) errors.push("implementation.path must be a relative file path without traversal.");
  if (typeof implementation.sha256 !== "string" || !/^[a-f0-9]{64}$/.test(implementation.sha256)) errors.push("implementation.sha256 must be the source file's 64-character SHA-256 digest.");
  if (!text(implementation.command)) errors.push("implementation.command is required.");
  if (!text(implementation.license, 200)) errors.push("implementation.license is required.");
  if (!text(implementation.environment)) errors.push("implementation.environment must record runtime and dependency versions.");
  if (value.kind === "model-assisted") {
    const model = object(value.model) ? value.model : {};
    for (const key of ["revision", "prompt", "tools"] as const) if (!text(model[key])) errors.push(`model.${key} is required for a model-assisted verifier.`);
    if (!integer(model.token_limit, 1, 1_000_000)) errors.push("model.token_limit must be an integer from 1 to 1000000.");
  }
  const limits = object(value.limits) ? value.limits : {};
  if (!integer(limits.timeout_seconds, 1, 3600)) errors.push("limits.timeout_seconds must be an integer from 1 to 3600.");
  if (!integer(limits.memory_mb, 32, 65536)) errors.push("limits.memory_mb must be an integer from 32 to 65536.");
  if (limits.network !== "none" && limits.network !== "required") errors.push("limits.network must be none or required.");
  const ids = new Set<string>();
  let positive = 0, negative = 0;
  if (!Array.isArray(value.fixtures) || value.fixtures.length < 2 || value.fixtures.length > 200) errors.push("Include 2–200 public control fixtures.");
  else value.fixtures.forEach((item, i) => {
    if (!object(item)) { errors.push(`fixtures[${i}] must be an object.`); return; }
    if (!text(item.id, 120) || ids.has(item.id)) errors.push(`fixtures[${i}].id must be nonempty and unique.`);
    else ids.add(item.id);
    if (!text(item.group, 120)) errors.push(`fixtures[${i}].group must identify its source example.`);
    if (!("input" in item)) errors.push(`fixtures[${i}].input is required.`);
    else if (!boundedJSON(item.input)) errors.push(`fixtures[${i}].input must be JSON with at most 16 nesting levels and 10000 values.`);
    if (!verdict(item.expected)) errors.push(`fixtures[${i}].expected must be accept, reject or abstain.`);
    if (!text(item.reason)) errors.push(`fixtures[${i}].reason must explain the expected verdict.`);
    if (item.expected === "accept") positive++;
    if (item.expected === "reject") negative++;
  });
  if (!positive || !negative) errors.push("Include at least one valid control (accept) and one invalid control (reject).");
  return errors.length ? { ok: false, errors } : { ok: true, data: value as unknown as VerifierSubmission };
}

/** Score a submitted verdict file against public labels. Every fixture must have exactly one verdict. */
export function scoreVerifier(manifest: VerifierSubmission, predictions: unknown) {
  if (!Array.isArray(predictions)) throw new Error("Verdicts must be an array of {id, verdict} records.");
  const expected = new Set(manifest.fixtures.map((f) => f.id));
  const observed = new Map<string, Verdict>();
  for (const row of predictions) {
    if (!object(row) || !text(row.id, 120) || !expected.has(row.id) || !verdict(row.verdict) || observed.has(row.id))
      throw new Error("Verdicts contain an unknown ID, duplicate ID or invalid verdict.");
    observed.set(row.id, row.verdict);
  }
  if (observed.size !== expected.size) throw new Error("A verdict is required for every fixture; use abstain explicitly when needed.");
  const groups = new Map<string, typeof manifest.fixtures>();
  let correct = 0, falseAccepts = 0, falseRejects = 0, abstentions = 0, positives = 0, negatives = 0;
  for (const fixture of manifest.fixtures) {
    const actual = observed.get(fixture.id)!;
    if (actual === fixture.expected) correct++;
    if (actual === "abstain") abstentions++;
    if (fixture.expected === "accept") { positives++; if (actual === "reject") falseRejects++; }
    if (fixture.expected === "reject") { negatives++; if (actual === "accept") falseAccepts++; }
    groups.set(fixture.group, [...(groups.get(fixture.group) ?? []), fixture]);
  }
  const paired = [...groups.values()].filter((g) => g.some((f) => f.expected === "accept") && g.some((f) => f.expected === "reject"));
  return {
    fixtures: expected.size, matched_expected: correct, false_accepts: falseAccepts, negative_controls: negatives,
    false_rejects: falseRejects, positive_controls: positives, abstentions,
    complete_control_groups: paired.filter((g) => g.every((f) => observed.get(f.id) === f.expected)).length,
    paired_control_groups: paired.length,
    evaluation: "Public controls only; no held-out or independent approval." as const,
  };
}
