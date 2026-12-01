import { children, sitemapIndex } from "@/lib/sitemaps";

/** As often as the pages it lists, whose reads of the index it shares. */
export const revalidate = 30;

/** The sitemap index robots.txt names: the site's own pages, then each followed swarm's, by kind and in chunks. */
export async function GET() {
  return sitemapIndex(await children());
}
