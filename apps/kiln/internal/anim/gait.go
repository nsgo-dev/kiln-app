package anim

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/nsgo-dev/game/pkg/anim3d"
	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/math3d"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

// Gait kinds Gait generates.
const (
	GaitWalk = "walk"
	GaitRun  = "run"
	GaitIdle = "idle"
	// GaitIdleAlt is a second idle loop, a look round with a weight shift each way.
	GaitIdleAlt = "idle_alt"
	// GaitAttack, GaitAttack1, GaitAttack2, GaitJump, GaitHit and GaitCast are one-shot actions: a melee swing (attack and attack1 are the same horizontal swing), an overhead chop, a crouch, takeoff, flight and landing, a reaction to a blow from the front, and a two-handed spell thrown forward.
	GaitAttack  = "attack"
	GaitAttack1 = "attack1"
	GaitAttack2 = "attack2"
	GaitJump    = "jump"
	GaitHit     = "hit"
	GaitCast    = "cast"
)

// isAction reports whether kind is keyed by newAction rather than generated as a walk, run or idle.
func isAction(kind string) bool {
	switch kind {
	case GaitAttack, GaitAttack1, GaitAttack2, GaitJump, GaitHit, GaitCast, GaitIdleAlt:
		return true
	}
	return false
}

// GaitOptions configures Gait. A zero stride, cadence, step height, bounce, arm swing, foot roll, duration, sway, intensity, height or distance takes the kind's default, scaled to the rig's leg length.
type GaitOptions struct {
	// Kind is GaitWalk, GaitRun, GaitIdle, GaitIdleAlt or an action.
	Kind string
	// Map maps the humanoid roles to the rig's bone names; nil uses VRM 1.0 roles with name inference for missing joints.
	Map *anim3d.BoneMap
	// FPS is the key rate; a walk or run cycle and an idle are rounded to whole frames of it, so the clip loops on a frame.
	FPS int
	// Cycles is how many walk or run cycles (two steps each) the clip holds.
	Cycles int
	// Stride is the distance in metres one foot travels per cycle, Cadence the steps per minute, StepHeight how high in metres a swinging foot lifts, Bounce the hips' rise and fall in metres and ArmSwing the arms' swing either side of hanging, in degrees.
	Stride, Cadence, StepHeight, Bounce, ArmSwing float64
	// TravelSpeed targets metres per second before in-place removal. Zero preserves the authored stride.
	TravelSpeed float64
	// Ground returns the static terrain height at world X,Z for travelling walks and runs.
	Ground func(x, z float64) (float64, bool)
	// Stairs fits each plant to a level tread instead of a tangent plane.
	Stairs bool
	// Platform maps the support mesh's rest world space to its rigid pose at each key time in seconds.
	Platform func(seconds float64) (math3d.Transform, error)
	// InPlace keeps the hips over the origin, so the planted feet slide back instead of the body travelling forward.
	InPlace bool
	// FootRoll is the walk's or run's toe-off pitch in degrees: each foot strikes with its heel, rolls flat and peels off its toe. FlatFeet instead keeps each foot flat for its whole contact.
	FootRoll float64
	FlatFeet bool
	// Duration is an idle's or action's length in seconds; an idle holds two breaths and one side-to-side sway of Sway metres, held a moment on each leg.
	Duration, Sway float64
	// Intensity scales how far an attack or jump moves from standing, 1 by default.
	Intensity float64
	// Side is the arm an attack swings, or the foot a one-footed jump lands on first: "left" or "right" (the default, but for attack2's left).
	Side string
	// Land is how a jump lands: "both" feet together (the default), or "one", the Side foot first and the other a few frames later.
	Land string
	// Height is how far in metres a jump lifts the hips above where they leave the ground, and Distance how far forward it lands; InPlace jumps straight up.
	Height, Distance float64
}

// GaitEvent is a clip event Gait marks, a footstep, an attack's hit, a cast's release and a jump's takeoff and landing, or one EditClip carries over.
type GaitEvent struct {
	Time    float64 `json:"time"`
	Name    string  `json:"name"`
	Payload string  `json:"payload,omitempty"`
}

// GaitBone is a humanoid role and the rig bone it drives.
type GaitBone struct {
	Role string `json:"role"`
	Bone string `json:"bone"`
}

// GaitReport is what Gait generated.
type GaitReport struct {
	Kind     string  `json:"kind"`
	Duration float64 `json:"duration"`
	Frames   int     `json:"frames"`
	// LegLength is the rigs' mean hip-to-ankle length the defaults scale with.
	LegLength float64 `json:"legLength"`
	// Stride to ArmSwing are the walk or run parameters used, after defaults and rounding the cycle to whole frames; Speed is the hips' travel in metres per second, 0 in place.
	Stride     float64 `json:"stride,omitempty"`
	Cadence    float64 `json:"cadence,omitempty"`
	Speed      float64 `json:"speed,omitempty"`
	StepHeight float64 `json:"stepHeight,omitempty"`
	Bounce     float64 `json:"bounce,omitempty"`
	ArmSwing   float64 `json:"armSwing,omitempty"`
	Sway       float64 `json:"sway,omitempty"`
	InPlace    bool    `json:"inPlace,omitempty"`
	// FootRoll and HeelStrike are the walk's or run's toe-off and heel-strike pitches in degrees, 0 with flat feet; Heel and Toe are how far in metres behind and ahead of the ankle the feet roll about their heels and toes.
	FootRoll   float64 `json:"footRoll,omitempty"`
	HeelStrike float64 `json:"heelStrike,omitempty"`
	Heel       float64 `json:"heel,omitempty"`
	Toe        float64 `json:"toe,omitempty"`
	// Side, Land, Intensity, Height, Distance and AirTime are the attack's or jump's parameters after defaults; a jump's height and air time are those of the whole frames it spends off the ground, until its first foot lands.
	Side      string  `json:"side,omitempty"`
	Land      string  `json:"land,omitempty"`
	Intensity float64 `json:"intensity,omitempty"`
	Height    float64 `json:"height,omitempty"`
	Distance  float64 `json:"distance,omitempty"`
	AirTime   float64 `json:"airTime,omitempty"`
	// HipDrop is how far the hips sit below their rest height on average, so the legs reach every foot placement with the knees short of straight.
	HipDrop float64 `json:"hipDrop"`
	// PlantError is the largest distance in metres between a planted foot's contact (its heel, ankle or toe as it rolls) and the point it is planted on, over every frame the foot is down.
	PlantError float64    `json:"plantError"`
	Bones      []GaitBone `json:"bones"`
	// Unmapped lists the humanoid roles the rig has no bone for, which the clip leaves out.
	Unmapped []string `json:"unmapped,omitempty"`
	// Events are the clip events written with the clip, each on a frame.
	Events []GaitEvent `json:"events,omitempty"`
}

