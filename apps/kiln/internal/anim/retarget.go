package anim

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/nsgo-dev/game/pkg/anim3d"
	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/math3d"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

// RetargetOptions configures Retarget.
type RetargetOptions struct {
	// SourceMap and TargetMap map the humanoid roles to each rig's bone names; nil uses VRM 1.0 roles with name inference for missing joints.
	SourceMap, TargetMap *anim3d.BoneMap
	// Clips names the source animations to carry over, every named one when empty.
	Clips []string
	// FPS is the rate the clips are resampled at.
	FPS int
}

// RetargetBone is one humanoid role both rigs map.
type RetargetBone struct {
	Role   string `json:"role"`
	Source string `json:"source"`
	Target string `json:"target"`
}

// RetargetClip is one animation Retarget wrote.
type RetargetClip struct {
	Name         string  `json:"name"`
	Duration     float64 `json:"duration"`
	Frames       int     `json:"frames"`
	Events       int     `json:"events,omitempty"`
	MorphTargets int     `json:"morphTargets,omitempty"`
}

// RetargetDropped is a source bone whose motion Retarget could not carry over: Role is empty when the bone maps to no humanoid role, and otherwise names a role the target does not map.
type RetargetDropped struct {
	Bone string `json:"bone"`
	Role string `json:"role,omitempty"`
}

// RetargetReport says what Retarget mapped and wrote.
type RetargetReport struct {
	Bones []RetargetBone `json:"bones"`
	// SourceOnly and TargetOnly are the roles only one rig maps, whose motion is lost or which keep their rest pose.
	SourceOnly []string `json:"sourceOnly,omitempty"`
	TargetOnly []string `json:"targetOnly,omitempty"`
	// Dropped lists, in source rig order, the source bones a written clip moves away from their rest pose that map to no humanoid role or to one the target does not map, whose motion is therefore lost.
	Dropped []RetargetDropped `json:"dropped,omitempty"`
	// HipScale scales the hips' travel: the target's rest hip height over the source's, or 1 when either rig maps no Hips.
	HipScale float64        `json:"hipScale"`
	Clips    []RetargetClip `json:"clips"`
}

// rigBones lists rig's bone names in node order, the order GuessBoneMap prefers the first match in.
func rigBones(rig *anim3d.Rig) []string {
	var names []string
	for i := range rig.JointCount() {
		if j, ok := rig.BoneIndex(rig.BoneName(i)); ok && j == i {
			names = append(names, rig.BoneName(i))
		}
	}
	return names
}

// inferredBoneMap trusts indexed VRM 1.0 roles over naming conventions. BVH sources have no document.
func inferredBoneMap(doc *gltf.Document, rig *anim3d.Rig) *anim3d.BoneMap {
	g, _ := anim3d.GuessBoneMap(rigBones(rig))
	if doc == nil || doc.Extensions["VRMC_vrm"] == nil {
		return &g
	}
	var ext struct {
		Humanoid struct {
			HumanBones map[string]struct{ Node *int }
		}
	}
	if json.Unmarshal(doc.Extensions["VRMC_vrm"], &ext) != nil {
		return &g
	}
	for _, role := range anim3d.HumanoidBones {
		node := ext.Humanoid.HumanBones[strings.ToLower(role[:1])+role[1:]].Node
		if node == nil {
			continue
		}
		name := rig.BoneName(*node)
		if j, ok := rig.BoneIndex(name); !ok || j != *node {
			continue
		}
		// Discard any conflicting name guess, e.g. swapped left/right labels.
		for other, guessed := range g.Bones {
			if guessed == name {
				delete(g.Bones, other)
			}
		}
		g.Bones[role] = name
	}
	return &g
}

// boneMap validates explicit maps and infers missing maps from the document and joint names.
func boneMap(doc *gltf.Document, rig *anim3d.Rig, m *anim3d.BoneMap, which string) (*anim3d.BoneMap, error) {
	if m == nil {
		m = inferredBoneMap(doc, rig)
	}
	for _, role := range slices.Sorted(maps.Keys(m.Bones)) {
		if !slices.Contains(anim3d.HumanoidBones, role) {
			return nil, fmt.Errorf("%s bone map: unknown role %q (want one of %v)", which, role, anim3d.HumanoidBones)
		}
		if _, ok := rig.BoneIndex(m.Bones[role]); !ok {
			return nil, fmt.Errorf("%s bone map: role %s names bone %q, which the %s model does not have", which, role, m.Bones[role], which)
		}
	}
	return m, nil
}

