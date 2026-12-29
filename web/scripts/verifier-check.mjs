#!/usr/bin/env node
/** Validate manifests and score verdict data. Never executes implementation.command. */
import { existsSync, readFileSync, readdirSync, realpathSync, statSync } from "node:fs";
import { createHash } from "node:crypto";
import { dirname, relative, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";
import ts from "typescript";

const web = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const source = readFileSync(resolve(web, "lib/verifiers.ts"), "utf8");
const js = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 } }).outputText;
const { validateVerifier, scoreVerifier } = await import(`data:text/javascript;base64,${Buffer.from(js).toString("base64")}`);
const read = (path) => {
  if (statSync(path).size > 1_000_000) throw new Error("JSON file exceeds 1 MB.");
  return JSON.parse(readFileSync(path, "utf8"));
};
function check(path, root, checkSource, results) {
  const parsed = validateVerifier(read(path));
  if (!parsed.ok) throw new Error(`${path}: ${parsed.errors.join("\n")}`);
  const manifest = parsed.data;
  let checkedSource = false;
  if (checkSource) {
    const file = realpathSync(resolve(root, manifest.implementation.path));
    if (!file.startsWith(root + sep)) throw new Error("Implementation source is outside the declared root.");
    if (relative(root, file).split(sep).some((part) => part.startsWith("."))) throw new Error("Implementation source cannot resolve to a hidden file or directory.");
    if (statSync(file).size > 1_000_000) throw new Error("Implementation source exceeds 1 MB.");
    if (createHash("sha256").update(readFileSync(file)).digest("hex") !== manifest.implementation.sha256) throw new Error("Implementation source digest does not match.");
    checkedSource = true;
  }
  const score = results ? scoreVerifier(manifest, read(results)) : undefined;
  return { id: manifest.id, metadata: "valid", source_digest_checked: checkedSource, review: "Unreviewed", ...(score ? { public_controls: score } : {}) };
}
try {
  const args = process.argv.slice(2);
  let manifest, results;
  let checkSource = false, submissions = false;
  for (let i = 0; i < args.length; i++) {
    if (args[i] === "--results") {
      if (!args[i + 1] || args[i + 1].startsWith("--")) throw new Error("--results needs a verdict JSON path.");
      results = resolve(args[++i]);
    } else if (args[i] === "--check-source") checkSource = true;
    else if (args[i] === "--submissions") submissions = true;
    else if (args[i].startsWith("--") || manifest) throw new Error(`Unknown argument: ${args[i]}`);
    else manifest = resolve(args[i]);
  }
  if (submissions) {
    if (manifest || results) throw new Error("--submissions cannot be combined with a manifest or --results.");
    const root = realpathSync(resolve(web, ".."));
    const folder = resolve(root, "verifiers");
    const reports = [];
    for (const entry of existsSync(folder) ? readdirSync(folder, { withFileTypes: true }) : []) {
      if (!entry.isDirectory()) continue;
      const path = resolve(folder, entry.name, "manifest.json");
      if (!existsSync(path)) throw new Error(`Missing manifest.json in verifier directory ${entry.name}.`);
      if (!realpathSync(path).startsWith(root + sep)) throw new Error("Manifest is outside the repository.");
      const value = read(path);
      if (value.id !== entry.name) throw new Error(`Verifier directory must match its id: ${entry.name}.`);
      reports.push(check(path, root, checkSource));
    }
    console.log(JSON.stringify({ submissions: reports, note: "Metadata checks only. No verifier code executed or approved." }, null, 2));
  } else {
    console.log(JSON.stringify(check(manifest ?? resolve(web, "data/research/verifiers/record-check.json"), realpathSync(process.cwd()), checkSource, results), null, 2));
  }
} catch (error) {
  console.error(error instanceof Error ? error.message : String(error));
  process.exitCode = 1;
}
