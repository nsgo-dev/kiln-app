package anim

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/nsgo-dev/game/pkg/anim3d"
	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/math3d"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

// vrmRig returns a document holding a full VRM humanoid skeleton, fingers, eyes and jaw included, standing on Y = 0 and facing +Z with its arms hanging, and a face node whose mesh has a blink and one other morph target.
func vrmRig(t *testing.T) *gltf.Document {
	t.Helper()
	doc := &gltf.Document{}
	add := func(name string, parent int, x, y, z float32) int {
		doc.Nodes = append(doc.Nodes, gltf.Node{Name: name, Parent: parent, Translation: math3d.Vec3{X: x, Y: y, Z: z}, Rotation: math3d.QuatIdentity(), Scale: math3d.Vec3{X: 1, Y: 1, Z: 1}, Mesh: -1, Skin: -1, Camera: -1, Light: -1})
		i := len(doc.Nodes) - 1
		if parent >= 0 {
			doc.Nodes[parent].Children = append(doc.Nodes[parent].Children, i)
		}
		return i
	}
	hips := add("Hips", -1, 0, 0.9, 0)
	spine := add("Spine", hips, 0, 0.1, 0)
	chest := add("Chest", spine, 0, 0.1, 0)
	upper := add("UpperChest", chest, 0, 0.1, 0)
	neck := add("Neck", upper, 0, 0.12, 0)
	head := add("Head", neck, 0, 0.08, 0)
	add("Jaw", head, 0, -0.03, 0.05)
	add("LeftEye", head, 0.03, 0.05, 0.07)
	add("RightEye", head, -0.03, 0.05, 0.07)
	for _, sd := range []struct {
		name string
		x    float32
	}{{"Left", 1}, {"Right", -1}} {
		s := sd.x
		sh := add(sd.name+"Shoulder", upper, 0.05*s, 0.08, 0)
		ua := add(sd.name+"UpperArm", sh, 0.1*s, 0, 0)
		la := add(sd.name+"LowerArm", ua, 0.05*s, -0.25, 0)
		hand := add(sd.name+"Hand", la, 0.02*s, -0.22, 0)
		// The palm faces the body, the thumb forward and on the palm's side.
		for _, f := range []struct {
			name string
			z    float32
		}{{"Index", 0.02}, {"Middle", 0}, {"Ring", -0.015}, {"Little", -0.03}} {
			p := add(sd.name+f.name+"Proximal", hand, 0, -0.08, f.z)
			m := add(sd.name+f.name+"Intermediate", p, 0, -0.03, 0)
			add(sd.name+f.name+"Distal", m, 0, -0.025, 0)
		}
		mc := add(sd.name+"ThumbMetacarpal", hand, -0.015*s, -0.02, 0.02)
		pr := add(sd.name+"ThumbProximal", mc, -0.01*s, -0.03, 0.01)
		add(sd.name+"ThumbDistal", pr, -0.005*s, -0.02, 0.005)
		ul := add(sd.name+"UpperLeg", hips, 0.08*s, -0.05, 0)
		ll := add(sd.name+"LowerLeg", ul, 0, -0.42, 0)
		foot := add(sd.name+"Foot", ll, 0, -0.38, 0)
		add(sd.name+"Toes", foot, 0, -0.04, 0.1)
	}
	face := add("Face", head, 0, 0, 0)
	doc.Nodes[face].Mesh = 0
	doc.Meshes = []gltf.Mesh{{Name: "Face", Primitives: []gltf.Primitive{{Targets: make([]gltf.MorphTarget, 2)}}, Extras: json.RawMessage(`{"targetNames":["aa","blink"]}`)}}
	if err := doc.ComputeWorldMatrices(); err != nil {
		t.Fatal(err)
	}
	return doc
}

// gaitFrames generates kind on doc and returns the clip, the rig's pose helper and every key's local transforms.
func gaitFrames(t *testing.T, doc *gltf.Document, kind string) (scene.GLBNodeAnimation, GaitReport, *rigPose, [][]math3d.Transform) {
	t.Helper()
	an, rep, err := Gait(doc, GaitOptions{Kind: kind, FPS: 30})
	if err != nil {
		t.Fatalf("%s: %v", kind, err)
	}
	rig, err := anim3d.NewRigAllSkins(doc)
	if err != nil {
		t.Fatal(err)
	}
	rp := newRigPose(rig)
	frames, err := clipFrames(rp, an)
	if err != nil {
		t.Fatal(err)
	}
	return an, rep, rp, frames
}

