package hairgen

import (
	"container/heap"
	"errors"
	"math"
	"slices"
)

// Strand tracing and sweeping, as shares of the head's height, the figure's top to the chin.
const (
	// meshStep is the step a strand is traced over the surface by, and meshRing the spacing of its swept rings.
	meshStep = 0.018
	meshRing = 0.075
	// meshMaxW and meshMinW bound a strand's width, meshMaxT its thickness.
	meshMaxW = 0.2
	meshMinW = 0.06
	// meshWiden widens each strand past the hair it covers, so neighbours overlap and close the gaps between them.
	meshWiden = 1.25
	meshMaxT  = 0.11
	// meshRound is the least thickness a strand has for its width.
	meshRound = 0.4
	// meshRoot is how near the crown, over the surface, a strand ends: the body covers it from there up.
	meshRoot = 0.1
	// meshCapInset is how far under the generated hair the cap lies, and meshCapEdgeSink how much deeper still at its open edges, easing in over meshCapTrim.
	meshCapInset    = 0.001
	meshCapEdgeSink = 0.015
	meshCapTrim     = 0.08
	// meshMaxHole is the longest way around a hole in the generated hair that is closed rather than kept as an edge.
	meshMaxHole = 0.4
	// meshLift is the most a strand stands proud of the generated surface: strands traced later, which end higher, lie over those before.
	meshLift = 0.018
	// meshTipR is how far round a lock's end reaches no farther from the crown, and meshTipLen how far from the root at least it lies.
	meshTipR   = 0.1
	meshTipLen = 0.25
)

// meshFloorMargin is how far under the views' lowest hair the generated hair is kept.
const meshFloorMargin = 0.02

// meshMaxStrands bounds how many strands FromMesh sweeps.
const meshMaxStrands = 100

