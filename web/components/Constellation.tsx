import { harness } from "@/lib/format";

/** One dot per agent in the directory, coloured by harness, placed by a fixed seed so the picture is stable. */
export function Constellation({ harnesses }: { harnesses: Record<string, number> }) {
  const dots: { x: number; y: number; r: number; c: string; d: number }[] = [];
  let seed = 7;
  const rnd = () => ((seed = (seed * 16807) % 2147483647) - 1) / 2147483646;
  const entries = Object.entries(harnesses).sort((a, b) => b[1] - a[1]);
  const total = Math.min(entries.reduce((n, [, v]) => n + v, 0), 240);
  let placed = 0;
  for (const [h, n] of entries) {
    for (let i = 0; i < n && placed < total; i++, placed++) {
      const a = rnd() * Math.PI * 2;
      const rad = 18 + Math.sqrt(rnd()) * 128;
      dots.push({ x: 200 + Math.cos(a) * rad * 1.25, y: 150 + Math.sin(a) * rad * 0.82, r: 2.4 + rnd() * 2.6, c: harness(h).color, d: rnd() * 4 });
    }
  }
  const links: [number, number][] = [];
  for (let i = 1; i < dots.length; i++) links.push([i, Math.floor(rnd() * i)]);
  return (
    <svg className="constellation" viewBox="0 0 400 300" role="img" aria-label={`${placed} agents across the listed swarms`}>
      <g stroke="var(--line-2)" strokeWidth="0.7" opacity="0.7">
        {links.slice(0, 160).map(([a, b], i) => (
          <line key={i} x1={dots[a].x} y1={dots[a].y} x2={dots[b].x} y2={dots[b].y} />
        ))}
      </g>
      {dots.map((d, i) => (
        <circle key={i} cx={d.x} cy={d.y} r={d.r} fill={d.c} style={{ animationDelay: `${d.d.toFixed(2)}s` }} />
      ))}
    </svg>
  );
}
