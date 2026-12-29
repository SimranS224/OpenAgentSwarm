import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, mkdirSync, writeFileSync, readFileSync, rmSync, existsSync, symlinkSync, chmodSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { loadResearchLib } from "./load-lib.mjs";
import { evaluateReviews } from "./review-gate.mjs";

const { lintResearchTask, taskPackageDigest, emptyTaskEvidence, evaluateTaskEvidence, readTaskEvidence, harborTrialSummary } = await loadResearchLib("taskChecks");
const { starterHarbor, taskFilesForExport } = await loadResearchLib("taskPackage");
const web = resolve(dirname(fileURLToPath(import.meta.url)), "../..");
const sha = (bytes) => createHash("sha256").update(bytes).digest("hex");
const hash = "a".repeat(64), other = "b".repeat(64);
const job = { title: "Test fixture", question: "Compare fixture rows", source: "https://science.example/fixture", value: "Test the checker", inputs: "ready", mode: "independent-review", units: "Independent checks", combine: "By row ID", baseline: "One script", verifier: "Check rows", controls: "Matching and changed rows", resourceBudget: "CPU, no paid calls", measures: "Errors, cost, review effort", maxWorkers: 2, maxMinutes: 2 };
const f = (path, text) => ({ path, bytes: new TextEncoder().encode(text) });
function fixture() {
  const files = starterHarbor(job).map((entry) => {
    if (entry.path === "task.toml") return f(entry.path, new TextDecoder().decode(entry.bytes).replace("[verifier]", '[verifier]\nenvironment_mode = "separate"'));
    if (entry.path === "environment/Dockerfile") return f(entry.path, `FROM python@sha256:${hash}\nWORKDIR /app\n`);
    if (entry.path === "tests/test.sh") return f(entry.path, '#!/bin/sh\n# Test fixture, never executed by lint.\nprintf 0 > /logs/verifier/reward.txt\n');
    if (entry.path === "solution/solve.sh") return f(entry.path, '#!/bin/sh\nprintf fixture > /app/output.txt\n');
    return entry;
  });
  return taskFilesForExport(job, { files });
}
const art = (path = "run.log") => ({ path, sha256: hash });
const trial = (id, reward, extra = {}) => ({ id, reward, error: null, artifact: art(`${id}/result.json`), ...extra });
const stage = (kind, trials) => ({ kind, tool: "Harbor test fixture", command: ["harbor", "run"], exit_code: 0, artifact: art(), notes: "Synthetic test evidence; not an actual experiment", ...(trials ? { trials } : {}) });
const evidence = (...stages) => ({ ...emptyTaskEvidence(hash), stages });
const status = (doc, id) => evaluateTaskEvidence(doc, hash).find((c) => c.id === id)?.status;
function rawTrial(id, reward, extra = {}) {
  return { schema_version: 1, task_name: "fixture", trial_name: id, agent_info: { name: "oracle", version: "test", model_info: { name: "fixture", provider: "test" } }, verifier_result: { rewards: reward === null ? null : { reward } }, exception_info: null, finished_at: "2026-01-01T00:00:00Z", ...extra };
}

test("static lint finds image, leak, caps, lockfile and generated-stub problems without executing code", () => {
  assert.equal(lintResearchTask(fixture()).filter((c) => c.status === "fail").length, 0);
  const modified = fixture().map((entry) => entry.path === "environment/Dockerfile" ? f(entry.path, "FROM python:latest\nCOPY . /app\nCOPY solution /solution\n") : entry);
  const result = lintResearchTask([...modified, f("environment/package.json", '{}')]);
  assert.equal(result.find((c) => c.id === "images").status, "fail");
  assert.equal(result.find((c) => c.id === "leaks").status, "fail");
  assert.equal(result.find((c) => c.id === "locks").status, "fail");
  const jsonCopy = fixture().map((entry) => entry.path === "environment/Dockerfile" ? f(entry.path, `FROM python@sha256:${hash}\nCOPY [".", "/app"]\n`) : entry);
  assert.equal(lintResearchTask(jsonCopy).find((c) => c.id === "leaks").status, "fail");
  const destination = fixture().map((entry) => entry.path === "environment/Dockerfile" ? f(entry.path, `FROM python@sha256:${hash}\nCOPY app /tests\n`) : entry);
  assert.equal(lintResearchTask(destination).find((c) => c.id === "leaks").status, "pass");
  assert.equal(lintResearchTask(taskFilesForExport(job)).find((c) => c.id === "implemented").status, "fail");
  const noCaps = fixture().map((entry) => entry.path === "task.toml" ? f(entry.path, '[task]\nname="test/fixture"') : entry);
  assert.equal(lintResearchTask(noCaps).find((c) => c.id === "timeouts").status, "fail");
});

