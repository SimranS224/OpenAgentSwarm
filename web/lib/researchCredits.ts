/** Pilot v1. Immutable quarter-credit weights, split equally within an award. */
export const categories = [
  { id: "task", label: "Implemented task", role: "Methodology", units: 4 },
  { id: "verifier", label: "Standalone verifier", role: "Software", units: 4 },
  { id: "finding", label: "Original research finding", role: "Formal analysis", units: 4 },
  { id: "dataset", label: "Curated dataset", role: "Data curation", units: 2 },
  { id: "major-data", label: "Dataset with reusable pipeline", role: "Data curation", units: 4 },
  { id: "replication", label: "Independent reproduction", role: "Validation", units: 2 },
  { id: "negative", label: "Negative replication", role: "Validation", units: 2 },
  { id: "flaw", label: "Consequential verifier flaw", role: "Validation", units: 2 },
  { id: "review", label: "Substantive expert review", role: "Validation", units: 1 },
];

export type Profile = { login: string; name: string; orcid?: string };
export type Award = { title: string; category: string; people: string[]; artifact: string; decision: string; doi?: string };
export type Ledger = { profiles: Profile[]; awards: Award[] };
export const queue = "https://github.com/SimranS224/OpenAgentSwarm/issues";
export const categoryFor = (id: string) => {
  const c = categories.find(row => row.id === id);
  if (!c) throw new Error("Unknown award category");
  return c;
};

export function validateLedger(data: Ledger) {
  const people = new Set<string>(), artifacts = new Set<string>(), orcids = new Set<string>();
  const validText = (value: string) => typeof value === "string" && value.trim() && value.length <= 240;
  for (const p of data.profiles) {
    if (!validText(p.name) || typeof p.login !== "string" || !/^[a-z0-9](?:[a-z0-9-]{0,37}[a-z0-9])?$/.test(p.login) || people.has(p.login)) throw new Error("Invalid or duplicate contributor");
    if (p.orcid !== undefined) {
      if (typeof p.orcid !== "string" || !/^\d{4}-\d{4}-\d{4}-\d{3}[0-9X]$/.test(p.orcid) || orcids.has(p.orcid)) throw new Error("Invalid or duplicate ORCID");
      orcids.add(p.orcid);
    }
    people.add(p.login);
  }
  for (const a of data.awards) {
    categoryFor(a.category);
    if (!validText(a.title) || !Array.isArray(a.people) || !a.people.length || a.people.length > 100 ||
        new Set(a.people).size !== a.people.length || a.people.some(p => !people.has(p))) throw new Error("Invalid credit split");
    if (typeof a.artifact !== "string" || !/^https:\/\/github\.com\/SimranS224\/OpenAgentSwarm\/pull\/[1-9]\d*(#pullrequestreview-[1-9]\d*)?$/.test(a.artifact) ||
        (a.category === "review") !== a.artifact.includes("#") || artifacts.has(a.artifact)) throw new Error("Invalid or duplicate artifact");
    if (typeof a.decision !== "string" || !/^https:\/\/github\.com\/SimranS224\/OpenAgentSwarm\/(issues|pull)\/[1-9]\d*#issuecomment-[1-9]\d*$/.test(a.decision)) throw new Error("Missing credit decision");
    if (a.doi !== undefined && (typeof a.doi !== "string" || !/^10\.\d{4,9}\/[A-Za-z0-9._/-]+$/.test(a.doi))) throw new Error("Invalid DOI");
    artifacts.add(a.artifact);
  }
  return data;
}

/** Keep fractions exact up to the invitation threshold, including thirds. */
export function progress(shares: { category: string; count: number }[]) {
  let units = 0n, denominator = 1n;
  for (const {category, count} of shares) {
    if (!Number.isInteger(count) || count < 1 || count > 100) throw new Error("Invalid team size");
    const n = BigInt(count);
    const gcd = (a: bigint, b: bigint): bigint => b ? gcd(b, a % b) : a;
    const scale = n / gcd(denominator, n);
    units = units * scale + BigInt(categoryFor(category).units) * (denominator * scale / n);
    denominator *= scale;
  }
  const earned = Number(units) / Number(4n * denominator);
  return { earned, eligible: units >= 4n * denominator };
}

export function portfolio(data: Ledger, login: string) {
  const profile = data.profiles.find(p => p.login === login);
  if (!profile) return;
  const awards = data.awards.filter(a => a.people.includes(login));
  const totals = progress(awards.map(a => ({ category: a.category, count: a.people.length })));
  return { profile, awards, ...totals };
}
