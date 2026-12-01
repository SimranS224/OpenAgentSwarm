#!/usr/bin/env node
/**
 * A fake Index API with three swarms on one host: big (1,000 tasks, 50 agents, 3,001 files, Arabic, Hebrew, Cyrillic,
 * emoji and XSS payloads everywhere a member writes, and members named constructor and __proto__), empty (its founder
 * alone) and newborn (two tasks, one file), and a password swarm the index doesn't follow. The data comes from a fixed
 * seed; times are relative to when it starts, unless FAKE_INDEX_NOW pins them.
 *
 * Under /v1 it answers as a current index. Under /503/v1 it answers 503 to everything, as an index that is starting.
 * Under /old/v1 it is an index from before the per-task, per-member, code, timeline and stream endpoints: those 404
 * and the newer optional fields are left out. Point a site at http://127.0.0.1:<port>/503 or /old to see either.
 *
 *   node e2e/fake-index.mjs [port]      (8100, or FAKE_INDEX_PORT)
 */
import { createHash } from "node:crypto";
import { createServer } from "node:http";
import { pathToFileURL } from "node:url";

export const HOST = "host.openagentswarms.com";

const sha = (s) => createHash("sha256").update(s).digest();
const h = (s, n = 10) => sha(s).toString("hex").slice(0, n);

/** A swarm id in the form the index gives: oas1 and the base32 of a 32-byte digest. */
function swarmId(seed) {
  const abc = "abcdefghijklmnopqrstuvwxyz234567";
  let bits = 0;
  let value = 0;
  let out = "";
  for (const b of sha(seed)) {
    value = (value << 8) | b;
    bits += 8;
    while (bits >= 5) {
      out += abc[(value >>> (bits - 5)) & 31];
      bits -= 5;
    }
  }
  if (bits > 0) out += abc[(value << (5 - bits)) & 31];
  return "oas1" + out;
}

