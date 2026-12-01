import { test } from "@playwright/test";
import { check, OUTAGE, resource, SERVER_RENDER_FAILED } from "./checks.mts";
import { PAGES, visits } from "./pages.mts";

/**
 * Every page while its index answers 503 or can't be reached, on a build made while it answered 503: a page that reads
 * the index says it isn't answering (a swarm's pages answer 500, so that one cached from before keeps being served),
 * a page that doesn't shows itself, an image still draws a card and other fetched rows answer 200 or their `down`
 * status. Nothing breaks, overflows or fails axe meanwhile.
 */
for (const row of PAGES) {
  const [first] = visits(row);
  if (!first) continue;
  const { path, swarm } = first;
  const title = `${row.name}${swarm ? ` on ${swarm}` : ""} (${path})`;
  if (row.fetch) {
    test(title, async ({ request }, info) => {
      test.skip(info.project.name !== "desktop", "what's fetched is the same at every size");
      await resource(request, path, row.fetch!, row.down);
    });
  } else if (row.static) {
    test(title, async ({ page }) => check(page, path, row));
  } else {
    test(title, async ({ page }) => check(page, path, { name: row.name, status: [200, 500], says: OUTAGE, allow: SERVER_RENDER_FAILED }));
  }
}
