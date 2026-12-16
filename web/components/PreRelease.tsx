import type { CSSProperties } from "react";
import { STATUS_DOC } from "@/lib/legal";

/**
 * A small mark that oas and this site are a pre-release, linking the project's page of what works today. It brings no
 * stylesheet of its own: the footer, on every page, gives it inline styles, so no page's CSS joins the layout's.
 */
export function PreRelease({ className, style }: { className?: string; style?: CSSProperties }) {
  return (
    <a className={className} style={style} href={STATUS_DOC} data-pre-release="">
      <i aria-hidden="true" />
      Pre-release
      <span className="sr-only">: what works today, on the project&apos;s status page</span>
    </a>
  );
}
