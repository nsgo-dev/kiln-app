package hairgen

import (
	"container/heap"
	"math"
	"slices"
)

// MeshHair is the generated model's hair FromMesh rebuilds: its triangles at rest in world space and the colour at each of their corners.
type MeshHair struct {
	Tris   []Tri
	Colors [][3]RGB
}

// surface is the generated hair cleaned and welded, with what the strands are traced over it by: each vertex's normal, its geodesic distance from the crown and the direction the hair flows there.
type surface struct {
	pos, nrm []V3
	tris     [][3]int
	adj      [][]int
	// dist is each vertex's distance over the surface from the crown, flow the unit direction the hair runs away from it.
	dist []float64
	flow []V3
	// prev is each vertex's neighbour on its shortest path to the crown, -1 at the start of one.
	prev []int
	// triGrid and vertGrid find the triangles and vertices near a point.
	triGrid, vertGrid map[[3]int][]int32
}

// gridCell is the size of the surface's lookup grids' cells.
const gridCell = 0.01

func cellOf(p V3) [3]int {
	return [3]int{int(math.Floor(p[0] / gridCell)), int(math.Floor(p[1] / gridCell)), int(math.Floor(p[2] / gridCell))}
}

// weldMesh joins the corners of tris that share a position to within a tenth of a millimetre, returning the vertices, their mean colours and the triangles over them, the degenerate ones dropped.
func weldMesh(tris []Tri, colors [][3]RGB) ([]V3, []RGB, [][3]int) {
	at := map[[3]int64]int{}
	var pos []V3
	var sum []RGB
	var cnt []float64
	var out [][3]int
	for ti, t := range tris {
		var f [3]int
		for k, p := range t {
			key := [3]int64{int64(math.Round(p[0] * 1e4)), int64(math.Round(p[1] * 1e4)), int64(math.Round(p[2] * 1e4))}
			v, ok := at[key]
			if !ok {
				v = len(pos)
				at[key] = v
				pos = append(pos, p)
				sum = append(sum, RGB{})
				cnt = append(cnt, 0)
			}
			if ti < len(colors) {
				c := colors[ti][k]
				sum[v] = RGB{sum[v][0] + c[0], sum[v][1] + c[1], sum[v][2] + c[2]}
				cnt[v]++
			}
			f[k] = v
		}
		if f[0] == f[1] || f[1] == f[2] || f[0] == f[2] {
			continue
		}
		out = append(out, f)
	}
	cols := make([]RGB, len(pos))
	for v := range cols {
		if cnt[v] > 0 {
			cols[v] = RGB{sum[v][0] / cnt[v], sum[v][1] / cnt[v], sum[v][2] / cnt[v]}
		}
	}
	return pos, cols, out
}

func triArea(a, b, c V3) float64 { return 0.5 * length(cross(sub(b, a), sub(c, a))) }

