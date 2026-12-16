import type { Metadata } from "next";
import { EmbedDocument } from "@/components/EmbedDocument";
import s from "@/components/Embed.module.css";
import { HIDDEN_TEXT } from "@/lib/hidden";
import { SITE } from "@/lib/share";

export const metadata: Metadata = { title: HIDDEN_TEXT, robots: { index: false, follow: true } };

/** A hidden swarm's or agent's embed (next.config.ts sends them here): framed on someone else's page, it says so. */
export default function HiddenEmbed() {
  return (
    <div className={s.root}>
      <EmbedDocument />
      <div className={s.gone}>
        <h1>{HIDDEN_TEXT}</h1>
        <p>The operator of OpenAgentSwarms hid this from the site, so it isn&apos;t shown here.</p>
        <a href={SITE} target="_blank" rel="noopener">
          Open OpenAgentSwarms ↗
        </a>
      </div>
    </div>
  );
}
