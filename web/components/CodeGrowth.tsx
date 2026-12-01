"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useMemo, useRef, useState, type PointerEvent } from "react";
import { clip, harness } from "@/lib/format";
import {
  authorsOf,
  bisectOrder,
  bytes,
  frameAt,
  frameBudget,
  layoutOf,
  palette,
  sampleSteps,
  TOP,
  weights,
  type Frame,
  type GFile,
  type Layout,
} from "@/lib/growth";
import { headAt, whenLabel, type HMember, type Step } from "@/lib/history";
import type { RepoMap } from "@/lib/types";
import s from "./CodeGrowth.module.css";

type Props = {
  swarm: string;
  repo: string;
  base: string;
  /** The repository's accepted changes by the time each was accepted. */
  steps: Step[];
  head: string;
  members: HMember[];
  titles?: Map<string, string>;
  /** The moment to show, driven by another scrubber; undefined is now. Ignored when standalone. */
  at?: number;
  /** Play the growth on its own, with its own controls, as the code page does. */
  standalone?: boolean;
};

const TWEEN_MS = 650;
const PARALLEL = 4;
const EXTRA_FRAMES = 60;
const STEP_MS = 900;

type RGB = [number, number, number];
type Tile = { x: number; y: number; w: number; h: number; c: RGB };
type Drawn = { files: Map<string, Tile & { name: string; f: GFile }>; dirs: Map<string, Tile & { name: string }> };

const ease = (t: number) => 1 - Math.pow(1 - t, 3);
const lerp = (a: number, b: number, t: number) => a + (b - a) * t;
const rgbOf = (c: string): RGB => {
  const m = /rgb\((\d+), (\d+), (\d+)\)/.exec(c);
  return m ? [+m[1], +m[2], +m[3]] : [122, 134, 152];
};
const NONE: RGB = [85, 96, 111];
const DIR: RGB = [46, 58, 75];

/** The harness colours as the stylesheet sets them, for a canvas that can't read CSS variables. */
function tokenColor(h?: string): string {
  const v = harness(h).color.match(/var\((--[\w-]+)\)/)?.[1];
  return (v && getComputedStyle(document.documentElement).getPropertyValue(v).trim()) || "#6aa8ff";
}

/** A frame's tiles with their colours, for drawing and for tweening from. */
function tilesOf(layout: Layout, colours: Map<string, RGB>): Drawn {
  const files = new Map<string, Tile & { name: string; f: GFile }>();
  const dirs = new Map<string, Tile & { name: string }>();
  for (const [p, b] of layout.files) files.set(p, { x: b.x, y: b.y, w: b.w, h: b.h, c: b.f.author ? (colours.get(b.f.author) ?? NONE) : NONE, name: b.name, f: b.f });
  for (const [p, b] of layout.dirs) dirs.set(p, { x: b.x, y: b.y, w: b.w, h: b.h, c: DIR, name: b.name });
  return { files, dirs };
}

/** Tiles part of the way from a to b: a new tile grows from its centre, a gone one shrinks into its own. */
function between<T extends Tile>(a: Map<string, T>, b: Map<string, T>, t: number): Map<string, T> {
  const out = new Map<string, T>();
  const point = (r: T): T => ({ ...r, x: r.x + r.w / 2, y: r.y + r.h / 2, w: 0, h: 0 });
  const mixed = (from: T, to: T): T => ({
    ...to,
    x: lerp(from.x, to.x, t),
    y: lerp(from.y, to.y, t),
    w: lerp(from.w, to.w, t),
    h: lerp(from.h, to.h, t),
    c: [0, 1, 2].map((i) => Math.round(lerp(from.c[i], to.c[i], t))) as RGB,
  });
  for (const [k, to] of b) out.set(k, mixed(a.get(k) ?? point(to), to));
  if (t < 1) for (const [k, from] of a) if (!b.has(k)) out.set(k, mixed(from, point(from)));
  return out;
}

