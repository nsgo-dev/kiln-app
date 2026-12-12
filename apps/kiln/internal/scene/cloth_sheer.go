package scene

import (
	"image/color"
	"math"
	"sort"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/garment"
)

// The skirt's sheer overskirt is drawn apart from the rest of the rebuilt clothing, as a sheer piece of one flat colour: the reconstruction bakes what the concept shows through it into its texture, the tiers' cyan and white, which reads as blotches on an opaque surface.
const (
	// sheerAlpha is the overskirt's opacity.
	sheerAlpha = 0.55
	// sheerLayer is how far inside a surface another must lie for the first to be a layer over it.
	sheerLayer = 0.008
	// sheerJoin is how far inside the overskirt's own radius at its angle and height a triangle of another colour may lie and still be part of it.
	sheerJoin = 0.012
)

// sheerSplit splits off the skirt's overskirt of cloth part ci as a sheer clothSplit: the triangles between knee and top that are the outermost surface out from the skirt's axis with another layer inside them, of the region that is neither the wave band's nor the white, which the overskirt's colour is; and those of the outer layer in other colours lying as far out as the overskirt does about them, the tiers' colours seen through it. It returns the triangles split off.
func sheerSplit(mp *mvPart, ci int, tris [][3]int, label []int, centre [][3]float64, area []float64, knee, top float64, wave, white int, flat []color.NRGBA, rep *ClothReport) map[int]bool {
	var axis [2]float64
	n := 0
	var skirt []int
	for ti := range tris {
		if c := centre[ti]; c[1] > knee && c[1] < top {
			skirt = append(skirt, ti)
			axis[0] += c[0]
			axis[1] += c[2]
			n++
		}
	}
	if n == 0 {
		return nil
	}
	axis[0] /= float64(n)
	axis[1] /= float64(n)
	// The overskirt's colour: the skirt's region with the most area but the band's and the white.
	byLab := map[int]float64{}
	for _, ti := range skirt {
		if l := label[ti]; l != wave && l != white && l >= 0 {
			byLab[l] += area[ti]
		}
	}
	sheer, best := -1, 0.0
	for l, a := range byLab {
		if a > best || (a == best && l < sheer) {
			sheer, best = l, a
		}
	}
	if sheer < 0 {
		return nil
	}
	world := make([][3][3]float64, len(tris))
	for ti, t := range tris {
		world[ti] = [3][3]float64{mp.world[t[0]], mp.world[t[1]], mp.world[t[2]]}
	}
	bvh := newSurfaceBVH(world)
	// outer reports whether triangle ti is the outermost surface out from the axis through its centre with another layer inside it, and how far out it lies.
	outer := func(ti int) (bool, float64) {
		c := centre[ti]
		d := [3]float64{c[0] - axis[0], 0, c[2] - axis[1]}
		r := vec3Len(d)
		if r < 1e-6 {
			return false, 0
		}
		d = scale3(d, 1/r)
		o := [3]float64{axis[0], c[1], axis[1]}
		var ts []float64
		bvh.walk(o, d, 0, 1, func(tj int32) bool {
			if int(tj) != ti {
				if t, ok := rayTri(o, d, &bvh.tris[tj]); ok && t > 0 {
					ts = append(ts, t)
				}
			}
			return true
		})
		inside := false
		for _, t := range ts {
			if t > r+0.003 {
				return false, r
			}
			if t < r-sheerLayer {
				inside = true
			}
		}
		return inside, r
	}
	const bins, rows = 48, 12
	bin := func(c [3]float64) int {
		a := math.Atan2(c[0]-axis[0], c[2]-axis[1])
		b := min(int((a+math.Pi)/(2*math.Pi)*bins), bins-1)
		r := min(max(int((c[1]-knee)/(top-knee)*rows), 0), rows-1)
		return r*bins + b
	}
	isOuter := map[int]float64{}
	radii := map[int][]float64{}
	for _, ti := range skirt {
		if ok, r := outer(ti); ok {
			isOuter[ti] = r
			if label[ti] == sheer {
				radii[bin(centre[ti])] = append(radii[bin(centre[ti])], r)
			}
		}
	}
	med := map[int]float64{}
	for b, rs := range radii {
		sort.Float64s(rs)
		med[b] = rs[len(rs)/2]
	}
	split := map[int]bool{}
	for ti, r := range isOuter {
		if label[ti] == sheer {
			split[ti] = true
			continue
		}
		if m, ok := med[bin(centre[ti])]; ok && r >= m-sheerJoin {
			split[ti] = true
		}
	}
	if len(split) == 0 {
		return nil
	}
	c := flat[sheer]
	sp := clothSplit{pi: ci, sheer: true, mat: garment.Material{Name: "ClothSheer", Color: [3]float64{float64(c.R) / 255, float64(c.G) / 255, float64(c.B) / 255}, Alpha: sheerAlpha, Outline: 1}}
	for ti := range tris {
		if split[ti] {
			sp.tris = append(sp.tris, ti)
			sp.uv = append(sp.uv, [3][2]float32{})
			label[ti] = sheer
		}
	}
	rep.splits = append(rep.splits, sp)
	rep.Sheer = len(sp.tris)
	return split
}

// evenSkirt gives the skirt's layers under the overskirt, between knee and top, the white where they show the band's colour well above the band: the concept's band seen through the overskirt, projected onto the tiers above it as blotches. The band's top is taken round the skirt, the highest of its triangles at each angle.
func evenSkirt(tris [][3]int, label []int, centre [][3]float64, sheer map[int]bool, inBand func(int) bool, knee, top float64, wave, white int) int {
	if wave < 0 || white < 0 {
		return 0
	}
	const bins = 36
	var axis [2]float64
	n := 0
	for ti := range tris {
		if inBand(ti) {
			axis[0] += centre[ti][0]
			axis[1] += centre[ti][2]
			n++
		}
	}
	if n == 0 {
		return 0
	}
	axis[0] /= float64(n)
	axis[1] /= float64(n)
	bin := func(c [3]float64) int {
		a := math.Atan2(c[0]-axis[0], c[2]-axis[1])
		return min(int((a+math.Pi)/(2*math.Pi)*bins), bins-1)
	}
	ys := make([][]float64, bins)
	for ti := range tris {
		if inBand(ti) {
			ys[bin(centre[ti])] = append(ys[bin(centre[ti])], centre[ti][1])
		}
	}
	bandTop := make([]float64, bins)
	for b := range bandTop {
		bandTop[b] = math.NaN()
		if len(ys[b]) > 0 {
			sort.Float64s(ys[b])
			bandTop[b] = ys[b][len(ys[b])*9/10]
		}
	}
	changed := 0
	for ti := range tris {
		c := centre[ti]
		if sheer[ti] || label[ti] != wave || c[1] <= knee || c[1] >= top-0.02 {
			continue
		}
		if t := bandTop[bin(c)]; !math.IsNaN(t) && c[1] > t+0.02 {
			label[ti] = white
			changed++
		}
	}
	return changed
}
