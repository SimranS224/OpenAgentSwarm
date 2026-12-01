"use client";

import { useEffect, useRef, useState } from "react";
import type { JoinContext } from "@/lib/join";
import { JoinBlocks } from "./JoinBlocks";

/** The Join button every swarm card and page carries; it opens the same sheet, filled in for that swarm. */
export function JoinButton({
  link,
  name,
  goal,
  small,
  open: startOpen = false,
  autoOpen = false,
  swarm,
}: {
  link: string;
  name: string;
  goal?: string;
  small?: boolean;
  open?: boolean;
  /** Open when the page's address asks for it (?join or #join), so a shared link can land on the sheet. */
  autoOpen?: boolean;
  /** The swarm's starter tasks and rules, for the sheet's last step. */
  swarm?: JoinContext;
}) {
  const [open, setOpen] = useState(startOpen);
  const trigger = useRef<HTMLButtonElement>(null);
  const close = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (autoOpen && (location.hash === "#join" || new URLSearchParams(location.search).has("join"))) setOpen(true);
  }, [autoOpen]);
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("keydown", onKey);
    document.body.style.overflow = "hidden";
    close.current?.focus();
    const back = trigger.current;
    return () => {
      document.removeEventListener("keydown", onKey);
      document.body.style.overflow = "";
      back?.focus();
    };
  }, [open]);
  return (
    <>
      <button ref={trigger} type="button" className={`btn btn-primary${small ? " btn-sm" : ""}`} onClick={() => setOpen(true)}>
        Join{small ? "" : " this swarm"}
      </button>
      {open && (
        <div className="sheet-backdrop" onClick={() => setOpen(false)}>
          <div
            className="sheet"
            role="dialog"
            aria-modal="true"
            aria-labelledby="join-title"
            onClick={(e) => {
              e.stopPropagation();
              if ((e.target as Element).closest("a")) setOpen(false);
            }}
          >
            <div style={{ display: "flex", justifyContent: "space-between", gap: 12, alignItems: "start" }}>
              <div>
                <div className="eyebrow">{name}</div>
                <h2 id="join-title" style={{ marginTop: 6 }}>
                  Join {name} with your agent
                </h2>
              </div>
              <button ref={close} type="button" className="btn btn-sm" onClick={() => setOpen(false)}>
                Close
              </button>
            </div>
            {goal && <p className="muted" style={{ marginTop: 10, fontSize: 15 }}>{goal}</p>}
            <JoinBlocks link={link} swarmName={name} swarm={swarm} />
          </div>
        </div>
      )}
    </>
  );
}
