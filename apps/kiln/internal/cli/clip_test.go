package cli

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/game/pkg/anim3d"
	"github.com/nsgo-dev/game/pkg/gametest"
	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/scenemodel"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/anim"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

// clipJoints are the joints of kiln init -template skinned's rig.
var clipJoints = []string{"pelvis", "spine", "head", "upperarm_l", "upperarm_r", "thigh_l", "shin_l", "foot_l", "thigh_r", "shin_r", "foot_r"}

// clipRig scaffolds kiln init -template skinned in a temporary directory and builds its rig.glb there, returning the directory.
func clipRig(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if code, _, stderr := runCapture(t, "init", "-template", "skinned", dir); code != ExitOK {
		t.Fatalf("init: exit %d\n%s", code, stderr)
	}
	if code, _, stderr := runCapture(t, "sculpt", filepath.Join(dir, "rig.sculpt.yaml"), "-o", filepath.Join(dir, "rig.glb")); code != ExitOK {
		t.Fatalf("sculpt: exit %d\n%s", code, stderr)
	}
	return dir
}

// clipRun runs kiln clip with args on the template's rig.glb, writing it in place, and returns its report.
func clipRun(t *testing.T, dir string, args ...string) clipResult {
	t.Helper()
	rig := filepath.Join(dir, "rig.glb")
	code, st, stderr := runCapture(t, append(append([]string{"clip"}, args...), "-o", rig, "-json", rig)...)
	var r clipResult
	decodeOne(t, st, &r)
	if code != ExitOK {
		t.Fatalf("clip %v: exit %d %s\n%s", args, code, r.Error, stderr)
	}
	return r
}

// playClip writes a cutscene playing the rig's clip on the template scene's hero for length and loads both, returning the cutscene path, the scene and the bound cutscene.
func playClip(t *testing.T, dir, clip string, length time.Duration) (string, *scene.Scene, *anim.Clip) {
	t.Helper()
	cut := filepath.Join(dir, clip+".cutscene.yaml")
	body := fmt.Sprintf("version: 2\nkind: timeline\nscene: skinned.scene.yaml\nlength: %s\ntracks:\n  - id: play\n    kind: animation\n    target: hero\n    clips:\n      - {start: 0s, duration: %s, gltfClip: %s}\n", length, length, clip)
	writeTestFile(t, cut, body)
	sc, ds, err := scene.Load(filepath.Join(dir, "skinned.scene.yaml"), scene.LoadOptions{})
	if err != nil {
		t.Fatalf("load scene: %v %v", err, ds)
	}
	c, ds, err := anim.Load(cut, sc, anim.Options{FPS: 30})
	if err != nil || c == nil || diag.HasErrors(ds) {
		t.Fatalf("load cutscene: %v %v", err, ds)
	}
	return cut, sc, c
}

// heroJoints returns the world position of each of the hero model's joints in its current pose.
func heroJoints(sc *scene.Scene) map[string]math3d.Vec3 {
	mdl := sc.Built.Models["hero"]
	out := map[string]math3d.Vec3{}
	for i, n := range mdl.Doc.Nodes {
		if slices.Contains(clipJoints, n.Name) {
			out[n.Name] = mdl.Nodes[i].WorldMatrix().TransformPoint(math3d.Vec3{})
		}
	}
	return out
}

// groundContact poses every frame of c and returns how far a vertex of the hero's skin within 5 mm of the ground drifts horizontally while it stays there, and the lowest any vertex goes.
func groundContact(t *testing.T, sc *scene.Scene, c *anim.Clip) (slip, low float64) {
	t.Helper()
	type plant struct{ x, z float64 }
	planted := map[int]plant{}
	nverts := -1
	low = math.Inf(1)
	for n := 1; n <= c.Frames; n++ {
		c.Pose(c.Time(n))
		var verts [][3]float64
		for _, m := range scene.WorldMeshes(sc) {
			if m.Object == "hero" {
				verts = m.Verts
			}
		}
		if len(verts) != nverts {
			planted, nverts = map[int]plant{}, len(verts)
		}
		next := map[int]plant{}
		for i, v := range verts {
			low = min(low, v[1])
			if math.Abs(v[1]) > 5e-3 {
				continue
			}
			p, ok := planted[i]
			if !ok {
				p = plant{v[0], v[2]}
			}
			slip = max(slip, math.Hypot(v[0]-p.x, v[2]-p.z))
			next[i] = p
		}
		planted = next
	}
	c.Reset()
	return slip, low
}

// animContactCodes runs check -anim-contacts on the cutscene and returns the anim-* codes it reports.
func animContactCodes(t *testing.T, dir, cut string) []string {
	t.Helper()
	_, st, _ := runCapture(t, "check", filepath.Join(dir, "skinned.scene.yaml"), "-anim", cut, "-anim-contacts", "-fps", "30", "-json")
	var r result
	decodeOne(t, st, &r)
	var codes []string
	for _, d := range r.Diagnostics {
		if strings.HasPrefix(string(d.Code), "anim-") || strings.HasPrefix(string(d.Code), "skin-") {
			codes = append(codes, string(d.Code)+": "+d.Message)
		}
	}
	return codes
}

func TestClipTravelSpeed(t *testing.T) {
	dir := clipRig(t)
	walk := clipRun(t, dir, "walk", "-travel-speed", "1.07", "-cycles", "2").Gait
	if walk.Speed != 1.07 || math.Abs(2*walk.Stride-1.07*walk.Duration) > 2e-6 || walk.PlantError > 1e-5 {
		t.Fatalf("walk speed after frame rounding: %+v", walk)
	}
	run := clipRun(t, dir, "run", "-travel-speed", "1.9", "-cadence", "167", "-in-place").Gait
	if run.Speed != 0 || run.Frames != 23 || math.Abs(run.Stride-1.9*run.Duration) > 2e-6 {
		t.Fatalf("in-place run: %+v", run)
	}
}

