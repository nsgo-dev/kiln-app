package garment

import (
	"math"
	"slices"
	"strings"
	"testing"
)

// meshRef is a Reference over a triangle mesh in one colour, for the tests.
type meshRef struct {
	tris  []tri
	color [3]float64
}

func (r *meshRef) Hits(o, d V3, maxT float64) []Hit {
	var out []Hit
	for _, t := range r.tris {
		if s, ok := rayTri(o, d, t.a, t.b, t.c); ok && s > 0 && s <= maxT {
			out = append(out, Hit{T: s, N: norm(cross(sub(t.b, t.a), sub(t.c, t.a))), Color: r.color})
		}
	}
	slices.SortFunc(out, func(a, b Hit) int {
		switch {
		case a.T < b.T:
			return -1
		case a.T > b.T:
			return 1
		}
		return 0
	})
	return out
}

// referenceSkirt is a generated skirt round the hips' axis from top down to hem: its radius widening from the waist's to hem radius, with folds folds of depth amp round it.
func referenceSkirt(f *fitter, top, hem, waist, hemR float64, folds int, amp float64) *meshRef {
	g := grid{closed: true}
	for r := 0; r <= 40; r++ {
		t := float64(r) / 40
		y := lerp(top, hem, t)
		var row []V3
		// An odd count, so no sampling ray runs exactly along an edge.
		for c := range 361 {
			a := 2 * math.Pi * float64(c) / 361
			rad := lerp(waist, hemR, math.Sqrt(t)) + amp*t*math.Cos(float64(folds)*a)
			row = append(row, add(V3{f.axis[0], y, f.axis[1]}, scale(dirAt(a), rad)))
		}
		g.rows = append(g.rows, row)
	}
	return &meshRef{tris: trisOf(g.mesh(nil)), color: [3]float64{0.95, 0.95, 0.97}}
}

// skirtRadius is the farthest the skirt's parts named prefix reach from the hips' axis at height y, over every angle.
func skirtRadius(f *fitter, parts []Part, prefix string, y float64) float64 {
	r := 0.0
	for _, p := range parts {
		if !strings.HasPrefix(p.Name, prefix) {
			continue
		}
		for _, v := range p.Mesh.Pos {
			if math.Abs(v[1]-y) < 0.01 {
				r = math.Max(r, math.Hypot(v[0]-f.axis[0], v[2]-f.axis[1]))
			}
		}
	}
	return r
}

// A fit to a fuller, longer reference skirt with broad folds gives the tiers its volume and fold count, keeping the sheer outside the opaque tiers and the waist where it was.
func TestSkirtFollowsTheReference(t *testing.T) {
	spec := standardSpec(t, PieceSkirt)
	plain, err := Build(spec)
	if err != nil {
		t.Fatal(err)
	}
	f, err := newFitter(spec)
	if err != nil {
		t.Fatal(err)
	}
	top := spec.Measures.SashBottom + 0.004
	lowest := math.Inf(1)
	for _, tier := range spec.Measures.Tiers {
		lowest = min(lowest, tier.HemFront, tier.HemSide, tier.HemBack)
	}
	waist := f.torsoAt(top).radius(V3{0, 0, 1})
	hemR := 1.3 * skirtRadius(f, plain[0].Parts, "Skirt", lowest+0.03)
	spec.Ref = referenceSkirt(f, top, lowest-0.02, waist+0.01, hemR, 8, 0.012)
	fitted, err := Build(spec)
	if err != nil {
		t.Fatal(err)
	}
	y := lowest + 0.05
	before, after := skirtRadius(f, plain[0].Parts, "Skirt", y), skirtRadius(f, fitted[0].Parts, "Skirt", y)
	if after < 1.12*before {
		t.Errorf("the fitted skirt reaches %.3f at height %.3f, the library's %.3f: it did not take the reference's volume", after, y, before)
	}
	if w0, w1 := skirtRadius(f, plain[0].Parts, "Skirt", top-0.005), skirtRadius(f, fitted[0].Parts, "Skirt", top-0.005); math.Abs(w1-w0) > 0.006 {
		t.Errorf("the fitted skirt's waist reaches %.3f, the library's %.3f: the waist moved", w1, w0)
	}
	f.ref = spec.Ref
	fit := f.measureSkirt(top, func(y float64) V3 { return V3{f.axis[0], y, f.axis[1]} })
	if fit == nil || fit.folds != 8 {
		t.Errorf("the reference's 8 folds read as %v", fit)
	}
	// The sheer stays outside every opaque tier at each angle and height they share.
	for _, p := range fitted[0].Parts {
		if p.Material.Alpha >= 1 {
			continue
		}
		for _, v := range p.Mesh.Pos {
			r := math.Hypot(v[0]-f.axis[0], v[2]-f.axis[1])
			a := math.Atan2(v[0]-f.axis[0], v[2]-f.axis[1])
			for _, q := range fitted[0].Parts {
				if q.Material.Alpha < 1 {
					continue
				}
				for _, w := range q.Mesh.Pos {
					if math.Abs(w[1]-v[1]) < 0.003 && math.Abs(math.Atan2(w[0]-f.axis[0], w[2]-f.axis[1])-a) < 0.004 {
						if rq := math.Hypot(w[0]-f.axis[0], w[2]-f.axis[1]); rq > r+0.002 {
							t.Fatalf("%s reaches %.4f past the sheer at height %.3f", q.Name, rq-r, v[1])
						}
					}
				}
			}
		}
	}
}

// Fitted to a reference, the pieces lying on the body move as the skin does, and each boot's shaft and foot are one mesh.
func TestReferenceFitTransfersWeights(t *testing.T) {
	spec := standardSpec(t)
	f, err := newFitter(spec)
	if err != nil {
		t.Fatal(err)
	}
	spec.Ref = referenceSkirt(f, spec.Measures.SashBottom, spec.Measures.SashBottom-0.25, 0.12, 0.25, 8, 0.01)
	pieces, err := Build(spec)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pieces {
		for _, part := range p.Parts {
			want := slices.Contains(transferred, p.Name) && part.Name != "Blouse"
			if got := part.Mesh.Bind == BindTransfer || part.Mesh.Bind == BindTransferLimb; got != want {
				t.Errorf("%s/%s binds %v; transferred %v", p.Name, part.Name, part.Mesh.Bind, want)
			}
			if strings.HasPrefix(part.Name, "BootShaft") || strings.HasPrefix(part.Name, "BootFoot") {
				t.Errorf("%s: the shaft and the foot should be one mesh", part.Name)
			}
		}
	}
}
