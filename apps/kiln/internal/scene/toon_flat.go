package scene

import (
	"cmp"
	"fmt"
	"image"
	"math"
	"slices"

	"github.com/nsgo-dev/game/pkg/math3d"
)

// Cel albedo: the shading an image-to-3D generator bakes into its texture divided out, so the toon shader's own bands, against the light, are the only shading, while the design painted at a finer scale stays: stripes, a brooch's ridges, a gem's colour, the eyes.
//
// Each part's texels split into regions by colour (flatPalette over flatKey colours, lightness weighed by flatRegionLight), so a teal trim and the pale cloth beside it are two regions while the light and shadow on one cloth are one. Within each region, the shading is the region's lightness blurred over flatShadeRadius texels (two box passes, reading only texels of the same region, so neither a neighbouring colour nor the empty space around a chart darkens it), and each texel is scaled by the region's lit lightness, the flatLitShare quantile, over that shading, within flatRatioMin and flatRatioMax: a low-frequency gradient goes flat, a detail finer than the blur keeps its contrast. Nothing is snapped by lightness, so no edge follows a luminance contour; a region's edge is a change of colour the design drew.
//
// Hair's sheen above its lit lightness is pressed to flatHairSheen of its height, since the toon step gives the hair a shaded angel ring. An edge-keeping filter (flatDenoise) then takes out the generator's texel noise, the plain areas of each region take its one colour (flatEvenRegions), which is most of what keeps the texture small, and the space around the charts grows flatGutter texels from their new colours.
const (
	flatRegionsMax   = 12
	flatChromaWeight = 5.0
	flatBin          = 0.004
	flatShadeRadius  = 20
	flatLitShare     = 0.7
	flatRatioMin     = 0.85
	flatRatioMax     = 1.8
	flatHairSheen    = 0.2
	flatGutter       = 3
)

// flatRegionMerge is, by part, how near in flatKey space two of its colours may lie before they are one region. Cloth keeps its trims apart from the cloth they edge; hair and skin, one colour each in the design, split only for what differs in hue, a gem or painted eyes, since a lighter or darker strand or the shadow painted on a knee is the shading the delighting takes out.
var flatRegionMerge = [toonPartCount]float64{toonCloth: 0.1, toonSkin: 0.14, toonFace: 0.1, toonHair: 0.3}

// flatRegionLight is, by part, how much lightness counts, against hue and chroma in flatKey space, when colours cluster into regions: little on cloth and hair, so the lighter and darker sides of one cloth, which is the shading the delighting takes out, are one region and not islands normalized apart; half on skin, whose painted shadows otherwise split a limb; fully on the face, whose blush differs from the skin around it in lightness as much as in hue.
var flatRegionLight = [toonPartCount]float64{toonCloth: 0.3, toonSkin: 0.5, toonFace: 1, toonHair: 0.3}

// flatSpillHue is how far toward red and yellow, Oklab a and b both, a region of the hair's colours lies before it counts as skin spilled into the hair by the projection.
const flatSpillHue = 0.015

// flatPoint is a colour, in flatKey space, and the number of texels it stands for.
type flatPoint struct {
	lab [3]float64
	w   float64
}

func flatDist(a, b [3]float64) float64 { d := sub3(a, b); return math.Sqrt(dot3(d, d)) }

// flattenToonTextures returns, for each base colour image the triangles of tris draw from, a copy whose texels each triangle covers have moved by strength, 0 to 1, to their delit colours (flattenToonImage), and the lit colour of each region of each part as #rrggbb.
func flattenToonTextures(srcs []toonSrc, tris []toonTri, strength float32) (map[*image.NRGBA]*image.NRGBA, [toonPartCount][]string) {
	out := map[*image.NRGBA]*image.NRGBA{}
	var colors [toonPartCount][]string
	if strength <= 0 {
		return out, colors
	}
	var imgs []*image.NRGBA
	for _, s := range srcs {
		if s.tex != nil && !slices.Contains(imgs, s.tex) {
			imgs = append(imgs, s.tex)
		}
	}
	for _, img := range imgs {
		flat, pal := flattenToonImage(img, srcs, tris, strength)
		out[img] = flat
		for k := range toonPartCount {
			for _, c := range pal[k] {
				if !slices.Contains(colors[k], c) {
					colors[k] = append(colors[k], c)
				}
			}
		}
	}
	return out, colors
}

