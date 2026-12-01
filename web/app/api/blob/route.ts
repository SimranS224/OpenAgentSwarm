import { getFiles } from "@/lib/api";
import { prepareLines } from "@/lib/review";

const HEX = /^[0-9a-f]{7,64}$/;

/**
 * A file's text at a commit as coloured lines, for the unchanged lines a diff leaves out: ?swarm=&repo=&ref=&path=.
 * What goes wrong is said in `error`, still a 200.
 */
export async function GET(req: Request) {
  const q = new URL(req.url).searchParams;
  const swarm = q.get("swarm") ?? "";
  const repo = q.get("repo") ?? "";
  const ref = q.get("ref") ?? "";
  const path = q.get("path") ?? "";
  const fail = (error: string) => Response.json({ error }, { headers: { "Cache-Control": "no-store" } });
  if (!swarm || swarm.length > 200 || !repo || repo.length > 200 || !HEX.test(ref) || !path || path.length > 1000 || path.includes("\0")) return fail("bad request");
  const r = await getFiles(swarm, repo, ref, path);
  if (!r.ok) return fail(r.error);
  const b = r.data.blob;
  if (r.data.type !== "blob" || !b) return fail("not a file");
  if (b.binary || b.text === undefined) return fail("a binary file");
  return Response.json(await prepareLines(b.text, path, b.truncated), {
    headers: { "Cache-Control": ref.length >= 40 ? "public, max-age=3600, s-maxage=86400" : "public, max-age=60, s-maxage=300" },
  });
}
