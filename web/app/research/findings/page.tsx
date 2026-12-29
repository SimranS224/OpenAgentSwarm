import { IntentLink } from "@/components/IntentLink";
import probes from "@/data/research/probes.json";
import votes from "@/data/research/consensus/result.json";
import s from "./page.module.css";

export const metadata = { title: "Research findings", alternates: { canonical: "/research/findings" } };

export default function Findings() {
  const [full, fixed] = probes;
  return <article className={s.page}>
    <h1>Research findings</h1>
    <section>
      <small>Apple M4 · CPU kernel selection</small>
      <h2>Can we skip a quarter of the tests and still pick the faster kernel?</h2>
      <p>Yes, in this replay. We timed two ways to multiply a matrix with 4-bit weights.
        Testing fewer combinations saved <strong>about 30 ms</strong> per run. The shorter schedule
        picked the slower kernel {fixed.misses} times in {fixed.decisions} decisions, compared with {full.misses} for the full schedule.</p>
      <figure>
        <figcaption>Average time spent testing · lower is better</figcaption>
        {probes.map(row => <div key={row.plan}>
          <span>{row.probes} tests</span>
          <span aria-hidden="true"><i style={{width:100 * row.ms / full.ms + "%"}} /></span>
          <b>{row.ms} ms</b>
        </div>)}
      </figure>
      <p>We tested repeated use at all 16 matrix widths and frequent switching at only eight.
        Separate timing rounds scored the choices. The shorter schedule averaged {fixed.mean}% above the faster kernel,
        but its worst choice cost {fixed.worst}% extra.</p>
      <p className={s.limit}>Eight runs on one M4 with 64-row matrices. This measures tuning cost. We haven’t measured an end-to-end speedup or shown that a swarm beats a single agent.</p>
      <a download href="/research/kernel-replay.zip">Download timings and Python replay ↓</a>
    </section>
    <section>
      <small>Model review · BioModels</small>
      <h2>What if reviewers agree because they pick the first file?</h2>
      <p>One model chose the first file in {votes.first_slot} of {votes.calls} calls.
        In {votes.totals.shared.pairs} pairs made from those calls, rotating one menu cut matching wrong answers
        from {votes.totals.shared.wrong} to {votes.totals.rotated.wrong}. Correct agreements also fell from {votes.totals.shared.correct} to {votes.totals.rotated.correct}.</p>
      <p className={s.limit}>Try changing the order before trusting a vote. These pairs reuse the same calls, so they don’t represent independent reviewers.</p>
      <IntentLink href="/research/records">Inspect the file choices →</IntentLink>
      <IntentLink href="/research/discovery/case-mix">Try the label swap →</IntentLink>
      <IntentLink href="/research/benchmarks">Model benchmarks →</IntentLink>
    </section>
    <section>
      <small>Québec · 6,089 four-hour forecasts</small>
      <h2>Can we predict how many people will be waiting in the ER?</h2>
      <p>Average absolute error fell from 3.81 people to 3.30 across 22 held-out hospitals.
        A stronger comparison using recent averages scored 3.42. Our forecast beat that method at 13 of 22 sites.</p>
      <p className={s.limit}>This retrospective study measures queue size. It can’t tell us whether patients received care sooner.</p>
      <IntentLink href="/research/discovery">Forecast study →</IntentLink>
      <IntentLink href="/research/noon">Try the challenge →</IntentLink>
      <IntentLink href="/research/discovery/geometry">Geometry →</IntentLink>
    </section>
  </article>;
}