// flattenToonImage delights img, the base colour of the triangles of tris that draw from it, as the flat constants describe, and returns the lit colour of each region of each part as #rrggbb. Every loop runs in a fixed order or writes only its own texels, so the result depends only on the inputs.
func flattenToonImage(img *image.NRGBA, srcs []toonSrc, tris []toonTri, strength float32) (*image.NRGBA, [toonPartCount][]string) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	n := w * h
	owner := make([]int8, n)
	for i := range owner {
		owner[i] = -1
	}
	for t := range tris {
		tr := &tris[t]
		s := &srcs[tr.src]
		uvs := s.d.Parts[s.pi].Mesh.UVs
		if s.tex != img || len(uvs) <= int(max(tr.v[0], tr.v[1], tr.v[2])) {
			continue
		}
		rasterUVTriangle([3]math3d.Vec2{uvs[tr.v[0]], uvs[tr.v[1]], uvs[tr.v[2]]}, w, h, func(x, y int, _ [3]float32) {
			if o := y*w + x; owner[o] < 0 {
				owner[o] = int8(tr.part)
			}
		})
	}
	mask := make([]bool, n)
	lin := make([][3]float64, n)
	key := make([][3]float64, n)
	parallelChunks(n, func(lo, hi int) {
		for o := lo; o < hi; o++ {
			if owner[o] < 0 {
				continue
			}
			mask[o] = true
			p := img.Pix[(o/w)*img.Stride+(o%w)*4:]
			for c := range 3 {
				lin[o][c] = float64(srgbByteToLinear(p[c]))
			}
			key[o] = flatKey(linearToOklab(lin[o]))
		}
	})
	// Regions: each part's colours clustered, then each texel the nearest, read from its colour with the noise filtered out so a region's edge is clean.
	clean := flatDenoise(key, mask, owner, w, h)
	for o := range clean {
		if owner[o] >= 0 {
			clean[o][0] *= flatRegionLight[owner[o]]
		}
	}
	region := make([]int16, n)
	for i := range region {
		region[i] = -1
	}
	var hex [toonPartCount][]string
	var centres [][3]float64
	var regionPart []int
	for k := range int8(toonPartCount) {
		pts := flatBins(clean, owner, k)
		if len(pts) == 0 {
			continue
		}
		cs := flatPalette(pts, flatRegionMerge[k])
		base := int16(len(centres))
		centres = append(centres, cs...)
		for range cs {
			regionPart = append(regionPart, int(k))
		}
		parallelChunks(n, func(lo, hi int) {
			for o := lo; o < hi; o++ {
				if owner[o] == k {
					region[o] = base + int16(nearestLab(cs, clean[o]))
				}
			}
		})
		// Skin-toned texels in the hair are the projection's spill from the forehead and neck, not a colour of the hair's own, so they take the hair's main region.
		if k == int8(toonHair) {
			counts := make([]int, len(cs))
			for o := range n {
				if owner[o] == k {
					counts[region[o]-base]++
				}
			}
			main := 0
			for i, c := range counts {
				if c > counts[main] {
					main = i
				}
			}
			for o := range n {
				if r := region[o] - base; owner[o] == k && r != int16(main) && cs[r][1]/flatChromaWeight > flatSpillHue && cs[r][2]/flatChromaWeight > flatSpillHue {
					region[o] = base + int16(main)
				}
			}
		}
	}
	// The lightness (linear luminance) each texel has, its region's lit lightness and the shading around it.
	lum := make([]float64, n)
	for o := range n {
		if mask[o] {
			lum[o] = 0.2126*lin[o][0] + 0.7152*lin[o][1] + 0.0722*lin[o][2]
		}
	}
	lit := make([]float64, len(centres))
	litColor := make([][3]float64, len(centres))
	{
		byRegion := make([][]float64, len(centres))
		for o := range n {
			if region[o] >= 0 {
				byRegion[region[o]] = append(byRegion[region[o]], lum[o])
			}
		}
		for r, ls := range byRegion {
			if len(ls) == 0 {
				continue
			}
			slices.Sort(ls)
			lit[r] = ls[min(len(ls)-1, int(flatLitShare*float64(len(ls))))]
		}
	}
	shade := flatRegionBlur(lum, region, len(centres), w, h)
	out := make([][3]float64, n)
	parallelChunks(n, func(lo, hi int) {
		for o := lo; o < hi; o++ {
			r := region[o]
			if r < 0 {
				continue
			}
			ratio := 1.0
			if shade[o] > 1e-5 {
				ratio = min(max(lit[r]/shade[o], flatRatioMin), flatRatioMax)
				// Brightened no further than takes the texel's brightest channel, at the shading around it, to 1: a clipped channel would flatten the detail the ratio is meant to keep, such as a brooch's ridges.
				if mc := max(lin[o][0], lin[o][1], lin[o][2]); mc > 0 && lum[o] > 0 {
					ratio = max(min(ratio, 1/(shade[o]*mc/lum[o])), min(ratio, 1))
				}
			}
			l := lum[o] * ratio
			if owner[o] == int8(toonHair) && l > lit[r] {
				ratio *= (lit[r] + (l-lit[r])*flatHairSheen) / l
			}
			for c := range 3 {
				out[o][c] = min(lin[o][c]*ratio, 1)
			}
		}
	})
	for r := range centres {
		litColor[r] = flatUnkey([3]float64{centres[r][0] / flatRegionLight[regionPart[r]], centres[r][1], centres[r][2]})
	}
	for r, k := range regionPart {
		l := oklabToLinear(litColor[r])
		hex[k] = append(hex[k], fmt.Sprintf("#%02x%02x%02x", linearToSRGBByte(l[0]), linearToSRGBByte(l[1]), linearToSRGBByte(l[2])))
	}
	// The generator's texel noise filtered out of the delit colours, in Oklab.
	olab := make([][3]float64, n)
	parallelChunks(n, func(lo, hi int) {
		for o := lo; o < hi; o++ {
			if mask[o] {
				olab[o] = flatKey(linearToOklab(out[o]))
			}
		}
	})
	olab = flatDenoise(olab, mask, owner, w, h)
	olab = flatEvenRegions(olab, region, regionPart, w, h)
	dst := image.NewNRGBA(img.Rect)
	copy(dst.Pix, img.Pix)
	parallelChunks(n, func(lo, hi int) {
		for o := lo; o < hi; o++ {
			if !mask[o] {
				continue
			}
			to := oklabToLinear(flatUnkey(olab[o]))
			p := dst.Pix[(o/w)*dst.Stride+(o%w)*4:]
			for c := range 3 {
				from := lin[o][c]
				p[c] = linearToSRGBByte(from + (to[c]-from)*float64(strength))
			}
		}
	})
	// Grow the charts into the space around them, so filtering at their edges reads their own colours.
	set := slices.Clone(mask)
	for range flatGutter {
		grown := slices.Clone(set)
		next := slices.Clone(dst.Pix)
		parallelChunks(h, func(lo, hi int) {
			for y := lo; y < hi; y++ {
				for x := range w {
					if set[y*w+x] {
						continue
					}
					for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
						nx, ny := x+d[0], y+d[1]
						if nx >= 0 && nx < w && ny >= 0 && ny < h && set[ny*w+nx] {
							copy(next[y*dst.Stride+x*4:y*dst.Stride+x*4+3], dst.Pix[ny*dst.Stride+nx*4:ny*dst.Stride+nx*4+3])
							grown[y*w+x] = true
							break
						}
					}
				}
			}
		})
		set, dst.Pix = grown, next
	}
	return dst, hex
}

