package scene

import (
	"image"
	"image/color"
	"math"
	"slices"
	"sort"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/garment"
)

// The sailor collar of rebuilt clothing is drawn as vector art: its outline is read off the concept views, smoothed, and each of its vertices given its distance from the outline's outer edge, which a one-dimensional texture of the collar's colour and stripes is mapped along. The stripes stay sharp at any texel density of the model's atlas, and run parallel to the edge on the front lapels and the back flap alike.
const (
	// collarReach is how far below the neck the collar's outline is looked for.
	collarReach = 0.3
	// collarFill is the widest gap of another colour inside the collar's outline, a stripe, that the outline closes over.
	collarFill = 0.007
	// collarOut is how far outside the collar's outline a triangle may lie and still be drawn with it, so the collar's edge falls inside triangles rather than along their ragged edges.
	collarOut = 0.008
	// collarBandLo and collarBandHi are the distances from the outer edge the collar's texture spans, outside the outline below zero.
	collarBandLo = -0.012
	collarBandHi = 0.06
	// collarSub is how many pieces each edge of the collar's triangles is split in.
	collarSub = 3
)

// collarStripesDefault are the stripes, from and to a distance from the outer edge in metres, when the concept's cannot be read.
var collarStripesDefault = [][2]float64{{0.010, 0.016}, {0.022, 0.028}}

// collarField is the sailor collar's outline in one concept view: each pixel's signed distance from the collar's outer edge in metres, positive on the collar, over the box it was found in.
type collarField struct {
	cv           *conceptView
	x0, y0, w, h int
	d            []float64
	// low is the world height of the outline's lowest point.
	low float64
}

// at is the signed distance at world point p, bilinear between pixels, false outside the field's box.
func (f *collarField) at(p [3]float64) (float64, bool) {
	u, v, _ := f.cv.fr.pixel(p, 1)
	x, y := u-0.5-float64(f.x0), v-0.5-float64(f.y0)
	ix, iy := int(math.Floor(x)), int(math.Floor(y))
	if ix < 0 || iy < 0 || ix+1 >= f.w || iy+1 >= f.h {
		return 0, false
	}
	tx, ty := x-float64(ix), y-float64(iy)
	g := func(i, j int) float64 { return f.d[(iy+j)*f.w+ix+i] }
	return (g(0, 0)*(1-tx)+g(1, 0)*tx)*(1-ty) + (g(0, 1)*(1-tx)+g(1, 1)*tx)*ty, true
}

