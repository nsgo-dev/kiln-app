package cli

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/game/pkg/anim3d"
	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/math3d"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/anim"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

// heroWorld returns the world matrix of the hero model's joint name in its current pose.
func heroWorld(t *testing.T, sc *scene.Scene, name string) math3d.Mat4 {
	t.Helper()
	mdl := sc.Built.Models["hero"]
	for i, n := range mdl.Doc.Nodes {
		if n.Name == name {
			return mdl.Nodes[i].WorldMatrix()
		}
	}
	t.Fatalf("hero has no joint %q", name)
	return math3d.Mat4{}
}

// heroDir returns where the direction the joint name points along world dir in the reference pose ref points now.
func heroDir(t *testing.T, sc *scene.Scene, name string, ref math3d.Mat4, dir math3d.Vec3) math3d.Vec3 {
	t.Helper()
	inv, ok := ref.Inverse()
	if !ok {
		t.Fatal("singular joint matrix")
	}
	local := inv.TransformPoint(ref.TransformPoint(math3d.Vec3{}).Add(dir))
	w := heroWorld(t, sc, name)
	return w.TransformPoint(local).Sub(w.TransformPoint(math3d.Vec3{})).Norm()
}

// poseGolden returns the world position of every clip joint at each of frames of c, for a pose golden.
func poseGolden(sc *scene.Scene, c *anim.Clip, frames ...int) []retargetPoseAt {
	var golden []retargetPoseAt
	for _, f := range frames {
		at := time.Duration(f) * time.Second / 30
		c.Pose(at)
		j := heroJoints(sc)
		pa := retargetPoseAt{T: at.Seconds()}
		for _, name := range clipJoints {
			p := j[name]
			pa.Nodes = append(pa.Nodes, retargetPoseNode{Name: name, Pos: [3]float32{p.X + 0, p.Y + 0, p.Z + 0}})
		}
		golden = append(golden, pa)
	}
	c.Reset()
	return golden
}

// clipEvents loads the rig in dir and returns the events NSGo Game reads from its clip name.
func clipEvents(t *testing.T, dir, name string) []anim3d.ClipEvent {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "rig.glb"))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := gltf.Load(data, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i, a := range doc.Animations {
		if a.Name == name {
			c, err := anim3d.ClipFromGLTF(doc, i)
			if err != nil {
				t.Fatal(err)
			}
			return c.Events
		}
	}
	t.Fatalf("rig has no clip %q", name)
	return nil
}

// TestClipWalkFootRoll generates the default walk, whose feet roll heel to toe, on the skinned template's rig: each foot lands pitched toe up, stands flat in mid-stance and peels off its toe with its heel up; its rolling contact holds still, the skin's planted vertices drift under 2 mm and never sink, check -anim-contacts finds nothing, and the joints match testdata/golden/clip-walk-roll.pose.json at 1e-4.
func TestClipWalkFootRoll(t *testing.T) {
	dir := clipRig(t)
	g := clipRun(t, dir, "walk", "-cadence", "120").Gait
	if g.FootRoll != 30 || g.HeelStrike != 15 || g.PlantError > 1e-5 || g.Heel <= 0 || g.Toe <= g.Heel {
		t.Fatalf("walk report = %+v, want a 30 degree toe-off and 15 degree heel strike about a heel behind and a toe ahead of the ankle, the contact planted", g)
	}
	cut, sc, c := playClip(t, dir, "walk", time.Second)

	// The left foot is down for frames 0 to 18: heel until 3, flat until 10, then on its toe.
	c.Pose(5 * time.Second / 30)
	flat := heroWorld(t, sc, "foot_l")
	for _, s := range []struct {
		frame  int
		lo, hi float64
	}{{0, 10, 20}, {5, -0.1, 0.1}, {9, -0.1, 0.1}, {16, -30, -10}} {
		c.Pose(time.Duration(s.frame) * time.Second / 30)
		fwd := heroDir(t, sc, "foot_l", flat, math3d.Vec3{Z: 1})
		if pitch := math.Asin(float64(fwd.Y)) * 180 / math.Pi; pitch < s.lo || pitch > s.hi {
			t.Errorf("frame %d: left foot pitched %.2f degrees toe up, want %g to %g", s.frame, pitch, s.lo, s.hi)
		}
	}
	slip, low := groundContact(t, sc, c)
	t.Logf("walk: planted skin slip %.2g m, lowest vertex %.2g m", slip, low)
	if slip > 2e-3 || low < -1e-3 {
		t.Errorf("planted skin slips %.4g m and reaches down to y = %.4g m; want a slip under 2 mm and nothing below -1 mm", slip, low)
	}
	if codes := animContactCodes(t, dir, cut); len(codes) > 0 {
		t.Errorf("check -anim-contacts:\n%s", strings.Join(codes, "\n"))
	}
	assertPoseGolden(t, filepath.Join("testdata", "golden", "clip-walk-roll.pose.json"), poseGolden(sc, c, 0, 3, 6, 9, 12, 15, 18, 21, 24, 27))
}