// flatEvenRegions gives each texel of a region whose delit colour c lies within flatEven's near reach of the mean colour of its connected piece of the region that mean, one past its far reach keeps its own, and one between blends, so the plain areas of a region, which after delighting differ from its colour only by noise, store as one colour, while a detail drawn in it, a ridge, a gem or a highlight in an eye, keeps its colours. A texel within flatEvenEdge texels of another region keeps its own too, so the edge between two colours keeps the smoothing it was drawn with. Both read the colours before any changes, so the result depends only on the inputs.
func flatEvenRegions(c [][3]float64, region []int16, regionPart []int, w, h int) [][3]float64 {
	// comp numbers the connected pieces of each region, four-neighbour, in scan order; each piece takes its own mean, so a region whose pieces differ, a shadow-toned spill here and there, is not snapped to one colour across the model.
	comp := make([]int32, len(c))
	for i := range comp {
		comp[i] = -1
	}
	var mean [][3]float64
	var stack []int
	for o0, r := range region {
		if r < 0 || comp[o0] >= 0 {
			continue
		}
		id := int32(len(mean))
		var sum [3]float64
		cnt := 0.0
		comp[o0] = id
		stack = append(stack[:0], o0)
		for len(stack) > 0 {
			o := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			sum = add3(sum, c[o])
			cnt++
			x, y := o%w, o/w
			for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
				nx, ny := x+d[0], y+d[1]
				if nx < 0 || nx >= w || ny < 0 || ny >= h {
					continue
				}
				if no := ny*w + nx; region[no] == r && comp[no] < 0 {
					comp[no] = id
					stack = append(stack, no)
				}
			}
		}
		mean = append(mean, scale3(sum, 1/cnt))
	}
	// detail is each texel's distance from its piece's colour, the largest within flatEvenEdge texels and every texel near another region's edge counted as far.
	far := make([]float64, len(c))
	parallelChunks(len(c), func(lo, hi int) {
		for o := lo; o < hi; o++ {
			if region[o] >= 0 {
				far[o] = flatDist(c[o], mean[comp[o]])
			}
		}
	})
	detail := make([]float64, len(c))
	parallelChunks(h, func(lo, hi int) {
		for y := lo; y < hi; y++ {
			for x := range w {
				o := y*w + x
				r := region[o]
				if r < 0 {
					continue
				}
				d := 0.0
				for dy := -flatEvenEdge; dy <= flatEvenEdge; dy++ {
					for dx := -flatEvenEdge; dx <= flatEvenEdge; dx++ {
						nx, ny := x+dx, y+dy
						if nx < 0 || nx >= w || ny < 0 || ny >= h {
							continue
						}
						no := ny*w + nx
						switch {
						case region[no] < 0:
						case region[no] != r:
							d = math.Inf(1)
						default:
							d = max(d, far[no])
						}
					}
				}
				detail[o] = d
			}
		}
	})
	out := slices.Clone(c)
	parallelChunks(len(c), func(lo, hi int) {
		for o := lo; o < hi; o++ {
			if r := region[o]; r >= 0 {
				e := flatEven[regionPart[r]]
				keep := smoothstep32(e[0], e[1], float32(min(detail[o], 1)))
				m := mean[comp[o]]
				out[o] = add3(m, scale3(sub3(c[o], m), float64(keep)))
			}
		}
	})
	return out
}

