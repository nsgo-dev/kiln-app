package anim

import (
	"math"
	"slices"

	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/math3d"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

// relaxedCurl is how far a hand at rest curls its fingers toward a fist: a hanging hand's fingers fall loosely bent.
const relaxedCurl = 0.3

// detailState is what the detail layer poses at one time: each hand's curl toward a fist ([0] the left; below 0 the hand opens and spreads its fingers) and its wrist's swing back from the forearm in radians, the eyes' turn to the rig's left and up in radians, the jaw's opening in radians and the eyelids' blink from 0 to 1.
type detailState struct {
	hand, wrist [2]float64
	yaw, pitch  float64
	jaw, blink  float64
}

// detail is the layer Gait lays over a humanoid's body for the joints the 17 roles a gait drives leave still on a full VRM skeleton: the fingers, the wrists, the eyes and the jaw, and the face's blink shape. Each part is found by its VRM name and left out when the rig lacks it.
type detail struct {
	rp    *rigPose
	jaw   int
	eyes  [2]int
	hands [2]handRig
	// face is the node whose mesh has a blink morph target, -1 without one; targets is its mesh's target count and blink the target's index.
	face, targets, blink int
}

// handRig is one hand's wrist and fingers, lower its forearm and hang the arm's rest correction, whose frame the wrist swings in.
type handRig struct {
	hand, lower int
	hang        math3d.Quat
	fingers     []fingerRig
}

// fingerRig is one finger's joints from the hand out, the rest model-space axis each turns about to curl toward the palm, how far in radians each turns in a fist, and the axis and angle its first joint fans out by when the hand opens.
type fingerRig struct {
	joints []int
	axes   []math3d.Vec3
	fist   []float64
	fanAx  math3d.Vec3
	fan    float64
}

// The fingers from the thumb, their joints, and how far each joint of a finger and of the thumb turns in a fist, in degrees: a loose fist, whose fingertips stop short of the palm, so the skin of a hand closing does not pass through itself.
var (
	detailFingers     = []string{"Thumb", "Index", "Middle", "Ring", "Little"}
	detailFingerJoint = []string{"Proximal", "Intermediate", "Distal"}
	detailThumbJoint  = []string{"Metacarpal", "Proximal", "Distal"}
	fingerFist        = []float64{48, 58, 38}
	thumbFist         = []float64{0, 6, 10}
	// fingerFan is how far each finger after the thumb fans out from the middle finger in an open hand, toward the thumb for a positive angle.
	fingerFan = []float64{0, 7, 0, -5, -10}
)

// newDetail finds the detail layer's joints on rp's rig and the blink shape on doc's meshes.
func newDetail(doc *gltf.Document, rp *rigPose, arms []gaitArm) *detail {
	bone := func(name string) int {
		if j, ok := rp.rig.BoneIndex(name); ok {
			return j
		}
		return -1
	}
	d := &detail{rp: rp, jaw: bone("Jaw"), eyes: [2]int{bone("LeftEye"), bone("RightEye")}, face: -1}
	for i, side := range []string{"Left", "Right"} {
		h := handRig{hand: bone(side + "Hand"), lower: bone(side + "LowerArm"), hang: math3d.QuatIdentity()}
		for _, a := range arms {
			if (a.side > 0) == (i == 0) {
				h.hang = a.hang
			}
		}
		d.hands[i] = h
		if h.hand < 0 || h.lower < 0 {
			continue
		}
		at := func(n string) (math3d.Vec3, bool) {
			j := bone(side + n)
			if j < 0 {
				return math3d.Vec3{}, false
			}
			return rp.restG[j].Pos, true
		}
		wrist := rp.restG[h.hand].Pos
		mid, ok1 := at("MiddleProximal")
		index, ok2 := at("IndexProximal")
		little, ok3 := at("LittleProximal")
		thumb, ok4 := at("ThumbDistal")
		if !ok1 || !ok2 || !ok3 || !ok4 {
			continue
		}
		along := mid.Sub(wrist).Norm()
		across := index.Sub(little)
		across = across.Sub(along.Scale(across.Dot(along))).Norm()
		// The palm faces the side the thumb sits on.
		palm := along.Cross(across).Norm()
		if palm.Dot(thumb.Sub(wrist)) < 0 {
			palm = palm.Scale(-1)
		}
		// The four fingers curl about one axis, in parallel planes, so neighbours fold beside each other instead of converging; the thumb folds toward the palm about its own.
		curl := along.Cross(palm).Norm()
		for f, name := range detailFingers {
			segs, fist := detailFingerJoint, fingerFist
			if f == 0 {
				segs, fist = detailThumbJoint, thumbFist
			}
			var fr fingerRig
			for _, s := range segs {
				j := bone(side + name + s)
				if j < 0 {
					fr.joints = nil
					break
				}
				fr.joints = append(fr.joints, j)
			}
			if len(fr.joints) == 0 {
				continue
			}
			var dir math3d.Vec3
			for k, j := range fr.joints {
				if k+1 < len(fr.joints) {
					dir = rp.restG[fr.joints[k+1]].Pos.Sub(rp.restG[j].Pos)
				}
				ax := curl
				if f == 0 {
					ax = dir.Cross(palm)
				}
				if ax.LenSq() < 1e-12 {
					fr.joints = nil
					break
				}
				fr.axes = append(fr.axes, ax.Norm())
				fr.fist = append(fr.fist, fist[k]*math.Pi/180)
			}
			if len(fr.joints) == 0 {
				continue
			}
			first := rp.restG[fr.joints[1]].Pos.Sub(rp.restG[fr.joints[0]].Pos)
			if ax := first.Cross(across); ax.LenSq() > 1e-12 {
				fr.fanAx, fr.fan = ax.Norm(), fingerFan[f]*math.Pi/180
			}
			d.hands[i].fingers = append(d.hands[i].fingers, fr)
		}
	}
	for ni := range doc.Nodes {
		n := &doc.Nodes[ni]
		if n.Mesh < 0 || n.Mesh >= len(doc.Meshes) {
			continue
		}
		names := doc.Meshes[n.Mesh].MorphTargetNames()
		if b := slices.Index(names, "blink"); b >= 0 {
			d.face, d.targets, d.blink = ni, len(names), b
			break
		}
	}
	return d
}

// turn sets joint j's local rotation in local to turn q from its rest, q in rest model space relative to its parent's turn.
func (d *detail) turn(local []math3d.Transform, j int, q math3d.Quat) {
	rp := d.rp
	prest := math3d.QuatIdentity()
	if p := rp.parents[j]; p >= 0 {
		prest = rp.restG[p].Rot
	}
	local[j].Rot = prest.Inverse().Mul(q).Mul(rp.restG[j].Rot).Norm()
}

// apply poses the detail joints in local at s.
func (d *detail) apply(local []math3d.Transform, s detailState) {
	for _, e := range d.eyes {
		if e >= 0 {
			d.turn(local, e, rotY(s.yaw).Mul(rotX(-s.pitch)))
		}
	}
	if d.jaw >= 0 {
		d.turn(local, d.jaw, rotX(s.jaw))
	}
	for i, h := range d.hands {
		if h.hand < 0 || h.lower < 0 {
			continue
		}
		if s.wrist[i] != 0 {
			d.turn(local, h.hand, h.hang.Inverse().Mul(rotX(s.wrist[i])).Mul(h.hang))
		}
		c := s.hand[i]
		open := min(1, max(0, -c/0.15))
		for _, fr := range h.fingers {
			cf := c
			for k, j := range fr.joints {
				q := math3d.QuatFromAxisAngle(fr.axes[k], float32(cf*fr.fist[k]))
				if k == 0 && fr.fan != 0 && open > 0 {
					q = math3d.QuatFromAxisAngle(fr.fanAx, float32(open*fr.fan)).Mul(q)
				}
				d.turn(local, j, q)
			}
		}
	}
}

// weights returns the blink channel of a clip keyed at times from the blink of each detail state, nil when the rig has no blink shape or the eyes never close.
func (d *detail) weights(states []detailState) *scene.GLBNodeChannel {
	if d.face < 0 || !slices.ContainsFunc(states, func(s detailState) bool { return s.blink > 0 }) {
		return nil
	}
	ch := &scene.GLBNodeChannel{Node: d.face, Path: "weights", Values: make([]float32, 0, len(states)*d.targets)}
	for _, s := range states {
		w := make([]float32, d.targets)
		w[d.blink] = float32(min(1, max(0, s.blink)))
		ch.Values = append(ch.Values, w...)
	}
	return ch
}

// blinkAt is the eyelids' closure at t of blinks starting at starts: each closes over two and a half frames at 30 fps, stays shut for one and opens over four, as fast as a person's.
func blinkAt(t float64, starts []float64) float64 {
	const closing, shut, opening = 0.08, 0.03, 0.13
	w := 0.0
	for _, s := range starts {
		x := t - s
		switch {
		case x < 0 || x > closing+shut+opening:
		case x < closing:
			w = max(w, ease(x/closing))
		case x < closing+shut:
			w = 1
		default:
			w = max(w, 1-ease((x-closing-shut)/opening))
		}
	}
	return w
}

// fixation is where the eyes rest from t seconds on: yaw to the rig's left and pitch up, in degrees.
type fixation struct{ t, yaw, pitch float64 }

// gazeAt is where the eyes look at t in radians, jumping between fixations in 0.06 s, a saccade's quick turn.
func gazeAt(t float64, fix []fixation) (yaw, pitch float64) {
	const saccade = 0.06
	for i, f := range fix {
		if t < f.t {
			break
		}
		w := 1.0
		if x := (t - f.t) / saccade; x < 1 {
			w = ease(x)
		}
		py, pp := 0.0, 0.0
		if i > 0 {
			py, pp = fix[i-1].yaw, fix[i-1].pitch
		}
		yaw, pitch = py+(f.yaw-py)*w, pp+(f.pitch-pp)*w
	}
	return yaw * math.Pi / 180, pitch * math.Pi / 180
}