// cleanHair drops what of the generated hair is not hair: what lies under floor or down the throat in front of axis, under the chin, triangles of the skin's warm colour the texture spilt onto it, the hairpin's saturated blue, which Build's pin stands in for, and the islands and shards left small apart from the rest. It returns the triangles kept.
func cleanHair(pos []V3, cols []RGB, tris [][3]int, chin, floor float64, axis V3) [][3]int {
	triCol := func(t [3]int) RGB {
		a, b, c := cols[t[0]], cols[t[1]], cols[t[2]]
		return RGB{(a[0] + b[0] + c[0]) / 3, (a[1] + b[1] + c[1]) / 3, (a[2] + b[2] + c[2]) / 3}
	}
	var sats []float64
	for _, t := range tris {
		_, s, _ := hsv(triCol(t))
		sats = append(sats, s)
	}
	medS := 0.0
	if len(sats) > 0 {
		s := slices.Clone(sats)
		slices.Sort(s)
		medS = s[len(s)/2]
	}
	var kept [][3]int
	for _, t := range tris {
		// Under the lowest hair the views show is the model's clothing the hair's colour took.
		c3 := scale(add(add(pos[t[0]], pos[t[1]]), pos[t[2]]), 1.0/3)
		if c3[1] < floor {
			continue
		}
		// Under the chin no hair hangs down the middle of the throat in front: what does is the collar's or a shard.
		if r := norm(V3{c3[0] - axis[0], 0, c3[2] - axis[2]}); c3[1] < chin && r[2] > 0.8 {
			continue
		}
		c := triCol(t)
		hh, s, v := hsv(c)
		// Skin: warmer than the cool hair, red over blue.
		if c[0]-c[2] > 0.04 && c[0] > 0.45 {
			continue
		}
		// The pin: a deep, saturated blue well past the hair's own.
		if s > max(0.45, medS+0.25) && v > 0.45 && hh > 190 && hh < 240 {
			continue
		}
		kept = append(kept, t)
	}
	// Islands: the pieces joined by shared vertices, the small ones dropped.
	parent := make([]int, len(pos))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	for _, t := range kept {
		a, b, c := find(t[0]), find(t[1]), find(t[2])
		parent[b] = a
		parent[find(c)] = a
	}
	area, top := map[int]float64{}, map[int]float64{}
	total := 0.0
	for _, t := range kept {
		a := triArea(pos[t[0]], pos[t[1]], pos[t[2]])
		r := find(t[0])
		area[r] += a
		total += a
		top[r] = max(top[r], pos[t[0]][1], pos[t[1]][1], pos[t[2]][1])
	}
	minArea := max(0.0004, 0.01*total)
	out := kept[:0]
	for _, t := range kept {
		// Pieces wholly under the chin are not hung from the head: the model's clothing the hair's colour took.
		if r := find(t[0]); area[r] >= minArea && top[r] > chin {
			out = append(out, t)
		}
	}
	return out
}

// newSurface welds and cleans the generated hair and reads its flow: the geodesic distance from the crown, a point at the top of the head, and the direction the locks run, along the surface's grooves where it has them and away from the crown where it is smooth.
func newSurface(mh *MeshHair, crown V3, chin, floor float64) *surface {
	pos, cols, tris := weldMesh(mh.Tris, mh.Colors)
	tris = cleanHair(pos, cols, tris, chin, floor, crown)
	// Only the vertices the kept triangles use remain.
	remap := make([]int, len(pos))
	for i := range remap {
		remap[i] = -1
	}
	s := &surface{}
	for _, t := range tris {
		var f [3]int
		for k, v := range t {
			if remap[v] < 0 {
				remap[v] = len(s.pos)
				s.pos = append(s.pos, pos[v])
			}
			f[k] = remap[v]
		}
		s.tris = append(s.tris, f)
	}
	n := len(s.pos)
	s.adj = make([][]int, n)
	for _, t := range s.tris {
		for k, v := range t {
			for _, w := range []int{t[(k+1)%3], t[(k+2)%3]} {
				if !slices.Contains(s.adj[v], w) {
					s.adj[v] = append(s.adj[v], w)
				}
			}
		}
	}
	// Taubin smoothing rounds off the generated surface's facets and shards without shrinking it.
	for it := range 20 {
		f := 0.5
		if it%2 == 1 {
			f = -0.53
		}
		next := slices.Clone(s.pos)
		for v := range n {
			if len(s.adj[v]) == 0 {
				continue
			}
			var c V3
			for _, w := range s.adj[v] {
				c = add(c, s.pos[w])
			}
			c = scale(c, 1/float64(len(s.adj[v])))
			next[v] = add(s.pos[v], scale(sub(c, s.pos[v]), f))
		}
		s.pos = next
	}
	s.nrm = make([]V3, n)
	for _, t := range s.tris {
		fn := cross(sub(s.pos[t[1]], s.pos[t[0]]), sub(s.pos[t[2]], s.pos[t[0]]))
		for _, v := range t {
			s.nrm[v] = add(s.nrm[v], fn)
		}
	}
	for v := range s.nrm {
		s.nrm[v] = norm(s.nrm[v])
	}
	s.triGrid, s.vertGrid = map[[3]int][]int32{}, map[[3]int][]int32{}
	for ti, t := range s.tris {
		lo, hi := cellOf(s.pos[t[0]]), cellOf(s.pos[t[0]])
		for _, v := range t[1:] {
			c := cellOf(s.pos[v])
			for a := range 3 {
				lo[a], hi[a] = min(lo[a], c[a]), max(hi[a], c[a])
			}
		}
		for i := lo[0]; i <= hi[0]; i++ {
			for j := lo[1]; j <= hi[1]; j++ {
				for k := lo[2]; k <= hi[2]; k++ {
					s.triGrid[[3]int{i, j, k}] = append(s.triGrid[[3]int{i, j, k}], int32(ti))
				}
			}
		}
	}
	for v, p := range s.pos {
		c := cellOf(p)
		s.vertGrid[c] = append(s.vertGrid[c], int32(v))
	}
	s.geodesic(crown)
	s.readFlow()
	return s
}

