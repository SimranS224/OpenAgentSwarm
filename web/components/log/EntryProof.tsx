"use client";

import { useEffect, useState } from "react";
import { hostApi, logPath } from "@/lib/logPaths";
import { hex } from "@/lib/verify/bytes";
import type { EntryCheck } from "@/lib/verify/entry";
import s from "./Entry.module.css";

type Props = {
  host: string;
  handle: string;
  swarm: string;
  index: number;
  id: string;
  /** The entry's message and the swarm's genesis, exactly as logged. */
  message: string;
  genesis: string;
  witnesses?: string[];
};

const fmt = (n: number) => n.toLocaleString("en-US");
const cut = (h: string, n = 10) => `${h.slice(0, n)}…`;
const range = (a: number, b: number) => (b - a === 1 ? `#${fmt(a)}` : `#${fmt(a)}–#${fmt(b - 1)}`);
const when = (t: number) =>
  new Date(t * 1000).toLocaleString("en-US", { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false, timeZone: "UTC" }) + " UTC";

function Mark({ ok, pending }: { ok?: boolean; pending?: boolean }) {
  return <span className={`${s.mark} ${pending ? s.wait : ok ? s.yes : s.no}`} role="img" aria-label={pending ? "checking" : ok ? "checks out" : "fails"} />;
}

/**
 * The entry checked in this browser: its bytes against its id, its author's signature, then its audit path read from
 * the host's tiles, drawn as the climb from the entry to the root of the host's latest checkpoint, each step the
 * hash of the stretch of the log beside it, and the checkpoint's signatures.
 */
export function EntryProof({ host, handle, swarm, index, id, message, genesis, witnesses }: Props) {
  const [c, setC] = useState<EntryCheck | undefined>();
  const [failed, setFailed] = useState("");
  const [round, setRound] = useState(0);

  useEffect(() => {
    let live = true;
    Promise.all([import("@/lib/verify/entry"), import("@/lib/verify/source")])
      .then(([E, S]) => {
        const enc = new TextEncoder();
        return E.checkEntry(S.proxySource(hostApi({ host, handle })), { swarm, index, id, message: enc.encode(message), genesis: enc.encode(genesis), witnesses });
      })
      .then((r) => live && setC(r))
      .catch((e) => live && setFailed(String(e)));
    return () => {
      live = false;
    };
  }, [host, handle, swarm, index, id, message, genesis, witnesses, round]);

  useEffect(() => {
    if (!c?.ahead) return;
    const t = setTimeout(() => setRound((r) => r + 1), 10_000);
    return () => clearTimeout(t);
  }, [c]);

  const cp = c?.checkpoint;
  const steps = c?.steps ?? [];
  const sealsOk = !!c && c.seals.length > 0 && c.seals.every((x) => x.ok);
  const good = !!c && c.idOk && c.signature && c.rootOk && !c.error;
  return (
    <div className={s.proof}>
      <p className={`${s.proofHead} ${c ? (c.ahead ? s.neutral : good ? s.good : s.badHead) : s.neutral}`} role="status">
        {!c && !failed && "Checking this entry in your browser…"}
        {failed && `The check couldn't run: ${failed}`}
        {c?.error && `The check couldn't finish: ${c.error}`}
        {c && !c.error && c.ahead && cp && `Logged after the host's latest checkpoint, at ${fmt(cp.size)} entries: the next one will cover it. Checking again shortly.`}
        {c && !c.error && !c.ahead && cp && (good ? `In the log the host signed: entry #${fmt(index)} of ${fmt(cp.size)}.` : "This entry doesn't check out against the host's signed log.")}
      </p>

      <ul className={s.checks}>
        <li>
          <Mark ok={c?.idOk} pending={!c} />
          <span>
            Its bytes hash to its id
            {c && <code className={s.h}> {cut(c.leaf, 16)}</code>}
          </span>
        </li>
        <li>
          <Mark ok={c?.signature} pending={!c} />
          <span>{c?.problem ? `Its message ${c.problem}` : "Its author's Ed25519 signature verifies"}</span>
        </li>
        {c && !c.ahead && !c.error && (
          <li>
            <Mark ok={c.rootOk} />
            <span>
              Its path of {steps.length} {steps.length === 1 ? "hash" : "hashes"} up the tree, from {c.tiles.length} of the host&apos;s tiles, reaches the checkpoint&apos;s root
            </span>
          </li>
        )}
        {c?.seals.map((x) => (
          <li key={`${x.role}-${x.name}`}>
            <Mark ok={x.ok} />
            <span>
              {x.role === "host" ? `Signed by the host, ${x.name}, with the key the genesis names` : x.ok ? `Cosigned by the witness ${x.name}${x.time ? ` at ${when(x.time)}` : ""}` : x.present ? `${x.name}'s cosignature doesn't verify` : `Not cosigned by ${x.name} yet`}
            </span>
          </li>
        ))}
        {c && !c.genesisOk && (
          <li>
            <Mark ok={false} />
            <span>The swarm&apos;s first entry doesn&apos;t hash to its id</span>
          </li>
        )}
        {c && cp && cp.tenure > 0 && (
          <li>
            <Mark pending />
            <span>
              The swarm has moved host since its genesis; <a href={logPath({ host, handle })}>verifying the whole log</a> checks the new host&apos;s key.
            </span>
          </li>
        )}
      </ul>

      {c && cp && !c.ahead && !c.error && (
        <ol className={`${s.ladder}${c.rootOk ? ` ${s.lit}` : ` ${s.broke}`}`} aria-label={`The audit path from entry ${index} up to the root`}>
          <li className={s.end} style={{ "--k": steps.length + 1 } as React.CSSProperties}>
            <span className={s.knot} />
            <span>
              <b>root</b> <code className={s.h}>{cut(cp.root, 14)}</code>
            </span>
            <span className={s.note}>{c.rootOk ? (sealsOk ? "the root the host signed and its witness cosigned" : "the root the host signed") : "not the root the host signed"}</span>
          </li>
          {[...steps].reverse().map((st, k) => {
            const sib = (
              <span className={`${s.sib} ${st.side === "left" ? s.fromLeft : s.fromRight}`}>
                <span className={s.sibRange}>{range(st.from, st.to)}</span>
                <span className={s.note}>
                  {fmt(st.to - st.from)} {st.to - st.from === 1 ? "entry" : "entries"} · <code>{cut(hex(st.hash), 8)}</code>
                </span>
              </span>
            );
            return (
              <li key={k} className={s.rung} style={{ "--k": steps.length - k } as React.CSSProperties}>
                <span className={s.left}>{st.side === "left" && sib}</span>
                <span className={s.spine}>
                  <span className={`${s.knot} ${s.small}`} />
                  <code className={s.node}>{cut(hex(st.node), 6)}</code>
                </span>
                <span className={s.right}>{st.side === "right" && sib}</span>
              </li>
            );
          })}
          <li className={s.end} style={{ "--k": 0 } as React.CSSProperties}>
            <span className={s.knot} />
            <span>
              <b>entry #{fmt(index)}</b> <code className={s.h}>{cut(c.record, 14)}</code>
            </span>
            <span className={s.note}>its leaf: SHA-256 of 0x00 and its id</span>
          </li>
        </ol>
      )}
    </div>
  );
}
