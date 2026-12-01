/**
 * A small force layout: springs along links, many-body repulsion through a Barnes-Hut quadtree, a pull toward the
 * centre and collision between circles, with d3-force's integration and cooling. Typed arrays and a reused tree keep a
 * tick of a thousand nodes within a few milliseconds. Deterministic: the same inputs place every node the same.
 */
export type Link = { a: number; b: number; w: number };

const THETA2 = 0.81;
const DIST_MIN2 = 1;
const MAX_DEPTH = 24;

export class ForceLayout {
  readonly n: number;
  readonly x: Float64Array;
  readonly y: Float64Array;
  readonly vx: Float64Array;
  readonly vy: Float64Array;
  /** Radius of each node; repulsion and collision scale with it. */
  readonly r: Float64Array;
  /** Nodes in the layout; the others are skipped and keep their place. */
  readonly on: Uint8Array;
  /** A node held where it is, as while it's dragged. */
  readonly pinned: Uint8Array;
  alpha = 1;
  alphaMin = 0.004;
  alphaTarget = 0;
  alphaDecay = 1 - Math.pow(0.004, 1 / 260);
  velocityKeep = 0.58;
  charge = 150;
  gravity = 0.035;
  spacing = 1;
  /** The stage's width over its height: the pull toward the centre is weaker across, so the layout fills a wide stage. */
  aspect = 1;
  /** Each node's group, or -1; members drift toward their group's centre by `cohesion`, so groups sit apart. */
  group: Int32Array;
  cohesion = 0.2;

  private la = new Int32Array(0);
  private lb = new Int32Array(0);
  private ldist = new Float64Array(0);
  private lstr = new Float64Array(0);
  private lbias = new Float64Array(0);
  private q = new Float64Array(0);
  /** Each node's pull toward the centre: stronger for one with no links, so the loners ring the rest closely. */
  private g = new Float64Array(0);

  // The quadtree, rebuilt in place each tick: per cell its square, its charge and centre of charge, its four children,
  // and its body (a leaf's first body; -1 for an empty cell, -2 for an inner one). Coincident bodies chain by `next`.
  private cap = 0;
  private qx0 = new Float64Array(0);
  private qy0 = new Float64Array(0);
  private qs = new Float64Array(0);
  private qm = new Float64Array(0);
  private qcx = new Float64Array(0);
  private qcy = new Float64Array(0);
  private qkid = new Int32Array(0);
  private qbody = new Int32Array(0);
  private used = 0;
  private next: Int32Array;
  private stack = new Int32Array(0);

  constructor(n: number) {
    this.n = n;
    this.x = new Float64Array(n);
    this.y = new Float64Array(n);
    this.vx = new Float64Array(n);
    this.vy = new Float64Array(n);
    this.r = new Float64Array(n).fill(6);
    this.on = new Uint8Array(n);
    this.pinned = new Uint8Array(n);
    this.next = new Int32Array(n);
    this.group = new Int32Array(n).fill(-1);
    this.grow(Math.max(64, n * 4));
    this.seed([...Array(n).keys()]);
  }

  /** Phyllotaxis, as d3 places nodes before they move: an even disc, the first of `order` in the middle. */
  seed(order: number[]) {
    const golden = Math.PI * (3 - Math.sqrt(5));
    order.forEach((i, k) => {
      const rad = 18 * Math.sqrt(0.5 + k);
      this.x[i] = rad * Math.cos(k * golden);
      this.y[i] = rad * Math.sin(k * golden);
      this.vx[i] = this.vy[i] = 0;
    });
  }

  private grow(cap: number) {
    this.cap = cap;
    this.qx0 = new Float64Array(cap);
    this.qy0 = new Float64Array(cap);
    this.qs = new Float64Array(cap);
    this.qm = new Float64Array(cap);
    this.qcx = new Float64Array(cap);
    this.qcy = new Float64Array(cap);
    this.qkid = new Int32Array(cap * 4);
    this.qbody = new Int32Array(cap);
    this.stack = new Int32Array(cap);
  }

