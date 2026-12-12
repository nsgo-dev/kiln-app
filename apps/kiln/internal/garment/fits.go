package garment

import (
	"math"
	"slices"
)

// fitMeasures reads the sizes of the pieces other than the skirt off the reference, over the concept's: the sleeves' puff and length, the boots' cuffs and shafts, the bow's span and the brooch's size. A measure the reference does not show keeps its value.
func (f *fitter) fitMeasures() {
	f.fitSleeves()
	f.fitBoots()
	f.fitBrooch()
	f.fitBow()
}

// oklab is sRGB colour c in Oklab.
func oklab(c [3]float64) [3]float64 {
	lin := func(x float64) float64 {
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	r, g, b := lin(c[0]), lin(c[1]), lin(c[2])
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return [3]float64{0.2104542553*l + 0.7936177850*m - 0.0040720468*s, 1.9779984951*l - 2.4285922050*m + 0.4505937099*s, 0.0259040371*l + 0.7827717662*m - 0.8086757660*s}
}

// isTrimColour reports a cyan trim's colour, isShellColour a peach shell's.
func isTrimColour(c [3]float64) bool {
	l := oklab(c)
	return math.Hypot(l[1], l[2]) > 0.04 && l[1] < 0 && l[2] < 0.01
}
func isShellColour(c [3]float64) bool {
	l := oklab(c)
	return l[1] > 0.035 && l[2] > 0.015 && l[0] > 0.6
}

// median is the middle of vs, 0 for none.
func median(vs []float64) float64 {
	if len(vs) == 0 {
		return 0
	}
	s := slices.Clone(vs)
	slices.Sort(s)
	return s[len(s)/2]
}

// fitSleeves reads each sleeve's radius down the upper arm off the reference, on the side away from the body: its widest is the puff, and where it falls back onto the arm its end, the cuff's lower edge.
func (f *fitter) fitSleeves() {
	var ends, puffs []float64
	for k := range 2 {
		side := sides[k]
		tube := sideTube("arm", k)
		st := f.tubes[tube].Stations
		keys := limbKeys(st)
		shoulder := f.alongLimb(tube, f.sk.Pos(side+"UpperArm"))
		elbow := f.alongLimb(tube, f.sk.Pos(side+"LowerArm"))
		L := elbow - shoulder
		if L <= 0 {
			continue
		}
		end, puff := -1.0, 0.0
		for s := shoulder + 0.15*L; s < elbow+0.3*L; s += 0.004 {
			sec := stationsAt(st, keys, s)
			in := norm(V3{f.axis[0] - sec.C[0], 0, f.axis[1] - sec.C[2]})
			var rs []float64
			n := 0
			for i := range 24 {
				th := 2 * math.Pi * float64(i) / 24
				d := add(scale(sec.U, math.Cos(th)), scale(sec.V, math.Sin(th)))
				if dot(d, in) > 0.2 {
					continue
				}
				n++
				if t, ok := f.outerHit(sec.C, d, 0.06*f.H); ok {
					rs = append(rs, t)
				}
			}
			arm := math.Max(sec.A, sec.B)
			if float64(len(rs)) < 0.5*float64(n) || median(rs) < arm+0.004 {
				if s > shoulder+0.3*L {
					break
				}
				continue
			}
			end = s
			puff = math.Max(puff, median(rs))
		}
		if end > 0 {
			ends = append(ends, (end-shoulder-0.65*f.m.Cuff)/L)
			puffs = append(puffs, puff)
		}
	}
	if len(ends) == 2 {
		f.m.Sleeve = clamp((ends[0]+ends[1])/2, 0.25, 0.95)
		f.m.Puff = clamp((puffs[0]+puffs[1])/2, 0.025*f.H, 0.06*f.H)
	}
}

// fitBoots reads each boot off the reference in rings up the leg: its top, the trim's cuff below it, the cuff's flare over the shaft, and the shaft's half widths across under the cuff.
func (f *fitter) fitBoots() {
	type row struct {
		y, half, r float64
		trim       bool
	}
	var tops, cuffs, lower, upper []float64
	var halves [][2]float64
	for k := range 2 {
		ankle := f.sk.Pos(sides[k] + "Foot")
		knee := f.sk.Pos(sides[k] + "LowerLeg")
		var rows []row
		for y := ankle[1] + 0.03; y < knee[1]+0.04; y += 0.004 {
			leg := f.legAt(k, y)
			var hs, xs []float64
			trim := 0
			for i := range 36 {
				a := 2 * math.Pi * float64(i) / 36
				hits := f.ref.Hits(leg.C, dirAt(a), 0.08*f.H)
				if len(hits) == 0 {
					continue
				}
				h := hits[len(hits)-1]
				hs = append(hs, h.T)
				if math.Abs(math.Sin(a)) > 0.94 {
					xs = append(xs, h.T)
				}
				if isTrimColour(h.Color) {
					trim++
				}
			}
			if len(hs) < 24 || len(xs) == 0 {
				continue
			}
			rows = append(rows, row{y, median(xs), median(hs), trim > len(hs)/2})
		}
		for _, r := range rows {
			dbg("boot %d y %.3f half %.4f r %.4f trim %v leg %.4f", k, r.y, r.half, r.r, r.trim, f.legAt(k, r.y).radius(V3{1, 0, 0}))
		}
		// The boot's top: the highest row of a run up from the ankle without a gap.
		top := -1
		for i := range rows {
			if i > 0 && rows[i].y-rows[i-1].y > 0.013 {
				break
			}
			top = i
		}
		if top < 12 {
			continue
		}
		// The cuff: down from the top while the trim's colour holds or the clothing stands well off the shaft's line below it, a turned-down cuff flaring out over the shaft.
		shaftAt := func(i int) float64 { return rows[i].half }
		lo := top
		for lo > 8 {
			below := shaftAt(lo - 8)
			if !rows[lo-1].trim && rows[lo-1].half < below+0.01 {
				break
			}
			lo--
		}
		if top-lo < 3 {
			continue
		}
		// The shaft: the rows a little below the cuff, where the cloth lies on the leg.
		cut := lo
		for cut > 0 && rows[cut].y > rows[lo].y-0.02 {
			cut--
		}
		if cut < 4 {
			continue
		}
		shaft := rows[cut].half
		tops = append(tops, rows[top].y)
		cuffs = append(cuffs, rows[lo].y)
		lower = append(lower, slices.Max([]float64{rows[lo].half, rows[min(lo+1, top)].half, rows[min(lo+2, top)].half})-shaft)
		upper = append(upper, rows[max(top-1, lo)].half-shaft)
		for _, r := range rows[:cut+1] {
			halves = append(halves, [2]float64{r.y, r.half})
		}
	}
	if len(tops) != 2 {
		return
	}
	f.m.BootTop = (tops[0] + tops[1]) / 2
	f.m.BootCuff = (cuffs[0] + cuffs[1]) / 2
	f.m.BootFlare = [2]float64{clamp((lower[0]+lower[1])/2, 0.005, 0.03), clamp((upper[0]+upper[1])/2, 0.005, 0.03)}
	dbg("boots top %.3f cuff %.3f flare %v", f.m.BootTop, f.m.BootCuff, f.m.BootFlare)
	slices.SortFunc(halves, func(a, b [2]float64) int {
		switch {
		case a[0] < b[0]:
			return -1
		case a[0] > b[0]:
			return 1
		}
		return 0
	})
	// The two legs' half widths merged, smoothed along the leg; the shaft's surface is the reference's, so none of the concept's shading allowance.
	var merged [][2]float64
	for i := 0; i < len(halves); i += 4 {
		j := min(i+4, len(halves))
		var ys, ws []float64
		for _, h := range halves[i:j] {
			ys = append(ys, h[0])
			ws = append(ws, h[1])
		}
		merged = append(merged, [2]float64{median(ys), median(ws) / 0.92})
	}
	f.m.BootHalf = merged
}

// fitBrooch reads the shell's size off the reference: the span of the peach clothing on the chest's front about the collar's point.
func (f *fitter) fitBrooch() {
	sec := f.torsoAt(f.m.CollarV)
	var xs, ys []float64
	for y := f.m.CollarV - 0.07; y <= f.m.CollarV+0.07; y += 0.003 {
		for x := -0.07; x <= 0.07; x += 0.003 {
			o := V3{sec.C[0] + x, y, sec.C[2]}
			hs := f.ref.Hits(o, V3{0, 0, 1}, 0.25)
			if len(hs) > 0 && isShellColour(hs[len(hs)-1].Color) {
				xs = append(xs, x)
				ys = append(ys, y)
			}
		}
	}
	if len(xs) < 12 {
		return
	}
	slices.Sort(xs)
	slices.Sort(ys)
	// The middle nine tenths' span, so a stray peach texel does not stretch it.
	span := func(v []float64) float64 { return v[len(v)*19/20] - v[len(v)/20] }
	f.m.Brooch = clamp(math.Max(span(xs), span(ys))/2, 0.02*f.H/1.55, 0.06*f.H/1.55)
}

// fitBow reads the bow's span off the reference: the clothing standing out behind the sash, its widest reach to either side. Below the sash the skirt flares as far, so the bow's tails keep the concept's length.
func (f *fitter) fitBow() {
	y0 := f.m.SashBottom
	var reach []float64
	for y := y0 - 0.01; y <= y0+0.08; y += 0.004 {
		sec := f.torsoAt(y)
		back := sec.radius(V3{0, 0, -1})
		for x := -0.16; x <= 0.16; x += 0.004 {
			o := V3{sec.C[0] + x, y, sec.C[2]}
			if t, ok := f.outerHit(o, V3{0, 0, -1}, 0.3); ok && t > back+0.035 {
				reach = append(reach, math.Abs(x))
			}
		}
	}
	if len(reach) < 20 {
		return
	}
	slices.Sort(reach)
	f.m.BowSpan = clamp(reach[len(reach)*19/20]-0.012, 0.06, 0.14)
}
