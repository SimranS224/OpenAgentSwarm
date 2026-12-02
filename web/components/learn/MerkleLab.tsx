"use client";

import { useMemo, useState } from "react";
import type { LogEvent } from "@/lib/learn/types";
import { base64, hex, leafHash, nodeHash, sha256, utf8 } from "@/lib/learn/sha256";
import { RuleLine } from "./Steps";
import s from "./Learn.module.css";

type Entry = { label: string; bytes: string };
type TNode = { lo: number; hi: number; hash: Uint8Array; level: number; kids?: [TNode, TNode] };

/** The RFC 6962 tree over leaves lo..hi, split at the largest power of two below its size. */
function build(leaves: Uint8Array[], lo = 0, hi = leaves.length): TNode {
  if (hi - lo === 1) return { lo, hi, hash: leaves[lo], level: 0 };
  let k = 1;
  while (k * 2 < hi - lo) k *= 2;
  const l = build(leaves, lo, lo + k);
  const r = build(leaves, lo + k, hi);
  return { lo, hi, hash: nodeHash(l.hash, r.hash), level: Math.max(l.level, r.level) + 1, kids: [l, r] };
}

const leavesOf = (es: Entry[]) => es.map((e) => leafHash(sha256(utf8(e.bytes))));

function Tree({ root, n, bad, w, className, labels }: { root: TNode; n: number; bad: number; w: number; className: string; labels: string[] }) {
  const narrow = w < 500;
  const top = 26;
  const dy = narrow ? 58 : 54;
  const h = top + (root.level + 1) * dy + (narrow ? 40 : 46);
  const slot = (w - 20) / n;
  const X = (i: number) => 10 + slot * (i + 0.5);
  const Y = (level: number) => top + (root.level - level) * dy;
  const xs = new Map<string, number>();
  const key = (t: TNode) => `${t.lo}-${t.hi}`;
  const place = (t: TNode): number => {
    const x = t.kids ? (place(t.kids[0]) + place(t.kids[1])) / 2 : X(t.lo);
    xs.set(key(t), x);
    return x;
  };
  place(root);
  const edges: React.ReactNode[] = [];
  const nodes: React.ReactNode[] = [];
  const draw = (t: TNode) => {
    const x = xs.get(key(t))!;
    const y = Y(t.level);
    const tainted = bad >= t.lo && bad < t.hi;
    for (const k of t.kids ?? []) {
      edges.push(<line key={key(k)} x1={x} y1={y + 12} x2={xs.get(key(k))} y2={Y(k.level) - 12} stroke={bad >= k.lo && bad < k.hi ? "var(--bad)" : "var(--line-2)"} strokeWidth={1.5} />);
      draw(k);
    }
    const bw = narrow ? 44 : t === root ? 96 : 70;
    nodes.push(
      <g key={key(t)}>
        <rect x={x - bw / 2} y={y - 12} width={bw} height={24} rx={6} fill={t === root ? "color-mix(in srgb, var(--amber) 16%, var(--ink-2))" : t.kids ? "var(--ink-2)" : "var(--ink-3)"} stroke={tainted ? "var(--bad)" : t === root ? "var(--amber)" : "var(--line-2)"} strokeWidth={tainted || t === root ? 2 : 1.2} />
        <text x={x} y={y + 4} textAnchor="middle" className={s.mono} fill={tainted ? "var(--bad)" : "var(--text)"}>
          {hex(t.hash).slice(0, narrow ? 4 : t === root ? 10 : 6)}
        </text>
      </g>,
    );
  };
  draw(root);
  return (
    <svg viewBox={`0 0 ${w} ${h}`} className={`${s.svg} ${className}`} aria-hidden="true">
      <text x={10} y={12} className={s.cap}>
        root
      </text>
      {edges}
      {nodes}
      {labels.map((l, i) => (
        <text key={i} x={X(i)} y={Y(0) + 30} textAnchor="middle" className={s.mono} fill={i === bad ? "var(--bad)" : "var(--text-3)"}>
          {l}
        </text>
      ))}
      <text x={10} y={h - 4} className={s.cap}>
        entries, oldest first
      </text>
    </svg>
  );
}

type Witness = { size: number; root: string } | null;

/**
 * A log's Merkle tree hashed for real (SHA-256 over stand-in bytes for each entry), the checkpoint the host signs over
 * it, and a witness that cosigns only a checkpoint consistent with the last one it cosigned.
 */
