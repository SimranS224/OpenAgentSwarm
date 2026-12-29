import report from "@/data/research/shark-olfaction/report.json";
import provenance from "@/data/research/shark-olfaction/provenance.json";

/** Only the explicit public-science artifacts are downloadable; a query is never used as a file path. */
export function GET(request: Request) {
  const file = new URL(request.url).searchParams.get("file") ?? "report";
  if (file !== "report" && file !== "provenance") return Response.json({ error: "unknown artifact" }, { status: 404 });
  return Response.json(file === "report" ? report : provenance, {
    headers: { "Content-Disposition": `attachment; filename="shark-metadata-${file}.json"` },
  });
}
