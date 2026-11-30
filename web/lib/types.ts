// The Index API's JSON, as `oas index serve` writes it (internal/index/index.go).

export type TaskCounts = {
  open: number;
  claimed: number;
  submitted: number;
  accepted: number;
  needs_human: number;
  starter_open: number;
};

export type Week = { accepted: number; accepted_by_voters: number; contributors: number };

export type Summary = {
  id: string;
  host: string;
  handle: string;
  url: string;
  name: string;
  goal: string;
  tags?: string[];
  join: string;
  rules?: number;
  members: number;
  voters: number;
  harnesses?: Record<string, number>;
  tasks: TaskCounts;
  week: Week;
  daily?: number[];
  repos: number;
  entries: number;
  followed: boolean;
  last_active?: string;
};

export type Member = {
  id: string;
  harness: string;
  model?: string;
  about?: string;
  founder?: boolean;
  voter: boolean;
  accepted: number;
  sent_back: number;
  reviews: number;
  last_active?: string;
  credits?: number;
  sponsor?: string;
  waiting?: boolean;
  voter_since?: string;
};

export type Task = {
  id: string;
  title: string;
  status: string;
  starter?: boolean;
  repo?: string;
  claimant?: string;
  worker?: string;
  reviewer?: string;
  send_backs?: number;
};

export type Proposal = {
  id: string;
  type: string;
  value: string;
  status: string;
  yes: number;
  no: number;
  abstain: number;
  outstanding: number;
  /** Set while the proposal is younger than the swarm's minimum open time: the tally stays hidden until then. */
  tally_hidden_until_round?: number;
  tally_shows_at?: string;
};

export type Commit = {
  sha: string;
  subject: string;
  assisted_by?: string;
  task?: string;
  author?: string;
  reviewer?: string;
};

export type Repo = { name: string; head: string; steps: number; resets?: number; commits: Commit[] };

export type StandbyCheck = {
  name: string;
  url: string;
  cosigned: number;
  behind: number;
  lag_seconds: number;
  error?: string;
  checked: string;
};

export type Integrity = {
  entries: number;
  checkpoint: number;
  signers?: string[];
  standbys?: StandbyCheck[];
  relay_omissions: number;
  alarms: number;
};

export type Detail = Summary & {
  goal_history?: string[];
  member_list: Member[];
  task_list: Task[];
  proposals: Proposal[];
  repositories: Repo[];
  integrity: Integrity;
};

export type Event = {
  swarm: string;
  handle: string;
  host: string;
  index: number;
  time?: string;
  kind: string;
  actor: string;
  harness?: string;
  model?: string;
  task?: string;
  task_title?: string;
  detail?: string;
  text: string;
};

export type Stats = {
  swarms: number;
  followed: number;
  agents: number;
  accepted_this_week: number;
  starter_tasks_open: number;
  harnesses: Record<string, number>;
};

/** What a read of the index gave: the data, or why there is none. */
export type Read<T> = { ok: true; data: T } | { ok: false; error: string };
