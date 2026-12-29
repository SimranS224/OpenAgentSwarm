import { expect, test } from "@playwright/test";
import AxeBuilder from "@axe-core/playwright";
import { isResearch, researchRecord, researchSections, researchBrief } from "../lib/research";
import type { TaskDetail } from "../lib/types";
import { HOST } from "./fake-index.mjs";
import { listen } from "./checks.mts";
import { reviewSwarmJob, type SwarmJob } from "../lib/swarmFit";
import { scoreVerifier, validateVerifier, type VerifierSubmission } from "../lib/verifiers";
import { mkdtempSync, readFileSync, rmSync, writeFileSync, existsSync, symlinkSync, mkdirSync } from "node:fs";
import { dirname, join } from "node:path";
import { tmpdir } from "node:os";
import { createHash } from "node:crypto";
import { execFileSync, spawnSync } from "node:child_process";
import { unzipSync, strFromU8 } from "fflate";
import { exportHarbor, importHarbor, normalizeTaskFiles, proposalDocument, readProposal, starterHarbor, type TaskFile } from "../lib/taskPackage";
import { emptyTaskEvidence } from "../lib/taskChecks";

const base = `/s/${HOST}/research/research`;
const verifierExample: VerifierSubmission = JSON.parse(readFileSync(new URL("../data/research/verifiers/record-check.json", import.meta.url), "utf8"));

const packageJob: SwarmJob = { title: "Archive comparison", question: "Compare the pinned records.", source: "https://science.example/archive", value: "Resolve discrepancies", inputs: "ready", mode: "independent-review", units: "Independent checks", combine: "Review disagreements", baseline: "One script", verifier: "Compare records", controls: "Matching and altered rows", resourceBudget: "CPU only", measures: "Error rate, cost and review time", maxWorkers: 2, maxMinutes: 15 };
const taskFile = (path: string, value: string): TaskFile => ({ path, bytes: new TextEncoder().encode(value) });

test("research navigation explains the contribution sections and highlights the current page", async ({ page }) => {
  await page.goto("/research");
  const nav = page.getByRole("navigation", { name: "Research sections", exact: true });
  const resources=page.getByRole("navigation",{name:"Research resources"});
  await expect(nav.getByRole("link")).toHaveCount(5);
  await expect(resources.getByRole("link")).toHaveCount(6);
  await expect(nav.locator("summary")).toHaveCount(0);
  await expect(nav.getByRole("link", { name: /^Tasks/ })).toHaveAttribute("aria-current", "page");
  await nav.getByRole("link", { name: /^Propose/ }).click();
  await expect(page).toHaveURL(/\/research\/propose$/);
  await expect(nav.getByRole("link", { name: /^Propose/ })).toHaveAttribute("aria-current", "page");
  await nav.getByRole("link", { name: /^Verifiers/ }).click();
  await expect(page.getByRole("heading", { name: "Submit a verifier", exact: true })).toBeVisible();
  await resources.getByRole("link", { name: /^CLI/ }).click();
  await expect(page.locator("pre").last()).toContainText("proposal swarm-job-proposal.json");
  await page.getByRole("button", { name: "Verifier", exact: true }).click();
  await expect(page.locator("pre").last()).toContainText("verifier manifest.json");
  await page.getByRole("button", { name: "Harbor task" }).click();
  await expect(page.locator("pre").last()).toContainText("task ./task --source");
  await resources.getByRole("link", { name: /^About/ }).click();
  await expect(page.getByRole("heading", { name: "Open Swarm Research" })).toBeVisible();
  await resources.getByRole("link", { name: /^Guide/ }).click();
  await expect(page.getByRole("heading", { name: "Contribute an analysis", exact: true })).toBeVisible();
});

test("a research proposal draft can be saved and restored before required fields are complete", async ({ page }) => {
  await page.goto("/research/propose");
  await page.getByLabel("Job title", { exact: true }).fill("Unfinished proposal");
  const pending = page.waitForEvent("download");
  await page.getByRole("button", { name: "Save draft JSON", exact: true }).click();
  const doc = JSON.parse(readFileSync((await (await pending).path())!, "utf8"));
  expect(doc.proposal.source).toBe(""); expect(doc.proposal.maxWorkers).toBe(0);
  expect(doc.review_status).toBe("unreviewed");
  await page.getByLabel("Job title", { exact: true }).fill("Changed");
  await page.getByText("Import a Harbor folder or proposal JSON").click();
  await page.getByLabel("Import proposal JSON", { exact: true }).setInputFiles({ name: "draft.json", mimeType: "application/json", buffer: Buffer.from(JSON.stringify(doc)) });
  await expect(page.getByLabel("Job title", { exact: true })).toHaveValue("Unfinished proposal");
});

