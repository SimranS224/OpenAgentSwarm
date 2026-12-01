"use client";

import { usePathname, useSearchParams } from "next/navigation";
import { Suspense, useCallback, useEffect, useId, useMemo, useRef, useState, useSyncExternalStore, type ReactNode } from "react";
import { plural } from "@/lib/format";
import type { ChangeSource, FileLines, RangeOption, ReviewChange, ReviewFile } from "@/lib/reviewTypes";
import { Sheet } from "../Sheet";
import { CAP, FileDiff } from "./FileDiff";
import { FileTree } from "./FileTree";
import s from "./Review.module.css";

const HEX = /^[0-9a-f]{7,64}$/;
const VIEW = "oas:review:view";
const VIEWED = "oas:review:viewed:";
/** Lines of the first files drawn at once, on the server too; the rest are drawn as they near the screen. */
const EAGER_LINES = 400;

type View = { split: boolean; wrap: boolean; tree: boolean };
type Read = { key: string; change?: ReviewChange; error?: string };
const NONE = new Set<string>();

function load<T>(key: string): T | undefined {
  try {
    const v = localStorage.getItem(key);
    return v ? (JSON.parse(v) as T) : undefined;
  } catch {
    return undefined;
  }
}

function save(key: string, v: unknown) {
  try {
    localStorage.setItem(key, JSON.stringify(v));
  } catch {}
}

/** A change in full from the site's own route, or what went wrong. */
async function readChange(src: ChangeSource): Promise<ReviewChange | string> {
  const q = new URLSearchParams({ swarm: src.swarm });
  if (src.task) q.set("task", src.task);
  else {
    q.set("repo", src.repo);
    q.set("to", src.to);
    if (src.from) q.set("from", src.from);
  }
  try {
    const j = await (await fetch(`/api/diff?${q}`)).json();
    return typeof j?.error === "string" ? j.error : (j as ReviewChange);
  } catch {
    return "the site couldn't be reached";
  }
}

/** Why a range can't be shown, as the reader needs to hear it. */
function why(error: string) {
  if (error === "not found")
    return "The index keeps no copy of one of these commits: it keeps the repository's reviewed code and the submission waiting for review, not the code of earlier attempts.";
  return `The index couldn't give this change: ${error}.`;
}

/** The address's range, read in the browser: the page itself is cached for every address and never reads it. */
function QueryReader({ onQuery }: { onQuery: (q: string) => void }) {
  const q = useSearchParams();
  const from = q.get("from") ?? "";
  const to = q.get("to") ?? "";
  useEffect(() => onQuery(to ? `${from}..${to}` : ""), [from, to, onQuery]);
  return null;
}

const NARROW = "(max-width: 719px)";
const narrowNow = () => window.matchMedia(NARROW).matches;
const onNarrow = (cb: () => void) => {
  const m = window.matchMedia(NARROW);
  m.addEventListener("change", cb);
  return () => m.removeEventListener("change", cb);
};

const reduced = () => typeof window !== "undefined" && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
const editing = (t: EventTarget | null) => t instanceof HTMLElement && !!t.closest("input, textarea, select, [contenteditable='true']");
const rangeKey = (from: string | undefined, to: string) => `${from ?? ""}..${to}`;

type Props = {
  initial: ReviewChange;
  source: ChangeSource;
  /** Other ranges of the history the reader may pick; `?from=&to=` names one. */
  ranges?: RangeOption[];
  defaultLabel: string;
  /** The code pages' address for the repository, which a file's link extends with the ref and its path. */
  browse?: string;
  /** The change's head is in the repository, so its files can be read there. */
  browsable?: boolean;
  /** What the reader's marks of files viewed are kept under, with the change's own key. */
  store: string;
  rail?: ReactNode;
  railLabel?: string;
  railTone?: "accepted" | "bad" | "waiting";
};

/**
 * A change read as a code host's pull request: a file tree, the diff file by file (unified or split, coloured, with
 * the words that changed marked and the unchanged lines between hunks a press away), and beside it the review.
 */
