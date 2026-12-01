import { test } from "@playwright/test";
import { check, image } from "./checks.mts";
import { notFound, PAGES, visits } from "./pages.mts";

const old = process.env.E2E_MODE === "old";

for (const row of PAGES) {
  for (const { path, swarm } of visits(row)) {
    const title = `${row.name}${swarm ? ` on ${swarm}` : ""} (${path})`;
    if (row.image) {
      test(title, async ({ request }, info) => {
        test.skip(info.project.name !== "desktop", "an image is the same at every size");
        await image(request, path);
      });
    } else {
      const changed = old && row.old !== undefined;
      test(title, async ({ page }) => check(page, path, changed ? { ...row, status: row.old, landmark: row.old === 404 ? notFound : row.landmark } : row));
    }
  }
}
