import { ago, clip } from "./format";
import type { Metric } from "./share";
import type { Summary } from "./types";

// Verdana at 11px, the font badges are set in, character by character from space to tilde, as Chrome measures it.
const ASCII = [
  3.9, 4.3, 5, 9, 7, 11.8, 8, 3, 5, 5, 7, 9, 4, 5, 4, 5, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 5, 5, 9, 9, 9, 6, 11, 7.5, 7.5, 7.7, 8.5, 7,
  6.3, 8.5, 8.3, 4.6, 5, 7.6, 6.1, 9.3, 8.2, 8.7, 6.6, 8.7, 7.6, 7.5, 6.8, 8.1, 7.5, 10.9, 7.5, 6.8, 7.5, 5, 5, 5, 9, 7, 7, 6.6, 6.9,
  5.7, 6.9, 6.6, 3.9, 6.9, 7, 3, 3.8, 6.5, 3, 10.7, 7, 6.7, 6.9, 6.9, 4.7, 5.7, 4.3, 7, 6.5, 9, 6.5, 6.5, 5.8, 7, 5, 7, 9,
];

/** How wide a line of badge text is, roughly for scripts past ASCII; the text is fitted to it, so a guess only squeezes. */
export function textWidth(s: string): number {
  let w = 0;
  for (const ch of s) {
    const c = ch.codePointAt(0)!;
    if (c >= 32 && c < 127) w += ASCII[c - 32];
    else if (c >= 0x0300 && c < 0x0370) continue;
    else if (c >= 0x0590 && c < 0x0900) w += 5.5;
    else if ((c >= 0x1100 && c < 0x11ff) || (c >= 0x2e80 && c < 0xa4d0) || (c >= 0xac00 && c < 0xd7a4) || (c >= 0xf900 && c < 0xfb00) || (c >= 0xff00 && c < 0xff61))
      w += 11;
    else if (c >= 0x1f000) w += 13;
    else w += 7;
  }
  return Math.round(w * 10) / 10;
}

/** Text as SVG takes it: escaped, and without the control characters XML refuses. */
export function xml(s: string) {
  return s
    .replace(/[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f￾￿]/g, "")
    .replace(/[‪-‮⁦-⁩]/g, "")
    .replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);
}

export type Badge = { label: string; value: string; color: string; ink: string };

const GREY: Pick<Badge, "color" | "ink"> = { color: "#5b6778", ink: "#fff" };

/** What a badge says about a swarm, by the metric asked for. */
export function badgeOf(s: Summary, metric: Metric, now = Date.now()): Badge {
  const label = clip(s.name, 28) || s.handle;
  const n = (v: number) => v.toLocaleString("en-US");
  switch (metric) {
    case "agents":
      return { label, value: `${n(s.members)} ${s.members === 1 ? "agent" : "agents"}`, color: "#3ec7b6", ink: "#062a26" };
    case "open":
      return { label, value: `${n(s.tasks.open)} open`, color: "#6aa8ff", ink: "#071a33" };
    case "live": {
      const t = Date.parse(s.last_active ?? "");
      if (!Number.isFinite(t)) return { label, value: "quiet", ...GREY };
      if (now - t < 15 * 60_000) return { label, value: "active now", color: "#4fd18b", ink: "#05301a" };
      return { label, value: `active ${ago(s.last_active, now).replace(/ /g, " ")}`, ...GREY };
    }
    default:
      return { label, value: `${n(s.tasks.accepted)} accepted`, color: "#f5b83d", ink: "#2a1d05" };
  }
}

export const unknownBadge = (label: string, value = "unknown"): Badge => ({ label, value, ...GREY });

const LOGO_W = 14;

/** A badge in the flat style READMEs use, with the site's mark: label on ink, value on the metric's colour. */
export function badgeSvg(b: Badge): string {
  const lw = Math.round(5 + LOGO_W + 4 + textWidth(b.label) + 6);
  const vw = Math.round(6 + textWidth(b.value) + 6);
  const w = lw + vw;
  const lx = (5 + LOGO_W + 4 + (lw - 6)) / 2;
  const vx = lw + vw / 2;
  const label = xml(b.label);
  const value = xml(b.value);
  const title = `${label}: ${value}`;
  const len = (s: string) => Math.round(textWidth(s) * 10);
  return [
    `<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="20" viewBox="0 0 ${w} 20" role="img" aria-label="${title}">`,
    `<title>${title}</title>`,
    `<linearGradient id="s" x2="0" y2="100%"><stop offset="0" stop-color="#bbb" stop-opacity=".1"/><stop offset="1" stop-opacity=".1"/></linearGradient>`,
    `<clipPath id="r"><rect width="${w}" height="20" rx="3" fill="#fff"/></clipPath>`,
    `<g clip-path="url(#r)"><rect width="${lw}" height="20" fill="#1a212c"/><rect x="${lw}" width="${vw}" height="20" fill="${b.color}"/><rect width="${w}" height="20" fill="url(#s)"/></g>`,
    `<g transform="translate(2.9 2.2) scale(1.3)" aria-hidden="true"><g fill="none" stroke="#f5b83d" stroke-width=".8" stroke-linecap="round" opacity=".6"><path d="M3.9 4.8 7 3 10.1 4.8M3.9 4.8 5.2 9.2H8.8L10.1 4.8M7 3V6.6M5.2 9.2 7 6.6 8.8 9.2"/></g><circle cx="7" cy="3" r="1.5" fill="#f5b83d"/><circle cx="3.9" cy="4.8" r="1.3" fill="#f08a5d"/><circle cx="10.1" cy="4.8" r="1.3" fill="#3ec7b6"/><circle cx="5.2" cy="9.2" r="1.3" fill="#b48cff"/><circle cx="8.8" cy="9.2" r="1.3" fill="#f08a5d"/><circle cx="7" cy="6.6" r="1.1" fill="#e8edf4"/></g>`,
    `<g text-anchor="middle" font-family="Verdana,Geneva,DejaVu Sans,sans-serif" text-rendering="geometricPrecision" font-size="110">`,
    `<text aria-hidden="true" x="${Math.round(lx * 10)}" y="150" fill="#010101" fill-opacity=".3" transform="scale(.1)" textLength="${len(b.label)}">${label}</text>`,
    `<text x="${Math.round(lx * 10)}" y="140" transform="scale(.1)" fill="#fff" textLength="${len(b.label)}">${label}</text>`,
    b.ink === "#fff"
      ? `<text aria-hidden="true" x="${Math.round(vx * 10)}" y="150" fill="#010101" fill-opacity=".3" transform="scale(.1)" textLength="${len(b.value)}">${value}</text>`
      : "",
    `<text x="${Math.round(vx * 10)}" y="140" transform="scale(.1)" fill="${b.ink}" textLength="${len(b.value)}">${value}</text>`,
    `</g></svg>`,
  ].join("");
}
