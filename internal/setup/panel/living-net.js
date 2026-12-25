// The picture above the list: a net in dark water that moves a little and holds one diamond for
// each note. A panel can draw one SVG and run nothing in it. So the net is a small model of cords
// and weights, run ahead of time here, and its movement is written into the SVG as SMIL values: a
// loop of some seconds, and before it, after a press, one piece in which a catch leaves or falls in.

const SEA = '#12504f'
const DEEP = '#062627'
const FOAM = '#eaf3ef'
const MIST = '#a9cbc4'
const WEED = '#2f6f6c'
const KELP = '#7fb5a8'
const CAUGHT = '#ff6b35' // only ever for what was caught

const LOOP = 12 // seconds
const PIECE = 2.6
const STEP = 1 / 40 // coarse, because a panel computes slowly, and still far from shaking
const LARGEST = 125000 // letters of one picture; a panel takes 131,072
const FEW = 5 // up to so many catches are large and stand by hand; more go into a finer net
const WIDE = 600 // from this width on the net and its words are larger

// Where up to five catches hang, as parts of the width and the height: none under the words.
const PLACES = [[0.19, 0.2], [0.57, 0.2], [0.855, 0], [0.38, 0], [0.76, 0.38]]

const one = (v) => Math.round(v * 10) / 10
const part = (v) => Math.max(0, Math.min(1, v))
const mix = (a, b, f) => '#' + [1, 3, 5].map((i) => Math.round(parseInt(a.slice(i, i + 2), 16) * (1 - f) + parseInt(b.slice(i, i + 2), 16) * f).toString(16).padStart(2, '0')).join('')
const escaped = (s) => s.replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c])

export class LivingNet {
  constructor(width, isMany) {
    this.isWide = width > WIDE
    this.isMany = isMany
    this.width = width
    this.height = this.isWide ? 230 : 190
    this.mesh = isMany ? (this.isWide ? 30 : 19) : this.isWide ? 48 : 38
    this.columns = Math.ceil(width / this.mesh) + 5
    this.rows = Math.ceil(this.height / this.mesh) + 5
    const size = this.columns * this.rows
    // How far each knot is from its place, its speed, and the force on it.
    for (const name of ['dx', 'dy', 'vx', 'vy', 'fx', 'fy']) this[name] = new Float32Array(size)
    this.time = 0
    this.catches = [] // { id, at, state, asks, isOpen, … }
    this.cords = this.makeCords()
    this.places = this.makePlaces()
    this.known = new Set() // the ids it was given last
    this.film = null // what the picture shows now, to go on from
  }

  // fits says whether a net for this width and number of catches looks like this one.
  fits(width, isMany) {
    return this.width === width && this.isMany === isMany
  }

  // ---- the model ----

  at(c, r) {
    return r * this.columns + c
  }
  isKnot(c, r) {
    return (c + r) % 2 === 0
  }
  x(c, r) {
    return (c - 2) * this.mesh + this.dx[this.at(c, r)]
  }
  y(c, r) {
    return (r - 2) * this.mesh + this.dy[this.at(c, r)]
  }
  corners([c, r]) {
    return [[c, r - 1], [c + 1, r], [c, r + 1], [c - 1, r]]
  }
  middle(at) {
    const points = this.corners(at)
    return [points.reduce((sum, p) => sum + this.x(...p) / 4, 0), points.reduce((sum, p) => sum + this.y(...p) / 4, 0)]
  }

  // makeCords follows each cord from the edge where it comes in to the one where it leaves.
  makeCords() {
    const cords = []
    const run = (c, r, side) => {
      const cord = []
      for (; c >= 0 && c < this.columns && r < this.rows; c += side, r++) cord.push([c, r])
      if (cord.length > 2) cords.push(cord)
    }
    for (let c = 0; c < this.columns; c++) if (this.isKnot(c, 0)) [1, -1].forEach((side) => run(c, 0, side))
    for (let r = 1; r < this.rows; r++) {
      if (this.isKnot(0, r)) run(0, r, 1)
      if (this.isKnot(this.columns - 1, r)) run(this.columns - 1, r, -1)
    }
    return cords
  }

