/** Ship only the public replay inputs, documented validators and pinned runtime dependencies. */
import { readFileSync, writeFileSync } from "node:fs";
import { createHash } from "node:crypto";
import { zipSync } from "fflate";

const files = {};
const read = path => readFileSync(new URL("../../" + path, import.meta.url));
const hash = data => createHash("sha256").update(data).digest("hex");
const add = (path, data = read(path)) => { files["open-swarm/" + path] = data; };
const snapshot = "data/research/shark-olfaction/";
const provenance = JSON.parse(read(snapshot + "provenance.json"));
for (const [name, entry] of Object.entries(provenance.files)) {
  if (!/^(?:[EDS]RR\d+\.tsv|SAM[END][A-Z]?\d+\.xml)$/.test(name)) throw Error("Unexpected metadata filename");
  const path = snapshot + "raw/" + name;
  const bytes = read(path);
  if (hash(bytes) !== entry.sha256) throw Error("Snapshot mismatch for " + name);
  add(path, bytes);
}
for (const name of ["README.md", "report.json", "provenance.json", "accessions.tsv"]) add(snapshot + name);
for (const path of [
  "scripts/research/rectangles.py", "scripts/research/test_rectangles.py",
  "data/research/rectangles/mission.json", "data/research/rectangles/examples.json", "data/research/rectangles/search.json",
  "scripts/research/reviewers.py", "data/research/discovery/reviewers.json",
  "scripts/research/order_study.py", "scripts/research/test_order_study.py",
  "data/research/discovery/order-study.json", "data/research/discovery/papers.json",
  "scripts/research/discovery.py", "scripts/research/test_discovery.py",
  "data/research/discovery/rediscovery.json", "data/research/discovery/discovery.json",
  "data/research/discovery/results.json", "data/research/discovery/graph.json",
  "data/research/discovery/rediscovery-answer.json", "data/research/discovery/discovery-answer.json",
  "scripts/research/consensus.py", "data/research/consensus/brief.json",
  "data/research/consensus/order.json", "data/research/consensus/result.json",
  "data/research/verifiers/record-check.json", "data/research/verifiers/README.md",
  "scripts/research/reference_verifier.py", "scripts/research/test_reference_verifier.py",
  "scripts/research/shark_audit.py", "scripts/research/test_shark_audit.py",
  "scripts/research/task-files.mjs", "scripts/research/load-lib.mjs",
  "scripts/verifier-check.mjs", "scripts/task-check.mjs", "scripts/task-validate.mjs",
  "lib/verifiers.ts", "lib/taskChecks.ts", "lib/taskPackage.ts", "lib/swarmFit.ts",
]) add(path);
add("swarm-submit.mjs", read("public/research/swarm-submit.mjs"));
add("README.md",read("scripts/research/kit-guide.md"));
add("LICENSE",read("scripts/research/LICENSE"));
const lock = JSON.parse(read("package-lock.json"));
const deps = ["typescript","fflate","smol-toml"];
const manifest = {name:"open-swarm-kit",version:"1.0.0",private:true,type:"module",
  dependencies:Object.fromEntries(deps.map(name=>[name,lock.packages["node_modules/"+name].version])),
  scripts:{"check-verifier":"node scripts/verifier-check.mjs","check-task":"node scripts/task-check.mjs","validate-task":"node scripts/task-validate.mjs"}};
const packages = {"":manifest};
for (const dep of deps) {
  const key = "node_modules/"+dep;
  const {version,integrity,resolved} = lock.packages[key];
  packages[key] = {version,integrity,resolved};
}
add("package.json",Buffer.from(JSON.stringify(manifest,null,2)));
add("package-lock.json",Buffer.from(JSON.stringify({name:manifest.name,version:manifest.version,lockfileVersion:3,packages},null,2)));
const zip = zipSync(files,{mtime:new Date(2020,0,1),level:6});
writeFileSync(new URL("../../public/research/research-kit.zip",import.meta.url),zip);