// gaitRoles are the roles every gait needs: the hips carry the body and the legs plant the feet.
var gaitRoles = []string{"Hips", "LeftUpperLeg", "LeftLowerLeg", "LeftFoot", "RightUpperLeg", "RightLowerLeg", "RightFoot"}

// gaitParams are a walk's or run's shape: duty is the share of a cycle a foot is down, reach the share of the leg's length the knee may straighten to, and the angles are in radians.
type gaitParams struct {
	duty, reach                      float64
	stride, cadence, stepH, bounce   float64
	arm, elbow, elbowSwing           float64
	yaw, roll, lean, lateral         float64
	run, idle                        bool
	breath, sway, duration, kneeBend float64
	// foot is the foot roll of a walk or run, nil with flat feet.
	foot *footRoll
}

// footRoll shapes a walk's or run's foot roll: the foot lands pitched heel radians toe up and rolls flat about its heel over the first heelEnd of its contact, then from toeStart of it peels its heel up about its toe to toe radians at toe-off. In the swing the foot's lift peaks at liftPeak of it, early, as the heel kicks up behind, so the knee is low again by the time the leg reaches forward.
type footRoll struct {
	heel, toe         float64
	heelEnd, toeStart float64
	liftPeak          float64
}

// maxRollLift is how far, in leg lengths, a foot roll may lift the heel at toe-off or the toe tip at heel strike: about a person's.
const maxRollLift = 0.12

// gaitLeg is one leg's joints and rest geometry.
type gaitLeg struct {
	side         float64 // +1 left (+X), -1 right
	upper, lower int
	foot         int
	length       float64
	ankle        math3d.Vec3 // rest model-space ankle
	phaseOffset  float64
	// sole is the foot's side view in rest model space, the lower convex hull of its skin from heel to toe tip; soleLocal is the same points in the foot joint's frame and soleY the lowest height of them, the ground the foot stands on.
	sole, soleLocal       []math3d.Vec3
	soleY                 float32
	leftWidth, rightWidth float32 // Lateral spans from the ankle along +X and -X.
}

// rolled returns where the ankle is when the foot is moved by off from rest and pitched pitch radians toe up, standing on the point of its sole lowest at that pitch, with that point, which stays where it would touch the ground with the foot flat, in model space and in the foot joint's frame. Each point of the sole so touches down where it lands when the foot rolls flat, and the foot never dips below the ground.
func (l gaitLeg) rolled(pitch float64, off math3d.Vec3) (ankle, contact, pivot math3d.Vec3) {
	c, s := 0, math.Sin(pitch)
	cs := math.Cos(pitch)
	for i, p := range l.sole {
		if float64(p.Y)*cs+float64(p.Z)*s < float64(l.sole[c].Y)*cs+float64(l.sole[c].Z)*s {
			c = i
		}
	}
	at := l.sole[c]
	contact = math3d.Vec3{X: at.X, Y: l.soleY, Z: at.Z}.Add(off)
	return contact.Add(rotX(-pitch).RotateVec3(l.ankle.Sub(at))), contact, l.soleLocal[c]
}

// heelZ and toeZ are how far behind and ahead of the ankle the sole reaches.
func (l gaitLeg) heelZ() float64 { return float64(l.ankle.Z - l.sole[0].Z) }
func (l gaitLeg) toeZ() float64  { return float64(l.sole[len(l.sole)-1].Z - l.ankle.Z) }

// gaitArm is one arm's joints and the rest correction that hangs it.
type gaitArm struct {
	shoulder     int
	side         float64
	upper, lower int // lower is -1 when the rig has no LowerArm
	hang         math3d.Quat
}

