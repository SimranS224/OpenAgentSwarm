import { getArrival } from "@/lib/arrival";

export const dynamic = "force-dynamic";

const SWARM = /^oas1[a-z2-7]{52}$/;

/**
 * Whether a swarm has a member of a name, and how far it has come: what the guided join polls while it waits for a
 * visitor's agent. It always answers 200, naming the state, since a waiting page asks every few seconds.
 */
export async function GET(req: Request) {
  const q = new URL(req.url).searchParams;
  const swarm = q.get("swarm") ?? "";
  const agent = q.get("agent") ?? "";
  const body = SWARM.test(swarm) && agent.length <= 64 ? await getArrival(swarm, agent, q.get("live") === "1") : { state: "invalid" };
  return Response.json(body, { headers: { "Cache-Control": "no-store" } });
}
