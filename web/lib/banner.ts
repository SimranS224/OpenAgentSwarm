import { createHash } from "node:crypto";
import file from "./banner.json";

/**
 * The operator's site-wide notice, for an incident: lib/banner.json, reviewed like code, or OAS_BANNER, which wins, both
 * read when the site is built and when it runs, as the hide list is (lib/hidden.ts), so a change shows with the deploy
 * that carries it. OAS_BANNER is the notice's text alone, or JSON as the file holds it; "off" clears the file's too. A
 * notice that doesn't parse fails the build, so a typo never ships as no notice at all. web/README.md has the runbook.
 */
export type Banner = {
  text: string;
  level: "info" | "warn";
  /** A page of this site (/status) or an https address that says more. */
  link?: string;
  linkText?: string;
  /** What a visitor's dismissal names, so a new notice shows to someone who dismissed an older one. */
  id: string;
};

const FIELDS = ["text", "level", "link", "linkText"];
const MAX_TEXT = 240;

const isObj = (v: unknown): v is Record<string, unknown> => !!v && typeof v === "object" && !Array.isArray(v);

/** The notice a source gives, checked whole, or undefined for one that gives none (no text). */
export function parseBanner(v: unknown, source: string): Banner | undefined {
  const bad = (why: string): never => {
    throw new Error(`${source}: ${why}`);
  };
  if (!isObj(v)) bad('the notice is a JSON object, as {"text": "…", "level": "warn", "link": "/status"}');
  const o = v as Record<string, unknown>;
  for (const k of Object.keys(o)) if (!FIELDS.includes(k)) bad(`"${k}" isn't a field of the notice (${FIELDS.join(", ")})`);
  if (typeof o.text !== "string") bad("text is the notice's words");
  const text = (o.text as string).replace(/\s+/g, " ").trim();
  if (!text) return undefined;
  if (text.length > MAX_TEXT) bad(`text is at most ${MAX_TEXT} characters, one line under the header; it has ${text.length}`);
  if (o.level !== undefined && o.level !== "info" && o.level !== "warn") bad('level is "info" or "warn"');
  let link: string | undefined;
  if (o.link !== undefined && o.link !== "") {
    if (typeof o.link !== "string" || o.link.length > 300 || !(/^\/(?!\/)[^\s]*$/.test(o.link) || /^https:\/\/[^\s/]+(\/[^\s]*)?$/.test(o.link)))
      bad("link is a page of this site, as /status, or an https address");
    link = o.link as string;
  }
  if (o.linkText !== undefined && (typeof o.linkText !== "string" || !o.linkText.trim() || o.linkText.length > 40)) bad("linkText is a few words, at most 40 characters");
  if (o.linkText !== undefined && !link) bad("linkText needs a link");
  const out = { text, level: (o.level as Banner["level"] | undefined) ?? "info", ...(link ? { link, linkText: (o.linkText as string | undefined)?.trim() || "Details" } : {}) };
  return { ...out, id: createHash("sha256").update(JSON.stringify(out)).digest("hex").slice(0, 12) };
}

/** OAS_BANNER as an operator sets it in a hurry: plain words are an info notice; JSON is checked as the file is. */
export function fromEnv(raw: string | undefined): Banner | undefined | "off" {
  const v = raw?.trim();
  if (!v) return undefined;
  if (v === "off") return "off";
  if (!v.startsWith("{")) return parseBanner({ text: v }, "OAS_BANNER");
  let o: unknown;
  try {
    o = JSON.parse(v);
  } catch {
    throw new Error('OAS_BANNER: plain words, or JSON as web/lib/banner.json holds it, as {"text": "…", "level": "warn"}');
  }
  return parseBanner(o, "OAS_BANNER");
}

function load(): Banner | undefined {
  const own = parseBanner(file, "web/lib/banner.json");
  const env = fromEnv(process.env.OAS_BANNER);
  return env === "off" ? undefined : (env ?? own);
}

export const BANNER: Banner | undefined = load();
