package basebody

import (
	"errors"
	"fmt"
	"math"
)

// EyeSpec is an eye's opening seen from the front: its fissure's upper and lower edges in world X and Y from the inner corner to the outer one, the same number of points each, sharing their ends.
type EyeSpec struct {
	Upper, Lower []V2
}

// MouthSpec is the closed mouth's line, the lips' seam, seen from the front from the character's right corner (lowest X) to its left one.
type MouthSpec struct {
	Seam []V2
}

// HeadSpec is what NewHead builds a head from.
type HeadSpec struct {
	Shape Shape
	// Origin is the point inside the head the surface is cast from; the head must be star-shaped about it.
	Origin V3
	// N is the cube-sphere's cells along each face's edge.
	N int
	// FrontHalfAngle is how far around the head, in radians from straight ahead, the cube's front face reaches, which holds the face's patches and its UV island; FrontLow and FrontHigh are the latitudes about Origin its bottom and top edges reach on the centre line.
	FrontHalfAngle, FrontLow, FrontHigh float64
	// Eyes[0] is the character's right eye, at lower X.
	Eyes  [2]EyeSpec
	Mouth MouthSpec
	// Nose is the nose tip seen from the front and NoseHeight how far it stands out of the face.
	Nose       V2
	NoseHeight float64
	// EyeRecess is how far behind the skin at the fissure's centre each eyeball's front lies, EyeRadius the eyeball's radius.
	EyeRecess, EyeRadius float64
	// front caches the front face's points on a coarse grid, where FrontAB starts its search.
	front *frontGrid
}

// frontGrid is the front face's skin at (n+1) x (n+1) even steps of a and b.
type frontGrid struct {
	n   int
	pts []V3
}

const frontGridN = 32

func (s *HeadSpec) frontGrid() *frontGrid {
	if s.front == nil {
		g := &frontGrid{n: frontGridN}
		for j := 0; j <= g.n; j++ {
			for i := 0; i <= g.n; i++ {
				g.pts = append(g.pts, s.FrontPoint(-1+2*float64(i)/float64(g.n), -1+2*float64(j)/float64(g.n)))
			}
		}
		s.front = g
	}
	return s.front
}

// Loops are the edge loops of an eye or the mouth: Rings[0] is the eyelids' margin or the lips' seam, each later ring one step out, the last on the face's grid; every ring has the same count of vertices, point j of each lying on one line out from the opening. U is each point's place along the opening from the inner corner (the right corner of the mouth) at 0 to the outer one at 1, and Upper says which lid or lip it is on; the two corners, Corner, are on both.
type Loops struct {
	Rings  [][]int
	U      []float64
	Upper  []bool
	Corner [2]int
	// ab holds each ring point's place on the front face.
	ab [][]V2
	// spacing is each ring's share of the way from the opening to the grid.
	spacing []float64
}

// Head is a generated head mesh at rest: quads whose corners run counter-clockwise seen from outside, a vertex normal and UV each, the eye and mouth loops, the jaw's weight on every vertex, and the joints it needs.
type Head struct {
	Spec  HeadSpec
	Pos   []V3
	Nrm   []V3
	UV    []V2
	Quads [][4]int
	// Front marks the vertices of the face's front island, which the face's art is painted on; FrontBox is the island's extent in world X and Y, which maps onto UV [0, 0.5] x [0, 0.5].
	Front    []bool
	FrontBox [4]float64
	Eyes     [2]Loops
	Mouth    Loops
	// Jaw is each vertex's weight on the jaw joint, at JawPivot; EyeCenter and EyeRadius are each eyeball's centre, its joint's place, and radius.
	Jaw       []float64
	JawPivot  V3
	EyeCenter [2]V3
	EyeRadius [2]float64
	// ab and onFront hold each vertex's place on the front face, for the vertices on it.
	ab      []V2
	onFront []bool
}

// cube faces: outward axis, then the axes a and b run along.
var cubeFaces = [6][3]V3{
	{{0, 0, 1}, {1, 0, 0}, {0, 1, 0}},   // front, +Z
	{{0, 0, -1}, {-1, 0, 0}, {0, 1, 0}}, // back
	{{1, 0, 0}, {0, 0, -1}, {0, 1, 0}},  // +X, the character's left
	{{-1, 0, 0}, {0, 0, 1}, {0, 1, 0}},  // -X
	{{0, 1, 0}, {1, 0, 0}, {0, 0, -1}},  // top
	{{0, -1, 0}, {1, 0, 0}, {0, 0, 1}},  // bottom
}

