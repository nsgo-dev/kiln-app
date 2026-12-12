package anim

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/game/pkg/anim3d"
	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/math3d"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

// Spring modes of SpringOptions.Mode.
const (
	// SpringsBake simulates the rig's spring chains over the clip and keys their swing into it.
	SpringsBake = "bake"
	// SpringsLive leaves the chains unkeyed, for an engine that simulates them from the VRMC_springBone setup.
	SpringsLive = "live"
	// SpringsOff does neither.
	SpringsOff = "off"
)

// SpringOptions configures BakeSprings.
type SpringOptions struct {
	// Loop simulates the clip as a cycle: it plays it over until the chains swing the same way each time, keeps the last time and closes what is left of the seam, so the clip still loops.
	Loop bool
	// Map maps the humanoid roles to the rig's bone names, which places the colliders; nil guesses one.
	Map *anim3d.BoneMap
	// Live only clears the chains' keys, for an engine that simulates them from the rig's setup.
	Live bool
}

// SpringReport is what BakeSprings simulated.
type SpringReport struct {
	Chains    int  `json:"chains"`
	Colliders int  `json:"colliders"`
	Loop      bool `json:"loop,omitempty"`
	// Warmup is the seconds simulated before the kept pass: the clip's cycles played over until the swing repeats, or the first pose held while the chains settle.
	Warmup float64 `json:"warmup"`
	// Seam is the largest turn in degrees of a chain joint between the kept cycle's last frame and its first, before the seam was closed; a cycle that settled leaves under a degree.
	Seam float64 `json:"seam,omitempty"`
	// Swing is the largest turn in degrees of a chain joint away from its keyed pose.
	Swing float64 `json:"swing"`
	// HairHits and SkirtHits are how many of the clip's keys pose a vertex swung by a hair or a skirt chain inside a collider its chain should clear, past hitTolerance.
	HairHits  int `json:"hairHits"`
	SkirtHits int `json:"skirtHits"`
	// Outdated is set when the setup is on kiln rig's chains but older than SpringSetupVersion: a rig kiln rig -chains wrote before its springs were last tuned, whose chains and weights are older too.
	Outdated bool `json:"outdated,omitempty"`
}

// chainJoint matches the secondary chain joints kiln rig -chains adds: Hair<n>_<k> and Skirt<n>_<k>.
var chainJoint = regexp.MustCompile(`^(Hair|Skirt)(\d+)_(\d+)$`)

// springChain is one of a rig's secondary chains, root first.
type springChain struct {
	kind   string
	name   string
	joints []int
}

// rigChains returns the rig's Hair and Skirt chains, each a run of joints <kind><n>_0, _1, ... each the child of the one before, in kind then number order.
func rigChains(rig *anim3d.Rig) []springChain {
	type key struct {
		kind string
		n    int
	}
	byChain := map[key]map[int]int{}
	for j := range rig.JointCount() {
		m := chainJoint.FindStringSubmatch(rig.BoneName(j))
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[2])
		k, _ := strconv.Atoi(m[3])
		c := key{m[1], n}
		if byChain[c] == nil {
			byChain[c] = map[int]int{}
		}
		byChain[c][k] = j
	}
	var out []springChain
	for c, js := range byChain {
		ch := springChain{kind: c.kind, name: fmt.Sprintf("%s%d", c.kind, c.n)}
		for k := 0; ; k++ {
			j, ok := js[k]
			if !ok || (k > 0 && rig.Parent(j) != ch.joints[k-1]) {
				break
			}
			ch.joints = append(ch.joints, j)
		}
		if len(ch.joints) >= 2 {
			out = append(out, ch)
		}
	}
	slices.SortFunc(out, func(a, b springChain) int {
		if c := cmp.Compare(b.kind, a.kind); c != 0 {
			return c // Skirt before Hair, as kiln rig lists them
		}
		return cmp.Compare(len(a.name), len(b.name))*2 + cmp.Compare(a.name, b.name)
	})
	return out
}

// springParams are a chain kind's spring settings for a 1.6 m character, from its root joint to its last; BakeSprings scales the lengths and speeds to the rig's height.
type springParams struct {
	stiffRoot, stiffTip float64
	drag                float64
	gravity             float64
	hitRadius           float64
}

// Hair is stiffer than a skirt, as its locks lie close over the head and over one another, and a soft swing turns them through both, and damped more, so it settles sooner; neither has gravity, which would pull the chains off their rest pose into the body.
var chainParams = map[string]springParams{
	"Hair":  {stiffRoot: 14, stiffTip: 7, drag: 0.6, gravity: 0, hitRadius: 0.03},
	"Skirt": {stiffRoot: 9, stiffTip: 4, drag: 0.35, gravity: 0, hitRadius: 0.08},
}

// faceLockStiff and faceLockDrag set the locks beside the face, kiln rig's Hair1 and Hair7, apart from the rest of the hair: they hang an inch from the cheeks and the neck, so they swing stiffer and settle sooner, or a jump's landing throws them through the jaw.
const (
	faceLockStiff = 3
	faceLockDrag  = 0.6
)

// SpringSetupVersion is the version of the setup AutoSpringSetup writes, carried in the extension's extras as kilnSprings; it goes up whenever the setup changes, so BakeSprings can tell a rig written before (see SpringReport.Outdated) and kiln character rigs it again.
const SpringSetupVersion = 2

// referenceHeight is the character height chainParams are set for.
const referenceHeight = 1.6

// The VRMC_springBone 1.0 JSON kiln writes, which gltf.Document.SpringBone reads back.
type (
	vrmcSpringBone struct {
		SpecVersion    string              `json:"specVersion"`
		Colliders      []vrmcCollider      `json:"colliders,omitempty"`
		ColliderGroups []vrmcColliderGroup `json:"colliderGroups,omitempty"`
		Springs        []vrmcSpring        `json:"springs"`
		Extras         *springExtras       `json:"extras,omitempty"`
	}
	// springExtras marks a setup AutoSpringSetup wrote with the SpringSetupVersion it wrote.
	springExtras struct {
		KilnSprings int `json:"kilnSprings"`
	}
	vrmcCollider struct {
		Node  int       `json:"node"`
		Shape vrmcShape `json:"shape"`
	}
	vrmcShape struct {
		Sphere  *vrmcSphere  `json:"sphere,omitempty"`
		Capsule *vrmcCapsule `json:"capsule,omitempty"`
	}
	vrmcSphere struct {
		Offset [3]float32 `json:"offset"`
		Radius float32    `json:"radius"`
	}
	vrmcCapsule struct {
		Offset [3]float32 `json:"offset"`
		Radius float32    `json:"radius"`
		Tail   [3]float32 `json:"tail"`
	}
	vrmcColliderGroup struct {
		Name      string `json:"name"`
		Colliders []int  `json:"colliders"`
	}
	vrmcSpring struct {
		Name           string      `json:"name"`
		Joints         []vrmcJoint `json:"joints"`
		ColliderGroups []int       `json:"colliderGroups,omitempty"`
	}
	vrmcJoint struct {
		Node         int        `json:"node"`
		HitRadius    float32    `json:"hitRadius"`
		Stiffness    float32    `json:"stiffness"`
		GravityPower float32    `json:"gravityPower"`
		GravityDir   [3]float32 `json:"gravityDir"`
		DragForce    float32    `json:"dragForce"`
	}
)

