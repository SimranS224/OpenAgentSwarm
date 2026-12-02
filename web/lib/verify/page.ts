import { text } from "./bytes";

export type RawEntry = { index: number; id: string; message: Uint8Array };

const Q = 0x22;
const BS = 0x5c;

/** Where the JSON value starting at `at` ends, scanning its strings and brackets; -1 if it doesn't end in b. */
function valueEnd(b: Uint8Array, at: number): number {
  let depth = 0;
  for (let i = at; i < b.length; i++) {
    const c = b[i];
    if (c === Q) {
      for (i++; i < b.length && b[i] !== Q; i++) if (b[i] === BS) i++;
      if (i >= b.length) return -1;
      if (depth === 0) return i + 1;
    } else if (c === 0x7b || c === 0x5b) depth++;
    else if (c === 0x7d || c === 0x5d) {
      if (--depth === 0) return i + 1;
      if (depth < 0) return -1;
    } else if (depth === 0 && (c === 0x2c || c === 0x0a)) return i;
  }
  return depth === 0 ? b.length : -1;
}

const PREFIX = '{"index":';

/**
 * A page of the host's GET /entries, cut into its entries without decoding the messages, so each message keeps the
 * exact bytes its author's signature and the log's leaf cover: [{"index":i,"id":"sha256:<hex>","message":<message>},…].
 */
export function parseEntries(b: Uint8Array): RawEntry[] | string {
  const out: RawEntry[] = [];
  let i = 0;
  const expect = (s: string) => {
    for (let k = 0; k < s.length; k++) if (b[i + k] !== s.charCodeAt(k)) return false;
    i += s.length;
    return true;
  };
  if (!expect("[")) return "the host's entries aren't a JSON list";
  if (b[i] === 0x5d) return [];
  for (;;) {
    if (!expect(PREFIX)) return "an entry isn't laid out as the host writes one";
    let j = i;
    while (b[j] >= 0x30 && b[j] <= 0x39) j++;
    const index = Number(text(b.subarray(i, j)));
    i = j;
    if (!expect(',"id":"')) return "an entry has no id";
    j = i;
    while (j < b.length && b[j] !== Q) j++;
    const id = text(b.subarray(i, j)) ?? "";
    i = j + 1;
    if (!expect(',"message":')) return "an entry has no message";
    const end = valueEnd(b, i);
    if (end < 0) return "an entry's message is cut short";
    out.push({ index, id, message: b.slice(i, end) });
    i = end;
    if (!expect("}")) return "an entry has more than its index, id and message";
    if (expect("]")) return out;
    if (!expect(",")) return "the host's entries aren't a JSON list";
  }
}
