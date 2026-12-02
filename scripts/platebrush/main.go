// Command platebrush draws the membership plate's material for the
// subscription page (and anything else that wants the same metal):
//
//	plate-brushed.jpg  brushed graphite, 640×320, tiles in both directions
//	plate-bevel.png    a machined platinum chamfer lit from the top start
//	                   corner, as a 9-slice frame (192×192, slice 48 = 24px)
//
// Both are generated, not photographed: the same seed always draws the same
// pixels. Run from the repository root:
//
//	go run ./scripts/platebrush -out web/public/brand
package main

import (
	"flag"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"log"
	"math"
	"math/rand"
	"os"
	"path/filepath"
)

func main() {
	out := flag.String("out", "web/public/brand", "folder to write into")
	flag.Parse()
	if err := brushed(filepath.Join(*out, "plate-brushed.jpg")); err != nil {
		log.Fatal(err)
	}
	if err := bevel(filepath.Join(*out, "plate-bevel.png")); err != nil {
		log.Fatal(err)
	}
}

// brushed is graphite brushed in one direction: every row a slightly
// different shade, each row's grain running long along it, a little fine
// grain so the surface never bands. Blurs wrap around, so the tile repeats
// without a seam.
func brushed(path string) error {
	const w, h = 640, 320
	rng := rand.New(rand.NewSource(0x0d7e7))
	gauss := func() float64 { return rng.NormFloat64() }

	// each row's own shade, softened over its neighbours
	row := make([]float64, h)
	for y := range row {
		row[y] = gauss()
	}
	row = blurWrap(row, 1, 2)

	img := image.NewGray(image.Rect(0, 0, w, h))
	line := make([]float64, w)
	for y := 0; y < h; y++ {
		for x := range line {
			line[x] = gauss()
		}
		long := blurWrap(line, 48, 3) // the grain along the stroke
		mid := blurWrap(line, 9, 2)
		for x := 0; x < w; x++ {
			v := 25.0 + // the graphite: about #191919 before the page's light falls on it
				row[y]*3.2 + long[x]*9.5 + mid[x]*2.2 + gauss()*0.9
			img.SetGray(x, y, color.Gray{Y: uint8(math.Max(0, math.Min(255, math.Round(v))))})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return jpeg.Encode(f, img, &jpeg.Options{Quality: 82})
}

// blurWrap is a box blur of radius r, passes times (close to a Gaussian),
// treating the line as a ring, normalised back to unit spread.
func blurWrap(v []float64, r, passes int) []float64 {
	n := len(v)
	cur := append([]float64(nil), v...)
	for p := 0; p < passes; p++ {
		next := make([]float64, n)
		sum := 0.0
		for i := -r; i <= r; i++ {
			sum += cur[(i+n)%n]
		}
		for i := 0; i < n; i++ {
			next[i] = sum / float64(2*r+1)
			sum += cur[(i+r+1)%n] - cur[(i-r+n)%n]
		}
		cur = next
	}
	mean, sd := 0.0, 0.0
	for _, x := range cur {
		mean += x
	}
	mean /= float64(n)
	for _, x := range cur {
		sd += (x - mean) * (x - mean)
	}
	sd = math.Sqrt(sd / float64(n))
	if sd > 0 {
		for i := range cur {
			cur[i] = (cur[i] - mean) / sd
		}
	}
	return cur
}

// bevel is a rounded frame (radius 48 at this size: the page draws it at
// half, matching its 24px corners). The outer 6 pixels are a chamfer turned
// outward and lit from the top start, platinum from shadow to highlight;
// then a dark machined step and a faint catch light; inside, nothing.
func bevel(path string) error {
	const s, r = 192, 48.0
	img := image.NewNRGBA(image.Rect(0, 0, s, s))
	half := float64(s) / 2
	lx, ly := -0.52, -0.85 // towards the light (y grows down)
	n := math.Hypot(lx, ly)
	lx, ly = lx/n, ly/n
	for py := 0; py < s; py++ {
		for px := 0; px < s; px++ {
			// 4×4 samples per pixel for clean edges
			var cr, cg, cb, ca float64
			for sy := 0; sy < 4; sy++ {
				for sx := 0; sx < 4; sx++ {
					x := float64(px) + (float64(sx)+0.5)/4 - half
					y := float64(py) + (float64(sy)+0.5)/4 - half
					d, nx, ny := roundRect(x, y, half, half, r)
					var c [4]float64
					switch {
					case d > 0:
						// outside: nothing
					case d > -6: // the chamfer
						lit := 0.5 + 0.5*(nx*lx+ny*ly)
						lit = math.Pow(lit, 1.6)
						// across the chamfer: brightest at its crest, a third of the way in
						across := 1 - math.Abs((-d)-2)/4
						t := math.Max(0, math.Min(1, lit*0.82+across*0.18))
						base := 58 + t*(236-58) // shadowed platinum to its highlight
						c = [4]float64{base, base + 2, base + 6, 255}
					case d > -7.5: // the machined step
						c = [4]float64{4, 5, 6, 0.62 * 255}
					case d > -9: // a faint catch light on the plate's edge
						c = [4]float64{255, 255, 255, 0.07 * 255}
					}
					cr += c[0] * c[3]
					cg += c[1] * c[3]
					cb += c[2] * c[3]
					ca += c[3]
				}
			}
			if ca == 0 {
				continue
			}
			img.SetNRGBA(px, py, color.NRGBA{uint8(math.Round(cr / ca)), uint8(math.Round(cg / ca)), uint8(math.Round(cb / ca)), uint8(math.Round(ca / 16))})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(f, img)
}

// roundRect is the signed distance from (x, y) to a rounded rectangle centred
// on the origin (negative inside) and the outward normal there.
func roundRect(x, y, hw, hh, r float64) (d, nx, ny float64) {
	qx, qy := math.Abs(x)-(hw-r), math.Abs(y)-(hh-r)
	sx, sy := math.Copysign(1, x), math.Copysign(1, y)
	if qx > 0 && qy > 0 { // a corner
		l := math.Hypot(qx, qy)
		return l - r, sx * qx / l, sy * qy / l
	}
	if qx > qy {
		return qx - r, sx, 0
	}
	return qy - r, 0, sy
}
