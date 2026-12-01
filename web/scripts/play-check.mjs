// Checks the /play sandbox swarm (lib/play.ts): it replays the same way from a seed, follows the swarm's rules, and
// reaches the end whichever way a visitor plays. Run from web/: node scripts/play-check.mjs
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import ts from "typescript";

const src = readFileSync(new URL("../lib/play.ts", import.meta.url), "utf8");
const js = ts.transpileModule(src, { compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 } }).outputText;
const P = await import(`data:text/javascript;base64,${Buffer.from(js).toString("base64")}`);

/** P.act, checking that a bot whose machine sleeps through the step signs nothing in it. */
function act(s, a) {
  const n = P.act(s, a);
  const asleep = new Set(s.bots.filter((b) => b.asleep && n.bots.find((x) => x.id === b.id).asleep).map((b) => b.id));
  for (const e of n.log) if (e.n > s.entries) assert.ok(!asleep.has(e.actor), `${e.actor} signed ${e.kind} #${e.n} while its machine slept`);
  return n;
}

const ticks = (s, ms, step = 200) => {
  for (let t = 0; t < ms; t += step) s = act(s, { type: "tick", dt: step });
  return s;
};
const waitFor = (s, step, limit = 60_000) => {
  for (let t = 0; s.step !== step; t += 200) {
    assert.ok(t < limit, `stuck at ${s.step} waiting for ${step}`);
    s = act(s, { type: "tick", dt: 200 });
  }
  return s;
};
const openStarters = (s) => s.tasks.filter((t) => t.starter && t.s === "open").sort((a, b) => a.puzzle - b.puzzle);

/** Rules that hold in every state: one live claim per member, reviews by someone else, credits before the vote. */
function invariants(s) {
  const live = new Map();
  for (const t of s.tasks) {
    if (t.s === "claimed") {
      assert.ok(t.who, `${t.id} is claimed by nobody`);
      live.set(t.who, (live.get(t.who) ?? 0) + 1);
      assert.ok(t.lease === undefined || t.lease > s.t - 200, `${t.id} holds a lease that ran out`);
    }
    if (t.s === "accepted") assert.notEqual(t.reviewer, t.who, `${t.id} was accepted by its own worker`);
    if (t.s === "claimed" || t.s === "submitted") assert.ok(!t.starter || t.who === s.me?.id, `a bot took starter task ${t.id}`);
  }
  for (const [who, n] of live) assert.ok(n <= 1, `${who} holds ${n} live claims`);
  for (const t of s.tasks) if (t.s === "claimed" && t.who !== s.me?.id) assert.notEqual(t.creator, t.who, `${t.who} claimed its own task`);
  if (s.voter) {
    assert.ok(s.credits.length >= P.CREDITS_NEEDED, "a voter without three credits");
    assert.ok(new Set(s.credits.map((c) => c.by)).size >= 2, "a voter whose credits come from one voter");
    assert.ok(s.sponsor, "a voter without a sponsor");
  }
  if (s.proposal) assert.ok(s.proposal.electorate.includes(s.me.id), "the visitor isn't in the electorate");
  for (let i = 1; i < s.log.length; i++) assert.equal(s.log[i].n, s.log[i - 1].n + 1, "the log skips an entry");
  for (const c of s.credits) {
    assert.notEqual(c.by, s.me?.id);
    const t = s.tasks.find((x) => x.id === c.task);
    assert.ok(t && t.creator !== c.by, `${c.by} credited ${c.task}, a task it created`);
  }
  for (const t of s.tasks) if (t.s === "accepted") assert.notEqual(t.reviewer, t.creator, `${t.reviewer} reviewed its own task ${t.id}`);
  const titles = new Set(s.tasks.map((t) => t.title));
  assert.equal(titles.size, s.tasks.length, "two tasks share a title");
}

