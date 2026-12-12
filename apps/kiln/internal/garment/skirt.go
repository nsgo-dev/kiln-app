package garment

import (
	"math"
)

// The skirt's resolution: columns round the hips and rows down each tier.
const (
	skirtCols = 216
	skirtRows = 14
	// tierTuck is how far above the tier outside it a lower tier starts, hidden under it.
	tierTuck = 0.045
	// tierGap is the least room between two layers of the skirt.
	tierGap = 0.008
	// frillKick is how far a tier's gathered edge flares out beyond its bell at the hem.
	frillKick = 0.016
	// waveRepeats is how many times the wave band's motif goes round the skirt.
	waveRepeats = 9
)

// tierShape is a tier fitted round the hips: where it starts, its radius there by angle, and the layers it must stay inside or outside of.
type tierShape struct {
	t     Tier
	top   float64
	topR  func(a float64) float64
	phase float64
	// outside is the tier this one hangs inside, nil for the outermost; opaque are the tiers a sheer one hangs over.
	outside *tierShape
	opaque  []*tierShape
	// scale, when set, is the share of its bell's radius the tier takes at angle a and height y, its fit to a reference's volume; drop how far below its hem it hangs at angle a.
	scale func(a, y float64) float64
	drop  func(a float64) float64
}

// hemAt is the tier's hem height at angle a, before its frill.
func (s *tierShape) hemAt(a float64) float64 {
	if s.drop != nil {
		return s.t.hem(a) - s.drop(a)
	}
	return s.t.hem(a)
}

// depth is how far down the tier y lies at angle a: 0 at its top and 1 at its hem; outside the tier it is out of 0..1.
func (s *tierShape) depth(a, y float64) float64 {
	h := s.hemAt(a)
	if s.top-h < 1e-6 {
		return 0
	}
	return (s.top - y) / (s.top - h)
}

// hemRadius is the tier's radius at its hem in direction a: an ellipse of its half widths.
func (s *tierShape) hemRadius(a float64) float64 {
	sx, cz := math.Sin(a)/s.t.HalfX, math.Cos(a)/s.t.HalfZ
	return 1 / math.Sqrt(sx*sx+cz*cz)
}

// base is the tier's radius at angle a and height y before its folds: flaring from its top like a bell held out by what is under it.
func (s *tierShape) base(a, y float64) float64 {
	u := clamp(s.depth(a, y), 0, 1)
	bell := 1 - math.Pow(1-u, 1.7)
	if s.t.Sheer {
		bell = 1 - math.Pow(1-u, 1.3)
	}
	r := lerp(s.topR(a), s.hemRadius(a), bell)
	if s.scale != nil {
		r *= s.scale(a, y)
	}
	return r
}

// amp is the depth of the tier's folds at angle a and height y, growing toward the hem.
func (s *tierShape) amp(a, y float64) float64 {
	u := clamp(s.depth(a, y), 0, 1)
	return s.t.Ruffle * math.Pow(u, 1.4)
}

// fold is the tier's fold at angle a: -1 to 1.
func (s *tierShape) fold(a float64) float64 {
	if s.t.Folds == 0 {
		return 0
	}
	return math.Cos(float64(s.t.Folds)*a + s.phase)
}

// frill is how far the tier's gathered edge stands out at angle a and height y: a kick out over its last fifth, rippled three times as finely as its folds.
func (s *tierShape) frill(a, y float64) float64 {
	if s.t.Sheer || s.t.Folds == 0 {
		return 0
	}
	k := smoothstep(0.78, 1, clamp(s.depth(a, y), 0, 1))
	return k * (frillKick + 0.004*math.Cos(3*float64(s.t.Folds)*a+2*s.phase))
}

// covers reports whether the tier hangs at height y at angle a.
func (s *tierShape) covers(a, y float64) bool {
	d := s.depth(a, y)
	return d >= 0 && d <= 1
}

// radius is the tier's radius at angle a and height y with its folds, kept inside the tier outside it and outside the opaque tiers a sheer one covers.
func (s *tierShape) radius(a, y float64) float64 {
	r := s.base(a, y) + s.amp(a, y)*s.fold(a) + s.frill(a, y)
	if o := s.outside; o != nil && o.covers(a, y) {
		r = math.Min(r, o.base(a, y)-o.amp(a, y)-tierGap)
	}
	// The sheer keeps clear of what it covers, but less at the waist, where it must stay inside the sash.
	gap := 0.003 + (tierGap+0.003)*smoothstep(0, 0.15, clamp(s.depth(a, y), 0, 1))
	for _, o := range s.opaque {
		// A little past the tier's hem too, where its hem's folds dip below it.
		if d := o.depth(a, y); d >= 0 && d <= 1.2 {
			r = math.Max(r, o.base(a, y)+o.amp(a, y)+o.frill(a, y)+gap)
		}
	}
	return r
}