// FromMesh rebuilds the generated model's hair, sp.Mesh, as clean cel hair that keeps its design: it drops what of it is not hair (the skin and hairpin colours spilt onto it, islands, what hangs below the views' hair or down the throat) and smooths its facets and ragged edges into the hair's body, then traces a strand from each lock's end up its shortest path over the surface to the crown and sweeps a lens clump down it as wide and thick as the lock, standing just proud of the body. It hangs spring chains down the clumps, weights the body to the clump nearest each point, fits colliders as Build does, and paints everything from the views' colours.
func FromMesh(sp Spec) (*Hair, error) {
	if sp.Mesh == nil || len(sp.Mesh.Tris) == 0 {
		return nil, errors.New("hairgen: no generated hair to rebuild")
	}
	h, vs, err := readViews(sp)
	if err != nil {
		return nil, err
	}
	fv := h.front
	_, topY := sp.Frame.World(fv.cx, fv.top)
	headM := topY - sp.Chin
	// The head's axis: the scalp's middle across and front to back, and its crown, the scalp's top over it.
	var ax float64
	zlo, zhi := math.Inf(1), math.Inf(-1)
	ytop := math.Inf(-1)
	n := 0
	for _, t := range sp.Scalp {
		for _, p := range t {
			ax += p[0]
			n++
			zlo, zhi = min(zlo, p[2]), max(zhi, p[2])
			ytop = max(ytop, p[1])
		}
	}
	ax /= float64(n)
	az := (zlo + zhi) / 2
	ylo, yhi := math.Inf(1), math.Inf(-1)
	for _, t := range sp.Mesh.Tris {
		for _, p := range t {
			ylo, yhi = min(ylo, p[1]), max(yhi, p[1])
		}
	}
	scalp := newCylMap(ax, az, min(ylo, sp.Chin)-0.02, max(yhi, ytop)+0.02, 0.002)
	for _, t := range sp.Scalp {
		scalp.draw(t, 1)
	}
	body := newCylMap(ax, az, min(ylo, sp.Chin)-0.02, max(yhi, ytop)+0.02, 0.002)
	h.scalp, h.chin = scalp, sp.Chin
	crown := V3{ax, ytop + 0.01, az}
	s := newSurface(sp.Mesh, crown, sp.Chin, h.hairFloor(sp)-meshFloorMargin)
	if len(s.tris) == 0 {
		return nil, errors.New("hairgen: the generated hair has nothing left once cleaned")
	}
	scalpIdx := newTriIndex(sp.Scalp)
	eyeY := sp.eyeY(fv.top, vs.headPx)
	strands := s.traceStrands(headM, scalpIdx)
	h.Clumps = make([]Clump, 0, len(strands))
	onScalp := func(p V3) bool {
		th, y, r := scalp.polar(p)
		v, ok := scalp.at(th, y)
		return ok && r-v < 0.1*headM
	}
	for k, st := range strands {
		c := st.sweep(headM, float64(k)/float64(max(len(strands)-1, 1)))
		th, _, _ := scalp.polar(c.Tip)
		cth := math.Cos(th)
		switch {
		case c.Tip[1] > ytop+0.005:
			c.Kind = KindAhoge
		case cth > 0.35 && c.Tip[1] > eyeY-0.1*headM:
			c.Kind = KindFringe
		case cth < -0.2:
			c.Kind = KindBack
		default:
			c.Kind = KindSide
		}
		// The clump leaves the scalp where its middle first stands well off it.
		c.detach = 0.5 * c.Length
		seen := false
		for i, p := range c.spine {
			on := onScalp(p)
			if seen && !on {
				c.detach = min(c.arc[i], c.detach)
				break
			}
			seen = seen || on
		}
		// A lock behind or beside the face lies on the head down to the eyes, however far its strands stand off the scalp: swinging from higher, it would turn through the skull.
		if c.Kind == KindBack || c.Kind == KindSide {
			for i, p := range c.spine {
				if p[1] < eyeY {
					c.detach = max(c.detach, c.arc[i])
					break
				}
			}
		}
		if !sp.wants(c.Kind) {
			continue
		}
		h.Clumps = append(h.Clumps, c)
	}
	// Chains are shared by neighbours round the head: order the clumps by where they hang.
	slices.SortStableFunc(h.Clumps, func(a, b Clump) int {
		ta, _, _ := scalp.polar(a.Tip)
		tb, _, _ := scalp.polar(b.Tip)
		switch {
		case ta < tb:
			return -1
		case ta > tb:
			return 1
		}
		return 0
	})
	h.Cap = s.cap(scalp, headM)
	h.Report.Tips = len(strands)
	h.Report.Hung = len(h.Clumps)
	h.paint(sp)
	h.rig(sp, scalp, body, headM)
	h.Pin, h.GemTris, h.Report.Pin = buildPin(h, sp, headM)
	h.Report.Clumps = len(h.Clumps)
	h.Report.Kinds = map[string]int{}
	for _, c := range h.Clumps {
		h.Report.Kinds[c.Kind.String()]++
		h.Report.Ahoge = h.Report.Ahoge || c.Kind == KindAhoge
		h.Report.Triangles += len(c.Mesh.Tris)
	}
	h.Report.Triangles += len(h.Cap.Tris) + len(h.Pin.Tris)
	h.Report.Chains = len(h.Chains)
	for _, c := range h.Chains {
		h.Report.Joints += len(c.Joints)
	}
	h.mesh = sp.Mesh
	return h, nil
}

// hairFloor is the lowest height the views show hair at, the lower of the front's and the back's.
func (h *Hair) hairFloor(sp Spec) float64 {
	low := func(v *view) float64 {
		for y := v.h - 1; y >= 0; y-- {
			for x := range v.w {
				if v.hair[y*v.w+x] {
					return float64(y + 1)
				}
			}
		}
		return v.bottom
	}
	fv, bv := h.front, h.back
	s := (fv.bottom - fv.top) / (bv.bottom - bv.top)
	yf := max(low(fv), fv.top+(low(bv)-bv.top)*s)
	_, y := sp.Frame.World(fv.cx, yf)
	return y
}

// triIndex finds the triangles of a list near a point.
type triIndex struct {
	tris []Tri
	grid map[[3]int][]int32
}

func newTriIndex(tris []Tri) *triIndex {
	x := &triIndex{tris: tris, grid: map[[3]int][]int32{}}
	for ti, t := range tris {
		lo, hi := cellOf(t[0]), cellOf(t[0])
		for _, p := range t[1:] {
			c := cellOf(p)
			for a := range 3 {
				lo[a], hi[a] = min(lo[a], c[a]), max(hi[a], c[a])
			}
		}
		for i := lo[0]; i <= hi[0]; i++ {
			for j := lo[1]; j <= hi[1]; j++ {
				for k := lo[2]; k <= hi[2]; k++ {
					x.grid[[3]int{i, j, k}] = append(x.grid[[3]int{i, j, k}], int32(ti))
				}
			}
		}
	}
	return x
}

