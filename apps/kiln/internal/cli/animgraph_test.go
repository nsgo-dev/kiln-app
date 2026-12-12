package cli

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/game/pkg/gltf"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

// heroGraph is an animation graph over the skinned template's rig: a speed blend space from idle through walk to run, and a rest state a bool switches to.
const heroGraph = `type: animgraph
version: 1
model: rig.glb
params:
  - {name: speed, type: float}
  - {name: rest, type: bool}
root:
  layers:
    - name: base
      machine:
        entry: locomotion
        states:
          - name: locomotion
            blend1d:
              param: speed
              samples:
                - {at: 0, clip: idle}
                - {at: 1.4, clip: walk}
                - {at: 3, clip: run}
          - name: resting
            clip: idle
        transitions:
          - {from: locomotion, to: resting, when: rest, xfade: 0.2}
`

// graphRig is the skinned template's rig with in-place walk and run clips and an idle, and hero.animgraph.yaml beside it.
func graphRig(t *testing.T) string {
	t.Helper()
	dir := clipRig(t)
	clipRun(t, dir, "walk", "-in-place")
	clipRun(t, dir, "run", "-in-place")
	clipRun(t, dir, "idle", "-duration", "2")
	writeTestFile(t, filepath.Join(dir, "hero.animgraph.yaml"), heroGraph)
	return dir
}

func checkGraphFile(t *testing.T, path string) (int, []diag.Diagnostic) {
	t.Helper()
	code, st, _ := runCapture(t, "check", path, "-json")
	var r result
	decodeOne(t, st, &r)
	return code, r.Diagnostics
}

// TestCheckAnimGraph checks that kiln check validates an animation graph against its model with NSGo Game's loader, locating a clip the model lacks and a missing model in the graph file.
func TestCheckAnimGraph(t *testing.T) {
	dir := graphRig(t)
	graph := filepath.Join(dir, "hero.animgraph.yaml")
	if code, ds := checkGraphFile(t, graph); code != ExitOK || len(ds) != 0 {
		t.Fatalf("check of a valid graph: exit %d, %+v", code, ds)
	}

	bad := filepath.Join(dir, "bad.animgraph.yaml")
	writeTestFile(t, bad, strings.Replace(heroGraph, "clip: run}", "clip: jog}", 1))
	code, ds := checkGraphFile(t, bad)
	if code != ExitFailed || len(ds) != 1 || ds[0].Code != diag.CodeAnimParse || ds[0].File != bad || ds[0].Line != 19 || !strings.Contains(ds[0].Message, "jog") {
		t.Fatalf("check of a graph naming a clip the model lacks: exit %d, %+v; want one anim-parse error on line 19 naming jog", code, ds)
	}

	if err := os.Mkdir(filepath.Join(dir, "anims"), 0o755); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "anims", "lost.animgraph.yaml")
	writeTestFile(t, sub, strings.Replace(heroGraph, "model: rig.glb", "model: models/rig.glb", 1))
	code, ds = checkGraphFile(t, sub)
	if code != ExitFailed || len(ds) != 1 || ds[0].Code != diag.CodeMissingAsset || ds[0].Line != 3 {
		t.Fatalf("check of a graph whose model is missing: exit %d, %+v; want one missing-asset error on line 3", code, ds)
	}
	// A model path from a directory above the graph, such as the project root, resolves.
	up := filepath.Join(dir, "anims", "up.animgraph.yaml")
	writeTestFile(t, up, heroGraph)
	if code, ds := checkGraphFile(t, up); code != ExitOK || len(ds) != 0 {
		t.Fatalf("check of a graph naming its model from the directory above: exit %d, %+v", code, ds)
	}
}

