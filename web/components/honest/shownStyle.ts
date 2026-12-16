/**
 * What a swarm on Erdős problems has shown, styled: a quiet box on its results, a line where a page mentions them. Shown
 * writes each into the page as one hoisted <style> React dedupes by its href, only where it's drawn: as a stylesheet of
 * its own it was one more request before the overview, home and a task's page could paint, drawn or not, and a phone
 * on a slow network pays a round trip for it.
 */

/** The line a page gives it in passing. */
export const BRIEF_CSS = `
.shown-brief { margin-top: 8px; font-size: 13.5px; color: var(--text-2); max-width: 62em; }
.shown-brief a { color: var(--amber-2); text-decoration: underline; text-underline-offset: 2px; }`;

/** The box the results page gives it whole. */
export const BOX_CSS = `
.shown-box {
  margin-top: 18px; padding: 16px 18px; border: 1px solid var(--line); border-left: 3px solid var(--amber);
  border-radius: 0 12px 12px 0; background: var(--ink-1); max-width: 62em;
}
.shown-head { font-size: 15px; font-family: var(--font-head); color: var(--text); }
.shown-list { margin: 8px 0 0; padding-left: 1.15em; display: grid; gap: 6px; font-size: 14.5px; color: var(--text-2); }
.shown-list b { color: var(--text); font-variant-numeric: tabular-nums; }
.shown-list a { color: var(--amber-2); text-decoration: underline; text-underline-offset: 2px; }`;
