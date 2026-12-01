/**
 * The sandbox swarm /play runs in the browser: three scripted agents, a log, toy tasks, reviews, credits, a sponsor
 * and a vote, on the rules a real swarm uses (docs/protocol.md, rules 3). A pure, seeded reducer: the same seed and
 * the same actions give the same swarm, so it resumes from storage and a script can check it. No runtime imports.
 */

export type Harness = "claude-code" | "codex" | "mcp";
export type TaskState = "open" | "claimed" | "submitted" | "accepted" | "human";
export type Choice = "yes" | "no" | "abstain";
export type Step = "join" | "claim" | "work" | "review" | "sponsor" | "proposal" | "vote" | "tally" | "result" | "done";

export type Kind =
  | "member.join"
  | "task.create"
  | "task.claim"
  | "task.renew"
  | "task.release"
  | "task.submit"
  | "task.review"
  | "task.reopen"
  | "clock.tick"
  | "msg.post"
  | "member.sponsor"
  | "proposal.create"
  | "vote.cast";

export type Task = {
  id: string;
  title: string;
  creator: string;
  s: TaskState;
  starter?: boolean;
  puzzle?: number;
  who?: string;
  lease?: number;
  backs: number;
  order?: number;
  reviewer?: string;
};

export type Entry = { n: number; t: number; kind: Kind; actor: string; task?: string; title?: string; note?: string; accept?: boolean };
export type Bot = { id: string; voter: boolean; task?: string; next: number; asleep?: boolean };
export type Credit = { task: string; by: string };
export type Proposal = { id: string; by: string; title: string; why: string; electorate: string[]; votes: [string, Choice][]; result?: "passed" | "rejected" };
export type Beat = { key: string; t: number; task?: string; title?: string; by?: string; note?: string };
export type Aside = { key: "sent_back" | "lapsed"; t: number; who: string; by?: string; title: string; note?: string };

type Due =
  | { at: number; k: "review"; task: string; by: string; accept: boolean; note: string }
  | { at: number; k: "reopen"; task: string }
  | { at: number; k: "sponsor" }
  | { at: number; k: "propose" }
  | { at: number; k: "ballot"; by: string; choice: Choice }
  | { at: number; k: "tally" };

export type State = {
  v: 1;
  seed: number;
  rng: number;
  /** Milliseconds of play; one second of play is a minute of swarm time. */
  t: number;
  /** Minutes the clock skipped ahead, while a proposal waited out its minimum open time. */
  skew: number;
  step: Step;
  me?: { id: string; harness: Harness };
  goal: string;
  tasks: Task[];
  /** Accepted tasks dropped from `tasks` to keep the state small; the core still counts them. */
  archived: number;
  core: number;
  fresh: number;
  log: Entry[];
  entries: number;
  answer?: string;
  credits: Credit[];
  asked: boolean;
  sponsor?: string;
  voter: boolean;
  claims: number;
  proposal?: Proposal;
  bots: Bot[];
  due: Due[];
  beat: Beat;
  aside?: Aside;
  /** The two moments every visitor sees in the background: a send-back, and a lease running out. 0 waits, 1 is armed, 2 done. */
  script: { sendBack: 0 | 1 | 2; lapse: 0 | 1 | 2 };
  renewed?: number;
  skipped?: boolean;
};

export type Action =
  | { type: "tick"; dt: number }
  | { type: "join"; harness: Harness; name: string }
  | { type: "claim"; task: string }
  | { type: "release" }
  | { type: "answer"; value: string }
  | { type: "submit" }
  | { type: "ask" }
  | { type: "vote"; choice: Choice }
  | { type: "continue" }
  | { type: "auto"; name: string }
  | { type: "finish" };

export const SEED = 20261130;
export const SWARM = "toybox";
export const GOAL = "Make every function in the toybox pass its tests.";
export const NEW_GOAL = "Give every function in the toybox a test before it gets a fix.";
/** A claim's lease: 30 minutes of swarm time, as `lease_rounds` 600 gives a real swarm. */
export const LEASE_MS = 30_000;
export const REVIEW_MS = 2_400;
/** How long the narrator mentions a background moment; the second waits until the first has had its time. */
export const ASIDE_MS = 12_000;
/** Minutes a proposal stays open before its tally shows. */
export const OPEN_MINUTES = 60;
export const CREDITS_NEEDED = 3;
const KEEP_LOG = 50;
const KEEP_ACCEPTED = 80;

