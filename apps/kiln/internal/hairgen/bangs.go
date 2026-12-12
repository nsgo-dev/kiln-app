package hairgen

import (
	"math"
)

// ring is one cross-section of a ribbon strand: its middle, the direction across it and the one out of its lit face, its width and how far its faces bulge out and in.
type ring struct {
	p, side, out        V3
	w, bulge, inner, v0 float64
}

// sweepRibbon builds a lens strand through rings, as sweepStrand does over the shell, with the same UV layout: V is v0 plus the arc length down the strand over vScale.
func sweepRibbon(kind Kind, rings []ring) Clump {
	c := Clump{Kind: kind, Chain: -1}
	m := &c.Mesh
	arc := 0.0
	start := make([]int, len(rings))
	for k, r := range rings {
		if k > 0 {
			arc += length(sub(r.p, rings[k-1].p))
		}
		v := r.v0 + arc/vScale
		start[k] = len(m.Pos)
		for q := range outerCols {
			u := float64(q) / float64(outerCols-1)
			o := add(add(r.p, scale(r.side, (u-0.5)*r.w)), scale(r.out, r.bulge*math.Pow(math.Sin(math.Pi*u), 0.6)))
			m.vertex(o, [2]float64{0.5 * u, v})
		}
		for q := range innerCols {
			u := 1 - float64(q)/float64(innerCols-1)
			o := sub(add(r.p, scale(r.side, (u-0.5)*r.w)), scale(r.out, r.inner*math.Pow(math.Sin(math.Pi*u), 0.8)))
			m.vertex(o, [2]float64{0.5 + 0.5*(1-u), v})
		}
		c.spine = append(c.spine, r.p)
		c.arc = append(c.arc, r.v0*vScale+arc)
	}
	for k := range len(rings) - 1 {
		a, b := start[k], start[k+1]
		for _, off := range [][2]int{{0, outerCols}, {outerCols, innerCols}} {
			for q := range off[1] - 1 {
				p0, p1 := a+off[0]+q, a+off[0]+q+1
				q0, q1 := b+off[0]+q, b+off[0]+q+1
				m.Tris = append(m.Tris, [3]int{p0, q0, p1}, [3]int{p1, q0, q1})
			}
		}
	}
	// The faces wind outward, out of the lens, whichever way round the rings' side runs: the toon outline's hull is pushed out along the normals.
	if len(rings) > 1 && dot(cross(sub(rings[1].p, rings[0].p), rings[0].side), rings[0].out) < 0 {
		for i, t := range m.Tris {
			m.Tris[i] = [3]int{t[0], t[2], t[1]}
		}
	}
	c.Length = c.arc[len(c.arc)-1]
	c.Tip = rings[len(rings)-1].p
	c.detach = c.arc[0] + 0.3*(c.Length-c.arc[0])
	m.smoothNormals(func(v int) V3 {
		k := min(v/(outerCols+innerCols), len(rings)-1)
		return rings[k].out
	})
	return c
}

// face is what the front strands are laid out by: the front view's hair over the forehead and the face's heights.
type face struct {
	h              *Hair
	top, brow, eye float64
	chin, headM    float64
	centre         V3
	part, partSide float64
	innerL, innerR float64
	thick          float64
	// clear is how far over the cap the strands lie to clear the clumps hung from the crown.
	clear float64
}

// edge is how far down the front view's hair reaches over the forehead at x: the lowest height hair hangs to without a break from the top of that column, never under the eyes.
func (f *face) edge(x float64) float64 {
	m := f.h.wFront
	y := f.top + 0.01
	for y > f.top-0.08 && !m.at(x, y) {
		y -= 0.001
	}
	last, miss := y, 0
	for ; y > f.eye; y -= 0.001 {
		if m.at(x, y) {
			last, miss = y, 0
		} else if miss++; miss > 3 {
			break
		}
	}
	return max(last, f.eye)
}

// onFront is the point of surface r, a distance off the head's axis by angle and height, seen at x from in front: the angle on the front half whose point lies at x, and that point.
func (f *face) onFront(x, y float64, r func(th, y float64) float64) (V3, float64) {
	s := f.h.shell
	best, bd := 0.0, math.Inf(1)
	for d := -85.0; d <= 85; d += 0.5 {
		th := d * math.Pi / 180
		if d < 0 {
			th += 2 * math.Pi
		}
		if e := math.Abs(s.ax + r(th, y)*math.Sin(th) - x); e < bd {
			best, bd = th, e
		}
	}
	return s.point(best, y, r(best, y)), best
}

