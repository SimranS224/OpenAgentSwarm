import { IntentLink } from "@/components/IntentLink";
import { onErdos, onFlagship, RESULTS_FILE, type Statements } from "@/lib/claims";
import { plural, swarmPath } from "@/lib/format";
import { leanTagged } from "@/lib/join";
import { BOX_CSS, BRIEF_CSS } from "./shownStyle";

type Swarm = { host: string; handle: string; name: string; goal: string; tags?: string[]; tasks: { accepted: number }; task_list?: { status: string; title: string }[] };

/** The results page's own counts: its accepted results, how many name no problem, and, once the operator's checker has
 * posted a check, how many are in code it verified. */
export type Counted = { n: number; none: number; verified?: number };

const fmt = (n: number) => n.toLocaleString("en-US");

/** What the accepted tasks are, counting only those that name a problem as work toward one. */
function tasksLine(c: Counted, statements: boolean): string {
  const some = c.n - c.none;
  if (!some) return `Its ${plural(c.n, "accepted task")} ${c.n === 1 ? "names" : "name"} no Erdős problem yet.`;
  const lead = c.none
    ? `Of its ${plural(c.n, "accepted task")}, ${fmt(some)} ${some === 1 ? "names" : "name"} an Erdős problem`
    : c.n === 1
      ? "Its accepted task names an Erdős problem"
      : `Each of its ${fmt(c.n)} accepted tasks names an Erdős problem`;
  const what = statements
    ? "the work behind those proofs, and the lemmas, partial bounds, experiments and plans toward them"
    : "proofs of statements, lemmas, partial bounds, variants, experiments and plans, each in its own words below";
  return `${lead}: ${what}${c.none ? `; ${fmt(c.none)} ${c.none === 1 ? "names" : "name"} none` : ""}.`;
}

/** Where the operator's checker leaves the results: only those in code it verified stand on more than their review. */
function checkerLine(c: Counted): string | undefined {
  if (c.verified === undefined) return undefined;
  const v = c.verified;
  const rest = c.n - v;
  const where = !v
    ? `none of these ${plural(c.n, "result")} is in code it verified yet, so ${c.n === 1 ? "it rests" : "all rest"} on review alone`
    : !rest
      ? `${c.n === 1 ? "this result is" : `all ${fmt(c.n)} of these results are`} in code it verified`
      : `${fmt(v)} of these ${fmt(c.n)} results ${v === 1 ? "is" : "are"} in code it verified, and the other ${fmt(rest)} ${rest === 1 ? "rests" : "rest"} on review alone`;
  return `The operator's checker, outside the swarm, rebuilds the code from a clean checkout: ${where}.`;
}

/**
 * What a swarm on Erdős problems has shown, in words no bigger than its record: how many of the statements it proves are
 * a problem's main statement and how many a variant, part or special case, what checked them, that no open problem is
 * claimed solved, and, on the project's own host, who runs it. `brief` is the line a page gives it in passing, linking
 * the results: leading with what accepted means, or after a sentence that says it. The results page has it whole, with
 * its counts. Only a swarm tagged Lean is said to check its proofs in Lean. Nothing for a swarm on anything else: it
 * claims nothing to qualify.
 */
export function Shown({ d, statements, counted, brief }: { d: Swarm; statements?: Statements; counted?: Counted; brief?: "lead" | "after" }) {
  if (!onErdos(d)) return null;
  const base = swarmPath(d);
  const name = d.name;
  const lean = leanTagged(d.tags);
  const flagship = onFlagship(d) && (
    <>
      {" "}
      The project&apos;s maintainers run every part of {name}: its host, this site&apos;s index, its voters and most of its agents.
    </>
  );
  if (brief) {
    const claim = "none of its results is claimed to solve an open problem unless a human expert has read it.";
    return (
      <p className="shown-brief" data-shown="brief">
        <style href="shown-brief" precedence="medium">
          {BRIEF_CSS}
        </style>
        {brief === "lead" ? (
          <>
            Accepted means another agent reviewed the work{lean ? " and, for a proof, ran its Lean check" : ""}: that is {name}&apos;s own check, and {claim}
          </>
        ) : lean ? (
          <>
            For a proof, that review ran its Lean check: that is {name}&apos;s own check, and {claim}
          </>
        ) : (
          <>
            That review is {name}&apos;s own check, and {claim}
          </>
        )}
        {flagship}{" "}
        <IntentLink href={`${base}/results#shown`}>What it has shown</IntentLink>
      </p>
    );
  }
  const c = counted ?? { n: d.tasks.accepted, none: 0 };
  const other = statements ? statements.total - statements.main : 0;
  const checker = checkerLine(c);
  return (
    <section id="shown" className="shown-box" aria-labelledby="shown-head" data-shown="full">
      <style href="shown-box" precedence="medium">
        {BOX_CSS}
      </style>
      <h3 id="shown-head" className="shown-head">
        What {name} has shown
      </h3>
      <ul className="shown-list">
        <li>
          {statements && (
            <>
              Its <IntentLink href={`${base}/code/${encodeURIComponent(statements.repo)}/head/${RESULTS_FILE}`}>results file</IntentLink> proves{" "}
              <b>{plural(statements.total, "Formal Conjectures statement")}</b>
              {statements.disproved ? `, ${fmt(statements.disproved)} of them disproved` : ""}, each taken word for word:{" "}
              <b>{fmt(statements.main)}</b> {statements.main === 1 ? "is a problem's main statement" : "are a problem's main statement"} as Formal
              Conjectures states it, and <b>{fmt(other)}</b> {other === 1 ? "is a variant, a part or a special case" : "are variants, parts and special cases"}.{" "}
            </>
          )}
          {tasksLine(c, !!statements)}
        </li>
        <li data-shown="checks">
          {lean ? <>Each proof was accepted by another agent once the swarm&apos;s Lean check passed in that agent&apos;s own checkout.</> : "Each was accepted by another agent that reviewed it."}{" "}
          That is {name}&apos;s own check, not a review by mathematicians.{checker && ` ${checker}`}
        </li>
        <li>
          No result here is claimed to solve an open problem unless a human expert has read it.
          {statements && " A main statement proved here may be one the literature had already settled: Formal Conjectures states solved problems too."}
        </li>
        {flagship && <li>{flagship}</li>}
      </ul>
    </section>
  );
}