// direction is the ray from the origin through cube face f's point (a, b), warped so the front face covers the face: its edges at FrontHalfAngle around and at FrontLow and FrontHigh up.
func (s *HeadSpec) direction(f int, a, b float64) V3 {
	cf := cubeFaces[f]
	q := add(add(cf[0], scale(cf[1], a)), scale(cf[2], b))
	u := norm(q)
	phi0 := math.Atan2(u[0], u[2])
	lat0 := math.Asin(max(-1, min(1, u[1])))
	q45 := math.Pi / 4
	pf := s.FrontHalfAngle
	var phi float64
	if ap := math.Abs(phi0); ap <= q45 {
		phi = phi0 * pf / q45
	} else {
		phi = math.Copysign(pf+(ap-q45)*(math.Pi-pf)/(math.Pi-q45), phi0)
	}
	var lat float64
	switch {
	case lat0 <= -q45:
		lat = -math.Pi/2 + (lat0+math.Pi/2)*(s.FrontLow+math.Pi/2)/q45
	case lat0 >= q45:
		lat = s.FrontHigh + (lat0-q45)*(math.Pi/2-s.FrontHigh)/q45
	default:
		lat = s.FrontLow + (lat0+q45)*(s.FrontHigh-s.FrontLow)/(2*q45)
	}
	c := math.Cos(lat)
	return V3{c * math.Sin(phi), math.Sin(lat), c * math.Cos(phi)}
}

// FrontPoint is the skin at front-face coordinates (a, b), both in [-1, 1], before the nose.
func (s *HeadSpec) FrontPoint(a, b float64) V3 {
	return s.Shape.cast(s.Origin, s.direction(0, a, b))
}

// FrontAB finds the front-face coordinates of the skin seen at world (x, y) from the front, by Newton's method from the nearest point of a coarse grid.
func (s *HeadSpec) FrontAB(x, y float64) (V2, error) {
	best, bd := V2{}, math.Inf(1)
	g := s.frontGrid()
	for j := 0; j <= g.n; j++ {
		for i := 0; i <= g.n; i++ {
			p := g.pts[j*(g.n+1)+i]
			if d := math.Hypot(p[0]-x, p[1]-y); d < bd {
				best, bd = V2{-1 + 2*float64(i)/float64(g.n), -1 + 2*float64(j)/float64(g.n)}, d
			}
		}
	}
	ab := best
	const h = 1e-4
	for range 30 {
		p := s.FrontPoint(ab[0], ab[1])
		ex, ey := p[0]-x, p[1]-y
		if math.Hypot(ex, ey) < 1e-7 {
			return ab, nil
		}
		pa, pb := s.FrontPoint(ab[0]+h, ab[1]), s.FrontPoint(ab[0], ab[1]+h)
		j00, j01 := (pa[0]-p[0])/h, (pb[0]-p[0])/h
		j10, j11 := (pa[1]-p[1])/h, (pb[1]-p[1])/h
		det := j00*j11 - j01*j10
		if math.Abs(det) < 1e-12 {
			break
		}
		da := (j11*ex - j01*ey) / det
		db := (-j10*ex + j00*ey) / det
		// Damped, so a step never leaves the face.
		step := math.Hypot(da, db)
		if step > 0.2 {
			da, db = da*0.2/step, db*0.2/step
		}
		ab = V2{min(max(ab[0]-da, -1), 1), min(max(ab[1]-db, -1), 1)}
	}
	p := s.FrontPoint(ab[0], ab[1])
	if d := math.Hypot(p[0]-x, p[1]-y); d > 1e-4 {
		return ab, fmt.Errorf("basebody: (%.4f, %.4f) is %.1f mm off the head's front face", x, y, d*1000)
	}
	return ab, nil
}

// Defaults for a HeadSpec's zero fields.
const (
	DefaultHeadN     = 36
	defaultEyeRecess = 0.0015
	// lidGap keeps the lid's margin this far in front of the eyeball, so it hides the iris's edge.
	lidGap = 0.0006
)

