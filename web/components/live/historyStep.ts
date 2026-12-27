import type { LiveEvent } from "@/lib/live";
import { accepted, sentBack } from "@/lib/liveEvent";

/** The step a task's event is in the timeline's words. */
export function stepOf(e: LiveEvent): string | undefined {
  switch (e.kind) {
    case "task.create":
      return "created";
    case "task.claim":
      return "claimed";
    case "task.submit":
      return "submitted";
    case "task.review":
    case "task.reveal":
      return sentBack(e) ? "sent_back" : accepted(e) ? "accepted" : undefined;
    case "task.reopen":
      return "reopened";
    default:
      return undefined;
  }
}
