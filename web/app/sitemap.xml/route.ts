import { children, sitemapIndex } from "@/lib/sitemaps";

export const revalidate = 3600;

/** The sitemap index robots.txt names: the site's own pages, then each followed swarm's, by kind and in chunks. */
export async function GET() {
  return sitemapIndex(await children());
}