  // nearest is the mesh whose middle is nearest to a point.
  nearest(x, y) {
    let c = Math.round(x / this.mesh) + 2
    const r = Math.round(y / this.mesh) + 2
    if (this.isKnot(c, r)) c += x / this.mesh + 2 < c ? -1 : 1
    return [Math.max(1, Math.min(this.columns - 2, c)), Math.max(1, Math.min(this.rows - 2, r))]
  }

  makePlaces() {
    const { width, height, mesh } = this
    if (!this.isMany) return PLACES.map(([x, y]) => this.nearest(x * width, y * height))
    // Six apart in a row and shifted by three in the next: no two touch, none is under the words.
    const places = []
    for (let r = 3; (r - 2) * mesh < height * 0.7; r++) {
      for (let c = 3 + (r % 2) * 3; c < this.columns - 2; c += 6) {
        const k = c + ((c + r) % 2 ? 0 : 1)
        const x = (k - 2) * mesh
        const y = (r - 2) * mesh
        if (x > mesh && x < width - mesh && !(x < width * 0.55 && y > height * 0.52)) places.push([k, r])
      }
    }
    // Each next place is the one farthest from those before, so that a few catches spread out.
    const spread = places.splice(Math.floor(places.length / 5), 1)
    const far = (a) => Math.min(...spread.map((b) => Math.hypot(a[0] - b[0], (a[1] - b[1]) * 2)))
    while (places.length > 0) {
      const best = places.reduce((most, p, i) => (far(p) > far(places[most]) ? i : most), 0)
      spread.push(...places.splice(best, 1))
    }
    return spread
  }

  freePlace() {
    const taken = new Set(this.catches.filter((o) => o.state !== 'home').map((o) => o.at.join()))
    return this.places.find((at) => !taken.has(at.join()))
  }

  // push sets the knots around a point in motion.
  push(x, y, sx, sy, reach) {
    for (let r = 0; r < this.rows; r++) {
      for (let c = 0; c < this.columns; c++) {
        if (!this.isKnot(c, r)) continue
        const f = Math.exp(-((this.x(c, r) - x) ** 2 + (this.y(c, r) - y) ** 2) / reach ** 2)
        this.vx[this.at(c, r)] += sx * f
        this.vy[this.at(c, r)] += sy * f
      }
    }
  }

  step() {
    const { dx, dy, vx, vy, fx, fy, mesh, columns, rows } = this
    this.time += STEP
    fx.fill(0)
    fy.fill(0)
    // A catch pulls its four knots down and together.
    for (const o of this.catches) {
      if (o.state !== 'caught') continue
      o.grown = Math.min(1, o.grown + STEP * 3.2)
      const pull = mesh * 34 * (this.isMany ? 0.4 : 1) * o.grown
      const [mx, my] = this.middle(o.at)
      for (const p of this.corners(o.at)) {
        const n = this.at(...p)
        fx[n] += pull * 0.32 + (mx - this.x(...p)) * 9
        fy[n] += pull + (my - this.y(...p)) * 9
      }
    }
    // Each knot is drawn to its neighbours and its place, and the water moves them all.
    const swell = mesh * 1.1
    for (let r = 0; r < rows; r++) {
      for (let c = 0; c < columns; c++) {
        if (!this.isKnot(c, r)) continue
        const n = this.at(c, r)
        let sx = 0
        let sy = 0
        for (const [a, b] of [[1, 1], [1, -1], [-1, 1], [-1, -1]]) {
          if (c + a < 0 || r + b < 0 || c + a >= columns || r + b >= rows) continue
          sx += dx[this.at(c + a, r + b)] / 4
          sy += dy[this.at(c + a, r + b)] / 4
        }
        fx[n] += (sx - dx[n]) * 260 - dx[n] * 7 - vx[n] * 3.4 + swell * 1.5 * Math.sin(this.time * 0.55 + r * 0.33 + c * 0.12)
        fy[n] += (sy - dy[n]) * 260 - dy[n] * 7 - vy[n] * 3.4 + swell * 1.9 * Math.sin(this.time * 0.42 + c * 0.29 - r * 0.17)
      }
    }
    for (let n = 0; n < dx.length; n++) {
      vx[n] += fx[n] * STEP
      vy[n] += fy[n] * STEP
      dx[n] += vx[n] * STEP
      dy[n] += vy[n] * STEP
    }
    for (const o of this.catches) if (o.state !== 'caught') this.travel(o)
  }

