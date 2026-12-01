import { getSwarms } from "@/lib/api";
import { fail, siteEntries, urlset } from "@/lib/sitemaps";

export const revalidate = 3600;

/** The site's own pages, the bench's harnesses and models, and every listed swarm's overview. */
export async function GET() {
  const list = await getSwarms();
  if (!list.ok) fail(list.error);
  return urlset(await siteEntries(list.ok ? list.data : []));
}
