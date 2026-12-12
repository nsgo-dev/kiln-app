package anim

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/game/pkg/math3d"
)

// gravity is the jump's downward acceleration in metres per second squared.
const gravity = 9.81

// action is a keyed motion with the feet planted except while a jump is in the air: the one-shot attacks, jump, hit reaction and cast from standing back to standing, and idle_alt, a loop that ends where it starts.
type action struct {
	kind      string
	S         float64
	intensity float64
	duration  float64
	keys      []actionKey
	events    []GaitEvent
	// both swings both arms alike, mirrored, from the swinging arm's fields; loop marks a cycle, whose last key is its first.
	both, loop bool
	// event names the event at key eventKey, the key snapped to a frame; none when empty.
	event    string
	eventKey int
	// steps move a foot while it is in the air; outside them each foot stands where its last step put it.
	steps []actionStep

	// side is the swinging arm, +1 left and -1 right, and sideName its name or that of a one-footed jump's leading foot.
	side     float64
	sideName string
	// lead is the leg a one-footed jump lands on first, an index of the gait's legs, or -1 landing on both; the other leg lands at touch.
	lead  int
	touch float64

	// A jump crouches until crouchEnd, pushes off with its heels rising until takeoff, flies air seconds leaving upward at v0 metres a second, lands at land and absorbs the landing until absorbEnd. crouch, absorb and tuck are depths in metres, push the toe-off pitch in radians, rise how far the hips rise above standing as the heels do, height and distance the flight's rise and travel.
	crouchEnd, takeoff, air, land, absorbEnd float64
	v0, height, distance                     float64
	crouch, absorb, tuck, push, rise         float64
}

// actionKey is an action's pose at time t: the angles in degrees and the hips' drop, forward shift and sideways sway in leg lengths. flex lifts an arm forward from hanging, abd out to its side, sweep turns it, so lifted, out to its side about the vertical, elbow bends it and wrist swings the hand back from the forearm; the o-fields are the other arm's. yaw turns the chest and hipsYaw the hips toward the rig's left, roll tips the hips up on the left, lean bends the body forward, and headYaw and headPitch turn the head further, up for a positive pitch. hand and ohand curl the fingers from relaxed, toward a fist at 0.5 and open and spread at -0.45; jaw opens the mouth in degrees, blink closes the eyes from 0 to 1, and lookYaw and lookPitch aim the eyes in degrees from where the head faces, on top of holding them against the chest's turn and bend.
//
// A key is a hold: the motion stops on it, easing out of the one before and into the one after. A flow key is passed through, the motion carrying on at the speed of the keys around it, which is how overshoot and follow-through settle. easeIn makes the span ending at the key accelerate into it, as a strike does.
type actionKey struct {
	t                                           float64
	flex, abd, sweep, elbow, wrist              float64
	oflex, oabd, oelbow, owrist                 float64
	yaw, hipsYaw, roll, lean, drop, shift       float64
	sway, headYaw, headPitch                    float64
	hand, ohand, jaw, blink, lookYaw, lookPitch float64
	easeIn, flow                                bool
}

// actionStep lifts the foot on side, +1 left and -1 right, at lift and sets it down at plant, to leg lengths ahead of where it stood at rest; the times are fractions of the action until quantize makes them seconds on frames.
type actionStep struct {
	side, lift, plant, to float64
}

// stepLift is how high a stepping foot rises at the middle of its step, in leg lengths.
const stepLift = 0.07

// keyFields is how many numbers an actionKey keys.
const keyFields = 24

// fields returns pointers to the key's numbers, in a fixed order.
func (k *actionKey) fields() [keyFields]*float64 {
	return [keyFields]*float64{&k.flex, &k.abd, &k.sweep, &k.elbow, &k.wrist, &k.oflex, &k.oabd, &k.oelbow, &k.owrist,
		&k.yaw, &k.hipsYaw, &k.roll, &k.lean, &k.drop, &k.shift, &k.sway, &k.headYaw, &k.headPitch,
		&k.hand, &k.ohand, &k.jaw, &k.blink, &k.lookYaw, &k.lookPitch}
}

// restElbow is the elbow bend in degrees of an arm hanging at rest.
const restElbow = 8

// headLag is how many seconds the neck and head trail the chest in an action: they follow its turns and bends a beat late, overshooting where the chest stops.
const headLag = 0.05

// actionDefaults are the lengths in seconds of the actions on 0.9 m legs, scaling with the square root of leg length, and idle_alt's.
var actionDefaults = map[string]float64{GaitAttack: 1, GaitAttack1: 1.3, GaitAttack2: 1.4, GaitHit: 0.9, GaitCast: 1.5}

// idleAltDuration is idle_alt's default length in seconds: two looks round and a weight shift each way.
const idleAltDuration = 6

