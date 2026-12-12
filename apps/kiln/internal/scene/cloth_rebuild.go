package scene

import (
	"image"
	"image/color"
	"math"
	"slices"
	"sort"

	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/scenemodel"
)

// ClothFromMesh rebuilds the generated model's own clothing as clean cel clothing: its surface freed of shards and smoothly shaded, its texture redrawn in flat region colours with the light trim, such as stripes and wave borders, kept as clean lines.
const ClothFromMesh = "mesh"

// ClothReport is what rebuilding the clothing did.
type ClothReport struct {
	// Dropped counts the shard triangles removed.
	Dropped int `json:"dropped"`
	// Regions are the flat colours the clothing was redrawn in, with the triangles each covers.
	Regions []ClothRegion `json:"regions"`
	// SkinOnCloth counts the model's skin triangles showing through the clothing's folds that were given its colours.
	SkinOnCloth int `json:"skinOnCloth"`
	// Trim is the colour of the light trim lines.
	Trim string `json:"trim"`
	// Collar is the sailor collar drawn as vector art, when the views show one.
	Collar *ClothCollar `json:"collar,omitempty"`
	// Accessories counts the model's own triangles the library's accessories replaced.
	Accessories int `json:"accessories"`
	// Sheer counts the overskirt's triangles drawn apart as a sheer piece.
	Sheer int `json:"sheer"`
	// Flattened counts the vertices standing out under the brooch pressed back onto the clothing.
	Flattened int `json:"flattened"`
	// labels holds each cloth part's triangles' regions, -1 where a triangle keeps its texture; swatches holds where in the atlas each region's flat colour is drawn alone, or nil.
	labels   map[int][]int
	swatches map[int][][]float32
	// whites holds each cloth part's lightest region's colour, sRGB.
	whites map[int][3]float64
	// splits are the triangles drawn apart from their parts.
	splits []clothSplit
}

// ClothRegion is one flat colour of the rebuilt clothing.
type ClothRegion struct {
	Colour    string `json:"colour"`
	Triangles int    `json:"triangles"`
}

const (
	// clothShardArea is the area below which a separate piece of the clothing is a shard of the reconstruction, not a part of the design: the smallest real piece, a bracelet bead strand, is several times larger.
	clothShardArea = 5e-4
	// clothRegions is how many flat colours the clothing is drawn in.
	clothRegions = 7
	// clothIslandArea is the area below which a patch of one colour inside another is noise and takes its neighbours' colour.
	clothIslandArea = 2.5e-3
)

// rebuildCloth rebuilds every cloth part in place, in the concept views' colours when there are views. Pieces above neck, such as hair the reconstruction counted as clothing, keep their texture; the skirt lies between waist and knee, its wave band below hips.
func rebuildCloth(parts []mvPart, views []*conceptView, neck, waist, hips, knee float64) *ClothReport {
	rep := &ClothReport{}
	skin := srgbLab(skinColour(parts))
	for i := range parts {
		mp := &parts[i]
		p := &mp.d.Parts[mp.pi]
		if mp.kind != "cloth" || len(p.Mesh.UVs) != len(p.Mesh.Positions) || p.Material.BaseColorTexture == nil || p.Material.BaseColorTexture.Image == nil {
			continue
		}
		rep.Dropped += dropClothShards(mp)
		smoothClothNormals(mp)
		redrawCloth(parts, i, views, neck, waist, hips, knee, skin, rep)
	}
	return rep
}

// clothTris lists a part's triangles.
func clothTris(mp *mvPart) [][3]int {
	var out [][3]int
	forTris(*mp, func(a, b, c int) { out = append(out, [3]int{a, b, c}) })
	return out
}

func setClothTris(mp *mvPart, tris [][3]int) {
	m := &mp.d.Parts[mp.pi].Mesh
	idx := make([]uint32, 0, 3*len(tris))
	for _, t := range tris {
		idx = append(idx, uint32(t[0]), uint32(t[1]), uint32(t[2]))
	}
	m.Indices = idx
}

func triArea3(a, b, c [3]float64) float64 {
	u := sub3(b, a)
	v := sub3(c, a)
	x := cross3(u, v)
	return 0.5 * math.Sqrt(dot3(x, x))
}

// dropClothShards removes the separate pieces smaller than clothShardArea, returning how many triangles went.
func dropClothShards(mp *mvPart) int {
	tris := clothTris(mp)
	w := weldPoints(mp.world)
	u := newIntUnionFind(len(w))
	for _, t := range tris {
		u.join(w[t[0]], w[t[1]])
		u.join(w[t[1]], w[t[2]])
	}
	area := map[int]float64{}
	for _, t := range tris {
		area[u.find(w[t[0]])] += triArea3(mp.world[t[0]], mp.world[t[1]], mp.world[t[2]])
	}
	kept := tris[:0]
	n := 0
	for _, t := range tris {
		if area[u.find(w[t[0]])] < clothShardArea {
			n++
			continue
		}
		kept = append(kept, t)
	}
	setClothTris(mp, kept)
	return n
}

// smoothClothNormals gives the clothing smooth normals over its welded surface, seams and all. Its positions stay: moving the surface even a millimetre, as smoothing it does, lets it pass into the body, the hair and the skin left on it in motion, which the reconstruction's own surface does not.
func smoothClothNormals(mp *mvPart) {
	m := &mp.d.Parts[mp.pi].Mesh
	w := weldPoints(mp.world)
	acc := map[int][3]float64{}
	for _, t := range clothTris(mp) {
		a, b, c := m.Positions[t[0]], m.Positions[t[1]], m.Positions[t[2]]
		n := cross3([3]float64{float64(b.X - a.X), float64(b.Y - a.Y), float64(b.Z - a.Z)}, [3]float64{float64(c.X - a.X), float64(c.Y - a.Y), float64(c.Z - a.Z)})
		for _, v := range t {
			s := acc[w[v]]
			acc[w[v]] = [3]float64{s[0] + n[0], s[1] + n[1], s[2] + n[2]}
		}
	}
	if len(m.Normals) != len(m.Positions) {
		m.Normals = make([]math3d.Vec3, len(m.Positions))
	}
	for i := range m.Normals {
		n, ok := acc[w[i]]
		l := math.Sqrt(dot3(n, n))
		if !ok || l == 0 {
			continue
		}
		m.Normals[i] = math3d.Vec3{X: float32(n[0] / l), Y: float32(n[1] / l), Z: float32(n[2] / l)}
	}
}

// clothLab is a colour in Oklab.
type clothLab = [3]float64

func srgbLab(c [3]float64) clothLab {
	return linearToOklab([3]float64{srgbToLinear(c[0]), srgbToLinear(c[1]), srgbToLinear(c[2])})
}

