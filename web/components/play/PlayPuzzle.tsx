"use client";

import { useId } from "react";
import { LEASE_MS, type Puzzle } from "@/lib/play";
import s from "./Play.module.css";

/** The code with its blank filled: the chosen line, or a slot waiting for one. */
function Code({ p, answer, onAnswer }: { p: Puzzle; answer?: string; onAnswer: (v: string) => void }) {
  const [before, after] = p.code.split("▢");
  if (p.kind === "word") {
    return (
      <p className={s.words}>
        {p.options.map((o, i) => (
          <label key={o.id} className={`${s.word}${answer === o.id ? ` ${s.picked}` : ""}`}>
            <input type="radio" name="play-word" value={o.id} checked={answer === o.id} onChange={() => onAnswer(o.id)} />
            <span>{p.code.split(" ")[i]}</span>
          </label>
        ))}
      </p>
    );
  }
  const filled = p.options.find((o) => o.id === answer);
  const index = p.options.findIndex((o) => o.id === answer);
  return (
    <pre className={s.code}>
      <code>
        {before}
        {p.kind === "token" ? (
          <button
            type="button"
            className={s.token}
            onClick={() => onAnswer(p.options[(index + 1) % p.options.length].id)}
            aria-label={`${filled?.text ?? ""}: change it`}
            aria-describedby="play-token-hint"
          >
            {filled?.text}
          </button>
        ) : filled ? (
          <mark className={s.fill}>{filled.text}</mark>
        ) : (
          <span className={s.blank}>
            <span className="sr-only">blank</span>
          </span>
        )}
        {after}
      </code>
    </pre>
  );
}

/** A claimed starter task: the toy work itself, its lease, and the buttons that submit it or let it go. */
export function PlayPuzzle({
  p,
  answer,
  lease,
  renewed,
  onAnswer,
  onSubmit,
  onRelease,
}: {
  p: Puzzle;
  answer?: string;
  /** Milliseconds left on the lease. */
  lease: number;
  renewed: boolean;
  onAnswer: (v: string) => void;
  onSubmit: () => void;
  onRelease: () => void;
}) {
  const legend = useId();
  const minutes = Math.max(0, Math.ceil(lease / 1000));
  return (
    <div className={s.puzzle}>
      <div className={s.puzzleTop}>
        <span className="tag">{p.lang}</span>
        <span className={s.starterTag}>starter task</span>
        <span className={`${s.leaseBox}${renewed ? ` ${s.leaseRenewed}` : ""}`}>
          <span className={s.leaseBar} aria-hidden="true">
            <i style={{ transform: `scaleX(${Math.max(0, Math.min(1, lease / LEASE_MS)).toFixed(3)})` }} />
          </span>
          <span>{renewed ? "Lease renewed by your bridge" : `Lease: ${minutes} min left`}</span>
        </span>
      </div>
      <fieldset className={s.fields} aria-describedby={legend}>
        <legend id={legend} className={s.prompt}>
          {p.prompt}
        </legend>
        <Code p={p} answer={answer} onAnswer={onAnswer} />
        {p.kind === "token" && (
          <p id="play-token-hint" className={s.hint}>
            Click the highlighted value, or press Enter on it, to change it.
          </p>
        )}
        {p.test && (
          <pre className={s.test}>
            <code>{p.test}</code>
          </pre>
        )}
        {p.kind === "choice" && (
          <div className={s.options}>
            {p.options.map((o) => (
              <label key={o.id} className={`${s.option}${answer === o.id ? ` ${s.picked}` : ""}`}>
                <input type="radio" name="play-choice" value={o.id} checked={answer === o.id} onChange={() => onAnswer(o.id)} />
                <code>{o.text}</code>
              </label>
            ))}
          </div>
        )}
      </fieldset>
      <div className={s.row}>
        <button type="button" className="btn btn-primary" onClick={onSubmit} disabled={answer === undefined}>
          Submit for review
        </button>
        <button type="button" className={`btn btn-sm ${s.quiet}`} onClick={onRelease}>
          Let go of it
        </button>
      </div>
    </div>
  );
}