// flatEven is, by part, how near a region's colour, in flatKey space, a delit texel takes it fully and how far it keeps its own; hair goes flatter, as its strands' painted sheen is shading the toon step gives back as a shaded angel ring.
var flatEven = [toonPartCount][2]float32{toonCloth: {0.045, 0.1}, toonSkin: {0.045, 0.1}, toonFace: {0.045, 0.1}, toonHair: {0.15, 0.3}}

// flatEvenEdge is how many texels around another region's edge keep their own colours.
const flatEvenEdge = 1

// flatBins is the colours c of part k's texels binned by flatBin, each bin weighted by the square root of its texels, so a small colour of its own, a trim or a gem, draws a region as surely as the cloth around it draws one, in a fixed order.
func flatBins(c [][3]float64, owner []int8, k int8) []flatPoint {
	bins := map[[3]int32]*flatPoint{}
	for o, ok := range owner {
		if ok != k {
			continue
		}
		key := [3]int32{int32(math.Round(c[o][0] / flatBin)), int32(math.Round(c[o][1] / flatBin)), int32(math.Round(c[o][2] / flatBin))}
		b := bins[key]
		if b == nil {
			b = &flatPoint{}
			bins[key] = b
		}
		b.lab = add3(b.lab, c[o])
		b.w++
	}
	keys := make([][3]int32, 0, len(bins))
	for key := range bins {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b [3]int32) int {
		return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1]), cmp.Compare(a[2], b[2]))
	})
	pts := make([]flatPoint, len(keys))
	for i, key := range keys {
		b := bins[key]
		pts[i] = flatPoint{lab: scale3(b.lab, 1/b.w), w: math.Sqrt(b.w)}
	}
	return pts
}