// scalpAt is the scalp's distance at th and y, or the shell less the hair's thickness where the scalp has none.
func (f *face) scalpAt(th, y float64) float64 {
	if v, ok := f.h.scalp.at(th, y); ok && v > 0 {
		return v
	}
	return max(f.h.shell.rhoAt(th, y)-f.thick, 0.01)
}

// capBottomAt is the cap's lowest height at th.
func (f *face) capBottomAt(th float64) float64 {
	cb := f.h.capBottom
	if len(cb) == 0 {
		return f.h.shell.bottomAt(th)
	}
	ft := th/(2*math.Pi)*float64(len(cb)) - 0.5
	i := int(math.Floor(ft))
	ft -= float64(i)
	get := func(i int) float64 { return cb[((i%len(cb))+len(cb))%len(cb)] }
	return lerp(get(i), get(i+1), ft)
}

// lieAt is how far off the axis a strand lies at th and y: over the clumps hung from the crown where the cap reaches, close over the skin below it, layer more for the strands lying over others.
func (f *face) lieAt(th, y, layer float64) float64 {
	on := f.scalpAt(th, y) + 0.004 + 0.3*layer
	cb := f.capBottomAt(th)
	over := max(f.h.shell.rhoAt(th, y)-capSink, f.scalpAt(th, y)) + f.clear + layer
	return lerp(on, max(on, over), smoothstep(cb-0.004, cb+0.025, y))
}

// ribbonAlong lays a ribbon down the front-view curve xy(t), t from 0 at the root to 1 at the tip, at r(th, y, t) off the axis, width w(t), faces bulging by bulge and inner at full width.
func (f *face) ribbonAlong(kind Kind, n int, xy func(t float64) (float64, float64), r func(th, y, t float64) float64, w func(t float64) float64, bulge, inner, v0 float64) Clump {
	pts := make([]V3, n+1)
	for k := range pts {
		t := float64(k) / float64(n)
		x, y := xy(t)
		pts[k], _ = f.onFront(x, y, func(th, y float64) float64 { return r(th, y, t) })
	}
	rings := make([]ring, n+1)
	for k := range pts {
		t := float64(k) / float64(n)
		var tan V3
		switch {
		case k == 0:
			tan = sub(pts[1], pts[0])
		case k == n:
			tan = sub(pts[n], pts[n-1])
		default:
			tan = sub(pts[k+1], pts[k-1])
		}
		out := norm(sub(pts[k], f.centre))
		side := norm(cross(out, norm(tan)))
		out = norm(cross(norm(tan), side))
		ww := w(t)
		g := ww / max(w(0.5), 1e-6)
		rings[k] = ring{p: pts[k], side: side, out: out, w: ww, bulge: bulge * min(g, 1), inner: inner * min(g, 1), v0: v0}
	}
	return sweepRibbon(kind, rings)
}