// newAction sets up an attack, jump, hit, cast or idle_alt for legs S metres long from o.
func newAction(o GaitOptions, S float64, arms []gaitArm, legs [2]gaitLeg) (*action, *gaitParams, error) {
	a := &action{kind: o.Kind, S: S, intensity: o.Intensity}
	if a.intensity <= 0 {
		a.intensity = 1
	}
	froude := math.Sqrt(S / 0.9)
	p := &gaitParams{reach: 0.98}
	switch o.Kind {
	case GaitAttack, GaitAttack1, GaitAttack2:
		a.sideName = o.Side
		if a.sideName == "" {
			a.sideName = "right"
			if o.Kind == GaitAttack2 {
				a.sideName = "left"
			}
		}
		switch a.sideName {
		case "left":
			a.side = 1
		case "right":
			a.side = -1
		default:
			return nil, nil, fmt.Errorf("clip %s: unknown side %q (want left or right)", o.Kind, o.Side)
		}
		armed := false
		for _, arm := range arms {
			armed = armed || arm.side == a.side
		}
		if !armed {
			role := "RightUpperArm"
			if a.side > 0 {
				role = "LeftUpperArm"
			}
			return nil, nil, fmt.Errorf("clip %s: the rig maps no bone to %s, the arm a %s attack swings; name it in a boneMap file passed with -map", o.Kind, role, a.sideName)
		}
		a.event, a.eventKey = "hit", 4
		s := a.side
		switch o.Kind {
		case GaitAttack2:
			// Overhead chop: the arm rises high over a back arched and turned away as the weight sits back over the back foot, hangs there a beat; the front foot steps in as the arm chops down and forward, the hips turn through and the body folds over the strike, overshoots, holds a few frames and steps back to standing, slower than it struck.
			a.keys = []actionKey{
				{t: 0, elbow: restElbow, oelbow: restElbow},
				{t: 0.1, flex: 30, abd: 15, elbow: 30, oelbow: 15, yaw: -6 * s, lean: 3, drop: 0.015, hand: 0.2, flow: true},
				{t: 0.3, flex: 116, abd: 28, elbow: 78, wrist: -15, oflex: 25, oabd: 18, oelbow: 45, yaw: 25 * s, hipsYaw: 12 * s, lean: -12, drop: 0.03, shift: -0.06, sway: 0.035 * s, headPitch: 7, hand: 0.5, ohand: -0.2, lookPitch: -2},
				{t: 0.4, flex: 120, abd: 30, elbow: 84, wrist: -20, oflex: 28, oabd: 18, oelbow: 50, yaw: 28 * s, hipsYaw: 13 * s, lean: -14, drop: 0.035, shift: -0.065, sway: 0.037 * s, headPitch: 8, hand: 0.5, ohand: -0.2, lookPitch: -2},
				{t: 0.5, flex: 45, abd: 10, elbow: 4, wrist: 12, oflex: -20, oabd: 16, oelbow: 30, yaw: -22 * s, hipsYaw: -16 * s, lean: 28, drop: 0.13, shift: 0.14, sway: -0.03 * s, headPitch: -7, hand: 0.5, ohand: -0.3, jaw: 5, blink: 0.35, lookPitch: 7, easeIn: true},
				{t: 0.55, flex: 26, abd: 8, elbow: 12, wrist: 20, oflex: -24, oabd: 16, oelbow: 32, yaw: -27 * s, hipsYaw: -19 * s, lean: 33, drop: 0.145, shift: 0.15, sway: -0.032 * s, headPitch: -9, hand: 0.5, ohand: -0.3, jaw: 5, blink: 0.2, lookPitch: 7, flow: true},
				{t: 0.59, flex: 23, abd: 8, elbow: 15, wrist: 18, oflex: -24, oabd: 16, oelbow: 32, yaw: -28 * s, hipsYaw: -19 * s, lean: 34, drop: 0.15, shift: 0.15, sway: -0.032 * s, headPitch: -9, hand: 0.5, ohand: -0.3, jaw: 4, lookPitch: 7},
				{t: 0.67, flex: 24, abd: 8, elbow: 16, wrist: 16, oflex: -23, oabd: 15, oelbow: 31, yaw: -27 * s, hipsYaw: -18 * s, lean: 33, drop: 0.145, shift: 0.148, sway: -0.031 * s, headPitch: -8, hand: 0.45, ohand: -0.25, jaw: 3, lookPitch: 6},
				{t: 0.83, flex: 14, abd: 6, elbow: 20, wrist: 6, oflex: -8, oabd: 8, oelbow: 18, yaw: -8 * s, hipsYaw: -6 * s, lean: 12, drop: 0.05, shift: 0.05, sway: -0.01 * s, headPitch: -3, hand: 0.3, lookPitch: 3, flow: true},
				{t: 1, elbow: restElbow, oelbow: restElbow},
			}
			a.steps = []actionStep{{side: -s, lift: 0.38, plant: 0.5, to: 0.3}, {side: -s, lift: 0.72, plant: 0.88}}
		case GaitAttack1:
			// Horizontal strike with a step: a small dip the other way, then the arm swings out and back at shoulder height as the chest and hips turn away from the target and the weight settles on the back foot, drifting on a beat; the front foot steps in as the arm whips forward and across fully extended, the hips turning through ahead of the chest and the weight driving down over the front foot; it carries past the strike, holds a few frames and steps back to standing, slower than it struck.
			a.keys = []actionKey{
				{t: 0, elbow: restElbow, oelbow: restElbow},
				{t: 0.07, flex: 8, sweep: -6, elbow: 14, oelbow: 12, yaw: -6 * s, lean: 2, drop: 0.015, shift: 0.01, hand: 0.15, flow: true},
				{t: 0.26, flex: 85, sweep: 95, elbow: 68, wrist: -22, oflex: 35, oabd: 12, oelbow: 65, yaw: 40 * s, hipsYaw: 18 * s, lean: -8, drop: 0.05, shift: -0.06, sway: 0.035 * s, headYaw: -10 * s, hand: 0.5, ohand: 0.2, lookYaw: -6 * s},
				{t: 0.36, flex: 88, sweep: 100, elbow: 72, wrist: -26, oflex: 36, oabd: 12, oelbow: 66, yaw: 43 * s, hipsYaw: 19 * s, lean: -9, drop: 0.055, shift: -0.065, sway: 0.037 * s, headYaw: -11 * s, hand: 0.5, ohand: 0.2, lookYaw: -7 * s},
				{t: 0.47, flex: 82, sweep: -15, elbow: 3, wrist: 10, oflex: -35, oabd: 18, oelbow: 40, yaw: -36 * s, hipsYaw: -24 * s, lean: 16, drop: 0.11, shift: 0.14, sway: -0.03 * s, headYaw: 6 * s, hand: 0.5, ohand: -0.2, jaw: 5, lookYaw: 4 * s, easeIn: true},
				{t: 0.52, flex: 74, sweep: -42, elbow: 8, wrist: 20, oflex: -38, oabd: 18, oelbow: 38, yaw: -46 * s, hipsYaw: -28 * s, lean: 21, drop: 0.12, shift: 0.15, sway: -0.032 * s, headYaw: 9 * s, hand: 0.5, ohand: -0.3, jaw: 5, blink: 0.25, lookYaw: 5 * s, flow: true},
				{t: 0.56, flex: 72, sweep: -46, elbow: 12, wrist: 18, oflex: -36, oabd: 17, oelbow: 36, yaw: -48 * s, hipsYaw: -28 * s, lean: 22, drop: 0.12, shift: 0.15, sway: -0.032 * s, headYaw: 10 * s, hand: 0.5, ohand: -0.3, jaw: 4, lookYaw: 5 * s},
				{t: 0.64, flex: 70, sweep: -45, elbow: 14, wrist: 15, oflex: -34, oabd: 16, oelbow: 34, yaw: -47 * s, hipsYaw: -27 * s, lean: 21, drop: 0.118, shift: 0.148, sway: -0.031 * s, headYaw: 9 * s, hand: 0.45, ohand: -0.25, jaw: 3, lookYaw: 4 * s},
				{t: 0.8, flex: 36, sweep: -20, elbow: 24, wrist: 6, oflex: -12, oabd: 10, oelbow: 20, yaw: -15 * s, hipsYaw: -10 * s, lean: 8, drop: 0.05, shift: 0.06, sway: -0.01 * s, headYaw: 3 * s, hand: 0.3, lookYaw: 2 * s, flow: true},
				{t: 1, elbow: restElbow, oelbow: restElbow},
			}
			a.steps = []actionStep{{side: -s, lift: 0.34, plant: 0.47, to: 0.32}, {side: -s, lift: 0.7, plant: 0.86}}
		default:
			// Wind-up: a small dip the other way, then the arm swings out and back at shoulder height behind a chest turned to its side as the weight sits back, and drifts on slowly while the eyes hold the target; the strike sweeps it forward and across as the chest turns through and the weight drives forward; it carries on past the strike, recoils a little and settles back to standing. Kept level, the arm clears a large head and ears.
			a.keys = []actionKey{
				{t: 0, elbow: restElbow, oelbow: restElbow},
				{t: 0.1, flex: 8, sweep: -6, elbow: 14, oelbow: 12, yaw: -5 * s, lean: 2, drop: 0.012, shift: 0.008, hand: 0.15, flow: true},
				{t: 0.32, flex: 85, sweep: 85, elbow: 60, wrist: -20, oflex: 30, oabd: 10, oelbow: 60, yaw: 30 * s, hipsYaw: 10 * s, lean: -6, drop: 0.03, shift: -0.04, headYaw: -6 * s, hand: 0.5, ohand: 0.25, lookYaw: -4 * s},
				{t: 0.40, flex: 90, sweep: 97, elbow: 70, wrist: -25, oflex: 30, oabd: 10, oelbow: 62, yaw: 35 * s, hipsYaw: 11 * s, lean: -7, drop: 0.032, shift: -0.042, headYaw: -7 * s, hand: 0.5, ohand: 0.25, lookYaw: -5 * s},
				{t: 0.52, flex: 75, sweep: -5, elbow: 10, wrist: 15, oflex: -30, oabd: 15, oelbow: 30, yaw: -34 * s, hipsYaw: -12 * s, lean: 16, drop: 0.08, shift: 0.07, headYaw: 8 * s, hand: 0.5, ohand: -0.3, jaw: 5, lookYaw: 4 * s, easeIn: true},
				{t: 0.60, flex: 64, sweep: -40, elbow: 20, wrist: 22, oflex: -28, oabd: 16, oelbow: 30, yaw: -44 * s, hipsYaw: -16 * s, lean: 20, drop: 0.1, shift: 0.075, headYaw: 10 * s, hand: 0.5, ohand: -0.3, jaw: 5, blink: 0.25, lookYaw: 5 * s, flow: true},
				{t: 0.72, flex: 58, sweep: -32, elbow: 24, wrist: 10, oflex: -20, oabd: 14, oelbow: 28, yaw: -38 * s, hipsYaw: -13 * s, lean: 16, drop: 0.085, shift: 0.068, headYaw: 7 * s, hand: 0.4, ohand: -0.15, jaw: 2, lookYaw: 3 * s, flow: true},
				{t: 1, elbow: restElbow, oelbow: restElbow},
			}
		}
		a.duration = o.Duration
		if a.duration <= 0 {
			a.duration = actionDefaults[o.Kind] * froude
		}
	case GaitHit:
		// A blow from the front: the head and chest snap back in two frames, the hips knocked back under them, with the arms flung forward and the eyes screwed shut; the head trails and whips back further, the body hangs there a beat, then recovers slowly, the hips last.
		a.both = true
		a.keys = []actionKey{
			{t: 0, elbow: restElbow},
			{t: 0.07, flex: 26, abd: 18, elbow: 36, wrist: 14, yaw: 10, hipsYaw: 4, roll: 2, lean: -20, drop: 0.035, shift: -0.07, headPitch: 14, hand: -0.3, jaw: 5, blink: 1, easeIn: true},
			{t: 0.14, flex: 33, abd: 24, elbow: 50, wrist: 22, yaw: 13, hipsYaw: 5, roll: 2.5, lean: -26, drop: 0.07, shift: -0.09, headPitch: 18, hand: -0.4, jaw: 6, blink: 1, flow: true},
			{t: 0.24, flex: 30, abd: 22, elbow: 48, wrist: 18, yaw: 12, hipsYaw: 5, roll: 2, lean: -24, drop: 0.075, shift: -0.085, headPitch: 15, hand: -0.35, jaw: 5, blink: 0.9},
			{t: 0.52, flex: 10, abd: 10, elbow: 22, wrist: 6, yaw: 4, hipsYaw: 2, roll: 0.5, lean: -6, drop: 0.03, shift: -0.03, headPitch: 2, hand: 0.1, jaw: 2, blink: 0.15, lookPitch: -3, flow: true},
			{t: 1, elbow: restElbow},
		}
		a.duration = o.Duration
		if a.duration <= 0 {
			a.duration = actionDefaults[o.Kind] * froude
		}
	case GaitCast:
		// Anticipation: the body sinks and draws the arms back with the hands closing, holds the charge, then thrusts both arms forward and apart at chest height with the hands flung open, clear of the face as it leans in, overshoots, holds the spell out and lowers the arms back to standing.
		a.both, a.event, a.eventKey = true, "cast", 4
		a.keys = []actionKey{
			{t: 0, elbow: restElbow},
			{t: 0.10, flex: -6, abd: 8, elbow: 20, lean: -2, drop: 0.015, hand: 0.15, flow: true},
			{t: 0.27, flex: -22, abd: 16, elbow: 68, wrist: 25, lean: -6, drop: 0.06, shift: -0.025, headPitch: -4, hand: 0.55, lookPitch: 2},
			{t: 0.38, flex: -25, abd: 17, elbow: 74, wrist: 28, lean: -7, drop: 0.065, shift: -0.03, headPitch: -5, hand: 0.5, lookPitch: 2},
			{t: 0.47, flex: 80, abd: 22, elbow: 10, wrist: -18, lean: 10, drop: 0.02, shift: 0.05, headPitch: 5, hand: -0.45, jaw: 5, lookPitch: 5, easeIn: true},
			{t: 0.55, flex: 88, abd: 24, elbow: 6, wrist: -24, lean: 13, drop: 0.015, shift: 0.06, headPitch: 7, hand: -0.45, jaw: 4, lookPitch: 6, flow: true},
			{t: 0.80, flex: 78, abd: 20, elbow: 12, wrist: -14, lean: 8, drop: 0.02, shift: 0.045, headPitch: 4, hand: -0.4, jaw: 2, lookPitch: 4},
			{t: 1, elbow: restElbow},
		}
		a.duration = o.Duration
		if a.duration <= 0 {
			a.duration = actionDefaults[o.Kind] * froude
		}
	case GaitIdleAlt:
		// A look round: the eyes lead and the head follows to the left as the weight settles on the left leg, holds, comes back through centre, then glances down to the right with the weight on the right leg while the right hand fidgets, and returns. Each look starts with a blink, as a person's gaze shifts do.
		a.loop = true
		a.keys = []actionKey{
			{t: 0, elbow: restElbow, oelbow: restElbow},
			{t: 0.13, elbow: 10, oelbow: 9, yaw: 2, sway: 0.03, roll: 2.5, headYaw: 3, lookYaw: 9, blink: 1},
			{t: 0.20, elbow: 11, oelbow: 9, yaw: 4, sway: 0.032, roll: 3, headYaw: 20, headPitch: 2, lookYaw: 6, flow: true},
			{t: 0.24, elbow: 11, oelbow: 9, yaw: 5, sway: 0.033, roll: 3, headYaw: 26, headPitch: 3, lookYaw: 2},
			{t: 0.40, elbow: 12, oelbow: 10, yaw: 5, sway: 0.03, roll: 3, headYaw: 24, headPitch: 2, lookYaw: 4, lookPitch: 1},
			{t: 0.52, elbow: restElbow, oelbow: restElbow, sway: 0, headYaw: 0, flow: true},
			{t: 0.58, elbow: 12, oelbow: 9, wrist: 0, yaw: -3, sway: -0.03, roll: -2.5, headYaw: -4, headPitch: -2, lookYaw: -8, lookPitch: -4, blink: 1},
			{t: 0.66, flex: 12, elbow: 30, wrist: 10, oelbow: 9, yaw: -5, sway: -0.034, roll: -3, headYaw: -16, headPitch: -9, lookYaw: -3, lookPitch: -3, hand: 0.4},
			{t: 0.74, flex: 14, elbow: 34, wrist: 14, oelbow: 9, yaw: -5, sway: -0.034, roll: -3, headYaw: -17, headPitch: -10, lookYaw: -2, lookPitch: -2, hand: -0.3, flow: true},
			{t: 0.82, flex: 12, elbow: 30, wrist: 8, oelbow: 9, yaw: -4, sway: -0.032, roll: -3, headYaw: -15, headPitch: -8, lookYaw: -3, lookPitch: -2, hand: 0.35},
			{t: 1, elbow: restElbow, oelbow: restElbow},
		}
		a.side = -1
		a.sideName = "right"
		a.duration = o.Duration
		if a.duration <= 0 {
			a.duration = idleAltDuration
		}
	case GaitJump:
		a.lead = -1
		switch o.Land {
		case "", "both":
		case "one":
			a.sideName = o.Side
			switch a.sideName {
			case "", "right":
				a.sideName, a.lead = "right", 1
			case "left":
				a.lead = 0
			default:
				return nil, nil, fmt.Errorf("clip jump: unknown side %q (want left or right)", o.Side)
			}
		default:
			return nil, nil, fmt.Errorf("clip jump: unknown landing %q (want one or both)", o.Land)
		}
		a.both = true
		a.height = o.Height
		if a.height <= 0 {
			a.height = 0.35 * S
		}
		a.distance = o.Distance
		if a.distance <= 0 {
			a.distance = 0.8 * S
		}
		if o.InPlace {
			a.distance = 0
		}
		a.crouch, a.absorb, a.tuck = 0.3*S*a.intensity, 0.26*S*a.intensity, 0.4*S*a.intensity
		a.push = 35 * math.Pi / 180
		for _, l := range legs {
			a.push = min(a.push, math.Asin(min(1, maxRollLift*S/l.toeZ())))
		}
		for _, l := range legs {
			up, _, _ := l.rolled(-a.push, math3d.Vec3{})
			a.rise += float64(up.Y-l.ankle.Y) / 2
		}
		// The ground phases scale with the square root of leg length, as gait timing does; -duration stretches them around the flight.
		a.crouchEnd, a.takeoff = 0.32*froude, 0.44*froude
		a.absorbEnd, a.duration = 0.14*froude, 0.48*froude
		a.air = 2 * math.Sqrt(2*a.height/gravity)
		if o.Duration > 0 {
			ground := o.Duration - a.air
			if ground < 0.2*froude {
				return nil, nil, fmt.Errorf("clip jump: -duration %.3g s leaves %.3g s on the ground around %.3g s in the air; raise -duration or lower -height", o.Duration, max(0, ground), a.air)
			}
			k := ground / (a.takeoff + a.duration)
			a.crouchEnd, a.takeoff, a.absorbEnd, a.duration = k*a.crouchEnd, k*a.takeoff, k*a.absorbEnd, k*a.duration
		}
	}
	return a, p, nil
}