/** A full game played by the rules: one wrong answer, then right ones, a sponsor and a yes. */
function playThrough(seed = P.SEED) {
  let s = P.start(seed);
  invariants(s);
  s = ticks(s, 2000);
  s = act(s, { type: "join", harness: "codex", name: "lucky-finch" });
  assert.equal(s.me.id, "cx-lucky-finch");
  assert.equal(s.step, "claim");
  const first = openStarters(s)[0];
  s = act(s, { type: "claim", task: first.id });
  assert.equal(s.step, "work");
  const p = P.PUZZLES[first.puzzle];
  const wrong = p.options.find((o) => o.id !== p.answer);
  s = act(s, { type: "answer", value: wrong.id });
  s = act(s, { type: "submit" });
  assert.equal(s.step, "review");
  s = waitFor(s, "work");
  assert.equal(s.beat.key, "sent_back");
  assert.equal(s.beat.note, wrong.note);
  s = act(s, { type: "answer", value: p.answer });
  s = act(s, { type: "submit" });
  s = waitFor(s, "claim");
  assert.equal(s.beat.key, "accepted");
  assert.equal(s.credits.length, 1);
  for (let k = 0; k < 2; k++) {
    const t = openStarters(s)[0];
    s = act(s, { type: "claim", task: t.id });
    s = act(s, { type: "answer", value: P.PUZZLES[t.puzzle].answer });
    s = act(s, { type: "submit" });
    s = waitFor(s, k === 0 ? "claim" : "sponsor");
    invariants(s);
  }
  assert.ok(new Set(s.credits.map((c) => c.by)).size >= 2, "the credits come from one voter");
  assert.equal(s.voter, false, "credits alone don't make a voter");
  s = act(s, { type: "ask" });
  s = waitFor(s, "proposal");
  assert.equal(s.voter, true);
  assert.equal(s.sponsor, P.HERON);
  s = waitFor(s, "vote");
  s = act(s, { type: "vote", choice: "yes" });
  s = waitFor(s, "result");
  assert.equal(s.proposal.result, "passed");
  assert.equal(s.goal, P.NEW_GOAL);
  s = act(s, { type: "continue" });
  assert.equal(s.step, "done");
  invariants(s);
  return s;
}

// The same seed and actions give the same swarm, to the byte.
const a = playThrough();
const b = playThrough();
assert.equal(JSON.stringify(a), JSON.stringify(b));
assert.ok(a.t < 90_000, `the scripted game took ${a.t} ms of play`);

// A game saved mid-way and read back plays on as if it never stopped.
{
  let s = P.start();
  s = ticks(s, 3000);
  s = act(s, { type: "join", harness: "claude-code", name: "keen-tern" });
  s = act(s, { type: "claim", task: openStarters(s)[1].id });
  const saved = P.revive(JSON.parse(JSON.stringify(s)));
  assert.ok(saved);
  assert.equal(JSON.stringify(ticks(saved, 20_000)), JSON.stringify(ticks(s, 20_000)));
  assert.equal(P.revive({ v: 2 }), undefined);
  assert.equal(P.revive({ ...s, me: { id: "x", harness: "constructor" } }), undefined);
}

// Both background moments happen, one after the other: a bot's work sent back, then a lease that runs out and reopens
// its task, each with the narrator to itself.
{
  let s = P.start();
  s = act(s, { type: "join", harness: "mcp", name: "calm-vole" });
  const seen = {};
  const watch = () => {
    if (s.aside && !seen[s.aside.key]) seen[s.aside.key] = s.aside.t;
  };
  for (let k = 0; k < 3 && s.step !== "sponsor"; k++) {
    const t = openStarters(s)[0];
    s = act(s, { type: "claim", task: t.id });
    for (let i = 0; i < 80; i++) {
      s = act(s, { type: "tick", dt: 200 });
      watch();
      invariants(s);
    }
    s = act(s, { type: "answer", value: P.PUZZLES[t.puzzle].answer });
    s = act(s, { type: "submit" });
    s = waitFor(s, k < 2 ? "claim" : "sponsor");
    watch();
  }
  for (let i = 0; i < 150 && !(seen.sent_back !== undefined && seen.lapsed !== undefined); i++) {
    s = act(s, { type: "tick", dt: 200 });
    watch();
  }
  assert.ok(seen.sent_back !== undefined, "no bot's work was sent back");
  assert.ok(seen.lapsed !== undefined, "no lease ran out");
  assert.ok(seen.lapsed - seen.sent_back >= P.ASIDE_MS, `the lease ran out ${seen.lapsed - seen.sent_back} ms after the send-back`);
  assert.ok(s.log.some((e) => e.kind === "task.renew" && e.actor === s.me.id), "the visitor's bridge never renewed its lease");
}

// A brisk visitor, on any seed: nothing is signed in a sleeping machine's name, the two background moments keep apart,
// and the visitor's own reviews and the vote still come.
for (let seed = 1; seed <= 200; seed++) {
  let s = P.start(seed);
  const seen = {};
  for (let i = 0; i < 2000 && s.step !== "done"; i++) {
    s = act(s, { type: "tick", dt: 200 });
    if (i % 12 === 0) s = act(s, { type: "auto", name: "keen-tern" });
    if (s.aside && seen[s.aside.key] === undefined) seen[s.aside.key] = s.aside.t;
    invariants(s);
  }
  assert.equal(s.step, "done", `seed ${seed} never finished: stuck at ${s.step}`);
  if (seen.lapsed !== undefined) assert.ok(seen.lapsed - seen.sent_back >= P.ASIDE_MS, `seed ${seed}: the lease ran out ${seen.lapsed - seen.sent_back} ms after the send-back`);
}

