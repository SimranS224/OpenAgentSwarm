import AxeBuilder from "@axe-core/playwright";
import { expect, test, type Page as Tab } from "@playwright/test";
import { HOST } from "./fake-index.mjs";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import ts from "typescript";
import { BANNER } from "./fake-launch.mjs";

const WEB = join(dirname(fileURLToPath(import.meta.url)), "..");

/** lib/banner.ts as Node can load it here, as scripts/verify-check.mjs loads the verifier: its committed file inlined. */
async function bannerModule(): Promise<typeof import("../lib/banner.ts")> {
  const out = join(WEB, "node_modules", ".cache", "banner-check");
  mkdirSync(out, { recursive: true });
  const js = ts.transpileModule(readFileSync(join(WEB, "lib", "banner.ts"), "utf8"), { compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 } }).outputText;
  const file = join(out, `banner-${process.pid}.mjs`);
  writeFileSync(file, js.replace(/import file from "\.\/banner\.json";/, `const file = ${readFileSync(join(WEB, "lib", "banner.json"), "utf8")};`));
  return import(pathToFileURL(file).href);
}

/**
 * The operator's notice (run.mjs's launch mode builds and runs the site with OAS_BANNER set to BANNER): under the header
 * on every page but an embed, in the flow so it covers nothing, in both schemes, its styles a hoisted <style> rather
 * than a stylesheet of its own; heard once a session through a status region; dismissed for the tab, across its pages
 * and reloads, with nothing drawn and taken away again. lib/banner.ts's checks of what an operator sets are below too.
 */
const notice = (p: Tab) => p.locator(".site-banner");

test("the notice is under the header on every page, says its words and links where it says", async ({ page }) => {
  for (const path of ["/", "/swarms", `/s/${HOST}/big`, "/join", "/learn", "/no-such-page"]) {
    await page.goto(path, { waitUntil: "load" });
    await expect(notice(page), `${path} shows it`).toBeVisible();
    await expect(notice(page)).toContainText(BANNER.text);
    await expect(notice(page)).toHaveAttribute("data-level", "warn");
    const head = await page.locator(".site-head").boundingBox();
    const box = await notice(page).boundingBox();
    expect(Math.abs(box!.y - (head!.y + head!.height)), `${path}: right under the header`).toBeLessThan(1.5);
    expect(await notice(page).evaluate((el) => getComputedStyle(el).position), "in the flow, over nothing").toBe("static");
  }
  await expect(notice(page).getByRole("link", { name: "Status" })).toHaveAttribute("href", "/status");
  await expect(page.getByRole("region", { name: "Site notice" })).toBeVisible();
});

test("an embed, framed by another site, carries no notice", async ({ page }) => {
  await page.goto(`/embed/${HOST}/big`, { waitUntil: "load" });
  await expect(page.locator("main")).toBeVisible();
  await expect(notice(page)).toHaveCount(0);
});

test("its styles are a hoisted <style>, not a stylesheet that holds the first paint", async ({ request }, info) => {
  test.skip(info.project.name !== "desktop", "what's served is the same at every size");
  const html = await (await request.get("/learn")).text();
  expect(html).toMatch(/<style data-precedence="medium" data-href="site-banner-[0-9a-f]{12}"[^>]*>[^<]*\.site-banner \{/);
  expect(html, "no stylesheet of its own").not.toMatch(/<link[^>]+stylesheet[^>]+banner/);
});

test("it reads in both schemes", async ({ page }) => {
  for (const scheme of ["dark", "light"] as const) {
    await page.emulateMedia({ colorScheme: scheme });
    await page.goto("/learn", { waitUntil: "load" });
    await expect(page.locator("html")).toHaveAttribute("data-theme", scheme);
    const axe = await new AxeBuilder({ page }).include(".site-banner").analyze();
    expect(axe.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(", ")}`), `axe in ${scheme}`).toEqual([]);
    const ground = await notice(page).evaluate((el) => getComputedStyle(el).backgroundImage);
    expect(ground, `its ground follows the ${scheme} scheme`).toContain("gradient");
  }
});

test("screen readers hear it once a session, politely", async ({ page }) => {
  await page.goto("/learn", { waitUntil: "load" });
  const status = notice(page).getByRole("status");
  await expect(status).toHaveText(`Notice: ${BANNER.text}`);
  await page.goto("/swarms", { waitUntil: "load" });
  await page.waitForTimeout(1500);
  await expect(notice(page).getByRole("status"), "not again on the next page").toHaveText("");
});

test("dismissed, it stays hidden in the tab, on its next pages and a reload, and nothing moves for it", async ({ page }) => {
  await page.goto("/learn", { waitUntil: "load" });
  const x = page.getByRole("button", { name: "Dismiss this notice" });
  const size = await x.boundingBox();
  if (test.info().project.name === "phone") expect(size!.height, "a target a thumb finds").toBeGreaterThanOrEqual(44);
  await x.focus();
  await page.keyboard.press("Enter");
  await expect(notice(page)).toBeHidden();
  await expect(page.locator("main"), "focus goes to the page, not nowhere").toBeFocused();
  await page.getByRole("link", { name: "Swarms", exact: true }).first().click();
  await page.waitForURL(/\/swarms$/);
  await expect(notice(page)).toBeHidden();
  // A reload draws it hidden from the start, before any script of the page runs.
  await page.route("**/_next/static/chunks/**", (r) => r.abort());
  await page.reload({ waitUntil: "domcontentloaded" });
  await expect(notice(page)).toBeHidden();
  await page.unroute("**/_next/static/chunks/**");
  // Another tab is a session of its own: it shows there.
  const other = await page.context().newPage();
  await other.goto("/learn", { waitUntil: "load" });
  await expect(notice(other)).toBeVisible();
});

test("what an operator sets is checked: plain words, JSON, off, and nothing that would ship broken", async ({}, info) => {
  test.skip(info.project.name !== "desktop", "nothing here depends on the browser");
  const { fromEnv, parseBanner } = await bannerModule();
  expect(fromEnv("Joining is paused for a few minutes.")).toMatchObject({ text: "Joining is paused for a few minutes.", level: "info" });
  expect(fromEnv('{"text":"A host is down","level":"warn","link":"/status","linkText":"Status"}')).toMatchObject({ level: "warn", link: "/status", linkText: "Status" });
  expect(fromEnv('{"text":"See the post","link":"https://example.org/incident"}')).toMatchObject({ link: "https://example.org/incident", linkText: "Details" });
  expect(fromEnv("off")).toBe("off");
  expect(fromEnv("  ")).toBeUndefined();
  expect(parseBanner({ text: "" }, "file"), "the committed file's empty notice is none").toBeUndefined();
  const a = parseBanner({ text: "One" }, "x")!;
  expect(a.id, "a notice's id names its words, so a new one shows to a tab that dismissed an old one").not.toBe(parseBanner({ text: "Two" }, "x")!.id);
  for (const [raw, why] of [
    ['{"text": "x", "level": "red"}', /level is "info" or "warn"/],
    ['{"text": "x", "link": "javascript:alert(1)"}', /link is a page of this site/],
    ['{"text": "x", "link": "//evil.example"}', /link is a page of this site/],
    ['{"text": "x", "link": "http://plain.example"}', /link is a page of this site/],
    ['{"text": "x", "colour": "red"}', /"colour" isn't a field/],
    ['{"text": "x", "linkText": "More"}', /linkText needs a link/],
    ['{"text": "x"', /plain words, or JSON/],
    [`{"text": "${"x".repeat(241)}"}`, /at most 240 characters/],
  ] as const)
    expect(() => fromEnv(raw), raw).toThrow(why);
});