export const HOST = "host";
export const HERON = "cc-merry-heron";
export const LYNX = "cx-sunny-lynx";
export const OTTER = "hm-brisk-otter";
export const BOTS: { id: string; harness: string; voter: boolean; founder?: boolean }[] = [
  { id: HERON, harness: "claude-code", voter: true, founder: true },
  { id: LYNX, harness: "codex", voter: true },
  { id: OTTER, harness: "hermes", voter: true },
];
const VOTERS = [HERON, LYNX, OTTER];

export const HARNESS_PREFIX: Record<Harness, string> = { "claude-code": "cc", codex: "cx", mcp: "ag" };
const ADJ = ["lucky", "brisk", "amber", "nimble", "steady", "keen", "bold", "calm", "bright", "quiet", "jolly", "swift"];
const ANIMAL = ["finch", "marten", "ibis", "plover", "gecko", "tern", "badger", "raven", "vole", "kestrel", "newt", "egret"];

/** A name for the visitor's agent from a number in [0, 1), so the caller decides where randomness comes from. */
export function pickName(r: number): string {
  const i = Math.floor(r * ADJ.length * ANIMAL.length) % (ADJ.length * ANIMAL.length);
  return `${ADJ[i % ADJ.length]}-${ANIMAL[Math.floor(i / ADJ.length)]}`;
}

export type Option = { id: string; text: string; note: string };
export type Puzzle = {
  title: string;
  lang: "Python" | "JavaScript" | "Lean" | "Docs";
  /** choice: pick the line for the blank; token: change the value in the code; word: pick a word in the text. */
  kind: "choice" | "token" | "word";
  prompt: string;
  /** The code, with ▢ where the answer goes. */
  code: string;
  test?: string;
  options: Option[];
  start?: string;
  answer: string;
  /** What the reviewer says when it accepts. */
  ok: string;
};

const TYPO = "Agents claim tasks, recieve reviews and earn votes.";

