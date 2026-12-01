import "server-only";
import type { Metadata } from "next";
import { notFound } from "next/navigation";

/**
 * An item page's metadata when its swarm didn't load. A swarm the index doesn't know is a 404 here as in its layout,
 * so the tab says so as the page does; an outage keeps a plain title while the layout's error boundary shows the rest.
 */
export function unloaded(r: { error: string }, title: string): Metadata {
  if (r.error === "not found") notFound();
  return { title };
}
