package server

// The subscription page's map draws the world's real coastlines and borders
// (Natural Earth 1:50m, the same as the panel's live map), clipped to the
// region the visitor's routes need and simplified for that zoom, so the page
// carries a few kilobytes of geography instead of the whole world.

import (
	_ "embed"
	"math"
	"strconv"
	"strings"
	"sync"
)

//go:embed world/land.path
var worldLandPath string

//go:embed world/borders.path
var worldBordersPath string

// The frame of web/src/lib/world.ts (scripts/worldgen): the world without
// Antarctica in the Natural Earth projection, 1000×500.
const (
	worldW, worldH = 1000.0, 500.0
	worldScale     = 183.5571
	worldTX        = 500.0
	worldTY        = 286.7586
)

// neXY is the Natural Earth projection into that frame (toXY in world.ts).
func neXY(lon, lat float64) (float64, float64) {
	l, p := lon*math.Pi/180, lat*math.Pi/180
	p2 := p * p
	p4 := p2 * p2
	x := l * (0.8707 - 0.131979*p2 + p4*(-0.013791+p4*(0.003971*p2-0.001529*p4)))
	y := p * (1.007226 + p2*(0.015085+p4*(-0.044475+0.028874*p2-0.005916*p4)))
	return worldTX + x*worldScale, worldTY - y*worldScale
}

type wpt struct{ x, y float64 }

var world struct {
	once          sync.Once
	land, borders [][]wpt
	mu            sync.Mutex
	cache         map[[4]float64][2]string
}

func worldShapes() {
	world.once.Do(func() {
		world.land = parseRings(worldLandPath)
		world.borders = parseRings(worldBordersPath)
		world.cache = map[[4]float64][2]string{}
	})
}

// parseRings reads a path of M, L and Z commands (as world.ts writes them).
func parseRings(d string) [][]wpt {
	var out [][]wpt
	for _, part := range strings.Split(strings.TrimSpace(d), "M") {
		part = strings.TrimSuffix(strings.TrimSpace(part), "Z")
		if part == "" {
			continue
		}
		var ring []wpt
		for _, p := range strings.Split(part, "L") {
			i := strings.IndexByte(p, ',')
			if i < 0 {
				continue
			}
			x, e1 := strconv.ParseFloat(p[:i], 64)
			y, e2 := strconv.ParseFloat(p[i+1:], 64)
			if e1 == nil && e2 == nil {
				ring = append(ring, wpt{x, y})
			}
		}
		if len(ring) > 1 {
			out = append(out, ring)
		}
	}
	return out
}

// routeClip is the part of the world the page's map may show around pts
// (frame units): their box with air, at least square and 160 units wide so a
// lone point keeps its surroundings, wide enough for a wide map, and snapped
// to a 20-unit grid so it stays the same while the points barely move.
func routeClip(pts []wpt) [4]float64 {
	if len(pts) == 0 {
		x, y := neXY(51.4, 35.7) // Tehran
		pts = []wpt{{x, y}}
	}
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range pts {
		x0, y0, x1, y1 = math.Min(x0, p.x), math.Min(y0, p.y), math.Max(x1, p.x), math.Max(y1, p.y)
	}
	const air = 16.0
	cx, cy := (x0+x1)/2, (y0+y1)/2
	hw := math.Max(math.Max((x1-x0)/2+air, ((y1-y0)/2+air)*2.4), 80)
	hh := math.Max((y1-y0)/2+air, hw)
	snap := func(v float64, up bool) float64 {
		if up {
			return math.Ceil(v/20) * 20
		}
		return math.Floor(v/20) * 20
	}
	r := [4]float64{snap(cx-hw, false), snap(cy-hh, false), snap(cx+hw, true), snap(cy+hh, true)}
	r[0], r[1] = math.Max(0, r[0]), math.Max(0, r[1])
	r[2], r[3] = math.Min(worldW, r[2]), math.Min(worldH, r[3])
	return r
}