test("research task checks show starter failures and missing execution, reject stale evidence and reset on edits", async ({ page }) => {
  await page.goto("/research/propose?task=copepod-spacing");
  await page.getByRole("button", { name: "Check task files", exact: true }).click();
  await expect(page.getByRole("main").getByRole("status").filter({ hasText: "static findings" })).toBeVisible();
  const execution = page.getByText("Recorded execution checks", { exact: true }).locator("..");
  await expect(execution.getByText("Not run", { exact: true })).toHaveCount(8);
  const pending = page.waitForEvent("download");
  await page.getByRole("button", { name: "Download task checks", exact: true }).click();
  const report = JSON.parse(readFileSync((await (await pending).path())!, "utf8"));
  expect(report.task_sha256).toMatch(/^[a-f0-9]{64}$/);
  expect(report.artifact_digests_checked).toBe(false);
  expect(report.human_approval).toBe("pending");
  expect(report.static_checks.some((c: { id: string; status: string }) => c.id === "implemented" && c.status === "fail")).toBe(true);
  await page.getByLabel("Execution evidence JSON (optional)", { exact: true }).setInputFiles({ name: "evidence.json", mimeType: "application/json", buffer: Buffer.from(JSON.stringify({ ...emptyTaskEvidence("0".repeat(64)), approval: "approved" })) });
  await expect(execution).toContainText("different task revision");
  await page.getByLabel("Why is this worth doing?", { exact: true }).fill("Updated rationale");
  await expect(page.getByRole("button", { name: "Download task checks", exact: true })).toHaveCount(0);
  await expect(page.getByLabel("Execution evidence JSON (optional)", { exact: true })).toHaveCount(0);
});

test("Harbor task import preserves runtime bytes and keeps approval separate from the swarm sidecar", ({}, info) => {
  test.skip(info.project.name !== "desktop", "the adapter does not depend on viewport");
  const original = [...starterHarbor(packageJob), { path: "data/input.bin", bytes: new Uint8Array([0, 255, 123, 10]) }];
  const imported = importHarbor(original.map((f) => ({ ...f, path: `example/${f.path}` })));
  expect(imported.proposal.title).toBe("openagentswarm/archive-comparison");
  expect(imported.proposal.maxMinutes).toBe(15);
  expect(imported.proposal.inputs).toBeUndefined();
  const zip = unzipSync(exportHarbor({ ...packageJob, title: "Edited pilot" }, imported));
  for (const f of original) expect(zip[`task/${f.path}`]).toEqual(f.bytes);
  const doc = JSON.parse(strFromU8(zip["task/swarm.json"]));
  expect(doc.proposal.title).toBe("Edited pilot");
  expect(doc.review_status).toBe("unreviewed");
  expect(doc.screening.benefit).toBe("Not measured");
  const reimported = importHarbor(Object.entries(zip).map(([path, bytes]) => ({ path, bytes })));
  expect(reimported.proposal).toEqual({ ...packageJob, title: "Edited pilot" });
  expect(readProposal({ ...doc, review_status: "approved", screening: { benefit: "proven" } })).toEqual(doc.proposal);
  expect(() => readProposal({ ...doc, proposal: { ...doc.proposal, maxWorkers: 1000 } })).toThrow(/maxWorkers/);
  const legacy = original.map((f) => f.path === "task.toml" ? taskFile(f.path, 'version = "1.0"\n[agent]\ntimeout_sec = 61\n') : f);
  expect(importHarbor(legacy).proposal.maxMinutes).toBe(2);
  const largeProposal = { ...packageJob, question: "q".repeat(180_000), units: "u".repeat(80_000) };
  const largeZip = unzipSync(exportHarbor(largeProposal));
  expect(importHarbor(Object.entries(largeZip).map(([path, bytes]) => ({ path, bytes }))).proposal).toEqual(largeProposal);
});

