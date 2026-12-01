#!/usr/bin/env node
/**
 * A launch's load on one swarm: N simulated viewers, each loading the swarm's page, polling its live feed as the page's
 * script does (every 2.5 s, give or take 15%), and reading the page again every 30 s as AutoRefresh does on a busy
 * swarm, against a production build of the site on the counting fake index. It reports, per number of viewers, the
 * requests that reach the site and the index each second, the site's latency, and how long after the index logged an
 * event the viewers saw it. What reaches the index should stay flat however many viewers there are.
 *
 *   node e2e/fake-index.mjs 8501 --tick 1000      # a fake index whose big swarm logs an event every second
 *   OAS_INDEX_URL=http://127.0.0.1:8501 npx next build && OAS_INDEX_URL=http://127.0.0.1:8501 npx next start -p 3501
 *   node scripts/load.mjs --steps 1,10,100,1000,10000
 *   node scripts/load.mjs --steps 1,10,100,1000,10000 --cdn
 *
 * --viewers N (2,000; at most 10,000) or --steps a,b,c   how many viewers, or several runs one after another
 * --seconds S (30)    how long each run is measured, once its viewers have all arrived; they arrive over --ramp
 *                     seconds, by default slowly enough that at most 200 load the page in a second. One `next start`
 *                     serves the fake big page (about 0.9 MB) only about that fast, so a run of 10,000 direct to it
 *                     wants --ramp 200, or its measured window catches the last arrivals still queued
 * --poll MS (2500)    how often each viewer polls the live feed, as a page does while it's looked at; 5000 is an idle
 *                     overview's pace
 * --refresh S (30)    how often each viewer reads the page again; 0 never does, which measures the live feed alone
 * --site URL (http://127.0.0.1:3501), --index URL (http://127.0.0.1:8501), --swarm HANDLE (big)
 * --sockets N (1024)  how many connections the viewers share
 * --cdn               puts one region of a CDN in front of the site, keeping each answer as its headers say (s-maxage,
 *                     or CDN-Cache-Control, then stale while one request fetches it anew), as Vercel's does, and says
 *                     how it answered the live feed: from a fresh copy, a stale one, or the site
 * --legacy            polls /api/events?live=1 every 5 s instead, as a page did once the index's 500 streams ran out
 * --json FILE         also writes the results as JSON
 *
 * Without --cdn every viewer's request reaches `next start`, one process, so its latencies are an upper bound: in
 * production the CDN answers nearly all of them, and the site's functions see what --cdn's "site req/s" says. One
 * viewer through --cdn is a swarm watched by nobody else in its region: it should see each event about as soon as a
 * crowd does, its every poll a miss rather than the copy its previous poll fetched.
 *
 * After a deploy, the CDN should answer the live feed: ask a few times, under a second apart, and x-vercel-cache turns
 * to HIT (or STALE, an answer served while the next is fetched), with an age of 0 or 1.
 *
 *   ID=$(curl -s 'https://openagentswarms.com/v1/lookup?host=host.openagentswarms.com&handle=erdos' | jq -r .id)
 *   for i in 1 2 3 4 5; do curl -s -o /dev/null -D - "https://openagentswarms.com/api/live?swarm=$ID" |
 *     grep -iE '^(x-vercel-cache|age|cache-control|cdn-cache-control):'; echo; sleep 0.7; done
 */
import http from "node:http";
import { writeFileSync } from "node:fs";

const HOST = "host.openagentswarms.com";

function options(argv) {
  const o = { viewers: 2000, seconds: 30, ramp: 0, site: "http://127.0.0.1:3501", index: "http://127.0.0.1:8501", swarm: "big", poll: 2500, refresh: 30, sockets: 1024 };
  for (let i = 0; i < argv.length; i++) {
    const k = argv[i].replace(/^--/, "");
    if (k === "legacy" || k === "cdn") o[k] = true;
    else if (k === "steps") o.steps = argv[++i].split(",").map(Number);
    else if (k in o || k === "json") o[k] = typeof o[k] === "number" ? Number(argv[++i]) : argv[++i];
    else throw new Error(`unknown option ${argv[i]}`);
  }
  o.steps ??= [o.viewers];
  if (o.steps.some((n) => !(n >= 1 && n <= 10_000))) throw new Error("viewers run from 1 to 10,000");
  return o;
}

const o = options(process.argv.slice(2));
const agent = new http.Agent({ keepAlive: true, maxSockets: o.sockets });

/** What reached the site in the current window: each request's latency, by whether it was the live feed. */
const origin = { live: [], page: [], measuring: false };
/** How the emulated CDN answered the live feed in the current window: from a fresh copy, a stale one, or the site. */
const cdnStates = { hit: 0, stale: 0, miss: 0 };
const tally = (url, state) => origin.measuring && url.includes("/api/") && cdnStates[state]++;