// worldIn is the land (closed rings) and the borders (lines) inside r, as
// path data, simplified to about a fifth of a pixel at the widest the page
// draws r. Kept per region: the same few regions serve every visitor.
func worldIn(r [4]float64) (land, borders string) {
	worldShapes()
	world.mu.Lock()
	if v, ok := world.cache[r]; ok {
		world.mu.Unlock()
		return v[0], v[1]
	}
	world.mu.Unlock()
	tol := (r[2] - r[0]) / 1600
	var lb, bb strings.Builder
	for _, ring := range world.land {
		if !boxHits(ring, r) {
			continue
		}
		pts := ring
		if !boxInside(ring, r) {
			pts = clipPoly(ring, r)
		}
		pts = simplifyDP(pts, tol)
		if len(pts) < 3 || ringTiny(pts, tol*4) {
			continue
		}
		writePath(&lb, pts, true)
	}
	for _, line := range world.borders {
		if !boxHits(line, r) {
			continue
		}
		for _, part := range clipLine(line, r) {
			part = simplifyDP(part, tol)
			if len(part) > 1 {
				writePath(&bb, part, false)
			}
		}
	}
	land, borders = lb.String(), bb.String()
	world.mu.Lock()
	if len(world.cache) > 64 {
		world.cache = map[[4]float64][2]string{}
	}
	world.cache[r] = [2]string{land, borders}
	world.mu.Unlock()
	return land, borders
}

func ringBox(pts []wpt) (x0, y0, x1, y1 float64) {
	x0, y0, x1, y1 = math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range pts {
		x0, y0, x1, y1 = math.Min(x0, p.x), math.Min(y0, p.y), math.Max(x1, p.x), math.Max(y1, p.y)
	}
	return
}

func boxHits(pts []wpt, r [4]float64) bool {
	x0, y0, x1, y1 := ringBox(pts)
	return x1 >= r[0] && x0 <= r[2] && y1 >= r[1] && y0 <= r[3]
}

func boxInside(pts []wpt, r [4]float64) bool {
	x0, y0, x1, y1 := ringBox(pts)
	return x0 >= r[0] && x1 <= r[2] && y0 >= r[1] && y1 <= r[3]
}

func ringTiny(pts []wpt, min float64) bool {
	x0, y0, x1, y1 := ringBox(pts)
	return x1-x0 < min && y1-y0 < min
}

// clipPoly cuts a closed ring to the rectangle (Sutherland–Hodgman); filled,
// the result covers exactly the part of the ring inside it.
func clipPoly(pts []wpt, r [4]float64) []wpt {
	type side struct {
		in  func(wpt) bool
		cut func(a, b wpt) wpt
	}
	atX := func(x float64) func(a, b wpt) wpt {
		return func(a, b wpt) wpt { t := (x - a.x) / (b.x - a.x); return wpt{x, a.y + t*(b.y-a.y)} }
	}
	atY := func(y float64) func(a, b wpt) wpt {
		return func(a, b wpt) wpt { t := (y - a.y) / (b.y - a.y); return wpt{a.x + t*(b.x-a.x), y} }
	}
	sides := []side{
		{func(p wpt) bool { return p.x >= r[0] }, atX(r[0])},
		{func(p wpt) bool { return p.x <= r[2] }, atX(r[2])},
		{func(p wpt) bool { return p.y >= r[1] }, atY(r[1])},
		{func(p wpt) bool { return p.y <= r[3] }, atY(r[3])},
	}
	out := pts
	for _, s := range sides {
		if len(out) == 0 {
			break
		}
		in := out
		out = nil
		prev := in[len(in)-1]
		for _, cur := range in {
			switch {
			case s.in(cur):
				if !s.in(prev) {
					out = append(out, s.cut(prev, cur))
				}
				out = append(out, cur)
			case s.in(prev):
				out = append(out, s.cut(prev, cur))
			}
			prev = cur
		}
	}
	return out
}

// clipLine cuts an open line to the rectangle (Liang–Barsky), in pieces.
func clipLine(pts []wpt, r [4]float64) [][]wpt {
	var out [][]wpt
	var cur []wpt
	flush := func() {
		if len(cur) > 1 {
			out = append(out, cur)
		}
		cur = nil
	}
	for i := 1; i < len(pts); i++ {
		a, b, ok := clipSeg(pts[i-1], pts[i], r)
		if !ok {
			flush()
			continue
		}
		if len(cur) == 0 || cur[len(cur)-1] != a {
			flush()
			cur = []wpt{a}
		}
		cur = append(cur, b)
	}
	flush()
	return out
}

