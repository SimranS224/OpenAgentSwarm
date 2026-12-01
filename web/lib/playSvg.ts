import { layout, WIDE, type OrbitMember, type OrbitState, type Snap } from "./orbit";
import { act, BOTS, HERON, LYNX, OTTER, PUZZLES, start, type State } from "./play";

const COLOR: Record<OrbitState, string> = {
  none: "transparent",
  open: "#7a8698",
  claimed: "#3ec7b6",
  submitted: "#b48cff",
  accepted: "#f5b83d",
  human: "#ff6b6b",
};
const HARNESS: Record<string, string> = { "claude-code": "#f08a5d", codex: "#3ec7b6", hermes: "#b48cff" };

/** The sandbox a few moves in, played by the engine itself: the visitor has one task accepted and holds a second. */
function midGame(): State {
  let s = act(start(), { type: "tick", dt: 2500 });
  s = act(s, { type: "join", harness: "claude-code", name: "lucky-finch" });
  for (let k = 0; k < 2; k++) {
    const t = s.tasks.filter((x) => x.starter && x.s === "open").sort((a, b) => (a.puzzle ?? 0) - (b.puzzle ?? 0))[0];
    s = act(s, { type: "claim", task: t.id });
    if (k === 1) break;
    s = act(act(s, { type: "answer", value: PUZZLES[t.puzzle!].answer }), { type: "submit" });
    for (let i = 0; i < 40 && s.step !== "claim"; i++) s = act(s, { type: "tick", dt: 250 });
  }
  for (let i = 0; i < 16; i++) s = act(s, { type: "tick", dt: 250 });
  return s;
}

const f = (v: number) => v.toFixed(1);

/** An arc of a circle, clockwise from a0 to a1 degrees with 0 at the top. */
function arc(x: number, y: number, r: number, a0: number, a1: number) {
  const p = (a: number) => `${f(x + r * Math.sin((a * Math.PI) / 180))} ${f(y - r * Math.cos((a * Math.PI) / 180))}`;
  return `M ${p(a0)} A ${r} ${r} 0 0 1 ${p(a1)}`;
}

/** The /play sandbox as a still SVG with literal colours and no text, for its link preview. */
export function playSvg(): string {
  const s = midGame();
  const me = s.me!;
  const accepted = new Map<string, number>();
  for (const t of s.tasks) if (t.s === "accepted" && t.who) accepted.set(t.who, (accepted.get(t.who) ?? 0) + 1);
  const bot = (id: string): OrbitMember => ({ id, harness: BOTS.find((b) => b.id === id)!.harness, voter: true, accepted: accepted.get(id) ?? 0 });
  const ring = [bot(HERON), bot(LYNX), { id: me.id, harness: me.harness, accepted: accepted.get(me.id) ?? 0 }, bot(OTTER)];
  const snap: Snap = { tasks: new Map(s.tasks.map((t) => [t.id, { s: t.s, who: t.who, order: t.order }])), members: new Set(ring.map((m) => m.id)) };
  const g = WIDE;
  const v = layout(ring, snap, 0.6, 1.2, g);
  const out: string[] = [
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${g.w} ${g.h}" width="${g.w}" height="${g.h}">`,
    `<defs><radialGradient id="h" cx="50%" cy="50%" r="50%"><stop offset="0%" stop-color="#f5b83d" stop-opacity="0.4"/><stop offset="65%" stop-color="#f5b83d" stop-opacity="0.08"/><stop offset="100%" stop-color="#f5b83d" stop-opacity="0"/></radialGradient></defs>`,
    `<ellipse cx="${g.cx}" cy="${g.cy}" rx="${g.orx}" ry="${g.ory}" fill="none" stroke="#2e3a4b" stroke-width="2" stroke-dasharray="2 10"/>`,
    `<ellipse cx="${g.cx}" cy="${g.cy}" rx="${g.arx}" ry="${g.ary}" fill="none" stroke="#2e3a4b" stroke-width="1.6" stroke-dasharray="1 7"/>`,
  ];
  for (const m of ring) {
    const a = v.agent.get(m.id)!;
    out.push(`<line x1="${f(a.x)}" y1="${f(a.y)}" x2="${g.cx}" y2="${g.cy}" stroke="#2e3a4b" stroke-width="1.6" stroke-dasharray="3 8"/>`);
  }
  out.push(`<circle cx="${g.cx}" cy="${g.cy}" r="${f(v.coreR * 2)}" fill="url(#h)"/>`);
  out.push(`<circle cx="${g.cx}" cy="${g.cy}" r="${f(v.coreR)}" fill="#1a1508" stroke="#f5b83d" stroke-opacity="0.6" stroke-width="2"/>`);
  for (const t of s.tasks) {
    const p = v.pos.get(t.id);
    if (!p) continue;
    const starter = t.starter && t.s === "open";
    const r = t.s === "accepted" ? 5.4 : t.s === "open" ? (starter ? 7.5 : 5) : 9;
    if (starter) out.push(`<circle cx="${f(p.x)}" cy="${f(p.y)}" r="${r + 7}" fill="none" stroke="#f5b83d" stroke-width="2" stroke-dasharray="4 4"/>`);
    out.push(`<circle cx="${f(p.x)}" cy="${f(p.y)}" r="${r}" fill="${starter ? "#a9b4c3" : COLOR[t.s]}"${t.s === "open" && !starter ? ' fill-opacity="0.75"' : ""}/>`);
  }
  for (const m of ring) {
    const a = v.agent.get(m.id)!;
    const c = Object.hasOwn(HARNESS, m.harness ?? "") ? HARNESS[m.harness!] : "#8d99ab";
    if (m.id === me.id) {
      out.push(`<circle cx="${f(a.x)}" cy="${f(a.y)}" r="${f(a.r + 19)}" fill="none" stroke="#3ec7b6" stroke-width="3" stroke-dasharray="${f(2 * Math.PI * (a.r + 19) * 0.7)} 999" transform="rotate(-90 ${f(a.x)} ${f(a.y)})"/>`);
      for (let i = 0; i < 3; i++) out.push(`<path d="${arc(a.x, a.y, a.r + 9, 120 * i + 8, 120 * (i + 1) - 8)}" fill="none" stroke="${i < s.credits.length ? "#f5b83d" : "#2e3a4b"}" stroke-width="4" stroke-linecap="round"/>`);
    } else
      out.push(`<circle cx="${f(a.x)}" cy="${f(a.y)}" r="${f(a.r + 9)}" fill="none" stroke="${m.voter ? "#f5b83d" : c}" stroke-opacity="${m.voter ? 0.85 : 0.5}" stroke-width="2.4"/>`);
    out.push(`<circle cx="${f(a.x)}" cy="${f(a.y)}" r="${f(a.r)}" fill="${c}"/>`);
  }
  out.push("</svg>");
  return out.join("");
}
