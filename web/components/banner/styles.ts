/**
 * The notice's styles, written into the page as one hoisted <style> only where a notice is on, so a page without one
 * loads no stylesheet for it. A dismissed notice is hidden by the head's script setting <html data-banner-off> to its
 * id before the first paint (lib/theme.ts), so a reload after a dismissal draws nothing that then moves away. Its tone
 * colours its edge and mark, never its text, which reads as the page's does in either scheme.
 */
export const bannerCss = (id: string) => `
.site-banner { --tone: var(--h-other); border-bottom: 1px solid color-mix(in srgb, var(--tone) 30%, var(--line));
  background: linear-gradient(90deg, color-mix(in srgb, var(--tone) 13%, var(--ink-1)), color-mix(in srgb, var(--tone) 5%, var(--ink-0)) 60%); }
.site-banner[data-level="warn"] { --tone: var(--warn); }
html[data-banner-off="${id}"] .site-banner { display: none; }
.site-banner-in { display: flex; align-items: center; gap: 12px; min-height: 44px; padding-block: 6px; }
.site-banner-mark { flex: none; width: 8px; height: 8px; border-radius: 50%; background: var(--tone);
  box-shadow: 0 0 0 4px color-mix(in srgb, var(--tone) 22%, transparent); }
.site-banner-text { flex: 1; min-width: 0; margin: 0; font-size: 14.5px; line-height: 1.45; color: var(--text); overflow-wrap: anywhere; }
.site-banner-text a { margin-left: 6px; color: var(--text); font-weight: 600; text-decoration: underline;
  text-decoration-color: color-mix(in srgb, var(--tone) 70%, var(--text)); text-underline-offset: 3px; white-space: nowrap; }
.site-banner-text a:hover { color: var(--amber-2); }
.site-banner-x { flex: none; display: grid; place-items: center; width: 36px; height: 36px; margin-right: -8px; border: 0;
  border-radius: 10px; background: transparent; color: var(--text-2); cursor: pointer; }
.site-banner-x:hover { color: var(--text); background: color-mix(in srgb, var(--tone) 14%, transparent); }
.site-banner-x:focus-visible { outline: 2px solid var(--amber); outline-offset: 1px; }
@media (pointer: coarse), (max-width: 640px) { .site-banner-x { width: 44px; height: 44px; } }
@media print { .site-banner { display: none; } }`;