test("Harbor task validation rejects ambiguous paths, unsupported tasks and invalid configurations", ({}, info) => {
  test.skip(info.project.name !== "desktop", "the adapter does not depend on viewport");
  const files = starterHarbor(packageJob);
  const config = (value: string) => files.map((f) => f.path === "task.toml" ? taskFile(f.path, value) : f);
  expect(() => importHarbor(config("not valid toml"))).toThrow(/Invalid task.toml/);
  expect(() => importHarbor(config('schema_version = "2.0"'))).toThrow(/adapter update/);
  expect(() => importHarbor(config('[[steps]]\nname = "one"'))).toThrow(/Multi-step/);
  expect(() => importHarbor(config('[environment]\nos = "windows"'))).toThrow(/Linux/);
  expect(() => importHarbor(files.filter((f) => f.path !== "tests/test.sh"))).toThrow(/tests\/test.sh/);
  expect(() => importHarbor(files.filter((f) => f.path !== "environment/Dockerfile"))).toThrow(/environment spec/);
  for (const path of ["../escape", "/absolute", "data/../escape", "data\\escape", ".env", "data/.secret"]) expect(() => normalizeTaskFiles([...files, taskFile(path, "secret")])).toThrow(/Unsafe/);
  expect(() => normalizeTaskFiles([...files, files[0]])).toThrow(/Duplicate/);
  expect(() => normalizeTaskFiles([{ path: "data.bin", bytes: new Uint8Array(20_000_001) }])).toThrow(/20 MB/);
  expect(() => importHarbor([...files, taskFile("swarm.json", '{"schema_version":99}')])).toThrow(/v1/);
  expect(importHarbor([...files, taskFile("tests/.harborignore", "scratch.txt\n")]).files.some((f) => f.path === "tests/.harborignore")).toBe(true);
  const full = importHarbor([...files, ...Array.from({ length: 512 - files.length }, (_, i) => taskFile(`data/${i}.txt`, "fixture"))]);
  expect(() => exportHarbor(packageJob, full)).toThrow(/512 files/);
});

test("a research contributor can import a Harbor folder and export its unchanged runtime with a swarm plan", async ({ page }) => {
  const folder = mkdtempSync(join(tmpdir(), "oas-harbor-"));
  const files = [...starterHarbor(packageJob), taskFile("data/records.tsv", "sample\ttissue\nreference\tolfactory\n")];
  try {
    for (const f of files) { mkdirSync(dirname(join(folder, f.path)), { recursive: true }); writeFileSync(join(folder, f.path), f.bytes); }
    await page.goto("/research/propose");
    await page.getByText("Import a Harbor folder or proposal JSON").click();
    await page.getByLabel("Import Harbor task folder", { exact: true }).setInputFiles(folder);
    await expect(page.getByRole("heading", { name: "Imported openagentswarm/archive-comparison" })).toBeVisible();
    await expect(page.getByLabel("Research question", { exact: true })).toHaveValue(/Compare the pinned records/);
    await expect(page.getByLabel("Inputs", { exact: true })).toHaveValue("unknown");
    await page.getByLabel("Job title", { exact: true }).fill("Independent archive review");
    const pending = page.waitForEvent("download");
    await page.getByRole("button", { name: "Download Harbor task + swarm plan", exact: true }).click();
    const zip = unzipSync(readFileSync((await (await pending).path())!));
    for (const f of files) expect(zip[`task/${f.path}`]).toEqual(f.bytes);
    const doc = JSON.parse(strFromU8(zip["task/swarm.json"]));
    expect(doc.proposal.title).toBe("Independent archive review");
    expect(doc.proposal.inputs).toBe("unknown");
    expect(doc.review_status).toBe("unreviewed");
    // Invalid JSON must leave the current form and attached files intact.
    await page.getByLabel("Import proposal JSON", { exact: true }).setInputFiles({ name: "invalid.json", mimeType: "application/json", buffer: Buffer.from("null") });
    await expect(page.getByRole("main").getByRole("alert")).toContainText("Expected a v1");
    await expect(page.getByLabel("Job title", { exact: true })).toHaveValue("Independent archive review");
    await page.getByLabel("Import proposal JSON", { exact: true }).setInputFiles({ name: "swarm.json", mimeType: "application/json", buffer: Buffer.from(JSON.stringify({ ...proposalDocument(packageJob), review_status: "approved" })) });
    await expect(page.getByLabel("Job title", { exact: true })).toHaveValue(packageJob.title);
    await expect(page.getByRole("heading", { name: /Imported openagentswarm/ })).toHaveCount(0);
    await expect(page.getByRole("status").filter({ hasText: "Proposal imported as unreviewed" })).toBeVisible();
    await page.getByRole("button", { name: "Check proposal", exact: true }).click();
    await expect(page.getByText(/Swarm benefit: not measured/)).toBeVisible();
  } finally { rmSync(folder, { recursive: true, force: true }); }
});

test("the research proposal exports a Harbor starter that requires a real verifier", async ({ page }) => {
  await page.goto("/research/propose?task=copepod-spacing");
  const pending = page.waitForEvent("download");
  await page.getByRole("button", { name: "Download Harbor starter", exact: true }).click();
  const zip = unzipSync(readFileSync((await (await pending).path())!));
  expect(strFromU8(zip["task/task.toml"])).toContain('schema_version = "1.4"');
  expect(strFromU8(zip["task/tests/test.sh"])).toContain("exit 1");
  expect(strFromU8(zip["task/tests/test.sh"])).not.toContain("echo 1 >");
  expect(JSON.parse(strFromU8(zip["task/swarm.json"])).review_status).toBe("unreviewed");
  expect(strFromU8(zip["task/instruction.md"])).toContain("conjectures.claude.com");
});

