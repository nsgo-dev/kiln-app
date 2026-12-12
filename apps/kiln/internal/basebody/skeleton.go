package basebody

import (
	"fmt"
	"math"
)

// Joint is one bone of the body's skeleton: its name, a VRM 1.0 humanoid bone's in upper camel case as NSGo Game's humanoid roles name them, its parent's index, -1 for the root, and where its head lies at rest.
type Joint struct {
	Name   string
	Parent int
	Pos    V3
}

// Skeleton is the body's full VRM humanoid skeleton below the face: the torso with UpperChest, the shoulders, arms and hands with fifteen finger bones each, the legs and the toes. The jaw and the eyes belong to the head template, which adds them under Head.
type Skeleton struct {
	Joints []Joint
	// Hand is each hand's frame, [0] the left: Along from the wrist toward the fingertips, Thumb across the palm toward the thumb, Palm out of the palm, and Length from the wrist to the middle fingertip.
	Hand [2]HandFrame
	// Height is the landmarks' height from the soles to the top of the head.
	Height float64
}

// HandFrame is a hand's axes at rest.
type HandFrame struct {
	Along, Thumb, Palm V3
	Length             float64
}

// Index is the joint named name's index, -1 when there is none.
func (s *Skeleton) Index(name string) int {
	for i, j := range s.Joints {
		if j.Name == name {
			return i
		}
	}
	return -1
}

// Pos is where the joint named name lies; it panics on a name the skeleton lacks, which only a programming error gives.
func (s *Skeleton) Pos(name string) V3 {
	i := s.Index(name)
	if i < 0 {
		panic("basebody: no joint " + name)
	}
	return s.Joints[i].Pos
}

// LandmarkNames are the landmarks NewSkeleton needs, as package autorig names them.
var LandmarkNames = []string{
	"hips", "spine", "chest", "neck", "head", "headTop",
	"clavicle.L", "shoulder.L", "elbow.L", "wrist.L", "handTip.L",
	"clavicle.R", "shoulder.R", "elbow.R", "wrist.R", "handTip.R",
	"hip.L", "knee.L", "ankle.L", "toe.L",
	"hip.R", "knee.R", "ankle.R", "toe.R",
}

// Fingers are the four fingers after the thumb, from the index to the little finger, and FingerSegments their bones' suffixes; the thumb's are ThumbSegments.
var (
	Fingers        = []string{"Index", "Middle", "Ring", "Little"}
	FingerSegments = []string{"Proximal", "Intermediate", "Distal"}
	ThumbSegments  = []string{"Metacarpal", "Proximal", "Distal"}
)

// sides are the two sides' name prefixes, the character's left first, at +X.
var sides = [2]string{"Left", "Right"}

// sideSign is +1 on the character's left and -1 on its right.
func sideSign(k int) float64 { return [2]float64{1, -1}[k] }

// landmarkSuffix is the autorig landmark suffix for side k.
func landmarkSuffix(k int) string { return [2]string{".L", ".R"}[k] }

// fingerShape is how a finger sits on the hand, as shares of the hand's length: where its base lies across the knuckles from the palm's middle toward the thumb, how far it spreads toward the thumb per unit of length, its length and its radius at the base; and curl, how far its joints bend toward the palm beyond fingerCurl, in radians.
type fingerShape struct {
	across, spread, length, radius, curl float64
}

// fingerShapes are the index to the little finger's.
var fingerShapes = [4]fingerShape{
	{0.13, 0.08, 0.50, 0.061, -0.04},
	{0.043, 0.02, 0.55, 0.063, 0},
	{-0.045, -0.05, 0.52, 0.058, 0.06},
	{-0.128, -0.11, 0.42, 0.053, 0.12},
}

// fingerSplit is each finger bone's share of its finger's length, and thumbSplit the thumb's, as shares of the hand's length.
var (
	fingerSplit = [3]float64{0.44, 0.31, 0.25}
	thumbSplit  = [3]float64{0.24, 0.18, 0.16}
)

