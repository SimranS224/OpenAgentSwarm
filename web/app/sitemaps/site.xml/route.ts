import { getSwarms } from "@/lib/api";
import { fail, siteEntries, urlset } from "@/lib/sitemaps";

/** As often as the pages it lists, whose reads of the index it shares. */
export const revalidate = 30;

/** The site's own pages, the bench's harnesses and models, and every listed swarm's overview. */
export async function GET() {
  const list = await getSwarms();
  if (!list.ok) fail(list.error);
  return urlset(await siteEntries(list.ok ? list.data : []));
}