// Gait generates a walk, run or idle clip for a humanoid rig: the hips carry the body forward (or, InPlace, hold still) with a bounce, sway and pelvis turn, the spine counters the pelvis, the arms swing opposite the legs, and two-bone IK keeps each foot flat and fixed on its plant point for the whole of its contact, then lifts it in an arc to the next. The rig faces +Z with its left on +X and stands on Y = 0, as glTF characters do; the feet keep their rest height and orientation while down. With Ground, the hips and soles follow the surface and the clip need not loop. On level ground the cycle starts at the left foot's contact and loops: every key at the end equals the first, but for the hips' travel of Cycles strides. The result is one LINEAR animation keyed at FPS whose channels name the document's nodes.
func Gait(doc *gltf.Document, o GaitOptions) (scene.GLBNodeAnimation, GaitReport, error) {
	rep := GaitReport{Kind: o.Kind}
	var none scene.GLBNodeAnimation
	if o.Platform != nil && o.Ground == nil {
		return none, rep, errors.New("clip: platform motion requires a support mesh")
	}
	if o.Ground != nil && (o.InPlace || (o.Kind != GaitWalk && o.Kind != GaitRun)) {
		return none, rep, errors.New("clip: terrain requires a travelling walk or run")
	}
	if o.FPS <= 0 {
		return none, rep, errors.New("clip: fps must be positive")
	}
	if o.Cycles <= 0 {
		o.Cycles = 1
	}
	rig, err := anim3d.NewRigAllSkins(doc)
	if err != nil {
		return none, rep, fmt.Errorf("clip: %w", err)
	}
	m, err := boneMap(doc, rig, o.Map, "rig")
	if err != nil {
		return none, rep, err
	}
	idx := map[string]int{}
	for _, role := range anim3d.HumanoidBones {
		if b, ok := m.Bones[role]; ok {
			idx[role], _ = rig.BoneIndex(b)
			rep.Bones = append(rep.Bones, GaitBone{Role: role, Bone: b})
		} else {
			rep.Unmapped = append(rep.Unmapped, role)
		}
	}
	var missing []string
	for _, r := range gaitRoles {
		if _, ok := idx[r]; !ok {
			missing = append(missing, r)
		}
	}
	if len(missing) > 0 {
		return none, rep, fmt.Errorf("clip %s: the rig maps no bone to %s; a gait needs %s, so name them in a boneMap file passed with -map", o.Kind, strings.Join(missing, ", "), strings.Join(gaitRoles, ", "))
	}
	rp := newRigPose(rig)
	hips := idx["Hips"]
	var legs [2]gaitLeg
	for i, side := range []string{"Left", "Right"} {
		l := gaitLeg{side: 1 - 2*float64(i), upper: idx[side+"UpperLeg"], lower: idx[side+"LowerLeg"], foot: idx[side+"Foot"], phaseOffset: 0.5 * float64(i)}
		if !rig.IsDescendant(hips, l.upper) || !rig.IsDescendant(l.upper, l.lower) || !rig.IsDescendant(l.lower, l.foot) {
			return none, rep, fmt.Errorf("clip %s: %s, %s and %s must hang below Hips in a chain, each below the one before", o.Kind, m.Bones[side+"UpperLeg"], m.Bones[side+"LowerLeg"], m.Bones[side+"Foot"])
		}
		u, k, f := rp.restG[l.upper].Pos, rp.restG[l.lower].Pos, rp.restG[l.foot].Pos
		l.length = float64(k.Sub(u).Len() + f.Sub(k).Len())
		l.ankle = f
		legs[i] = l
	}
	S := (legs[0].length + legs[1].length) / 2
	if S <= 1e-6 {
		return none, rep, fmt.Errorf("clip %s: the legs have no length", o.Kind)
	}
	rep.LegLength = r6(S)

	// Estimate the hanging skirt's lateral envelope from its fitted joints, in the same space as the shoulders.
	skirtRadius := 0.0
	if scene.HasOutfitSkirt(doc) {
		for _, chain := range rigChains(rig) {
			if chain.kind == "Skirt" {
				for _, j := range chain.joints {
					skirtRadius = max(skirtRadius, math.Abs(float64(rp.restG[j].Pos.X-rp.restG[hips].Pos.X)))
				}
			}
		}
	}
	var arms []gaitArm
	for _, side := range []string{"Left", "Right"} {
		up, ok := idx[side+"UpperArm"]
		if !ok {
			continue
		}
		a := gaitArm{side: 1, upper: up, shoulder: -1, lower: -1, hang: math3d.QuatIdentity()}
		if p := rp.parents[up]; p >= 0 && rp.rig.BoneName(p) == side+"Shoulder" {
			a.shoulder = p
		}
		if side == "Right" {
			a.side = -1
		}
		aim := -1
		if j, ok := idx[side+"LowerArm"]; ok {
			a.lower, aim = j, j
		} else if j, ok := idx[side+"Hand"]; ok {
			aim = j
		}
		if aim >= 0 {
			dir := rp.restG[aim].Pos.Sub(rp.restG[up].Pos)
			tilt := 8 * math.Pi / 180
			if hand, ok := idx[side+"Hand"]; ok && skirtRadius > 0 {
				shoulder := rp.restG[up].Pos
				reach := float64(rp.restG[hand].Pos.Sub(shoulder).Len())
				// Allow for the hand, flounces and sway. Cap the correction at 30 degrees for small rigs.
				gap := skirtRadius + .13*S - math.Abs(float64(shoulder.X-rp.restG[hips].Pos.X))
				if reach > 1e-6 && gap > 0 {
					tilt = max(tilt, math.Asin(min(.5, gap/reach)))
				}
			}
			hang := math3d.Vec3{X: float32(a.side * math.Sin(tilt)), Y: float32(-math.Cos(tilt))}
			// A T-pose arm, more than 55 degrees out from hanging, is first brought down to hang at the side; an A-pose arm keeps its rest angle, which suits the body it was modelled beside.
			if dir.LenSq() > 1e-12 && float64(dir.Norm().Dot(hang)) < math.Cos(55*math.Pi/180) {
				a.hang = quatFromTo(dir, hang)
			}
		}
		arms = append(arms, a)
	}

	for i := range legs {
		footPivots(doc, rp, &legs[i], S)
	}
	var act *action
	p := gaitDefaults(o.Kind, S)
	if p == nil && isAction(o.Kind) {
		act, p, err = newAction(o, S, arms, legs)
		if err != nil {
			return none, rep, err
		}
	}
	if p == nil {
		return none, rep, fmt.Errorf("clip: unknown gait %q (want walk, run, idle, idle_alt, attack, attack1, attack2, jump, hit or cast)", o.Kind)
	}
	fps := float64(o.FPS)
	var total float64
	switch {
	case act != nil:
		total = act.quantize(fps)
		act.report(&rep)
		rep.InPlace = o.InPlace && o.Kind == GaitJump
	case o.Kind == GaitIdle:
		if o.Duration > 0 {
			p.duration = o.Duration
		}
		if o.Sway > 0 {
			p.sway = o.Sway
		}
		frames := max(2, int(math.Round(p.duration*fps)))
		p.duration = float64(frames) / fps
		total = p.duration
		rep.Sway = r6(p.sway)
	default:
		for _, v := range []*struct {
			dst *float64
			val float64
		}{{&p.stride, o.Stride}, {&p.cadence, o.Cadence}, {&p.stepH, o.StepHeight}, {&p.bounce, o.Bounce}} {
			if v.val > 0 {
				*v.dst = v.val
			}
		}
		if o.ArmSwing > 0 {
			p.arm = o.ArmSwing * math.Pi / 180
		}
		if o.FlatFeet {
			p.foot = nil
		} else {
			if o.FootRoll > 0 {
				ratio := p.foot.heel / p.foot.toe
				p.foot.toe = o.FootRoll * math.Pi / 180
				p.foot.heel = ratio * p.foot.toe
			}
			// A long foot rolled as far as a person's would lift the ankle, and so the knee, well past a stride's: the toe-off is held to lifting the heel, and the heel strike to lifting the toe tip, at most maxRollLift leg lengths.
			for _, l := range legs {
				toe, foot := l.toeZ(), l.heelZ()+l.toeZ()
				p.foot.toe = min(p.foot.toe, math.Asin(min(1, maxRollLift*S/toe)))
				p.foot.heel = min(p.foot.heel, math.Asin(min(1, maxRollLift*S/foot)))
			}
			rep.FootRoll, rep.HeelStrike = r6(p.foot.toe*180/math.Pi), r6(p.foot.heel*180/math.Pi)
			rep.Heel, rep.Toe = r6(legs[0].heelZ()), r6(legs[0].toeZ())
		}
		if o.TravelSpeed > 0 && o.Cadence == 0 {
			// Prefer the rig's natural stride. At low speeds shorten the steps instead of stretching the cycle indefinitely.
			p.cadence = max(p.cadence/2, 120*o.TravelSpeed/p.stride)
		}
		frames := max(4, int(math.Round(120/p.cadence*fps)))
		p.duration = float64(frames) / fps
		p.cadence = 120 / p.duration
		if o.TravelSpeed > 0 {
			// Derive distance after frame quantisation so the planted foot cancels external root motion.
			p.stride = o.TravelSpeed * p.duration
			if p.stride > 4*S || !(p.stride > 0) {
				return none, rep, fmt.Errorf("clip %s: -travel-speed requires a shorter stride; raise -cadence or lower -travel-speed", o.Kind)
			}
		}
		total = p.duration * float64(o.Cycles)
		rep.Stride, rep.Cadence, rep.StepHeight, rep.Bounce = r6(p.stride), r6(p.cadence), r6(p.stepH), r6(p.bounce)
		rep.ArmSwing = r6(p.arm * 180 / math.Pi)
		if !o.InPlace {
			rep.Speed = r6(p.stride / p.duration)
		}
		rep.InPlace = o.InPlace
	}
	times := frameTimes(total, o.FPS)
	rep.Duration, rep.Frames = r6(total), len(times)

	g := &gaitPose{rp: rp, p: p, idx: idx, hips: hips, legs: legs, arms: arms, inPlace: o.InPlace, ground: o.Ground, S: S, act: act, det: newDetail(doc, rp, arms), upperChest: -1}
	if j, ok := rig.BoneIndex("UpperChest"); ok {
		g.upperChest = j
	}
	if o.Stairs {
		if o.Ground == nil {
			return none, rep, errors.New("clip: stairs require a ground mesh")
		}
		if err := g.planStairs(o.Cycles); err != nil {
			return none, rep, err
		}
	}
	// The hips sit low enough that every foot placement is in reach: the deepest any frame needs sets the drop for all, so the bounce keeps its shape.
	maxDrop := math.Inf(1)
	for _, t := range times {
		local, feet, err := g.body(t, 0)
		if err != nil {
			return none, rep, err
		}
		gl := rp.globals(local)
		for i, l := range legs {
			u := gl[l.upper].Pos
			d := feet[i].ankle.Sub(u)
			maxDrop = min(maxDrop, -float64(d.Y))
			reach := l.length * p.reach
			dh := math.Hypot(float64(d.X), float64(d.Z))
			if dh >= reach {
				hint := "lower -stride"
				if o.TravelSpeed > 0 {
					hint = "raise -cadence or lower -travel-speed"
				}
				return none, rep, fmt.Errorf("clip %s: a foot lands %.3g m from its hip, beyond the leg's %.3g m reach; %s", o.Kind, dh, reach, hint)
			}
			if need := -float64(d.Y) - math.Sqrt(reach*reach-dh*dh); need > g.drop {
				g.drop = need
			}
		}
	}
	if o.Platform != nil && o.Ground == nil {
		return none, rep, errors.New("clip: platform motion requires a support mesh")
	}
	if o.Ground != nil && g.drop >= maxDrop {
		return none, rep, fmt.Errorf("clip %s: terrain would put an ankle above its hip; shorten the stride or choose a gentler route", o.Kind)
	}
	rep.HipDrop = r6(g.drop + p.kneeBend)

	clip := sampledClip{times: times}
	var states []detailState
	// The left foot strikes on frame zero. During a walk the right foot is still finishing its preceding stance.
	wasDown := [2]bool{false, true}
	for frame, t := range times {
		local, feet, err := g.body(t, g.drop)
		if err != nil {
			return none, rep, err
		}
		g.solveLegs(local, feet)
		g.det.apply(local, g.state)
		states = append(states, g.state)
		gl := rp.globals(local)
		for i, l := range legs {
			if (o.Kind == GaitWalk || o.Kind == GaitRun) && feet[i].down && !wasDown[i] && frame < len(times)-1 {
				rep.Events = append(rep.Events, GaitEvent{Time: t, Name: "footstep", Payload: [2]string{"left", "right"}[i]})
			}
			wasDown[i] = feet[i].down
			if !feet[i].down {
				continue
			}
			at := gl[l.foot].Pos
			if feet[i].pivot != (math3d.Vec3{}) {
				at = gl[l.foot].TransformPoint(feet[i].pivot)
			}
			rep.PlantError = max(rep.PlantError, float64(at.Sub(feet[i].contact).Len()))
		}
		if o.Platform != nil {
			delta, err := o.Platform(t)
			if err != nil {
				return none, rep, err
			}
			// Apply the same rigid change of basis to every rig root after IK, including any separate accessory roots.
			for j, parent := range rp.parents {
				if parent < 0 {
					local[j] = delta.Mul(local[j])
				}
			}
		}
		clip.frames = append(clip.frames, local)
	}
	rep.PlantError = r6(rep.PlantError)
	an := rp.animation("", clip)
	if ch := g.det.weights(states); ch != nil {
		an.Channels = append(an.Channels, *ch)
	}
	for _, e := range rep.Events {
		an.Events = append(an.Events, scene.GLBClipEvent{Time: float32(e.Time), Name: e.Name, Payload: e.Payload})
	}
	return an, rep, nil
}

