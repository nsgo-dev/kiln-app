package cli

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/game/pkg/anim3d"
	"github.com/nsgo-dev/game/pkg/gametest"
	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/math3d"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/anim"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/autorig"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

// rigHuman is autorig's plain T-pose humanoid: an unskinned 1.77 m OBJ facing +Z, its left forearm running along +X from the elbow at x = 0.45 to the wrist at 0.71, 1.44 m up.
var rigHuman = filepath.Join("..", "autorig", "testdata", "human.obj")

// rigModel rigs the model at path with kiln rig and its extra flags into dir, and returns the output's path and the JSON report.
func rigModel(t *testing.T, dir, path string, flags ...string) (string, rigResult) {
	t.Helper()
	out := filepath.Join(dir, strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))+"-rigged.glb")
	args := append([]string{"rig", path, "-o", out, "-json"}, flags...)
	code, st, stderr := runCapture(t, args...)
	var rr rigResult
	decodeOne(t, st, &rr)
	if code != ExitOK {
		t.Fatalf("rig: exit %d\n%s\n%s", code, st, stderr)
	}
	return out, rr
}

// loadModelScene loads the model at path as the one object m of a scene, with no animation playing.
func loadRestScene(t *testing.T, path string) *scene.Scene {
	t.Helper()
	dir := filepath.Dir(path)
	yaml := fmt.Sprintf("version: 4\nname: rest\nlayers:\n  - name: main\n    objects:\n      - id: m\n        model: %q\n", filepath.Base(path))
	sc, ds, err := scene.LoadBytes(filepath.Join(dir, "_rest.scene.yaml"), []byte(yaml), scene.LoadOptions{FS: os.DirFS(dir)})
	if err != nil || diag.HasErrors(ds) || sc == nil || sc.Built == nil {
		t.Fatalf("load %s: %v %+v", path, err, ds)
	}
	return sc
}

// onlySkin returns the one skin pose of sc with its one skinned surface.
func onlySkin(t *testing.T, sc *scene.Scene) (*scene.SkinPose, *scene.SkinSurface) {
	t.Helper()
	ps := scene.SkinPoses(sc)
	if len(ps) != 1 || len(ps[0].Surfaces) != 1 {
		t.Fatalf("%d skins, want one with one surface", len(ps))
	}
	return ps[0], ps[0].Surfaces[0]
}

func jointIndex(t *testing.T, p *scene.SkinPose, name string) int {
	t.Helper()
	for i, j := range p.Joints {
		if j.ID == name || strings.HasSuffix(j.ID, "/"+name) {
			return i
		}
	}
	t.Fatalf("no joint %s", name)
	return -1
}

// TestRigHumanoidOBJ rigs the plain humanoid: every landmark is detected, the 17 bones NSGo Game has humanoid roles for carry those roles' names so GuessBoneMap maps each to itself, and the two shoulder bones besides them stay unmapped, every vertex has at most four influences, kiln check finds nothing wrong with the skin, and the rig is the same at every run.
func TestRigHumanoidOBJ(t *testing.T) {
	dir := t.TempDir()
	out, rr := rigModel(t, dir, rigHuman)
	if len(rr.Diagnostics) != 0 {
		t.Errorf("diagnostics = %+v", rr.Diagnostics)
	}
	if len(rr.Bones) != len(autorig.HumanoidBones) || len(rr.Bones) != len(anim3d.HumanoidBones)+2 || len(rr.Landmarks) != len(autorig.LandmarkNames) || rr.MaxInfluences > 4 || rr.MaxInfluences < 2 || rr.FallbackVertices != 0 || rr.Turned || rr.OpenSurface {
		t.Fatalf("report = %+v", rr.AutoRigReport)
	}
	for _, l := range rr.Landmarks {
		if l.Source != autorig.Detected {
			t.Errorf("%s is %s", l.Name, l.Source)
		}
	}
	for _, b := range rr.Bones {
		if b.Vertices == 0 {
			t.Errorf("bone %s weighs no vertex", b.Name)
		}
	}
	doc, err := gltf.LoadFS(os.DirFS(dir), filepath.Base(out))
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Skins) != 1 {
		t.Fatalf("%d skins", len(doc.Skins))
	}
	var names []string
	for _, j := range doc.Skins[0].Joints {
		names = append(names, doc.Nodes[j].Name)
	}
	bm, missing := anim3d.GuessBoneMap(names)
	if len(missing) != 0 {
		t.Errorf("GuessBoneMap left %v unmapped", missing)
	}
	for role, bone := range bm.Bones {
		if role != bone {
			t.Errorf("GuessBoneMap maps %s to %s", role, bone)
		}
	}

	if ds := checkInScene(t, out); len(ds) != 0 {
		t.Errorf("check: %+v", ds)
	}

	again, _ := rigModel(t, t.TempDir(), rigHuman)
	a, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(again)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(a, b) {
		t.Error("two rigs of one mesh differ")
	}
}

type rigPoseNode struct {
	Name string     `json:"name"`
	Pos  [3]float32 `json:"pos"`
}

type rigPoseAt struct {
	T     float64       `json:"t"`
	Nodes []rigPoseNode `json:"nodes"`
}

