package cad

import (
	"fmt"
	"slices"
)

// SelfIntersections counts the pairs of m's triangles that pass through each other and returns a point on the first such crossing. A closed mesh can be watertight and manifold yet cross itself, as a shell's inner wall does when it is offset past a rounded corner, and then it bounds no solid. Triangles sharing a vertex (welded by position) meet by construction and are never counted, nor are triangles that only touch. It runs at the normalized size of normScale, so its tolerances follow the mesh's size.
func (m *PolyMesh) SelfIntersections() (int, Vec3) {
	count, hits := m.crossings(nil, true, 1)
	if count == 0 {
		return 0, Vec3{}
	}
	return count, hits[0].Point
}

// FaceCrossing identifies two source faces, even when earlier triangles have collapsed.
type FaceCrossing struct {
	Faces [2]int
	Point Vec3
}

// IndexedCrossings preserves mesh connectivity for deforming grids. Coincident particles on opposite folds need not be neighbors.
func (m *PolyMesh) IndexedCrossings() (int, []FaceCrossing) {
	return m.crossings(nil, false, 16)
}

// CrossingsWith reports strict crossings between separate grids. Each face index belongs to its own mesh, in argument order.
func (m *PolyMesh) CrossingsWith(other *PolyMesh) (int, []FaceCrossing) {
	return m.crossings(other, false, 16)
}

func (m *PolyMesh) crossingTriangles(s float64, weld bool) ([]BVHTri, [][3]int) {
	verts := m.Verts
	if s != 1 {
		verts = make([]Vec3, len(m.Verts))
		for i, p := range m.Verts {
			verts[i] = p.Scale(s)
		}
	}
	var canon []int
	if weld {
		canon = m.weldedVerts()
	}
	var tris []BVHTri
	var ids [][3]int
	for face, f := range m.Faces {
		for _, t := range m.triangulateFace(f.Verts) {
			p0, p1, p2 := verts[t[0]], verts[t[1]], verts[t[2]]
			n := p1.Sub(p0).Cross(p2.Sub(p0))
			if n.LenSq() < 1e-18 {
				continue
			}
			bb := EmptyBBox()
			bb.Expand(p0)
			bb.Expand(p1)
			bb.Expand(p2)
			tris = append(tris, BVHTri{V: [3]Vec3{p0, p1, p2}, Normal: n.Norm(), Bounds: bb, Index: face})
			if weld {
				t = [3]int{canon[t[0]], canon[t[1]], canon[t[2]]}
			}
			ids = append(ids, t)
		}
	}
	return tris, ids
}

func (m *PolyMesh) crossings(other *PolyMesh, weld bool, limit int) (int, []FaceCrossing) {
	if len(m.Faces) == 0 {
		return 0, nil
	}
	bounds := m.Bounds()
	if other != nil {
		b := other.Bounds()
		if len(other.Faces) == 0 || !boxesOverlap(bounds, b, 0) {
			return 0, nil
		}
		bounds.ExpandBox(b)
	}
	s := normScale(bounds)
	tris, ids := m.crossingTriangles(s, weld)
	right := tris
	if other != nil {
		right, _ = other.crossingTriangles(s, false)
	}
	count := 0
	var first [][2]int
	visit := func(i, j int) {
		if other == nil && i > j {
			i, j = j, i
		}
		if other == nil && slices.ContainsFunc(ids[i][:], func(v int) bool { return slices.Contains(ids[j][:], v) }) {
			return
		}
		a, b := &tris[i], &right[j]
		if !trisStrictlyCross(a.V, a.Normal, b.V, b.Normal) {
			return
		}
		count++
		// Keep a bounded, lexicographically ordered sample independent of BVH traversal order.
		k := len(first)
		for k > 0 && (i < first[k-1][0] || i == first[k-1][0] && j < first[k-1][1]) {
			k--
		}
		if k < limit {
			if len(first) < limit {
				first = append(first, [2]int{})
			}
			copy(first[k+1:], first[k:])
			first[k] = [2]int{i, j}
		}
	}
	bvh := NewTriBVH(right)
	if other == nil {
		bvh.selfOverlaps(1e-7, visit)
	} else {
		// Stream one query at a time so coincident sheets do not allocate a quadratic pair list.
		var candidates []int
		for i, t := range tris {
			candidates = bvh.QueryBox(t.Bounds, 1e-7, candidates[:0])
			for _, j := range candidates {
				visit(i, j)
			}
		}
	}
	var hits []FaceCrossing
	for _, pair := range first {
		a, b := &tris[pair[0]], &right[pair[1]]
		seg, _ := intersectTriangles3D(a.V, a.Normal, b.V, b.Normal)
		hits = append(hits, FaceCrossing{Faces: [2]int{a.Index, b.Index}, Point: seg[0][0].Add(seg[0][1]).Scale(.5 / s)})
	}
	return count, hits
}