// retargetSource is the rig and clips Retarget reads: a glTF document's, or a BVH file's one motion.
type retargetSource struct {
	doc   *gltf.Document
	rig   *anim3d.Rig
	clips []retargetSourceClip
}

// retargetSourceClip is one source clip, or err when it cannot be read, which fails only a retarget that wants it; play, when set, makes sampler pose it, and a nil sampler samples the clip's tracks.
type retargetSourceClip struct {
	name      string
	clip      *anim3d.Clip
	animation *gltf.Animation
	err       error
	play      func() error
	sampler   anim3d.RetargetSampler
}

// Retarget carries the source document's clips onto the target rig, matching bones by humanoid role, with anim3d.Retarget sampling each clip through an anim3d.Player so STEP and CUBICSPLINE keys keep their exact values. Both rigs are built over every skin's joints. A target bone turns as its source bone turns in model space, after a rest correction that points it the way the source bone points at rest, so rigs in different rest poses (a T-pose and an A-pose) still match; when both rigs map Hips, the target's hips also travel as the source's do, scaled by the ratio of their rest hip heights. Bones only one rig maps are left out, and target bones without a role keep their rest pose. Both rigs are taken to stand on Y = 0 facing the same way. The result is one sampled LINEAR animation per clip, its channels naming the target's node indices.
func Retarget(src, dst *gltf.Document, o RetargetOptions) ([]scene.GLBNodeAnimation, RetargetReport, error) {
	sr, err := anim3d.NewRigAllSkins(src)
	if err != nil {
		return nil, RetargetReport{}, fmt.Errorf("retarget: source: %w", err)
	}
	player, err := anim3d.NewPlayer(src)
	if err != nil {
		return nil, RetargetReport{}, fmt.Errorf("retarget: source: %w", err)
	}
	player.SetLoop(false)
	sample := anim3d.RetargetSamplerFunc(func(t time.Duration, local []math3d.Transform) {
		player.Seek(t)
		for i := range local {
			local[i] = player.LocalTransform(i)
		}
	})
	s := retargetSource{rig: sr, doc: src}
	found := map[string]bool{}
	for ai, a := range src.Animations {
		if a.Name == "" || found[a.Name] {
			continue
		}
		found[a.Name] = true
		clip, err := anim3d.ClipFromGLTF(src, ai)
		s.clips = append(s.clips, retargetSourceClip{name: a.Name, animation: &src.Animations[ai], clip: clip, err: err, play: func() error { return player.Play(ai) }, sampler: sample})
	}
	return retarget(s, dst, o)
}

// RetargetBVH carries a BVH file's motion onto the target rig as Retarget does, as one clip named name. The BVH skeleton rests in its unturned pose (usually a T-pose) with its lowest joint on Y = 0, and its root's travel and hip height are in the file's units, which the hip height ratio converts.
func RetargetBVH(b *BVH, name string, dst *gltf.Document, o RetargetOptions) ([]scene.GLBNodeAnimation, RetargetReport, error) {
	sr, err := b.Rig()
	if err != nil {
		return nil, RetargetReport{}, fmt.Errorf("retarget: source: %w", err)
	}
	o.Clips = nil
	return retarget(retargetSource{rig: sr, clips: []retargetSourceClip{{name: name, clip: b.Clip(name, sr)}}}, dst, o)
}

