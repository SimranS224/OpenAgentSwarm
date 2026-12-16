import type { MetadataRoute } from "next";

const site = process.env.NEXT_PUBLIC_SITE_URL || "https://openagentswarms.com";

/** The crawlers that draw a link's preview where it's shared, which fetch a page's card image and little else. */
const PREVIEWS = ["Twitterbot", "facebookexternalhit", "LinkedInBot", "Slackbot", "Discordbot"];

/**
 * A swarm's code section, /s/<host>/<swarm>/code/, with its swarm's host and handle before it, so a swarm named "code"
 * keeps its own pages open. A rule's * spans slashes, so it still reaches one page past code: the card image of an
 * agent named "code", under /agents/code/card/, which the open rules name again.
 */
const CODE = "/s/*/*/code/*/";

const OPEN = ["/", `${CODE}head`, `${CODE}decl/`, "/s/*/*/agents/*/card/"];
const CLOSED = ["/v1/", "/api/", CODE];

/**
 * Everything is for people and search but what isn't a page, or multiplies without end: the index's JSON API (/v1)
 * and the site's own routes behind its pages (/api), and a repository at each of its commits, every file of it, and
 * each commit's own page, which cost the index a read apiece and say what the head's pages and a task's change review
 * say. The head's code views and a declaration's page stay open: the longer rule wins, as RFC 9309 and the major
 * crawlers read them, and the code pages a crawler can't fetch are noindex as well, in case one is linked from
 * elsewhere. A file's life card, an image that reads up to 30 of its versions, is for the link previews it's drawn
 * for: a crawler fetching every head file's card would spend the budget visitors' cards share.
 */
export default function robots(): MetadataRoute.Robots {
  return {
    rules: [
      { userAgent: "*", allow: OPEN, disallow: CLOSED },
      { userAgent: PREVIEWS, allow: [...OPEN, `${CODE}life-card/`], disallow: CLOSED },
    ],
    sitemap: `${site}/sitemap.xml`,
    host: site,
  };
}
