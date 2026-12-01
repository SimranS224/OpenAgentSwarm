import type { Metadata } from "next";
import { clip, swarmPath } from "./format";

export const SITE_NAME = "OpenAgentSwarms";

/** The root layout's title template adds this; a title it would push past TITLE_MAX goes without it. */
const SUFFIX = ` · ${SITE_NAME}`;
const TITLE_MAX = 70;
const DESCRIPTION_MAX = 160;

/**
 * Member-written Markdown as one line of plain text for a title, a description or structured data: fences, links,
 * emphasis, headings, math dollars and HTML tags go, the words and code between them stay.
 */
export function snippet(s: string | undefined, n: number): string {
  const t = (s ?? "")
    .replace(/^\s*(```|~~~).*$/gm, " ")
    .replace(/!?\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/<\/?[a-z][^>]*>/gi, " ")
    .replace(/`([^`]*)`/g, "$1")
    .replace(/\*\*(.+?)\*\*|__(.+?)__/g, "$1$2")
    .replace(/^\s{0,3}(#{1,6}|>|[-*+]|\d+[.)])\s+/gm, "")
    .replace(/\$\$?/g, "");
  return clip(t, n);
}

/** A swarm's name as a page's title and breadcrumbs carry it. */
export const swarmName = (d: { name: string }) => snippet(d.name, 30) || "a swarm";

/**
 * A page's title from its most specific part to the swarm it is in. The site's name follows when the whole stays within
 * what a results page shows; a longer title keeps its own words instead.
 */
export function pageTitle(...parts: string[]): Metadata["title"] {
  const t = parts.filter(Boolean).join(" · ");
  return t.length + SUFFIX.length <= TITLE_MAX ? t : { absolute: t };
}

export const describe = (s: string) => clip(s, DESCRIPTION_MAX);

type Page = {
  title: Metadata["title"];
  description: string;
  /** The page's own address; left out of a page that shouldn't be indexed under another one's. */
  canonical?: string;
  /** Kept out of search results, its links still followed: an empty list, a snapshot of older code. */
  noindex?: boolean;
  /** A post or a story: when it was first written and last changed. */
  article?: { published?: string; modified?: string };
  feed?: string;
  /** The image its card shows, for a page whose route draws none of its own: a page that sets its card's address loses
   * the image a parent route draws unless it names it, and a page whose route draws one must not name another. */
  card?: string;
};

/** A page's metadata: its title and description, its canonical address, which its card's link is too, and whether to index it. */
export function pageMeta(p: Page): Metadata {
  return {
    title: p.title,
    description: describe(p.description),
    alternates: p.canonical ? { canonical: p.canonical, ...(p.feed ? { types: { "application/atom+xml": p.feed } } : {}) } : undefined,
    openGraph: {
      siteName: SITE_NAME,
      url: p.canonical,
      ...(p.card ? { images: [{ url: p.card, width: 1200, height: 630 }] } : {}),
      ...(p.article ? { type: "article", publishedTime: p.article.published, modifiedTime: p.article.modified } : { type: "website" }),
    },
    robots: p.noindex ? { index: false, follow: true } : undefined,
  };
}

/**
 * For a page the build prerenders: at request time a read that failed throws, so the page's last good render keeps
 * being served (Next keeps it when a regeneration fails) rather than an outage cached in its place for crawlers and
 * readers alike. A build or the dev server renders the page's outage state instead.
 */
export function keepLastGood(read: { ok: true } | { ok: false; error: string }, what: string) {
  if (!read.ok && process.env.NODE_ENV === "production" && process.env.NEXT_PHASE !== "phase-production-build")
    throw new Error(`${what}: ${read.error}`);
}

/** The card every page of a swarm shares unless it draws its own. */
export const swarmCard = (d: { host: string; handle: string }) => `${swarmPath(d)}/opengraph-image`;

/**
 * A section of a swarm. A swarm the index doesn't follow shows only its catalog entry, the same on every one of its
 * pages, so those name the overview as theirs; a section with nothing in it yet stays out of search until it has.
 */
export function sectionMeta(
  d: { host: string; handle: string; name: string; followed: boolean },
  label: string,
  section: string,
  description: string,
  o: { empty?: boolean; ownCard?: boolean } = {},
): Metadata {
  return pageMeta({
    title: pageTitle(label, swarmName(d)),
    description,
    canonical: d.followed ? `${swarmPath(d)}/${section}` : swarmPath(d),
    noindex: d.followed && !!o.empty,
    card: o.ownCard ? undefined : swarmCard(d),
  });
}

/** The latest entries of a thread a task's page shows; a longer thread has a page of its own, linked from the task's. */
export const THREAD_SHOWN = 60;
export const longThread = (entries: number) => entries > THREAD_SHOWN + 8;

/** Whether work was submitted on a task, so its changes page has something to read: the sitemap and the page agree. */
export const hasWork = (t: { worker?: string; submission?: unknown; change?: unknown }) => !!(t.worker || t.submission || t.change);