// eyeSpacing is how far each eyelid ring lies from the margin toward the grid, as a share of the way; the first three are the upper lid's loops, the first two the lower lid's.
var eyeSpacing = []float64{0, 0.07, 0.16, 0.28, 0.45, 0.65, 0.83, 1}

// mouthSpacing is the same for the lips' rings.
var mouthSpacing = []float64{0, 0.12, 0.28, 0.5, 0.75, 1}

// lidRoll is how much of the margin's tuck into the socket each lid ring keeps.
var lidRoll = []float64{1, 0.38, 0.1}

// ErrFeaturesTooClose is NewHead's error when the eyes and the mouth lie too near each other on the front face's grid for their edge loops; a finer grid, a larger HeadSpec.N, has room for them.
var ErrFeaturesTooClose = errors.New("basebody: the eyes and mouth are too close for their edge loops")

// NewHead builds the head s describes.
func NewHead(s HeadSpec) (*Head, error) {
	if s.N == 0 {
		s.N = DefaultHeadN
	}
	if s.EyeRecess == 0 {
		s.EyeRecess = defaultEyeRecess
	}
	if len(s.Shape.Rows) < 3 {
		return nil, errors.New("basebody: the head's shape needs rows")
	}
	if s.Shape.field(s.Origin) >= 0 {
		return nil, errors.New("basebody: the head's origin is outside it")
	}
	for k, e := range s.Eyes {
		if len(e.Upper) < 3 || len(e.Upper) != len(e.Lower) {
			return nil, fmt.Errorf("basebody: eye %d needs matching upper and lower lids", k)
		}
	}
	if len(s.Mouth.Seam) < 3 {
		return nil, errors.New("basebody: the mouth needs a seam")
	}
	s.front = nil
	s.frontGrid()
	h := &Head{Spec: s}
	N := s.N
	// The patches: grid cells of the front face that the eyes and mouth replace.
	type patch struct {
		i0, j0, i1, j1 int // cells [i0, i1) x [j0, j1)
		loops          *Loops
		upper, lower   func(u float64) V2
		spacing        []float64
		inner          int // the corner on the side of lower a (0) or higher a (1) that is u = 0
	}
	cellOf := func(v float64) int { return int(math.Floor((v + 1) / 2 * float64(N))) }
	var patches []*patch
	addPatch := func(l *Loops, upper, lower []V2, margin int, spacing []float64) error {
		lo, hi := V2{2, 2}, V2{-2, -2}
		for _, p := range append(append([]V2{}, upper...), lower...) {
			ab, err := s.FrontAB(p[0], p[1])
			if err != nil {
				return err
			}
			lo, hi = V2{min(lo[0], ab[0]), min(lo[1], ab[1])}, V2{max(hi[0], ab[0]), max(hi[1], ab[1])}
		}
		p := &patch{i0: cellOf(lo[0]) - margin, j0: cellOf(lo[1]) - margin, i1: cellOf(hi[0]) + 1 + margin, j1: cellOf(hi[1]) + 1 + margin, loops: l, spacing: spacing}
		if p.i0 < 1 || p.j0 < 1 || p.i1 > N-1 || p.j1 > N-1 {
			return fmt.Errorf("basebody: a feature reaches past the front face (cells %d-%d x %d-%d of %d)", p.i0, p.i1, p.j0, p.j1, N)
		}
		for _, q := range patches {
			if p.i0 < q.i1 && q.i0 < p.i1 && p.j0 < q.j1 && q.j0 < p.j1 {
				return fmt.Errorf("%w (cells %d-%d x %d-%d and %d-%d x %d-%d)", ErrFeaturesTooClose, p.i0, p.i1, p.j0, p.j1, q.i0, q.i1, q.j0, q.j1)
			}
		}
		p.upper, p.lower = polyline(upper), polyline(lower)
		if upper[0][0] > upper[len(upper)-1][0] {
			p.inner = 1
		}
		patches = append(patches, p)
		return nil
	}
	for k := range 2 {
		if err := addPatch(&h.Eyes[k], s.Eyes[k].Upper, s.Eyes[k].Lower, 2, eyeSpacing); err != nil {
			return nil, err
		}
	}
	if err := addPatch(&h.Mouth, s.Mouth.Seam, s.Mouth.Seam, 2, mouthSpacing); err != nil {
		return nil, err
	}
	inPatch := func(i, j int) bool {
		for _, p := range patches {
			if i >= p.i0 && i < p.i1 && j >= p.j0 && j < p.j1 {
				return true
			}
		}
		return false
	}
	// The grid: one vertex per point of each face; the faces' shared edges get a vertex per face, with their own UVs.
	grid := make([][]int, 6)
	for f := range 6 {
		grid[f] = make([]int, (N+1)*(N+1))
		for j := 0; j <= N; j++ {
			for i := 0; i <= N; i++ {
				a, b := -1+2*float64(i)/float64(N), -1+2*float64(j)/float64(N)
				p := s.Shape.cast(s.Origin, s.direction(f, a, b))
				grid[f][j*(N+1)+i] = h.addVertex(p, f == 0, V2{a, b})
				if f > 0 {
					// The other faces' UVs: a tile each in the texture's lower half.
					t := f - 1
					x0, y0 := 0.5+0.25*float64(t%2), 0.0
					if t >= 2 {
						x0, y0 = 0.25*float64(t-2), 0.5
						if t == 4 {
							x0, y0 = 0.5, 0.75
						}
					}
					h.UV[len(h.UV)-1] = V2{x0 + 0.25*(a+1)/2, y0 + 0.25*(1-b)/2}
				}
			}
		}
		for j := range N {
			for i := range N {
				if f == 0 && inPatch(i, j) {
					continue
				}
				g := grid[f]
				h.Quads = append(h.Quads, [4]int{g[j*(N+1)+i], g[j*(N+1)+i+1], g[(j+1)*(N+1)+i+1], g[(j+1)*(N+1)+i]})
			}
		}
	}
	// The patches: rings from the opening out to the box of grid cells around it.
	for _, p := range patches {
		var per []int
		var perAB []V2
		g := grid[0]
		at := func(i, j int) { per, perAB = append(per, g[j*(N+1)+i]), append(perAB, h.ab[g[j*(N+1)+i]]) }
		// Counter-clockwise in (a, b) from the bottom-left corner.
		for i := p.i0; i < p.i1; i++ {
			at(i, p.j0)
		}
		for j := p.j0; j < p.j1; j++ {
			at(p.i1, j)
		}
		for i := p.i1; i > p.i0; i-- {
			at(i, p.j1)
		}
		for j := p.j1; j > p.j0; j-- {
			at(p.i0, j)
		}
		M := len(per)
		// The corners take the box's points on its left and right sides nearest their height.
		cornerAB := func(c V2) V2 {
			ab, _ := s.FrontAB(c[0], c[1])
			return ab
		}
		lc, rc := cornerAB(p.upper(0)), cornerAB(p.upper(1))
		if p.inner == 1 {
			lc, rc = rc, lc
		}
		nearest := func(onSide func(V2) bool, c V2) int {
			best, bd := -1, math.Inf(1)
			for j, q := range perAB {
				if onSide(q) {
					if d := math.Abs(q[1] - c[1]); d < bd {
						best, bd = j, d
					}
				}
			}
			return best
		}
		aLo, aHi := -1+2*float64(p.i0)/float64(N), -1+2*float64(p.i1)/float64(N)
		jl := nearest(func(q V2) bool { return math.Abs(q[0]-aLo) < 1e-9 }, lc)
		jr := nearest(func(q V2) bool { return math.Abs(q[0]-aHi) < 1e-9 }, rc)
		// The upper path runs counter-clockwise from the right corner over the top to the left one.
		l := p.loops
		l.U = make([]float64, M)
		l.Upper = make([]bool, M)
		pathFrac := func(from, to int) {
			var cum []float64
			total := 0.0
			for j := from; ; j = (j + 1) % M {
				if j != from {
					prev := (j - 1 + M) % M
					total += math.Hypot(perAB[j][0]-perAB[prev][0], perAB[j][1]-perAB[prev][1])
				}
				cum = append(cum, total)
				if j == to {
					break
				}
			}
			for k, j := 0, from; ; k, j = k+1, (j+1)%M {
				l.U[j] = cum[k] / total
				if j == to {
					break
				}
			}
		}
		// Upper: right corner to left corner; its fraction runs from the right, so flip it to run from the left corner.
		pathFrac(jr, jl)
		for j := jr; ; j = (j + 1) % M {
			l.Upper[j] = true
			l.U[j] = 1 - l.U[j]
			if j == jl {
				break
			}
		}
		pathFrac(jl, jr)
		// U so far runs from the left corner (lower a); make it run from the inner one.
		if p.inner == 1 {
			for j := range l.U {
				l.U[j] = 1 - l.U[j]
			}
		}
		l.Corner = [2]int{jl, jr}
		if p.inner == 1 {
			l.Corner = [2]int{jr, jl}
		}
		l.Upper[jl], l.Upper[jr] = true, true
		l.spacing = p.spacing
		ring0 := make([]V2, M)
		for j := range M {
			c := p.lower(l.U[j])
			if l.Upper[j] && j != jl && j != jr {
				c = p.upper(l.U[j])
			}
			ab, err := s.FrontAB(c[0], c[1])
			if err != nil {
				return nil, err
			}
			ring0[j] = ab
		}
		K := len(p.spacing) - 1
		l.Rings = make([][]int, K+1)
		l.ab = make([][]V2, K+1)
		l.Rings[K], l.ab[K] = per, perAB
		for k := range K {
			l.Rings[k] = make([]int, M)
			l.ab[k] = make([]V2, M)
			for j := range M {
				t := p.spacing[k]
				ab := V2{lerp(ring0[j][0], perAB[j][0], t), lerp(ring0[j][1], perAB[j][1], t)}
				l.ab[k][j] = ab
				l.Rings[k][j] = h.addVertex(s.FrontPoint(ab[0], ab[1]), true, ab)
			}
		}
		for k := range K {
			for j := range M {
				jn := (j + 1) % M
				h.Quads = append(h.Quads, [4]int{l.Rings[k][j], l.Rings[k][jn], l.Rings[k+1][jn], l.Rings[k+1][j]})
			}
		}
	}
	h.finish()
	return h, nil
}