func labSRGB(c clothLab) [3]float64 {
	l := oklabToLinear(c)
	return [3]float64{linearToSRGB(clamp01(l[0])), linearToSRGB(clamp01(l[1])), linearToSRGB(clamp01(l[2]))}
}

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

// labDist weighs hue and chroma above lightness: the reconstruction's texture bakes light and shade into lightness, which is not the design.
func labDist(a, b clothLab) float64 {
	dl, da, db := (a[0]-b[0])*0.25, a[1]-b[1], a[2]-b[2]
	return dl*dl + da*da + db*db
}

// clothView is one concept view's z-buffer of the model's parts at the view's resolution: the cloth triangle each pixel shows, or -1 for another part or none.
func clothView(parts []mvPart, ci int, tris [][3]int, cv *conceptView) []int32 {
	depth := make([]float64, cv.w*cv.h)
	id := make([]int32, cv.w*cv.h)
	for i := range depth {
		depth[i] = math.Inf(-1)
		id[i] = -1
	}
	draw := func(a, b, c [3]float64, l int32) {
		ax, ay, az := cv.fr.pixel(a, 1)
		bx, by, bz := cv.fr.pixel(b, 1)
		cx, cy, cz := cv.fr.pixel(c, 1)
		area := (bx-ax)*(cy-ay) - (by-ay)*(cx-ax)
		if math.Abs(area) < 1e-12 {
			return
		}
		x0, x1 := max(int(math.Floor(min(ax, bx, cx))), 0), min(int(math.Ceil(max(ax, bx, cx))), cv.w-1)
		y0, y1 := max(int(math.Floor(min(ay, by, cy))), 0), min(int(math.Ceil(max(ay, by, cy))), cv.h-1)
		for y := y0; y <= y1; y++ {
			py := float64(y) + 0.5
			for x := x0; x <= x1; x++ {
				px := float64(x) + 0.5
				w0 := ((bx-px)*(cy-py) - (by-py)*(cx-px)) / area
				w1 := ((cx-px)*(ay-py) - (cy-py)*(ax-px)) / area
				w2 := 1 - w0 - w1
				if w0 < 0 || w1 < 0 || w2 < 0 {
					continue
				}
				if z := w0*az + w1*bz + w2*cz; z > depth[y*cv.w+x] {
					depth[y*cv.w+x], id[y*cv.w+x] = z, l
				}
			}
		}
	}
	for pi := range parts {
		if pi == ci {
			continue
		}
		mp := parts[pi]
		forTris(mp, func(a, b, c int) { draw(mp.world[a], mp.world[b], mp.world[c], -1) })
	}
	cw := parts[ci].world
	for ti, t := range tris {
		draw(cw[t[0]], cw[t[1]], cw[t[2]], int32(ti))
	}
	return id
}

// clothViewColours reads each cloth triangle's colour off the concept views where it is the part nearest the camera and faces it: the median of those of its pixels that are foreground, not skin and not line art. seen counts the pixels, zero for a triangle no view shows.
func clothViewColours(parts []mvPart, ci int, tris [][3]int, views []*conceptView) (col []clothLab, seen []int) {
	w := parts[ci].world
	samples := make([][]clothLab, len(tris))
	for _, cv := range views {
		id := clothView(parts, ci, tris, cv)
		b := cv.img.Bounds()
		for i, ti := range id {
			if ti < 0 || !cv.fg.Bits[i] || cv.skin.Bits[i] {
				continue
			}
			t := tris[ti]
			n := cross3(sub3(w[t[1]], w[t[0]]), sub3(w[t[2]], w[t[0]]))
			if l := math.Sqrt(dot3(n, n)); l == 0 || math.Abs(n[2])/l < 0.3 {
				continue
			}
			r, g, bb, _ := cv.img.At(b.Min.X+i%cv.w, b.Min.Y+i/cv.w).RGBA()
			c := srgbLab([3]float64{float64(r) / 65535, float64(g) / 65535, float64(bb) / 65535})
			if c[0] < 0.5 {
				continue
			}
			samples[ti] = append(samples[ti], c)
		}
	}
	col = make([]clothLab, len(tris))
	seen = make([]int, len(tris))
	for ti, ss := range samples {
		if len(ss) == 0 {
			continue
		}
		var ls, as, bs []float64
		for _, c := range ss {
			ls, as, bs = append(ls, c[0]), append(as, c[1]), append(bs, c[2])
		}
		col[ti], seen[ti] = clothLab{medianOf(ls), medianOf(as), medianOf(bs)}, len(ss)
	}
	return col, seen
}

// Wave motif, in metres along the band and up from its lower edge: a line along the edge, a running wave above it and a curl at each crest, all one stroke wide.
const (
	waveLength = 0.065
	waveBase   = 0.008
	waveMid    = 0.03
	waveAmp    = 0.011
	waveStroke = 0.002
	waveSkew   = 0.75
	waveCurl   = 0.008
	waveBand   = 0.05
)

// bandOut and bandIn are how far out from and in from the wave band's surface, and bandBelow how far below its ragged lower edge, a patch of another colour may lie and still be part of the band: further out than in, as the band's pleats stand out and the petticoat lies within it below the band. Above the band's edge, where no petticoat shows, its pleats reach bandPleat in; above the wave, up to bandTop, the tier above hangs outside, so the band reaches only bandIn out.
const (
	bandOut   = 0.06
	bandIn    = 0.01
	bandPleat = 0.03
	bandBelow = 0.03
	bandTop   = 0.1
)

// chartStretch is how many times the clothing's median a chart's median texel span is when the chart is stretched too far to hold more than one colour or the wave.
const chartStretch = 2.5

// waveDist is how far band point (s, d), its arc length along the band and its height above the band's lower edge, lies from the wave motif's strokes, in metres: a line along the edge, and above it a breaking wave whose crests lean forward, each curling over into a spiral. It is +Inf outside the band.
func waveDist(s, d, length float64) float64 {
	if d < -waveBand/4 || d > waveBand {
		return math.Inf(1)
	}
	best := math.Abs(d - waveBase)
	// The crest line, skewed so each wave rises slowly and falls steeply: phase x + skew·sin x.
	k := 2 * math.Pi / length
	x := k * s
	ph := x + waveSkew*math.Sin(x)
	f := waveMid + waveAmp*math.Sin(ph)
	fp := waveAmp * math.Cos(ph) * k * (1 + waveSkew*math.Cos(x))
	at := math.Mod(s, length)
	if at < 0 {
		at += length
	}
	crest := waveCrest(length)
	// The front falls from under the curl, not from the crest: the curl takes the crest's place.
	if at < crest || at > crest+1.5*waveCurl {
		best = math.Min(best, math.Abs(d-f)/math.Sqrt(1+fp*fp))
	}
	// The curl: a spiral turning in from the crest, its radius shrinking from waveCurl to a third of it over one and a quarter turns.
	cx, cy := crest, waveMid+waveAmp-waveCurl
	for _, off := range []float64{-length, 0, length} {
		dx, dy := at-(cx+off), d-cy
		r := math.Hypot(dx, dy)
		if r > waveCurl*1.2 {
			continue
		}
		// Angle from the top of the ring, where the crest line runs into it, turning forward and down.
		a := math.Atan2(dx, dy)
		if a < 0 {
			a += 2 * math.Pi
		}
		for turn := 0.0; turn < 1.25; turn++ {
			t := (a/(2*math.Pi) + turn) / 1.25
			if t > 1 {
				break
			}
			rr := waveCurl * (1 - 2*t/3)
			best = math.Min(best, math.Abs(r-rr))
		}
	}
	return best
}

