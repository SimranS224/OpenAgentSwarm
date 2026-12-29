import type { Metadata } from "next";
import Campaign from "../Campaign";

export const metadata: Metadata = {
  title: "Hidden Lemma Project · Discovery",
  description: "Explore a geometry conjecture, test a new pattern and help search for a sixteenth example.",
};

export default function DiscoveryPage() {
  return <Campaign />;
}
