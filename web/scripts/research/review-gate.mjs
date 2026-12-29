#!/usr/bin/env node
/** Check authenticated GitHub reviews against a reviewer policy from the trusted base revision. */
import { readFileSync } from "node:fs";
import { pathToFileURL } from "node:url";

export const REVIEW_CRITERIA = {
  domain: ["scientific-value", "acceptance", "difficulty", "swarm-fit"],
  technical: ["alignment", "reproduction", "isolation", "robustness"],
  maintainer: ["release"],
};

export function evaluateReviews({ head, author, reviews, policy }) {
  if (policy.schema_version !== 1 || Object.keys(REVIEW_CRITERIA).some((role) => !Array.isArray(policy[role]) || !policy[role].every((name) => typeof name === "string" && /^[a-z0-9-]{1,39}$/i.test(name)))) throw new Error("Invalid trusted reviewer policy.");
  const latest = new Map();
  for (const review of [...reviews].sort((a, b) => Date.parse(a.submitted_at) - Date.parse(b.submitted_at))) {
    const login = review.user?.login?.toLowerCase();
    if (login && ["APPROVED", "CHANGES_REQUESTED", "DISMISSED"].includes(review.state)) latest.set(login, review);
  }
  const eligible = (role) => policy[role].map((name) => name.toLowerCase());
  const trusted = new Set(Object.keys(REVIEW_CRITERIA).flatMap(eligible));
  const changes = [...latest].filter(([name, r]) => trusted.has(name) && r.state === "CHANGES_REQUESTED").map(([name]) => name);
  const candidates = Object.fromEntries(Object.entries(REVIEW_CRITERIA).map(([role, criteria]) => [role, [...latest].filter(([name, r]) =>
    name !== author.toLowerCase() && eligible(role).includes(name) && r.user?.type !== "Bot" && r.state === "APPROVED" && r.commit_id === head && Number.isFinite(Date.parse(r.submitted_at)) &&
    String(r.body).includes(`[research-review:${role}]`) && criteria.every((id) => new RegExp(`\\[x\\]\\s+${id}\\b`, "i").test(String(r.body)))
  ).map(([name, r]) => ({ name, at: Date.parse(r.submitted_at), review_id: r.id }))]));
  let assignment;
  for (const domain of candidates.domain) for (const technical of candidates.technical) for (const maintainer of candidates.maintainer) {
    if (domain.name !== technical.name && maintainer.at >= domain.at && maintainer.at >= technical.at) assignment ??= { domain, technical, maintainer };
  }
  const missing = Object.keys(REVIEW_CRITERIA).filter((role) => !candidates[role].length);
  return {
    status: assignment && !changes.length ? "Approved for this PR revision" : "Awaiting human approval",
    head, missing_roles: missing, outstanding_changes: changes,
    ...(!assignment && !missing.length ? { note: "Domain and technical reviewers must differ; final approval must follow both reviews." } : {}),
    ...(assignment ? { reviewers: assignment } : {}),
    ...(Object.keys(REVIEW_CRITERIA).some((role) => !policy[role].length) ? { configuration: "Reviewer allowlists are incomplete. Configure them on the default branch." } : {}),
  };
}

async function main() {
  const [repo, number, policyPath] = process.argv.slice(2);
  if (!/^[a-z0-9_.-]+\/[a-z0-9_.-]+$/i.test(repo ?? "") || !/^[1-9][0-9]*$/.test(number ?? "") || !policyPath) throw new Error("Usage: review-gate.mjs owner/repo pr-number trusted-policy.json");
  const headers = { Accept: "application/vnd.github+json", ...(process.env.GITHUB_TOKEN ? { Authorization: `Bearer ${process.env.GITHUB_TOKEN}` } : {}) };
  const get = async (path) => {
    const result = await fetch(`https://api.github.com/repos/${repo}/${path}`, { headers, signal: AbortSignal.timeout(30_000) });
    if (!result.ok) throw new Error(`GitHub review read failed (${result.status}).`);
    return result.json();
  };
  const pages = async (path, max = 30) => {
    const all = [];
    for (let page = 1; page <= max; page++) {
      const rows = await get(`${path}?per_page=100&page=${page}`);
      if (!Array.isArray(rows)) throw new Error("Invalid GitHub list response.");
      all.push(...rows);
      if (rows.length < 100) return all;
    }
    throw new Error("GitHub result exceeds the review gate's pagination bound.");
  };
  const files = await pages(`pulls/${number}/files`);
  if (!files.some((f) => f.filename === "web/data/research/credits.json" || f.previous_filename === "web/data/research/credits.json" || ["research-tasks/", "research-reviews/"].some((prefix) => f.filename.startsWith(prefix) && f.filename !== `${prefix}README.md`))) {
    console.log("No research task or ledger changes; research approval gate is not applicable."); return;
  }
  const pr = await get(`pulls/${number}`);
  const reviews = await pages(`pulls/${number}/reviews`);
  const report = evaluateReviews({ head: pr.head.sha, author: pr.user.login, reviews, policy: JSON.parse(readFileSync(policyPath, "utf8")) });
  // Re-read the head so an approval for a revision changed during this check cannot pass.
  if ((await get(`pulls/${number}`)).head.sha !== pr.head.sha) throw new Error("PR head changed during review evaluation. Rerun the gate.");
  console.log(JSON.stringify(report, null, 2));
  if (report.status !== "Approved for this PR revision") process.exitCode = 1;
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) main().catch((error) => { console.error(error.message); process.exitCode = 1; });