// TestClipGraph checks kiln clip graph: a sweep of the speed blend space starts at the idle pose, a -state plays that state's clip, a bool parameter takes the graph's transition, and the written clip plays in a cutscene.
func TestClipGraph(t *testing.T) {
	dir := graphRig(t)
	graph := filepath.Join(dir, "hero.animgraph.yaml")

	sweep := clipRun(t, dir, "graph", "-graph", graph, "-set", "speed=0:3", "-duration", "2", "-name", "sweep").Graph
	if sweep == nil || sweep.Frames != 61 || sweep.Duration != 2 || !slices.Equal(sweep.States["base"], []string{"locomotion"}) {
		t.Fatalf("sweep report = %+v, want 61 frames over 2 s in locomotion", sweep)
	}
	g := newGLBPoser(t, filepath.Join(dir, "rig.glb"))
	idle0, sweep0 := g.pose(t, "idle", 0), g.pose(t, "sweep", 0)
	for name, p := range idle0 {
		if !sweep0[name].ApproxEqual(p, 1e-4) {
			t.Errorf("sweep at speed 0 has %s at %v, want the idle's %v", name, sweep0[name], p)
		}
	}
	if end := g.pose(t, "sweep", 2); end["foot_l"].ApproxEqual(g.pose(t, "idle", 2)["foot_l"], 1e-3) {
		t.Error("sweep at speed 3 still holds the idle's left foot")
	}

	rest := clipRun(t, dir, "graph", "-graph", graph, "-state", "resting", "-duration", "1").Graph
	if !slices.Equal(rest.States["base"], []string{"resting"}) {
		t.Fatalf("-state resting played %v", rest.States)
	}
	g = newGLBPoser(t, filepath.Join(dir, "rig.glb"))
	for _, at := range []float64{0, 0.5, 1} {
		want, got := g.pose(t, "idle", at), g.pose(t, "resting", at)
		for name, p := range want {
			if !got[name].ApproxEqual(p, 1e-4) {
				t.Errorf("resting at %g s has %s at %v, want the idle's %v", at, name, got[name], p)
			}
		}
	}

	switched := clipRun(t, dir, "graph", "-graph", graph, "-set", "rest=true", "-duration", "1", "-name", "settle").Graph
	if !slices.Equal(switched.States["base"], []string{"locomotion", "resting"}) {
		t.Fatalf("-set rest=true played %v, want locomotion then resting", switched.States)
	}

	if _, _, c := playClip(t, dir, "sweep", 2*time.Second); c.Frames != 60 {
		t.Fatalf("a cutscene playing the sweep has %d frames at 30 fps, want 60", c.Frames)
	}

	rig := filepath.Join(dir, "rig.glb")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"-set", "pace=1"}, `no parameter "pace"`},
		{[]string{"-set", "rest=1"}, "takes true or false"},
		{[]string{"-state", "fly"}, "no machine layer"},
	} {
		code, st, _ := runCapture(t, append(append([]string{"clip", "graph", "-graph", graph, "-json"}, tc.args...), rig)...)
		var r clipResult
		decodeOne(t, st, &r)
		if code != ExitFailed || !strings.Contains(r.Error, tc.want) {
			t.Errorf("clip graph %v: exit %d, error %q; want one containing %q", tc.args, code, r.Error, tc.want)
		}
	}
}

func TestClipGraphEvents(t *testing.T) {
	dir := clipRig(t)
	clipRun(t, dir, "jump")
	graph := filepath.Join(dir, "jump.animgraph.yaml")
	writeTestFile(t, graph, `type: animgraph
version: 1
model: rig.glb
root:
  layers:
    - name: base
      machine:
        entry: air
        states:
          - {name: air, clip: jump, loop: true}
`)
	clipRun(t, dir, "graph", "-graph", graph, "-duration", "2.5", "-fps", "10", "-name", "repeat")
	events := clipEvents(t, dir, "repeat")
	if len(events) != 4 {
		t.Fatalf("jump events = %+v", events)
	}
	for i, at := range []float32{.5, .9, 1.8, 2.3} {
		if events[i].Name != []string{"takeoff", "land"}[i%2] || events[i].Time != at {
			t.Fatalf("jump events = %+v", events)
		}
	}
}

