package hairgen

import (
	"math"
	"reflect"
	"slices"
	"testing"
)

// testMeshHair is the synthetic bob as a generated model would carry it: a shell over the scalp hanging into locks, a skin-coloured patch spilt onto it over the forehead, and a stray shard on the chest under the hair.
func testMeshHair() *MeshHair {
	head := world(headCX, 150, 0)
	const nu, nv = 48, 24
	// The shell is the scalp a centimetre out down to the hem, scalloped into locks, open over the face.
	p := func(i, j int) V3 {
		th := 2 * math.Pi * float64(i) / nu
		ph := 0.95 * math.Pi * float64(j) / nv
		r := V3{0.092, 0.12, 0.105}
		q := V3{head[0] + r[0]*math.Sin(ph)*math.Sin(th), head[1] + r[1]*math.Cos(ph), head[2] + r[2]*math.Sin(ph)*math.Cos(th)}
		// Below the head's middle the hair hangs straight down to the hem, deepest at each lock's middle.
		if ph > math.Pi/2 {
			f := (ph - math.Pi/2) / (0.45 * math.Pi)
			q = V3{head[0] + r[0]*math.Sin(th), head[1] - f*(0.06+0.025*(1+math.Cos(th*8))), head[2] + r[2]*math.Cos(th)}
		}
		return q
	}
	hair := RGB{0.43, 0.67, 0.8}
	skin := RGB{0.96, 0.82, 0.75}
	m := &MeshHair{}
	add := func(t Tri, c RGB) {
		m.Tris = append(m.Tris, t)
		m.Colors = append(m.Colors, [3]RGB{c, c, c})
	}
	for i := range nu {
		th := 2 * math.Pi * (float64(i) + 0.5) / nu
		for j := range nv {
			// The face shows through in front, under the forehead.
			if math.Cos(th) > 0.55 && j > nv/3 {
				continue
			}
			c := hair
			if math.Cos(th) > 0.9 && j == nv/3-1 {
				c = skin
			}
			add(Tri{p(i, j), p(i, j+1), p(i+1, j+1)}, c)
			add(Tri{p(i, j), p(i+1, j+1), p(i+1, j)}, c)
		}
	}
	// A shard on the chest, far under the hair.
	add(Tri{{0, 1.0, 0.07}, {0.03, 1.0, 0.07}, {0, 1.05, 0.07}}, hair)
	return m
}

func TestFromMeshRebuildsTheModelsHair(t *testing.T) {
	sp := testSpec()
	sp.Mesh = testMeshHair()
	h, err := FromMesh(sp)
	if err != nil {
		t.Fatal(err)
	}
	h.Score(sp)
	r := h.Report
	if r.Clumps < 4 {
		t.Errorf("clumps = %d, want one down each of the locks", r.Clumps)
	}
	if r.Chains == 0 || r.Chains > sp.MaxChains || r.Joints != 3*r.Chains {
		t.Errorf("chains = %d, joints = %d, want 1..%d chains of three", r.Chains, r.Joints, sp.MaxChains)
	}
	if r.MeshFrontIoU < 0.75 || r.MeshBackIoU < 0.85 {
		t.Errorf("IoU against the model's hair front %.3f back %.3f, want the rebuilt hair to keep its shape", r.MeshFrontIoU, r.MeshBackIoU)
	}
	if len(h.Cap.Tris) == 0 {
		t.Fatal("no body under the clumps")
	}
	// What was not hair is gone: nothing of the hair reaches the chest's shard.
	for _, m := range h.meshes() {
		for _, p := range m.Pos {
			if p[1] < 1.15 {
				t.Fatalf("hair vertex at %v, down where the chest's shard was", p)
			}
		}
	}
	for i, c := range h.Clumps {
		m := &c.Mesh
		if len(m.Tip) != len(m.Pos) || len(m.Bones) != len(m.Pos) {
			t.Fatalf("clump %d's mesh is malformed", i)
		}
		// The faces wind outward, as the toon outline's hull needs.
		out, in := 0, 0
		for v := range m.Pos {
			k, bd := 0, math.Inf(1)
			for s, q := range c.spine {
				if d := length(sub(q, m.Pos[v])); d < bd {
					k, bd = s, d
				}
			}
			if dot(m.Nrm[v], sub(m.Pos[v], c.spine[k])) > 0 {
				out++
			} else {
				in++
			}
		}
		if in > out {
			t.Fatalf("clump %d's normals point into it: %d in, %d out", i, in, out)
		}
	}
	// The model's ears and skin standing out of the scalp above the chin go; the head and neck stay.
	if !h.Hides(V3{0.09, 1.45, 0}) {
		t.Error("a point outside the scalp above the chin is not hidden")
	}
	if h.Hides(V3{0.03, 1.45, 0}) || h.Hides(V3{0.05, 1.3, 0}) {
		t.Error("the head or the neck is hidden")
	}
}