// TestRigRetargetWalk rigs the plain humanoid, retargets the knight's Walk onto it and plays it through a scene and a cutscene. At every frame the left forearm's vertices follow the LeftLowerArm joint rigidly (each within 5 mm of where the joint's motion alone puts it), the belly follows the hips and spine and not the arms, and no triangle of the mesh stretches to more than twice its rest size; the joints match testdata/golden/rig-walk.pose.json at 1e-4 and frame 12 at 64x36 matches testdata/golden/rig-walk.png.
func TestRigRetargetWalk(t *testing.T) {
	dir := t.TempDir()
	rigged, _ := rigModel(t, dir, rigHuman)
	rest := loadRestScene(t, rigged)
	rp, rs := onlySkin(t, rest)

	animated := filepath.Join(dir, "human-walk.glb")
	if code, st, stderr := runCapture(t, "retarget", "-from", retargetKnight, "-clip", "Walk", "-to", rigged, "-o", animated, "-json"); code != ExitOK {
		t.Fatalf("retarget: exit %d\n%s\n%s", code, st, stderr)
	}
	sceneYAML := "version: 4\nname: Walk\nlayers:\n  - name: main\n    objects:\n      - id: cam\n        \"y\": 0.9\n        posZ: 2.8\n        camera:\n          fov: 40\n          current: true\n      - id: sun\n        \"y\": 3\n        rotX: -0.9\n        light:\n          kind: directional\n      - id: hero\n        model: human-walk.glb\n"
	writeTestFile(t, filepath.Join(dir, "walk.scene.yaml"), sceneYAML)
	cut := writeTestFile(t, filepath.Join(dir, "walk.cutscene.yaml"), "version: 2\nkind: timeline\nscene: walk.scene.yaml\nlength: 800ms\ntracks:\n  - id: walk\n    kind: animation\n    target: hero\n    clips:\n      - {start: 0s, duration: 800ms, gltfClip: Walk}\n")
	sc, ds, err := scene.Load(filepath.Join(dir, "walk.scene.yaml"), scene.LoadOptions{})
	if err != nil {
		t.Fatalf("load scene: %v %v", err, ds)
	}
	clip, ds, err := anim.Load(cut, sc, anim.Options{FPS: 30})
	if err != nil || clip == nil || diag.HasErrors(ds) {
		t.Fatalf("load cutscene: %v %v", err, ds)
	}
	clip.Pose(0)
	pp, ps := onlySkin(t, sc)
	if len(ps.Verts) != len(rs.Verts) {
		t.Fatalf("%d vertices posed, %d at rest", len(ps.Verts), len(rs.Verts))
	}

	lower := jointIndex(t, rp, "LeftLowerArm")
	var forearm, belly []int
	for v, p := range rs.Verts {
		if p[0] > 0.54 && p[0] < 0.64 && p[1] > 1.35 {
			forearm = append(forearm, v)
		}
		if math.Abs(p[0]) < 0.1 && p[1] > 1.05 && p[1] < 1.25 && p[2] > 0 {
			belly = append(belly, v)
		}
	}
	if len(forearm) < 8 || len(belly) < 8 {
		t.Fatalf("%d forearm and %d belly vertices", len(forearm), len(belly))
	}
	for _, v := range belly {
		for k, j := range rs.Joints[v] {
			if id := rp.Joints[j].ID; rs.Weights[v][k] > 0 && (strings.Contains(id, "Arm") || strings.Contains(id, "Hand")) {
				t.Errorf("belly vertex %v weighs %.3f on %s", rs.Verts[v], rs.Weights[v][k], id)
			}
		}
	}
	edge := func(vs [][3]float64, a, b int32) float64 {
		return math.Sqrt(sqDist3(vs[a], vs[b]))
	}

	names := slices.Clone(anim3d.HumanoidBones)
	var golden []rigPoseAt
	worstForearm, worstStretch, worstLimb, lowest := 0.0, 0.0, 0.0, 10.0
	// The arms past the armpits and the legs below the crotch.
	onLimb := func(p [3]float64) bool { return math.Abs(p[0]) > 0.25 || p[1] < 0.8 }
	for f := 0; f <= 24; f++ {
		at := time.Duration(f) * time.Second / 30
		clip.Pose(at)
		pp.Update()
		// Where the LeftLowerArm joint's motion from rest alone takes a rest point.
		rot := pp.JointRot[lower].Mul(rp.JointRot[lower].Conj())
		for _, v := range forearm {
			r := rs.Verts[v]
			off := math3d.Vec3{X: float32(r[0]) - rp.JointPos[lower].X, Y: float32(r[1]) - rp.JointPos[lower].Y, Z: float32(r[2]) - rp.JointPos[lower].Z}
			want := pp.JointPos[lower].Add(rot.RotateVec3(off))
			got := ps.Verts[v]
			worstForearm = math.Max(worstForearm, math.Sqrt(sqDist3(got, [3]float64{float64(want.X), float64(want.Y), float64(want.Z)})))
			lowest = math.Min(lowest, got[1])
		}
		for _, tr := range ps.Tris {
			for e := range 3 {
				a, b := tr[e], tr[(e+1)%3]
				l0 := edge(rs.Verts, a, b)
				if l0 < 1e-4 {
					continue
				}
				r := edge(ps.Verts, a, b) / l0
				worstStretch = math.Max(worstStretch, r)
				if onLimb(rs.Verts[a]) && onLimb(rs.Verts[b]) {
					worstLimb = math.Max(worstLimb, r)
				}
			}
		}
		if f%6 == 0 {
			pa := rigPoseAt{T: at.Seconds()}
			for _, n := range names {
				p := pp.JointPos[jointIndex(t, pp, n)]
				pa.Nodes = append(pa.Nodes, rigPoseNode{Name: n, Pos: [3]float32{p.X + 0, p.Y + 0, p.Z + 0}})
			}
			golden = append(golden, pa)
		}
	}
	if worstForearm > 0.005 {
		t.Errorf("a left forearm vertex strays %.4f m from where LeftLowerArm carries it", worstForearm)
	}
	if lowest > 1.3 {
		t.Errorf("the left forearm stays at y >= %.3f, so the T-pose arm never came down to the knight's", lowest)
	}
	// Dropping a T-pose arm by 80 degrees folds the armpit, where a few edges between the chest and the upper arm stretch to about three times their rest length under linear blend skinning; along the limbs nothing should stretch or tear.
	if worstStretch > 3.5 || worstLimb > 1.5 {
		t.Errorf("triangle edges stretch to %.2f times their rest length, %.2f along the limbs", worstStretch, worstLimb)
	}
	t.Logf("forearm error %.5f m, largest edge stretch %.3f, along the limbs %.3f", worstForearm, worstStretch, worstLimb)

	path := filepath.Join("testdata", "golden", "rig-walk.pose.json")
	if *update {
		data, err := json.Marshal(golden)
		if err != nil {
			t.Fatal(err)
		}
		// One line per frame keeps the file short and its diffs readable.
		data = []byte(strings.ReplaceAll(string(data), `},{"t"`, "},\n{\"t\"") + "\n")
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (go test ./internal/cli -run %s -update writes it)", err, t.Name())
	}
	var want []rigPoseAt
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	var bad []string
	for i := range min(len(want), len(golden)) {
		for j := range min(len(want[i].Nodes), len(golden[i].Nodes)) {
			g, w := golden[i].Nodes[j], want[i].Nodes[j]
			for k := range 3 {
				if g.Name != w.Name || math.Abs(float64(g.Pos[k]-w.Pos[k])) > poseTol {
					bad = append(bad, fmt.Sprintf("t=%v %s: %v, want %s %v", golden[i].T, g.Name, g.Pos, w.Name, w.Pos))
					break
				}
			}
		}
	}
	if len(want) != len(golden) || len(bad) > 0 {
		t.Errorf("pose differs from %s beyond %g (rerun with -update if intended):\n%s", path, poseTol, strings.Join(bad, "\n"))
	}

	png := filepath.Join(dir, "walk.png")
	if code, _, stderr := runCapture(t, "render", filepath.Join(dir, "walk.scene.yaml"), "-anim", cut, "-t", "0.4", "-size", "64x36", "-device", "cpu", "-o", png); code != ExitOK {
		t.Fatalf("render: exit %d, stderr %s", code, stderr)
	}
	got := readPNG(t, png)
	pixels := filepath.Join("testdata", "golden", "rig-walk.png")
	if *update {
		if err := gametest.WritePNG(pixels, got); err != nil {
			t.Fatal(err)
		}
	}
	gametest.AssertGoldenTolerant(t, pixels, got, pixelTolerance)
}

