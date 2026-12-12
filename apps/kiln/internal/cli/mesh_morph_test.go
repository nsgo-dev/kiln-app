package cli

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/math3d"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

// TestMeshDecimateKeepsMorphTargets checks that kiln mesh -decimate and every level of -lods keep a sculpt's shapes as morph targets, and that a decimated vertex moved by its target lands on the shape's surface as the full mesh draws it.
func TestMeshDecimateKeepsMorphTargets(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "face.sculpt.yaml")
	writeFile(t, in, shapesSculpt)
	face := filepath.Join(dir, "face.glb")
	if code, stdout, stderr := runCapture(t, "sculpt", in, "-o", face); code != ExitOK {
		t.Fatalf("kiln sculpt: exit %d, stdout=%s stderr=%s", code, stdout, stderr)
	}
	full := loadGLBDoc(t, face)
	names := full.Meshes[0].TargetNames()

	dec := filepath.Join(dir, "dec.glb")
	var mr meshResult
	code, stdout, stderr := runCapture(t, "mesh", face, "-decimate", "0.5", "-o", dec, "-json")
	if code != ExitOK {
		t.Fatalf("kiln mesh -decimate: exit %d, stdout=%s stderr=%s", code, stdout, stderr)
	}
	decodeOne(t, stdout, &mr)
	for _, d := range mr.Diagnostics {
		if d.Code == diag.CodeExportAttributeDropped {
			t.Errorf("unexpected drop: %+v", d)
		}
	}
	checkMorphTransfer(t, "decimate", full, loadGLBDoc(t, dec), "face", names)

	lods := filepath.Join(dir, "lods", "face.glb")
	if code, stdout, stderr := runCapture(t, "mesh", face, "-lods", "1,0.5,0.25", "-o", lods); code != ExitOK {
		t.Fatalf("kiln mesh -lods: exit %d, stdout=%s stderr=%s", code, stdout, stderr)
	}
	chain := loadGLBDoc(t, lods)
	for _, mesh := range []string{"face", "face_LOD1", "face_LOD2"} {
		checkMorphTransfer(t, mesh, full, chain, mesh, names)
	}

	// -normalize-size scales the model, and the targets with it.
	norm := filepath.Join(dir, "norm.glb")
	code, stdout, stderr = runCapture(t, "mesh", face, "-normalize-size", "2", "-center", "-o", norm, "-json")
	if code != ExitOK {
		t.Fatalf("kiln mesh -normalize-size: exit %d, stdout=%s stderr=%s", code, stdout, stderr)
	}
	decodeOne(t, stdout, &mr)
	scale := float32(mr.ScaleApplied)
	src, got := full.Meshes[0].Primitives[0], loadGLBDoc(t, norm).Meshes[0].Primitives[0]
	for ti := range names {
		for v, d := range src.Targets[ti].Positions {
			if e := got.Targets[ti].Positions[v].Sub(d.Scale(scale)).Len(); e > 1e-4*scale {
				t.Fatalf("normalized target %s vertex %d is %g m off the scaled offset", names[ti], v, e)
			}
		}
	}
}

