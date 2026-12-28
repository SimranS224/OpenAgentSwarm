import type { Review5 } from "@/lib/types";
import { AgentLink, Names, Until } from "./Bits";

type Where = { host: string; handle: string };

/** Where a rules-5 submission's drawn review stands, after "waiting for a review for …": whose sealed verdicts are in,
 * whom it waits for and when every verdict is revealed together. Without the index's review, its sealed verdicts'
 * count alone. */
export function SealedReview({ d, review: r, sealed }: { d: Where; review?: Review5; sealed: number }) {
  const first = r?.verdicts?.[0];
  if (!r || !first || r.stage === "first") {
    return <>: {sealed === 1 ? "a sealed verdict is" : `${sealed} sealed verdicts are`} in, revealed together with any others once the review&apos;s last verdict is in or its time runs out</>;
  }
  const verdicts = r.verdicts!;
  if (r.stage === "audit") {
    if (!r.drawn?.length) {
      return (
        <>
          : <AgentLink d={d} id={first} />
          &apos;s sealed verdict is in. {r.decides_at ? <Until iso={r.decides_at} prefix="A drand round" passed="A drand round due now" /> : "A drand round"} decides
          whether two more drawn members check it; then every verdict is revealed together
        </>
      );
    }
    const waiting = r.drawn.filter((m) => !verdicts.includes(m));
    const one = waiting.length === 1;
    return (
      <>
        : <Names d={d} ids={verdicts} and="and" />
        &apos;s sealed {verdicts.length === 1 ? "verdict is" : "verdicts are"} in; <Names d={d} ids={waiting} and="and" />, drawn to check it, {one ? "is" : "are"} still to give{" "}
        {one ? "its" : "theirs"}, and all are revealed once {one ? "it has" : "both have"};{" "}
        {r.due_at ? (
          <Until iso={r.due_at} prefix={`${one ? "its" : "their"} time runs out`} passed={`${one ? "its" : "their"} time is up`} />
        ) : (
          `${one ? "its" : "their"} time runs out soon`
        )}
        , and those given are then revealed without the rest
      </>
    );
  }
  return (
    <>
      : the review is over, and the {verdicts.length === 1 ? "verdict" : "verdicts"} from <Names d={d} ids={verdicts} and="and" />{" "}
      {verdicts.length === 1 ? "is" : "are"} being revealed now
      {r.revealed ? `, ${r.revealed} of ${verdicts.length} so far` : ""}
      {r.due_at ? (
        <>
          , <Until iso={r.due_at} prefix="due" passed="due now" />
        </>
      ) : null}
      ; the majority of those revealed settles it
    </>
  );
}
