package scene

import (
	"errors"
	"fmt"
	"image"
	"math"
	"slices"
	"strings"

	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/scene3d"
	"github.com/nsgo-dev/game/pkg/scenemodel"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/hairgen"
)

// hairPartsName names the drawable AddHairParts adds, and prefixes its materials.
const hairPartsName = "HairParts"

// maxSkinJoints is how many joints NSGo Game skins a mesh with.
const maxSkinJoints = 128

// HairPartsReport is what AddHairParts built.
type HairPartsReport struct {
	hairgen.Report
	// Removed is how many of the model's hair triangles the clumps replaced.
	Removed int `json:"removed"`
	// Colliders are the colliders fitted for the hair's springs, and FaceLocks the chains beside the face, for the spring setup.
	Colliders []hairgen.Collider `json:"-"`
	FaceLocks []string           `json:"-"`
	// Overlays draw the views' hair over the hair built, for review.
	Overlays [2]*image.RGBA `json:"-"`
}

// isHairPartsName reports whether name is one AddHairParts gives its node.
func isHairPartsName(name string) bool { return name == hairPartsName }

// HairPartsKinds are the clump kinds AddHairParts builds, by the names parts.hair lists them.
var HairPartsKinds = map[string]hairgen.Kind{"ahoge": hairgen.KindAhoge, "fringe": hairgen.KindFringe, "side": hairgen.KindSide, "back": hairgen.KindBack}

// AddHairParts replaces the model's hair with the parts design's: anime clumps swept over the face parts' head template from the concept's front and back views, one per tip of the views' hair, over a darker cap, with a spring chain Hair<n>_0 to _2 under the Head joint down each, within the 128 joints NSGo Game skins with, and the hairpin the front view wears. It needs AddFaceParts to have run on b, with face its report; kinds are the clump kinds to build, all when nil. It returns the looks of the materials it adds, by material ID, and the colliders the springs should keep the chains off.
func AddHairParts(b *scenemodel.Built, front, back image.Image, face *FacePartsReport, kinds []string) (*HairPartsReport, map[uint32]ToonLook, error) {
	return addHairParts(b, front, back, face, kinds, false)
}

// AddHairFromMesh replaces the model's hair with clean anime clumps rebuilt from it, as hairgen.FromMesh does, so the hair keeps the generated model's design: the clumps follow its locks, with the cap, chains, colliders and hairpin AddHairParts gives. Only the model's hair part goes. It needs AddFaceParts to have run on b, with face its report.
func AddHairFromMesh(b *scenemodel.Built, front, back image.Image, face *FacePartsReport, kinds []string) (*HairPartsReport, map[uint32]ToonLook, error) {
	return addHairParts(b, front, back, face, kinds, true)
}