// flatRegionBlur is, at each texel of a region, the mean of v over the texels of the same region within flatShadeRadius, twice, so close to a Gaussian: two box passes along x and then y over v and over the region's indicator, divided. Texels of no region read 0.
func flatRegionBlur(v []float64, region []int16, regions, w, h int) []float64 {
	out := make([]float64, len(v))
	val := make([]float64, len(v))
	wt := make([]float64, len(v))
	for r := range regions {
		any := false
		for o := range v {
			if int(region[o]) == r {
				val[o], wt[o] = v[o], 1
				any = true
			} else {
				val[o], wt[o] = 0, 0
			}
		}
		if !any {
			continue
		}
		for range 2 {
			flatBox(val, w, h, flatShadeRadius)
			flatBox(wt, w, h, flatShadeRadius)
		}
		for o := range v {
			if int(region[o]) == r && wt[o] > 0 {
				out[o] = val[o] / wt[o]
			}
		}
	}
	return out
}

// flatBox sums a, in place, over the box of radius r around each texel, along x and then along y, by running sums.
func flatBox(a []float64, w, h, r int) {
	parallelChunks(h, func(lo, hi int) {
		row := make([]float64, w+1)
		for y := lo; y < hi; y++ {
			for x := range w {
				row[x+1] = row[x] + a[y*w+x]
			}
			for x := range w {
				a[y*w+x] = row[min(w, x+r+1)] - row[max(0, x-r)]
			}
		}
	})
	parallelChunks(w, func(lo, hi int) {
		col := make([]float64, h+1)
		for x := lo; x < hi; x++ {
			for y := range h {
				col[y+1] = col[y] + a[y*w+x]
			}
			for y := range h {
				a[y*w+x] = col[min(h, y+r+1)] - col[max(0, y-r)]
			}
		}
	})
}

// flatPalette is the colours of a part whose colours are pts: weighted k-means into flatRegionsMax colours, started from the extremes so a small but distinct colour such as a trim or a gem keeps one, then the nearest two merged, weighted, while any lie within merge.
func flatPalette(pts []flatPoint, merge float64) [][3]float64 {
	cs := flatKMeans(pts, flatRegionsMax)
	for len(cs) > 1 {
		bi, bj, bd := 0, 1, math.Inf(1)
		for i := range cs {
			for j := i + 1; j < len(cs); j++ {
				if d := flatDist(cs[i].lab, cs[j].lab); d < bd {
					bi, bj, bd = i, j, d
				}
			}
		}
		if bd >= merge {
			break
		}
		a, b := cs[bi], cs[bj]
		cs[bi] = flatPoint{lab: scale3(add3(scale3(a.lab, a.w), scale3(b.lab, b.w)), 1/(a.w+b.w)), w: a.w + b.w}
		cs = slices.Delete(cs, bj, bj+1)
	}
	out := make([][3]float64, len(cs))
	for i, c := range cs {
		out[i] = c.lab
	}
	return out
}