func loadGLBDoc(t *testing.T, path string) *gltf.Document {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := gltf.Load(data, nil)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// checkMorphTransfer checks that mesh name of got has full's targets, and that each of its vertices moved by a target lies within a few decimation errors of full's surface moved by the same target.
func checkMorphTransfer(t *testing.T, label string, full, got *gltf.Document, name string, names []string) {
	t.Helper()
	var mesh *gltf.Mesh
	for i := range got.Meshes {
		if got.Meshes[i].Name == name {
			mesh = &got.Meshes[i]
		}
	}
	if mesh == nil {
		t.Fatalf("%s: no mesh %q", label, name)
	}
	if tn := mesh.TargetNames(); !slices.Equal(tn, names) {
		t.Fatalf("%s: target names %v, want %v", label, tn, names)
	}
	src := full.Meshes[0].Primitives[0]
	for ti := range names {
		var morphed []math3d.Vec3
		for v, p := range src.Positions {
			morphed = append(morphed, p.Add(src.Targets[ti].Positions[v]))
		}
		var worst, rest float64
		moved := 0
		for _, p := range mesh.Primitives {
			tg := p.Targets[ti]
			if len(tg.Positions) != len(p.Positions) {
				t.Fatalf("%s: target %s has %d deltas for %d vertices", label, names[ti], len(tg.Positions), len(p.Positions))
			}
			// Every 7th vertex keeps the brute-force search short.
			for v := 0; v < len(p.Positions); v += 7 {
				if tg.Positions[v].Len() > 1e-4 {
					moved++
				}
				worst = max(worst, surfaceDistance(p.Positions[v].Add(tg.Positions[v]), morphed, src.Indices))
				rest = max(rest, surfaceDistance(p.Positions[v], src.Positions, src.Indices))
			}
		}
		// shapesSculpt's flat shape moves nothing.
		if (moved == 0) != (names[ti] == "flat") {
			t.Errorf("%s: target %s moves %d of the sampled vertices", label, names[ti], moved)
		}
		// The moved vertices may sit as far off the moved surface as the decimation put them off the rest surface, plus a little for the interpolation.
		if worst > 1.5*rest+1e-4 {
			t.Errorf("%s: target %s puts a vertex %.4g m off its surface; the rest mesh is %.4g m off at most", label, names[ti], worst, rest)
		}
	}
}

func surfaceDistance(p math3d.Vec3, pos []math3d.Vec3, idx []uint32) float64 {
	best := math.Inf(1)
	for i := 0; i+2 < len(idx); i += 3 {
		best = min(best, pointTriangleDistance(p, pos[idx[i]], pos[idx[i+1]], pos[idx[i+2]]))
	}
	return best
}

// pointTriangleDistance is the distance from p to triangle abc.
func pointTriangleDistance(p, a, b, c math3d.Vec3) float64 {
	ab, ac := b.Sub(a), c.Sub(a)
	n := ab.Cross(ac)
	l := n.Len()
	if l == 0 {
		return float64(min(p.Sub(a).Len(), p.Sub(b).Len(), p.Sub(c).Len()))
	}
	n = n.Scale(1 / l)
	d := p.Sub(a).Dot(n)
	q := p.Sub(n.Scale(d))
	inside := func(u, v, w math3d.Vec3) bool { return v.Sub(u).Cross(q.Sub(u)).Dot(n) >= 0 }
	if inside(a, b, c) && inside(b, c, a) && inside(c, a, b) {
		return math.Abs(float64(d))
	}
	seg := func(u, v math3d.Vec3) float64 {
		e := v.Sub(u)
		s := min(max(p.Sub(u).Dot(e)/max(e.Dot(e), 1e-20), 0), 1)
		return float64(p.Sub(u.Add(e.Scale(s))).Len())
	}
	return min(seg(a, b), seg(b, c), seg(c, a))
}

// TestMeshAddShape checks that kiln mesh -add-shape turns a deformed copy of a model into a morph target that takes the model to the copy exactly, that decimation carries it, and that a copy with other vertices, an output without morph targets and a deformer on a model that has targets are refused.
func TestMeshAddShape(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "plain.sculpt.yaml")
	writeFile(t, in, shapesSculpt[:strings.Index(shapesSculpt, "shapes:")])
	plain := filepath.Join(dir, "plain.glb")
	if code, stdout, stderr := runCapture(t, "sculpt", in, "-o", plain); code != ExitOK {
		t.Fatalf("kiln sculpt: exit %d, stdout=%s stderr=%s", code, stdout, stderr)
	}
	twisted := filepath.Join(dir, "twisted.glb")
	if code, stdout, stderr := runCapture(t, "mesh", plain, "-twist", "y:40", "-o", twisted); code != ExitOK {
		t.Fatalf("kiln mesh -twist: exit %d, stdout=%s stderr=%s", code, stdout, stderr)
	}
	shaped := filepath.Join(dir, "shaped.glb")
	code, stdout, stderr := runCapture(t, "mesh", plain, "-add-shape", "twist="+twisted, "-o", shaped, "-json")
	if code != ExitOK {
		t.Fatalf("kiln mesh -add-shape: exit %d, stdout=%s stderr=%s", code, stdout, stderr)
	}
	var mr meshResult
	decodeOne(t, stdout, &mr)
	if len(mr.Shapes) != 1 || mr.Shapes[0].Name != "twist" || mr.Shapes[0].Vertices == 0 || mr.Shapes[0].MaxMove <= 0 {
		t.Errorf("shapes %+v, want twist moving vertices", mr.Shapes)
	}
	got, want := loadGLBDoc(t, shaped).Meshes[0], loadGLBDoc(t, twisted).Meshes[0]
	if tn := got.TargetNames(); !slices.Equal(tn, []string{"twist"}) {
		t.Fatalf("target names %v, want [twist]", tn)
	}
	for pi, p := range got.Primitives {
		w := want.Primitives[pi]
		for v, pos := range p.Positions {
			if d := pos.Add(p.Targets[0].Positions[v]).Sub(w.Positions[v]).Len(); d > 1e-5 {
				t.Fatalf("primitive %d vertex %d lands %g m from the twisted copy", pi, v, d)
			}
		}
		if len(p.Targets[0].Normals) != len(p.Positions) {
			t.Errorf("primitive %d has %d normal deltas for %d vertices", pi, len(p.Targets[0].Normals), len(p.Positions))
		}
	}

	// The target joins before the modifiers, so decimation carries it.
	dec := filepath.Join(dir, "dec.glb")
	if code, stdout, stderr := runCapture(t, "mesh", plain, "-add-shape", "twist="+twisted, "-decimate", "0.5", "-o", dec); code != ExitOK {
		t.Fatalf("kiln mesh -add-shape -decimate: exit %d, stdout=%s stderr=%s", code, stdout, stderr)
	}
	if tn := loadGLBDoc(t, dec).Meshes[0].TargetNames(); !slices.Equal(tn, []string{"twist"}) {
		t.Errorf("decimated target names %v, want [twist]", tn)
	}

	for _, tc := range []struct {
		name string
		args []string
		code int
		want string
	}{
		{"other vertices", []string{plain, "-add-shape", "dec=" + dec, "-o", filepath.Join(dir, "x.glb")}, ExitUsage, "must keep the model's vertices"},
		{"no change", []string{plain, "-add-shape", "same=" + plain, "-o", filepath.Join(dir, "x.glb")}, ExitUsage, "moves no vertex"},
		{"obj output", []string{plain, "-add-shape", "twist=" + twisted, "-o", filepath.Join(dir, "x.obj")}, ExitUsage, "needs a .glb output"},
		{"bad name", []string{plain, "-add-shape", "a b=" + twisted, "-o", filepath.Join(dir, "x.glb")}, ExitUsage, "letters, digits"},
		{"deform targets", []string{shaped, "-bend", "x:20", "-o", filepath.Join(dir, "x.glb")}, ExitFailed, "morph targets, which -bend cannot carry"},
	} {
		code, stdout, stderr := runCapture(t, append([]string{"mesh"}, tc.args...)...)
		if code != tc.code || !strings.Contains(stdout+stderr, tc.want) {
			t.Errorf("%s: exit %d, stdout=%s stderr=%s; want exit %d mentioning %q", tc.name, code, stdout, stderr, tc.code, tc.want)
		}
	}
}

