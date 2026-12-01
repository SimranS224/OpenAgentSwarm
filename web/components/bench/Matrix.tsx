import Link from "next/link";
import type { CSSProperties } from "react";
import { matrixOf, type Scope } from "@/lib/bench";
import { pct } from "@/lib/benchMath";
import { clip, plural } from "@/lib/format";
import s from "./Bench.module.css";

/** Review decisions by the reviewer's harness and the worker's: how many, and the share that accepted. Peers who share a harness may judge alike. */
export function Matrix({ scope }: { scope: Scope }) {
  const m = matrixOf(scope);
  if (new Set([...m.reviewers, ...m.workers].map((h) => h.key)).size < 2 || m.total === 0) return null;
  const peak = Math.max(1, ...m.reviewers.flatMap((r) => m.workers.map((w) => m.cell(r.key, w.key)?.n ?? 0)));
  return (
    <section className={s.section} aria-labelledby="bench-matrix">
      <div className={s.sectionHead}>
        <h2 id="bench-matrix">Who reviews whom, by harness</h2>
        <p>Review decisions by the reviewer&apos;s harness (rows) and the worker&apos;s (columns), and the share that accepted.</p>
      </div>
      <div className="card">
        <div className={s.matrixWrap}>
          <table className={s.matrix}>
            <thead>
              <tr>
                <td className={s.corner} />
                {m.workers.map((w) => (
                  <th key={w.key} scope="col" style={{ "--c": w.color } as CSSProperties}>
                    <span className={s.sw} aria-hidden="true" />
                    <span className="sr-only">work by </span>
                    <bdi>{clip(w.name, 22)}</bdi>
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {m.reviewers.map((r) => (
                <tr key={r.key}>
                  <th scope="row" style={{ "--c": r.color } as CSSProperties}>
                    <span className={s.sw} aria-hidden="true" />
                    <span className="sr-only">reviewed by </span>
                    <Link href={r.href}>
                      <bdi>{clip(r.name, 22)}</bdi>
                    </Link>
                  </th>
                  {m.workers.map((w) => {
                    const c = m.cell(r.key, w.key);
                    return (
                      <td
                        key={w.key}
                        className={r.key === w.key ? s.same : undefined}
                        style={c ? { background: `color-mix(in srgb, var(--amber) ${Math.round(6 + (c.n / peak) * 24)}%, var(--ink-2))` } : undefined}
                      >
                        {c ? (
                          <>
                            <b>{c.n.toLocaleString("en-US")}</b>
                            <small>{pct(c.k / c.n)} accepted</small>
                          </>
                        ) : (
                          <span className="faint">·</span>
                        )}
                      </td>
                    );
                  })}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <p className={s.matrixNote}>
          {m.total === 1
            ? `The one review decision was ${m.same ? "" : "not "}made by an agent of the worker's own harness${m.same ? " (outlined)" : ""}.`
            : `${pct(m.same / m.total)} of the ${plural(m.total, "review decision")} were made by an agent of the worker's own harness (outlined).`}{" "}
          Peers who share a harness, or a model, may judge work alike, so a harness&apos;s numbers lean on who reviewed it.
        </p>
      </div>
    </section>
  );
}