// flatKMeans clusters pts, weighted, into at most k: started from the heaviest point and then each the farthest from the centres so far, and refined by 16 Lloyd passes. Every loop runs in a fixed order, so the clusters depend only on the inputs.
func flatKMeans(pts []flatPoint, k int) []flatPoint {
	first := 0
	for i, p := range pts {
		if p.w > pts[first].w {
			first = i
		}
	}
	centres := [][3]float64{pts[first].lab}
	minD := make([]float64, len(pts))
	for i, p := range pts {
		minD[i] = flatDist(p.lab, centres[0])
	}
	for len(centres) < min(k, len(pts)) {
		bi := 0
		for i, d := range minD {
			if d > minD[bi] {
				bi = i
			}
		}
		if minD[bi] == 0 {
			break
		}
		centres = append(centres, pts[bi].lab)
		for i, p := range pts {
			minD[i] = min(minD[i], flatDist(p.lab, pts[bi].lab))
		}
	}
	ws := make([]float64, len(centres))
	for range 16 {
		sums := make([][3]float64, len(centres))
		clear(ws)
		for _, p := range pts {
			c := nearestLab(centres, p.lab)
			sums[c] = add3(sums[c], scale3(p.lab, p.w))
			ws[c] += p.w
		}
		for i := range centres {
			if ws[i] > 0 {
				centres[i] = scale3(sums[i], 1/ws[i])
			}
		}
	}
	var out []flatPoint
	for i, c := range centres {
		if ws[i] > 0 {
			out = append(out, flatPoint{lab: c, w: ws[i]})
		}
	}
	return out
}

// flatKey is the Oklab colour c with its a and b scaled by flatChromaWeight, the space regions cluster in: lightness varies with the light the generator painted in, while hue and chroma tell a teal trim from the pale cloth beside it. flatUnkey is its inverse.
func flatKey(c [3]float64) [3]float64 {
	return [3]float64{c[0], c[1] * flatChromaWeight, c[2] * flatChromaWeight}
}
func flatUnkey(c [3]float64) [3]float64 {
	return [3]float64{c[0], c[1] / flatChromaWeight, c[2] / flatChromaWeight}
}

// Denoising: flatDenoisePasses passes of a bilateral filter over each texel and its eight neighbours of the same part, weighted by exp(-d²/2σ²) of their distance d in flatKey space, σ flatDenoiseRange. Its reach of one texel a pass keeps a stripe or a ridge two texels wide.
const (
	flatDenoisePasses = 2
	flatDenoiseRange  = 0.04
)

// flatDenoise filters the colours c of the texels mask marks as the denoising constants describe, each texel reading only the previous pass, so the result depends only on the inputs.
func flatDenoise(c [][3]float64, mask []bool, owner []int8, w, h int) [][3]float64 {
	inv := 1 / (2 * flatDenoiseRange * flatDenoiseRange)
	for range flatDenoisePasses {
		next := slices.Clone(c)
		parallelChunks(h, func(lo, hi int) {
			for y := lo; y < hi; y++ {
				for x := range w {
					o := y*w + x
					if !mask[o] {
						continue
					}
					var s [3]float64
					ws := 0.0
					for dy := -1; dy <= 1; dy++ {
						for dx := -1; dx <= 1; dx++ {
							nx, ny := x+dx, y+dy
							no := ny*w + nx
							if nx < 0 || nx >= w || ny < 0 || ny >= h || !mask[no] || owner[no] != owner[o] {
								continue
							}
							d := sub3(c[no], c[o])
							wt := math.Exp(-dot3(d, d) * inv)
							s = add3(s, scale3(c[no], wt))
							ws += wt
						}
					}
					next[o] = scale3(s, 1/ws)
				}
			}
		})
		c = next
	}
	return c
}
