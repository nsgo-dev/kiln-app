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

// surface is the generated hair cleaned, welded and smoothed, with what the strands are traced over it by: each vertex's normal and its shortest path over it to the crown.
type surface struct {
	pos, nrm []V3
	tris     [][3]int
	adj      [][]int
	// dist is each vertex's distance over the surface from the crown.
	dist []float64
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

// repairHair mends what cleaning leaves of the generated hair: the teeth along its open edges, triangles hanging by one edge or less, are cut back, and holes no longer around than maxHole, where a skin-coloured or degenerate triangle was, are closed with a fan.
func repairHair(pos []V3, tris [][3]int, maxHole float64) ([]V3, [][3]int) {
	type edge = [2]int
	key := func(a, b int) edge { return edge{min(a, b), max(a, b)} }
	tris = slices.DeleteFunc(slices.Clone(tris), func(t [3]int) bool {
		return t[0] == t[1] || t[1] == t[2] || t[0] == t[2] || triArea(pos[t[0]], pos[t[1]], pos[t[2]]) < 1e-10
	})
	count := func() map[edge]int {
		m := map[edge]int{}
		for _, t := range tris {
			for k := range 3 {
				m[key(t[k], t[(k+1)%3])]++
			}
		}
		return m
	}
	for range 3 {
		edges := count()
		n := len(tris)
		tris = slices.DeleteFunc(tris, func(t [3]int) bool {
			open := 0
			for k := range 3 {
				if edges[key(t[k], t[(k+1)%3])] == 1 {
					open++
				}
			}
			return open >= 2
		})
		if len(tris) == n {
			break
		}
	}
	// The holes: loops of open edges, walked in the triangles' winding.
	edges := count()
	next := map[int][]int{}
	for _, t := range tris {
		for k := range 3 {
			a, b := t[k], t[(k+1)%3]
			if edges[key(a, b)] == 1 {
				next[a] = append(next[a], b)
			}
		}
	}
	starts := make([]int, 0, len(next))
	for v := range next {
		starts = append(starts, v)
		slices.Sort(next[v])
	}
	slices.Sort(starts)
	used := map[edge]bool{}
	for _, v0 := range starts {
		for _, w0 := range next[v0] {
			if used[edge{v0, w0}] {
				continue
			}
			loop := []int{v0}
			per := 0.0
			a, b := v0, w0
			closed := false
			for range 64 {
				used[edge{a, b}] = true
				per += length(sub(pos[b], pos[a]))
				if b == v0 {
					closed = true
					break
				}
				loop = append(loop, b)
				nb := -1
				for _, c := range next[b] {
					if !used[edge{b, c}] {
						nb = c
						break
					}
				}
				if nb < 0 {
					break
				}
				a, b = b, nb
			}
			if !closed || len(loop) < 3 || per > maxHole {
				continue
			}
			var c V3
			for _, v := range loop {
				c = add(c, pos[v])
			}
			ci := len(pos)
			pos = append(pos, scale(c, 1/float64(len(loop))))
			for i, v := range loop {
				tris = append(tris, [3]int{loop[(i+1)%len(loop)], v, ci})
			}
		}
	}
	return pos, tris
}

// newSurface welds, cleans and smooths the generated hair and finds each point's shortest path over it to the crown, a point at the top of the head.
func newSurface(mh *MeshHair, crown V3, chin, floor float64) *surface {
	pos, cols, tris := weldMesh(mh.Tris, mh.Colors)
	tris = cleanHair(pos, cols, tris, chin, floor, crown)
	pos, tris = repairHair(pos, tris, meshMaxHole*(crown[1]-chin))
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
	// The open edges, ragged along the generated triangles, are smoothed along themselves into clean curves.
	edges := map[[2]int]int{}
	for _, t := range s.tris {
		for k := range 3 {
			a, b := t[k], t[(k+1)%3]
			edges[[2]int{min(a, b), max(a, b)}]++
		}
	}
	rim := make([][]int, n)
	for e, c := range edges {
		if c == 1 {
			rim[e[0]] = append(rim[e[0]], e[1])
			rim[e[1]] = append(rim[e[1]], e[0])
		}
	}
	for v := range rim {
		slices.Sort(rim[v])
	}
	// The vertices next to the edge follow it, so the triangles along it do not fold over as it straightens.
	nearRim := make([]bool, n)
	for v := range n {
		if len(rim[v]) > 0 {
			continue
		}
		for _, w := range s.adj[v] {
			nearRim[v] = nearRim[v] || len(rim[w]) > 0
		}
	}
	for range 30 {
		next := slices.Clone(s.pos)
		for v := range n {
			switch {
			case len(rim[v]) == 2:
				next[v] = scale(add(add(scale(s.pos[v], 2), s.pos[rim[v][0]]), s.pos[rim[v][1]]), 0.25)
			case nearRim[v]:
				var c V3
				for _, w := range s.adj[v] {
					c = add(c, s.pos[w])
				}
				next[v] = lerp3(s.pos[v], scale(c, 1/float64(len(s.adj[v]))), 0.5)
			}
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
	p, n V3
	dist float64
	gap  float64 // how far the point asked for lies from it
	ok   bool
}

// closest is the surface's point nearest p within r, and the normal and distance from the crown there; facing, when not zero, passes over triangles whose normal turns more than a right angle from it.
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
					var nn V3
					dist := 0.0
					for a, v := range t {
						nn = add(nn, scale(s.nrm[v], bw[a]))
						dist += bw[a] * s.dist[v]
					}
					nn = norm(nn)
					if facing != (V3{}) && dot(nn, facing) < 0 {
						continue
					}
					best = surfPoint{p: q, n: nn, dist: dist, gap: d, ok: true}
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
	gridAlongRay(s.triGrid, o, dir, maxD, func(ti int32) {
		t := s.tris[ti]
		fn(s.pos[t[0]], s.pos[t[1]], s.pos[t[2]])
	})
}

// gridAlongRay calls fn once with each triangle grid holds in the cells near the segment from o along dir for maxD.
func gridAlongRay(grid map[[3]int][]int32, o, dir V3, maxD float64, fn func(ti int32)) {
	seen := map[int32]bool{}
	for t := 0.0; t <= maxD+gridCell; t += gridCell / 2 {
		c := cellOf(add(o, scale(dir, min(t, maxD))))
		for i := c[0] - 1; i <= c[0]+1; i++ {
			for j := c[1] - 1; j <= c[1]+1; j++ {
				for k := c[2] - 1; k <= c[2]+1; k++ {
					for _, ti := range grid[[3]int{i, j, k}] {
						if !seen[ti] {
							seen[ti] = true
							fn(ti)
						}
					}
				}
			}
		}
	}
}
