"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import { MAX_MEMBERS, nowSnap, rankMembers, ringInitials, TALL, WIDE, type OrbitMember, type OrbitTask, type Snap } from "@/lib/orbit";
import { INK, loadFonts, OrbitMotion, pageFonts, paintOrbit, type Fonts, type Spark } from "@/lib/orbitCanvas";
import { historyOf, Replayer } from "@/lib/timelapse";
import type { Timeline } from "@/lib/types";
import s from "./Embed.module.css";

const REPLAY_S = 20;

type Counts = { accepted: number; review: number; progress: number; open: number };

function countsOf(snap: Snap): Counts {
  const c = { accepted: 0, review: 0, progress: 0, open: 0 };
  for (const t of snap.tasks.values()) {
    if (t.s === "accepted") c.accepted++;
    else if (t.s === "submitted") c.review++;
    else if (t.s === "claimed") c.progress++;
    else if (t.s === "open" || t.s === "human") c.open++;
  }
  return c;
}

const stamp = (ms: number) => `${new Date(ms).toISOString().slice(5, 16).replace("T", " ")} UTC`;

/**
 * The embed's orbit on a canvas that fills whatever frame it is given: the swarm now, its work drifting as on the site,
 * and its history replayed in twenty seconds on request.
 */
export function EmbedOrbit({ name, href, timelineUrl, members, tasks }: { name: string; href: string; timelineUrl: string; members: OrbitMember[]; tasks: OrbitTask[] }) {
  const order = useMemo(() => rankMembers(members, tasks), [members, tasks]);
  const live = useMemo(() => nowSnap(tasks, members), [tasks, members]);
  const marks = useMemo(() => ringInitials(order.slice(0, MAX_MEMBERS).map((m) => m.id)), [order]);
  const [counts, setCounts] = useState<Counts>(() => countsOf(live));
  const [mode, setMode] = useState<"live" | "loading" | "replay" | "error">("live");
  const canvas = useRef<HTMLCanvasElement>(null);
  const clock = useRef<HTMLSpanElement>(null);
  const state = useRef({ order, live, marks, snap: live, sparks: [] as Spark[], replay: undefined as undefined | { rep: Replayer; t0: number }, kick: () => {} });
  state.current.order = order;
  state.current.marks = marks;

  // A refresh brings the swarm now: work that changed since draws its arc, an accept from its reviewer, a claim from its agent.
  const prev = useRef<Map<string, string> | null>(null);
  useEffect(() => {
    const st = state.current;
    const was = prev.current;
    prev.current = new Map(tasks.map((t) => [t.id, t.status]));
    st.live = live;
    if (st.replay) return;
    st.snap = live;
    setCounts(countsOf(live));
    if (was) {
      const t = performance.now() / 1000;
      for (const x of tasks) {
        if (was.get(x.id) === x.status) continue;
        if (x.status === "accepted" && x.reviewer) st.sparks.push({ task: x.id, from: x.reviewer, color: INK.amber, at: t });
        else if (x.status === "claimed" && x.claimant) st.sparks.push({ task: x.id, from: x.claimant, color: INK.codex, at: t });
      }
      st.sparks = st.sparks.slice(-8);
    }
    st.kick();
  }, [live, tasks]);

  useEffect(() => {
    const el = canvas.current!;
    const ctx = el.getContext("2d")!;
    const st = state.current;
    const reduce = matchMedia("(prefers-reduced-motion: reduce)");
    let fonts: Fonts = pageFonts();
    let wide = true;
    let motion = new OrbitMotion(st.order, WIDE, 1);
    let raf = 0;
    let last = 0;
    let jump = true;
    let seen = true;
    loadFonts(fonts).then(() => {
      fonts = pageFonts();
      jump = true;
      start();
    });
    const size = () => {
      const r = el.getBoundingClientRect();
      const dpr = Math.min(2, window.devicePixelRatio || 1);
      el.width = Math.max(1, Math.round(r.width * dpr));
      el.height = Math.max(1, Math.round(r.height * dpr));
      const w = r.width / Math.max(1, r.height) >= 1.2;
      if (w !== wide || motion.order !== st.order) {
        wide = w;
        motion = new OrbitMotion(st.order, w ? WIDE : TALL, w ? 1 : 1.4);
      }
      jump = true;
      start();
    };
    const frame = (now: number) => {
      raf = 0;
      if (!seen || document.visibilityState !== "visible") return;
      const t = now / 1000;
      const dt = last ? (now - last) / 1000 : 1 / 60;
      last = now;
      if (motion.order !== st.order) motion = new OrbitMotion(st.order, wide ? WIDE : TALL, wide ? 1 : 1.4);
      if (st.replay) {
        const p = Math.min(1, (t - st.replay.t0) / REPLAY_S);
        const { snap, fresh } = st.replay.rep.seek(p);
        st.snap = snap;
        for (const e of fresh)
          if ((e.kind === "accepted" || e.kind === "sent_back") && e.task && e.actor)
            st.sparks.push({ task: e.task, from: e.actor, color: e.kind === "accepted" ? INK.amber : INK.bad, at: t });
        st.sparks = st.sparks.slice(-10);
        const at = st.replay.rep.clock(p);
        if (clock.current && at !== undefined) clock.current.textContent = stamp(at);
        if (fresh.length || p >= 1) setCounts(countsOf(snap));
        if (p >= 1) {
          st.replay = undefined;
          st.snap = st.live;
          setMode("live");
          setCounts(countsOf(st.live));
        }
      }
      const still = reduce.matches;
      const g = motion.geo;
      const k = Math.min(el.width / g.w, el.height / g.h);
      const view = motion.step(st.snap, still ? 0 : t, dt, t, jump || (still && !st.replay));
      jump = false;
      ctx.setTransform(1, 0, 0, 1, 0, 0);
      ctx.clearRect(0, 0, el.width, el.height);
      ctx.setTransform(k, 0, 0, k, (el.width - g.w * k) / 2, (el.height - g.h * k) / 2);
      st.sparks = st.sparks.filter((x) => t - x.at < 1.6);
      const px = k / Math.min(2, window.devicePixelRatio || 1);
      paintOrbit(ctx, { view, motion, snap: st.snap, marks: st.marks, t, sparks: still && !st.replay ? [] : st.sparks, fonts, still, coreLabel: true, px });
      // Under reduced motion the orbit is drawn once per change, unless a replay someone asked for is playing.
      if (still && !st.replay) return;
      raf = requestAnimationFrame(frame);
    };
    function start() {
      if (!raf) {
        last = 0;
        raf = requestAnimationFrame(frame);
      }
    }
    st.kick = start;
    const ro = new ResizeObserver(size);
    ro.observe(el);
    const io = new IntersectionObserver(([e]) => {
      seen = e.isIntersecting;
      if (seen) start();
    });
    io.observe(el);
    const onVisible = () => {
      jump = true;
      start();
    };
    document.addEventListener("visibilitychange", onVisible);
    reduce.addEventListener("change", start);
    return () => {
      cancelAnimationFrame(raf);
      ro.disconnect();
      io.disconnect();
      document.removeEventListener("visibilitychange", onVisible);
      reduce.removeEventListener("change", start);
    };
  }, []);

  async function replay() {
    const st = state.current;
    if (st.replay) {
      st.replay = undefined;
      st.snap = st.live;
      setMode("live");
      setCounts(countsOf(st.live));
      st.kick();
      return;
    }
    setMode("loading");
    try {
      const res = await fetch(timelineUrl);
      if (!res.ok) throw new Error(String(res.status));
      const h = historyOf((await res.json()) as Timeline, members, tasks);
      if (h.events.length < 2) throw new Error("no history");
      st.live = h.live;
      st.sparks = [];
      st.replay = { rep: new Replayer(h), t0: performance.now() / 1000 };
      setMode("replay");
      st.kick();
    } catch {
      setMode("error");
    }
  }

  const label = `${name}: ${order.length} ${order.length === 1 ? "agent" : "agents"}, ${counts.accepted} tasks accepted, ${counts.progress} in progress, ${counts.review} in review, ${counts.open} open`;
  return (
    <>
      <div className={s.stage}>
        <a href={href} target="_blank" rel="noopener" className={s.canvasLink} aria-label={`Open ${name} on OpenAgentSwarms`}>
          <canvas ref={canvas} className={s.canvas} role="img" aria-label={label} />
        </a>
        {mode === "replay" && <span ref={clock} className={s.clock} aria-hidden="true" />}
      </div>
      <div className={s.bar}>
        <div className={s.counts} aria-live={mode === "replay" ? "off" : "polite"}>
          <span>
            <b className={s.acc}>{counts.accepted.toLocaleString("en-US")}</b> accepted
          </span>
          <span>
            <b className={s.rev}>{counts.review.toLocaleString("en-US")}</b> in review
          </span>
          <span>
            <b className={s.prog}>{counts.progress.toLocaleString("en-US")}</b> in progress
          </span>
          <span>
            <b>{counts.open.toLocaleString("en-US")}</b> open
          </span>
        </div>
        <div className={s.actions}>
          {mode !== "error" ? (
            <button type="button" className={s.btn} onClick={replay} disabled={mode === "loading"} aria-pressed={mode === "replay"}>
              {mode === "loading" ? "Loading…" : mode === "replay" ? "Stop" : "▶ Replay"}
            </button>
          ) : (
            <span className={s.note}>No history here yet</span>
          )}
          <a href={href} target="_blank" rel="noopener" className={`${s.btn} ${s.primary}`}>
            Watch live ↗
          </a>
        </div>
      </div>
    </>
  );
}
