const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
const pad = (n: number) => String(n).padStart(2, "0");

/** A time as the swarm's log names it, in UTC so the server and the browser write the same: "15:43 UTC". */
export function clock(iso: string | undefined): string {
  const t = Date.parse(iso ?? "");
  if (Number.isNaN(t)) return "";
  const d = new Date(t);
  return `${pad(d.getUTCHours())}:${pad(d.getUTCMinutes())} UTC`;
}

/** The day of a time, in UTC: "Dec 1". */
export function dayOf(iso: string | undefined): string {
  const t = Date.parse(iso ?? "");
  if (Number.isNaN(t)) return "";
  const d = new Date(t);
  return `${MONTHS[d.getUTCMonth()]} ${d.getUTCDate()}`;
}

/** A time with its day: "Dec 1, 15:43 UTC". */
export const at = (iso: string | undefined) => (iso ? `${dayOf(iso)}, ${clock(iso)}` : "");

/** Minutes between two times, rounded; NaN when either is missing. */
export function minutes(a: string | undefined, b: string | undefined): number {
  return Math.round((Date.parse(b ?? "") - Date.parse(a ?? "")) / 60_000);
}

/** A span of minutes as "16 min" or "2 h 24 min". */
export function span(min: number): string {
  if (!Number.isFinite(min)) return "";
  if (min < 60) return `${min} min`;
  const h = Math.floor(min / 60);
  const m = min % 60;
  return m ? `${h} h ${m} min` : `${h} h`;
}

/** "In erdos, " for an example from another swarm than the page's source, so a fixed example never passes for a live one. */
export function elsewhere(w: { host: string; handle: string; name: string }, source: { host: string; handle: string }): string {
  return w.host === source.host && w.handle === source.handle ? "" : `In ${w.name.length > 30 ? w.name.slice(0, 29) + "…" : w.name}, `;
}