export function MerkleLab({ events, host, swarm, witness, start }: { events: LogEvent[]; host: string; swarm: string; witness: string; start: number }) {
  const all: Entry[] = useMemo(() => {
    const base = events.length >= 4 ? [...events].reverse() : Array.from({ length: 7 }, (_, i) => ({ index: start + i, kind: ["task.claim", "task.submit", "clock.tick", "task.review", "msg.post", "task.renew", "clock.tick"][i], actor: i % 2 ? "an agent" : "host" }));
    return base.slice(0, 7).map((e) => ({ label: `#${e.index}`, bytes: JSON.stringify({ index: e.index, kind: e.kind, author: e.actor }) }));
  }, [events, start]);
  const [n, setN] = useState(Math.min(4, all.length));
  const [rewrite, setRewrite] = useState(false);
  const [wit, setWit] = useState<Witness>(null);
  const [said, setSaid] = useState("");
  const honest = all.slice(0, n);
  const served = honest.map((e, i) => (rewrite && i === 1 ? { ...e, bytes: e.bytes.replace(/"author":"([^"]*)"/, '"author":"$1 (rewritten)"') } : e));
  const tree = build(leavesOf(served));
  const mine = build(leavesOf(honest));
  const root = base64(tree.hash);
  const fork = rewrite;
  const final = !!wit && wit.size === n && wit.root === root;
  const consistent = (w: Witness) => !w || (w.size <= n && base64(build(leavesOf(served.slice(0, w.size))).hash) === w.root);
  const ask = () => {
    if (consistent(wit)) {
      setWit({ size: n, root });
      setSaid(`200: ${witness} checked that size ${n} extends the size ${wit?.size ?? 0} it cosigned before, recorded it and cosigned.`);
    } else setSaid(`422: ${witness} refuses. This checkpoint isn't consistent with the one it cosigned at size ${wit!.size}: the old entries changed. It cosigns nothing for this log that doesn't extend what it already signed.`);
  };
  const origin = `${host}/s/${swarm.slice(0, 12)}…/0`;
  return (
    <div>
      <div className={s.controls}>
        <button type="button" className={s.btn} disabled={n >= all.length} onClick={() => { setN(n + 1); setSaid("The host appends an entry. The tree grows by a leaf, and the root, which commits to every entry, changes."); }}>
          Append an entry
        </button>
        <button type="button" className={`${s.btn} ${s.btnPrimary}`} onClick={ask} disabled={final}>
          Ask {witness} to cosign
        </button>
        <button type="button" className={`${s.btn} ${s.btnBad}`} aria-pressed={rewrite} onClick={() => { setRewrite(!rewrite); setSaid(rewrite ? "The host serves the true entry again." : `The host rewrites entry ${all[1].label}. Its leaf hash changes, and with it every node above it, up to the root.`); }}>
          {rewrite ? "Undo the rewrite" : `Rewrite entry ${all[1]?.label ?? ""}`}
        </button>
      </div>
      <div style={{ marginTop: 10 }}>
        <Tree root={tree} n={n} bad={rewrite ? 1 : -1} w={900} className={s.wide} labels={served.map((e) => e.label)} />
        <Tree root={tree} n={n} bad={rewrite ? 1 : -1} w={380} className={s.tall} labels={served.map((e) => e.label.replace(/^#\d*?(\d{3})$/, "…$1"))} />
      </div>
      <div className={s.grid2}>
        <div className={s.panel}>
          <h4>The checkpoint the host signs</h4>
          <pre className="mono" style={{ margin: "8px 0 0", fontSize: 12, whiteSpace: "pre-wrap", overflowWrap: "anywhere", color: "var(--text-2)" }}>
            {`${origin}\n${n}\n${root}\n\n— ${host} (host's signature)`}
            {final ? `\n— ${witness} (cosignature)` : ""}
          </pre>
        </div>
        <div className={s.panel}>
          <h4>What a member&apos;s bridge sees</h4>
          <p style={{ marginTop: 8, fontSize: 14 }}>
            {fork ? (
              <span className={`${s.verdict} ${s.bad}`}>FORK: the signed root doesn&apos;t match its own entries</span>
            ) : final ? (
              <span className={`${s.verdict} ${s.ok}`}>Final: its root matches, and the witness cosigned it</span>
            ) : (
              <span className={`${s.verdict} ${s.warn}`}>Not final yet: the root matches, no cosignature</span>
            )}
          </p>
          <p className="faint" style={{ marginTop: 8, fontSize: 13.5 }}>
            Its own copy&apos;s root: <code>{hex(mine.hash).slice(0, 10)}</code>. It checks the host&apos;s checkpoint every 5 seconds against the entries it holds.
          </p>
        </div>
      </div>
      <p className={s.caption} aria-live="polite">
        {said || "Each entry's hash is a leaf; each node hashes the two below it; the root commits to every entry. The hashes are real SHA-256, over stand-in bytes for each entry; the signatures are placeholders."}
        <RuleLine file="internal/tlog" sym="RFC 6962 tree, C2SP checkpoint" />
      </p>
    </div>
  );
}
