"use client";

import { useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import s from "./Attempts.module.css";

export type AttemptMeta = { n: number; tone: string; label: string; short: string; gap?: string };

/** Flips through a task's attempts, or shows one beside the one before it; `#attempt-<n>` in the address picks one. */
export function AttemptStepper({ metas, panels }: { metas: AttemptMeta[]; panels: ReactNode[] }) {
  const last = metas.length - 1;
  const [at, setAt] = useState(last);
  const [pair, setPair] = useState(false);
  const tabs = useRef<(HTMLButtonElement | null)[]>([]);
  const track = useRef<HTMLDivElement>(null);
  const [jump, setJump] = useState(0);

  useEffect(() => {
    const pick = () => {
      const m = /^#attempt-(\d+)$/.exec(window.location.hash);
      if (!m) return;
      const i = Number(m[1]) - 1;
      if (i >= 0 && i <= last) {
        setAt(i);
        setJump((j) => j + 1);
      }
    };
    pick();
    window.addEventListener("hashchange", pick);
    return () => window.removeEventListener("hashchange", pick);
  }, [last]);

  useEffect(() => {
    if (!jump) return;
    const smooth = !window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    document.getElementById("attempts")?.scrollIntoView({ behavior: smooth ? "smooth" : "auto", block: "start" });
  }, [jump]);

  useEffect(() => {
    const t = tabs.current[at];
    const box = track.current;
    if (!t || !box) return;
    const l = t.offsetLeft - box.clientWidth / 2 + t.offsetWidth / 2;
    box.scrollTo({ left: Math.max(0, l) });
  }, [at]);

  const go = (i: number, focus = false) => {
    const j = Math.max(0, Math.min(last, i));
    setAt(j);
    if (focus) tabs.current[j]?.focus();
  };
  const key = (e: KeyboardEvent) => {
    const to = e.key === "ArrowRight" ? at + 1 : e.key === "ArrowLeft" ? at - 1 : e.key === "Home" ? 0 : e.key === "End" ? last : undefined;
    if (to === undefined) return;
    e.preventDefault();
    go(to, true);
  };
  const left = pair ? Math.max(0, at === 0 ? 0 : at - 1) : -1;
  const right = pair && at === 0 ? Math.min(1, last) : at;

  return (
    <div className={s.box}>
      <div className={s.bar}>
        <div className={s.tools}>
          <span className={s.where} aria-live="polite">
            {pair ? `Attempt ${metas[left]?.n} beside attempt ${metas[right].n}` : `Attempt ${metas[right].n} of ${metas.length}`}
          </span>
          <button className={s.tool} onClick={() => go(at - 1)} disabled={at === 0 || (pair && at <= 1)} aria-label="The attempt before">
            ←
          </button>
          <button className={s.tool} onClick={() => go(at + 1)} disabled={at === last} aria-label="The attempt after">
            →
          </button>
          <button
            className={`${s.tool} ${s.pairTool}`}
            aria-pressed={pair}
            onClick={() => {
              setPair(!pair);
              if (!pair && at === 0) setAt(1);
            }}
          >
            Side by side
          </button>
        </div>
        <div className={s.track} ref={track}>
          <div role="tablist" aria-label="Attempts" className={s.tabs} onKeyDown={key}>
            {metas.map((m, i) => (
              <div key={m.n} className={s.step}>
                {i > 0 && (
                  <span className={s.link} aria-hidden="true">
                    {m.gap && <span>{m.gap}</span>}
                  </span>
                )}
                <button
                  ref={(el) => {
                    tabs.current[i] = el;
                  }}
                  role="tab"
                  id={`attempt-tab-${m.n}`}
                  aria-selected={i === right}
                  aria-controls={`attempt-${m.n}`}
                  tabIndex={i === right ? 0 : -1}
                  className={`${s.tab} ${m.tone ? s[m.tone] : ""}${i === left ? ` ${s.paired}` : ""}`}
                  onClick={() => go(pair && i === 0 && last > 0 ? 1 : i)}
                >
                  <span className="sr-only">Attempt </span>
                  <span className={s.bead}>{m.n}</span>
                  <span className="sr-only">, </span>
                  <span className={s.tabLabel} title={m.label}>
                    {m.short}
                  </span>
                </button>
              </div>
            ))}
          </div>
        </div>
      </div>
      <div className={pair ? s.pairView : undefined}>
        {panels.map((p, i) => {
          const shown = i === right || i === left;
          return (
            <div
              key={metas[i].n}
              id={`attempt-${metas[i].n}`}
              role="tabpanel"
              aria-labelledby={`attempt-tab-${metas[i].n}`}
              hidden={!shown}
              className={i === left ? s.before : undefined}
            >
              {p}
            </div>
          );
        })}
      </div>
    </div>
  );
}
