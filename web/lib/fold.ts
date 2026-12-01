/** Text folded for matching: compatibility form, lower case, accents dropped, so "Erdős" matches "erdos". */
export function fold(s: string): string {
  return s.normalize("NFKD").replace(/\p{M}+/gu, "").toLowerCase();
}

/** A query's words, folded, at most `max` of them. */
export function words(q: string, max = 8): string[] {
  return fold(q).split(/\s+/).filter(Boolean).slice(0, max);
}
