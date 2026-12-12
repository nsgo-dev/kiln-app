package hairgen

import (
	"math"
)

// Kind is what a clump is by where it hangs.
// underFan is how far under the chin a lock takes to fan forward to the full reach of the hair there.
const underFan = 0.04

// strandWidth is about how wide one strand of a clump is.
const strandWidth = 0.05

type Kind int

const (
	KindBack Kind = iota
	KindSide
	KindFringe
	KindAhoge
)

var kindNames = [...]string{"back", "side", "fringe", "ahoge"}

func (k Kind) String() string { return kindNames[k] }

// Mesh is a part's triangles in world space, each vertex weighted to at most two bones: 0 is the head, 1 on the joints of Hair.Chains in order.
type Mesh struct {
	Pos, Nrm []V3
	UV       [][2]float64
	Tris     [][3]int
	Bones    [][2]int
	Weights  [][2]float64
	// Tip, when set, is how far toward its clump's tip each vertex lies, 0 at the root and 1 at the tip, which thins the outline; unset, the outline thins by V from the crown.
	Tip []float64
}

func (m *Mesh) vertex(p V3, uv [2]float64) int {
	m.Pos = append(m.Pos, p)
	m.UV = append(m.UV, uv)
	m.Bones = append(m.Bones, [2]int{})
	m.Weights = append(m.Weights, [2]float64{1, 0})
	return len(m.Pos) - 1
}

// smoothNormals sets each vertex's normal to the area-weighted mean of its triangles', or fallback(v) where they have none.
func (m *Mesh) smoothNormals(fallback func(v int) V3) {
	m.Nrm = make([]V3, len(m.Pos))
	for _, t := range m.Tris {
		n := cross(sub(m.Pos[t[1]], m.Pos[t[0]]), sub(m.Pos[t[2]], m.Pos[t[0]]))
		for _, v := range t {
			m.Nrm[v] = add(m.Nrm[v], n)
		}
	}
	for v, n := range m.Nrm {
		if length(n) < 1e-12 {
			m.Nrm[v] = fallback(v)
		} else {
			m.Nrm[v] = norm(n)
		}
	}
}

// Clump is one lock of hair: a lens-shaped band swept from the crown along the shell to its tip.
type Clump struct {
	Kind Kind
	// Tip is the clump's end, Length its length from the crown along its middle.
	Tip    V3
	Length float64
	// Chain is the index in Hair.Chains of the spring chain that swings it, -1 for none.
	Chain int
	Mesh  Mesh
	// spine is the clump's middle from crown to tip, with the arc length at each point.
	spine []V3
	arc   []float64
	// detach is the arc length where the clump leaves the scalp.
	detach float64
}

// clumpStyle sets a clump's thickness and how its surface sits off the shell.
type clumpStyle struct {
	bulge, inner float64
	lift         float64
	wave         float64
	flick        float64
}

// outerCols and innerCols are the vertices across a clump's outer and inner faces.
const (
	outerCols = 9
	innerCols = 5
)

// vScale is the length of hair the texture's V spans, from the crown.
const vScale = 0.32

// crownArc is how far from the crown, along the shell, the strands rise out of the cap over crownFade; capSink is how far under the shell the cap lies.
const (
	crownArc  = 0.035
	crownFade = 0.03
	capSink   = 0.003
	// capMargin is how far under the head template's painted hairline the cap reaches over the forehead; negative stops it short, over the paint fading in above the hairline, so no hard cap edge crosses the forehead between the fringe's strands.
	capMargin = -0.008
)