func TestClipGraphLayerFootsteps(t *testing.T) {
	dir := clipRig(t)
	clipRun(t, dir, "walk", "-in-place", "-cadence", "120")
	clipRun(t, dir, "mirror", "-clip", "walk", "-name", "opposite")
	graph := filepath.Join(dir, "steps.animgraph.yaml")
	writeTestFile(t, graph, `type: animgraph
version: 1
model: rig.glb
root:
  layers:
    - name: base
      machine:
        entry: forward
        states:
          - {name: forward, clip: walk, speed: 2}
    - name: overlay
      machine:
        entry: other
        states:
          - {name: other, clip: opposite, speed: 2}
`)
	rep := clipRun(t, dir, "graph", "-graph", graph, "-duration", "0.4", "-fps", "10", "-name", "paired").Graph
	events := clipEvents(t, dir, "paired")
	if len(events) != 4 || len(rep.Events) != 4 {
		t.Fatalf("steps = %+v, report %+v", events, rep.Events)
	}
	for i, side := range []string{"left", "right", "right", "left"} {
		e, r := events[i], rep.Events[i]
		if e.Name != "footstep" || e.Payload != side || e.Time != []float32{.1, .3}[i/2] || r.Name != e.Name || r.Payload != e.Payload || r.Time != e.Time {
			t.Fatalf("steps = %+v, report %+v", events, rep.Events)
		}
	}
}

func TestClipGraphMorphs(t *testing.T) {
	dir, node := faceClipRig(t)
	clipRun(t, dir, "idle", "-duration", "1")
	graph := filepath.Join(dir, "face.animgraph.yaml")
	writeTestFile(t, graph, `type: animgraph
version: 1
model: rig.glb
params:
  - {name: amount, type: float}
root:
  layers:
    - name: base
      machine:
        entry: mix
        states:
          - name: mix
            blend1d:
              param: amount
              samples:
                - {at: 0, clip: idle}
                - {at: 1, clip: face}
`)
	clipRun(t, dir, "graph", "-graph", graph, "-set", "amount=0:1", "-duration", "1", "-fps", "24", "-name", "ramp")
	doc := loadGLBDoc(t, filepath.Join(dir, "rig.glb"))
	ai := slices.IndexFunc(doc.Animations, func(a gltf.Animation) bool { return a.Name == "ramp" })
	if ai < 0 {
		t.Fatal("missing graph clip")
	}
	g := newGLBPoser(t, filepath.Join(dir, "rig.glb"))
	end, bind := g.pose(t, "ramp", 1), g.pose(t, "face", 1)
	for _, joint := range clipJoints {
		if !end[joint].ApproxEqual(bind[joint], 1e-5) {
			t.Fatalf("face-only endpoint moved %s from %v to %v", joint, bind[joint], end[joint])
		}
	}
	for i, want := range [][3]float32{{}, {.125, 0, .025}, {.5, 0, .1}, {.375, .1875, .45}} {
		at := float32(i) / 4
		got, ok := gltf.SampleMorphWeights(doc.Animations[ai], node, at, nil)
		if !ok || !slices.EqualFunc(got, want[:], func(a, b float32) bool { return math.Abs(float64(a-b)) < 1e-5 }) {
			t.Fatalf("at %g got %v, want %v", at, got, want)
		}
	}
}

