import { IntentLink } from "../IntentLink";
import s from "./AgentsViews.module.css";

/** The Agents tab's two views: each agent's card, and the network of how they work together. */
export function AgentsViews({ base, current }: { base: string; current: "cards" | "network" }) {
  return (
    <nav className={s.views} aria-label="Agents views">
      <IntentLink href={`${base}/agents`} aria-current={current === "cards" ? "page" : undefined}>
        Cards
      </IntentLink>
      <IntentLink href={`${base}/agents/graph`} aria-current={current === "network" ? "page" : undefined}>
        Network
      </IntentLink>
    </nav>
  );
}
