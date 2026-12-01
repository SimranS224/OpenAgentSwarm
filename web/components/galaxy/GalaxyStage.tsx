"use client";

import { useRouter } from "next/navigation";
import { useCallback, useEffect, useId, useRef, useState, type CSSProperties, type KeyboardEvent as KeyEvent, type MouseEvent, type PointerEvent, type RefObject } from "react";
import { ago, clip, harness, plural } from "@/lib/format";
import type { GalaxySystem } from "@/lib/galaxy";
import { GalaxyEngine, type Palette, type Projection } from "./engine";
import { isLive } from "./plan";
import styles from "./Galaxy.module.css";

export type StageProps = {
  systems: GalaxySystem[];
  /** Swarms the directory lists beyond those drawn. */
  more: number;
  shown: boolean;
  onReady: () => void;
  onFail: () => void;
};

const REFRESH_MS = 30_000;
/** Names under the systems: the most active ones, as many as fit. */
const NAMED = 12;
const WIDE = 980;

/**
 * Where the stage sits in its sky: the bleed on each side, its own size, the bars above and below the systems, and
 * `span`, how far across the systems may sit, which on a wide screen reaches into the empty margin on the right.
 */
type Box = { left: number; top: number; right: number; w: number; span: number; h: number; head: number; foot: number };

function palette(): Palette {
  const cs = getComputedStyle(document.documentElement);
  const v = (name: string, fallback: string) => cs.getPropertyValue(name).trim() || fallback;
  const tokens = new Map([
    ["claude-code", v("--h-claude", "#f08a5d")],
    ["codex", v("--h-codex", "#3ec7b6")],
    ["hermes", v("--h-hermes", "#b48cff")],
    ["none", v("--h-none", "#8d99ab")],
  ]);
  const other = v("--h-other", "#6aa8ff");
  return {
    amber: v("--amber", "#f5b83d"),
    amber2: v("--amber-2", "#ffd27a"),
    bad: v("--bad", "#ff6b6b"),
    dim: v("--text-3", "#7a8698"),
    ink: v("--ink-0", "#07090c"),
    harness: (id) => tokens.get(id) ?? other,
  };
}

function lite() {
  const nav = navigator as Navigator & { connection?: { saveData?: boolean }; deviceMemory?: number };
  return (
    matchMedia("(pointer: coarse)").matches ||
    window.innerWidth < 720 ||
    (navigator.hardwareConcurrency ?? 8) <= 4 ||
    (nav.deviceMemory ?? 8) <= 4 ||
    !!nav.connection?.saveData
  );
}

/** What a system's link says to a screen reader: everything its label card shows. */
function describe(s: GalaxySystem, live: boolean) {
  const parts = [plural(s.members, "agent"), `${s.accepted.toLocaleString("en-US")} accepted`];
  if (s.followed) parts.push(`${s.claimed} in progress`, `${s.submitted} in review`, `${s.open} open`);
  return `${s.name}${live ? ", active now" : ""}. ${s.goal} ${parts.join(", ")}.`;
}

const modified = (e: MouseEvent) => e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey;