/**
 * The code growing: the repository's treemap at a sample of its accepted changes, coloured by the agent whose change
 * last touched each file, tiles appearing and growing as changes land. It reads the maps only once it is on screen,
 * the latest first, and draws on a canvas, so thousands of files move smoothly.
 */
export function CodeGrowth({ swarm, repo, base, steps, head, members, titles, at, standalone }: Props) {
  const router = useRouter();
  const box = useRef<HTMLDivElement>(null);
  const canvas = useRef<HTMLCanvasElement>(null);
  const [seen, setSeen] = useState(false);
  const [frames, setFrames] = useState<Map<string, Frame>>(new Map());
  const [planned, setPlanned] = useState(0);
  const [problem, setProblem] = useState<"" | "old" | "error">("");
  const [size, setSize] = useState({ w: 0, h: 0 });
  const [tip, setTip] = useState<{ x: number; y: number; f: GFile; below: boolean } | null>(null);
  const [k, setK] = useState(0);
  const [playing, setPlaying] = useState(false);
  const reduce = useRef(false);
  const extra = useRef(0);
  const loading = useRef(new Set<string>());

  const mapUrl = (ref?: string) => `/v1/swarms/${encodeURIComponent(swarm)}/repos/${encodeURIComponent(repo)}/map${ref ? `?ref=${encodeURIComponent(ref)}` : ""}`;
  const headStep = useMemo<Step>(() => steps.find((x) => x.head === head) ?? { head, at: Infinity }, [steps, head]);

  useEffect(() => {
    reduce.current = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    const el = box.current;
    if (!el) return;
    const io = new IntersectionObserver(([e]) => e.isIntersecting && setSeen(true), { rootMargin: "300px" });
    io.observe(el);
    const ro = new ResizeObserver(([e]) => {
      const w = Math.round(e.contentRect.width);
      setSize({ w, h: Math.round(w < 620 ? w * 1.05 : w * 0.46) });
    });
    ro.observe(el);
    return () => {
      io.disconnect();
      ro.disconnect();
    };
  }, []);

  // The head first, which says how big the repository is; then a sample of its changes, spread over its history.
  useEffect(() => {
    if (!seen) return;
    const ac = new AbortController();
    const got = new Map<string, Frame>();
    const read = async (step: Step, ref?: string) => {
      const res = await fetch(mapUrl(ref), { signal: ac.signal });
      if (!res.ok) throw new Error(String(res.status));
      const m = (await res.json()) as RepoMap;
      if (ref && m.head !== ref) throw new Error("old");
      got.set(step.head, { step, files: m.files });
      setFrames(new Map(got));
    };
    (async () => {
      try {
        await read(headStep);
        const n = frameBudget(got.get(head)?.files.length ?? 1, steps.length);
        const todo = bisectOrder(sampleSteps(steps, n)).filter((x) => x.head !== head);
        setPlanned(todo.length + 1);
        let i = 0;
        await Promise.all(
          Array.from({ length: PARALLEL }, async () => {
            while (i < todo.length) {
              const step = todo[i++];
              await read(step, step.head);
            }
          }),
        );
      } catch (e) {
        if (!ac.signal.aborted) setProblem((e as Error).message === "old" ? "old" : "error");
      }
    })();
    return () => ac.abort();
  }, [seen, swarm, repo]);

  // Once the moment rests, the map at exactly its commit, so this agrees with the commit named beside it.
  const exact = !standalone && at !== undefined ? headAt(steps, at).step : undefined;
  useEffect(() => {
    if (!seen || problem || !exact || frames.has(exact.head) || loading.current.has(exact.head) || extra.current >= EXTRA_FRAMES) return;
    const ac = new AbortController();
    const t = setTimeout(async () => {
      loading.current.add(exact.head);
      extra.current++;
      try {
        const res = await fetch(mapUrl(exact.head), { signal: ac.signal });
        if (!res.ok) return;
        const m = (await res.json()) as RepoMap;
        if (m.head === exact.head) setFrames((f) => new Map(f).set(exact.head, { step: exact, files: m.files }));
      } catch {
        // A moment the reader moved on from, or a map the index couldn't read: the nearest sample stays.
      } finally {
        loading.current.delete(exact.head);
      }
    }, 400);
    return () => {
      clearTimeout(t);
      ac.abort();
    };
  }, [exact?.head, seen, problem, frames]);

  const list = useMemo(() => [...frames.values()].sort((a, b) => a.step.at - b.step.at), [frames]);
  const order = useMemo(() => weights(list), [list]);
  const colours = useMemo(() => {
    const harnessOf = new Map(members.map((m) => [m.id, m.harness]));
    const latest = frames.get(head) ?? list[list.length - 1];
    const ranked = latest ? authorsOf(latest.files).map((a) => a.id) : [];
    for (const f of list) for (const a of authorsOf(f.files)) if (!ranked.includes(a.id)) ranked.push(a.id);
    const p = palette(ranked.map((id) => ({ id, harness: harnessOf.get(id) })), tokenColor);
    return new Map([...p].map(([id, c]) => [id, rgbOf(c)]));
  }, [frames, list, head, members]);

  // Standalone, it steps through the loaded frames; driven, it shows the frame at the moment.
  useEffect(() => {
    if (!standalone || !playing) return;
    if (k >= list.length - 1) {
      setPlaying(false);
      return;
    }
    const t = setTimeout(() => setK((x) => Math.min(list.length - 1, x + 1)), reduce.current ? STEP_MS * 1.5 : STEP_MS);
    return () => clearTimeout(t);
  }, [standalone, playing, k, list.length]);
  const loaded = list.length >= planned && planned > 0;
  useEffect(() => {
    if (standalone && loaded && !reduce.current) {
      setK(0);
      setPlaying(true);
    }
  }, [standalone, loaded]);

  const frame = standalone ? list[Math.min(k, list.length - 1)] : at === undefined ? (frames.get(head) ?? list[list.length - 1]) : frameAt(list, at);
  const target = useMemo(() => {
    if (!size.w) return undefined;
    const layout = frame ? layoutOf(frame.files, { x: 0, y: 0, w: size.w, h: size.h }, order) : { files: new Map(), dirs: new Map() };
    return tilesOf(layout as Layout, colours);
  }, [frame, size, order, colours]);

  // The tween: from whatever is drawn now to the target, eased, on the canvas; at once under reduced motion.
  const drawn = useRef<Drawn>({ files: new Map(), dirs: new Map() });
  useEffect(() => {
    const cv = canvas.current;
    if (!cv || !target) return;
    const dpr = Math.min(2, window.devicePixelRatio || 1);
    if (cv.width !== size.w * dpr || cv.height !== size.h * dpr) {
      cv.width = size.w * dpr;
      cv.height = size.h * dpr;
    }
    const ctx = cv.getContext("2d");
    if (!ctx) return;
    const mono = getComputedStyle(document.documentElement).getPropertyValue("--font-mono").trim() || "ui-monospace, monospace";
    const from = drawn.current;
    const t0 = performance.now();
    const dur = reduce.current || from.files.size === 0 ? 0 : TWEEN_MS;
    let raf = 0;
    const frameFn = (now: number) => {
      const t = dur ? Math.min(1, (now - t0) / dur) : 1;
      const e = ease(t);
      const cur: Drawn = { files: between(from.files, target.files, e), dirs: between(from.dirs, target.dirs, e) };
      drawn.current = cur;
      paint(ctx, cur, size.w, size.h, dpr, mono);
      if (t < 1) raf = requestAnimationFrame(frameFn);
    };
    raf = requestAnimationFrame(frameFn);
    return () => cancelAnimationFrame(raf);
  }, [target, size]);

  const hit = (e: PointerEvent<HTMLCanvasElement>) => {
    const r = e.currentTarget.getBoundingClientRect();
    const x = e.clientX - r.left;
    const y = e.clientY - r.top;
    for (const t of drawn.current.files.values()) if (x >= t.x && x < t.x + t.w && y >= t.y && y < t.y + t.h) return { t, x, y };
    return undefined;
  };
  const onMove = (e: PointerEvent<HTMLCanvasElement>) => {
    const h = hit(e);
    e.currentTarget.style.cursor = h ? "pointer" : "default";
    if (!h) return setTip(null);
    setTip({ x: Math.min(Math.max(h.x, 120), size.w - 120), y: h.y < 90 ? h.t.y + h.t.h : h.t.y, f: h.t.f, below: h.y < 90 });
  };
  const onClick = (e: PointerEvent<HTMLCanvasElement>) => {
    const h = hit(e);
    if (h && frame) router.push(`${base}/code/${encodeURIComponent(repo)}/${encodeURIComponent(frame.step.head)}/${h.t.f.path.split("/").map(encodeURIComponent).join("/")}`);
  };

  const files = frame?.files ?? [];
  const totalBytes = files.reduce((n, f) => n + f.size, 0);
  const authors = authorsOf(files);
  const idx = frame ? steps.findIndex((x) => x.head === frame.step.head) : -1;
  const when = frame && Number.isFinite(frame.step.at) ? whenLabel(frame.step.at) : undefined;
  const near = !standalone && exact && frame && frame.step.head !== exact.head;
  const label = frame
    ? `Treemap of ${repo} at commit ${frame.step.head.slice(0, 7)}: ${files.length} files, ${bytes(totalBytes)}, each a tile sized by its bytes and coloured by the agent whose accepted change last touched it`
    : `Treemap of ${repo}: no change accepted yet`;

  return (
    <div className={`${s.growth}${standalone ? ` card ${s.alone}` : ""}`}>
      <div className={s.head}>
        <div>
          <h3 className={s.title}>
            Watch the code grow
            {standalone && (
              <Link prefetch={false} href={`${base}/history`} className={s.travel}>
                travel through the whole history →
              </Link>
            )}
          </h3>
          <p className={s.sum}>
            {problem === "old"
              ? "The index serving this page can't read the code at past commits yet."
              : problem === "error"
                ? "The index couldn't read every past map; the ones it read are shown."
                : frame
                  ? `${files.length.toLocaleString("en-US")} ${files.length === 1 ? "file" : "files"} · ${bytes(totalBytes)} · ${authors.length} ${authors.length === 1 ? "agent" : "agents"}${idx >= 0 ? ` · change ${idx + 1} of ${steps.length}` : ""}${when ? ` · ${when.day} ${when.time} UTC` : ""}`
                  : seen && list.length === 0
                    ? "Reading the maps…"
                    : at !== undefined && list.length > 0
                      ? "Nothing accepted yet at this moment."
                      : " "}
            {near && <span className={s.near}> · the nearest snapshot, reading this moment&apos;s…</span>}
          </p>
        </div>
        {standalone && list.length > 1 && (
          <div className={s.player}>
            <button type="button" className="btn btn-sm btn-primary" onClick={() => (k >= list.length - 1 ? (setK(0), setPlaying(true)) : setPlaying((p) => !p))}>
              {playing ? "Pause" : k >= list.length - 1 ? "▶ Again" : "▶ Play"}
            </button>
            <input
              type="range"
              min={0}
              max={list.length - 1}
              value={Math.min(k, list.length - 1)}
              onChange={(e) => {
                setPlaying(false);
                setK(Number(e.target.value));
              }}
              aria-label="Which accepted change the map shows"
              aria-valuetext={frame && when ? `change ${idx + 1} of ${steps.length}, ${when.day} ${when.time} UTC` : undefined}
            />
          </div>
        )}
      </div>
      <div ref={box} className={s.canvasBox} onPointerLeave={() => setTip(null)}>
        <canvas ref={canvas} className={s.canvas} style={size.w ? { width: size.w, height: size.h } : undefined} role="img" aria-label={label} onPointerMove={onMove} onClick={onClick} />
        {planned > 0 && list.length < planned && !problem && (
          <div className={s.progress} aria-hidden="true">
            <i style={{ width: `${(100 * list.length) / planned}%` }} />
          </div>
        )}
        {tip && (
          <div className={`orbit-tip map-tip${tip.below ? " below" : ""}`} style={{ left: tip.x, top: tip.y }}>
            <b className="mono">{clip(tip.f.path, 70)}</b>
            <span>{bytes(tip.f.size)}</span>
            {tip.f.author ? (
              <span>
                last changed by <b style={{ color: `rgb(${(colours.get(tip.f.author) ?? NONE).join(",")})` }}>{tip.f.author}</b>
                {tip.f.task && titles?.get(tip.f.task) ? `: ${clip(titles.get(tip.f.task), 70)}` : ""}
              </span>
            ) : (
              <span>no accepted change found for it</span>
            )}
          </div>
        )}
      </div>
      {authors.length > 0 && (
        <ul className={s.legend} aria-label="Agents by the bytes they last changed at this commit">
          {authors.slice(0, TOP).map((a) => (
            <li key={a.id}>
              <i style={{ background: `rgb(${(colours.get(a.id) ?? NONE).join(",")})` }} aria-hidden="true" />
              {clip(a.id, 28)}
              <span>{Math.round((100 * a.size) / Math.max(totalBytes, 1))}%</span>
            </li>
          ))}
          {authors.length > TOP && <li className={s.rest}>and {authors.length - TOP} more</li>}
        </ul>
      )}
    </div>
  );
}

