#!/usr/bin/env node
import { parseArgs } from "node:util";
import { spawnSync } from "node:child_process";
import { resolve } from "node:path";
import { readTaskFiles, readJSON } from "./research/task-files.mjs";
import { readProposal, proposalDocument } from "../lib/taskPackage";
import { lintResearchTask, taskPackageDigest } from "../lib/taskChecks";
import { validateVerifier } from "../lib/verifiers";

const repo = "github.com/SimranS224/OpenAgentSwarm";
const usage = `node swarm-submit.mjs proposal swarm-job-proposal.json [--send]
node swarm-submit.mjs verifier manifest.json [--source https://github.com/OWNER/REPO/tree/COMMIT/PATH] [--send]
node swarm-submit.mjs task DIRECTORY --source https://github.com/OWNER/REPO/tree/COMMIT/PATH [--send]

Preview offline by default. --send opens a public issue at https://${repo}/issues via gh.
Only the displayed text is posted. No code runs or files are uploaded separately.
For packages, link a public GitHub revision with a full 40-character commit ID.`;

async function main() {
  const { positionals: args, values } = parseArgs({ allowPositionals: true, options: {
    send: { type: "boolean" }, source: { type: "string" }, help: { type: "boolean", short: "h" }
  } });
  if (values.help || !process.argv.slice(2).length) return console.log(usage);
  const [kind, path] = args;
  if (args.length !== 2 || !["proposal", "verifier", "task"].includes(kind)) throw new Error(usage);
  const source = values.source;
  if (source !== undefined && (kind === "proposal" || !/^https:\/\/github\.com\/[\w-]+\/[\w.-]+\/(tree|blob)\/[a-f0-9]{40}(\/[\w.-]+)*$/.test(source) || /\/\.{1,2}(\/|$)/.test(source))) {
    throw new Error("Use a pinned GitHub source link for a verifier or task.\n" + usage);
  }
  let name, packet;
  if (kind === "verifier") {
    const result = validateVerifier(readJSON(path));
    if (!result.ok) throw new Error(result.errors.join("\n"));
    name = result.data.id;
    packet = result.data;
  } else {
    let input, digest;
    if (kind === "task") {
      const files = readTaskFiles(resolve(path));
      const failures = lintResearchTask(files).filter(c => c.status === "fail");
      if (failures.length) throw new Error(failures.map(c => c.note).join("\n"));
      digest = await taskPackageDigest(files);
      input = JSON.parse(new TextDecoder().decode(files.find(f => f.path === "swarm.json").bytes));
    } else input = readJSON(path);
    const doc = proposalDocument(readProposal(input));
    if (doc.screening.missing.length) throw new Error("Complete these fields: " + doc.screening.missing.join(", "));
    name = doc.proposal.title;
    packet = digest ? { ...doc, task_sha256: digest } : doc;
  }
  if (kind === "task" && !source) throw new Error("Task review requires a pinned --source link.");
  const title = `[Research ${kind}] ${name.replace(/[\s\p{C}]+/gu, " ").replaceAll("@", "＠").slice(0, 150)}`;
  const body = [
    "Request for review. Local metadata checks only. No execution or approval.",
    source ? "Contributor-supplied source (unverified) " + source : "",
    "    " + JSON.stringify(packet, null, 2).replaceAll("\n", "\n    ")
  ].filter(Boolean).join("\n\n");
  if (Buffer.byteLength(body) > 65000) throw new Error("Too large for an issue. Submit a pull request instead.");
  console.log(`Public issue at https://${repo}/issues\n${title}\n\n${body}`);
  if (!values.send) return console.log("\nPreview only. Check for private data before adding --send.");
  const result = spawnSync("gh", ["issue", "create", "--repo", repo, "--title", title, "--body-file", "-"], {
    input: body, encoding: "utf8", stdio: ["pipe", "pipe", "inherit"]
  });
  if (result.error?.code === "ENOENT") throw new Error("Install GitHub CLI and run gh auth login.");
  if (result.status !== 0) throw new Error("Submission unconfirmed. Check GitHub issues and gh auth status before retrying.");
  console.log(result.stdout.trim());
}
main().catch(error => { console.error(error.message); process.exitCode = 1; });
