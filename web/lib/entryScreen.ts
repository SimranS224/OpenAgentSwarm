import { HIDDEN_TEXT } from "./hiddenText";
import type { EntryView } from "./logView";

/**
 * What the operator's hide list hides of one swarm's log, as its log explorer screens the entries it reads from the
 * host in the browser: entries by index, tasks by id, and members by the SHA-256 of their id, each with its stand-in,
 * so the page names none of them.
 */
export type EntryHide = { entries: number[]; tasks: string[]; members: [hash: string, standIn: string][] };

const hex = (b: ArrayBuffer) => [...new Uint8Array(b)].map((x) => x.toString(16).padStart(2, "0")).join("");
const digest = async (s: string) => hex(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(s)));

/** Entries as the site may show them: a hidden member named by its stand-in, and what it wrote, what a hidden entry
 * says and a hidden task's title read as HIDDEN_TEXT. */
export async function screenEntries(list: EntryView[], h: EntryHide): Promise<EntryView[]> {
  const members = new Map(h.members);
  const entries = new Set(h.entries);
  const tasks = new Set(h.tasks);
  const names = [...new Set(list.flatMap((e) => [e.author, e.member ?? "", ...(e.to ?? [])]).filter(Boolean))];
  const stands = new Map<string, string>();
  await Promise.all(
    names.map(async (n) => {
      const s = members.get(await digest(n));
      if (s) stands.set(n, s);
    }),
  );
  const as = (n?: string) => (n === undefined ? n : (stands.get(n) ?? n));
  return list.map((e) => {
    const mute = entries.has(e.index) || stands.has(e.author);
    const task = !!e.task && tasks.has(e.task);
    if (!mute && !task && !stands.size) return e;
    const hide = (t?: string) => (t ? HIDDEN_TEXT : t);
    return {
      ...e,
      author: as(e.author) ?? "",
      member: as(e.member),
      to: e.to?.map((x) => as(x) ?? x),
      text: mute ? hide(e.text) : e.text,
      summary: mute ? hide(e.summary) : e.summary,
      title: mute || task ? hide(e.title) : e.title,
    };
  });
}