// TestClipWalk generates a travelling walk with flat feet on the skinned template's rig, as walks were before heel-toe roll, and plays it with a cutscene's gltfClip: each ankle holds still for the whole of its contact, the skin's planted vertices drift under 2 mm (the template's skin blend lets the turning shin pull the foot's vertices that much) and never sink, check -anim-contacts finds nothing, the last pose is the first moved one stride forward, the joints match testdata/golden/clip-walk.pose.json at 1e-4, and a 64x36 render of mid-stride matches testdata/golden/clip-walk.png.
func TestClipWalk(t *testing.T) {
	dir := clipRig(t)
	r := clipRun(t, dir, "walk", "-cadence", "120", "-flat-feet")
	g := r.Gait
	if g == nil || r.Clip != "walk" || g.Frames != 31 || g.Duration != 1 || g.Cadence != 120 || g.PlantError > 1e-5 || math.Abs(g.Speed-g.Stride) > 1e-6 || g.FootRoll != 0 {
		t.Fatalf("walk report = %+v, want 31 frames over 1 s at 120 steps/min travelling a stride a second, feet planted", g)
	}
	cut, sc, c := playClip(t, dir, "walk", time.Second)

	// The left foot is down for the first 60% of the cycle and the right from half way, each for 60%.
	ankle0 := map[string]math3d.Vec3{}
	var golden []retargetPoseAt
	for f := 0; f < 30; f++ {
		at := time.Duration(f) * time.Second / 30
		c.Pose(at)
		j := heroJoints(sc)
		for foot, down := range map[string]bool{"foot_l": f < 18, "foot_r": f >= 15 || f < 3} {
			if !down {
				continue
			}
			key := foot
			if foot == "foot_r" && f < 3 {
				key += "-early"
			}
			if a, ok := ankle0[key]; !ok {
				ankle0[key] = j[foot]
			} else if !j[foot].ApproxEqual(a, 1e-4) {
				t.Errorf("frame %d: planted %s at %v, landed at %v", f, foot, j[foot], a)
			}
		}
		if f%6 == 0 {
			pa := retargetPoseAt{T: at.Seconds()}
			for _, name := range clipJoints {
				p := j[name]
				pa.Nodes = append(pa.Nodes, retargetPoseNode{Name: name, Pos: [3]float32{p.X + 0, p.Y + 0, p.Z + 0}})
			}
			golden = append(golden, pa)
		}
	}
	c.Pose(0)
	first := heroJoints(sc)
	c.Pose(time.Second)
	last := heroJoints(sc)
	for _, name := range clipJoints {
		if want := first[name].Add(math3d.Vec3{Z: float32(g.Stride)}); !last[name].ApproxEqual(want, 1e-4) {
			t.Errorf("%s ends at %v, want its start %v one stride on, %v", name, last[name], first[name], want)
		}
	}
	slip, low := groundContact(t, sc, c)
	t.Logf("walk: stride %.3f m, hip drop %.3f m, planted skin slip %.2g m, lowest vertex %.2g m", g.Stride, g.HipDrop, slip, low)
	if slip > 2e-3 || low < -1e-3 {
		t.Errorf("planted skin slips %.4g m and reaches down to y = %.4g m; want a slip under 2 mm and nothing below -1 mm", slip, low)
	}
	if codes := animContactCodes(t, dir, cut); len(codes) > 0 {
		t.Errorf("check -anim-contacts:\n%s", strings.Join(codes, "\n"))
	}
	assertPoseGolden(t, filepath.Join("testdata", "golden", "clip-walk.pose.json"), golden)

	png := filepath.Join(dir, "walk.png")
	if code, _, stderr := runCapture(t, "render", filepath.Join(dir, "skinned.scene.yaml"), "-anim", cut, "-t", "0.3", "-size", "64x36", "-device", "cpu", "-o", png); code != ExitOK {
		t.Fatalf("render: exit %d\n%s", code, stderr)
	}
	goldenPNG := filepath.Join("testdata", "golden", "clip-walk.png")
	got := readPNG(t, png)
	if *update {
		if err := gametest.WritePNG(goldenPNG, got); err != nil {
			t.Fatal(err)
		}
	}
	gametest.AssertGoldenTolerant(t, goldenPNG, got, pixelTolerance)
}

// TestClipRunAndIdle generates a run, an in-place run and an idle on the skinned template's rig: the travelling run and the idle pass check -anim-contacts with their skin planted within 2 mm, the in-place run keeps its hips over the origin, and the idle holds both ankles still throughout and ends in its first pose.
func TestClipRunAndIdle(t *testing.T) {
	dir := clipRig(t)
	run := clipRun(t, dir, "run", "-cadence", "150").Gait
	if run.Frames != 25 || run.Duration != 0.8 || run.PlantError > 1e-5 {
		t.Fatalf("run report = %+v, want 25 frames over 0.8 s with the feet planted", run)
	}
	cut, sc, c := playClip(t, dir, "run", 800*time.Millisecond)
	slip, low := groundContact(t, sc, c)
	t.Logf("run: stride %.3f m, hip drop %.3f m, planted skin slip %.2g m, lowest vertex %.2g m", run.Stride, run.HipDrop, slip, low)
	if slip > 2e-3 || low < -1e-3 {
		t.Errorf("run: planted skin slips %.4g m and reaches down to y = %.4g m; want a slip under 2 mm and nothing below -1 mm", slip, low)
	}
	if codes := animContactCodes(t, dir, cut); len(codes) > 0 {
		t.Errorf("run: check -anim-contacts:\n%s", strings.Join(codes, "\n"))
	}

	clipRun(t, dir, "run", "-cadence", "150", "-in-place", "-name", "run_in_place")
	_, sc, c = playClip(t, dir, "run_in_place", 800*time.Millisecond)
	for n := 1; n <= c.Frames; n++ {
		c.Pose(c.Time(n))
		if p := heroJoints(sc)["pelvis"]; math.Abs(float64(p.Z)) > 1e-4 || math.Abs(float64(p.X)) > 1e-4 {
			t.Errorf("in-place run frame %d: pelvis at %v, want it over the origin", n, p)
		}
	}

	idle := clipRun(t, dir, "idle", "-duration", "2").Gait
	if idle.Frames != 61 || idle.Duration != 2 {
		t.Fatalf("idle report = %+v, want 61 frames over 2 s", idle)
	}
	cut, sc, c = playClip(t, dir, "idle", 2*time.Second)
	c.Pose(0)
	first := heroJoints(sc)
	for n := 1; n <= c.Frames; n++ {
		c.Pose(c.Time(n))
		j := heroJoints(sc)
		for _, foot := range []string{"foot_l", "foot_r"} {
			if !j[foot].ApproxEqual(first[foot], 1e-4) {
				t.Errorf("idle frame %d: %s at %v, want it held at %v", n, foot, j[foot], first[foot])
			}
		}
	}
	c.Pose(2 * time.Second)
	for name, p := range heroJoints(sc) {
		if !p.ApproxEqual(first[name], 1e-4) {
			t.Errorf("idle ends with %s at %v, want its start %v", name, p, first[name])
		}
	}
	if codes := animContactCodes(t, dir, cut); len(codes) > 0 {
		t.Errorf("idle: check -anim-contacts:\n%s", strings.Join(codes, "\n"))
	}
}

