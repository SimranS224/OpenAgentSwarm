import "server-only";
import { plural } from "@/lib/format";
import { langOfPath, tokenLines, type Token } from "@/lib/highlight";
import { anchor } from "@/lib/review";
import { IntentLink } from "./IntentLink";
import s from "./DiffView.module.css";

type Line = { kind: "add" | "del" | "ctx" | "hunk"; text: string; old?: number; new?: number; tokens?: Token[] };
type DiffFile = { path: string; lines: Line[]; added: number; removed: number; binary: boolean };

/** Splits a unified diff into files, each with its hunks' lines numbered as they were and are. */
export function parseDiff(patch: string): DiffFile[] {
  const files: DiffFile[] = [];
  let f: DiffFile | undefined;
  let o = 0;
  let n = 0;
  for (const raw of patch.split("\n")) {
    if (raw.startsWith("diff --git ")) {
      const m = raw.match(/^diff --git a\/(.*) b\/(.*)$/);
      f = { path: m ? m[2] : raw.slice(11), lines: [], added: 0, removed: 0, binary: false };
      files.push(f);
      continue;
    }
    if (!f) continue;
    if (raw.startsWith("@@")) {
      const m = raw.match(/^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@(.*)$/);
      o = m ? +m[1] : 0;
      n = m ? +m[2] : 0;
      f.lines.push({ kind: "hunk", text: raw });
    } else if (raw.startsWith("Binary files ")) {
      f.binary = true;
    } else if (f.lines.length === 0) {
      continue; // the header: index, mode, --- and +++ lines
    } else if (raw.startsWith("+")) {
      f.lines.push({ kind: "add", text: raw.slice(1), new: n++ });
      f.added++;
    } else if (raw.startsWith("-")) {
      f.lines.push({ kind: "del", text: raw.slice(1), old: o++ });
      f.removed++;
    } else if (raw.startsWith(" ")) {
      f.lines.push({ kind: "ctx", text: raw.slice(1), old: o++, new: n++ });
    }
  }
  return files;
}

/**
 * Colours each line of a file's diff in its language: the lines as they are (context and added) and as they were
 * (context and removed) are each tokenized as one text, so a construct spanning lines keeps its colours.
 */
async function colour(f: DiffFile) {
  const lang = langOfPath(f.path);
  if (!lang || f.binary) return;
  const after = f.lines.filter((l) => l.kind === "ctx" || l.kind === "add");
  const before = f.lines.filter((l) => l.kind === "ctx" || l.kind === "del");
  const [a, b] = await Promise.all([
    tokenLines(after.map((l) => l.text).join("\n"), lang),
    tokenLines(before.map((l) => l.text).join("\n"), lang),
  ]);
  after.forEach((l, i) => {
    if (a?.[i]) l.tokens = a[i];
  });
  before.forEach((l, i) => {
    if (l.kind === "del" && b?.[i]) l.tokens = b[i];
  });
}

/** The lines a page with a change review beside it draws itself: a longer change's other files are left to the review,
 * which reads a file's lines as the reader reaches it, so a big change doesn't make the page as heavy as itself. */
const DRAWN = 400;

/** A change, file by file, with long files folded; with `review`, a change's lines past DRAWN link to the review. */
export async function DiffView({ patch, truncated, review }: { patch: string; truncated?: boolean; review?: string }) {
  const files = parseDiff(patch);
  let room = review ? DRAWN : Infinity;
  const shown = files.map((f, i) => {
    const open = i < 6 && f.lines.length < 600;
    const drawn = !review || (open && f.lines.length <= room);
    if (drawn) room -= f.lines.length;
    return { f, open, drawn };
  });
  await Promise.all(shown.filter((x) => x.drawn).map((x) => colour(x.f)));
  if (files.length === 0) return <p className="faint">No textual changes.</p>;
  return (
    <div className="diff">
      {shown.map(({ f, open, drawn }, i) => (
        <details key={`${f.path}-${i}`} className="diff-file" open={open}>
          <summary>
            <span className="mono path">{f.path}</span>
            <span className="dstat">
              {f.binary ? (
                "binary"
              ) : (
                <>
                  <span className="add">+{f.added}</span> <span className="del">−{f.removed}</span>
                </>
              )}
            </span>
          </summary>
          {!f.binary && !drawn && (
            <p className={s.later}>
              <IntentLink href={`${review}#${anchor(f.path)}`}>Read its {plural(f.added + f.removed, "changed line")} in the change review →</IntentLink>
            </p>
          )}
          {!f.binary && drawn && (
            <div className="diff-body">
              <table>
                <thead className="sr-only">
                  <tr>
                    <th scope="col">Line before</th>
                    <th scope="col">Line after</th>
                    <th scope="col">Text</th>
                  </tr>
                </thead>
                <tbody>
                  {f.lines.map((l, j) => (
                    <tr key={j} className={l.kind}>
                      <td className="ln">{l.kind === "hunk" ? "" : (l.old ?? "")}</td>
                      <td className="ln">{l.kind === "hunk" ? "" : (l.new ?? "")}</td>
                      <td className="code">
                        <span className="mark">{l.kind === "add" ? "+" : l.kind === "del" ? "−" : " "}</span>
                        {l.tokens
                          ? l.tokens.map((t, k) => (
                              <span key={k} style={t.color ? { color: t.color } : undefined}>
                                {t.content}
                              </span>
                            ))
                          : l.text}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </details>
      ))}
      {truncated && <p className="faint" style={{ marginTop: 10 }}>The change is longer than the index shows; the rest is in the repository.</p>}
    </div>
  );
}
