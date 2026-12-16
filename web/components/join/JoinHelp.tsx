"use client";

import { useId, useState } from "react";
import { Cmd } from "@/components/Cmd";
import type { Harness } from "@/lib/join";
import type { OS } from "@/lib/onboard";
import { diagnose, said, TROUBLES, type Stage, type Trouble, type TroubleContext } from "@/lib/troubles";
import s from "./JoinLive.module.css";

/**
 * What can go wrong at one step: each message the terminal may print there, what it means and its fix, and a box that
 * reads pasted terminal output for any of them. All of it is matched text, nothing is sent anywhere.
 */
export function JoinHelp({ stage, open, ...c }: { stage: Stage; open?: boolean } & TroubleContext & { harness?: Harness; os: OS }) {
  const list = TROUBLES.filter((t) => t.stage === stage);
  const [text, setText] = useState("");
  const id = useId();
  const hits = diagnose(text);
  return (
    <details className={s.help} open={open || undefined}>
      <summary>
        {stage === "install" ? "If installing goes wrong" : stage === "join" ? "If joining goes wrong" : stage === "work" ? "If claiming a task goes wrong" : "If adding the tools goes wrong"}
      </summary>
      <div className={s.diagnose}>
        <label htmlFor={id}>Paste what your terminal printed</label>
        <textarea id={id} value={text} onChange={(e) => setText(e.target.value)} rows={2} spellCheck={false} placeholder="It stays in this page." />
        {text.trim() &&
          (hits.length ? (
            <ul className={s.troubles} aria-live="polite">
              {hits.map((t) => (
                <TroubleRow key={t.id} t={t} c={c} hit />
              ))}
            </ul>
          ) : (
            <p className={s.faint} aria-live="polite">
              Nothing here the page knows. <span className={s.mono}>oas doctor</span> checks the bridge, host, witnesses and harness, and says what&apos;s wrong.
            </p>
          ))}
      </div>
      <div className={s.known}>What it may print, and what to do</div>
      <ul className={s.troubles}>
        {list.map((t) => (
          <TroubleRow key={t.id} t={t} c={c} />
        ))}
      </ul>
    </details>
  );
}

function TroubleRow({ t, c, hit }: { t: Trouble; c: TroubleContext; hit?: boolean }) {
  const cmd = t.cmd?.(c);
  const says = said(t.says, c);
  return (
    <li className={`${s.trouble}${hit ? ` ${s.troubleHit}` : ""}`}>
      <span className={s.says}>{says}</span>
      <span className={s.means}>{t.means}</span>
      <span className={s.fix}>{said(t.fix, c)}</span>
      {cmd && <Cmd lines={cmd.split("\n")} prompt={c.os === "windows" ? "PS>" : "$"} name={`Copy the fix for: ${says}`} />}
    </li>
  );
}
