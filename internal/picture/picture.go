// Package picture draws the net with what a stretch of time brought, to be shared (issue 138).
// It gets numbers and a line that a person chose. The text of a note never reaches it.
package picture

import (
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"

	"github.com/ostrenkiy/bycatch/internal/brand"
)

// Net is what to draw.
type Net struct {
	Caught  int    // a mesh is filled for each, up to Most
	Under   string // stands under the number, such as "leftovers caught in 7 days"
	Then    string // what became of them, in a line
	Caption string // what a person adds; empty for none
}

// Most is how many meshes are filled at most. Above it the number still says how many it were.
const Most = 240

// CaptionMost is how many characters of a caption fit.
const CaptionMost = 60

// The picture is as large as a link preview, twice as sharp.
const (
	scale  = 2
	width  = 1200 * scale
	height = 630 * scale
)

// The colours of brand/README.md. Orange is only ever on what was caught.
var (
	sea  = color.RGBA{0x0b, 0x3b, 0x3c, 0xff}
	foam = color.RGBA{0xea, 0xf3, 0xef, 0xff}
	weed = color.RGBA{0x2f, 0x6f, 0x6c, 0xff}
	mist = color.RGBA{0xa9, 0xcb, 0xc4, 0xff}
	buoy = color.RGBA{0xff, 0x6b, 0x35, 0xff}
	dusk = color.RGBA{0xd9, 0x5f, 0x34, 0xff} // the lower half of a catch, in its own shade
	dark = color.RGBA{0x06, 0x26, 0x27, 0xff}
)

//go:embed fonts/schibsted-grotesk-800.ttf
var headlineFont []byte

//go:embed fonts/jetbrains-mono-500.ttf
var smallFont []byte

var fonts = sync.OnceValue(func() (f struct{ headline, small *opentype.Font }) {
	for data, to := range map[*[]byte]**opentype.Font{&headlineFont: &f.headline, &smallFont: &f.small} {
		parsed, err := opentype.Parse(*data)
		if err != nil {
			panic("picture: a typeface of the program cannot be read: " + err.Error())
		}
		*to = parsed
	}
	return f
})

// Strange returns the first character of a caption that the typeface does not have, or "".
func Strange(caption string) string {
	for _, r := range caption {
		if i, err := fonts().small.GlyphIndex(nil, r); err != nil || i == 0 {
			return string(r)
		}
	}
	return ""
}

// Draw writes the picture as a PNG. The same numbers give the same picture.
func Draw(w io.Writer, p Net) error {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), image.NewUniform(sea), image.Point{}, draw.Src)
	c := &canvas{img: img, fade: image.NewAlpha(img.Bounds())}

	// Few catches get wide meshes, and many get small ones, so that there is always some net left.
	d := 66. * scale
	for full := min(p.Caught, Most); d > 19*scale && room(d) < full*5/2; {
		d *= .96
	}

	// A second net further back, without anything in it.
	back := newNet(width, height, d*.55, 0, 0)
	back.settle(nil, 0)
	c.fadeIn(.42, .78)
	for _, line := range back.cords() {
		c.stroke(line, d*.028)
	}
	c.fill(weed, .5)

	front := newNet(width, height, d, 0, 0)
	full := front.choose(min(p.Caught, Most))
	front.settle(full, 1.7/math.Sqrt(1+float64(len(full))/2))
	var upper, lower []([]point)
	for _, m := range full {
		k := front.mesh(m)
		upper, lower = append(upper, k), append(lower, k[1:])
	}
	c.solid()
	c.polygons(upper, buoy)
	c.polygons(lower, dusk)
	c.fadeIn(.42, .70)
	cords, cord := front.cords(), d*.115
	for _, line := range cords {
		moved := slices.Clone(line)
		for i := range moved {
			moved[i].x, moved[i].y = moved[i].x+cord*.25, moved[i].y+cord*.75
		}
		c.stroke(moved, cord)
	}
	c.fill(dark, .45)
	for _, line := range cords {
		c.stroke(line, cord)
	}
	c.fill(foam, 1)

	c.solid()
	c.words(p)
	return png.Encode(w, img)
}

// The part of the picture that catches may lie in: right of the words, clear of the edges.
const left, right, top, bottom = .55 * width, .975 * width, .04 * height, .88 * height

// room is about how many meshes of a size lie in that part.
func room(d float64) int { return int((right - left) * (bottom - top) / (2 * d * d)) }

// choose picks meshes that lie apart, as far as there is room, by a chance that is always the
// same for one number.
func (n *net) choose(count int) []cell {
	var free []cell
	for r := range n.rows {
		for c := range n.cols {
			x, y := n.x0+float64(c)*n.d, n.y0+float64(r)*n.d
			if !knot(c, r) && x-n.d > left && x+n.d < right && y-n.d > top && y+n.d < bottom {
				free = append(free, cell{c, r})
			}
		}
	}
	chance := rand.New(rand.NewPCG(uint64(count), 138))
	var out []cell
	for len(out) < count && len(free) > 0 {
		// The best of a few by chance: apart from the others, and yet not in rows.
		best, far := 0, -1.
		for range 9 {
			i, near := chance.IntN(len(free)), math.Inf(1)
			for _, o := range out {
				near = min(near, math.Hypot(float64(free[i].c-o.c), float64(free[i].r-o.r)))
			}
			if near > far {
				best, far = i, near
			}
		}
		out = append(out, free[best])
		free = slices.Delete(free, best, best+1)
	}
	return out
}