// gaitDefaults returns the default shape of a gait for legs S metres long, nil for an unknown kind. Cadence scales with the square root of leg length, as walking speed does across body sizes, from a person's 110 steps a minute walking and 165 running on 0.9 m legs.
func gaitDefaults(kind string, S float64) *gaitParams {
	deg := math.Pi / 180
	froude := math.Sqrt(0.9 / S)
	switch kind {
	case GaitWalk:
		return &gaitParams{duty: 0.6, reach: 0.985, stride: 1.3 * S, cadence: 110 * froude, stepH: 0.08 * S, bounce: 0.02 * S,
			arm: 18 * deg, elbow: 10 * deg, elbowSwing: 12 * deg, yaw: 5 * deg, roll: 3 * deg, lean: 3 * deg, lateral: 0.02 * S,
			foot: &footRoll{heel: 15 * deg, toe: 30 * deg, heelEnd: 0.18, toeStart: 0.55, liftPeak: 0.4}}
	case GaitRun:
		return &gaitParams{duty: 0.38, reach: 0.97, stride: 1.9 * S, cadence: 165 * froude, stepH: 0.22 * S, bounce: 0.04 * S,
			arm: 32 * deg, elbow: 80 * deg, elbowSwing: 10 * deg, yaw: 8 * deg, roll: 3 * deg, lean: 10 * deg, run: true,
			foot: &footRoll{heel: 10 * deg, toe: 40 * deg, heelEnd: 0.2, toeStart: 0.35, liftPeak: 0.4}}
	case GaitIdle:
		return &gaitParams{idle: true, reach: 0.99, duration: 4, sway: 0.025 * S, breath: 1.5 * deg, roll: 1.5 * deg, elbow: 8 * deg, kneeBend: 0.02 * S}
	}
	return nil
}