// newCollarField finds the collar in view cv: the cyan clothing touching the neck below neck, closed over its stripes and smoothed, and the distance of every pixel from its outer edge, the part of its outline facing down or out to the sides, not the neckline nor the lapels' inner edges. axis is the body's middle in world X. It returns nil when the view shows no collar.
func newCollarField(cv *conceptView, neck, axis float64) *collarField {
	S := cv.fr.S
	if S <= 0 {
		return nil
	}
	_, top, _ := cv.fr.pixel([3]float64{axis, neck, 0}, 1)
	_, bot, _ := cv.fr.pixel([3]float64{axis, neck - collarReach, 0}, 1)
	cu, _, _ := cv.fr.pixel([3]float64{axis, 0, 0}, 1)
	half := 0.3 / S
	x0, x1 := max(int(cu-half), 0), min(int(cu+half), cv.w-1)
	y0, y1 := max(int(top), 0), min(int(bot), cv.h-1)
	w, h := x1-x0+1, y1-y0+1
	if w < 8 || h < 8 {
		return nil
	}
	b := cv.img.Bounds()
	cyan := make([]bool, w*h)
	for y := range h {
		for x := range w {
			i := (y0+y)*cv.w + x0 + x
			if !cv.fg.Bits[i] || cv.skin.Bits[i] {
				continue
			}
			r, g, bb, _ := cv.img.At(b.Min.X+x0+x, b.Min.Y+y0+y).RGBA()
			cyan[y*w+x] = isCyan(srgbLab([3]float64{float64(r) / 65535, float64(g) / 65535, float64(bb) / 65535}))
		}
	}
	// Close over the stripes first, so the bands of collar they part are one piece; then the collar is the cyan pieces with the most pixels just under the neck.
	r := int(math.Ceil(collarFill / S))
	cyan = erodeMask(dilateMask(cyan, w, h, r), w, h, r)
	comp := make([]int32, w*h)
	for i := range comp {
		comp[i] = -1
	}
	nearNeck := int(0.08 / S)
	best, bestN := int32(-1), 0
	var next int32
	near := map[int32]int{}
	for s := range cyan {
		if !cyan[s] || comp[s] >= 0 {
			continue
		}
		queue := []int{s}
		comp[s] = next
		n := 0
		for q := 0; q < len(queue); q++ {
			i := queue[q]
			if i/w < nearNeck {
				n++
			}
			x, y := i%w, i/w
			for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
				xx, yy := x+d[0], y+d[1]
				if xx >= 0 && yy >= 0 && xx < w && yy < h && cyan[yy*w+xx] && comp[yy*w+xx] < 0 {
					comp[yy*w+xx] = next
					queue = append(queue, yy*w+xx)
				}
			}
		}
		near[next] = n
		if n > bestN {
			best, bestN = next, n
		}
		next++
	}
	if best < 0 || float64(bestN)*S*S < 4e-4 {
		return nil
	}
	// Lapels parted by a brooch are pieces of their own: every piece about as near the neck as the most is the collar.
	mask := make([]bool, w*h)
	for i, c := range comp {
		mask[i] = c >= 0 && 3*near[c] >= bestN
	}
	// Fill what the collar encloses, then smooth the outline.
	mask = fillHoles(mask, w, h)
	soft := make([]float64, w*h)
	for i, m := range mask {
		if m {
			soft[i] = 1
		}
	}
	rb := max(1, int(math.Round(0.002/S)))
	soft = boxBlur(boxBlur(soft, w, h, rb), w, h, rb)
	low := math.Inf(1)
	for i := range mask {
		mask[i] = soft[i] >= 0.5
		if mask[i] {
			if _, wy := cv.fr.world(float64(x0+i%w)+0.5, float64(y0+i/w)+0.5, 1); wy < low {
				low = wy
			}
		}
	}
	// The outer edge: outline pixels whose outward normal, down the soft mask's slope, points down or away from the middle, and not toward it: the lapels' inner edges under a brooch carry no stripes.
	edge := make([]bool, w*h)
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			i := y*w + x
			if !mask[i] || (mask[i-1] && mask[i+1] && mask[i-w] && mask[i+w]) {
				continue
			}
			gx, gy := soft[i+1]-soft[i-1], soft[i+w]-soft[i-w]
			l := math.Hypot(gx, gy)
			if l == 0 {
				continue
			}
			nx, ny := -gx/l, -gy/l
			side := 1.0
			if float64(x0+x)+0.5 < cu {
				side = -1
			}
			edge[i] = (ny > 0.35 || nx*side > 0.35) && nx*side > -0.3
		}
	}
	if !slices.Contains(edge, true) {
		return nil
	}
	toEdge := distanceTransform(edge, w, h)
	toMask := distanceTransform(mask, w, h)
	f := &collarField{cv: cv, x0: x0, y0: y0, w: w, h: h, d: make([]float64, w*h), low: low}
	for i := range f.d {
		if mask[i] {
			f.d[i] = toEdge[i] * S
		} else {
			f.d[i] = -toMask[i] * S
		}
	}
	return f
}