  // travel moves a catch that falls into the net or leaves it.
  travel(o) {
    if (o.state === 'home') {
      o.gone = Math.min(1, o.gone + STEP / 1.5)
      const e = 1 - (1 - o.gone) ** 3 * (1 + 2 * o.gone)
      o.x = o.from[0] + (o.to[0] - o.from[0]) * e
      o.y = o.from[1] + (o.to[1] - o.from[1]) * e
      return
    }
    const [mx, my] = this.middle(o.at)
    const far = Math.hypot(mx - o.x, my - o.y)
    if (far < 7) {
      o.state = 'caught'
      this.push(mx, my, this.mesh * 2, this.mesh * 5, this.mesh * 1.3)
      return
    }
    const speed = Math.max(150, this.height * 0.9) * Math.min(1, 0.35 + far / (this.mesh * 3)) * STEP
    o.x += ((mx - o.x) / far) * speed
    o.y += ((my - o.y) / far) * speed
  }

  // ---- what changes ----

  // hold makes the net hold these notes: [{ id, asks, isOpen }]. What is new falls in, what is
  // gone leaves for its home. It reports whether something moves.
  hold(notes, isFirst) {
    const wanted = new Map(notes.map((n) => [n.id, n]))
    const isSame = this.film && this.film.isLoop && this.known.size === wanted.size && notes.every((n) => this.known.has(n.id))
    this.known = new Set(wanted.keys())
    if (isSame) {
      // Only another note is open: the film goes on, with its ring elsewhere.
      for (const o of this.catches) Object.assign(o, { asks: wanted.get(o.id).asks, isOpen: wanted.get(o.id).isOpen })
      this.turnFilm()
      return false
    }
    this.goOn()
    this.catches = this.catches.filter((o) => o.state !== 'home')
    let moves = false
    for (const o of this.catches) {
      const n = wanted.get(o.id)
      if (n) {
        Object.assign(o, { asks: n.asks, isOpen: n.isOpen })
        continue
      }
      const [x, y] = this.middle(o.at)
      this.push(x, y, -90, -150, this.mesh * 1.6)
      Object.assign(o, { state: 'home', isOpen: false, x, y, from: [x, y], to: [this.width + this.mesh * 2, -this.mesh * 2], gone: 0 })
      moves = true
    }
    const held = new Set(this.catches.filter((o) => o.state !== 'home').map((o) => o.id))
    for (const n of notes) {
      const at = held.has(n.id) ? null : this.freePlace()
      if (!at) continue // there already, or no mesh is left: the list and the count have it
      const o = { ...n, at, state: 'caught', grown: 1 }
      if (!isFirst) {
        Object.assign(o, { state: 'falls', grown: 0, x: this.middle(at)[0] - this.mesh * 0.8, y: -this.mesh })
        moves = true
      }
      this.catches.push(o)
    }
    if (isFirst) for (let i = 0; i < 3 / STEP; i++) this.step()
    return moves
  }

  // goOn puts the net where the picture shows it by now, so that the next one goes on from there.
  goOn() {
    if (!this.film) return
    const { shots, seconds, isLoop, since } = this.film
    const past = (Date.now() - since) / 1000
    const f = ((isLoop ? past % seconds : Math.min(past, seconds)) / seconds) * (shots.length - 1)
    const [a, b] = [shots[Math.floor(f)], shots[Math.ceil(f)]]
    for (let i = 0; i < this.dx.length; i++) {
      this.dx[i] = a.dx[i] + (b.dx[i] - a.dx[i]) * (f % 1)
      this.dy[i] = a.dy[i] + (b.dy[i] - a.dy[i]) * (f % 1)
    }
    this.vx.fill(0)
    this.vy.fill(0)
  }

  // turnFilm lets the loop begin at the shot that the picture shows now.
  turnFilm() {
    const { shots, seconds, since } = this.film
    const now = Date.now()
    const steps = shots.length - 1 // the last shot is the first one again
    const k = Math.round((((now - since) / 1000) % seconds) / seconds * steps) % steps
    this.film = { ...this.film, shots: [...shots.slice(k, steps), ...shots.slice(0, k + 1)], since: now, isTurned: true }
  }

  // ---- the picture ----