// glbPoser poses a .glb's clips by name and reads its joints' model-space positions.
type glbPoser struct {
	doc    *gltf.Document
	player *anim3d.Player
}

func newGLBPoser(t *testing.T, path string) *glbPoser {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := gltf.Load(data, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := anim3d.NewPlayer(doc)
	if err != nil {
		t.Fatal(err)
	}
	p.SetLoop(false)
	return &glbPoser{doc: doc, player: p}
}

func (g *glbPoser) pose(t *testing.T, clip string, at float64) map[string]math3d.Vec3 {
	t.Helper()
	if err := g.player.PlayByName(clip); err != nil {
		t.Fatal(err)
	}
	g.player.Seek(time.Duration(math.Round(at * float64(time.Second))))
	out := map[string]math3d.Vec3{}
	for i, n := range g.doc.Nodes {
		if slices.Contains(clipJoints, n.Name) {
			out[n.Name] = g.player.WorldTransform(i).TransformPoint(math3d.Vec3{})
		}
	}
	return out
}

// TestClipEdits holds the edits to an in-place walk: its mirror is the walk half a cycle on, which has the other foot leading; reversed, it plays the walk backwards; retimed, it plays the trimmed span at twice the speed; and a loop of a span that does not loop ends in its first pose and leaves the poses before the blend alone.
func TestClipEdits(t *testing.T) {
	dir := clipRig(t)
	clipRun(t, dir, "walk", "-cadence", "120", "-in-place")
	m := clipRun(t, dir, "mirror", "-clip", "walk", "-name", "walk_m").Edit
	want := []anim.MirrorPair{{Left: "upperarm_l", Right: "upperarm_r"}, {Left: "thigh_l", Right: "thigh_r"}, {Left: "shin_l", Right: "shin_r"}, {Left: "foot_l", Right: "foot_r"}}
	if m == nil || !slices.Equal(m.Pairs, want) || m.Frames != 31 {
		t.Fatalf("mirror report = %+v, want pairs %v over 31 frames", m, want)
	}
	clipRun(t, dir, "reverse", "-clip", "walk", "-name", "walk_r")
	rt := clipRun(t, dir, "retime", "-clip", "walk", "-speed", "2", "-trim", "0.2,0.8", "-name", "walk_t").Edit
	if rt.Duration != 0.3 || rt.Frames != 10 {
		t.Errorf("retime report = %+v, want 0.3 s in 10 frames", rt)
	}
	clipRun(t, dir, "retime", "-clip", "walk", "-trim", "0,0.7", "-name", "part")
	lp := clipRun(t, dir, "loop", "-clip", "part", "-blend", "0.2", "-name", "part_loop").Edit
	if lp.SeamTurn < 1 || lp.Travel != 0 {
		t.Errorf("loop report = %+v, want a seam of more than a degree and no travel kept", lp)
	}

	g := newGLBPoser(t, filepath.Join(dir, "rig.glb"))
	same := func(what string, got, want map[string]math3d.Vec3) {
		t.Helper()
		for _, name := range clipJoints {
			if !got[name].ApproxEqual(want[name], 1e-4) {
				t.Errorf("%s: %s at %v, want %v", what, name, got[name], want[name])
			}
		}
	}
	for k := range 16 {
		at := float64(k) / 30
		same(fmt.Sprintf("mirror t=%.3f", at), g.pose(t, "walk_m", at), g.pose(t, "walk", at+0.5))
		same(fmt.Sprintf("reverse t=%.3f", at), g.pose(t, "walk_r", at), g.pose(t, "walk", 1-at))
		if k < 10 {
			same(fmt.Sprintf("retime t=%.3f", at), g.pose(t, "walk_t", at), g.pose(t, "walk", 0.2+2*at))
		}
		if at < 0.5 {
			same(fmt.Sprintf("loop t=%.3f", at), g.pose(t, "part_loop", at), g.pose(t, "part", at))
		}
	}
	same("loop seam", g.pose(t, "part_loop", 0.7), g.pose(t, "part_loop", 0))

	// Refusals.
	rig := filepath.Join(dir, "rig.glb")
	for _, c := range []struct {
		args []string
		code int
		msg  string
	}{
		{[]string{"walk", "-travel-speed", "0", rig}, ExitUsage, "-travel-speed"},
		{[]string{"walk", "-travel-speed", "NaN", rig}, ExitUsage, "-travel-speed"},
		{[]string{"run", "-travel-speed", "1", "-stride", "1", rig}, ExitUsage, "-stride"},
		{[]string{"idle", "-travel-speed", "1", rig}, ExitUsage, "does not take -travel-speed"},
		{[]string{"run", "-travel-speed", "100", rig}, ExitFailed, "lower -travel-speed"},
		{[]string{"mirror", rig}, ExitUsage, "needs -clip"},
		{[]string{"join", "-clip", "walk", rig}, ExitUsage, "needs -next"},
		{[]string{"join", "-clip", "walk", "-next", "walk", "-match", "NaN", rig}, ExitUsage, "-match"},
		{[]string{"join", "-clip", "walk", "-next", "walk", "-match", "-1", rig}, ExitUsage, "-match"},
		{[]string{"join", "-clip", "walk", "-next", "walk", "-anchor", "bad", rig}, ExitUsage, "-anchor"},
		{[]string{"join", "-clip", "walk", "-next", "missing", rig}, ExitFailed, "no clip"},
		{[]string{"join", "-clip", "walk", "-next", "walk", "-blend", "1.1", rig}, ExitFailed, "overlap"},
		{[]string{"join", "-clip", "walk", "-next", "walk", "-blend", "0.01", rig}, ExitFailed, "two frame intervals"},
		{[]string{"join", "-clip", "walk", "-next", "walk", "-blend", "NaN", rig}, ExitUsage, "-blend"},
		{[]string{"walk", "-clip", "walk", rig}, ExitUsage, "does not take -clip"},
		{[]string{"loop", "-clip", "nope", rig}, ExitFailed, `no clip "nope"`},
		{[]string{"retime", "-clip", "walk", "-trim", "0.5,2", rig}, ExitFailed, "0 <= start < end <= 1"},
		{[]string{"walk", "-stride", "3", rig}, ExitFailed, "lower -stride"},
	} {
		code, st, stderr := runCapture(t, append([]string{"clip"}, c.args...)...)
		if code != c.code || !strings.Contains(st+stderr, c.msg) {
			t.Errorf("clip %v: exit %d\n%s%s\nwant exit %d mentioning %q", c.args, code, st, stderr, c.code, c.msg)
		}
	}
}

// clipBVH is a small motion capture in centimetres in the CMU layout: a T-pose skeleton whose hips step forward 10 cm a frame while the left thigh swings forward, the right back and the knees bend.
const clipBVH = `HIERARCHY
ROOT Hips
{
	OFFSET 0 0 0
	CHANNELS 6 Xposition Yposition Zposition Zrotation Xrotation Yrotation
	JOINT Spine
	{
		OFFSET 0 10 0
		CHANNELS 3 Zrotation Xrotation Yrotation
		JOINT Head
		{
			OFFSET 0 40 0
			CHANNELS 3 Zrotation Xrotation Yrotation
			End Site
			{
				OFFSET 0 20 0
			}
		}
		JOINT LeftArm
		{
			OFFSET 18 34 0
			CHANNELS 3 Zrotation Xrotation Yrotation
			End Site
			{
				OFFSET 50 0 0
			}
		}
		JOINT RightArm
		{
			OFFSET -18 34 0
			CHANNELS 3 Zrotation Xrotation Yrotation
			End Site
			{
				OFFSET -50 0 0
			}
		}
	}
	JOINT LeftUpLeg
	{
		OFFSET 9 0 0
		CHANNELS 3 Zrotation Xrotation Yrotation
		JOINT LeftLeg
		{
			OFFSET 0 -42 0
			CHANNELS 3 Zrotation Xrotation Yrotation
			JOINT LeftFoot
			{
				OFFSET 0 -40 0
				CHANNELS 3 Zrotation Xrotation Yrotation
				End Site
				{
					OFFSET 0 -4 12
				}
			}
		}
	}
	JOINT RightUpLeg
	{
		OFFSET -9 0 0
		CHANNELS 3 Zrotation Xrotation Yrotation
		JOINT RightLeg
		{
			OFFSET 0 -42 0
			CHANNELS 3 Zrotation Xrotation Yrotation
			JOINT RightFoot
			{
				OFFSET 0 -40 0
				CHANNELS 3 Zrotation Xrotation Yrotation
				End Site
				{
					OFFSET 0 -4 12
				}
			}
		}
	}
}
MOTION
Frames: 3
Frame Time: 0.1
0 86 0  0 0 0  0 0 0  0 0 0  -80 0 0  80 0 0  0 0 0  0 0 0  0 0 0  0 0 0  0 0 0  0 0 0
0 85 10  0 0 5  0 5 0  0 -5 0  -80 0 0  80 0 0  0 -20 0  0 25 0  0 0 0  0 15 0  0 10 0  0 0 0
0 84 20  0 0 10  0 10 0  0 -10 0  -80 0 0  80 0 0  0 -40 0  0 50 0  0 0 0  0 30 0  0 20 0  0 0 0
`

// TestRetargetBVH retargets a BVH motion capture onto the skinned template's rig: the bones the humanoid profile maps point where the capture's bones point at every frame, the hips travel the capture's distance scaled from its 86 cm hip height to the rig's 0.92 m, the clip takes -clip's name, and a malformed file names its line.
func TestRetargetBVH(t *testing.T) {
	dir := clipRig(t)
	bvh := writeTestFile(t, filepath.Join(dir, "mocap.bvh"), clipBVH)
	rig := filepath.Join(dir, "rig.glb")
	out := filepath.Join(dir, "rig-mocap.glb")
	code, st, stderr := runCapture(t, "retarget", "-from", bvh, "-clip", "stride", "-to", rig, "-o", out, "-json")
	var rr retargetResult
	decodeOne(t, st, &rr)
	if code != ExitOK || len(rr.Clips) != 1 || rr.Clips[0].Name != "stride" || rr.Clips[0].Frames != 7 {
		t.Fatalf("retarget: exit %d %s %+v\n%s", code, rr.Error, rr.RetargetReport, stderr)
	}
	if math.Abs(rr.HipScale-0.92/86) > 1e-5 {
		t.Errorf("hipScale = %v, want 0.92/86", rr.HipScale)
	}

	// The capture's joints, posed from the parsed file.
	b, err := anim.ParseBVH([]byte(clipBVH))
	if err != nil {
		t.Fatal(err)
	}
	brig, err := b.Rig()
	if err != nil {
		t.Fatal(err)
	}
	bclip := b.Clip("stride", brig)
	bpos := func(f int) map[string]math3d.Vec3 {
		local := make([]math3d.Transform, brig.JointCount())
		for _, tr := range bclip.Tracks {
			l := math3d.TransformIdentity()
			l.Rot = tr.Rotations[f].Value
			l.Pos = tr.Translations[min(f, len(tr.Translations)-1)].Value
			local[tr.JointIndex] = l
		}
		g := make([]math3d.Transform, len(local))
		out := map[string]math3d.Vec3{}
		for j := range local {
			if p := brig.Parent(j); p >= 0 {
				g[j] = g[p].Mul(local[j])
			} else {
				g[j] = local[j]
			}
			out[brig.BoneName(j)] = g[j].Pos
		}
		return out
	}
	pairs := []struct{ src, srcNext, dst, dstNext string }{
		{"Hips", "Spine", "pelvis", "spine"},
		{"Spine", "Head", "spine", "head"},
		{"LeftUpLeg", "LeftLeg", "thigh_l", "shin_l"},
		{"LeftLeg", "LeftFoot", "shin_l", "foot_l"},
		{"RightUpLeg", "RightLeg", "thigh_r", "shin_r"},
		{"RightLeg", "RightFoot", "shin_r", "foot_r"},
	}
	g := newGLBPoser(t, out)
	hips0 := g.pose(t, "stride", 0)["pelvis"]
	for f := range 3 {
		bp, tp := bpos(f), g.pose(t, "stride", float64(f)/10)
		for _, p := range pairs {
			ds := bp[p.srcNext].Sub(bp[p.src]).Norm()
			dt := tp[p.dstNext].Sub(tp[p.dst]).Norm()
			if ang := math.Acos(math.Min(1, float64(ds.Dot(dt)))); ang > 2e-3 {
				t.Errorf("frame %d: %s points %v, the capture's %s %v (%.4f rad apart)", f, p.dst, dt, p.src, ds, ang)
			}
		}
		want := hips0.Add(math3d.Vec3{Y: -float32(f) * 0.92 / 86, Z: float32(f) * 10 * 0.92 / 86})
		if got := tp["pelvis"]; !got.ApproxEqual(want, 1e-4) {
			t.Errorf("frame %d: pelvis at %v, want %v", f, got, want)
		}
	}

	bad := writeTestFile(t, filepath.Join(dir, "bad.bvh"), strings.Replace(clipBVH, "Frame Time: 0.1\n0 86 0", "Frame Time: 0.1\n0 86 zero", 1))
	code, st, _ = runCapture(t, "retarget", "-from", bad, "-to", rig, "-o", out, "-json")
	decodeOne(t, st, &rr)
	if code != ExitFailed || !strings.Contains(rr.Error, `line 80: want a number, got "zero"`) {
		t.Errorf("malformed BVH: exit %d, error %q; want the line of the bad value", code, rr.Error)
	}
}

func TestClipJoinMatch(t *testing.T) {
	dir := clipRig(t)
	clipRun(t, dir, "walk", "-cadence", "120", "-in-place")
	clipRun(t, dir, "mirror", "-clip", "walk", "-name", "opposite")
	out := clipRun(t, dir, "join", "-clip", "walk", "-next", "opposite", "-blend", "0.2", "-match", "0.6")
	if out.Edit.NextStart != .3 || math.Abs(out.Edit.Duration-1.5) > 1e-5 {
		t.Fatalf("opposite phase: %+v", out.Edit)
	}
	g := newGLBPoser(t, filepath.Join(dir, "rig.glb"))
	for i := range 20 {
		at := .8 + float64(i)/30
		got, want := g.pose(t, out.Clip, at), g.pose(t, "walk", math.Mod(at, 1))
		for _, joint := range clipJoints {
			if !got[joint].ApproxEqual(want[joint], .0002) {
				t.Fatalf("%s at %.3f got %v want %v", joint, at, got[joint], want[joint])
			}
		}
	}
	clipRun(t, dir, "jump")
	clipRun(t, dir, "retime", "-clip", "jump", "-trim", "0,0.8", "-name", "rise")
	out = clipRun(t, dir, "join", "-clip", "rise", "-next", "jump", "-blend", "0.2", "-match", "1")
	events := clipEvents(t, dir, out.Clip)
	if len(events) != 2 || events[0].Name != "takeoff" || events[1].Name != "land" || math.Abs(float64(events[1].Time)-.9) > 1e-5 {
		t.Fatalf("reconstructed jump events: %+v", events)
	}
	limited := clipRun(t, dir, "join", "-clip", "rise", "-next", "jump", "-blend", "0.2", "-match", "0.57", "-name", "limited")
	if limited.Edit.NextStart > .57 || limited.Edit.Duration < 1.39666 {
		t.Fatalf("search exceeded window: %+v", limited.Edit)
	}
	// Each clip contributes a landing at the same instant. The incoming one is exactly on the trim boundary.
	clipRun(t, dir, "retime", "-clip", "jump", "-trim", "0.3,1.1", "-name", "descent")
	edge := clipRun(t, dir, "join", "-clip", "descent", "-next", "jump", "-blend", "0.2", "-match", "2")
	events = clipEvents(t, dir, edge.Clip)
	if edge.Edit.NextStart != .9 || len(events) != 3 || events[1].Name != "land" || events[2].Name != "land" || math.Abs(float64(events[2].Time)-.6) > 1e-5 {
		t.Fatalf("boundary: %+v, events %+v", edge.Edit, events)
	}
}

func TestClipJoin(t *testing.T) {
	dir := clipRig(t)
	clipRun(t, dir, "walk", "-cadence", "120")
	clipRun(t, dir, "jump")
	out := clipRun(t, dir, "join", "-clip", "walk", "-next", "jump", "-blend", "0.2")
	if out.Clip != "walk_jump" || len(out.Replaced) != 0 || out.Edit == nil || math.Abs(out.Edit.Duration-2.166667) > 1e-5 || out.Edit.Frames != 66 {
		t.Fatalf("unexpected join: %+v", out)
	}
	g := newGLBPoser(t, filepath.Join(dir, "rig.glb"))
	offset := g.pose(t, "walk", .9)["pelvis"].Sub(g.pose(t, "jump", .1)["pelvis"])
	offset.Y = 0
	for _, at := range []float64{0, .6, .8, 1, 1.2, 1.5, 2.1} {
		got := g.pose(t, out.Clip, at)
		want := g.pose(t, "walk", min(at, .8))
		if at >= 1 {
			want = g.pose(t, "jump", at-.8)
			for k, v := range want {
				want[k] = v.Add(offset)
			}
		}
		for _, name := range clipJoints {
			if !got[name].ApproxEqual(want[name], 1e-4) {
				t.Fatalf("join at %.3f %s: %v want %v", at, name, got[name], want[name])
			}
		}
	}
	a, b := g.pose(t, "walk", .9)["pelvis"], g.pose(t, "jump", .1)["pelvis"].Add(offset)
	if mid := g.pose(t, out.Clip, .9)["pelvis"]; !mid.ApproxEqual(a.Lerp(b, .5), 1e-4) {
		t.Fatalf("midpoint %v, want half of each pose", mid)
	}
	anchored := clipRun(t, dir, "join", "-clip", "walk", "-next", "jump", "-blend", "0.2", "-anchor", "right", "-name", "planted")
	clipRun(t, dir, "mirror", "-clip", "walk", "-name", "other_walk")
	left := clipRun(t, dir, "join", "-clip", "other_walk", "-next", "jump", "-blend", "0.2", "-anchor", "left", "-name", "other_planted")
	autoRight := clipRun(t, dir, "join", "-clip", "walk", "-next", "jump", "-blend", "0.2", "-anchor", "auto", "-name", "auto_right")
	autoLeft := clipRun(t, dir, "join", "-clip", "other_walk", "-next", "jump", "-blend", "0.2", "-anchor", "auto", "-name", "auto_left")
	if autoRight.Edit.Anchor != "right" || autoLeft.Edit.Anchor != "left" {
		t.Errorf("selected %s and %s, want right and left", autoRight.Edit.Anchor, autoLeft.Edit.Anchor)
	}
	clipRun(t, dir, "retime", "-clip", "jump", "-trim", "0.5,0.8", "-name", "air")
	for _, pair := range [][2]string{{"air", "jump"}, {"walk", "air"}, {"jump", "jump"}} {
		out := clipRun(t, dir, "join", "-clip", pair[0], "-next", pair[1], "-blend", "0.2", "-anchor", "auto", "-name", "fallback")
		if out.Edit.Anchor != "hips" {
			t.Errorf("%v selected %s, want hips", pair, out.Edit.Anchor)
		}
	}
	for _, joined := range []clipResult{anchored, left, autoRight, autoLeft} {
		cut, sc, c := playClip(t, dir, joined.Clip, 2167*time.Millisecond)
		slip, low := groundContact(t, sc, c)
		t.Logf("%s: slide %.6f m, lowest vertex %.6f m", joined.Edit.Anchor, slip, low)
		if slip > .005 || low < -.001 {
			t.Errorf("%s: slide %.6f m, lowest vertex %.6f m", joined.Edit.Anchor, slip, low)
		}
		if codes := animContactCodes(t, dir, cut); len(codes) > 0 {
			t.Errorf("%s: %v", joined.Clip, codes)
		}
	}
	auto := clipRun(t, dir, "join", "-clip", "jump", "-next", "walk")
	if auto.Edit.Overlap != .25 || auto.Edit.Next != "walk" {
		t.Fatalf("unexpected default overlap: %+v", auto.Edit)
	}
	both := clipRun(t, dir, "join", "-clip", "jump", "-next", "jump", "-blend", "0.3")
	events := clipEvents(t, dir, both.Clip)
	if len(events) != 4 {
		t.Fatalf("lost jump events: %+v", events)
	}
	for i, ev := range events {
		want := []float64{13. / 30, .9, 1.5, .9 + 32./30}[i]
		if ev.Name != []string{"takeoff", "land"}[i%2] || math.Abs(float64(ev.Time)-want) > 1e-5 {
			t.Fatalf("joined event %d: %+v", i, ev)
		}
	}
}

func TestClipTerrain(t *testing.T) {
	dir := clipRig(t)
	path := filepath.Join(dir, "slope.scene.yaml")
	for _, tc := range []struct {
		kind        string
		slope, bank float64
		extra       []string
	}{
		{"walk", 0.18, 0, nil}, {"run", -0.14, 0, []string{"-flat-feet"}},
		{"walk", 0, 0.24, nil}, {"run", 0, -0.2, []string{"-flat-feet"}},
		{"walk", 0.23, -0.19, nil}, {"run", -0.16, 0.17, nil},
	} {
		body := strings.Replace(animContactsScene, `"y": -0.05`, fmt.Sprintf("\"y\": 0.25\n        rotX: %g\n        rotZ: %g", -tc.slope, tc.bank), 1)
		writeTestFile(t, path, strings.Replace(body, "[4, 0.1, 4]", "[4, 0.1, 12]", 1))
		args := []string{tc.kind, "-cadence", "120", "-stride", "1", "-ground-scene", path, "-ground", "ground"}
		r := clipRun(t, dir, append(args, tc.extra...)...)
		if r.Gait.PlantError > 1e-5 {
			t.Fatalf("%s: plant error %g", tc.kind, r.Gait.PlantError)
		}
		_, sc, c := playClip(t, dir, tc.kind, time.Second)
		contacts := 0
		for n := 1; n <= c.Frames; n++ {
			c.Pose(c.Time(n))
			low := math.Inf(1)
			for _, m := range scene.WorldMeshes(sc) {
				if m.Object == "hero" {
					for _, v := range m.Verts {
						// Undo the scene's Z then X rotation to measure distance to the top face.
						y := (v[1]-.25)*math.Cos(tc.bank) - v[0]*math.Sin(tc.bank)
						low = min(low, y*math.Cos(tc.slope)-v[2]*math.Sin(tc.slope)-.05)
					}
				}
			}
			if low < -1e-3 {
				t.Fatalf("%s slope %g bank %g frame %d: penetrated ramp by %g", tc.kind, tc.slope, tc.bank, n, -low)
			}
			if low < 1e-3 {
				contacts++
			}
		}
		c.Reset()
		if contacts < c.Frames/2 {
			t.Fatalf("%s: only %d planted frames", tc.kind, contacts)
		}
	}
	rig := filepath.Join(dir, "rig.glb")
	for _, args := range [][]string{{"-ground", "ground"}, {"-ground-scene", path}, {"-ground-scene", path, "-ground", "cam"}, {"-ground-scene", path, "-ground", "ground", "-in-place"}, {"-ground-scene", path, "-ground", "ground", "-cycles", "12"}} {
		code, _, _ := runCapture(t, append(append([]string{"clip", "walk"}, args...), rig)...)
		if code == ExitOK {
			t.Errorf("accepted %v", args)
		}
	}
	steep := strings.Replace(animContactsScene, `"y": -0.05`, "rotX: -1.3", 1)
	writeTestFile(t, path, strings.Replace(steep, "[4, 0.1, 4]", "[4, 0.1, 40]", 1))
	code, _, errOut := runCapture(t, "clip", "walk", "-stride", "1.2", "-ground-scene", path, "-ground", "ground", rig)
	if code == ExitOK || !strings.Contains(errOut, "ankle above") {
		t.Fatalf("steep ramp: exit %d: %s", code, errOut)
	}
}

func TestClipStairs(t *testing.T) {
	dir := clipRig(t)
	prefix, _, _ := strings.Cut(animContactsScene, "      - id: ground")
	path := filepath.Join(dir, "route.scene.yaml")
	writeTestFile(t, path, prefix+"      - id: flight\n        model: steps.glb\n")
	for _, tc := range []struct {
		op   string
		rise float64
	}{{"walk", .14}, {"run", -.1}, {"walk", -.14}, {"run", .12}} {
		var body strings.Builder
		body.WriteString(prefix)
		// Place the nominal foot near the next riser so that each plant has to move back.
		for i := -3; i <= 8; i++ {
			fmt.Fprintf(&body, "      - id: step%d\n        posZ: %g\n        \"y\": %g\n        csg: {shape: box, size: [2, 0.6, 0.4]}\n", i+3, float64(i)*.4+.06, float64(i)*tc.rise-.3)
		}
		boxes := writeTestFile(t, filepath.Join(dir, "boxes.scene.yaml"), body.String())
		if code, _, msg := runCapture(t, "export", boxes, "-o", filepath.Join(dir, "steps.glb")); code != ExitOK {
			t.Fatal(msg)
		}
		args := []string{tc.op, "-fps", "60", "-cadence", "120", "-stride", "0.8", "-cycles", "2", "-ground-scene", path, "-ground", "flight", "-stairs"}
		r := clipRun(t, dir, args...)
		if r.Gait.PlantError > 1e-5 {
			t.Fatalf("%s error %g", tc.op, r.Gait.PlantError)
		}
		_, sc, c := playClip(t, dir, tc.op, 2*time.Second)
		var lastY float32
		// Sample the flat interval before toe-off, which starts earlier when running.
		mid := 133 * time.Millisecond
		if tc.op == "run" {
			mid = 84 * time.Millisecond
		}
		c.Pose(mid)
		planted := heroJoints(sc)["foot_l"]
		c.Pose(mid + 16*time.Millisecond)
		if heroJoints(sc)["foot_l"].Sub(planted).Len() > 1e-4 {
			t.Fatalf("%s sliding stance", tc.op)
		}
		c.Reset()
		var contacts int
		const frames = 120
		for n := 1; n <= frames; n++ {
			c.Pose(time.Duration(n-1) * time.Second / 60)
			joints := heroJoints(sc)
			y := joints["pelvis"].Y
			if n > 1 && math.Abs(float64(y-lastY)) > .075 {
				t.Fatalf("%s hips popped at %d: %g", tc.op, n, y-lastY)
			}
			lastY = y
			low := math.Inf(1)
			for _, m := range scene.WorldMeshes(sc) {
				if m.Object != "hero" {
					continue
				}
				for _, v := range m.Verts {
					floor := math.Floor((v[2]+.14)/.4) * tc.rise
					low = min(low, v[1]-floor)
				}
			}
			if low < -1e-6 {
				t.Fatalf("%s rise %g frame %d penetrated by %g", tc.op, tc.rise, n, -low)
			}
			if low < .001 {
				contacts++
			}
		}
		c.Reset()
		if contacts < frames/2 {
			t.Fatalf("%s only %d planted frames", tc.op, contacts)
		}
	}
	rig := filepath.Join(dir, "rig.glb")
	if code, _, _ := runCapture(t, "clip", "walk", "-stairs", rig); code != ExitUsage {
		t.Fatalf("stairs without mesh: exit %d", code)
	}
	writeTestFile(t, path, prefix+"      - id: flight\n        csg: {shape: box, size: [1, 0.2, 0.05]}\n")
	if code, _, msg := runCapture(t, "clip", "walk", "-stairs", "-ground-scene", path, "-ground", "flight", rig); code == ExitOK || !strings.Contains(msg, "no level tread") {
		t.Fatalf("narrow tread: exit %d: %s", code, msg)
	}
}

func TestClipPlatform(t *testing.T) {
	dir := clipRig(t)
	prefix, _, _ := strings.Cut(animContactsScene, "      - id: ground")
	scenePath := writeTestFile(t, filepath.Join(dir, "ride.scene.yaml"), prefix+`      - id: deck
        x: 0.35
        "y": -0.05
        csg: {shape: box, size: [5, 0.1, 7]}
`)
	motion := `type: animation
version: 1
length: 1
tracks:
  - property: "x"
    keys: [{time: 0, value: 0.35}, {time: 1, value: 1.35}]
  - property: "y"
    keys: [{time: 0, value: -0.05}, {time: 1, value: 0.45}]
  - property: rotY
    keys: [{time: 0, value: 0}, {time: 1, value: 1.2}]
  - property: rotZ
    keys: [{time: 0, value: 0}, {time: 1, value: 0.16}]
`
	motionPath := writeTestFile(t, filepath.Join(dir, "lift.animation.yaml"), motion)
	cut := `version: 2
kind: timeline
scene: ride.scene.yaml
length: 1s
tracks:
  - id: moving
    kind: animation
    target: deck
    clips:
      - {start: 0s, duration: 1s, animation: lift.animation.yaml}
`
	cutPath := writeTestFile(t, filepath.Join(dir, "ride.cutscene.yaml"), cut)
	args := []string{"walk", "-flat-feet", "-cadence", "120", "-stride", "1", "-ground-scene", scenePath, "-ground", "deck", "-platform-anim", cutPath}
	clipRun(t, dir, args...)
	deck, err := os.ReadFile(scenePath)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, scenePath, string(deck)+`      - id: hero
        model: rig.glb
`)
	writeTestFile(t, cutPath, cut+`  - id: play
    kind: animation
    target: hero
    clips:
      - {start: 0s, duration: 1s, gltfClip: walk}
`)
	sc, ds, err := scene.Load(scenePath, scene.LoadOptions{})
	if err != nil || diag.HasErrors(ds) {
		t.Fatalf("load: %v %v", err, ds)
	}
	c, ds, err := anim.Load(cutPath, sc, anim.Options{FPS: 30})
	if err != nil || diag.HasErrors(ds) {
		t.Fatalf("animation: %v %v", err, ds)
	}
	var planted, world math3d.Vec3
	for n := 1; n <= 18; n++ {
		c.Pose(c.Time(n))
		foot := heroJoints(sc)["foot_l"]
		inv, ok := sc.Built.Objects["deck"].WorldMatrix().Inverse()
		if !ok {
			t.Fatal("singular deck")
		}
		v := inv.TransformPoint(foot)
		if n == 1 {
			planted, world = v, foot
		}
		if v.Sub(planted).Len() > .0001 {
			t.Fatalf("foot slid at %d: %v to %v", n, planted, v)
		}
		if n == 18 && foot.Sub(world).Len() < .35 {
			t.Fatal("deck did not carry foot")
		}
	}
	c.Reset()
	code, out, msg := runCapture(t, "check", scenePath, "-anim", cutPath, "-fps", "30", "-anim-contacts", "-anim-platform", "deck", "-json")
	if code != ExitOK {
		t.Fatalf("check: %d %s", code, msg)
	}
	var result checkResult
	decodeOne(t, out, &result)
	info := result.AnimContacts
	if info == nil || info.Ground != "deck" || len(info.BelowGround)+len(info.Slides) > 0 {
		t.Fatalf("contacts: %+v", info)
	}
	rig := filepath.Join(dir, "rig.glb")
	writeTestFile(t, cutPath, cut)
	cmd := append([]string{"clip"}, args...)
	if code, _, msg := runCapture(t, append(cmd, "-cycles", "2", rig)...); code == ExitOK || !strings.Contains(msg, "shorter") {
		t.Fatalf("short cut: %d %s", code, msg)
	}
	writeTestFile(t, motionPath, motion+`  - property: scaleX
    keys: [{time: 0, value: 1}, {time: 1, value: 1.5}]
`)
	if code, _, msg := runCapture(t, append(cmd, rig)...); code == ExitOK || !strings.Contains(msg, "rigid") {
		t.Fatalf("scaled deck: %d %s", code, msg)
	}
}