// stripes reads the collar's light stripes off its view along the middle of its outer edge: where, from the edge in, the concept's pixels turn pale and back, the median over the columns about axis that cross the same number of stripes. It returns nil when none read alike.
func (f *collarField) stripes(axis float64) [][2]float64 {
	cv := f.cv
	S := cv.fr.S
	cu, _, _ := cv.fr.pixel([3]float64{axis, 0, 0}, 1)
	b := cv.img.Bounds()
	byCount := map[int][][][2]float64{}
	for dx := -int(0.03 / S); dx <= int(0.03/S); dx++ {
		x := int(cu) + dx - f.x0
		if x < 0 || x >= f.w {
			continue
		}
		// From the lowest collar pixel of the column up.
		yb := -1
		for y := f.h - 1; y >= 0; y-- {
			if f.d[y*f.w+x] > 0 {
				yb = y
				break
			}
		}
		if yb < 0 {
			continue
		}
		var runs [][2]float64
		in := false
		for y := yb; y >= 0; y-- {
			d := f.d[y*f.w+x]
			if d > 0.045 {
				break
			}
			r, g, bb, _ := cv.img.At(b.Min.X+f.x0+x, b.Min.Y+f.y0+y).RGBA()
			pale := isPale(srgbLab([3]float64{float64(r) / 65535, float64(g) / 65535, float64(bb) / 65535}))
			switch {
			case pale && !in:
				runs = append(runs, [2]float64{d, d})
				in = true
			case pale:
				runs[len(runs)-1][1] = d
			default:
				in = false
			}
		}
		// Runs a pixel or two thin are noise along the edge, not stripes.
		runs = slices.DeleteFunc(runs, func(r [2]float64) bool { return r[1]-r[0] < 1.5*S })
		if len(runs) > 0 && len(runs) <= 3 {
			byCount[len(runs)] = append(byCount[len(runs)], runs)
		}
	}
	bestK, bestN := 0, 0
	for k, rs := range byCount {
		if len(rs) > bestN || (len(rs) == bestN && k < bestK) {
			bestK, bestN = k, len(rs)
		}
	}
	if bestN < 5 {
		return nil
	}
	out := make([][2]float64, bestK)
	for k := range out {
		var lo, hi []float64
		for _, rs := range byCount[bestK] {
			lo, hi = append(lo, rs[k][0]), append(hi, rs[k][1])
		}
		// Widen by half a pixel each side: the runs are of pixel centres.
		out[k] = [2]float64{math.Max(0, medianOf(lo)-S/2), medianOf(hi) + S/2}
	}
	sort.Slice(out, func(a, b int) bool { return out[a][0] < out[b][0] })
	return out
}

// collarTexture is the collar's texture along U, from collarBandLo to collarBandHi from its outer edge: outside below the edge, the collar's colour above it with the stripes over it in trim, each edge antialiased.
func collarTexture(outside, collar, trim color.NRGBA, stripes [][2]float64) image.Image {
	const w, h = 1024, 2
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	const ss = 8
	for x := range w {
		var acc [3]float64
		for s := range ss {
			d := collarBandLo + (float64(x)+(float64(s)+0.5)/ss)/w*(collarBandHi-collarBandLo)
			c := collar
			if d < 0 {
				c = outside
			} else {
				for _, st := range stripes {
					if d >= st[0] && d < st[1] {
						c = trim
					}
				}
			}
			acc[0] += float64(c.R) / ss
			acc[1] += float64(c.G) / ss
			acc[2] += float64(c.B) / ss
		}
		for y := range h {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(math.Round(acc[0])), G: uint8(math.Round(acc[1])), B: uint8(math.Round(acc[2])), A: 255})
		}
	}
	return img
}

// collarU is a corner's U on collarTexture at distance d from the outer edge, kept off the texture's ends so it never wraps.
func collarU(d float64) float32 {
	return float32(math.Min(0.998, math.Max(0.002, (d-collarBandLo)/(collarBandHi-collarBandLo))))
}

func dilateMask(m []bool, w, h, r int) []bool {
	out := make([]bool, len(m))
	for y := range h {
		for x := range w {
			if !m[y*w+x] {
				continue
			}
			for dy := -r; dy <= r; dy++ {
				for dx := -r; dx <= r; dx++ {
					xx, yy := x+dx, y+dy
					if dx*dx+dy*dy <= r*r && xx >= 0 && yy >= 0 && xx < w && yy < h {
						out[yy*w+xx] = true
					}
				}
			}
		}
	}
	return out
}

func erodeMask(m []bool, w, h, r int) []bool {
	inv := make([]bool, len(m))
	for i, v := range m {
		inv[i] = !v
	}
	inv = dilateMask(inv, w, h, r)
	for i, v := range inv {
		inv[i] = !v
	}
	return inv
}