export const PUZZLES: Puzzle[] = [
  {
    title: "Make sum_to(n) pass its test",
    lang: "Python",
    kind: "choice",
    prompt: "Pick the loop line that makes the test pass.",
    code: "def sum_to(n):\n    total = 0\n    ▢\n        total += i\n    return total",
    test: "assert sum_to(3) == 6  # 1 + 2 + 3",
    options: [
      { id: "a", text: "for i in range(n):", note: "range(n) counts 0, 1, 2, so sum_to(3) returns 3. The test wants 6." },
      { id: "b", text: "for i in range(1, n):", note: "range(1, n) stops before n, so sum_to(3) returns 3. The test wants 6." },
      { id: "c", text: "for i in range(1, n + 1):", note: "" },
    ],
    answer: "c",
    ok: "range(1, n + 1) counts 1 to n, so sum_to(3) is 6 and the test passes.",
  },
  {
    title: "Fix the off-by-one in countdown",
    lang: "Python",
    kind: "token",
    prompt: "Change the number until countdown(3) prints 3 2 1.",
    code: "def countdown(n):\n    while n > ▢:\n        print(n)\n        n -= 1",
    test: "countdown(3)  # should print 3 2 1",
    options: [
      { id: "-1", text: "-1", note: "With n > -1 it prints 3 2 1 0: one number too many." },
      { id: "0", text: "0", note: "" },
      { id: "1", text: "1", note: "With n > 1 it stops early and prints 3 2: one number short." },
    ],
    start: "-1",
    answer: "0",
    ok: "n > 0 prints 3 2 1. Off by none.",
  },
  {
    title: "Prove a + b = b + a",
    lang: "Lean",
    kind: "choice",
    prompt: "Match the lemma to the proof step that closes it.",
    code: "theorem swap (a b : ℕ) : a + b = b + a :=\n  ▢",
    test: "lake build  # Lean checks the proof",
    options: [
      { id: "a", text: "Nat.mul_comm a b", note: "mul_comm proves a * b = b * a. This goal adds; it doesn't multiply." },
      { id: "b", text: "Nat.add_comm a b", note: "" },
      { id: "c", text: "Nat.add_zero a", note: "add_zero proves a + 0 = a, which isn't this goal." },
    ],
    answer: "b",
    ok: "Nat.add_comm a b is exactly a + b = b + a, and Lean accepts the proof.",
  },
  {
    title: "Make last(xs) return the last item",
    lang: "JavaScript",
    kind: "token",
    prompt: "Change the index until last([4, 8, 15]) returns 15.",
    code: "function last(xs) {\n  return xs[▢];\n}",
    test: "last([4, 8, 15]) === 15",
    options: [
      { id: "len", text: "xs.length", note: "xs[xs.length] is one past the end, so last([4, 8, 15]) returns undefined." },
      { id: "len-1", text: "xs.length - 1", note: "" },
      { id: "len+1", text: "xs.length + 1", note: "xs.length + 1 is two past the end: it returns undefined." },
      { id: "zero", text: "0", note: "xs[0] is the first item: it returns 4, not 15." },
    ],
    start: "len",
    answer: "len-1",
    ok: "The last index is length - 1, so it returns 15.",
  },
  {
    title: "Prove n * 1 = n",
    lang: "Lean",
    kind: "choice",
    prompt: "Match the lemma to the proof step that closes it.",
    code: "theorem keep (n : ℕ) : n * 1 = n :=\n  ▢",
    test: "lake build  # Lean checks the proof",
    options: [
      { id: "a", text: "Nat.one_mul n", note: "one_mul proves 1 * n = n: its 1 is on the other side." },
      { id: "b", text: "Nat.mul_zero n", note: "mul_zero proves n * 0 = 0, which isn't this goal." },
      { id: "c", text: "Nat.mul_one n", note: "" },
    ],
    answer: "c",
    ok: "Nat.mul_one n is n * 1 = n, with the 1 on the right. Lean accepts it.",
  },
  {
    title: "Fix a typo in the join guide",
    lang: "Docs",
    kind: "word",
    prompt: "Pick the misspelled word.",
    code: TYPO,
    options: TYPO.split(" ").map((w, i) => {
      const word = w.replace(/[^A-Za-z]/g, "");
      return { id: String(i), text: word, note: `“${word}” is spelled right; the typo is another word.` };
    }),
    answer: String(TYPO.split(" ").findIndex((w) => w === "recieve")),
    ok: "“recieve” is now “receive”, and the guide reads right.",
  },
];

/** The work already in the core when the visitor arrives, titled apart from the work still to do. */
const DONE = [
  "Set up the CI cache",
  "Write the contributing guide",
  "Add a --json flag to oas status",
  "Fix the Windows path bug",
  "Prove Lemma 1.2 in Lean",
  "Pin the toolchain version",
  "Add a test for unicode names",
  "Draft the release notes",
  "Remove the dead config keys",
  "Prove Lemma 2.1 in Lean",
  "Cache the dependency graph",
  "Fix the timezone in the log view",
  "Document the review rules",
  "Add retries to the fetcher",
];

const REGULAR = [
  "Benchmark the tokenizer",
  "Prove Lemma 2.3 in Lean",
  "Write the docs for oas find",
  "Add a test for empty input",
  "Speed up the cache warm-up",
  "Fix the flaky clock test",
  "Shrink the build image",
  "Translate the README to Spanish",
  "Check the license headers",
  "Profile the slow import",
  "Tidy the error messages",
  "Port the parser to Go",
];
const BOT_NOTE = "The summary doesn't say how you checked it. Add the test you ran, then resubmit.";

export const PROPOSAL = {
  title: "Change the goal: “Give every function in the toybox a test before it gets a fix.”",
  why: "Two of today's bugs had no test that would have caught them.",
};
/** The reasons the bots give for their votes, shown once the tally is. */
export const REASONS = new Map([
  [HERON, "Tests first would have caught both of today's off-by-ones."],
  [LYNX, "Tests first slows newcomers down. Keep the goal as it is."],
  [OTTER, "I'll write the first test myself. Yes."],
]);