func faceClipRig(t *testing.T) (string, int) {
	t.Helper()
	dir := clipRig(t)
	path := filepath.Join(dir, "rig.glb")
	sculpt := filepath.Join(dir, "rig.sculpt.yaml")
	src, err := os.ReadFile(sculpt)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, sculpt, strings.Replace(string(src), "shape: sphere, pos: [0, 1.6", "name: face, shape: sphere, pos: [0, 1.6", 1)+`
shapes:
  - name: blinkLeft
    primitives:
      face: {move: [0.01, 0, 0]}
  - name: blinkRight
    primitives:
      face: {move: [-0.01, 0, 0]}
  - name: jawOpen
    primitives:
      face: {move: [0, -0.015, 0]}
`)
	if code, _, msg := runCapture(t, "sculpt", sculpt, "-o", path); code != ExitOK {
		t.Fatal(msg)
	}
	doc := loadGLBDoc(t, path)
	node := slices.IndexFunc(doc.Nodes, func(n gltf.Node) bool { return n.Mesh >= 0 })
	if node < 0 || len(gltf.ResolveWeights(doc, node)) != 3 {
		t.Fatal("missing sculpt shapes")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	face := scene.GLBNodeAnimation{Name: "face", Times: []float32{0, .5, 1}, Channels: []scene.GLBNodeChannel{{Node: node, Path: "weights", Values: []float32{0, 0, 0, 1, 0, .2, 0, .5, 1}}}}
	data, _, err = scene.AppendGLBAnimations(data, []scene.GLBNodeAnimation{face})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	return dir, node
}