// fillHoles sets the pixels of m the outside of its box cannot reach without crossing it.
func fillHoles(m []bool, w, h int) []bool {
	seen := make([]bool, len(m))
	var queue []int
	for i := range m {
		x, y := i%w, i/w
		if !m[i] && (x == 0 || y == 0 || x == w-1 || y == h-1) {
			seen[i] = true
			queue = append(queue, i)
		}
	}
	for q := 0; q < len(queue); q++ {
		i := queue[q]
		x, y := i%w, i/w
		for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
			xx, yy := x+d[0], y+d[1]
			if xx >= 0 && yy >= 0 && xx < w && yy < h && !m[yy*w+xx] && !seen[yy*w+xx] {
				seen[yy*w+xx] = true
				queue = append(queue, yy*w+xx)
			}
		}
	}
	out := make([]bool, len(m))
	for i := range m {
		out[i] = m[i] || !seen[i]
	}
	return out
}

// boxBlur averages v over the (2r+1)² box round each pixel, clamped to the image.
func boxBlur(v []float64, w, h, r int) []float64 {
	tmp := make([]float64, len(v))
	for y := range h {
		for x := range w {
			s, n := 0.0, 0
			for dx := -r; dx <= r; dx++ {
				if xx := x + dx; xx >= 0 && xx < w {
					s += v[y*w+xx]
					n++
				}
			}
			tmp[y*w+x] = s / float64(n)
		}
	}
	out := make([]float64, len(v))
	for y := range h {
		for x := range w {
			s, n := 0.0, 0
			for dy := -r; dy <= r; dy++ {
				if yy := y + dy; yy >= 0 && yy < h {
					s += tmp[yy*w+x]
					n++
				}
			}
			out[y*w+x] = s / float64(n)
		}
	}
	return out
}

// distanceTransform is each pixel's Euclidean distance in pixels to the nearest set pixel of seed, by Felzenszwalb and Huttenlocher's separable transform; +Inf with none set.
func distanceTransform(seed []bool, w, h int) []float64 {
	const inf = 1e20
	f := make([]float64, len(seed))
	for i, s := range seed {
		if !s {
			f[i] = inf
		}
	}
	line := func(get func(int) float64, set func(int, float64), n int) {
		v := make([]int, n)
		z := make([]float64, n+1)
		g := make([]float64, n)
		for q := range n {
			g[q] = get(q)
		}
		k := 0
		v[0], z[0], z[1] = 0, -inf, inf
		for q := 1; q < n; q++ {
			s := ((g[q] + float64(q*q)) - (g[v[k]] + float64(v[k]*v[k]))) / float64(2*q-2*v[k])
			for s <= z[k] {
				k--
				s = ((g[q] + float64(q*q)) - (g[v[k]] + float64(v[k]*v[k]))) / float64(2*q-2*v[k])
			}
			k++
			v[k], z[k], z[k+1] = q, s, inf
		}
		k = 0
		for q := range n {
			for z[k+1] < float64(q) {
				k++
			}
			d := float64(q - v[k])
			set(q, d*d+g[v[k]])
		}
	}
	for x := range w {
		line(func(q int) float64 { return f[q*w+x] }, func(q int, d float64) { f[q*w+x] = d }, h)
	}
	for y := range h {
		line(func(q int) float64 { return f[y*w+q] }, func(q int, d float64) { f[y*w+q] = d }, w)
	}
	out := make([]float64, len(f))
	for i, d := range f {
		if d >= inf/2 {
			out[i] = math.Inf(1)
		} else {
			out[i] = math.Sqrt(d)
		}
	}
	return out
}

// clothSplit is a set of a cloth part's triangles drawn apart from it in a material of their own, each corner with its own UV.
type clothSplit struct {
	pi   int
	tris []int
	uv   [][3][2]float32
	mat  garment.Material
	// sheer draws it with the outfit's sheer pieces.
	sheer bool
	// sub, above 1, splits each triangle's edges in sub, and uvAt gives the UV at each new corner, triangle ti's point p in world space.
	sub  int
	uvAt func(ti int, p [3]float64) [2]float32
}

