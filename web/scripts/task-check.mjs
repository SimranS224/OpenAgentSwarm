#!/usr/bin/env node
/** Static task lint and revision/artifact evidence checks; never executes submitted code. */
import { existsSync, readdirSync, realpathSync, writeFileSync, lstatSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { relative, sep, basename } from "node:path";
import { execFileSync, spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import { loadResearchLib } from "./research/load-lib.mjs";
import { readTaskFiles, readJSON, verifyArtifact } from "./research/task-files.mjs";

const web = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const { lintResearchTask, taskPackageDigest, emptyTaskEvidence, readTaskEvidence, evaluateTaskEvidence, harborTrialSummary } = await loadResearchLib("taskChecks");
try {
  const args = process.argv.slice(2);
  let task, evidencePath, output, template, base;
  let tasks = false, complete = false, newTask = false;
  for (let i = 0; i < args.length; i++) {
    if (args[i] === "--base-ref") {
      base = args[++i];
      if (!/^[a-f0-9]{40,64}$/.test(base ?? "")) throw new Error("--base-ref requires a trusted Git commit SHA.");
    } else if (["--evidence", "--out", "--template"].includes(args[i])) {
      const key = args[i];
      if (!args[i + 1] || args[i + 1].startsWith("--")) throw new Error(`${key} requires a path.`);
      const value = resolve(args[++i]);
      if (key === "--evidence") evidencePath = value;
      else if (key === "--out") output = value;
      else template = value;
    } else if (args[i] === "--tasks") tasks = true;
    else if (args[i] === "--require-complete") complete = true;
    else if (args[i] === "--new-task") newTask = true;
    else if (args[i].startsWith("--") || task) throw new Error(`Unknown argument: ${args[i]}`);
    else task = resolve(args[i]);
  }
  if (tasks && (task || evidencePath || template)) throw new Error("--tasks cannot be combined with a single task, evidence or template.");
  if (base && newTask) throw new Error("Use either --base-ref or the local --new-task override, not both.");
  const folder = resolve(web, "../research-tasks");
  const roots = tasks ? (existsSync(folder) ? readdirSync(folder, { withFileTypes: true }).filter((d) => d.isDirectory()).map((d) => resolve(folder, d.name)) : []) : task ? [task] : [];
  if (!tasks && !task) throw new Error("Usage: npm run check-task -- <task-folder> [--evidence review/evidence.json] [--template review/evidence.json] [--require-complete] [--new-task], or --tasks");
  const reports = [];
  for (const selectedRoot of roots) {
    if (lstatSync(selectedRoot).isSymbolicLink()) throw new Error("Task root cannot be a symlink.");
    const root = realpathSync(selectedRoot);
    const files = readTaskFiles(root);
    const task_sha256 = await taskPackageDigest(files);
    const lint = lintResearchTask(files);
    let regradeRequired = !newTask;
    if (base) {
      const repo = realpathSync(resolve(web, ".."));
      const rel = relative(repo, root).split(sep).join("/");
      if (rel.startsWith("../") || !rel.startsWith("research-tasks/")) throw new Error("--base-ref is supported for repository research-tasks only.");
      execFileSync("git", ["cat-file", "-e", `${base}^{commit}`], { cwd: repo, stdio: "pipe" });
      const existed = spawnSync("git", ["cat-file", "-e", `${base}:${rel}/task.toml`], { cwd: repo, stdio: "ignore" }).status === 0;
      const changed = execFileSync("git", ["diff", "--name-only", base, "--", `${rel}/tests`, `${rel}/task.toml`, `${rel}/environment`], { cwd: repo, encoding: "utf8" }).trim();
      regradeRequired = existed && !!changed;
    }
    const recorded = evidencePath ?? (tasks && existsSync(resolve(web, "../research-reviews", basename(root), "evidence.json")) ? resolve(web, "../research-reviews", basename(root), "evidence.json") : undefined);
    let evidence = emptyTaskEvidence(task_sha256), artifacts = "not supplied";
    if (template) writeFileSync(template, JSON.stringify(evidence, null, 2) + "\n", { flag: "wx" });
    if (recorded) {
      if (tasks && realpathSync(recorded) !== recorded) throw new Error("Registry review paths cannot contain symlinks.");
      evidence = readTaskEvidence(readJSON(recorded));
      let artifactBytes = 0;
      const verified = (a) => {
        const bytes = verifyArtifact(dirname(recorded), a);
        artifactBytes += bytes.length;
        if (artifactBytes > 100_000_000) throw new Error("Review artifacts exceed the 100 MB validation limit.");
        return bytes;
      };
      for (const stage of evidence.stages) {
        verified(stage.artifact);
        for (const trial of stage.trials ?? []) {
          const bytes = verified(trial.artifact);
          const raw = harborTrialSummary(JSON.parse(bytes.toString("utf8")));
          if (raw.id !== trial.id || raw.reward !== trial.reward || raw.error !== trial.error || trial.agent && trial.agent !== raw.agent || trial.model && trial.model !== raw.model) throw new Error(`Trial summary disagrees with its Harbor result: ${trial.id}`);
          if (trial.candidate) verified(trial.candidate);
        }
      }
      artifacts = "digests checked; origin and semantic judgments require human review";
    }
    const execution = evaluateTaskEvidence(evidence, task_sha256, regradeRequired);
    const blockers = [...lint, ...execution.filter((c) => c.status === "fail" || complete && c.id !== "ai-rubric")].filter((c) => c.status === "fail" || c.status === "not-run");
    if (blockers.length) process.exitCode = 1;
    reports.push({ task: root, task_sha256, lint, execution, artifacts, human_approval: "Not evaluated. Use authenticated PR review gate; evidence JSON cannot approve a task.", status: blockers.length ? "Blocked" : "Awaiting human review" });
  }
  const report = { tasks: reports, note: "Static and recorded-evidence checks only. No task code executed or approved." };
  if (output) writeFileSync(output, JSON.stringify(report, null, 2) + "\n");
  console.log(JSON.stringify(report, null, 2));
} catch (error) { console.error(error instanceof Error ? error.message : String(error)); process.exitCode = 1; }
