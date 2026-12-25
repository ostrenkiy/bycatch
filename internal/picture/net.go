package picture

import "math"

// The net of brand/README.md, as site/net.js moves it: points sit where 2 cords cross, a catch
// fills one mesh, and the net gives under it. Here it swings until it has settled, once.
type net struct {
	cols, rows     int
	d              float64 // half the width of a mesh
	x0, y0         float64 // the first point
	ux, uy, vx, vy []float64
	fx, fy         []float64
}

type point struct{ x, y float64 }

// cell is the middle of a mesh, as column and row.
type cell struct{ c, r int }

func newNet(w, h, d, x0, y0 float64) *net {
	n := &net{cols: int(math.Ceil(w/d)) + 7, rows: int(math.Ceil(h/d)) + 7, d: d, x0: x0 - 3*d, y0: y0 - 3*d}
	size := n.cols * n.rows
	for _, s := range []*[]float64{&n.ux, &n.uy, &n.vx, &n.vy, &n.fx, &n.fy} {
		*s = make([]float64, size)
	}
	return n
}

func (n *net) at(c, r int) point {
	i := r*n.cols + c
	return point{n.x0 + float64(c)*n.d + n.ux[i], n.y0 + float64(r)*n.d + n.uy[i]}
}

func knot(c, r int) bool { return (c+r)%2 == 0 }

func corners(m cell) [4]cell {
	return [4]cell{{m.c, m.r - 1}, {m.c + 1, m.r}, {m.c, m.r + 1}, {m.c - 1, m.r}}
}

// settle lets the net hang with something in some of its meshes. weight is how much one pulls.
func (n *net) settle(full []cell, weight float64) {
	const dt = 1. / 60
	for step := range 420 {
		t := 20 + float64(step)*dt // some way into the swell, where it is least even
		clear(n.fx)
		clear(n.fy)
		for _, m := range full {
			var mid point
			for _, k := range corners(m) {
				p := n.at(k.c, k.r)
				mid.x, mid.y = mid.x+p.x/4, mid.y+p.y/4
			}
			f := n.d * 34 * weight
			for _, k := range corners(m) {
				p, i := n.at(k.c, k.r), k.r*n.cols+k.c
				n.fx[i] += f*.32 + (mid.x-p.x)*9
				n.fy[i] += f + (mid.y-p.y)*9
			}
		}
		for r := range n.rows {
			for c := range n.cols {
				if !knot(c, r) {
					continue
				}
				i := r*n.cols + c
				var sx, sy float64
				for _, k := range [4]cell{{c + 1, r + 1}, {c + 1, r - 1}, {c - 1, r + 1}, {c - 1, r - 1}} {
					if k.c >= 0 && k.r >= 0 && k.c < n.cols && k.r < n.rows {
						sx, sy = sx+n.ux[k.r*n.cols+k.c]/4, sy+n.uy[k.r*n.cols+k.c]/4
					}
				}
				n.fx[i] += (sx-n.ux[i])*260 - n.ux[i]*7 - n.vx[i]*3.4 + n.d*1.5*math.Sin(t*.55+float64(r)*.33+float64(c)*.12)
				n.fy[i] += (sy-n.uy[i])*260 - n.uy[i]*7 - n.vy[i]*3.4 + n.d*1.9*math.Sin(t*.42+float64(c)*.29-float64(r)*.17)
			}
		}
		for i := range n.ux {
			n.vx[i] += n.fx[i] * dt
			n.vy[i] += n.fy[i] * dt
			n.ux[i] += n.vx[i] * dt
			n.uy[i] += n.vy[i] * dt
		}
	}
}

// cords returns the lines of the net, each bent softly through its knots.
func (n *net) cords() [][]point {
	var lines [][]point
	run := func(c, r, step int) {
		var knots []point
		for ; c >= 0 && c < n.cols && r < n.rows; c, r = c+step, r+1 {
			knots = append(knots, n.at(c, r))
		}
		if len(knots) > 1 {
			lines = append(lines, bend(knots))
		}
	}
	for c := range n.cols {
		if knot(c, 0) {
			run(c, 0, 1)
			run(c, 0, -1)
		}
	}
	for r := 1; r < n.rows; r++ {
		if knot(0, r) {
			run(0, r, 1)
		}
		if knot(n.cols-1, r) {
			run(n.cols-1, r, -1)
		}
	}
	return lines
}

// bend puts points between the knots, so that the line passes through every one without a corner.
func bend(k []point) []point {
	const parts = 8
	out := []point{k[0]}
	for i := range len(k) - 1 {
		a, b, before, after := k[i], k[i+1], k[max(i-1, 0)], k[min(i+2, len(k)-1)]
		p := point{a.x + (b.x-before.x)/7, a.y + (b.y-before.y)/7}
		q := point{b.x - (after.x-a.x)/7, b.y - (after.y-a.y)/7}
		for s := 1; s <= parts; s++ {
			t := float64(s) / parts
			u := 1 - t
			w := [4]float64{u * u * u, 3 * u * u * t, 3 * u * t * t, t * t * t}
			out = append(out, point{w[0]*a.x + w[1]*p.x + w[2]*q.x + w[3]*b.x, w[0]*a.y + w[1]*p.y + w[2]*q.y + w[3]*b.y})
		}
	}
	return out
}

// mesh is the outline of one mesh, along the cords around it as far as its corners say.
func (n *net) mesh(m cell) []point {
	var out []point
	for _, k := range corners(m) {
		out = append(out, n.at(k.c, k.r))
	}
	return out
}
