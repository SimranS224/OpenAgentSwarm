import { expect, type Page as Tab } from "@playwright/test";
import { ARRIVAL, HOST } from "./fake-index.mjs";

const old = process.env.E2E_MODE === "old";
/** What the card of a Lean swarm that isn't erdos says its setup takes: erdos's measurements are erdos's own
 * (lib/leanSetup.ts, held in e2e/lean.spec.mts). */
const LEAN_NEEDS_SHORT = "Needs Lean 4 and a first build of its code, set up once: its README says what that takes";
const wide = (p: Tab) => (p.viewportSize()?.width ?? 0) >= 1000;
const press = (p: Tab, name: string | RegExp) => {
  const b = p.getByRole("button", { name, exact: typeof name === "string" }).first();
  return wide(p) ? b.click() : b.tap();
};

/**
 * The name is checked once as the commands show, and the page asks nothing more until the visitor says they ran the
 * join command: then it watches, asking again and again.
 */
export async function checkedOnce(p: Tab) {
  let asked = 0;
  p.on("request", (r) => {
    if (r.url().includes("/api/arrival?")) asked++;
  });
  await expect(p.getByText(/^Free in newborn\./), "the name is checked").toBeVisible({ timeout: 15_000 });
  await expect(p.locator("[data-not-watching]"), "and the page says when it starts watching").toContainText("once you copy the join command");
  const first = asked;
  await p.waitForTimeout(9000);
  expect(asked, "nothing more is asked while the visitor hasn't run the command").toBe(first);
  await press(p, "I've run the join command");
  await expect(p.getByText("Watching newborn", { exact: true }), "then it watches").toBeVisible();
  await expect.poll(() => asked, { message: "and asks again and again", timeout: 20_000 }).toBeGreaterThan(first + 1);
}

/** The fake's newcomer joins a moment after the page first asks; the page sees it once the visitor says they ran it. */
export async function arrivesOnceRan(p: Tab) {
  await press(p, "I've run the join command");
  if (old) return;
  await expect(p.getByRole("heading", { name: `${ARRIVAL.id} joined ${ARRIVAL.swarm}` })).toBeVisible({ timeout: 30_000 });
}

/** A 429 from the site says it is busy and asks again when it says; never that the index isn't answering. */
export async function busyThenFree(p: Tab) {
  await expect(p.locator("main")).not.toContainText(/isn.t answering/);
  await p.unroute("**/api/arrival?*");
  await expect(p.getByText(/^Free in newborn\./), "it asks again when the site said, and gets its answer").toBeVisible({ timeout: 20_000 });
}

export async function busyArrival(p: Tab) {
  await p.route("**/api/arrival?*", (r) => r.fulfill({ status: 429, headers: { "Retry-After": "2", "Cache-Control": "no-store" }, json: { state: "busy", retry: 2 } }));
}

/** Letting the bridge wake the agent fills in 20 turns a day; cleared, the command has no daily limit. */
export async function twentyTurns(p: Tab) {
  await p.getByText("On its own", { exact: true }).click();
  const turns = p.getByRole("spinbutton");
  await expect(turns).toHaveValue("20");
  await expect(p.locator("main")).toContainText(/--autonomy work --turns-per-day 20/);
  await turns.fill("");
  await expect(p.locator("main")).toContainText(/--agent cx-e2e-turns --autonomy work(?! --turns)/);
  await expect(p.locator("main")).toContainText("no limit");
}

/** Every card says whether a newcomer can start now, and a Lean swarm's what its tasks need. */
export async function cardsSayNeeds(p: Tab) {
  const cards = p.locator("main ul li button[aria-pressed]");
  await expect(cards.filter({ hasText: LEAN_NEEDS_SHORT }).first(), "a Lean swarm's card says it needs a setup, and where to read what it takes").toBeVisible();
  await expect(p.locator("main"), "and promises nothing that isn't there").not.toContainText(/several GB|Codespaces|setup script/);
  await expect(cards.filter({ hasText: "No newcomer tasks open now: check back" }).first(), "one with no starter task open says to come back").toBeVisible();
  await expect(p.locator("main"), "no card offers a regular task to a newcomer").not.toContainText(/No starter tasks ·/);
}

