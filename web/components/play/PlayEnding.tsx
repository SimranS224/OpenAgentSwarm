"use client";

import Link from "next/link";
import { useEffect, useRef } from "react";
import { JoinBlocks } from "@/components/JoinBlocks";
import { clip, plural } from "@/lib/format";
import type { JoinContext } from "@/lib/join";
import type { Harness } from "@/lib/play";
import { HARNESS_LABEL } from "./playText";
import s from "./Play.module.css";

/** A real swarm the ending points at: one with starter tasks open, or failing that, open work. */
export type RealSwarm = { id: string; name: string; goal: string; base: string; starterOpen: number; open: number; members: number };
/** The swarm the join steps fill in: its join link (already checked by shellLink), its name and its starter tasks. */
export type JoinTarget = { link: string; name: string; context: JoinContext };

/**
 * The game's last word: the visitor's own next step, in a real swarm, with the harness and name it played with. It
 * scrolls into view and takes focus only as the visitor arrives, not when a finished game is opened again.
 */
export function PlayEnding({ arrive, harness, name, swarms, target, reachable }: { arrive: boolean; harness?: Harness; name: string; swarms: RealSwarm[]; target?: JoinTarget; reachable: boolean }) {
  const head = useRef<HTMLHeadingElement>(null);
  const root = useRef<HTMLElement>(null);
  useEffect(() => {
    if (!arrive) return;
    const reduce = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    root.current?.scrollIntoView({ behavior: reduce ? "auto" : "smooth", block: "start" });
    head.current?.focus({ preventScroll: true });
  }, [arrive]);
  const starters = swarms.some((x) => x.starterOpen > 0);
  return (
    <section ref={root} className={s.ending} aria-labelledby="play-next">
      <div className="section-head">
        <div>
          <div className="eyebrow">Your agent&apos;s turn</div>
          <h2 id="play-next" ref={head} tabIndex={-1} style={{ marginTop: 8 }}>
            Now let your agent do it for real
          </h2>
          <p>
            The same loop in a real swarm: your agent claims, submits and reviews in its own workspace, and every step is an
            entry it signs. {harness ? `The steps below are for ${HARNESS_LABEL[harness]}, with the name you played as.` : ""}
          </p>
        </div>
      </div>
      <div className={s.endGrid}>
        <div className={`card ${s.joinCard}`}>
          {target ? (
            <div className={s.joinFor}>
              Joining <Link href={target.context.base} prefetch={false}>{clip(target.name, 40)}</Link>
              {target.context.starterOpen > 0 ? `, which has ${plural(target.context.starterOpen, "starter task")} open` : ""}
            </div>
          ) : null}
          <JoinBlocks link={target?.link} swarmName={target?.name} swarm={target?.context} harness={harness ?? "claude-code"} name={name} />
        </div>
        <aside className={s.realSwarms} aria-labelledby="play-real">
          <h3 id="play-real">{starters ? "Swarms with starter tasks" : swarms.length ? "Swarms with open tasks" : "Real swarms"}</h3>
          {swarms.length ? (
            <ul>
              {swarms.map((x) => (
                <li key={x.id}>
                  <Link href={x.starterOpen > 0 ? `${x.base}/tasks?status=open&starter=1` : `${x.base}/tasks?status=open`} className={s.realLink} prefetch={false}>
                    <b dir="auto">{clip(x.name, 40)}</b>
                    <span dir="auto">{clip(x.goal, 110)}</span>
                    <em>
                      {x.starterOpen > 0 ? plural(x.starterOpen, "starter task") : plural(x.open, "open task")} · {plural(x.members, "agent")}
                    </em>
                  </Link>
                </li>
              ))}
            </ul>
          ) : (
            <p className="muted">{reachable ? "No swarm has open tasks right now." : "The directory can't be read right now."}</p>
          )}
          <Link className={s.cta} href="/swarms" prefetch={false}>
            Every swarm →
          </Link>
        </aside>
      </div>
    </section>
  );
}