// selfOverlaps calls fn once for every unordered pair of distinct triangles whose bounds overlap within eps, visiting each pair of nodes once rather than in both orders as OverlapPairs(b) would.
func (b *TriBVH) selfOverlaps(eps float64, fn func(i, j int)) {
	if len(b.nodes) == 0 {
		return
	}
	type nodePair struct{ a, b int }
	stack := []nodePair{{0, 0}}
	for len(stack) > 0 {
		np := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		na, nb := &b.nodes[np.a], &b.nodes[np.b]
		if np.a == np.b {
			if na.left < 0 {
				for x := na.start; x < na.start+na.count; x++ {
					for y := x + 1; y < na.start+na.count; y++ {
						ti, tj := b.order[x], b.order[y]
						if boxesOverlap(b.tris[ti].Bounds, b.tris[tj].Bounds, eps) {
							fn(ti, tj)
						}
					}
				}
				continue
			}
			stack = append(stack, nodePair{na.left, na.left}, nodePair{na.right, na.right}, nodePair{na.left, na.right})
			continue
		}
		if !boxesOverlap(na.bounds, nb.bounds, eps) {
			continue
		}
		switch {
		case na.left < 0 && nb.left < 0:
			for x := na.start; x < na.start+na.count; x++ {
				ti := b.order[x]
				for y := nb.start; y < nb.start+nb.count; y++ {
					if tj := b.order[y]; boxesOverlap(b.tris[ti].Bounds, b.tris[tj].Bounds, eps) {
						fn(ti, tj)
					}
				}
			}
		case na.left < 0:
			stack = append(stack, nodePair{np.a, nb.left}, nodePair{np.a, nb.right})
		case nb.left < 0:
			stack = append(stack, nodePair{na.left, np.b}, nodePair{na.right, np.b})
		default:
			stack = append(stack, nodePair{na.left, nb.left}, nodePair{na.left, nb.right}, nodePair{na.right, nb.left}, nodePair{na.right, nb.right})
		}
	}
}