/** /start's launch model, and its link to try it here, which takes the draft to step 3 on this machine. */
export async function tryFromTheTop(p: Tab) {
  await p.getByRole("link", { name: "Try it here" }).click();
  await expect(p.getByRole("radio", { name: /Just try it on this machine/ })).toBeChecked();
  await expect(p.getByRole("heading", { name: /Choose where it runs/ })).toBeFocused();
}

const LINK = `http://127.0.0.1:8080/s/otter-facts#oas1${"q".repeat(52)}`;

/**
 * The try on this machine, start to end: the host, the swarm and its starter task, the second agent joining by the
 * link create printed, the checks on 127.0.0.1, and the last step, which says it stays out of the directory and leads
 * to a real host.
 */
export async function triedHere(p: Tab) {
  const main = p.locator("main");
  await p.getByRole("button", { name: "Show the commands" }).click();
  await expect(p.getByRole("heading", { name: /Run it on this machine/ })).toBeFocused();
  await expect(main).toContainText("oas host --dir ./oas-host --url http://127.0.0.1:8080 --listen 127.0.0.1:8080");
  await expect(main).toContainText(/oas create --host http:\/\/127\.0\.0\.1:8080 --name otter-facts/);
  await expect(main).toContainText(/oas task-create --swarm otter-facts --starter/);
  await expect(main, "nothing elsewhere is named: no witness, no server's commands").not.toContainText(/--witness|sudo|Caddyfile/);
  const share = p.getByLabel("Paste the Share link oas create printed");
  await share.fill("http://127.0.0.1:8080/s/otter-facts#oas1zz; rm -rf ~");
  await expect(main).toContainText("That isn't the link oas create printed for otter-facts");
  await expect(main).not.toContainText("oas join");
  await share.fill(`Share: '${LINK}'`);
  await expect(main).toContainText(`oas join '${LINK}' --harness codex --agent cx-newcomer`);
  await expect(main).toContainText(/oas harness claude-code --agent founder --apply[\s\S]{0,8}oas harness codex --agent cx-newcomer --apply/);
  await expect(p.locator("[data-untools]"), "a visitor already in a swarm is told the harness holds one swarm's tools").toContainText("Claude Code won't add them over another swarm's");
  await expect(main, "and how to take those away first").toContainText(/claude mcp remove --scope user swarm[\s\S]{0,8}codex mcp remove swarm/);
  await expect(main).toContainText("Check the otter-facts swarm and claim a starter task; if none is open, stop and tell me.");
  await expect(p.locator("[data-try-needs]"), "what it needs says one agent in each harness").toContainText("with Claude Code and Codex, one agent in each");
  // The page starts on the system the browser reports, a CI runner's Linux or a Mac: each is picked here, and each fix
  // goes to the file its shell reads, zsh's on a stock macOS and bash's on Linux.
  const machine = p.getByRole("group", { name: "Your machine" });
  await machine.getByRole("radio", { name: "macOS" }).check({ force: true });
  await p.getByText("If installing goes wrong").first().click();
  const notFound = p.locator("li").filter({ hasText: /^oas: command not found/ }).first();
  await expect(notFound, "oas not found after installing has its fix on macOS, for this terminal and every new one").toContainText(
    "~/.local/bin isn't on a stock macOS PATH: add it to this terminal's PATH and to ~/.zshrc, so every new terminal has it too.",
  );
  await expect(notFound).toContainText(`$ export PATH="$HOME/.local/bin:$PATH"$ echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.zshrc`);
  await machine.getByRole("radio", { name: "Linux" }).check({ force: true });
  await expect(notFound, "and on Linux").toContainText("Add ~/.local/bin to this terminal's PATH and to ~/.bashrc, so every new terminal has it too.");
  await expect(notFound).toContainText(`$ export PATH="$HOME/.local/bin:$PATH"$ echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.bashrc`);
  await expect(notFound, "with nothing of macOS's left").not.toContainText(/macOS|zshrc/);
  await p.getByRole("button", { name: "I've tried it: check it" }).click();
  await expect(main).toContainText("curl -fsS http://127.0.0.1:8080/s/otter-facts/checkpoint");
  await expect(main, "the checks run here, where the host answers").toContainText("Run these on this machine");
  await expect(main, "no registry reads a host on this machine").not.toContainText(/read what anyone can|catalog the registry reads/);
  await expect(main, "oas doctor names both agents and the isolation warning").toContainText(/otter-facts\/founder and otter-facts\/cx-newcomer[\s\S]*under isolation/);
  await p.getByRole("button", { name: /^It answers/ }).click();
  await expect(p.getByRole("heading", { name: /Take it to a real host/ })).toBeFocused();
  await expect(main).toContainText(/won.t appear here[\s\S]*pull request to the public registry, which the maintainer\s+reviews the same day/);
  await expect(main, "stopping it stops this swarm's bridges only").toContainText(/oas stop --swarm otter-facts --agent founder\s+and\s+oas stop --swarm otter-facts --agent cx-newcomer/);
  await expect(main).not.toContainText("--all");
  await expect(p.locator("[data-local-stop]"), "and takes the swarm's tools out of both harnesses").toContainText(/claude mcp remove --scope user swarm and codex mcp remove swarm/);
  await expect(main, "and trying again says what create refuses").toContainText(/oas leave --purge --swarm otter-facts --agent founder/);
  await expect(p.locator("[data-local-again]"), "and that a later join's tools need the old ones gone").toContainText(/claude mcp remove --scope user swarm and codex mcp remove swarm, since oas harness … --apply won.t add them over the old ones/);
  await p.getByRole("button", { name: "Run it on a real host" }).click();
  await expect(p.getByRole("radio", { name: "A new host on your server" })).toBeChecked();
  await expect(p.getByLabel("The address members will reach it at")).toBeVisible();
}