// addVertex adds a skin vertex at p, with its normal from the shape, and returns its index.
func (h *Head) addVertex(p V3, front bool, ab V2) int {
	h.Pos = append(h.Pos, p)
	h.Nrm = append(h.Nrm, h.Spec.Shape.normal(p))
	h.UV = append(h.UV, V2{})
	h.ab = append(h.ab, ab)
	h.onFront = append(h.onFront, front)
	h.Front = append(h.Front, front)
	return len(h.Pos) - 1
}

// polyline returns the point at fraction u along ps by length.
func polyline(ps []V2) func(u float64) V2 { return Polyline(ps) }

// Polyline is the point at share u of the way along ps by length, u clamped to [0, 1].
func Polyline(ps []V2) func(u float64) V2 {
	cum := []float64{0}
	for i := 1; i < len(ps); i++ {
		cum = append(cum, cum[i-1]+math.Hypot(ps[i][0]-ps[i-1][0], ps[i][1]-ps[i-1][1]))
	}
	total := cum[len(cum)-1]
	return func(u float64) V2 {
		d := min(max(u, 0), 1) * total
		i := 0
		for i < len(cum)-2 && cum[i+1] < d {
			i++
		}
		t := 0.0
		if cum[i+1] > cum[i] {
			t = (d - cum[i]) / (cum[i+1] - cum[i])
		}
		return V2{lerp(ps[i][0], ps[i+1][0], t), lerp(ps[i][1], ps[i+1][1], t)}
	}
}