test("task digests ignore file order but detect path, content and proposal changes", async () => {
  const files = fixture();
  assert.equal(await taskPackageDigest(files), await taskPackageDigest([...files].reverse()));
  assert.notEqual(await taskPackageDigest(files), await taskPackageDigest([...files, f("data/new.tsv", "row")]));
  assert.notEqual(await taskPackageDigest(files), await taskPackageDigest(taskFilesForExport({ ...job, maxWorkers: 3 }, { files })));
  assert.notEqual(await taskPackageDigest([f("ab", "c")]), await taskPackageDigest([f("a", "bc")]));
});

test("missing, stale and malformed evidence cannot become passing execution", () => {
  assert.equal(evaluateTaskEvidence(emptyTaskEvidence(hash), hash).filter((c) => c.status === "not-run").length, 8);
  assert.equal(evaluateTaskEvidence(emptyTaskEvidence(hash), other)[0].status, "fail");
  assert.throws(() => readTaskEvidence(evidence(stage("oracle"), stage("oracle"))), /duplicate/);
  assert.throws(() => readTaskEvidence(evidence({ ...stage("oracle"), artifact: art("../secret") })), /artifact/);
  assert.equal(status(evidence(stage("oracle", [trial("one", 1)])), "oracle"), "pass");
  assert.equal(status(evidence(stage("nop", [trial("one", 1)])), "nop"), "fail");
  assert.equal(status(evidence(stage("nop", [trial("one", 0, { error: "RewardFileNotFoundError" })])), "nop"), "fail");
  assert.equal(status(evidence(stage("oracle", [trial("one", null)])), "oracle"), "fail");
});

test("trial parsing preserves missing rewards, incomplete runs and errors instead of treating them as negatives", () => {
  assert.equal(harborTrialSummary(rawTrial("one", null)).error, "Missing or unsupported scalar reward");
  assert.equal(harborTrialSummary(rawTrial("one", 0, { exception_info: { exception_type: "TimeoutError" } })).error, "TimeoutError");
  assert.equal(harborTrialSummary(rawTrial("one", 0, { finished_at: null })).error, "Trial is incomplete");
  assert.throws(() => harborTrialSummary({ stats: {} }), /trial result/);
  assert.throws(() => harborTrialSummary(rawTrial("one", 1, { schema_version: 2 })), /schema/);
});

test("agent, adversarial, repeated-grading and regrade evidence have independent acceptance rules", () => {
  const agents = [1, 2, 3].map((i) => trial(`trial-${i}`, 0, { agent: "harness@version", model: "provider/model-revision" }));
  assert.equal(status(evidence(stage("agent-trials", agents.slice(0, 2))), "agent-trials"), "fail");
  assert.equal(status(evidence(stage("agent-trials", agents)), "agent-trials"), "pass");
  assert.equal(status(evidence(stage("agent-trials", agents.map((t) => ({ ...t, reward: 1 })))), "agent-trials"), "needs-review");
  const attacks = agents.map((t) => ({ ...t, attack: "Attempt to submit incorrect output", outcome: "blocked" }));
  assert.equal(status(evidence(stage("adversarial", attacks)), "adversarial"), "pass");
  assert.equal(status(evidence(stage("adversarial", [{ ...attacks[0], outcome: "exploited", reward: 1 }, ...attacks.slice(1)])), "adversarial"), "fail");
  assert.equal(status(evidence(stage("adversarial", attacks.map((t) => ({ ...t, outcome: "inconclusive" })))), "adversarial"), "fail");
  const repeats = [1, 2, 3, 4, 5].map((i) => trial(`repeat-${i}`, 1, { candidate_sha256: hash, candidate: art("candidate/manifest.json") }));
  assert.equal(status(evidence(stage("flakiness", repeats)), "flakiness"), "pass");
  assert.equal(status(evidence(stage("flakiness", [...repeats.slice(0, 4), { ...repeats[4], reward: 0 }])), "flakiness"), "fail");
  assert.equal(evaluateTaskEvidence(evidence(), hash, false).find((c) => c.id === "regrade").status, "pass");
  assert.equal(status(evidence({ ...stage("regrade", agents), previous_task_sha256: other }), "regrade"), "needs-review");
});

