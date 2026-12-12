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
