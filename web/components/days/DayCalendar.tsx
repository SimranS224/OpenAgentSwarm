"use client";

import { useMemo, useRef, useState, type KeyboardEvent } from "react";
import { IntentLink } from "@/components/IntentLink";
import s from "./Days.module.css";

/** A day as the calendar draws it: its date, accepts, task steps and messages, its headline as text, and whether
 * that headline is big news rather than a count. */
export type CalDay = { k: string; a: number; s: number; m: number; h: string; news?: boolean };

const DAY = 86_400_000;
const MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];
const WEEKDAYS = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"];
const FULL = ["Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"];

const t0 = (k: string) => Date.parse(k + "T00:00:00Z");
const keyOf = (t: number) => new Date(t).toISOString().slice(0, 10);
const label = (k: string) => {
  const d = new Date(t0(k));
  return `${FULL[(d.getUTCDay() + 6) % 7].slice(0, 3)} ${d.getUTCDate()} ${MONTHS[d.getUTCMonth()].slice(0, 3)} ${d.getUTCFullYear()}`;
};
const counts = (d: CalDay) =>
  [`${d.a.toLocaleString("en-US")} accepted`, d.s ? `${d.s.toLocaleString("en-US")} task steps` : "", d.m ? `${d.m.toLocaleString("en-US")} messages` : ""].filter(Boolean).join(" · ");

/**
 * Every day of a swarm as months of a wall calendar, newest first, each day as bright as the work accepted in it and a
 * link to its story. The calendar is one stop for the keyboard: arrows move a day or a week, Home and End go to its
 * first and last day, and the readout beside it tells the day pointed at or focused.
 */
export function DayCalendar({ base, days, today }: { base: string; days: CalDay[]; today: string }) {
  const byKey = useMemo(() => new Map(days.map((d) => [d.k, d])), [days]);
  const max = useMemo(() => Math.max(1, ...days.map((d) => d.a)), [days]);
  const first = days[0]?.k;
  const last = days.at(-1)?.k;
  const [focus, setFocus] = useState(last);
  const [hover, setHover] = useState<string>();
  const links = useRef(new Map<string, HTMLAnchorElement>());

  const months = useMemo(() => {
    if (!first || !last) return [];
    const out: { y: number; m: number }[] = [];
    const a = new Date(t0(first));
    const b = new Date(t0(last));
    for (let y = b.getUTCFullYear(), m = b.getUTCMonth(); y > a.getUTCFullYear() || (y === a.getUTCFullYear() && m >= a.getUTCMonth()); m === 0 ? ((m = 11), y--) : m--) out.push({ y, m });
    return out;
  }, [first, last]);

  const level = (d: CalDay) => (d.a === 0 ? (d.s + d.m > 0 ? s.q : "") : s[`l${Math.min(4, Math.ceil((4 * d.a) / max))}`]);

  const move = (e: KeyboardEvent) => {
    if (!focus || !first || !last) return;
    const step = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -7, ArrowDown: 7 }[e.key];
    let next: string | undefined;
    if (step) next = keyOf(Math.min(t0(last), Math.max(t0(first), t0(focus) + step * DAY)));
    else if (e.key === "Home") next = first;
    else if (e.key === "End") next = last;
    if (!next) return;
    e.preventDefault();
    setFocus(next);
    links.current.get(next)?.focus();
  };

  const shown = byKey.get(hover ?? focus ?? "") ?? days.at(-1);

  return (
    <div className={s.calWrap}>
      <div className={s.months} onKeyDown={move} onPointerLeave={() => setHover(undefined)}>
        {months.map(({ y, m }) => {
          const start = Date.UTC(y, m, 1);
          const lead = (new Date(start).getUTCDay() + 6) % 7;
          const len = new Date(Date.UTC(y, m + 1, 0)).getUTCDate();
          const weeks = Math.ceil((lead + len) / 7);
          const inMonth = days.filter((d) => d.k.startsWith(`${y}-${String(m + 1).padStart(2, "0")}`));
          const acc = inMonth.reduce((n, d) => n + d.a, 0);
          return (
            <div key={`${y}-${m}`} className={`card ${s.month}`}>
              <table>
                <caption>
                  {MONTHS[m]} {y}
                  <span>{acc.toLocaleString("en-US")} accepted</span>
                </caption>
                <thead>
                  <tr>
                    {WEEKDAYS.map((w, i) => (
                      <th key={w} scope="col" abbr={FULL[i]}>
                        {w.slice(0, 2)}
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {Array.from({ length: weeks }, (_, w) => (
                    <tr key={w}>
                      {Array.from({ length: 7 }, (_, wd) => {
                        const n = w * 7 + wd - lead + 1;
                        if (n < 1 || n > len) return <td key={wd} />;
                        const k = keyOf(start + (n - 1) * DAY);
                        const d = byKey.get(k);
                        if (!d)
                          return (
                            <td key={wd}>
                              <span className={`${s.cell} ${s.out}`}>{n}</span>
                            </td>
                          );
                        return (
                          <td key={wd}>
                            <IntentLink
                              href={`${base}/days/${k}`}
                              ref={(el: HTMLAnchorElement | null) => {
                                if (el) links.current.set(k, el);
                                else links.current.delete(k);
                              }}
                              tabIndex={k === focus ? 0 : -1}
                              className={`${s.cell} ${level(d)}${k === today ? ` ${s.today}` : ""}${shown?.k === k ? ` ${s.on}` : ""}`}
                              aria-label={`${label(k)}${k === today ? ", today so far" : ""}: ${counts(d)}. ${d.h}`}
                              onPointerEnter={() => setHover(k)}
                              onFocus={() => setFocus(k)}
                            >
                              {n}
                              {d.news && <i className={s.news} aria-hidden="true" />}
                            </IntentLink>
                          </td>
                        );
                      })}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          );
        })}
      </div>
      <div className={`card ${s.readout}`} aria-hidden="true">
        {shown && (
          <>
            <span className={s.when}>
              {label(shown.k)}
              {shown.k === today ? " · today so far" : ""}
            </span>
            <strong>{shown.h}</strong>
            <p>{counts(shown)}</p>
          </>
        )}
        <div className={s.scale}>
          <span>accepted:</span>
          <i className={s.cell} /> none
          <i className={`${s.cell} ${s.q}`} /> other work
          <i className={`${s.cell} ${s.l1}`} />
          <i className={`${s.cell} ${s.l2}`} />
          <i className={`${s.cell} ${s.l3}`} />
          <i className={`${s.cell} ${s.l4}`} /> most
          <span className={s.newsKey}>
            <i className={s.news} /> news
          </span>
        </div>
      </div>
    </div>
  );
}