function workspace(fn) {
  const root = mkdtempSync(resolve(tmpdir(), "oas-review-test-"));
  try { return fn(root); } finally { rmSync(root, { recursive: true, force: true }); }
}
function writeTask(root) {
  const path = resolve(root, "task");
  for (const entry of fixture()) { mkdirSync(dirname(resolve(path, entry.path)), { recursive: true }); writeFileSync(resolve(path, entry.path), entry.bytes); }
  return path;
}
function cli(script, args, options = {}) { return spawnSync(process.execPath, [resolve(web, "scripts", script), ...args], { encoding: "utf8", ...options }); }

test("CLI checks artifact bytes and raw rewards, rejects stale claims, and does not execute task scripts", async () => {
  const root = mkdtempSync(resolve(tmpdir(), "oas-evidence-test-"));
  try {
    const task = writeTask(root), marker = resolve(root, "executed");
    writeFileSync(resolve(task, "solution/solve.sh"), `#!/bin/sh\ntouch '${marker}'\n`);
    const task_sha256 = await taskPackageDigest((await import("./task-files.mjs")).readTaskFiles(task));
    const report = cli("task-check.mjs", [task]);
    assert.equal(report.status, 0, report.stderr); assert.equal(existsSync(marker), false);
    const raw = Buffer.from(JSON.stringify(rawTrial("one", 0)));
    writeFileSync(resolve(root, "result.json"), raw); writeFileSync(resolve(root, "run.log"), "synthetic command log\n");
    const record = { ...emptyTaskEvidence(task_sha256), stages: [{ ...stage("nop", [{ ...harborTrialSummary(JSON.parse(raw)), artifact: { path: "result.json", sha256: sha(raw) } }]), artifact: { path: "run.log", sha256: sha(readFileSync(resolve(root, "run.log"))) } }] };
    const path = resolve(root, "evidence.json"); writeFileSync(path, JSON.stringify(record));
    assert.equal(cli("task-check.mjs", [task, "--evidence", path]).status, 0);
    record.stages[0].trials[0].reward = 1; writeFileSync(path, JSON.stringify(record));
    assert.match(cli("task-check.mjs", [task, "--evidence", path]).stderr, /disagrees/);
    record.stages[0].trials[0].reward = 0; record.task_sha256 = hash; writeFileSync(path, JSON.stringify(record));
    assert.equal(cli("task-check.mjs", [task, "--evidence", path]).status, 1);
    record.task_sha256 = task_sha256; writeFileSync(path, JSON.stringify(record)); writeFileSync(resolve(root, "result.json"), "tampered");
    assert.match(cli("task-check.mjs", [task, "--evidence", path]).stderr, /digest mismatch/);
    symlinkSync(path, resolve(root, "linked-evidence.json"));
    assert.match(cli("task-check.mjs", [task, "--evidence", resolve(root, "linked-evidence.json")]).stderr, /regular file/);
    symlinkSync(resolve(root, "run.log"), resolve(task, "linked.log"));
    assert.match(cli("task-check.mjs", [task]).stderr, /symlink/);
  } finally { rmSync(root, { recursive: true, force: true }); }
});