// canvas collects shapes and fills them, seen through a fade.
type canvas struct {
	img  *image.RGBA
	fade *image.Alpha
	pen  *vector.Rasterizer
}

// solid takes the fade away, and fadeIn lets things appear from left to right between 2 parts
// of the width, so that the words stand on calm water.
func (c *canvas) solid() {
	for i := range c.fade.Pix {
		c.fade.Pix[i] = 0xff
	}
}

func (c *canvas) fadeIn(from, to float64) {
	for x := range width {
		f := min(1, max(0, (float64(x)/width-from)/(to-from)))
		a := uint8(255 * f * f * (3 - 2*f))
		for y := range height {
			c.fade.Pix[y*c.fade.Stride+x] = a
		}
	}
}

func (c *canvas) path(pts []point) {
	if c.pen == nil {
		c.pen = vector.NewRasterizer(width, height)
	}
	// All shapes turn the same way: where 2 of them lie on each other they would cancel otherwise.
	var area float64
	for i, p := range pts {
		q := pts[(i+1)%len(pts)]
		area += p.x*q.y - q.x*p.y
	}
	if area < 0 {
		pts = slices.Clone(pts)
		slices.Reverse(pts)
	}
	c.pen.MoveTo(float32(pts[0].x), float32(pts[0].y))
	for _, p := range pts[1:] {
		c.pen.LineTo(float32(p.x), float32(p.y))
	}
	c.pen.ClosePath()
}

// stroke adds a line with round joints.
func (c *canvas) stroke(line []point, w float64) {
	const sides = 12
	for i, a := range line {
		round := make([]point, sides)
		for s := range round {
			sin, cos := math.Sincos(2 * math.Pi * float64(s) / sides)
			round[s] = point{a.x + cos*w/2, a.y + sin*w/2}
		}
		c.path(round)
		if i+1 == len(line) {
			break
		}
		b := line[i+1]
		l := math.Hypot(b.x-a.x, b.y-a.y)
		if l == 0 {
			continue
		}
		x, y := -(b.y-a.y)/l*w/2, (b.x-a.x)/l*w/2
		c.path([]point{{a.x + x, a.y + y}, {b.x + x, b.y + y}, {b.x - x, b.y - y}, {a.x - x, a.y - y}})
	}
}

func (c *canvas) polygons(shapes [][]point, col color.RGBA) {
	for _, s := range shapes {
		c.path(s)
	}
	c.fill(col, 1)
}

// fill paints what was collected.
func (c *canvas) fill(col color.RGBA, alpha float64) {
	if c.pen == nil {
		return
	}
	mask := image.NewAlpha(c.img.Bounds())
	c.pen.Draw(mask, mask.Bounds(), image.Opaque, image.Point{})
	c.pen = nil
	for i, m := range mask.Pix {
		if m != 0 {
			mask.Pix[i] = uint8(float64(m) * float64(c.fade.Pix[i]) / 255 * alpha)
		}
	}
	draw.DrawMask(c.img, c.img.Bounds(), image.NewUniform(col), image.Point{}, mask, image.Point{}, draw.Over)
}

// words writes the text on the left.
func (c *canvas) words(p Net) {
	const x = 68 * scale
	// The mark: 4 cords around one catch.
	at := func(px, py float64) point { return point{x + px*scale*.9, 62*scale + py*scale*.9} }
	c.path([]point{at(32, 16), at(48, 32), at(32, 48), at(16, 32)})
	c.fill(buoy, 1)
	for _, l := range [][2]point{{at(2, 46), at(46, 2)}, {at(18, 62), at(62, 18)}, {at(18, 2), at(62, 46)}, {at(2, 18), at(46, 62)}} {
		c.stroke(l[:], 6*scale*.9)
	}
	c.fill(foam, 1)
	f := fonts()
	c.text(f.headline, 42*scale, x+72*scale, 104*scale, brand.Name, foam, width)

	const most = .47*width - x
	c.text(f.headline, 210*scale, x-8*scale, 372*scale, strconv.Itoa(p.Caught), foam, most)
	c.text(f.headline, 40*scale, x, 434*scale, p.Under, foam, most)
	c.text(f.small, 21*scale, x, 484*scale, p.Then, mist, most)
	if p.Caption != "" {
		c.text(f.small, 21*scale, x, 566*scale, p.Caption, foam, most)
	}
}

// text writes a line, smaller where it would be wider than most.
func (c *canvas) text(f *opentype.Font, size, x, y float64, s string, col color.RGBA, most float64) {
	s = strings.TrimSpace(s)
	for {
		face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
		if err != nil {
			panic(fmt.Sprintf("picture: a typeface in size %v: %v", size, err))
		}
		if w := float64(font.MeasureString(face, s)) / 64; w > most {
			size *= most / w * .995
			continue
		}
		d := font.Drawer{Dst: c.img, Src: image.NewUniform(col), Face: face, Dot: fixed.Point26_6{X: fixed.Int26_6(x * 64), Y: fixed.Int26_6(y * 64)}}
		d.DrawString(s)
		return
	}
}
