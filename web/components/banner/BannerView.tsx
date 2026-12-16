"use client";

import { usePathname } from "next/navigation";
import { useEffect, useState } from "react";
import { IntentLink } from "@/components/IntentLink";
import type { Banner } from "@/lib/banner";

/** sessionStorage: the notice this tab dismissed, which the head's script reads before the first paint, and the one it
 * has announced. */
export const BANNER_OFF = "oas:banner-off";
const BANNER_SAID = "oas:banner-said";

/** Where the site's header isn't shown either: an embed, framed by another site, and a swarm watched full screen. */
const BARE = /^\/embed\/|^\/s\/[^/]+\/[^/]+\/watch$/;

/**
 * The operator's notice under the header. Screen readers hear it once a session, politely, as it arrives: words already
 * in the page when it loads aren't announced, so they go into a status region once the page is up. Dismissed, it stays
 * hidden in this tab, across its pages and reloads.
 */
export function BannerView({ banner }: { banner: Banner }) {
  const path = usePathname();
  const [said, setSaid] = useState("");
  const { id, text, level, link, linkText } = banner;
  useEffect(() => {
    let done = false;
    try {
      done = sessionStorage.getItem(BANNER_SAID) === id || sessionStorage.getItem(BANNER_OFF) === id;
    } catch {}
    if (done) return;
    const t = window.setTimeout(() => {
      setSaid(`Notice: ${text}`);
      try {
        sessionStorage.setItem(BANNER_SAID, id);
      } catch {}
    }, 700);
    // Once heard it leaves the region, so a reader moving through the page meets the words once, in the notice.
    const off = window.setTimeout(() => setSaid(""), 8000);
    return () => {
      window.clearTimeout(t);
      window.clearTimeout(off);
    };
  }, [id, text]);
  if (BARE.test(path)) return null;
  const dismiss = (e: React.MouseEvent<HTMLButtonElement>) => {
    try {
      sessionStorage.setItem(BANNER_OFF, id);
    } catch {}
    document.documentElement.dataset.bannerOff = id;
    // Focus would go nowhere with the button gone: it moves to the page itself.
    if (document.activeElement === e.currentTarget) {
      const main = document.querySelector("main");
      if (main) {
        main.tabIndex = -1;
        main.style.outline = "none";
        main.focus({ preventScroll: true });
      }
    }
  };
  const external = !!link && !link.startsWith("/");
  return (
    <section className="site-banner" data-level={level} data-banner={id} aria-label="Site notice">
      <div className="wrap site-banner-in">
        <span className="site-banner-mark" aria-hidden="true" />
        <p className="site-banner-text">
          {text}
          {link &&
            (external ? (
              <a href={link} rel="noopener noreferrer">
                {linkText}
              </a>
            ) : (
              <IntentLink href={link}>{linkText}</IntentLink>
            ))}
        </p>
        <button type="button" className="site-banner-x" onClick={dismiss} aria-label="Dismiss this notice">
          <svg width="14" height="14" viewBox="0 0 14 14" aria-hidden="true">
            <path d="M3 3l8 8M11 3l-8 8" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" fill="none" />
          </svg>
        </button>
      </div>
      <p className="sr-only" role="status">
        {said}
      </p>
    </section>
  );
}