// TestClipAttack generates an attack with either arm on the skinned template's rig: the feet hold still, the swinging arm is out to its side at the wind-up and level ahead at the hit, the hit event NSGo Game reads lands on that frame naming the side, check -anim-contacts finds nothing, and the right-handed attack's joints match testdata/golden/clip-attack.pose.json at 1e-4.
func TestClipAttack(t *testing.T) {
	dir := clipRig(t)
	for _, side := range []string{"right", "left"} {
		name := "attack_" + side
		r := clipRun(t, dir, "attack", "-side", side, "-name", name)
		g := r.Gait
		if g.Frames != 29 || g.Side != side || g.PlantError > 1e-5 || len(g.Events) != 1 || g.Events[0] != (anim.GaitEvent{Time: 0.5, Name: "hit", Payload: side}) {
			t.Fatalf("attack report = %+v, want 29 frames with a %s hit at 0.5 s", g, side)
		}
		if ev := clipEvents(t, dir, name); len(ev) != 1 || ev[0].Name != "hit" || ev[0].Payload != side || math.Abs(float64(ev[0].Time)-0.5) > 1e-6 {
			t.Errorf("clip events = %+v, want the hit at 0.5 s", ev)
		}
		cut, sc, c := playClip(t, dir, name, 933*time.Millisecond)
		arm, out := "upperarm_r", float32(-1)
		if side == "left" {
			arm, out = "upperarm_l", 1
		}
		c.Pose(0)
		feet := heroJoints(sc)
		rest := heroWorld(t, sc, arm)
		for n := 1; n <= c.Frames; n++ {
			c.Pose(c.Time(n))
			j := heroJoints(sc)
			for _, foot := range []string{"foot_l", "foot_r"} {
				if !j[foot].ApproxEqual(feet[foot], 1e-4) {
					t.Errorf("%s frame %d: %s at %v, want it held at %v", side, n, foot, j[foot], feet[foot])
				}
			}
		}
		// The arm hangs along -Y at rest.
		c.Pose(12 * time.Second / 30)
		if d := heroDir(t, sc, arm, rest, math3d.Vec3{Y: -1}); d.X*out < 0.5 || d.Z > 0 {
			t.Errorf("%s wind-up: arm points %v, want it out to its side and back", side, d)
		}
		c.Pose(15 * time.Second / 30)
		if d := heroDir(t, sc, arm, rest, math3d.Vec3{Y: -1}); d.Z < 0.6 || math.Abs(float64(d.Y)) > 0.6 {
			t.Errorf("%s hit: arm points %v, want it ahead and near level", side, d)
		}
		if codes := animContactCodes(t, dir, cut); len(codes) > 0 {
			t.Errorf("%s: check -anim-contacts:\n%s", side, strings.Join(codes, "\n"))
		}
		if side == "right" {
			assertPoseGolden(t, filepath.Join("testdata", "golden", "clip-attack.pose.json"), poseGolden(sc, c, 0, 5, 10, 13, 15, 18, 22, 28))
		}
	}
}