  // body is a catch as it is drawn now: its four corners, its colour, how much of it is there.
  body(o) {
    if (o.state === 'caught') {
      const [mx, my] = this.middle(o.at)
      const s = 0.42 + 0.58 * (1 - (1 - o.grown) ** 3)
      return { points: this.corners(o.at).map((p) => [mx + (this.x(...p) - mx) * s, my + (this.y(...p) - my) * s]), fill: mix(KELP, CAUGHT, part(o.grown * 1.8)), there: 1 }
    }
    const isHome = o.state === 'home'
    const s = this.mesh * (isHome ? 1 - 0.5 * part(o.gone * 1.6) : 0.42)
    return {
      points: [[0, -s], [s, 0], [0, s], [-s, 0]].map(([x, y]) => [o.x + x, o.y + y]),
      fill: isHome ? mix(CAUGHT, KELP, part(o.gone * 4)) : KELP,
      there: isHome ? part((1 - o.gone) * 3) : 1,
    }
  }

  shot() {
    return { dx: this.dx.slice(), dy: this.dy.slice(), bodies: this.catches.map((o) => this.body(o)) }
  }

  // cordsOf is all cords of a shot as one path, bent gently at the knots.
  cordsOf(shot) {
    if (shot.cords) return shot.cords
    const r = Math.round
    const place = ([c, row]) => [(c - 2) * this.mesh + shot.dx[this.at(c, row)], (row - 2) * this.mesh + shot.dy[this.at(c, row)]]
    let path = ''
    for (const cord of this.cords) {
      const p = cord.map(place)
      let [x, y] = p[0].map(r)
      path += 'M' + x + ' ' + y
      for (let k = 1; k < p.length; k++) {
        const [before, after] = [p[k - 1], p[k + 1] || p[k]]
        const [nx, ny] = p[k].map(r)
        path += 's' + (r(p[k][0] - (after[0] - before[0]) / 7) - x) + ' ' + (r(p[k][1] - (after[1] - before[1]) / 7) - y) + ' ' + (nx - x) + ' ' + (ny - y)
        x = nx
        y = ny
      }
    }
    shot.cords = path.replace(/ -/g, '-')
    return shot.cords
  }

  // shoot runs the net for some seconds and keeps a shot every so often.
  shoot(seconds, frames, isLoop) {
    const shots = [this.shot()]
    const steps = Math.round(seconds / frames / STEP)
    for (let f = 0; f < frames; f++) {
      for (let i = 0; i < steps; i++) this.step()
      shots.push(this.shot())
    }
    for (const s of shots) s.cords = ''
    if (isLoop) closeLoop(shots)
    this.film = { shots, seconds, isLoop, since: Date.now() }
    return shots
  }

  // draw is the picture, with the words in it. A piece shows what moves, and the loop goes on.
  draw(words, isLoop) {
    const isTurned = isLoop && this.film && this.film.isTurned
    if (isLoop) this.catches = this.catches.filter((o) => o.state !== 'home')
    const letters = this.cordsOf(isTurned ? this.film.shots[0] : this.shot()).length + this.catches.length * 190
    const seconds = isLoop ? LOOP : PIECE
    const shots = isTurned ? this.film.shots : this.shoot(seconds, Math.max(2, Math.min(isLoop ? 14 : 30, Math.floor((LARGEST - 9000 - letters) / letters))), isLoop)
    const moving = this.scene(shots, seconds, isLoop)
    // Who asked their system for less motion sees the net stand still.
    const still = this.scene([shots[shots.length - 1]], 0, true)
    const { width: w, height: h, isWide } = this
    return (
      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${w} ${h}" width="${w}" height="${h}"><style>.still{display:none}@media(prefers-reduced-motion:reduce){.still{display:inline}.moving{display:none}}</style>` +
      `<defs><linearGradient id="sea" x2="0" y2="1"><stop stop-color="${SEA}"/><stop offset="1" stop-color="${DEEP}"/></linearGradient>` +
      `<linearGradient id="fog" x2="0" y2="1"><stop offset=".4" stop-color="${DEEP}" stop-opacity="0"/><stop offset=".78" stop-color="${DEEP}" stop-opacity=".86"/><stop offset="1" stop-color="${DEEP}"/></linearGradient>` +
      `<clipPath id="edge"><rect width="${w}" height="${h}" rx="10"/></clipPath></defs><g clip-path="url(#edge)"><rect width="${w}" height="${h}" fill="url(#sea)"/>` +
      `<g class="moving">${moving}</g><g class="still">${still}</g><rect width="${w}" height="${h}" fill="url(#fog)"/>` +
      `<g font-family="system-ui,'Segoe UI',sans-serif"><text x="18" y="${h - 38}" font-size="${isWide ? 30 : 25}" font-weight="700" fill="${FOAM}">${escaped(words[0])}</text>` +
      `<text x="18" y="${h - 16}" font-size="14" fill="${MIST}">${escaped(words[1])}</text></g></g></svg>`
    )
  }