// quantize puts the action's events on frames of fps, fixes its timeline in seconds and returns its length. A jump keeps whole frames in the air, so its height becomes that of the flight that lasts them.
func (a *action) quantize(fps float64) float64 {
	snap := func(t float64) float64 { return math.Round(t*fps) / fps }
	if a.kind != GaitJump {
		a.duration = max(4, math.Round(a.duration*fps)) / fps
		for i := range a.keys {
			a.keys[i].t *= a.duration
		}
		for i := range a.steps {
			a.steps[i].lift, a.steps[i].plant = snap(a.steps[i].lift*a.duration), snap(a.steps[i].plant*a.duration)
		}
		if a.event != "" {
			at := snap(a.keys[a.eventKey].t)
			a.keys[a.eventKey].t = at
			a.events = []GaitEvent{{Time: r6(at), Name: a.event, Payload: a.sideName}}
		}
		return a.duration
	}
	// The ground after landing is a.duration long until here; the crouch and push before takeoff are a.takeoff long.
	after := a.duration
	a.takeoff = max(2/fps, snap(a.takeoff))
	a.crouchEnd = min(a.crouchEnd, a.takeoff-1/fps)
	a.air = max(2, math.Round(a.air*fps)) / fps
	// The hips leave the ground rise above standing, on raised heels, and land at standing height on flat feet.
	a.v0 = (gravity*a.air*a.air/2 - a.rise) / a.air
	a.height = max(0, a.v0) * max(0, a.v0) / (2 * gravity)
	a.land = a.takeoff + a.air
	a.duration = a.land + max(2/fps, snap(after))
	a.absorbEnd = a.land + min(a.absorbEnd, a.duration-a.land-1/fps)
	// A one-footed landing sets the other foot down halfway through the absorb, still on a frame before the end.
	a.touch = a.land
	if a.lead >= 0 {
		a.touch = min(a.duration-1/fps, a.land+max(1/fps, snap((a.absorbEnd-a.land)/2)))
	}
	top := a.takeoff + a.air/2
	// Arms swing back in the crouch with the fists closing and the jaw set, up through the takeoff and open-handed over the top, and forward to balance the landing, where they carry on down past it before settling; the body folds forward in the crouch and the landing, and the head, trailing it, nods at the bottom.
	settle := a.absorbEnd + (a.duration-a.absorbEnd)*0.35
	a.keys = []actionKey{
		{t: 0, elbow: restElbow},
		{t: a.crouchEnd, flex: -45, elbow: 25, wrist: 20, lean: 28, hand: 0.5, jaw: 4, lookPitch: 6},
		{t: a.takeoff, flex: 120, abd: 12, elbow: 20, wrist: -10, lean: 4, hand: 0.1, jaw: 5, lookPitch: 2, easeIn: true},
		{t: top, flex: 100, abd: 25, elbow: 20, wrist: -15, hand: -0.4, jaw: 3, lookPitch: -4},
		{t: a.land, flex: 40, abd: 20, elbow: 30, wrist: 5, lean: 10, hand: -0.3, lookPitch: -6},
		{t: a.absorbEnd, flex: 25, abd: 10, elbow: 35, wrist: 12, lean: 24, hand: -0.1, blink: 0.6, jaw: 4, lookPitch: 4},
		{t: settle, flex: 8, abd: 6, elbow: 22, wrist: 6, lean: 12, headPitch: -3, flow: true},
		{t: a.duration, elbow: restElbow},
	}
	land := GaitEvent{Time: r6(a.land), Name: "land"}
	if a.lead >= 0 {
		land.Payload = a.sideName
	}
	a.events = []GaitEvent{{Time: r6(a.takeoff), Name: "takeoff"}, land}
	return a.duration
}