// waveCrest is the arc length within one wave of length at which the skewed crest line peaks.
func waveCrest(length float64) float64 {
	// Solve x + skew·sin x = π/2 by Newton's method.
	x := math.Pi / 2
	for i := 0; i < 8; i++ {
		x -= (x + waveSkew*math.Sin(x) - math.Pi/2) / (1 + waveSkew*math.Cos(x))
	}
	return x / (2 * math.Pi) * length
}

// redrawCloth labels each triangle with one of clothRegions flat colours, cleans the labels over the surface and redraws the part's texels in them. With concept views the colours are the concept's, read where a view sees the clothing and carried over the surface to where none does; without, they are the reconstruction's own, its baked light evened out. Light trim lines on the coloured cloth above hips are kept from the old texture, and the most saturated colour below hips carries a drawn wave band along its lower edge. Every part that shared the old texture shares the new one, so the skin the body leaves on the clothing, mapped onto the clothing's texels, takes its colours.
func redrawCloth(parts []mvPart, ci int, views []*conceptView, neck, waist, hips, knee float64, skin clothLab, rep *ClothReport) {
	mp := &parts[ci]
	p := &mp.d.Parts[mp.pi]
	m := &p.Mesh
	src := p.Material.BaseColorTexture.Image
	bnd := src.Bounds()
	W, H := bnd.Dx(), bnd.Dy()
	tris := clothTris(mp)
	w := weldPoints(mp.world)
	// rast visits the texels of triangle t of part m with their barycentric weights, the triangle wrapped into the atlas as a whole by its lowest corner, so one on the edge of the unit square stays in one piece.
	rast := func(m *render3d.Mesh, t [3]int, fn func(i int, l [3]float64)) {
		uv := [3]math3d.Vec2{m.UVs[t[0]], m.UVs[t[1]], m.UVs[t[2]]}
		fu := math.Floor(float64(min(uv[0].X, uv[1].X, uv[2].X)))
		fv := math.Floor(float64(min(uv[0].Y, uv[1].Y, uv[2].Y)))
		raw := func(v math3d.Vec2) [2]float64 {
			return [2]float64{(float64(v.X) - fu) * float64(W), (float64(v.Y) - fv) * float64(H)}
		}
		a, b, c := raw(uv[0]), raw(uv[1]), raw(uv[2])
		d := (b[1]-c[1])*(a[0]-c[0]) + (c[0]-b[0])*(a[1]-c[1])
		if d == 0 {
			return
		}
		x0 := int(math.Floor(math.Min(a[0], math.Min(b[0], c[0]))))
		x1 := int(math.Ceil(math.Max(a[0], math.Max(b[0], c[0]))))
		y0 := int(math.Floor(math.Min(a[1], math.Min(b[1], c[1]))))
		y1 := int(math.Ceil(math.Max(a[1], math.Max(b[1], c[1]))))
		for y := max(y0, 0); y <= min(y1, H-1); y++ {
			for x := max(x0, 0); x <= min(x1, W-1); x++ {
				fx, fy := float64(x)+0.5, float64(y)+0.5
				l0 := ((b[1]-c[1])*(fx-c[0]) + (c[0]-b[0])*(fy-c[1])) / d
				l1 := ((c[1]-a[1])*(fx-c[0]) + (a[0]-c[0])*(fy-c[1])) / d
				if l0 < -1e-6 || l1 < -1e-6 || 1-l0-l1 < -1e-6 {
					continue
				}
				fn(y*W+x, [3]float64{l0, l1, 1 - l0 - l1})
			}
		}
	}
	// Which cloth triangle each texel belongs to.
	owner := make([]int32, W*H)
	for i := range owner {
		owner[i] = -1
	}
	texels := make([][]int, len(tris))
	for ti, t := range tris {
		rast(m, t, func(i int, _ [3]float64) {
			owner[i] = int32(ti)
			texels[ti] = append(texels[ti], i)
		})
	}
	// A triangle too small to cover a texel centre takes the one at its centre.
	for ti, t := range tris {
		if len(texels[ti]) > 0 {
			continue
		}
		u := float64(m.UVs[t[0]].X+m.UVs[t[1]].X+m.UVs[t[2]].X) / 3
		v := float64(m.UVs[t[0]].Y+m.UVs[t[1]].Y+m.UVs[t[2]].Y) / 3
		x := min(max(int((u-math.Floor(u))*float64(W)), 0), W-1)
		y := min(max(int((v-math.Floor(v))*float64(H)), 0), H-1)
		if owner[y*W+x] < 0 {
			owner[y*W+x] = int32(ti)
			texels[ti] = append(texels[ti], y*W+x)
		}
	}
	at := func(i int) clothLab {
		r, g, b, _ := src.At(bnd.Min.X+i%W, bnd.Min.Y+i/W).RGBA()
		return srgbLab([3]float64{float64(r) / 65535, float64(g) / 65535, float64(b) / 65535})
	}
	above := make([]bool, len(tris))
	// Pieces wholly above the neck, hair the reconstruction counted as clothing, keep their texture.
	{
		u := newIntUnionFind(len(w))
		for _, t := range tris {
			u.join(w[t[0]], w[t[1]])
			u.join(w[t[1]], w[t[2]])
		}
		low := map[int]bool{}
		for _, t := range tris {
			for _, v := range t {
				if mp.world[v][1] <= neck {
					low[u.find(w[v])] = true
				}
			}
		}
		for ti, t := range tris {
			above[ti] = !low[u.find(w[t[0]])]
		}
	}
	// Each triangle's own colour: the median of its texels.
	tex := make([]clothLab, len(tris))
	area := make([]float64, len(tris))
	centre := make([][3]float64, len(tris))
	for ti, t := range tris {
		area[ti] = triArea3(mp.world[t[0]], mp.world[t[1]], mp.world[t[2]])
		for k := 0; k < 3; k++ {
			centre[ti][k] = (mp.world[t[0]][k] + mp.world[t[1]][k] + mp.world[t[2]][k]) / 3
		}
		var ls, as, bs []float64
		for _, i := range texels[ti] {
			c := at(i)
			ls, as, bs = append(ls, c[0]), append(as, c[1]), append(bs, c[2])
		}
		if len(ls) > 0 {
			tex[ti] = clothLab{medianOf(ls), medianOf(as), medianOf(bs)}
		}
	}
	// Neighbouring triangles across welded edges.
	edgeTris := map[[2]int][]int{}
	edgeKey := func(t [3]int, k int) [2]int {
		a, b := w[t[k]], w[t[(k+1)%3]]
		if a > b {
			a, b = b, a
		}
		return [2]int{a, b}
	}
	for ti, t := range tris {
		for k := 0; k < 3; k++ {
			edgeTris[edgeKey(t, k)] = append(edgeTris[edgeKey(t, k)], ti)
		}
	}
	adj := make([][]int, len(tris))
	for _, ts := range edgeTris {
		for _, a := range ts {
			for _, b := range ts {
				if a != b {
					adj[a] = append(adj[a], b)
				}
			}
		}
	}
	// The reconstruction's colours with the baked light evened out: each triangle's the area-weighted mean over its neighbourhood, a few rings wide. They are the trim's reference, and the colours themselves without views.
	evened := slices.Clone(tex)
	for it := 0; it < 3; it++ {
		next := slices.Clone(evened)
		for ti := range tris {
			var sum clothLab
			wt := 2 * area[ti]
			for j := 0; j < 3; j++ {
				sum[j] = wt * evened[ti][j]
			}
			for _, n := range adj[ti] {
				for j := 0; j < 3; j++ {
					sum[j] += area[n] * evened[n][j]
				}
				wt += area[n]
			}
			if wt > 0 {
				next[ti] = clothLab{sum[0] / wt, sum[1] / wt, sum[2] / wt}
			}
		}
		evened = next
	}
	// The colours the regions are found in, and which triangles show them.
	col := evened
	known := make([]bool, len(tris))
	for ti := range known {
		known[ti] = !above[ti]
	}
	if len(views) > 0 {
		vc, seen := clothViewColours(parts, ci, tris, views)
		shown := 0.0
		total := 0.0
		for ti := range tris {
			if !above[ti] {
				total += area[ti]
				if seen[ti] > 0 {
					shown += area[ti]
				}
			}
		}
		// The views must see a fair part of the clothing to stand for it.
		if shown > 0.2*total {
			col = vc
			for ti := range known {
				known[ti] = !above[ti] && seen[ti] > 0
			}
		}
	}
	// The flat colours: area-weighted k-means over the known triangles, seeded by farthest points from the mean.
	var cent []clothLab
	{
		var mean clothLab
		tot := 0.0
		for ti := range tris {
			if !known[ti] {
				continue
			}
			for k := 0; k < 3; k++ {
				mean[k] += area[ti] * col[ti][k]
			}
			tot += area[ti]
		}
		if tot == 0 {
			return
		}
		for k := range mean {
			mean[k] /= tot
		}
		cent = append(cent, mean)
		for len(cent) < clothRegions {
			best, bi := -1.0, -1
			for ti := range tris {
				if !known[ti] {
					continue
				}
				d := math.Inf(1)
				for _, c := range cent {
					d = math.Min(d, labDist(col[ti], c))
				}
				// Weigh by the square root of area so large flat panels seed before specks.
				if s := d * math.Sqrt(area[ti]); s > best {
					best, bi = s, ti
				}
			}
			cent = append(cent, col[bi])
		}
	}
	label := make([]int, len(tris))
	nearest := func(c clothLab) int {
		bi, bd := 0, math.Inf(1)
		for k, q := range cent {
			if d := labDist(c, q); d < bd {
				bi, bd = k, d
			}
		}
		return bi
	}
	for it := 0; it < 20; it++ {
		sum := make([]clothLab, len(cent))
		wt := make([]float64, len(cent))
		for ti := range tris {
			label[ti] = nearest(col[ti])
			if !known[ti] {
				continue
			}
			k := label[ti]
			for j := 0; j < 3; j++ {
				sum[k][j] += area[ti] * col[ti][j]
			}
			wt[k] += area[ti]
		}
		for k := range cent {
			if wt[k] > 0 {
				cent[k] = clothLab{sum[k][0] / wt[k], sum[k][1] / wt[k], sum[k][2] / wt[k]}
			}
		}
	}
	// Merge the colours that are not the design's: the near-neutral ones are white in light or shade and become the lightest of them, and those near the skin are the skin's colour on the clothing and give way to their neighbours, as the triangles no view shows take their neighbours' colours.
	chroma := func(c clothLab) float64 { return math.Hypot(c[1], c[2]) }
	{
		skinLike := func(c clothLab) bool { return math.Hypot(c[1]-skin[1], c[2]-skin[2]) < 0.035 && chroma(c) > 0.02 }
		// Neutral is not blue-green and not warm: white, or white in violet shade.
		neutral := func(c clothLab) bool { return c[1] > -0.006 && c[2] < 0.01 && !skinLike(c) }
		white := -1
		for k, c := range cent {
			if neutral(c) && (white < 0 || c[0] > cent[white][0]) {
				white = k
			}
		}
		to := make([]int, len(cent))
		for k, c := range cent {
			to[k] = k
			switch {
			case skinLike(c):
				to[k] = -1
			case white >= 0 && neutral(c):
				to[k] = white
			}
		}
		for ti := range label {
			label[ti] = to[label[ti]]
			if !known[ti] && !above[ti] {
				label[ti] = -1
			}
		}
		for changed := true; changed; {
			changed = false
			next := slices.Clone(label)
			for ti := range label {
				if label[ti] >= 0 {
					continue
				}
				votes := make([]float64, len(cent))
				for _, n := range adj[ti] {
					if label[n] >= 0 {
						votes[label[n]] += area[n]
					}
				}
				best, bv := -1, 0.0
				for k, v := range votes {
					if v > bv {
						best, bv = k, v
					}
				}
				if best >= 0 {
					next[ti] = best
					changed = true
				}
			}
			label = next
		}
		for ti := range label {
			if label[ti] < 0 {
				label[ti] = max(white, 0)
			}
		}
	}
	// Colours of one hue and chroma that differ in lightness alone are one colour in light and shade.
	{
		to := make([]int, len(cent))
		for k := range to {
			to[k] = k
		}
		for a := range cent {
			for b := 0; b < a; b++ {
				if to[b] != b {
					continue
				}
				ca, cb := chroma(cent[a]), chroma(cent[b])
				dh := math.Abs(math.Remainder(math.Atan2(cent[a][2], cent[a][1])-math.Atan2(cent[b][2], cent[b][1]), 2*math.Pi))
				if ca > 0.02 && cb > 0.02 && dh < 0.2 && math.Abs(ca-cb) < 0.012 {
					to[a] = b
					break
				}
			}
		}
		for ti := range label {
			label[ti] = to[label[ti]]
		}
	}
	// Smooth the labels: each triangle takes the colour its neighbourhood, itself counted twice, covers most of.
	for it := 0; it < 6; it++ {
		next := slices.Clone(label)
		for ti := range tris {
			votes := make([]float64, len(cent))
			votes[label[ti]] += 2 * area[ti]
			for _, n := range adj[ti] {
				votes[label[n]] += area[n]
			}
			best := label[ti]
			for k, v := range votes {
				if v > votes[best] {
					best = k
				}
			}
			next[ti] = best
		}
		label = next
	}
	// Small islands of one colour take the colour that borders them most.
	for pass := 0; pass < 3; pass++ {
		seen := make([]bool, len(tris))
		for s := range tris {
			if seen[s] {
				continue
			}
			isl := []int{s}
			seen[s] = true
			ar := 0.0
			for q := 0; q < len(isl); q++ {
				ti := isl[q]
				ar += area[ti]
				for _, n := range adj[ti] {
					if !seen[n] && label[n] == label[s] {
						seen[n] = true
						isl = append(isl, n)
					}
				}
			}
			if ar >= clothIslandArea {
				continue
			}
			border := make([]float64, len(cent))
			for _, ti := range isl {
				for _, n := range adj[ti] {
					if label[n] != label[s] {
						border[label[n]] += area[n]
					}
				}
			}
			best, bv := -1, 0.0
			for k, v := range border {
				if v > bv {
					best, bv = k, v
				}
			}
			if best >= 0 {
				for _, ti := range isl {
					label[ti] = best
				}
			}
		}
	}
	// Each region is drawn in its lit colour, the lighter of its known triangles' colours, not the mean the shade pulls down.
	{
		ls := make([][]float64, len(cent))
		for ti := range tris {
			if known[ti] {
				ls[label[ti]] = append(ls[label[ti]], col[ti][0])
			}
		}
		for k := range cent {
			if len(ls[k]) > 0 {
				sort.Float64s(ls[k])
				cent[k][0] = ls[k][len(ls[k])*7/10]
			}
		}
	}
	// The trim is the lightest, least saturated colour in use.
	trim := -1
	for k, c := range cent {
		if !slices.Contains(label, k) {
			continue
		}
		if trim < 0 || c[0]-chroma(c)*2 > cent[trim][0]-chroma(cent[trim])*2 {
			trim = k
		}
	}
	trimLab := cent[trim]
	trimLab[0] = math.Min(0.98, trimLab[0]+0.03)
	flat := make([]color.NRGBA, len(cent))
	for k, c := range cent {
		flat[k] = nrgba(labSRGB(c))
	}
	trimCol := nrgba(labSRGB(trimLab))
	// The sailor collar, drawn apart as vector art, replaces the trim read off the old texture.
	var collar map[int]bool
	if len(views) > 0 {
		collar = drawCollar(parts, ci, tris, views, neck, label, area, centre, above, flat, trimCol, rep)
	}
	// The wave band: the most saturated blue-green colour of the skirt, along its lower edge.
	wave := -1
	for ti := range tris {
		k := label[ti]
		if centre[ti][1] < hips && centre[ti][1] > knee && cent[k][1] < -0.006 && (wave < 0 || chroma(cent[k]) > chroma(cent[wave])) {
			wave = k
		}
	}
	inBand := func(ti int) bool {
		return wave >= 0 && label[ti] == wave && centre[ti][1] < hips && centre[ti][1] > knee
	}
	// The band's lower edge as a height at each angle round the body: the lowest of its lower boundary in each sector, filled across sectors without one and smoothed round the body, so the band's strokes run level rather than along the triangles' steps. A band point's height above the edge is its own height less the edge's at its angle.
	height := map[int]float64{}
	ang := map[int]float64{}
	waveLen := waveLength
	circ := 0.0
	{
		const bins = 90
		// Two rounds: the band grows over its ragged patches from the first round's edge, then the edge is found again on the whole band.
		for round := 0; round < 2 && wave >= 0; round++ {
			var lower []int
			seen := map[int]bool{}
			for ti, t := range tris {
				if !inBand(ti) {
					continue
				}
				for k := 0; k < 3; k++ {
					e := edgeKey(t, k)
					low := len(edgeTris[e]) == 1
					for _, o := range edgeTris[e] {
						if o != ti && !inBand(o) && centre[o][1] < centre[ti][1] {
							low = true
						}
					}
					for _, v := range e {
						if low && !seen[v] {
							seen[v] = true
							lower = append(lower, v)
						}
					}
				}
			}
			if len(lower) == 0 {
				wave = -1
			} else {
				var axis [2]float64
				for _, v := range lower {
					axis[0] += mp.world[v][0] / float64(len(lower))
					axis[1] += mp.world[v][2] / float64(len(lower))
				}
				theta := func(p [3]float64) float64 { return math.Atan2(p[0]-axis[0], p[2]-axis[1]) }
				bin := func(a float64) int { return min(int((a+math.Pi)/(2*math.Pi)*bins), bins-1) }
				edge := make([]float64, bins)
				for i := range edge {
					edge[i] = math.NaN()
				}
				radius := 0.0
				for _, v := range lower {
					q := mp.world[v]
					radius += math.Hypot(q[0]-axis[0], q[2]-axis[1]) / float64(len(lower))
					if b := bin(theta(q)); math.IsNaN(edge[b]) || q[1] < edge[b] {
						edge[b] = q[1]
					}
				}
				// Fill each empty sector from the nearest filled ones either side.
				filled := slices.Clone(edge)
				for i := range filled {
					if !math.IsNaN(edge[i]) {
						continue
					}
					var lv, rv float64
					ld, rd := 0, 0
					for d := 1; d < bins; d++ {
						if v := edge[(i-d+bins)%bins]; !math.IsNaN(v) {
							lv, ld = v, d
							break
						}
					}
					for d := 1; d < bins; d++ {
						if v := edge[(i+d)%bins]; !math.IsNaN(v) {
							rv, rd = v, d
							break
						}
					}
					filled[i] = (lv*float64(rd) + rv*float64(ld)) / float64(ld+rd)
				}
				// A running median takes out single sectors whose lowest point is a stray fold, then a running mean smooths the rest.
				med := make([]float64, bins)
				for i := range med {
					var win []float64
					for d := -2; d <= 2; d++ {
						win = append(win, filled[(i+d+bins)%bins])
					}
					med[i] = medianOf(win)
				}
				for i := range edge {
					sum := 0.0
					for d := -3; d <= 3; d++ {
						sum += med[(i+d+bins)%bins]
					}
					edge[i] = sum / 7
				}
				edgeAt := func(a float64) float64 {
					f := (a + math.Pi) / (2 * math.Pi) * bins
					i := int(math.Floor(f))
					t := f - float64(i)
					return edge[(i%bins+bins)%bins]*(1-t) + edge[((i+1)%bins+bins)%bins]*t
				}
				if round == 0 {
					// The band is whole: the projection leaves patches of the concept's white strokes in it, ragged along the edge. Each patch lying on the band's surface, within its height and as far out from the axis as the band at its angle, joins it, growing from the band outward.
					rads := make([][]float64, bins)
					rad := func(p [3]float64) float64 { return math.Hypot(p[0]-axis[0], p[2]-axis[1]) }
					hOf := func(ti int) float64 { return centre[ti][1] - edgeAt(theta(centre[ti])) }
					for ti := range tris {
						if inBand(ti) {
							if h := hOf(ti); h >= 0 && h <= waveBand {
								b := bin(theta(centre[ti]))
								rads[b] = append(rads[b], rad(centre[ti]))
							}
						}
					}
					bandR := make([]float64, bins)
					for i := range bandR {
						bandR[i] = math.NaN()
						if len(rads[i]) > 0 {
							bandR[i] = medianOf(rads[i])
						}
					}
					for pass := 0; pass < 200; pass++ {
						var grow []int
						for ti := range tris {
							if label[ti] == wave || above[ti] || centre[ti][1] >= hips || centre[ti][1] <= knee {
								continue
							}
							h := hOf(ti)
							if h < -bandBelow || h > bandTop {
								continue
							}
							in, out := bandIn, bandOut
							if h >= 0 {
								in = bandPleat
							}
							if h > waveBand {
								out = bandIn
							}
							r := bandR[bin(theta(centre[ti]))]
							if dr := rad(centre[ti]) - r; math.IsNaN(r) || dr > out || dr < -in {
								continue
							}
							for _, o := range adj[ti] {
								if label[o] == wave {
									grow = append(grow, ti)
									break
								}
							}
						}
						if len(grow) == 0 {
							break
						}
						for _, ti := range grow {
							label[ti] = wave
						}
					}
					// A sliver of the band's colour reaching into another region, a triangle most of whose neighbours are that region, is the projection's ragged edge and takes the region's colour, over and again.
					for pass := 0; pass < 20; pass++ {
						var flip [][2]int
						for ti := range tris {
							if label[ti] != wave || centre[ti][1] >= hips || centre[ti][1] <= knee {
								continue
							}
							count := map[int]int{}
							for _, o := range adj[ti] {
								if label[o] != wave {
									count[label[o]]++
								}
							}
							for k, n := range count {
								if 2*n > len(adj[ti]) {
									flip = append(flip, [2]int{ti, k})
								}
							}
						}
						if len(flip) == 0 {
							break
						}
						for _, f := range flip {
							label[f[0]] = f[1]
						}
					}
					// The band's colour standing far out of it is the concept's band showing through the sheer layer over it: it takes its neighbours' colour, over and again.
					for pass := 0; pass < 50; pass++ {
						changed := false
						for ti := range tris {
							if label[ti] != wave || centre[ti][1] >= hips || centre[ti][1] <= knee {
								continue
							}
							r := bandR[bin(theta(centre[ti]))]
							if math.IsNaN(r) || rad(centre[ti])-r <= bandOut {
								continue
							}
							votes := map[int]float64{}
							for _, o := range adj[ti] {
								if label[o] != wave {
									votes[label[o]] += area[o]
								}
							}
							best, bw := -1, 0.0
							for k, v := range votes {
								if v > bw || (v == bw && k < best) {
									best, bw = k, v
								}
							}
							if best >= 0 {
								label[ti] = best
								changed = true
							}
						}
						if !changed {
							break
						}
					}
					continue
				}
				for ti, t := range tris {
					if !inBand(ti) {
						continue
					}
					for _, v := range t {
						a := theta(mp.world[v])
						height[w[v]] = mp.world[v][1] - edgeAt(a)
						ang[w[v]] = a * radius
					}
				}
				// A whole number of waves round the body, so the band closes on itself.
				circ = 2 * math.Pi * radius
				waveLen = circ / math.Max(1, math.Round(circ/waveLength))
			}
		}
	}
	// A chart of the atlas stretched far longer along one direction than the rest holds a boundary between colours as a saw of texels, which the stretch draws out into long spikes. Each such chart takes the colour most of its area has, and carries no wave.
	span := make([]float64, len(tris))
	for ti, t := range tris {
		span[ti] = texelSpan(mp.world, m.UVs, t, W, H)
	}
	stretched := make([]bool, len(tris))
	{
		var spans []float64
		for ti := range tris {
			if !above[ti] && span[ti] > 0 {
				spans = append(spans, span[ti])
			}
		}
		partSpan := 0.0
		if len(spans) > 0 {
			partSpan = medianOf(spans)
		}
		uf := newIntUnionFind(len(m.Positions))
		for _, t := range tris {
			uf.join(t[0], t[1])
			uf.join(t[0], t[2])
		}
		chartSpans := map[int][]float64{}
		votes := map[int]map[int]float64{}
		for ti, t := range tris {
			if above[ti] {
				continue
			}
			c := uf.find(t[0])
			chartSpans[c] = append(chartSpans[c], span[ti])
			if votes[c] == nil {
				votes[c] = map[int]float64{}
			}
			votes[c][label[ti]] += area[ti]
		}
		for ti, t := range tris {
			c := uf.find(t[0])
			if above[ti] || medianOf(chartSpans[c]) < chartStretch*partSpan {
				continue
			}
			stretched[ti] = true
			best, bw := label[ti], 0.0
			for k, v := range votes[c] {
				if v > bw || (v == bw && k < best) {
					best, bw = k, v
				}
			}
			label[ti] = best
		}
	}
	// The overskirt is drawn apart, sheer and in one colour.
	if len(views) > 0 {
		white := -1
		for k, c := range cent {
			if slices.Contains(label, k) && (white < 0 || c[0]-2*chroma(c) > cent[white][0]-2*chroma(cent[white])) {
				white = k
			}
		}
		sheer := sheerSplit(mp, ci, tris, label, centre, area, knee, waist, wave, white, flat, rep)
		evenSkirt(tris, label, centre, sheer, inBand, knee, waist, wave, white)
	}
	// Draw: the old texture stays under every part that shares it but the clothing's texels.
	out := image.NewNRGBA(image.Rect(0, 0, W, H))
	for y := 0; y < H; y++ {
		for x := 0; x < W; x++ {
			r, g, b, a := src.At(bnd.Min.X+x, bnd.Min.Y+y).RGBA()
			i := 4 * (y*W + x)
			out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = uint8(r>>8), uint8(g>>8), uint8(b>>8), uint8(a>>8)
		}
	}
	occupied := make([]bool, W*H)
	for pi := range parts {
		q := &parts[pi].d.Parts[parts[pi].pi]
		if pi == ci || q.Material.BaseColorTexture == nil || q.Material.BaseColorTexture.Image != src || len(q.Mesh.UVs) != len(q.Mesh.Positions) {
			continue
		}
		forTris(parts[pi], func(a, b, c int) {
			rast(&q.Mesh, [3]int{a, b, c}, func(i int, _ [3]float64) { occupied[i] = true })
		})
	}
	filled := make([]bool, W*H)
	isTrim := make([]bool, W*H)
	drawn := make([]bool, W*H)
	cover := make([]float64, W*H)
	for ti, t := range tris {
		if above[ti] {
			for _, i := range texels[ti] {
				filled[i] = true
			}
			continue
		}
		k := label[ti]
		c := flat[k]
		for _, i := range texels[ti] {
			out.Pix[4*i], out.Pix[4*i+1], out.Pix[4*i+2], out.Pix[4*i+3] = c.R, c.G, c.B, 255
			filled[i] = true
		}
		switch {
		case inBand(ti):
			hs := [3]float64{}
			ok := true
			for j, v := range t {
				h, has := height[w[v]]
				if !has {
					ok = false
					break
				}
				hs[j] = h
			}
			if !ok {
				continue
			}
			a0 := ang[w[t[0]]]
			ss := [3]float64{a0, ang[w[t[1]]], ang[w[t[2]]]}
			// Unwrap the arc across the back seam.
			for j := 1; j < 3; j++ {
				if ss[j]-a0 > circ/2 {
					ss[j] -= circ
				} else if a0-ss[j] > circ/2 {
					ss[j] += circ
				}
			}
			if stretched[ti] {
				continue
			}
			// A texel's width in metres on this triangle: the strokes' edges blend over it.
			px := math.Sqrt(area[ti] / float64(max(1, len(texels[ti]))))
			rast(m, t, func(i int, l [3]float64) {
				s := l[0]*ss[0] + l[1]*ss[1] + l[2]*ss[2]
				d := l[0]*hs[0] + l[1]*hs[1] + l[2]*hs[2]
				if owner[i] == int32(ti) {
					cover[i] = math.Max(cover[i], clamp01((waveStroke-waveDist(s, d, waveLen))/px+0.5))
				}
			})
		case collar == nil && centre[ti][1] >= hips && cent[k][1] < -0.006 && chroma(cent[k]) > 0.025 && cent[k][0] < 0.82:
			ref := evened[ti]
			for _, i := range texels[ti] {
				if t := at(i); t[0] > ref[0]+0.08 && chroma(t) < 0.6*chroma(ref) {
					isTrim[i] = true
				}
			}
		}
	}
	// Clean the old texture's trim: a trim texel stays when at least two of its neighbours are trim too, so thin lines stay and specks go.
	for i := range isTrim {
		if !isTrim[i] {
			continue
		}
		x, y := i%W, i/W
		n := 0
		for dy := -1; dy <= 1; dy++ {
			for dx := -1; dx <= 1; dx++ {
				xx, yy := x+dx, y+dy
				if xx >= 0 && yy >= 0 && xx < W && yy < H && isTrim[yy*W+xx] {
					n++
				}
			}
		}
		if n >= 3 {
			drawn[i] = true
		}
	}
	for i, d := range drawn {
		if d {
			cover[i] = 1
		}
	}
	for i, c := range cover {
		if c > 0 {
			mix := func(a, b uint8) uint8 { return uint8(math.Round(float64(a)*(1-c) + float64(b)*c)) }
			out.Pix[4*i], out.Pix[4*i+1], out.Pix[4*i+2] = mix(out.Pix[4*i], trimCol.R), mix(out.Pix[4*i+1], trimCol.G), mix(out.Pix[4*i+2], trimCol.B)
		}
	}
	// A swatch of each region's colour in a free block of the atlas, side by side, for the skin kept on the clothing to read as one flat colour.
	const sw = 16
	var free []int
	for by := 0; by+sw <= H && len(free) < len(cent); by += sw {
		for bx := 0; bx+sw <= W && len(free) < len(cent); bx += sw {
			ok := true
			for y := by - 2; y < by+sw+2 && ok; y++ {
				for x := bx - 2; x < bx+sw+2; x++ {
					if x >= 0 && y >= 0 && x < W && y < H && (filled[y*W+x] || occupied[y*W+x]) {
						ok = false
						break
					}
				}
			}
			if ok {
				free = append(free, by*W+bx)
			}
		}
	}
	swatch := make([][]float32, len(cent))
	if len(free) == len(cent) {
		for k, b := range free {
			bx, by := b%W, b/W
			for y := by; y < by+sw; y++ {
				for x := bx; x < bx+sw; x++ {
					i := y*W + x
					out.Pix[4*i], out.Pix[4*i+1], out.Pix[4*i+2], out.Pix[4*i+3] = flat[k].R, flat[k].G, flat[k].B, 255
					filled[i] = true
				}
			}
			swatch[k] = []float32{(float32(bx) + sw/2) / float32(W), (float32(by) + sw/2) / float32(H)}
		}
	}
	labs := make([]int, len(tris))
	for ti := range tris {
		labs[ti] = label[ti]
		if above[ti] {
			labs[ti] = -1
		}
	}
	if rep.labels == nil {
		rep.labels, rep.swatches = map[int][]int{}, map[int][][]float32{}
	}
	rep.labels[ci], rep.swatches[ci] = labs, swatch
	// The lightest colour in use, the clothing's white.
	white := -1
	for k, c := range cent {
		if slices.Contains(labs, k) && (white < 0 || c[0] > cent[white][0]) {
			white = k
		}
	}
	if rep.whites == nil {
		rep.whites = map[int][3]float64{}
	}
	if white >= 0 {
		rep.whites[ci] = labSRGB(cent[white])
	}
	// Bleed the clothing's charts outward into texels no part uses, so filtering never reaches the old colours.
	for pass := 0; pass < 4; pass++ {
		var grow []int
		for i := range filled {
			if filled[i] || occupied[i] {
				continue
			}
			x, y := i%W, i/W
			for _, d := range [][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
				xx, yy := x+d[0], y+d[1]
				if xx >= 0 && yy >= 0 && xx < W && yy < H && filled[yy*W+xx] {
					j := yy*W + xx
					copy(out.Pix[4*i:4*i+4], out.Pix[4*j:4*j+4])
					grow = append(grow, i)
					break
				}
			}
		}
		for _, i := range grow {
			filled[i] = true
		}
	}
	old := p.Material.BaseColorTexture
	nt := &scenemodel.Texture{Name: old.Name + "_cel", Image: out, Sampler: old.Sampler, Mipmaps: old.Mipmaps}
	for pi := range parts {
		q := &parts[pi].d.Parts[parts[pi].pi]
		if q.Material.BaseColorTexture != nil && q.Material.BaseColorTexture.Image == src {
			q.Material.BaseColorTexture = nt
		}
	}
	ntris := make([]int, len(cent))
	for ti := range tris {
		if !above[ti] {
			ntris[label[ti]]++
		}
	}
	for k, c := range cent {
		if ntris[k] > 0 {
			rep.Regions = append(rep.Regions, ClothRegion{Colour: hexRGB(labSRGB(c)), Triangles: ntris[k]})
		}
	}
	rep.Trim = hexRGB(labSRGB(trimLab))
}