// TestClipJump generates a forward jump and one in place on the skinned template's rig: the takeoff and land events NSGo Game reads fall on the frames the feet leave and meet the ground, the hips fly a ballistic arc under gravity between them and land the distance ahead, the feet hold their toe-off contact before and stand flat where they land after, the skin never dips below the ground, check -anim-contacts finds nothing, and the joints match testdata/golden/clip-jump.pose.json at 1e-4.
func TestClipJump(t *testing.T) {
	dir := clipRig(t)
	g := clipRun(t, dir, "jump").Gait
	if g.Frames != 42 || g.PlantError > 1e-5 || g.AirTime != 0.466667 || len(g.Events) != 2 || g.Events[0].Name != "takeoff" || g.Events[0].Time != 0.433333 || g.Events[1].Name != "land" || g.Events[1].Time != 0.9 || g.Distance <= 0 || g.Height <= 0 {
		t.Fatalf("jump report = %+v, want 42 frames, a takeoff at 0.4333 s and a landing 14 frames later", g)
	}
	if ev := clipEvents(t, dir, "jump"); len(ev) != 2 || ev[0].Name != "takeoff" || ev[1].Name != "land" || math.Abs(float64(ev[1].Time)-0.9) > 1e-6 {
		t.Errorf("clip events = %+v, want takeoff and land", ev)
	}
	cut, sc, c := playClip(t, dir, "jump", 1367*time.Millisecond)
	const takeoff, land = 13, 27
	c.Pose(0)
	start := heroJoints(sc)
	var hipsY []float64
	for n := 0; n <= 41; n++ {
		c.Pose(time.Duration(n) * time.Second / 30)
		j := heroJoints(sc)
		if n >= takeoff && n <= land {
			hipsY = append(hipsY, float64(j["pelvis"].Y))
		}
		if n >= land {
			for _, foot := range []string{"foot_l", "foot_r"} {
				if want := start[foot].Add(math3d.Vec3{Z: float32(g.Distance)}); !j[foot].ApproxEqual(want, 1e-4) {
					t.Errorf("frame %d: %s at %v, want it landed at %v", n, foot, j[foot], want)
				}
			}
		}
		if n > takeoff && n < land && (j["foot_l"].Y <= start["foot_l"].Y || j["foot_r"].Y <= start["foot_r"].Y) {
			t.Errorf("frame %d: ankles at %v and %v, want both off the ground", n, j["foot_l"], j["foot_r"])
		}
	}
	// Under gravity alone the hips' height changes by g/fps^2 less each frame.
	for i := 2; i < len(hipsY); i++ {
		if d := hipsY[i] - 2*hipsY[i-1] + hipsY[i-2]; math.Abs(d+9.81/900) > 1e-4 {
			t.Errorf("frame %d: hips accelerate %.5f m/frame^2, want %.5f", takeoff+i, d, -9.81/900)
		}
	}
	slip, low := groundContact(t, sc, c)
	t.Logf("jump: planted skin slip %.2g m, lowest vertex %.2g m", slip, low)
	if slip > 2e-3 || low < -1e-3 {
		t.Errorf("planted skin slips %.4g m and reaches down to y = %.4g m; want a slip under 2 mm and nothing below -1 mm", slip, low)
	}
	if codes := animContactCodes(t, dir, cut); len(codes) > 0 {
		t.Errorf("check -anim-contacts:\n%s", strings.Join(codes, "\n"))
	}
	assertPoseGolden(t, filepath.Join("testdata", "golden", "clip-jump.pose.json"), poseGolden(sc, c, 0, 6, 10, 13, 17, 20, 24, 27, 31, 36, 41))

	up := clipRun(t, dir, "jump", "-in-place", "-name", "hop").Gait
	if up.Distance != 0 || !up.InPlace {
		t.Errorf("in-place jump report = %+v, want no distance", up)
	}
	_, sc, c = playClip(t, dir, "hop", 1367*time.Millisecond)
	for n := 1; n <= c.Frames; n++ {
		c.Pose(c.Time(n))
		if p := heroJoints(sc)["pelvis"]; math.Abs(float64(p.Z-start["pelvis"].Z)) > 1e-4 {
			t.Errorf("in-place jump frame %d: pelvis at %v, want it over its start", n, p)
		}
	}

	// A one-footed landing sets the leading foot down on the land frame, the land event naming it, and the other a few frames later, each where the two-footed jump lands it.
	one := clipRun(t, dir, "jump", "-land", "one", "-side", "left", "-name", "jump_one").Gait
	if one.Land != "one" || one.Side != "left" || one.PlantError > 1e-5 || len(one.Events) != 2 || one.Events[1] != (anim.GaitEvent{Time: 0.9, Name: "land", Payload: "left"}) {
		t.Fatalf("one-footed jump report = %+v, want a left-footed landing at 0.9 s", one)
	}
	if ev := clipEvents(t, dir, "jump_one"); len(ev) != 2 || ev[1].Name != "land" || ev[1].Payload != "left" || math.Abs(float64(ev[1].Time)-0.9) > 1e-6 {
		t.Errorf("one-footed clip events = %+v, want the land naming the left foot", ev)
	}
	cut, sc, c = playClip(t, dir, "jump_one", 1367*time.Millisecond)
	touch := -1
	for n := land; n <= 41; n++ {
		c.Pose(time.Duration(n) * time.Second / 30)
		j := heroJoints(sc)
		if want := start["foot_l"].Add(math3d.Vec3{Z: float32(g.Distance)}); !j["foot_l"].ApproxEqual(want, 1e-4) {
			t.Errorf("one-footed frame %d: foot_l at %v, want it landed at %v", n, j["foot_l"], want)
		}
		down := j["foot_r"].ApproxEqual(start["foot_r"].Add(math3d.Vec3{Z: float32(g.Distance)}), 1e-4)
		switch {
		case touch < 0 && down:
			touch = n
		case touch < 0 && j["foot_r"].Y <= start["foot_r"].Y:
			t.Errorf("one-footed frame %d: foot_r at %v, want it off the ground until it lands", n, j["foot_r"])
		case touch >= 0 && !down:
			t.Errorf("one-footed frame %d: foot_r at %v, want it planted since frame %d", n, j["foot_r"], touch)
		}
	}
	if touch <= land || touch > land+4 {
		t.Errorf("foot_r lands on frame %d, want 1 to 4 frames after the left foot's %d", touch, land)
	}
	slip, low = groundContact(t, sc, c)
	if slip > 2e-3 || low < -1e-3 {
		t.Errorf("one-footed: planted skin slips %.4g m and reaches down to y = %.4g m", slip, low)
	}
	if codes := animContactCodes(t, dir, cut); len(codes) > 0 {
		t.Errorf("one-footed: check -anim-contacts:\n%s", strings.Join(codes, "\n"))
	}
	assertPoseGolden(t, filepath.Join("testdata", "golden", "clip-jump-one.pose.json"), poseGolden(sc, c, 13, 20, 26, 27, 28, 29, 30, 31, 36, 41))

	rig := filepath.Join(dir, "rig.glb")
	for _, c := range []struct {
		args []string
		code int
		msg  string
	}{
		{[]string{"attack", "-side", "middle", rig}, ExitUsage, "-side must be left or right"},
		{[]string{"jump", "-side", "left", rig}, ExitUsage, "-side only with -land one"},
		{[]string{"jump", "-land", "three", rig}, ExitUsage, "-land must be one or both"},
		{[]string{"walk", "-side", "left", rig}, ExitUsage, "does not take -side"},
		{[]string{"jump", "-intensity", "3", rig}, ExitUsage, "-intensity must be"},
		{[]string{"jump", "-duration", "0.5", rig}, ExitFailed, "raise -duration or lower -height"},
	} {
		code, st, stderr := runCapture(t, append([]string{"clip"}, c.args...)...)
		if code != c.code || !strings.Contains(st+stderr, c.msg) {
			t.Errorf("clip %v: exit %d\n%s%s\nwant exit %d mentioning %q", c.args, code, st, stderr, c.code, c.msg)
		}
	}
}

