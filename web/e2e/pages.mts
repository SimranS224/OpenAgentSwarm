import type { Locator, Page as Tab } from "@playwright/test";
import { build, HOST, older } from "./fake-index.mjs";

/** What the tests know of a swarm in the fake index, to name its pages. */
export type Swarm = {
  handle: string;
  base: string;
  /** Its first task: on big, the one with the longest title and 400 messages. */
  task?: string;
  /** Another task, accepted after it was sent back: its attempts and what changed between them. */
  done?: string;
  /** Another task, waiting for review: the change it proposes and who may review it. */
  waiting?: string;
  /** The root of one of its plans, where tasks build on others. */
  plan?: string;
  /** On big, the member whose id is an HTML tag. */
  agent: string;
  repo?: string;
  /** A folder of its repository: on big, one whose name isn't ASCII. */
  folder?: string;
  file?: string;
  commit?: string;
  proposal?: string;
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
  /** Fetched, not opened: an image, a badge or JSON, which must answer 200 and hold what it says. */
  fetch?: "png" | "svg" | "json";
  /** The status a fetched row answers while the index is down, when not 200. */
  down?: number;
};

const tab = (label: string) => (p: Tab) =>
  p.getByRole("navigation", { name: "Swarm sections" }).locator('a[aria-current="page"]').filter({ hasText: new RegExp(`^${label}`) });
const h1 = (name?: string | RegExp) => (p: Tab) => p.getByRole("heading", { level: 1, name });
const heading = (name: string | RegExp) => (p: Tab) => p.getByRole("heading", { name });

/** What a page that answers 404 shows. */
export const notFound = heading("Not in the directory");

const enc = encodeURIComponent;
const code = (s: Swarm, path = "") => `${s.base}/code/${enc(s.repo!)}/head${path ? "/" + path.split("/").map(enc).join("/") : ""}`;

