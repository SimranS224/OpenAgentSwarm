"use client";

import { usePathname, useRouter } from "next/navigation";
import { startTransition, useEffect } from "react";

/** The log, or one entry of it, with no good render to fall back on while the swarm's host isn't answering: it says so and tries again. */
export default function HostUnavailable({ reset }: { error: Error; reset: () => void }) {
  const router = useRouter();
  const what = /\/log\/?$/.test(usePathname() ?? "") ? "The log" : "This entry";
  useEffect(() => {
    const t = setInterval(() => {
      if (document.visibilityState !== "visible") return;
      startTransition(() => {
        router.refresh();
        reset();
      });
    }, 20_000);
    return () => clearInterval(t);
  }, [router, reset]);
  return (
    <>
      <meta name="robots" content="noindex" />
      <div className="card empty-state" style={{ marginTop: 32 }}>
        <h2 style={{ fontSize: 22, marginBottom: 8 }}>{what} can&apos;t be read right now</h2>
        <p>The swarm&apos;s host, which keeps its log, isn&apos;t answering. This page tries again every 20 seconds.</p>
        <button className="btn btn-sm" style={{ marginTop: 14 }} onClick={() => startTransition(() => { router.refresh(); reset(); })}>
          Try again now
        </button>
      </div>
    </>
  );
}