// TestClipEditEvents carries an attack's and a jump's events through the edits, read back as NSGo Game reads them: a mirror keeps the hit's time and names the other arm, a reverse plays the jump's landing before its takeoff at length minus their times, a retime moves the hit into its trimmed span at twice the speed and a trim without it drops it, and a loop keeps it.
func TestClipEditEvents(t *testing.T) {
	dir := clipRig(t)
	clipRun(t, dir, "attack")
	clipRun(t, dir, "jump")
	for _, c := range []struct {
		args []string
		want []anim3d.ClipEvent
	}{
		{[]string{"mirror", "-clip", "attack", "-name", "attack_m"}, []anim3d.ClipEvent{{Time: 0.5, Name: "hit", Payload: "left"}}},
		{[]string{"reverse", "-clip", "jump", "-name", "jump_r"}, []anim3d.ClipEvent{{Time: 0.466667, Name: "land"}, {Time: 0.933333, Name: "takeoff"}}},
		{[]string{"retime", "-clip", "attack", "-speed", "2", "-trim", "0.2,0.8", "-name", "attack_t"}, []anim3d.ClipEvent{{Time: 0.15, Name: "hit", Payload: "right"}}},
		{[]string{"retime", "-clip", "attack", "-trim", "0.6,0.9", "-name", "attack_tail"}, nil},
		{[]string{"loop", "-clip", "attack", "-name", "attack_loop"}, []anim3d.ClipEvent{{Time: 0.5, Name: "hit", Payload: "right"}}},
	} {
		r := clipRun(t, dir, c.args...)
		got := clipEvents(t, dir, r.Clip)
		if len(got) != len(c.want) || len(r.Edit.Events) != len(c.want) {
			t.Errorf("clip %v: events %+v, report %+v, want %+v", c.args, got, r.Edit.Events, c.want)
			continue
		}
		for i, w := range c.want {
			if g := got[i]; g.Name != w.Name || g.Payload != w.Payload || math.Abs(float64(g.Time-w.Time)) > 1e-5 {
				t.Errorf("clip %v: event %d = %+v, want %+v", c.args, i, g, w)
			}
		}
	}
}

