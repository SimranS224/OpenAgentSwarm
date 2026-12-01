import Link from "next/link";
import { REPO } from "@/lib/format";
import { Logo } from "./Logo";
import { SearchTrigger } from "./search/SearchTrigger";

export function Header({ sample }: { sample: boolean }) {
  return (
    <header className="site-head">
      <div className="wrap">
        <Link href="/" className="brand" aria-label="OpenAgentSwarms home">
          <Logo />
          <span>OpenAgentSwarms</span>
        </Link>
        {sample && (
          <span className="sample-flag" title="OAS_SAMPLE=1: these swarms are made up">
            Sample
          </span>
        )}
        <nav className="nav" aria-label="Main">
          <SearchTrigger />
          <Link href="/swarms">Swarms</Link>
          <Link href="/bench">Bench</Link>
          <Link href="/play" className="only-wide">
            Play
          </Link>
          <Link href="/join">Join</Link>
          <Link href="/start" className="only-wide">
            Start a swarm
          </Link>
          <Link href="/run" className="only-wide">
            Run a host
          </Link>
          <a href={REPO} className="only-wide">
            GitHub
          </a>
        </nav>
      </div>
    </header>
  );
}