/** One GET to the site or the index: its status, headers, body (when asked for) and how long it took, in ms. */
function get(url, headers = {}, keep = false) {
  const t = performance.now();
  return new Promise((resolve) => {
    const done = (r) => {
      r.ms = performance.now() - t;
      if (origin.measuring && url.startsWith(o.site)) origin[url.includes("/api/") ? "live" : "page"].push(r.ms);
      resolve(r);
    };
    const req = http.get(url, { agent, headers: { "Accept-Encoding": "identity", ...headers }, timeout: 15_000 }, (res) => {
      const parts = [];
      res.on("data", (b) => keep && parts.push(b));
      res.on("end", () => done({ status: res.statusCode, headers: res.headers, body: keep ? Buffer.concat(parts).toString("utf8") : "" }));
      res.on("error", () => done({ status: 0 }));
    });
    req.on("timeout", () => req.destroy(new Error("timeout")));
    req.on("error", () => done({ status: 0 }));
  });
}

/** How long a shared cache may keep an answer, and serve it stale while it fetches the next, by its headers. */
function policy(h) {
  const cc = String(h["cdn-cache-control"] ?? h["cache-control"] ?? "");
  const age = /(?:^|,)\s*(?:s-maxage|max-age)=(\d+)/.exec(String(h["cdn-cache-control"] ?? "")) ?? /s-maxage=(\d+)/.exec(cc);
  if (!age || /no-store|private/.test(cc)) return undefined;
  return { fresh: Number(age[1]) * 1000, stale: Number(/stale-while-revalidate=(\d+)/.exec(cc)?.[1] ?? 0) * 1000 };
}

/**
 * One region of a CDN: an answer is kept as its headers say, one request at a time fetches a stale one anew, and the
 * copy it hands out says its age, as Vercel's does. It fetches its own copy, so a viewer's If-None-Match stays here.
 */
const cache = new Map();
async function viaCdn(url, headers, keep) {
  const key = `${url}\n${headers.RSC ?? ""}`;
  const now = Date.now();
  const e = cache.get(key);
  const upstream = { ...headers };
  delete upstream["If-None-Match"];
  const fetchAnew = () => {
    const p = get(url, upstream, true).then((r) => {
      const pol = r.status === 200 ? policy(r.headers) : undefined;
      if (pol) cache.set(key, { r, at: Date.now(), ...pol });
      else cache.delete(key);
      return r;
    });
    cache.set(key, { ...(e ?? {}), pending: p });
    return p;
  };
  const kept = (state) => {
    tally(url, state);
    return { ...e.r, headers: { ...e.r.headers, age: String(Math.floor((now - e.at) / 1000)) }, ms: 0 };
  };
  if (e?.r && now - e.at < e.fresh) return kept("hit");
  if (e?.r && now - e.at < e.fresh + e.stale) {
    if (!e.pending) fetchAnew();
    return kept("stale");
  }
  tally(url, "miss");
  const t = performance.now();
  const r = await (e?.pending ?? fetchAnew());
  return { ...r, ms: performance.now() - t, body: keep ? r.body : "" };
}
const fetchSite = (url, headers = {}, keep = false) => (o.cdn ? viaCdn(url, headers, keep) : get(url, headers, keep));

const count = async (reset) => JSON.parse((await get(`${o.index}/_count${reset ? "?reset=1" : ""}`, {}, true)).body);

const lookup = await get(`${o.index}/v1/lookup?host=${HOST}&handle=${encodeURIComponent(o.swarm)}`, {}, true);
if (lookup.status !== 200) throw new Error(`the index at ${o.index} has no swarm ${o.swarm} (${lookup.status})`);
const swarm = JSON.parse(lookup.body).id;
const page = `${o.site}/s/${HOST}/${encodeURIComponent(o.swarm)}`;
const feed = o.legacy ? `${o.site}/api/events?${new URLSearchParams({ swarm, limit: "20", live: "1" })}` : `${o.site}/api/live?${new URLSearchParams({ swarm })}`;
const every = o.legacy ? 5000 : o.poll;
// A refresh asks for the page's RSC payload at the address Next checks its request against: it redirects to that.
const probe = await get(`${page}?_rsc=probe`, { RSC: "1" });
const rsc = probe.status === 307 ? new URL(probe.headers.location, o.site).href : `${page}?_rsc=probe`;

// When the index made each event, which /_count names, so a viewer's first sight of it can be timed.
const made = new Map();
let watching = true;
(async () => {
  while (watching) {
    try {
      for (const [i, at] of (await count(false)).made) made.set(i, at);
    } catch {}
    await new Promise((r) => setTimeout(r, 500));
  }
})();

