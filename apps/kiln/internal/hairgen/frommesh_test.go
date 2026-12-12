package hairgen

import (
	"math"
	"reflect"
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