// alongRay calls fn with each triangle near the segment from o along dir for maxD.
func (x *triIndex) alongRay(o, dir V3, maxD float64, fn func(a, b, c V3)) {
	gridAlongRay(x.grid, o, dir, maxD, func(ti int32) {
		t := x.tris[ti]
		fn(t[0], t[1], t[2])
	})
}

// meshStrand is one strand traced over the surface, from its root by the crown to its tip: at each sample the surface point, its normal and the direction across the strand, the strand's width and thickness there and how far its middle lies across from the point.
type meshStrand struct {
	p, n, side  []V3
	w, t, shift []float64
	root        float64 // the root's distance from the crown over the surface
	order       float64
}

// traceStrands traces a strand from each lock's end, a point farther from the crown than the surface round it, up to the crown and measures it, the farthest first; an end within a strand already traced, as the far face of its lock is, gets none.
func (s *surface) traceStrands(headM float64, scalp *triIndex) []meshStrand {
	order := make([]int, len(s.pos))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int {
		switch {
		case s.dist[a] > s.dist[b]:
			return -1
		case s.dist[a] < s.dist[b]:
			return 1
		}
		return 0
	})
	covered := make([]bool, len(s.pos))
	root := meshRoot * headM
	// A lock ends where the surface reaches farthest from the crown round about.
	tip := make([]bool, len(s.pos))
	for v := range s.pos {
		if s.dist[v] < root+meshTipLen*headM || math.IsInf(s.dist[v], 1) {
			continue
		}
		tip[v] = true
		s.near(s.pos[v], meshTipR*headM, func(w int) {
			if s.dist[w] > s.dist[v] {
				tip[v] = false
			}
		})
	}
	var out []meshStrand
	for _, seed := range order {
		if !tip[seed] {
			continue
		}
		if len(out) >= meshMaxStrands {
			break
		}
		if covered[seed] {
			continue
		}
		path := s.trace(seed, headM)
		if len(path) < 2 || pathLen(path) < 0.2*headM {
			s.near(s.pos[seed], 0.03*headM, func(v int) { covered[v] = true })
			continue
		}
		st, ok := s.measure(path, headM, scalp)
		if !ok {
			s.near(s.pos[seed], 0.03*headM, func(v int) { covered[v] = true })
			continue
		}
		// What the strand covers: the surface within its half-width of its middle, and through its thickness.
		for i := range path {
			k := min(int(float64(i)/float64(len(path)-1)*float64(len(st.p)-1)+0.5), len(st.p)-1)
			r := max(0.6*st.w[k], 0.7*st.t[k], 0.08*headM)
			s.near(add(path[i], scale(st.side[k], st.shift[k])), r, func(v int) { covered[v] = true })
		}
		covered[seed] = true
		out = append(out, st)
	}
	return out
}

func pathLen(ps []V3) float64 {
	l := 0.0
	for i := 1; i < len(ps); i++ {
		l += length(sub(ps[i], ps[i-1]))
	}
	return l
}

// trace is the path from the crown to vertex seed over the surface: its shortest path there, up to where it comes within meshRoot of the crown.
func (s *surface) trace(seed int, headM float64) []V3 {
	root := meshRoot * headM
	path := []V3{s.pos[seed]}
	for v := s.prev[seed]; v >= 0 && s.dist[v] >= root; v = s.prev[v] {
		path = append(path, s.pos[v])
	}
	slices.Reverse(path)
	return path
}

// resample is ps at even spacing step along it, at least n points.
func resample(ps []V3, step float64, minN, maxN int) []V3 {
	L := pathLen(ps)
	n := min(max(int(math.Ceil(L/step)), minN), maxN)
	out := make([]V3, 0, n+1)
	seg, acc := 1, 0.0
	for i := 0; i <= n; i++ {
		target := L * float64(i) / float64(n)
		for seg < len(ps)-1 && acc+length(sub(ps[seg], ps[seg-1])) < target {
			acc += length(sub(ps[seg], ps[seg-1]))
			seg++
		}
		l := length(sub(ps[seg], ps[seg-1]))
		f := 0.0
		if l > 0 {
			f = min(max((target-acc)/l, 0), 1)
		}
		out = append(out, lerp3(ps[seg-1], ps[seg], f))
	}
	return out
}

func smoothSeq(v []float64, iters int) {
	for range iters {
		prev := slices.Clone(v)
		for i := 1; i+1 < len(v); i++ {
			v[i] = 0.25*prev[i-1] + 0.5*prev[i] + 0.25*prev[i+1]
		}
	}
}