func TestClipGraphStepHold(t *testing.T) {
	dir := clipRig(t)
	path := filepath.Join(dir, "rig.glb")
	doc := loadGLBDoc(t, path)
	pelvis := slices.IndexFunc(doc.Nodes, func(n gltf.Node) bool { return n.Name == "pelvis" })
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	head := slices.IndexFunc(doc.Nodes, func(n gltf.Node) bool { return n.Name == "head" })
	hold := scene.GLBNodeAnimation{Name: "hold", Times: []float32{0, .5, 1}, Channels: []scene.GLBNodeChannel{
		{Node: pelvis, Path: "translation", Interpolation: "STEP", Values: []float32{0, .92, 0, .3, .92, 0, 0, .92, 0}},
		{Node: head, Path: "translation", Interpolation: "LINEAR", Times: []float32{0, .375, 1}, Values: []float32{0, .34, 0, .12, .34, 0, 0, .34, 0}},
		{Node: pelvis, Path: "scale", Interpolation: "CUBICSPLINE", Times: []float32{0, 1}, Values: []float32{0, 0, 0, 1, 1, 1, 2, 0, 0, 0, 0, 0, 1, 1, 1, 0, 0, 0}},
	}}
	data, _, err = scene.AppendGLBAnimations(data, []scene.GLBNodeAnimation{hold})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	graph := filepath.Join(dir, "hold.animgraph.yaml")
	writeTestFile(t, graph, `type: animgraph
version: 1
model: rig.glb
root:
  layers:
    - name: body
      machine:
        entry: hold
        states:
          - {name: hold, clip: hold, loop: false}
`)
	clipRun(t, dir, "graph", "-graph", graph, "-duration", "1", "-fps", "24", "-name", "baked")
	p := newGLBPoser(t, path)
	animation := func(doc *gltf.Document, name string) gltf.Animation {
		t.Helper()
		for _, a := range doc.Animations {
			if a.Name == name {
				return a
			}
		}
		t.Fatalf("missing clip %s", name)
		return gltf.Animation{}
	}
	baked := animation(p.doc, "baked")
	for _, source := range hold.Channels {
		i := slices.IndexFunc(baked.Channels, func(c gltf.AnimationChannel) bool {
			return string(c.Path) == source.Path && c.TargetNode == source.Node
		})
		if i < 0 || string(baked.Channels[i].Interpolation) != source.Interpolation || !slices.Equal(baked.Channels[i].Values, source.Values) {
			t.Fatalf("lost original keys for %s", source.Path)
		}
	}
	for frame := range 97 {
		at := float64(frame) / 96
		want := p.pose(t, "hold", at)["pelvis"]
		got := p.pose(t, "baked", at)["pelvis"]
		if !got.ApproxEqual(want, 1e-5) || (frame == 24 && want.X != 0) {
			t.Fatalf("frame %d pelvis %v, want held source %v", frame, got, want)
		}
	}

	// Both half-second switches fall between samples on the 3 fps grid.
	writeTestFile(t, graph, `type: animgraph
version: 1
model: rig.glb
root:
  layers:
    - {name: body, clip: hold, loop: true}
`)
	clipRun(t, dir, "graph", "-graph", graph, "-duration", "1.75", "-fps", "3", "-name", "repeat")
	p = newGLBPoser(t, path)
	for _, at := range []float64{.49, .5, .99, 1, 1.49, 1.5, 1.75} {
		want := p.pose(t, "hold", math.Mod(at, 1))["pelvis"]
		if got := p.pose(t, "repeat", at)["pelvis"]; !got.ApproxEqual(want, 1e-5) {
			t.Fatalf("loop at %g got %v, want %v", at, got, want)
		}
	}
	writeTestFile(t, graph, `type: animgraph
version: 1
model: rig.glb
root:
  layers:
    - name: body
      machine:
        entry: fast
        states:
          - {name: fast, clip: hold, speed: 2, loop: false}
`)
	clipRun(t, dir, "graph", "-graph", graph, "-duration", "1", "-fps", "24", "-name", "fast")
	p = newGLBPoser(t, path)
	if got := p.pose(t, "fast", .25)["pelvis"]; !got.ApproxEqual(p.pose(t, "hold", .5)["pelvis"], 1e-5) {
		t.Fatalf("retimed graph overwritten by source: %v", got)
	}

	clipRun(t, dir, "retime", "-clip", "hold", "-speed", "0.5", "-trim", "0.125,0.875", "-fps", "3", "-name", "slow")
	clipRun(t, dir, "retime", "-clip", "hold", "-speed", "2", "-fps", "3", "-name", "double")
	clipRun(t, dir, "retime", "-clip", "hold", "-trim", "0.6,0.9", "-fps", "3", "-name", "late")
	p = newGLBPoser(t, path)
	for _, tc := range []struct {
		name                 string
		start, speed, length float64
	}{
		{"slow", .125, .5, 1.5}, {"double", 0, 2, .5}, {"fast", 0, 2, 1}, {"late", .6, 1, .3},
	} {
		for i := range 129 {
			at := tc.length * float64(i) / 128
			sample := func(name string, at float64) (float32, float32, float32) {
				p.pose(t, name, at)
				tr := p.player.LocalTransform(pelvis)
				return tr.Pos.X, tr.Scale.X, p.player.LocalTransform(head).Pos.X
			}
			x, scale, headX := sample(tc.name, at)
			wantX, wantScale, wantHead := sample("hold", tc.start+at*tc.speed)
			if math.Abs(float64(headX-wantHead)) > 1e-5 {
				t.Errorf("%s at %g: head %g, want %g", tc.name, at, headX, wantHead)
				break
			}
			if x != wantX || math.Abs(float64(scale-wantScale)) > 1e-5 {
				t.Errorf("%s at %g: pelvis (%g, %g), want (%g, %g)", tc.name, at, x, scale, wantX, wantScale)
				break
			}
		}
	}
}