// drawCollar finds the sailor collar of cloth part ci in the views and splits it off as a clothSplit drawn with collarTexture: every triangle not above the neck within collarOut of the collar's outline, each corner's distance from the outer edge read in the view that shows the triangle, or the one it faces. The collar's colour is the region most of the outline covers and the colour outside it the region just outside; labels are set to them, and the cyan specks near the collar outside its outline take the outside's colour. It returns the triangles split off, nil without a collar.
func drawCollar(parts []mvPart, ci int, tris [][3]int, views []*conceptView, neck float64, label []int, area []float64, centre [][3]float64, above []bool, flat []color.NRGBA, trim color.NRGBA, rep *ClothReport) map[int]bool {
	mp := &parts[ci]
	m := &mp.d.Parts[mp.pi].Mesh
	var axis float64
	for _, p := range mp.world {
		axis += p[0] / float64(len(mp.world))
	}
	var fields []*collarField
	var stripes [][2]float64
	for _, cv := range views {
		f := newCollarField(cv, neck, axis)
		fields = append(fields, f)
		if f != nil && cv.fr.Back {
			stripes = f.stripes(axis)
		}
	}
	if !slices.ContainsFunc(fields, func(f *collarField) bool { return f != nil }) {
		return nil
	}
	if stripes == nil {
		stripes = collarStripesDefault
	}
	low := math.Inf(1)
	for _, f := range fields {
		if f != nil {
			low = math.Min(low, f.low)
		}
	}
	// Which view shows each triangle.
	shown := make([][]bool, len(views))
	for k, cv := range views {
		if fields[k] == nil {
			continue
		}
		shown[k] = make([]bool, len(tris))
		for _, ti := range clothView(parts, ci, tris, cv) {
			if ti >= 0 {
				shown[k][ti] = true
			}
		}
	}
	w := mp.world
	dist := make([][3]float64, len(tris))
	ok := make([]bool, len(tris))
	view := make([]int, len(tris))
	for ti, t := range tris {
		if above[ti] || centre[ti][1] < low-0.02 {
			continue
		}
		pick := -1
		for k := range views {
			if shown[k] != nil && shown[k][ti] {
				pick = k
				break
			}
		}
		if pick < 0 {
			n := cross3(sub3(w[t[1]], w[t[0]]), sub3(w[t[2]], w[t[0]]))
			for k, cv := range views {
				if fields[k] != nil && (n[2] >= 0) != cv.fr.Back {
					pick = k
				}
			}
		}
		if pick < 0 {
			continue
		}
		ok[ti] = true
		view[ti] = pick
		for j, v := range t {
			d, in := fields[pick].at(w[v])
			if !in {
				ok[ti] = false
				break
			}
			dist[ti][j] = d
		}
	}
	// The collar's colour and the colour outside it, by area.
	inA, outA := map[int]float64{}, map[int]float64{}
	for ti := range tris {
		if !ok[ti] {
			continue
		}
		d := (dist[ti][0] + dist[ti][1] + dist[ti][2]) / 3
		switch {
		case d > 0.005:
			inA[label[ti]] += area[ti]
		case d < -0.003 && d > -0.02:
			outA[label[ti]] += area[ti]
		}
	}
	most := func(m map[int]float64) int {
		best, bw := -1, 0.0
		for k, v := range m {
			if v > bw || (v == bw && k < best) {
				best, bw = k, v
			}
		}
		return best
	}
	in, out := most(inA), most(outA)
	if in < 0 || out < 0 || in == out {
		return nil
	}
	img := collarTexture(flat[out], flat[in], trim, stripes)
	// Each triangle is split finer, so the stripes follow the outline's distance closely rather than a line across a whole triangle of the reconstruction.
	sp := clothSplit{pi: ci, mat: garment.Material{Name: "Collar", Color: [3]float64{1, 1, 1}, Alpha: 1, Texture: img, Outline: 1}, sub: collarSub}
	sp.uvAt = func(ti int, p [3]float64) [2]float32 {
		d, in := fields[view[ti]].at(p)
		if !in {
			d = collarBandLo
		}
		return [2]float32{collarU(d), 0.5}
	}
	split := map[int]bool{}
	for ti := range tris {
		if !ok[ti] {
			continue
		}
		dmax := math.Max(dist[ti][0], math.Max(dist[ti][1], dist[ti][2]))
		d := (dist[ti][0] + dist[ti][1] + dist[ti][2]) / 3
		switch {
		case dmax > -collarOut:
			split[ti] = true
			sp.tris = append(sp.tris, ti)
			var uv [3][2]float32
			for j := range 3 {
				uv[j] = [2]float32{collarU(dist[ti][j]), 0.5}
			}
			sp.uv = append(sp.uv, uv)
			if d > 0 {
				label[ti] = in
			} else {
				label[ti] = out
			}
		case label[ti] == in && d > -0.03:
			label[ti] = out
		}
	}
	_ = m
	if len(sp.tris) == 0 {
		return nil
	}
	rep.splits = append(rep.splits, sp)
	rep.Collar = &ClothCollar{Triangles: len(sp.tris), Stripes: stripes}
	return split
}