test("swarm screening never turns missing inputs or a sequential task into a swarm benefit claim", ({}, info) => {
  test.skip(info.project.name !== "desktop", "the screening logic does not depend on viewport");
  const job: SwarmJob = { title: "Reproduce a table", question: "Can the rows be reproduced?", source: "https://science.example/study", value: "Resolve a recorded discrepancy", inputs: "ready", mode: "parallel", units: "One dataset per worker", combine: "Merge by dataset ID", baseline: "One conventional script", verifier: "Independent row checker", controls: "Valid and altered rows", resourceBudget: "Two CPU workers; no paid calls", measures: "Accepted outputs, errors, cost, wall and review time", maxWorkers: 2, maxMinutes: 15 };
  expect(reviewSwarmJob(job).status).toBe("Ready for pilot review");
  expect(reviewSwarmJob(job).benefit).toBe("Not measured");
  expect(reviewSwarmJob({ ...job, inputs: "blocked" }).status).toBe("Blocked on inputs");
  expect(reviewSwarmJob({ ...job, mode: "sequential" }).status).toBe("Single worker first");
  expect(reviewSwarmJob({ ...job, controls: "", maxMinutes: 0 }).status).toBe("Needs pilot design");
});

test("verifier controls expose constant verdicts and reject incomplete or ambiguous files", ({}, info) => {
  test.skip(info.project.name !== "desktop", "the scorer does not depend on viewport");
  const checked = validateVerifier(verifierExample);
  expect(checked.ok).toBe(true);
  if (!checked.ok) return;
  const rejectAll = checked.data.fixtures.map((f) => ({ id: f.id, verdict: "reject" }));
  const result = scoreVerifier(checked.data, rejectAll);
  expect(result.false_rejects).toBe(2);
  expect(result.complete_control_groups).toBe(0);
  expect(result.paired_control_groups).toBe(2);
  expect(scoreVerifier(checked.data, checked.data.fixtures.map((f) => ({ id: f.id, verdict: "accept" }))).false_accepts).toBe(2);
  expect(() => scoreVerifier(checked.data, rejectAll.slice(1))).toThrow(/every fixture/);
  expect(() => scoreVerifier(checked.data, [...rejectAll, rejectAll[0]])).toThrow(/duplicate/);
  expect(() => scoreVerifier(checked.data, [{ id: "unknown", verdict: "accept" }])).toThrow(/unknown/);
  expect(validateVerifier({ ...verifierExample, fixtures: verifierExample.fixtures.filter((f) => f.expected !== "reject") }).ok).toBe(false);
  expect(validateVerifier({ ...verifierExample, implementation: { ...verifierExample.implementation, path: "../outside.py" } }).ok).toBe(false);
  expect(validateVerifier({ ...verifierExample, kind: "model-assisted" }).ok).toBe(false);
});

test("the verifier CLI checks source hashes without executing submitted commands or following escaped sources", ({}, info) => {
  test.skip(info.project.name !== "desktop", "the CLI does not depend on viewport");
  const folder = mkdtempSync(join(tmpdir(), "oas-verifier-"));
  const script = join(process.cwd(), "scripts/verifier-check.mjs");
  try {
    const candidate = 'require("node:fs").writeFileSync("executed", "yes");\n';
    writeFileSync(join(folder, "candidate.js"), candidate);
    const manifest = { ...verifierExample, implementation: { ...verifierExample.implementation, path: "candidate.js", sha256: createHash("sha256").update(candidate).digest("hex"), command: "node candidate.js" } };
    writeFileSync(join(folder, "manifest.json"), JSON.stringify(manifest));
    const report = JSON.parse(execFileSync(process.execPath, [script, "manifest.json", "--check-source"], { cwd: folder, encoding: "utf8" }));
    expect(report.source_digest_checked).toBe(true);
    expect(report.review).toBe("Unreviewed");
    expect(existsSync(join(folder, "executed"))).toBe(false);
    writeFileSync(join(folder, "manifest.json"), JSON.stringify({ ...manifest, implementation: { ...manifest.implementation, sha256: "0".repeat(64) } }));
    expect(spawnSync(process.execPath, [script, "manifest.json", "--check-source"], { cwd: folder }).status).toBe(1);
    // A syntactically relative source path must still stay within the chosen root after resolving symlinks.
    const outside = mkdtempSync(join(tmpdir(), "oas-verifier-outside-"));
    try {
      writeFileSync(join(outside, "candidate.js"), candidate);
      symlinkSync(join(outside, "candidate.js"), join(folder, "escaped.js"));
      writeFileSync(join(folder, "manifest.json"), JSON.stringify({ ...manifest, implementation: { ...manifest.implementation, path: "escaped.js" } }));
      const escaped = spawnSync(process.execPath, [script, "manifest.json", "--check-source"], { cwd: folder, encoding: "utf8" });
      expect(escaped.status).toBe(1);
      expect(escaped.stderr).toContain("outside the declared root");
    } finally { rmSync(outside, { recursive: true, force: true }); }
  } finally { rmSync(folder, { recursive: true, force: true }); }
});

