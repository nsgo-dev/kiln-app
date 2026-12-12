package cli

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/game/pkg/anim3d"
	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/math3d"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/anim"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

// retargetKnight is NSGo Game's CC0 knight (library/packs/cc0-adventurers/knight.gltf): a 12-bone humanoid standing with its arms down, whose bones carry the humanoid role names and whose Walk clip turns the spine, legs and upper arms and bobs the hips.
var retargetKnight = filepath.Join("testdata", "retarget", "knight.gltf")

// tposeHuman is a 13-bone sculpt humanoid in a T-pose, its bones named the Blender way (upperarm_l) and turned along themselves with orient: bone, its hips at 1.0 m against the knight's 0.9 m.
const tposeHuman = `version: 1
name: human
resolution: 24
smoothness: 0.03
skinBlend: 0.05
bones:
  - {name: hips, head: [0, 1.0, 0], tail: [0, 1.15, 0], orient: bone}
  - {name: spine, parent: hips, head: [0, 1.15, 0], tail: [0, 1.35, 0], orient: bone}
  - {name: chest, parent: spine, head: [0, 1.35, 0], tail: [0, 1.55, 0], orient: bone}
  - {name: neck, parent: chest, head: [0, 1.55, 0], tail: [0, 1.62, 0], orient: bone}
  - {name: head, parent: neck, head: [0, 1.62, 0], tail: [0, 1.85, 0], orient: bone}
  - {name: upperarm_l, parent: chest, head: [0.18, 1.5, 0], tail: [0.45, 1.5, 0], orient: bone}
  - {name: lowerarm_l, parent: upperarm_l, head: [0.45, 1.5, 0], tail: [0.7, 1.5, 0], orient: bone}
  - {name: upperarm_r, parent: chest, head: [-0.18, 1.5, 0], tail: [-0.45, 1.5, 0], orient: bone}
  - {name: lowerarm_r, parent: upperarm_r, head: [-0.45, 1.5, 0], tail: [-0.7, 1.5, 0], orient: bone}
  - {name: upperleg_l, parent: hips, head: [0.1, 0.95, 0], tail: [0.1, 0.5, 0], orient: bone}
  - {name: lowerleg_l, parent: upperleg_l, head: [0.1, 0.5, 0], tail: [0.1, 0.05, 0], orient: bone}
  - {name: upperleg_r, parent: hips, head: [-0.1, 0.95, 0], tail: [-0.1, 0.5, 0], orient: bone}
  - {name: lowerleg_r, parent: upperleg_r, head: [-0.1, 0.5, 0], tail: [-0.1, 0.05, 0], orient: bone}
primitives:
  - {shape: capsule, a: [0, 0.95, 0], b: [0, 1.55, 0], radius: 0.13, bone: spine}
  - {shape: sphere, pos: [0, 1.72, 0], radius: 0.11, bone: head}
  - {shape: capsule, a: [0.15, 1.5, 0], b: [0.45, 1.5, 0], radius: 0.045, bone: upperarm_l}
  - {shape: capsule, a: [0.45, 1.5, 0], b: [0.7, 1.5, 0], radius: 0.04, bone: lowerarm_l}
  - {shape: capsule, a: [-0.15, 1.5, 0], b: [-0.45, 1.5, 0], radius: 0.045, bone: upperarm_r}
  - {shape: capsule, a: [-0.45, 1.5, 0], b: [-0.7, 1.5, 0], radius: 0.04, bone: lowerarm_r}
  - {shape: capsule, a: [0.1, 0.95, 0], b: [0.1, 0.5, 0], radius: 0.06, bone: upperleg_l}
  - {shape: capsule, a: [0.1, 0.5, 0], b: [0.1, 0.05, 0], radius: 0.05, bone: lowerleg_l}
  - {shape: capsule, a: [-0.1, 0.95, 0], b: [-0.1, 0.5, 0], radius: 0.06, bone: upperleg_r}
  - {shape: capsule, a: [-0.1, 0.5, 0], b: [-0.1, 0.05, 0], radius: 0.05, bone: lowerleg_r}
`