// TestClipM6Actions generates idle_alt, attack1, attack2, hit and cast on the skinned template's rig: each reports its length and events and passes check -anim-contacts; the feet hold where they stand but for the attacks' front foot, which steps well ahead, stands still there and steps back to where it started, so a foot on the ground never slides; and its timing shows a key pose whose neighbouring spans' speed peaks differ by more than twice, an anticipation or a follow-through.
func TestClipM6Actions(t *testing.T) {
	dir := clipRig(t)
	for _, c := range []struct {
		op, event, step string
		frames          int
	}{{"idle_alt", "", "", 181}, {"attack1", "hit", "foot_l", 38}, {"attack2", "hit", "foot_r", 41}, {"hit", "", "", 27}, {"cast", "cast", "", 44}} {
		g := clipRun(t, dir, c.op).Gait
		if g.Frames != c.frames || g.PlantError > 1e-5 {
			t.Errorf("%s report = %+v, want %d frames with the feet planted", c.op, g, c.frames)
		}
		if (c.event == "") != (len(g.Events) == 0) || (c.event != "" && g.Events[0].Name != c.event) {
			t.Errorf("%s events = %+v, want %q", c.op, g.Events, c.event)
		}
		cut, sc, cl := playClip(t, dir, c.op, time.Duration(g.Duration*float64(time.Second)))
		cl.Pose(0)
		feet := heroJoints(sc)
		prev, reach := feet, float32(0)
		for n := 1; n <= cl.Frames; n++ {
			cl.Pose(cl.Time(n))
			j := heroJoints(sc)
			for _, foot := range []string{"foot_l", "foot_r"} {
				if foot != c.step {
					if !j[foot].ApproxEqual(feet[foot], 1e-4) {
						t.Errorf("%s frame %d: %s at %v, want it held at %v", c.op, n, foot, j[foot], feet[foot])
					}
					continue
				}
				reach = max(reach, j[foot].Z-feet[foot].Z)
				grounded := func(v math3d.Vec3) bool { return math.Abs(float64(v.Y-feet[foot].Y)) < 1e-4 }
				if grounded(j[foot]) && grounded(prev[foot]) && !j[foot].ApproxEqual(prev[foot], 1e-4) {
					t.Errorf("%s frame %d: %s slides on the ground from %v to %v", c.op, n, foot, prev[foot], j[foot])
				}
				if n == cl.Frames && !j[foot].ApproxEqual(feet[foot], 1e-4) {
					t.Errorf("%s: %s ends at %v, want it back at %v", c.op, foot, j[foot], feet[foot])
				}
			}
			prev = j
		}
		if c.step != "" && reach < 0.15 {
			t.Errorf("%s: %s steps %.3g m ahead, want over 0.15 m", c.op, c.step, reach)
		}
		if codes := animContactCodes(t, dir, cut); len(codes) > 0 {
			t.Errorf("%s: check -anim-contacts:\n%s", c.op, strings.Join(codes, "\n"))
		}
		_, st, _ := runCapture(t, "check", filepath.Join(dir, "skinned.scene.yaml"), "-anim", cut, "-anim-contacts", "-fps", "30", "-json")
		var r checkResult
		decodeOne(t, st, &r)
		if r.AnimContacts == nil || r.AnimContacts.Timing == nil || r.AnimContacts.Timing.PeakRatio <= 2 {
			t.Errorf("%s animContacts %+v, want a timing peak ratio above 2", c.op, r.AnimContacts)
		}
	}
}

