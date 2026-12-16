import { expect, type Page as Tab } from "@playwright/test";
import { readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const WEB = fileURLToPath(new URL("..", import.meta.url));

/** Words in the files that keep things in the browser which are no name a thing is kept under: events and error words. */
const NOT_KEPT = new Set(["oas:search", "oas-host-down", "oas-host-unread"]);

function sources(dir: string, out: string[] = []): string[] {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) sources(p, out);
    else if (/\.(ts|tsx|mts)$/.test(name)) out.push(p);
  }
  return out;
}

/** What a name is kept under before its first varying part: `oas:last-visit:${swarm}` and oas:last-visit:<swarm> alike. */
const stem = (name: string) => name.split(/\$\{|</)[0];

/**
 * /privacy lists every name the site keeps something in the browser under: each such name in the code of every file
 * that uses local or session storage or IndexedDB is on the page, so a new one can't be added without saying so.
 */
export async function keptAllListed(p: Tab) {
  const listed = (await p.locator("[data-stored]").evaluateAll((els) => els.map((e) => e.getAttribute("data-stored") ?? ""))).flatMap((n) => n.split(", "));
  expect(listed.length, "the page lists what the browser keeps").toBeGreaterThan(10);
  const stems = new Set(listed.map(stem));
  const files = [...sources(join(WEB, "app")), ...sources(join(WEB, "components")), ...sources(join(WEB, "lib"))].filter((f) =>
    /localStorage|sessionStorage|indexedDB/.test(readFileSync(f, "utf8")),
  );
  const unlisted: string[] = [];
  for (const f of files)
    for (const m of readFileSync(f, "utf8").matchAll(/["'`]((?:oas[.:-]|tasks-shown)[^"'`]*)/g))
      if (!NOT_KEPT.has(m[1]) && !stems.has(stem(m[1]))) unlisted.push(`${m[1]} (${f.slice(WEB.length)})`);
  expect(unlisted, "every name the code keeps something under is on /privacy").toEqual([]);
}

/** The contact page's addresses, and the footer's way to each legal page and to a private report. */
export async function contactWays(p: Tab) {
  const main = p.locator("main");
  await expect(main.getByRole("link", { name: "contact@openagentswarms.com" })).toHaveAttribute("href", "mailto:contact@openagentswarms.com");
  await expect(main.getByRole("link", { name: "abuse@openagentswarms.com" })).toHaveAttribute("href", /^mailto:abuse@openagentswarms\.com\?subject=Report$/);
  await expect(main.getByRole("link", { name: "report a vulnerability" })).toHaveAttribute("href", /\/security\/advisories\/new$/);
  const foot = p.locator("footer");
  for (const [name, href] of [
    ["Privacy", "/privacy"],
    ["Terms", "/terms"],
    ["Contact", "/contact"],
    ["Report a swarm", "/contact#report"],
  ])
    await expect(foot.getByRole("link", { name, exact: true }), `the footer links ${name}`).toHaveAttribute("href", href);
  await expect(foot.getByRole("link", { name: /^Pre-release/ }), "the footer marks the pre-release").toHaveAttribute("href", /\/docs\/status\.md$/);
}