// checkInScene runs kiln check on a scene holding the model at path, which runs the skin checks a bare model file does not get, and returns its findings.
func checkInScene(t *testing.T, path string) []diag.Diagnostic {
	t.Helper()
	sc := writeTestFile(t, path+".scene.yaml", fmt.Sprintf("version: 4\nname: check\nlayers:\n  - name: main\n    objects:\n      - id: cam\n        \"y\": 1\n        posZ: 4\n        camera:\n          current: true\n      - id: sun\n        \"y\": 3\n        rotX: -0.9\n        light:\n          kind: directional\n      - id: m\n        model: %q\n", filepath.Base(path)))
	_, st, _ := runCapture(t, "check", sc, "-json")
	var r result
	decodeOne(t, st, &r)
	return r.Diagnostics
}

// zeroGLBWeights zeroes WEIGHTS_0 of every n-th vertex of each primitive of the GLB data, which must store them as floats, as a model with unweighted vertices would.
func zeroGLBWeights(t *testing.T, data []byte, n int) []byte {
	t.Helper()
	data = slices.Clone(data)
	jsonLen := int(binary.LittleEndian.Uint32(data[12:]))
	bin := data[20+jsonLen+8:]
	var doc struct {
		Meshes []struct {
			Primitives []struct {
				Attributes map[string]int `json:"attributes"`
			} `json:"primitives"`
		} `json:"meshes"`
		Accessors []struct {
			BufferView    int `json:"bufferView"`
			ByteOffset    int `json:"byteOffset"`
			ComponentType int `json:"componentType"`
			Count         int `json:"count"`
		} `json:"accessors"`
		BufferViews []struct {
			ByteOffset int `json:"byteOffset"`
			ByteStride int `json:"byteStride"`
		} `json:"bufferViews"`
	}
	if err := json.Unmarshal(data[20:20+jsonLen], &doc); err != nil {
		t.Fatal(err)
	}
	zeroed := 0
	for _, m := range doc.Meshes {
		for _, p := range m.Primitives {
			ai, ok := p.Attributes["WEIGHTS_0"]
			if !ok {
				continue
			}
			a := doc.Accessors[ai]
			if a.ComponentType != 5126 {
				t.Fatalf("WEIGHTS_0 has component type %d, want float", a.ComponentType)
			}
			bv := doc.BufferViews[a.BufferView]
			stride := max(bv.ByteStride, 16)
			for v := 0; v < a.Count; v += n {
				clear(bin[bv.ByteOffset+a.ByteOffset+v*stride:][:16])
				zeroed++
			}
		}
	}
	if zeroed == 0 {
		t.Fatal("no WEIGHTS_0 to zero")
	}
	return data
}

func sqDist3(a, b [3]float64) float64 {
	dx, dy, dz := a[0]-b[0], a[1]-b[1], a[2]-b[2]
	return dx*dx + dy*dy + dz*dz
}