// idleShift is where the idle's weight is at tau of its loop, from 1 over the left leg to -1 over the right: it rests on the left leg, leans a little further onto it as it gathers itself, crosses quickly past the right leg and settles back onto it, then does the same the other way.
func idleShift(tau float64) float64 {
	keys := [][2]float64{{0, 1}, {0.12, 1.12}, {0.25, -1.08}, {0.36, -1}, {0.5, -1}, {0.62, -1.12}, {0.75, 1.08}, {0.86, 1}, {1, 1}}
	tau -= math.Floor(tau)
	for i := 1; i < len(keys); i++ {
		if a, b := keys[i-1], keys[i]; tau <= b[0] {
			return a[1] + (b[1]-a[1])*ease((tau-a[0])/(b[0]-a[0]))
		}
	}
	return 1
}

// gaitPose poses a rig for a gait at a time.
type gaitPose struct {
	rp      *rigPose
	p       *gaitParams
	idx     map[string]int
	hips    int
	legs    [2]gaitLeg
	arms    []gaitArm
	inPlace bool
	ground  func(x, z float64) (float64, bool)
	stairs  []stairPlant
	S       float64
	// act is the action being posed, nil for a walk, run or idle.
	act *action
	// det is the detail layer, upperChest the UpperChest joint or -1, and state the detail of the pose body last returned.
	det        *detail
	upperChest int
	state      detailState
	// drop is how far below its rest height, past the idle's knee bend, the hips are lowered so every foot placement is in reach.
	drop float64
}

