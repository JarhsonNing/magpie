//go:build ignore

// BitTunnel icon generator.
// Draws BitTunnel's "Quantum Portal & Bit-Stream" mark across every platform
// surface from magpie.svg (64px+) and magpie-small.svg (<64px & menu bar):
//   - tray / tray-flap / tray-loop: monochrome template silhouette + animation frames
//   - app / win / win-ico: full-color obsidian-indigo squircle with glowing
//     indigo-to-cyan perspective tunnel arches and an ice-white bit-spearhead
//   - pwa: high-contrast monochrome mark on white for dynamic PWA accent tinting
package main

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
)

var (
	//go:embed magpie.svg
	fullSVG string
	//go:embed magpie-small.svg
	smallSVG string
)

func main() {
	var img image.Image
	switch {
	case len(os.Args) == 3 && os.Args[1] == "tray":
		img = tray()
	case len(os.Args) == 3 && os.Args[1] == "tray-flap":
		if err := trayFlap(os.Args[2], 44); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	case len(os.Args) == 4 && os.Args[1] == "tray-flap":
		n, _ := strconv.Atoi(os.Args[3])
		if err := trayFlap(os.Args[2], n); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	case len(os.Args) == 3 && os.Args[1] == "tray-loop":
		if err := trayFrames(os.Args[2], "loop", 44, loopFrames, 0, loopWing, loopTail, loopBob); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	case len(os.Args) == 3 && os.Args[1] == "tray-linux":
		for _, size := range []int{16, 20, 22, 24, 32, 40, 44, 48, 64} {
			file, err := os.Create(fmt.Sprintf("%s/bird-%d.png", os.Args[2], size))
			if err == nil {
				err = png.Encode(file, glyph(size))
				if closeErr := file.Close(); err == nil {
					err = closeErr
				}
			}
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
		}
		return
	case len(os.Args) == 4 && os.Args[1] == "glyph":
		n, _ := strconv.Atoi(os.Args[2])
		img = glyph(n)
	case len(os.Args) == 4 && (os.Args[1] == "app" || os.Args[1] == "app-dark"):
		n, _ := strconv.Atoi(os.Args[2])
		img = app(n)
	case len(os.Args) == 4 && os.Args[1] == "win":
		n, _ := strconv.Atoi(os.Args[2])
		img = win(n)
	case len(os.Args) == 4 && os.Args[1] == "pwa":
		n, _ := strconv.Atoi(os.Args[2])
		img = pwa(n)
	case len(os.Args) == 3 && os.Args[1] == "win-ico":
		if err := winICO(os.Args[2], trayICOSizes); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	default:
		fmt.Fprintln(os.Stderr, "usage: gen.go tray <out.png> | gen.go app|win|pwa|glyph <size> <out.png> | gen.go win-ico <out.ico>")
		os.Exit(2)
	}
	f, err := os.Create(os.Args[len(os.Args)-1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

const trayK = 0.8

func tray() image.Image {
	const S = 44
	off := S / 2 * (1 - trayK)
	cov := coverage(parse(smallSVG), S, 8, trayK, off, off)
	img := image.NewNRGBA(image.Rect(0, 0, S, S))
	for i, a := range cov {
		img.SetNRGBA(i%S, i/S, color.NRGBA{0, 0, 0, uint8(a*255 + 0.5)})
	}
	return img
}

const (
	flapSecs  = 0.9
	flapEvery = 0.03
	clipBody  = "M0 0L44 0L44 44L0 44Z M5.61 27.43L17.44 21.14L20.16 26.26L8.33 32.55Z M18.28 21.02L27.29 16.24L24.58 13.26L38.49 13.23L30.68 24.74L29.73 20.83L20.72 25.62Z"
	clipTail  = "M5.61 27.43L17.44 21.14L20.16 26.26L8.33 32.55Z"
	clipWing  = "M18.28 21.02L27.29 16.24L24.58 13.26L38.49 13.23L30.68 24.74L29.73 20.83L20.72 25.62Z"
)

type key struct{ at, deg float64 }

var (
	wingKeys              = []key{{0, 0}, {.12, 10}, {.26, -3}, {.40, 8}, {.56, -2}, {.72, 3}, {1, 0}}
	tailKeys              = []key{{0, 0}, {.18, 16}, {.36, -7}, {.54, 9}, {.72, -3}, {.86, 2}, {1, 0}}
	bobKeys               = []key{{0, 0}, {.18, -4}, {.40, 2}, {.62, -1}, {1, 0}}
	loopWing              = []key{{0, 0}, {.32, 18}, {.68, -6}, {1, 0}}
	loopTail              = []key{{0, 0}, {.38, 10}, {.74, -4}, {1, 0}}
	loopBob               = []key{{0, 0}, {.32, -3}, {.72, 1}, {1, 0}}
	wingAt, tailAt, bobAt = [2]float64{30, 19.8}, [2]float64{14, 22}, [2]float64{26, 38}
)

const loopFrames = 12

func trayFlap(dir string, S int) error {
	return trayFrames(dir, "flap", S, int(math.Round(flapSecs/flapEvery)), 1, wingKeys, tailKeys, bobKeys)
}

func trayFrames(dir, name string, S, n, from int, wingK, tailK, bobK []key) error {
	mark := parse(smallSVG)
	body, tail, wing := parse(` d="`+clipBody+`"`), parse(` d="`+clipTail+`"`), parse(` d="`+clipWing+`"`)
	const ss = 8
	k := float64(S) / 44
	for f := from; f < n; f++ {
		t := float64(f) / float64(n)
		bob, tl, wg := keyed(bobK, t), keyed(tailK, t), keyed(wingK, t)
		m := func(rings [][][2]float64, at [2]float64, deg float64) []bool {
			moved := make([][][2]float64, len(rings))
			for i, r := range rings {
				moved[i] = make([][2]float64, len(r))
				for j, p := range r {
					q := turn(turn(p, at, deg), bobAt, bob)
					moved[i][j] = [2]float64{22 + (q[0]-22)*trayK, 22 + (q[1]-22)*trayK}
				}
			}
			return mask(moved, S*ss, k*ss)
		}
		pieces := [][2][]bool{
			{m(mark, tailAt, 0), m(body, tailAt, 0)},
			{m(mark, tailAt, tl), m(tail, tailAt, tl)},
			{m(mark, wingAt, wg), m(wing, wingAt, wg)},
		}
		N := S * ss
		img := image.NewNRGBA(image.Rect(0, 0, S, S))
		for py := 0; py < S; py++ {
			for px := 0; px < S; px++ {
				hit := 0
				for sy := 0; sy < ss; sy++ {
					for sx := 0; sx < ss; sx++ {
						i := (py*ss+sy)*N + px*ss + sx
						for _, pc := range pieces {
							if pc[0][i] && pc[1][i] {
								hit++
								break
							}
						}
					}
				}
				img.SetNRGBA(px, py, color.NRGBA{0, 0, 0, uint8(float64(hit)/(ss*ss)*255 + 0.5)})
			}
		}
		out, err := os.Create(fmt.Sprintf("%s/%s-%02d.png", dir, name, f))
		if err != nil {
			return err
		}
		err = png.Encode(out, img)
		out.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func keyed(ks []key, t float64) float64 {
	for i := 1; i < len(ks); i++ {
		if t <= ks[i].at {
			a, b := ks[i-1], ks[i]
			return a.deg + (b.deg-a.deg)*ease((t-a.at)/(b.at-a.at))
		}
	}
	return ks[len(ks)-1].deg
}

func ease(x float64) float64 {
	bez := func(u, p1, p2 float64) float64 { return 3*u*(1-u)*(1-u)*p1 + 3*u*u*(1-u)*p2 + u*u*u }
	lo, hi := 0.0, 1.0
	for range 40 {
		m := (lo + hi) / 2
		if bez(m, .3, .3) < x {
			lo = m
		} else {
			hi = m
		}
	}
	return bez((lo+hi)/2, 0, 1)
}

func turn(p, o [2]float64, deg float64) [2]float64 {
	a := deg * math.Pi / 180
	s, c := math.Sin(a), math.Cos(a)
	dx, dy := p[0]-o[0], p[1]-o[1]
	return [2]float64{o[0] + dx*c - dy*s, o[1] + dx*s + dy*c}
}

func mask(rings [][][2]float64, n int, k float64) []bool {
	out := make([]bool, n*n)
	var xs []float64
	for y := 0; y < n; y++ {
		v := (float64(y) + 0.5) / k
		xs = xs[:0]
		for _, r := range rings {
			for i, j := 0, len(r)-1; i < len(r); j, i = i, i+1 {
				a, b := r[j], r[i]
				if (a[1] > v) != (b[1] > v) {
					xs = append(xs, (a[0]+(v-a[1])*(b[0]-a[0])/(b[1]-a[1]))*k)
				}
			}
		}
		sort.Float64s(xs)
		for i := 0; i+1 < len(xs); i += 2 {
			lo := int(math.Max(0, math.Ceil(xs[i]-0.5)))
			hi := int(math.Min(float64(n), math.Ceil(xs[i+1]-0.5)))
			for x := lo; x < hi; x++ {
				out[y*n+x] = true
			}
		}
	}
	return out
}

func glyph(n int) image.Image {
	S := float64(n)
	k := S * 0.8 / 44
	o := S/2 - 22*k
	cov := coverage(parse(fullSVG), n, 4, k, o, o)
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	for i, a := range cov {
		img.SetNRGBA(i%n, i/n, color.NRGBA{0, 0, 0, uint8(a*255 + 0.5)})
	}
	return img
}

func app(n int) image.Image {
	S := float64(n)
	inset := S * 0.1
	return colorTile(n, inset, (S-2*inset)*0.225)
}

func win(n int) image.Image {
	inset := float64(n / 32)
	return colorTile(n, inset, (float64(n)-2*inset)*0.2)
}

// pwa draws pure black ink on a pure white square for PWA accent re-tinting (webappmark.go).
func pwa(n int) image.Image {
	S := float64(n)
	k := S * 0.78 / 44
	o := S/2 - 22*k
	cov := coverage(parse(fullSVG), n, 4, k, o, o)
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			a := cov[y*n+x]
			g := uint8(255*(1-a) + 0.5)
			img.SetNRGBA(x, y, color.NRGBA{g, g, g, 255})
		}
	}
	return img
}

func lerp(a, b, t float64) float64 {
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return a + (b-a)*t
}

func mix3(a, b [3]float64, t float64) [3]float64 {
	return [3]float64{lerp(a[0], b[0], t), lerp(a[1], b[1], t), lerp(a[2], b[2], t)}
}

// colorTile renders BitTunnel's signature obsidian-indigo squircle with
// multi-layer gradient tunnel arches, cyan bit-blocks, and ice-white spearhead.
func colorTile(n int, inset, radius float64) image.Image {
	S := float64(n)
	side := S - 2*inset
	k := side * 0.80 / 44
	o := inset + side/2 - 22*k
	ss := 4
	if n <= 64 {
		ss = 8
	}

	shape := fullSVG
	if n < 64 {
		shape = smallSVG
	}
	allRings := parse(shape)
	// Partition subpaths by region using clipWing (spearhead) and clipTail (bits):
	// fullSVG has 7 rings (2 outer, 2 inner, 1 spear, 2 bits); smallSVG has 5 (2 outer, 1 spear, 2 bits).
	var outerRings, innerRings, spearRings, bitRings [][][2]float64
	if len(allRings) >= 7 {
		outerRings = allRings[0:2]
		innerRings = allRings[2:4]
		spearRings = allRings[4:5]
		bitRings = allRings[5:7]
	} else if len(allRings) >= 5 {
		outerRings = allRings[0:2]
		spearRings = allRings[2:3]
		bitRings = allRings[3:5]
	} else {
		outerRings = allRings
	}

	covOuter := coverage(outerRings, n, ss, k, o, o)
	var covInner []float64
	if len(innerRings) > 0 {
		covInner = coverage(innerRings, n, ss, k, o, o)
	}
	covSpear := coverage(spearRings, n, ss, k, o, o)
	covBits := coverage(bitRings, n, ss, k, o, o)

	bgTop := [3]float64{11, 17, 36} // #0B1124
	bgMid := [3]float64{19, 29, 61} // #131D3D
	bgBot := [3]float64{9, 13, 28}  // #090D1C
	glowCyan := [3]float64{56, 189, 248}
	glowIndigo := [3]float64{99, 102, 241}

	archStart := [3]float64{99, 102, 241} // #6366F1
	archMid := [3]float64{96, 165, 250}   // #60A5FA
	archEnd := [3]float64{56, 189, 248}   // #38BDF8

	ribStart := [3]float64{129, 140, 248} // #818CF8
	ribEnd := [3]float64{103, 232, 249}   // #67E8F9

	bitCol := [3]float64{147, 197, 253}     // #93C5FD
	spearStart := [3]float64{186, 230, 253} // #BAE6FD
	spearEnd := [3]float64{255, 255, 255}   // #FFFFFF

	borderW := math.Max(1.0, side*0.008)
	img := image.NewNRGBA(image.Rect(0, 0, n, n))

	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			var tile, innerTile float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					fx := float64(x) + (float64(sx)+0.5)/float64(ss)
					fy := float64(y) + (float64(sy)+0.5)/float64(ss)
					if roundRect(fx, fy, inset, inset, side, side, radius) {
						tile++
						if n >= 48 && roundRect(fx, fy, inset+borderW, inset+borderW, side-2*borderW, side-2*borderW, math.Max(0, radius-borderW)) {
							innerTile++
						}
					}
				}
			}
			if tile == 0 {
				continue
			}

			u := (float64(x) + 0.5 - inset) / side
			v := (float64(y) + 0.5 - inset) / side
			diag := (u + v) * 0.5

			var col [3]float64
			if diag < 0.52 {
				col = mix3(bgTop, bgMid, diag/0.52)
			} else {
				col = mix3(bgMid, bgBot, (diag-0.52)/0.48)
			}

			// Radial ambient core glow
			dist := math.Hypot(u-0.52, v-0.48) / 0.48
			if dist < 1.0 {
				w := (1.0 - dist) * (1.0 - dist)
				col = mix3(col, glowIndigo, w*0.22)
				if dist < 0.65 {
					w2 := (1.0 - dist/0.65)
					col = mix3(col, glowCyan, w2*w2*0.28)
				}
			}

			// Subtle glassmorphic inner rim on larger icons
			if n >= 48 {
				rimCov := (tile - innerTile) / tile
				if rimCov > 0 {
					rimInk := mix3([3]float64{255, 255, 255}, [3]float64{96, 165, 250}, v)
					rimAlpha := lerp(0.24, 0.12, v) * rimCov
					col = mix3(col, rimInk, rimAlpha)
				}
			}

			// Gradient parameter along -28° stream axis (bottom-left -> top-right)
			axisT := (u*0.883 + (1.0-v)*0.469) / 1.352

			if a := covOuter[y*n+x]; a > 0 {
				var ac [3]float64
				if axisT < 0.55 {
					ac = mix3(archStart, archMid, axisT/0.55)
				} else {
					ac = mix3(archMid, archEnd, (axisT-0.55)/0.45)
				}
				col = mix3(col, ac, math.Min(1, a))
			}

			if covInner != nil {
				if a := covInner[y*n+x]; a > 0 {
					rc := mix3(ribStart, ribEnd, axisT)
					col = mix3(col, rc, math.Min(1, a)*0.84)
				}
			}

			if a := covBits[y*n+x]; a > 0 {
				col = mix3(col, bitCol, math.Min(1, a))
			}

			if a := covSpear[y*n+x]; a > 0 {
				sc := mix3(spearStart, spearEnd, math.Min(1, math.Max(0, (axisT-0.35)/0.55)))
				col = mix3(col, sc, math.Min(1, a))
			}

			clamp8 := func(v float64) uint8 {
				if v < 0 {
					return 0
				}
				if v > 255 {
					return 255
				}
				return uint8(v + 0.5)
			}
			img.SetNRGBA(x, y, color.NRGBA{
				R: clamp8(col[0]),
				G: clamp8(col[1]),
				B: clamp8(col[2]),
				A: uint8(tile/float64(ss*ss)*255 + 0.5),
			})
		}
	}
	return img
}

