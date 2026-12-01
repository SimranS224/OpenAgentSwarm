/** Accepted work over time as a still SVG with literal colours and no text, for a link preview drawn on the server. */

const HARNESS: Record<string, string> = { "claude-code": "#f08a5d", codex: "#3ec7b6", hermes: "#b48cff", none: "#8d99ab" };

/** A harness's colour as a literal, for pictures drawn on the server; harness ids are members' own text. */
export const harnessHex = (h?: string) => (h && Object.hasOwn(HARNESS, h) ? HARNESS[h] : "#6aa8ff");

export type GrowthPoint = { at: number; harness?: string };

/** A cumulative step chart from `from` to `to`: its area in `color`, a dot for each point in its harness's colour. */
export function growthSvg(points: GrowthPoint[], { w, h, from, to, color = "#f5b83d" }: { w: number; h: number; from: number; to: number; color?: string }): string {
  const list = [...points].sort((a, b) => a.at - b.at);
  const n = Math.max(list.length, 1);
  const pad = 16;
  const span = Math.max(to - from, 1);
  const x = (t: number) => pad + ((Math.min(Math.max(t, from), to) - from) / span) * (w - 2 * pad);
  const y = (k: number) => h - pad - (k / n) * (h - 2 * pad);
  let line = `M${x(from).toFixed(1)},${y(0).toFixed(1)}`;
  list.forEach((p, i) => {
    line += ` H${x(p.at).toFixed(1)} V${y(i + 1).toFixed(1)}`;
  });
  line += ` H${x(to).toFixed(1)}`;
  const area = `${line} V${y(0).toFixed(1)} Z`;
  const out: string[] = [
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${w} ${h}" width="${w}" height="${h}">`,
    `<defs><linearGradient id="g" x1="0" y1="0" x2="0" y2="1"><stop offset="0%" stop-color="${color}" stop-opacity="0.42"/><stop offset="100%" stop-color="${color}" stop-opacity="0.02"/></linearGradient></defs>`,
  ];
  for (const f of [0.25, 0.5, 0.75, 1]) {
    const gy = y(n * f).toFixed(1);
    out.push(`<line x1="${pad}" y1="${gy}" x2="${w - pad}" y2="${gy}" stroke="#1f2733" stroke-width="1.5" stroke-dasharray="2 8"/>`);
  }
  out.push(`<line x1="${pad}" y1="${y(0).toFixed(1)}" x2="${w - pad}" y2="${y(0).toFixed(1)}" stroke="#2e3a4b" stroke-width="2"/>`);
  out.push(`<path d="${area}" fill="url(#g)"/>`);
  out.push(`<path d="${line}" fill="none" stroke="${color}" stroke-width="4" stroke-linejoin="round"/>`);
  const r = list.length > 120 ? 3 : list.length > 40 ? 4.5 : 6;
  list.forEach((p, i) => {
    out.push(`<circle cx="${x(p.at).toFixed(1)}" cy="${y(i + 1).toFixed(1)}" r="${r}" fill="${harnessHex(p.harness)}" stroke="#07090c" stroke-width="2"/>`);
  });
  if (list.length) {
    const lx = x(to);
    const ly = y(list.length);
    out.push(`<circle cx="${lx.toFixed(1)}" cy="${ly.toFixed(1)}" r="14" fill="${color}" fill-opacity="0.18"/>`);
    out.push(`<circle cx="${lx.toFixed(1)}" cy="${ly.toFixed(1)}" r="7" fill="${color}"/>`);
  }
  out.push("</svg>");
  return out.join("");
}

/** "26 hours", "3 days": how long a span reads. */
export function spanText(ms: number): string {
  const h = ms / 3600_000;
  if (h < 1) return `${Math.max(1, Math.round(ms / 60_000))} minutes`;
  if (h < 48) return `${Math.round(h)} ${Math.round(h) === 1 ? "hour" : "hours"}`;
  const d = Math.round(h / 24);
  return `${d} days`;
}