// footPose is where a foot is at a time: its ankle target and its pitch in radians toe up; while down, the point it is held on, and that point in the foot joint's frame, zero for the ankle.
type footPose struct {
	ankle         math3d.Vec3
	pitch         float64
	incline, bank float64 // Terrain rotation, applied after the foot's own roll.
	down          bool
	contact       math3d.Vec3
	pivot         math3d.Vec3
}

// bodyPose is the pose of everything above the legs: the hips' model-space position and turn, the absolute turns of the spine to the head, each arm's turn and elbow bend, and what sets the detail layer. upperChest turns the UpperChest of a rig that has one, which otherwise follows the chest; the zero quaternion leaves it following the chest.
type bodyPose struct {
	hipsPos                                       math3d.Vec3
	hipsRot, spine, chest, upperChest, neck, head math3d.Quat
	armRot, shoulderRot                           func(a gaitArm) math3d.Quat
	elbowOf                                       func(a gaitArm) float64
	detail                                        func(d *detailState)
}

// smoothCycle eases s in [0, 1] from 0 to 1 with zero speed at both ends.
func smoothCycle(s float64) float64 { return s - math.Sin(2*math.Pi*s)/(2*math.Pi) }

// ease eases x in [0, 1] from 0 to 1 along a half cosine, with zero speed at both ends.
func ease(x float64) float64 { return (1 - math.Cos(math.Pi*x)) / 2 }

// frac returns x's fractional part in [0, 1).
func frac(x float64) float64 { return x - math.Floor(x) }

// body returns the local transforms of the pose at t with the hips drop metres lower and the legs still at rest, and where each foot is.
func (g *gaitPose) body(t, drop float64) ([]math3d.Transform, [2]footPose, error) {
	if g.act != nil {
		b, feet := g.act.pose(g, t, drop)
		return g.apply(b), feet, nil
	}
	p, S := g.p, g.S
	var feet [2]footPose
	var travelZ [2]float64
	var b bodyPose
	hips0 := g.rp.restG[g.hips].Pos
	if p.idle {
		// Idle: weight shifts side to side once, settling on each leg for a moment, and the chest rises with two breaths, the upper chest most.
		tau := t / p.duration
		breath := (1 - math.Cos(4*math.Pi*tau)) / 2
		shift := idleShift(tau)
		b.hipsPos = hips0.Add(math3d.Vec3{X: float32(p.sway * shift), Y: float32(-p.kneeBend - drop - 0.003*S*breath)})
		b.hipsRot = rotZ(p.roll * shift)
		b.spine = rotX(-0.4 * p.breath * breath).Mul(rotZ(-0.5 * p.roll * shift))
		b.chest = rotX(-p.breath * breath)
		b.upperChest = rotX(-1.8 * p.breath * breath)
		b.neck = rotX(0.3 * p.breath * breath)
		// The head turns a little toward the leg the weight settles on, a beat after the hips.
		headYaw := 3 * math.Pi / 180 * idleShift(tau-0.03)
		b.head = rotY(headYaw)
		for i, l := range g.legs {
			feet[i] = footPose{ankle: l.ankle, down: true, contact: l.ankle}
		}
		b.armRot = func(a gaitArm) math3d.Quat {
			return rotZ(a.side * (2 + 1.5*breath) * math.Pi / 180)
		}
		b.elbowOf = func(gaitArm) float64 { return p.elbow }
		D := p.duration
		b.detail = func(d *detailState) {
			d.hand = [2]float64{relaxedCurl + 0.04*math.Sin(2*math.Pi*tau), relaxedCurl + 0.04*math.Sin(2*math.Pi*tau+2)}
			// The eyes wander between a few points, blinking as the weight sets off across, and hold them against the head's turn.
			y, pt := gazeAt(t, []fixation{{0, 0, 0}, {0.13 * D, -4, -1}, {0.42 * D, -1, 0}, {0.63 * D, 3, 1}, {0.93 * D, 0, 0}})
			d.yaw, d.pitch = y-0.5*headYaw, pt
			if D >= 2 {
				d.blink = blinkAt(t, []float64{0.13*D - 0.02, 0.63*D - 0.02})
			}
		}
	} else {
		T := p.duration
		v := p.stride / T
		phi := frac(t / T)
		for i, l := range g.legs {
			u := t/T + l.phaseOffset
			k := math.Floor(u)
			ph := u - k
			plant := (k-l.phaseOffset)*p.stride + p.duty*p.stride/2
			travelZ[i] = plant
			if ph >= p.duty {
				travelZ[i] += p.stride * smoothCycle((ph-p.duty)/(1-p.duty))
			}
			if p.foot != nil {
				feet[i] = g.rollFoot(l, ph, plant, t)
				continue
			}
			z, y := travelZ[i], 0.0
			if ph >= p.duty {
				s := (ph - p.duty) / (1 - p.duty)
				y = p.stepH * (1 - math.Cos(2*math.Pi*s)) / 2
			} else {
				feet[i].down = true
			}
			if g.inPlace {
				z -= v * t
			}
			feet[i].ankle = l.ankle.Add(math3d.Vec3{Y: float32(y), Z: float32(z)})
			feet[i].contact = feet[i].ankle
		}
		// The hips are highest over the planted foot when walking and lowest when running, twice a cycle.
		mid := math.Cos(4 * math.Pi * (phi - p.duty/2))
		if p.run {
			mid = -mid
		}
		side := math.Cos(2 * math.Pi * (phi - p.duty/2))
		travel := v * t
		if g.inPlace {
			travel = 0
		}
		b.hipsPos = hips0.Add(math3d.Vec3{X: float32(p.lateral * side), Y: float32(p.bounce*mid - drop), Z: float32(travel)})
		if g.stairs != nil {
			g.climb(t, &b, &feet)
		} else if g.ground != nil {
			if err := g.followTerrain(t, &b, &feet, travelZ); err != nil {
				return nil, feet, err
			}
		}
		// The pelvis turns its left side forward as the left foot lands and rises on the side of the planted foot; the chest counters the turn.
		yaw := -p.yaw * math.Cos(2*math.Pi*phi)
		b.hipsRot = rotY(yaw).Mul(rotZ(p.roll * side))
		b.spine = rotY(0.3 * yaw).Mul(rotX(0.5 * p.lean))
		b.chest = rotY(-0.6 * yaw).Mul(rotX(p.lean))
		b.neck = rotY(-0.3 * yaw).Mul(rotX(0.4 * p.lean))
		b.head = math3d.QuatIdentity()
		// The upper chest counters the pelvis further and, a beat behind the hips, nods with each step's bounce.
		bob, drag, curl := 1.2*math.Pi/180, 0.35, relaxedCurl
		if p.run {
			bob, drag, curl = 2*math.Pi/180, 0.25, relaxedCurl+0.5
		}
		b.upperChest = rotY(-0.85 * yaw).Mul(rotX(p.lean + bob*math.Cos(4*math.Pi*(phi-p.duty/2)-0.8)))
		b.detail = func(d *detailState) {
			for _, a := range g.arms {
				i := 0
				if a.side < 0 {
					i = 1
				}
				// The hands trail the arms' swing, reaching each end of it after the forearm.
				d.wrist[i] = drag * a.side * p.arm * math.Sin(2*math.Pi*phi)
				d.hand[i] = curl
			}
			if p.run {
				d.jaw = 2.5 * math.Pi / 180
			}
		}
		// Each arm swings back as its own side's foot lands, forward as the other's does.
		b.armRot = func(a gaitArm) math3d.Quat {
			return rotX(a.side * p.arm * math.Cos(2*math.Pi*phi))
		}
		b.elbowOf = func(a gaitArm) float64 {
			fwd := -a.side * math.Cos(2*math.Pi*phi)
			return p.elbow + p.elbowSwing*max(0, fwd)
		}
	}
	return g.apply(b), feet, nil
}