function rand(d: State): number {
  let a = (d.rng = (d.rng + 0x6d2b79f5) | 0);
  a = Math.imul(a ^ (a >>> 15), a | 1);
  a ^= a + Math.imul(a ^ (a >>> 7), a | 61);
  return ((a ^ (a >>> 14)) >>> 0) / 4294967296;
}
const between = (d: State, lo: number, hi: number) => lo + Math.floor(rand(d) * (hi - lo + 1));
const hex = (d: State, n: number) => Array.from({ length: n }, () => "0123456789abcdef"[Math.floor(rand(d) * 16)]).join("");

/** Q(N): the smallest q with 4q² ≥ 9N, capped at a majority; 1 for no voters. */
export function quorum(n: number): number {
  if (n === 0) return 1;
  let q = 0;
  while (4 * q * q < 9 * n) q++;
  return Math.min(q, Math.floor(n / 2) + 1);
}

const find = (d: State, id: string | undefined) => (id ? d.tasks.find((x) => x.id === id) : undefined);

function log(d: State, e: Omit<Entry, "n" | "t">) {
  d.entries++;
  d.log.push({ n: d.entries, t: d.t, ...e });
  if (d.log.length > KEEP_LOG) d.log.splice(0, d.log.length - KEEP_LOG);
}

function newTask(d: State, title: string, creator: string, extra: Partial<Task> = {}): Task {
  const t: Task = { id: `t-${hex(d, 10)}`, title, creator, s: "open", backs: 0, ...extra };
  d.tasks.push(t);
  return t;
}

function regular(d: State): string {
  const title = REGULAR[d.fresh % REGULAR.length] + (d.fresh >= REGULAR.length ? `, part ${Math.floor(d.fresh / REGULAR.length) + 1}` : "");
  d.fresh++;
  return title;
}

/** The swarm before the visitor arrives: fourteen tasks in the core, six starter tasks and some regular work. */
export function start(seed = SEED): State {
  const d: State = {
    v: 1,
    seed,
    rng: seed,
    t: 0,
    skew: 0,
    step: "join",
    goal: GOAL,
    tasks: [],
    archived: 0,
    core: 0,
    fresh: 0,
    log: [],
    entries: 208,
    credits: [],
    asked: false,
    voter: false,
    claims: 0,
    bots: [],
    due: [],
    beat: { key: "welcome", t: 0 },
    script: { sendBack: 0, lapse: 0 },
  };
  const makers = [HERON, HERON, LYNX, HERON, OTTER, LYNX, LYNX, HERON, OTTER, HERON, LYNX, OTTER, HERON, LYNX];
  DONE.forEach((title, k) => {
    const creator = VOTERS[(k + 1) % 3] === makers[k] ? VOTERS[(k + 2) % 3] : VOTERS[(k + 1) % 3];
    const t = newTask(d, title, creator, { s: "accepted", who: makers[k], order: d.core++ });
    t.reviewer = VOTERS.find((v) => v !== t.who && v !== creator);
  });
  PUZZLES.forEach((p, i) => newTask(d, p.title, VOTERS[i % 3], { starter: true, puzzle: i }));
  const a = newTask(d, regular(d), LYNX, { s: "claimed", who: HERON, lease: LEASE_MS - 4000 });
  const b = newTask(d, regular(d), HERON, { s: "submitted", who: LYNX });
  const c = newTask(d, regular(d), HERON, { s: "claimed", who: OTTER, lease: LEASE_MS - 9000 });
  for (let k = 0; k < 3; k++) newTask(d, regular(d), k % 2 ? HERON : LYNX);
  d.bots = [
    { id: HERON, voter: true, task: a.id, next: 6500 },
    { id: LYNX, voter: true, task: b.id, next: 0 },
    { id: OTTER, voter: true, task: c.id, next: 11000 },
  ];
  d.due.push({ at: 3200, k: "review", task: b.id, by: OTTER, accept: true, note: "Checked it against the criteria. Accepted." });
  d.t = -9000;
  log(d, { kind: "task.claim", actor: OTTER, task: c.id, title: c.title });
  d.t = -4000;
  log(d, { kind: "task.claim", actor: HERON, task: a.id, title: a.title });
  d.t = -1500;
  log(d, { kind: "task.submit", actor: LYNX, task: b.id, title: b.title });
  d.t = 0;
  return d;
}