// report records the action's parameters in rep.
func (a *action) report(rep *GaitReport) {
	rep.Intensity = r6(a.intensity)
	rep.Events = a.events
	if a.kind != GaitJump {
		if !a.both && a.kind != GaitIdleAlt {
			rep.Side = a.sideName
		}
		return
	}
	rep.Height, rep.Distance, rep.AirTime = r6(a.height), r6(a.distance), r6(a.air)
	rep.Land = "both"
	if a.lead >= 0 {
		rep.Land, rep.Side = "one", a.sideName
	}
}

// tangents returns the slope in units per second of every field at key i: zero at a hold, and at a flow key the slope from the key before to the key after.
func (a *action) tangent(i int) [keyFields]float64 {
	var m [keyFields]float64
	k := a.keys[i]
	if !k.flow || i == 0 || i == len(a.keys)-1 {
		return m
	}
	p, n := a.keys[i-1], a.keys[i+1]
	if n.t <= p.t {
		return m
	}
	pf, nf := p.fields(), n.fields()
	for f := range m {
		m[f] = (*nf[f] - *pf[f]) / (n.t - p.t)
	}
	return m
}

// at returns the action's key at t: the keys either side eased into each other, or through a flow key at its speed, scaled from standing by the intensity, with angles in radians and lengths in metres. A loop wraps t into its length.
func (a *action) at(t float64) actionKey {
	if a.loop && a.duration > 0 {
		t = math.Mod(t, a.duration)
		if t < 0 {
			t += a.duration
		}
	}
	t = min(max(t, 0), a.duration)
	k := a.keys[len(a.keys)-1]
	for i := 1; i < len(a.keys); i++ {
		if t > a.keys[i].t && i < len(a.keys)-1 {
			continue
		}
		p, n := a.keys[i-1], a.keys[i]
		dt := n.t - p.t
		x := 0.0
		if dt > 0 {
			x = min(1, max(0, (t-p.t)/dt))
		}
		mp, mn := a.tangent(i-1), a.tangent(i)
		pf, nf := p.fields(), n.fields()
		k = actionKey{t: t}
		kf := k.fields()
		for f := range kf {
			u, v := *pf[f], *nf[f]
			switch {
			case n.easeIn:
				*kf[f] = u + (v-u)*x*x
			case mp[f] == 0 && mn[f] == 0:
				*kf[f] = u + (v-u)*ease(x)
			default:
				// Cubic Hermite through both keys with their slopes.
				x2, x3 := x*x, x*x*x
				*kf[f] = (2*x3-3*x2+1)*u + (x3-2*x2+x)*dt*mp[f] + (-2*x3+3*x2)*v + (x3-x2)*dt*mn[f]
			}
		}
		break
	}
	deg := math.Pi / 180 * a.intensity
	S := a.S * a.intensity
	elbow := func(e float64) float64 { return (restElbow + (e-restElbow)*a.intensity) * math.Pi / 180 }
	return actionKey{t: t,
		flex: k.flex * deg, abd: k.abd * deg, sweep: k.sweep * deg, elbow: elbow(k.elbow), wrist: k.wrist * deg,
		oflex: k.oflex * deg, oabd: k.oabd * deg, oelbow: elbow(k.oelbow), owrist: k.owrist * deg,
		yaw: k.yaw * deg, hipsYaw: k.hipsYaw * deg, roll: k.roll * deg, lean: k.lean * deg, drop: k.drop * S, shift: k.shift * S,
		sway: k.sway * S, headYaw: k.headYaw * deg, headPitch: k.headPitch * deg,
		hand: k.hand, ohand: k.ohand, jaw: k.jaw * deg, blink: min(1, max(0, k.blink)), lookYaw: k.lookYaw * math.Pi / 180, lookPitch: k.lookPitch * math.Pi / 180}
}