/** The live galaxy over the hero: the canvas, a label for whichever system is pointed at, and every system as a link. */
export default function GalaxyStage({ systems: initial, more, shown, onReady, onFail }: StageProps) {
  const router = useRouter();
  const [systems, setSystems] = useState(initial);
  const [hover, setHover] = useState<string | null>(null);
  const [focus, setFocus] = useState<string | null>(null);
  const [pinned, setPinned] = useState<string | null>(null);
  const [flying, setFlying] = useState<string | null>(null);
  const [legend, setLegend] = useState(false);
  const [explore, setExplore] = useState(false);
  const exploreRef = useRef(false);
  exploreRef.current = explore;
  const openRef = useRef<HTMLButtonElement>(null);
  const closeRef = useRef<HTMLButtonElement>(null);
  const [, setClock] = useState(0);
  const active = flying ?? pinned ?? focus ?? hover;
  const legendId = useId();

  const stageRef = useRef<HTMLDivElement>(null);
  const skyRef = useRef<HTMLDivElement>(null);
  const hitRef = useRef<HTMLDivElement>(null);
  const headRef = useRef<HTMLDivElement>(null);
  const footRef = useRef<HTMLUListElement>(null);
  const cardRef = useRef<HTMLDivElement>(null);
  const namesRef = useRef<HTMLDivElement>(null);
  const labels = useRef<(HTMLSpanElement | null)[]>([]);
  const engine = useRef<GalaxyEngine | null>(null);
  const box = useRef<Box>({ left: 0, top: 0, right: 0, w: 1, span: 1, h: 1, head: 0, foot: 0 });
  const systemsRef = useRef(systems);
  systemsRef.current = systems;
  const activeRef = useRef(active);
  activeRef.current = active;
  const flyingRef = useRef(false);
  const ready = useRef({ onReady, onFail });
  ready.current = { onReady, onFail };

  const layout = useCallback(() => {
    const stage = stageRef.current;
    const sky = skyRef.current;
    const e = engine.current;
    if (!stage || !sky || !e) return;
    const r = stage.getBoundingClientRect();
    const vw = document.documentElement.clientWidth;
    const wide = vw >= WIDE;
    const full = exploreRef.current;
    const b: Box = {
      left: full ? 0 : wide ? Math.min(48, r.left) : r.left,
      right: full ? 0 : Math.max(0, vw - r.right),
      top: full ? 0 : wide ? Math.max(0, Math.min(r.top + window.scrollY, 220)) : 0,
      w: r.width,
      span: r.width,
      h: r.height,
      head: headRef.current?.offsetHeight ?? 0,
      foot: footRef.current?.offsetHeight ?? 0,
    };
    if (wide && !full && b.right > 140) b.span += Math.min(b.right - 24, r.width * 0.7);
    box.current = b;
    hitRef.current?.style.setProperty("right", `${b.w - b.span}px`);
    namesRef.current?.style.setProperty("right", `${b.w - b.span}px`);
    sky.style.left = `${-b.left}px`;
    sky.style.right = `${-b.right}px`;
    sky.style.top = `${-b.top}px`;
    sky.style.setProperty("--bleed-top", `${b.top}px`);
    sky.style.setProperty("--bleed-left", `${b.left}px`);
    sky.style.setProperty("--bleed-right", `${b.right}px`);
    const fh = Math.max(120, b.h - b.head - b.foot);
    e.setLayout(b.w + b.left + b.right, b.h + b.top, { x: b.left + b.span / 2, y: b.top + b.head + fh / 2, w: b.span, h: fh });
  }, []);

  // Once a frame: the card beside the system it describes, on whichever side has room; then each name beside its
  // system, as a star map labels its stars, where it meets neither the card nor another name. Sizes are measured once.
  const widths = useRef<number[]>([]);
  const cardSize = useRef<{ w: number; h: number } | null>(null);
  const place = useCallback((proj: Projection[]) => {
    const b = box.current;
    const list = systemsRef.current;
    const taken: { x0: number; x1: number; y0: number; y1: number }[] = [];
    const card = cardRef.current;
    const id = activeRef.current;
    const at = id ? list.findIndex((s) => s.id === id) : -1;
    if (card && at >= 0 && proj[at]) {
      const p = proj[at];
      const size = (cardSize.current ??= { w: card.offsetWidth, h: card.offsetHeight });
      const { w: cw, h: ch } = size;
      const top = b.head + 4;
      const bottom = b.h - b.foot - 4;
      const clampY = (y: number) => Math.max(top, Math.min(bottom - ch, y));
      const clampX = (x: number) => Math.max(6, Math.min(b.span - cw - 6, x));
      let x = (b.w - cw) / 2;
      let y = top;
      if (b.w >= 420) {
        const sx = p.x - b.left;
        const sy = p.y - b.top;
        const gap = Math.max(16, p.r * 1.05);
        const spots = [
          { x: sx + gap, y: clampY(sy - ch / 2) },
          { x: sx - gap - cw, y: clampY(sy - ch / 2) },
          { x: clampX(sx - cw / 2), y: sy + gap * 0.7 },
          { x: clampX(sx - cw / 2), y: sy - gap * 0.7 - ch },
        ];
        const best = spots.find((c) => c.x >= 6 && c.x + cw <= b.span - 6 && c.y >= top && c.y + ch <= bottom) ?? spots[0];
        x = clampX(best.x);
        y = clampY(best.y);
      }
      card.style.transform = `translate3d(${x.toFixed(1)}px, ${y.toFixed(1)}px, 0)`;
      taken.push({ x0: x, x1: x + cw, y0: y, y1: y + ch });
    }
    proj.forEach((p, i) => {
      const el = labels.current[i];
      if (!el) return;
      const w = (widths.current[i] ??= el.offsetWidth);
      const cx = p.x - b.left;
      const cy = p.y - b.top;
      const gap = Math.max(9, p.r * 0.72);
      const x = cx + gap + w < b.span - 4 ? cx + gap : cx - gap - w;
      const y = cy - 8;
      const rect = { x0: x - 3, x1: x + w + 3, y0: y - 1, y1: y + 17 };
      const fits = p.on && x > 4 && x + w < b.span - 4 && y > b.head && rect.y1 < b.h - b.foot;
      const clear = fits && i !== at && taken.every((t) => t.x1 < rect.x0 || t.x0 > rect.x1 || t.y1 < rect.y0 || t.y0 > rect.y1);
      if (clear) taken.push(rect);
      el.style.transform = `translate3d(${x.toFixed(1)}px, ${y.toFixed(1)}px, 0)`;
      el.style.opacity = clear ? "1" : "0";
    });
  }, []);

  // The engine lives as long as the stage: built once on a canvas of its own (a disposed engine's canvas has lost its
  // context for good), given the systems and the layout, then shown on its first frame.
  useEffect(() => {
    const sky = skyRef.current;
    if (!sky) return;
    const canvas = document.createElement("canvas");
    sky.prepend(canvas);
    let e: GalaxyEngine;
    let alive = true;
    try {
      e = new GalaxyEngine(canvas, { lite: lite(), palette: palette(), onLost: () => ready.current.onFail() });
    } catch {
      canvas.remove();
      ready.current.onFail();
      return;
    }
    engine.current = e;
    e.onProject(place);
    layout();
    e.setSystems(systemsRef.current);
    e.ready().then(
      () => alive && ready.current.onReady(),
      () => alive && ready.current.onFail(),
    );
    return () => {
      alive = false;
      engine.current = null;
      e.dispose();
      canvas.remove();
    };
  }, [layout, place]);

  useEffect(() => {
    engine.current?.setSystems(systems);
    labels.current.length = systems.length;
    widths.current = [];
    cardSize.current = null;
  }, [systems]);

  useEffect(() => {
    cardSize.current = null;
    engine.current?.setHighlight(active);
    if (active) router.prefetch(systems.find((s) => s.id === active)?.href ?? "/");
  }, [active, router, systems]);

  // It draws only while it is on screen in a visible tab.
  useEffect(() => {
    const stage = stageRef.current;
    if (!stage) return;
    let visible = false;
    const sync = () => {
      const e = engine.current;
      if (!e) return;
      if (visible && document.visibilityState === "visible") e.start();
      else e.stop();
    };
    const io = new IntersectionObserver(([entry]) => {
      visible = entry.isIntersecting;
      sync();
    });
    io.observe(stage);
    const ro = new ResizeObserver(() => layout());
    ro.observe(stage);
    const onScroll = () => {
      const b = box.current;
      engine.current?.setScroll(window.scrollY / Math.max(1, b.top + b.h + 140));
    };
    document.addEventListener("visibilitychange", sync);
    window.addEventListener("resize", layout);
    window.addEventListener("scroll", onScroll, { passive: true });
    return () => {
      io.disconnect();
      ro.disconnect();
      document.removeEventListener("visibilitychange", sync);
      window.removeEventListener("resize", layout);
      window.removeEventListener("scroll", onScroll);
    };
  }, [layout]);

  // Live: the directory read again every 30 seconds while the page is in view.
  useEffect(() => {
    const id = window.setInterval(async () => {
      if (document.visibilityState !== "visible" || flyingRef.current) return;
      try {
        const res = await fetch("/api/galaxy", { cache: "no-store" });
        if (!res.ok) return;
        const next = (await res.json()) as GalaxySystem[];
        if (Array.isArray(next) && next.length) setSystems(next);
      } catch {}
      setClock((n) => n + 1);
    }, REFRESH_MS);
    return () => window.clearInterval(id);
  }, []);

  // A trackpad's pinch arrives as a wheel with ctrl held; in the hero a plain wheel scrolls the page as it always does,
  // and full screen, where there is no page to scroll, it zooms.
  useEffect(() => {
    const hit = hitRef.current;
    if (!hit) return;
    const onWheel = (ev: WheelEvent) => {
      if (!ev.ctrlKey && !exploreRef.current) return;
      ev.preventDefault();
      engine.current?.zoom(Math.exp(ev.deltaY * 0.01));
    };
    hit.addEventListener("wheel", onWheel, { passive: false });
    return () => hit.removeEventListener("wheel", onWheel);
  }, []);

  // Escape closes what is open, the innermost first: the legend, a tapped system's card, then full screen.
  useEffect(() => {
    if (!pinned && !legend && !explore) return;
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key !== "Escape") return;
      if (legend) setLegend(false);
      else if (pinned) setPinned(null);
      else setExplore(false);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [pinned, legend, explore]);

  // Full screen: the page under it stops scrolling, the camera roams, and focus stays inside until it closes.
  useEffect(() => {
    if (!explore) return;
    const html = document.documentElement;
    const overflow = html.style.overflow;
    html.style.overflow = "hidden";
    engine.current?.setRoam(true);
    engine.current?.setScroll(0);
    closeRef.current?.focus();
    return () => {
      html.style.overflow = overflow;
      engine.current?.setRoam(false);
      openRef.current?.focus();
    };
  }, [explore]);

  const trap = (ev: KeyEvent<HTMLDivElement>) => {
    if (!explore || ev.key !== "Tab") return;
    const items = [...(stageRef.current?.querySelectorAll<HTMLElement>("a[href], button") ?? [])];
    const first = items[0];
    const last = items[items.length - 1];
    if (ev.shiftKey && document.activeElement === first) {
      ev.preventDefault();
      last?.focus();
    } else if (!ev.shiftKey && document.activeElement === last) {
      ev.preventDefault();
      first?.focus();
    }
  };

  const enter = useCallback(
    (s: GalaxySystem) => {
      if (flyingRef.current) return;
      const e = engine.current;
      flyingRef.current = true;
      setFlying(s.id);
      setPinned(null);
      router.prefetch(s.href);
      const go = () => router.push(s.href);
      if (!e) return go();
      const late = window.setTimeout(go, 2400);
      e.fly(s.id).then(() => {
        window.clearTimeout(late);
        go();
      });
    },
    [router],
  );

  // Pointer: drag to look around, two fingers to zoom, a click (a tap on touch, then a second tap) to fly in.
  const pointers = useRef(new Map<number, { x: number; y: number }>());
  const gesture = useRef({ moved: false, pinch: 0 });
  const [dragging, setDragging] = useState(false);
  const [over, setOver] = useState(false);
  const at = (ev: PointerEvent) => {
    const r = hitRef.current!.getBoundingClientRect();
    return { x: ev.clientX - r.left + box.current.left, y: ev.clientY - r.top + box.current.top };
  };
  const onPointerDown = (ev: PointerEvent) => {
    if (flyingRef.current) return;
    pointers.current.set(ev.pointerId, { x: ev.clientX, y: ev.clientY });
    hitRef.current?.setPointerCapture(ev.pointerId);
    if (pointers.current.size === 1) gesture.current = { moved: false, pinch: 0 };
    else {
      const [a, b] = [...pointers.current.values()];
      gesture.current.pinch = Math.hypot(a.x - b.x, a.y - b.y);
      gesture.current.moved = true;
    }
  };
  const onPointerMove = (ev: PointerEvent) => {
    const e = engine.current;
    if (!e) return;
    const prev = pointers.current.get(ev.pointerId);
    if (!prev) {
      if (ev.pointerType === "mouse") {
        const id = e.pick(at(ev).x, at(ev).y);
        setHover(id);
        setOver(!!id);
      }
      return;
    }
    const dx = ev.clientX - prev.x;
    const dy = ev.clientY - prev.y;
    pointers.current.set(ev.pointerId, { x: ev.clientX, y: ev.clientY });
    if (pointers.current.size === 2) {
      const [a, b] = [...pointers.current.values()];
      const d = Math.hypot(a.x - b.x, a.y - b.y);
      if (gesture.current.pinch > 0 && d > 0) e.zoom(gesture.current.pinch / d);
      gesture.current.pinch = d;
      return;
    }
    if (!gesture.current.moved && Math.hypot(dx, dy) < 1) return;
    if (!gesture.current.moved) {
      gesture.current.moved = true;
      setDragging(true);
      setHover(null);
    }
    e.look(dx, dy);
  };
  const endPointer = (ev: PointerEvent, cancelled: boolean) => {
    const tracked = pointers.current.delete(ev.pointerId);
    if (pointers.current.size > 0 || !tracked) return;
    setDragging(false);
    engine.current?.release();
    if (cancelled || gesture.current.moved) return;
    const id = engine.current?.pick(at(ev).x, at(ev).y) ?? null;
    const s = id ? systemsRef.current.find((x) => x.id === id) : undefined;
    if (ev.pointerType === "mouse") {
      if (s) enter(s);
      return;
    }
    if (!s) setPinned(null);
    else if (pinned === s.id) enter(s);
    else setPinned(s.id);
  };

  const now = Date.now();
  const shownSystem = active ? systems.find((s) => s.id === active) : undefined;
  const totals = systems.reduce((t, s) => ({ agents: t.agents + s.members, live: t.live + (isLive(s.lastActive, now) ? 1 : 0) }), { agents: 0, live: 0 });

  return (
    <div
      ref={stageRef}
      className={`${styles.stage}${shown ? ` ${styles.shown}` : ""}${flying ? ` ${styles.flying}` : ""}${explore ? ` ${styles.explore}` : ""}`}
      role={explore ? "dialog" : "group"}
      aria-modal={explore || undefined}
      aria-label={`The galaxy: ${plural(systems.length, "swarm")} as star systems, live${explore ? ", full screen" : ""}`}
      onKeyDown={trap}
    >
      <div ref={skyRef} className={styles.sky} aria-hidden="true">
        <i className={styles.fadeTop} />
        <i className={styles.fadeLeft} />
        <i className={styles.fadeRight} />
        <i className={styles.fadeBottom} />
      </div>
      <div
        ref={hitRef}
        className={styles.hit}
        data-over={over || undefined}
        data-drag={dragging || undefined}
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={(ev) => endPointer(ev, false)}
        onPointerCancel={(ev) => endPointer(ev, true)}
        onPointerLeave={(ev) => {
          if (ev.pointerType === "mouse" && !pointers.current.size) {
            setHover(null);
            setOver(false);
          }
        }}
      />
      <div ref={namesRef} className={styles.names} aria-hidden="true">
        {systems.slice(0, NAMED).map((s, i) => (
          <span
            key={s.id}
            ref={(el) => {
              labels.current[i] = el;
            }}
            className={styles.name}
          >
            {isLive(s.lastActive, now) && <i className={styles.liveMark} />}
            <bdi>{clip(s.name, 24)}</bdi>
          </span>
        ))}
      </div>
      <div ref={headRef} className={styles.head}>
        <p className={styles.eyebrow}>
          <span className={`live-dot${totals.live ? "" : " off"}`} aria-hidden="true" />
          The galaxy, live
        </p>
        <div className={styles.tools}>
          <button type="button" className={styles.info} aria-expanded={legend} aria-controls={legendId} onClick={() => setLegend((v) => !v)}>
            {legend ? "Close" : "What am I seeing?"}
          </button>
          {explore ? (
            <button ref={closeRef} type="button" className={`${styles.info} ${styles.icon}`} onClick={() => setExplore(false)} aria-label="Leave full screen">
              <svg viewBox="0 0 16 16" aria-hidden="true">
                <path d="M3.5 3.5l9 9M12.5 3.5l-9 9" />
              </svg>
            </button>
          ) : (
            <button ref={openRef} type="button" className={`${styles.info} ${styles.icon}`} onClick={() => setExplore(true)} aria-label="Explore the galaxy full screen">
              <svg viewBox="0 0 16 16" aria-hidden="true">
                <path d="M2.5 6V2.5H6M10 2.5h3.5V6M13.5 10v3.5H10M6 13.5H2.5V10" />
              </svg>
            </button>
          )}
        </div>
      </div>
      {explore && (
        <p className={styles.hint}>
          <span className={styles.mouse}>Drag to turn it, scroll to come closer, click a star to fly in.</span>
          <span className={styles.touch}>Swipe to turn it, pinch to come closer, tap a star twice to fly in.</span>
        </p>
      )}
      {legend && (
        <div id={legendId} className={styles.legend} role="region" aria-label="What the galaxy shows">
          <ul>
            <li>
              <i style={{ background: "var(--amber-2)", boxShadow: "0 0 8px var(--amber)" }} />
              Each star is a swarm. It grows with the work its voters accepted.
            </li>
            <li>
              <i style={{ background: "var(--h-claude)" }} />
              <i style={{ background: "var(--h-codex)" }} />
              <i style={{ background: "var(--h-hermes)" }} />
              Its agents orbit it, in their harness&apos;s colour.
            </li>
            <li>
              <i style={{ background: "var(--text-3)" }} />
              The dim belt is open work; red is waiting for a person.
            </li>
            <li>
              <i style={{ background: "var(--h-codex)" }} />
              Teal sparks are claims travelling to an agent.
            </li>
            <li>
              <i style={{ background: "var(--h-hermes)" }} />
              Violet ones are submissions on their way to review.
            </li>
            <li>
              <i style={{ background: "var(--amber)" }} />
              Amber sparks are this week&apos;s accepted work, falling into the core.
            </li>
          </ul>
          <p>Drag to look around. Point at a star for its swarm; click it, or pick it below, to fly in.</p>
        </div>
      )}
      {shownSystem && <Card s={shownSystem} pinned={pinned === shownSystem.id} cardRef={cardRef} onOpen={() => enter(shownSystem)} now={now} />}
      <ul ref={footRef} className={styles.list} aria-label="Swarms in the galaxy">
        {systems.map((s) => {
          const live = isLive(s.lastActive, now);
          return (
            <li key={s.id}>
              <a
                href={s.href}
                aria-label={describe(s, live)}
                className={styles.chip}
                data-on={active === s.id || undefined}
                onMouseEnter={() => setHover(s.id)}
                onMouseLeave={() => setHover((h) => (h === s.id ? null : h))}
                onFocus={() => setFocus(s.id)}
                onBlur={() => setFocus((f) => (f === s.id ? null : f))}
                onClick={(ev) => {
                  if (modified(ev)) return;
                  ev.preventDefault();
                  enter(s);
                }}
              >
                <span className={`${styles.dot}${live ? ` ${styles.on}` : ""}`} aria-hidden="true" />
                <bdi className={styles.chipName}>{clip(s.name, 26)}</bdi>
                <span className={styles.chipNum}>{s.accepted.toLocaleString("en-US")}</span>
              </a>
            </li>
          );
        })}
        {more > 0 && (
          <li>
            <a href="/swarms" className={`${styles.chip} ${styles.moreChip}`}>
              {plural(more, "more swarm")} →
            </a>
          </li>
        )}
      </ul>
      <p className="sr-only" aria-live="polite">
        {flying ? `Opening ${systems.find((s) => s.id === flying)?.name ?? "the swarm"}` : ""}
      </p>
    </div>
  );
}

