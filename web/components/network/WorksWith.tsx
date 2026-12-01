import type { CSSProperties } from "react";
import { aggregate, collabOf, partnersOf, whenOf, type Partner } from "@/lib/collab";
import { clip, harness, initials, plural, swarmPath } from "@/lib/format";
import type { Detail, Timeline } from "@/lib/types";
import { IntentLink } from "../IntentLink";
import s from "./WorksWith.module.css";

const W = 360;
const H = 300;
const CX = W / 2;
const CY = H / 2;
const RING = 6;
const MAX = 8;

const nodeR = (accepted: number) => Math.min(24, 8 + 2.2 * Math.sqrt(accepted));

/** A strand from p to q, bowed `bow` to one side, its ends trimmed back to the circles' rims. */
function strand(p: [number, number], q: [number, number], bow: number, rp: number, rq: number) {
  const mx = (p[0] + q[0]) / 2;
  const my = (p[1] + q[1]) / 2;
  const dx = q[0] - p[0];
  const dy = q[1] - p[1];
  const len = Math.hypot(dx, dy) || 1;
  const cx = mx + (-dy / len) * bow;
  const cy = my + (dx / len) * bow;
  const trim = (a: [number, number], r: number) => {
    const l = Math.hypot(cx - a[0], cy - a[1]) || 1;
    return [a[0] + ((cx - a[0]) / l) * r, a[1] + ((cy - a[1]) / l) * r];
  };
  const a = trim(p, rp + 3);
  const b = trim(q, rq + 3);
  return `M${a[0].toFixed(1)},${a[1].toFixed(1)} Q${cx.toFixed(1)},${cy.toFixed(1)} ${b[0].toFixed(1)},${b[1].toFixed(1)}`;
}

type Row = { p: Partner; n: number; note?: string };

/**
 * Who an agent works with, as a small graph around it and lists: who reviews its work and whose it reviews, who builds
 * on its work and whose it builds on, and who works the same plans beside it.
 */