// retargetPair is a mapped bone and the bone it points toward, by name on the knight and on the human.
var retargetPairs = []struct{ src, srcNext, dst, dstNext string }{
	{"Hips", "Spine", "hips", "spine"},
	{"Spine", "Chest", "spine", "chest"},
	{"Chest", "Head", "chest", "head"},
	{"LeftUpperArm", "LeftLowerArm", "upperarm_l", "lowerarm_l"},
	{"RightUpperArm", "RightLowerArm", "upperarm_r", "lowerarm_r"},
	{"LeftUpperLeg", "LeftLowerLeg", "upperleg_l", "lowerleg_l"},
	{"RightUpperLeg", "RightLowerLeg", "upperleg_r", "lowerleg_r"},
}

type retargetPoseNode struct {
	Name string     `json:"name"`
	Pos  [3]float32 `json:"pos"`
}

type retargetPoseAt struct {
	T     float64            `json:"t"`
	Nodes []retargetPoseNode `json:"nodes"`
}

// TestRetargetWalkOntoSculpt retargets the knight's Walk onto a T-pose sculpt humanoid and plays it with a cutscene's gltfClip: every mapped bone points the way the knight's bone points at each keyframe, though the rigs differ in rest pose, names, proportions and rest axes, the hips travel as the knight's do scaled by hip height, the role only the human has is reported, and the joints' world positions match testdata/golden/retarget-walk.pose.json at 1e-4.
func TestRetargetWalkOntoSculpt(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "human.sculpt.yaml")
	if err := os.WriteFile(src, []byte(tposeHuman), 0o644); err != nil {
		t.Fatal(err)
	}
	human := filepath.Join(dir, "human.glb")
	if code, st, stderr := runCapture(t, "sculpt", src, "-o", human, "-json"); code != ExitOK {
		t.Fatalf("sculpt human: exit %d\n%s\n%s", code, st, stderr)
	}
	out := filepath.Join(dir, "human-walk.glb")
	code, st, stderr := runCapture(t, "retarget", "-from", retargetKnight, "-clip", "Walk", "-to", human, "-o", out, "-json")
	if code != ExitOK {
		t.Fatalf("retarget: exit %d\n%s\n%s", code, st, stderr)
	}
	var rr retargetResult
	decodeOne(t, st, &rr)
	if len(rr.Bones) != 12 || len(rr.Clips) != 1 || rr.Clips[0].Name != "Walk" || rr.Clips[0].Frames != 25 {
		t.Fatalf("retarget report = %+v, want 12 bones and Walk in 25 frames", rr.RetargetReport)
	}
	if math.Abs(rr.HipScale-1.0/0.9) > 1e-5 {
		t.Errorf("hipScale = %v, want 1/0.9", rr.HipScale)
	}
	if !slices.Equal(rr.TargetOnly, []string{"Neck"}) || len(rr.SourceOnly) != 0 {
		t.Errorf("targetOnly = %v, sourceOnly = %v; want [Neck] and none", rr.TargetOnly, rr.SourceOnly)
	}
	if len(rr.Diagnostics) != 1 || rr.Diagnostics[0].Code != diag.CodeRetargetUnmapped || rr.Diagnostics[0].Severity != diag.Warning {
		t.Errorf("diagnostics = %+v, want one retarget-unmapped warning for Neck", rr.Diagnostics)
	}

	// The source's pose at each keyframe.
	kdoc, err := gltf.LoadFS(os.DirFS(filepath.Dir(retargetKnight)), filepath.Base(retargetKnight))
	if err != nil {
		t.Fatal(err)
	}
	if err := kdoc.ComputeWorldMatrices(); err != nil {
		t.Fatal(err)
	}
	kn := map[string]int{}
	for i, n := range kdoc.Nodes {
		kn[n.Name] = i
	}
	player, err := anim3d.NewPlayer(kdoc)
	if err != nil {
		t.Fatal(err)
	}
	player.SetLoop(false)
	if err := player.PlayByName("Walk"); err != nil {
		t.Fatal(err)
	}
	kpos := func(name string) math3d.Vec3 { return player.WorldTransform(kn[name]).TransformPoint(math3d.Vec3{}) }
	kHips0 := kdoc.Nodes[kn["Hips"]].WorldMatrix.TransformPoint(math3d.Vec3{})

	// The target played through a scene and a cutscene's gltfClip.
	if err := os.WriteFile(filepath.Join(dir, "walk.scene.yaml"), []byte("version: 4\nname: Walk\nlayers:\n  - name: main\n    objects:\n      - id: cam\n        \"y\": 1\n        posZ: 4\n        camera:\n          fov: 40\n          current: true\n      - id: sun\n        \"y\": 3\n        rotX: -0.9\n        light:\n          kind: directional\n      - id: hero\n        model: human-walk.glb\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cut := filepath.Join(dir, "walk.cutscene.yaml")
	if err := os.WriteFile(cut, []byte("version: 2\nkind: timeline\nscene: walk.scene.yaml\nlength: 800ms\ntracks:\n  - id: walk\n    kind: animation\n    target: hero\n    clips:\n      - {start: 0s, duration: 800ms, gltfClip: Walk}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sc, ds, err := scene.Load(filepath.Join(dir, "walk.scene.yaml"), scene.LoadOptions{})
	if err != nil {
		t.Fatalf("load scene: %v %v", err, ds)
	}
	clip, ds, err := anim.Load(cut, sc, anim.Options{FPS: 30})
	if err != nil || clip == nil || diag.HasErrors(ds) {
		t.Fatalf("load cutscene: %v %v", err, ds)
	}
	mdl := sc.Built.Models["hero"]
	hn := map[string]int{}
	for i, n := range mdl.Doc.Nodes {
		hn[n.Name] = i
	}
	hpos := func(name string) math3d.Vec3 { return mdl.Nodes[hn[name]].WorldMatrix().TransformPoint(math3d.Vec3{}) }
	clip.Pose(0)
	hHips0 := math3d.Vec3{Y: 1.0}

	var golden []retargetPoseAt
	moved := false
	for f := 0; f <= 24; f++ {
		at := time.Duration(f) * time.Second / 30
		player.Seek(at)
		clip.Pose(at)
		for _, p := range retargetPairs {
			ds := kpos(p.srcNext).Sub(kpos(p.src)).Norm()
			dt := hpos(p.dstNext).Sub(hpos(p.dst)).Norm()
			if ang := math.Acos(math.Min(1, float64(ds.Dot(dt)))); ang > 2e-3 {
				t.Errorf("t=%v: %s points %v, the knight's %s %v (%.4f rad apart)", at, p.dst, dt, p.src, ds, ang)
			}
		}
		want := hHips0.Add(kpos("Hips").Sub(kHips0).Scale(float32(1.0 / 0.9)))
		if got := hpos("hips"); !got.ApproxEqual(want, 1e-4) {
			t.Errorf("t=%v: hips at %v, want %v", at, got, want)
		}
		if hand := hpos("lowerarm_l"); hand.Y < 1.3 && f == 0 {
			moved = true
		}
		if f%6 == 0 {
			pa := retargetPoseAt{T: at.Seconds()}
			for _, name := range []string{"hips", "spine", "chest", "neck", "head", "upperarm_l", "lowerarm_l", "upperarm_r", "lowerarm_r", "upperleg_l", "lowerleg_l", "upperleg_r", "lowerleg_r"} {
				p := hpos(name)
				pa.Nodes = append(pa.Nodes, retargetPoseNode{Name: name, Pos: [3]float32{p.X + 0, p.Y + 0, p.Z + 0}})
			}
			golden = append(golden, pa)
		}
	}
	if !moved {
		t.Errorf("the T-pose arms did not come down to the knight's at the start of the walk")
	}

	assertPoseGolden(t, filepath.Join("testdata", "golden", "retarget-walk.pose.json"), golden)
}

// assertPoseGolden compares the joint positions in golden with the pose file at path within poseTol, writing the file first under -update.
func assertPoseGolden(t *testing.T, path string, golden []retargetPoseAt) {
	t.Helper()
	if *update {
		// One line per joint keeps the file short and its diffs readable.
		var b strings.Builder
		b.WriteString("[\n")
		for i, pa := range golden {
			fmt.Fprintf(&b, "  {\"t\": %v, \"nodes\": [\n", pa.T)
			for j, n := range pa.Nodes {
				line, err := json.Marshal(n)
				if err != nil {
					t.Fatal(err)
				}
				b.WriteString("    " + string(line))
				if j < len(pa.Nodes)-1 {
					b.WriteByte(',')
				}
				b.WriteByte('\n')
			}
			b.WriteString("  ]}")
			if i < len(golden)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString("]\n")
		if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (go test ./internal/cli -run %s -update writes it)", err, t.Name())
	}
	var want []retargetPoseAt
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
}

// TestRetargetErrors holds the refusals: a clip the source lacks lists the ones it has, a bone map naming a bone the model lacks says so, and a malformed bone map is a parse diagnostic.
func TestRetargetErrors(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "human.sculpt.yaml")
	if err := os.WriteFile(src, []byte(tposeHuman), 0o644); err != nil {
		t.Fatal(err)
	}
	human := filepath.Join(dir, "human.glb")
	if code, _, stderr := runCapture(t, "sculpt", src, "-o", human); code != ExitOK {
		t.Fatalf("sculpt human: exit %d\n%s", code, stderr)
	}
	run := func(args ...string) (int, retargetResult) {
		t.Helper()
		code, st, _ := runCapture(t, append([]string{"retarget", "-from", retargetKnight, "-to", human, "-o", filepath.Join(dir, "out.glb"), "-json"}, args...)...)
		var rr retargetResult
		decodeOne(t, st, &rr)
		return code, rr
	}
	if code, rr := run("-clip", "Moonwalk"); code == ExitOK || !strings.Contains(rr.Error, `no clip [Moonwalk]`) || !strings.Contains(rr.Error, "Walk") {
		t.Errorf("-clip Moonwalk: exit %d, error %q; want the clips it has", code, rr.Error)
	}
	bm := filepath.Join(dir, "human.bonemap.yaml")
	if err := os.WriteFile(bm, []byte("type: boneMap\nversion: 1\nprofile: humanoid\nbones:\n  Hips: pelvis\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, rr := run("-map", bm); code == ExitOK || !strings.Contains(rr.Error, `"pelvis"`) {
		t.Errorf("-map naming pelvis: exit %d, error %q; want the missing bone named", code, rr.Error)
	}
	if err := os.WriteFile(bm, []byte("type: boneMap\nversion: 1\nprofile: humanoid\nbone:\n  Hips: hips\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, rr := run("-map", bm); code == ExitOK || len(rr.Diagnostics) != 1 || rr.Diagnostics[0].Line != 4 || rr.Diagnostics[0].File != bm {
		t.Errorf("-map with a misspelt key: exit %d, diagnostics %+v; want a parse error on line 4", code, rr.Diagnostics)
	}

	// The written clips replace a clip of the same name already in the target, and keep the others.
	out := filepath.Join(dir, "out.glb")
	if code, _ := run("-clip", "Walk,Idle"); code != ExitOK {
		t.Fatalf("retarget Walk,Idle: exit %d", code)
	}
	code, st, _ := runCapture(t, "retarget", "-from", retargetKnight, "-to", out, "-clip", "Walk", "-o", filepath.Join(dir, "again.glb"), "-json")
	var rr retargetResult
	decodeOne(t, st, &rr)
	if code != ExitOK || !slices.Equal(rr.Replaced, []string{"Walk"}) {
		t.Fatalf("retarget onto its own output: exit %d, replaced %v, error %s %v", code, rr.Replaced, rr.Error, rr.Diagnostics)
	}
	doc, err := gltf.LoadFS(os.DirFS(dir), "again.glb")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, a := range doc.Animations {
		names = append(names, a.Name)
	}
	if !slices.Equal(names, []string{"Idle", "Walk"}) {
		t.Errorf("animations = %v, want [Idle Walk]", names)
	}
}

// TestRetargetWithoutHips holds a target bone map without Hips: the other roles carry over, and the hips get no translation channel, so no root motion.
func TestRetargetWithoutHips(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "human.sculpt.yaml")
	if err := os.WriteFile(src, []byte(tposeHuman), 0o644); err != nil {
		t.Fatal(err)
	}
	human := filepath.Join(dir, "human.glb")
	if code, _, stderr := runCapture(t, "sculpt", src, "-o", human); code != ExitOK {
		t.Fatalf("sculpt human: exit %d\n%s", code, stderr)
	}
	bm := filepath.Join(dir, "upper.bonemap.yaml")
	if err := os.WriteFile(bm, []byte("type: boneMap\nversion: 1\nprofile: humanoid\nbones:\n  Spine: spine\n  Chest: chest\n  Head: head\n  LeftUpperArm: upperarm_l\n  LeftLowerArm: lowerarm_l\n  RightUpperArm: upperarm_r\n  RightLowerArm: lowerarm_r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "upper.glb")
	code, st, stderr := runCapture(t, "retarget", "-from", retargetKnight, "-clip", "Walk", "-to", human, "-map", bm, "-o", out, "-json")
	if code != ExitOK {
		t.Fatalf("retarget: exit %d\n%s\n%s", code, st, stderr)
	}
	var rr retargetResult
	decodeOne(t, st, &rr)
	if len(rr.Bones) != 7 || rr.HipScale != 1 || !slices.Contains(rr.SourceOnly, "Hips") {
		t.Fatalf("report = %+v, want 7 bones, hipScale 1 and Hips source-only", rr.RetargetReport)
	}
	doc, err := gltf.LoadFS(os.DirFS(dir), "upper.glb")
	if err != nil {
		t.Fatal(err)
	}
	var walk *gltf.Animation
	for i := range doc.Animations {
		if doc.Animations[i].Name == "Walk" {
			walk = &doc.Animations[i]
		}
	}
	if walk == nil || len(walk.Channels) != 7 {
		t.Fatalf("Walk = %+v, want 7 channels", walk)
	}
	for _, ch := range walk.Channels {
		if ch.Path != gltf.PathRotation {
			t.Errorf("channel on node %d animates %s, want rotations only", ch.TargetNode, ch.Path)
		}
	}
}

// mixamoHuman is tposeHuman with Mixamo's bone names, Spine2 standing in for the chest.
var mixamoHuman = strings.NewReplacer(
	"name: hips", "name: 'mixamorig:Hips'", "parent: hips", "parent: 'mixamorig:Hips'",
	"name: spine", "name: 'mixamorig:Spine'", "parent: spine", "parent: 'mixamorig:Spine'",
	"name: chest", "name: 'mixamorig:Spine2'", "parent: chest", "parent: 'mixamorig:Spine2'",
	"name: neck", "name: 'mixamorig:Neck'", "parent: neck", "parent: 'mixamorig:Neck'",
	"name: head", "name: 'mixamorig:Head'",
	"name: upperarm_l", "name: 'mixamorig:LeftArm'", "parent: upperarm_l", "parent: 'mixamorig:LeftArm'",
	"name: lowerarm_l", "name: 'mixamorig:LeftForeArm'",
	"name: upperarm_r", "name: 'mixamorig:RightArm'", "parent: upperarm_r", "parent: 'mixamorig:RightArm'",
	"name: lowerarm_r", "name: 'mixamorig:RightForeArm'",
	"name: upperleg_l", "name: 'mixamorig:LeftUpLeg'", "parent: upperleg_l", "parent: 'mixamorig:LeftUpLeg'",
	"name: lowerleg_l", "name: 'mixamorig:LeftLeg'",
	"name: upperleg_r", "name: 'mixamorig:RightUpLeg'", "parent: upperleg_r", "parent: 'mixamorig:RightUpLeg'",
	"name: lowerleg_r", "name: 'mixamorig:RightLeg'",
	"bone: spine", "bone: 'mixamorig:Spine'", "bone: head", "bone: 'mixamorig:Head'",
	"bone: upperarm_l", "bone: 'mixamorig:LeftArm'", "bone: lowerarm_l", "bone: 'mixamorig:LeftForeArm'",
	"bone: upperarm_r", "bone: 'mixamorig:RightArm'", "bone: lowerarm_r", "bone: 'mixamorig:RightForeArm'",
	"bone: upperleg_l", "bone: 'mixamorig:LeftUpLeg'", "bone: lowerleg_l", "bone: 'mixamorig:LeftLeg'",
	"bone: upperleg_r", "bone: 'mixamorig:RightUpLeg'", "bone: lowerleg_r", "bone: 'mixamorig:RightLeg'",
).Replace(tposeHuman)

// TestRetargetMixamoOntoSkinnedTemplate carries a Mixamo-named walk onto kiln init's skinned template with guessed maps on both sides, so the hips, arms and legs all carry over, and holds that moved bones a bone map leaves out, whether the target lacks their role or the source gives them none, are a retarget-dropped-channel warning rather than a silent loss.
func TestRetargetMixamoOntoSkinnedTemplate(t *testing.T) {
	dir := t.TempDir()
	if code, st, stderr := runCapture(t, "init", dir, "-template", "skinned", "-json"); code != ExitOK {
		t.Fatalf("init: exit %d\n%s\n%s", code, st, stderr)
	}
	rig := filepath.Join(dir, "rig.glb")
	if code, st, stderr := runCapture(t, "sculpt", filepath.Join(dir, "rig.sculpt.yaml"), "-o", rig, "-json"); code != ExitOK {
		t.Fatalf("sculpt rig: exit %d\n%s\n%s", code, st, stderr)
	}
	sculpt := filepath.Join(dir, "mixamo.sculpt.yaml")
	if err := os.WriteFile(sculpt, []byte(mixamoHuman), 0o644); err != nil {
		t.Fatal(err)
	}
	mixamo := filepath.Join(dir, "mixamo.glb")
	if code, st, stderr := runCapture(t, "sculpt", sculpt, "-o", mixamo, "-json"); code != ExitOK {
		t.Fatalf("sculpt mixamo: exit %d\n%s\n%s", code, st, stderr)
	}
	// The Mixamo-named source gets the knight's walk through an explicit map, so only the second step guesses.
	full := filepath.Join(dir, "mixamo.bonemap.yaml")
	if err := os.WriteFile(full, []byte("type: boneMap\nversion: 1\nprofile: humanoid\nbones:\n  Hips: 'mixamorig:Hips'\n  Spine: 'mixamorig:Spine'\n  Chest: 'mixamorig:Spine2'\n  Neck: 'mixamorig:Neck'\n  Head: 'mixamorig:Head'\n  LeftUpperArm: 'mixamorig:LeftArm'\n  LeftLowerArm: 'mixamorig:LeftForeArm'\n  RightUpperArm: 'mixamorig:RightArm'\n  RightLowerArm: 'mixamorig:RightForeArm'\n  LeftUpperLeg: 'mixamorig:LeftUpLeg'\n  LeftLowerLeg: 'mixamorig:LeftLeg'\n  RightUpperLeg: 'mixamorig:RightUpLeg'\n  RightLowerLeg: 'mixamorig:RightLeg'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	walk := filepath.Join(dir, "mixamo-walk.glb")
	if code, st, stderr := runCapture(t, "retarget", "-from", retargetKnight, "-clip", "Walk", "-to", mixamo, "-map", full, "-o", walk, "-json"); code != ExitOK {
		t.Fatalf("retarget onto mixamo: exit %d\n%s\n%s", code, st, stderr)
	}

	run := func(args ...string) retargetResult {
		t.Helper()
		code, st, stderr := runCapture(t, append([]string{"retarget", "-from", walk, "-to", rig, "-o", filepath.Join(dir, "out.glb"), "-json"}, args...)...)
		if code != ExitOK {
			t.Fatalf("retarget %v: exit %d\n%s\n%s", args, code, st, stderr)
		}
		var rr retargetResult
		decodeOne(t, st, &rr)
		return rr
	}
	dropped := func(rr retargetResult) (*diag.Diagnostic, map[string]string) {
		roles := map[string]string{}
		for _, d := range rr.Dropped {
			roles[d.Bone] = d.Role
		}
		for i, d := range rr.Diagnostics {
			if d.Code == diag.CodeRetargetDropped {
				return &rr.Diagnostics[i], roles
			}
		}
		return nil, roles
	}

	rr := run()
	carried := map[string]string{}
	for _, b := range rr.Bones {
		carried[b.Role] = b.Source + " -> " + b.Target
	}
	for role, want := range map[string]string{
		"Hips":          "mixamorig:Hips -> pelvis",
		"Spine":         "mixamorig:Spine -> spine",
		"Head":          "mixamorig:Head -> head",
		"LeftUpperArm":  "mixamorig:LeftArm -> upperarm_l",
		"RightUpperArm": "mixamorig:RightArm -> upperarm_r",
		"LeftUpperLeg":  "mixamorig:LeftUpLeg -> thigh_l",
		"LeftLowerLeg":  "mixamorig:LeftLeg -> shin_l",
		"RightUpperLeg": "mixamorig:RightUpLeg -> thigh_r",
		"RightLowerLeg": "mixamorig:RightLeg -> shin_r",
	} {
		if carried[role] != want {
			t.Errorf("%s carried as %q, want %q", role, carried[role], want)
		}
	}
	if d, _ := dropped(rr); d != nil || len(rr.Dropped) != 0 {
		t.Errorf("dropped %+v, diagnostic %+v; the walk moves only bones both rigs map", rr.Dropped, d)
	}

	// A target map without the legs drops the moved leg bones, naming the roles the target lacks.
	noLegs := filepath.Join(dir, "rig.bonemap.yaml")
	if err := os.WriteFile(noLegs, []byte("type: boneMap\nversion: 1\nprofile: humanoid\nbones:\n  Hips: pelvis\n  Spine: spine\n  Head: head\n  LeftUpperArm: upperarm_l\n  RightUpperArm: upperarm_r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rr = run("-map", noLegs)
	d, roles := dropped(rr)
	if d == nil || d.Severity != diag.Warning || d.File != walk {
		t.Fatalf("diagnostics = %+v, want a retarget-dropped-channel warning on the source", rr.Diagnostics)
	}
	for bone, role := range map[string]string{"mixamorig:LeftUpLeg": "LeftUpperLeg", "mixamorig:RightLeg": "RightLowerLeg"} {
		if got, ok := roles[bone]; !ok || got != role {
			t.Errorf("dropped %s = %q (listed %v), want role %s; dropped %+v", bone, got, ok, role, rr.Dropped)
		}
		if !strings.Contains(d.Message, bone+" ("+role+")") {
			t.Errorf("message %q does not list %s", d.Message, bone)
		}
	}
	if _, ok := roles["mixamorig:Hips"]; ok {
		t.Errorf("mixamorig:Hips reported dropped though it carried over: %+v", rr.Dropped)
	}
	if slices.ContainsFunc(rr.Diagnostics, func(d diag.Diagnostic) bool { return d.Code == diag.CodeRetargetUnmapped && d.File == walk }) {
		t.Errorf("diagnostics = %+v; a source-only role is reported as a dropped channel, not also as retarget-unmapped", rr.Diagnostics)
	}

	// A source map that leaves the legs out drops their motion as bones with no role.
	upper := filepath.Join(dir, "upper.bonemap.yaml")
	if err := os.WriteFile(upper, []byte("type: boneMap\nversion: 1\nprofile: humanoid\nbones:\n  Hips: 'mixamorig:Hips'\n  Spine: 'mixamorig:Spine'\n  Head: 'mixamorig:Head'\n  LeftUpperArm: 'mixamorig:LeftArm'\n  RightUpperArm: 'mixamorig:RightArm'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rr = run("-from-map", upper)
	d, roles = dropped(rr)
	if d == nil {
		t.Fatalf("diagnostics = %+v, want retarget-dropped-channel", rr.Diagnostics)
	}
	for _, bone := range []string{"mixamorig:LeftUpLeg", "mixamorig:LeftLeg", "mixamorig:RightUpLeg", "mixamorig:RightLeg"} {
		if role, ok := roles[bone]; !ok || role != "" {
			t.Errorf("dropped %s = %q (listed %v), want no role; dropped %+v", bone, role, ok, rr.Dropped)
		}
	}
	if !strings.Contains(d.Message, "with no humanoid role: ") || !strings.Contains(d.Fix, "-from-map") {
		t.Errorf("diagnostic = %+v, want the no-role bones listed and a -from-map fix", d)
	}
}

func TestRetargetChannels(t *testing.T) {
	dir, _ := faceClipRig(t)
	src := filepath.Join(dir, "rig.glb")
	clipRun(t, dir, "walk", "-cycles", "2", "-cadence", "120")
	target := clipRig(t)
	file := filepath.Join(target, "rig.sculpt.yaml")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, file, strings.Replace(string(data), "shape: sphere, pos: [0, 1.6", "name: face, shape: sphere, pos: [0, 1.6", 1)+`
shapes:
  - name: jawOpen
    primitives:
      face: {move: [0, -0.02, 0]}
  - name: smile
    primitives:
      face: {move: [0, 0.01, 0]}
  - name: blinkLeft
    primitives:
      face: {move: [0.02, 0, 0]}
`)
	dst := filepath.Join(target, "rig.glb")
	if code, _, msg := runCapture(t, "sculpt", file, "-o", dst); code != ExitOK {
		t.Fatal(msg)
	}
	code, st, msg := runCapture(t, "retarget", "-from", src, "-to", dst, "-o", dst, "-fps", "12", "-json")
	if code != ExitOK {
		t.Fatalf("%s %s", st, msg)
	}
	var report retargetResult
	decodeOne(t, st, &report)
	if len(report.Clips) != 2 || report.Clips[0].MorphTargets != 2 || report.Clips[1].Events != 4 {
		t.Errorf("channel counts: %+v", report.Clips)
	}
	got := clipEvents(t, target, "walk")
	if len(got) != 4 {
		t.Errorf("lost foot strikes: %+v", got)
	}
	for i, e := range got {
		if e.Name != "footstep" || e.Time != float32(i)*.5 || e.Payload != []string{"left", "right"}[i%2] {
			t.Fatalf("step %d: %+v", i, e)
		}
	}
	doc := loadGLBDoc(t, dst)
	node := slices.IndexFunc(doc.Nodes, func(n gltf.Node) bool { return n.Mesh >= 0 })
	ai := slices.IndexFunc(doc.Animations, func(a gltf.Animation) bool { return a.Name == "face" })
	if ai < 0 {
		t.Fatal("lost facial clip")
	}
	for i, want := range [][]float32{{.1, 0, .5}, {.2, 0, 1}, {.6, 0, .5}, {1, 0, 0}} {
		at := float32(i+1) / 4
		values, ok := gltf.SampleMorphWeights(doc.Animations[ai], node, at, nil)
		if !ok || !slices.EqualFunc(values, want, func(a, b float32) bool { return math.Abs(float64(a-b)) < 1e-5 }) {
			t.Fatalf("at %g got %v, want %v", at, values, want)
		}
	}
}