// collider is one fitted collision volume: a capsule from a to b, or a sphere at a when b equals a, in rest model space, on joint.
type collider struct {
	joint  int
	a, b   math3d.Vec3
	radius float64
}

// distance is how far p is from the collider's axis.
func (c collider) distance(p math3d.Vec3) float64 {
	return float64(p.Sub(closestOnSegment(c.a, c.b, p)).Len())
}

func closestOnSegment(a, b, p math3d.Vec3) math3d.Vec3 {
	d := b.Sub(a)
	l := d.LenSq()
	if l < 1e-12 {
		return a
	}
	t := math3d.Clamp(p.Sub(a).Dot(d)/l, 0, 1)
	return a.Add(d.Scale(t))
}

// SpringSetupOptions are what SpringSetup takes from the caller rather than fitting itself.
type SpringSetupOptions struct {
	// HairColliders, when set, are the colliders the hair chains swing clear of in place of the ones fitted to the skin: exact sizes from the template the hair was built on.
	HairColliders []ExplicitCollider
	// FaceLocks name the hair chains that hang beside the face, which swing stiffer and settle sooner; nil takes kiln rig's Hair1 and Hair7.
	FaceLocks []string
}

// ExplicitCollider is a sphere, when A equals B, or a capsule from A to B, at rest in model space, on the joint of humanoid role Bone.
type ExplicitCollider struct {
	Bone   string
	A, B   [3]float64
	Radius float64
}

// AutoSpringSetup is SpringSetup with every collider fitted and kiln rig's face locks.
func AutoSpringSetup(doc *gltf.Document, m *anim3d.BoneMap) (json.RawMessage, error) {
	return SpringSetup(doc, m, SpringSetupOptions{})
}

