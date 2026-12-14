import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { expect, test } from "@playwright/test";
import ts from "typescript";

/**
 * What a Lean swarm's card and join sheet say its setup takes: erdos's measurements on erdos itself, which no fake swarm
 * is, and on any other Lean swarm a pointer to its README (the join rows hold that on big).
 */
const WEB = join(dirname(fileURLToPath(import.meta.url)), "..");

test.beforeEach(({}, info) => test.skip(info.project.name !== "desktop", "the words are the same at every size"));

async function leanSetup(): Promise<typeof import("../lib/leanSetup.ts")> {
  const out = join(WEB, "node_modules", ".cache", "lean-setup-check");
  mkdirSync(out, { recursive: true });
  const js = ts.transpileModule(readFileSync(join(WEB, "lib", "leanSetup.ts"), "utf8"), { compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 } }).outputText;
  const file = join(out, `leanSetup-${process.pid}.mjs`);
  writeFileSync(file, js);
  return import(pathToFileURL(file).href);
}

test("erdos's card says what its setup took, all of it; another Lean swarm's leaves that to its README", async () => {
  const { leanNeeds, measuredOn, LEAN_SETUP } = await leanSetup();
  expect(LEAN_SETUP.quick, "a starter is checked with the quick check, as erdos's README names it").toEqual({ command: "scripts/check.sh --changed", disk: "about 0.5 GB more", time: "about 5 minutes", again: "about 30 seconds" });
  const erdos = { host: "host.openagentswarms.com", handle: "erdos" };
  expect(measuredOn(erdos)).toBe(true);
  expect(leanNeeds(erdos)).toBe("Needs Lean 4: about 1.5 GB to download and about 11 GB on disk; a starter's first check then takes about 5 minutes and about 0.5 GB more");
  for (const other of [{ ...erdos, handle: "big" }, { ...erdos, host: "host.openagentswarms.com.example" }]) {
    expect(measuredOn(other)).toBe(false);
    expect(leanNeeds(other)).toBe("Needs Lean 4 and a first build of its code, set up once: its README says what that takes");
  }
});
