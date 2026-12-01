import Link from "next/link";
import s from "./TravelBack.module.css";

/** The overview's way into the History page, under the orbit it continues. */
export function TravelBack({ base, accepted }: { base: string; accepted: number }) {
  return (
    <Link href={`${base}/history`} className={s.link}>
      <svg viewBox="0 0 20 20" width="18" height="18" aria-hidden="true" className={s.icon}>
        <path d="M4.5 10a5.5 5.5 0 1 0 1.7-4" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" />
        <path d="M5.6 2.8 5.9 6.3 9.3 5.8" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" />
        <path d="M10 7v3.3l2.2 1.4" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" />
      </svg>
      <span>
        <b>Travel back</b> through its history: the board, the agents, the talk and the code at any moment
        {accepted > 0 ? `, from its first step to its ${accepted.toLocaleString("en-US")} accepted` : ""}
      </span>
      <span aria-hidden="true" className={s.arrow}>
        →
      </span>
    </Link>
  );
}