func nrgba(c [3]float64) color.NRGBA {
	return color.NRGBA{R: uint8(math.Round(255 * clamp01(c[0]))), G: uint8(math.Round(255 * clamp01(c[1]))), B: uint8(math.Round(255 * clamp01(c[2]))), A: 255}
}

func medianOf(v []float64) float64 {
	s := slices.Clone(v)
	sort.Float64s(s)
	return s[len(s)/2]
}

// keptCover is how far out from the skin kept on the clothing the clothing covering it may lie.
const keptCover = 0.08

// clothSpill is how near the clothing the model's skin below hips lies when it shows through the clothing's folds rather than being a leg, as the generated thighs between a petticoat's pleats do.
const clothSpill = 0.015

// keepUnderCloth marks the model's skin below hips within clothSpill of the clothing, that the body does not replace, as kept on the clothing, so it takes the clothing's colours as the skin left on the clothing does. It returns how many triangles it marked.
func keepUnderCloth(parts []mvPart, replaced, kept [][]bool, hips float64) int {
	var tris [][3][3]float64
	for _, mp := range parts {
		if mp.kind == "cloth" {
			forTris(mp, func(a, b, c int) { tris = append(tris, [3][3]float64{mp.world[a], mp.world[b], mp.world[c]}) })
		}
	}
	if len(tris) == 0 {
		return 0
	}
	bvh := newSurfaceBVH(tris)
	n := 0
	for pi, mp := range parts {
		if mp.kind != "skin" || kept[pi] == nil {
			continue
		}
		t := 0
		forTris(mp, func(a, b, c int) {
			i := t
			t++
			if replaced[pi][i] || kept[pi][i] {
				return
			}
			var p [3]float64
			for k := 0; k < 3; k++ {
				p[k] = (mp.world[a][k] + mp.world[b][k] + mp.world[c][k]) / 3
			}
			if p[1] > hips {
				return
			}
			if _, d := bvh.closest(p, nil); d < clothSpill {
				kept[pi][i] = true
				n++
			}
		})
	}
	return n
}

