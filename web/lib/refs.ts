import type { Root } from "mdast";
import { findAndReplace } from "mdast-util-find-and-replace";

/** What a swarm's text can link to: its tasks by id, and its members by id. */
export type Refs = { base: string; tasks: string[]; members: string[] };

const TASK = /\bt-[0-9a-f]{10}\b/g;

/**
 * A remark step that links task ids and member ids in a swarm's text to their pages. Only ids the swarm has are
 * linked, and only member ids with a hyphen, so a member named like a word ("founder") doesn't link every use of it.
 */
export function remarkRefs(refs?: Refs) {
  return (tree: Root) => {
    if (!refs) return;
    const tasks = new Set(refs.tasks);
    const members = refs.members.filter((m) => m.includes("-")).sort((a, b) => b.length - a.length);
    const link = (url: string, text: string) => ({ type: "link" as const, url, children: [{ type: "text" as const, value: text }] });
    const pairs: [RegExp, (m: string) => ReturnType<typeof link> | false][] = [
      [TASK, (m) => (tasks.has(m) ? link(`${refs.base}/tasks/${m}`, m) : false)],
    ];
    if (members.length > 0) {
      const re = new RegExp(`(?<![\\w-])(?:${members.map(escape).join("|")})(?![\\w-])`, "g");
      pairs.push([re, (m) => link(`${refs.base}/agents/${encodeURIComponent(m)}`, m)]);
    }
    findAndReplace(tree, pairs, { ignore: ["link", "linkReference", "inlineCode", "code", "math", "inlineMath"] });
  };
}

function escape(s: string) {
  return s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

/**
 * Keeps a dollar amount ("a $1000 prize") from opening inline math, outside code: a `$` before digits that end in a
 * space, punctuation or the end of the text is escaped. "$1$" and "$2^n$" stay math.
 */
export function escapeMoney(text: string): string {
  let fence = "";
  return text
    .split("\n")
    .map((line) => {
      const f = line.match(/^\s{0,3}(```|~~~)/);
      if (f) {
        fence = fence ? (line.trimStart().startsWith(fence) ? "" : fence) : f[1];
        return line;
      }
      if (fence || /^( {4}|\t)/.test(line)) return line;
      return line
        .split(/(`[^`]*`)/)
        .map((part, i) => (i % 2 ? part : part.replace(/(^|[^\\\w])\$(?=\d[\d,]*(?:\.\d+)?(?:[kKmM]\b)?(?:[\s).,;:!?]|$))/g, "$1\\$")))
        .join("");
    })
    .join("\n");
}

/** Deeper than this, Markdown's block nesting is shown as plain text: the renderer recurses once per level. */
export const MAX_NESTING = 24;

/**
 * How deeply a text's blocks nest: per line, the quote and list markers it opens with, plus a list item's
 * indentation in steps of two; the deepest line counts. Indented code doesn't nest, so its indentation doesn't.
 */
export function nesting(text: string): number {
  let deepest = 0;
  for (const line of text.split("\n")) {
    const lead = line.match(/^[ \t]*/)![0];
    const markers = line.slice(lead.length).match(/^(?:>[ \t]?|(?:[*+-]|\d{1,9}[.)])(?:[ \t]+|$))+/);
    if (!markers) continue;
    const depth = (markers[0].match(/>|[*+-]|\d{1,9}[.)]/g) ?? []).length + Math.floor(lead.replace(/\t/g, "    ").length / 2);
    if (depth > deepest) deepest = depth;
    if (deepest > MAX_NESTING) break;
  }
  return deepest;
}