// skirt is the skirt's tiers: the opaque ones from the outermost in, each lower one starting under the hem of the one outside it, and the sheer overskirt over them all, every vertex hung from the skirt's chains by how far down the skirt it lies.
func (f *fitter) skirt() []Part {
	top := f.m.SashBottom + 0.004
	waist := f.torsoAt(top)
	centre := func(y float64) V3 {
		hips := f.sk.Pos("Hips")
		t := smoothstep(top, hips[1], y)
		c := lerp3(waist.C, hips, 1-t)
		if y >= top {
			c = waist.C
		}
		return V3{c[0], y, c[2]}
	}
	waistR := func(a float64) float64 { return waist.radius(dirAt(a)) + 0.007 }
	tiers := f.m.Tiers
	var fit *skirtFit
	if f.ref != nil {
		if fit = f.measureSkirt(top, centre); fit != nil {
			tiers = fit.fitTiers(tiers, f.H)
		}
	}
	var shapes []*tierShape
	var opaque []*tierShape
	var outside *tierShape
	for i, t := range tiers {
		s := &tierShape{t: t, phase: 0.7 * float64(i)}
		switch {
		case t.Sheer:
			s.top = top
			s.topR = func(a float64) float64 { return waistR(a) + 0.004 }
		case outside == nil:
			s.top = top
			s.topR = waistR
		default:
			o := outside
			s.top = math.Min(o.t.HemFront, math.Min(o.t.HemSide, o.t.HemBack)) + tierTuck
			s.topR = func(a float64) float64 { return o.base(a, s.top) - o.amp(a, s.top) - tierGap }
			s.outside = o
		}
		if !t.Sheer {
			outside = s
			opaque = append(opaque, s)
		}
		shapes = append(shapes, s)
	}
	for _, s := range shapes {
		if s.t.Sheer {
			s.opaque = opaque
		}
	}
	if fit != nil {
		f.fitVolume(fit, shapes, opaque, top)
	}
	// The skirt's whole depth at each angle: from its waist to its lowest hem.
	lowest := func(a float64) float64 {
		lo := math.Inf(1)
		for _, s := range shapes {
			lo = math.Min(lo, s.hemAt(a))
		}
		return lo
	}
	// Give every layer the same ease through the widest part of the pelvis. Fade to zero at the sash and below the hips so the tiers keep their spacing and hem measurements.
	hipY := f.sk.Pos("Hips")[1]
	ease := func(y float64) float64 {
		if y >= top || hipY >= top {
			return 0
		}
		return .007 * f.H * smoothstep(top, hipY, y) * smoothstep(hipY-.045*f.H, hipY, y)
	}
	f.skirtEnv = func(a, y float64) float64 {
		r := 0.0
		for _, s := range shapes {
			if s.covers(a, y) {
				r = math.Max(r, s.radius(a, y)+ease(y)+s.amp(a, y))
			}
		}
		return r
	}
	f.skirtCentre = centre
	var parts []Part
	for _, s := range shapes {
		g := grid{closed: true}
		for r := 0; r <= skirtRows; r++ {
			t := float64(r) / skirtRows
			var row []V3
			var uv [][2]float64
			var hang []float64
			for c := range skirtCols {
				a := 2 * math.Pi * float64(c) / skirtCols
				// The hem rises over each fold's crest and falls in its trough, as gathered cloth hangs.
				hem := s.hemAt(a) - 0.6*s.t.Ruffle*s.fold(a)
				if s.t.Sheer {
					// The sheer layer's hem waves in short scallops.
					hem += 0.006 * f.H * math.Sin(2*float64(s.t.Folds)*a+0.4)
				}
				y := lerp(s.top, hem, math.Pow(t, 0.9))
				p := add(centre(y), scale(dirAt(a), s.radius(a, y)+ease(y)))
				row = append(row, p)
				// The wave band's coordinate: across in repeats round the skirt, and up from the hem in band heights, clamped to the plain cyan above it.
				v := 0.0
				if s.t.Waves > 0 {
					up := (y - hem) / s.t.Waves
					v = clamp(1-up/2.2, 0.01, 0.99)
				} else {
					v = clamp(t, 0.01, 0.99)
				}
				uv = append(uv, [2]float64{waveRepeats * float64(c) / skirtCols, v})
				hang = append(hang, clamp((top-y)/math.Max(top-lowest(a), 1e-3), 0, 1))
			}
			g.rows = append(g.rows, row)
			g.uv = append(g.uv, uv)
			g.hang = append(g.hang, hang)
		}
		m := g.mesh(func(p, n V3) bool { return dot(n, sub(p, centre(p[1]))) > 0 })
		m.Bind = BindSkirt
		mat := f.mat("Skirt"+s.t.Name, s.t.Color)
		// A thinner outline: the folds' many silhouettes would otherwise draw dark lines down the tier.
		mat.Outline = 0.5
		if s.t.Sheer {
			// No outline: its hull's far side would show through the sheer as a grey veil.
			mat.Alpha = 0.34
			if fit != nil {
				// Over the reference's fuller skirt the sheer reads as the concept's tinted organza, not a haze.
				mat.Alpha = 0.48
			}
			mat.Outline = 0
			mat.Texture = sheerBand(s.t.Color, f.m.White)
			mat.Color = [3]float64{1, 1, 1}
		}
		if s.t.Waves > 0 {
			mat.Texture = waveBand(s.t.Color, f.m.White)
			mat.Color = [3]float64{1, 1, 1}
		}
		parts = append(parts, Part{Name: "Skirt" + s.t.Name, Mesh: m, Material: mat})
	}
	return parts
}

