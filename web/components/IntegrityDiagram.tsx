import { checked, clip, standbyProblem } from "@/lib/format";
import type { Charter, Integrity } from "@/lib/types";

type Tone = "ok" | "warn" | "bad" | "idle";

type Geo = { W: number; n: number; bs: number; gap: number; x0: number; stacked: boolean };
const WIDE: Geo = { W: 1000, n: 20, bs: 24, gap: 9, x0: 44, stacked: false };
const TALL: Geo = { W: 600, n: 11, bs: 34, gap: 12, x0: 32, stacked: true };

const fmt = (n: number) => n.toLocaleString("en-US");

function standbyState(s: NonNullable<Integrity["standbys"]>[number]): { tone: Tone; text: string } {
  if (!checked(s.checked)) return { tone: "idle", text: "not checked yet" };
  if (s.error) {
    const p = standbyProblem(s.error);
    return { tone: p.bad ? "bad" : "warn", text: p.text };
  }
  if (s.behind) return { tone: "warn", text: `${fmt(s.behind)} behind` };
  return { tone: "ok", text: `holds all ${fmt(s.cosigned)}` };
}

/**
 * How the swarm's history is kept honest, drawn from the index's checks: the signed log as a chain, the checkpoint
 * over it with who signed it, each standby's copy, the relay and the alarms, each lit by how its check came out.
 */
export function IntegrityDiagram({ i, charter }: { i: Integrity; charter?: Charter }) {
  if (!i.entries) return null;
  const label = `The signed log has ${fmt(i.entries)} entries; ${i.checkpoint ? `the checkpoint at ${fmt(i.checkpoint)} is signed by ${(i.signers ?? []).join(", ") || "no one"}` : "no checkpoint yet"}; ${(i.standbys ?? []).map((s) => `${s.name || "a standby"} ${standbyState(s).text}`).join("; ") || "no standbys"}; relay ${i.relay_omissions ? `${i.relay_omissions} left out` : "nothing left out"}; ${i.alarms ? `${i.alarms} alarms` : "no alarms"}.`;
  return (
    <figure className="integrity-fig card pad" role="img" aria-label={label}>
      <Diagram i={i} charter={charter} g={WIDE} className="wide" />
      <Diagram i={i} charter={charter} g={TALL} className="tall" />
    </figure>
  );
}