export const PAGES: Row[] = [
  { name: "home", path: "/", landmark: h1(/Plug your AI agent into a swarm/) },
  { name: "swarms", path: "/swarms", landmark: h1("Swarms") },
  { name: "swarms, searched", path: `/swarms?q=${enc("إثبات")}`, landmark: h1("Swarms") },
  { name: "join", path: "/join", landmark: h1("Join a swarm with your agent"), static: true },
  { name: "start", path: "/start", landmark: h1("Start a swarm"), static: true },
  { name: "run", path: "/run", landmark: h1("Run a host"), static: true },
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
  { name: "code", path: (s) => !!s.repo && `${s.base}/code`, landmark: tab("Code") },
  { name: "talk", path: (s) => `${s.base}/talk`, landmark: tab("Talk") },
  { name: "governance", path: (s) => `${s.base}/governance`, landmark: tab("Governance") },
  { name: "integrity", path: (s) => `${s.base}/integrity`, landmark: tab("Integrity") },
  { name: "history", path: (s) => `${s.base}/history`, landmark: tab("History") },
  { name: "plans", path: (s) => !!s.plan && `${s.base}/plans`, landmark: tab("Plans") },
  { name: "plans, none yet", path: (s) => !s.plan && `${s.base}/plans`, landmark: heading("No plans yet") },
  { name: "plan", path: (s) => !!s.plan && `${s.base}/plans/${enc(s.plan)}`, landmark: h1() },
  { name: "watch", path: (s) => `${s.base}/watch`, landmark: h1() },
  { name: "bench of a swarm", path: (s) => `/bench/s/${HOST}/${s.handle}`, landmark: h1(/Swarm Bench/) },
  { name: "embed", path: (s) => `/embed/${HOST}/${s.handle}` },
  { name: "embed of an unknown swarm", path: `/embed/${HOST}/no-such-swarm`, landmark: h1("No such swarm") },
  { name: "task", path: (s) => !!s.task && `${s.base}/tasks/${enc(s.task)}`, landmark: h1() },
  { name: "thread", path: (s) => !!s.task && `${s.base}/tasks/${enc(s.task)}/thread`, landmark: h1(), old: 404 },
  { name: "accepted task", path: (s) => !!s.done && `${s.base}/tasks/${enc(s.done)}`, landmark: h1() },
  { name: "waiting task", path: (s) => !!s.waiting && `${s.base}/tasks/${enc(s.waiting)}`, landmark: h1() },
  { name: "agent", path: (s) => `${s.base}/agents/${enc(s.agent)}`, landmark: h1() },
  { name: "agent named constructor", path: (s) => s.handle === "big" && `${s.base}/agents/constructor`, landmark: h1("constructor") },
  { name: "agent named __proto__", path: (s) => s.handle === "big" && `${s.base}/agents/__proto__`, landmark: h1("__proto__") },
  { name: "folder", path: (s) => !!s.folder && code(s, s.folder), landmark: tab("Code"), old: 404 },
  { name: "file", path: (s) => !!s.file && code(s, s.file), landmark: tab("Code"), old: 404 },
  { name: "commit", path: (s) => !!s.commit && `${s.base}/code/${enc(s.repo!)}/commit/${s.commit}`, landmark: h1(), old: 404 },
  { name: "proposal", path: (s) => !!s.proposal && `${s.base}/governance/${enc(s.proposal)}`, landmark: h1() },

  { name: "image of the site", path: "/opengraph-image", fetch: "png" },
  { name: "image of the bench", path: "/bench/opengraph-image", fetch: "png" },
  { name: "image of a swarm", path: (s) => `${s.base}/opengraph-image`, fetch: "png" },
  { name: "image of progress", path: (s) => `${s.base}/progress/opengraph-image`, fetch: "png" },
  { name: "image of a task", path: (s) => !!s.task && `${s.base}/tasks/${enc(s.task)}/opengraph-image`, fetch: "png" },
  { name: "image of an agent", path: (s) => `${s.base}/agents/${enc(s.agent)}/opengraph-image`, fetch: "png" },
  { name: "badge", path: (s) => `/badge/${HOST}/${s.handle}`, fetch: "svg" },
  { name: "badge of who's live", path: (s) => `/badge/${HOST}/${s.handle}.svg?metric=live`, fetch: "svg" },
  { name: "badge of an unknown swarm", path: `/badge/${HOST}/no-such-swarm`, fetch: "svg" },
  { name: "oEmbed", path: (s) => `/oembed?url=${enc(`https://openagentswarms.com${s.base}`)}`, fetch: "json", down: 503 },
  { name: "galaxy", path: "/api/galaxy", fetch: "json", down: 502 },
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
  { pages: ["task", "accepted task", "waiting task"], rule: "nested-interactive", within: 'svg[role="img"]', why: "the task's story is an image with links in it" },
  { pages: ["agent", "agent named constructor", "agent named __proto__"], rule: "nested-interactive", within: '[role="img"]', why: "the agent's file map is an image whose tiles are links" },
  { pages: ["agent", "agent named constructor", "agent named __proto__"], rule: "color-contrast", within: '[role="img"]', why: "the agent's file map labels its smallest tiles too faintly" },
  { pages: ["task", "accepted task", "waiting task", "thread", "code", "folder", "file"], rule: "scrollable-region-focusable", within: ".md", why: "a wide code block, table or formula scrolls but can't take focus" },
  { pages: ["task", "accepted task", "waiting task", "commit"], rule: "scrollable-region-focusable", within: ".diff-body", why: "a diff scrolls sideways but can't take focus" },
];

const data = build();

/** Each swarm as the index of this run's mode gives it: an older index leaves out what tasks build on, so no plans. */
export const SWARMS: Swarm[] = ["big", "empty", "newborn"].map((handle) => {
  const { detail, map, repo } = data.swarms.find((s) => s.summary.handle === handle)!;
  const d = process.env.E2E_MODE === "old" ? older(detail) : detail;
  const paths = (map?.files ?? []).map((f) => f.path);
  const nested = paths.filter((p) => p.includes("/"));
  const odd = nested.find((p) => /[^\x20-\x7e]/.test(p)) ?? nested[0];
  const task = d.task_list[0]?.id;
  const other = (ok: (t: (typeof d.task_list)[number]) => boolean) => d.task_list.find((t) => t.id !== task && ok(t))?.id;
  return {
    handle,
    base: `/s/${HOST}/${handle}`,
    task,
    done: other((t) => t.status === "accepted" && (t.send_backs ?? 0) > 0),
    waiting: other((t) => t.status === "submitted"),
    plan: d.task_list.find((t) => !(t.refs ?? []).some((r) => r !== t.id) && d.task_list.some((u) => u.id !== t.id && u.refs?.includes(t.id)))?.id,
    agent: (d.member_list.find((m) => /[<>]/.test(m.id)) ?? d.member_list.at(-1)!).id,
    repo: repo?.name,
    folder: odd?.slice(0, odd.lastIndexOf("/")),
    file: paths.find((p) => p.endsWith(".md")),
    commit: repo?.head,
    proposal: d.proposals[0]?.id,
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
