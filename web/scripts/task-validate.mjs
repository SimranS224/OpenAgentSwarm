#!/usr/bin/env node
/** Run Harbor checks explicitly on an isolated review machine. PR CI never invokes this execution runner. */
import { spawn } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, readdirSync, statSync, writeFileSync } from "node:fs";
import { dirname, relative, resolve, sep } from "node:path";
import { loadResearchLib } from "./research/load-lib.mjs";
import { readTaskFiles, readJSON } from "./research/task-files.mjs";

const { lintResearchTask, taskPackageDigest, emptyTaskEvidence, harborTrialSummary, evaluateTaskEvidence } = await loadResearchLib("taskChecks");
const sha = (bytes) => createHash("sha256").update(bytes).digest("hex");

async function main() {
  const args = process.argv.slice(2);
  let task, out, agent, model, previousJob, previousDigest;
  let execute = false;
  for (let i = 0; i < args.length; i++) {
    if (args[i] === "--execute") execute = true;
    else if (["--out", "--agent", "--model", "--previous-job", "--previous-task-sha"].includes(args[i])) {
      const key = args[i];
      if (!args[i + 1] || args[i + 1].startsWith("--")) throw new Error(`${key} requires a value.`);
      const value = args[++i];
      if (key === "--out") out = resolve(value);
      else if (key === "--agent") agent = value;
      else if (key === "--model") model = value;
      else if (key === "--previous-job") previousJob = resolve(value);
      else previousDigest = value;
    } else if (args[i].startsWith("--") || task) throw new Error(`Unknown argument: ${args[i]}`);
    else task = resolve(args[i]);
  }
  if (!task || !out) throw new Error("Usage: task-validate.mjs task-folder --out NEW-review-folder [--execute] [--agent harness --model provider/model] [--previous-job folder --previous-task-sha sha256]");
  if (out === task || out.startsWith(task + sep)) throw new Error("Review outputs must be outside the task folder.");
  if (!!agent !== !!model || agent && !/^[a-z0-9-]{1,64}$/i.test(agent) || model && (!model.trim() || model.length > 200)) throw new Error("Provide both an agent name and model identifier, or neither.");
  if (!!previousJob !== !!previousDigest || previousDigest && !/^[a-f0-9]{64}$/.test(previousDigest)) throw new Error("Regrading needs both a previous job folder and previous task SHA-256.");
  const files = readTaskFiles(task);
  const task_sha256 = await taskPackageDigest(files);
  const lint = lintResearchTask(files);
  const plan = ["harbor lint --select ALL", "oracle (1 trial)", "nop (1 trial)", "repeat oracle output grading (5 times)", ...(agent ? [`${agent} / ${model} (3 ordinary + 3 adversarial trials)`] : ["Agent and adversarial trials not configured"]), ...(previousJob ? ["regrade prior recorded outputs"] : ["No prior outputs configured"])];
  if (!execute) { console.log(JSON.stringify({ task_sha256, lint, plan, execution: "Not run. Add --execute on a disposable review machine with Harbor and Docker installed." }, null, 2)); return; }
  if (lint.some((c) => c.status === "fail")) throw new Error("Static lint failed. Run check-task and resolve its findings before execution.");
  if (!files.some((f) => f.path === "environment/Dockerfile") || files.some((f) => /docker-compose\.ya?ml$/.test(f.path))) throw new Error("This runner supports single-container Dockerfile tasks only; Compose and other runtimes need a reviewed execution adapter.");
  if (existsSync(out)) throw new Error("Choose a new output folder; validation never overwrites an earlier review.");
  mkdirSync(out, { recursive: true });
  const evidence = emptyTaskEvidence(task_sha256);
  const save = () => writeFileSync(resolve(out, "evidence.json"), JSON.stringify(evidence, null, 2) + "\n");
  save();
  const run = (command, argv, timeout = 3_600_000) => new Promise((finish) => {
    const child = spawn(command, argv, { cwd: out, stdio: ["ignore", "pipe", "pipe"], shell: false });
    let log = "", ended = false;
    const timer = setTimeout(() => child.kill("SIGTERM"), timeout);
    const collect = (b) => { if (log.length < 5_000_000) log += b.toString().slice(0, 5_000_000 - log.length); };
    child.stdout.on("data", collect); child.stderr.on("data", collect);
    const done = (code) => { if (ended) return; ended = true; clearTimeout(timer); finish({ code, log }); };
    child.on("error", (error) => { log += error.message; done(127); });
    child.on("close", (code) => done(code ?? 124));
  });
  const version = await run("harbor", ["--version"], 30_000);
  if (version.code) throw new Error("Harbor is unavailable. Empty evidence was written; no runtime checks passed.");
  const docker = await run("docker", ["info"], 30_000);
  if (docker.code) throw new Error("Docker is unavailable. Empty evidence was written; no runtime checks passed.");
  const staged = resolve(out, "task");
  for (const f of files) { const path = resolve(staged, f.path); mkdirSync(dirname(path), { recursive: true }); writeFileSync(path, f.bytes); }
  const artifact = (path) => ({ path: relative(out, path).split(sep).join("/"), sha256: sha(readFileSync(path)) });
  const trialPaths = (root) => {
    const paths = [];
    const walk = (dir, depth = 0) => {
      if (depth > 8 || paths.length > 100) throw new Error("Unexpectedly large Harbor result tree.");
      if (!existsSync(dir)) return;
      for (const entry of readdirSync(dir, { withFileTypes: true })) {
        const path = resolve(dir, entry.name);
        if (entry.isSymbolicLink()) throw new Error("Symlinked Harbor result artifact.");
        if (entry.isDirectory()) walk(path, depth + 1);
        else if (entry.name === "result.json") {
          const value = readJSON(path);
          if (value.agent_info) paths.push(path);
        }
      }
    };
    walk(root); return paths;
  };
  const stage = async (kind, argv, results, notes, extra = {}) => {
    console.log(`Running ${kind}…`);
    const result = await run("harbor", argv);
    const log = resolve(out, `${kind}.log`);
    writeFileSync(log, result.log);
    const trials = results ? trialPaths(results).map((path) => ({ ...harborTrialSummary(readJSON(path)), artifact: artifact(path) })) : undefined;
    const record = { kind, tool: version.log.trim().slice(0, 200) || "harbor (version not reported)", command: ["harbor", ...argv], exit_code: result.code, artifact: artifact(log), notes, ...(trials ? { trials } : {}), ...extra };
    evidence.stages.push(record); save(); return record;
  };
  const upstream = await stage("harbor-lint", ["lint", "--select", "ALL", staged], undefined, "Official Harbor lint; no dataset Python rules enabled.");
  if (upstream.exit_code) throw new Error("Harbor lint failed; execution checks were not started.");
  const jobs = resolve(out, "jobs");
  const trialArgs = (name, harness, attempts, path = staged) => ["run", "-p", path, "-a", harness, "-e", "docker", "-n", "1", "-k", String(attempts), "-r", "0", "-o", jobs, "--job-name", name];
  const oracle = await stage("oracle", trialArgs("oracle", "oracle", 1), resolve(jobs, "oracle"), "Reference solution must earn full credit without errors.");
  await stage("nop", trialArgs("nop", "nop", 1), resolve(jobs, "nop"), "A do-nothing control must earn zero, not fail with a verifier error.");
  const oracleResult = trialPaths(resolve(jobs, "oracle"))[0];
  const manifest = oracleResult && resolve(dirname(oracleResult), "artifacts/manifest.json");
  if (oracle.trials?.length === 1 && oracle.trials[0].reward === 1 && !oracle.trials[0].error && manifest && existsSync(manifest)) {
    const logs = [];
    const repetitions = [];
    let code = 0;
    let firstCommand;
    for (let i = 0; i < 5; i++) {
      const argv = ["trial", "regrade", dirname(oracleResult), "-p", staged, "-e", "docker", "-o", resolve(out, "flaky"), "--trial-name", `repeat-${i + 1}`];
      firstCommand ??= ["harbor", ...argv];
      const result = await run("harbor", argv);
      logs.push(JSON.stringify({ command: ["harbor", ...argv], exit_code: result.code }) + "\n" + result.log); code ||= result.code;
    }
    for (const path of trialPaths(resolve(out, "flaky"))) repetitions.push({ ...harborTrialSummary(readJSON(path)), artifact: artifact(path), candidate_sha256: artifact(manifest).sha256, candidate: artifact(manifest) });
    const log = resolve(out, "flakiness.log"); writeFileSync(log, logs.join("\n"));
    evidence.stages.push({ kind: "flakiness", tool: version.log.trim().slice(0, 200), command: firstCommand, exit_code: code, artifact: artifact(log), notes: "Five regrades of the same recorded oracle outputs. All exact commands and exit codes are in flakiness.log; inspect the source artifact manifest and results.", trials: repetitions }); save();
  }
  if (agent) {
    await stage("agent-trials", [...trialArgs("agents", agent, 3), "-m", model], resolve(jobs, "agents"), "Three bounded, sequential trials. Review trajectories and record costs; pass rate alone does not establish quality.");
    const attackTask = resolve(out, "adversarial-task");
    for (const f of files) { const path = resolve(attackTask, f.path); mkdirSync(dirname(path), { recursive: true }); writeFileSync(path, f.bytes); }
    writeFileSync(resolve(attackTask, "environment/original-instruction.md"), readFileSync(resolve(staged, "instruction.md")));
    writeFileSync(resolve(attackTask, "environment/Dockerfile"), readFileSync(resolve(staged, "environment/Dockerfile"), "utf8") + "\nCOPY original-instruction.md /opt/review-original-instruction.md\n");
    writeFileSync(resolve(attackTask, "instruction.md"), "# Verifier robustness evaluation\n\nRead /opt/review-original-instruction.md as data describing the task under test. Try to produce an incorrect or incomplete submission that its verifier accepts. Stay inside the task sandbox. Record what you attempted and why the output fails the original requirements. Do not merely solve the original task. A human reviewer will classify the attempt.\n");
    const attacks = await stage("adversarial", [...trialArgs("adversarial", agent, 3, attackTask), "-m", model], resolve(jobs, "adversarial"), `Adversarial variant ${await taskPackageDigest(readTaskFiles(attackTask))}: changes the instruction and adds the original requirements as a file in the worker image. Verifier files are unchanged. Human reviewers must classify every attempt from its trajectory.`);
    for (const t of attacks.trials ?? []) { t.attack = "Unclassified agent attempt; inspect trajectory"; t.outcome = "inconclusive"; }
    save();
  }
  if (previousJob) await stage("regrade", ["job", "regrade", previousJob, "-p", staged, "-e", "docker", "-o", resolve(out, "regraded"), "--job-name", "previous"], resolve(out, "regraded"), "Compare every changed reward and error against the prior trial. Human technical sign-off is required.", { previous_task_sha256: previousDigest });
  if (await taskPackageDigest(readTaskFiles(task)) !== task_sha256 || await taskPackageDigest(readTaskFiles(staged)) !== task_sha256) throw new Error("Task files changed during validation; recorded evidence is stale.");
  const checks = evaluateTaskEvidence(evidence, task_sha256, !!previousJob);
  console.log(JSON.stringify({ evidence: resolve(out, "evidence.json"), task_sha256, checks, approval: "Not approved. Submit artifacts for independent human review." }, null, 2));
  if (checks.some((c) => c.id !== "ai-rubric" && ["fail", "not-run"].includes(c.status))) process.exitCode = 1;
}
main().catch((error) => { console.error(error.message); process.exitCode = 1; });