func addHairParts(b *scenemodel.Built, front, back image.Image, face *FacePartsReport, kinds []string, fromMesh bool) (*HairPartsReport, map[uint32]ToonLook, error) {
	if face == nil {
		return nil, nil, errors.New("hair parts: the face parts must be built first")
	}
	var ks []hairgen.Kind
	for _, k := range kinds {
		kk, ok := HairPartsKinds[k]
		if !ok {
			return nil, nil, fmt.Errorf("hair parts: unknown clump kind %q", k)
		}
		ks = append(ks, kk)
	}
	m := restFaceMesh(b)
	// The model's hair: the part its toon split named hair.
	type at struct {
		d  *scenemodel.Drawable
		pi int
	}
	var hairAt *at
	// The model's looks are read off its glTF materials by primitive; once the hair's part goes its parts no longer line up with them, so they are carried by material instead.
	kept := map[uint32]ToonLook{}
	forEachModelPartLook(b, nil, func(d *scenemodel.Drawable, pi int, l ToonLook, name string) {
		if p := &d.Parts[pi]; drawsLook(p.Material, l) {
			kept[p.MaterialID] = l
			if p.Material.Name == "" {
				p.Material.Name = name
			}
		}
		if hairAt == nil && (l.Part == toonPartNames[toonHair] || name == toonPartNames[toonHair]) {
			hairAt = &at{d, pi}
		}
	})
	hairIdx := -1
	var scalp, body []hairgen.Tri
	for k, dp := range m.parts {
		p := &dp.d.Parts[dp.pi]
		name := p.Material.Name
		if hairAt != nil && dp.d == hairAt.d && dp.pi == hairAt.pi {
			hairIdx = k
			continue
		}
		tris := worldTris(p, m.world[k])
		switch {
		case name == facePartsSkin || name == facePartsSkinFront:
			scalp = append(scalp, tris...)
		case strings.HasPrefix(name, facePartsName), strings.HasPrefix(name, hairPartsName):
		default:
			body = append(body, tris...)
		}
	}
	if len(scalp) == 0 {
		return nil, nil, errors.New("hair parts: the model has no face parts' head template to lay the hair on")
	}
	sk, head, err := headSkin(b)
	if err != nil {
		return nil, nil, err
	}
	joints := map[string]hairgen.V3{}
	for _, name := range []string{"Head", "Neck", "Chest", "UpperChest", "LeftUpperArm", "RightUpperArm"} {
		if p, ok := skinJointWorld(b, name); ok {
			joints[name] = hairgen.V3{float64(p.X), float64(p.Y), float64(p.Z)}
		}
	}
	free := maxSkinJoints - len(sk.Joints)
	for _, j := range sk.Joints {
		if j != nil && strings.HasPrefix(j.Name, "Hair") {
			return nil, nil, fmt.Errorf("hair parts: the rig already has hair chains (%s); rig it without them, as kiln rig -chains skirt does", j.Name)
		}
	}
	spec := hairgen.Spec{
		Front: front, Back: back, Frame: hairgen.Frame{A: face.Frame}, Chin: face.Chin, Eyes: (face.EyeRight[1] + face.EyeLeft[1]) / 2, Hairline: face.Hairline,
		Scalp: scalp, Body: body, Kinds: ks, MaxChains: max(free/3, 0), Joints: joints,
	}
	build := hairgen.Build
	if fromMesh {
		if hairIdx < 0 {
			return nil, nil, errors.New("hair parts: the model has no hair part to rebuild")
		}
		dp := m.parts[hairIdx]
		p := &dp.d.Parts[dp.pi]
		spec.Mesh = &hairgen.MeshHair{Tris: worldTris(p, m.world[hairIdx]), Colors: partCornerColors(p)}
		build = hairgen.FromMesh
	}
	hair, err := build(spec)
	if err != nil {
		return nil, nil, fmt.Errorf("hair parts: %w", err)
	}
	rep := &HairPartsReport{Colliders: hair.Colliders, FaceLocks: []string{}}
	for ci, ch := range hair.Chains {
		if ch.Kind == hairgen.KindFringe || ch.Kind == hairgen.KindSide {
			rep.FaceLocks = append(rep.FaceLocks, fmt.Sprintf("Hair%d", ci+1))
		}
	}
	// The model's own hair left in its other parts, its ears and what pokes through behind the neck go: the clumps hold that place now.
	// A part left with no triangles goes with the model's hair.
	var emptied []int
	// Over a template body of its own the model's neck is the body's, so what the model leaves pressed to the neck goes too.
	ownBody := false
	for _, dp := range m.parts {
		ownBody = ownBody || dp.d.Node != nil && dp.d.Node.Name == bodyName
	}
	for k, dp := range m.parts {
		p := &dp.d.Parts[dp.pi]
		if k == hairIdx || strings.HasPrefix(p.Material.Name, facePartsName) || dp.d.Node != nil && isFacePartsName(dp.d.Node.Name) {
			continue
		}
		neck := ownBody && dp.d.Node != nil && dp.d.Node.Name != bodyName
		rep.Removed += removeTris(p, func(a, b, c int) bool {
			w := m.world[k]
			q := hairgen.V3{(w[a][0] + w[b][0] + w[c][0]) / 3, (w[a][1] + w[b][1] + w[c][1]) / 3, (w[a][2] + w[b][2] + w[c][2]) / 3}
			return hair.Hides(q) || neck && hair.HidesOnNeck(q)
		})
		if len(p.Mesh.Indices) == 0 {
			emptied = append(emptied, k)
		}
	}
	// The hair is scored against the views as the model now stands, its own hair gone.
	spec.Body = spec.Body[:0]
	for k, dp := range m.parts {
		p := &dp.d.Parts[dp.pi]
		// Against the model's own hair the face's eyes and brows hide what lies behind them too.
		if k == hairIdx || !fromMesh && strings.HasPrefix(p.Material.Name, facePartsName) {
			continue
		}
		spec.Body = append(spec.Body, worldTris(p, m.world[k])...)
	}
	hair.Score(spec)
	removed := rep.Removed
	rep.Report = hair.Report
	rep.Removed = removed
	rep.Overlays[0], rep.Overlays[1] = hair.Overlays(spec)
	if hairIdx >= 0 {
		dp := m.parts[hairIdx]
		rep.Removed += len(dp.d.Parts[dp.pi].Mesh.Indices) / 3
		emptied = append(emptied, hairIdx)
	}
	dropParts(b, m.parts, emptied)
	looks, err := addHairDrawable(b, sk, head, hair)
	if err != nil {
		return nil, nil, err
	}
	for id, l := range kept {
		if _, ok := looks[id]; !ok {
			looks[id] = l
		}
	}
	return rep, looks, nil
}