// palmLength is the share of the hand's length from the wrist to the knuckles, palmWidth and palmDepth the palm's full width and thickness.
const (
	palmLength = 0.45
	palmWidth  = 0.40
	palmDepth  = 0.13
)

// fingerCurl is how far, in radians, each finger joint bends toward the palm at rest: a relaxed hand, whose fingers curl more from the index to the little finger, so they part rather than lie flat as one.
const fingerCurl = 0.16

// HandTurn is how far, in radians, a relaxed hand turns its back toward the front from facing out to the side, the default of SkeletonOptions.HandTurn.
const HandTurn = 1.2

// SkeletonOptions steer NewSkeletonWith.
type SkeletonOptions struct {
	// HandTurn is how far each hand turns its back toward the front, in radians.
	HandTurn float64
}

// NewSkeleton is NewSkeletonWith the default options.
func NewSkeleton(lm map[string]V3) (*Skeleton, error) {
	return NewSkeletonWith(lm, SkeletonOptions{HandTurn: HandTurn})
}

// NewSkeletonWith places the full skeleton on landmarks, by package autorig's names (LandmarkNames): the torso, arm and leg joints on them, UpperChest part way from the chest to the neck, the toes at the ball of the foot, and each finger by the hand's proportions from its wrist and fingertip.
func NewSkeletonWith(lm map[string]V3, o SkeletonOptions) (*Skeleton, error) {
	for _, n := range LandmarkNames {
		if _, ok := lm[n]; !ok {
			return nil, fmt.Errorf("basebody: no %s landmark", n)
		}
	}
	s := &Skeleton{}
	addJ := func(name, parent string, p V3) {
		pi := -1
		if parent != "" {
			pi = s.Index(parent)
		}
		s.Joints = append(s.Joints, Joint{Name: name, Parent: pi, Pos: p})
	}
	chest, neck := lm["chest"], lm["neck"]
	addJ("Hips", "", lm["hips"])
	addJ("Spine", "Hips", lm["spine"])
	addJ("Chest", "Spine", chest)
	addJ("UpperChest", "Chest", add(chest, scale(sub(neck, chest), 0.45)))
	addJ("Neck", "UpperChest", neck)
	addJ("Head", "Neck", lm["head"])
	sole := math.Min(lm["toe.L"][1], lm["toe.R"][1])
	s.Height = lm["headTop"][1] - math.Min(sole, math.Min(lm["ankle.L"][1], lm["ankle.R"][1]))
	for k, side := range sides {
		sfx := landmarkSuffix(k)
		addJ(side+"Shoulder", "UpperChest", lm["clavicle"+sfx])
		addJ(side+"UpperArm", side+"Shoulder", lm["shoulder"+sfx])
		addJ(side+"LowerArm", side+"UpperArm", lm["elbow"+sfx])
		wrist := lm["wrist"+sfx]
		addJ(side+"Hand", side+"LowerArm", wrist)
		hf := handFrame(wrist, lm["handTip"+sfx], sideSign(k), o.HandTurn)
		s.Hand[k] = hf
		for i, f := range thumbJoints(wrist, hf) {
			parent := side + "Hand"
			if i > 0 {
				parent = side + "Thumb" + ThumbSegments[i-1]
			}
			addJ(side+"Thumb"+ThumbSegments[i], parent, f)
		}
		for fi, name := range Fingers {
			for i, f := range fingerJoints(wrist, hf, fingerShapes[fi]) {
				parent := side + "Hand"
				if i > 0 {
					parent = side + name + FingerSegments[i-1]
				}
				addJ(side+name+FingerSegments[i], parent, f)
			}
		}
	}
	for k, side := range sides {
		sfx := landmarkSuffix(k)
		addJ(side+"UpperLeg", "Hips", lm["hip"+sfx])
		addJ(side+"LowerLeg", side+"UpperLeg", lm["knee"+sfx])
		ankle, toe := lm["ankle"+sfx], lm["toe"+sfx]
		addJ(side+"Foot", side+"LowerLeg", ankle)
		addJ(side+"Toes", side+"Foot", toesJoint(ankle, toe))
	}
	return s, nil
}

