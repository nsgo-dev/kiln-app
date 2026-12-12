package garment

import (
	"math"
	"slices"
)

// The skirt's fit to a reference's clothing.
const (
	// fitCols is how many angles round the hips the reference is sampled at, fitStep its rows' spacing in metres.
	fitCols = 180
	fitStep = 0.004
	// fitShapeHarmonics is how many harmonics round the hips the skirt's fitted volume keeps: its oval and its sway to the sides, not its folds, which the tiers draw themselves.
	fitShapeHarmonics = 4
	// fitFoldMin and fitFoldMax bound the fold counts round the hips the reference's folds are read as.
	fitFoldMin, fitFoldMax = 6, 14
)

// skirtFit is what the reference says of the skirt: its outermost radius by angle and height in rows from top down, fitStep apart, its lowest hem by angle, and its folds.
type skirtFit struct {
	top   float64
	rows  [][]float64
	valid []bool
	hem   []float64
	folds int
	amp   float64
}

// measureSkirt samples the reference's skirt round centre from top down to below its lowest hem, by rays out from the skirt's axis.
func (f *fitter) measureSkirt(top float64, centre func(y float64) V3) *skirtFit {
	fit := &skirtFit{top: top}
	knee := (f.sk.Pos("LeftLowerLeg")[1] + f.sk.Pos("RightLowerLeg")[1]) / 2
	lowest := newRing(fitCols)
	var raw []ringField
	for y := top; y > knee; y -= fitStep {
		c := centre(y)
		ring := newRing(fitCols)
		for i := range fitCols {
			a := 2 * math.Pi * float64(i) / fitCols
			if t, ok := f.outerHit(c, dirAt(a), 0.5*f.H); ok {
				ring.v[i], ring.ok[i] = t, true
				lowest.v[i], lowest.ok[i] = y, true
			}
		}
		// Past the hem: the rings run out of clothing once they have found it.
		if ring.coverage() < 0.05 && lowest.coverage() > 0.5 {
			break
		}
		raw = append(raw, ring)
	}
	dbg("skirt rows %d lowest cov %.2f top %.3f", len(raw), lowest.coverage(), top)
	if len(raw) < 8 || lowest.coverage() < 0.5 {
		return nil
	}
	fit.hem = lowest.median(4).lowPass(fitShapeHarmonics)
	for _, r := range raw {
		ok := r.coverage() > 0.6
		fit.valid = append(fit.valid, ok)
		if ok {
			fit.rows = append(fit.rows, r.median(3).lowPass(fitShapeHarmonics))
		} else {
			fit.rows = append(fit.rows, nil)
		}
	}
	// The folds: the strongest harmonic of the outermost radius less its smooth shape, over the band above the hem where the cloth hangs free.
	hemMean := 0.0
	for _, h := range fit.hem {
		hemMean += h / float64(len(fit.hem))
	}
	spec := make([]float64, fitFoldMax+1)
	bands := 0
	for j, r := range raw {
		y := top - float64(j)*fitStep
		if y < hemMean+0.01 || y > hemMean+0.07 || r.coverage() < 0.9 {
			continue
		}
		m := r.median(1)
		mean := 0.0
		for _, v := range m.v {
			mean += v / float64(len(m.v))
		}
		for k := fitFoldMin; k <= fitFoldMax; k++ {
			re, im := harmonic(m.v, k, mean)
			spec[k] += math.Hypot(re, im)
		}
		bands++
	}
	if bands > 0 {
		for k := fitFoldMin; k <= fitFoldMax; k++ {
			if spec[k] > spec[fit.folds] || fit.folds == 0 {
				fit.folds = k
			}
		}
		fit.amp = spec[fit.folds] / float64(bands)
	}
	return fit
}

// at is the reference's smooth outermost radius at angle a and height y, false where it was not measured; below the lowest measured row it keeps that row's.
func (s *skirtFit) at(a, y float64) (float64, bool) {
	j := (s.top - y) / fitStep
	if j < 0 {
		return 0, false
	}
	i := int(j)
	// The nearest measured rows either side.
	lo, hi := -1, -1
	for k := min(i, len(s.rows)-1); k >= 0; k-- {
		if s.valid[k] {
			lo = k
			break
		}
	}
	for k := i + 1; k < len(s.rows); k++ {
		if s.valid[k] {
			hi = k
			break
		}
	}
	switch {
	case lo < 0 && hi < 0:
		return 0, false
	case lo < 0:
		return sampleRing(s.rows[hi], a), true
	case hi < 0:
		return sampleRing(s.rows[lo], a), true
	}
	t := clamp((j-float64(lo))/float64(hi-lo), 0, 1)
	return lerp(sampleRing(s.rows[lo], a), sampleRing(s.rows[hi], a), t), true
}