// paintKept gives the skin kept on the clothing the swatch of the region of the clothing that covers it, the first met going out from the body's axis or else the nearest, so each kept triangle is one flat colour instead of sampling the atlas across charts. It returns the kept triangles it could not paint so, for recolourKept.
func (r *ClothReport) paintKept(parts []mvPart, kept [][]bool) [][]bool {
	type ref struct{ pi, ti int }
	var tris [][3][3]float64
	var refs []ref
	var axis [2]float64
	nv := 0
	for pi, mp := range parts {
		if mp.kind != "cloth" || r.labels[pi] == nil {
			continue
		}
		ti := 0
		forTris(mp, func(a, b, c int) {
			tris = append(tris, [3][3]float64{mp.world[a], mp.world[b], mp.world[c]})
			refs = append(refs, ref{pi, ti})
			ti++
		})
		for _, p := range mp.world {
			axis[0], axis[1] = axis[0]+p[0], axis[1]+p[2]
			nv++
		}
	}
	if len(tris) == 0 {
		return kept
	}
	axis[0], axis[1] = axis[0]/float64(nv), axis[1]/float64(nv)
	bvh := newSurfaceBVH(tris)
	swatchOf := func(ti int32) []float32 {
		if ti < 0 {
			return nil
		}
		rf := refs[ti]
		if l := r.labels[rf.pi][rf.ti]; l >= 0 {
			return r.swatches[rf.pi][l]
		}
		return nil
	}
	rest := make([][]bool, len(kept))
	for pi, mp := range parts {
		m := &mp.d.Parts[mp.pi].Mesh
		if kept[pi] == nil || len(m.UVs) != len(mp.world) {
			continue
		}
		rest[pi] = make([]bool, len(kept[pi]))
		t := 0
		forTris(mp, func(a, b, c int) {
			i := t
			t++
			if !kept[pi][i] {
				return
			}
			o := scale3(add3(add3(mp.world[a], mp.world[b]), mp.world[c]), 1.0/3)
			d := [3]float64{o[0] - axis[0], 0, o[2] - axis[1]}
			hit, best := int32(-1), keptCover
			if l := vec3Len(d); l > 0 {
				d = scale3(d, 1/l)
				bvh.walk(o, d, 0, keptCover, func(ti int32) bool {
					if h, ok := rayTri(o, d, &bvh.tris[ti]); ok && h > 0 && h < best {
						hit, best = ti, h
					}
					return true
				})
			}
			if hit < 0 {
				hit, _ = bvh.closest(o, nil)
			}
			uv := swatchOf(hit)
			if uv == nil {
				rest[pi][i] = true
				return
			}
			for _, v := range [3]int{a, b, c} {
				m.UVs[v] = math3d.Vec2{X: uv[0], Y: uv[1]}
			}
		})
	}
	return rest
}