// bow is the satin bow at the back of the waist: a knot, two loops out to the sides and two tails hanging over the skirt with notched ends, all on the hips.
func (f *fitter) bow() []Part {
	// Low on the sash, so its loops clear the sleeves above.
	y := f.m.SashBottom + 0.006
	sec := f.torsoAt(y)
	backD := V3{0, 0, -1}
	depth := sec.radius(backD)
	if f.skirtEnv == nil && f.ref != nil {
		// Over the reference's own sash and skirt at the back, rather than the body's.
		if t, ok := f.outerHit(V3{sec.C[0], y, sec.C[2]}, backD, 0.4); ok {
			depth = math.Max(depth, t)
		}
	}
	knot := add(V3{sec.C[0], y, sec.C[2]}, scale(backD, depth+0.028))
	out := backD
	var m Mesh
	m.appendMesh(ellipsoid(knot, V3{1, 0, 0}, V3{0, 1, 0}, out, V3{0.024, 0.026, 0.016}, 6, 14))
	span := 0.08
	if f.m.BowSpan > 0 {
		span = f.m.BowSpan
	}
	for _, sd := range []float64{1, -1} {
		m.appendMesh(bowLoop(knot, sd, out, span))
		m.appendMesh(f.bowTail(knot, sd))
	}
	m.Bind, m.Bone = BindBone, "Hips"
	return []Part{{Name: "Bow", Mesh: m, Material: f.mat("Bow", f.m.SashColor)}}
}

// bowLoop is one loop of the bow, toward side sd (+1 the character's left), reaching L from the knot: a ribbon bent round from the knot out and back, its face toward out, wider at its far end.
func bowLoop(knot V3, sd float64, out V3, L float64) Mesh {
	const cols, rows = 36, 4
	// The loop's depth and width grow with its span.
	k := L / 0.08
	D := 0.03 * k
	x := V3{sd, 0, 0}
	up := V3{0, 1, 0}
	g := grid{closed: true}
	for r := 0; r <= rows; r++ {
		v := float64(r)/rows*2 - 1
		var row []V3
		var uv [][2]float64
		for c := range cols {
			s := 2 * math.Pi * float64(c) / cols
			reach := (1 - math.Cos(s)) / 2
			// Pinched at the knot, rounded at the far end.
			kk := (reach - 0.55) / 0.47
			w := (0.01 + 0.034*math.Sqrt(math.Max(0, 1-kk*kk))) * math.Sqrt(k)
			p := add(knot, add(add(scale(x, L*reach), scale(out, D*math.Sin(s)*(0.4+reach))), scale(up, w*v+0.012*reach)))
			row = append(row, p)
			uv = append(uv, [2]float64{float64(c) / cols, (v + 1) / 2})
		}
		g.rows = append(g.rows, row)
		g.uv = append(g.uv, uv)
	}
	c := add(knot, scale(x, L/2))
	return g.mesh(func(p, n V3) bool { return dot(n, sub(p, c)) > 0 })
}

// bowTail is one tail of the bow toward side sd, from the knot down over the skirt's outside to BowTail, its end notched.
func (f *fitter) bowTail(knot V3, sd float64) Mesh {
	const rows = 16
	g := grid{}
	y0, y1 := knot[1]-0.012, f.m.BowTail
	for r := 0; r <= rows; r++ {
		t := float64(r) / rows
		y := lerp(y0, y1, t)
		w := lerp(0.013, 0.018, t)
		xc := sd * (0.01 + 0.045*t)
		var row []V3
		var uv [][2]float64
		for _, e := range []float64{-1, 0, 1} {
			x := xc + e*w
			// Over the skirt: its outside at this angle and height, or the knot's depth above it.
			a := math.Pi - math.Atan2(x, 0.12)
			z := knot[2]
			switch {
			case f.skirtEnv != nil:
				if r := f.skirtEnv(a, y); r > 0 {
					c := f.skirtCentre(y)
					z = math.Min(z, c[2]-math.Sqrt(math.Max(r*r-x*x, 0))-0.008)
				}
			case f.ref != nil:
				// Without a built skirt, over the reference's: its outside behind the hips at this height.
				c := f.torsoAt(math.Max(y, f.sk.Pos("Hips")[1])).C
				if t, ok := f.outerHit(V3{knot[0] + x, y, c[2]}, V3{0, 0, -1}, 0.5); ok {
					z = math.Min(z, c[2]-t-0.008)
				}
			}
			yy := y
			if r == rows && e == 0 {
				yy += 0.02
			}
			row = append(row, V3{knot[0] + x, yy, z})
			uv = append(uv, [2]float64{(e + 1) / 2, t})
		}
		g.rows = append(g.rows, row)
		g.uv = append(g.uv, uv)
	}
	return g.mesh(func(p, n V3) bool { return n[2] < 0 })
}