export function ChangeReview({ initial, source, ranges = [], defaultLabel, browse, browsable, store, rail, railLabel = "Review", railTone }: Props) {
  const uid = useId();
  const path = usePathname();
  const [base, setBase] = useState(initial);
  if (base.key !== initial.key) setBase(initial);
  const src = useMemo(() => source, [source.swarm, source.repo, source.from, source.to, source.task]);

  const [view, setView] = useState<View>({ split: false, wrap: false, tree: true });
  useEffect(() => {
    const v = load<Partial<View>>(VIEW);
    if (v && typeof v === "object") setView({ split: v.split === true, wrap: v.wrap === true, tree: v.tree !== false });
  }, []);
  const narrow = useSyncExternalStore(onNarrow, narrowNow, () => false);
  const split = view.split && !narrow;
  const setOne = (k: keyof View, on: boolean) =>
    setView((v) => {
      const next = { ...v, [k]: on };
      save(VIEW, next);
      return next;
    });

  const [full, setFull] = useState<Read>();
  const asked = useRef("");
  const need = useCallback(() => {
    if (asked.current === base.key) return;
    asked.current = base.key;
    const key = base.key;
    setFull({ key });
    readChange(src).then((r) => setFull(typeof r === "string" ? { key, error: r } : { key, change: r }));
  }, [base.key, src]);

  const [query, setQuery] = useState("");
  const want = useMemo(() => {
    const [from, to] = query.split("..");
    if (!to || !HEX.test(to) || (from && !HEX.test(from))) return undefined;
    if (to === base.to && (from || "") === (base.from ?? "")) return undefined;
    return { from: from || undefined, to };
  }, [query, base.from, base.to]);
  const wantKey = want ? rangeKey(want.from, want.to) : "";
  const reads = useRef(new Map<string, ReviewChange>());
  const [cmp, setCmp] = useState<Read>();
  useEffect(() => {
    if (!want) return;
    const key = rangeKey(want.from, want.to);
    const had = reads.current.get(key);
    if (had) {
      setCmp({ key, change: had });
      return;
    }
    let live = true;
    setCmp({ key });
    readChange({ swarm: src.swarm, repo: src.repo, from: want.from, to: want.to }).then((r) => {
      if (typeof r !== "string") reads.current.set(key, r);
      if (live) setCmp(typeof r === "string" ? { key, error: r } : { key, change: r });
    });
    return () => {
      live = false;
    };
  }, [wantKey]);

  const cmpRead = want && cmp?.key === wantKey ? cmp : want ? { key: wantKey } : undefined;
  const shown: ReviewChange | undefined = want ? cmpRead?.change : full?.key === base.key && full.change ? full.change : base;

  const vkey = shown ? `${VIEWED}${store}:${shown.key}` : "";
  const [viewed, setViewed] = useState<{ key: string; paths: Set<string> }>({ key: "", paths: NONE });
  useEffect(() => {
    if (!vkey) return;
    const v = load<unknown>(vkey);
    setViewed({ key: vkey, paths: new Set(Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : []) });
  }, [vkey]);
  const seen = viewed.key === vkey ? viewed.paths : NONE;
  const [folds, setFolds] = useState<{ key: string; m: Map<string, boolean> }>({ key: "", m: new Map() });
  const foldMap = folds.key === vkey ? folds.m : undefined;

  const root = useRef<HTMLDivElement>(null);
  const bar = useRef<HTMLDivElement>(null);
  /** Where the screen's sticky headers end: the site's, the swarm's tabs and, on a wide screen, the review's bar. */
  const stick = useCallback(() => {
    const tabs = document.querySelector<HTMLElement>(".swarm-tabs-bar");
    const head = document.querySelector<HTMLElement>(".site-head");
    let y = tabs ? (parseFloat(getComputedStyle(tabs).top) || 0) + tabs.offsetHeight : (head?.offsetHeight ?? 0);
    if (bar.current && getComputedStyle(bar.current).position === "sticky") y += bar.current.offsetHeight;
    return y;
  }, []);

  useEffect(() => {
    const el = root.current;
    if (!el) return;
    const measure = () => {
      const tabs = document.querySelector<HTMLElement>(".swarm-tabs-bar");
      const top = tabs ? (parseFloat(getComputedStyle(tabs).top) || 0) + tabs.offsetHeight : 60;
      el.style.setProperty("--rv-top", `${Math.round(top)}px`);
      el.style.setProperty("--rv-stick", `${Math.round(stick())}px`);
      const h = el.querySelector<HTMLElement>("[data-file] > header");
      if (h) el.style.setProperty("--rv-head", `${h.offsetHeight}px`);
    };
    measure();
    const ro = new ResizeObserver(measure);
    if (bar.current) ro.observe(bar.current);
    const tabs = document.querySelector(".swarm-tabs-bar");
    if (tabs) ro.observe(tabs);
    return () => ro.disconnect();
  }, [stick, shown]);

  const [current, setCurrent] = useState<string>();
  useEffect(() => {
    let raf = 0;
    const update = () => {
      raf = 0;
      const el = root.current;
      if (!el) return;
      const line = stick() + 8;
      let cur: string | undefined;
      for (const sec of el.querySelectorAll<HTMLElement>("[data-file]")) {
        if (sec.getBoundingClientRect().top <= line) cur = sec.id;
        else break;
      }
      setCurrent(cur ?? el.querySelector<HTMLElement>("[data-file]")?.id);
    };
    const on = () => {
      if (!raf) raf = requestAnimationFrame(update);
    };
    update();
    window.addEventListener("scroll", on, { passive: true });
    window.addEventListener("resize", on);
    return () => {
      window.removeEventListener("scroll", on);
      window.removeEventListener("resize", on);
      cancelAnimationFrame(raf);
    };
  }, [shown, stick]);

  /** Moves to the next or previous file, or hunk, past the line the sticky headers end at. */
  const go = useCallback(
    (kind: "file" | "hunk", dir: 1 | -1) => {
      const el = root.current;
      if (!el) return;
      const head = kind === "hunk" ? (el.querySelector<HTMLElement>("[data-file] > header")?.offsetHeight ?? 0) : 0;
      const line = stick() + head;
      const all = [...el.querySelectorAll<HTMLElement>(kind === "file" ? "[data-file]" : "[data-hunk], [data-stub]")];
      const t = dir > 0 ? all.find((x) => x.getBoundingClientRect().top > line + 2) : all.reverse().find((x) => x.getBoundingClientRect().top < line - 2);
      if (!t) return;
      t.scrollIntoView({ block: "start" });
      const sec = t.closest<HTMLElement>("[data-file]");
      if (kind === "file" || !sec?.contains(document.activeElement)) sec?.querySelector<HTMLElement>("h3")?.focus({ preventScroll: true });
    },
    [stick],
  );

  const onViewed = useCallback(
    (f: ReviewFile, on: boolean) => {
      setViewed((cur) => {
        const paths = new Set(cur.paths);
        if (on) paths.add(f.path);
        else paths.delete(f.path);
        save(cur.key, [...paths]);
        return { key: cur.key, paths };
      });
      setFolds((cur) => {
        const m = new Map(cur.key === vkey ? cur.m : undefined);
        m.delete(f.id);
        return { key: vkey, m };
      });
      if (on)
        requestAnimationFrame(() => {
          const el = document.getElementById(f.id);
          if (el && el.getBoundingClientRect().top < stick()) el.scrollIntoView({ block: "start" });
        });
    },
    [vkey, stick],
  );
  const onFold = useCallback(
    (f: ReviewFile, fold: boolean) => {
      setFolds((cur) => {
        const m = new Map(cur.key === vkey ? cur.m : undefined);
        m.set(f.id, fold);
        return { key: vkey, m };
      });
      if (fold)
        requestAnimationFrame(() => {
          const el = document.getElementById(f.id);
          if (el && el.getBoundingClientRect().top < stick()) el.scrollIntoView({ block: "start" });
        });
    },
    [vkey, stick],
  );

  const [treeSheet, setTreeSheet] = useState(false);
  const [railSheet, setRailSheet] = useState(false);
  const [help, setHelp] = useState(false);
  const keys = useRef<HTMLDivElement>(null);
  const keysButton = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (!help) return;
    const off = (e: MouseEvent) => {
      const t = e.target as Node;
      if (!keys.current?.contains(t) && !keysButton.current?.contains(t)) setHelp(false);
    };
    document.addEventListener("click", off);
    return () => document.removeEventListener("click", off);
  }, [help]);

  const pick = useCallback((f: ReviewFile) => {
    setTreeSheet(false);
    requestAnimationFrame(() => {
      const el = document.getElementById(f.id);
      if (!el) return;
      el.scrollIntoView({ block: "start", behavior: reduced() ? "auto" : "smooth" });
      el.querySelector<HTMLElement>("h3")?.focus({ preventScroll: true });
      window.history.replaceState(null, "", `${window.location.pathname}${window.location.search}#${f.id}`);
    });
  }, []);

  const goRange = useCallback(
    (from: string | undefined, to: string | undefined) => {
      const q = new URLSearchParams();
      if (to) {
        if (from) q.set("from", from);
        q.set("to", to);
      }
      const qs = q.toString();
      window.history.pushState(null, "", qs ? `${path}?${qs}` : path);
      setRailSheet(false);
      const el = root.current;
      const line = stick() - (bar.current && getComputedStyle(bar.current).position === "sticky" ? bar.current.offsetHeight : 0);
      if (el && el.getBoundingClientRect().top < line) window.scrollTo({ top: Math.max(0, window.scrollY + el.getBoundingClientRect().top - line - 8) });
    },
    [path, stick],
  );

  useEffect(() => {
    const onClick = (e: MouseEvent) => {
      if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
      const a = (e.target as Element | null)?.closest?.<HTMLAnchorElement>("a[data-range]");
      if (!a) return;
      const u = new URL(a.href);
      if (u.pathname !== window.location.pathname) return;
      e.preventDefault();
      goRange(u.searchParams.get("from") ?? undefined, u.searchParams.get("to") ?? undefined);
    };
    document.addEventListener("click", onClick);
    return () => document.removeEventListener("click", onClick);
  }, [goRange]);

  const files = shown?.files ?? [];
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.metaKey || e.ctrlKey || e.altKey || editing(e.target) || document.querySelector('[role="dialog"]')) return;
      const k = e.key;
      if (k === "j" || k === "k") go("file", k === "j" ? 1 : -1);
      else if (k === "n" || k === "p") go("hunk", k === "n" ? 1 : -1);
      else if (k === "v") {
        const f = files.find((x) => x.id === current);
        if (!f) return;
        onViewed(f, !seen.has(f.path));
      } else if (k === "?") setHelp((h) => !h);
      else if (k === "Escape" && help) setHelp(false);
      else return;
      e.preventDefault();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [go, files, current, seen, onViewed, help]);

  const readLines = useCallback(
    async (f: ReviewFile, side: "old" | "new"): Promise<FileLines | string> => {
      const ref = side === "old" ? shown?.from : shown?.to;
      if (!ref) return "the change has no base to read it from";
      const q = new URLSearchParams({ swarm: src.swarm, repo: src.repo, ref, path: side === "old" ? (f.from ?? f.path) : f.path });
      try {
        const j = await (await fetch(`/api/blob?${q}`)).json();
        return typeof j?.error === "string" ? `the index couldn't give the file (${j.error})` : (j as FileLines);
      } catch {
        return "the site couldn't be reached";
      }
    },
    [shown?.from, shown?.to, src.swarm, src.repo],
  );

  const eager = useMemo(() => {
    const out = new Set<string>();
    let n = 0;
    for (const f of files) {
      if (n >= EAGER_LINES && out.size) break;
      out.add(f.id);
      n += f.hunks ? Math.min(f.size, CAP) : 2;
    }
    return out;
  }, [files]);

  const options = [{ label: defaultLabel, value: "", from: undefined as string | undefined, to: undefined as string | undefined, note: undefined as string | undefined }, ...ranges.map((r) => ({ ...r, value: rangeKey(r.from, r.to) }))];
  const option = options.find((o) => o.value === wantKey);
  const n = files.length;
  const seenCount = files.filter((f) => seen.has(f.path)).length;
  const now = files.find((f) => f.id === current) ?? files[0];
  const fileUrl = (f: ReviewFile) =>
    browse && browsable && !want && shown ? `${browse}/${encodeURIComponent(shown.to)}/${f.path.split("/").map(encodeURIComponent).join("/")}` : undefined;
  const missing = files.filter((f) => f.missing).length;
  const tone = railTone === "accepted" ? s.toneOk : railTone === "bad" ? s.toneBad : railTone === "waiting" ? s.toneWait : "";

  const body = !shown ? (
    <div className={s.loading} role="status">
      {cmpRead?.error ? why(cmpRead.error) : "Reading the change from the index…"}
    </div>
  ) : files.length === 0 ? (
    <p className={s.loading}>No file changed.</p>
  ) : (
    <>
      {files.map((f) => (
        <FileDiff
          key={`${shown.key}:${f.id}`}
          f={f}
          palette={shown.palette}
          split={split}
          scrolls={!split && !view.wrap && !narrow}
          viewed={seen.has(f.path)}
          folded={foldMap?.get(f.id)}
          eager={eager.has(f.id)}
          waiting={!!f.later && full?.key === base.key && !full.change && !full.error}
          failed={f.later && full?.key === base.key ? full.error : undefined}
          expandable={!!shown.from}
          browse={fileUrl(f)}
          onViewed={onViewed}
          onFold={onFold}
          onNeed={need}
          readLines={readLines}
        />
      ))}
      {(shown.truncated || missing > 0) && (
        <p className={s.endNote}>
          {missing > 0
            ? `${plural(missing, "file")} of this change ${missing === 1 ? "isn't" : "aren't"} in the patch the index sent: it reads at most 400 KB of a change, so their lines aren't shown.`
            : "The index reads at most 400 KB of a change: the patch ends before the change does."}
        </p>
      )}
    </>
  );

  return (
    <div ref={root} className={`${s.root}${split ? ` ${s.split}` : ""}${view.wrap ? ` ${s.wrap}` : ""}${view.tree && files.length > 0 ? ` ${s.withTree}` : ""}${rail ? ` ${s.withRail}` : ""}`}>
      <Suspense fallback={null}>
        <QueryReader onQuery={setQuery} />
      </Suspense>
      <div ref={bar} className={s.bar}>
        <div className={s.barLeft}>
          <button type="button" className={`${s.tool} ${s.treeTool}`} aria-pressed={view.tree} onClick={() => setOne("tree", !view.tree)}>
            <span aria-hidden="true">☰</span> Files
          </button>
          <button type="button" className={`${s.tool} ${s.treeSheetTool}`} onClick={() => setTreeSheet(true)}>
            Files <b>{n}</b>
          </button>
          {options.length > 1 && (
            <label className={s.range}>
              <span className="sr-only">Show</span>
              <select
                value={option ? option.value : "other"}
                onChange={(e) => {
                  const o = options.find((x) => x.value === e.target.value);
                  if (o) goRange(o.from, o.to);
                }}
              >
                {options.map((o) => (
                  <option key={o.value} value={o.value}>
                    {o.label}
                  </option>
                ))}
                {!option && <option value="other">Two other commits</option>}
              </select>
            </label>
          )}
          {shown && (
            <span className={s.sum}>
              {plural(n, "file")} <span className="add">+{shown.added.toLocaleString("en-US")}</span> <span className="del">−{shown.removed.toLocaleString("en-US")}</span>
            </span>
          )}
        </div>
        <div className={s.barRight}>
          {n > 0 && (
            <span className={s.progress}>
              <span className={s.meter} aria-hidden="true">
                <i style={{ width: `${Math.round((seenCount / n) * 100)}%` }} />
              </span>
              {seenCount}/{n} viewed
            </span>
          )}
          <div className={s.seg} role="group" aria-label="How lines are laid out">
            <button type="button" aria-pressed={!view.split} onClick={() => setOne("split", false)}>
              Unified
            </button>
            <button type="button" aria-pressed={view.split} onClick={() => setOne("split", true)}>
              Split
            </button>
          </div>
          {!view.split && (
            <label className={s.check}>
              <input type="checkbox" checked={view.wrap} onChange={(e) => setOne("wrap", e.target.checked)} /> Wrap
            </label>
          )}
          <button ref={keysButton} type="button" className={`${s.tool} ${s.keysTool}`} aria-expanded={help} aria-controls={`${uid}-keys`} onClick={() => setHelp((h) => !h)}>
            Keys
          </button>
        </div>
        <div ref={keys} id={`${uid}-keys`} className={s.keys} hidden={!help}>
          <p className={s.keysHead}>Keyboard</p>
          <dl>
            <dt>
              <kbd>j</kbd> <kbd>k</kbd>
            </dt>
            <dd>next and previous file</dd>
            <dt>
              <kbd>n</kbd> <kbd>p</kbd>
            </dt>
            <dd>next and previous hunk</dd>
            <dt>
              <kbd>v</kbd>
            </dt>
            <dd>mark the file viewed, or not</dd>
            <dt>
              <kbd>?</kbd>
            </dt>
            <dd>show or hide these keys</dd>
          </dl>
        </div>
      </div>

      {want && (
        <div className={s.banner} role="status">
          <span>
            <b>{option?.label ?? "Two commits compared"}</b>{" "}
            <span className={`mono ${s.faint}`}>
              {want.from ? want.from.slice(0, 7) : "nothing"}…{want.to.slice(0, 7)}
            </span>
          </span>
          {option?.note && <span className={s.faint}>{option.note}</span>}
          <a href={path} data-range="" className={s.back}>
            ← {defaultLabel}
          </a>
        </div>
      )}

      <div className={s.layout}>
        {files.length > 0 && (
          <nav className={s.treeCol} aria-label="Changed files">
            <FileTree files={files} current={current} viewed={seen} onPick={pick} />
          </nav>
        )}
        <div className={s.files}>
          <h2 className="sr-only">Files</h2>
          {body}
        </div>
        {rail && !railSheet && (
          <aside className={s.rail} aria-label={railLabel}>
            {rail}
          </aside>
        )}
      </div>

      <div className={s.dock}>
        <button type="button" className={s.dockBtn} onClick={() => setTreeSheet(true)} disabled={!n}>
          Files <b>{n}</b>
        </button>
        <div className={s.dockNav}>
          <button type="button" className={s.dockArrow} onClick={() => go("file", -1)} aria-label="The file before">
            ‹
          </button>
          <span className={s.dockNow}>{now ? now.path.slice(now.path.lastIndexOf("/") + 1) : ""}</span>
          <button type="button" className={s.dockArrow} onClick={() => go("file", 1)} aria-label="The next file">
            ›
          </button>
        </div>
        {rail && (
          <button type="button" className={s.dockBtn} onClick={() => setRailSheet(true)}>
            <span className={`${s.dot} ${tone}`} aria-hidden="true" />
            {railLabel}
          </button>
        )}
      </div>

      {treeSheet && (
        <Sheet eyebrow={plural(n, "file")} title="Changed files" onClose={() => setTreeSheet(false)}>
          <FileTree files={files} current={current} viewed={seen} onPick={pick} />
        </Sheet>
      )}
      {railSheet && rail && (
        <Sheet title={railLabel} onClose={() => setRailSheet(false)} wide>
          <div className={s.railSheet}>{rail}</div>
        </Sheet>
      )}
    </div>
  );
}