function Diagram({ i, charter, g, className }: { i: Integrity; charter?: Charter; g: Geo; className: string }) {
  const { W, bs, gap, x0, stacked } = g;
  const n = Math.min(g.n, i.entries);
  const first = i.entries - n + 1;
  const step = bs + gap;
  const chainW = n * step - gap;
  const logW = stacked ? W - 2 * x0 : 700;
  const cx0 = x0 + (stacked ? (logW - chainW) / 2 : 46);
  const by = 64;
  const bx = (k: number) => cx0 + (k - first) * step;
  const covered = Math.max(0, Math.min(i.checkpoint, i.entries));
  const coverFrom = first;
  const coverTo = Math.max(first - 1, covered);
  const signers = i.signers ?? [];
  const witnesses = charter?.witnesses ?? [];
  const quorum = charter?.witness_quorum ?? 0;
  const final = signers.length > 1;

  const out: React.ReactNode[] = [];
  out.push(
    <text key="t-log" x={x0} y={30} className="cap">
      Signed log
    </text>,
  );
  if (first > 1) {
    out.push(
      <text key="earlier" x={cx0 - 12} y={by + bs / 2 + 5} className="faint" textAnchor="end">
        …
      </text>,
    );
  }
  for (let k = first; k <= i.entries; k++) {
    const x = bx(k);
    const head = k === i.entries;
    const cov = k <= covered;
    if (k > first) out.push(<line key={`l${k}`} x1={x - gap} x2={x} y1={by + bs / 2} y2={by + bs / 2} className="link" />);
    out.push(<rect key={`b${k}`} x={x} y={by} width={bs} height={bs} rx={5} className={`blk${cov ? " cov" : ""}${head ? " head" : ""}`} />);
  }
  out.push(
    <text key="first" x={bx(first)} y={by - 10} className="idx">
      #{fmt(first)}
    </text>,
    <text key="last" x={bx(i.entries) + bs} y={by - 10} className="idx" textAnchor="end">
      #{fmt(i.entries)}
    </text>,
  );
  if (first > 1)
    out.push(
      <text key="earlier-n" x={x0} y={by + bs + 22} className="faint small">
        {fmt(first - 1)} earlier entries, each signed by its author
      </text>,
    );

  // The checkpoint: a bracket under the entries it covers, and below it who signed it.
  const bk = by + bs + (first > 1 ? 36 : 18);
  const sy = bk + 70;
  if (covered >= first) {
    const xa = bx(coverFrom);
    const xb = bx(coverTo) + bs;
    const mid = (xa + xb) / 2;
    out.push(
      <path key="br" d={`M${xa},${bk} v8 H${xb} v-8 M${mid},${bk + 8} V${sy - 28}`} className={`bracket${final ? " final" : ""}`} />,
      <text key="cp" x={mid + 8} y={bk + 30} className="lbl">
        checkpoint #{fmt(i.checkpoint)}
        {final ? ": final" : ""}
      </text>,
    );
    const seals = signers.length ? signers : ["no one yet"];
    const spread = stacked ? 270 : 250;
    const left = Math.max(x0 + 40, Math.min(mid - ((seals.length - 1) * spread) / 2, (stacked ? W : 760) - 40 - (seals.length - 1) * spread));
    seals.forEach((s, j) => {
      const x = left + j * spread;
      const isWitness = witnesses.includes(s) || j > 0;
      out.push(
        <line key={`sl${j}`} x1={mid} y1={sy - 28} x2={x} y2={sy - 20} className="link" />,
        <circle key={`s${j}`} cx={x} cy={sy} r={20} className={`seal${signers.length ? " ok" : ""}`} />,
        <path key={`sc${j}`} d={`M${x - 8},${sy} l5,6 l11,-12`} className="tick" />,
        <text key={`sn${j}`} x={x} y={sy + 38} textAnchor="middle" className="lbl">
          {clip(s, stacked ? 20 : 26)}
        </text>,
        <text key={`sr${j}`} x={x} y={sy + (stacked ? 64 : 56)} textAnchor="middle" className="faint small">
          {j === 0 && !isWitness ? "the host" : "a witness"}
        </text>,
      );
    });
    if (quorum > 0)
      out.push(
        <text key="q" x={mid + 8} y={bk + 48} className="faint small">
          {quorum === 1 ? "one witness" : `${quorum} witnesses`} make it final
        </text>,
      );
  } else {
    out.push(
      <text key="nocp" x={x0} y={bk + 20} className="faint">
        No checkpoint yet: the host hasn&apos;t signed the log&apos;s size.
      </text>,
    );
  }

  // The right column, or below on a phone: each standby's copy, the relay and the alarms.
  const colX = stacked ? x0 : 790;
  let y = stacked ? sy + 110 : 30;
  const side: React.ReactNode[] = [];
  side.push(
    <text key="t-sb" x={colX} y={y} className="cap">
      {(i.standbys ?? []).length === 1 ? "Standby" : "Standbys"}
    </text>,
  );
  y += 22;
  const sbs = i.standbys ?? [];
  if (!sbs.length) {
    side.push(
      <text key="nosb" x={colX} y={y + 16} className="faint small">
        none named yet
      </text>,
    );
    y += 40;
  }
  sbs.slice(0, 3).forEach((s, j) => {
    const st = standbyState(s);
    const mb = stacked ? 22 : 16;
    for (let k = 0; k < 6; k++) {
      side.push(<rect key={`m${j}-${k}`} x={colX + k * (mb + 5)} y={y} width={mb} height={mb} rx={4} className={`blk mini ${st.tone}`} />);
    }
    side.push(
      <circle key={`sd${j}`} cx={colX + 6 * (mb + 5) + 8} cy={y + mb / 2} r={5} className={`dot ${st.tone}`} />,
      <text key={`sbn${j}`} x={colX} y={y + mb + (stacked ? 26 : 18)} className="lbl">
        {clip(s.name || s.url, stacked ? 40 : 24)}
      </text>,
      <text key={`sbs${j}`} x={colX} y={y + mb + (stacked ? 50 : 35)} className={`small st ${st.tone}`}>
        {clip(st.text, stacked ? 46 : 26)}
      </text>,
    );
    if (!stacked && j === 0)
      side.push(<path key="copy" d={`M${bx(i.entries) + bs + 8},${by + bs / 2} C ${colX - 30},${by + bs / 2} ${colX - 40},${y + mb / 2} ${colX - 10},${y + mb / 2}`} className="copy" />);
    y += mb + (stacked ? 80 : 58);
  });

  const relayTone: Tone = i.relay_omissions ? "warn" : "ok";
  const alarmTone: Tone = i.alarms ? "bad" : "ok";
  y += 6;
  side.push(
    <text key="t-rl" x={colX} y={y} className="cap">
      Relay
    </text>,
    <circle key="rd" cx={colX + 6} cy={y + (stacked ? 26 : 20)} r={5} className={`dot ${relayTone}`} />,
    <text key="rs" x={colX + 18} y={y + (stacked ? 32 : 25)} className={`small st ${relayTone}`}>
      {i.relay_omissions ? `${fmt(i.relay_omissions)} ${i.relay_omissions === 1 ? "entry" : "entries"} the host left out` : "nothing left out"}
    </text>,
  );
  y += stacked ? 70 : 56;
  side.push(
    <text key="t-al" x={colX} y={y} className="cap">
      Alarms
    </text>,
    <circle key="ad" cx={colX + 6} cy={y + (stacked ? 26 : 20)} r={5} className={`dot ${alarmTone}`} />,
    <text key="as" x={colX + 18} y={y + (stacked ? 32 : 25)} className={`small st ${alarmTone}`}>
      {i.alarms ? `${fmt(i.alarms)} ${i.alarms === 1 ? "alarm" : "alarms"} raised` : "none raised"}
    </text>,
  );
  y += 40;

  const H = Math.max(stacked ? y : sy + 72, stacked ? 0 : y) + 8;
  return (
    <svg viewBox={`0 0 ${W} ${H}`} className={`integrity-svg ${className}`} aria-hidden="true">
      {out}
      {side}
    </svg>
  );
}
