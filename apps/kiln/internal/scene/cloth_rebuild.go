package scene

import (
	"image"
	"image/color"
	"math"
	"slices"
	"sort"

	"github.com/nsgo-dev/game/pkg/math3d"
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
	// Trim is the colour of the light trim lines.
	Trim string `json:"trim"`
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
	// clothTrim draws the light trim lines read off the old texture.
	clothTrim = true
)

// rebuildCloth rebuilds every cloth part in place. Pieces above neck, such as hair the reconstruction counted as clothing, keep their texture.
func rebuildCloth(parts []mvPart, neck float64) *ClothReport {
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
		redrawCloth(mp, neck, skin, rep)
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

// redrawCloth labels each triangle with one of clothRegions flat colours, cleans the labels over the surface and draws a new texture: every texel its triangle's flat colour, or the trim colour where the old texel is a light line on a coloured region.
func redrawCloth(mp *mvPart, neck float64, skin clothLab, rep *ClothReport) {
	p := &mp.d.Parts[mp.pi]
	m := &p.Mesh
	src := p.Material.BaseColorTexture.Image
	bnd := src.Bounds()
	W, H := bnd.Dx(), bnd.Dy()
	tris := clothTris(mp)
	w := weldPoints(mp.world)
	// Which triangle each texel belongs to, by rasterising the triangles in UV space.
	owner := make([]int32, W*H)
	for i := range owner {
		owner[i] = -1
	}
	px := func(v math3d.Vec2) [2]float64 {
		u := float64(v.X) - math.Floor(float64(v.X))
		vv := float64(v.Y) - math.Floor(float64(v.Y))
		return [2]float64{u * float64(W), vv * float64(H)}
	}
	texels := make([][]int, len(tris))
	for ti, t := range tris {
		// Wrap the triangle as a whole into the atlas, by its lowest corner, so one on the edge of the unit square stays in one piece.
		uv := [3]math3d.Vec2{m.UVs[t[0]], m.UVs[t[1]], m.UVs[t[2]]}
		fu := math.Floor(float64(min(uv[0].X, uv[1].X, uv[2].X)))
		fv := math.Floor(float64(min(uv[0].Y, uv[1].Y, uv[2].Y)))
		raw := func(v math3d.Vec2) [2]float64 {
			return [2]float64{(float64(v.X) - fu) * float64(W), (float64(v.Y) - fv) * float64(H)}
		}
		a, b, c := raw(uv[0]), raw(uv[1]), raw(uv[2])
		x0 := int(math.Floor(math.Min(a[0], math.Min(b[0], c[0]))))
		x1 := int(math.Ceil(math.Max(a[0], math.Max(b[0], c[0]))))
		y0 := int(math.Floor(math.Min(a[1], math.Min(b[1], c[1]))))
		y1 := int(math.Ceil(math.Max(a[1], math.Max(b[1], c[1]))))
		d := (b[1]-c[1])*(a[0]-c[0]) + (c[0]-b[0])*(a[1]-c[1])
		if d == 0 {
			continue
		}
		for y := max(y0, 0); y <= min(y1, H-1); y++ {
			for x := max(x0, 0); x <= min(x1, W-1); x++ {
				fx, fy := float64(x)+0.5, float64(y)+0.5
				l0 := ((b[1]-c[1])*(fx-c[0]) + (c[0]-b[0])*(fy-c[1])) / d
				l1 := ((c[1]-a[1])*(fx-c[0]) + (a[0]-c[0])*(fy-c[1])) / d
				if l0 < -1e-6 || l1 < -1e-6 || 1-l0-l1 < -1e-6 {
					continue
				}
				owner[y*W+x] = int32(ti)
				texels[ti] = append(texels[ti], y*W+x)
			}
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
	// Each triangle's colour: the median of its texels, or its centre's texel when it covers none.
	col := make([]clothLab, len(tris))
	area := make([]float64, len(tris))
	for ti, t := range tris {
		area[ti] = triArea3(mp.world[t[0]], mp.world[t[1]], mp.world[t[2]])
		if len(texels[ti]) == 0 {
			c, _ := texelAt(*mp, t[0], t[1], t[2])
			col[ti] = srgbLab(c)
			continue
		}
		var ls, as, bs []float64
		for _, i := range texels[ti] {
			c := at(i)
			ls, as, bs = append(ls, c[0]), append(as, c[1]), append(bs, c[2])
		}
		col[ti] = clothLab{medianOf(ls), medianOf(as), medianOf(bs)}
	}
	// Neighbouring triangles across welded edges.
	edgeTris := map[[2]int][]int{}
	for ti, t := range tris {
		for k := 0; k < 3; k++ {
			a, b := w[t[k]], w[t[(k+1)%3]]
			if a > b {
				a, b = b, a
			}
			edgeTris[[2]int{a, b}] = append(edgeTris[[2]int{a, b}], ti)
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
	// Even out the baked light: each triangle's colour becomes the area-weighted mean over its neighbourhood, a few rings wide.
	for it := 0; it < 3; it++ {
		next := slices.Clone(col)
		for ti := range tris {
			var sum clothLab
			wt := 2 * area[ti]
			for j := 0; j < 3; j++ {
				sum[j] = wt * col[ti][j]
			}
			for _, n := range adj[ti] {
				for j := 0; j < 3; j++ {
					sum[j] += area[n] * col[n][j]
				}
				wt += area[n]
			}
			if wt > 0 {
				next[ti] = clothLab{sum[0] / wt, sum[1] / wt, sum[2] / wt}
			}
		}
		col = next
	}
	// The flat colours: area-weighted k-means over the triangles below the neck, seeded by farthest points from the mean.
	var cent []clothLab
	{
		var mean clothLab
		tot := 0.0
		for ti := range tris {
			if above[ti] {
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
				if above[ti] {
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
			if above[ti] {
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
	// Merge the colours that are not the design's: the near-neutral ones are white in light or shade and become the lightest of them, and those near the skin are the skin's colour baked onto the clothing and give way to their neighbours.
	{
		chroma := func(c clothLab) float64 { return math.Hypot(c[1], c[2]) }
		skinLike := func(c clothLab) bool { return math.Hypot(c[1]-skin[1], c[2]-skin[2]) < 0.035 && chroma(c) > 0.02 }
		// Neutral is not blue-green and not warm: white, or white in the reconstruction's violet shade.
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
		}
		for changed := true; changed; {
			changed = false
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
					label[ti] = best
					changed = true
				}
			}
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
				ca, cb := math.Hypot(cent[a][1], cent[a][2]), math.Hypot(cent[b][1], cent[b][2])
				dh := math.Abs(math.Remainder(math.Atan2(cent[a][2], cent[a][1])-math.Atan2(cent[b][2], cent[b][1]), 2*math.Pi))
				if ca > 0.02 && cb > 0.02 && dh < 0.2 && math.Abs(ca-cb) < 0.012 {
					to[a] = b
					break
				}
			}
		}
		for ti := range label {
			if label[ti] >= 0 {
				label[ti] = to[label[ti]]
			}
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
	// The trim: the lightest, least saturated flat colour, drawn as clean lines where a coloured region's texel is much lighter and paler than its triangle.
	trim := 0
	for k, c := range cent {
		if c[0]-math.Hypot(c[1], c[2])*2 > cent[trim][0]-math.Hypot(cent[trim][1], cent[trim][2])*2 {
			trim = k
		}
	}
	// Trim is drawn on the blue-green colours alone, and not the palest, the collar's, sash's and bands', whose light lines are design; on white or pale cloth it would be baked light.
	trimLab := cent[trim]
	trimLab[0] = math.Min(0.98, trimLab[0]+0.03)
	// Each region is drawn in its lit colour, the lighter of its triangles' own colours, not the mean the baked shade pulls down.
	{
		ls := make([][]float64, len(cent))
		for ti := range tris {
			if !above[ti] {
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
	flat := make([]color.NRGBA, len(cent))
	for k, c := range cent {
		flat[k] = nrgba(labSRGB(c))
	}
	trimCol := nrgba(labSRGB(trimLab))
	counts := make([]float64, len(cent))
	for ti := range tris {
		if !above[ti] {
			counts[label[ti]] += area[ti]
		}
	}
	bg := 0
	for k := range counts {
		if counts[k] > counts[bg] {
			bg = k
		}
	}
	out := image.NewNRGBA(image.Rect(0, 0, W, H))
	for i := 0; i < W*H; i++ {
		c := flat[bg]
		out.Pix[4*i], out.Pix[4*i+1], out.Pix[4*i+2], out.Pix[4*i+3] = c.R, c.G, c.B, 255
	}
	for ti, t := range tris {
		if len(texels[ti]) > 0 || above[ti] {
			continue
		}
		u := (m.UVs[t[0]].X + m.UVs[t[1]].X + m.UVs[t[2]].X) / 3
		v := (m.UVs[t[0]].Y + m.UVs[t[1]].Y + m.UVs[t[2]].Y) / 3
		c := px(math3d.Vec2{X: u, Y: v})
		x, y := min(max(int(c[0]), 0), W-1), min(max(int(c[1]), 0), H-1)
		if owner[y*W+x] < 0 {
			owner[y*W+x] = int32(ti)
			texels[ti] = append(texels[ti], y*W+x)
		}
	}
	filled := make([]bool, W*H)
	isTrim := make([]bool, W*H)
	for ti := range tris {
		if above[ti] {
			for _, i := range texels[ti] {
				r, g, b, a := src.At(bnd.Min.X+i%W, bnd.Min.Y+i/W).RGBA()
				out.Pix[4*i], out.Pix[4*i+1], out.Pix[4*i+2], out.Pix[4*i+3] = uint8(r>>8), uint8(g>>8), uint8(b>>8), uint8(a>>8)
				filled[i] = true
			}
			continue
		}
		k := label[ti]
		ref := col[ti]
		coloured := cent[k][1] < -0.006 && math.Hypot(cent[k][1], cent[k][2]) > 0.025 && cent[k][0] < 0.82
		for _, i := range texels[ti] {
			c := flat[k]
			if coloured && clothTrim {
				t := at(i)
				if t[0] > ref[0]+0.08 && math.Hypot(t[1], t[2]) < 0.6*math.Hypot(ref[1], ref[2]) {
					isTrim[i] = true
				}
			}
			out.Pix[4*i], out.Pix[4*i+1], out.Pix[4*i+2], out.Pix[4*i+3] = c.R, c.G, c.B, 255
			filled[i] = true
		}
	}
	// Clean the trim: a trim texel stays when at least two of its neighbours are trim too, so thin lines stay and specks go.
	for i := range isTrim {
		if owner[i] < 0 || above[owner[i]] {
			continue
		}
		x, y := i%W, i/W
		n, t := 0, 0
		for dy := -1; dy <= 1; dy++ {
			for dx := -1; dx <= 1; dx++ {
				xx, yy := x+dx, y+dy
				if xx < 0 || yy < 0 || xx >= W || yy >= H || owner[yy*W+xx] < 0 {
					continue
				}
				n++
				if isTrim[yy*W+xx] {
					t++
				}
			}
		}
		if isTrim[i] && t >= 3 {
			out.Pix[4*i], out.Pix[4*i+1], out.Pix[4*i+2] = trimCol.R, trimCol.G, trimCol.B
		}
	}
	// Bleed the charts' edges outward so filtering never reaches the empty atlas.
	for pass := 0; pass < 4; pass++ {
		var grow []int
		for i := range filled {
			if filled[i] {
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
	tex := *p.Material.BaseColorTexture
	tex = scenemodel.Texture{Name: tex.Name + "_cel", Image: out, Sampler: tex.Sampler, Mipmaps: tex.Mipmaps}
	p.Material.BaseColorTexture = &tex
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