// SpringSetup fits a VRMC_springBone setup to doc's Hair and Skirt chains, as kiln rig -chains names them, and returns it as the extension's JSON, nil when the rig has no chains. kiln rig -chains writes it into the rig, where kiln clip, kiln vrm and NSGo Game's spring bones all read it. Each chain gets its kind's stiffness, falling from root to tip, drag, gravity and hit radius, scaled to the rig's height. The skirt chains collide with capsules on the hips and the legs and the hair chains with a sphere on the head and capsules on the neck and chest, each as thick as the skin around its bone but never reaching a chain joint at rest, so the rest pose stays still.
func SpringSetup(doc *gltf.Document, m *anim3d.BoneMap, o SpringSetupOptions) (json.RawMessage, error) {
	rig, err := anim3d.NewRigAllSkins(doc)
	if err != nil {
		return nil, fmt.Errorf("springs: %w", err)
	}
	chains := rigChains(rig)
	if len(chains) == 0 {
		return nil, nil
	}
	if m == nil {
		m = inferredBoneMap(doc, rig)
	}
	rp := newRigPose(rig)
	bone := func(role string) int {
		if b, ok := m.Bones[role]; ok {
			if j, ok := rig.BoneIndex(b); ok {
				return j
			}
		}
		return -1
	}
	// The rig's height scales the settings: its lowest and highest joints, at least the hips' height.
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, g := range rp.restG {
		lo, hi = min(lo, float64(g.Pos.Y)), max(hi, float64(g.Pos.Y))
	}
	height := max(hi-min(lo, 0), 1e-3)
	if h := headTop(doc, rp, bone("Head")); h > hi {
		height = h - min(lo, 0)
	}
	scale := height / referenceHeight

	// Each bone's skin: the rest positions of the vertices weighted most to it.
	skin := map[int][]math3d.Vec3{}
	restSkin(doc, rp, func(p math3d.Vec3, j int, w float32) {
		if w >= 0.6 {
			skin[j] = append(skin[j], p)
		}
	})
	// skinRadius is the median distance of a bone's skin from its axis a-b, 0 without skin.
	skinRadius := func(j int, a, b math3d.Vec3) float64 {
		var d []float64
		for _, p := range skin[j] {
			d = append(d, float64(p.Sub(closestOnSegment(a, b, p)).Len()))
		}
		if len(d) < 8 {
			return 0
		}
		slices.Sort(d)
		return d[len(d)/2]
	}
	capsule := func(j, to int) *collider {
		if j < 0 || to < 0 {
			return nil
		}
		a, b := rp.restG[j].Pos, rp.restG[to].Pos
		return &collider{joint: j, a: a, b: b, radius: skinRadius(j, a, b)}
	}
	groups := map[string][]*collider{}
	for _, side := range []string{"Left", "Right"} {
		groups["Skirt"] = append(groups["Skirt"], capsule(bone(side+"UpperLeg"), bone(side+"LowerLeg")), capsule(bone(side+"LowerLeg"), bone(side+"Foot")))
	}
	// The pelvis: a capsule across the hip joints as thick as the thighs, which the skirt's own weights to the hips do not inflate.
	if h, l, r := bone("Hips"), bone("LeftUpperLeg"), bone("RightUpperLeg"); h >= 0 && l >= 0 && r >= 0 {
		var thigh float64
		for _, c := range groups["Skirt"] {
			if c != nil && (c.joint == l || c.joint == r) {
				thigh = max(thigh, c.radius)
			}
		}
		groups["Skirt"] = append(groups["Skirt"], &collider{joint: h, a: rp.restG[l].Pos, b: rp.restG[r].Pos, radius: thigh})
	}
	if len(o.HairColliders) > 0 {
		for _, c := range o.HairColliders {
			if j := bone(c.Bone); j >= 0 {
				v := func(p [3]float64) math3d.Vec3 {
					return math3d.Vec3{X: float32(p[0]), Y: float32(p[1]), Z: float32(p[2])}
				}
				groups["Hair"] = append(groups["Hair"], &collider{joint: j, a: v(c.A), b: v(c.B), radius: c.Radius})
			}
		}
	} else {
		groups["Hair"] = append(groups["Hair"], capsule(bone("Neck"), bone("Head")), capsule(bone("Chest"), bone("Neck")))
	}
	if h := bone("Head"); h >= 0 && len(skin[h]) >= 8 && len(o.HairColliders) == 0 {
		// The skull: a sphere at the middle of the head's skin, as wide as its median reach.
		var c math3d.Vec3
		for _, p := range skin[h] {
			c = c.Add(p)
		}
		c = c.Scale(1 / float32(len(skin[h])))
		groups["Hair"] = append(groups["Hair"], &collider{joint: h, a: c, b: c, radius: skinRadius(h, c, c)})
	}

	// Each segment's tail is held off the colliders by its hit radius: half the gap to the neighbouring chains' tails, so the chains between them cover the cloth or hair, but never past a collider's skin at rest; a collider the rest pose reaches into shrinks to clear it, so the rest pose pushes nothing.
	margin := 0.004 * scale
	hits := make([][]float64, len(chains))
	for ci, ch := range chains {
		hits[ci] = make([]float64, len(ch.joints))
		for k := range len(ch.joints) - 1 {
			tail := rp.restG[ch.joints[k+1]].Pos
			gap := math.Inf(1)
			for _, nb := range chainNeighbours(chains, ci) {
				if k+1 < len(chains[nb].joints) {
					gap = min(gap, float64(tail.Sub(rp.restG[chains[nb].joints[k+1]].Pos).Len()))
				}
			}
			hit := min(gap/2, chainParams[ch.kind].hitRadius*scale)
			for _, c := range groups[ch.kind] {
				if c != nil && c.radius > 0 {
					hit = min(hit, c.distance(tail)-c.radius-margin)
				}
			}
			hits[ci][k] = max(0, hit)
		}
	}
	sb := vrmcSpringBone{SpecVersion: gltf.VRMCSpringBoneSpecVersion, Extras: &springExtras{KilnSprings: SpringSetupVersion}}
	groupIndex := map[string]int{}
	for _, kind := range []string{"Skirt", "Hair"} {
		var idx []int
		for _, c := range groups[kind] {
			if c == nil || c.radius <= 0 {
				continue
			}
			r := c.radius
			for ci, ch := range chains {
				if ch.kind != kind {
					continue
				}
				for k := range len(ch.joints) - 1 {
					r = min(r, c.distance(rp.restG[ch.joints[k+1]].Pos)-hits[ci][k]-margin)
				}
			}
			if r < 0.25*c.radius {
				continue
			}
			inv := rp.restG[c.joint].Inverse()
			a, b := inv.TransformPoint(c.a), inv.TransformPoint(c.b)
			shape := vrmcShape{Capsule: &vrmcCapsule{Offset: arr3(a), Radius: float32(r), Tail: arr3(b)}}
			if c.a == c.b {
				shape = vrmcShape{Sphere: &vrmcSphere{Offset: arr3(a), Radius: float32(r)}}
			}
			sb.Colliders = append(sb.Colliders, vrmcCollider{Node: c.joint, Shape: shape})
			idx = append(idx, len(sb.Colliders)-1)
		}
		if len(idx) > 0 {
			groupIndex[kind] = len(sb.ColliderGroups)
			sb.ColliderGroups = append(sb.ColliderGroups, vrmcColliderGroup{Name: kind, Colliders: idx})
		}
	}
	for ci, ch := range chains {
		p := chainParams[ch.kind]
		faceLock := chainNumber(ch.name) == 1 || chainNumber(ch.name) == 7
		if o.FaceLocks != nil {
			faceLock = slices.Contains(o.FaceLocks, ch.name)
		}
		if ch.kind == "Hair" && faceLock {
			p.stiffRoot, p.stiffTip, p.drag = p.stiffRoot*faceLockStiff, p.stiffTip*faceLockStiff, faceLockDrag
		}
		sp := vrmcSpring{Name: ch.name}
		if g, ok := groupIndex[ch.kind]; ok {
			sp.ColliderGroups = []int{g}
		}
		for k, j := range ch.joints {
			f := min(1, float64(k)/float64(max(1, len(ch.joints)-2)))
			sp.Joints = append(sp.Joints, vrmcJoint{
				Node:         j,
				HitRadius:    float32(hits[ci][k]),
				Stiffness:    float32((p.stiffRoot + (p.stiffTip-p.stiffRoot)*f) * scale),
				GravityPower: float32(p.gravity * scale),
				GravityDir:   [3]float32{0, -1, 0},
				DragForce:    float32(p.drag),
			})
		}
		sb.Springs = append(sb.Springs, sp)
	}
	return json.Marshal(sb)
}

// chainNeighbours returns the chains beside chains[ci] of its kind: a skirt's chains go all round by number, so the first and last are neighbours too; a hair chain's neighbours are the chains numbered one either side of it, as kiln rig numbers them by their eighth of the way round the head, so chains across a sector without hair, the face's among them, or a lock numbered apart, have none there.
func chainNeighbours(chains []springChain, ci int) []int {
	var same []int
	for i, ch := range chains {
		if ch.kind == chains[ci].kind {
			same = append(same, i)
		}
	}
	at := slices.Index(same, ci)
	var out []int
	switch {
	case len(same) < 2:
	case chains[ci].kind == "Skirt" && len(same) > 2:
		out = []int{same[(at+len(same)-1)%len(same)], same[(at+1)%len(same)]}
	case chains[ci].kind == "Hair":
		n := chainNumber(chains[ci].name)
		for _, i := range same {
			if m := chainNumber(chains[i].name); m == n-1 || m == n+1 {
				out = append(out, i)
			}
		}
	default:
		if at > 0 {
			out = append(out, same[at-1])
		}
		if at+1 < len(same) {
			out = append(out, same[at+1])
		}
	}
	return out
}

// chainNumber is the number of a chain named <kind><n>, -10 without one.
func chainNumber(name string) int {
	i := strings.IndexFunc(name, func(r rune) bool { return r >= '0' && r <= '9' })
	if i < 0 {
		return -10
	}
	n, err := strconv.Atoi(name[i:])
	if err != nil {
		return -10
	}
	return n
}