  /** The springs: each link's rest length shortens and its pull grows with its weight, relative to the heaviest. Set
   * `group` first. */
  setLinks(links: Link[]) {
    const m = links.length;
    this.la = new Int32Array(m);
    this.lb = new Int32Array(m);
    this.ldist = new Float64Array(m);
    this.lstr = new Float64Array(m);
    this.lbias = new Float64Array(m);
    const deg = new Float64Array(this.n);
    let wmax = 1;
    for (const l of links) {
      deg[l.a]++;
      deg[l.b]++;
      wmax = Math.max(wmax, l.w);
    }
    links.forEach((l, k) => {
      const f = Math.sqrt(l.w / wmax);
      // A link between two groups is longer and slacker, so the groups stand apart and their bridges show.
      const across = this.group[l.a] >= 0 && this.group[l.b] >= 0 && this.group[l.a] !== this.group[l.b];
      this.la[k] = l.a;
      this.lb[k] = l.b;
      this.ldist[k] = (56 + this.r[l.a] + this.r[l.b]) * this.spacing * (1.25 - 0.55 * f) * (across ? 1.8 : 1);
      this.lstr[k] = ((0.25 + 0.75 * f) / Math.max(1, Math.min(deg[l.a], deg[l.b]))) * (across ? 0.12 : 1);
      this.lbias[k] = deg[l.a] / (deg[l.a] + deg[l.b]);
    });
    this.q = new Float64Array(this.n);
    this.g = new Float64Array(this.n);
    for (let i = 0; i < this.n; i++) {
      this.q[i] = -this.charge * (1 + this.r[i] / 9) * this.spacing;
      this.g[i] = this.gravity * (deg[i] ? 1 : 5);
    }
  }

  reheat(alpha: number) {
    this.alpha = Math.max(this.alpha, alpha);
  }

  get hot() {
    return this.alpha >= this.alphaMin || this.alphaTarget > 0;
  }

  tick() {
    const { n, x, y, vx, vy, on } = this;
    this.alpha += (this.alphaTarget - this.alpha) * this.alphaDecay;
    const alpha = this.alpha;

    for (let k = 0; k < this.la.length; k++) {
      const a = this.la[k];
      const b = this.lb[k];
      if (!on[a] || !on[b]) continue;
      let dx = x[b] + vx[b] - x[a] - vx[a] || 1e-6;
      let dy = y[b] + vy[b] - y[a] - vy[a] || 1e-6;
      let l = Math.sqrt(dx * dx + dy * dy);
      l = ((l - this.ldist[k]) / l) * alpha * this.lstr[k];
      dx *= l;
      dy *= l;
      const bias = this.lbias[k];
      vx[b] -= dx * bias;
      vy[b] -= dy * bias;
      vx[a] += dx * (1 - bias);
      vy[a] += dy * (1 - bias);
    }

    this.build();
    if (this.used) for (let i = 0; i < n; i++) if (on[i]) this.repel(i, alpha);
    this.cohere(alpha);
    this.collide();

    for (let i = 0; i < n; i++) {
      if (!on[i]) continue;
      if (this.pinned[i]) {
        vx[i] = vy[i] = 0;
        continue;
      }
      const g = (this.g[i] || this.gravity) * alpha;
      vx[i] = (vx[i] - (x[i] * g) / Math.pow(this.aspect, 1.4)) * this.velocityKeep;
      vy[i] = (vy[i] - y[i] * g) * this.velocityKeep;
      x[i] += vx[i];
      y[i] += vy[i];
    }
  }