func retarget(src retargetSource, dst *gltf.Document, o RetargetOptions) ([]scene.GLBNodeAnimation, RetargetReport, error) {
	var rep RetargetReport
	if o.FPS <= 0 {
		return nil, rep, errors.New("retarget: fps must be positive")
	}
	sr := src.rig
	tr, err := anim3d.NewRigAllSkins(dst)
	if err != nil {
		return nil, rep, fmt.Errorf("retarget: target: %w", err)
	}
	sMap, err := boneMap(src.doc, sr, o.SourceMap, "source")
	if err != nil {
		return nil, rep, err
	}
	tMap, err := boneMap(dst, tr, o.TargetMap, "target")
	if err != nil {
		return nil, rep, err
	}
	for _, role := range anim3d.HumanoidBones {
		s, a := sMap.Bones[role]
		t, b := tMap.Bones[role]
		switch {
		case a && b:
			rep.Bones = append(rep.Bones, RetargetBone{Role: role, Source: s, Target: t})
		case a:
			rep.SourceOnly = append(rep.SourceOnly, role)
		case b:
			rep.TargetOnly = append(rep.TargetOnly, role)
		}
	}
	if len(rep.Bones) == 0 {
		return nil, rep, errors.New("retarget: no humanoid role maps to a bone on both models; pass -map and -from-map bone maps")
	}
	driven := map[string]string{}
	for _, b := range rep.Bones {
		if prev, dup := driven[b.Target]; dup {
			return nil, rep, fmt.Errorf("retarget: target bone %q maps to both %s and %s", b.Target, prev, b.Role)
		}
		driven[b.Target] = b.Role
	}
	hips := -1
	if h, ok := tMap.Bones["Hips"]; ok {
		hips, _ = tr.BoneIndex(h)
	}

	wantClip := map[string]bool{}
	for _, c := range o.Clips {
		wantClip[c] = true
	}
	var anims []scene.GLBNodeAnimation
	found := map[string]bool{}
	moved := make([]bool, sr.JointCount())
	for _, sc := range src.clips {
		if len(wantClip) > 0 && !wantClip[sc.name] {
			continue
		}
		found[sc.name] = true
		if sc.err != nil {
			return nil, rep, fmt.Errorf("retarget: clip %q: %w", sc.name, sc.err)
		}
		if sc.play != nil {
			if err := sc.play(); err != nil {
				return nil, rep, fmt.Errorf("retarget: clip %q: %w", sc.name, err)
			}
		}
		markMoved(sc.clip, sr, moved)
		out, urep, err := anim3d.RetargetWithReport(sc.clip, sr, tr, sMap, tMap, anim3d.RetargetOptions{FrameRate: float32(o.FPS), Sampler: sc.sampler})
		if err != nil {
			return nil, rep, fmt.Errorf("retarget: clip %q: %w", sc.name, err)
		}
		rep.HipScale = float64(urep.RootScale)
		root := -1
		if urep.RootMotion {
			root = hips
		}
		an := glbAnimation(out, root)
		an.Name = sc.name
		var morphs int
		if sc.animation != nil {
			morphs, err = retargetMorphs(&an, src.doc, dst, sc.animation)
			if err != nil {
				return nil, rep, fmt.Errorf("retarget: clip %q: %w", sc.name, err)
			}
		}
		anims = append(anims, an)
		rep.Clips = append(rep.Clips, RetargetClip{Name: sc.name, Duration: sc.clip.Duration.Seconds(), Frames: len(an.Times), Events: len(an.Events), MorphTargets: morphs})
	}
	var missing []string
	for c := range wantClip {
		if !found[c] {
			missing = append(missing, c)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		var have []string
		for _, c := range src.clips {
			have = append(have, c.name)
		}
		return nil, rep, fmt.Errorf("retarget: the source has no clip %v (it has %v)", missing, have)
	}
	if len(anims) == 0 {
		return nil, rep, errors.New("retarget: the source has no named animation")
	}
	rep.Dropped = droppedBones(sr, sMap, rep.Bones, moved)
	return anims, rep, nil
}

// markMoved sets moved[j] for every source joint a key of clip turns, moves or scales away from its rest transform. A track that only holds the rest pose, as exporters write for every bone, loses nothing when it is not carried over.
func markMoved(clip *anim3d.Clip, rig *anim3d.Rig, moved []bool) {
	const eps = 1e-4
	for _, tr := range clip.Tracks {
		j := tr.JointIndex
		if j < 0 || j >= len(moved) || moved[j] {
			continue
		}
		rest := rig.RestTransform(j)
		for _, k := range tr.Rotations {
			moved[j] = moved[j] || !k.Value.ApproxEqual(rest.Rot, eps)
		}
		for _, k := range tr.Translations {
			moved[j] = moved[j] || !k.Value.ApproxEqual(rest.Pos, eps)
		}
		for _, k := range tr.Scales {
			moved[j] = moved[j] || !k.Value.ApproxEqual(rest.Scale, eps)
		}
	}
}

// droppedBones lists the moved source bones whose role is not among the transferred ones, in source rig order.
func droppedBones(rig *anim3d.Rig, m *anim3d.BoneMap, carried []RetargetBone, moved []bool) []RetargetDropped {
	roleOf := make(map[string]string, len(m.Bones))
	for role, bone := range m.Bones {
		roleOf[bone] = role
	}
	var out []RetargetDropped
	for _, name := range rigBones(rig) {
		j, _ := rig.BoneIndex(name)
		if !moved[j] {
			continue
		}
		role := roleOf[name]
		if role != "" && slices.ContainsFunc(carried, func(b RetargetBone) bool { return b.Role == role }) {
			continue
		}
		out = append(out, RetargetDropped{Bone: name, Role: role})
	}
	return out
}

// glbAnimation writes a clip anim3d.Retarget returned as a LINEAR glTF animation: a rotation channel per track, and a translation channel for joint hips, the only one whose translation moves (the others hold the single rest key anim3d.Retarget gives every track, as do all scales). Every rotation track is keyed at the same times; a key within float32 rounding of the one before is dropped, since glTF needs strictly increasing times.
func glbAnimation(clip *anim3d.Clip, hips int) scene.GLBNodeAnimation {
	var an scene.GLBNodeAnimation
	for _, event := range clip.Events {
		an.Events = append(an.Events, scene.GLBClipEvent{Time: event.Time, Name: event.Name, Payload: event.Payload, Data: event.Data})
	}
	if len(clip.Tracks) == 0 {
		return an
	}
	var keep []int
	for k, key := range clip.Tracks[0].Rotations {
		t := float32(key.Time.Seconds())
		if n := len(an.Times); n > 0 && t <= an.Times[n-1] {
			continue
		}
		an.Times = append(an.Times, t)
		keep = append(keep, k)
	}
	var pos *scene.GLBNodeChannel
	for _, tr := range clip.Tracks {
		ch := scene.GLBNodeChannel{Node: tr.JointIndex, Path: "rotation"}
		for _, k := range keep {
			q := tr.Rotations[k].Value
			ch.Values = append(ch.Values, q.X, q.Y, q.Z, q.W)
		}
		an.Channels = append(an.Channels, ch)
		if tr.JointIndex == hips {
			pos = &scene.GLBNodeChannel{Node: hips, Path: "translation"}
			for _, k := range keep {
				p := tr.Translations[k].Value
				pos.Values = append(pos.Values, p.X, p.Y, p.Z)
			}
		}
	}
	if pos != nil {
		an.Channels = append(an.Channels, *pos)
	}
	return an
}

// retargetMorphs pairs shapes by exact name. A matching node name can resolve a shape animated on several source meshes.
func retargetMorphs(out *scene.GLBNodeAnimation, src, dst *gltf.Document, clip *gltf.Animation) (int, error) {
	type column struct{ node, index int }
	sources := map[string][]column{}
	for _, ch := range clip.Channels {
		if ch.Path != gltf.PathWeights {
			continue
		}
		if ch.TargetNode < 0 || ch.TargetNode >= len(src.Nodes) {
			return 0, errors.New("invalid morph node")
		}
		mesh := src.Nodes[ch.TargetNode].Mesh
		if mesh < 0 || mesh >= len(src.Meshes) {
			continue
		}
		for i, name := range src.Meshes[mesh].MorphTargetNames() {
			if name != "" {
				sources[name] = append(sources[name], column{ch.TargetNode, i})
			}
		}
	}
	if len(sources) == 0 || len(out.Times) == 0 {
		return 0, nil
	}
	type binding struct {
		from column
		to   int
	}
	count := 0
	for node, n := range dst.Nodes {
		if n.Mesh < 0 || n.Mesh >= len(dst.Meshes) {
			continue
		}
		names := dst.Meshes[n.Mesh].MorphTargetNames()
		occurrences := map[string]int{}
		for _, name := range names {
			occurrences[name]++
		}
		var bindings []binding
		for i, name := range names {
			if occurrences[name] != 1 {
				continue
			}
			candidates := sources[name]
			var from column
			matches := 0
			for _, candidate := range candidates {
				if len(candidates) == 1 || n.Name != "" && src.Nodes[candidate.node].Name == n.Name {
					from = candidate
					matches++
				}
			}
			if matches == 1 {
				bindings = append(bindings, binding{from, i})
			}
		}
		if len(bindings) == 0 {
			continue
		}
		rest := gltf.ResolveWeights(dst, node)
		if len(rest) > math.MaxUint32/4/len(out.Times) {
			return 0, errors.New("morph track exceeds the GLB buffer limit")
		}
		ch := scene.GLBNodeChannel{Node: node, Path: "weights", Values: make([]float32, 0, len(rest)*len(out.Times))}
		samples := map[int][]float32{}
		for _, b := range bindings {
			samples[b.from.node] = nil
		}
		nodes := slices.Sorted(maps.Keys(samples))
		for _, t := range out.Times {
			for _, j := range nodes {
				weights, ok := gltf.SampleMorphWeights(*clip, j, t, samples[j])
				if !ok || len(weights) != len(src.Meshes[src.Nodes[j].Mesh].Primitives[0].Targets) {
					return 0, fmt.Errorf("invalid morph weights on node %d", j)
				}
				samples[j] = weights
			}
			start := len(ch.Values)
			ch.Values = append(ch.Values, rest...)
			for _, b := range bindings {
				ch.Values[start+b.to] = samples[b.from.node][b.from.index]
			}
		}
		out.Channels = append(out.Channels, ch)
		count += len(bindings)
	}
	return count, nil
}