const presetHeadSculpt = `version: 1
name: head
resolution: 48
smoothness: 0.012
color: '#d9b89c'
mirror: x
primitives:
  - {name: skull, shape: ellipsoid, pos: [0, 1.62, 0], radii: [0.075, 0.105, 0.095]}
  - {name: jaw, shape: ellipsoid, pos: [0, 1.54, 0.025], radii: [0.062, 0.06, 0.07]}
  - {name: nose, shape: ellipsoid, pos: [0, 1.595, 0.098], radii: [0.012, 0.025, 0.018]}
  - {name: eye, shape: sphere, pos: [0.032, 1.63, 0.075], radius: 0.014, color: '#f4f4f0'}
  - {name: neck, shape: capsule, a: [0, 1.38, -0.01], b: [0, 1.52, -0.01], radius: 0.05}
  - {name: shoulders, shape: ellipsoid, pos: [0, 1.36, -0.01], radii: [0.2, 0.05, 0.1]}
`

// TestMeshAddShapePresets checks that kiln mesh -add-shapes writes the viseme and ARKit sets on a sculpted head, through decimation, and in an assembly part's shapes.
func TestMeshAddShapePresets(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "head.sculpt.yaml")
	writeFile(t, in, presetHeadSculpt)
	head := filepath.Join(dir, "head.glb")
	if code, stdout, stderr := runCapture(t, "sculpt", in, "-o", head); code != ExitOK {
		t.Fatalf("kiln sculpt: exit %d, stdout=%s stderr=%s", code, stdout, stderr)
	}
	out := filepath.Join(dir, "shapes.glb")
	code, stdout, stderr := runCapture(t, "mesh", head, "-add-shapes", "visemes,arkit", "-decimate", "0.5", "-o", out, "-json")
	if code != ExitOK {
		t.Fatalf("kiln mesh -add-shapes: exit %d, stdout=%s stderr=%s", code, stdout, stderr)
	}
	var mr meshResult
	decodeOne(t, stdout, &mr)
	if mr.Face == nil || mr.Face.Front != "+z" || !slices.Contains(mr.Face.Measured, "nose") || !slices.Contains(mr.Face.Measured, "neck") {
		t.Fatalf("face %+v: want +z with a measured nose and neck", mr.Face)
	}
	if math.Abs(mr.Face.Nose-1.59) > 0.02 || mr.Face.Chin < 1.44 || mr.Face.Chin > 1.52 {
		t.Errorf("face %+v: nose or chin far from the sculpt's", mr.Face)
	}
	if len(mr.Shapes) != 67 {
		t.Fatalf("%d shapes reported, want 67", len(mr.Shapes))
	}
	names := loadGLBDoc(t, out).Meshes[0].TargetNames()
	if len(names) != 67 || names[0] != "viseme_sil" || names[15] != "eyeBlinkLeft" || names[66] != "tongueOut" {
		t.Fatalf("targets %v", names)
	}

	for _, c := range []struct {
		name string
		args []string
		want string
	}{
		{"unknown set", []string{head, "-add-shapes", "faces", "-o", filepath.Join(dir, "x.glb")}, `unknown shape preset "faces"`},
		{"obj output", []string{head, "-add-shapes", "arkit", "-o", filepath.Join(dir, "x.obj")}, "needs a .glb output"},
		{"keep surface without hair", []string{head, "-add-shapes", "arkit", "-face-parts", "front.png", "-parts-keep-surface", "-o", filepath.Join(dir, "x.glb")}, "-parts-keep-surface rigs the model's own hair"},
	} {
		code, _, stderr := runCapture(t, append([]string{"mesh"}, c.args...)...)
		if code != ExitUsage || !strings.Contains(stderr, c.want) {
			t.Errorf("%s: exit %d, stderr %q, want usage error with %q", c.name, code, stderr, c.want)
		}
	}

	asm := filepath.Join(dir, "face.assembly.yaml")
	writeFile(t, asm, `version: 1
name: face
parts:
  - id: head
    model: head.glb
    pos: [0.5, 0, 0]
    shapes:
      - preset: visemes
      - name: cheekBulge
        regions:
          - {center: [0.05, 1.57, 0.07], radius: 0.03, move: [0.006, 0, 0.004]}
`)
	glb := filepath.Join(dir, "face.glb")
	if code, stdout, stderr := runCapture(t, "assemble", asm, "-o", glb); code != ExitOK {
		t.Fatalf("kiln assemble: exit %d, stdout=%s stderr=%s", code, stdout, stderr)
	}
	got := loadGLBDoc(t, glb).Meshes[0].TargetNames()
	if want := append(slices.Clone(scene.VisemeShapeNames), "cheekBulge"); !slices.Equal(got, want) {
		t.Fatalf("assembly targets %v, want %v", got, want)
	}
}