// worldTris are p's triangles at the world positions world.
func worldTris(p *scenemodel.Part, world [][3]float64) []hairgen.Tri {
	idx := p.Mesh.Indices
	out := make([]hairgen.Tri, 0, len(idx)/3)
	for t := 0; t+2 < len(idx); t += 3 {
		out = append(out, hairgen.Tri{world[idx[t]], world[idx[t+1]], world[idx[t+2]]})
	}
	return out
}

// partCornerColors are the sRGB base colours at the corners of p's triangles, its texture's nearest texel times its factor.
func partCornerColors(p *scenemodel.Part) [][3]hairgen.RGB {
	idx := p.Mesh.Indices
	bc := p.Material.BaseColor
	factor := hairgen.RGB{linearToSRGB(float64(bc.X)), linearToSRGB(float64(bc.Y)), linearToSRGB(float64(bc.Z))}
	var img image.Image
	if t := p.Material.BaseColorTexture; t != nil && t.Image != nil && len(p.Mesh.UVs) == len(p.Mesh.Positions) {
		img = t.Image
	}
	color := func(v uint32) hairgen.RGB {
		if img == nil {
			return factor
		}
		bd := img.Bounds()
		uv := p.Mesh.UVs[v]
		u, w := float64(uv.X)-math.Floor(float64(uv.X)), float64(uv.Y)-math.Floor(float64(uv.Y))
		x, y := min(int(u*float64(bd.Dx())), bd.Dx()-1), min(int(w*float64(bd.Dy())), bd.Dy()-1)
		cr, cg, cb, _ := img.At(bd.Min.X+x, bd.Min.Y+y).RGBA()
		return hairgen.RGB{factor[0] * float64(cr) / 0xffff, factor[1] * float64(cg) / 0xffff, factor[2] * float64(cb) / 0xffff}
	}
	out := make([][3]hairgen.RGB, 0, len(idx)/3)
	for t := 0; t+2 < len(idx); t += 3 {
		out = append(out, [3]hairgen.RGB{color(idx[t]), color(idx[t+1]), color(idx[t+2])})
	}
	return out
}

