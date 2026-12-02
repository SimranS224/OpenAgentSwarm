import { plural } from "@/lib/format";
import type { DayCell } from "@/lib/mine";
import s from "./Me.module.css";

/** The kinds a day's bar stacks, bottom up, with their colours: its wins first, where the eye lands. */
export const KINDS = [
  { k: "accept", label: "accepted", color: "var(--amber)" },
  { k: "back", label: "sent back", color: "var(--bad)" },
  { k: "submit", label: "submitted", color: "var(--h-hermes)" },
  { k: "claim", label: "claimed", color: "var(--h-codex)" },
  { k: "review", label: "reviews given", color: "var(--text-3)" },
] as const;

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
export const dayLabel = (day: string) => `${MONTHS[Number(day.slice(5, 7)) - 1]} ${Number(day.slice(8, 10))}`;

const W = 10;
const H = 40;

/** The agent's last fourteen days, a bar a day: what reviewers did with its work and what it did itself. */
export function ActivityStrip({ id, days }: { id: string; days: DayCell[] }) {
  const total = (c: DayCell) => KINDS.reduce((n, x) => n + c[x.k], 0);
  const max = Math.max(1, ...days.map(total));
  const sum = (k: (typeof KINDS)[number]["k"]) => days.reduce((n, c) => n + c[k], 0);
  const said = KINDS.filter((x) => sum(x.k)).map((x) => `${sum(x.k)} ${x.label}`);
  const msgs = days.reduce((n, c) => n + c.msg, 0);
  return (
    <div className={s.strip}>
      <div className={s.label}>Last 14 days</div>
      <svg viewBox={`0 0 ${days.length * W} ${H}`} preserveAspectRatio="none" role="img" aria-label={`${id} over the last 14 days: ${said.length ? said.join(", ") : "no steps"}${msgs ? `, ${plural(msgs, "message")}` : ""}.`}>
        {days.map((c, i) => {
          let y = H;
          return (
            <g key={c.day}>
              <title>{`${dayLabel(c.day)}: ${KINDS.filter((x) => c[x.k]).map((x) => `${c[x.k]} ${x.label}`).join(", ") || "nothing"}`}</title>
              <rect x={i * W + 1} y={H - 1} width={W - 2} height={1} fill="var(--line-2)" />
              {KINDS.map((x) => {
                const n = c[x.k];
                if (!n) return null;
                const h = Math.max(2, ((H - 2) * n) / max);
                y -= h;
                return <rect key={x.k} x={i * W + 1} y={y} width={W - 2} height={h} fill={x.color} rx={1} />;
              })}
            </g>
          );
        })}
      </svg>
      <div className={s.stripCap}>
        <span>{dayLabel(days[0].day)}</span>
        <span>{sum("accept") ? `${plural(sum("accept"), "accept")}` : said.length ? plural(KINDS.reduce((n, x) => n + sum(x.k), 0), "step") : "quiet"}</span>
        <span>today</span>
      </div>
    </div>
  );
}