// measure smooths path and reads the strand along it: the surface's normal, how wide the hair runs to either side, square to the path, and how thick it is under the point, to the hair's other face or the scalp.
func (s *surface) measure(path []V3, headM float64, scalp *triIndex) (meshStrand, bool) {
	// The path's kinks from tracing over a faceted surface smooth out; its ends stay.
	for range 6 {
		prev := slices.Clone(path)
		for i := 1; i+1 < len(path); i++ {
			path[i] = lerp3(prev[i], scale(add(prev[i-1], prev[i+1]), 0.5), 0.5)
		}
	}
	ps := resample(path, meshRing*headM, 6, 30)
	// A hook the resampling cuts across still turns the strand sharply between two rings; it rounds off.
	for range 3 {
		prev := slices.Clone(ps)
		for i := 1; i+1 < len(ps); i++ {
			ps[i] = lerp3(prev[i], scale(add(prev[i-1], prev[i+1]), 0.5), 0.5)
		}
	}
	st := meshStrand{}
	wMax, wMin, tMax := meshMaxW*headM, meshMinW*headM, meshMaxT*headM
	// The surface under each sample, read from the tip up, each on the side of the surface the one below lay on, so the strand never flips to a thin lock's far face; the normals are then smoothed along it.
	sps := make([]surfPoint, len(ps))
	facing := V3{}
	for i := len(ps) - 1; i >= 0; i-- {
		sp := s.closest(ps[i], 0.02, facing)
		if !sp.ok {
			sp = s.closest(ps[i], 0.02, V3{})
		}
		if !sp.ok {
			return st, false
		}
		sps[i], facing = sp, sp.n
	}
	for range 6 {
		ns := make([]V3, len(sps))
		for i := range sps {
			ns[i] = norm(add(add(sps[max(i-1, 0)].n, scale(sps[i].n, 2)), sps[min(i+1, len(sps)-1)].n))
		}
		for i := range sps {
			sps[i].n = ns[i]
		}
	}
	var prevN V3
	for i := range ps {
		a, b := ps[max(i-1, 0)], ps[min(i+1, len(ps)-1)]
		t := norm(sub(b, a))
		sp := sps[i]
		// The strand's face turns with the surface but never through the half turn a surface normal near its run allows: it is carried down from the sample above and only drawn toward the surface's normal on that side of it.
		nn := norm(sub(sp.n, scale(t, dot(sp.n, t))))
		if i > 0 {
			carried := norm(sub(prevN, scale(t, dot(prevN, t))))
			if dot(nn, carried) > 0.2 {
				nn = norm(add(nn, carried))
			} else {
				nn = carried
			}
		}
		prevN = nn
		side := norm(cross(t, nn))
		step := 0.012 * headM
		var ext [2]float64
		for k, dir := range []float64{-1, 1} {
			for d := step; d <= wMax/2; d += step {
				q := add(sp.p, scale(side, dir*d))
				c := s.closest(q, 0.3*d+0.15*step+0.002, nn)
				if !c.ok {
					break
				}
				ext[k] = d
			}
		}
		w := max(meshWiden*(ext[0]+ext[1]), wMin)
		shift := (ext[1] - ext[0]) / 2
		if ext[0]+ext[1] < wMin {
			shift = 0
		}
		o := sub(sp.p, scale(nn, 0.002))
		back := scale(nn, -1)
		hit := min(rayHit(o, back, tMax, func(fn func(a, b, c V3)) { s.alongRay(o, back, tMax, fn) }), rayHit(o, back, tMax, func(fn func(a, b, c V3)) { scalp.alongRay(o, back, tMax, fn) }))
		th := 0.5 * w
		if !math.IsInf(hit, 1) {
			th = hit + 0.002
		}
		th = min(max(th, 0.5*wMin), tMax, 0.9*w)
		st.p = append(st.p, sp.p)
		st.n = append(st.n, nn)
		st.side = append(st.side, side)
		st.w = append(st.w, w)
		st.t = append(st.t, th)
		st.shift = append(st.shift, shift)
		if i == 0 {
			st.root = sp.dist
		}
	}
	smoothSeq(st.w, 5)
	smoothSeq(st.t, 5)
	smoothSeq(st.shift, 5)
	// However thin the generated lock, the strand stays a rounded lens rather than a blade.
	for i := range st.t {
		st.t[i] = max(st.t[i], meshRound*st.w[i])
	}
	return st, true
}