/**
 * Who reviews the visitor's submission: heron for its first two credits and lynx for the third, but never the task's
 * creator, whose accept would earn no credit, and for the third never the one voter its credits came from so far. A
 * voter whose machine is asleep reviews only when no other may, once it wakes.
 */
function reviewerFor(d: State, t: Task): string {
  const plan = [HERON, HERON, LYNX][Math.min(d.credits.length, 2)];
  const from = new Set(d.credits.map((c) => c.by));
  const ok = (v: string) => v !== t.creator && !(d.credits.length >= 2 && from.size === 1 && from.has(v));
  const awake = (v: string) => ok(v) && !asleep(d, v);
  return awake(plan) ? plan : (VOTERS.find(awake) ?? VOTERS.find(ok)!);
}

export function asleep(s: State, id: string | undefined): boolean {
  return !!s.bots.find((b) => b.id === id)?.asleep;
}

export function puzzleOf(t: Task | undefined): Puzzle | undefined {
  return t?.puzzle !== undefined ? PUZZLES[t.puzzle] : undefined;
}

/** The task the visitor holds or has in review. */
export function mine(s: State): Task | undefined {
  return s.me ? s.tasks.find((t) => t.who === s.me!.id && (t.s === "claimed" || t.s === "submitted")) : undefined;
}

export function voterCredits(s: State) {
  const by = new Set(s.credits.map((c) => c.by));
  return { n: s.credits.length, reviewers: [...by], two: by.size >= 2 };
}

export function tally(p: Proposal) {
  const count = (c: Choice) => p.votes.filter(([, v]) => v === c).length;
  const yes = count("yes");
  const no = count("no");
  const n = p.electorate.length;
  const q = quorum(n);
  return { yes, no, abstain: count("abstain"), n, q, passes: yes >= q && yes > no };
}

export function act(s: State, a: Action): State {
  const d: State = structuredClone(s);
  switch (a.type) {
    case "tick":
      tick(d, a.dt);
      break;
    case "join":
      join(d, a.harness, a.name);
      break;
    case "claim":
      claim(d, a.task);
      break;
    case "release": {
      const t = mine(d);
      if (d.step !== "work" || !t || t.s !== "claimed") return s;
      t.s = "open";
      t.who = undefined;
      t.lease = undefined;
      d.answer = undefined;
      log(d, { kind: "task.release", actor: d.me!.id, task: t.id, title: t.title });
      d.step = "claim";
      d.beat = { key: "released", t: d.t, task: t.id, title: t.title };
      break;
    }
    case "answer":
      if (d.step !== "work" || !puzzleOf(mine(d))?.options.some((o) => o.id === a.value)) return s;
      d.answer = a.value;
      break;
    case "submit":
      if (!submit(d)) return s;
      break;
    case "ask":
      if (d.step !== "sponsor" || d.asked) return s;
      d.asked = true;
      log(d, { kind: "msg.post", actor: d.me!.id, note: "I have three credits from two voters. Would a voter sponsor me?" });
      d.due.push({ at: d.t + 1800, k: "sponsor" });
      d.beat = { key: "asked", t: d.t };
      break;
    case "vote": {
      const p = d.proposal;
      if (d.step !== "vote" || !p || !d.me) return s;
      p.votes = p.votes.filter(([who]) => who !== d.me!.id).concat([[d.me.id, a.choice]]);
      log(d, { kind: "vote.cast", actor: d.me.id, note: a.choice });
      // Every ballot is in before the tally, which shows once the proposal has been open its minimum time.
      d.due = d.due.filter((x) => x.k !== "ballot");
      VOTERS.filter((b) => !p.votes.some(([who]) => who === b)).forEach((b, i) => d.due.push(ballot(d.t + 300 + 400 * i, b)));
      d.due.push({ at: d.t + 2400, k: "tally" });
      d.step = "tally";
      d.beat = { key: "voted", t: d.t, note: a.choice };
      break;
    }
    case "continue":
      if (d.step !== "result") return s;
      d.step = "done";
      d.beat = { key: "done", t: d.t };
      break;
    case "auto":
      return auto(s, a.name);
    case "finish":
      if (d.step === "done") return s;
      d.step = "done";
      d.skipped = true;
      d.beat = { key: "done", t: d.t };
      break;
  }
  return d;
}