// finish adds the nose, places the eyeballs and tucks the lids into their sockets, lays out the front UV island, weights the jaw and turns every quad to face out.
func (h *Head) finish() {
	s := &h.Spec
	// The nose: a soft bump above its tip's mark, longer than wide.
	if s.NoseHeight > 0 {
		for v, p := range h.Pos {
			if !h.onFront[v] {
				continue
			}
			dx, dy := (p[0]-s.Nose[0])/0.006, (p[1]-(s.Nose[1]+0.004))/0.011
			if dy < 0 {
				dy *= 2.2
			}
			g := s.NoseHeight * math.Exp(-(dx*dx + dy*dy))
			if g < 1e-6 {
				continue
			}
			n := h.Nrm[v]
			h.Pos[v] = add(p, scale(n, g))
			// Tilt the normal by the bump's slope.
			gx := -2 * dx / 0.006 * g
			gy := -2 * dy / 0.011 * g
			h.Nrm[v] = norm(sub(n, V3{gx, gy, 0}))
		}
	}
	// The eyeballs: behind each fissure's centre, as far back as keeps them under the skin around the opening.
	for k := range 2 {
		l := &h.Eyes[k]
		e := s.Eyes[k]
		x0, x1, y0, y1 := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
		for _, p := range append(append([]V2{}, e.Upper...), e.Lower...) {
			x0, x1, y0, y1 = min(x0, p[0]), max(x1, p[0]), min(y0, p[1]), max(y1, p[1])
		}
		cab, _ := s.FrontAB((x0+x1)/2, (y0+y1)/2)
		front := s.FrontPoint(cab[0], cab[1])
		// The eyeball's centre lies behind the fissure's centre along the skin's normal, so it turns out with the face, as deep as makes the sphere follow the margin pushed in by the recess best; EyeRadius fixes its size instead.
		n := s.Shape.normal(front)
		var margin []V3
		for _, v := range l.Rings[0] {
			margin = append(margin, sub(h.Pos[v], scale(h.Nrm[v], s.EyeRecess)))
		}
		fit := func(t float64) (float64, float64) {
			c := sub(front, scale(n, t))
			var sum, sum2 float64
			for _, p := range margin {
				d := length(sub(p, c))
				sum, sum2 = sum+d, sum2+d*d
			}
			m := sum / float64(len(margin))
			return m, sum2/float64(len(margin)) - m*m
		}
		var t, r float64
		if s.EyeRadius > 0 {
			r, t = s.EyeRadius, s.EyeRadius+s.EyeRecess
		} else {
			best := math.Inf(1)
			for tt := 0.6 * (x1 - x0); tt <= 0.15; tt += 0.0005 {
				if m, v := fit(tt); v < best {
					best, t, r = v, tt, m
				}
			}
		}
		// Deep enough that, seen from the front, the eyeball fills the whole opening well inside its rim, so the lids tuck straight back onto it.
		if s.EyeRadius == 0 {
			for ; t < 0.2; t += 0.0005 {
				c := sub(front, scale(n, t))
				r, _ = fit(t)
				covered := true
				for _, v := range l.Rings[0] {
					if math.Hypot(h.Pos[v][0]-c[0], h.Pos[v][1]-c[1]) > 0.85*r {
						covered = false
						break
					}
				}
				if covered {
					break
				}
			}
		}
		c := sub(front, scale(n, t))
		h.EyeRadius[k] = r
		// Push it back until the skin covers it: the lids, which tuck onto it after, and the skin beyond their roll. Where the face turns away toward the outer corner a lid can lie behind a sphere fitted to the whole margin; the eyeball would show in front of it there.
		K := len(l.Rings) - 1
		for rk := 0; rk <= K; rk++ {
			gap := 0.0008
			if rk < len(lidRoll) {
				gap = lidGap
			}
			for _, v := range l.Rings[rk] {
				p := h.Pos[v]
				if z, ok := sphereZ(c, r, p[0], p[1]); ok && z+gap > p[2] {
					c[2] -= z + gap - p[2]
				}
			}
		}
		h.EyeCenter[k] = c
		for rk := range lidRoll {
			for _, v := range l.Rings[rk] {
				h.Pos[v] = tuck(c, r, h.Pos[v], lidRoll[rk])
			}
		}
	}
	// The front island: the front face's vertices planar along Z into UV [0, 0.5]^2.
	x0, x1, y0, y1 := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for v, p := range h.Pos {
		if h.onFront[v] {
			x0, x1, y0, y1 = min(x0, p[0]), max(x1, p[0]), min(y0, p[1]), max(y1, p[1])
		}
	}
	side := max(x1-x0, y1-y0)
	cx, cy := (x0+x1)/2, (y0+y1)/2
	h.FrontBox = [4]float64{cx - side/2, cy - side/2, cx + side/2, cy + side/2}
	for v, p := range h.Pos {
		if h.onFront[v] {
			h.UV[v] = h.FrontUV(p[0], p[1])
		}
	}
	h.weighJaw()
	// Every quad faces out.
	for qi, q := range h.Quads {
		a, b, c, d := h.Pos[q[0]], h.Pos[q[1]], h.Pos[q[2]], h.Pos[q[3]]
		n := cross(sub(c, a), sub(d, b))
		out := add(add(h.Nrm[q[0]], h.Nrm[q[1]]), add(h.Nrm[q[2]], h.Nrm[q[3]]))
		if dot(n, out) < 0 {
			h.Quads[qi] = [4]int{q[3], q[2], q[1], q[0]}
		}
	}
}