// fitTiers sets the tiers' folds and hems from the reference's, before they are laid out: every tier's hem moves by the reference's overall length against the library's, and its folds follow the reference's count, finer on the inner tiers as gathered layers are.
func (s *skirtFit) fitTiers(tiers []Tier, H float64) []Tier {
	tiers = slices.Clone(tiers)
	if s.folds > 0 {
		amp := clamp(s.amp, 0.006*H, 0.016*H)
		opaque := 0
		for i := range tiers {
			t := &tiers[i]
			if t.Sheer {
				t.Folds, t.Ruffle = s.folds, amp
				continue
			}
			// The outermost opaque tiers fold as broadly as the reference; the ones under them gather finer.
			t.Folds = s.folds * []int{1, 1, 2}[min(opaque, 2)]
			t.Ruffle = amp * []float64{0.9, 0.8, 0.55}[min(opaque, 2)]
			opaque++
		}
	}
	// The library's lowest opaque hem against the reference's, at its least drop: the sides' long sheer drapes are the sheer's alone.
	var diff []float64
	for i, h := range s.hem {
		a := 2 * math.Pi * float64(i) / float64(len(s.hem))
		lo := math.Inf(1)
		for _, t := range tiers {
			if !t.Sheer {
				lo = math.Min(lo, t.hem(a))
			}
		}
		if !math.IsInf(lo, 1) {
			diff = append(diff, h-lo)
		}
	}
	if len(diff) == 0 {
		return tiers
	}
	slices.Sort(diff)
	shift := clamp(diff[len(diff)*3/4], -0.03*H, 0.03*H)
	dbg("skirt folds %d amp %.4f shift %.4f (raw %.4f) hem %v", s.folds, s.amp, shift, diff[len(diff)*3/4], []float64{s.hem[0], s.hem[45], s.hem[90], s.hem[135]})
	for i := range tiers {
		tiers[i].HemFront += shift
		tiers[i].HemSide += shift
		tiers[i].HemBack += shift
	}
	return tiers
}

// drape is how far below the sheer's own hem the reference's clothing hangs at angle a, where it hangs lower than every opaque tier: the sheer's long drapes, none elsewhere.
func (s *skirtFit) drape(sheer *tierShape, opaque []*tierShape, a float64) float64 {
	lo := math.Inf(1)
	for _, o := range opaque {
		lo = math.Min(lo, o.hemAt(a))
	}
	ref := sampleRing(s.hem, a)
	if math.IsInf(lo, 1) {
		return 0
	}
	// Down to the reference's hem, never above the sheer's own, fading in as the reference falls below the opaque tiers.
	return math.Max(0, sheer.t.hem(a)-ref) * smoothstep(0.004, 0.02, lo-ref)
}

// fitVolume gives every tier the reference's volume: one share of the library's bell at each angle and height, the reference's smooth outermost radius over the library's, so the tiers keep their layering while the skirt takes the reference's flare and sway. It fades in below the waist, which stays on the sash, and gives the sheer the reference's long drapes.
func (f *fitter) fitVolume(fit *skirtFit, shapes, opaque []*tierShape, top float64) {
	for _, s := range shapes {
		if s.t.Sheer {
			s.drop = func(a float64) float64 { return fit.drape(s, opaque, a) }
		}
	}
	lowest := top
	for _, s := range shapes {
		for i := range fitCols {
			lowest = math.Min(lowest, s.hemAt(2*math.Pi*float64(i)/fitCols))
		}
	}
	rows := int((top-lowest)/fitStep) + 2
	grid := make([][]float64, rows)
	for j := range grid {
		y := top - float64(j)*fitStep
		grid[j] = make([]float64, fitCols)
		w := smoothstep(0, 0.04*f.H, top-y)
		for i := range fitCols {
			a := 2 * math.Pi * float64(i) / fitCols
			grid[j][i] = 1
			ref, ok := fit.at(a, y)
			if !ok {
				continue
			}
			lib := 0.0
			for _, s := range shapes {
				if s.covers(a, y) {
					lib = math.Max(lib, s.base(a, y)+s.amp(a, y))
				}
			}
			if lib <= 0 {
				continue
			}
			grid[j][i] = lerp(1, clamp(ref/lib, 0.85, 1.6), w)
		}
	}
	// Below the hips the share never shrinks down the skirt: the reference's hem rows, part covered and tucked in where its layers end, would pull the tiers in under their hems like a bubble.
	hip := f.sk.Pos("Hips")[1]
	for j := 1; j < rows; j++ {
		if top-float64(j)*fitStep > hip {
			continue
		}
		for i := range fitCols {
			grid[j][i] = math.Max(grid[j][i], grid[j-1][i])
		}
	}
	// Smooth down the skirt, so one row's stray reading does not kink it.
	sm := make([][]float64, rows)
	for j := range sm {
		sm[j] = make([]float64, fitCols)
		for i := range fitCols {
			sum, n := 0.0, 0.0
			for k := max(0, j-4); k <= min(rows-1, j+4); k++ {
				sum += grid[k][i]
				n++
			}
			sm[j][i] = sum / n
		}
	}
	for j := 0; j < rows; j += 8 {
		dbg("scale y %.3f: %.2f %.2f %.2f %.2f", top-float64(j)*fitStep, sm[j][0], sm[j][45], sm[j][90], sm[j][135])
	}
	share := func(a, y float64) float64 {
		j := clamp((top-y)/fitStep, 0, float64(rows-1))
		j0 := int(j)
		j1 := min(j0+1, rows-1)
		return lerp(sampleRing(sm[j0], a), sampleRing(sm[j1], a), j-float64(j0))
	}
	for _, s := range shapes {
		s.scale = share
	}
}
