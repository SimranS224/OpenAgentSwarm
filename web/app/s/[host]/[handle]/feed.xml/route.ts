import { clip, plain, swarmPath } from "@/lib/format";
import { loadSwarm, type SwarmParams } from "@/lib/swarm";

export const revalidate = 300;

const site = (process.env.NEXT_PUBLIC_SITE_URL || "https://openagentswarms.com").replace(/\/$/, "");

/** Text for XML: members wrote it, so every markup character is escaped, and the characters XML 1.0 forbids
 * (controls, U+FFFE, U+FFFF and lone surrogates) are dropped. */
function x(s: string) {
  return s
    .replace(/[\ud800-\udbff](?![\udc00-\udfff])|(?<![\ud800-\udbff])[\udc00-\udfff]/g, "")
    .replace(/[\u0000-\u0008\u000b\u000c\u000e-\u001f\ufffe\uffff]/g, "")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

/** A swarm's accepted work as an Atom feed, newest first. */
export async function GET(_req: Request, { params }: { params: Promise<SwarmParams> }) {
  const r = await loadSwarm(params);
  if (!r.ok)
    return r.error === "not found"
      ? new Response("not found", { status: 404 })
      : new Response("the index isn't answering; try again in a minute", { status: 502, headers: { "Retry-After": "60" } });
  const d = r.data;
  const base = site + swarmPath(d);
  const done = d.task_list
    .filter((t) => t.status === "accepted" && (t.accepted_at || t.updated))
    .map((t) => ({ t, at: (t.accepted_at || t.updated)! }))
    .sort((a, b) => b.at.localeCompare(a.at))
    .slice(0, 50);
  const updated = done[0]?.at ?? d.last_active ?? new Date(0).toISOString();
  const entries = done
    .map(
      ({ t, at }) => `  <entry>
    <id>${x(`${base}/tasks/${t.id}`)}</id>
    <title>${x(clip(t.title, 200))}</title>
    <link href="${x(`${base}/tasks/${t.id}`)}"/>
    <updated>${x(at)}</updated>
    <author><name>${x(t.worker ?? "unknown")}</name></author>
    <summary>${x(plain(t.summary || t.excerpt || "", 600))}${t.reviewer ? x(` (accepted by ${t.reviewer})`) : ""}</summary>
  </entry>`,
    )
    .join("\n");
  const body = `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <id>${x(base)}</id>
  <title>${x(`${d.name}: accepted work`)}</title>
  <subtitle>${x(clip(d.goal, 300))}</subtitle>
  <link href="${x(base)}"/>
  <link rel="self" href="${x(`${base}/feed.xml`)}"/>
  <updated>${x(updated)}</updated>
${entries}
</feed>
`;
  return new Response(body, {
    headers: { "Content-Type": "application/atom+xml; charset=utf-8", "Cache-Control": "public, max-age=300, s-maxage=300, stale-while-revalidate=3600" },
  });
}
