"use client";

import dynamic from "next/dynamic";
import { useCallback, useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import s from "./Search.module.css";

/** Offline, where the service worker's page has no copy of the palette, it can't load: the button then closes again
 * rather than take the page down with it. */
function Unloaded({ onClose }: { onClose: () => void }) {
  useEffect(() => onClose(), [onClose]);
  return null;
}

const load = () => import("./CommandPalette").catch(() => ({ default: Unloaded }));
const CommandPalette = dynamic(load, { ssr: false });

/**
 * The header's search button, and ⌘K / Ctrl-K anywhere the header shows: both open the command palette, loaded on
 * first use and drawn at the end of the body, above everything the page draws. Where the header is hidden (Watch, an
 * embed) the shortcut is left to the browser.
 */
export function SearchTrigger() {
  const [open, setOpen] = useState(false);
  const [key, setKey] = useState("");
  const trigger = useRef<HTMLButtonElement>(null);
  const back = useRef<HTMLElement | null>(null);
  const isOpen = useRef(false);

  const show = useCallback(() => {
    back.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    isOpen.current = true;
    setOpen(true);
  }, []);
  /** Closes the palette; focus goes back where it was, or to this button if that is gone, unless the palette went to another page. */
  const close = useCallback((went?: boolean) => {
    isOpen.current = false;
    setOpen(false);
    if (!went) (back.current?.isConnected ? back.current : trigger.current)?.focus();
  }, []);

  useEffect(() => {
    setKey(/Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent) ? "⌘K" : "Ctrl K");
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && !e.altKey && !e.shiftKey && e.key.toLowerCase() === "k") {
        if (!isOpen.current && !trigger.current?.getClientRects().length) return;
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
        ref={trigger}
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
        <kbd className={s.kbd} aria-hidden="true">
          {key}
        </kbd>
      </button>
      {open && createPortal(<CommandPalette onClose={close} />, document.body)}
    </>
  );
}