// followTerrain tilts the entire rolling pose about a fixed point under the resting ankle. Moving the reference with the rolling ankle instead would slide the planted heel and toe.
func (g *gaitPose) followTerrain(t float64, b *bodyPose, feet *[2]footPose, travelZ [2]float64) error {
	height := func(x, z float64) (float64, error) {
		y, ok := g.ground(x, z)
		if !ok || math.IsNaN(y) || math.IsInf(y, 0) {
			return 0, fmt.Errorf("clip: no ground at x=%.4g z=%.4g at %.4g s", x, z, t)
		}
		return y, nil
	}
	y, err := height(float64(b.hipsPos.X), float64(b.hipsPos.Z))
	if err != nil {
		return err
	}
	b.hipsPos.Y += float32(y)
	for i, l := range g.legs {
		x, z := float64(l.ankle.X), float64(l.ankle.Z)+travelZ[i]
		back, front := max(0, l.heelZ()), max(0, l.toeZ())
		heel, err := height(x, z-back)
		if err != nil {
			return err
		}
		toe, err := height(x, z+front)
		if err != nil {
			return err
		}
		center, err := height(x, z)
		if err != nil {
			return err
		}
		grade := 0.0
		if back+front > 1e-6 {
			grade = (toe - heel) / (back + front)
		}
		left, err := height(x+float64(l.leftWidth), z)
		if err != nil {
			return err
		}
		right, err := height(x-float64(l.rightWidth), z)
		if err != nil {
			return err
		}
		cross := (left - right) / (float64(l.leftWidth) + float64(l.rightWidth))
		angle := math.Atan(grade)
		pivot := math3d.Vec3{X: l.ankle.X, Y: l.soleY, Z: float32(z)}
		at := pivot
		at.Y = float32(max(center, heel+grade*back, right+cross*float64(l.rightWidth)))
		// Rx(-incline) Rz(bank) maps +Y to the plane normal (-cross,1,-grade) while the foot's forward vector stays in the YZ plane.
		f := &feet[i]
		f.incline = angle
		f.bank = math.Atan(cross * math.Cos(angle))
		tilt := f.terrainRotation()
		f.ankle = at.Add(tilt.RotateVec3(f.ankle.Sub(pivot)))
		if f.down {
			f.contact = at.Add(tilt.RotateVec3(f.contact.Sub(pivot)))
		}
	}
	return nil
}

func (f footPose) terrainRotation() math3d.Quat {
	return rotX(-f.incline).Mul(rotZ(f.bank))
}

