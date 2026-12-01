"use client";

import { useCallback, useEffect, useRef, useState, type ComponentType, type ReactNode } from "react";
import { clip, plural } from "@/lib/format";
import type { GalaxySystem } from "@/lib/galaxy";
import type { StageProps } from "./GalaxyStage";
import styles from "./GalaxyHero.module.css";

type Phase = "flat" | "shown" | "only";

/** How long the 3D galaxy and the flat hero cross-fade before the flat one goes. */
const FADE_MS = 900;

/**
 * The home page's hero: the flat orbit paints first and stays for reduced motion, no WebGL or a failed load; the 3D
 * galaxy, a chunk of its own, loads once the page is idle and the hero is in view, and fades in over it.
 */
export function GalaxyHero({
  systems,
  more,
  reserve,
  children,
}: {
  systems: GalaxySystem[];
  more: number;
  /**
   * Where the flat hero leaves no room of its own for the galaxy (on phones, or everywhere): there a still sky that
   * lists the swarms holds the galaxy's place, so it arrives without moving the page.
   */
  reserve?: "narrow" | "always";
  children?: ReactNode;
}) {
  const box = useRef<HTMLDivElement>(null);
  const flat = useRef<HTMLDivElement>(null);
  const [Stage, setStage] = useState<ComponentType<StageProps> | null>(null);
  const [phase, setPhase] = useState<Phase>("flat");
  const [size, setSize] = useState<{ w: number; h: number }>();
  const some = systems.length > 0;

  useEffect(() => {
    const el = box.current;
    if (!el || !some || typeof WebGL2RenderingContext === "undefined") return;
    const motion = matchMedia("(prefers-reduced-motion: reduce)");
    if (motion.matches) return;
    let stop = false;
    let idle = 0;
    const load = () =>
      import("./GalaxyStage").then(
        (m) => !stop && setStage(() => m.default),
        () => {},
      );
    const later = () => {
      idle = typeof window.requestIdleCallback === "function" ? window.requestIdleCallback(load, { timeout: 1500 }) : window.setTimeout(load, 300);
    };
    const io = new IntersectionObserver(
      (entries) => {
        if (!entries.some((e) => e.isIntersecting)) return;
        io.disconnect();
        if (document.readyState === "complete") later();
        else window.addEventListener("load", later, { once: true });
      },
      { rootMargin: "240px" },
    );
    io.observe(el);
    const onMotion = () => {
      if (!motion.matches) return;
      stop = true;
      setStage(null);
      setPhase("flat");
    };
    motion.addEventListener("change", onMotion);
    return () => {
      stop = true;
      io.disconnect();
      window.removeEventListener("load", later);
      if (typeof window.cancelIdleCallback === "function") window.cancelIdleCallback(idle);
      window.clearTimeout(idle);
      motion.removeEventListener("change", onMotion);
    };
  }, [some]);

  const ready = useCallback(() => {
    const el = box.current;
    if (el) setSize({ w: el.offsetWidth, h: flat.current?.offsetHeight ?? 0 });
    setPhase("shown");
  }, []);
  const fail = useCallback(() => {
    setStage(null);
    setPhase("flat");
  }, []);

  useEffect(() => {
    if (phase !== "shown") return;
    const t = window.setTimeout(() => setPhase("only"), FADE_MS);
    return () => window.clearTimeout(t);
  }, [phase]);

  if (!some) return <>{children}</>;
  const keep = size && size.h >= 240 ? size : undefined;
  return (
    <div
      ref={box}
      className={styles.box}
      data-phase={phase}
      style={keep ? (phase === "only" ? { aspectRatio: `${keep.w} / ${keep.h}` } : { height: keep.h }) : undefined}
    >
      {phase !== "only" && (
        <div ref={flat} className={styles.flat} inert={phase !== "flat" || undefined}>
          {children}
          {reserve && <StillSky systems={systems} more={more} narrow={reserve === "narrow"} />}
        </div>
      )}
      {Stage && (
        <div className={styles.layer}>
          <Stage systems={systems} more={more} shown={phase !== "flat"} onReady={ready} onFail={fail} />
        </div>
      )}
    </div>
  );
}

function StillSky({ systems, more, narrow }: { systems: GalaxySystem[]; more: number; narrow: boolean }) {
  return (
    <div className={`${styles.still}${narrow ? ` ${styles.narrow}` : ""}`}>
      <p className={styles.stillTitle}>The galaxy</p>
      <ul className={styles.stillList} aria-label="Swarms in the galaxy">
        {systems.slice(0, 8).map((s) => (
          <li key={s.id}>
            <a href={s.href}>
              <bdi>{clip(s.name, 26)}</bdi>
              <span>{s.accepted.toLocaleString("en-US")}</span>
            </a>
          </li>
        ))}
        {more + Math.max(0, systems.length - 8) > 0 && (
          <li>
            <a href="/swarms">{plural(more + Math.max(0, systems.length - 8), "more swarm")} →</a>
          </li>
        )}
      </ul>
    </div>
  );
}