func arr3(v math3d.Vec3) [3]float32 { return [3]float32{v.X, v.Y, v.Z} }

// headTop is the height of the highest vertex weighted most to the head joint, -Inf without one.
func headTop(doc *gltf.Document, rp *rigPose, head int) float64 {
	top := math.Inf(-1)
	if head < 0 {
		return top
	}
	restSkin(doc, rp, func(p math3d.Vec3, j int, w float32) {
		if j == head || rp.rig.IsDescendant(head, j) {
			top = max(top, float64(p.Y))
		}
	})
	return top
}

// restSkin calls fn with the rest model-space position of every skinned vertex of doc, the rig joint weighted most to it and that weight.
func restSkin(doc *gltf.Document, rp *rigPose, fn func(p math3d.Vec3, joint int, weight float32)) {
	for si := range doc.Skins {
		skin := &doc.Skins[si]
		mats := make([]math3d.Mat4, len(skin.Joints))
		rigJ := make([]int, len(skin.Joints))
		ok := len(skin.InverseBindMatrices) == len(skin.Joints)
		for k, n := range skin.Joints {
			if !ok || n < 0 || n >= len(doc.Nodes) {
				ok = false
				break
			}
			j, has := rp.rig.BoneIndex(doc.Nodes[n].Name)
			if !has {
				ok = false
				break
			}
			mats[k] = rp.restG[j].ToMat4().Mul(skin.InverseBindMatrices[k])
			rigJ[k] = j
		}
		if !ok {
			continue
		}
		seen := map[int]bool{}
		for ni := range doc.Nodes {
			node := &doc.Nodes[ni]
			if node.Skin != si || node.Mesh < 0 || node.Mesh >= len(doc.Meshes) || seen[node.Mesh] {
				continue
			}
			seen[node.Mesh] = true
			for pi := range doc.Meshes[node.Mesh].Primitives {
				prim := &doc.Meshes[node.Mesh].Primitives[pi]
				if len(prim.Joints0) != len(prim.Positions) || len(prim.Weights0) != len(prim.Positions) {
					continue
				}
				for v, pos := range prim.Positions {
					js, ws := prim.Joints0[v], prim.Weights0[v]
					w := [4]float32{ws.X, ws.Y, ws.Z, ws.W}
					var at math3d.Vec3
					best := -1
					for c := range 4 {
						if w[c] > 0 && int(js[c]) < len(mats) {
							at = at.Add(mats[js[c]].TransformPoint(pos).Scale(w[c]))
							if best < 0 || w[c] > w[best] {
								best = c
							}
						}
					}
					if best >= 0 {
						fn(at, rigJ[js[best]], w[best])
					}
				}
			}
		}
	}
}

// springStep is the simulation step BakeSprings feeds the springs: anim3d.SpringBones integrates at 60 Hz, so each step is one of its own.
const springStep = 1.0 / 60

// maxWarmupCycles bounds how many times BakeSprings plays a looping clip before keeping a pass, and settleSeconds is how long it holds a one-shot clip's first pose.
const (
	maxWarmupCycles = 12
	settleSeconds   = 1.5
)

// ErrNoSpringSetup is BakeSprings' error for a rig with hair or skirt chains but no VRMC_springBone setup, as kiln rig wrote before it carried one.
var ErrNoSpringSetup = errors.New("the rig has hair or skirt chains but no VRMC_springBone setup; rig it again with kiln rig -chains")

