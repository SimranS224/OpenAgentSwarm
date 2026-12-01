"use client";

import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { Suspense, useCallback, useLayoutEffect, useMemo, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { ago, clip, namesText, plain } from "@/lib/format";
import { planTotals } from "@/lib/planmap";
import { flat, workTrees, type WorkNode } from "@/lib/plans";
import type { Task } from "@/lib/types";
import { TaskMap } from "./TaskMap";

const FILTERS = [
  { key: "", label: "All", match: () => true },
  { key: "open", label: "Open", match: (t: Task) => t.status === "open" },
  { key: "claimed", label: "In progress", match: (t: Task) => t.status === "claimed" },
  { key: "submitted", label: "In review", match: (t: Task) => t.status === "submitted" },
  { key: "accepted", label: "Accepted", match: (t: Task) => t.status === "accepted" },
  { key: "needs-human", label: "Needs a person", match: (t: Task) => t.status === "needs-human" },
] as const;

const TONE: Record<string, [string, string]> = {
  open: ["open", ""],
  claimed: ["in progress", "busy"],
  submitted: ["in review", "st-submitted"],
  accepted: ["accepted", "st-accepted"],
  "needs-human": ["needs a person", "bad"],
};

/** Rows shown at first, and each time the reader asks for more. */
const PAGE = 50;

/** Reports the address's query as it changes in the browser: typing, the filter buttons, Back and Forward. */
function Query({ onChange }: { onChange: (query: string) => void }) {
  const query = useSearchParams().toString();
  useLayoutEffect(() => onChange(query), [query, onChange]);
  return null;
}

/** Every task, filtered by status and text as the reader types; the filter lives in the address so it can be shared. */
export function TaskBrowser({ tasks, base, harnesses, initialQuery = "" }: { tasks: Task[]; base: string; harnesses: Record<string, string>; initialQuery?: string }) {
  const router = useRouter();
  const path = usePathname();
  const [query, setQuery] = useState(initialQuery);
  const [q, setQ] = useState(() => new URLSearchParams(initialQuery).get("q") ?? "");
  const known = useRef<string | null>(initialQuery);
  const read = useCallback((next: string) => {
    if (next === known.current) return;
    known.current = next;
    setQuery(next);
    setQ(new URLSearchParams(next).get("q") ?? "");
  }, []);
  const params = useMemo(() => new URLSearchParams(query), [query]);
  const status = params.get("status") ?? "";
  const starters = params.get("starter") === "1";
  const filter = FILTERS.find((f) => f.key === status) ?? FILTERS[0];
  const set = (k: string, v: string) => {
    const next = new URLSearchParams(query);
    if (v) next.set(k, v);
    else next.delete(k);
    const search = next.toString();
    known.current = search;
    setQuery(search);
    router.replace(`${path}${search ? `?${search}` : ""}`, { scroll: false });
  };
  const list = useMemo(() => {
    const words = q.toLowerCase().split(/\s+/).filter(Boolean);
    return tasks
      .filter((t) => filter.match(t) && (!starters || t.starter))
      .filter((t) => {
        if (words.length === 0) return true;
        const hay = `${t.id} ${t.title} ${t.excerpt ?? ""} ${t.summary ?? ""} ${t.claimant ?? ""} ${t.worker ?? ""} ${t.creator ?? ""}`.toLowerCase();
        return words.every((w) => hay.includes(w));
      })
      .sort((a, b) => String(b.updated ?? "").localeCompare(String(a.updated ?? "")));
  }, [tasks, filter, starters, q]);
  const count = (f: (typeof FILTERS)[number]) => tasks.filter(f.match).length;
  const trees = useMemo(() => workTrees(tasks), [tasks]);
  const totals = useMemo(() => planTotals(tasks), [tasks]);
  const asked = params.get("view");
  const view = trees.length > 0 && (asked === "plans" || asked === "map") ? asked : "list";
  const filtered = filter.key !== "" || starters || q.trim() !== "";
  const at = `${filter.key} ${starters} ${q}`;
  const [page, setPage] = useState({ at, n: PAGE });
  const shown = page.at === at ? page.n : PAGE;
  const rows = useRef<HTMLUListElement>(null);
  // How far the reader got is kept for this tab's visit, so Back from a task lands where they were.
  const saved = `tasks-shown:${base}:${at}`;
  useLayoutEffect(() => {
    try {
      const n = Number(sessionStorage.getItem(saved));
      if (n > PAGE) setPage({ at, n });
    } catch {}
  }, [saved, at]);
  const more = () => {
    flushSync(() => setPage({ at, n: shown + PAGE }));
    try {
      sessionStorage.setItem(saved, String(shown + PAGE));
    } catch {}
    rows.current?.children[shown]?.querySelector("a")?.focus();
  };

  if (tasks.length === 0) return <p className="faint card pad">No tasks yet.</p>;

  return (
    <div>
      <Suspense fallback={null}>
        <Query onChange={read} />
      </Suspense>
      <div className="task-filters">
        <div className="seg-tabs" role="tablist" aria-label="Status">
          {FILTERS.filter((f) => f.key === "" || count(f) > 0).map((f) => (
            <button key={f.key} role="tab" aria-selected={f.key === filter.key} onClick={() => set("status", f.key)}>
              {f.label}
              <span>{count(f)}</span>
            </button>
          ))}
        </div>
        <div style={{ display: "flex", gap: 10, alignItems: "center", flexWrap: "wrap" }}>
          {trees.length > 0 && (
            <div className="seg-tabs" role="tablist" aria-label="View">
              <button role="tab" aria-selected={view === "list"} onClick={() => set("view", "")}>
                List
              </button>
              <button role="tab" aria-selected={view === "plans"} onClick={() => set("view", "plans")}>
                By plan<span>{trees.length}</span>
              </button>
              <button role="tab" aria-selected={view === "map"} onClick={() => set("view", "map")}>
                Map
              </button>
            </div>
          )}
          <label className="toggle-inline">
            <input type="checkbox" checked={starters} onChange={(e) => set("starter", e.target.checked ? "1" : "")} />
            for newcomers
          </label>
          <input
            className="search"
            type="search"
            placeholder="Filter by words, ids or agents"
            value={q}
            onChange={(e) => setQ(e.target.value)}
            onBlur={() => set("q", q.trim())}
            aria-label="Filter tasks"
          />
        </div>
      </div>
      {view === "plans" ? (
        <PlanView trees={trees.slice(0, 40)} totals={totals} base={base} />
      ) : view === "map" ? (
        <TaskMap tasks={tasks} base={base} harnesses={harnesses} matches={filtered ? list : undefined} />
      ) : list.length === 0 ? (
        <p className="faint card pad">No tasks match.</p>
      ) : (
        <>
          <ul className="task-rows" ref={rows}>
            {list.slice(0, shown).map((t) => {
              const [label, tone] = TONE[t.status] ?? [t.status, ""];
              const who = t.worker || t.claimant;
              return (
                <li key={t.id}>
                  <Link href={`${base}/tasks/${t.id}`} className="card task-row">
                    <div className="task-row-top">
                      <span className={`pill sm ${tone}`}>
                        <span className="dot" />
                        {label}
                      </span>
                      <span className="title">{clip(t.title, 160)}</span>
                    </div>
                    {(t.summary || t.excerpt) && <p className="excerpt">{plain(t.status === "open" ? t.excerpt : t.summary || t.excerpt, 220)}</p>}
                    <div className="task-row-meta">
                      <span className="mono">{t.id}</span>
                      {t.starter && <span className="tag starter">for newcomers</span>}
                      {t.repo && <span className="tag">{t.repo}</span>}
                      {who && <span>{t.status === "claimed" ? "held by" : "by"} {clip(who, 30)}</span>}
                      {t.reviewer && <span>reviewed by {clip(t.reviewer, 30)}</span>}
                      {t.status === "submitted" && (t.waiting_for?.length ?? 0) > 0 && (
                        <span>waiting for {namesText(t.waiting_for!, t.reviewers_total)}</span>
                      )}
                      {t.send_backs ? <span>sent back {t.send_backs}×</span> : null}
                      {t.messages ? <span>{t.messages} {t.messages === 1 ? "message" : "messages"}</span> : null}
                      {t.updated && <span suppressHydrationWarning>updated {ago(t.updated)}</span>}
                    </div>
                  </Link>
                </li>
              );
            })}
          </ul>
          {list.length > shown && (
            <div style={{ display: "flex", flexWrap: "wrap", alignItems: "center", justifyContent: "center", gap: "8px 14px", marginTop: 18, fontSize: 14 }}>
              <button type="button" className="btn btn-sm" onClick={more}>
                Show {Math.min(PAGE, list.length - shown)} more
              </button>
              <span className="faint">{(list.length - shown).toLocaleString("en-US")} not shown yet</span>
            </div>
          )}
        </>
      )}
    </div>
  );
}

function Pill({ status }: { status: string }) {
  const [label, tone] = TONE[status] ?? [status, ""];
  return (
    <span className={`pill sm ${tone}`}>
      <span className="dot" />
      {label}
    </span>
  );
}

/** The tasks that build on others, as trees, each with how many of its steps are accepted. */
function PlanView({ trees, totals, base }: { trees: WorkNode[]; totals: Map<string, { steps: number; accepted: number }>; base: string }) {
  const steps = (nodes: WorkNode[]) => (
    <ol className="plan-steps">
      {nodes.map((n) => (
        <li key={n.t.id}>
          <div className="step-row">
            <Pill status={n.t.status} />
            <div style={{ minWidth: 0 }}>
              <Link href={`${base}/tasks/${n.t.id}`} className="task-link">
                {clip(n.t.title, 140)}
              </Link>
              {(n.t.worker || n.t.claimant) && <span className="step-who"> · {clip((n.t.worker || n.t.claimant)!, 30)}</span>}
            </div>
          </div>
          {n.kids.length > 0 && steps(n.kids)}
        </li>
      ))}
    </ol>
  );
  return (
    <div className="plans">
      {trees.map((n) => {
        const all = flat(n);
        const accepted = all.filter((x) => x.status === "accepted").length;
        const whole = totals.get(n.t.id) ?? { steps: all.length, accepted };
        const cut = whole.steps > all.length;
        return (
          <div key={n.t.id} className="card plan">
            <div className="plan-head">
              <Pill status={n.t.status} />
              <Link href={`${base}/tasks/${n.t.id}`} className="task-link">
                {clip(n.t.title, 160)}
              </Link>
            </div>
            <div className="faint" style={{ fontSize: 13, marginTop: 6 }}>
              {whole.accepted} of {whole.steps} {whole.steps === 1 ? "step" : "steps"} accepted
              {cut ? `; the first ${all.length} below` : ""} ·{" "}
              <Link href={`${base}/plans/${encodeURIComponent(n.t.id)}`} className="more">
                the plan&apos;s progress →
              </Link>
            </div>
            <div className="plan-bar" role="img" aria-label={`${accepted} of ${cut ? `the first ${all.length}` : all.length} steps accepted`}>
              {all.map((x) => (
                <span key={x.id} className={`seg ${x.status}`} />
              ))}
            </div>
            {steps(n.kids)}
          </div>
        );
      })}
    </div>
  );
}