// headSkin is the skin with the Head joint, and the joint's index in it.
func headSkin(b *scenemodel.Built) (*scenemodel.Skin, int, error) {
	for _, dr := range b.Drawables {
		if dr == nil || dr.Node == nil || !nodeChainVisible(dr.Node) || dr.Skin == nil {
			continue
		}
		for ji, j := range dr.Skin.Joints {
			if j != nil && j.Name == "Head" {
				return dr.Skin, ji, nil
			}
		}
	}
	return nil, 0, errors.New("hair parts: the model has no Head joint; rig it first")
}

// addHairDrawable adds the hair's joints under the head and its meshes as one drawable on the head's skin: the clumps, the cap under them and the pin.
func addHairDrawable(b *scenemodel.Built, sk *scenemodel.Skin, head int, hair *hairgen.Hair) (map[uint32]ToonLook, error) {
	bones, toBind, err := addHairJoints(sk, head, hair)
	if err != nil {
		return nil, err
	}
	inv, ok := toBind.Inverse()
	if !ok {
		return nil, errors.New("hair parts: the head's rest transform is singular")
	}
	return addHairMeshes(b, sk, bones, inv, hair)
}

// addHairJoints adds the hair's chains to sk under its Head joint, at index head: it returns the skin's joint for each of the hair's bones, 0 the head and then the chains' joints in order, and the transform from the bind space the skin's meshes are in to the world at rest.
func addHairJoints(sk *scenemodel.Skin, head int, hair *hairgen.Hair) ([]int, math3d.Mat4, error) {
	headNode := sk.Joints[head]
	toBind := headNode.WorldMatrix()
	if head < len(sk.InverseBind) {
		toBind = toBind.Mul(sk.InverseBind[head])
	}
	for len(sk.InverseBind) < len(sk.Joints) {
		sk.InverseBind = append(sk.InverseBind, math3d.Mat4Identity())
	}
	// bones maps the hair's bones, 0 the head and then the chains' joints in order, to the skin's joints.
	bones := []int{head}
	for ci, ch := range hair.Chains {
		parent := headNode
		for k, at := range ch.Joints {
			pinv, ok := parent.WorldMatrix().Inverse()
			if !ok {
				return nil, toBind, errors.New("hair parts: a joint's transform is singular")
			}
			n := scene3d.NewNode(fmt.Sprintf("Hair%d_%d", ci+1, k))
			n.SetPosition(pinv.TransformPoint(v32(at)))
			if err := parent.AddChild(n); err != nil {
				return nil, toBind, err
			}
			jw, ok := n.WorldMatrix().Inverse()
			if !ok {
				return nil, toBind, errors.New("hair parts: a joint's transform is singular")
			}
			sk.Joints = append(sk.Joints, n)
			sk.InverseBind = append(sk.InverseBind, jw.Mul(toBind))
			bones = append(bones, len(sk.Joints)-1)
			parent = n
		}
	}
	if len(sk.Joints) > maxSkinJoints {
		return nil, toBind, fmt.Errorf("hair parts: the rig would have %d joints, more than the %d NSGo Game skins with", len(sk.Joints), maxSkinJoints)
	}
	return bones, toBind, nil
}

