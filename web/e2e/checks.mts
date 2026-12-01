import AxeBuilder from "@axe-core/playwright";
import { expect, type APIRequestContext, type Locator, type Page } from "@playwright/test";
import { DEBT } from "./pages.mts";

/** What a page shows when part of it failed to render. */
export const BROKEN = /This part of the page couldn.t be shown|Application error|Internal Server Error/;

/** What a page that reads the index says while the index isn't answering. */
export const OUTAGE = /can.t be (read|counted) right now/;

/** React's word, in a production build, that the server failed to render: what a swarm page does on purpose while
 * its index is down, so that a page cached from before keeps being served. */
export const SERVER_RENDER_FAILED = /Minified React error #441\b/;

/** Everything the browser complains about while the page is open: console errors, hydration warnings, uncaught
 * exceptions, and any dialog (an alert from a member's text would be one). A page that answers an error status logs
 * that it did, which isn't a complaint. */
export function listen(page: Page, own?: () => string | undefined, allow?: RegExp) {
  const problems: string[] = [];
  page.on("console", (m) => {
    if (m.type() !== "error" && !(m.type() === "warning" && /hydrat/i.test(m.text()))) return;
    const where = m.location().url;
    if (where && where === own?.() && m.text().startsWith("Failed to load resource")) return;
    if (allow?.test(m.text())) return;
    problems.push(`console ${m.type()}: ${m.text()}${where ? ` (${where})` : ""}`);
  });
  page.on("pageerror", (e) => problems.push(`uncaught: ${e.message}`));
  page.on("dialog", (d) => {
    problems.push(`a ${d.type()} opened: ${d.message()}`);
    void d.dismiss();
  });
  return problems;
}

/** Waits for the page's entrances to end, so what's measured is what stays; endless animations keep going. */
export async function settle(page: Page) {
  await page.evaluate(() =>
    Promise.race([
      Promise.all(document.getAnimations().filter((a) => a.effect?.getComputedTiming().iterations !== Infinity).map((a) => a.finished.catch(() => {}))),
      new Promise((r) => setTimeout(r, 3000)),
    ]),
  );
}

/** Elements that reach past the right edge of the viewport without a scrolling or clipping box of their own around
 * them: what makes a page scroll sideways, or cuts its content off. */
export async function overflow(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const width = document.documentElement.clientWidth;
    if (document.documentElement.scrollWidth <= width && document.body.scrollWidth <= width) return [];
    const contained = (el: Element) => {
      for (let a = el.parentElement; a && a !== document.body; a = a.parentElement) if (getComputedStyle(a).overflowX !== "visible") return true;
      return false;
    };
    const out: string[] = [];
    for (const el of document.body.querySelectorAll("*")) {
      const r = el.getBoundingClientRect();
      if (r.right <= width + 1 || r.width === 0 || r.height === 0 || contained(el)) continue;
      if (el.parentElement && el.parentElement.getBoundingClientRect().right > width + 1 && !contained(el.parentElement)) continue;
      const name = el.tagName.toLowerCase() + (el.id ? `#${el.id}` : "") + [...el.classList].map((c) => `.${c}`).join("");
      out.push(`${name} reaches ${Math.round(r.right)}px of ${width}px: "${(el.textContent ?? "").trim().slice(0, 60)}"`);
      if (out.length >= 5) break;
    }
    return out.length ? out : [`the page is ${document.documentElement.scrollWidth}px wide in a ${width}px viewport`];
  });
}

/** Serious and critical accessibility violations, one line each, less the debt DEBT names for this page. */
export async function violations(page: Page, name: string): Promise<string[]> {
  const r = await new AxeBuilder({ page }).analyze();
  const out: string[] = [];
  for (const v of r.violations) {
    if (v.impact !== "serious" && v.impact !== "critical") continue;
    const within = DEBT.filter((d) => d.rule === v.id && d.pages.includes(name)).map((d) => d.within);
    const excused = within.length
      ? await page.evaluate(
          ([targets, within]) => targets.map((t) => !!t && within.some((w) => document.querySelector(t)?.closest(w))),
          [v.nodes.map((n) => (n.target.length === 1 ? String(n.target[0]) : "")), within] as const,
        )
      : [];
    const nodes = v.nodes.filter((_, i) => !excused[i]);
    if (!nodes.length) continue;
    const at = nodes.slice(0, 3).map((n) => `${n.target.join(" ")} ${n.html.replace(/\s+/g, " ").slice(0, 100)}`);
    out.push(`${v.id} (${v.impact}): ${v.help}, at ${at.join("; ")}${nodes.length > 3 ? ` and ${nodes.length - 3} more` : ""}`);
  }
  return out;
}

export type Expect = {
  name: string;
  /** The status it answers, or those it may answer; 200 when not given. */
  status?: number | number[];
  landmark?: (p: Page) => Locator;
  /** Text it must show. */
  says?: RegExp;
  /** Console errors it's allowed. */
  allow?: RegExp;
};

/** Opens path and checks what every page must hold to: its status, its landmark, no broken part, nothing wider than
 * the screen, no serious accessibility problem, no member's script run, and a quiet console. */
export async function check(page: Page, path: string, row: Expect) {
  const statuses = [row.status ?? 200].flat();
  const problems = listen(page, () => page.url(), row.allow);
  const res = await page.goto(path, { waitUntil: "load" });
  expect(res, `${path} answered`).not.toBeNull();
  expect(statuses, `${path} answers ${statuses.join(" or ")}`).toContain(res!.status());
  await expect(page.getByRole("main"), "the page has one main landmark").toHaveCount(1);
  if (row.landmark) await expect(row.landmark(page).first(), "the page has its landmark").toBeVisible();
  if (row.says) await expect(page.locator("main"), "the page says what it must").toContainText(row.says);
  await expect(page.locator("body"), "no part of the page failed to render").not.toContainText(BROKEN);
  await settle(page);
  expect(await overflow(page), "nothing reaches past the right edge").toEqual([]);
  expect(await violations(page, row.name), "no serious or critical accessibility violations").toEqual([]);
  expect(await page.evaluate(() => (window as { __xss?: unknown }).__xss), "no member's script ran").toBeUndefined();
  expect(problems, "the console stays quiet").toEqual([]);
}

/** An Open Graph image: a PNG of some size. */
export async function image(request: APIRequestContext, path: string) {
  const res = await request.get(path);
  expect(res.status(), `${path} answers 200`).toBe(200);
  expect(res.headers()["content-type"], `${path} is a PNG`).toMatch(/^image\/png/);
  const body = await res.body();
  expect(body.subarray(0, 8).toString("hex"), `${path} holds a PNG`).toBe("89504e470d0a1a0a");
  expect(body.length, `${path} holds a picture, not an empty card`).toBeGreaterThan(5000);
}
