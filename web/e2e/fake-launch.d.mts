/** The operator's notice the launch mode runs with (e2e/fake-launch.mjs). */
export const BANNER: { text: string; level: "info" | "warn"; link: string; linkText: string };
/** The fake index on launch day (e2e/fake-launch.mjs). */
export const LAUNCH: {
  swarm: string;
  newcomers: string[];
  hiddenMember: string;
  hiddenSwarm: string;
  hiddenSwarmId: string;
  hiddenEntry: number;
  newcomerTask: string;
  hiddenTask: string;
  words: { newcomer: string; newcomerTitle: string; hidden: string; hiddenTitle: string; hiddenSwarm: string; hiddenEntry: string; established: string; rush: string };
  rush: { swarm: string; members: string[]; worker: string; model: string; task: string };
  wordMember: string;
  hide: (host: string) => {
    swarms: { swarm: string; why?: string }[];
    members: { swarm: string; member: string; why?: string }[];
    entries: { swarm: string; index: number; why?: string }[];
  };
};
export function launchData(data: unknown, host: string): unknown;
