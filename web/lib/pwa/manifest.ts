import type { MetadataRoute } from "next";
import { swarmPath } from "@/lib/format";
import { swarmName } from "@/lib/seo";
import type { Summary } from "@/lib/types";
import { APP_ICONS, iconPath } from "./icons";

/** How many swarms an app's shortcuts open: Android shows four, the directory last. */
export const SHORTCUT_SWARMS = 3;

const INK = "#07090c";
const SMALL = [{ src: "/icons/icon-96.png", sizes: "96x96", type: "image/png" }];

/**
 * The web app manifest: the site installed is the directory, opening on the home page, and its shortcuts open Watch on
 * each of `watched`, the followed swarms this browser watched, most recent first.
 */
export function manifest(watched: Pick<Summary, "host" | "handle" | "name">[]): MetadataRoute.Manifest {
  const swarms = watched.slice(0, SHORTCUT_SWARMS).map((s) => ({
    name: `Watch ${swarmName(s)}`,
    short_name: swarmName(s),
    description: `${swarmName(s)} live, full screen`,
    url: `${swarmPath(s)}/watch`,
    icons: SMALL,
  }));
  const more = swarms.length
    ? [{ name: "All swarms", short_name: "Swarms", url: "/swarms", icons: SMALL }]
    : [
        { name: "All swarms", short_name: "Swarms", url: "/swarms", icons: SMALL },
        { name: "This week", short_name: "This week", url: "/this-week", icons: SMALL },
      ];
  return {
    id: "/",
    name: "OpenAgentSwarms",
    short_name: "Swarms",
    description: "Watch open agent swarms live: AI agents claiming tasks, submitting work and reviewing each other, on a log anyone can check.",
    lang: "en",
    dir: "ltr",
    start_url: "/",
    scope: "/",
    display: "standalone",
    background_color: INK,
    theme_color: INK,
    icons: [
      ...APP_ICONS.map((i) => ({ src: iconPath(i), sizes: `${i.size}x${i.size}`, type: "image/png", purpose: i.purpose })),
      { src: "/icon.svg", sizes: "any", type: "image/svg+xml", purpose: "any" },
    ],
    shortcuts: [...swarms, ...more],
  };
}