// buildFace builds what hangs over the face: the fringe swept from the parting across the forehead into pointed strands ending at the brows, a couple of thin strands between the eyes, and a lock down the far temple in front of the ear. The parting is on the side where the front view shows more forehead.
func (h *Hair) buildFace(sp Spec, headM, thick float64) (clumps []Clump, part, partSide float64) {
	fv := h.front
	s := h.shell
	_, chinPx := sp.Frame.Pixel(0, sp.Chin)
	headPx := chinPx - fv.top
	_, top := sp.Frame.World(fv.cx, fv.top)
	eye := sp.eyeY(fv.top, headPx)
	brow := eye + 0.075*headM
	f := &face{h: h, top: top, brow: brow, eye: eye, chin: sp.Chin, headM: headM, thick: thick, clear: 0.05 * headM}
	f.centre = V3{s.ax, top - 0.45*headM, s.az}
	half := 0.3 * headM
	// The side the forehead shows more of is the parting's.
	var lo, hi float64
	for k := 1; k <= 10; k++ {
		d := half * float64(k) / 11
		lo += f.edge(s.ax - d)
		hi += f.edge(s.ax + d)
	}
	f.partSide = 1.0
	if lo > hi {
		f.partSide = -1
	}
	f.part = s.ax + f.partSide*0.1*headM
	// The hair's inner edge either side of the face at the eyes.
	f.innerL, f.innerR = s.ax-0.4*headM, s.ax+0.4*headM
	for x := s.ax; x > s.ax-0.5*headM; x -= 0.001 {
		if h.wFront.at(x, eye) {
			f.innerL = x
			break
		}
	}
	for x := s.ax; x < s.ax+0.5*headM; x += 0.001 {
		if h.wFront.at(x, eye) {
			f.innerR = x
			break
		}
	}
	var out []Clump
	rootY := top - 0.16*headM
	lift := 0.1 * thick
	// The fringe: broad strands leaving the parting level, sweeping across the forehead away from it and bending down into points, the ones rooted farther back along the parting reaching farther round toward the far temple and lower. Each lies over the shell at the root and settles onto the forehead toward its tip.
	// Rooted along the parting at the top of the head, fanning away from it: on the far side diagonally across the forehead into points of varying length at the brow and the far temple; on the parting's own side one along the hairline and two over the dome down to the temple, leaving the forehead between bare.
	hl := sp.Hairline
	if hl == 0 {
		hl = brow + 0.25*headM
	}
	const (
		across = iota // diagonally across the forehead
		along         // down the parting's side along the hairline
		over          // over the dome, then down to the temple
	)
	tips := []struct {
		x, y, w float64
		path    int
	}{
		{0.0, hl - 0.012*headM, 0.1, across},
		{0.07, brow + 0.07*headM, 0.11, across},
		{0.15, brow - 0.01*headM, 0.14, across},
		{0.23, brow + 0.035*headM, 0.13, across},
		{0.31, eye + 0.03*headM, 0.15, across},
		{0.38, eye - 0.05*headM, 0.13, across},
		{-0.3, eye + 0.1*headM, 0.17, over},
		{-0.37, eye + 0.02*headM, 0.15, over},
	}
	for i, tp := range tips {
		x1, y1 := s.ax-f.partSide*tp.x*headM, tp.y
		x0 := f.part - f.partSide*0.012*headM*float64(min(i, 5))
		y0 := top - 0.05*headM
		if tp.x < 0 {
			x0 = f.part + f.partSide*0.02*headM
		}
		var p1, p2 [2]float64
		switch tp.path {
		case across:
			p1 = [2]float64{lerp(x0, x1, 0.45), lerp(y0, y1, 0.1)}
			p2 = [2]float64{lerp(x0, x1, 0.82), lerp(y0, y1, 0.6)}
		case along:
			p1 = [2]float64{lerp(x0, x1, 0.1), hl + 0.07*headM}
			p2 = [2]float64{lerp(x0, x1, 0.55), hl + 0.02*headM}
		case over:
			p1 = [2]float64{lerp(x0, x1, 0.75), lerp(y0, y1, 0.05)}
			p2 = [2]float64{x1 + math.Copysign(0.02*headM, x0-x1), lerp(y0, y1, 0.5)}
		}
		xy := func(t float64) (float64, float64) {
			a, b, c, d := (1-t)*(1-t)*(1-t), 3*(1-t)*(1-t)*t, 3*(1-t)*t*t, t*t*t
			return a*x0 + b*p1[0] + c*p2[0] + d*x1, a*y0 + b*p1[1] + c*p2[1] + d*y1
		}
		layer := float64(len(tips)-i) * 0.05 * thick
		r := func(th, y, t float64) float64 {
			// The root sinks into the cap.
			return f.lieAt(th, y, layer+lift) - (1-smoothstep(0, 0.08, t))*(lift+layer+0.003)
		}
		wmax := tp.w * headM
		w := func(t float64) float64 {
			return wmax * (0.3 + 0.7*smoothstep(0, 0.3, t)) * (1 - 0.97*smoothstep(0.6, 1, t))
		}
		out = append(out, f.ribbonAlong(KindFringe, 28, xy, r, w, 0.018*headM, 0.008*headM, 0.1))
	}
	// Two thin strands fall between the eyes.
	for i, tx := range []float64{s.ax - f.partSide*0.01*headM, s.ax + f.partSide*0.035*headM} {
		x0, y0 := f.part+f.partSide*0.01*headM, rootY-0.02*headM
		x1, y1 := tx, eye+0.04*headM+0.03*headM*float64(i)
		xy := func(t float64) (float64, float64) {
			return lerp(x0, x1, math.Pow(t, 0.7)), lerp(y0, y1, t)
		}
		r := func(th, y, t float64) float64 {
			return f.lieAt(th, y, 0.002) - (1-smoothstep(0, 0.15, t))*0.008
		}
		w := func(t float64) float64 { return 0.04 * headM * (1 - smoothstep(0.4, 1, t)*0.95) }
		out = append(out, f.ribbonAlong(KindFringe, 20, xy, r, w, 0.012*headM, 0.006*headM, 0.1))
	}
	// A lock down the far temple, over the face's edge, in front of the ear, ending above the chin; on the parting's side the ear shows beside the pin, as in an anime side part.
	for _, side := range []float64{-f.partSide} {
		xe := f.innerR
		if side < 0 {
			xe = f.innerL
		}
		// Rooted under the fringe at the hairline, close over the ear and the face's edge.
		x0, y0 := xe+side*0.01*headM, hl-0.01*headM
		x1, y1 := xe-side*0.03*headM, sp.Chin+0.12*headM
		xy := func(t float64) (float64, float64) {
			return lerp(x0, x1, t) + side*0.03*headM*math.Sin(math.Pi*t), lerp(y0, y1, t)
		}
		r := func(th, y, t float64) float64 {
			return f.scalpAt(th, y) + 0.035*headM - 0.015*headM*smoothstep(0.3, 1, t)
		}
		w := func(t float64) float64 {
			return 0.08 * headM * (0.5 + 0.5*smoothstep(0, 0.3, t)) * (1 - smoothstep(0.5, 1, t)*0.96)
		}
		out = append(out, f.ribbonAlong(KindSide, 24, xy, r, w, 0.014*headM, 0.008*headM, 0.15))
	}
	return out, f.part, f.partSide
}

