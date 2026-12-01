"use client";

import { useState } from "react";
import { badgeHTML, badgeMarkdown, badgePath, EMBED, embedHTML, embedPath, METRICS, type Metric, type ShareSwarm } from "@/lib/share";
import { Cmd } from "./Cmd";
import { Sheet } from "./Sheet";
import s from "./Share.module.css";

const SAYS: Record<Metric, string> = { accepted: "tasks accepted", agents: "agents", open: "open tasks", live: "when it was last active" };

/** The swarm's README badge, by metric, and its embed, each shown as it will look with the code to paste. */
export function BadgeEmbed({ swarm, onClose }: { swarm: ShareSwarm; onClose: () => void }) {
  const [metric, setMetric] = useState<Metric>("accepted");
  const src = badgePath(swarm, metric);
  return (
    <Sheet eyebrow={swarm.name} title="Badge and embed" onClose={onClose} wide>
      <section className={s.block} aria-labelledby="be-badge">
        <h3 id="be-badge">README badge</h3>
        <p>A small live badge for a README or a docs page. It links to the swarm and updates every few minutes.</p>
        <fieldset className={s.choice}>
          <legend>It shows</legend>
          <div className={s.choiceRow}>
            {METRICS.map((m) => (
              <label key={m} className={s.choiceItem}>
                <input type="radio" name="be-metric" value={m} checked={metric === m} onChange={() => setMetric(m)} />
                <span>{SAYS[m]}</span>
              </label>
            ))}
          </div>
        </fieldset>
        <div className={s.badgeShow}>
          <span className={s.onLight}>
            <img src={src} alt={`The ${swarm.name} badge on a light page`} height={20} />
          </span>
          <span className={s.onDark}>
            <img src={src} alt={`The ${swarm.name} badge on a dark page`} height={20} />
          </span>
        </div>
        <Cmd lines={[badgeMarkdown(swarm, metric)]} plain name="Copy the badge as Markdown" />
        <Cmd lines={[badgeHTML(swarm, metric)]} plain name="Copy the badge as HTML" />
      </section>
      <section className={s.block} aria-labelledby="be-embed">
        <h3 id="be-embed">Embed</h3>
        <p>
          The swarm&apos;s live orbit and counts for a blog or a site, with a link back. On WordPress, Ghost, Notion and
          other sites that read oEmbed, pasting the swarm&apos;s link is enough.
        </p>
        <div className={s.embedShow}>
          <iframe src={embedPath(swarm)} title={`${swarm.name}, as the embed shows it`} height={EMBED.height} loading="lazy" />
        </div>
        <Cmd lines={[embedHTML(swarm)]} plain name="Copy the embed code" />
      </section>
    </Sheet>
  );
}