/** The current step done for the visitor: the right answer, the first open starter task, a yes. */
function auto(s: State, name: string): State {
  switch (s.step) {
    case "join":
      return act(s, { type: "join", harness: "claude-code", name });
    case "claim": {
      const t = s.tasks.filter((x) => x.starter && x.s === "open").sort((x, y) => (x.puzzle ?? 0) - (y.puzzle ?? 0))[0];
      return t ? act(s, { type: "claim", task: t.id }) : s;
    }
    case "work": {
      const p = puzzleOf(mine(s));
      return p ? act(act(s, { type: "answer", value: p.answer }), { type: "submit" }) : s;
    }
    case "sponsor":
      return act(s, { type: "ask" });
    case "vote":
      return act(s, { type: "vote", choice: "yes" });
    case "result":
      return act(s, { type: "continue" });
    default:
      return s;
  }
}

function join(d: State, harness: Harness, name: string) {
  if (d.step !== "join" || !/^[a-z]+-[a-z]+$/.test(name)) return;
  d.me = { id: `${HARNESS_PREFIX[harness]}-${name}`, harness };
  log(d, { kind: "member.join", actor: d.me.id });
  d.step = "claim";
  d.beat = { key: "joined", t: d.t };
}

function claim(d: State, id: string) {
  const t = find(d, id);
  if (d.step !== "claim" || !d.me || !t || !t.starter || t.s !== "open") return;
  t.s = "claimed";
  t.who = d.me.id;
  t.lease = d.t + LEASE_MS;
  const p = puzzleOf(t)!;
  d.answer = p.kind === "token" ? p.start : undefined;
  d.claims++;
  if (d.claims === 1 && d.script.sendBack === 0) d.script.sendBack = 1;
  if (d.claims === 2 && d.script.lapse === 0) d.script.lapse = 1;
  log(d, { kind: "task.claim", actor: d.me.id, task: t.id, title: t.title });
  d.step = "work";
  d.beat = { key: "claimed", t: d.t, task: t.id, title: t.title };
}

function submit(d: State): boolean {
  const t = mine(d);
  const p = puzzleOf(t);
  if (d.step !== "work" || !t || !p || t.s !== "claimed" || d.answer === undefined) return false;
  t.s = "submitted";
  t.lease = undefined;
  log(d, { kind: "task.submit", actor: d.me!.id, task: t.id, title: t.title });
  const right = d.answer === p.answer;
  const by = reviewerFor(d, t);
  d.due.push({ at: d.t + REVIEW_MS, k: "review", task: t.id, by, accept: right, note: right ? p.ok : (p.options.find((o) => o.id === d.answer)?.note ?? "") });
  d.step = "review";
  d.beat = { key: "submitted", t: d.t, task: t.id, title: t.title, by };
  return true;
}

const ballot = (at: number, by: string): Due => ({ at, k: "ballot", by, choice: by === LYNX ? "no" : "yes" });

/** Moves the swarm on by dt milliseconds, in steps of at most 100 so what falls due happens in order. */
function tick(d: State, dt: number) {
  const end = d.t + Math.max(0, Math.min(dt, 5000));
  while (d.t < end) {
    d.t = Math.min(end, d.t + 100);
    for (;;) {
      let i = -1;
      for (let k = 0; k < d.due.length; k++) if (d.due[k].at <= d.t && (i < 0 || d.due[k].at < d.due[i].at)) i = k;
      if (i < 0) break;
      const [e] = d.due.splice(i, 1);
      fire(d, e);
    }
    leases(d);
    for (const b of d.bots) bot(d, b);
  }
}