// BakeSprings simulates the spring chains of doc's VRMC_springBone setup over an and returns it with the chains' swing keyed in, at an's key times. A rig without a setup returns an unchanged and a nil report, and ErrNoSpringSetup when it has chains. The chains' keys in an are replaced: the springs pull each chain toward its rest pose carried by the body, as an engine's springs do on an unkeyed chain. A Loop clip is simulated in the frame travelling with its hips' mean speed, so it loops in place.
func BakeSprings(doc *gltf.Document, an scene.GLBNodeAnimation, o SpringOptions) (scene.GLBNodeAnimation, *SpringReport, error) {
	rep := &SpringReport{Loop: o.Loop}
	if doc.Extensions[gltf.ExtVRMCSpringBone] == nil {
		if rig, err := anim3d.NewRigAllSkins(doc); err == nil && len(rigChains(rig)) > 0 {
			return an, nil, ErrNoSpringSetup
		}
		return an, nil, nil
	}
	sim, err := anim3d.SpringBonesFromGLTF(doc)
	if err != nil {
		return an, nil, fmt.Errorf("springs: %w", err)
	}
	sb, err := doc.SpringBone()
	if err != nil || sb == nil {
		return an, nil, fmt.Errorf("springs: %v", err)
	}
	rep.Chains, rep.Colliders = len(sb.Springs), len(sb.Colliders)
	rep.Outdated = OutdatedSetup(doc)
	rig := sim.Rig()
	if rig == nil || len(an.Times) == 0 {
		return an, nil, errors.New("springs: the model has no skeleton or the clip no keys")
	}
	rp := newRigPose(rig)
	n := rig.JointCount()
	// The joints the springs turn: every joint of a spring but its last, whose own turn nothing drives.
	var moved []int
	for _, sp := range sb.Springs {
		for k := 0; k+1 < len(sp.Joints); k++ {
			if j := sp.Joints[k].Node; j >= 0 && j < n && !slices.Contains(moved, j) {
				moved = append(moved, j)
			}
		}
	}
	frames, err := clipFrames(rp, an)
	if err != nil {
		return an, nil, err
	}
	for _, f := range frames {
		for _, j := range moved {
			f[j].Rot = rp.restLocal[j].Rot
		}
	}
	m := o.Map
	if m == nil {
		m = inferredBoneMap(doc, rig)
	}
	follow := legFollow
	if scene.HasOutfitSkirt(doc) {
		// The fitted tiers share their chains down to the hem. Lift them together to clear the leading thigh.
		follow = .75
	}
	followLegs(rp, frames, springChainsOf(sb), m, follow)
	if o.Live {
		rep.Loop = false
		return finishSprings(rp, an, frames, rep)
	}
	times := an.Times
	// travel is how far a cycle carries the hips, which a looping clip's next cycle starts from.
	var travel math3d.Vec3
	if o.Loop {
		if b, ok := m.Bones["Hips"]; ok {
			if h, ok := rig.BoneIndex(b); ok {
				first, last := rp.globals(frames[0])[h].Pos, rp.globals(frames[len(frames)-1])[h].Pos
				travel = last.Sub(first)
				travel.Y = 0
			}
		}
	}

	pose := anim3d.Pose{Joints: make([]math3d.Transform, n)}
	at := func(k int, s float32) []math3d.Transform {
		if s <= 0 || k+1 >= len(frames) {
			return frames[k]
		}
		for j := range n {
			pose.Joints[j] = frames[k][j].Lerp(frames[k+1][j], s)
		}
		return pose.Joints
	}
	step := func(local []math3d.Transform, world math3d.Mat4, dt float32) []math3d.Transform {
		if &local[0] != &pose.Joints[0] {
			copy(pose.Joints, local)
		}
		return sim.Apply(pose, world, dt).Joints
	}
	// pass plays the clip once from origin, returning each key's spring-turned local rotations of the moved joints.
	total := float64(times[len(times)-1] - times[0])
	// pass plays the clip once, returning each key's spring-turned local rotations of the moved joints. A cycle is played in the frame that travels with it, so its steady speed drags nothing behind and only its bounce, sway and turns swing the chains, as springs simulated about a character's root do; each pass then starts where the last ended.
	pass := func() [][]math3d.Quat {
		out := make([][]math3d.Quat, len(frames))
		world := func(t float64) math3d.Mat4 {
			if total <= 0 {
				return math3d.Mat4Identity()
			}
			return math3d.Translate(travel.Scale(float32(-(t - float64(times[0])) / total)))
		}
		res := step(frames[0], world(float64(times[0])), 0)
		out[0] = pick(res, moved)
		for k := 0; k+1 < len(frames); k++ {
			dt := float64(times[k+1] - times[k])
			sub := max(1, int(math.Round(dt/springStep)))
			for s := 1; s <= sub; s++ {
				f := float64(s) / float64(sub)
				res = step(at(k, float32(f)), world(float64(times[k])+f*dt), float32(dt/float64(sub)))
			}
			out[k+1] = pick(res, moved)
		}
		return out
	}
	var kept [][]math3d.Quat
	if o.Loop && total > 0 {
		var prev [][]math3d.Quat
		for i := range maxWarmupCycles {
			kept = pass()
			// Every pass before the kept one is warm-up.
			rep.Warmup = float64(i) * total
			if prev != nil && maxTurn(prev, kept) < 0.25 {
				break
			}
			prev = kept
		}
	} else {
		world := math3d.Mat4Identity()
		step(frames[0], world, 0)
		for range int(settleSeconds / springStep) {
			step(frames[0], world, springStep)
		}
		rep.Warmup = settleSeconds
		kept = pass()
	}
	if o.Loop && len(kept) > 1 {
		// Close the seam: each key turns by its share of the difference between the last key and the first, so the last equals the first.
		last := len(kept) - 1
		for i := range moved {
			d := kept[last][i].Inverse().Mul(kept[0][i]).Norm()
			if d.W < 0 {
				d = math3d.Quat{X: -d.X, Y: -d.Y, Z: -d.Z, W: -d.W}
			}
			rep.Seam = max(rep.Seam, quatAngle(d))
			for k := range kept {
				kept[k][i] = kept[k][i].Mul(math3d.QuatIdentity().Slerp(d, float32(k)/float32(last))).Norm()
			}
		}
	}
	smoothSprings(rp, frames, kept, moved, springChainsOf(sb))
	for k, f := range frames {
		for i, j := range moved {
			rep.Swing = max(rep.Swing, quatAngle(f[j].Rot.Inverse().Mul(kept[k][i])))
			f[j].Rot = kept[k][i]
		}
	}
	rep.Warmup, rep.Seam, rep.Swing = r6(rep.Warmup), r6(rep.Seam), r6(rep.Swing)
	rep.HairHits, rep.SkirtHits = chainHits(doc, rp, frames, sb)
	return finishSprings(rp, an, frames, rep)
}

// finishSprings writes frames as an's replacement, with its name and events.
func finishSprings(rp *rigPose, an scene.GLBNodeAnimation, frames [][]math3d.Transform, rep *SpringReport) (scene.GLBNodeAnimation, *SpringReport, error) {
	c := sampledClip{frames: frames}
	for _, t := range an.Times {
		c.times = append(c.times, float64(t))
	}
	out := rp.animation(an.Name, c)
	out.Events = an.Events
	// The springs move joints only; the clip's morph weights pass through.
	for _, ch := range an.Channels {
		if ch.Path == "weights" {
			out.Channels = append(out.Channels, ch)
		}
	}
	return out, rep, nil
}

// legFollow is the share of the thighs' mean forward or backward swing that the skirt chain straight in front of or behind the hips takes before its spring, as a game rig's skirt helper bones do. It is half, not all of it, because the layers of cloth resting on the body keep the body's weights: the farther the chains turn from them, the more a layered skirt's frills fan apart, which shows more than a knee pressing into the skirt's inside.
const legFollow = 0.5

// legSide is how much more of a thigh's swing the chain at the thigh's side of the skirt takes than the one at the other side: each takes (1 ± legSide)/2 of it, so a single raised knee lifts its own side more, yet neighbouring chains turn within a few degrees of each other.
const legSide = 0.5

// legStep is the most, in radians, a skirt chain's thigh-following turn may differ from either neighbour's: cloth skinned across two chains folds and its layers fan apart once the chains turn much further apart than this.
const legStep = 0.2

// skirtHelper names the helper joint kiln rig puts between Hips and a skirt chain's root.
func skirtHelper(chain string) string { return chain + "_root" }