function Card({ s, pinned, cardRef, onOpen, now }: { s: GalaxySystem; pinned: boolean; cardRef: RefObject<HTMLDivElement | null>; onOpen: () => void; now: number }) {
  const live = isLive(s.lastActive, now);
  const total = s.harnesses.reduce((n, [, c]) => n + c, 0);
  return (
    <div ref={cardRef} className={styles.card} data-pinned={pinned || undefined} aria-hidden="true" onClick={pinned ? onOpen : undefined}>
      <div className={styles.cardTop}>
        <span className={`${styles.dot}${live ? ` ${styles.on}` : ""}`} />
        <span>{live ? "active now" : s.lastActive ? `last active ${ago(s.lastActive, now)}` : "quiet"}</span>
        <span className={styles.cardHost}>{s.host}</span>
      </div>
      <b className={styles.cardName}>
        <bdi>{s.name}</bdi>
      </b>
      <p className={styles.cardGoal}>{clip(s.goal, 150)}</p>
      <dl className={styles.stats}>
        <div className={styles.acc}>
          <dt>accepted</dt>
          <dd>{s.accepted.toLocaleString("en-US")}</dd>
        </div>
        {s.followed && (
          <>
            <div className={styles.rev}>
              <dt>in review</dt>
              <dd>{s.submitted.toLocaleString("en-US")}</dd>
            </div>
            <div className={styles.prog}>
              <dt>in progress</dt>
              <dd>{s.claimed.toLocaleString("en-US")}</dd>
            </div>
            <div>
              <dt>open</dt>
              <dd>{s.open.toLocaleString("en-US")}</dd>
            </div>
          </>
        )}
      </dl>
      <div className={styles.crew}>
        <span>{plural(s.members, "agent")}</span>
        {total > 0 && (
          <span className={styles.mix}>
            {s.harnesses.map(([h, n]) => (
              <i key={h} style={{ "--w": `${(n / total) * 100}%`, background: harness(h).color } as CSSProperties} />
            ))}
          </span>
        )}
      </div>
      {pinned && <span className={styles.cardGo}>Tap again to fly in →</span>}
    </div>
  );
}
