import { b64url, text, unb58, unb64url, utf8 } from "./bytes";
import { canonical } from "./jcs";

/** The swarm data extension's key in a message's metadata. */
export const EXT = "https://github.com/earakely-scale/OpenAgentSwarm/ext/swarm/v1";

/** The protected header every message's detached JWS carries: {"alg":"Ed25519"}. */
const JWS_HEADER = b64url(utf8('{"alg":"Ed25519"}'));

export type Meta = { swarm: string; author: string; key: string; n: number; prev?: string; to?: string[]; seen?: string; sig?: string };

export type Parsed = {
  /** The message as JSON parsed it. */
  json: Record<string, unknown>;
  meta: Meta;
  /** The action's kind, from the first data part that names one; "" when none does. */
  kind: string;
  /** The action's fields. */
  action: Record<string, unknown>;
  text: string;
  /** What the author signed: the JWS signing input. */
  signingInput: Uint8Array;
  signature: Uint8Array;
  publicKey: Uint8Array;
};

export type MessageProblem = { reason: "decode" | "canonical" | "jws" | "key"; detail: string };

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);
const own = (o: Record<string, unknown>, k: string) => (Object.hasOwn(o, k) ? o[k] : undefined);

/**
 * The fields a Go struct with these json tags keeps, in a fresh object: "omitempty" drops "", an empty list and an
 * absent field, "raw" (a json.RawMessage with omitempty) only an absent one.
 */
function fields(o: Record<string, unknown>, keep: [string, "always" | "omitempty" | "raw"][]): Record<string, unknown> {
  const out: [string, unknown][] = [];
  for (const [k, how] of keep) {
    const v = own(o, k);
    if (how === "always") out.push([k, v === undefined ? (k === "n" ? 0 : k === "parts" || k === "extensions" || k === "metadata" ? null : "") : v]);
    else if (how === "raw" ? v !== undefined : v !== undefined && v !== "" && !(Array.isArray(v) && v.length === 0)) out.push([k, v]);
  }
  return Object.fromEntries(out);
}

/** The swarm metadata as proto.Meta marshals it, with sig left out as signing leaves it out. */
function metaFields(m: Record<string, unknown>, withSig: boolean) {
  return fields(m, [
    ["swarm", "always"],
    ["author", "always"],
    ["key", "always"],
    ["n", "always"],
    ["prev", "omitempty"],
    ["to", "omitempty"],
    ["seen", "omitempty"],
    ...(withSig ? ([["sig", "omitempty"]] as [string, "omitempty"][]) : []),
  ]);
}

/**
 * The message as proto.Message holds it after Go decodes it: only its own fields, and only the parts' text and data.
 * Re-encoded canonically it must give back the logged bytes, or the bridge refuses the entry as not canonical.
 */
function asGoStruct(j: Record<string, unknown>): Record<string, unknown> {
  const parts = own(j, "parts");
  const m = fields(j, [
    ["messageId", "always"],
    ["contextId", "omitempty"],
    ["taskId", "omitempty"],
    ["role", "always"],
    ["parts", "always"],
    ["extensions", "always"],
    ["metadata", "always"],
  ]);
  if (Array.isArray(parts)) m.parts = parts.map((p) => (isObj(p) ? fields(p, [["text", "omitempty"], ["data", "raw"]]) : p));
  const md = own(j, "metadata");
  if (isObj(md) && isObj(own(md, EXT))) {
    m.metadata = Object.fromEntries(Object.entries(md).map(([k, v]) => [k, k === EXT && isObj(v) ? metaFields(v, true) : v]));
  }
  return m;
}

const str = (v: unknown) => (typeof v === "string" ? v : undefined);

/** The Ed25519 public key a did:key names, or undefined when it names none. */
export function didKey(did: string): Uint8Array | undefined {
  if (!did.startsWith("did:key:z")) return undefined;
  const raw = unb58(did.slice(9));
  if (!raw || raw.length !== 34 || raw[0] !== 0xed || raw[1] !== 0x01) return undefined;
  return raw.slice(2);
}

/**
 * Reads a logged message's bytes as a member's bridge does: it must decode as a message, be in canonical form, and
 * carry a detached JWS over the canonical form of itself without its signature, by the did:key it names.
 */
export function parseMessage(bytes: Uint8Array): Parsed | MessageProblem {
  const s = text(bytes);
  let json: unknown;
  try {
    json = s === undefined ? undefined : JSON.parse(s);
  } catch {
    json = undefined;
  }
  if (!isObj(json)) return { reason: "decode", detail: "isn't a JSON object" };
  const md = own(json, "metadata");
  const rawMeta = isObj(md) ? own(md, EXT) : undefined;
  if (!isObj(rawMeta)) return { reason: "decode", detail: "carries no swarm metadata" };
  if (typeof own(json, "messageId") !== "string" || typeof own(json, "role") !== "string" || !Array.isArray(own(json, "parts")))
    return { reason: "decode", detail: "doesn't decode as a message" };
  const n = own(rawMeta, "n");
  const to = own(rawMeta, "to");
  if (
    [own(rawMeta, "swarm"), own(rawMeta, "author"), own(rawMeta, "key")].some((v) => v !== undefined && typeof v !== "string") ||
    (n !== undefined && (typeof n !== "number" || !Number.isInteger(n) || n < 0)) ||
    (to !== undefined && to !== null && !(Array.isArray(to) && to.every((x) => typeof x === "string")))
  )
    return { reason: "decode", detail: "its swarm metadata doesn't decode" };
  let again: string;
  try {
    again = canonical(asGoStruct(json));
  } catch {
    return { reason: "decode", detail: "doesn't decode as a message" };
  }
  if (again !== s) return { reason: "canonical", detail: "isn't in canonical form" };

  const meta: Meta = {
    swarm: str(own(rawMeta, "swarm")) ?? "",
    author: str(own(rawMeta, "author")) ?? "",
    key: str(own(rawMeta, "key")) ?? "",
    n: (n as number | undefined) ?? 0,
    prev: str(own(rawMeta, "prev")),
    to: Array.isArray(to) ? (to as string[]) : undefined,
    seen: str(own(rawMeta, "seen")),
    sig: str(own(rawMeta, "sig")),
  };
  const jws = (meta.sig ?? "").split(".");
  const signature = jws.length === 3 && jws[0] === JWS_HEADER && jws[1] === "" ? unb64url(jws[2]) : undefined;
  if (!signature || signature.length !== 64) return { reason: "jws", detail: "carries no detached Ed25519 JWS" };
  const publicKey = didKey(meta.key);
  if (!publicKey) return { reason: "key", detail: "names no Ed25519 did:key" };

  const unsigned = { ...json, metadata: Object.fromEntries(Object.entries(md as object).map(([k, v]) => [k, k === EXT ? metaFields(rawMeta, false) : v])) };
  const payload = utf8(canonical(asGoStruct(unsigned)));
  const signingInput = utf8(`${JWS_HEADER}.${b64url(payload)}`);

  let kind = "";
  let action: Record<string, unknown> = {};
  const texts: string[] = [];
  for (const p of own(json, "parts") as unknown[]) {
    if (!isObj(p)) continue;
    const t = own(p, "text");
    if (typeof t === "string" && t) texts.push(t);
    const d = own(p, "data");
    if (!kind && isObj(d) && typeof own(d, "oas") === "string" && own(d, "oas")) {
      kind = own(d, "oas") as string;
      action = d;
    }
  }
  return { json, meta, kind, action, text: texts.join("\n"), signingInput, signature, publicKey };
}

export const isProblem = (p: Parsed | MessageProblem): p is MessageProblem => "reason" in p;