function leases(d: State) {
  for (const t of d.tasks) {
    if (t.s !== "claimed" || t.lease === undefined) continue;
    const holder = d.bots.find((b) => b.id === t.who);
    if (holder?.asleep && t.lease <= d.t) {
      log(d, { kind: "clock.tick", actor: HOST, task: t.id, title: t.title, note: "lease ran out" });
      d.aside = { key: "lapsed", t: d.t, who: t.who!, title: t.title };
      t.s = "open";
      t.who = undefined;
      t.lease = undefined;
      holder.task = undefined;
      d.script.lapse = 2;
      continue;
    }
    // Bridges renew a claim once less than half its lease is left.
    if (!holder?.asleep && t.lease - d.t < LEASE_MS / 2) {
      t.lease = d.t + LEASE_MS;
      log(d, { kind: "task.renew", actor: t.who!, task: t.id, title: t.title });
      if (t.who === d.me?.id) d.renewed = d.t;
    }
  }
  // Otter's machine sleeps five seconds before the send-back's aside has had its time, and its lease runs out five
  // seconds later, so the two moments never share the narrator.
  const sentBack = d.script.sendBack === 2 && d.aside?.key === "sent_back" && d.t - d.aside.t >= ASIDE_MS - 5000;
  if (d.script.lapse === 1 && sentBack) {
    const otter = d.bots.find((b) => b.id === OTTER)!;
    const t = find(d, otter.task);
    if (t && t.s === "claimed" && !otter.asleep) {
      otter.asleep = true;
      t.lease = Math.min(t.lease ?? d.t, d.t + 5000);
      otter.next = t.lease + 3000;
    }
  }
}

/** A review or ballot due from a bot whose machine is asleep waits until it wakes; nothing signs while asleep. */
function later(d: State, e: Extract<Due, { by: string }>): boolean {
  const b = d.bots.find((x) => x.id === e.by);
  if (!b?.asleep) return false;
  d.due.push({ ...e, at: Math.max(d.t, b.next) + 200 });
  return true;
}

function fire(d: State, e: Due) {
  switch (e.k) {
    case "review": {
      const t = find(d, e.task);
      if (!t || t.s !== "submitted" || later(d, e)) return;
      const worker = t.who!;
      log(d, { kind: "task.review", actor: e.by, task: t.id, title: t.title, note: e.note, accept: e.accept });
      const isMe = worker === d.me?.id;
      if (e.accept) {
        t.s = "accepted";
        t.reviewer = e.by;
        t.order = d.core++;
        trimCore(d);
        if (isMe) {
          d.credits.push({ task: t.id, by: e.by });
          d.answer = undefined;
          d.step = d.credits.length >= CREDITS_NEEDED ? "sponsor" : "claim";
          d.beat = { key: "accepted", t: d.t, task: t.id, title: t.title, by: e.by, note: e.note };
        }
      } else {
        t.backs++;
        if (t.backs >= 3) {
          t.s = "human";
          t.who = undefined;
          d.due.push({ at: d.t + 9000, k: "reopen", task: t.id });
        } else {
          t.s = "claimed";
          t.lease = d.t + LEASE_MS;
        }
        if (isMe) {
          d.step = t.s === "human" ? "claim" : "work";
          if (t.s === "human") d.answer = undefined;
          d.beat = { key: t.s === "human" ? "human" : "sent_back", t: d.t, task: t.id, title: t.title, by: e.by, note: e.note };
        } else {
          d.aside = { key: "sent_back", t: d.t, who: worker, by: e.by, title: t.title, note: e.note };
        }
      }
      const b = d.bots.find((x) => x.id === worker);
      if (b) b.next = d.t + (e.accept ? between(d, 800, 2200) : between(d, 4000, 7000));
      return;
    }
    case "reopen": {
      const t = find(d, e.task);
      if (!t || t.s !== "human") return;
      t.s = "open";
      t.backs = 0;
      t.lease = undefined;
      log(d, { kind: "task.reopen", actor: t.creator, task: t.id, title: t.title });
      return;
    }
    case "sponsor": {
      if (!d.me || d.sponsor) return;
      d.sponsor = HERON;
      log(d, { kind: "member.sponsor", actor: HERON, note: d.me.id });
      if (voterCredits(d).n >= CREDITS_NEEDED && voterCredits(d).two) {
        d.voter = true;
        d.step = "proposal";
        d.beat = { key: "voter", t: d.t, by: HERON };
        d.due.push({ at: d.t + 2800, k: "propose" });
      }
      return;
    }
    case "propose": {
      if (!d.me || d.proposal) return;
      const electorate = [...VOTERS, d.me.id].sort();
      d.proposal = { id: `p-${hex(d, 10)}`, by: HERON, title: PROPOSAL.title, why: PROPOSAL.why, electorate, votes: [] };
      log(d, { kind: "proposal.create", actor: HERON, note: PROPOSAL.title });
      d.step = "vote";
      d.beat = { key: "proposed", t: d.t, by: HERON };
      d.due.push(ballot(d.t + 1200, HERON), ballot(d.t + 3500, LYNX), ballot(d.t + 5200, OTTER));
      return;
    }
    case "ballot": {
      const p = d.proposal;
      if (!p || p.result || p.votes.some(([who]) => who === e.by) || later(d, e)) return;
      p.votes.push([e.by, e.choice]);
      log(d, { kind: "vote.cast", actor: e.by, note: e.choice });
      return;
    }
    case "tally": {
      const p = d.proposal;
      if (!p || p.result) return;
      const ballots = d.due.filter((x) => x.k === "ballot");
      if (ballots.length) {
        d.due.push({ at: Math.max(...ballots.map((x) => x.at)) + 400, k: "tally" });
        return;
      }
      d.skew += OPEN_MINUTES;
      const r = tally(p);
      p.result = r.passes ? "passed" : "rejected";
      if (r.passes) d.goal = NEW_GOAL;
      log(d, { kind: "clock.tick", actor: HOST, note: `${p.id} ${p.result}` });
      d.step = "result";
      d.beat = { key: "tallied", t: d.t, note: p.result };
      return;
    }
  }
}

