export type Piece = { op: "same" | "add" | "del"; text: string };

/** Words a side may have at most; longer texts aren't compared word by word, as the table grows with both. */
const MAX_WORDS = 900;

/** What changed between two texts, word by word (a longest common subsequence of words and the space between them). */
export function wordDiff(a: string, b: string): Piece[] | undefined {
  const x = a.split(/(\s+)/).filter(Boolean);
  const y = b.split(/(\s+)/).filter(Boolean);
  if (x.length > MAX_WORDS * 2 || y.length > MAX_WORDS * 2) return undefined;
  const n = x.length;
  const m = y.length;
  const lcs = Array.from({ length: n + 1 }, () => new Uint16Array(m + 1));
  for (let i = n - 1; i >= 0; i--)
    for (let j = m - 1; j >= 0; j--) lcs[i][j] = x[i] === y[j] ? lcs[i + 1][j + 1] + 1 : Math.max(lcs[i + 1][j], lcs[i][j + 1]);
  const out: Piece[] = [];
  const push = (op: Piece["op"], text: string) => {
    const last = out[out.length - 1];
    if (last && last.op === op) last.text += text;
    else out.push({ op, text });
  };
  let i = 0;
  let j = 0;
  while (i < n && j < m) {
    if (x[i] === y[j]) {
      push("same", x[i]);
      i++;
      j++;
    } else if (lcs[i + 1][j] >= lcs[i][j + 1]) push("del", x[i++]);
    else push("add", y[j++]);
  }
  while (i < n) push("del", x[i++]);
  while (j < m) push("add", y[j++]);
  return tidy(out);
}

/** Runs of change as whole phrases: a word or two left the same between two changes joins them, removed text first. */
function tidy(pieces: Piece[]): Piece[] {
  const out: Piece[] = [];
  let del = "";
  let add = "";
  let held = "";
  const flush = () => {
    if (del) out.push({ op: "del", text: del });
    if (add) out.push({ op: "add", text: add });
    del = add = "";
  };
  for (let k = 0; k < pieces.length; k++) {
    const p = pieces[k];
    if (p.op !== "same") {
      if (held) {
        del += held;
        add += held;
        held = "";
      }
      if (p.op === "del") del += p.text;
      else add += p.text;
      continue;
    }
    const small = p.text.split(/\s+/).filter(Boolean).length <= 2 && p.text.length < 16;
    if ((del || add) && small && k + 1 < pieces.length) {
      held = p.text;
      continue;
    }
    flush();
    if (held) out.push({ op: "same", text: held });
    held = "";
    out.push({ op: "same", text: p.text });
  }
  flush();
  if (held) out.push({ op: "same", text: held });
  return out;
}

/** The share of b's words that are new, 0 to 1. */
export function changed(pieces: Piece[]): number {
  let add = 0;
  let all = 0;
  for (const p of pieces) {
    const words = p.text.split(/\s+/).filter(Boolean).length;
    if (p.op !== "del") all += words;
    if (p.op === "add") add += words;
  }
  return all ? add / all : 0;
}
