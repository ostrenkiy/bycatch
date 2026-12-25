// The living net of Bycatch: a mesh of cords that gives where it holds something.
// Points sit where cords cross; a catch fills one mesh. Everything steps by a fixed
// amount of time, so the same script gives the same picture in a page and in a film.
class Net {
  static ink = { sea: '#0b3b3c', deep: '#062627', foam: '#eaf3ef', weed: '#2f6f6c', kelp: '#7fb5a8', mist: '#a9cbc4', buoy: '#ff6b35' };
  constructor(w, h, d, o = {}) {
    Object.assign(this, { w, h, d, t: 0, catches: [], loose: [], pull: null, swell: 1, cord: .115, offX: 0, offY: 0 }, o);
    this.cols = Math.ceil(w / d) + 5; this.rows = Math.ceil(h / d) + 5;
    const n = this.cols * this.rows;
    this.ux = new Float32Array(n); this.uy = new Float32Array(n); this.vx = new Float32Array(n); this.vy = new Float32Array(n);
    this.fx = new Float32Array(n); this.fy = new Float32Array(n);
    this.lines = this.makeLines();
  }
  i(c, r) { return r * this.cols + c; }
  knot(c, r) { return !((c + r) & 1); }
  px(c, r) { return (c - 2) * this.d + this.offX + this.ux[this.i(c, r)]; }
  py(c, r) { return (r - 2) * this.d + this.offY + this.uy[this.i(c, r)]; }
  makeLines() {
    const L = [], { cols: C, rows: R } = this;
    const run = (c, r, s) => { const l = []; while (c >= 0 && c < C && r < R) { l.push([c, r]); c += s; r++; } if (l.length > 1) L.push(l); };
    for (let c = 0; c < C; c++) if (this.knot(c, 0)) { run(c, 0, 1); run(c, 0, -1); }
    for (let r = 1; r < R; r++) { if (this.knot(0, r)) run(0, r, 1); if (this.knot(C - 1, r)) run(C - 1, r, -1); }
    return L;
  }
  // The mesh nearest to a point, as column and row of its middle.
  mesh(x, y) {
    let c = Math.round((x - this.offX) / this.d) + 2, r = Math.round((y - this.offY) / this.d) + 2;
    if (this.knot(c, r)) { const dx = (x - this.offX) / this.d + 2 - c; c += dx < 0 ? -1 : 1; }
    return [Math.max(1, Math.min(this.cols - 2, c)), Math.max(1, Math.min(this.rows - 2, r))];
  }
  corners(k) { const [c, r] = k; return [[c, r - 1], [c + 1, r], [c, r + 1], [c - 1, r]]; }
  middle(k) { let x = 0, y = 0; for (const [c, r] of this.corners(k)) { x += this.px(c, r) / 4; y += this.py(c, r) / 4; } return [x, y]; }
  // Something sinks towards a mesh and is caught there.
  drop(at, data = {}, from, speed = 150) {
    const [x, y] = this.middle(at), s = from || [x - this.h * .34, y - this.h * .75];
    const o = { at, x: s[0], y: s[1], speed, wob: Math.random() * 6, grow: 0, state: 'loose', weight: 1, ...data };
    this.loose.push(o); return o;
  }
  // With listed: 1 it is on the person's list already: kelp, since orange is only for what was caught just now.
  hold(at, data = {}) { const o = { at, grow: 1, state: 'caught', weight: 1, age: 0, tone: 0, ...data }; this.catches.push(o); return o; }
  // A catch leaves for its home; the net springs back.
  release(o, to, tone = 1) {
    const k = this.catches.indexOf(o); if (k < 0) return;
    this.catches.splice(k, 1); const [x, y] = this.middle(o.at);
    this.poke(x, y, -90, -150, this.d * 1.6);
    Object.assign(o, { state: 'home', x, y, sx: x, sy: y, to: to || [x + this.w * .5, y - this.h * .9], go: 0, goal: tone }); this.loose.push(o);
  }
  poke(x, y, ix, iy, rad) {
    for (let r = 0; r < this.rows; r++) for (let c = 0; c < this.cols; c++) if (this.knot(c, r)) {
      const a = this.px(c, r) - x, b = this.py(c, r) - y, f = Math.exp(-(a * a + b * b) / (rad * rad)), n = this.i(c, r);
      this.vx[n] += ix * f; this.vy[n] += iy * f;
    }
  }
  step(dt) {
    this.t += dt; const { cols: C, rows: R, ux, uy, vx, vy, fx, fy, d, t } = this;
    fx.fill(0); fy.fill(0);
    for (const o of this.catches) {
      o.age = (o.age || 0) + dt; o.grow = Math.min(1, o.grow + dt * 3.2);
      const f = d * 34 * o.weight * o.grow, [mx, my] = this.middle(o.at);
      for (const [c, r] of this.corners(o.at)) { const n = this.i(c, r); fx[n] += f * .32 + (mx - this.px(c, r)) * 9; fy[n] += f + (my - this.py(c, r)) * 9; }
    }
    if (this.pull) for (let r = 0; r < R; r++) for (let c = 0; c < C; c++) if (this.knot(c, r)) {
      const a = this.px(c, r) - this.pull.x, b = this.py(c, r) - this.pull.y, g = Math.exp(-(a * a + b * b) / (d * d * 5)), n = this.i(c, r);
      fx[n] += this.pull.vx * g * 9; fy[n] += this.pull.vy * g * 9;
    }
    for (let r = 0; r < R; r++) for (let c = 0; c < C; c++) {
      if (!this.knot(c, r)) continue; const n = this.i(c, r); let sx = 0, sy = 0, k = 0;
      for (const [a, b] of [[1, 1], [1, -1], [-1, 1], [-1, -1]]) { const p = c + a, q = r + b; if (p < 0 || q < 0 || p >= C || q >= R) { k++; continue; } const m = this.i(p, q); sx += ux[m]; sy += uy[m]; k++; }
      const w = this.swell * d;
      fx[n] += (sx / k - ux[n]) * 260 - ux[n] * 7 - vx[n] * 3.4 + w * 1.5 * Math.sin(t * .55 + r * .33 + c * .12);
      fy[n] += (sy / k - uy[n]) * 260 - uy[n] * 7 - vy[n] * 3.4 + w * 1.9 * Math.sin(t * .42 + c * .29 - r * .17);
    }
    for (let n = 0; n < ux.length; n++) { vx[n] += fx[n] * dt; vy[n] += fy[n] * dt; ux[n] += vx[n] * dt; uy[n] += vy[n] * dt; }
    for (const o of [...this.loose]) {
      if (o.state === 'home') {
        o.go += dt / 1.5; o.tone = Math.min(1, (o.tone || 0) + dt * 3); const e = o.go < 1 ? 1 - Math.pow(1 - o.go, 3) * (1 + 2 * o.go) : 1;
        o.x = o.sx + (o.to[0] - o.sx) * e; o.y = o.sy + (o.to[1] - o.sy) * e;
        if (o.go >= 1 && !o.stay) this.loose.splice(this.loose.indexOf(o), 1);
      } else if (o.at) {
        const [mx, my] = this.middle(o.at), a = mx - o.x, b = my - o.y, l = Math.hypot(a, b);
        if (l < 7) {
          this.loose.splice(this.loose.indexOf(o), 1); o.state = 'caught'; o.age = 0; o.tone = 0; this.catches.push(o);
          this.poke(mx, my, a / (l || 1) * 40 + d * 1.6, d * 5, d * 1.3); this.onCatch && this.onCatch(o);
        } else { const v = o.speed * Math.min(1, .35 + l / (d * 3)), s = Math.sin(t * 1.9 + o.wob) * Math.min(1, l / 260) * 34; o.x += a / l * v * dt + s * dt; o.y += b / l * v * dt; }
      } else { o.x += (o.dx || 20) * dt + Math.sin(t * 1.7 + o.wob) * 22 * dt; o.y += o.speed * dt; }
    }
  }
  trace(g) {
    g.beginPath();
    for (const l of this.lines) {
      let [c, r] = l[0], x = this.px(c, r), y = this.py(c, r); g.moveTo(x, y);
      for (let k = 1; k < l.length - 1; k++) { const X = this.px(...l[k]), Y = this.py(...l[k]), A = this.px(...l[k + 1]), B = this.py(...l[k + 1]), P = this.px(...l[k - 1]), Q = this.py(...l[k - 1]);
        // Bend gently, but pass through every knot, so that a filled mesh stays closed.
        const p = l[Math.max(0, k - 2)], px = this.px(...p), py = this.py(...p); g.bezierCurveTo(P + (X - px) / 7, Q + (Y - py) / 7, X - (A - P) / 7, Y - (B - Q) / 7, X, Y); }
      const e = l[l.length - 1]; g.lineTo(this.px(...e), this.py(...e));
    }
  }
  static mix(a, b, f) { const p = h => [1, 3, 5].map(i => parseInt(h.slice(i, i + 2), 16)), A = p(a), B = p(b); return 'rgb(' + A.map((v, i) => Math.round(v + (B[i] - v) * f)).join() + ')'; }
  body(g, o) {
    const N = Net.ink;
    // What was dropped falls as an empty outline.
    if (o.state === 'home' && o.goal === 0) {
      const s = this.d * .62; g.save(); g.globalAlpha = Math.min(1, (1 - o.go) * 4); g.strokeStyle = N.foam; g.lineWidth = Math.max(2, this.d * .06);
      g.beginPath(); g.moveTo(o.x, o.y - s); g.lineTo(o.x + s, o.y); g.lineTo(o.x, o.y + s); g.lineTo(o.x - s, o.y); g.closePath(); g.stroke(); g.restore(); return;
    }
    let pts;
    if (o.state === 'caught') {
      const [mx, my] = this.middle(o.at), e = 1 - Math.pow(1 - o.grow, 3), s = .42 + .58 * e;
      pts = this.corners(o.at).map(([c, r]) => [mx + (this.px(c, r) - mx) * s, my + (this.py(c, r) - my) * s]);
    } else { const s = o.state === 'home' ? this.d * (1 - .5 * Math.min(1, o.go * 1.6)) : this.d * .42; pts = [[0, -s], [s, 0], [0, s], [-s, 0]].map(([a, b]) => [o.x + a, o.y + b]); }
    const col = o.state === 'home' ? Net.mix(N.buoy, N.kelp, Math.max(o.tone || 0, o.listed || 0)) : o.state === 'caught' ? Net.mix(N.kelp, N.buoy, Math.min(1, o.grow * 1.8) * (1 - (o.listed || 0))) : N.kelp;
    g.globalAlpha = (o.alpha ?? 1) * (o.state === 'home' && !o.stay ? Math.min(1, (1 - o.go) * 4) : 1);
    g.fillStyle = col; g.beginPath(); pts.forEach((p, i) => i ? g.lineTo(...p) : g.moveTo(...p)); g.closePath(); g.fill();
    g.fillStyle = 'rgba(6,38,39,.17)'; g.beginPath(); g.moveTo(...pts[1]); g.lineTo(...pts[2]); g.lineTo(...pts[3]); g.closePath(); g.fill();
    // A question that waits for a person: the same shape, still open in the middle.
    if (o.asks && o.state === 'caught') for (const [k, f] of [[.6, N.deep], [.32, col]]) {
      const mx = pts.reduce((a, p) => a + p[0] / 4, 0), my = pts.reduce((a, p) => a + p[1] / 4, 0), s = k * o.asks;
      g.fillStyle = f; g.beginPath(); pts.forEach((p, i) => { const x = mx + (p[0] - mx) * s, y = my + (p[1] - my) * s; i ? g.lineTo(x, y) : g.moveTo(x, y); }); g.closePath(); g.fill();
    }
    g.globalAlpha = 1;
  }
  draw(g, o = {}) {
    const N = Net.ink, w = this.d * this.cord;
    for (const c of this.loose) if (c.state !== 'home') this.body(g, c);
    for (const c of this.catches) this.body(g, c);
    if (o.cords !== 0) {
      g.lineJoin = g.lineCap = 'round'; this.trace(g);
      g.save(); g.globalAlpha = o.cords ?? 1;
      if (o.shade !== 0) { g.save(); g.translate(w * .25, w * .75); g.strokeStyle = 'rgba(6,38,39,.45)'; g.lineWidth = w; g.stroke(); g.restore(); this.trace(g); }
      g.strokeStyle = o.color || N.foam; g.lineWidth = w; g.stroke(); g.restore();
    }
    for (const c of this.loose) if (c.state === 'home') this.body(g, c);
  }
}
if (typeof module !== 'undefined') module.exports = Net;
