import type { Metadata } from "next";
import Directory from "../discovery/Directory";
import votes from "@/data/research/discovery/reviewers.json";
import order from "@/data/research/discovery/order-study.json";
import Voters from "../discovery/Voters";
import Study from "../discovery/Study";

export const metadata: Metadata = {
  title: "Benchmarks",
  description: "Browse Open Swarm studies, try research tasks and review recent papers.",
};

export default function DiscoveryPage() {
  const {scores} = votes.result;
  const {shared,rotated} = order.scores.arms;
  return <Directory studies={[
    {id:"voters", title:"Did three models beat one?",
      description:"On 100 science questions, voting fixed two of Qwen’s mistakes but overturned seven correct answers.",
      keywords:"ARC-Challenge Qwen SmolLM2 Llama voting preliminary majority",
      metric:"Correct answers out of 100", total:100,
      values:[["Qwen alone",scores["Qwen2.5-1.5B-Instruct"].right],["Majority vote",scores.Majority.right]],
      method:"voting-method",evidence:<Voters/>},
    {id:"order-study", title:"Does answer order matter?",
      description:"Two models chose the same wrong answer more often when the choices appeared in different orders.",
      keywords:"ARC-Challenge Qwen SmolLM2 position bias 48 questions preliminary",
      metric:"Shared mistakes in 192 comparisons",total:192,
      values:[["Same order",shared.wrong],["Rotated order",rotated.wrong]],
      method:"order-method",evidence:<Study/>},
  ]}/>;
}
