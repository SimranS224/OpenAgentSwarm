/** Quorum as internal/state/state.go computes it: the smallest q with 4q² ≥ 9N, capped at a bare majority; 1 for none. */
export function quorum(n: number) {
  if (n <= 0) return 1;
  let q = 0;
  while (4 * q * q < 9 * n) q++;
  return Math.min(q, Math.floor(n / 2) + 1);
}

/** NewVoterCap: how many new voters a swarm of n voters may hold, a quarter of them rounded down, but at least 2. */
export const voterCap = (n: number) => Math.max(2, Math.floor(n / 4));