// followLegs turns every skirt chain in frames about the hips' left-right axis by a share of the thighs' forward or backward swing relative to the hips, so a raised knee lifts the skirt in front of it instead of passing through it, and the springs swing the skirt about that. It turns the chain's helper joint, <chain>_root, which no spring simulates, so every engine plays it; on a rig without helpers it turns the chain's root. The share varies smoothly all round the skirt: a chain takes each thigh's swing more the farther it hangs to that thigh's side, by legSide, and a forward swing most in front of the hips, half as much at the sides and none behind, a backward one the other way round, and no chain turns more than legStep from its neighbours, so the layers of cloth between them do not shear; a thigh's twist and sideways swing, which push the skirt along itself, are left to the springs and colliders.
func followLegs(rp *rigPose, frames [][]math3d.Transform, chains []springChain, m *anim3d.BoneMap, followShare float64) {
	bone := func(role string) int {
		if j, ok := rp.rig.BoneIndex(m.Bones[role]); ok && m.Bones[role] != "" {
			return j
		}
		return -1
	}
	hips, legs := bone("Hips"), [2]int{bone("LeftUpperLeg"), bone("RightUpperLeg")}
	if hips < 0 || legs[0] < 0 || legs[1] < 0 {
		return
	}
	// down is each thigh's rest direction toward its knee.
	var down [2]math3d.Vec3
	for i, l := range legs {
		kids := rp.children(l)
		if len(kids) == 0 {
			return
		}
		down[i] = rp.restG[kids[0]].Pos.Sub(rp.restG[l].Pos)
	}
	type follow struct {
		joint int
		// share is the chain's share of each thigh's swing; front the cosine of its angle from the front of the hips, 1 in front and -1 behind.
		share [2]float64
		front float64
	}
	var fs []follow
	centre := rp.restG[hips].Pos
	at := map[int]int{}
	for ci, ch := range chains {
		if ch.kind != "Skirt" || len(ch.joints) < 2 || rp.parents[ch.joints[0]] < 0 {
			continue
		}
		joint := ch.joints[0]
		if h := rp.parents[joint]; rp.rig.BoneName(h) == skirtHelper(ch.name) {
			joint = h
		}
		tip := rp.restG[ch.joints[len(ch.joints)-1]].Pos
		a := math.Atan2(float64(tip.X-centre.X), float64(tip.Z-centre.Z))
		f := follow{joint: joint, front: math.Cos(a)}
		for i, l := range legs {
			side := 1.0
			if rp.restG[l].Pos.X < centre.X {
				side = -1
			}
			f.share[i] = (1 + legSide*side*math.Sin(a)) / 2
		}
		at[ci] = len(fs)
		fs = append(fs, f)
	}
	if len(fs) == 0 {
		return
	}
	// The two diagonal chains share each centre fold on a compact skirt. Restore the forward projection lost when interpolating between them.
	if len(fs) == 4 {
		diagonal := true
		for ci := range at {
			if chainNumber(chains[ci].name)%2 != 1 {
				diagonal = false
				break
			}
		}
		if diagonal {
			for i := range fs {
				fs[i].front = max(-1, min(1, math.Sqrt2*fs[i].front))
			}
		}
	}
	// nbs[i] indexes the follows of the chains beside fs[i]'s.
	nbs := make([][]int, len(fs))
	for ci, i := range at {
		for _, n := range chainNeighbours(chains, ci) {
			if j, ok := at[n]; ok {
				nbs[i] = append(nbs[i], j)
			}
		}
	}
	turns := make([]float64, len(fs))
	for _, f := range frames {
		// The turn is the helper's alone: whatever the clip keyed on it before is replaced, so baking a clip twice does not add the thighs' swing twice.
		for _, fl := range fs {
			f[fl.joint].Rot = rp.restLocal[fl.joint].Rot
		}
		g := rp.globals(f)
		hipTurn := g[hips].Rot.Mul(rp.restG[hips].Rot.Inverse())
		// pitch is each thigh's swing about the hips' left-right axis, negative forward.
		var pitch [2]float64
		for i, l := range legs {
			swing := hipTurn.Inverse().Mul(g[l].Rot.Mul(rp.restG[l].Rot.Inverse())).Norm()
			d0, d1 := down[i], swing.RotateVec3(down[i])
			pitch[i] = math.Atan2(float64(d0.Y*d1.Z-d0.Z*d1.Y), float64(d0.Y*d1.Y+d0.Z*d1.Z))
		}
		for n, fl := range fs {
			// A thigh pushes the chains on the side it swings toward and draws the rest of the skirt after them, less the farther round they hang.
			turns[n] = 0
			for i := range legs {
				push := fl.front
				if pitch[i] > 0 {
					push = -push
				}
				turns[n] += followShare * fl.share[i] * (1 + push) / 2 * pitch[i]
			}
		}
		boundTurns(turns, nbs)
		for n, fl := range fs {
			q := math3d.QuatFromAxisAngle(math3d.Vec3{X: 1}, float32(turns[n]))
			parent := g[rp.parents[fl.joint]].Rot
			world := hipTurn.Mul(q).Mul(hipTurn.Inverse()).Mul(g[fl.joint].Rot)
			f[fl.joint].Rot = parent.Inverse().Mul(world).Norm()
		}
	}
}

// boundTurns brings every turn within legStep of its neighbours', nb[i] listing turn i's, by drawing the smaller of two turns too far apart toward the larger, so a chain the thighs push far keeps its turn and draws the chains beside it after it, as cloth would.
func boundTurns(turns []float64, nb [][]int) {
	for range len(turns) {
		moved := false
		for i := range turns {
			for _, j := range nb[i] {
				d := turns[j] - turns[i]
				if math.Abs(d) <= legStep+1e-9 || math.Abs(turns[i]) >= math.Abs(turns[j]) {
					continue
				}
				turns[i] = turns[j] - math.Copysign(legStep, d)
				moved = true
			}
		}
		if !moved {
			return
		}
	}
}

// springChainsOf returns the setup's springs as chains, their kind Hair or Skirt from their names as AutoSpringSetup gives them, else none.
func springChainsOf(sb *gltf.VRMCSpringBone) []springChain {
	var out []springChain
	for _, sp := range sb.Springs {
		ch := springChain{name: sp.Name}
		if m := regexp.MustCompile(`^(Hair|Skirt)\d+$`).FindStringSubmatch(sp.Name); m != nil {
			ch.kind = m[1]
		}
		for _, j := range sp.Joints {
			ch.joints = append(ch.joints, j.Node)
		}
		out = append(out, ch)
	}
	return out
}

// neighbourShare is the share of a chain joint's swing smoothSprings takes from the chains beside it.
const neighbourShare = 0.5

