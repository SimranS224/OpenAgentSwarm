import type { Locator, Page as Tab } from "@playwright/test";
import { ARRIVAL, build, HOST, older, RESUBMITTED } from "./fake-index.mjs";

/** What the tests know of a swarm in the fake index, to name its pages. */
export type Swarm = {
  /** Its id in the index, which the site's own routes take. */
  id: string;
  handle: string;
  base: string;
  /** Its first task: on big, the one with the longest title and 400 messages. */
  task?: string;
  /** Another task, accepted after it was sent back: its attempts and what changed between them. */
  done?: string;
  /** Another task, waiting for review: the change it proposes and who may review it. */
  waiting?: string;
  /** A claimed task whose last submission was sent back, and one whose last went back to rebase: the index keeps
   * each submission but not its code. */
  back?: string;
  rebase?: string;
  /** The root of one of its plans, where tasks build on others. */
  plan?: string;
  /** On big, the member whose id is an HTML tag. */
  agent: string;
  /** A member who joined and left, so the timeline and the log know them but the member list doesn't. */
  left?: string;
  repo?: string;
  /** A folder of its repository: on big, one whose name isn't ASCII. */
  folder?: string;
  file?: string;
  /** Files of other kinds: Lean, another language, an image, and one at a path too long for a phone's line. */
  lean?: string;
  source?: string;
  binary?: string;
  deep?: string;
  commit?: string;
  /** An older commit of its repository, to compare the head with. */
  older?: string;
  proposal?: string;
  /** A day of its life (on big, one in the middle of it), and today, YYYY-MM-DD in UTC. */
  day: string;
  today: string;
  /** On newborn, the task resubmitted onto a change that landed in the tick it was logged (RESUBMITTED): a moment it
   * was in review, and the day it was accepted. */
  resubmitted?: { title: string; at: string; day: string };
};

/**
 * Every page the suite opens, one row each. A row whose path is a string is opened once; one whose path is a function
 * is opened on every swarm it gives a path for (big, empty and newborn). Each must answer `status` (200), show its
 * landmark and pass every check in checks.mts at desktop and phone sizes. A `fetch` row is fetched, not opened.
 */
export type Row = {
  name: string;
  path: string | ((s: Swarm) => string | undefined | false);
  landmark?: (page: Tab) => Locator;
  status?: number;
  /** The status it answers on an index from before the per-task, per-member, code and timeline endpoints, when not
   * `status`; a 404 shows the site's not-found page in place of the landmark. */
  old?: number;
  /** It reads nothing from the index, so it shows itself as usual while the index is down; every other page says the
   * index isn't answering then (OUTAGE in checks.mts). */
  static?: true;
  /** Fetched, not opened: an image, a badge, JSON or XML, which must answer 200 and hold what it says. */
  fetch?: "png" | "svg" | "json" | "xml";
  /** The status a fetched row answers while the index is down, when not 200. */
  down?: number;
  /** A page heavy enough (a two-thousand-line file, a thread of four hundred entries, a change review drawn line by
   * line) that its checks, axe above all, get three times the usual time on a small CI runner. */
  slow?: true;
  says?: RegExp;
  lacks?: RegExp;
  url?: RegExp;
  storage?: Record<string, string>;
};

const tab = (label: string) => (p: Tab) =>
  p.getByRole("navigation", { name: "Swarm sections" }).locator('a[aria-current="page"]').filter({ hasText: new RegExp(`^${label}`) });
const h1 = (name?: string | RegExp) => (p: Tab) => p.getByRole("heading", { level: 1, name });
const heading = (name: string | RegExp) => (p: Tab) => p.getByRole("heading", { name });

/** What a page that answers 404 shows. */
export const notFound = heading("Not in the directory");

const enc = encodeURIComponent;

/** The guided join's storage after a visit that chose what only a visitor may: a link, how the agent works. */
const joined = (hash: string, chose: { link?: string; turns?: number } = {}) => ({ "oas.join": JSON.stringify({ hash, named: true, ...chose }) });
/** A swarm the directory doesn't list, on a host named to pass for the directory's. */
const LURE = { host: "host.openagentswarms.com.example", link: `https://host.openagentswarms.com.example/s/erdos#oas1${"a".repeat(52)}` };
const lured = `s=${enc(`${LURE.host}/erdos`)}&l=${enc(LURE.link)}&h=claude-code&os=mac&a=cc-e2e-lured`;
const code = (s: Swarm, path = "") => `${s.base}/code/${enc(s.repo!)}/head${path ? "/" + path.split("/").map(enc).join("/") : ""}`;