// FrontUV is the UV of world (x, y) on the front island.
func (h *Head) FrontUV(x, y float64) V2 {
	b := h.FrontBox
	return V2{0.5 * (x - b[0]) / (b[2] - b[0]), 0.5 * (b[3] - y) / (b[3] - b[1])}
}

func sq(x float64) float64 { return x * x }

func cross(a, b V3) V3 {
	return V3{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}

// sphereZ is the front of the sphere at c of radius r seen at (x, y), false outside it.
func sphereZ(c V3, r, x, y float64) (float64, bool) {
	d2 := r*r - (x-c[0])*(x-c[0]) - (y-c[1])*(y-c[1])
	if d2 < 0 {
		return 0, false
	}
	return c[2] + math.Sqrt(d2), true
}

// tuck moves p straight back, along -Z, by share of the way that brings it to just in front of the eyeball at c of radius r, rolling the lid into the socket without moving it as seen from the front; a point already that close, or beside the eyeball, stays.
func tuck(c V3, r float64, p V3, share float64) V3 {
	z, ok := sphereZ(c, r, p[0], p[1])
	if !ok {
		return p
	}
	p[2] -= share * max(p[2]-(z+lidGap), 0)
	return p
}

// weighJaw weights every vertex to the jaw by JawWeight, the lower lip's ring points in full and the upper's not at all.
func (h *Head) weighJaw() {
	s := &h.Spec
	seam := polyline(s.Mouth.Seam)
	my := seam(0.5)[1]
	eyeY := (s.Eyes[0].Upper[len(s.Eyes[0].Upper)/2][1] + s.Eyes[1].Upper[len(s.Eyes[1].Upper)/2][1]) / 2
	r, _ := s.Shape.row(my)
	h.JawPivot = V3{s.Shape.CX, (eyeY + my) / 2, (r.Front+r.Back)/2 - 0.1*(r.Front-r.Back)}
	// The lips' ring points go by the lip they are on; the seam's corners take half.
	lower := map[int]bool{}
	for _, ring := range h.Mouth.Rings {
		for j, v := range ring {
			lower[v] = !h.Mouth.Upper[j]
		}
	}
	corner := map[int]bool{h.Mouth.Rings[0][h.Mouth.Corner[0]]: true, h.Mouth.Rings[0][h.Mouth.Corner[1]]: true}
	h.Jaw = make([]float64, len(h.Pos))
	for v, p := range h.Pos {
		lw, ok := lower[v]
		h.Jaw[v] = h.JawWeight(p, ok, lw)
		if corner[v] {
			h.Jaw[v] = h.JawWeight(p, true, true) / 2
		}
	}
}

// JawWeight is how much the jaw moves a point at p at rest: in the mouth's corridor, all of it below the lips' seam and none above, where forced says lower decides which side a point on the seam is on; outside it, fading in below the mouth over the jaw; nothing behind the jaw's pivot.
func (h *Head) JawWeight(p V3, forced, lower bool) float64 {
	s := &h.Spec
	seam := polyline(s.Mouth.Seam)
	left, right := s.Mouth.Seam[0], s.Mouth.Seam[len(s.Mouth.Seam)-1]
	mx := (left[0] + right[0]) / 2
	half := (right[0] - left[0]) / 2
	my := seam(0.5)[1]
	u := min(max((p[0]-left[0])/(right[0]-left[0]), 0), 1)
	corridor := smoothstep(half+0.008, half+0.001, math.Abs(p[0]-mx))
	below := 0.0
	if forced {
		if lower {
			below = 1
		}
	} else if p[1] < seam(u)[1]-1e-5 {
		below = 1
	}
	wo := smoothstep(my-0.002, my-0.016, p[1])
	w := corridor*below + (1-corridor)*wo
	return w * smoothstep(h.JawPivot[2]-0.01, h.JawPivot[2]+0.015, p[2])
}