// TestRigTurned rigs the humanoid stored Z-up facing -Y, as Blender writes it, with -up +z -front -y: the output stands along +Y facing +Z, with the joints of the upright mesh's rig, and -landmark takes the loaded model's frame.
func TestRigTurned(t *testing.T) {
	dir := t.TempDir()
	_, upright := rigModel(t, dir, rigHuman)

	src, err := os.Open(rigHuman)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	var b strings.Builder
	sc := bufio.NewScanner(src)
	for sc.Scan() {
		var x, y, z float64
		if n, _ := fmt.Sscanf(sc.Text(), "v %g %g %g", &x, &y, &z); n == 3 {
			// Canonical (x, y, z) stored Z-up facing -Y is (x, -z, y).
			fmt.Fprintf(&b, "v %g %g %g\n", x, -z+0, y)
			continue
		}
		b.WriteString(sc.Text() + "\n")
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	lying := writeTestFile(t, filepath.Join(dir, "lying.obj"), b.String())
	// The left elbow moved up 2 cm, which in the stored frame is +Z.
	_, turned := rigModel(t, dir, lying, "-up", "+z", "-front", "-y", "-landmark", "elbow.L=0.45,0,1.46")
	if !turned.Turned {
		t.Error("turned = false")
	}
	was := map[string]autorig.Landmark{}
	for _, l := range upright.Landmarks {
		was[l.Name] = autorig.Landmark{Name: l.Name, Pos: [3]float64(l.Pos)}
	}
	for _, l := range turned.Landmarks {
		p := [3]float64(l.Pos)
		if l.Name == "elbow.L" {
			if l.Source != autorig.Override || math.Sqrt(sqDist3(p, [3]float64{0.45, 1.46, 0})) > 1e-6 {
				t.Errorf("elbow.L = %+v, want the override at (0.45, 1.46, 0)", l)
			}
			continue
		}
		if d := math.Sqrt(sqDist3(p, was[l.Name].Pos)); d > 2*turned.VoxelSize {
			t.Errorf("%s at %v turned, %v upright (%.3f apart)", l.Name, p, was[l.Name].Pos, d)
		}
	}
}

// TestRigDiagnostics holds what kiln rig refuses and reports: a joint placed off the mesh with -landmark is skin-joint-outside, a mesh already skinned is rig-fit-failed, a bad flag or -body flags that do not go together are a usage error, and on a rigged skin with zeroed weights and with vertices shared by a hand and a foot kiln check's skin checks report skin-vertex-unweighted and skin-weight-bleed.
func TestRigDiagnostics(t *testing.T) {
	dir := t.TempDir()
	out, rr := rigModel(t, dir, rigHuman, "-landmark", "elbow.L=0.45,1.75,0")
	if !hasDiagCode(rr.Diagnostics, diag.CodeSkinJointOutside) {
		t.Errorf("diagnostics = %+v, want skin-joint-outside", rr.Diagnostics)
	}
	code, st, _ := runCapture(t, "rig", out, "-o", filepath.Join(dir, "twice.glb"), "-json")
	var again rigResult
	decodeOne(t, st, &again)
	if code == ExitOK || !hasDiagCode(again.Diagnostics, diag.CodeRigFitFailed) {
		t.Errorf("rigging a skinned model: exit %d, diagnostics %+v", code, again.Diagnostics)
	}
	for _, flags := range [][]string{{"-template", "biped"}, {"-template", "quadruped", "-landmark", "crotch=0,0,0"}, {"-landmark", "nose=0,0,0"}, {"-preview", "x.jpg"}, {"-view", "front"}, {"-up", "+y", "-front", "+y"}, {"-landmark", "elbow=0,0,0"}, {"-voxels", "8"}, {"-orient", "joint"}, {"-body", "-body-front", "f.png"}, {"-body-front", "f.png", "-body-back", "b.png"}, {"-body", "-body-overlay", "ov"}, {"-body", "-template", "quadruped"}} {
		if code, _, _ := runCapture(t, append([]string{"rig", rigHuman, "-o", filepath.Join(dir, "x.glb")}, flags...)...); code != ExitUsage {
			t.Errorf("rig %v: exit %d, want a usage error", flags, code)
		}
	}

	clean, _ := rigModel(t, t.TempDir(), rigHuman)
	sc := loadRestScene(t, clean)
	if ds := scene.SkinCheckDiagnostics(sc); len(ds) != 0 {
		t.Fatalf("clean rig: %+v", ds)
	}
	var hand, foot uint16
	for _, d := range sc.Built.Drawables {
		if d == nil || d.Skin == nil {
			continue
		}
		for i, j := range d.Skin.Joints {
			switch j.Name {
			case "LeftHand":
				hand = uint16(i)
			case "RightFoot":
				foot = uint16(i)
			}
		}
		for pi := range d.Parts {
			p := &d.Parts[pi]
			if p.Skin == nil {
				continue
			}
			for v := range p.Skin.Weights {
				if v%50 == 1 {
					p.Skin.Joints[v] = [4]uint16{hand, foot, 0, 0}
					p.Skin.Weights[v] = math3d.Vec4{X: 0.5, Y: 0.5}
				}
			}
		}
	}
	data, err := scene.EncodeGLBFull(sc.Built, nil)
	if err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(dir, "broken.glb")
	if err := os.WriteFile(broken, zeroGLBWeights(t, data, 50), 0o644); err != nil {
		t.Fatal(err)
	}
	ds := checkInScene(t, broken)
	for _, c := range []string{diag.CodeSkinVertexUnweighted, diag.CodeSkinWeightBleed} {
		if !hasDiagCode(ds, c) {
			t.Errorf("diagnostics = %+v, want %s", ds, c)
		}
	}
	for _, d := range ds {
		if d.Code == diag.CodeSkinWeightBleed && !(strings.Contains(d.Message, "LeftHand") && strings.Contains(d.Message, "RightFoot")) {
			t.Errorf("skin-weight-bleed names other joints: %s", d.Message)
		}
	}
}

// TestRigGoblin sculpts the goblin example's body, writes it as an unskinned OBJ and rigs it: every landmark is detected, the joints land within a few centimetres of the bones the sculpt places by hand, and the face, from the chin that hangs over its short neck to the brow, weighs at least 90% on Head, so the whole face turns with the head; and -chains hair adds no chains to its bald head.
func TestRigGoblin(t *testing.T) {
	if testing.Short() {
		t.Skip("sculpts the goblin")
	}
	dir := t.TempDir()
	obj := filepath.Join(dir, "goblin.obj")
	if code, st, stderr := runCapture(t, "sculpt", filepath.Join("..", "..", "examples", "goblin", "goblin_body.sculpt.yaml"), "-resolution", "64", "-target-tris", "6000", "-color-texture", "off", "-ao-map", "off", "-orm-map", "off", "-normal-map", "off", "-o", obj, "-json"); code != ExitOK {
		t.Fatalf("sculpt: exit %d\n%s\n%s", code, st, stderr)
	}
	rigged, rr := rigModel(t, dir, obj)
	for _, d := range rr.Diagnostics {
		if d.Severity != diag.Info {
			t.Errorf("diagnostic %+v", d)
		}
	}
	at := map[string]scene.Vec{}
	for _, l := range rr.Landmarks {
		at[l.Name] = l.Pos
		if l.Source != autorig.Detected {
			t.Errorf("%s is %s", l.Name, l.Source)
		}
	}
	// The sculpt's own bones, from goblin_body.sculpt.yaml.
	for _, w := range []struct {
		name    string
		x, y    float64
		tol     float64
		onlyTop bool
	}{
		{"hips", 0, 0.41, 0.03, true},
		{"chest", 0, 0.62, 0.03, true},
		{"neck", 0, 0.70, 0.03, true},
		{"head", 0, 0.76, 0.03, true},
		{"shoulder.L", 0.155, 0.64, 0.05, false},
		{"elbow.L", 0.252, 0.525, 0.05, false},
		{"wrist.L", 0.318, 0.432, 0.08, false},
		{"hip.L", 0.088, 0.37, 0.04, false},
		{"knee.L", 0.088, 0.23, 0.04, true},
		{"ankle.L", 0.088, 0.11, 0.03, true},
	} {
		p := at[w.name]
		d := math.Hypot(p[0]-w.x, p[1]-w.y)
		if w.onlyTop {
			d = math.Abs(p[1] - w.y)
		}
		if d > w.tol {
			t.Errorf("%s at (%.3f, %.3f), want within %g of (%g, %g)", w.name, p[0], p[1], w.tol, w.x, w.y)
		}
	}
	sp, ss := onlySkin(t, loadRestScene(t, rigged))
	head := jointIndex(t, sp, "Head")
	face := 0
	for v, p := range ss.Verts {
		// The front of the face from the chin (y = 0.706 to 0.778, z = 0.106), above its underside where it meets the throat, up past the grin (y = 0.785) to the brow, inside the ears.
		if p[2] < 0.1 || math.Abs(p[0]) > 0.06 || p[1] < 0.73 || p[1] > 0.9 {
			continue
		}
		face++
		w := float32(0)
		for k, j := range ss.Joints[v] {
			if int(j) == head {
				w += ss.Weights[v][k]
			}
		}
		if w < 0.9 {
			t.Errorf("face vertex %.3f weighs %.2f on Head", p, w)
		}
	}
	if face < 20 {
		t.Errorf("sampled %d face vertices", face)
	}

	// The goblin is bald: its big ears and the jowls under its chin, outside the skull's core, are not hair.
	if _, cr := rigModel(t, dir, obj, "-chains", "hair"); len(cr.Chains) != 0 {
		t.Errorf("-chains hair on the bald goblin fits %+v", cr.Chains)
	}
}

// TestQuadrupedBonesProfile checks that the quadruped template's bones are NSGo Game's quadruped profile: GuessProfileBoneMap maps every role to the bone of its name, with the same parent, and the tail bones, in order, to the Tail chain.
func TestQuadrupedBonesProfile(t *testing.T) {
	p, _ := anim3d.BuiltinBoneProfile(anim3d.ProfileQuadruped)
	var names []string
	parent := map[string]string{}
	for _, b := range autorig.QuadrupedBones {
		names = append(names, b.Name)
		parent[b.Name] = b.Parent
	}
	bm, missing := anim3d.GuessProfileBoneMap(p, names)
	if len(missing) != 0 {
		t.Errorf("GuessProfileBoneMap left %v unmapped", missing)
	}
	for _, r := range p.Roles {
		if bm.Bones[r.Name] != r.Name || parent[r.Name] != r.Parent {
			t.Errorf("role %s (parent %q) maps to %q, whose parent is %q", r.Name, r.Parent, bm.Bones[r.Name], parent[r.Name])
		}
	}
	if tail := bm.Chains["Tail"]; !slices.Equal(tail, []string{"Tail1", "Tail2", "Tail3"}) {
		t.Errorf("Tail chain %v", tail)
	}
}

// TestRigQuadruped rigs autorig's test dog with the quadruped template and previews its weights: all 26 bones weigh vertices and carry a preview colour, kiln check finds nothing wrong with the skin, the 64x36 side view matches testdata/golden/rig-quadruped-weights.png, and kiln render draws the rigged model with -shading weights.
func TestRigQuadruped(t *testing.T) {
	dir := t.TempDir()
	png := filepath.Join(dir, "weights.png")
	out, rr := rigModel(t, dir, filepath.Join("..", "autorig", "testdata", "dog.obj"), "-template", "quadruped", "-preview", png, "-size", "64x36", "-view", "right")
	if len(rr.Diagnostics) != 0 {
		t.Errorf("diagnostics = %+v", rr.Diagnostics)
	}
	if rr.Template != "quadruped" || rr.Preview != png || len(rr.Bones) != len(autorig.QuadrupedBones) || len(rr.Landmarks) != len(autorig.QuadrupedLandmarkNames) || rr.MaxInfluences > 4 {
		t.Fatalf("report = %+v", rr)
	}
	colors := map[string]bool{}
	for _, b := range rr.Bones {
		if b.Vertices == 0 || b.Color == "" || colors[b.Color] {
			t.Errorf("bone %s: %d vertices, colour %q", b.Name, b.Vertices, b.Color)
		}
		colors[b.Color] = true
	}
	if ds := checkInScene(t, out); len(ds) != 0 {
		t.Errorf("check: %+v", ds)
	}
	got := readPNG(t, png)
	pixels := filepath.Join("testdata", "golden", "rig-quadruped-weights.png")
	if *update {
		if err := gametest.WritePNG(pixels, got); err != nil {
			t.Fatal(err)
		}
	}
	gametest.AssertGoldenTolerant(t, pixels, got, pixelTolerance)

	if code, _, stderr := runCapture(t, "render", out, "-shading", "weights", "-size", "64x36", "-o", filepath.Join(dir, "render.png")); code != ExitOK {
		t.Fatalf("render -shading weights: exit %d, stderr %s", code, stderr)
	}
}

// TestRigChains rigs the clothed humanoid with -chains hair,skirt: the report lists eight skirt chains and five hair chains of three joints each, none beside the face, which an OBJ cannot mark, kiln check finds nothing wrong with the skin, though neighbouring skirt chains share the cloth between them, and still reports two feet made to share vertices; spring tracks swing a skirt chain and a hair chain from their roots to their tips; a model with a node named like a chain joint is refused with -chains but rigs without; and neither a skirt missing chains beside the hands nor hair cut away at the sides makes the chains either side of a gap count as bleeding into each other.
func TestRigChains(t *testing.T) {
	dir := t.TempDir()
	clothed := filepath.Join("..", "autorig", "testdata", "clothed.obj")
	out, rr := rigModel(t, dir, clothed, "-chains", "hair, skirt")
	if len(rr.Diagnostics) != 0 {
		t.Errorf("diagnostics = %+v", rr.Diagnostics)
	}
	count := map[string]int{}
	for _, c := range rr.Chains {
		count[c.Kind]++
		if len(c.Joints) != 3 {
			t.Errorf("chain %+v has %d joints", c, len(c.Joints))
		}
	}
	if count["skirt"] != 8 || count["hair"] != 5 || len(rr.Bones) != len(autorig.HumanoidBones)+3*13+8 || rr.Chains[0].Helper != "Skirt0_root" {
		t.Fatalf("chains %+v, %d bones", rr.Chains, len(rr.Bones))
	}
	if rr.Chains[0].Joints[0] != "Skirt0_0" || rr.Chains[8].Joints[2] != "Hair2_2" {
		t.Errorf("chains %+v, want Skirt0_0 first and Hair2_2 ending the first hair chain", rr.Chains)
	}
	if ds := checkInScene(t, out); len(ds) != 0 {
		t.Errorf("check: %+v", ds)
	}

	sc := loadRestScene(t, out)
	var left, right uint16
	for _, d := range sc.Built.Drawables {
		if d == nil || d.Skin == nil {
			continue
		}
		for i, j := range d.Skin.Joints {
			switch j.Name {
			case "LeftFoot":
				left = uint16(i)
			case "RightFoot":
				right = uint16(i)
			}
		}
		for pi := range d.Parts {
			if s := d.Parts[pi].Skin; s != nil {
				for v := range s.Weights {
					if v%50 == 1 {
						s.Joints[v] = [4]uint16{left, right, 0, 0}
						s.Weights[v] = math3d.Vec4{X: 0.5, Y: 0.5}
					}
				}
			}
		}
	}
	data, err := scene.EncodeGLBFull(sc.Built, nil)
	if err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(dir, "broken.glb")
	if err := os.WriteFile(broken, data, 0o644); err != nil {
		t.Fatal(err)
	}
	bled := false
	for _, d := range checkInScene(t, broken) {
		bled = bled || d.Code == diag.CodeSkinWeightBleed && strings.Contains(d.Message, "LeftFoot") && strings.Contains(d.Message, "RightFoot")
	}
	if !bled {
		t.Error("kiln check does not report the feet sharing vertices beside the skirt chains")
	}

	writeTestFile(t, filepath.Join(dir, "girl.scene.yaml"), fmt.Sprintf("version: 4\nname: Girl\nlayers:\n  - name: main\n    objects:\n      - id: cam\n        \"y\": 1\n        posZ: 4\n        camera:\n          current: true\n      - id: girl\n        model: %q\n", filepath.Base(out)))
	cut := writeTestFile(t, filepath.Join(dir, "swing.cutscene.yaml"), "version: 2\nkind: timeline\nscene: girl.scene.yaml\nlength: 1s\ntracks:\n  - id: skirt\n    kind: spring\n    root: girl/Skirt0_0\n    tip: girl/Skirt0_2\n    spring: {stiffness: 1.5, drag: 0.4, gravity: [0, -1, 0]}\n    clips:\n      - {start: 0s, duration: 1s}\n  - id: hair\n    kind: spring\n    root: girl/Hair2_0\n    tip: girl/Hair2_2\n    spring: {stiffness: 2, drag: 0.5, gravity: [0, -1, 0]}\n    clips:\n      - {start: 0s, duration: 1s}\n")
	code, st, _ := runCapture(t, "check", filepath.Join(dir, "girl.scene.yaml"), "-anim", cut, "-json")
	var checked checkResult
	decodeOne(t, st, &checked)
	for _, d := range checked.Diagnostics {
		if d.Severity == diag.Error {
			t.Errorf("spring check: %+v", d)
		}
	}
	if code != ExitOK {
		t.Errorf("spring check: exit %d", code)
	}

	data, err = os.ReadFile(clothed)
	if err != nil {
		t.Fatal(err)
	}
	clash := writeTestFile(t, filepath.Join(dir, "clash.obj"), "o Skirt0_0\n"+string(data))
	code, st, _ = runCapture(t, "rig", clash, "-chains", "skirt", "-o", filepath.Join(dir, "clash.glb"), "-json")
	var refused rigResult
	decodeOne(t, st, &refused)
	if code == ExitOK || !slices.ContainsFunc(refused.Diagnostics, func(d diag.Diagnostic) bool {
		return strings.Contains(d.Message, "Skirt0_0") && strings.Contains(d.Message, "rename the node")
	}) {
		t.Errorf("rig -chains skirt with a node named Skirt0_0: exit %d, diagnostics %+v", code, refused.Diagnostics)
	}
	rigModel(t, dir, clash)

	// noBleed rigs path with -chains kinds, wants a chain short of the full ring of kind, and wants neither kiln rig nor kiln check to report skin-weight-bleed most often between two chain joints. The layered humanoid's petticoat resting on the thighs still blends a leg with a skirt chain's middle, which is reported.
	chainPair := regexp.MustCompile(`most often (?:m/)?(?:Skirt|Hair)\d+_\d and (?:m/)?(?:Skirt|Hair)\d+_\d \(`)
	noBleed := func(path, kinds, kind string, full int) {
		t.Helper()
		out, rr := rigModel(t, dir, path, "-chains", kinds)
		n := 0
		for _, c := range rr.Chains {
			if c.Kind == kind {
				n++
			}
		}
		if n < 2 || n >= full {
			t.Errorf("%s: %d %s chains, want a ring with a gap", filepath.Base(path), n, kind)
		}
		for _, d := range append(rr.Diagnostics, checkInScene(t, out)...) {
			if d.Code == diag.CodeSkinWeightBleed && chainPair.MatchString(d.Message) {
				t.Errorf("%s: %+v", filepath.Base(path), d)
			}
		}
	}
	noBleed(filepath.Join("..", "autorig", "testdata", "layered.obj"), "skirt", "skirt", 8)
	src, err := os.ReadFile(filepath.Join("..", "autorig", "testdata", "clothed.sculpt.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	// The clothed humanoid with its side hair cut away, mirrored to both sides, so only the hair at the back hangs.
	backYAML := writeTestFile(t, filepath.Join(dir, "backhair.sculpt.yaml"), string(src)+"  - {group: hair, op: subtract, shape: box, pos: [0.2, 1.3, 0], size: [0.26, 0.6, 0.4]}\n")
	back := filepath.Join(dir, "backhair.obj")
	if code, st, stderr := runCapture(t, "sculpt", backYAML, "-target-tris", "5000", "-color-texture", "off", "-ao-map", "off", "-orm-map", "off", "-normal-map", "off", "-o", back, "-json"); code != ExitOK {
		t.Fatalf("sculpt: exit %d\n%s\n%s", code, st, stderr)
	}
	noBleed(back, "hair", "hair", 7)
}

func plainToonRigSource(t *testing.T, dir string) string {
	t.Helper()
	sc := loadRestScene(t, rigHuman)
	for _, d := range sc.Built.Drawables {
		for i := range d.Parts {
			d.Parts[i].Material.Name = "skin"
		}
	}
	data, err := scene.EncodeGLBFull(sc.Built, nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err = scene.WriteGLBToon(data, map[string]scene.ToonLook{"skin": {Part: "skin", Toon: scene.ToonBands{Bands: 3}}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "plain.glb")
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

// A template outfit can supply the first skirt on a model with no loose cloth of its own.
func TestRigOutfitSkirtChains(t *testing.T) {
	dir := t.TempDir()
	path := plainToonRigSource(t, dir)
	_, static := rigModel(t, dir, path, "-body", "-outfit", "skirt")
	if len(static.Chains) != 0 || static.SpringBones != nil {
		t.Fatal("skirt chains must be opt-in")
	}
	rig, r := rigModel(t, dir, path, "-body", "-outfit", "skirt", "-chains", "skirt")
	if len(r.Chains) != 8 || r.SpringBones == nil {
		t.Fatalf("got %d skirt chains, springs %t", len(r.Chains), r.SpringBones != nil)
	}
	if r.Body.Joints != len(r.Bones) || r.Body.Joints != static.Body.Joints+32 {
		t.Fatalf("body joints %d, reported bones %d, original %d", r.Body.Joints, len(r.Bones), static.Body.Joints)
	}
	code, run := clipOn(t, rig, "run", "-cadence", "180")
	if code != ExitOK || run.Springs == nil || run.Springs.Chains != 8 || run.Springs.Swing < .1 || run.Springs.SkirtHits != 0 {
		t.Fatalf("run: %d %s %+v", code, run.Error, run.Springs)
	}
	doc := loadDoc(t, rig)
	rot := keyedNodes(t, doc, "run")
	weighted := map[string]bool{}
	for _, p := range scene.SkinPoses(loadRestScene(t, rig)) {
		for _, s := range p.Surfaces {
			for v, js := range s.Joints {
				for i, j := range js {
					if s.Weights[v][i] > 0 {
						weighted[filepath.Base(p.Joints[j].ID)] = true
					}
				}
			}
		}
	}
	// The front helper lifts with the knees. A stationary rear helper needs no rotation channel.
	if !slices.Contains(rot, "Skirt0_root") {
		t.Fatal("missing thigh lift")
	}
	for _, ch := range r.Chains {
		if !slices.Contains(rot, ch.Joints[0]) || !weighted[ch.Joints[1]] {
			t.Fatalf("missing spring motion or skin weights on %+v", ch)
		}
	}
	checkSkirtRun(t, dir, rig, 30)
}

func checkSkirtRun(t *testing.T, dir, rig string, fps int) {
	t.Helper()
	scPath := writeTestFile(t, filepath.Join(dir, "run.scene.yaml"), fmt.Sprintf("version: 4\nname: Run\nlayers:\n  - name: main\n    objects:\n      - id: cam\n        posZ: 4\n        camera: {current: true}\n      - id: hero\n        model: %q\n", filepath.Base(rig)))
	cut := writeTestFile(t, filepath.Join(dir, "run.cutscene.yaml"), `version: 2
kind: timeline
scene: run.scene.yaml
length: 667ms
tracks:
  - id: play
    kind: animation
    target: hero
    clips:
      - {start: 0s, duration: 667ms, gltfClip: run}
`)
	code, out, msg := runCapture(t, "check", scPath, "-anim", cut, "-fps", fmt.Sprint(fps), "-anim-contacts", "-json")
	if code != ExitOK {
		t.Fatalf("check: %d %s", code, msg)
	}
	var checked checkResult
	decodeOne(t, out, &checked)
	if c := checked.AnimContacts; c == nil || c.Frames != fps*2/3 || len(c.SkinIntersections)+len(c.SkinCollapses) > 0 {
		t.Fatalf("skirt playback: %+v", c)
	}

}

func TestRigDressedJump(t *testing.T) {
	dir := t.TempDir()
	path := plainToonRigSource(t, dir)
	if code, _, _ := runCapture(t, "rig", path, "-compact-fingers"); code != ExitUsage {
		t.Fatalf("compact fingers without body: %d", code)
	}
	for _, compact := range []bool{false, true} {
		args := []string{"-body", "-outfit", "skirt", "-chains", "skirt"}
		if compact {
			args = append(args, "-compact-fingers")
		}
		rig, r := rigModel(t, dir, path, args...)
		if compact {
			for _, p := range scene.SkinPoses(loadRestScene(t, rig)) {
				names := map[string]bool{}
				for _, j := range p.Joints {
					names[filepath.Base(j.ID)] = true
				}
				for _, side := range []string{"Left", "Right"} {
					if !names[side+"ThumbMetacarpal"] || !names[side+"IndexProximal"] || names[side+"ThumbProximal"] || names[side+"IndexDistal"] {
						t.Fatalf("unexpected compact hand: %v", names)
					}
				}
				for _, s := range p.Surfaces {
					for v, js := range s.Joints {
						for i, j := range js {
							if s.Weights[v][i] == 0 {
								continue
							}
							for k, prev := range js[:i] {
								if j == prev && s.Weights[v][k] > 0 {
									t.Fatalf("duplicate influence %d at vertex %d", j, v)
								}
							}
						}
					}
				}
			}
			if r.Body.Joints != 64 || len(r.Bones) != 64 || len(r.Chains) != 8 {
				t.Fatalf("compact: %d joints, %d bones, %d chains", r.Body.Joints, len(r.Bones), len(r.Chains))
			}
			if code, _, msg := runCapture(t, "check", rig, "-max-bones", "64"); code != ExitOK {
				t.Fatalf("bone budget: %d %s", code, msg)
			}
		}
		code, jump := clipOn(t, rig, "jump", "-fps", "60")
		if code != ExitOK || jump.Springs == nil || jump.Springs.SkirtHits != 0 || jump.Gait.PlantError > 1e-5 {
			t.Fatalf("jump %d: %s %+v", code, jump.Error, jump.Springs)
		}
		dur := fmt.Sprintf("%gs", jump.Gait.Duration)
		scenePath := writeTestFile(t, filepath.Join(dir, "jump.scene.yaml"), fmt.Sprintf("version: 4\nname: Jump\nlayers:\n  - name: main\n    objects:\n      - id: cam\n        posZ: 4\n        camera: {current: true}\n      - id: hero\n        model: %q\n", filepath.Base(rig)))
		cut := writeTestFile(t, filepath.Join(dir, "jump.cutscene.yaml"), fmt.Sprintf(`version: 2
kind: timeline
scene: jump.scene.yaml
length: %[1]s
tracks:
  - id: play
    kind: animation
    target: hero
    clips:
      - {start: 0s, duration: %[1]s, gltfClip: jump}
`, dur))
		code, out, msg := runCapture(t, "check", scenePath, "-anim", cut, "-fps", "60", "-anim-contacts", "-json")
		if code != ExitOK {
			t.Fatalf("check: %d %s", code, msg)
		}
		var checked checkResult
		decodeOne(t, out, &checked)
		if c := checked.AnimContacts; c == nil || c.Frames < 60 || len(c.SkinCollapses)+len(c.SkinIntersections) > 0 {
			t.Fatalf("jump playback compact=%t: %+v", compact, c)
		}
	}
}

func TestRigCompactSkirt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join("..", "autorig", "testdata", "clothed.obj")
	if code, _, _ := runCapture(t, "rig", path, "-compact-hair", "-chains", "skirt"); code != ExitUsage {
		t.Fatalf("compact hair without hair chains: %d", code)
	}
	if code, _, _ := runCapture(t, "rig", path, "-compact-skirt", "-chains", "hair"); code != ExitUsage {
		t.Fatalf("compact skirt without skirt chains: %d", code)
	}
	// Separate the bob from the body so the skin mask leaves the five hair chains intact.
	sc := loadRestScene(t, path)
	for _, d := range sc.Built.Drawables {
		body := d.Parts[0]
		hair := body
		body.Material.Name, hair.Material.Name = "skin", "hair"
		hair.MeshID++
		hair.MaterialID++
		indices := body.Mesh.Indices
		body.Mesh.Indices, hair.Mesh.Indices = nil, nil
		for tri := range slices.Chunk(indices, 3) {
			dst := &body
			// The sculpt uses a 10 cm inner hair shell around the ellipsoid head.
			p := body.Mesh.Positions[tri[0]]
			if p.Y > 1.29 && (p.X*p.X+p.Z*p.Z > 0.095*0.095 || p.Y > 1.6) {
				dst = &hair
			}
			dst.Mesh.Indices = append(dst.Mesh.Indices, tri...)
		}
		d.Parts[0] = body
		d.Parts = append(d.Parts, hair)
	}
	data, err := scene.EncodeGLBFull(sc.Built, nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err = scene.WriteGLBToon(data, map[string]scene.ToonLook{"skin": {Part: "skin", Toon: scene.ToonBands{Bands: 3}}, "hair": {Part: "hair", Toon: scene.ToonBands{Bands: 3}}})
	if err != nil {
		t.Fatal(err)
	}
	bob := filepath.Join(dir, "bob.glb")
	if err := os.WriteFile(bob, data, 0644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		source      string
		extra       []string
		hair, bones int
	}{
		{path, nil, 5, len(autorig.HumanoidBones) + 31},
		{bob, []string{"-body", "-compact-fingers", "-outfit", "skirt"}, 7, 69},
		{bob, []string{"-body", "-compact-fingers", "-compact-hair", "-outfit", "skirt"}, 5, 63},
		{plainToonRigSource(t, dir), []string{"-body", "-compact-fingers", "-outfit", "skirt"}, 0, 48},
	} {
		flags := append([]string{"-compact-skirt", "-chains", "hair,skirt"}, tc.extra...)
		rig, r := rigModel(t, dir, tc.source, flags...)
		if len(r.Chains) != 4+tc.hair || len(r.Bones) != tc.bones || r.SpringBones == nil {
			t.Fatalf("got %d chains, %d bones, springs %t", len(r.Chains), len(r.Bones), r.SpringBones != nil)
		}
		if tc.bones == 63 {
			if code, _, msg := runCapture(t, "check", rig, "-max-bones", "64"); code != ExitOK {
				t.Fatalf("compact budget: %s", msg)
			}
		}
		var helpers []string
		for _, ch := range r.Chains {
			if ch.Kind == "skirt" {
				helpers = append(helpers, ch.Helper)
			}
		}
		if !slices.Equal(helpers, []string{"Skirt1_root", "Skirt3_root", "Skirt5_root", "Skirt7_root"}) {
			t.Fatalf("skirt helpers: %v", helpers)
		}
		if ds := checkInScene(t, rig); len(ds) != 0 {
			t.Errorf("check: %+v", ds)
		}
		code, run := clipOn(t, rig, "run", "-fps", "60")
		if code != ExitOK || run.Springs == nil || run.Springs.Chains != len(r.Chains) || (tc.source == bob && run.Springs.HairHits != 0) || run.Springs.Swing < .1 || run.Springs.SkirtHits != 0 {
			t.Fatalf("run %d: %s %+v", code, run.Error, run.Springs)
		}
		if tc.bones == 63 {
			checkSkirtRun(t, dir, rig, 60)
		}
	}
}

// TestRigBodyKeepSurface rigs a toon model with the template body's skeleton and weights but keeps its own surface: the joints the body adds (UpperChest, fingers, toes) join the skin and the skin's vertices take them, while no drawable, triangle or material is added or removed.
func TestRigBodyKeepSurface(t *testing.T) {
	dir := t.TempDir()
	path := plainToonRigSource(t, dir)
	rigged, base := rigModel(t, dir, path)
	plain := filepath.Join(dir, "plain-only.glb")
	if err := os.Rename(rigged, plain); err != nil {
		t.Fatal(err)
	}
	kept, r := rigModel(t, dir, path, "-body", "-body-keep-surface")
	if r.Body == nil || r.Body.Added == 0 || r.Body.Reweighted == 0 || r.Body.Quads != 0 || r.Body.Replaced != 0 || len(r.Bones) != len(base.Bones)+r.Body.Added {
		t.Fatalf("body %+v, bones %d from %d", r.Body, len(r.Bones), len(base.Bones))
	}
	tris := func(glb string) (n, parts int) {
		for _, d := range loadRestScene(t, glb).Built.Drawables {
			for _, p := range d.Parts {
				n += len(p.Mesh.Indices) / 3
				parts++
			}
		}
		return
	}
	a, ap := tris(plain)
	if b, bp := tris(kept); a != b || ap != bp {
		t.Fatalf("kept surface has %d triangles in %d parts, the plain rig %d in %d", b, bp, a, ap)
	}
	weighted := map[string]bool{}
	for _, p := range scene.SkinPoses(loadRestScene(t, kept)) {
		for _, s := range p.Surfaces {
			for v, js := range s.Joints {
				for i, j := range js {
					if s.Weights[v][i] > 0 {
						weighted[filepath.Base(p.Joints[j].ID)] = true
					}
				}
			}
		}
	}
	for _, j := range []string{"UpperChest", "LeftIndexProximal", "RightToes"} {
		if !weighted[j] {
			t.Errorf("no vertex weighs on %s; weighted %v", j, weighted)
		}
	}
	for _, flags := range [][]string{{"-body-keep-surface"}, {"-body", "-body-keep-surface", "-outfit", "skirt"}, {"-body", "-body-keep-surface", "-cloth-from", "mesh"}} {
		if code, _, _ := runCapture(t, append([]string{"rig", path, "-o", filepath.Join(dir, "bad.glb")}, flags...)...); code != ExitUsage {
			t.Errorf("rig %v: exit %d, want a usage error", flags, code)
		}
	}
}
