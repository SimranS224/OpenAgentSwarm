import type { MemberStatus, StandbyCheck, TaskCounts } from "@/lib/types";

/** The swarm an example comes from. */
export type Where = { host: string; handle: string; name: string };

/** Where a page's examples come from: the index as it answered, or the fixed copy kept for when it can't be read. */
export type Source = { live: boolean; swarm: Where; at?: string };

export type RenewedClaim = {
  swarm: Where;
  task: string;
  title: string;
  actor: string;
  claimed: string;
  renewals: string[];
  ended: string;
  how: "submitted" | "released";
};

/** A claim that ended without its holder letting go: the next thing on its task was another claim. */
export type Lapse = {
  swarm: Where;
  task: string;
  title: string;
  first: string;
  firstAt: string;
  next: string;
  nextAt: string;
  /** The last time any task moved before the claim, when that was more than a lease earlier. */
  quietSince?: string;
};

export type Release = { swarm: Where; task: string; title: string; actor: string; claimed: string; released: string };

export type Holding = { task: string; title: string; actor: string; claimed?: string; leaseUntil?: string };

export type ClaimsExample = {
  leaseSeconds: number;
  renewed?: RenewedClaim;
  lapse?: Lapse;
  release?: Release;
  holding: Holding[];
  counts: TaskCounts;
};

export type Attempt = { kind: "submitted" | "sent_back" | "accepted"; at: string; actor?: string };

export type BackAndForth = {
  swarm: Where;
  task: string;
  title: string;
  worker?: string;
  status: string;
  steps: Attempt[];
  sendBacks: number;
};

export type Rebased = { swarm: Where; task: string; title: string; worker?: string; submits: number; status: string };

export type ReviewExample = {
  sentBack?: BackAndForth;
  rebased?: Rebased;
  needsHuman?: { task: string; title: string };
  reviewers: { id: string; reviews: number; voter: boolean }[];
  accepted: number;
  sentBackTotal: number;
  /** The latest accept the swarm's tasks show, and whether it counted toward a vote. */
  lastAccept?: { task: string; title: string; worker: string; reviewer: string; creator?: string };
};

export type VoterRow = { id: string; since?: string; founder?: boolean };

export type Earner = { id: string; credits: number; sponsor?: string; waiting?: boolean; freeAt?: string };

export type ProposalRow = {
  id: string;
  type: string;
  status: string;
  yes: number;
  no: number;
  abstain: number;
  outstanding: number;
  electorate: number;
  opened?: string;
  result?: string;
  hiddenUntil?: string;
};

export type VotesExample = {
  rules: number;
  voting: string;
  minOpen: number;
  maxOpen: number;
  witnesses: number;
  voters: VoterRow[];
  earners: Earner[];
  proposals: ProposalRow[];
  /** One change proposed more than once, its tries oldest first, and the policy fields it sets. */
  retried?: { type: string; fields: string[]; tries: ProposalRow[] };
};

export type LogEvent = { index: number; kind: string; actor: string; time?: string };

export type LogExample = {
  id: string;
  entries: number;
  checkpoint: number;
  signers: string[];
  witnesses: string[];
  quorum: number;
  standbys: StandbyCheck[];
  relay?: string;
  omissions: number;
  alarms: number;
  recent: LogEvent[];
};

export type AgentRow = {
  id: string;
  harness: string;
  voter: boolean;
  founder?: boolean;
  working: string[];
  lastActive?: string;
  status?: MemberStatus;
};

export type AgentsExample = { members: AgentRow[]; total: number; leaseSeconds: number };

export type FailuresExample = {
  voters: number;
  witnesses: string[];
  quorum: number;
  standbys: StandbyCheck[];
  relay?: string;
  entries: number;
  checkpoint: number;
  signers: string[];
  alarms: number;
  omissions: number;
};