// sweep builds the strand's clump: a lens through its samples, its lit face on the generated surface and lifted by lift, a share of meshLift, as wide and thick as measured, narrowing to a point at the tip and rising out of the cap from the root.
func (st meshStrand) sweep(headM, lift float64) Clump {
	n := len(st.p)
	arc := make([]float64, n)
	for i := 1; i < n; i++ {
		arc[i] = arc[i-1] + length(sub(st.p[i], st.p[i-1]))
	}
	L := arc[n-1]
	rings := make([]ring, n)
	for i := range n {
		toTip := (L - arc[i]) / max(L, 1e-9)
		w := st.w[i] * (0.15 + 0.85*smoothstep(0, 0.3, toTip))
		t := st.t[i] * (0.3 + 0.7*smoothstep(0, 0.25, toTip))
		// Over the root the strand lies under the cap and rises out of it.
		emerge := smoothstep(0.02*headM, 0.15*headM, arc[i])
		up := lift*meshLift*headM*emerge - (1-emerge)*(0.5*t+meshCapInset*headM)
		c := add(add(st.p[i], scale(st.side[i], st.shift[i])), scale(st.n[i], up-0.5*t))
		rings[i] = ring{p: c, side: st.side[i], out: st.n[i], w: w, bulge: 0.5 * t, inner: 0.42 * t, v0: st.root / vScale}
	}
	c := sweepRibbon(KindSide, rings)
	c.Mesh.Tip = make([]float64, len(c.Mesh.Pos))
	for v, uv := range c.Mesh.UV {
		c.Mesh.Tip[v] = min(max((uv[1]*vScale-st.root)/max(L, 1e-9), 0), 1)
	}
	return c
}

// cap is the hair's body under the strands: the generated hair's smoothed surface, sunk meshCapInset under it and never into the scalp, deeper toward its open edges so they tuck under, in the hair's lit colour.
func (s *surface) cap(scalp *cylMap, headM float64) Mesh {
	n := len(s.pos)
	pos := s.pos
	nrm := make([]V3, n)
	for _, t := range s.tris {
		fn := cross(sub(pos[t[1]], pos[t[0]]), sub(pos[t[2]], pos[t[0]]))
		for _, v := range t {
			nrm[v] = add(nrm[v], fn)
		}
	}
	// How far each vertex lies from the surface's open edges, over it.
	edges := map[[2]int]int{}
	for _, t := range s.tris {
		for k := range 3 {
			a, b := t[k], t[(k+1)%3]
			edges[[2]int{min(a, b), max(a, b)}]++
		}
	}
	fromEdge := make([]float64, n)
	for i := range fromEdge {
		fromEdge[i] = math.Inf(1)
	}
	h := &distHeap{}
	for e, c := range edges {
		if c == 1 {
			for _, v := range e {
				fromEdge[v] = 0
				heap.Push(h, distItem{v, 0})
			}
		}
	}
	for h.Len() > 0 {
		it := heap.Pop(h).(distItem)
		if it.d > fromEdge[it.v] {
			continue
		}
		for _, w := range s.adj[it.v] {
			if d := it.d + length(sub(s.pos[w], s.pos[it.v])); d < fromEdge[w] {
				fromEdge[w] = d
				heap.Push(h, distItem{w, d})
			}
		}
	}
	var m Mesh
	at := make([]int, n)
	for v := range at {
		// Toward its open edges the cap sinks deeper, under the strands' edges, rather than ending in a ragged step.
		inset := meshCapInset*headM + meshCapEdgeSink*headM*(1-smoothstep(0, meshCapTrim*headM, fromEdge[v]))
		p := sub(pos[v], scale(norm(nrm[v]), inset))
		th, y, r := scalp.polar(p)
		if sv, ok := scalp.at(th, y); ok && r < sv+0.002 {
			p = scalp.point(th, y, sv+0.002)
		}
		at[v] = m.vertex(p, [2]float64{0.25, s.dist[v] / vScale})
	}
	for _, t := range s.tris {
		a, b, c := at[t[0]], at[t[1]], at[t[2]]
		if a < 0 || b < 0 || c < 0 {
			continue
		}
		m.Tris = append(m.Tris, [3]int{a, b, c})
	}
	m.smoothNormals(func(v int) V3 {
		p := m.Pos[v]
		return norm(V3{p[0] - scalp.ax, 0, p[2] - scalp.az})
	})
	// The body's outline stays thin under the strands'.
	m.Tip = make([]float64, len(m.Pos))
	for v := range m.Tip {
		m.Tip[v] = 1
	}
	return m
}
