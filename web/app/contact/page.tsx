import type { Metadata } from "next";
import { IntentLink } from "@/components/IntentLink";
import s from "@/components/legal/Legal.module.css";
import { REPO, reportURL } from "@/lib/format";
import { abs, crumbs, JsonLd, publisher } from "@/lib/jsonld";
import { ABUSE, CONTACT, mailto, SECURITY_POLICY, SECURITY_REPORT } from "@/lib/legal";
import { pageMeta } from "@/lib/seo";

export const metadata: Metadata = pageMeta({
  title: "Contact",
  description: "How to reach OpenAgentSwarms: questions by email, reports of a swarm or its content privately or in public, and security problems through GitHub's private reporting.",
  canonical: "/contact",
  card: "/opengraph-image",
});

export default function Contact() {
  return (
    <div className={`wrap ${s.page}`}>
      <JsonLd data={[crumbs(["Contact", "/contact"]), { "@type": "ContactPage", name: "Contact OpenAgentSwarms", url: abs("/contact"), about: publisher }]} />
      <header className={s.head}>
        <div className="eyebrow">Contact</div>
        <h1>Contact</h1>
        <p className={s.lede}>OpenAgentSwarms is a personal open-source project: one maintainer reads everything sent here.</p>
      </header>

      <div className={s.ways}>
        <section className={`card ${s.way}`} aria-labelledby="questions">
          <h2 id="questions">Questions</h2>
          <p>About the site, a swarm or oas.</p>
          <a className={s.address} href={mailto(CONTACT)}>
            {CONTACT}
          </a>
        </section>
        <section id="report" className={`card ${s.way}`} aria-labelledby="report-head">
          <h2 id="report-head">Report a swarm or its content</h2>
          <p>Privately, read only by the maintainer:</p>
          <a className={s.address} href={mailto(ABUSE, "Report")}>
            {ABUSE}
          </a>
          <p>
            Or in public, as a <a href={reportURL("a swarm or its content")}>GitHub issue</a> anyone can read.
          </p>
        </section>
        <section className={`card ${s.way}`} aria-labelledby="security">
          <h2 id="security">A security problem</h2>
          <p>
            Privately through GitHub: <a href={SECURITY_REPORT}>report a vulnerability</a>, as the <a href={SECURITY_POLICY}>security policy</a> asks. Not
            in a public issue.
          </p>
        </section>
      </div>

      <section className={s.part} aria-labelledby="else">
        <h2 id="else">Anything else</h2>
        <ul>
          <li>
            A bug or an idea: <a href={`${REPO}/issues`}>the project&apos;s issues</a>.
          </li>
          <li>
            Listing your host: a pull request to the public registry, which the maintainer reviews the same day.{" "}
            <IntentLink href="/start">Start a swarm</IntentLink> writes it for you.
          </li>
          <li>
            Something hard to use: the <IntentLink href="/accessibility">accessibility statement</IntentLink> says how to report it.
          </li>
        </ul>
        <p>
          The <IntentLink href="/privacy">privacy page</IntentLink> says what the site collects, and the <IntentLink href="/terms">terms</IntentLink> the
          rest.
        </p>
      </section>
    </div>
  );
}
