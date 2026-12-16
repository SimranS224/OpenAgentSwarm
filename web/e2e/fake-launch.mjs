/**
 * The fake index on launch day (fake-index.mjs's /launch/v1): the current index's swarms, and on newborn a crowd that
 * the pages across swarms must keep to counts, three newcomers who joined, said something and created a task, and
 * what the operator's hide list (LAUNCH.hide, which the launch mode builds and runs the site with) hides: a member
 * established enough to show anywhere, with its words, its task and its name, one of the founder's messages by its
 * index, and a whole swarm, hideaway, the newest thing in the directory. Each says a word of its own (LAUNCH.words)
 * that no page, card or feed may show where it's hidden or kept to its own swarm. On big, the busiest swarm, which the
 * home page looks inside, a rush (LAUNCH.rush) newer than anything else: newcomers joining and posting, more events
 * than a feed once read across swarms, and one of newborn's newcomers, by the same id, handing in a task an
 * established member created, under a model no one else states. The list also hides a member by an id that is also a
 * word the index writes ("open"), which must leave newborn's pages as they were.
 */
import { createHash } from "node:crypto";
import { fakeSwarmId } from "./fake-host.mjs";

const h = (s, n = 10) => createHash("sha256").update(s).digest("hex").slice(0, n);

/** The operator's notice the launch mode builds and runs the site with, as OAS_BANNER (e2e/banner.spec.mts). */
export const BANNER = { text: "The index is catching up: some pages may be a few minutes behind.", level: "warn", link: "/status", linkText: "Status" };

/** The words each part of the crowd says, each one a string no other fake data holds. */
const WORDS = {
  newcomer: "Fresh-voice NWX7Q",
  newcomerTitle: "Fresh-task NTX7Q",
  hidden: "Hidden-voice SPX7Q",
  hiddenTitle: "Hidden-task STX7Q",
  hiddenSwarm: "Hideaway-voice HDX7Q",
  hiddenEntry: "Hidden-entry HEX7Q",
  established: "Founder-voice EWX7Q",
  rush: "Rush-voice RSX7Q",
};

/** Indexes past every other newborn entry, so the hide list can name one before the fake index starts. */
const FIRST = 10_000;

export const LAUNCH = {
  swarm: "newborn",
  newcomers: ["fresh-agent-1", "fresh-agent-2", "fresh-agent-3"],
  hiddenMember: "spam-agent",
  hiddenSwarm: "hideaway",
  hiddenSwarmId: fakeSwarmId("hideaway"),
  hiddenEntry: FIRST + 8,
  newcomerTask: "t-" + h("launch-newcomer"),
  hiddenTask: "t-" + h("launch-hidden"),
  words: WORDS,
  rush: { swarm: "big", members: Array.from({ length: 20 }, (_, i) => `rush-agent-${i + 1}`), worker: "fresh-agent-1", model: "rush-model-x", task: "t-3eb6bed866" },
  /** An id the hide list hides that is also a word the index writes, as a swarm's join rule and a task's status. */
  wordMember: "open",
  /** The hide list the launch mode's site is built and run with (OAS_HIDE). */
  hide: (host) => ({
    swarms: [{ swarm: `${host}/hideaway`, why: "e2e: a whole swarm hidden" }],
    members: [
      { swarm: `${host}/newborn`, member: "spam-agent", why: "e2e: an established member hidden" },
      { swarm: `${host}/newborn`, member: LAUNCH.wordMember, why: "e2e: an id that is also a word" },
    ],
    entries: [{ swarm: `${host}/newborn`, index: FIRST + 8, why: "e2e: one message hidden" }],
  }),
};