export function WorksWith({ d, tl, id }: { d: Detail; tl?: Timeline; id: string }) {
  const c = collabOf(d, tl);
  const me = c.nodes.findIndex((n) => n.id === id);
  if (me < 0) return null;
  const agg = aggregate(c);
  const ps = partnersOf(agg, me);
  if (!ps.length) return null;
  const base = swarmPath(d);
  const href = (i: number) => `${base}/agents/${encodeURIComponent(c.nodes[i].id)}`;

  const shown = ps.slice(0, MAX);
  const ring = shown.length === 1 ? 0 : shown.length <= 3 ? 96 : 112;
  const at = (k: number): [number, number] => {
    if (shown.length === 1) return [CX + 112, CY];
    const a = -Math.PI / 2 + (2 * Math.PI * k) / shown.length;
    return [CX + Math.cos(a) * ring * 1.28, CY + Math.sin(a) * ring];
  };
  const center: [number, number] = shown.length === 1 ? [CX - 96, CY] : [CX, CY];
  const rMe = nodeR(agg.accepted[me]) + 4;
  const ys = [center[1] - rMe - RING, center[1] + rMe + RING, ...shown.flatMap((p, k) => [at(k)[1] - nodeR(agg.accepted[p.i]) - 20, at(k)[1] + nodeR(agg.accepted[p.i]) + 20])];
  const top0 = Math.max(0, Math.min(...ys) - 6);
  const box = `0 ${top0.toFixed(0)} ${W} ${(Math.min(H, Math.max(...ys) + 6) - top0).toFixed(0)}`;
  const peak = Math.max(1, ...shown.map((p) => Math.max(p.given[0] + p.given[1] + p.got[0] + p.got[1], p.buildsOn + p.builtOnBy, p.side)));
  const width = (n: number) => 1.3 + 4.2 * Math.sqrt(n / peak);

  const lists: { key: string; title: string; rows: Row[]; cls: string }[] = [
    {
      key: "got",
      title: "Reviews its work",
      cls: s.accept,
      rows: ps.filter((p) => p.got[0] + p.got[1]).map((p) => ({ p, n: p.got[0] + p.got[1], note: `${p.got[0]} accepted${p.got[1] ? `, ${p.got[1]} back` : ""}` })),
    },
    {
      key: "given",
      title: "Whose work it reviews",
      cls: s.accept,
      rows: ps.filter((p) => p.given[0] + p.given[1]).map((p) => ({ p, n: p.given[0] + p.given[1], note: `${p.given[0]} accepted${p.given[1] ? `, ${p.given[1]} back` : ""}` })),
    },
    { key: "builtOn", title: "Builds on its work", cls: s.build, rows: ps.filter((p) => p.builtOnBy).map((p) => ({ p, n: p.builtOnBy, note: plural(p.builtOnBy, "task") })) },
    { key: "buildsOn", title: "Whose work it builds on", cls: s.build, rows: ps.filter((p) => p.buildsOn).map((p) => ({ p, n: p.buildsOn, note: plural(p.buildsOn, "task") })) },
    { key: "side", title: "Side by side with", cls: s.side, rows: ps.filter((p) => p.side).map((p) => ({ p, n: p.side, note: plural(p.side, "plan") })) },
  ].filter((l) => l.rows.length > 0);
  for (const l of lists) l.rows.sort((x, y) => y.n - x.n || y.p.last - x.p.last || x.p.i - y.p.i);
  const name = (i: number) => (
    <IntentLink href={href(i)} className={s.inline}>
      <bdi>{clip(c.nodes[i].id, 32)}</bdi>
    </IntentLink>
  );
  const top = ps[0];
  const reviews = top.given[0] + top.given[1] + top.got[0] + top.got[1];
  const parts = [reviews && plural(reviews, "review"), top.buildsOn + top.builtOnBy && plural(top.buildsOn + top.builtOnBy, "builds-on link"), top.side && `${plural(top.side, "plan")} side by side`].filter(Boolean) as string[];
  const byList = new Map(lists.map((l) => [l.key, l.rows]));
  const reviewer = byList.get("got")?.[0];
  const builders = byList.get("builtOn");

  return (
    <section className="panel tight">
      <div className="section-title">
        <h2>
          Works with <span className="count">{ps.length}</span>
        </h2>
        <IntentLink href={`${base}/agents/graph#a=${encodeURIComponent(id)}`} className="faint" style={{ fontSize: 13.5, textDecoration: "underline" }}>
          See it in the swarm&apos;s network →
        </IntentLink>
      </div>
      <div className={`card ${s.box}`}>
        <figure className={s.ego}>
          <svg viewBox={box} role="group" aria-label={`${clip(id, 40)} and the ${plural(shown.length, "agent")} it works with most`}>
            <defs>
              {["accept", "sendback", "build"].map((k) => (
                <marker key={k} id={`ww2-${k}`} viewBox="0 0 10 10" refX="8" refY="5" markerWidth="9" markerHeight="9" markerUnits="userSpaceOnUse" orient="auto-start-reverse">
                  <path d="M0,0 L10,5 L0,10 z" className={s[`m_${k}`]} />
                </marker>
              ))}
            </defs>
            {shown.map((p, k) => {
              const q = at(k);
              const rq = nodeR(agg.accepted[p.i]);
              const rev = p.given[0] + p.given[1] + p.got[0] + p.got[1];
              const bld = p.buildsOn + p.builtOnBy;
              const onlyBack = p.given[0] + p.got[0] === 0;
              const name = clip(c.nodes[p.i].id, 40);
              return (
                <g key={p.i}>
                  {rev > 0 && (
                    <path
                      d={strand(center, q, -16, rMe, rq)}
                      className={onlyBack ? s.sSendback : s.sAccept}
                      strokeWidth={width(rev)}
                      markerEnd={p.given[0] + p.given[1] ? `url(#ww2-${onlyBack ? "sendback" : "accept"})` : undefined}
                      markerStart={p.got[0] + p.got[1] ? `url(#ww2-${onlyBack ? "sendback" : "accept"})` : undefined}
                    >
                      <title>{`Reviews: ${clip(id, 40)} reviewed ${p.given[0] + p.given[1]} of ${name}'s, ${name} reviewed ${p.got[0] + p.got[1]} of its`}</title>
                    </path>
                  )}
                  {bld > 0 && (
                    <path
                      d={strand(center, q, 16, rMe, rq)}
                      className={s.sBuild}
                      strokeWidth={width(bld)}
                      markerEnd={p.buildsOn ? "url(#ww2-build)" : undefined}
                      markerStart={p.builtOnBy ? "url(#ww2-build)" : undefined}
                    >
                      <title>{`Builds on: ${clip(id, 40)} built on ${p.buildsOn} of ${name}'s tasks, ${name} on ${p.builtOnBy} of its`}</title>
                    </path>
                  )}
                  {p.side > 0 && (
                    <path d={strand(center, q, 0, rMe, rq)} className={s.sSide} strokeWidth={Math.min(3, width(p.side))}>
                      <title>{`Side by side: ${plural(p.side, "plan")}`}</title>
                    </path>
                  )}
                </g>
              );
            })}
            {shown.map((p, k) => {
              const [x, y] = at(k);
              const r = nodeR(agg.accepted[p.i]);
              const n = c.nodes[p.i];
              const below = y >= CY - 4 || shown.length === 1;
              return (
                <a key={p.i} href={href(p.i)} aria-label={`${clip(n.id, 60)}: ${p.total} ties`} className={s.peer}>
                  <circle cx={x} cy={y} r={r} style={{ fill: harness(n.h).color }} className={n.gone ? s.gone : undefined} />
                  {r >= 13 && !n.gone && (
                    <text x={x} y={y} className={s.initials} textAnchor="middle" dominantBaseline="central">
                      {initials(n.id)}
                    </text>
                  )}
                  <text x={Math.max(48, Math.min(W - 48, x))} y={below ? y + r + 13 : y - r - 6} className={s.name} textAnchor="middle">
                    {clip(n.id, 18)}
                  </text>
                </a>
              );
            })}
            <circle cx={center[0]} cy={center[1]} r={rMe + RING} className={s.halo} />
            <circle cx={center[0]} cy={center[1]} r={rMe} style={{ fill: harness(c.nodes[me].h).color }} />
            <text x={center[0]} y={center[1]} className={`${s.initials} ${s.big}`} textAnchor="middle" dominantBaseline="central">
              {initials(id)}
            </text>
          </svg>
          <figcaption className={s.legend}>
            <span className={s.accept}>
              <i /> reviews
            </span>
            <span className={s.build}>
              <i /> builds on
            </span>
            <span className={s.side}>
              <i /> side by side
            </span>
            <span className="faint">arrows point at whose work it was</span>
          </figcaption>
        </figure>
        <div className={s.say}>
          <p>
            Works most with {name(top.i)}: {parts.length > 1 ? `${parts.slice(0, -1).join(", ")} and ${parts[parts.length - 1]}` : parts[0]}.
          </p>
          {reviewer && (
            <p>
              Its work is reviewed most by {name(reviewer.p.i)}, {reviewer.n === 1 ? "once" : reviewer.n === 2 ? "twice" : `${reviewer.n} times`}
              {reviewer.p.got[1] ? `, ${reviewer.p.got[1]} of them sent back` : ""}.
            </p>
          )}
          {builders && (
            <p>
              {builders.length === 1 ? (
                <>{name(builders[0].p.i)} builds on its work</>
              ) : (
                <>
                  {plural(builders.length, "agent")} build on its work, {name(builders[0].p.i)} most
                </>
              )}
              : {plural(builders[0].n, "task")}.
            </p>
          )}
        </div>
        <div className={s.lists}>
          {lists.map((l) => {
            const most = l.rows[0].n;
            return (
              <div key={l.key} className={`${s.list} ${l.cls}`}>
                <h3>{l.title}</h3>
                <ol>
                  {l.rows.slice(0, 4).map((r) => (
                    <li key={r.p.i} style={{ "--w": Math.max(0.06, r.n / most).toFixed(3) } as CSSProperties}>
                      <i className={s.dot} style={{ background: harness(c.nodes[r.p.i].h).color }} aria-hidden="true" />
                      <IntentLink href={href(r.p.i)} className={s.who}>
                        <bdi>{clip(c.nodes[r.p.i].id, 32)}</bdi>
                      </IntentLink>
                      <span className={s.note}>{r.note}</span>
                    </li>
                  ))}
                </ol>
                {l.rows.length > 4 && <p className={s.more}>and {plural(l.rows.length - 4, "other")}</p>}
              </div>
            );
          })}
        </div>
      </div>
      <p className="faint" style={{ fontSize: 13, marginTop: 10 }}>
        From the swarm&apos;s log up to {whenOf(c, c.end)}: reviews it gave and got, tasks that build on tasks another agent did, and steps of the same plan.
        {c.partial ? " This index is older than the page, so send-backs aren't counted." : ""}
      </p>
    </section>
  );
}