// near calls fn with each vertex within r of p.
func (s *surface) near(p V3, r float64, fn func(v int)) {
	lo, hi := cellOf(sub(p, V3{r, r, r})), cellOf(add(p, V3{r, r, r}))
	for i := lo[0]; i <= hi[0]; i++ {
		for j := lo[1]; j <= hi[1]; j++ {
			for k := lo[2]; k <= hi[2]; k++ {
				for _, v := range s.vertGrid[[3]int{i, j, k}] {
					if length(sub(s.pos[v], p)) <= r {
						fn(int(v))
					}
				}
			}
		}
	}
}

type distItem struct {
	v int
	d float64
}
type distHeap []distItem

func (h distHeap) Len() int           { return len(h) }
func (h distHeap) Less(i, j int) bool { return h[i].d < h[j].d }
func (h distHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *distHeap) Push(x any)        { *h = append(*h, x.(distItem)) }
func (h *distHeap) Pop() any {
	old := *h
	it := old[len(old)-1]
	*h = old[:len(old)-1]
	return it
}

// geodesic sets dist: from the crown over the surface, each piece of it apart from the rest starting at its vertex nearest the crown, as far from it as that vertex lies.
func (s *surface) geodesic(crown V3) {
	n := len(s.pos)
	s.dist = make([]float64, n)
	for i := range s.dist {
		s.dist[i] = math.Inf(1)
	}
	done := make([]bool, n)
	s.prev = make([]int, n)
	for i := range s.prev {
		s.prev[i] = -1
	}
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int {
		da, db := length(sub(s.pos[a], crown)), length(sub(s.pos[b], crown))
		switch {
		case da < db:
			return -1
		case da > db:
			return 1
		}
		return 0
	})
	h := &distHeap{}
	for _, seed := range order {
		if done[seed] {
			continue
		}
		// The crown's own patch: every vertex within a little of the nearest starts at its straight distance.
		d0 := length(sub(s.pos[seed], crown))
		s.dist[seed] = d0
		heap.Push(h, distItem{seed, d0})
		for h.Len() > 0 {
			it := heap.Pop(h).(distItem)
			if done[it.v] || it.d > s.dist[it.v] {
				continue
			}
			done[it.v] = true
			for _, w := range s.adj[it.v] {
				if d := it.d + length(sub(s.pos[w], s.pos[it.v])); d < s.dist[w] {
					s.dist[w] = d
					s.prev[w] = it.v
					heap.Push(h, distItem{w, d})
				}
			}
		}
	}
}

// flowRadius is how far round a vertex the surface's grooves are read.
const flowRadius = 0.012