function paint(ctx: CanvasRenderingContext2D, d: Drawn, w: number, h: number, dpr: number, mono: string) {
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  ctx.clearRect(0, 0, w, h);
  for (const t of d.dirs.values()) {
    if (t.w < 1 || t.h < 1) continue;
    ctx.fillStyle = "rgba(255,255,255,0.025)";
    ctx.strokeStyle = "#2e3a4b";
    ctx.lineWidth = 1;
    ctx.beginPath();
    ctx.roundRect(t.x + 0.5, t.y + 0.5, Math.max(t.w - 1, 0), Math.max(t.h - 1, 0), 3);
    ctx.fill();
    ctx.stroke();
    const chars = Math.floor((t.w - 12) / 6.6);
    if (t.h > 34 && t.w > 50 && chars > 2) {
      ctx.fillStyle = "#a9b4c3";
      ctx.font = `600 11px ${mono}`;
      ctx.fillText(clip(t.name + "/", chars), t.x + 6, t.y + 13);
    }
  }
  ctx.font = `600 11px ${mono}`;
  for (const t of d.files.values()) {
    if (t.w < 0.5 || t.h < 0.5) continue;
    ctx.fillStyle = `rgba(${t.c[0]},${t.c[1]},${t.c[2]},0.86)`;
    ctx.strokeStyle = "#0c0f14";
    ctx.beginPath();
    ctx.roundRect(t.x + 1, t.y + 1, Math.max(t.w - 2, 0.5), Math.max(t.h - 2, 0.5), 2);
    ctx.fill();
    ctx.stroke();
    const chars = Math.floor((t.w - 10) / 6.6);
    if (t.w > 40 && t.h > 20 && chars > 3) {
      ctx.fillStyle = "#0b0f14";
      ctx.fillText(clip(t.name, chars), t.x + 5, t.y + 15);
      const sz = bytes(t.f.size);
      if (t.h > 36 && t.w >= sz.length * 6.6 + 10) {
        ctx.font = `500 11px ${mono}`;
        ctx.fillText(sz, t.x + 5, t.y + 29);
        ctx.font = `600 11px ${mono}`;
      }
    }
  }
}