// addHairMeshes adds the hair's meshes as one drawable on sk, bones mapping the hair's bones to its joints and inv taking world points at rest to its bind space: the clumps, the cap under them and the pin.
func addHairMeshes(b *scenemodel.Built, sk *scenemodel.Skin, bones []int, inv math3d.Mat4, hair *hairgen.Hair) (map[uint32]ToonLook, error) {
	var body *scenemodel.Drawable
	for _, dr := range b.Drawables {
		if dr != nil && dr.Skin == sk {
			body = dr
			break
		}
	}
	parent := body.Node.Parent()
	if parent == nil {
		parent = body.Node
	}
	node := scene3d.NewNode(hairPartsName)
	if err := parent.AddChild(node); err != nil {
		return nil, err
	}
	var meshID, matID uint32
	for _, dr := range b.Drawables {
		if dr == nil {
			continue
		}
		for _, p := range dr.Parts {
			meshID, matID = max(meshID, p.MeshID), max(matID, p.MaterialID)
			for _, l := range p.LODs {
				meshID = max(meshID, l.MeshID)
			}
		}
	}
	tex := &scenemodel.Texture{Name: hairPartsName + "_color", Image: hair.Texture, Sampler: render3d.SamplerLinearClamp()}
	hairLook := toonPresets[toonHair]
	hairLook.Part = toonPartNames[toonHair]
	o := *hairLook.Outline
	o.Color = outlineColor([3]float32{float32(hair.Base[0]), float32(hair.Base[1]), float32(hair.Base[2])})
	hairLook.Outline = &o
	pinLook := toonPresets[toonCloth]
	pinLook.Part = "accessory"
	po := *pinLook.Outline
	po.Width = 1
	po.Color = outlineColor([3]float32{float32(hair.Gem[0]), float32(hair.Gem[1]), float32(hair.Gem[2])})
	pinLook.Outline = &po
	pinLook.OutlineMask = nil
	type piece struct {
		name   string
		meshes []*hairgen.Mesh
		tris   [2]int // a range of the single mesh's triangles, when set
		look   ToonLook
		tex    *scenemodel.Texture
		color  hairgen.RGB
		mask   bool
	}
	var clumps []*hairgen.Mesh
	for i := range hair.Clumps {
		clumps = append(clumps, &hair.Clumps[i].Mesh)
	}
	pieces := []piece{
		{name: hairPartsName, meshes: clumps, look: hairLook, tex: tex, color: hairgen.RGB{1, 1, 1}, mask: true},
		{name: hairPartsName + "Cap", meshes: []*hairgen.Mesh{&hair.Cap}, look: hairLook, tex: tex, color: hairgen.RGB{1, 1, 1}, mask: true},
	}
	if len(hair.Pin.Pos) > 0 {
		pieces = append(pieces,
			piece{name: hairPartsName + "Gem", meshes: []*hairgen.Mesh{&hair.Pin}, tris: [2]int{0, hair.GemTris}, look: pinLook, color: hair.Gem},
			piece{name: hairPartsName + "Pearl", meshes: []*hairgen.Mesh{&hair.Pin}, tris: [2]int{hair.GemTris, len(hair.Pin.Tris)}, look: pinLook, color: hair.Pearl})
	}
	dd := &scenemodel.Drawable{Node: node, Object: body.Object, Skin: sk}
	looks := map[uint32]ToonLook{}
	for _, pc := range pieces {
		var mesh render3d.Mesh
		ps := &scenemodel.PartSkin{}
		var colors []math3d.Vec4
		for _, hm := range pc.meshes {
			tris := hm.Tris
			if pc.tris != [2]int{} {
				tris = tris[pc.tris[0]:pc.tris[1]]
			}
			at := make([]int, len(hm.Pos))
			for i := range at {
				at[i] = -1
			}
			for _, t := range tris {
				for _, v := range t {
					if at[v] >= 0 {
						continue
					}
					at[v] = len(mesh.Positions)
					mesh.Positions = append(mesh.Positions, inv.TransformPoint(v32(hm.Pos[v])))
					n, _ := normalToWorld(inv, v32(hm.Nrm[v]))
					mesh.Normals = append(mesh.Normals, n)
					mesh.UVs = append(mesh.UVs, math3d.Vec2{X: float32(hm.UV[v][0]), Y: float32(hm.UV[v][1])})
					bn, bw := hm.Bones[v], hm.Weights[v]
					ps.Joints = append(ps.Joints, [4]uint16{uint16(bones[bn[0]]), uint16(bones[bn[1]])})
					ps.Weights = append(ps.Weights, math3d.Vec4{X: float32(bw[0]), Y: float32(bw[1])})
					if pc.mask {
						// The outline thins toward the clumps' ends.
						tip := smoothstep(0.35, 0.9, hm.UV[v][1])
						if len(hm.Tip) == len(hm.Pos) {
							tip = smoothstep(0.6, 1, hm.Tip[v])
						}
						colors = append(colors, math3d.Vec4{X: 1, Y: 1, Z: 1, W: float32(1 - (1-toonHairTipOutline)*tip)})
					}
				}
				mesh.Indices = append(mesh.Indices, uint32(at[t[0]]), uint32(at[t[1]]), uint32(at[t[2]]))
			}
		}
		if len(mesh.Indices) == 0 {
			continue
		}
		meshID++
		matID++
		lin := func(c float64) float32 { return float32(srgbToLinear(c)) }
		mat := scenemodel.Material{Name: pc.name, BaseColor: math3d.Vec4{X: lin(pc.color[0]), Y: lin(pc.color[1]), Z: lin(pc.color[2]), W: 1}, BaseColorTexture: pc.tex, Roughness: 1, AlphaMode: render3d.AlphaOpaque, DoubleSided: true}
		pc.look.apply(&mat)
		part := scenemodel.Part{Mesh: mesh, MeshID: meshID, MaterialID: matID, Skin: ps, Material: mat}
		if pc.mask {
			part.VertexColors = colors
		}
		dd.Parts = append(dd.Parts, part)
		looks[matID] = pc.look
	}
	b.Drawables = append(b.Drawables, dd)
	b.Meshes += len(dd.Parts)
	b.Materials += len(dd.Parts)
	return looks, nil
}