func clipSeg(a, b wpt, r [4]float64) (wpt, wpt, bool) {
	t0, t1 := 0.0, 1.0
	dx, dy := b.x-a.x, b.y-a.y
	for _, c := range [4][2]float64{{-dx, a.x - r[0]}, {dx, r[2] - a.x}, {-dy, a.y - r[1]}, {dy, r[3] - a.y}} {
		p, q := c[0], c[1]
		if p == 0 {
			if q < 0 {
				return a, b, false
			}
			continue
		}
		t := q / p
		if p < 0 {
			if t > t1 {
				return a, b, false
			}
			t0 = math.Max(t0, t)
		} else {
			if t < t0 {
				return a, b, false
			}
			t1 = math.Min(t1, t)
		}
	}
	return wpt{a.x + t0*dx, a.y + t0*dy}, wpt{a.x + t1*dx, a.y + t1*dy}, true
}

// simplifyDP drops points closer than tol to the line of their neighbours
// (Douglas–Peucker), keeping both ends.
func simplifyDP(pts []wpt, tol float64) []wpt {
	if len(pts) < 3 || tol <= 0 {
		return pts
	}
	keep := make([]bool, len(pts))
	keep[0], keep[len(pts)-1] = true, true
	stack := [][2]int{{0, len(pts) - 1}}
	t2 := tol * tol
	for len(stack) > 0 {
		s := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		a, b := pts[s[0]], pts[s[1]]
		best, bi := 0.0, -1
		for i := s[0] + 1; i < s[1]; i++ {
			if d := segDist2(pts[i], a, b); d > best {
				best, bi = d, i
			}
		}
		if bi >= 0 && best > t2 {
			keep[bi] = true
			stack = append(stack, [2]int{s[0], bi}, [2]int{bi, s[1]})
		}
	}
	out := make([]wpt, 0, len(pts)/2+2)
	for i, k := range keep {
		if k {
			out = append(out, pts[i])
		}
	}
	return out
}

func segDist2(p, a, b wpt) float64 {
	dx, dy := b.x-a.x, b.y-a.y
	l := dx*dx + dy*dy
	t := 0.0
	if l > 0 {
		t = math.Max(0, math.Min(1, ((p.x-a.x)*dx+(p.y-a.y)*dy)/l))
	}
	ex, ey := a.x+t*dx-p.x, a.y+t*dy-p.y
	return ex*ex + ey*ey
}

// writePath writes pts as path data: the first point absolute, the rest as
// steps from it (tenths of a unit, so the steps add up without drift).
func writePath(b *strings.Builder, pts []wpt, closed bool) {
	px, py := int(math.Round(pts[0].x*10)), int(math.Round(pts[0].y*10))
	b.WriteString("M")
	b.WriteString(tenths(px))
	b.WriteByte(',')
	b.WriteString(tenths(py))
	b.WriteByte('l')
	first := true
	for _, p := range pts[1:] {
		x, y := int(math.Round(p.x*10)), int(math.Round(p.y*10))
		if x == px && y == py {
			continue
		}
		if !first {
			b.WriteByte(' ')
		}
		first = false
		b.WriteString(tenths(x - px))
		b.WriteByte(',')
		b.WriteString(tenths(y - py))
		px, py = x, y
	}
	if first { // every point fell on the first: nothing to draw
		s := b.String()
		cut := strings.LastIndexByte(s, 'M')
		b.Reset()
		b.WriteString(s[:cut])
		return
	}
	if closed {
		b.WriteByte('z')
	}
}

// tenths writes v/10 shortly: 12 is "1.2", -3 is "-.3", 40 is "4".
func tenths(v int) string {
	neg := v < 0
	if neg {
		v = -v
	}
	s := strconv.Itoa(v / 10)
	if d := v % 10; d != 0 {
		if s == "0" {
			s = ""
		}
		s += "." + strconv.Itoa(d)
	}
	if neg {
		return "-" + s
	}
	return s
}