// smoothSprings blends each chain joint's swing, its model-space turn away from where the body carries it, with the mean of the same joint's swing on the chains beside it, which takes neighbourShare of the blend, so a skirt's or a fringe's chains move together as one piece of cloth or hair instead of scissoring through each other. kept holds the simulated local rotations of the joints moved at each of frames' keys, and is updated in place.
func smoothSprings(rp *rigPose, frames [][]math3d.Transform, kept [][]math3d.Quat, moved []int, chains []springChain) {
	slot := map[int]int{}
	for i, j := range moved {
		slot[j] = i
	}
	type link struct{ ci, d int }
	var order []link
	for ci, ch := range chains {
		if ch.kind == "" {
			continue
		}
		for d, j := range ch.joints {
			if _, ok := slot[j]; ok {
				order = append(order, link{ci, d})
			}
		}
	}
	if len(order) == 0 {
		return
	}
	// Roots first, so each joint's parent has its new turn when the joint's local rotation is taken.
	slices.SortStableFunc(order, func(a, b link) int { return cmp.Compare(a.d, b.d) })
	sim := make([]math3d.Transform, len(rp.restLocal))
	for k, f := range frames {
		animG := rp.globals(f)
		copy(sim, f)
		for i, j := range moved {
			sim[j].Rot = kept[k][i]
		}
		simG := rp.globals(sim)
		swing := func(j int) math3d.Quat { return simG[j].Rot.Mul(animG[j].Rot.Inverse()).Norm() }
		world := map[int]math3d.Quat{}
		for _, l := range order {
			j := chains[l.ci].joints[l.d]
			own := swing(j)
			sum := qscale(own, 1-neighbourShare)
			var nb []math3d.Quat
			for _, n := range chainNeighbours(chains, l.ci) {
				if l.d < len(chains[n].joints) {
					if _, ok := slot[chains[n].joints[l.d]]; ok {
						nb = append(nb, swing(chains[n].joints[l.d]))
					}
				}
			}
			if len(nb) == 0 {
				sum = own
			}
			for _, q := range nb {
				w := neighbourShare / float32(len(nb))
				if q.Dot(own) < 0 {
					w = -w
				}
				sq := qscale(q, w)
				sum = math3d.Quat{X: sum.X + sq.X, Y: sum.Y + sq.Y, Z: sum.Z + sq.Z, W: sum.W + sq.W}
			}
			world[j] = sum.Norm().Mul(animG[j].Rot).Norm()
			parent := math3d.QuatIdentity()
			if q := rp.parents[j]; q >= 0 {
				parent = simG[q].Rot
			}
			if w, ok := world[rp.parents[j]]; ok {
				parent = w
			}
			kept[k][slot[j]] = parent.Inverse().Mul(world[j]).Norm()
		}
	}
}

func qscale(q math3d.Quat, s float32) math3d.Quat {
	return math3d.Quat{X: q.X * s, Y: q.Y * s, Z: q.Z * s, W: q.W * s}
}

// pick returns the rotations of joints js in local.
func pick(local []math3d.Transform, js []int) []math3d.Quat {
	out := make([]math3d.Quat, len(js))
	for i, j := range js {
		out[i] = local[j].Rot
	}
	return out
}

// maxTurn is the largest turn in degrees between the same rotations of two passes.
func maxTurn(a, b [][]math3d.Quat) float64 {
	var d float64
	for k := range a {
		for i := range a[k] {
			d = max(d, quatAngle(a[k][i].Inverse().Mul(b[k][i])))
		}
	}
	return d
}

// quatAngle is the turn of q in degrees, in [0, 180].
func quatAngle(q math3d.Quat) float64 {
	w := math.Min(1, math.Abs(float64(q.Norm().W)))
	return 2 * math.Acos(w) * 180 / math.Pi
}

// clipFrames returns every joint's local transform at each of an's keys: the rest transform where no channel keys it.
func clipFrames(rp *rigPose, an scene.GLBNodeAnimation) ([][]math3d.Transform, error) {
	frames := make([][]math3d.Transform, len(an.Times))
	for k := range frames {
		frames[k] = slices.Clone(rp.restLocal)
	}
	for _, ch := range an.Channels {
		if ch.Path == "weights" {
			continue
		}
		if ch.Node < 0 || ch.Node >= len(rp.restLocal) {
			return nil, fmt.Errorf("springs: channel node %d is not a joint of the rig", ch.Node)
		}
		comps := 3
		if ch.Path == "rotation" {
			comps = 4
		}
		if len(ch.Values) != comps*len(an.Times) {
			return nil, fmt.Errorf("springs: node %d %s has %d values for %d keys", ch.Node, ch.Path, len(ch.Values), len(an.Times))
		}
		for k := range frames {
			v := ch.Values[k*comps:]
			switch ch.Path {
			case "rotation":
				frames[k][ch.Node].Rot = math3d.Quat{X: v[0], Y: v[1], Z: v[2], W: v[3]}
			case "translation":
				frames[k][ch.Node].Pos = math3d.Vec3{X: v[0], Y: v[1], Z: v[2]}
			case "scale":
				frames[k][ch.Node].Scale = math3d.Vec3{X: v[0], Y: v[1], Z: v[2]}
			}
		}
	}
	return frames, nil
}

// ClipLoops reports whether an's last key poses doc's rig as its first does, but for the chains BakeSprings keys and the hips' and root joints' horizontal travel: within half a degree for every turn and a millimetre for every other move, so it plays as a cycle.
func ClipLoops(doc *gltf.Document, an scene.GLBNodeAnimation) bool {
	rig, err := anim3d.NewRigAllSkins(doc)
	if err != nil || len(an.Times) < 2 {
		return false
	}
	rp := newRigPose(rig)
	frames, err := clipFrames(rp, an)
	if err != nil {
		return false
	}
	chain := map[int]bool{}
	for _, ch := range rigChains(rig) {
		for _, j := range ch.joints {
			chain[j] = true
		}
	}
	hips := -1
	if g := inferredBoneMap(doc, rig); g.Bones["Hips"] != "" {
		hips, _ = rig.BoneIndex(g.Bones["Hips"])
	}
	first, last := frames[0], frames[len(frames)-1]
	for j := range first {
		if chain[j] {
			continue
		}
		if quatAngle(first[j].Rot.Inverse().Mul(last[j].Rot)) > 0.5 {
			return false
		}
		d := last[j].Pos.Sub(first[j].Pos)
		if rp.parents[j] < 0 || j == hips {
			d.X, d.Z = 0, 0
		}
		if d.Len() > 1e-3 {
			return false
		}
	}
	return true
}

// children returns j's child joints in joint order.
func (p *rigPose) children(j int) []int {
	var out []int
	for c, q := range p.parents {
		if q == j {
			out = append(out, c)
		}
	}
	return out
}

func smoothstep(e0, e1, x float64) float64 {
	t := math.Min(math.Max((x-e0)/(e1-e0), 0), 1)
	return t * t * (3 - 2*t)
}

// IsChainJoint reports whether name is one of the joints of the secondary chains kiln rig -chains adds.
func IsChainJoint(name string) bool { return chainJoint.MatchString(name) }

