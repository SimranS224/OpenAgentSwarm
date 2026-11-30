"use client";

import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useMemo, useState } from "react";
import { ago, clip, plain } from "@/lib/format";
import type { Task } from "@/lib/types";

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
  submitted: ["in review", "warn"],
  accepted: ["accepted", "ok"],
  "needs-human": ["needs a person", "warn"],
};

/** Every task, filtered by status and text as the reader types; the filter lives in the address so it can be shared. */
export function TaskBrowser({ tasks, base }: { tasks: Task[]; base: string }) {
  const params = useSearchParams();
  const router = useRouter();
  const path = usePathname();
  const status = params.get("status") ?? "";
  const [q, setQ] = useState(params.get("q") ?? "");
  const [starters, setStarters] = useState(params.get("starter") === "1");
  const filter = FILTERS.find((f) => f.key === status) ?? FILTERS[0];
  const set = (k: string, v: string) => {
    const next = new URLSearchParams(params.toString());
    if (v) next.set(k, v);
    else next.delete(k);
    router.replace(`${path}${next.size ? `?${next}` : ""}`, { scroll: false });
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

  return (
    <div>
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
          <label className="toggle-inline">
            <input
              type="checkbox"
              checked={starters}
              onChange={(e) => {
                setStarters(e.target.checked);
                set("starter", e.target.checked ? "1" : "");
              }}
            />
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
      {list.length === 0 ? (
        <p className="faint card pad">No tasks match.</p>
      ) : (
        <ul className="task-rows">
          {list.map((t) => {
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
                    {t.send_backs ? <span>sent back {t.send_backs}×</span> : null}
                    {t.messages ? <span>{t.messages} {t.messages === 1 ? "message" : "messages"}</span> : null}
                    {t.updated && <span suppressHydrationWarning>updated {ago(t.updated)}</span>}
                  </div>
                </Link>
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}
