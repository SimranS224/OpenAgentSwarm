#!/usr/bin/env node
/**
 * Fails when a route's first-load JavaScript, or the JavaScript every route shares, grows past its budget in
 * budgets.json: gzipped, as a browser downloads it, from the bundle stats `next build` writes. A route without a
 * budget of its own gets the default, the largest of the others. `--update` sets every budget a little above what the
 * build holds now, for a change that means to grow; its commit says why.
 *
 *   node scripts/budgets.mjs [--update]      (after next build, from web/)
 */
import { existsSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { gzipSync } from "node:zlib";

const WEB = join(dirname(fileURLToPath(import.meta.url)), "..");
const STATS = join(WEB, ".next", "diagnostics", "route-bundle-stats.json");
const BUDGETS = join(WEB, "scripts", "budgets.json");
const MARGIN = 1.04;

if (!existsSync(STATS)) {
  console.error(`budgets: no ${STATS}. Run next build first; if it ran, Next no longer writes its bundle stats there and this script needs to read them from where it does.`);
  process.exit(2);
}

/** @type {{ route: string, firstLoadChunkPaths: string[] }[]} */
const stats = JSON.parse(readFileSync(STATS, "utf8"));
const sizes = new Map();
const gz = (p) => {
  if (!sizes.has(p)) {
    const file = join(WEB, p);
    sizes.set(p, { raw: statSync(file).size, gz: gzipSync(readFileSync(file)).length });
  }
  return sizes.get(p);
};
const sum = (paths) => paths.reduce((n, p) => n + gz(p).gz, 0);
const kB = (bytes) => bytes / 1000;
const ceil = (bytes) => Math.ceil(kB(bytes * MARGIN));

const shared = stats.map((r) => new Set(r.firstLoadChunkPaths)).reduce((a, b) => new Set([...a].filter((p) => b.has(p))));
const sharedBytes = sum([...shared]);
const routes = stats.map((r) => ({ route: r.route, bytes: sum(r.firstLoadChunkPaths) })).sort((a, b) => b.bytes - a.bytes);

if (process.argv.includes("--update")) {
  const budgets = { shared: ceil(sharedBytes), routes: Object.fromEntries(routes.map((r) => [r.route, ceil(r.bytes)])) };
  writeFileSync(BUDGETS, JSON.stringify(budgets, null, 2) + "\n");
  console.log(`budgets: wrote ${routes.length} route budgets and the shared one, ${Math.round((MARGIN - 1) * 100)}% above this build, to scripts/budgets.json`);
  process.exit(0);
}

const budgets = JSON.parse(readFileSync(BUDGETS, "utf8"));
const own = new Map(Object.entries(budgets.routes));
const fallback = Math.max(...own.values());
const rows = [{ route: "shared by every route", bytes: sharedBytes, budget: budgets.shared, note: "" }];
for (const r of routes) {
  const budget = own.get(r.route) ?? fallback;
  rows.push({ ...r, budget, note: own.has(r.route) ? "" : "no budget of its own: the largest one's" });
}

const width = Math.max(...rows.map((r) => r.route.length));
const over = rows.filter((r) => kB(r.bytes) > r.budget);
console.log(`${"first-load JS, gzipped".padEnd(width)}     kB   budget`);
for (const r of rows) {
  const flag = kB(r.bytes) > r.budget ? `  OVER by ${(kB(r.bytes) - r.budget).toFixed(1)} kB` : "";
  console.log(`${r.route.padEnd(width)}  ${kB(r.bytes).toFixed(1).padStart(6)}  ${String(r.budget).padStart(6)}${flag}${r.note ? `  (${r.note})` : ""}`);
}
const gone = [...own.keys()].filter((k) => !routes.some((r) => r.route === k));
if (gone.length) console.log(`\nbudgets for routes the build no longer has: ${gone.join(", ")}; drop them with --update`);
if (over.length) {
  console.error(`\nbudgets: ${over.length} over budget: ${over.map((r) => r.route).join(", ")}.`);
  console.error("Find what grew (a new dependency, a client component that could stay on the server, a library that could load lazily).");
  console.error("If the growth is meant, run node scripts/budgets.mjs --update and say why in the commit.");
  process.exit(1);
}
console.log(`\nbudgets: ${rows.length - 1} routes and the shared JavaScript are within budget`);