// TestTimingOf finds the key poses at the dips between speed peaks and the largest ratio of neighbouring peaks, merging a shallow dip into the spans around it.
func TestTimingOf(t *testing.T) {
	// A slow wind-up, a hold, a fast strike with a wobble in it, and a settle.
	speeds := []float64{0.1, 0.2, 0.1, 0.01, 0.5, 1, 0.9, 1, 0.4, 0.02, 0.1, 0.05}
	tm := timingOf(speeds, 30, 13)
	if want := []int{1, 5, 11, 13}; len(tm.KeyPoses) != len(want) || tm.KeyPoses[0] != want[0] || tm.KeyPoses[1] != want[1] || tm.KeyPoses[2] != want[2] || tm.KeyPoses[3] != want[3] {
		t.Errorf("key poses %v, want %v", tm.KeyPoses, want)
	}
	if math.Abs(tm.PeakRatio-10) > 1e-6 || len(tm.Peaks) != 3 {
		t.Errorf("peaks %v ratio %g, want three spans and 1/0.1", tm.Peaks, tm.PeakRatio)
	}
}

func TestClipGaitFootsteps(t *testing.T) {
	dir := clipRig(t)
	for _, kind := range []string{"walk", "run"} {
		rep := clipRun(t, dir, kind, "-cadence", "120", "-fps", "25", "-cycles", "2", "-in-place").Gait
		got := clipEvents(t, dir, kind)
		if len(got) != 4 || len(rep.Events) != 4 {
			t.Fatalf("%s steps = %+v, report %+v", kind, got, rep.Events)
		}
		for i, at := range []float32{0, .52, 1, 1.52} {
			side := []string{"left", "right"}[i%2]
			if got[i].Name != "footstep" || got[i].Payload != side || got[i].Time != at || float32(rep.Events[i].Time) != at {
				t.Fatalf("%s steps = %+v", kind, got)
			}
		}
	}
}
