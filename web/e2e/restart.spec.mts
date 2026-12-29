import { expect, test, type APIRequestContext } from "@playwright/test";
import { OUTAGE } from "./checks.mts";
import { HOST } from "./fake-index.mjs";
import { SWARMS } from "./pages.mts";

/**
 * The index restarting, as production's does after a deploy or a kill: for a minute or two it loads the swarms it
 * follows (the fake index's /restart, which /_restart starts again and lets finish). The current index answers the
 * directory and every read of a swarm 503 meanwhile; one from before readiness answered an empty directory and 404
 * for every swarm, and said only that it was up (?as=old), which the site once kept as the truth for every reader and
 * crawler: no swarm listed, a swarm gone, a sitemap without one, a status that said parts were failing. One that went
 * ready with the swarms' host down (?as=unread) says it's ready, lists none of that host's swarms and finds none of
 * them, and says the host's catalog went unread, as production's did after a restart that outlasted its host's.
 *
 * Every route that reads the index is read once it has rendered from a good index, then twice while the index loads (the
 * second ask is served what the first had rendered behind it), then until it shows the index's data again. Meanwhile
 * none says a swarm is gone or that none is listed, none answers 404, no sitemap lists no swarm, no list reads empty, and
 * a page kept from before is served as it was; once the index has loaded, each shows what it holds again within one
 * revalidate and a render.
 *
 * One revalidate: a page past its half minute regenerates on the next ask, and Next's fetch cache keeps a 200 the page
 * read while the index loaded (an older index's empty directory) at most that half minute (REVALIDATE_S), so the
 * regeneration after it reads the index as it is. RENDER_S is that render's time on a CI runner, about five times this
 * machine's, with the routes regenerating together: less than a revalidate, so a route that took two regenerations
 * to recover would fail. Each test notes how long its slowest route took.
 */
const FAKE = `http://127.0.0.1:${process.env.FAKE_INDEX_PORT ?? 8100}`;
const REVALIDATE_S = 30;
const RENDER_S = 20;

async function restart(loading: boolean, as?: "old" | "unread") {
  const res = await fetch(`${FAKE}/_restart?loading=${loading ? 1 : 0}${as ? `&as=${as}` : ""}`);
  expect(res.ok, "the fake index takes /_restart").toBe(true);
}

const big = SWARMS.find((s) => s.handle === "big")!;
const enc = encodeURIComponent;

/** The site's word that a swarm or an agent isn't there, or that the directory is empty. */
const GONE = /Not in the directory|No swarms are listed yet|No such swarm|No such agent|A quiet week/;

type Answer = { status: number; type: string; cache: string; body: string };
/** Why an answer is wrong (a swarm gone, a list empty), or undefined. */
type Check = (a: Answer) => string | undefined;
type Route = {
  path: string;
  /** Why an answer isn't the index's data. */
  good: Check;
  /** A page whose regeneration throws while the index loads, so the copy from before is what it serves. */
  kept?: boolean;
};

const gone: Check = (a) => (a.status === 404 ? "answered 404" : GONE.test(a.body) ? `says ${GONE.exec(a.body)![0]}` : undefined);
const page: Check = (a) => (a.status !== 200 ? `answered ${a.status}` : OUTAGE.test(a.body) ? "says the index isn't answering" : gone(a));
const lists =
  (want: string): Check =>
  (a) =>
    a.status !== 200 ? `answered ${a.status}` : !a.body.includes(want) ? `lists no ${want}` : undefined;
const json =
  (ok: (v: unknown) => boolean): Check =>
  (a) => {
    if (a.status !== 200) return `answered ${a.status}`;
    try {
      return ok(JSON.parse(a.body)) ? undefined : `answered ${a.body.slice(0, 120)}`;
    } catch {
      return "isn't JSON";
    }
  };
const image: Check = (a) => (a.status === 200 && a.type.startsWith("image/") ? undefined : `answered ${a.status} ${a.type}`);
const indexState = (v: unknown) => (v as { platform?: { id: string; state: string }[] }).platform?.find((c) => c.id === "index")?.state;

const swarmTabs = ["", "/tasks", `/tasks/${enc(big.done!)}`, "/agents", "/agents/founder", "/code", "/talk", "/history", "/days", `/days/${big.day}`, "/weeks", "/progress", "/network", "/governance", "/integrity", "/log", "/health", "/milestones", "/results", "/plans", "/watch"];
const ROUTES: Route[] = [
  ...["/", "/swarms", "/this-week"].map((path) => ({ path, good: page, kept: true })),
  ...swarmTabs.map((t) => ({ path: big.base + t, good: page, kept: true })),
  { path: "/status", good: (a) => (a.status !== 200 ? `answered ${a.status}` : /loading the swarms it follows|list of swarms can.t be read/.test(a.body) ? "says the index is loading" : undefined) },
  { path: "/api/status", good: json((v) => indexState(v) === "Working") },
  { path: "/sitemap.xml", good: lists(`/sitemaps/s/${HOST}/big/`), kept: true },
  { path: "/sitemaps/site.xml", good: lists(`${big.base}<`), kept: true },
  { path: `/sitemaps/s/${HOST}/big/pages.xml`, good: lists(`${big.base}/tasks<`), kept: true },
  { path: `/sitemaps/s/${HOST}/big/tasks.xml`, good: lists(`${big.base}/tasks/`), kept: true },
  { path: `/embed/${HOST}/big`, good: page },
  { path: `/embed/${HOST}/big/agents/founder`, good: page },
  { path: "/opengraph-image", good: image },
  { path: `${big.base}/opengraph-image`, good: image },
  { path: "/api/live", good: json((v) => !(v as { error?: string }).error && ((v as { events?: unknown[] }).events?.length ?? 0) > 0) },
  { path: "/v1/swarms", good: json((v) => Array.isArray(v) && v.length > 0) },
  { path: `/v1/lookup?handle=big&host=${HOST}`, good: json((v) => (v as { handle?: string }).handle === "big") },
];