  scene(shots, seconds, isLoop) {
    const thick = this.mesh * 0.115
    const animated = (name, values) =>
      new Set(values).size > 1 ? `<animate attributeName="${name}" dur="${seconds}s" ${isLoop ? 'repeatCount="indefinite"' : 'fill="freeze"'} values="${values.join(';')}"/>` : ''
    const path = (points) => 'M' + points.map(([x, y]) => one(x) + ' ' + one(y)).join('L') + 'z'
    const inner = (points, s) => {
      const x = points.reduce((sum, p) => sum + p[0] / 4, 0)
      const y = points.reduce((sum, p) => sum + p[1] / 4, 0)
      return points.map((p) => [x + (p[0] - x) * s, y + (p[1] - y) * s])
    }
    const drawn = this.catches.map((o, i) => {
      const bodies = shots.map((s) => s.bodies[i])
      const shape = (points, look, fills) => {
        const d = bodies.map((b) => path(points(b.points)))
        return `<path d="${d[0]}" ${look}>${animated('d', d)}${fills ? animated('fill', fills) : ''}</path>`
      }
      const there = bodies.map((b) => one(b.there))
      const isHome = o.state === 'home'
      const svg =
        `<g opacity="${there[0]}">${animated('opacity', there)}` +
        shape((p) => p, `fill="${bodies[0].fill}"`, bodies.map((b) => b.fill)) +
        shape((p) => p.slice(1), `fill="${DEEP}" fill-opacity=".17"`) +
        (o.asks && !isHome ? shape((p) => inner(p, 0.6), `fill="${DEEP}"`) + shape((p) => inner(p, 0.32), `fill="${CAUGHT}"`) : '') +
        (o.isOpen && !isHome ? shape((p) => p, `fill="none" stroke="#fff" stroke-width="${one(thick * 1.5)}" stroke-linejoin="round"`) : '') +
        '</g>'
      return { svg, isAbove: isHome || o.isOpen }
    })
    const cords = shots.map((s) => this.cordsOf(s))
    const cord = (look) => `<path d="${cords[0]}" fill="none" stroke-linejoin="round" stroke-linecap="round" ${look}>${animated('d', cords)}</path>`
    return (
      drawn.filter((o) => !o.isAbove).map((o) => o.svg).join('') +
      cord(`stroke="${FOAM}" stroke-width="${one(thick)}"`) +
      drawn.filter((o) => o.isAbove).map((o) => o.svg).join('')
    )
  }
}

// closeLoop spreads the way from the last shot back to the first over all of them, so that the
// loop has no jump.
function closeLoop(shots) {
  const [first, last] = [shots[0], shots[shots.length - 1]]
  const back = {
    dx: first.dx.map((v, i) => v - last.dx[i]),
    dy: first.dy.map((v, i) => v - last.dy[i]),
    bodies: first.bodies.map((b, j) => b.points.map((p, i) => [p[0] - last.bodies[j].points[i][0], p[1] - last.bodies[j].points[i][1]])),
  }
  shots.forEach((s, f) => {
    const k = f / (shots.length - 1)
    s.dx = s.dx.map((v, i) => v + back.dx[i] * k)
    s.dy = s.dy.map((v, i) => v + back.dy[i] * k)
    s.bodies = s.bodies.map((b, j) => ({ ...b, points: b.points.map((p, i) => [p[0] + back.bodies[j][i][0] * k, p[1] + back.bodies[j][i][1] * k]) }))
  })
}

export const isMany = (count) => count > FEW
export const pieceMs = PIECE * 1000
