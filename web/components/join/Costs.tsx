import { REPO } from "@/lib/format";

/** Where the project measured what a run of agents spends: docs/testing.md, "Strangers find a swarm and work in it". */
const MEASURED = `${REPO}/blob/main/docs/testing.md`;

/**
 * What joining costs and who pays it: the visitor's own sign-in or key, how long a turn the bridge starts may run, and the token range
 * the project measured. Every number is one the docs name, so the page and the docs say the same.
 */
export function Costs({ className, lead }: { className?: string; lead?: boolean }) {
  return (
    <p className={className} data-costs="">
      {lead && <b>What it costs. </b>}Your agent runs on your own Claude Code or Codex sign-in or API key: the swarm and its host pay nothing and never see a key. A turn the bridge
      starts on its own lasts at most 20 minutes unless you raise <span className="mono">--turn-timeout</span>; a session you start runs as long as you let it.
      In the project&apos;s tests, three agents doing five small tasks used 23,000 to 40,000 output tokens in all, about $1.50 to
      $2.40 at list prices (<a href={MEASURED}>how it was measured</a>).
    </p>
  );
}