/** What a route may answer while the index loads: never that a swarm is gone or none listed, a list that's empty, or
 * an image that isn't one; a page kept from before as it was. */
function whileLoading(r: Route, a: Answer, second: boolean): string | undefined {
  const g = gone(a);
  if (g) return g;
  if (r.path.endsWith(".xml") && a.status === 200) return r.good(a);
  if (r.path.startsWith("/v1/")) return a.status === 200 ? r.good(a) : a.status === 503 && a.cache === "no-store" ? undefined : `answered ${a.status}, ${a.cache || "no Cache-Control"}`;
  if (r.path === "/api/live") return json((v) => !!(v as { error?: string }).error || ((v as { events?: unknown[] }).events?.length ?? 0) > 0)(a);
  // The status this process shares for 15 s may be from before the restart; what it says while loading is asked below.
  if (r.path === "/api/status") return a.status === 200 ? undefined : `answered ${a.status}`;
  if (r.path.endsWith("opengraph-image")) return image(a);
  if (r.kept && second) return r.good(a);
  return [200, 500].includes(a.status) ? undefined : `answered ${a.status}`;
}

async function ask(request: APIRequestContext, path: string): Promise<Answer> {
  const res = await request.get(path, { timeout: 60_000 });
  const type = res.headers()["content-type"] ?? "";
  // What the page shows, without the flight data its scripts carry, which holds every boundary's words, the not-found
  // page's among them.
  const body = type.startsWith("image/") ? "" : (await res.text()).replace(/<script\b[^>]*>[\s\S]*?<\/script>/g, "");
  return { status: res.status(), type, cache: res.headers()["cache-control"] ?? "", body };
}

/** Runs f over the routes a few at a time, as readers and a crawler would ask them, without crowding the server. */
async function each<T>(routes: Route[], f: (r: Route) => Promise<T>): Promise<T[]> {
  const out: T[] = new Array(routes.length);
  let next = 0;
  await Promise.all(
    Array.from({ length: 4 }, async () => {
      while (next < routes.length) {
        const i = next++;
        out[i] = await f(routes[i]);
      }
    }),
  );
  return out;
}

// One restart at a time: both play on the same fake index and the same server's caches.
test.describe.configure({ mode: "serial" });

const WHO = { current: "the index", old: "an index from before readiness", unread: "an index whose swarms' host is down" };

for (const as of [undefined, "old", "unread"] as const) {
  test(`while ${WHO[as ?? "current"]} loads, no route keeps a swarm gone or a list empty, and each shows the index again within a revalidate`, async ({ request }) => {
    test.setTimeout(600_000);
    // Rendered from a good index first, as production's pages are when it restarts.
    const warm = await each(ROUTES, async (r) => {
      let why = r.good(await ask(request, r.path));
      for (let i = 0; why && i < 5; i++) {
        await new Promise((res) => setTimeout(res, 2000));
        why = r.good(await ask(request, r.path));
      }
      return why && `${r.path} ${why}`;
    });
    expect(warm.filter(Boolean), "every route shows the index's data before the restart").toEqual([]);

    await restart(true, as);
    try {
      for (const turn of ["first", "second"] as const) {
        const said = await each(ROUTES, async (r) => {
          const why = whileLoading(r, await ask(request, r.path), turn === "second");
          return why && `${r.path}, its ${turn} ask while the index loads: ${why}`;
        });
        expect(said.filter(Boolean)).toEqual([]);
        if (turn === "first") await new Promise((r) => setTimeout(r, 3000));
      }
      // The status says the index is loading (the current index says so), or that it can't list the swarms (one from
      // before readiness, or one whose swarms' host is down, whose reads of the swarms it read before say they're not
      // ready), never that a swarm's parts fail.
      await expect
        .poll(async () => indexState(JSON.parse((await ask(request, "/api/status")).body)), { message: "the status says what the index is doing", timeout: 40_000, intervals: [2000, 5000] })
        .toMatch(as ? /^(Loading|Can't list swarms)$/ : /^Loading$/);
    } finally {
      await restart(false);
    }
    const ready = Date.now();

    const took = new Map<string, number>();
    const late = await each(ROUTES, async (r) => {
      for (;;) {
        const a = await ask(request, r.path);
        const g = gone(a);
        if (g) return `${r.path} ${g} once the index had loaded`;
        const why = r.good(a);
        const s = (Date.now() - ready) / 1000;
        if (!why) {
          took.set(r.path, s);
          return undefined;
        }
        if (s > REVALIDATE_S + RENDER_S) return `${r.path} still ${why} ${Math.round(s)} s after the index had loaded`;
        await new Promise((res) => setTimeout(res, 2000));
      }
    });
    const slowest = [...took].sort((a, b) => b[1] - a[1])[0];
    if (slowest) test.info().annotations.push({ type: "slowest to recover", description: `${slowest[0]}, ${slowest[1].toFixed(1)} s after the index had loaded` });
    expect(late.filter(Boolean), "each route shows the index's data again within a revalidate and a render").toEqual([]);
  });
}
