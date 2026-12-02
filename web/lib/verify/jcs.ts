/**
 * The JSON Canonicalization Scheme (RFC 8785) form of a parsed JSON value: keys sorted by their UTF-16 code units,
 * numbers in ECMAScript's shortest form, strings as JSON.stringify escapes them, no whitespace. It is what
 * proto.Canonical produces in Go, so a message's canonical bytes can be rebuilt here and hashed.
 */
export function canonical(v: unknown): string {
  if (v === null || typeof v === "boolean") return String(v);
  if (typeof v === "number") {
    if (!Number.isFinite(v)) throw new Error("JSON has no such number");
    return Object.is(v, -0) ? "0" : String(v);
  }
  if (typeof v === "string") return JSON.stringify(v);
  if (Array.isArray(v)) return `[${v.map(canonical).join(",")}]`;
  if (typeof v === "object") {
    const o = v as Record<string, unknown>;
    const keys = Object.keys(o).sort((a, b) => (a < b ? -1 : a > b ? 1 : 0));
    return `{${keys.map((k) => `${JSON.stringify(k)}:${canonical(o[k])}`).join(",")}}`;
  }
  throw new Error(`not JSON: ${typeof v}`);
}