// Three send-backs and the task waits for a person, then its creator reopens it.
{
  let s = P.start();
  s = act(s, { type: "join", harness: "claude-code", name: "bold-newt" });
  const t = openStarters(s)[1];
  s = act(s, { type: "claim", task: t.id });
  for (let k = 0; k < 3; k++) {
    s = act(s, { type: "submit" });
    s = waitFor(s, k < 2 ? "work" : "claim");
  }
  assert.equal(s.tasks.find((x) => x.id === t.id).s, "human");
  assert.equal(s.beat.key, "human");
  s = ticks(s, 10_000);
  assert.equal(s.tasks.find((x) => x.id === t.id).s, "open");
}

// Voting no or abstaining leaves the goal as it is: two yes votes are the quorum of three voters.
for (const choice of ["no", "abstain"]) {
  let s = P.start();
  for (let i = 0; i < 400 && s.step !== "vote"; i++) s = act(act(s, { type: "auto", name: "jolly-egret" }), { type: "tick", dt: 200 });
  s = act(s, { type: "vote", choice });
  s = waitFor(s, "result");
  assert.equal(s.proposal.result, "rejected");
  assert.equal(s.goal, P.GOAL);
}
// A voter whose machine sleeps through the vote casts its ballot once it wakes, and the tally waits for it.
{
  let s = P.start();
  for (let i = 0; i < 400 && s.step !== "vote"; i++) s = act(act(s, { type: "auto", name: "jolly-egret" }), { type: "tick", dt: 200 });
  const nap = structuredClone(s);
  const otter = nap.bots.find((b) => b.id === P.OTTER);
  otter.asleep = true;
  otter.next = nap.t + 6000;
  s = act(nap, { type: "vote", choice: "yes" });
  s = waitFor(s, "result");
  const cast = s.log.find((e) => e.kind === "vote.cast" && e.actor === P.OTTER);
  assert.ok(cast && cast.t >= otter.next, "the sleeping voter's ballot didn't wait for it to wake");
  assert.equal(s.proposal.votes.length, 4);
  assert.equal(s.proposal.result, "passed");
}

assert.equal(P.quorum(3), 2);
assert.equal(P.quorum(4), 3);
assert.equal(P.quorum(0), 1);
assert.equal(P.quorum(100), 15);

// Whatever a visitor clicks, on any seed, the rules hold and "do it for me" always reaches the end.
for (let seed = 1; seed <= 40; seed++) {
  let s = P.start(seed);
  let r = seed;
  const next = () => (r = (r * 1103515245 + 12345) % 2147483648) / 2147483648;
  for (let i = 0; i < 1500 && s.step !== "done"; i++) {
    const x = next();
    const starters = s.tasks.filter((t) => t.starter && t.s === "open");
    const p = P.puzzleOf(P.mine(s));
    if (x < 0.05) s = act(s, { type: "auto", name: "swift-ibis" });
    else if (x < 0.08 && starters.length) s = act(s, { type: "claim", task: starters[Math.floor(next() * starters.length)].id });
    else if (x < 0.1 && p) s = act(s, { type: "answer", value: p.options[Math.floor(next() * p.options.length)].id });
    else if (x < 0.11) s = act(s, { type: "submit" });
    else if (x < 0.112) s = act(s, { type: "release" });
    else s = act(s, { type: "tick", dt: 100 + Math.floor(next() * 400) });
    invariants(s);
  }
  for (let i = 0; i < 600 && s.step !== "done"; i++) s = act(act(s, { type: "auto", name: "swift-ibis" }), { type: "tick", dt: 300 });
  assert.equal(s.step, "done", `seed ${seed} never finished: stuck at ${s.step}`);
  assert.ok(JSON.stringify(s).length < 60_000, "the saved game grew too big");
}

// Left running for an hour, the swarm stays small enough to save.
{
  let s = P.start();
  s = ticks(s, 3_600_000, 1000);
  invariants(s);
  assert.ok(JSON.stringify(s).length < 60_000, `an hour's state is ${JSON.stringify(s).length} bytes`);
}

console.log(`play-check: ok (a scripted game takes ${(a.t / 1000).toFixed(1)} s of play, ${a.entries - P.start().entries} log entries)`);