// OutdatedSetup reports whether doc's VRMC_springBone setup swings kiln rig's chains but carries an older kilnSprings version than SpringSetupVersion, or none, as the setups kiln rig wrote before the version was kept did.
func OutdatedSetup(doc *gltf.Document) bool {
	var sb struct {
		Springs []struct {
			Joints []struct {
				Node int `json:"node"`
			} `json:"joints"`
		} `json:"springs"`
		Extras springExtras `json:"extras"`
	}
	if json.Unmarshal(doc.Extensions[gltf.ExtVRMCSpringBone], &sb) != nil || sb.Extras.KilnSprings >= SpringSetupVersion {
		return false
	}
	for _, sp := range sb.Springs {
		for _, j := range sp.Joints {
			if j.Node >= 0 && j.Node < len(doc.Nodes) && chainJoint.MatchString(doc.Nodes[j.Node].Name) {
				return true
			}
		}
	}
	return false
}

// hitTolerance is how deep inside a collider a vertex may sit before chainHits counts it: the colliders are fitted inside the skin, so a millimetre in still clears the skin.
const hitTolerance = 0.001

// chainHits counts the frames that pose a vertex weighted mostly to a hair chain, or to a skirt chain, inside one of the colliders of its chain's groups.
func chainHits(doc *gltf.Document, rp *rigPose, frames [][]math3d.Transform, sb *gltf.VRMCSpringBone) (hair, skirt int) {
	rig := rp.rig
	node := func(n int) int {
		if n < 0 || n >= len(doc.Nodes) {
			return -1
		}
		j, ok := rig.BoneIndex(doc.Nodes[n].Name)
		if !ok {
			return -1
		}
		return j
	}
	// Each chain's joints and colliders, by rig joint.
	type chainCols struct {
		hair bool
		cols []gltf.VRMCCollider
	}
	byJoint := map[int]int{}
	var chains []chainCols
	for _, sp := range sb.Springs {
		cc := chainCols{}
		for _, g := range sp.ColliderGroups {
			if g >= 0 && g < len(sb.ColliderGroups) {
				for _, c := range sb.ColliderGroups[g].Colliders {
					if c >= 0 && c < len(sb.Colliders) {
						cc.cols = append(cc.cols, sb.Colliders[c])
					}
				}
			}
		}
		for _, j := range sp.Joints {
			if rj := node(j.Node); rj >= 0 {
				if m := chainJoint.FindStringSubmatch(rig.BoneName(rj)); m != nil {
					cc.hair = m[1] == "Hair"
				}
				byJoint[rj] = len(chains)
			}
		}
		chains = append(chains, cc)
	}
	type vert struct {
		pos   math3d.Vec3
		js    [4]int
		ws    [4]float32
		chain int
	}
	var verts []vert
	for si := range doc.Skins {
		skin := &doc.Skins[si]
		if len(skin.InverseBindMatrices) != len(skin.Joints) {
			continue
		}
		rigJ := make([]int, len(skin.Joints))
		bind := make([]math3d.Mat4, len(skin.Joints))
		ok := true
		for k, n := range skin.Joints {
			if rigJ[k] = node(n); rigJ[k] < 0 {
				ok = false
				break
			}
			bind[k] = rp.restG[rigJ[k]].ToMat4().Mul(skin.InverseBindMatrices[k])
		}
		if !ok {
			continue
		}
		seen := map[int]bool{}
		for ni := range doc.Nodes {
			nd := &doc.Nodes[ni]
			if nd.Skin != si || nd.Mesh < 0 || nd.Mesh >= len(doc.Meshes) || seen[nd.Mesh] {
				continue
			}
			seen[nd.Mesh] = true
			for pi := range doc.Meshes[nd.Mesh].Primitives {
				prim := &doc.Meshes[nd.Mesh].Primitives[pi]
				if len(prim.Joints0) != len(prim.Positions) || len(prim.Weights0) != len(prim.Positions) {
					continue
				}
				for v, pos := range prim.Positions {
					js, ws := prim.Joints0[v], prim.Weights0[v]
					w := [4]float32{ws.X, ws.Y, ws.Z, ws.W}
					var vt vert
					var on float32
					vt.chain = -1
					for c := range 4 {
						vt.js[c] = -1
						if w[c] <= 0 || int(js[c]) >= len(rigJ) {
							continue
						}
						vt.js[c], vt.ws[c] = rigJ[js[c]], w[c]
						vt.pos = vt.pos.Add(bind[js[c]].TransformPoint(pos).Scale(w[c]))
						if ch, ok := byJoint[vt.js[c]]; ok {
							on += w[c]
							vt.chain = ch
						}
					}
					if on >= 0.5 && vt.chain >= 0 {
						verts = append(verts, vt)
					}
				}
			}
		}
	}
	if len(verts) == 0 {
		return 0, 0
	}
	inv := make([]math3d.Mat4, len(rp.restG))
	for j, g := range rp.restG {
		inv[j] = g.Inverse().ToMat4()
	}
	skinM := make([]math3d.Mat4, len(rp.restG))
	for _, f := range frames {
		g := rp.globals(f)
		for j := range g {
			skinM[j] = g[j].ToMat4().Mul(inv[j])
		}
		var hitHair, hitSkirt bool
		for _, vt := range verts {
			cc := chains[vt.chain]
			if (cc.hair && hitHair) || (!cc.hair && hitSkirt) || len(cc.cols) == 0 {
				continue
			}
			var p math3d.Vec3
			for c := range 4 {
				if vt.js[c] >= 0 {
					p = p.Add(skinM[vt.js[c]].TransformPoint(vt.pos).Scale(vt.ws[c]))
				}
			}
			for _, col := range cc.cols {
				cj := node(col.Node)
				if cj < 0 {
					continue
				}
				a := g[cj].TransformPoint(col.Shape.Offset)
				b := a
				if col.Shape.Kind == gltf.VRMCColliderCapsule {
					b = g[cj].TransformPoint(col.Shape.Tail)
				} else if col.Shape.Kind != gltf.VRMCColliderSphere {
					continue
				}
				if float64(p.Sub(closestOnSegment(a, b, p)).Len()) < float64(col.Shape.Radius)-hitTolerance {
					if cc.hair {
						hitHair = true
					} else {
						hitSkirt = true
					}
					break
				}
			}
		}
		if hitHair {
			hair++
		}
		if hitSkirt {
			skirt++
		}
	}
	return hair, skirt
}