// texelSpan is the longest a texel of triangle t reaches over the surface, in metres: the larger singular value of the map from the atlas's texels to the triangle, 0 for a triangle flat in the atlas.
func texelSpan(world [][3]float64, uvs []math3d.Vec2, t [3]int, W, H int) float64 {
	du1, dv1 := float64(uvs[t[1]].X-uvs[t[0]].X)*float64(W), float64(uvs[t[1]].Y-uvs[t[0]].Y)*float64(H)
	du2, dv2 := float64(uvs[t[2]].X-uvs[t[0]].X)*float64(W), float64(uvs[t[2]].Y-uvs[t[0]].Y)*float64(H)
	det := du1*dv2 - du2*dv1
	if math.Abs(det) < 1e-12 {
		return 0
	}
	e1, e2 := sub3(world[t[1]], world[t[0]]), sub3(world[t[2]], world[t[0]])
	// The surface's derivatives along the atlas's two axes.
	pu := scale3(sub3(scale3(e1, dv2), scale3(e2, dv1)), 1/det)
	pv := scale3(sub3(scale3(e2, du1), scale3(e1, du2)), 1/det)
	a, b, c := dot3(pu, pu), dot3(pu, pv), dot3(pv, pv)
	return math.Sqrt((a + c + math.Sqrt((a-c)*(a-c)+4*b*b)) / 2)
}
