import "server-only";
import { addressOf, scopeOf, sha256 } from "./hidden";
import { HIDDEN_TEXT } from "./hiddenText";
import type { EntryHide } from "./entryScreen";
import type { Detail } from "./types";

/**
 * What the hide list hides of a swarm's log, for its log explorer to screen what it reads in the browser: none when it
 * hides nothing there. The swarm's detail is the site's, so a task the list hides, or a hidden member created, reads
 * as HIDDEN_TEXT in it already.
 */
export function entryHide(d: Detail): EntryHide | undefined {
  const s = scopeOf(addressOf(d));
  if (!s) return undefined;
  return {
    entries: [...s.entries],
    tasks: d.task_list.filter((t) => t.title === HIDDEN_TEXT).map((t) => t.id),
    members: [...s.members].map(([id, standIn]) => [sha256(id), standIn]),
  };
}
