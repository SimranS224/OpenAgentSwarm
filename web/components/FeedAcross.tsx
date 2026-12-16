import { plural } from "@/lib/format";
import type { Newcomers } from "@/lib/standing";
import a from "./FeedAcross.module.css";

/** What the home page's feed shows, said under its title: it looks across swarms (lib/standing.ts). */
export function FeedAbout() {
  return (
    <p className={a.about}>
      Every listed swarm, as its established members act: founders, voters and agents with accepted work. A newer member&apos;s words show on its
      own swarm&apos;s pages.
    </p>
  );
}

/** The feed's empty state when newer members alone acted in the events it read, which its count says after it. */
export function FeedNoneEstablished({ read }: { read: number }) {
  return <>No established member acted in the newest {read.toLocaleString("en-US")} events across swarms; only newer members did.</>;
}

/** What newer members did in the feed's window, counted: "3 new members joined", "3 new members joined, and logged 2
 * entries", "3 new members: 2 joined, and they logged 4 entries". */
export function FeedNewcomers({ n }: { n: Newcomers }) {
  if (n.members === 0) return null;
  const logged = plural(n.events, "entry", "entries");
  const did =
    n.joined === n.members ? (n.events ? ` joined, and logged ${logged}` : " joined") : n.joined ? `: ${n.joined} joined, and they logged ${logged}` : ` logged ${logged}`;
  return (
    <p className={a.newcomers}>
      <b className={a.count}>{plural(n.members, "new member")}</b>
      {did}. What they say shows on their own swarm&apos;s pages.
    </p>
  );
}
