package garment

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/basebody"
)

func standardSpec(t *testing.T, pieces ...string) Spec {
	t.Helper()
	sk, err := basebody.NewSkeleton(basebody.StandardLandmarks)
	if err != nil {
		t.Fatal(err)
	}
	return Spec{Skeleton: sk, Tubes: basebody.Layout(sk), Pieces: pieces, Measures: Defaults(sk)}
}

func TestBuildEveryPiece(t *testing.T) {
	spec := standardSpec(t)
	pieces, err := Build(spec)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range pieces {
		names = append(names, p.Name)
		if len(p.Parts) == 0 {
			t.Errorf("%s has no parts", p.Name)
		}
	}
	if !slices.Equal(names, Pieces) {
		t.Fatalf("pieces %v, want %v", names, Pieces)
	}
}

func TestBuildRejectsUnknownPiece(t *testing.T) {
	if _, err := Build(standardSpec(t, "cape")); err == nil {
		t.Fatal("Build took a piece the library lacks")
	}
}

// Rigid pieces ride one bone each: every part of the boots, bracelet, brooch and buttons binds wholly to a bone the skeleton has, but the boots' shafts, which blend from the lower leg into the foot at the ankle.
func TestRigidPiecesBindOneBone(t *testing.T) {
	spec := standardSpec(t, PieceBoots, PieceBracelet, PieceBrooch, PieceButtons)
	pieces, err := Build(spec)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pieces {
		for _, part := range p.Parts {
			if strings.HasPrefix(part.Name, "BootShaft") {
				if part.Mesh.Bind != BindBlend || !strings.HasSuffix(part.Mesh.Bone, "LowerLeg") || !strings.HasSuffix(part.Mesh.Parent, "Foot") {
					t.Errorf("%s binds %v %s/%s, want a blend from the lower leg into the foot", part.Name, part.Mesh.Bind, part.Mesh.Bone, part.Mesh.Parent)
				}
				continue
			}
			if part.Mesh.Bind != BindBone {
				t.Errorf("%s/%s binds %v, want one bone", p.Name, part.Name, part.Mesh.Bind)
				continue
			}
			if spec.Skeleton.Index(part.Mesh.Bone) < 0 {
				t.Errorf("%s/%s binds to %q, not a bone of the skeleton", p.Name, part.Name, part.Mesh.Bone)
			}
		}
	}
}

// The skirt hangs from the waist to its tiers' hems, each tier's hang running 0 at the top to 1 at the lowest hem.
func TestSkirtHangsToItsHems(t *testing.T) {
	spec := standardSpec(t, PieceSkirt)
	pieces, err := Build(spec)
	if err != nil {
		t.Fatal(err)
	}
	lowest := math.Inf(1)
	for _, tier := range spec.Measures.Tiers {
		lowest = min(lowest, tier.HemFront, tier.HemSide, tier.HemBack)
	}
	for _, part := range pieces[0].Parts {
		m := part.Mesh
		if m.Bind != BindSkirt {
			t.Errorf("%s binds %v, want the skirt's chains", part.Name, m.Bind)
		}
		if len(m.Hang) != len(m.Pos) {
			t.Fatalf("%s has %d hangs for %d vertices", part.Name, len(m.Hang), len(m.Pos))
		}
		for i, p := range m.Pos {
			if h := m.Hang[i]; h < -1e-9 || h > 1+1e-9 {
				t.Fatalf("%s hang %v out of 0..1", part.Name, h)
			}
			// The hem's frill and the sheer's swag dip a little below the measured hem.
			if p[1] < lowest-0.04 || p[1] > spec.Measures.SashBottom+0.03 {
				t.Fatalf("%s vertex at height %.3f, outside the waist %.3f to the hem %.3f", part.Name, p[1], spec.Measures.SashBottom, lowest)
			}
		}
	}
}

// The garments stand clear of the body: no vertex of a piece over the torso lies inside the template's torso.
func TestPiecesOutsideTheBody(t *testing.T) {
	spec := standardSpec(t, PieceBlouse, PieceSkirt, PieceSash, PieceBoots)
	pieces, err := Build(spec)
	if err != nil {
		t.Fatal(err)
	}
	f, err := newFitter(spec)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pieces {
		for _, part := range p.Parts {
			// The sleeves start inside the blouse, which hides their seam.
			if strings.HasPrefix(part.Name, "Sleeve") {
				continue
			}
			for _, v := range part.Mesh.Pos {
				if v[1] > f.sk.Pos("Hips")[1] && v[1] < f.sk.Pos("Neck")[1] {
					sec := f.torsoAt(v[1])
					d := V3{v[0] - sec.C[0], 0, v[2] - sec.C[2]}
					if l := length(d); l > 1e-6 && l < sec.radius(scale(d, 1/l))-0.002 {
						t.Fatalf("%s/%s vertex %v lies %.4f inside the torso", p.Name, part.Name, v, sec.radius(scale(d, 1/l))-l)
					}
				}
			}
		}
	}
}