// toesJoint is the ball of the foot: two thirds of the way from the ankle to the toe tip across the ground, at the toe tip's height.
func toesJoint(ankle, toe V3) V3 {
	return V3{lerp(ankle[0], toe[0], 0.66), toe[1], lerp(ankle[2], toe[2], 0.66)}
}

// handFrame is the hand's axes from its wrist and its middle fingertip, side the hand's sign: with its palm toward the thigh and its thumb to the front, as a relaxed hand hangs, then turned by turn radians about its length, its thumb toward the body and its palm toward the back.
func handFrame(wrist, tip V3, side, turn float64) HandFrame {
	along := norm(sub(tip, wrist))
	thumb := sub(V3{0, 0, 1}, scale(along, along[2]))
	if length(thumb) < 1e-6 {
		thumb = V3{0, 1, 0}
	}
	thumb = norm(thumb)
	palm := cross(along, thumb)
	if palm[0]*side > 0 {
		palm = scale(palm, -1)
	}
	c, sn := math.Cos(turn), math.Sin(turn)
	thumb, palm = norm(add(scale(thumb, c), scale(palm, sn))), norm(sub(scale(palm, c), scale(thumb, sn)))
	return HandFrame{Along: along, Thumb: thumb, Palm: palm, Length: length(sub(tip, wrist))}
}

// handPoint is the point at (a, t, p) hand lengths along the hand, toward the thumb and out of the palm from the wrist.
func handPoint(wrist V3, hf HandFrame, a, t, p float64) V3 {
	L := hf.Length
	return add(wrist, add(scale(hf.Along, a*L), add(scale(hf.Thumb, t*L), scale(hf.Palm, p*L))))
}

// fingerDir is a finger's direction at its base: along the hand, spread toward the thumb.
func fingerDir(hf HandFrame, spread float64) V3 {
	return norm(add(hf.Along, scale(hf.Thumb, spread)))
}

// curl bends d toward the palm by angle a.
func curl(d V3, hf HandFrame, a float64) V3 {
	return norm(add(scale(d, math.Cos(a)), scale(hf.Palm, math.Sin(a))))
}

// fingerPolyline is a finger's points from its base to its tip: its three joints and the tip.
func fingerPolyline(wrist V3, hf HandFrame, f fingerShape) [4]V3 {
	var out [4]V3
	p := handPoint(wrist, hf, palmLength, f.across, 0)
	d := fingerDir(hf, f.spread)
	out[0] = p
	for i := range 3 {
		d = curl(d, hf, fingerCurl+f.curl)
		p = add(p, scale(d, f.length*fingerSplit[i]*hf.Length))
		out[i+1] = p
	}
	return out
}

func fingerJoints(wrist V3, hf HandFrame, f fingerShape) [3]V3 {
	pl := fingerPolyline(wrist, hf, f)
	return [3]V3{pl[0], pl[1], pl[2]}
}

// thumbDir is the thumb's direction at its base: along the hand, toward the thumb's side and out of the palm, so a relaxed thumb lies in front of the index finger rather than apart from the hand.
func thumbDir(hf HandFrame) V3 {
	return norm(add(add(scale(hf.Along, 0.75), scale(hf.Thumb, 0.3)), scale(hf.Palm, 0.55)))
}

// thumbPolyline is the thumb's points from its metacarpal's base to its tip.
func thumbPolyline(wrist V3, hf HandFrame) [4]V3 {
	var out [4]V3
	p := handPoint(wrist, hf, 0.08, 0.1, 0.03)
	d := thumbDir(hf)
	out[0] = p
	for i := range 3 {
		if i > 0 {
			// Each joint bends the thumb toward the fingers.
			d = norm(add(scale(d, math.Cos(0.25)), scale(norm(sub(hf.Along, scale(hf.Thumb, 0.6))), math.Sin(0.25))))
		}
		p = add(p, scale(d, thumbSplit[i]*hf.Length))
		out[i+1] = p
	}
	return out
}

func thumbJoints(wrist V3, hf HandFrame) [3]V3 {
	pl := thumbPolyline(wrist, hf)
	return [3]V3{pl[0], pl[1], pl[2]}
}