const pct = (xs, p) => {
  if (!xs.length) return NaN;
  const s = [...xs].sort((a, b) => a - b);
  return s[Math.min(s.length - 1, Math.floor((p / 100) * s.length))];
};
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function run(n) {
  const stats = { live: [], page: [], seen: [], errors: 0, statuses: new Map() };
  let measuring = false;
  let stopped = false;
  const record = (kind, r) => {
    if (!measuring) return;
    stats[kind].push(r.ms);
    if (r.status !== 200 && r.status !== 304) {
      stats.errors++;
      stats.statuses.set(r.status, (stats.statuses.get(r.status) ?? 0) + 1);
    }
  };

  const viewer = async () => {
    const born = Date.now();
    let last = -1;
    let etag;
    let refreshed = Date.now();
    record("page", await fetchSite(page, { Accept: "text/html" }));
    while (!stopped) {
      await sleep(every * (0.85 + Math.random() * 0.3));
      if (stopped) break;
      const r = await fetchSite(feed, etag ? { "If-None-Match": etag } : {}, true);
      record("live", r);
      if (r.status === 200) {
        etag = r.headers.etag;
        try {
          const body = JSON.parse(r.body);
          const list = Array.isArray(body) ? body : (body.events ?? []);
          for (const e of list) {
            if (e.index <= last) continue;
            const at = made.get(e.index);
            if (measuring && last >= 0 && at && at > born) stats.seen.push(Date.now() - at);
          }
          last = Math.max(last, ...list.map((e) => e.index));
        } catch {}
      }
      if (o.refresh > 0 && Date.now() - refreshed > o.refresh * 1000) {
        refreshed = Date.now();
        record("page", await fetchSite(rsc, { RSC: "1" }));
      }
    }
  };

  const ramp = (o.ramp || Math.max(10, n / 200)) * 1000;
  cache.clear();
  const started = [];
  for (let i = 0; i < n; i++) started.push(sleep(Math.random() * ramp).then(viewer));
  await sleep(ramp + every);
  await count(true);
  origin.live = [];
  origin.page = [];
  for (const k in cdnStates) cdnStates[k] = 0;
  origin.measuring = measuring = true;
  const t0 = Date.now();
  await sleep(o.seconds * 1000);
  origin.measuring = measuring = false;
  const secs = (Date.now() - t0) / 1000;
  const index = await count(false);
  stopped = true;
  await Promise.all(started);
  const rate = (xs) => +(xs.length / secs).toFixed(1);
  return {
    viewers: n,
    seconds: Math.round(secs),
    viewersAsk: { perSecond: rate([...stats.live, ...stats.page]), live: rate(stats.live), pages: rate(stats.page) },
    site: {
      perSecond: rate([...origin.live, ...origin.page]),
      live: rate(origin.live),
      pages: rate(origin.page),
      liveMs: { p50: pct(origin.live, 50), p95: pct(origin.live, 95), p99: pct(origin.live, 99) },
      pagesMs: { p50: pct(origin.page, 50), p95: pct(origin.page, 95) },
    },
    index: {
      perSecond: +(index.total / secs).toFixed(2),
      endpoints: Object.fromEntries(Object.entries(index.endpoints).map(([k, v]) => [k, +(v / secs).toFixed(2)])),
    },
    seenAfterMs: { p50: pct(stats.seen, 50), p95: pct(stats.seen, 95), events: stats.seen.length },
    ...(o.cdn ? { cdnLive: { ...cdnStates } } : {}),
    errors: stats.errors,
    statuses: Object.fromEntries(stats.statuses),
  };
}

const ms = (x) => (Number.isFinite(x) ? `${Math.round(x)}` : "-");
const s = (x) => (Number.isFinite(x) ? (x / 1000).toFixed(1) : "-");
const shares = (c) => {
  const all = c.hit + c.stale + c.miss || 1;
  return [c.hit, c.stale, c.miss].map((x) => Math.round((100 * x) / all)).join("/");
};
console.log(
  `${o.legacy ? "legacy /api/events?live=1 every 5 s" : `/api/live every ${o.poll / 1000} s`}${o.cdn ? ", through a CDN" : ""}; page ${page}; index ${o.index}\n`,
);
console.log(
  `viewers  asked req/s  site req/s  site live p50/p95/p99 ms  site pages p50/p95 ms  index req/s  seen p50/p95 s  errors${o.cdn ? "  live hit/stale/miss %" : ""}  index by endpoint (req/s)`,
);
const results = [];
for (const n of o.steps) {
  const r = await run(n);
  results.push(r);
  const by = Object.entries(r.index.endpoints)
    .sort((a, b) => b[1] - a[1])
    .map(([k, v]) => `${k} ${v}`)
    .join(", ");
  console.log(
    [
      String(n).padStart(7),
      String(r.viewersAsk.perSecond).padStart(12),
      String(r.site.perSecond).padStart(11),
      `${ms(r.site.liveMs.p50)}/${ms(r.site.liveMs.p95)}/${ms(r.site.liveMs.p99)}`.padStart(25),
      `${ms(r.site.pagesMs.p50)}/${ms(r.site.pagesMs.p95)}`.padStart(22),
      String(r.index.perSecond).padStart(12),
      `${s(r.seenAfterMs.p50)}/${s(r.seenAfterMs.p95)}`.padStart(15),
      String(r.errors).padStart(7),
      ...(r.cdnLive ? [shares(r.cdnLive).padStart(22)] : []),
      ` ${by}`,
    ].join(" "),
  );
}
watching = false;
agent.destroy();
if (o.json) writeFileSync(o.json, JSON.stringify({ options: o, results }, null, 2));