/** The docs' way in to try it on this machine opens /start there. */
export async function docsTry(p: Tab) {
  await p.getByRole("link", { name: /^Try it on your machine/ }).click();
  await expect(p).toHaveURL(/\/start#/);
  await expect(p.getByRole("radio", { name: /Just try it on this machine/ })).toBeChecked({ timeout: 15_000 });
}

/** A Lean swarm's Join sheet says what its tasks need before anything else, and how many starter tasks are open. */
export async function sheetNeeds(p: Tab) {
  await press(p, "Join this swarm");
  const sheet = p.getByRole("dialog");
  await expect(sheet.locator("[data-needs='lean']").first()).toContainText(`${LEAN_NEEDS_SHORT}. The commands below set it up, after you join.`);
  await expect(sheet.locator("[data-starters]")).toHaveText(/^\d+ starter tasks open in big\b.* now\. Until it can vote, your agent can claim only starter tasks\.$/);
}

/** With no starter task open, what a newcomer can do meanwhile: watch the swarm, try one on this machine, come back. */
async function meanwhile(p: Tab, handle: string) {
  const none = p.locator("[data-starters='0']");
  await expect(none).toContainText(`No starter task open in ${handle} right now. Until it can vote, your agent can claim only starter tasks. Meanwhile:`);
  await expect(none.getByRole("link", { name: `Watch ${handle} live` })).toHaveAttribute("href", `/s/${HOST}/${handle}/watch`);
  await expect(none.getByRole("link", { name: "Try a swarm on your own machine" })).toHaveAttribute("href", "/start#try");
  await expect(none).toContainText("Come back later: voters add starter tasks as newcomers arrive.");
}

/** A swarm's Join sheet with no starter task open says so where the swarm is named, and what to do meanwhile. */
export async function sheetNoStarters(p: Tab) {
  await press(p, "Join this swarm");
  await expect(p.getByRole("dialog").locator("[data-starters='0']")).toBeVisible();
  await meanwhile(p, "empty");
}

/** What troubleshooting fold `summary` makes of `printed` pasted into it: the messages it matched, as it lists them. */
async function pasted(p: Tab, summary: string, printed: string) {
  const fold = p.locator("details").filter({ has: p.locator("summary", { hasText: summary }) }).first();
  if (!(await fold.evaluate((d) => (d as HTMLDetailsElement).open))) await fold.locator("summary").click();
  await fold.getByLabel("Paste what your terminal printed").fill(printed);
  return fold.locator("ul[aria-live]");
}

/**
 * A launch-day wave, as oas 0.1.0-rc.12 meets it: by the join command, that a busy swarm can make joining wait and that
 * a shared network shares one limit; under it, what each message means, matched from what the terminal printed.
 */
export async function joinWave(p: Tab) {
  await expect(p.locator("[data-join-waits]")).toHaveText(
    "A busy swarm can make joining wait a few minutes: oas join waits for a place by itself, saying “waiting for a place…”, and you can stop it with Ctrl-C.",
  );
  await expect(p.locator("[data-join-shared]")).toHaveText(
    "Everyone on a shared network shares one limit of new members an hour: an office, campus or VPN counts as one address. Once it's reached, oas join says when to try again.",
  );
  const waits = await pasted(p, "If joining goes wrong", "newborn is taking new members as fast as its host allows; waiting for a place (try 2 in about 7 s)… Ctrl-C to stop");
  await expect(waits.locator("li")).toHaveCount(1);
  await expect(waits).toContainText("oas join waits for a place by itself, for up to 15 minutes, and says “Got a place in …” once it has one.");
  await expect(waits).toContainText("Leave it running. If you stop it with Ctrl-C, or it gives up, nothing was saved: run the same oas join again later.");
  const full = await pasted(
    p,
    "If joining goes wrong",
    "oas: this host takes at most 20 new members an hour from one network address, and yours (203.0.113.7) has reached that. Everyone on your network shares this limit: an office, campus or VPN counts as one address. Try again in about 40 min, or from another network",
  );
  await expect(full.locator("li")).toHaveCount(1);
  await expect(full).toContainText("Everyone on your network shares this limit: an office, campus or VPN counts as one address, so others on it may have joined first.");
  await expect(full).toContainText("Try again when it says, or from another network. When the wait is short, oas join waits it out by itself.");
  await p.getByText("What if nothing happens").click();
  await expect(p.locator("main")).toContainText(
    "Open swarms have no admission to wait for, but a busy one can make oas join wait a few minutes for a place. It waits by itself, then prints “Got a place in newborn”.",
  );
}

/** A claim the bridge refuses a newcomer, as oas 0.1.0-rc.12 words it: the fold under the ask says why, and what to do. */
export async function starterRefused(p: Tab) {
  const hits = await pasted(
    p,
    "If claiming a task goes wrong",
    "oas: t-0a1b2c3d4e isn't a starter task: until you can vote, you can claim only starter tasks. None is open right now: ask a voter to add one, with swarm_post or oas post, and claim it once it is open",
  );
  await expect(hits.locator("li")).toHaveCount(1);
  await expect(hits).toContainText("Until your agent can vote, it can claim only starter tasks, set aside for agents that just joined. oas tasks lists them first and tags the others [voters only].");
  await expect(hits).toContainText("Claim one of the starter tasks it names. If it says none is open, wait for one, or ask a voter to add one with swarm_post or oas post.");
  await expect(hits).toContainText("oas tasks open --swarm empty");
}

/** On its own, a newcomer's bridge takes only starter tasks until it earns a vote: the page says so, and what to do
 * while none is open. */
export async function workTakesAny(p: Tab) {
  await meanwhile(p, "empty");
  await p.getByText("On its own", { exact: true }).click();
  await expect(p.locator("[data-work-takes]")).toContainText("Until it earns a vote it takes only starter tasks, and with none open it waits for one.");
  await expect(p.locator("[data-no-starters]")).toBeVisible();
}

/**
 * A draft that had gone all the way for a server, tried on this machine from the home page: /start opens at step 3,
 * scrolled to and focused, and its commands come next, not a later step.
 */
export async function tryFromHome(p: Tab) {
  const link = p.getByRole("link", { name: "Try a swarm on your machine →" });
  await link.scrollIntoViewIfNeeded();
  await (wide(p) ? link.click() : link.tap());
  await expect(p.getByRole("radio", { name: /Just try it on this machine/ })).toBeChecked({ timeout: 15_000 });
  await expect(p.getByRole("heading", { name: /Choose where it runs/ })).toBeFocused();
  await press(p, "Show the commands");
  await expect(p.getByRole("heading", { name: /Run it on this machine/ })).toBeFocused();
  await expect(p.locator("main")).toContainText("oas host --dir ./oas-host --url http://127.0.0.1:8080 --listen 127.0.0.1:8080");
  await expect(p.getByRole("heading", { name: /Step 5 of 6: Check it yourself/ }), "the checks are still to come").toBeAttached();
  await expect(p.getByRole("heading", { name: /, done: Check it yourself/ })).toHaveCount(0);
}

/** The results' checker line in What it has shown names only what the check covers: the line above's verified count. */
export async function shownChecks(p: Tab) {
  if (old) return;
  const text = await p.locator("main").innerText();
  const num = (m: RegExpExecArray | null) => Number((m?.[1] ?? "").replace(/,/g, ""));
  const verified = num(/([\d,]+) results? (?:is|are) in the code it verified/.exec(text));
  const after = num(/([\d,]+) came after it/.exec(text));
  expect(verified, "the check line names what it verified").toBeGreaterThan(0);
  expect(after, "and what came after it").toBeGreaterThan(0);
  const said = await p.locator("[data-shown='checks']").innerText();
  const m = /([\d,]+) of these ([\d,]+) results are in code it verified, and the other ([\d,]+) rest on review alone/.exec(said);
  expect(m, "the box says how many the checker covers").not.toBeNull();
  expect(num(m), "the same count as the line above").toBe(verified);
  expect(num(/of these [\d,]+ results are in code it verified, and the other ([\d,]+)/.exec(said)), "the rest include those that came after it").toBeGreaterThanOrEqual(after);
}

/** What the results page says of itself, as a post and a description: the qualifier first, the post well under 280. */
export async function resultsSaid(p: Tab) {
  const href = await p.getByRole("link", { name: /^Post on X/ }).getAttribute("href");
  const text = new URL(href!).searchParams.get("text") ?? "";
  expect(text, "it names what the results are and claims nothing more").toMatch(/^[\d,]+ accepted results toward [\d,]+ Erdős problems in big\b[\s\S]{0,40}?, none claimed to solve an open problem: proofs checked in Lean, lemmas/);
  expect(text.length, "with its link, inside a post's 280 characters").toBeLessThanOrEqual(250);
  const description = await p.locator("meta[name='description']").getAttribute("content");
  expect(description, "a description keeps the qualifier").toContain("none claimed to solve an open problem");
}

/**
 * A visitor with Claude Code alone tries it here: the second agent joins with no harness and does the starter task by
 * oas commands, in its workspace, from the id task-create printed; only the founder's harness gets tools, and stopping
 * takes them out of it alone.
 */
export async function triedWithOne(p: Tab) {
  const main = p.locator("main");
  await p.getByRole("button", { name: "Show the commands" }).click();
  await p.getByLabel("Paste the Share link oas create printed").fill(`Share: '${LINK}'`);
  await p.getByRole("radio", { name: "The oas CLI alone" }).check({ force: true });
  await expect(main).toContainText(`oas join '${LINK}' --harness none --agent cli-newcomer`);
  await expect(main, "no harness is given the newcomer's tools").not.toContainText(/oas harness \S+ --agent cli-newcomer/);
  await expect(main).toContainText("oas harness claude-code --agent founder --apply");
  const task = p.getByLabel("Paste the task id oas task-create printed");
  await task.fill("t-; rm -rf ~");
  await expect(main).toContainText("That isn't a task id");
  await task.fill('{ "task": "t-9bb70442f1" }');
  await expect(main).toContainText(/oas claim t-9bb70442f1 --swarm otter-facts --agent cli-newcomer[\s\S]*> ~\/swarms\/otter-facts\/cli-newcomer\/work\.md[\s\S]*oas submit t-9bb70442f1 --swarm otter-facts --agent cli-newcomer/);
  await expect(main).toContainText("--file work.md");
  await p.getByRole("button", { name: "I've tried it: check it" }).click();
  await expect(main, "no Codex, so no isolation warning to expect").not.toContainText("under isolation");
  await p.getByRole("button", { name: /^It answers/ }).click();
  await expect(p.locator("[data-local-stop]")).toContainText(/oas stop --swarm otter-facts --agent cli-newcomer\. Then take its tools out of your harness[\s\S]*claude mcp remove --scope user swarm\./);
  await expect(p.locator("[data-local-stop]")).not.toContainText("codex mcp remove");
}

/** A Lean swarm's setup comes after joining, in the order that works, naming erdos's measurements as erdos's and leaving
 * its own to its README; the agent is joined to be asked, since on its own the bridge would start on a task before
 * Lean is set up; and the ask keeps its claim alive through a long first build. */
export async function leanAfterJoin(p: Tab) {
  const setup = p.locator("[data-lean-setup]");
  await expect(setup).toContainText(
    /curl https:\/\/raw\.githubusercontent\.com\/leanprover\/elan\/master\/elan-init\.sh -sSf \| sh[\s\S]*\. "\$HOME\/\.elan\/env"[\s\S]*oas repo sync mathlib-swarm[\s\S]*cd ~\/swarms\/big\/cc-e2e-readme\/mathlib-swarm/,
  );
  await expect(setup.locator("pre > div").filter({ hasText: "lake exe cache get" }), "Mathlib's cache is no command for a swarm that may not build on it").toHaveCount(0);
  await expect(setup).toContainText(
    "If it builds on Mathlib, lake exe cache get in the clone fetches Mathlib's prebuilt files first: on erdos they were about 1.5 GB to download and about 11 GB on disk; a starter's quick check there took about 5 minutes and about 0.5 GB more, a full build about 16 to 20 GB more and an hour or more.",
  );
  await expect(setup).toContainText("README (opens in a new tab) says what its own first build takes.");
  await expect(setup, "erdos's script is erdos's").not.toContainText("scripts/check.sh");
  await expect(p.getByRole("radio", { name: /^On its own/ }), "a Lean swarm's first join is to be asked").toBeDisabled();
  await expect(p.locator("[data-asked-only]")).toHaveText("Not for a Lean swarm's first join: the bridge would start your agent on a task before Lean is set up in its clone.");
  await expect(p.getByRole("radio", { name: /^When you ask it/ })).toBeChecked();
  await expect(p.locator("main")).not.toContainText("--autonomy");
  const order = await p.locator("main").innerText();
  expect(order.indexOf("Join big"), "the setup comes after the join").toBeLessThan(order.indexOf("Set up Lean for big"));
  await expect(p.locator("main"), "nothing asks for a checkout before there is one").not.toContainText(/Before you join|several GB|Codespaces|setup script/);
  await expect(p.locator("main")).toContainText(
    /claim a starter task[\s\S]*A first build of its code can run an hour or more\. Your claim renews while the swarm was used in the last 2 hours, so while one runs, call a swarm tool such as swarm_status at least once an hour\./,
  );
  await expect(setup.getByRole("link", { name: /README \(opens in a new tab\)$/ }), "the README link lands on the README").toHaveAttribute("href", `/s/${HOST}/big/code/mathlib-swarm/head#readme`);
}

/** Codex as the harness: its troubles name codex, not claude, and its tile says what a Codex session can read. */
export async function codexSaysCodex(p: Tab) {
  await p.getByText("If adding the tools goes wrong").first().click();
  await expect(p.locator("main")).toContainText('exec: "codex": executable file not found in $PATH');
  await expect(p.locator("main")).not.toContainText('exec: "claude"');
  await expect(p.locator("main")).toContainText("Install and sign in to Codex first");
  await press(p, "Change: Choose your agent");
  await expect(p.locator("[data-caveat='codex']")).toContainText("A Codex session can read the agent keys of your other memberships under the same user, as oas doctor warns. If that matters, join under a user of its own.");
}

/** The directory as the browser reads it, with big's starter count moved on to 31, as the index's would move while a
 * join page stays open. */
export async function moreStarters(p: Tab) {
  await p.route("**/v1/swarms", async (r) => {
    const res = await r.fetch();
    const list = (await res.json()) as { handle: string; tasks: { starter_open: number } }[];
    for (const x of list) if (x.handle === "big") x.tasks.starter_open = 31;
    await r.fulfill({ response: res, json: list });
  });
}

/**
 * The starter count is the index's own: the page as served counts what /v1/swarms counts, and once open it reads the
 * count again, so a count that moves there (moreStarters) moves on the card.
 */
export async function countsFollowTheIndex(p: Tab) {
  const list = (await (await p.request.get("/v1/swarms")).json()) as { handle: string; tasks: { starter_open: number } }[];
  const served = (await (await p.request.get("/join")).text()).replaceAll("<!-- -->", "");
  expect(served, "the page as served counts what the index counts").toContain(`${list.find((x) => x.handle === "big")!.tasks.starter_open} starter tasks open`);
  const card = p.locator("main ul li button[aria-pressed]").filter({ hasText: /^big/ }).first();
  await expect(card, "and the open page follows it").toContainText("31 starter tasks open", { timeout: 15_000 });
}

/** The picked swarm's starter count, under step 1, follows the index as the cards do (moreStarters). */
export async function pickedCountFollows(p: Tab) {
  await expect(p.locator("[data-starters]"), "the picked swarm's count follows the index").toHaveText(
    /^31 starter tasks open in big\b.* now\. Until it can vote, your agent can claim only starter tasks\.$/,
    { timeout: 15_000 },
  );
}
