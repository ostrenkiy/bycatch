package picture

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// orange counts the separate orange shapes of a picture between the words and the right edge.
func orange(t *testing.T, data []byte) int {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	if b.Dx() != width || b.Dy() != height {
		t.Fatalf("the picture is %v", b)
	}
	is := func(x, y int) bool {
		r, g, bl, _ := img.At(x, y).RGBA()
		return r>>8 > 0xf8 && g>>8 > 0x60 && g>>8 < 0x76 && bl>>8 < 0x42
	}
	seen, n := map[[2]int]bool{}, 0
	for x := b.Dx() / 2; x < b.Dx(); x += 2 {
		for y := 0; y < b.Dy(); y += 2 {
			if !is(x, y) || seen[[2]int{x, y}] {
				continue
			}
			size, todo := 0, [][2]int{{x, y}}
			seen[todo[0]] = true
			for len(todo) > 0 {
				p := todo[len(todo)-1]
				todo = todo[:len(todo)-1]
				size++
				for _, q := range [][2]int{{p[0] + 2, p[1]}, {p[0] - 2, p[1]}, {p[0], p[1] + 2}, {p[0], p[1] - 2}} {
					if q[0] < b.Dx() && q[0] >= 0 && q[1] >= 0 && q[1] < b.Dy() && !seen[q] && is(q[0], q[1]) {
						seen[q] = true
						todo = append(todo, q)
					}
				}
			}
			if size > 20 {
				n++
			}
		}
	}
	return n
}

func drawn(t *testing.T, p Net) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := Draw(&b, p); err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("PICTURES"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, strconv.Itoa(p.Caught)+".png"), b.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return b.Bytes()
}

// The picture claims one filled mesh for each catch, so it is counted.
func TestAMeshIsFilledForEachCatch(t *testing.T) {
	for _, n := range []int{1, 2, 3, 7, 27, 110, Most, 1432} {
		p := Net{Caught: n, Under: "leftovers caught in 7 days", Then: "19 sent home · 3 done · 4 dropped"}
		if n == 27 {
			p.Caption = "Неделя one, José"
		}
		if got := orange(t, drawn(t, p)); got != min(n, Most) {
			t.Errorf("%d caught, and %d meshes are filled", n, got)
		}
	}
}

func TestTheSameNumbersGiveTheSamePicture(t *testing.T) {
	p := Net{Caught: 5, Under: "leftovers caught in 7 days"}
	if !bytes.Equal(drawn(t, p), drawn(t, p)) {
		t.Error("two pictures of the same numbers differ")
	}
}

func TestStrange(t *testing.T) {
	for caption, want := range map[string]string{"A week of José & Нина, №5": "", "nice 🎣": "🎣", "今週": "今"} {
		if got := Strange(caption); got != want {
			t.Errorf("Strange(%q) = %q, want %q", caption, got, want)
		}
	}
}