func boneOf(t *testing.T, rp *rigPose, name string) int {
	t.Helper()
	j, ok := rp.rig.BoneIndex(name)
	if !ok {
		t.Fatalf("no bone %s", name)
	}
	return j
}

// blinkKeys returns the blink weight of each key of an, from its weights channel on the face node.
func blinkKeys(t *testing.T, an scene.GLBNodeAnimation) []float32 {
	t.Helper()
	for _, ch := range an.Channels {
		if ch.Path == "weights" {
			if len(ch.Values) != 2*len(an.Times) {
				t.Fatalf("weights channel has %d values for %d keys of 2 targets", len(ch.Values), len(an.Times))
			}
			var out []float32
			for k := range an.Times {
				if ch.Values[2*k] != 0 {
					t.Fatalf("key %d keys aa at %g, want only the blink", k, ch.Values[2*k])
				}
				out = append(out, ch.Values[2*k+1])
			}
			return out
		}
	}
	return nil
}

// TestGaitDetail generates every clip on a full VRM skeleton: the fingers curl toward the palm into a fist at an attack's strike and open away from it at a cast's release, the eyes, jaw and upper chest move, the face's blink shape is keyed alone and shuts the eyes in the hit, every one-shot ends where it started and idle_alt and idle end on their first key.
func TestGaitDetail(t *testing.T) {
	doc := vrmRig(t)
	// tipIn returns how far the right index fingertip sits toward the palm, in the hand's own frame, from where it is at rest.
	tipIn := func(rp *rigPose, f []math3d.Transform) float64 {
		g := rp.globals(f)
		hand, tip := boneOf(t, rp, "RightHand"), boneOf(t, rp, "RightIndexDistal")
		local := g[hand].Inverse().TransformPoint(g[tip].Pos)
		rest := rp.restG[hand].Inverse().TransformPoint(rp.restG[tip].Pos)
		// The right palm faces +X at rest, toward the body.
		palm := rp.restG[hand].Inverse().Rot.RotateVec3(math3d.Vec3{X: 1})
		return float64(local.Sub(rest).Dot(palm))
	}
	turned := func(rp *rigPose, frames [][]math3d.Transform, name string) bool {
		j := boneOf(t, rp, name)
		for _, f := range frames {
			if !f[j].Rot.ApproxEqual(rp.restLocal[j].Rot, 1e-4) {
				return true
			}
		}
		return false
	}
	for _, kind := range []string{GaitIdle, GaitIdleAlt, GaitWalk, GaitRun, GaitJump, GaitAttack1, GaitAttack2, GaitHit, GaitCast} {
		an, rep, rp, frames := gaitFrames(t, doc, kind)
		for _, name := range []string{"LeftEye", "RightIndexProximal", "LeftMiddleIntermediate", "UpperChest"} {
			if kind != GaitWalk && kind != GaitRun && !turned(rp, frames, name) {
				t.Errorf("%s never turns %s", kind, name)
			}
		}
		if kind != GaitIdle && kind != GaitWalk && kind != GaitIdleAlt && !turned(rp, frames, "Jaw") {
			t.Errorf("%s never opens the jaw", kind)
		}
		last := len(frames) - 1
		if kind != GaitWalk && kind != GaitRun && kind != GaitJump {
			for j := range frames[0] {
				if !frames[last][j].Rot.ApproxEqual(frames[0][j].Rot, 1e-3) {
					t.Errorf("%s: %s ends at %v, want its first key %v", kind, rp.rig.BoneName(j), frames[last][j].Rot, frames[0][j].Rot)
				}
			}
		}
		blink := blinkKeys(t, an)
		switch kind {
		case GaitAttack1:
			hit := int(math.Round(rep.Events[0].Time * 30))
			if in := tipIn(rp, frames[hit]); in < 0.01 {
				t.Errorf("attack1 hit: fingertip %.4g m toward the palm, want a fist", in)
			}
		case GaitCast:
			release := int(math.Round(rep.Events[0].Time*30)) + 2
			if in := tipIn(rp, frames[release]); in > -0.001 {
				t.Errorf("cast release: fingertip %.4g m toward the palm, want the hand open", in)
			}
		case GaitHit:
			shut := false
			for k, w := range blink {
				shut = shut || (w == 1 && an.Times[k] < 0.25)
			}
			if !shut || blink[len(blink)-1] != 0 {
				t.Errorf("hit blink %v, want the eyes shut at the blow and open at the end", blink)
			}
		case GaitIdle, GaitIdleAlt:
			if len(blink) == 0 || blink[0] != blink[len(blink)-1] {
				t.Errorf("%s blink %v, want blinks that loop", kind, blink)
			}
		}
	}
}