func TestFromMeshIsDeterministic(t *testing.T) {
	build := func() *Hair {
		sp := testSpec()
		sp.Mesh = testMeshHair()
		h, err := FromMesh(sp)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	a, b := build(), build()
	if !reflect.DeepEqual(a.Report, b.Report) || !reflect.DeepEqual(a.Cap.Pos, b.Cap.Pos) || len(a.Clumps) != len(b.Clumps) {
		t.Fatalf("reports differ: %+v and %+v", a.Report, b.Report)
	}
	for i := range a.Clumps {
		if !reflect.DeepEqual(a.Clumps[i].Mesh.Pos, b.Clumps[i].Mesh.Pos) {
			t.Fatalf("clump %d differs between builds", i)
		}
	}
}

func TestFromMeshNeedsTheModelsHair(t *testing.T) {
	if _, err := FromMesh(testSpec()); err == nil {
		t.Fatal("rebuilt hair from no model hair")
	}
}

// TestRepairHairClosesHolesAndCutsTeeth mends a sheet with a missing triangle in its middle and a tooth hanging off its edge: the hole is closed, the tooth cut, and the sheet's own edge kept.
func TestRepairHairClosesHolesAndCutsTeeth(t *testing.T) {
	const n = 6
	var pos []V3
	for j := range n + 1 {
		for i := range n + 1 {
			pos = append(pos, V3{0.01 * float64(i), 0.01 * float64(j), 0})
		}
	}
	at := func(i, j int) int { return j*(n+1) + i }
	var tris [][3]int
	for j := range n {
		for i := range n {
			if i == 3 && j == 3 {
				continue
			}
			tris = append(tris, [3]int{at(i, j), at(i+1, j), at(i+1, j+1)}, [3]int{at(i, j), at(i+1, j+1), at(i, j+1)})
		}
	}
	// The tooth: a triangle off the bottom edge, held by one edge.
	pos = append(pos, V3{0.005, -0.01, 0})
	tris = append(tris, [3]int{at(1, 0), at(0, 0), len(pos) - 1})
	tooth := len(pos) - 1
	pos, got := repairHair(pos, tris, 0.1)
	open := map[[2]int]int{}
	for _, tr := range got {
		for k := range 3 {
			a, b := tr[k], tr[(k+1)%3]
			open[[2]int{min(a, b), max(a, b)}]++
		}
	}
	for e, c := range open {
		if c != 1 {
			continue
		}
		for _, v := range e {
			if p := pos[v]; p[0] > 0.001 && p[0] < 0.059 && p[1] > 0.001 && p[1] < 0.059 {
				t.Fatalf("an open edge is left inside the sheet at %v", p)
			}
		}
	}
	for _, tr := range got {
		if slices.Contains(tr[:], tooth) {
			t.Fatal("the tooth is not cut")
		}
	}
}

// TestWeighPointsFollowsTheLocks weights the generated hair's own vertices as the rebuilt cap is weighted: the crown stays on the head, a lock's end swings with the chain's last joint, and every weight pair sums to one.
func TestWeighPointsFollowsTheLocks(t *testing.T) {
	sp := testSpec()
	sp.Mesh = testMeshHair()
	h, err := FromMesh(sp)
	if err != nil {
		t.Fatal(err)
	}
	var pts []V3
	for _, tr := range sp.Mesh.Tris {
		pts = append(pts, tr[:]...)
	}
	bones, weights := h.WeighPoints(pts)
	if len(bones) != len(pts) || len(weights) != len(pts) {
		t.Fatalf("%d bones and %d weights for %d points", len(bones), len(weights), len(pts))
	}
	top, low := 0, 0
	for v, p := range pts {
		if s := weights[v][0] + weights[v][1]; math.Abs(s-1) > 1e-6 {
			t.Fatalf("point %d's weights sum to %g", v, s)
		}
		for k, b := range bones[v] {
			if weights[v][k] > 0 && (b < 0 || b > len(h.Chains)*chainJoints) {
				t.Fatalf("point %d weighs on bone %d of %d", v, b, len(h.Chains)*chainJoints)
			}
		}
		// The crown, over the head's middle, is the head's; the hem, at the locks' ends, a chain's.
		switch {
		case p[1] > world(headCX, 150, 0)[1]+0.08:
			if bones[v][0] != 0 || weights[v][0] < 0.99 {
				top++
			}
		case p[1] < world(headCX, 150, 0)[1]-0.06:
			if bones[v][0] == 0 && weights[v][0] > 0.5 {
				low++
			}
		}
	}
	if top > 0 || low > 0 {
		t.Errorf("%d crown points swing with a chain and %d hem points stay on the head", top, low)
	}
}