  /** Members drift toward their group's centre, and groups whose discs overlap push apart as wholes. */
  private cohere(alpha: number) {
    const { n, x, y, vx, vy, on, group, r } = this;
    let groups = 0;
    for (let i = 0; i < n; i++) if (on[i] && group[i] >= groups) groups = group[i] + 1;
    if (!groups || !this.cohesion) return;
    const sx = new Float64Array(groups);
    const sy = new Float64Array(groups);
    const m = new Float64Array(groups);
    const area = new Float64Array(groups);
    for (let i = 0; i < n; i++) {
      const g = group[i];
      if (!on[i] || g < 0) continue;
      sx[g] += x[i];
      sy[g] += y[i];
      m[g]++;
      area[g] += (r[i] + 12) * (r[i] + 12);
    }
    const dvx = new Float64Array(groups);
    const dvy = new Float64Array(groups);
    for (let g = 0; g < groups; g++) {
      if (m[g] < 2) continue;
      sx[g] /= m[g];
      sy[g] /= m[g];
      area[g] = 1.35 * Math.sqrt(area[g]) * this.spacing;
    }
    for (let g = 0; g < groups; g++)
      for (let h = g + 1; h < groups; h++) {
        if (m[g] < 2 || m[h] < 2) continue;
        const dx = sx[h] - sx[g] || 1e-3;
        const dy = sy[h] - sy[g];
        const d = Math.sqrt(dx * dx + dy * dy);
        const min = area[g] + area[h] + 24;
        if (d >= min) continue;
        const push = ((min - d) / d) * alpha * 0.35;
        const share = m[h] / (m[g] + m[h]);
        dvx[g] -= dx * push * share;
        dvy[g] -= dy * push * share;
        dvx[h] += dx * push * (1 - share);
        dvy[h] += dy * push * (1 - share);
      }
    const k = this.cohesion * alpha;
    for (let i = 0; i < n; i++) {
      const g = group[i];
      if (!on[i] || g < 0 || m[g] < 2) continue;
      vx[i] += (sx[g] - x[i]) * k + dvx[g];
      vy[i] += (sy[g] - y[i]) * k + dvy[g];
    }
  }

  private cell(x0: number, y0: number, s: number) {
    if (this.used >= this.cap) {
      const old = { qx0: this.qx0, qy0: this.qy0, qs: this.qs, qm: this.qm, qcx: this.qcx, qcy: this.qcy, qkid: this.qkid, qbody: this.qbody };
      this.grow(this.cap * 2);
      this.qx0.set(old.qx0);
      this.qy0.set(old.qy0);
      this.qs.set(old.qs);
      this.qm.set(old.qm);
      this.qcx.set(old.qcx);
      this.qcy.set(old.qcy);
      this.qkid.set(old.qkid);
      this.qbody.set(old.qbody);
    }
    const c = this.used++;
    this.qx0[c] = x0;
    this.qy0[c] = y0;
    this.qs[c] = s;
    this.qm[c] = this.qcx[c] = this.qcy[c] = 0;
    this.qkid.fill(-1, c * 4, c * 4 + 4);
    this.qbody[c] = -1;
    return c;
  }

  private build() {
    const { n, x, y, on } = this;
    this.used = 0;
    let x0 = Infinity;
    let y0 = Infinity;
    let x1 = -Infinity;
    let y1 = -Infinity;
    for (let i = 0; i < n; i++) {
      if (!on[i]) continue;
      x0 = Math.min(x0, x[i]);
      y0 = Math.min(y0, y[i]);
      x1 = Math.max(x1, x[i]);
      y1 = Math.max(y1, y[i]);
    }
    if (x0 === Infinity) return;
    const s = Math.max(x1 - x0, y1 - y0, 1) * 1.0001;
    this.cell(x0, y0, s);
    for (let i = 0; i < n; i++) if (on[i]) this.insert(i);
    for (let c = 0; c < this.used; c++)
      if (this.qm[c] !== 0) {
        this.qcx[c] /= this.qm[c];
        this.qcy[c] /= this.qm[c];
      }
  }

  private insert(i: number) {
    const px = this.x[i];
    const py = this.y[i];
    const w = -this.q[i];
    let c = 0;
    for (let depth = 0; ; depth++) {
      this.qm[c] += w;
      this.qcx[c] += px * w;
      this.qcy[c] += py * w;
      const body = this.qbody[c];
      if (body === -1) {
        this.qbody[c] = i;
        this.next[i] = -1;
        return;
      }
      if (body >= 0) {
        if (depth >= MAX_DEPTH || (this.x[body] === px && this.y[body] === py)) {
          this.next[i] = this.next[body];
          this.next[body] = i;
          return;
        }
        // A leaf becomes an inner cell: its bodies move down a level, with their charge.
        this.qbody[c] = -2;
        const k = this.quadrant(c, this.x[body], this.y[body]);
        const kid = this.child(c, k);
        let m = 0;
        for (let b = body; b >= 0; b = this.next[b]) {
          const wb = -this.q[b];
          m += wb;
          this.qcx[kid] += this.x[b] * wb;
          this.qcy[kid] += this.y[b] * wb;
        }
        this.qm[kid] = m;
        this.qbody[kid] = body;
      }
      c = this.child(c, this.quadrant(c, px, py));
    }
  }

