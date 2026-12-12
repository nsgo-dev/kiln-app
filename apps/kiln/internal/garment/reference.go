package garment

import (
	"math"
	"slices"
)

// Reference is a generated model's clothing, which a fit to it reads the pieces' design off: their volume, hems, folds and sizes. The pieces keep their own clean topology, UVs and flat colours; only their shape follows the reference.
type Reference interface {
	// Hits are where the ray from o in unit direction d crosses the clothing within maxT, nearest first.
	Hits(o, d V3, maxT float64) []Hit
}

// Hit is a crossing of a ray with a Reference: its distance along the ray, the crossed triangle's unit normal and the clothing's sRGB colour there.
type Hit struct {
	T     float64
	N     V3
	Color [3]float64
}

// outerHit is the distance to the farthest crossing of the ray from o in direction d within maxT: from inside the clothing, its outside.
func (f *fitter) outerHit(o, d V3, maxT float64) (float64, bool) {
	hs := f.ref.Hits(o, d, maxT)
	if len(hs) == 0 {
		return 0, false
	}
	return hs[len(hs)-1].T, true
}

// ringField is a quantity sampled round a vertical axis: n angles, one value each, and whether it was measured there.
type ringField struct {
	v  []float64
	ok []bool
}

func newRing(n int) ringField { return ringField{v: make([]float64, n), ok: make([]bool, n)} }

// coverage is the share of the ring's angles measured.
func (r ringField) coverage() float64 {
	n := 0
	for _, ok := range r.ok {
		if ok {
			n++
		}
	}
	return float64(n) / float64(max(len(r.ok), 1))
}

// median is a circular running median over 2·half+1 neighbours of the measured values, so a stray spike, such as a ribbon's tail or a projection shard, does not pull the ring; unmeasured angles stay unmeasured.
func (r ringField) median(half int) ringField {
	n := len(r.v)
	out := newRing(n)
	buf := make([]float64, 0, 2*half+1)
	for i := range n {
		if !r.ok[i] {
			continue
		}
		buf = buf[:0]
		for k := -half; k <= half; k++ {
			j := ((i+k)%n + n) % n
			if r.ok[j] {
				buf = append(buf, r.v[j])
			}
		}
		slices.Sort(buf)
		out.v[i], out.ok[i] = buf[len(buf)/2], true
	}
	return out
}

// lowPass is the ring's first harmonics up to h, its gaps filled with the measured mean first: the smooth shape round the axis, without its folds.
func (r ringField) lowPass(h int) []float64 {
	n := len(r.v)
	mean, c := 0.0, 0
	for i, ok := range r.ok {
		if ok {
			mean += r.v[i]
			c++
		}
	}
	mean /= math.Max(float64(c), 1)
	val := make([]float64, n)
	for i := range n {
		val[i] = mean
		if r.ok[i] {
			val[i] = r.v[i]
		}
	}
	out := make([]float64, n)
	for i := range out {
		out[i] = mean
	}
	for k := 1; k <= h; k++ {
		re, im := harmonic(val, k, mean)
		for i := range out {
			a := 2 * math.Pi * float64(i) / float64(n)
			out[i] += re*math.Cos(float64(k)*a) + im*math.Sin(float64(k)*a)
		}
	}
	return out
}

// harmonic is the k-th Fourier coefficients of the ring's values less mean, scaled so a cosine of amplitude A gives re = A.
func harmonic(v []float64, k int, mean float64) (float64, float64) {
	var re, im float64
	n := float64(len(v))
	for i, x := range v {
		a := 2 * math.Pi * float64(i) / n
		re += (x - mean) * math.Cos(float64(k)*a)
		im += (x - mean) * math.Sin(float64(k)*a)
	}
	return 2 * re / n, 2 * im / n
}

// sampleRing is the ring's value at angle a, interpolated between its samples.
func sampleRing(v []float64, a float64) float64 {
	n := len(v)
	x := math.Mod(a/(2*math.Pi)*float64(n), float64(n))
	if x < 0 {
		x += float64(n)
	}
	i := int(x)
	t := x - float64(i)
	return lerp(v[i%n], v[(i+1)%n], t)
}

// conformRings moves each point of the grid's closed rings out from its ring's centroid onto the reference's outermost surface along that line, by no more than out and in by no more than in, the moves smoothed over the neighbouring points and rings so the reference's facets and stray shards do not show: the ring keeps its clean layout and takes the reference's shape. Rings that are single points, such as a cap's pole, stay.
func (f *fitter) conformRings(g *grid, in, out float64) {
	rows := len(g.rows)
	move := make([][]float64, rows)
	have := make([][]float64, rows)
	dirs := make([][]V3, rows)
	for r, row := range g.rows {
		move[r] = make([]float64, len(row))
		have[r] = make([]float64, len(row))
		dirs[r] = make([]V3, len(row))
		var c V3
		for _, p := range row {
			c = add(c, scale(p, 1/float64(len(row))))
		}
		for k, p := range row {
			v := sub(p, c)
			l := length(v)
			if l < 1e-4 {
				continue
			}
			d := scale(v, 1/l)
			dirs[r][k] = d
			if t, ok := f.outerHit(c, d, l+out); ok && t > l-2*in {
				move[r][k] = clamp(t-l, -in, out)
				have[r][k] = 1
			}
		}
	}
	for r, row := range g.rows {
		n := len(row)
		for k := range row {
			if dirs[r][k] == (V3{}) {
				continue
			}
			sum, w := 0.0, 0.0
			for dr := -1; dr <= 1; dr++ {
				rr := r + dr
				if rr < 0 || rr >= rows || len(move[rr]) != n {
					continue
				}
				for dk := -2; dk <= 2; dk++ {
					kk := ((k+dk)%n + n) % n
					sum += move[rr][kk] * have[rr][kk]
					w += have[rr][kk]
				}
			}
			if w > 0 {
				row[k] = add(row[k], scale(dirs[r][k], sum/w*math.Min(1, w/4)))
			}
		}
	}
}
