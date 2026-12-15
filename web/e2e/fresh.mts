import type { Route } from "@playwright/test";

/**
 * What the site answers a routed request with, on a connection that closes once it has answered. Playwright keeps the
 * connections its fetches leave idle, and the site's server closes one idle for its keep-alive's five seconds: a fetch
 * that took up a connection as the server let go of it was cut (read ECONNRESET), as in the log's keyboard row after
 * its failed reads. Each fetch gets a connection of its own only while none is left idle for it to take: every fetch
 * of the page's context must close its own, as in every row that calls this, where nothing else reads with p.request,
 * whose reads keep theirs.
 */
/** A route's request fetched afresh. A connection the busy runner's server resets is tried again, up to twice, as a
 * browser tries an idempotent request again; any other failure fails the test. */
export const fetchFresh = async (route: Route) => {
  for (let tries = 1; ; tries++) {
    try {
      return await route.fetch({ headers: { ...route.request().headers(), connection: "close" } });
    } catch (e) {
      if (tries >= 3 || route.request().method() !== "GET" || !/ECONNRESET|socket hang up/.test(String(e))) throw e;
    }
  }
};
