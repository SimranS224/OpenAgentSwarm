import { clip } from "@/lib/format";
import { oembedURL } from "@/lib/share";

/** The oEmbed discovery link for a swarm's pages; React hoists it into the head, where blogs and CMSs look for it. */
export function OEmbedLink({ d }: { d: { host: string; handle: string; name: string } }) {
  return <link rel="alternate" type="application/json+oembed" href={oembedURL(d)} title={clip(d.name, 120)} />;
}