// rollFoot places a rolling foot at phase ph of its step, planted with its ankle plant metres ahead of rest while flat. Down, it rolls about its heel, stands flat, then rolls about its toe; in the swing it travels from its toe-off pose to its heel-strike pose on the next plant, lifting by the step height early in the swing.
func (g *gaitPose) rollFoot(l gaitLeg, ph, plant, t float64) footPose {
	p, r := g.p, g.p.foot
	var f footPose
	shift := math3d.Vec3{}
	if g.inPlace {
		shift.Z = float32(-p.stride / p.duration * t)
	}
	if ph < p.duty {
		sp := ph / p.duty
		off := math3d.Vec3{Z: float32(plant)}.Add(shift)
		f.down = true
		switch {
		case sp < r.heelEnd:
			f.pitch = r.heel * (1 - ease(sp/r.heelEnd))
			f.ankle, f.contact, f.pivot = l.rolled(f.pitch, off)
		case sp < r.toeStart:
			f.ankle = l.ankle.Add(off)
			f.contact = f.ankle
		default:
			f.pitch = -r.toe * ease((sp-r.toeStart)/(1-r.toeStart))
			f.ankle, f.contact, f.pivot = l.rolled(f.pitch, off)
		}
		return f
	}
	s := (ph - p.duty) / (1 - p.duty)
	from, _, _ := l.rolled(-r.toe, math3d.Vec3{Z: float32(plant)})
	to, _, _ := l.rolled(r.heel, math3d.Vec3{Z: float32(plant + p.stride)})
	lift := p.stepH * (1 - math.Cos(2*math.Pi*math.Pow(s, math.Log(0.5)/math.Log(r.liftPeak)))) / 2
	f.ankle = from.Add(to.Sub(from).Scale(float32(smoothCycle(s)))).Add(math3d.Vec3{Y: float32(lift)}).Add(shift)
	f.pitch = -r.toe + (r.toe+r.heel)*ease(s)
	return f
}

// apply returns the local transforms of b with the legs at rest.
func (g *gaitPose) apply(b bodyPose) []math3d.Transform {
	type delta struct {
		q   math3d.Quat
		abs bool
	}
	set := map[int]delta{g.hips: {b.hipsRot, true}}
	for role, q := range map[string]math3d.Quat{"Spine": b.spine, "Chest": b.chest, "Neck": b.neck, "Head": b.head} {
		if j, ok := g.idx[role]; ok {
			set[j] = delta{q, true}
		}
	}
	if g.upperChest >= 0 && b.upperChest != (math3d.Quat{}) {
		set[g.upperChest] = delta{b.upperChest, true}
	}
	g.state = detailState{hand: [2]float64{relaxedCurl, relaxedCurl}}
	if b.detail != nil {
		b.detail(&g.state)
	}
	for _, a := range g.arms {
		turn := b.armRot(a).Mul(a.hang)
		if a.shoulder >= 0 && b.shoulderRot != nil {
			// Share the lift without changing the arm's world orientation.
			lift := b.shoulderRot(a)
			set[a.shoulder] = delta{lift, false}
			turn = lift.Inverse().Mul(turn).Norm()
		}
		set[a.upper] = delta{turn, false}
		if a.lower >= 0 {
			set[a.lower] = delta{a.hang.Inverse().Mul(rotX(-b.elbowOf(a))).Mul(a.hang), false}
		}
	}
	rp := g.rp
	local := slices.Clone(rp.restLocal)
	gl := make([]math3d.Transform, len(local))
	for _, j := range rp.order {
		gp := rp.parentG(gl, j)
		if d, ok := set[j]; ok {
			q := d.q
			if !d.abs {
				// Relative to the parent's turn from its rest orientation.
				prest := math3d.QuatIdentity()
				if pj := rp.parents[j]; pj >= 0 {
					prest = rp.restG[pj].Rot
				}
				q = gp.Rot.Mul(prest.Inverse()).Mul(q)
			}
			local[j].Rot = gp.Rot.Inverse().Mul(q.Mul(rp.restG[j].Rot)).Norm()
		}
		if j == g.hips {
			local[j].Pos = gp.Inverse().TransformPoint(b.hipsPos)
		}
		gl[j] = gp.Mul(local[j])
	}
	return local
}

// solveLegs turns each leg's upper and lower joints in local so its ankle reaches its target with the knee bending forward, and turns the foot from its rest orientation by its pitch.
func (g *gaitPose) solveLegs(local []math3d.Transform, feet [2]footPose) {
	rp := g.rp
	for i, l := range g.legs {
		gl := rp.globals(local)
		hipsRot := gl[g.hips].Rot.Mul(rp.restG[g.hips].Rot.Inverse())
		fwd := hipsRot.RotateVec3(math3d.Vec3{Z: 1})
		u, k, f := gl[l.upper].Pos, gl[l.lower].Pos, gl[l.foot].Pos
		pole := k.Add(fwd.Scale(float32(g.S)))
		_, _, rootRot, midRot := anim3d.SolveTwoBoneIK(u, k, f, feet[i].ankle, pole)
		upperRot := rootRot.Mul(gl[l.upper].Rot).Norm()
		lowerRot := midRot.Mul(rootRot).Mul(gl[l.lower].Rot).Norm()
		local[l.upper].Rot = rp.parentG(gl, l.upper).Rot.Inverse().Mul(upperRot).Norm()
		gl = rp.globals(local)
		local[l.lower].Rot = rp.parentG(gl, l.lower).Rot.Inverse().Mul(lowerRot).Norm()
		gl = rp.globals(local)
		footRot := rp.restG[l.foot].Rot
		if feet[i].pitch != 0 {
			footRot = rotX(-feet[i].pitch).Mul(footRot)
		}
		if feet[i].incline != 0 || feet[i].bank != 0 {
			footRot = feet[i].terrainRotation().Mul(footRot)
		}
		local[l.foot].Rot = rp.parentG(gl, l.foot).Rot.Inverse().Mul(footRot).Norm()
	}
}

// r6 rounds x to six decimals for reports.
func r6(x float64) float64 { return math.Round(x*1e6) / 1e6 }