// removeTris drops p's triangles drop reports, and its LOD levels', returning how many went from its finest level.
func removeTris(p *scenemodel.Part, drop func(a, b, c int) bool) int {
	idx := p.Mesh.Indices
	out := idx[:0:0]
	n := 0
	for t := 0; t+2 < len(idx); t += 3 {
		if drop(int(idx[t]), int(idx[t+1]), int(idx[t+2])) {
			n++
			continue
		}
		out = append(out, idx[t], idx[t+1], idx[t+2])
	}
	if n > 0 {
		p.Mesh.Indices = out
		p.LODs = nil
	}
	return n
}

// dropParts removes parts[k] for each k in ks from b, a part left with no triangles being an invalid mesh to render and write.
func dropParts(b *scenemodel.Built, parts []drawablePart, ks []int) {
	ks = slices.Clone(ks)
	// Later parts of a drawable go first, so the earlier ones keep their places.
	slices.SortFunc(ks, func(a, c int) int { return parts[c].pi - parts[a].pi })
	for _, k := range ks {
		dp := parts[k]
		dp.d.Parts = slices.Delete(dp.d.Parts, dp.pi, dp.pi+1)
		b.Meshes--
		b.Materials--
	}
}

// RigHairFromMesh rigs the model's own hair, its texture and surface untouched, with the chains and colliders hairgen.FromMesh fits to it: the head template is fitted and registered to the front view as AddFaceParts does, but only measured, the clumps are traced along the hair's locks, and their chains join the skin under the Head joint while the model's hair, every part kiln mesh -toon calls hair, takes the weights of the clump nearest each vertex. Nothing is added or removed: the model keeps its painted face and hair. The report carries the colliders and face locks for the spring setup.
func RigHairFromMesh(b *scenemodel.Built, front, back image.Image) (*HairPartsReport, error) {
	f, err := fitFaceKit(b, front, false)
	if err != nil {
		return nil, fmt.Errorf("hair chains: %w", err)
	}
	m := f.m
	// The model's parts by toon kind, read off their looks.
	kinds := map[drawablePart]string{}
	forEachModelPartLook(b, nil, func(d *scenemodel.Drawable, pi int, l ToonLook, name string) {
		k := toonPartKind(l.Part)
		if k == "" {
			k = toonPartKind(name)
		}
		kinds[drawablePart{d, pi}] = k
	})
	var hairTris, body []hairgen.Tri
	var colors [][3]hairgen.RGB
	var hairParts []int
	for k, dp := range m.parts {
		p := &dp.d.Parts[dp.pi]
		switch kinds[dp] {
		case toonPartNames[toonHair]:
			hairParts = append(hairParts, k)
			hairTris = append(hairTris, worldTris(p, m.world[k])...)
			colors = append(colors, partCornerColors(p)...)
		case toonPartNames[toonFace]:
			// The template's head stands in for the face, as it would once built.
		default:
			body = append(body, worldTris(p, m.world[k])...)
		}
	}
	if len(hairParts) == 0 {
		return nil, errors.New("hair chains: the model has no hair part; give it toon parts with kiln mesh -toon first")
	}
	skinPart := f.kit.Parts[0]
	scalp := make([]hairgen.Tri, 0, len(skinPart.Tris))
	for _, t := range skinPart.Tris {
		scalp = append(scalp, hairgen.Tri{f.skin[t[0]], f.skin[t[1]], f.skin[t[2]]})
	}
	sk, head, err := headSkin(b)
	if err != nil {
		return nil, fmt.Errorf("hair chains: %w", err)
	}
	for _, j := range sk.Joints {
		if j != nil && strings.HasPrefix(j.Name, "Hair") {
			return nil, fmt.Errorf("hair chains: the rig already has hair chains (%s); rig it without them, as kiln rig -chains skirt does", j.Name)
		}
	}
	joints := map[string]hairgen.V3{}
	for _, name := range []string{"Head", "Neck", "Chest", "UpperChest", "LeftUpperArm", "RightUpperArm"} {
		if p, ok := skinJointWorld(b, name); ok {
			joints[name] = hairgen.V3{float64(p.X), float64(p.Y), float64(p.Z)}
		}
	}
	rf := f.rep
	spec := hairgen.Spec{
		Front: front, Back: back, Frame: hairgen.Frame{A: rf.Frame}, Chin: rf.Chin, Eyes: (rf.EyeRight[1] + rf.EyeLeft[1]) / 2, Hairline: rf.Hairline,
		Scalp: scalp, Body: body, MaxChains: max((maxSkinJoints-len(sk.Joints))/3, 0), Joints: joints,
		Mesh: &hairgen.MeshHair{Tris: hairTris, Colors: colors},
	}
	hair, err := hairgen.FromMesh(spec)
	if err != nil {
		return nil, fmt.Errorf("hair chains: %w", err)
	}
	bones, _, err := addHairJoints(sk, head, hair)
	if err != nil {
		return nil, err
	}
	rep := &HairPartsReport{Report: hair.Report, Colliders: hair.Colliders, FaceLocks: []string{}}
	for ci, ch := range hair.Chains {
		if ch.Kind == hairgen.KindFringe || ch.Kind == hairgen.KindSide {
			rep.FaceLocks = append(rep.FaceLocks, fmt.Sprintf("Hair%d", ci+1))
		}
	}
	for _, k := range hairParts {
		dp := m.parts[k]
		p := &dp.d.Parts[dp.pi]
		if p.Skin == nil || dp.d.Skin != sk {
			continue
		}
		pts := make([]hairgen.V3, len(m.world[k]))
		for v, w := range m.world[k] {
			pts[v] = w
		}
		bn, bw := hair.WeighPoints(pts)
		for v := range pts {
			p.Skin.Joints[v] = [4]uint16{uint16(bones[bn[v][0]]), uint16(bones[bn[v][1]])}
			p.Skin.Weights[v] = math3d.Vec4{X: float32(bw[v][0]), Y: float32(bw[v][1])}
		}
	}
	return rep, nil
}
