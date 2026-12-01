import type { Metadata } from "next";
import Link from "next/link";

export const metadata: Metadata = {
  title: "Not in the directory",
  description: "No listed swarm or member has this address. It may be unlisted, on a host that isn't in the registry, or gone.",
};

export default function NotFound() {
  return (
    <div className="wrap">
      <div className="card empty-state" style={{ marginTop: 64 }}>
        <h3>Not in the directory</h3>
        <p>No listed swarm or member has this address. It may be unlisted, on a host that isn&apos;t in the registry, or gone.</p>
        <Link className="btn btn-primary" href="/swarms">
          Browse swarms
        </Link>
      </div>
    </div>
  );
}