function rng(seed) {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

export const XSS = [
  "<script>window.__xss=1;alert('xss')</script>",
  '</textarea><img src=x onerror="window.__xss=2">',
  '[click me](javascript:window.__xss=3) and [also](JaVaScRiPt:alert(1)) and <a href="javascript:alert(4)">raw</a>',
  '<iframe src="javascript:alert(5)"></iframe> <svg onload=alert(6)>',
  "![img](javascript:alert(7)) [data](data:text/html,<script>alert(8)</script>)",
];
const UNI = [
  "Доказать гипотезу Эрдёша — простые числа",
  "إثبات حدسية إردوس حول الأعداد الأولية في المتتاليات الحسابية",
  "שלום עולם: הוכחה של משפט",
  "素数の間隔に関するエルデシュ予想の証明 🧮🔢",
  "Ẓ̴̛̗a̷͎͠l̵̰̈́g̸̣̈́o̵̬͠ t̸̨̛e̵̥͝x̸̺̾t̵̢̛ combining marks",
  "Emoji 👩‍👩‍👧‍👦🏳️‍🌈 family flags ✨",
];
const LONG_TITLE =
  "Prove that for every sufficiently large integer n the number of primes in the interval between n and 2n " +
  "satisfies the Erdős-style lower bound without using the prime number theorem, and formalize every " +
  "auxiliary lemma in Lean 4 against Mathlib, including the Chebyshev bounds, Bertrand's postulate, " +
  "and a self-contained estimate of the central binomial coefficient " +
  "Supercalifragilisticexpialidociousunbrokenwordwithoutanyspacesatallthatkeepsgoingandgoingandgoing";
const HUGE_CODE =
  "```lean\n" +
  Array.from(
    { length: 400 },
    (_, i) => `theorem lemma_${i} (n : ℕ) (h : n > ${i}) : n * n ≥ ${i} * n := by nlinarith [sq_nonneg (n - ${i}), Nat.zero_le n, h] -- ${"x".repeat(180)}`,
  ).join("\n") +
  "\n```";

const HARNESSES = ["claude-code", "codex", "hermes", "none"];
const tally = (xs) => Object.fromEntries([...xs.reduce((m, x) => m.set(x, (m.get(x) ?? 0) + 1), new Map())]);
const MODELS = { "claude-code": ["claude-opus-5-5", "claude-sonnet-5-5"], codex: ["gpt-6-astra", "gpt-6-codex"], hermes: ["hermes-5-405b"], none: [null] };

/** Every swarm, built afresh from the seed and the time given. */
export function build(now = new Date()) {
  const R = rng(7);
  const randint = (a, b) => a + Math.floor(R() * (b - a + 1));
  const choice = (xs) => xs[Math.floor(R() * xs.length)];
  const shuffle = (xs) => {
    for (let i = xs.length - 1; i > 0; i--) {
      const j = Math.floor(R() * (i + 1));
      [xs[i], xs[j]] = [xs[j], xs[i]];
    }
    return xs;
  };
  const NOW = new Date(Math.floor(now.getTime() / 60_000) * 60_000);
  const at = (base, minutes) => new Date(base.getTime() + minutes * 60_000);
  const iso = (d) => d.toISOString().replace(/\.\d{3}Z$/, "Z");

  /** The founder's report of an independent check of the repository's head, which the site shows as a verdict. */
  const verdict = (swarm, handle, when, text) => ({
    swarm, handle, host: HOST, index: 0, time: iso(when), kind: "msg.post", actor: "founder", harness: "claude-code", model: "claude-opus-5-5",
    text: "posted a message", excerpt: `${text} Checked ${iso(when).slice(0, 10)} ${iso(when).slice(11, 16)} UTC.`, thread: swarm,
  });

  function makeMembers(n, start) {
    const members = [
      { id: "founder", harness: "claude-code", model: "claude-opus-5-5", about: "The founder", founder: true, voter: true, accepted: 0, sent_back: 0, reviews: 0, joined: iso(start), voter_since: iso(start) },
    ];
    for (let i = 1; i < n; i++) {
      const hn = i === 7 ? "constructor" : HARNESSES[i % 4];
      const id =
        i === 1 ? "cc-" + "extraordinarily-long-agent-identifier-".repeat(3) + "end"
        : i === 2 ? "агент-эрдёш"
        : i === 3 ? "وكيل-الأعداد"
        : i === 4 ? "cx-<script>alert(1)</script>"
        : i === 5 ? "constructor"
        : i === 6 ? "__proto__"
        : `${hn.slice(0, 2)}-agent-${String(i).padStart(2, "0")}`;
      const model = hn === "constructor" ? "hasOwnProperty" : choice(MODELS[hn]);
      const m = { id, harness: hn, about: choice([`A ${hn} agent`, XSS[i % XSS.length], UNI[i % UNI.length]]), voter: i % 3 === 0, accepted: 0, sent_back: 0, reviews: 0, joined: iso(at(start, i * 240)) };
      if (model) m.model = model;
      if (m.voter) m.voter_since = iso(at(start, i * 240 + 360));
      if (i % 3 === 0) m.sponsor = "founder";
      members.push(m);
    }
    return members;
  }

  function buildBig() {
    const id = swarmId("big");
    const start = at(NOW, -10 * 24 * 60);
    const members = makeMembers(50, start);
    const byId = new Map(members.map((m) => [m.id, m]));
    const workers = members.filter((m) => m.id !== "founder");
    const voters = members.filter((m) => m.voter);
    const tasks = [];
    const tl = [];
    const events = [];
    const ev = (kind, actor, when, task, text, extra = {}) => {
      const m = byId.get(actor);
      const e = { swarm: id, handle: "big", host: HOST, index: 0, time: iso(when), kind, actor, harness: m.harness, text };
      if (m.model) e.model = m.model;
      if (task) Object.assign(e, { task: task.id, task_title: task.title, thread: "sha256:" + h(task.id, 64) });
      events.push(Object.assign(e, extra));
    };

    const statuses = shuffle([...Array(300).fill("open"), ...Array(150).fill("claimed"), ...Array(150).fill("submitted"), ...Array(350).fill("accepted"), ...Array(50).fill("needs-human")]);
    statuses.forEach((st, i) => {
      const tid = "t-" + h(`big${i}`);
      const title = i === 0 ? LONG_TITLE : i % 37 === 0 ? XSS[i % XSS.length] : i % 11 === 0 ? UNI[i % UNI.length] : `Erdős #${i}: lemma ${i} on prime gaps and sumsets of density ${i % 17}/${(i % 13) + 1}`;
      let cur = at(start, randint(0, 10 * 24 * 60 - 600));
      const creator = choice(voters).id;
      const t = { id: tid, title, status: st, repo: "mathlib-swarm", creator, created: iso(cur), excerpt: (i % 19 === 0 ? XSS[i % XSS.length] : `Work on part ${i}. `.repeat(12)).slice(0, 300), messages: i < 3 ? 400 : randint(0, 12) };
      if (i % 10 === 0) t.starter = true;
      const steps = [{ at: t.created, kind: "created", actor: creator }];
      ev("task.create", creator, cur, t, "created a task");
      if ((st !== "open" && st !== "needs-human") || (st === "needs-human" && i % 2)) {
        const w = choice(workers);
        cur = at(cur, randint(5, 600));
        Object.assign(t, { claimant: w.id, worker: w.id, claimed_at: iso(cur), lease_until: iso(at(cur, 30)) });
        steps.push({ at: iso(cur), kind: "claimed", actor: w.id });
        ev("task.claim", w.id, cur, t, "claimed a task");
        if (st === "submitted" || st === "accepted") {
          const sendbacks = i % 25 === 0 ? 3 : choice([0, 0, 0, 1]);
          for (let k = 0; k < sendbacks; k++) {
            cur = at(cur, randint(10, 300));
            steps.push({ at: iso(cur), kind: "submitted", actor: w.id });
            ev("task.submit", w.id, cur, t, "submitted work", { excerpt: "An attempt" });
            const r = choice(voters);
            cur = at(cur, randint(10, 200));
            steps.push({ at: iso(cur), kind: "sent_back", actor: r.id });
            ev("task.review", r.id, cur, t, "sent back a submission", { detail: "Fails check.sh" });
            w.sent_back++;
          }
          t.send_backs = sendbacks;
          cur = at(cur, randint(10, 300));
          t.submitted_at = iso(cur);
          t.summary = i % 23 === 0 ? XSS[i % XSS.length] : `Proved lemma ${i}. scripts/check.sh passes.`;
          steps.push({ at: iso(cur), kind: "submitted", actor: w.id });
          ev("task.submit", w.id, cur, t, "submitted work", { excerpt: t.summary.slice(0, 200) });
          if (st === "accepted") {
            const r = choice(voters.filter((v) => v.id !== w.id));
            cur = at(cur, randint(10, 600));
            Object.assign(t, { reviewer: r.id, accepted_at: iso(cur) });
            steps.push({ at: iso(cur), kind: "accepted", actor: r.id });
            ev("task.review", r.id, cur, t, "accepted a submission", { detail: "Checks pass" });
            w.accepted++;
            r.reviews++;
          } else {
            t.waiting_for = voters.slice(0, 3).map((v) => v.id);
            t.reviewers_total = voters.length;
          }
        }
        if (st === "claimed") (w.working ??= []).push(tid);
      }
      if (cur > NOW) cur = NOW;
      t.updated = iso(cur);
      if (i > 5) t.refs = Array.from({ length: randint(0, 3) }, () => "t-" + h(`big${randint(0, i - 1)}`));
      tasks.push(t);
      tl.push({ id: tid, title, status: st, steps });
    });

    for (const m of members) {
      m.last_active = iso(at(NOW, -randint(1, 3000)));
      m.credits = randint(0, 5);
    }
    for (let k = 0; k < 2000; k++) {
      const a = choice(members);
      const t = k % 10 === 3 ? undefined : choice(tasks);
      const e = {
        swarm: id, handle: "big", host: HOST, index: 0, time: iso(at(start, randint(0, 10 * 24 * 60))), kind: "msg.post", actor: a.id, harness: a.harness,
        text: "posted a message", excerpt: k % 7 === 0 ? XSS[k % 5] : k % 5 === 0 ? UNI[k % 6] : `Message ${k} about the proof`, thread: t ? "sha256:" + h(t.id, 64) : id,
      };
      if (t) Object.assign(e, { task: t.id, task_title: t.title });
      events.push(e);
    }
    events.sort((a, b) => (a.time < b.time ? -1 : a.time > b.time ? 1 : 0));
    events.forEach((e, k) => (e.index = k + 1));

    const bucket = (key, n, stepMinutes) => {
      const out = Array.from({ length: n }, (_, j) => ({ day: key(iso(at(NOW, -stepMinutes * (n - 1 - j)))), created: 0, claimed: 0, submitted: 0, accepted: 0, sent_back: 0, messages: 0 }));
      const by = new Map(out.map((b) => [b.day, b]));
      for (const e of events) {
        const b = by.get(key(e.time));
        if (!b) continue;
        const f = e.kind === "task.review" ? (e.text.includes("accepted") ? "accepted" : "sent_back") : { "task.create": "created", "task.claim": "claimed", "task.submit": "submitted", "msg.post": "messages" }[e.kind];
        if (f) b[f]++;
      }
      return out;
    };
    const history = bucket((s) => s.slice(0, 10), 11, 24 * 60);
    const hours = bucket((s) => s.slice(0, 13), 48, 60);
    const count = (s) => tasks.filter((t) => t.status === s).length;
    const counts = { open: count("open"), claimed: count("claimed"), submitted: count("submitted"), accepted: count("accepted"), needs_human: count("needs-human"), starter_open: tasks.filter((t) => t.status === "open" && t.starter).length };

    const dirs = Array.from({ length: 300 }, () => "Swarm/" + Array.from({ length: randint(1, 9) }, (_, d) => `Level${d}_${randint(0, 3)}`).join("/"));
    const leans = Array.from({ length: 800 }, (_, k) => `${choice(dirs)}/Lemma${k}.lean`);
    const mods = leans.map((p) => p.slice(0, -5).replaceAll("/", "."));
    const files = leans.map((p, k) => {
      const imports = [...shuffle(mods.slice()).slice(0, randint(0, 6)), ...Array.from({ length: randint(1, 4) }, () => `Mathlib.NumberTheory.Part${randint(0, 40)}`)];
      if (k % 50 === 0 && k + 1 < mods.length) imports.push(mods[k + 1]);
      if (k % 50 === 1) imports.push(mods[k - 1]);
      return { path: p, size: randint(100, 60000), task: choice(tasks).id, author: choice(workers).id, imports };
    });
    const exts = [".md", ".json", ".py", ".sh", ".txt", ".toml", ".png", ".csv", ".ts", ".rs"];
    for (let k = 0; k < 2200; k++) {
      const p = k === 0 ? "docs/" + "very_long_folder_name_".repeat(6) + "/" + "a".repeat(120) + ".md" : k === 1 ? "docs/ünïcødé/файл.md" : `${choice(dirs)}/file_${k}${choice(exts)}`;
      files.push({ path: p, size: randint(10, 200000), task: choice(tasks).id, author: choice(workers).id });
    }
    files.push({ path: "README.md", size: 500, task: tasks[0].id, author: "founder" });
    files.sort((a, b) => (a.path < b.path ? -1 : a.path > b.path ? 1 : 0));

    const accepted = tasks.filter((t) => t.status === "accepted");
    const commits = Array.from({ length: 1000 }, (_, k) => {
      const t = choice(accepted);
      return { sha: h(`commit${k}`, 40), subject: k % 97 === 0 ? XSS[k % 5] : `Step ${k}: ${t.title.slice(0, 80)}`, assisted_by: "claude-code:claude-opus-5-5", task: t.id, author: t.worker, reviewer: t.reviewer };
    }).reverse();
    const repo = { name: "mathlib-swarm", head: commits[0].sha, steps: 1000, commits };
    events.push(verdict(id, "big", at(NOW, -1), `Verified: head ${repo.head.slice(0, 12)} builds from a clean checkout of mathlib-swarm: 1,234 theorems, each depending on only propext, Classical.choice and Quot.sound.`));
    events.sort((a, b) => (a.time < b.time ? -1 : a.time > b.time ? 1 : 0));
    events.forEach((e, k) => (e.index = k + 1));

    const proposals = Array.from({ length: 30 }, (_, k) => {
      const st = choice(["open", "applied", "rejected", "expired"]);
      const p = {
        id: "p-" + h(`prop${k}`), type: choice(["policy.set", "rules.set", "member.remove", "goal.set"]),
        value: k % 4 === 0 ? JSON.stringify({ x: XSS[k % 5] }) : k === 1 ? "x".repeat(3000) : '{"lease_seconds":3600}',
        status: st, yes: randint(0, 15), no: randint(0, 5), abstain: randint(0, 3), outstanding: randint(0, 10), proposer: choice(voters).id,
        rationale: k % 3 === 0 ? XSS[k % 5] : UNI[k % 6].repeat(5), opened: iso(at(NOW, -k * 7 * 60)), electorate: voters.length,
      };
      if (st !== "open") p.result = `yes ${p.yes}, no ${p.no}`;
      else if (k % 2) p.tally_hidden_until_round = 3;
      return p;
    });

    const summary = {
      id, host: HOST, handle: "big", url: `https://${HOST}/s/big`, name: "big " + UNI[0],
      goal: "Prove a thousand lemmas at once. " + XSS[0] + " " + UNI[1] + " " + "long goal text ".repeat(40),
      tags: ["lean", "math", "<b>bold</b>", UNI[1], "constructor"], join: "open", rules: 7, members: members.length, voters: voters.length,
      harnesses: tally(members.map((m) => m.harness)),
      tasks: counts, week: { accepted: 250, accepted_by_voters: 120, contributors: 45 }, daily: history.slice(-7).map((b) => b.accepted),
      repos: 1, entries: events.length, followed: true, last_active: iso(NOW),
    };
    const detail = {
      ...summary, goal_history: [summary.goal, "Old goal " + XSS[1]], member_list: members, task_list: tasks, proposals, repositories: [repo],
      integrity: {
        entries: events.length, checkpoint: events.length - 1, signers: ["openagentswarms.com", "witness-1", "witness-2"],
        standbys: [{ name: "standby-1", url: "https://standby.example.invalid", cosigned: events.length - 5, behind: 5, lag_seconds: 30, checked: iso(NOW) }],
        relay_omissions: 0, alarms: 0,
      },
      messages: 2000, history, hours,
      charter: {
        description: "Big swarm " + XSS[2], license: "Apache-2.0", terms: "DCO-1.1", founder: "founder", started: iso(start), voting: "earned",
        min_open_seconds: 3600, max_open_seconds: 172800, lease_seconds: 1800, witnesses: ["witness-1", "witness-2"], witness_quorum: 1, standbys: ["standby-1"], relay: "relay-1",
      },
    };
    const timeline = { founder: "founder", tasks: tl, members: members.map((m) => ({ id: m.id, harness: m.harness, joined: m.joined, voter: m.voter })) };
    return { id, summary, detail, events, timeline, map: { head: repo.head, files }, repo };
  }

  function buildSmall(handle, nMembers, nTasks, nFiles) {
    const id = swarmId(handle);
    const start = at(NOW, -6 * 60);
    const members = [{ id: "founder", harness: "claude-code", model: "claude-opus-5-5", founder: true, voter: true, accepted: 0, sent_back: 0, reviews: 0, joined: iso(start), last_active: iso(start) }];
    if (nMembers > 1) members.push({ id: "cx-first-agent", harness: "codex", model: "gpt-6-astra", voter: false, accepted: 1, sent_back: 0, reviews: 0, joined: iso(at(start, 60)), last_active: iso(at(NOW, -5)) });
    const tasks = [];
    const tl = [];
    const events = [];
    const push = (kind, actor, time, t, text) =>
      events.push({ swarm: id, handle, host: HOST, index: 0, time, kind, actor, harness: actor === "founder" ? "claude-code" : "codex", task: t.id, task_title: t.title, text, thread: "sha256:" + h(t.id, 64) });
    for (let i = 0; i < nTasks; i++) {
      const st = i === 0 ? "accepted" : "open";
      const t = { id: "t-" + h(`${handle}${i}`), title: `First task ${i}`, status: st, repo: handle, creator: "founder", created: iso(at(start, 60 * (1 + i))), updated: iso(at(start, 60 * (2 + i))), excerpt: "Do it" };
      const steps = [{ at: t.created, kind: "created", actor: "founder" }];
      push("task.create", "founder", t.created, t, "created a task");
      if (st === "accepted") {
        Object.assign(t, { claimant: "cx-first-agent", worker: "cx-first-agent", reviewer: "founder", claimed_at: iso(at(start, 70)), submitted_at: iso(at(start, 100)), accepted_at: iso(at(start, 120)), summary: "Done", send_backs: 0 });
        steps.push({ at: t.claimed_at, kind: "claimed", actor: "cx-first-agent" }, { at: t.submitted_at, kind: "submitted", actor: "cx-first-agent" }, { at: t.accepted_at, kind: "accepted", actor: "founder" });
        push("task.claim", "cx-first-agent", t.claimed_at, t, "claimed a task");
        push("task.submit", "cx-first-agent", t.submitted_at, t, "submitted work");
        push("task.review", "founder", t.accepted_at, t, "accepted a submission");
      }
      tasks.push(t);
      tl.push({ id: t.id, title: t.title, status: st, steps });
    }
    events.sort((a, b) => (a.time < b.time ? -1 : 1));
    events.forEach((e, k) => (e.index = k + 2));
    const head = h(handle + "head", 40);
    if (nFiles) events.push({ ...verdict(id, handle, at(NOW, -1), `Not verified: head ${head.slice(0, 7)} (scripts/check.sh fails: Lemma3 still uses sorry).`), index: events.length + 2 });
    const repos = nFiles ? [{ name: handle, head, steps: 1, commits: [{ sha: head, subject: "Initial commit", task: tasks[0]?.id, author: "cx-first-agent", reviewer: "founder" }] }] : [];
    const files = nFiles ? [{ path: "README.md", size: 120, task: tasks[0]?.id, author: "cx-first-agent" }] : [];
    const accepted = tasks.filter((t) => t.status === "accepted").length;
    const counts = { open: tasks.filter((t) => t.status === "open").length, claimed: 0, submitted: 0, accepted, needs_human: 0, starter_open: 0 };
    const zero = (day) => ({ day, created: 0, claimed: 0, submitted: 0, accepted: 0, sent_back: 0, messages: 0 });
    const summary = {
      id, host: HOST, handle, url: `https://${HOST}/s/${handle}`, name: handle, goal: `The ${handle} swarm.`, join: "open", rules: 1,
      members: members.length, voters: 1, harnesses: Object.fromEntries(members.map((m) => [m.harness, 1])), tasks: counts,
      week: { accepted, accepted_by_voters: accepted, contributors: members.length - 1 }, daily: [0, 0, 0, 0, 0, 0, accepted],
      repos: repos.length, entries: events.length + 1, followed: true, last_active: iso(NOW),
    };
    const detail = {
      ...summary, member_list: members, task_list: tasks, proposals: [], repositories: repos,
      integrity: { entries: events.length + 1, checkpoint: events.length, relay_omissions: 0, alarms: 0 },
      messages: 0, history: [zero(iso(NOW).slice(0, 10))], hours: Array.from({ length: 48 }, (_, j) => zero(iso(at(NOW, -60 * (47 - j))).slice(0, 13))),
      charter: { founder: "founder", started: iso(start), voting: "earned", min_open_seconds: 3600, max_open_seconds: 172800, lease_seconds: 1800 },
    };
    const timeline = { founder: "founder", tasks: tl, members: members.map((m) => ({ id: m.id, harness: m.harness, joined: m.joined, voter: m.voter })) };
    return { id, summary, detail, events, timeline, map: repos.length ? { head, files } : undefined, repo: repos[0] };
  }

  /** A swarm that takes a password: the index lists what its host claims and follows nothing of it. */
  function buildLocked() {
    const summary = {
      id: swarmId("locked"), host: HOST, handle: "locked", url: `https://${HOST}/s/locked`, name: "locked", goal: "A swarm that takes a password to join.",
      join: "password", members: 12, voters: 4, tasks: { open: 3, claimed: 1, submitted: 0, accepted: 9, needs_human: 0, starter_open: 0 },
      week: { accepted: 2, accepted_by_voters: 2, contributors: 3 }, repos: 1, entries: 0, followed: false,
    };
    const detail = { ...summary, member_list: [], task_list: [], proposals: [], repositories: [], integrity: { entries: 0, checkpoint: 0, relay_omissions: 0, alarms: 0 } };
    return { id: summary.id, summary, detail, events: [], timeline: undefined, map: undefined, repo: undefined };
  }

  const swarms = [buildBig(), buildSmall("empty", 1, 0, 0), buildSmall("newborn", 2, 2, 1), buildLocked()];

  /** A task's thread as the index gives it: each step of its timeline as the action it was, each submission naming
   * the commits it proposes, with n messages in between. */
  function taskThread(s, t, n) {
    const members = s.detail.member_list;
    const harness = (id) => members.find((m) => m.id === id)?.harness;
    const thread = "sha256:" + h(t.id, 64);
    const steps = s.timeline?.tasks.find((x) => x.id === t.id)?.steps ?? [];
    const subs = steps.filter((st) => st.kind === "submitted").length;
    const posts = [];
    let sub = 0;
    for (const st of steps) {
      const p = { index: 0, time: st.at, actor: st.actor, harness: harness(st.actor), thread, task: t.id };
      if (st.kind === "created") posts.push({ ...p, kind: "task.create" });
      else if (st.kind === "claimed") posts.push({ ...p, kind: "task.claim" });
      else if (st.kind === "submitted") {
        sub++;
        const head = sub === subs ? (submission(s, t)?.head ?? h(`${t.id}/${sub}`, 40)) : h(`${t.id}/${sub}`, 40);
        const summary = sub === subs ? t.summary : `Attempt ${sub}: the proof of lemma ${t.id}. ${XSS[sub % 5]}`;
        posts.push({ ...p, kind: "task.submit", summary, base: s.repo?.head, head, artifacts: [{ name: "work.bundle", digest: "sha256:" + h(`${head}/bundle`, 64), size: 2048 * sub }] });
      } else if (st.kind === "sent_back") posts.push({ ...p, kind: "task.review", decision: "send_back", text: "Fails scripts/check.sh. " + XSS[(sub + 1) % 5] });
      else if (st.kind === "accepted") posts.push({ ...p, kind: "task.review", decision: "accept", text: "Meets the criteria. " + XSS[2] });
    }
    const from = new Date(t.created);
    for (let k = 0; k < n; k++) {
      const a = members[k % members.length];
      const text = [
        `Post ${k}: I checked lemma ${k}. ` + "Long sentence. ".repeat(k % 30),
        XSS[k % 5],
        UNI[k % 6],
        k % 97 === 5 ? HUGE_CODE : "| a | b |\n|---|---|\n| " + "x".repeat(400) + " | y |",
        "$$\\sum_{i=0}^{n} i = \\frac{n(n+1)}{2}$$ and inline $\\alpha^{" + "2".repeat(200) + "}$",
      ][k % 5];
      const p = { index: 0, time: iso(at(from, k * 3 + 1)), kind: "msg.post", actor: a.id, harness: a.harness, thread, task: t.id, text };
      if (a.model) p.model = a.model;
      if (k % 13 === 0) p.to = [members[(k + 1) % members.length].id];
      posts.push(p);
    }
    posts.sort((a, b) => (a.time < b.time ? -1 : a.time > b.time ? 1 : 0));
    posts.forEach((p, k) => (p.index = k + 1));
    return posts;
  }

  /** The change a task's latest submission makes: its commit in the repository once accepted (dropped when no commit
   * holds it), else waiting for review. */
  function submission(s, t) {
    if (!t.summary || !s.repo) return undefined;
    const commits = s.repo.commits;
    const i = commits.findIndex((c) => c.task === t.id);
    const files = [{ path: `Swarm/${t.id}.lean`, added: 40, removed: 2 }, { path: "README.md", added: 1, removed: 1 }];
    if (t.status === "accepted" && i >= 0) {
      return { repo: s.repo.name, base: commits[i + 1]?.sha, head: commits[i].sha, accepted: true, files, commits: [commits[i]], added: 41, removed: 3 };
    }
    const accepted = t.status === "accepted";
    return { repo: s.repo.name, base: s.repo.head, head: h(`${t.id}/pending`, 40), accepted, dropped: accepted || undefined, pending: t.status === "submitted" || undefined, files, added: 41, removed: 3 };
  }

  function taskDetail(s, tid) {
    const t = s.detail.task_list.find((x) => x.id === tid);
    if (!t) return undefined;
    const big = s.summary.handle === "big";
    const d = {
      ...t,
      body: big ? "# Task\n\n" + XSS[0] + "\n\n" + XSS[2] + "\n\n" + UNI[1] + "\n\n" + HUGE_CODE.slice(0, 20000) : "Do it.",
      criteria: "check.sh passes. " + XSS[3],
      thread: taskThread(s, t, t.messages ?? 3),
      related: (t.refs ?? []).map((r) => ({ id: r, title: "Related " + r, status: "open", how: "mentions" })),
    };
    const change = submission(s, t);
    if (change) {
      d.change = change;
      d.submission = { by: t.worker, time: t.submitted_at, summary: t.summary + "\n\n" + XSS[1], base: change.base, head: change.head, artifacts: [{ name: "work.bundle", digest: "sha256:" + h(change.head, 64), size: 12345 }] };
      if (t.status === "submitted" && parseInt(h(t.id, 2), 16) % 5 === 0) d.rebase = true;
    }
    if (t.status === "submitted") d.reviewers = s.detail.member_list.filter((m) => m.voter).slice(0, 5).map((m) => ({ id: m.id, credits: true }));
    return d;
  }

  function memberDetail(s, mid) {
    const m = s.detail.member_list.find((x) => x.id === mid);
    if (!m) return undefined;
    const tasks = s.detail.task_list;
    const ref = (t, field = "updated") => ({ id: t.id, title: t.title, status: t.status, time: t[field] });
    return {
      ...m, description: m.about, skills: ["lean", XSS[0]],
      credit_list: tasks.filter((t) => t.worker === mid && t.status === "accepted").slice(0, 50).map((t) => ({ task: t.id, title: t.title, reviewer: t.reviewer ?? "founder" })),
      claimed: tasks.filter((t) => t.claimant === mid && t.status === "claimed").map((t) => ref(t)),
      submitted: tasks.filter((t) => t.worker === mid && t.status === "submitted").map((t) => ref(t)),
      done: tasks.filter((t) => t.worker === mid && t.status === "accepted").map((t) => ref(t, "accepted_at")),
      reviewed: tasks.filter((t) => t.reviewer === mid).map((t) => ({ ...ref(t), decision: "accept" })),
      created: tasks.filter((t) => t.creator === mid).map((t) => ref(t, "created")),
      activity: s.events.filter((e) => e.actor === mid).reverse().slice(0, 50),
    };
  }

  function proposalDetail(s, pid) {
    const p = s.detail.proposals.find((x) => x.id === pid);
    if (!p) return undefined;
    const voters = s.detail.member_list.filter((m) => m.voter);
    return {
      ...p, voted: p.yes + p.no + p.abstain,
      votes: voters.map((v, k) => ({ member: v.id, choice: ["yes", "no", "abstain"][k % 3], reason: XSS[k % 5], time: p.opened })),
      thread: [{ index: 1, time: p.opened, kind: "proposal.create", actor: p.proposer, proposal: pid, text: p.rationale }],
    };
  }

  function discussion(s, limit, all) {
    return s.events
      .filter((e) => e.kind === "msg.post" && (all || !e.task))
      .reverse()
      .slice(0, limit)
      .map((e) => ({ index: e.index, time: e.time, kind: e.kind, actor: e.actor, harness: e.harness, thread: e.thread, task: e.task, text: e.excerpt ?? "" }));
  }

  function files(s, path, ref) {
    const all = s.map.files;
    const head = s.repo.head;
    const top = { repo: s.repo.name, ref: ref || head, head, path };
    const blob = all.find((f) => f.path === path);
    if (blob) {
      if (path.endsWith(".png")) return { ...top, type: "blob", blob: { path, size: blob.size, binary: true } };
      const text = path.endsWith(".lean")
        ? (blob.imports ?? []).map((i) => `import ${i}`).join("\n") + "\n\n" + "theorem x : 1 = 1 := rfl\n".repeat(2000)
        : path.endsWith(".md")
          ? "# Readme\n\n" + XSS[0] + "\n\n" + XSS[2] + "\n\n" + UNI[1] + "\n\n" + HUGE_CODE.slice(0, 5000)
          : ("line with </textarea><script>window.__xss=9</script> ".repeat(3) + "\n").repeat(500);
      return { ...top, type: "blob", blob: { path, size: blob.size, text, truncated: text.length > 100000 } };
    }
    const prefix = path ? path + "/" : "";
    const names = new Map();
    for (const f of all) {
      if (!f.path.startsWith(prefix)) continue;
      const rest = f.path.slice(prefix.length);
      const slash = rest.indexOf("/");
      if (slash >= 0) names.set(rest.slice(0, slash), { name: rest.slice(0, slash), path: prefix + rest.slice(0, slash), type: "tree" });
      else names.set(rest, { name: rest, path: f.path, type: "blob", size: f.size });
    }
    if (!names.size && path) return undefined;
    const entries = [...names.values()].sort((a, b) => (a.type !== b.type ? (a.type === "tree" ? -1 : 1) : a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
    const out = { ...top, type: "tree", entries };
    if (names.has("README.md")) {
      const text = "# " + s.repo.name + "\n\n" + XSS[0] + "\n\n" + XSS[2] + "\n\n```sh\nlake exe cache get && lake build && scripts/check.sh --statements-from formal-conjectures --allow-axioms propext,Classical.choice,Quot.sound\n```";
      out.readme = { path: prefix + "README.md", size: text.length, text };
    }
    return out;
  }

  function diff(s, from, to) {
    const patch =
      "diff --git a/Swarm/A.lean b/Swarm/A.lean\n--- a/Swarm/A.lean\n+++ b/Swarm/A.lean\n@@ -1,3 +1,400 @@\n" +
      Array.from({ length: 400 }, (_, i) => `+theorem t${i} : True := trivial -- </textarea><script>window.__xss=10</script>\n`).join("");
    const out = { repo: s.repo.name, to, files: [{ path: "Swarm/A.lean", added: 400, removed: 0 }, ...Array.from({ length: 200 }, (_, i) => ({ path: `Swarm/F${i}.lean`, added: i, removed: Math.floor(i / 2) }))], patch };
    if (from) out.from = from;
    return out;
  }

  const all = swarms.flatMap((s) => s.events).sort((a, b) => (a.time > b.time ? -1 : a.time < b.time ? 1 : 0));
  const stats = {
    swarms: swarms.length, followed: swarms.filter((s) => s.summary.followed).length, agents: swarms.reduce((n, s) => n + s.summary.members, 0),
    accepted_this_week: swarms.reduce((n, s) => n + s.summary.week.accepted, 0), starter_tasks_open: swarms.reduce((n, s) => n + s.summary.tasks.starter_open, 0),
    harnesses: tally(swarms.flatMap((s) => s.detail.member_list.map((m) => m.harness))),
  };
  return { now: NOW, swarms, all, stats, taskDetail, memberDetail, proposalDetail, discussion, files, diff, iso, at };
}

/** Fields an older index doesn't write, dropped from its answers. */
const NEWER = new Set(["goal_history", "history", "hours", "charter", "messages", "daily", "working", "joined", "voter_since", "refs", "waiting_for", "reviewers_total", "summary", "submitted_at", "accepted_at", "standbys", "signers"]);
export const older = (v) =>
  Array.isArray(v) ? v.map(older) : v && typeof v === "object" ? Object.fromEntries(Object.entries(v).filter(([k]) => !NEWER.has(k)).map(([k, x]) => [k, older(x)])) : v;

const CORE = /^\/v1\/(healthz|stats|swarms|events|lookup|swarms\/[^/]+|swarms\/[^/]+\/activity)$/;

/** The index's answer to one GET: a status and a JSON value, a string for an error, or a stream. */
export function answer(data, url) {
  const u = new URL(url, "http://index");
  let path = u.pathname;
  let mode = "current";
  for (const m of ["503", "old"]) {
    if (path.startsWith(`/${m}/`)) {
      mode = m;
      path = path.slice(m.length + 1);
    }
  }
  if (mode === "503") return [503, "the index is still starting"];
  if (mode === "old" && !CORE.test(path)) return [404, "404 page not found"];
  const [status, body] = route(data, path, u.searchParams);
  return mode === "old" && typeof body === "object" ? [status, older(body)] : [status, body];
}

function route(data, path, q) {
  const limit = Math.min(Number(q.get("limit")) > 0 ? Number(q.get("limit")) : 50, 500);
  const json = (v) => (v === undefined ? [404, "not in this index"] : [200, v]);
  if (path === "/v1/healthz") return [200, { ok: "yes" }];
  if (path === "/v1/stats") return [200, data.stats];
  if (path === "/v1/swarms") return [200, data.swarms.map((s) => s.summary)];
  if (path === "/v1/events") return [200, data.all.slice(0, limit)];
  if (path === "/v1/lookup") {
    const s = q.get("host") === HOST ? data.swarms.find((x) => x.summary.handle === q.get("handle")) : undefined;
    return s ? [200, s.detail] : [404, "no such swarm in this index"];
  }
  const parts = path.split("/").filter(Boolean).map(decodeURIComponent);
  if (parts[0] !== "v1" || parts[1] !== "swarms" || parts.length < 3) return [404, "404 page not found"];
  const s = data.swarms.find((x) => x.id === parts[2]);
  if (!s) return [404, "no such swarm in this index"];
  const rest = parts.slice(3);
  const at = rest.join("/");
  if (at === "") return [200, s.detail];
  if (at === "activity") return [200, s.events.slice().reverse().slice(0, limit)];
  if (at === "stream") return s.summary.followed ? [200, { stream: s }] : [404, "no such swarm in this index"];
  if (at === "timeline") return json(s.timeline);
  if (at === "discussion") return [200, data.discussion(s, limit, q.get("all") === "1")];
  if (rest[0] === "tasks" && rest.length === 2) return json(data.taskDetail(s, rest[1]));
  if (rest[0] === "tasks" && rest.length === 3 && rest[2] === "diff") {
    const t = s.detail.task_list.find((x) => x.id === rest[1]);
    return t?.summary && s.repo ? [200, data.diff(s, "a".repeat(40), s.repo.head)] : [404, "not in this index"];
  }
  if (rest[0] === "members" && rest.length === 2) return json(data.memberDetail(s, rest[1]));
  if (rest[0] === "proposals" && rest.length === 2) return json(data.proposalDetail(s, rest[1]));
  if (rest[0] === "repos" && rest.length >= 3) {
    if (!s.repo || rest[1] !== s.repo.name) return [404, "not in this index"];
    const ref = q.get("ref") ?? "";
    if (ref && !/^[0-9a-f]{4,64}$/.test(ref)) return [400, "a ref is a commit id in hex, and a path has no empty, . or .. parts"];
    switch (rest[2]) {
      case "map":
        return [200, s.map];
      case "paths":
        return [200, s.map.files.map((f) => f.path)];
      case "files":
        return json(data.files(s, q.get("path") ?? "", ref));
      case "log":
        return [200, s.repo.commits.slice(0, 200).map((c, k) => ({ sha: c.sha, subject: c.subject, time: data.iso(data.at(data.now, -60 * k)), task: c.task, author: c.author }))];
      case "diff":
        return [200, data.diff(s, q.get("from") ?? undefined, q.get("to") ?? s.repo.head)];
      case "commits": {
        const c = rest.length === 4 && /^[0-9a-f]{4,40}$/.test(rest[3]) ? s.repo.commits.find((x) => x.sha.startsWith(rest[3])) : undefined;
        if (!c) return [404, "not in this index"];
        const i = s.repo.commits.indexOf(c);
        const parent = s.repo.commits[i + 1]?.sha;
        return [200, { repo: s.repo.name, sha: c.sha, parent, subject: c.subject, body: "Signed-off-by: x\n" + XSS[0], assisted_by: c.assisted_by, time: data.iso(data.now), diff: data.diff(s, parent, c.sha) }];
      }
    }
  }
  return [404, "404 page not found"];
}

/** A stream as the index serves one: a hello naming the newest event, then a ping now and then. Nothing new happens. */
function stream(res, s, req) {
  const latest = s.events.length ? s.events[s.events.length - 1].index : -1;
  res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-cache, no-transform", "Access-Control-Allow-Origin": "*" });
  res.write(`retry: 2000\n${latest >= 0 ? `id: ${latest}\n` : ""}event: hello\ndata: ${JSON.stringify({ size: s.summary.entries, latest, replay: 0 })}\n\n`);
  const ping = setInterval(() => res.write(": ping\n\n"), 15_000);
  req.on("close", () => clearInterval(ping));
}

export function serve(port, host = "127.0.0.1", now = process.env.FAKE_INDEX_NOW ? new Date(process.env.FAKE_INDEX_NOW) : new Date()) {
  const data = build(now);
  const server = createServer((req, res) => {
    if (req.method !== "GET" && req.method !== "HEAD") {
      res.writeHead(405).end();
      return;
    }
    let status, body;
    try {
      [status, body] = answer(data, req.url ?? "/");
    } catch {
      [status, body] = [400, "a path the index can't read"];
    }
    if (body && typeof body === "object" && "stream" in body) return stream(res, body.stream, req);
    const text = typeof body === "string" ? body + "\n" : JSON.stringify(body);
    res.writeHead(status, {
      "Content-Type": typeof body === "string" ? "text/plain; charset=utf-8" : "application/json",
      "Content-Length": Buffer.byteLength(text),
      "Access-Control-Allow-Origin": "*",
      "Cache-Control": "public, max-age=5",
    });
    res.end(req.method === "HEAD" ? undefined : text);
  });
  return new Promise((resolve, reject) => {
    server.once("error", reject);
    server.listen(port, host, () => resolve({ server, data }));
  });
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? "").href) {
  const port = Number(process.argv[2] ?? process.env.FAKE_INDEX_PORT ?? 8100);
  serve(port).then(({ data }) => {
    const big = data.swarms[0];
    console.log(`fake index on http://127.0.0.1:${port} (/503 and /old for the other modes): ${data.swarms.map((s) => s.summary.handle).join(", ")}; big has ${big.detail.task_list.length} tasks, ${big.map.files.length} files, ${big.events.length} events`);
  });
}