// TestActionFlowKeys passes through a flow key at the speed of the keys around it and stops on a hold.
func TestActionFlowKeys(t *testing.T) {
	a := &action{S: 1, intensity: 1, duration: 1, keys: []actionKey{{t: 0}, {t: 0.5, lean: 10, flow: true}, {t: 1, lean: 20}}}
	speed := func(t float64) float64 { return (a.at(t+1e-4).lean - a.at(t-1e-4).lean) / 2e-4 }
	if v := speed(0.5); math.Abs(v-20*math.Pi/180) > 1e-3 {
		t.Errorf("speed at the flow key %g rad/s, want 20 deg/s", v)
	}
	if v := speed(0.9999); math.Abs(v) > 1e-2 {
		t.Errorf("speed into the hold %g, want 0", v)
	}
	if got := a.at(0.5).lean; math.Abs(got-10*math.Pi/180) > 1e-9 {
		t.Errorf("lean at the flow key %g", got)
	}
}

// TestIdleShiftAndBlink checks the idle's weight path loops and gathers before crossing, and a blink shuts and opens within a quarter second.
func TestIdleShiftAndBlink(t *testing.T) {
	if idleShift(0) != idleShift(1) || idleShift(0.12) <= idleShift(0) || idleShift(0.36) != -1 {
		t.Errorf("idleShift: %g %g %g %g", idleShift(0), idleShift(0.12), idleShift(0.36), idleShift(1))
	}
	if blinkAt(0.09, []float64{0}) != 1 || blinkAt(0.25, []float64{0}) != 0 || blinkAt(-0.01, []float64{0}) != 0 {
		t.Error("blinkAt does not shut at 0.09 s and open by 0.25 s")
	}
	if y, _ := gazeAt(1, []fixation{{0, 0, 0}, {0.5, 10, 0}}); math.Abs(y-10*math.Pi/180) > 1e-9 {
		t.Errorf("gazeAt held %g", y)
	}
}

func TestRetargetFaceBindings(t *testing.T) {
	src, dst := vrmRig(t), vrmRig(t)
	face := len(src.Nodes) - 1
	src.Nodes = append(src.Nodes, gltf.Node{Name: "Lashes", Mesh: 0})
	dst.Nodes[face].Weights = []float32{.3, .4}
	dst.Meshes[0].Extras = json.RawMessage(`{"targetNames":["blink","smile"]}`)
	clip := gltf.Animation{Channels: []gltf.AnimationChannel{
		{TargetNode: face, Path: gltf.PathWeights, Stride: 2, Times: []float32{0, 1}, Values: []float32{0, .2, 0, 1}, Interpolation: gltf.InterpolationStep},
		{TargetNode: face + 1, Path: gltf.PathWeights, Stride: 2, Times: []float32{0, 1}, Values: []float32{0, .5, 0, .8}, Interpolation: gltf.InterpolationLinear},
	}}
	out := scene.GLBNodeAnimation{Times: []float32{0, .5, 1}}
	count, err := retargetMorphs(&out, src, dst, &clip)
	if err != nil || count != 1 || len(out.Channels) != 1 {
		t.Fatalf("matching face: %v %+v", err, out)
	}
	values := out.Channels[0].Values
	for i, want := range []float32{.2, .4, .2, .4, 1, .4} {
		if values[i] != want {
			t.Fatalf("step or default mismatch: %v", values)
		}
	}
	dst.Nodes[face].Name = "Unknown"
	out.Channels = nil
	if n, err := retargetMorphs(&out, src, dst, &clip); err != nil || n != 0 || len(out.Channels) != 0 {
		t.Fatalf("ambiguous target animated: %v %+v", err, out)
	}
	dst.Nodes[face].Name = "Face"
	dst.Meshes[0].Extras = json.RawMessage(`{"targetNames":["blink","blink"]}`)
	if n, err := retargetMorphs(&out, src, dst, &clip); err != nil || n != 0 || len(out.Channels) != 0 {
		t.Fatalf("duplicate targets animated: %v %+v", err, out)
	}
}

func TestRetargetEventBetweenFrames(t *testing.T) {
	clip := &anim3d.Clip{Events: []anim3d.ClipEvent{
		{Time: .127, Name: "footstep", Payload: "right", Data: map[string]any{"surface": "slate"}},
		{Time: .127, Name: "accent"},
	}}
	got := glbAnimation(clip, -1).Events
	if len(got) != 2 || got[0].Time != .127 || got[0].Name != "footstep" || got[0].Payload != "right" || got[0].Data["surface"] != "slate" || got[1].Name != "accent" {
		t.Fatalf("event order, timing or data changed: %+v", got)
	}
}