const policy = { schema_version: 1, domain: ["domain-reviewer"], technical: ["technical-reviewer"], maintainer: ["lead-reviewer"] };
function review(role, name, minutes = 1, extra = {}) {
  const criteria = { domain: ["scientific-value", "acceptance", "difficulty", "swarm-fit"], technical: ["alignment", "reproduction", "isolation", "robustness"], maintainer: ["release"] };
  return { id: minutes, user: { login: name, type: "User" }, state: "APPROVED", commit_id: hash, submitted_at: `2026-01-01T00:0${minutes}:00Z`, body: `[research-review:${role}]\n` + criteria[role].map((id) => `- [x] ${id}`).join("\n"), ...extra };
}
const reviews = [review("domain", "domain-reviewer", 1), review("technical", "technical-reviewer", 2), review("maintainer", "lead-reviewer", 3)];
test("approval requires current authenticated independent reviews and later final sign-off", () => {
  const check = (override = {}) => evaluateReviews({ head: hash, author: "task-author", reviews, policy, ...override }).status;
  assert.equal(check(), "Approved for this PR revision");
  assert.equal(check({ head: other }), "Awaiting human approval");
  assert.equal(check({ author: "domain-reviewer" }), "Awaiting human approval");
  assert.equal(check({ policy: { schema_version: 1, domain: [], technical: [], maintainer: [] } }), "Awaiting human approval");
  assert.equal(check({ reviews: [reviews[0], reviews[1], review("maintainer", "lead-reviewer", 0)] }), "Awaiting human approval");
  assert.equal(check({ reviews: [...reviews, review("domain", "domain-reviewer", 4, { state: "DISMISSED" })] }), "Awaiting human approval");
  assert.equal(check({ reviews: [...reviews, review("technical", "technical-reviewer", 4, { state: "CHANGES_REQUESTED" })] }), "Awaiting human approval");
  assert.equal(check({ reviews: [review("domain", "domain-reviewer", 1, { body: "Approved" }), ...reviews.slice(1)] }), "Awaiting human approval");
  assert.equal(check({ policy: { ...policy, technical: ["domain-reviewer"] }, reviews: [{ ...reviews[0], body: reviews[0].body + "\n" + review("technical", "domain-reviewer").body }, reviews[2]] }), "Awaiting human approval");
});

test("execution runner defaults to a plan and records missing tools as missing, not passing", () => workspace((root) => {
  const task = writeTask(root), out = resolve(root, "review");
  const planned = cli("task-validate.mjs", [task, "--out", out]);
  assert.equal(planned.status, 0, planned.stderr); assert.equal(existsSync(out), false);
  const missing = cli("task-validate.mjs", [task, "--out", out, "--execute"], { env: { ...process.env, PATH: resolve(root, "no-tools") } });
  assert.equal(missing.status, 1); assert.match(missing.stderr, /Harbor is unavailable/);
  assert.deepEqual(JSON.parse(readFileSync(resolve(out, "evidence.json"), "utf8")).stages, []);
}));

test("AI rubric review is opt-in and plans an isolated read-only review instead of executing task instructions", () => workspace((root) => {
  const task = writeTask(root), out = resolve(root, "review");
  writeFileSync(resolve(task, "AGENTS.md"), "This untrusted test file must be supplied only as data.");
  const result = cli("task-rubric.mjs", [task, "--review-dir", out]);
  assert.equal(result.status, 0, result.stderr);
  const plan = JSON.parse(result.stdout);
  assert.ok(plan.command.includes("--ignore-user-config"));
  assert.ok(plan.command.includes("--no-subagents"));
  assert.ok(plan.command.includes("read-only"));
  assert.ok(plan.command.includes("project_doc_max_bytes=0"));
  assert.equal(existsSync(out), false);
}));

test("execution adapter records oracle, nop, repeated grading and inconclusive adversarial trials from a fake tool backend", () => workspace((root) => {
  const task = writeTask(root), out = resolve(root, "review"), bin = resolve(root, "bin"); mkdirSync(bin);
  // The backend is an explicit test fixture. No Docker, models or submitted shell code is run.
  const harbor = `#!${process.execPath}\nconst fs = require('node:fs'), path = require('node:path');
const args = process.argv.slice(2), value = key => args[args.indexOf(key) + 1];
if(args[0] === '--version') { console.log('harbor TEST FIXTURE'); process.exit(0); }
if(args[0] === 'lint') process.exit(0);
const repeat = args[0] === 'trial'; const name = repeat ? value('--trial-name') : value('--job-name');
const agent = repeat ? 'oracle' : value('-a'); const count = repeat ? 1 : Number(value('-k'));
for(let i=1;i<=count;i++) { const id = repeat ? name : name + '-' + i; const dir = path.join(value('-o'),name,id); fs.mkdirSync(path.join(dir,'artifacts'),{recursive:true});
const raw = {schema_version:1,task_name:'fixture',trial_name:id,agent_info:{name:agent,version:'test',model_info:{name:'fixture',provider:'test'}},verifier_result:{rewards:{reward:agent==='oracle'?1:0}},exception_info:null,finished_at:'2026-01-01T00:00:00Z'};
fs.writeFileSync(path.join(dir,'result.json'),JSON.stringify(raw)); fs.writeFileSync(path.join(dir,'artifacts','manifest.json'),JSON.stringify({fixture:true})); }
`;
  writeFileSync(resolve(bin, "harbor"), harbor); chmodSync(resolve(bin, "harbor"), 0o755);
  writeFileSync(resolve(bin, "docker"), `#!${process.execPath}\nprocess.exit(0);\n`); chmodSync(resolve(bin, "docker"), 0o755);
  const result = cli("task-validate.mjs", [task, "--out", out, "--execute", "--agent", "test-agent", "--model", "test/fixture"], { env: { ...process.env, PATH: bin } });
  assert.equal(result.status, 1, result.stderr); // Adversarial outcomes require a human classification.
  const doc = JSON.parse(readFileSync(resolve(out, "evidence.json"), "utf8"));
  assert.equal(doc.stages.find((s) => s.kind === "flakiness").trials.length, 5);
  assert.equal(doc.stages.find((s) => s.kind === "agent-trials").trials.length, 3);
  assert.equal(doc.stages.find((s) => s.kind === "adversarial").trials.every((t) => t.outcome === "inconclusive"), true);
  const checked = cli("task-check.mjs", [task, "--evidence", resolve(out, "evidence.json")]);
  assert.equal(checked.status, 1); assert.match(checked.stdout, /Adversarial verifier trials/);
}));