// ClothCollar is the sailor collar the rebuild drew as vector art.
type ClothCollar struct {
	Triangles int `json:"triangles"`
	// Stripes are the stripes' spans from the collar's outer edge, in metres.
	Stripes [][2]float64 `json:"stripes"`
}

// collarSmooth is how many rounds of Taubin smoothing the collar's surface takes: the reconstruction ripples it, which bends the stripes into zigzags seen from above.
const collarSmooth = 15

// smoothCollar smooths the surface of the collar inside its outline in place by Taubin's shrink-free smoothing over the welded surface, its outline and the clothing round it holding still. It returns how many vertices moved.
func (r *ClothReport) smoothCollar(parts []mvPart) int {
	moved := 0
	for _, sp := range r.splits {
		if sp.mat.Name != "Collar" {
			continue
		}
		mp := &parts[sp.pi]
		tris := clothTris(mp)
		w := weldPoints(mp.world)
		inside := map[int]bool{}
		edge := map[int]bool{}
		for k, ti := range sp.tris {
			for j, v := range tris[ti] {
				if sp.uv[k][j][0] > collarU(0.003) {
					inside[w[v]] = true
				} else {
					edge[w[v]] = true
				}
			}
		}
		// Collar vertices on a triangle outside the collar hold still too.
		inCollar := map[int]bool{}
		for _, ti := range sp.tris {
			inCollar[ti] = true
		}
		for ti, t := range tris {
			if !inCollar[ti] {
				for _, v := range t {
					edge[w[v]] = true
				}
			}
		}
		var free []int
		for v := range inside {
			if !edge[v] {
				free = append(free, v)
			}
		}
		slices.Sort(free)
		moved += relaxWelded(mp, w, tris, free, collarSmooth)
	}
	return moved
}

// relaxWelded smooths the welded vertices free of part mp by rounds of Taubin smoothing, a shrinking step toward the neighbours' mean and an inflating one away, so folds and ripples go while the surface keeps its size; the other vertices hold still. It writes the result to the part's world and mesh positions and returns how many vertices moved.
func relaxWelded(mp *mvPart, w []int, tris [][3]int, free []int, rounds int) int {
	if len(free) == 0 {
		return 0
	}
	inv, ok := mp.d.Node.WorldMatrix().Inverse()
	if !ok {
		return 0
	}
	nb := map[int]map[int]bool{}
	for _, t := range tris {
		for k := range 3 {
			a, b := w[t[k]], w[t[(k+1)%3]]
			for _, e := range [2][2]int{{a, b}, {b, a}} {
				if nb[e[0]] == nil {
					nb[e[0]] = map[int]bool{}
				}
				nb[e[0]][e[1]] = true
			}
		}
	}
	pos := map[int][3]float64{}
	for v, p := range mp.world {
		pos[w[v]] = p
	}
	step := func(f float64) {
		next := make(map[int][3]float64, len(free))
		for _, v := range free {
			var mean [3]float64
			for u := range nb[v] {
				mean = add3(mean, pos[u])
			}
			if k := len(nb[v]); k > 0 {
				mean = scale3(mean, 1/float64(k))
				next[v] = add3(pos[v], scale3(sub3(mean, pos[v]), f))
			}
		}
		for v, p := range next {
			pos[v] = p
		}
	}
	for range rounds {
		step(0.5)
		step(-0.53)
	}
	m := &mp.d.Parts[mp.pi].Mesh
	n := 0
	for v := range mp.world {
		if q := pos[w[v]]; q != mp.world[v] {
			mp.world[v] = q
			m.Positions[v] = inv.TransformPoint(v32(q))
			n++
		}
	}
	if n > 0 {
		smoothClothNormals(mp)
	}
	return n
}