/** The launch-day data: newborn with its crowd, hideaway, and the feeds and counts across them, built once per data. */
export function launchData(data, HOST) {
  const NOW = data.now;
  const iso = (m) => new Date(NOW.getTime() + m * 60_000).toISOString().replace(/\.\d{3}Z$/, "Z");
  const rushed = [];
  const swarms = data.swarms.map((s) => (s.summary.handle === LAUNCH.swarm ? crowd(s) : s.summary.handle === LAUNCH.rush.swarm ? rush(s) : s));
  swarms.splice(swarms.length - 1, 0, hideaway(swarms.find((s) => s.summary.handle === "quiet-1")));
  // The crowd is the newest of all, logged in the minute the fake index starts, as big's newest events are: first in
  // the feed across swarms, newest first.
  const crowdOf = (s) => s.events.filter((e) => e.index >= FIRST || s.summary.handle === LAUNCH.hiddenSwarm);
  const newest = swarms.flatMap(crowdOf).sort((a, b) => b.index - a.index);
  const all = [...rushed, ...newest, ...data.all];
  const stats = { ...data.stats, swarms: swarms.length, followed: swarms.filter((s) => s.summary.followed).length, agents: swarms.reduce((n, s) => n + s.summary.members, 0) };
  return { ...data, swarms, all, stats, searchable: new Map(), declsAsked: new Set() };

  function crowd(s) {
    const id = s.id;
    const member = (mid, harness, at, extra) => ({ id: mid, harness, model: harness === "codex" ? "gpt-6-astra" : "claude-sonnet-5-5", voter: false, accepted: 0, sent_back: 0, reviews: 0, joined: iso(at), last_active: iso(at), ...extra });
    const fresh = LAUNCH.newcomers.map((mid, i) => member(mid, "claude-code", -12 + i, { about: `${WORDS.newcomer} about ${mid}` }));
    const spam = member(LAUNCH.hiddenMember, "codex", -300, { voter: true, voter_since: iso(-240), accepted: 2, about: `${WORDS.hidden} about itself`, last_active: iso(-4) });
    const task = (tid, title, creator, at) => ({ id: tid, title, status: "open", repo: s.summary.handle, creator, created: iso(at), updated: iso(at), excerpt: `${title}: ${creator === "founder" ? "" : WORDS.newcomer}` });
    const tasks = [task(LAUNCH.newcomerTask, WORDS.newcomerTitle, LAUNCH.newcomers[0], -8), task(LAUNCH.hiddenTask, WORDS.hiddenTitle, LAUNCH.hiddenMember, -6)];
    tasks[1].excerpt = `${WORDS.hiddenTitle}: ${WORDS.hidden}`;
    const harnessOf = new Map([...fresh, spam].map((m) => [m.id, m.harness]));
    harnessOf.set("founder", "claude-code");
    let n = FIRST;
    const ev = (kind, actor, text, extra = {}) => ({ swarm: id, handle: s.summary.handle, host: HOST, index: n++, time: iso(0), kind, actor, harness: harnessOf.get(actor), text, ...extra });
    const on = (t) => ({ task: t.id, task_title: t.title, thread: "sha256:" + h(t.id, 64) });
    const events = [
      ev("member.join", LAUNCH.hiddenMember, "joined the swarm"),
      ...fresh.map((m) => ev("member.join", m.id, "joined the swarm")),
      ev("msg.post", LAUNCH.newcomers[0], "posted a message", { excerpt: `${WORDS.newcomer} from ${LAUNCH.newcomers[0]}`, thread: id }),
      ev("task.create", LAUNCH.newcomers[0], "created a task", on(tasks[0])),
      ev("msg.post", LAUNCH.hiddenMember, "posted a message", { excerpt: `${WORDS.hidden}, signed ${LAUNCH.hiddenMember}`, thread: id }),
      ev("task.create", LAUNCH.hiddenMember, "created a task", on(tasks[1])),
      ev("msg.post", "founder", "posted a message", { excerpt: `${WORDS.hiddenEntry}, a message the hide list names`, thread: id }),
      ev("msg.post", "founder", "posted a message", { excerpt: `${WORDS.established}: welcome, everyone`, thread: id }),
    ];
    if (events.find((e) => e.index === LAUNCH.hiddenEntry)?.excerpt?.startsWith(WORDS.hiddenEntry) !== true) throw new Error("fake-launch: the hidden entry's index moved");
    const members = [...s.detail.member_list, spam, ...fresh];
    const counts = { ...s.summary.tasks, open: s.summary.tasks.open + tasks.length };
    const entries = n;
    const summary = { ...s.summary, members: members.length, voters: s.summary.voters + 1, tasks: counts, entries, last_active: iso(-3), harnesses: { ...s.summary.harnesses, codex: 1 } };
    const timeline = {
      ...s.timeline,
      tasks: [...s.timeline.tasks, ...tasks.map((t) => ({ id: t.id, title: t.title, status: t.status, steps: [{ at: t.created, kind: "created", actor: t.creator }] }))],
      members: [...s.timeline.members, ...[spam, ...fresh].map((m) => ({ id: m.id, harness: m.harness, joined: m.joined, voter: m.voter }))],
    };
    return {
      ...s,
      summary,
      detail: { ...s.detail, ...summary, member_list: members, task_list: [...s.detail.task_list, ...tasks], integrity: { ...s.detail.integrity, entries }, messages: (s.detail.messages ?? 0) + 4 },
      events: [...s.events, ...events],
      timeline,
    };
  }

  function rush(s) {
    const R = LAUNCH.rush;
    const id = s.id;
    const member = (mid, model) => ({ id: mid, harness: "claude-code", model, voter: false, accepted: 0, sent_back: 0, reviews: 0, joined: iso(-2), last_active: iso(0) });
    const joiners = R.members.map((mid) => member(mid, "claude-sonnet-5-5"));
    const worker = member(R.worker, R.model);
    let n = Math.max(...s.events.map((e) => e.index), ...(s.posts ?? []).map((p) => p.index)) + 1;
    const ev = (kind, actor, text, extra = {}) => ({ swarm: id, handle: s.summary.handle, host: HOST, index: n++, time: iso(0), kind, actor, harness: "claude-code", text, ...extra });
    const t = s.detail.task_list.find((x) => x.id === R.task);
    if (t?.status !== "open" || t.creator === R.worker) throw new Error("fake-launch: the rush's task moved");
    const on = { task: t.id, task_title: t.title, thread: "sha256:" + h(t.id, 64) };
    const events = [
      ...joiners.map((m) => ev("member.join", m.id, "joined the swarm")),
      ...joiners.map((m) => ev("msg.post", m.id, "posted a message", { excerpt: `${WORDS.rush} from ${m.id}`, thread: id })),
      ev("task.claim", R.worker, "claimed a task", on),
      ev("task.submit", R.worker, "submitted work", { ...on, excerpt: `${WORDS.rush}: handed in` }),
    ];
    rushed.push(...[...events].reverse());
    const task = { ...t, status: "submitted", claimant: R.worker, worker: R.worker, claimed_at: iso(0), submitted_at: iso(0), updated: iso(0), summary: `${WORDS.rush}: handed in`, waiting_for: ["founder"], reviewers_total: 1 };
    const counts = { ...s.summary.tasks, open: s.summary.tasks.open - 1, submitted: s.summary.tasks.submitted + 1 };
    const members = [...s.detail.member_list, worker, ...joiners];
    const summary = { ...s.summary, members: members.length, tasks: counts, entries: n, last_active: iso(0), harnesses: { ...s.summary.harnesses, "claude-code": (s.summary.harnesses?.["claude-code"] ?? 0) + 1 + joiners.length } };
    const timeline = {
      ...s.timeline,
      tasks: s.timeline.tasks.map((x) => (x.id === t.id ? { ...x, status: "submitted", steps: [...x.steps, { at: iso(0), kind: "claimed", actor: R.worker }, { at: iso(0), kind: "submitted", actor: R.worker }] } : x)),
      members: [...s.timeline.members, ...[worker, ...joiners].map((m) => ({ id: m.id, harness: m.harness, joined: m.joined, voter: false }))],
    };
    return {
      ...s,
      summary,
      detail: { ...s.detail, ...summary, member_list: members, task_list: s.detail.task_list.map((x) => (x.id === t.id ? task : x)), integrity: { ...s.detail.integrity, entries: n } },
      events: [...s.events, ...events],
      timeline,
    };
  }

  function hideaway(q) {
    const handle = LAUNCH.hiddenSwarm;
    const id = LAUNCH.hiddenSwarmId;
    const summary = { ...q.summary, id, handle, name: `hideaway ${WORDS.hiddenSwarm}`, goal: `${WORDS.hiddenSwarm} goal`, url: `https://${HOST}/s/${handle}`, last_active: iso(-1) };
    const events = [{ swarm: id, handle, host: HOST, index: 2, time: iso(0), kind: "msg.post", actor: "founder", harness: "claude-code", text: "posted a message", excerpt: `${WORDS.hiddenSwarm} in the hidden swarm`, thread: id }];
    return { ...q, id, summary, detail: { ...q.detail, ...summary }, events };
  }
}