// readFlow sets flow: at each vertex the direction down the locks, along the surface's grooves, which run where its normal turns least, wherever the grooves are plain, and down the distance from the crown where the surface is smooth; then smoothed over the neighbours.
func (s *surface) readFlow() {
	n := len(s.pos)
	grad := make([]V3, n)
	for v := range n {
		var g V3
		for _, w := range s.adj[v] {
			e := sub(s.pos[w], s.pos[v])
			l2 := dot(e, e)
			if l2 < 1e-14 {
				continue
			}
			g = add(g, scale(e, (s.dist[w]-s.dist[v])/l2))
		}
		g = sub(g, scale(s.nrm[v], dot(g, s.nrm[v])))
		if length(g) < 1e-9 {
			g = sub(V3{0, -1, 0}, scale(s.nrm[v], -s.nrm[v][1]))
		}
		grad[v] = norm(g)
	}
	s.flow = make([]V3, n)
	for v := range n {
		nv := s.nrm[v]
		// The normals' spread round v: the direction they turn most is across the grooves.
		var mean V3
		var ns []V3
		s.near(s.pos[v], flowRadius, func(w int) {
			if dot(s.nrm[w], nv) > 0.2 {
				ns = append(ns, s.nrm[w])
				mean = add(mean, s.nrm[w])
			}
		})
		dir := grad[v]
		if len(ns) >= 6 {
			mean = scale(mean, 1/float64(len(ns)))
			var c [3][3]float64
			for _, m := range ns {
				d := sub(m, mean)
				for a := range 3 {
					for b := range 3 {
						c[a][b] += d[a] * d[b]
					}
				}
			}
			// The covariance's spread within the tangent plane, as a 2x2 in a tangent basis.
			t1 := norm(cross(nv, V3{0, 0, 1}))
			if length(cross(nv, V3{0, 0, 1})) < 0.3 {
				t1 = norm(cross(nv, V3{1, 0, 0}))
			}
			t2 := cross(nv, t1)
			q := func(a, b V3) float64 {
				sum := 0.0
				for i := range 3 {
					for j := range 3 {
						sum += a[i] * c[i][j] * b[j]
					}
				}
				return sum
			}
			a, b, d := q(t1, t1), q(t1, t2), q(t2, t2)
			tr, det := a+d, a*d-b*b
			disc := math.Sqrt(max(tr*tr/4-det, 0))
			l1, l2 := tr/2+disc, tr/2-disc
			aniso := (l1 - l2) / max(l1+l2, 1e-12)
			// The eigenvector of the larger spread, across the grooves; the grooves run square to it.
			ang := 0.5 * math.Atan2(2*b, a-d)
			across := add(scale(t1, math.Cos(ang)), scale(t2, math.Sin(ang)))
			along := norm(cross(nv, across))
			if dot(along, grad[v]) < 0 {
				along = scale(along, -1)
			}
			// Grooves plain enough lead; they never turn the hair back toward the crown.
			w := smoothstep(0.25, 0.7, aniso) * smoothstep(0, 0.3, dot(along, grad[v]))
			dir = norm(add(scale(along, w), scale(grad[v], 1-w)))
		}
		s.flow[v] = dir
	}
	for range 4 {
		next := make([]V3, n)
		for v := range n {
			sum := s.flow[v]
			for _, w := range s.adj[v] {
				sum = add(sum, s.flow[w])
			}
			sum = sub(sum, scale(s.nrm[v], dot(sum, s.nrm[v])))
			if length(sum) < 1e-9 {
				next[v] = s.flow[v]
				continue
			}
			next[v] = norm(sum)
		}
		s.flow = next
	}
}

// closestOnTri is the point of triangle a, b, c nearest p and its barycentric weights.
func closestOnTri(p, a, b, c V3) (V3, [3]float64) {
	ab, ac, ap := sub(b, a), sub(c, a), sub(p, a)
	d1, d2 := dot(ab, ap), dot(ac, ap)
	if d1 <= 0 && d2 <= 0 {
		return a, [3]float64{1, 0, 0}
	}
	bp := sub(p, b)
	d3, d4 := dot(ab, bp), dot(ac, bp)
	if d3 >= 0 && d4 <= d3 {
		return b, [3]float64{0, 1, 0}
	}
	vc := d1*d4 - d3*d2
	if vc <= 0 && d1 >= 0 && d3 <= 0 {
		v := d1 / (d1 - d3)
		return add(a, scale(ab, v)), [3]float64{1 - v, v, 0}
	}
	cp := sub(p, c)
	d5, d6 := dot(ab, cp), dot(ac, cp)
	if d6 >= 0 && d5 <= d6 {
		return c, [3]float64{0, 0, 1}
	}
	vb := d5*d2 - d1*d6
	if vb <= 0 && d2 >= 0 && d6 <= 0 {
		w := d2 / (d2 - d6)
		return add(a, scale(ac, w)), [3]float64{1 - w, 0, w}
	}
	va := d3*d6 - d5*d4
	if va <= 0 && d4-d3 >= 0 && d5-d6 >= 0 {
		w := (d4 - d3) / ((d4 - d3) + (d5 - d6))
		return add(b, scale(sub(c, b), w)), [3]float64{0, 1 - w, w}
	}
	den := 1 / (va + vb + vc)
	v, w := vb*den, vc*den
	return add(a, add(scale(ab, v), scale(ac, w))), [3]float64{1 - v - w, v, w}
}

