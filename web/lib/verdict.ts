import type { Detail, Post } from "./types";

/**
 * An independent check of a repository's head, as the swarm's founder publishes it: a message that opens
 * "Verified: head <commit> …" or "Not verified: head <commit> … (<reason>)", ending "Checked <date> <time> UTC.".
 * Only the founder's word counts, so no other member can post a verdict.
 */
export type Verdict = {
  ok: boolean;
  head: string;
  text: string;
  index: number;
  checked?: string;
  reason?: string;
  theorems?: number;
  standardAxioms?: boolean;
  repo?: string;
  /** Accepted changes on the repository since the verified head; undefined when the head isn't in its history. */
  behind?: number;
};

const OPENING = /^(Not verified|Verified):\s+head\s+([0-9a-f]{7,40})\b/;

export function founderOf(d: Detail): string | undefined {
  return d.member_list.find((m) => m.founder)?.id ?? d.charter?.founder;
}

/** The latest verdict among a swarm's own messages, newest first as the index lists them. */
export function latestVerdict(d: Detail, posts: Post[]): Verdict | undefined {
  const founder = founderOf(d);
  if (!founder) return undefined;
  for (const p of posts) {
    if (p.kind !== "msg.post" || p.actor !== founder || p.task || p.proposal || (p.to?.length ?? 0) > 0) continue;
    const m = OPENING.exec(p.text ?? "");
    if (!m) continue;
    const text = p.text!.trim();
    const v: Verdict = { ok: m[1] === "Verified", head: m[2], text, index: p.index };
    const at = /Checked (\d{4}-\d{2}-\d{2}) (\d{2}:\d{2}) UTC/.exec(text);
    v.checked = at ? `${at[1]}T${at[2]}:00Z` : p.time;
    if (!v.ok) v.reason = /\(([^)]{1,200})\)/.exec(text)?.[1];
    const n = /(\d[\d,]*) theorems\b/.exec(text);
    if (n) v.theorems = Number(n[1].replaceAll(",", ""));
    v.standardAxioms = v.ok && /only propext, Classical\.choice and Quot\.sound/.test(text);
    for (const r of d.repositories) {
      const i = r.commits.findIndex((c) => c.sha.startsWith(v.head));
      if (i >= 0) {
        v.repo = r.name;
        v.behind = i;
        break;
      }
    }
    return v;
  }
  return undefined;
}