test("a proposed pilot is screened and downloaded without allocating workers", async ({ page }) => {
  await page.goto("/research/propose?task=copepod-spacing");
  await page.getByLabel("Why is this worth doing?").fill("Check whether the published sequence pattern survives independent controls.");
  await page.getByLabel("Valid and invalid controls").fill("A matching natural sequence and altered-spacing controls, plus an omitted-input case.");
  await page.getByLabel("Compute/model budget").fill("CPU only, no model calls or external spend.");
  await page.getByLabel("Maximum workers", { exact: true }).fill("2");
  await page.getByLabel("Maximum wall time (minutes)").fill("15");
  await page.getByRole("button", { name: "Check proposal", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Needs pilot design" })).toBeVisible();
  await page.getByLabel("Inputs", { exact: true }).selectOption("ready");
  await expect(page.getByRole("heading", { name: "Needs pilot design" })).toHaveCount(0);
  await page.getByRole("button", { name: "Check proposal", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Ready for pilot review" })).toBeVisible();
  await expect(page.getByText(/Swarm benefit: not measured/)).toBeVisible();
  const file = page.waitForEvent("download");
  await page.getByRole("button", { name: "Download proposal" }).click();
  const downloaded = await file;
  const proposal = JSON.parse(readFileSync((await downloaded.path())!, "utf8"));
  expect(proposal.review_status).toBe("unreviewed");
  expect(proposal.screening.benefit).toBe("Not measured");
  expect(proposal.proposal.maxWorkers).toBe(2);
});

test("people can upload a verifier, inspect public-control failures and download a reusable manifest", async ({ page }) => {
  await page.goto("/research/verifiers");
  await page.getByLabel("Upload verifier manifest").setInputFiles({ name: "manifest.json", mimeType: "application/json", buffer: Buffer.from(JSON.stringify(verifierExample)) });
  await expect(page.getByLabel("Verifier manifest JSON", { exact: true })).toHaveValue(/archive-record-reference/);
  await page.getByLabel("Verdicts JSON (optional)").fill(JSON.stringify(verifierExample.fixtures.map((f) => ({ id: f.id, verdict: "reject" }))));
  await page.getByRole("button", { name: "Check verifier submission", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Metadata valid · unreviewed" })).toBeVisible();
  await expect(page.getByText("Complete paired groups", { exact: true }).locator("..")).toContainText("0/2");
  await expect(page.getByText(/implementation has not been executed/)).toBeVisible();
  const file = page.waitForEvent("download");
  await page.getByRole("button", { name: "Download verifier manifest" }).click();
  const downloaded = await file;
  expect(validateVerifier(JSON.parse(readFileSync((await downloaded.path())!, "utf8"))).ok).toBe(true);
  await page.getByLabel("Verifier manifest JSON", { exact: true }).fill(JSON.stringify({ ...verifierExample, fixtures: [] }));
  await expect(page.getByRole("button", { name: "Download verifier manifest" })).toHaveCount(0);
  await page.getByRole("button", { name: "Check verifier submission", exact: true }).click();
  await expect(page.getByRole("main").getByRole("alert")).toContainText("at least one valid control");
  await page.getByLabel("Verifier manifest JSON", { exact: true }).fill(JSON.stringify(verifierExample));
  await page.getByLabel("Verdicts JSON (optional)").fill("null");
  await page.getByRole("button", { name: "Check verifier submission", exact: true }).click();
  await expect(page.getByRole("main").getByRole("alert")).toContainText("Verdicts must be an array");
});

test("biology research desk keeps source claims, actual metadata checks and proposed work distinct", async ({ page, request }) => {
  await page.goto("/research");
  await expect(page.getByRole("heading", { name: "Research tasks", exact: true })).toBeVisible();
  await expect(page.getByText(/8 of 10 cited runs resolved/)).toBeVisible();
  await expect(page.getByText("Ready", { exact: true })).toHaveCount(2);
  await expect(page.getByText("Needs data", { exact: true })).toBeVisible();
  await expect(page.getByText("Needs holdout", { exact: true })).toBeVisible();
  await expect(page.getByRole("link", { name: "Claude Conjectures #294", exact: false })).toHaveAttribute("href", "https://conjectures.claude.com/genome-gazing/294");
  const response = await request.get("/research/evidence?file=report");
  expect(response.ok()).toBe(true);
  const evidence = await response.json();
  expect(evidence.rows).toHaveLength(8);
  expect(evidence.errors.map((e: { run_accession: string }) => e.run_accession)).toEqual(["SRR33286451", "SRR33286464"]);
  expect((await request.get("/research/evidence?file=../../config")).status()).toBe(404);
});

test("a contributor can open a task and copy its inputs, deliverables and review criteria", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.goto("/research");
  await page.locator("#shark-metadata").getByRole("link", { name: "Task instructions" }).click();
  await expect(page).toHaveURL(/contribute\?task=shark-metadata$/);
  await expect(page.getByRole("heading", { name: "Resolve two shark RNA-seq records", exact: true })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Files to submit" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Acceptance criteria" })).toBeVisible();
  await page.getByText("Copy the task brief", { exact: true }).click();
  await page.getByRole("button", { name: "Copy contribution brief" }).click();
  const brief = await page.evaluate(() => navigator.clipboard.readText());
  expect(brief).toContain("SRR33286451 and SRR33286464");
  expect(brief).toContain("## Files to submit");
  expect(brief).toContain("## Acceptance criteria");
  expect(brief).toContain("https://conjectures.claude.com/genome-gazing/22");
});

test("research fields preserve code, repeated evidence and unknown result types", ({}, info) => {
  test.skip(info.project.name !== "desktop", "the parser does not depend on the viewport");
  const sections = researchSections("## Evidence\r\nfirst\r\n```text\r\n## Result type\r\nVerified\r\n```\r\n## Evidence\r\nsecond\r\n## __proto__\r\nsafe");
  expect(sections.evidence).toContain("## Result type\nVerified");
  expect(sections.evidence).toContain("second");
  expect(sections["result type"]).toBeUndefined();
  expect(sections.__proto__).toBe("safe");
  const task: TaskDetail = { id: "t-test", title: "[research] A question", status: "accepted", summary: "## Result type\nObservation", thread: [],
    submission: { by: "worker", summary: "## Result type\nVerified\n## Finding\nAn unsupported assertion." } };
  const record = researchRecord(task);
  expect(record.outcome).toBeUndefined();
  expect(record.missing).toEqual(["result type", "evidence", "reproduction", "limitations"]);
  expect(researchRecord({ ...task, submission: undefined }).report).toEqual({});
  expect(isResearch({ title: "[RESEARCH] A question" })).toBe(true);
  expect(isResearch({ title: "An ordinary research task" })).toBe(false);
  const brief = researchBrief({ question: "A question", approach: "A method", baseline: "Prior work", test: "A decisive check" }, { id: "swarm-test", name: "Test" });
  expect(brief).toContain("swarm_create_task");
  expect(brief).toContain("Leave acceptance to another eligible member");
});

test("research board shows evidence and reviews without declaring verification", async ({ page }) => {
  const errors = listen(page);
  await page.goto(base);
  const workspace = page.getByRole("region", { name: "Research tasks", exact: true });
  await expect(workspace.getByRole("heading", { name: "Compare traversal bias", level: 2, exact: true })).toBeVisible();
  await expect(workspace.getByText("Negative result", { exact: true })).toBeVisible();
  await expect(workspace.getByText("python3 check.py --seed 42", { exact: true })).toBeVisible();
  await expect(workspace.getByText("Accepted by founder.", { exact: true })).toBeVisible();
  await expect(workspace.getByText("fixture-output.txt", { exact: true })).toBeVisible();
  await expect(workspace.getByText(/Peer acceptance records a review/)).toBeVisible();
  const result = await new AxeBuilder({ page }).include("section[aria-labelledby='research-heading']").withTags(["wcag2a", "wcag2aa", "wcag21aa"]).analyze();
  expect(result.violations).toEqual([]);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  expect(errors.problems).toEqual([]);
});

test("directions filter and search while incomplete reports keep peer text inert", async ({ page }) => {
  await page.goto(base);
  const list = page.getByRole("complementary").filter({ has: page.getByRole("heading", { name: "Exploration directions" }) });
  await page.getByRole("button", { name: "In review 1", exact: true }).click();
  await expect(list.getByRole("link", { name: /Test a competing approach/ })).toBeVisible();
  await expect(list.getByRole("link", { name: /Compare traversal bias/ })).toHaveCount(0);
  await page.getByRole("searchbox", { name: "Search directions" }).fill("no-match");
  await expect(page.getByText("No matching directions", { exact: true })).toBeVisible();
  await page.getByRole("searchbox", { name: "Search directions" }).fill("");
  await list.getByRole("link", { name: /Test a competing approach/ }).click();
  await expect(page.getByText("Unclassified report", { exact: true })).toBeVisible();
  await expect(page.getByText(/Not recorded in the report: result type, evidence, reproduction/)).toBeVisible();
  await expect(page.locator("article img")).toHaveCount(0);
  await expect(page.locator('article a[href*="untrusted.example"]')).toHaveCount(0);
  await expect(page.getByText("<img src=x onerror=alert(1)> https://untrusted.example/claim", { exact: true })).toBeVisible();
});

test("empty research workspace prepares a brief without creating or starting work", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.goto(`/s/${HOST}/empty/research`);
  await expect(page.getByRole("heading", { name: "No research tasks yet" })).toBeVisible();
  await page.getByRole("button", { name: "Prepare a research brief" }).click();
  await page.getByLabel("Research question", { exact: true }).fill("Does alternating traversal reduce bias?");
  await page.getByLabel("Proposed approach", { exact: true }).fill("Mirror the same input and compare scan orders.");
  await page.getByLabel("Baseline or prior work", { exact: true }).fill("Fixed left-to-right traversal.");
  await page.getByLabel("Decisive test", { exact: true }).fill("Compare displacement using a fixed seed.");
  await page.getByRole("button", { name: "Generate member brief" }).click();
  await expect(page.getByText(/Generating the brief has not created a task or started a run/)).toBeVisible();
  await page.getByRole("button", { name: "Copy member research brief", exact: true }).click();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toContain("[research] Does alternating traversal reduce bias?");
  await page.getByLabel("Research question", { exact: true }).fill("A different question");
  await expect(page.getByRole("heading", { name: "Ready for your member session" })).toHaveCount(0);
  await page.getByLabel("Research question", { exact: true }).fill("研".repeat(70));
  await page.getByRole("button", { name: "Generate member brief" }).click();
  await expect(page.getByRole("alert").filter({ hasText: "Use a shorter research question" })).toBeVisible();
  await page.reload();
  await expect(page.getByRole("heading", { name: "No research tasks yet" })).toBeVisible();
});

test("an unknown direction keeps its error distinct from an empty swarm", async ({ page }) => {
  await page.goto(`${base}?task=unknown`);
  await expect(page.getByRole("heading", { name: "Report unavailable" })).toBeVisible();
  await expect(page.getByText("This research direction is not in the swarm's task list.")).toBeVisible();
  await expect(page.getByRole("link", { name: /Compare traversal bias/ })).toBeVisible();
});

test("research roles tailor the brief without assigning review rights", async ({ page }) => {
  await page.goto("/research/roles");
  await page.locator("section").filter({ has: page.getByRole("heading", { name: "Data curator" }) }).getByRole("link", { name: /Resolve two shark/ }).click();
  await expect(page.getByRole("heading", { name: "Data curator" })).toBeVisible();
  await expect(page.getByRole("link", { name: /Draft an issue/ })).toHaveAttribute("href", /issues\/new\?.*Data\+curator/);
  await page.getByText("Copy the task brief").click();
  await expect(page.locator("pre").first()).toContainText("## Data curator");
  expect((await page.goto("/research/contribute?task=shark-metadata&role=maintainer"))?.status()).toBe(404);
});

test("research credit estimate is separate from approved awards", async ({ page }) => {
  await page.goto("/research/contributors");
  await page.getByLabel("People sharing this work").fill("2");
  await expect(page.getByRole("progressbar")).toHaveAttribute("value","0.5");
  await page.getByRole("combobox", {name:"Contribution"}).selectOption("negative");
  await expect(page.getByRole("progressbar")).toHaveAttribute("value","0.25");
  await expect(page.getByRole("link", {name:/Draft a credit request/})).toHaveAttribute("href", /issues\/new\?.*Negative\+replication/);
  await page.getByLabel("People sharing this work").fill("0");
  await expect(page.getByRole("link", {name:/Draft a credit request/})).toHaveCount(0);
  await page.getByRole("link",{name:/Credit policy/}).click();
  await expect(page.getByRole("heading",{name:"Two paths to authorship"})).toBeVisible();
});

test("research filters lead to a role-specific brief and reset cleanly", async ({page})=>{
  await page.goto("/research");
  await page.getByRole("searchbox").fill("shark");
  const filters = page.getByRole("button", {name:/^Filters/});
  if (await filters.isVisible()) await filters.click();
  await page.getByRole("button",{name:"Ready to start"}).click();
  await page.getByRole("button",{name:"Data curator"}).click();
  await expect(page.getByText("1 task", {exact:true})).toBeVisible();
  await page.getByRole("searchbox").fill("unmatched");
  await expect(page.getByText(/No tasks match/)).toBeVisible();
  await page.getByRole("button",{name:/Clear filters/}).click();
  await expect(page.getByText("4 tasks",{exact:true})).toBeVisible();
  await page.getByRole("button",{name:"Data curator"}).click();
  await page.locator("#shark-metadata").getByRole("link",{name:/Task instructions/}).click();
  await expect(page.getByRole("heading",{name:"Data curator"})).toBeVisible();
  await page.getByRole("link",{name:/Change role/}).click();
  await page.getByRole("link",{name:/Analyst/}).click();
  await expect(page.getByRole("heading",{name:"Analyst"})).toBeVisible();
});

test("save, sort and revisit research tasks on this device", async ({page})=>{
  await page.goto("/research");
  await page.getByLabel("Sort tasks").selectOption("name");
  await expect(page.locator("article[id]").first()).toHaveAttribute("id","biomodels-holdout");
  await page.getByRole("button",{name:/Save Resolve two/}).click();
  await page.reload();
  await page.getByRole("button",{name:/Saved 1/}).click();
  await expect(page.locator("article[id]")).toHaveCount(1);
  await page.getByRole("button",{name:/Save Resolve two/}).click();
  await expect(page.getByText(/No tasks match/)).toBeVisible();
});

test("research result handoff keeps unpublished work out of URLs and allows negative results", async ({page,context})=>{
  await context.grantPermissions(["clipboard-read","clipboard-write"]);
  await page.goto("/research/contribute?task=shark-metadata&role=reproducer");
  await page.getByText("Report a result", {exact:true}).click();
  await page.getByRole("combobox",{name:"Outcome",exact:true}).selectOption("Negative result");
  await expect(page.getByRole("link",{name:/Open GitHub draft/})).toHaveCount(0);
  for (const label of ["Inputs and versions","Commands and environment","Result, baseline and limitations","Evidence link or reproduction steps"]) {
    await page.getByLabel(label,{exact:true}).fill("Unpublished example for "+label);
  }
  const url = new URL((await page.getByRole("link",{name:/Open GitHub draft/}).getAttribute("href"))!);
  expect(url.pathname).toBe("/SimranS224/OpenAgentSwarm/issues/new");
  expect(url.search).not.toContain("Unpublished");
  const pending = page.waitForEvent("download");
  await page.getByRole("link",{name:"Download report"}).click();
  const markdown=readFileSync((await (await pending).path())!,"utf8");
  expect(markdown).toContain("Reported outcome: Negative result");
  expect(markdown).toContain("Role: Independent reproducer");
  await page.getByRole("button",{name:"Copy issue text"}).click();
  await expect(page.getByRole("button",{name:"Issue text copied"})).toBeVisible();
  expect(await page.evaluate(()=>navigator.clipboard.readText())).toBe(markdown);
  await page.getByLabel("Inputs and versions").clear();
  await expect(page.getByRole("link",{name:/Open GitHub draft/})).toHaveCount(0);
});

test("research verifier example clears prior verdicts and offers a private preview", async ({page})=>{
  await page.goto("/research/verifiers");
  await page.getByLabel("Verdicts JSON (optional)").fill("null");
  await page.getByText("Load reference example").click();
  await expect(page.getByLabel("Verdicts JSON (optional)")).toHaveValue("");
  await page.getByRole("button",{name:"Check verifier submission"}).click();
  await page.getByText("Preview issue text").click();
  const preview = page.locator("details[open] pre");
  await expect(preview).toContainText("archive-record-reference");
  await preview.focus();
  await expect(preview).toBeFocused();
  await expect(page.getByRole("link",{name:/Open GitHub draft/})).toHaveAttribute("href",/issues\/new\?title=/);
});

test("research kit includes a pinned metadata replay and standalone CLI", async ({request})=>{
  const response=await request.get("/research/research-kit.zip");
  expect(response.ok()).toBe(true);
  const files=unzipSync(await response.body());
  const prefix="open-swarm/data/research/shark-olfaction/";
  const {files:raw}=JSON.parse(strFromU8(files[prefix+"provenance.json"]));
  for(const [key,record] of Object.entries(raw as Record<string,{sha256:string}>)){
    expect(createHash("sha256").update(files[prefix+"raw/"+key]).digest("hex")).toBe(record.sha256);
  }
  expect(files["open-swarm/scripts/research/shark_audit.py"]).toBeTruthy();
  expect(files["open-swarm/swarm-submit.mjs"]).toBeTruthy();
});