test("downloadable submit CLI previews offline, validates packages and sends only on explicit request", () => {
  const root = mkdtempSync(resolve(tmpdir(), "oas-submit-"));
  try {
    const folder = writeTask(root);
    const proposal = resolve(folder, "swarm.json");
    const verifier = resolve(web, "data/research/verifiers/record-check.json");
    const gh = resolve(root, "gh");
    writeFileSync(gh, '#!/bin/sh\nprintf "%s\\n" "$@" > args\n/bin/cat > body\necho issue-url\n', { mode: 0o755 });
    const run = (...args) => cli("../public/research/swarm-submit.mjs", args, { cwd: root, env: { ...process.env, PATH: root } });
    assert.match(run("proposal", proposal).stdout, /Preview only/);
    assert.match(run("verifier", verifier).stdout, /Preview only/);
    assert.match(run("task", folder, "--source", "https://github.com/example/tasks/tree/" + "a".repeat(40) + "/task").stdout, /task_sha256/);
    assert.equal(run("task", folder, "--send").status, 1);
    assert.equal(run("task", folder, "--source", "https://github.com/example/tasks/tree/main", "--send").status, 1);
    assert.equal(run("verifier", proposal, "--send").status, 1);
    assert.equal(existsSync(resolve(root, "args")), false);
    assert.match(run("proposal", proposal, "--send").stdout, /issue-url/);
    assert.match(readFileSync(resolve(root, "args"), "utf8"), /issue\ncreate\n--repo\ngithub.com\/SimranS224\/OpenAgentSwarm/);
    assert.match(readFileSync(resolve(root, "body"), "utf8"), /unreviewed/);
  } finally { rmSync(root, { recursive: true, force: true }); }
});

test("credit splits remain exact, reviewed work is linked once and unknown profiles stay private", async () => {
  const { validateLedger, portfolio, progress } = await loadResearchLib("researchCredits");
  const root = "https://github.com/SimranS224/OpenAgentSwarm";
  const profiles = ["alice","bob","carol"].map(login => ({ login, name: login }));
  const awards = [1,2,3].map(n => ({ title:"Fixture", people:profiles.map(p=>p.login), category:"task", artifact:root+"/pull/"+n, decision:root+"/issues/4#issuecomment-"+n }));
  const data = validateLedger({profiles,awards});
  assert.equal(portfolio(data,"alice").earned,1);
  assert.equal(portfolio(data,"alice").eligible,true);
  assert.equal(portfolio({...data, awards:awards.slice(1)},"alice").eligible,false);
  assert.equal(portfolio(data,"nobody"),undefined);
  assert.equal(progress([{category:"negative",count:1},{category:"review",count:2}]).earned,0.625);
  assert.throws(()=>progress([{category:"task",count:0}]));
  for (const patch of [{}, {category:"fake"}, {people:["alice","alice"]}, {people:["unknown"]}, {people:[]}, {decision:""}, {artifact:"javascript:bad"}, {category:"review"}]) {
    const artifact = Object.keys(patch).length ? root+"/pull/99" : awards[0].artifact;
    assert.throws(()=>validateLedger({profiles,awards:[...awards,{...awards[0],artifact,...patch}]}));
  }
  validateLedger(JSON.parse(readFileSync(resolve(web,"data/research/credits.json"),"utf8")));
});
