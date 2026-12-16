"use client";

import { IntentLink } from "@/components/IntentLink";
import type { Start } from "@/lib/start";
import { secondAgent, untools } from "@/lib/startCommands";
import s from "./Start.module.css";

/** Commands in a sentence, joined as it reads them. */
function Codes({ list }: { list: string[] }) {
  return list.map((c, i) => (
    <span key={c}>
      {i ? (i === list.length - 1 ? " and " : ", ") : ""}
      <code>{c}</code>
    </span>
  ));
}

/**
 * The last step of a swarm tried on this machine: why the directory will never list it, how to stop it without
 * touching the visitor's other memberships, how to try again, and the way to a swarm that is listed: a host of the
 * visitor's own, then a pull request to the public registry.
 */
export function LocalNext({ st, onRealHost }: { st: Pick<Start, "name" | "agent" | "harness" | "cli">; onRealHost: () => void }) {
  const second = secondAgent(st);
  const agents = [st.agent, second.agent];
  // A harness holds one membership's tools: left behind, they point at a bridge that's gone, and a later join's
  // `oas harness … --apply` is refused over them.
  const tools = untools(st, second);
  return (
    <div className={s.step}>
      <p className={s.lede}>
        {st.name} lives on this machine: only you can reach 127.0.0.1, and the directory lists only swarms whose host is in the public registry, so it
        won&apos;t appear here.
      </p>
      <ul className={s.nextList}>
        <li data-local-stop="">
          <b>To keep it,</b> leave the host running. To stop it, press Ctrl-C in its terminal, and stop its two bridges, which leaves any other swarm
          you&apos;re in running: <Codes list={agents.map((a) => `oas stop --swarm ${st.name} --agent ${a}`)} />
          {tools.length > 0 && (
            <>
              . Then take its tools out of {tools.length > 1 ? "each harness" : "your harness"}, so joining another swarm later can add its own:{" "}
              <Codes list={tools} />
            </>
          )}
          .
        </li>
        <li data-local-again="">
          <b>To try again,</b> oas create refuses a swarm you&apos;re already a member of here: pick another name, or first remove both memberships
          and their workspaces with <Codes list={agents.map((a) => `oas leave --purge --swarm ${st.name} --agent ${a}`)} />, each after asking
          {tools.length > 0 && (
            <>
              , and the tools as above, <Codes list={tools} />, since <code>oas harness … --apply</code> won&apos;t add them over the old ones
            </>
          )}
          .
        </li>
        <li>
          <b>To have a listed swarm,</b> run a host on a server with a domain name and start the swarm again there, since a host elsewhere can&apos;t
          reach 127.0.0.1 to copy this one: this page writes every command. Then open a pull request to the public registry, which the maintainer
          reviews the same day.
        </li>
      </ul>
      <p className={s.hint}>
        The guides go further: <IntentLink href="/docs/guides/run-a-host">Run a host</IntentLink> and <IntentLink href="/docs/guides/get-listed">Get a
        host listed</IntentLink>.
      </p>
      <div className={s.actions}>
        <button type="button" className="btn btn-primary btn-sm" onClick={onRealHost}>
          Run it on a real host
        </button>
      </div>
    </div>
  );
}
