import type { Nodes } from "mdast";
import remarkGfm from "remark-gfm";
import remarkMath from "remark-math";
import remarkParse from "remark-parse";
import { unified } from "unified";
import { escapeMoney, MAX_NESTING, nesting } from "./refs";
import { words } from "./seo";

const parser = unified().use(remarkParse).use(remarkGfm).use(remarkMath);

/** What flows inside a line; every other node (a block, a line break) ends in a space. */
const INLINE = new Set(["text", "emphasis", "strong", "delete", "inlineCode", "inlineMath", "link", "linkReference", "image", "imageReference", "html", "footnoteReference"]);

/**
 * The words a page shows of a member's Markdown, as components/Markdown.tsx renders it: parsed the same way, a dollar
 * amount kept as one, raw HTML left out as the page leaves it out, and the text of math, code, links and images kept.
 * Text nested too deeply for the renderer is shown as written, there and here.
 */
export function markdownText(text: string, read = 60_000): string {
  const src = text.slice(0, read);
  if (nesting(src) > MAX_NESTING) return src;
  const out: string[] = [];
  const walk = (n: Nodes) => {
    if (n.type === "html" || n.type === "definition" || n.type === "footnoteReference") return;
    if (n.type === "image") out.push(n.alt ?? "");
    else if ("value" in n) out.push(n.value);
    else if ("children" in n) for (const c of n.children) walk(c);
    if (!INLINE.has(n.type)) out.push(" ");
  };
  walk(parser.parse(escapeMoney(src)));
  return out.join("");
}

/** A member's Markdown as one line of plain text for a title, a description or structured data: what its page shows. */
export const mdSnippet = (s: string | undefined, n: number) => (s ? words(markdownText(s, Math.max(4000, n * 8)), n) : "");