var trayICOSizes = []int{16, 20, 24, 32, 40, 48, 64}

func winICO(out string, sizes []int) error {
	var pngs [][]byte
	for _, n := range sizes {
		var b bytes.Buffer
		if err := png.Encode(&b, win(n)); err != nil {
			return err
		}
		pngs = append(pngs, b.Bytes())
	}
	var ico bytes.Buffer
	le := binary.LittleEndian
	ico.Write(le.AppendUint16(le.AppendUint16(le.AppendUint16(nil, 0), 1), uint16(len(sizes))))
	at := 6 + 16*len(sizes)
	for i, n := range sizes {
		d := byte(n)
		if n >= 256 {
			d = 0
		}
		e := []byte{d, d, 0, 0}
		e = le.AppendUint16(e, 1)
		e = le.AppendUint16(e, 32)
		e = le.AppendUint32(e, uint32(len(pngs[i])))
		e = le.AppendUint32(e, uint32(at))
		ico.Write(e)
		at += len(pngs[i])
	}
	for _, p := range pngs {
		ico.Write(p)
	}
	return os.WriteFile(out, ico.Bytes(), 0o644)
}

func coverage(rings [][][2]float64, n, ss int, k, ox, oy float64) []float64 {
	cov := make([]float64, n*n)
	per := 1 / float64(ss*ss)
	var xs []float64
	for y := 0; y < n*ss; y++ {
		v := ((float64(y)+0.5)/float64(ss) - oy) / k
		xs = xs[:0]
		for _, r := range rings {
			for i, j := 0, len(r)-1; i < len(r); j, i = i, i+1 {
				a, b := r[j], r[i]
				if (a[1] > v) != (b[1] > v) {
					u := a[0] + (v-a[1])*(b[0]-a[0])/(b[1]-a[1])
					xs = append(xs, (u*k+ox)*float64(ss))
				}
			}
		}
		sort.Float64s(xs)
		row := cov[(y/ss)*n:][:n]
		for i := 0; i+1 < len(xs); i += 2 {
			lo := int(math.Max(0, math.Ceil(xs[i]-0.5)))
			hi := int(math.Min(float64(n*ss), math.Ceil(xs[i+1]-0.5)))
			for x := lo; x < hi; x++ {
				row[x/ss] += per
			}
		}
	}
	return cov
}

