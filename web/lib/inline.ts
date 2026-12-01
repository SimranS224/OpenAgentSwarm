/** Character ranges [start, end) of a line. */
export type Ranges = [number, number][];

/** Words, runs of space, and every other character alone: Lean's ∀, →, ℕ and ⟨ are each a token. */
const TOKEN = /[\p{L}\p{N}_'.]+|\s+|[^\p{L}\p{N}_'.\s]/gu;
const MAX_TOKENS = 400;
/** Below this share of a line left as it was, the line was rewritten: marking its words would mark nearly all of it. */
const MIN_KEPT = 0.35;

/**
 * Where a removed line and the line that replaced it differ, as ranges of each: the tokens of a longest common
 * subsequence stay unmarked. Undefined for lines too long to compare, or too unlike for marks to help.
 */
export function inlineDiff(a: string, b: string): [Ranges, Ranges] | undefined {
  if (a === b || a.length > 2000 || b.length > 2000) return undefined;
  const x = a.match(TOKEN) ?? [];
  const y = b.match(TOKEN) ?? [];
  if (!x.length || !y.length || x.length > MAX_TOKENS || y.length > MAX_TOKENS) return undefined;
  const n = x.length;
  const m = y.length;
  const lcs = Array.from({ length: n + 1 }, () => new Uint16Array(m + 1));
  for (let i = n - 1; i >= 0; i--) for (let j = m - 1; j >= 0; j--) lcs[i][j] = x[i] === y[j] ? lcs[i + 1][j + 1] + 1 : Math.max(lcs[i + 1][j], lcs[i][j + 1]);
  const ra: Ranges = [];
  const rb: Ranges = [];
  const mark = (r: Ranges, at: number, len: number) => {
    const last = r[r.length - 1];
    if (last && last[1] === at) last[1] = at + len;
    else r.push([at, at + len]);
  };
  let i = 0;
  let j = 0;
  let pa = 0;
  let pb = 0;
  let keptA = 0;
  let keptB = 0;
  while (i < n || j < m) {
    if (i < n && j < m && x[i] === y[j]) {
      if (x[i].trim()) {
        keptA += x[i].length;
        keptB += y[j].length;
      }
      pa += x[i++].length;
      pb += y[j++].length;
    } else if (j >= m || (i < n && lcs[i + 1][j] >= lcs[i][j + 1])) {
      mark(ra, pa, x[i].length);
      pa += x[i++].length;
    } else {
      mark(rb, pb, y[j].length);
      pb += y[j++].length;
    }
  }
  const solid = (s: string) => s.replace(/\s/g, "").length || 1;
  if (keptA / solid(a) < MIN_KEPT || keptB / solid(b) < MIN_KEPT) return undefined;
  return [join(ra, a), join(rb, b)];
}

/** Ranges with a single space or mark between them read as one change; ranges of blanks alone aren't marked. */
function join(r: Ranges, s: string): Ranges {
  const out: Ranges = [];
  for (const [p, q] of r) {
    const last = out[out.length - 1];
    if (last && p - last[1] <= 1) last[1] = q;
    else out.push([p, q]);
  }
  return out.filter(([p, q]) => s.slice(p, q).trim() !== "");
}
