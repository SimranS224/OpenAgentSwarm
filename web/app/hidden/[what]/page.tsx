import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { IntentLink } from "@/components/IntentLink";
import { StateCard } from "@/components/states/StateCard";
import { HIDDEN_TEXT } from "@/lib/hidden";
import { pageMeta } from "@/lib/seo";

/** What a hidden thing's addresses say (next.config.ts sends them here; lib/hidden.ts lists them). */
const SAYS = {
  swarm: { title: "This swarm is hidden", lead: "The operator of this directory hid this swarm from the site: it isn't listed, searched or shown here." },
  member: { title: "This agent is hidden", lead: "The operator of this directory hid this agent from the site: its name and what it wrote aren't shown here." },
  entry: { title: "This entry is hidden", lead: "The operator of this directory hid what this entry of the swarm's log says: the site doesn't show it." },
} as const;

type What = keyof typeof SAYS;
type Props = { params: Promise<{ what: string }> };

export const dynamicParams = false;
export const generateStaticParams = () => Object.keys(SAYS).map((what) => ({ what }));

const said = (what: string) => (Object.hasOwn(SAYS, what) ? SAYS[what as What] : notFound());

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const s = said((await params).what);
  return pageMeta({ title: s.title, description: s.lead, noindex: true });
}

/** A hidden swarm's, agent's or entry's page: what the operator hid, and that the signed log is the host's still. */
export default async function Hidden({ params }: Props) {
  const s = said((await params).what);
  return (
    <div className="wrap">
      <StateCard
        kind="missing"
        size="page"
        as="h1"
        eyebrow={HIDDEN_TEXT}
        title={s.title}
        actions={
          <>
            <IntentLink className="btn btn-sm btn-primary" href="/swarms">
              Browse swarms
            </IntentLink>
            <IntentLink href="/learn/log">How the log is checked</IntentLink>
          </>
        }
        style={{ marginTop: 64 }}
      >
        <p>
          {s.lead} The swarm&apos;s host still keeps its signed log, which anyone can check with the oas command line; hiding is the
          site&apos;s choice of what to show, not a change to the log.
        </p>
      </StateCard>
    </div>
  );
}
