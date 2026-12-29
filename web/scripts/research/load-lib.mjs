/** Load only the first-party, data-only research validators. Submitted modules are never imported. */
import { readFileSync } from "node:fs";
import ts from "typescript";

const allowed = new Set(["researchCredits", "swarmFit", "taskPackage", "taskChecks"]);
const cache = new Map();
export async function loadResearchLib(name) {
  async function url(module) {
    if (!allowed.has(module)) throw new Error("Unknown first-party validator.");
    if (cache.has(module)) return cache.get(module);
    let js = ts.transpileModule(readFileSync(new URL(`../../lib/${module}.ts`, import.meta.url), "utf8"), { compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 } }).outputText;
    for (const dependency of ["smol-toml", "fflate"]) js = js.replaceAll(`from "${dependency}"`, `from ${JSON.stringify(import.meta.resolve(dependency))}`);
    for (const dependency of allowed) if (js.includes(`from "./${dependency}"`)) js = js.replaceAll(`from "./${dependency}"`, `from ${JSON.stringify(await url(dependency))}`);
    const result = `data:text/javascript;base64,${Buffer.from(js).toString("base64")}`;
    cache.set(module, result);
    return result;
  }
  return import(await url(name));
}