// surfPoint is a point on the surface with what is read there.
type surfPoint struct {
	p, n, flow V3
	dist       float64
	gap        float64 // how far the point asked for lies from it
	ok         bool
}

// closest is the surface's point nearest p within r, and the normal, flow and distance from the crown there; facing, when not zero, passes over triangles whose normal turns more than a right angle from it.
func (s *surface) closest(p V3, r float64, facing V3) surfPoint {
	best := surfPoint{gap: math.Inf(1)}
	lo, hi := cellOf(sub(p, V3{r, r, r})), cellOf(add(p, V3{r, r, r}))
	seen := map[int32]bool{}
	for i := lo[0]; i <= hi[0]; i++ {
		for j := lo[1]; j <= hi[1]; j++ {
			for k := lo[2]; k <= hi[2]; k++ {
				for _, ti := range s.triGrid[[3]int{i, j, k}] {
					if seen[ti] {
						continue
					}
					seen[ti] = true
					t := s.tris[ti]
					q, bw := closestOnTri(p, s.pos[t[0]], s.pos[t[1]], s.pos[t[2]])
					d := length(sub(q, p))
					if d >= best.gap || d > r {
						continue
					}
					var nn, fl V3
					dist := 0.0
					for a, v := range t {
						nn = add(nn, scale(s.nrm[v], bw[a]))
						fl = add(fl, scale(s.flow[v], bw[a]))
						dist += bw[a] * s.dist[v]
					}
					nn = norm(nn)
					if facing != (V3{}) && dot(nn, facing) < 0 {
						continue
					}
					best = surfPoint{p: q, n: nn, flow: norm(fl), dist: dist, gap: d, ok: true}
				}
			}
		}
	}
	return best
}

// rayHit is how far from o along unit dir the ray first meets one of tris, within maxD, or +Inf.
func rayHit(o, dir V3, maxD float64, tris func(fn func(a, b, c V3))) float64 {
	best := math.Inf(1)
	tris(func(a, b, c V3) {
		e1, e2 := sub(b, a), sub(c, a)
		pv := cross(dir, e2)
		det := dot(e1, pv)
		if math.Abs(det) < 1e-12 {
			return
		}
		inv := 1 / det
		tv := sub(o, a)
		u := dot(tv, pv) * inv
		if u < 0 || u > 1 {
			return
		}
		qv := cross(tv, e1)
		v := dot(dir, qv) * inv
		if v < 0 || u+v > 1 {
			return
		}
		if t := dot(e2, qv) * inv; t > 1e-5 && t < best && t <= maxD {
			best = t
		}
	})
	return best
}

// alongRay calls fn with each of the surface's triangles near the segment from o along dir for maxD.
func (s *surface) alongRay(o, dir V3, maxD float64, fn func(a, b, c V3)) {
	seen := map[int32]bool{}
	for t := 0.0; t <= maxD+gridCell; t += gridCell / 2 {
		c := cellOf(add(o, scale(dir, min(t, maxD))))
		for i := c[0] - 1; i <= c[0]+1; i++ {
			for j := c[1] - 1; j <= c[1]+1; j++ {
				for k := c[2] - 1; k <= c[2]+1; k++ {
					for _, ti := range s.triGrid[[3]int{i, j, k}] {
						if !seen[ti] {
							seen[ti] = true
							tr := s.tris[ti]
							fn(s.pos[tr[0]], s.pos[tr[1]], s.pos[tr[2]])
						}
					}
				}
			}
		}
	}
}