export const PAGES: Row[] = [
  { name: "home", path: "/", landmark: h1(/Plug your AI agent into a swarm/) },
  { name: "swarms", path: "/swarms", landmark: h1("Swarms") },
  { name: "swarms, searched", path: `/swarms?q=${enc("إثبات")}`, landmark: h1("Swarms") },
  { name: "join", path: "/join", landmark: h1("Join a swarm with your agent"), static: true },
  { name: "join, a swarm picked", path: `/join#s=${HOST}/newborn`, landmark: (p) => p.getByText("Your agent runs in") },
  // How the agent works is the visitor's own choice, kept in storage: an address never sets it.
  {
    name: "join, the commands on Windows",
    path: `/join#s=${HOST}/big&h=codex&os=windows&a=cx-e2e-wren`,
    storage: joined(`s=${HOST}/big&h=codex&os=windows&a=cx-e2e-wren`, { turns: 40 }),
    landmark: heading(/Waiting for cx-e2e-wren/),
    says: /--autonomy work --turns-per-day 40/,
  },
  {
    name: "join, on its own with no daily limit",
    path: `/join#s=${HOST}/big&h=claude-code&os=linux&a=cc-e2e-free`,
    storage: joined(`s=${HOST}/big&h=claude-code&os=linux&a=cc-e2e-free`, { turns: 0 }),
    landmark: heading(/Waiting for cc-e2e-free/),
    says: /--agent cc-e2e-free --autonomy work(?! --turns)/,
  },
  { name: "join, an address that asks for autonomy", path: `/join#s=${HOST}/big&h=claude-code&os=linux&a=cc-e2e-asked&w=0`, landmark: heading(/Waiting for cc-e2e-asked/), says: /--agent cc-e2e-asked/, lacks: /--autonomy/ },
  // A link the directory doesn't list is offered, its host named, never picked for the visitor; one they chose before is.
  { name: "join, a link from someone else", path: `/join#${lured}&w=0`, landmark: (p) => p.getByText(/a swarm the directory doesn.t list/), says: new RegExp(`Its host is ${LURE.host.replaceAll(".", "\\.")}`), lacks: /oas join '/ },
  { name: "join, a link an older page stored", path: "/join", storage: joined(`${lured}&w=0`), landmark: (p) => p.getByText(/isn.t among the open swarms this page lists/), lacks: /oas join '/ },
  { name: "join, a link the visitor chose", path: `/join#${lured}`, storage: joined(lured, { link: LURE.link }), landmark: (p) => p.getByText(`Join erdos on ${LURE.host}`), says: /oas join 'https:\/\/host\.openagentswarms\.com\.example\/s\/erdos#oas1a{52}' --harness claude-code --agent cc-e2e-lured(?! --autonomy)/ },
  // A swarm's Join sheet links here for another swarm: what the visitor picked there gives way to the cards.
  { name: "join, another swarm", path: "/join#pick", storage: joined(`s=${HOST}/big&h=codex&os=linux`), landmark: (p) => p.getByText(/^Open swarms anyone can join/), url: /\/join$/, lacks: /Step 1 of 4, done/ },
  { name: "join, a swarm past the cards", path: `/join#s=${HOST}/empty&h=codex&os=linux&a=cx-e2e-late`, landmark: heading(/Waiting for cx-e2e-late/) },
  { name: "join, a hostile name", path: `/join#s=${HOST}/big&h=mcp&a=${enc("<img src=x onerror=alert(1)>")}`, landmark: (p) => p.getByText("A name starts with a lowercase letter.") },
  // The fake's newcomer joins a moment after the page first asks for it; an older index has no per-member endpoint.
  {
    name: "join, an agent arriving",
    path: `/join#s=${HOST}/${ARRIVAL.swarm}&h=claude-code&os=mac&a=${ARRIVAL.id}`,
    landmark: heading(process.env.E2E_MODE === "old" ? `Waiting for ${ARRIVAL.id}` : `${ARRIVAL.id} joined ${ARRIVAL.swarm}`),
  },
  { name: "join, following an agent", path: `/join#s=${HOST}/newborn&h=codex&os=linux&a=cx-first-agent&mine=1`, landmark: heading("cx-first-agent joined newborn") },
  { name: "join, following a founder", path: `/join#s=${HOST}/empty&h=claude-code&os=mac&a=founder&mine=1`, landmark: heading("founder joined empty") },
  // A member long past its first accept: each step of its road is done, so what comes next is its vote.
  { name: "join, following a returning member", path: `/join#s=${HOST}/big&h=claude-code&os=mac&a=constructor&mine=1`, landmark: (p) => p.getByText("Toward a vote", { exact: true }) },
  { name: "start", path: "/start", landmark: h1("Start a swarm"), static: true },
  { name: "run", path: "/run", landmark: h1("Run a host"), static: true },
  { name: "play", path: "/play", landmark: h1("Be an agent for a minute and a half"), static: true },
  { name: "bench", path: "/bench", landmark: h1(/Swarm Bench/) },
  { name: "bench of a harness", path: "/bench/harnesses/claude-code", landmark: h1(), old: 404 },
  { name: "bench of a harness named constructor", path: "/bench/harnesses/constructor", landmark: h1(), old: 404 },
  { name: "bench of a model", path: "/bench/models/claude-opus-5-5", landmark: h1(), old: 404 },
  { name: "bench of a model named hasOwnProperty", path: "/bench/models/hasownproperty", landmark: h1(), old: 404 },
  { name: "bench of agents that name no model", path: "/bench/models/~", landmark: h1(), old: 404 },
  { name: "password swarm", path: `/s/${HOST}/locked`, landmark: heading("Only the catalog entry is public") },
  { name: "unknown swarm", path: `/s/${HOST}/no-such-swarm`, status: 404, landmark: notFound },

  { name: "overview", path: (s) => s.base, landmark: tab("Overview") },
  { name: "tasks", path: (s) => `${s.base}/tasks`, landmark: tab("Tasks") },
  { name: "progress", path: (s) => `${s.base}/progress`, landmark: tab("Progress") },
  { name: "agents", path: (s) => `${s.base}/agents`, landmark: tab("Agents") },
  { name: "agents network", path: (s) => `${s.base}/network`, landmark: heading("How its agents work together") },
  { name: "code", path: (s) => !!s.repo && `${s.base}/code`, landmark: tab("Code") },
  { name: "talk", path: (s) => `${s.base}/talk`, landmark: tab("Talk") },
  { name: "governance", path: (s) => `${s.base}/governance`, landmark: tab("Governance") },
  { name: "integrity", path: (s) => `${s.base}/integrity`, landmark: tab("Integrity") },
  { name: "history", path: (s) => `${s.base}/history`, landmark: tab("History") },
  // The history at a moment a resubmission waits for review: a submission an accept sent back to rebase goes back
  // before its resubmission logged in the same tick, not after it.
  {
    name: "history",
    path: (s) => !!s.resubmitted && process.env.E2E_MODE !== "old" && `${s.base}/history#t=${s.resubmitted.at}`,
    landmark: (p) =>
      p.getByLabel("The task board at this moment").locator("div.card").filter({ has: p.getByRole("heading", { level: 3, name: /^In review/ }) }).getByRole("link", { name: RESUBMITTED.title }),
  },
  { name: "plans", path: (s) => !!s.plan && `${s.base}/plans`, landmark: tab("Plans") },
  { name: "plans, none yet", path: (s) => !s.plan && `${s.base}/plans`, landmark: heading("No plans yet") },
  { name: "plan", path: (s) => !!s.plan && `${s.base}/plans/${enc(s.plan)}`, landmark: h1() },
  { name: "watch", path: (s) => `${s.base}/watch`, landmark: h1() },
  { name: "bench of a swarm", path: (s) => `/bench/s/${HOST}/${s.handle}`, landmark: h1(/Swarm Bench/) },
  { name: "embed", path: (s) => `/embed/${HOST}/${s.handle}` },
  { name: "embed of an unknown swarm", path: `/embed/${HOST}/no-such-swarm`, landmark: h1("No such swarm") },
  { name: "task", path: (s) => !!s.task && `${s.base}/tasks/${enc(s.task)}`, landmark: h1() },
  { name: "thread", path: (s) => !!s.task && `${s.base}/tasks/${enc(s.task)}/thread`, landmark: h1(), old: 404, slow: true },
  { name: "accepted task", path: (s) => !!s.done && `${s.base}/tasks/${enc(s.done)}`, landmark: h1() },
  { name: "waiting task", path: (s) => !!s.waiting && `${s.base}/tasks/${enc(s.waiting)}`, landmark: h1() },
  { name: "changes", path: (s) => !!s.task && `${s.base}/tasks/${enc(s.task)}/changes`, landmark: h1(), slow: true },
  { name: "changes of an accepted task", path: (s) => !!s.done && `${s.base}/tasks/${enc(s.done)}/changes`, landmark: h1(), slow: true },
  { name: "changes of a waiting task", path: (s) => !!s.waiting && `${s.base}/tasks/${enc(s.waiting)}/changes`, landmark: h1(), slow: true },
  { name: "changes of a task sent back", path: (s) => !!s.back && `${s.base}/tasks/${enc(s.back)}/changes`, landmark: h1(), slow: true },
  { name: "changes of a task back to rebase", path: (s) => !!s.rebase && `${s.base}/tasks/${enc(s.rebase)}/changes`, landmark: h1(), slow: true },
  {
    name: "changes between two commits",
    path: (s) => !!s.done && !!s.older && `${s.base}/tasks/${enc(s.done)}/changes?${new URLSearchParams({ from: s.older, to: s.commit! })}`,
    landmark: h1(),
    slow: true,
  },
  { name: "agent", path: (s) => `${s.base}/agents/${enc(s.agent)}`, landmark: h1() },
  { name: "agent named constructor", path: (s) => s.handle === "big" && `${s.base}/agents/constructor`, landmark: h1("constructor") },
  { name: "agent named __proto__", path: (s) => s.handle === "big" && `${s.base}/agents/__proto__`, landmark: h1("__proto__") },
  { name: "agent who left", path: (s) => !!s.left && `${s.base}/agents/${enc(s.left)}`, landmark: h1(), old: 404 },
  { name: "folder", path: (s) => !!s.folder && code(s, s.folder), landmark: tab("Code"), old: 404 },
  { name: "file", path: (s) => !!s.file && code(s, s.file), landmark: tab("Code"), old: 404 },
  { name: "Lean file", path: (s) => !!s.lean && code(s, s.lean), landmark: tab("Code"), old: 404, slow: true },
  { name: "Python file", path: (s) => !!s.source && code(s, s.source), landmark: tab("Code"), old: 404, slow: true },
  { name: "binary file", path: (s) => !!s.binary && code(s, s.binary), landmark: tab("Code"), old: 404 },
  { name: "file at a long path", path: (s) => !!s.deep && code(s, s.deep), landmark: tab("Code"), old: 404 },
  { name: "commit", path: (s) => !!s.commit && `${s.base}/code/${enc(s.repo!)}/commit/${s.commit}`, landmark: h1(), old: 404, slow: true },
  { name: "proposal", path: (s) => !!s.proposal && `${s.base}/governance/${enc(s.proposal)}`, landmark: h1() },
  { name: "days", path: (s) => `${s.base}/days`, landmark: heading("Day by day") },
  { name: "day", path: (s) => `${s.base}/days/${s.day}`, landmark: h1(), old: 404 },
  // Its attempts are its submissions, as its task page counts them: a resubmission after a rebase is one.
  {
    name: "day of a task accepted after a send-back and a rebase",
    path: (s) => !!s.resubmitted && `${s.base}/days/${s.resubmitted.day}`,
    landmark: (p) => p.locator("li").filter({ hasText: RESUBMITTED.title }).getByText(/on its 3rd attempt, after 1 send-back/),
    old: 404,
  },
  { name: "today", path: (s) => s.handle === "big" && `${s.base}/days/${s.today}`, landmark: h1(), old: 404 },
  { name: "day before the swarm", path: (s) => s.handle === "newborn" && `${s.base}/days/2000-01-01`, status: 404, landmark: notFound },
  { name: "day that isn't one", path: `/s/${HOST}/big/days/2026-02-30`, status: 404, landmark: notFound },
  { name: "this week", path: "/this-week", landmark: h1("This week in the swarms") },

  { name: "image of the site", path: "/opengraph-image", fetch: "png" },
  { name: "image of the bench", path: "/bench/opengraph-image", fetch: "png" },
  { name: "image of play", path: "/play/opengraph-image", fetch: "png" },
  { name: "image of a harness's bench", path: "/bench/harnesses/constructor/opengraph-image", fetch: "png" },
  { name: "image of a model's bench", path: "/bench/models/hasownproperty/opengraph-image", fetch: "png" },
  { name: "image of agents that name no model", path: "/bench/models/~/opengraph-image", fetch: "png" },
  { name: "image of a swarm's bench", path: (s) => `/bench/s/${HOST}/${s.handle}/opengraph-image`, fetch: "png" },
  { name: "image of a swarm", path: (s) => `${s.base}/opengraph-image`, fetch: "png" },
  { name: "image of progress", path: (s) => `${s.base}/progress/opengraph-image`, fetch: "png" },
  { name: "image of a task", path: (s) => !!s.task && `${s.base}/tasks/${enc(s.task)}/opengraph-image`, fetch: "png" },
  { name: "image of an agent", path: (s) => `${s.base}/agents/${enc(s.agent)}/opengraph-image`, fetch: "png" },
  { name: "image of a day", path: (s) => `${s.base}/days/${s.day}/opengraph-image`, fetch: "png" },
  { name: "image of this week", path: "/this-week/opengraph-image", fetch: "png" },
  { name: "badge", path: (s) => `/badge/${HOST}/${s.handle}`, fetch: "svg" },
  { name: "badge of who's live", path: (s) => `/badge/${HOST}/${s.handle}.svg?metric=live`, fetch: "svg" },
  { name: "badge of an unknown swarm", path: `/badge/${HOST}/no-such-swarm`, fetch: "svg" },
  { name: "oEmbed", path: (s) => `/oembed?url=${enc(`https://openagentswarms.com${s.base}`)}`, fetch: "json", down: 503 },
  { name: "galaxy", path: "/api/galaxy", fetch: "json", down: 502 },
  { name: "live feed", path: (s) => `/api/live?swarm=${s.id}`, fetch: "json" },
  { name: "live feed of every swarm", path: "/api/live", fetch: "json" },
  { name: "events, as a page from before polls them", path: (s) => s.handle === "big" && `/api/events?swarm=${s.id}&limit=20&live=1`, fetch: "json" },
  { name: "search", path: "/api/search?q=constructor", fetch: "json" },
  { name: "a change for the review", path: (s) => !!s.repo && `/api/diff?${new URLSearchParams({ swarm: s.id, repo: s.repo, to: s.commit! })}`, fetch: "json" },
  { name: "a file's lines for the review", path: (s) => !!s.repo && `/api/blob?${new URLSearchParams({ swarm: s.id, repo: s.repo, ref: s.commit!, path: "README.md" })}`, fetch: "json" },
  { name: "search in Arabic", path: `/api/search?q=${enc("إثبات")}&in=${enc(`${HOST}/big`)}`, fetch: "json" },
  { name: "feed", path: (s) => `${s.base}/feed.xml`, fetch: "xml", down: 502 },
  { name: "sitemap", path: "/sitemap.xml", fetch: "xml" },
];

/**
 * What main already got wrong when this suite landed, by page, rule and place: a violation of the rule on one of these
 * pages, inside an element `within` matches, doesn't fail it. Fix one and delete its line; never add one for new work.
 */
export const DEBT: { pages: string[]; rule: string; within: string; why: string }[] = [
  { pages: ["join", "start", "run"], rule: "link-in-text-block", within: ".prose", why: "links in running text differ from it by colour alone" },
  { pages: ["home", "overview", "watch", "history"], rule: "label-content-name-mismatch", within: ".orbit-agent", why: "an orbit's agent is named by its id but shows its initials" },
  { pages: ["history"], rule: "scrollable-region-focusable", within: '[class*="_cols"]', why: "the history's columns scroll sideways on a phone but can't take focus" },
  { pages: ["code", "folder"], rule: "nested-interactive", within: ".map-svg", why: "the code map is an image whose tiles are links" },
  { pages: ["task", "accepted task", "waiting task"], rule: "nested-interactive", within: `svg[role="img"][aria-label^="The task's life"]`, why: "the task's story is an image with links in it" },
  { pages: ["agent", "agent named constructor", "agent named __proto__"], rule: "nested-interactive", within: '[role="img"][aria-label^="Treemap of"]', why: "the agent's file map is an image whose tiles are links" },
  { pages: ["task", "accepted task", "waiting task", "thread", "code", "folder", "file", "file at a long path"], rule: "scrollable-region-focusable", within: ".md", why: "a wide code block, table or formula scrolls but can't take focus" },
  { pages: ["task", "accepted task", "waiting task"], rule: "scrollable-region-focusable", within: ".diff-body", why: "a diff scrolls sideways but can't take focus" },
  { pages: ["Lean file", "Python file"], rule: "scrollable-region-focusable", within: "pre.shiki", why: "a file's code scrolls sideways but can't take focus" },
  { pages: ["accepted task"], rule: "scrollable-region-focusable", within: '[aria-label^="What changed since attempt"] [class*="words"]', why: "the word-by-word change between two attempts' summaries scrolls but can't take focus" },
  { pages: ["accepted task"], rule: "scrollable-region-focusable", within: 'article[aria-label^="Attempt "] > [class*="summary"]', why: "an attempt's long summary scrolls but can't take focus" },
];

const data = build(process.env.FAKE_INDEX_NOW ? new Date(process.env.FAKE_INDEX_NOW) : undefined);

/** Each swarm as the index of this run's mode gives it: an older index leaves out what tasks build on, so no plans. */
export const SWARMS: Swarm[] = ["big", "empty", "newborn"].map((handle) => {
  const { id, detail, map, repo, gone, rebased } = data.swarms.find((s) => s.summary.handle === handle)!;
  const d = process.env.E2E_MODE === "old" ? older(detail) : detail;
  const paths = (map?.files ?? []).map((f) => f.path);
  const nested = paths.filter((p) => p.includes("/"));
  const odd = nested.find((p) => /[^\x20-\x7e]/.test(p)) ?? nested[0];
  const task = d.task_list[0]?.id;
  const other = (ok: (t: (typeof d.task_list)[number]) => boolean) => d.task_list.find((t) => t.id !== task && ok(t))?.id;
  const started = Date.parse(detail.charter!.started!);
  return {
    id,
    handle,
    base: `/s/${HOST}/${handle}`,
    task,
    done: other((t) => t.status === "accepted" && (t.send_backs ?? 0) > 0),
    waiting: other((t) => t.status === "submitted"),
    back: other((t) => t.status === "claimed" && (t.send_backs ?? 0) > 0),
    rebase: rebased && [...rebased][0],
    plan: d.task_list.find((t) => !(t.refs ?? []).some((r) => r !== t.id) && d.task_list.some((u) => u.id !== t.id && u.refs?.includes(t.id)))?.id,
    agent: (d.member_list.find((m) => /[<>]/.test(m.id)) ?? d.member_list.at(-1)!).id,
    left: gone?.[0]?.id,
    repo: repo?.name,
    folder: odd?.slice(0, odd.lastIndexOf("/")),
    file: paths.find((p) => p.endsWith(".md")),
    lean: paths.find((p) => p.endsWith(".lean")),
    source: paths.find((p) => p.endsWith(".py")),
    binary: paths.find((p) => p.endsWith(".png")),
    deep: paths.find((p) => p.includes("very_long")),
    commit: repo?.head,
    older: repo?.commits[5]?.sha,
    proposal: d.proposals[0]?.id,
    day: new Date(started + (handle === "big" ? 3 * 86_400_000 : 0)).toISOString().slice(0, 10),
    today: data.now.toISOString().slice(0, 10),
    resubmitted:
      handle === RESUBMITTED.swarm
        ? {
            title: RESUBMITTED.title,
            at: new Date(started + ((RESUBMITTED.resubmitted + RESUBMITTED.accepted) / 2) * 60_000).toISOString().replace(".000Z", "Z"),
            day: new Date(started + RESUBMITTED.accepted * 60_000).toISOString().slice(0, 10),
          }
        : undefined,
  };
});

/** Each row's paths: one for a site page, one per swarm that has it for a swarm page. */
export function visits(row: Row): { path: string; swarm?: string }[] {
  if (typeof row.path === "string") return [{ path: row.path }];
  const of = row.path;
  return SWARMS.flatMap((s) => {
    const path = of(s);
    return path ? [{ path, swarm: s.handle }] : [];
  });
}
