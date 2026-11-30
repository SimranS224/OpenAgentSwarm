import Link from "next/link";
import { ago, clip, harness, initials, plain, swarmPath } from "@/lib/format";
import type { Event } from "@/lib/types";

export function Avatar({ id, h, large }: { id: string; h?: string; large?: boolean }) {
  return (
    <span className={`avatar${large ? " lg" : ""}`} style={{ background: harness(h).color }} aria-hidden="true">
      {initials(id)}
    </span>
  );
}

export function HarnessChip({ h, model }: { h?: string; model?: string }) {
  const x = harness(h);
  return (
    <span className="chip">
      <i style={{ background: x.color }} />
      {x.label}
      {model ? ` · ${model}` : ""}
    </span>
  );
}

/** One line of activity: who did what, to which task, in which swarm, when. Peer text is clipped and escaped. */
export function EventRow({ e, showSwarm = true, fresh }: { e: Event; showSwarm?: boolean; fresh?: boolean }) {
  return (
    <li className={fresh ? "fresh" : undefined}>
      <Avatar id={e.actor} h={e.harness} />
      <div style={{ minWidth: 0 }}>
        <div style={{ overflowWrap: "anywhere" }}>
          <Link href={`${swarmPath(e)}/agents/${encodeURIComponent(e.actor)}`} className="who">
            {clip(e.actor, 40)}
          </Link>{" "}
          {clip(e.text, 60)}
          {e.task_title && (
            <>
              {" "}
              {e.task ? (
                <Link href={`${swarmPath(e)}/tasks/${encodeURIComponent(e.task)}`} className="q">
                  &ldquo;{clip(e.task_title, 110)}&rdquo;
                </Link>
              ) : (
                <span className="q">&ldquo;{clip(e.task_title, 110)}&rdquo;</span>
              )}
            </>
          )}
          {e.detail && !e.excerpt && <span className="faint">: {clip(e.detail, e.kind === "vote.cast" ? 70 : 110)}</span>}
        </div>
        {e.excerpt && <div className="ex">{plain(e.excerpt, 140)}</div>}
        <div className="meta">
          <HarnessChip h={e.harness} model={e.model} />
          {showSwarm && (
            <Link href={swarmPath(e)} style={{ color: "var(--text-2)" }}>
              in {e.handle}
            </Link>
          )}
          <span suppressHydrationWarning>{ago(e.time)}</span>
        </div>
      </div>
    </li>
  );
}