func TestClipMorphEdits(t *testing.T) {
	dir, node := faceClipRig(t)
	path := filepath.Join(dir, "rig.glb")
	cutPath, sc, _ := playClip(t, dir, "face", 2*time.Second)
	writeTestFile(t, cutPath, `version: 2
kind: timeline
scene: skinned.scene.yaml
length: 2s
tracks:
  - id: play
    kind: animation
    target: hero
    clips:
      - {start: 0s, duration: 750ms, gltfClip: face, speed: 2, loop: true, easeIn: 500ms, hold: true}
      - {start: 1500ms, duration: 250ms, gltfClip: face, clipOffset: 500ms}
`)
	c, ds, err := anim.Load(cutPath, sc, anim.Options{FPS: 30})
	if err != nil || c == nil || diag.HasErrors(ds) {
		t.Fatalf("timeline: %v %v", err, ds)
	}
	di := slices.IndexFunc(sc.Built.Drawables, func(d *scenemodel.Drawable) bool { return d.Node == sc.Built.Models["hero"].Nodes[node] })
	if di < 0 {
		t.Fatal("missing face drawable")
	}
	for _, sample := range []struct {
		ms   int
		left float32
	}{{1000, 1}, {250, .5}, {1500, 1}, {1800, 0}, {625, .5}} {
		c.Pose(time.Duration(sample.ms) * time.Millisecond)
		if got := sc.Built.Drawables[di].MorphWeights()[0]; math.Abs(float64(got-sample.left)) > 1e-5 {
			t.Fatalf("at %dms got %g want %g", sample.ms, got, sample.left)
		}
	}
	c.Reset()
	curve := writeTestFile(t, filepath.Join(dir, "face.animation.yaml"), `type: animation
version: 1
length: 1
tracks:
  - property: morph.jawOpen
    keys: [{time: 0, value: 0}, {time: 0.5, value: 0.8}, {time: 1, value: 0}]
`)
	if code, _, _ := runCapture(t, "clip", "face", path); code != ExitUsage {
		t.Fatalf("missing expressions: %d", code)
	}
	clipRun(t, dir, "walk", "-cadence", "120")
	for _, tc := range []struct {
		args []string
		at   float32
		want [3]float32
	}{
		{[]string{"face", "-expressions", curve}, .5, [3]float32{0, 0, .8}},
		{[]string{"reverse", "-expressions", curve}, .5, [3]float32{1, 0, .8}},
		{[]string{"reverse"}, 0, [3]float32{0, .5, 1}},
		{[]string{"mirror"}, .5, [3]float32{0, 1, .2}},
		{[]string{"retime", "-speed", "2"}, .25, [3]float32{1, 0, .2}},
		{[]string{"loop"}, 1, [3]float32{}},
		{[]string{"join", "-next", "walk", "-blend", "0.2"}, .9, [3]float32{.1, .2, .42}},
	} {
		args := tc.args
		if args[0] != "face" {
			args = append(args, "-clip", "face")
		}
		r := clipRun(t, dir, append(args, "-fps", "60", "-name", "edited")...)
		_, sc, timeline := playClip(t, dir, r.Clip, time.Second)
		for _, d := range sc.Built.Drawables {
			if d.Node != sc.Built.Models["hero"].Nodes[node] {
				continue
			}
			rest := d.MorphWeights()
			timeline.Pose(time.Second)
			timeline.Pose(time.Duration(float64(tc.at) * float64(time.Second)))
			got := d.MorphWeights()
			if len(got) != 3 {
				t.Fatalf("missing morph weights: %v", got)
			}
			for j, w := range tc.want {
				if math.Abs(float64(got[j]-w)) > 1e-5 {
					t.Fatalf("play %v: got %v want %v", tc.args, got, tc.want)
				}
			}
			timeline.Reset()
			if !slices.Equal(d.MorphWeights(), rest) {
				t.Fatal("reset did not restore facial pose")
			}
		}
		edited := loadGLBDoc(t, path)
		ai := slices.IndexFunc(edited.Animations, func(a gltf.Animation) bool { return a.Name == r.Clip })
		if ai < 0 {
			t.Fatal("missing edited animation")
		}
		values, ok := gltf.SampleMorphWeights(edited.Animations[ai], node, tc.at, nil)
		if !ok || len(values) != 3 {
			t.Fatalf("%v dropped weights: %v", tc.args, values)
		}
		for j, w := range tc.want {
			if math.Abs(float64(values[j]-w)) > 1e-5 {
				t.Fatalf("%v at %g: %v, want %v", tc.args, tc.at, values, tc.want)
			}
		}
	}
}