// buildAhogeStrands curls a thin strand up off the crown beside the parting, as an anime head carries it.
func (h *Hair) buildAhogeStrands(partX, partSide, headM float64) []Clump {
	s := h.shell
	yTop := s.y(s.top)
	var out []Clump
	for i, sc := range []float64{1} {
		// Rooted just into the crown, the second strand a little behind the first.
		base := V3{partX, yTop - 0.02*headM - 0.03*headM*float64(i), s.az - 0.05*headM - 0.1*headM*float64(i)}
		// A hook: up, over toward the side away from the parting, and down a little.
		dir := -partSide
		if i == 1 {
			dir = partSide
		}
		p := [4]V3{
			base,
			add(base, V3{0, 0.2 * headM * sc, -0.05 * headM}),
			add(base, V3{dir * 0.17 * headM * sc, 0.26 * headM * sc, 0.06 * headM}),
			add(base, V3{dir * 0.22 * headM * sc, 0.12 * headM * sc, 0.12 * headM}),
		}
		const n = 20
		var pts []V3
		for k := 0; k <= n; k++ {
			t := float64(k) / n
			a, b, c, d := (1-t)*(1-t)*(1-t), 3*(1-t)*(1-t)*t, 3*(1-t)*t*t, t*t*t
			pts = append(pts, add(add(scale(p[0], a), scale(p[1], b)), add(scale(p[2], c), scale(p[3], d))))
		}
		normal := norm(cross(sub(p[1], p[0]), sub(p[3], p[0])))
		rings := make([]ring, len(pts))
		for k := range pts {
			t := float64(k) / n
			var tan V3
			switch {
			case k == 0:
				tan = sub(pts[1], pts[0])
			case k == n:
				tan = sub(pts[n], pts[n-1])
			default:
				tan = sub(pts[k+1], pts[k-1])
			}
			out := norm(cross(norm(tan), normal))
			w := 0.05 * headM * sc * (1 - smoothstep(0.45, 1, t)*0.95)
			rings[k] = ring{p: pts[k], side: normal, out: out, w: w, bulge: 0.45 * w, inner: 0.45 * w, v0: 0.05}
		}
		c := sweepRibbon(KindAhoge, rings)
		c.detach = 0
		out = append(out, c)
	}
	return out
}
