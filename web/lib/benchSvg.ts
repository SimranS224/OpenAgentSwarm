import type { Rate } from "./benchMath";
import { harnessHex } from "./growthSvg";

export type ArtRow = { key: string; harness?: string; rate: Rate };

/**
 * Groups' first-submission acceptance as a still forest plot with literal colours and no text, for a link preview:
 * a dot and its 95% interval per row on a 0–100% axis, and a dashed line for every agent together.
 */
export function benchSvg(rows: ArtRow[], pooled: Rate, { w = 600, h = 336, highlight }: { w?: number; h?: number; highlight?: string } = {}): string {
  const shown = rows.filter((r) => r.rate.p !== undefined);
  const list = shown.slice(0, 6);
  const hl = shown.find((r) => r.key === highlight);
  if (hl && !list.includes(hl)) list[list.length - 1] = hl;
  const pad = 22;
  const x = (p: number) => pad + p * (w - 2 * pad);
  const gap = Math.min(64, (h - 2 * pad) / Math.max(list.length, 1));
  const top = (h - gap * list.length) / 2 + gap / 2;
  const out: string[] = [`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${w} ${h}" width="${w}" height="${h}">`];
  for (const f of [0, 0.25, 0.5, 0.75, 1]) {
    out.push(`<line x1="${x(f).toFixed(1)}" y1="${pad}" x2="${x(f).toFixed(1)}" y2="${h - pad}" stroke="#1f2733" stroke-width="2" stroke-dasharray="2 8"/>`);
  }
  if (pooled.p !== undefined) {
    out.push(`<line x1="${x(pooled.p).toFixed(1)}" y1="${pad - 6}" x2="${x(pooled.p).toFixed(1)}" y2="${h - pad + 6}" stroke="#f5b83d" stroke-opacity="0.8" stroke-width="2.5" stroke-dasharray="6 6"/>`);
  }
  list.forEach((r, i) => {
    const y = top + i * gap;
    const c = r.harness ? harnessHex(r.harness) : "#7a8698";
    const few = r.rate.n < 5;
    const dim = highlight !== undefined && r.key !== highlight;
    out.push(`<g opacity="${dim ? 0.32 : 1}">`);
    if (highlight === r.key) out.push(`<rect x="6" y="${(y - gap / 2 + 4).toFixed(1)}" width="${w - 12}" height="${(gap - 8).toFixed(1)}" rx="14" fill="${c}" fill-opacity="0.1" stroke="${c}" stroke-opacity="0.45" stroke-width="2"/>`);
    if (r.rate.lo !== undefined && r.rate.hi !== undefined) {
      out.push(
        `<line x1="${x(r.rate.lo).toFixed(1)}" y1="${y.toFixed(1)}" x2="${x(r.rate.hi).toFixed(1)}" y2="${y.toFixed(1)}" stroke="${c}" stroke-opacity="${few ? 0.5 : 0.7}" stroke-width="10" stroke-linecap="round"${few ? ' stroke-dasharray="4 8"' : ""}/>`,
      );
    }
    const cx = x(r.rate.p ?? 0).toFixed(1);
    out.push(`<circle cx="${cx}" cy="${y.toFixed(1)}" r="20" fill="${c}" fill-opacity="0.16"/>`);
    out.push(few ? `<circle cx="${cx}" cy="${y.toFixed(1)}" r="10" fill="#07090c" stroke="${c}" stroke-width="4"/>` : `<circle cx="${cx}" cy="${y.toFixed(1)}" r="11" fill="${c}" stroke="#07090c" stroke-width="4"/>`);
    out.push("</g>");
  });
  out.push("</svg>");
  return out.join("");
}
