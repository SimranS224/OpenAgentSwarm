"use client";

import dynamic from "next/dynamic";
import { useCallback, useEffect, useRef, useState } from "react";
import s from "./Search.module.css";

const load = () => import("./CommandPalette");
const CommandPalette = dynamic(load, { ssr: false });

/** The header's search button, and ⌘K / Ctrl-K anywhere on the site: both open the command palette, loaded on first use. */
export function SearchTrigger() {
  const [open, setOpen] = useState(false);
  const [key, setKey] = useState("");
  const back = useRef<HTMLElement | null>(null);
  const isOpen = useRef(false);

  const show = useCallback(() => {
    back.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    isOpen.current = true;
    setOpen(true);
  }, []);
  /** Closes the palette; focus goes back where it was unless the palette went to another page. */
  const close = useCallback((went?: boolean) => {
    isOpen.current = false;
    setOpen(false);
    if (!went) back.current?.focus();
  }, []);

  useEffect(() => {
    setKey(/Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent) ? "⌘K" : "Ctrl K");
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && !e.altKey && !e.shiftKey && e.key.toLowerCase() === "k") {
        e.preventDefault();
        if (isOpen.current) close();
        else show();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [show, close]);

  return (
    <>
      <button
        type="button"
        className={s.trigger}
        onClick={show}
        onPointerEnter={load}
        onFocus={load}
        aria-keyshortcuts="Meta+K Control+K"
        aria-haspopup="dialog"
      >
        <svg viewBox="0 0 20 20" width="16" height="16" aria-hidden="true">
          <circle cx="8.5" cy="8.5" r="5.5" fill="none" stroke="currentColor" strokeWidth="1.8" />
          <path d="M13 13l4 4" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" />
        </svg>
        <span className={s.label} aria-hidden="true">
          Search
        </span>
        <span className="sr-only">Search swarms, tasks, agents, files and messages</span>
        {key && (
          <kbd className={s.kbd} aria-hidden="true">
            {key}
          </kbd>
        )}
      </button>
      {open && <CommandPalette onClose={close} />}
    </>
  );
}