// buildClump sweeps the clump for t over s: one to three strands side by side across its span, forked at its end as anime locks are, the strand holding the tip reaching it and the others ending higher, each a lens swept from the shell's top down to its end.
func buildClump(s *shell, t tip, kind Kind, st clumpStyle, overlap float64, phase float64, onScalp func(p V3) bool) Clump {
	at := t.at
	from := at - math.Mod(at-t.from+4*math.Pi, 2*math.Pi)
	to := at + math.Mod(t.to-at+4*math.Pi, 2*math.Pi)
	if from >= at {
		from = at - 0.05
	}
	if to <= at {
		to = at + 0.05
	}
	yValley := max(s.bottomAt(from), s.bottomAt(to))
	// A wide clump forks: notches rise between its strands, a share of the way from the tip to its valleys.
	mid := (t.y + yValley) / 2
	width := (to - from) * s.rhoAt(at, mid)
	// Locks a few centimetres wide, as anime hair is drawn.
	n := min(max(int(math.Round(width/strandWidth)), 1), 5)
	bounds := make([]float64, n+1)
	for k := range bounds {
		bounds[k] = lerp(from, to, float64(k)/float64(n))
	}
	depth := 0.55 * (yValley - t.y)
	hw := 0.45 * (to - from) / float64(n)
	notched := func(th float64) float64 {
		b := s.bottomAt(th)
		for k := 1; k < n; k++ {
			if d := math.Abs(th-bounds[k]) / hw; d < 1 {
				b += depth * (1 - d)
			}
		}
		return b
	}
	c := Clump{Kind: kind, Chain: -1}
	main := 0
	for k := range n {
		if at >= bounds[k] && at <= bounds[k+1] {
			main = k
		}
	}
	for k := range n {
		a, b := bounds[k], bounds[k+1]
		tipAt, tipY := at, t.y
		if k != main {
			tipY = math.Inf(1)
			for th := a; th <= b; th += 0.25 * math.Pi / 180 {
				if v := notched(th); v < tipY {
					tipAt, tipY = th, v
				}
			}
		}
		// Strands of a clump overlap their neighbours a little; the clump's outer strands reach over the next clumps by overlap.
		ovA, ovB := 0.08, 0.08
		if k == 0 {
			ovA = overlap
		}
		if k == n-1 {
			ovB = overlap
		}
		sst := st
		if k%2 == 1 {
			sst.lift += 0.25 * st.inner
		}
		strand := sweepStrand(s, tipAt, tipY, a, b, ovA, ovB, [2]bool{kind == KindSide && k == 0, kind == KindSide && k == n-1}, notched, sst, phase+float64(k)*2.1)
		base := len(c.Mesh.Pos)
		c.Mesh.Pos = append(c.Mesh.Pos, strand.mesh.Pos...)
		c.Mesh.UV = append(c.Mesh.UV, strand.mesh.UV...)
		c.Mesh.Bones = append(c.Mesh.Bones, strand.mesh.Bones...)
		c.Mesh.Weights = append(c.Mesh.Weights, strand.mesh.Weights...)
		for _, tr := range strand.mesh.Tris {
			c.Mesh.Tris = append(c.Mesh.Tris, [3]int{tr[0] + base, tr[1] + base, tr[2] + base})
		}
		if k == main {
			c.spine, c.arc, c.Length = strand.spine, strand.arc, strand.length
		}
	}
	c.Tip = c.spine[len(c.spine)-1]
	// The clump leaves the scalp where its middle first stands well off it, or past it.
	c.detach = c.Length * 0.5
	seen := false
	for k, p := range c.spine {
		on := onScalp(p)
		if seen && !on {
			c.detach = min(c.arc[k], c.detach)
			break
		}
		seen = seen || on
	}
	m := &c.Mesh
	m.smoothNormals(func(v int) V3 {
		p := m.Pos[v]
		return norm(V3{p[0] - s.ax, 0, p[2] - s.az})
	})
	return c
}

// strand is one lens swept down the shell.
type strand struct {
	mesh   Mesh
	spine  []V3
	arc    []float64
	length float64
}