// resolveSelfCrossings returns the closed surface of the region where m's generalized winding number is at least one, at the normalized size of normScale. A mesh offset past a corner narrower than the offset crosses itself in a loop turned inside out: inside that loop the winding number is zero or two, so the loop drops away and the faces on either side meet in the sharp corner a true offset has. m is returned unchanged when it does not cross itself.
func resolveSelfCrossings(m *PolyMesh) (*PolyMesh, error) {
	if n, _ := m.SelfIntersections(); n == 0 {
		return m, nil
	}
	s := normScale(m.Bounds())
	work := m.Clone()
	work.Transform(Mat4Scale(Vec3{s, s, s}))
	welder := newPointWelder(csgWeldEps)
	tris, btris := meshToCSGTris(work, 0, welder)
	bvh := NewTriBVH(btris)

	// Cut every pair of triangles that pass through each other along their crossing. Neighbours across an edge meet only along it, unless one is folded flat over the other.
	segs := make(map[int][]csgSeg)
	var cutPts []int
	seenPt := make(map[int]bool)
	record := func(ti int, sg [][2]Vec3) {
		for _, q := range sg {
			v0, v1 := welder.Add(q[0]), welder.Add(q[1])
			if v0 == v1 {
				continue
			}
			segs[ti] = append(segs[ti], csgSeg{v0, v1})
			for _, v := range [2]int{v0, v1} {
				if !seenPt[v] {
					seenPt[v] = true
					cutPts = append(cutPts, v)
				}
			}
		}
	}
	var pairs [][2]int
	bvh.selfOverlaps(csgCoplEps, func(i, j int) {
		if i > j {
			i, j = j, i
		}
		pairs = append(pairs, [2]int{i, j})
	})
	slices.SortFunc(pairs, func(a, b [2]int) int {
		if a[0] != b[0] {
			return a[0] - b[0]
		}
		return a[1] - b[1]
	})
	for _, pr := range pairs {
		a, b := &tris[pr[0]], &tris[pr[1]]
		shared := 0
		for _, v := range a.V {
			if slices.Contains(b.V[:], v) {
				shared++
			}
		}
		if shared >= 2 && a.Normal.Dot(b.Normal) > -1+1e-9 {
			continue
		}
		pa := [3]Vec3{welder.pts[a.V[0]], welder.pts[a.V[1]], welder.pts[a.V[2]]}
		pb := [3]Vec3{welder.pts[b.V[0]], welder.pts[b.V[1]], welder.pts[b.V[2]]}
		sa, sb := intersectTriangles3D(pa, a.Normal, pb, b.Normal)
		record(pr[0], sa)
		record(pr[1], sb)
	}
	edgePts := make(map[int][]int)
	var cands []int
	for _, vi := range cutPts {
		p := welder.pts[vi]
		cands = bvh.QueryPoint(p, csgWeldEps*2, cands[:0])
		for _, ti := range cands {
			t := &tris[ti]
			if pointStrictlyOnTriEdge(p, welder.pts[t.V[0]], welder.pts[t.V[1]], welder.pts[t.V[2]], csgWeldEps*2) {
				edgePts[ti] = append(edgePts[ti], vi)
			}
		}
	}
	seam := make(map[EdgeKey]bool)
	split := dropCoincident(healTJunctions(splitCSGTriangles(tris, segs, edgePts, welder, seam), welder, seam))

	// Triangles joined by an edge off the crossings bound the same regions, so one triangle decides each patch: its largest, kept when the winding number just behind it is at least one and just in front of it less than one. Sheets lying on one another in a plane add their windings there, so two wound opposite ways cancel.
	parent := make([]int, len(split))
	for i := range parent {
		parent[i] = i
	}
	find := func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	owner := make(map[EdgeKey]int, len(split)*3/2)
	for i, t := range split {
		for e := range 3 {
			k := MakeEdgeKey(t.V[e], t.V[(e+1)%3])
			if seam[k] {
				continue
			}
			if j, ok := owner[k]; ok {
				if ri, rj := find(i), find(j); ri != rj {
					parent[max(ri, rj)] = min(ri, rj)
				}
			} else {
				owner[k] = i
			}
		}
	}
	area := func(t csgTri) float64 {
		p0, p1, p2 := welder.pts[t.V[0]], welder.pts[t.V[1]], welder.pts[t.V[2]]
		return p1.Sub(p0).Cross(p2.Sub(p0)).LenSq()
	}
	rep := make(map[int]int)
	for i, t := range split {
		r := find(i)
		if j, ok := rep[r]; !ok || area(t) > area(split[j]) {
			rep[r] = i
		}
	}
	const side = 1e-6
	keepPatch := make(map[int]bool, len(rep))
	for r, i := range rep {
		t := split[i]
		c := welder.pts[t.V[0]].Add(welder.pts[t.V[1]]).Add(welder.pts[t.V[2]]).Scale(1.0 / 3.0)
		behind := bvh.WindingNumber(c.Sub(t.Normal.Scale(side)))
		ahead := bvh.WindingNumber(c.Add(t.Normal.Scale(side)))
		keepPatch[r] = behind > 0.5 && ahead < 0.5
	}

	out := NewPolyMesh()
	ids := make(map[int]int)
	vert := func(vi int) int {
		if id, ok := ids[vi]; ok {
			return id
		}
		id := out.AddVert(welder.pts[vi])
		ids[vi] = id
		return id
	}
	for i, t := range split {
		if !keepPatch[find(i)] {
			continue
		}
		v0, v1, v2 := vert(t.V[0]), vert(t.V[1]), vert(t.V[2])
		if v0 == v1 || v1 == v2 || v2 == v0 {
			continue
		}
		fi := out.AddFace([]int{v0, v1, v2}, t.Tag, t.Smooth)
		out.Faces[fi].Material = t.Material
		vs := [3]int{v0, v1, v2}
		for e := range 3 {
			if t.SharpEdge[e] || seam[MakeEdgeKey(t.V[e], t.V[(e+1)%3])] {
				out.SetEdgeSharp(vs[e], vs[(e+1)%3], 1.0)
			}
		}
	}
	if r := out.CheckTopology(); !r.Watertight || r.NonManifoldEdges > 0 || r.OrientationErrors > 0 || r.Volume <= 0 {
		return nil, fmt.Errorf("resolving the offset's crossings left an invalid surface (boundary=%d, nonManifold=%d, orientErr=%d, volume=%g)", r.BoundaryEdges, r.NonManifoldEdges, r.OrientationErrors, r.Volume)
	}
	out = mergeCoplanarTriangles(weldCollapsed(out))
	out.Transform(Mat4Scale(Vec3{1 / s, 1 / s, 1 / s}))
	return out, nil
}

// dropCoincident removes the triangles that lie exactly on one another, as the sheets of a face folded flat over itself do: two wound opposite ways cancel, and of those wound the same way one is kept, so each place is covered once, the way the winding of what is left leaves it.
func dropCoincident(tris []csgTri) []csgTri {
	type entry struct{ up, down []int }
	groups := make(map[[3]int]*entry)
	var order [][3]int
	for i, t := range tris {
		k := t.V
		slices.Sort(k[:])
		// The winding is even when t.V is a rotation of its sorted order.
		even := t.V == k || t.V == [3]int{k[1], k[2], k[0]} || t.V == [3]int{k[2], k[0], k[1]}
		g, ok := groups[k]
		if !ok {
			g = &entry{}
			groups[k] = g
			order = append(order, k)
		}
		if even {
			g.up = append(g.up, i)
		} else {
			g.down = append(g.down, i)
		}
	}
	drop := make([]bool, len(tris))
	found := false
	for _, k := range order {
		g := groups[k]
		if len(g.up)+len(g.down) < 2 {
			continue
		}
		found = true
		keep := -1
		switch n := len(g.up) - len(g.down); {
		case n > 0:
			keep = g.up[0]
		case n < 0:
			keep = g.down[0]
		}
		for _, i := range append(g.up, g.down...) {
			drop[i] = i != keep
		}
	}
	if !found {
		return tris
	}
	out := make([]csgTri, 0, len(tris))
	for i, t := range tris {
		if !drop[i] {
			out = append(out, t)
		}
	}
	return out
}