  private quadrant(c: number, px: number, py: number) {
    const h = this.qs[c] / 2;
    return (px >= this.qx0[c] + h ? 1 : 0) + (py >= this.qy0[c] + h ? 2 : 0);
  }

  private child(c: number, k: number) {
    let kid = this.qkid[c * 4 + k];
    if (kid < 0) {
      const h = this.qs[c] / 2;
      kid = this.cell(this.qx0[c] + (k & 1 ? h : 0), this.qy0[c] + (k & 2 ? h : 0), h);
      this.qkid[c * 4 + k] = kid;
    }
    return kid;
  }

  private repel(i: number, alpha: number) {
    const { x, y } = this;
    const px = x[i];
    const py = y[i];
    let fx = 0;
    let fy = 0;
    let top = 0;
    this.stack[top++] = 0;
    while (top > 0) {
      const c = this.stack[--top];
      if (this.qm[c] === 0) continue;
      const body = this.qbody[c];
      if (body >= 0) {
        for (let b = body; b >= 0; b = this.next[b]) {
          if (b === i) continue;
          let dx = x[b] - px;
          let dy = y[b] - py;
          if (dx === 0 && dy === 0) {
            dx = ((i * 7919 + b * 104729) % 13) / 13 - 0.5;
            dy = ((i * 104729 + b * 7919) % 11) / 11 - 0.5;
          }
          let l = dx * dx + dy * dy;
          if (l < DIST_MIN2) l = Math.sqrt(DIST_MIN2 * l);
          const f = (this.q[b] * alpha) / l;
          fx += dx * f;
          fy += dy * f;
        }
        continue;
      }
      const dx = this.qcx[c] - px;
      const dy = this.qcy[c] - py;
      const l = dx * dx + dy * dy;
      const s = this.qs[c];
      if ((s * s) / THETA2 < l) {
        const f = (-this.qm[c] * alpha) / Math.max(l, DIST_MIN2);
        fx += dx * f;
        fy += dy * f;
        continue;
      }
      for (let k = 0; k < 4; k++) {
        const kid = this.qkid[c * 4 + k];
        if (kid >= 0) this.stack[top++] = kid;
      }
    }
    this.vx[i] += fx;
    this.vy[i] += fy;
  }

  /** Circles that overlap are pushed apart, through a grid of cells as wide as the largest pair. */
  private collide() {
    const { n, x, y, vx, vy, r, on } = this;
    let rmax = 0;
    for (let i = 0; i < n; i++) if (on[i]) rmax = Math.max(rmax, r[i]);
    if (!rmax) return;
    const size = 2 * rmax + 6;
    const head = new Map<number, number>();
    const link = new Int32Array(n).fill(-1);
    const key = (cx: number, cy: number) => cx * 131071 + cy;
    for (let i = 0; i < n; i++) {
      if (!on[i]) continue;
      const k = key(Math.floor(x[i] / size), Math.floor(y[i] / size));
      link[i] = head.get(k) ?? -1;
      head.set(k, i);
    }
    for (let i = 0; i < n; i++) {
      if (!on[i]) continue;
      const cx = Math.floor(x[i] / size);
      const cy = Math.floor(y[i] / size);
      for (let ox = -1; ox <= 1; ox++)
        for (let oy = -1; oy <= 1; oy++)
          for (let j = head.get(key(cx + ox, cy + oy)) ?? -1; j >= 0; j = link[j]) {
            if (j <= i) continue;
            const dx = x[i] + vx[i] - x[j] - vx[j];
            const dy = y[i] + vy[i] - y[j] - vy[j];
            const min = r[i] + r[j] + 4;
            const d2 = dx * dx + dy * dy;
            if (d2 >= min * min) continue;
            const d = Math.sqrt(d2) || 1e-3;
            const push = ((min - d) / d) * 0.5;
            const share = (r[j] * r[j]) / (r[i] * r[i] + r[j] * r[j]);
            vx[i] += dx * push * share;
            vy[i] += dy * push * share;
            vx[j] -= dx * push * (1 - share);
            vy[j] -= dy * push * (1 - share);
          }
    }
  }
}