func parse(svg string) [][][2]float64 {
	d := svg[strings.Index(svg, ` d="`)+4:]
	d = d[:strings.IndexByte(d, '"')]
	f := strings.Fields(strings.NewReplacer("M", " M ", "L", " L ", "C", " C ", "Z", " Z ").Replace(d))
	num := func(i int) float64 { x, _ := strconv.ParseFloat(f[i], 64); return x }
	var rings [][][2]float64
	var pts [][2]float64
	cmd := ""
	for i := 0; i < len(f); {
		if c := f[i]; c == "M" || c == "L" || c == "C" || c == "Z" {
			cmd = c
			i++
		}
		switch cmd {
		case "M", "L":
			if cmd == "M" && len(pts) > 0 {
				rings, pts = append(rings, pts), nil
			}
			pts = append(pts, [2]float64{num(i), num(i + 1)})
			i += 2
			cmd = "L"
		case "C":
			p := pts[len(pts)-1]
			c := [8]float64{p[0], p[1], num(i), num(i + 1), num(i + 2), num(i + 3), num(i + 4), num(i + 5)}
			for s := 1; s <= 8; s++ {
				t := float64(s) / 8
				m := 1 - t
				pts = append(pts, [2]float64{
					m*m*m*c[0] + 3*m*m*t*c[2] + 3*m*t*t*c[4] + t*t*t*c[6],
					m*m*m*c[1] + 3*m*m*t*c[3] + 3*m*t*t*c[5] + t*t*t*c[7],
				})
			}
			i += 6
		case "Z":
			if len(pts) > 0 {
				rings, pts = append(rings, pts), nil
			}
		}
	}
	if len(pts) > 0 {
		rings = append(rings, pts)
	}
	return rings
}

func roundRect(px, py, x, y, w, h, r float64) bool {
	if px < x || py < y || px > x+w || py > y+h {
		return false
	}
	cx := math.Max(x+r, math.Min(px, x+w-r))
	cy := math.Max(y+r, math.Min(py, y+h-r))
	return math.Hypot(px-cx, py-cy) <= r
}