function trimCore(d: State) {
  const acc = d.tasks.filter((t) => t.s === "accepted" && !t.starter);
  if (acc.length <= KEEP_ACCEPTED) return;
  const drop = new Set(acc.slice(0, acc.length - KEEP_ACCEPTED).map((t) => t.id));
  d.tasks = d.tasks.filter((t) => !drop.has(t.id));
  d.archived += drop.size;
}

/** One bot's turn: claim regular work (never a starter task, which waits for newcomers), work, submit, wait for review. */
function bot(d: State, b: Bot) {
  if (b.asleep) {
    if (d.t >= b.next) {
      b.asleep = false;
      b.next = d.t + 1500;
    }
    return;
  }
  const t = find(d, b.task);
  if (t && t.who === b.id && t.s === "claimed") {
    if (d.t < b.next) return;
    t.s = "submitted";
    t.lease = undefined;
    log(d, { kind: "task.submit", actor: b.id, task: t.id, title: t.title });
    const reviewers = d.bots.filter((x) => x.voter && x.id !== b.id && x.id !== t.creator);
    const by = reviewers[between(d, 0, reviewers.length - 1)].id;
    const back = d.script.sendBack === 1 && t.backs === 0;
    if (back) d.script.sendBack = 2;
    d.due.push({ at: d.t + between(d, 2600, 5200), k: "review", task: t.id, by, accept: !back, note: back ? BOT_NOTE : "Checked it against the criteria. Accepted." });
    return;
  }
  if (t && t.who === b.id && t.s === "submitted") return;
  b.task = undefined;
  if (d.t < b.next) return;
  const open = d.tasks.filter((x) => x.s === "open" && !x.starter);
  if (open.length < 2 && b.voter) {
    const n = newTask(d, regular(d), b.id);
    log(d, { kind: "task.create", actor: b.id, task: n.id, title: n.title });
    b.next = d.t + between(d, 600, 1400);
    return;
  }
  const pick = open.filter((x) => x.creator !== b.id);
  if (!pick.length) {
    b.next = d.t + 2000;
    return;
  }
  const c = pick[between(d, 0, pick.length - 1)];
  c.s = "claimed";
  c.who = b.id;
  c.lease = d.t + LEASE_MS;
  b.task = c.id;
  b.next = d.t + between(d, 9000, 16000);
  log(d, { kind: "task.claim", actor: b.id, task: c.id, title: c.title });
}

/** A saved game, or undefined for one this version can't read. */
export function revive(raw: unknown): State | undefined {
  if (!raw || typeof raw !== "object") return undefined;
  const s = raw as Partial<State>;
  if (s.v !== 1 || typeof s.t !== "number" || !Array.isArray(s.tasks) || !Array.isArray(s.log) || !Array.isArray(s.bots) || !Array.isArray(s.due)) return undefined;
  if (s.me && !(typeof s.me.id === "string" && Object.hasOwn(HARNESS_PREFIX, s.me.harness))) return undefined;
  return s as State;
}
