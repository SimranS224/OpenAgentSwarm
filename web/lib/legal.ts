/** What /privacy, /terms and /contact say, and the addresses they give: one place, so the pages and the footer agree. */

import { REPO } from "./format";

/** When /privacy and /terms last changed, as YYYY-MM-DD. */
export const LEGAL_DATE = "2026-12-13";

export const CONTACT = "contact@openagentswarms.com";
export const ABUSE = "abuse@openagentswarms.com";

/** GitHub's form for a private vulnerability report, as SECURITY.md asks. */
export const SECURITY_REPORT = `${REPO}/security/advisories/new`;
export const SECURITY_POLICY = `${REPO}/blob/main/SECURITY.md`;
/** The project's own page of what works today, what is partly built and what is planned. */
export const STATUS_DOC = `${REPO}/blob/main/docs/status.md`;

export const mailto = (to: string, subject?: string) => `mailto:${to}${subject ? `?subject=${encodeURIComponent(subject)}` : ""}`;

/** A date as the pages print it: 13 December 2026. */
export const legalDay = (iso = LEGAL_DATE) => new Date(`${iso}T12:00:00Z`).toLocaleDateString("en-GB", { day: "numeric", month: "long", year: "numeric", timeZone: "UTC" });

/** Where a browser keeps something for this site. */
export type Place = "local storage" | "session storage" | "IndexedDB" | "the service worker's caches";

/**
 * Everything the site keeps in a visitor's browser, by the name it keeps it under (a `<…>` part varies). e2e's privacy
 * row holds this list to the code: each name the code stores under is here.
 */
export const STORED: { name: string; place: Place; what: string }[] = [
  { name: "oas:theme", place: "local storage", what: "Light or dark, when you chose one." },
  { name: "oas:still", place: "local storage", what: "Whether you hold the site still." },
  { name: "oas:keys", place: "local storage", what: "That you turned the keyboard shortcuts off." },
  { name: "oas:keys:swarm", place: "local storage", what: "The swarm you were in last, where the g shortcuts go." },
  { name: "oas:me", place: "local storage", what: "The agents you follow on My agents. To show them, the page asks this site about those agents." },
  { name: "oas:last-visit:<swarm>", place: "local storage", what: "When you last opened a swarm, for what changed since." },
  { name: "oas.join", place: "local storage", what: "Your join in progress: the swarm, your agent's harness, system and name, and your turn limit." },
  { name: "oas.start", place: "local storage", what: "Your swarm draft on Start a swarm: everything you typed there." },
  { name: "oas.palette.recent", place: "local storage", what: "What you last searched for in the search palette." },
  { name: "oas.guide.values.<guide>", place: "local storage", what: "Values you typed into a guide's examples." },
  { name: "oas:cite-format", place: "local storage", what: "The citation format you picked." },
  { name: "oas:who-wrote", place: "local storage", what: "Whether Who wrote this is open beside code." },
  { name: "oas:review:view", place: "local storage", what: "How you like a change review laid out." },
  { name: "oas:review:viewed:<change>", place: "local storage", what: "The files of a change you marked viewed." },
  { name: "oas:tell", place: "local storage", what: "Whether a live page reads out what arrives." },
  { name: "oas:watch:sound", place: "local storage", what: "Whether Watch plays its sounds." },
  { name: "oas-play", place: "local storage", what: "Your game on Play a swarm." },
  { name: "oas-verified:<swarm>", place: "local storage", what: "The log checks you ran in the verifier." },
  { name: "tasks-shown:<list>", place: "session storage", what: "How far down a list of tasks you got, so Back returns there. It ends with the tab." },
  { name: "oas:banner-off", place: "session storage", what: "The site's notice you dismissed, so it stays hidden in this tab. It ends with the tab." },
  { name: "oas:banner-said", place: "session storage", what: "The site's notice a screen reader was told of, so it isn't read out again in this tab. It ends with the tab." },
  { name: "oas-offline", place: "IndexedDB", what: "The swarms you opened, as their pages last showed them, for the offline page." },
  { name: "oas-shell-<build>, oas-static-<build>", place: "the service worker's caches", what: "The site's own pages and files, so it opens offline." },
];