// sweepStrand sweeps a lens from the shell's top down to its tip at angle at and height yTip: rings across the angles within [from, to] where bottom hangs at least that low, nearest the tip, widened above the strand's valleys by ovA and ovB of its span to either side.
// open says whether the strand's from and to edges are its clump's outer edges.
func sweepStrand(s *shell, at, yTip, from, to, ovA, ovB float64, open [2]bool, bottom func(th float64) float64, st clumpStyle, phase float64) strand {
	yTop := s.y(s.top)
	yValley := max(bottom(from), bottom(to))
	// The edge either side of the tip, at height y: the nearest angles from the tip whose hair ends above y.
	const dth = 0.25 * math.Pi / 180
	edge := func(y float64, dir float64, end float64, open bool) float64 {
		bottom := bottom
		// Under the chin an outer edge facing the front follows the locks reaching round under the face, fanning out over a few centimetres so the lock sweeps forward rather than stepping.
		if y < s.chin && open && math.Cos(end+dir*0.01) > math.Cos(end) {
			end += dir * math.Pi / 4 * smoothstep(0, underFan, s.chin-y)
			notched := bottom
			bottom = func(th float64) float64 { return min(notched(th), s.underAt(th)) }
		}
		th := at
		for {
			next := th + dir*dth
			if (dir < 0 && next <= end) || (dir > 0 && next >= end) {
				return end
			}
			if bottom(next) > y {
				b0, b1 := bottom(th), bottom(next)
				f := 0.0
				if b1 != b0 {
					f = min(max((y-b0)/(b1-b0), 0), 1)
				}
				return th + dir*dth*f
			}
			th = next
		}
	}
	span := func(y float64) (float64, float64, float64) {
		l, r := edge(y, -1, from, open[0]), edge(y, 1, to, open[1])
		w := smoothstep(yValley-0.01, yValley+0.03, y)
		l -= w * ovA * (to - from)
		r += w * ovB * (to - from)
		return l, r, (l + r) / 2
	}
	var out strand
	var ys, arc []float64
	var prev V3
	for y := yTop; ; y -= 0.001 {
		if y < yTip {
			y = yTip
		}
		_, _, m := span(y)
		p := s.point(m, y, s.rhoAt(m, y))
		if len(ys) == 0 {
			arc = append(arc, 0)
		} else {
			arc = append(arc, arc[len(arc)-1]+length(sub(p, prev)))
		}
		ys = append(ys, y)
		prev = p
		if y <= yTip {
			break
		}
	}
	L := arc[len(arc)-1]
	out.length = L
	rings := min(max(int(math.Ceil(L/0.01)), 10), 32)
	yAt := func(sArc float64) float64 {
		for k := 1; k < len(arc); k++ {
			if arc[k] >= sArc {
				f := (sArc - arc[k-1]) / max(arc[k]-arc[k-1], 1e-9)
				return lerp(ys[k-1], ys[k], f)
			}
		}
		return yTip
	}
	m := &out.mesh
	ringStart := make([]int, rings+1)
	for ri := 0; ri <= rings; ri++ {
		// Rings crowd toward the tip, where the strand narrows and curls.
		f := float64(ri) / float64(rings)
		sArc := L * (1 - math.Pow(1-f, 1.3))
		y := yAt(sArc)
		l, r, mth := span(y)
		toTip := (L - sArc) / max(L, 1e-6)
		// The lens thins over the last stretch to the tip; the band stands proud of the shell by lift, and curls out at the end by flick.
		taper := smoothstep(0, 0.35, toTip)
		// Over the crown the strands lie flush in one smooth surface, parting only as they fall.
		root := smoothstep(0.04, 0.3, sArc/max(L, 1e-6))
		bulge := st.bulge * taper * (0.15 + 0.85*root)
		inner := st.inner * taper * root
		curl := 0.5 * st.flick * math.Pow(1-toTip, 3)
		// Over the crown the strand lies under the cap and rises out of it, so the locks part from a smooth crown.
		emerge := smoothstep(crownArc, crownArc+crownFade, sArc)
		if L < 2*(crownArc+crownFade) {
			emerge = 1
		}
		curl -= (1 - emerge) * (st.lift + st.bulge + capSink)
		bulge *= emerge
		// A lock hangs straight from the crown and waves only toward its end, in a long S rather than a ripple, its tip curling aside one way or the other.
		fl := sArc / max(L, 1e-6)
		wave := st.wave * math.Sin(2*math.Pi*sArc/0.13+phase) * smoothstep(0.35, 0.85, fl)
		side := 1.0
		if math.Sin(3.7*phase) < 0 {
			side = -1
		}
		wave += side * 0.9 * st.flick * math.Pow(1-toTip, 2.5)
		sway := wave / max(s.rhoAt(mth, y), 0.03)
		// The lock narrows to a point at its tip.
		nw := 0.18 + 0.82*smoothstep(0, 0.4, toTip)
		l, r = mth+(l-mth)*nw+sway, mth+(r-mth)*nw+sway
		v := sArc / vScale
		ringStart[ri] = len(m.Pos)
		for k := range outerCols {
			u := float64(k) / float64(outerCols-1)
			th := lerp(l, r, u)
			rr := s.rhoAt(th, y) + st.lift + curl + bulge*math.Pow(math.Sin(math.Pi*u), 0.6)
			m.vertex(s.point(th, y, rr), [2]float64{0.5 * u, v})
		}
		for k := range innerCols {
			u := 1 - float64(k)/float64(innerCols-1)
			th := lerp(l, r, u)
			rr := s.rhoAt(th, y) + st.lift + curl - inner*math.Pow(math.Sin(math.Pi*u), 0.8)
			m.vertex(s.point(th, y, rr), [2]float64{0.5 + 0.5*(1-u), v})
		}
		out.spine = append(out.spine, s.point(mth+sway, y, s.rhoAt(mth, y)+st.lift+curl))
		out.arc = append(out.arc, sArc)
	}
	for ri := range rings {
		a, b := ringStart[ri], ringStart[ri+1]
		quads := func(off, n int) {
			for k := range n - 1 {
				p0, p1 := a+off+k, a+off+k+1
				q0, q1 := b+off+k, b+off+k+1
				m.Tris = append(m.Tris, [3]int{p0, q0, p1}, [3]int{p1, q0, q1})
			}
		}
		quads(0, outerCols)
		quads(outerCols, innerCols)
	}
	return out
}
