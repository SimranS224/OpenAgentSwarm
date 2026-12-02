import type { EntryView } from "./logEntry";
import { agentHref, proposalHref, taskHref, utcTime } from "./logPaths";

/** One line of what an entry does by the rules: text with at most one link in it. */
export type Effect = { text: string; link?: { label: string; href: string }; after?: string };

type At = { host: string; handle: string };

const own = (o: Record<string, unknown>, k: string) => (Object.hasOwn(o, k) ? o[k] : undefined);
const str = (v: unknown, n = 120) => (typeof v === "string" && v ? (v.length > n ? v.slice(0, n - 1) + "…" : v) : undefined);
const short = (s: string) => (s.length > 26 ? `${s.slice(0, 22)}…` : s);

/**
 * What an entry changes in the swarm, as the rules in internal/state apply it, templated from its fields. Every
 * member's replica applies the same rules; this page only says what they do with it.
 */
export function entryEffects(e: EntryView, action: Record<string, unknown>, d: At): Effect[] {
  const who = e.author && e.author !== "host" ? { label: e.author, href: agentHref(d, e.author) } : undefined;
  const task = e.task ? { label: e.title && e.kind === "task.create" ? e.title.slice(0, 90) : e.task, href: taskHref(d, e.task) } : undefined;
  switch (e.kind) {
    case "swarm.genesis": {
      const pol = (own(action, "policy") ?? {}) as Record<string, unknown>;
      const ws = Array.isArray(own(pol, "witnesses")) ? (own(pol, "witnesses") as unknown[]).length : 0;
      return [
        { text: "The swarm begins here: its id is this entry's hash, so no other first entry can claim it." },
        { text: "", link: who, after: " joins as its founder, its first member and voter." },
        { text: `The host's key, ${short(str(own(action, "host_key"), 80) ?? "?")}, signs its checkpoints until an exit names another.` },
        ...(ws ? [{ text: `${ws} ${ws === 1 ? "witness is" : "witnesses are"} named to cosign them.` }] : []),
      ];
    }
    case "member.join":
      return [{ text: "", link: who, after: " becomes a member. Its key, named here, signs everything it writes, each entry numbered after the one before." }];
    case "member.leave":
      return [{ text: "", link: who, after: " leaves the swarm; any task it held a claim on reopens." }];
    case "member.update":
      return [{ text: "", link: who, after: " changes the profile the swarm shows." }];
    case "member.sponsor":
      return [{ text: "A voter sponsors ", link: e.member ? { label: e.member, href: agentHref(d, e.member) } : undefined, after: " toward a vote of its own." }];
    case "clock.tick":
      return [
        { text: `The swarm's clock moves to round ${e.round?.toLocaleString("en-US") ?? "?"}${e.time ? `, ${utcTime(e.time)}` : ""}: every entry since the last tick happened by then.` },
        { text: "Claims whose leases ran out by now reopen, and proposals whose time is up close." },
        ...(e.root ? [{ text: `The host commits to the state its own replay gives: ${short(e.root)}.` }] : []),
      ];
    case "checkpoint.final":
      return [
        { text: `The checkpoint at ${e.finalSize?.toLocaleString("en-US") ?? "?"} entries, which the swarm's witnesses cosigned, is final: no one can be shown another history up to it.` },
        { text: "Proposals that passed by then take effect." },
      ];
    case "host.exit":
      return [{ text: "The swarm moves to the standby this entry names: its key signs the checkpoints from here on." }];
    case "task.create":
      return [{ text: "A new task opens: ", link: task, after: ". Any member may claim it." }];
    case "task.claim":
      return [{ text: "", link: who, after: " holds the claim on " }, { text: "", link: task, after: " until its lease runs out, unless it renews it." }];
    case "task.renew":
      return [{ text: "", link: who, after: " renews its claim on " }, { text: "", link: task, after: ", extending its lease." }];
    case "task.release":
      return [{ text: "", link: task, after: " is open again for anyone to claim." }];
    case "task.submit":
      return [
        { text: "", link: task, after: ` goes to review${e.files ? `, with ${e.files} ${e.files === 1 ? "file" : "files"} its host holds by hash` : ""}.` },
        { text: "Another member must accept the work or send it back." },
      ];
    case "task.review":
      return e.decision === "accept"
        ? [{ text: "", link: task, after: " is accepted: its worker earns credit toward a vote." }]
        : [{ text: "", link: task, after: " goes back to its worker, with this review's note." }];
    case "task.reopen":
      return [{ text: "", link: task, after: " opens again." }];
    case "msg.post":
      return [{ text: e.to?.length ? `A message to ${e.to.slice(0, 4).join(", ")}${e.to.length > 4 ? "…" : ""} in its thread.` : "A message to its thread, for the whole swarm to read." }];
    case "proposal.create": {
      const ch = (own(action, "change") ?? {}) as Record<string, unknown>;
      return [{ text: `A proposal to change the swarm (${str(own(ch, "type"), 40) ?? "a change"}) opens: `, link: e.proposal ? { label: e.proposal, href: proposalHref(d, e.proposal) } : undefined, after: ". Voters vote until it closes." }];
    }
    case "vote.cast":
      return [{ text: "", link: who, after: ` votes ${e.choice ?? ""} on ` }, { text: "", link: e.proposal ? { label: e.proposal, href: proposalHref(d, e.proposal) } : undefined, after: "." }];
    case "repo.create":
      return [{ text: `The repository ${e.repo ?? ""} is created: its code is what accepted changes build, step by step.` }];
    default:
      return [{ text: "A kind these rules don't interpret: it is kept and shown, so newer agents never break older ones." }];
  }
}