// stepFoot is where leg l's foot is at t: standing where its last step set it down, or in the air on the way to the next, rising stepLift at the middle.
func (a *action) stepFoot(l gaitLeg, t float64) footPose {
	S := a.S * a.intensity
	z := 0.0
	for _, st := range a.steps {
		if st.side != l.side || t <= st.lift {
			continue
		}
		if t >= st.plant {
			z = st.to * S
			continue
		}
		x := (t - st.lift) / (st.plant - st.lift)
		off := math3d.Vec3{Y: float32(stepLift * S * math.Sin(math.Pi*x)), Z: float32(z + (st.to*S-z)*ease(x))}
		return footPose{ankle: l.ankle.Add(off)}
	}
	at := l.ankle.Add(math3d.Vec3{Z: float32(z)})
	return footPose{ankle: at, down: true, contact: at}
}

// lagged is the key the neck and head take at t: the chest's headLag seconds earlier, the lag fading out over the last headLag*3 seconds of a one-shot so it still ends standing.
func (a *action) lagged(t float64) actionKey {
	lag := headLag
	if !a.loop {
		lag *= min(1, max(0, (a.duration-t)/(3*headLag)))
	}
	return a.at(t - lag)
}

// pose returns the body and feet of the action at t, with the hips drop metres lower.
func (a *action) pose(g *gaitPose, t, drop float64) (bodyPose, [2]footPose) {
	k := a.at(t)
	h := a.lagged(t)
	var b bodyPose
	var feet [2]footPose
	hips0 := g.rp.restG[g.hips].Pos
	swinging := func(arm gaitArm) bool { return a.both || arm.side == a.side }
	if a.kind == GaitJump {
		rise := smoothstep(math.Pi/6, 2*math.Pi/3, k.flex)
		b.shoulderRot = func(arm gaitArm) math3d.Quat {
			return rotY(-arm.side * 0.28 * rise).Mul(rotZ(arm.side * 0.18 * rise)).Mul(rotX(-0.45 * rise))
		}
	}
	b.armRot = func(arm gaitArm) math3d.Quat {
		if swinging(arm) {
			return rotY(arm.side * k.sweep).Mul(rotZ(arm.side * k.abd)).Mul(rotX(-k.flex))
		}
		return rotZ(arm.side * k.oabd).Mul(rotX(-k.oflex))
	}
	b.elbowOf = func(arm gaitArm) float64 {
		if swinging(arm) {
			return k.elbow
		}
		return k.oelbow
	}
	b.spine = rotY(0.5 * (k.hipsYaw + k.yaw)).Mul(rotX(0.6 * k.lean))
	b.chest = rotY(0.8 * k.yaw).Mul(rotX(0.85 * k.lean))
	b.upperChest = rotY(k.yaw).Mul(rotX(k.lean))
	if g.upperChest < 0 {
		b.chest = b.upperChest
	}
	b.neck = rotY(0.8*h.yaw + 0.4*h.headYaw).Mul(rotX(0.8*h.lean - 0.4*h.headPitch))
	b.head = rotY(0.6*h.yaw + h.headYaw).Mul(rotX(0.6*h.lean - h.headPitch))
	b.detail = func(d *detailState) {
		for _, arm := range g.arms {
			c, w := k.ohand, k.owrist
			if swinging(arm) {
				c, w = k.hand, k.wrist
			}
			side := 0
			if arm.side < 0 {
				side = 1
			}
			d.hand[side] = relaxedCurl + c
			d.wrist[side] = w
		}
		d.jaw, d.blink = k.jaw, k.blink
		// The eyes hold their target against the head's turn and bend with the chest, as far as they can, and look where the head deliberately turns.
		d.yaw = k.lookYaw - 0.5*0.6*h.yaw
		d.pitch = k.lookPitch + 0.5*0.6*h.lean
	}
	if a.kind != GaitJump {
		b.hipsPos = hips0.Add(math3d.Vec3{X: float32(k.sway), Y: float32(-drop - k.drop), Z: float32(k.shift)})
		b.hipsRot = rotY(k.hipsYaw).Mul(rotZ(k.roll))
		for i, l := range g.legs {
			feet[i] = a.stepFoot(l, t)
		}
		return b, feet
	}

	// Jump: the hips sink into the crouch, accelerate up as the heels rise, fly a ballistic arc, and sink into the landing before standing.
	var y, z float64
	var lift math3d.Vec3
	switch {
	case t <= a.crouchEnd:
		y = -a.crouch * ease(t/a.crouchEnd)
	case t <= a.takeoff:
		x := (t - a.crouchEnd) / (a.takeoff - a.crouchEnd)
		y = -a.crouch + (a.crouch+a.rise)*x*x
	case t < a.land:
		tau := t - a.takeoff
		y, z = a.rise+a.v0*tau-gravity*tau*tau/2, a.distance*tau/a.air
		// The feet rise with the hips but for the heels' lift, which they lose as they level out.
		lift = math3d.Vec3{Y: float32(y - a.rise*(1-tau/a.air)), Z: float32(z)}
	case t <= a.absorbEnd:
		x := (t - a.land) / (a.absorbEnd - a.land)
		y, z = -a.absorb*math.Sin(math.Pi/2*x), a.distance
	default:
		y, z = -a.absorb*(1-ease((t-a.absorbEnd)/(a.duration-a.absorbEnd))), a.distance
	}
	b.hipsPos = hips0.Add(math3d.Vec3{Y: float32(y - drop), Z: float32(z)})
	b.hipsRot = rotX(0.35 * k.lean)
	for i, l := range g.legs {
		f := footPose{down: true}
		// Each foot is off the ground for air seconds but for the trailing foot of a one-footed landing, which stays tucked over its landing spot until touch.
		end, span := a.land, a.air
		if a.lead >= 0 && i != a.lead {
			end, span = a.touch, a.touch-a.takeoff
		}
		switch {
		case t <= a.crouchEnd:
			f.ankle, f.contact = l.ankle, l.ankle
		case t <= a.takeoff:
			f.pitch = -a.push * ease((t-a.crouchEnd)/(a.takeoff-a.crouchEnd))
			f.ankle, f.contact, f.pivot = l.rolled(f.pitch, math3d.Vec3{})
		case t < end:
			// In the air the feet ride with the hips, tucked up, and level out from the push to land flat.
			tau := (t - a.takeoff) / span
			tuck := math3d.Vec3{Y: float32(a.tuck * math.Sin(math.Pi*tau))}
			f.down = false
			f.pitch = -a.push * (1 - ease(tau))
			ride := lift
			if t >= a.land {
				ride = math3d.Vec3{Z: float32(a.distance)}
			}
			f.ankle, _, _ = l.rolled(f.pitch, ride.Add(tuck))
		default:
			f.ankle = l.ankle.Add(math3d.Vec3{Z: float32(a.distance)})
			f.contact = f.ankle
		}
		feet[i] = f
	}
	return b, feet
}
