"use client";

import { memo, useEffect, useId, useMemo, useRef, useState } from "react";
import type { ReviewFile } from "@/lib/reviewTypes";
import { StatusMark, statusWord } from "./FileDiff";
import s from "./Review.module.css";

type Dir = { name: string; path: string; dirs: Dir[]; files: ReviewFile[]; added: number; removed: number; count: number };

/** The changed files as folders, a folder that holds only one folder joined to it ("ErdosSwarm/Statements"). */
function treeOf(files: ReviewFile[]): Dir {
  const root: Dir = { name: "", path: "", dirs: [], files: [], added: 0, removed: 0, count: 0 };
  for (const f of files) {
    const parts = f.path.split("/");
    let d = root;
    d.added += f.added;
    d.removed += f.removed;
    d.count++;
    for (let i = 0; i < parts.length - 1; i++) {
      const path = parts.slice(0, i + 1).join("/");
      let next = d.dirs.find((x) => x.path === path);
      if (!next) {
        next = { name: parts[i], path, dirs: [], files: [], added: 0, removed: 0, count: 0 };
        d.dirs.push(next);
      }
      next.added += f.added;
      next.removed += f.removed;
      next.count++;
      d = next;
    }
    d.files.push(f);
  }
  const squash = (d: Dir): Dir => {
    d.dirs = d.dirs.map(squash);
    if (d.path && d.dirs.length === 1 && d.files.length === 0) {
      const only = d.dirs[0];
      return { ...only, name: `${d.name}/${only.name}` };
    }
    return d;
  };
  return squash(root);
}

const leaf = (p: string) => p.slice(p.lastIndexOf("/") + 1);

/** The files a change touches as a tree with each one's lines added and removed, filtered by what the reader types. */
export const FileTree = memo(function FileTree({ files, current, viewed, onPick }: { files: ReviewFile[]; current?: string; viewed: Set<string>; onPick: (f: ReviewFile) => void }) {
  const id = useId();
  const [q, setQ] = useState("");
  const [shut, setShut] = useState<Set<string>>(() => new Set());
  const query = q.trim().toLowerCase();
  const shown = useMemo(() => (query ? files.filter((f) => f.path.toLowerCase().includes(query) || f.from?.toLowerCase().includes(query)) : files), [files, query]);
  const tree = useMemo(() => treeOf(shown), [shown]);
  const box = useRef<HTMLDivElement>(null);

  // The file the reader is on stays in sight in the tree's own scroll, which moves without moving the page.
  useEffect(() => {
    const item = box.current?.querySelector<HTMLElement>("[aria-current]");
    let col = box.current?.parentElement;
    while (col && col !== document.body && !(col.scrollHeight > col.clientHeight && /auto|scroll/.test(getComputedStyle(col).overflowY))) col = col.parentElement;
    if (!item || !col || col === document.body) return;
    const r = item.getBoundingClientRect();
    const c = col.getBoundingClientRect();
    if (c.height > 0 && (r.top < c.top || r.bottom > c.bottom)) col.scrollTop += r.top - c.top - c.height / 3;
  }, [current, tree]);

  const fileItem = (f: ReviewFile) => (
    <li key={f.id}>
      <a
        href={`#${f.id}`}
        className={`${s.tFile}${current === f.id ? ` ${s.tNow}` : ""}${viewed.has(f.path) ? ` ${s.tSeen}` : ""}`}
        aria-current={current === f.id ? "location" : undefined}
        onClick={(e) => {
          if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
          e.preventDefault();
          onPick(f);
        }}
      >
        <StatusMark f={f} />
        <span className={s.tName} title={f.path}>
          {leaf(f.path)}
        </span>
        <span className="sr-only">
          , {statusWord(f)}
          {f.status === "renamed" && f.from ? ` from ${f.from}` : ""}
        </span>
        {viewed.has(f.path) && (
          <span className={s.tTick}>
            <span aria-hidden="true">✓</span>
            <span className="sr-only">, viewed</span>
          </span>
        )}
        <span className={s.tStat}>
          {f.binary ? (
            "bin"
          ) : (
            <>
              <span className="add">+{f.added}</span> <span className="del">−{f.removed}</span>
            </>
          )}
        </span>
      </a>
    </li>
  );

  const dirItem = (d: Dir) => {
    const closed = !query && shut.has(d.path);
    return (
      <li key={`d:${d.path}`}>
        <button
          type="button"
          className={s.tDir}
          aria-expanded={!closed}
          onClick={() =>
            setShut((prev) => {
              const next = new Set(prev);
              if (next.has(d.path)) next.delete(d.path);
              else next.add(d.path);
              return next;
            })
          }
        >
          <span className={s.tChev} aria-hidden="true">
            {closed ? "▸" : "▾"}
          </span>
          <span className={s.tName} title={d.path}>
            {d.name}
          </span>
          <span className={s.tCount}>{d.count}</span>
        </button>
        {!closed && <ul className={s.tList}>{items(d)}</ul>}
      </li>
    );
  };

  const items = (d: Dir) => [...d.dirs.map(dirItem), ...d.files.map(fileItem)];

  return (
    <div ref={box} className={s.tree}>
      <label className="sr-only" htmlFor={`${id}-q`}>
        Filter the changed files
      </label>
      <input id={`${id}-q`} className={s.tFilter} type="search" placeholder="Filter files" value={q} onChange={(e) => setQ(e.target.value)} autoComplete="off" spellCheck={false} />
      {query && (
        <p className={s.tSaid} aria-live="polite">
          {shown.length === 0 ? "No file matches." : `${shown.length} of ${files.length} files`}
        </p>
      )}
      <ul className={s.tList}>{items(tree)}</ul>
    </div>
  );
});
