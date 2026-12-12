package scene

import (
	"errors"
	"fmt"
	"image"
	"math"
	"slices"
	"strings"

	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/scene3d"
	"github.com/nsgo-dev/game/pkg/scenemodel"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/basebody"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/garment"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/media"
)

// The outfit's drawables: the opaque pieces in one, the sheer ones in another, as NSGo Game sorts transparent surfaces by object. Their materials are named garmentMaterial and the piece's material.
const (
	outfitName      = "Outfit"
	outfitSheerName = "OutfitSheer"
	garmentMaterial = "Garment"
)

// PieceGenerated is the outfit entry that keeps the generated model's clothing where no library piece stands in for it.
const PieceGenerated = "generated"

// isGarmentMaterial reports whether name is an outfit piece's material.
func isGarmentMaterial(name string) bool { return strings.HasPrefix(name, garmentMaterial) }

// HasOutfitSkirt identifies the fitted tiers, which share the skirt chains across layers.
func HasOutfitSkirt(doc *gltf.Document) bool {
	return slices.ContainsFunc(doc.Materials, func(m gltf.Material) bool { return strings.HasPrefix(m.Name, garmentMaterial+"Skirt") })
}

// OutfitReport says what the outfit built.
type OutfitReport struct {
	// Pieces are the library pieces built, Parts their meshes, Triangles and Quads their faces.
	Pieces    []string `json:"pieces"`
	Parts     int      `json:"parts"`
	Triangles int      `json:"triangles"`
	Quads     int      `json:"quads"`
	// Rigid counts the vertices of the pieces bound wholly to one bone, and RigidOff those of them that are not, which should be none.
	Rigid    int `json:"rigid"`
	RigidOff int `json:"rigidOff"`
	// GeneratedKept counts the generated model's clothing triangles kept for a generated piece, and GeneratedDropped those the library's pieces replaced.
	GeneratedKept    int `json:"generatedKept"`
	GeneratedDropped int `json:"generatedDropped"`
	// Measures are what the concept gave the pieces.
	Measures OutfitMeasures `json:"measures"`
	// IoU is each piece group's silhouette against the concept's in the front and back views.
	IoU map[string][2]float64 `json:"iou,omitempty"`
}

// buildOutfit fits the outfit's library pieces to the body: measured off the concept's views when there are any, and shaped after ref, the generated model's clothing, when it is set.
func buildOutfit(names []string, sk *basebody.Skeleton, tubes []basebody.Tube, views []*conceptView, ref garment.Reference) ([]garment.Piece, garment.Measures, OutfitMeasures, error) {
	m := garment.Defaults(sk)
	var meas OutfitMeasures
	if len(views) == 2 {
		meas = measureOutfit(views, sk, &m)
	}
	var lib []string
	for _, n := range names {
		if n != PieceGenerated {
			lib = append(lib, n)
		}
	}
	if len(lib) == 0 {
		return nil, m, meas, nil
	}
	pieces, err := garment.Build(garment.Spec{Skeleton: sk, Tubes: tubes, Pieces: lib, Measures: m, Ref: ref})
	if err != nil {
		return nil, m, meas, fmt.Errorf("template body: %w", err)
	}
	return pieces, m, meas, nil
}

// outfitTris are the pieces' triangles in world space, those that cover the body alone when opaque is set.
func outfitTris(pieces []garment.Piece, opaque bool) [][3][3]float64 {
	var out [][3][3]float64
	for _, pc := range pieces {
		for _, pt := range pc.Parts {
			if opaque && !pt.Covers {
				continue
			}
			for _, t := range pt.Mesh.Tris {
				out = append(out, [3][3]float64{pt.Mesh.Pos[t[0]], pt.Mesh.Pos[t[1]], pt.Mesh.Pos[t[2]]})
			}
		}
	}
	return out
}

// generatedReach is how far from every library piece the generated model's clothing must lie for a generated piece to keep it.
const generatedReach = 0.03

// strayReach is how near a piece hair below the neckline must lie to be taken for clothing.
const strayReach = 0.06

// replacedClothing marks, by part and triangle, the generated model's clothing and leftover skin the outfit replaces: all of it, or with keep, the clothing within generatedReach of a library piece. Hair centred below strayBelow and within strayReach of a piece goes too: it is clothing the generated model's segmentation took for hair, ribbons and shards lying on the blouse. It returns how many clothing triangles it kept.
func replacedClothing(parts []mvPart, replaced [][]bool, pieces []garment.Piece, keep bool, strayBelow float64) int {
	var near *surfaceBVH
	if tris := outfitTris(pieces, false); len(tris) > 0 {
		near = newSurfaceBVH(tris)
	}
	kept := 0
	for pi, mp := range parts {
		if mp.kind == "hair" && near != nil {
			var out []bool
			any := false
			forTris(mp, func(a, b, c int) {
				var p [3]float64
				for _, v := range [3]int{a, b, c} {
					for i := range p {
						p[i] += mp.world[v][i] / 3
					}
				}
				hit := p[1] < strayBelow
				if hit {
					_, d := near.closest(p, nil)
					hit = d < strayReach
				}
				any = any || hit
				out = append(out, hit)
			})
			if any {
				replaced[pi] = out
			}
			continue
		}
		if mp.kind != "cloth" && mp.kind != "skin" {
			continue
		}
		var out []bool
		forTris(mp, func(a, b, c int) {
			hit := true
			if mp.kind == "cloth" && keep {
				hit = false
				if near != nil {
					for _, v := range [3]int{a, b, c} {
						if _, d := near.closest(mp.world[v], nil); d < generatedReach {
							hit = true
							break
						}
					}
				}
				if !hit {
					kept++
				}
			}
			out = append(out, hit)
		})
		replaced[pi] = out
	}
	return kept
}

// skirtChain is one of the rig's skirt chains: its angle about the hips, its helper and its three joints, by index in the skin.
type skirtChain struct {
	angle  float64
	helper uint16
	joints [3]uint16
}

// skirtChains finds the rig's skirt chains in skin, Skirt<n>_root and Skirt<n>_0 to _2, and their angles about axis, the hips' (x, z), by their first joints' rest places.
func skirtChains(skin *scenemodel.Skin, axis [2]float64, compact bool) []skirtChain {
	byName := map[string]int{}
	for i, j := range skin.Joints {
		if j != nil {
			byName[j.Name] = i
		}
	}
	var out []skirtChain
	for n := 0; n < 32; n++ {
		pre := fmt.Sprintf("Skirt%d", n)
		h, ok := byName[pre+"_root"]
		if !ok {
			continue
		}
		c := skirtChain{helper: uint16(h)}
		good := true
		for q := range 3 {
			j, ok := byName[fmt.Sprintf("%s_%d", pre, q)]
			if !ok {
				good = false
				break
			}
			c.joints[q] = uint16(j)
		}
		if !good {
			continue
		}
		p := skin.Joints[c.joints[1]].WorldMatrix().TransformPoint(math3d.Vec3{})
		c.angle = math.Mod(math.Atan2(float64(p.X)-axis[0], float64(p.Z)-axis[1])+2*math.Pi, 2*math.Pi)
		if compact {
			// Use the authored sector to avoid treating rounded 90-degree spans as missing cloth.
			c.angle = float64(n) * math.Pi / 4
		}
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b skirtChain) int {
		switch {
		case a.angle < b.angle:
			return -1
		case a.angle > b.angle:
			return 1
		}
		return 0
	})
	return out
}

// skirtWeights are the weights of a skirt vertex at angle a about the hips and u of the way down the skirt, hung from chains as package autorig hangs a generated skirt: shared between the chains either side by angle, the upper quarter blending from each chain's helper into it, and its three joints shared by depth; with no chains, the hips alone.
func skirtWeights(chains []skirtChain, hips uint16, a, u float64) map[uint16]float64 {
	w := map[uint16]float64{}
	if len(chains) == 0 {
		w[hips] = 1
		return w
	}
	var idx []int
	var share []float64
	rest := 0.0
	found := false
	for k := range chains {
		a0, a1 := chains[k].angle, chains[(k+1)%len(chains)].angle
		span := math.Mod(a1-a0+2*math.Pi, 2*math.Pi)
		off := math.Mod(a-a0+2*math.Pi, 2*math.Pi)
		if len(chains) == 1 || off > span || span > math.Pi/2+1e-9 {
			continue
		}
		t := off / span
		idx, share, found = []int{k, (k + 1) % len(chains)}, []float64{1 - t, t}, true
		break
	}
	if !found {
		near := 0
		for k := range chains {
			if angleGap(a, chains[k].angle) < angleGap(a, chains[near].angle) {
				near = k
			}
		}
		f := 1 - smoothstep(0, math.Pi/4, angleGap(a, chains[near].angle))
		idx, share, rest = []int{near}, []float64{f}, 1-f
	}
	w[hips] += rest
	deep := u * (1 - rest) * (1 - rest)
	// Spread the helper-to-spring blend over the upper folds so the layers bend without pinching.
	root := smoothstep(0, 0.27, u)
	b1, b2 := smoothstep(0.4, 0.6, deep), smoothstep(0.85, 1, deep)
	along := [3]float64{1 - b1, b1 * (1 - b2), b1 * b2}
	for k, ci := range idx {
		c := chains[ci]
		w[c.helper] += share[k] * (1 - root)
		for q := range 3 {
			if x := share[k] * root * along[q]; x > 0 {
				w[c.joints[q]] += x
			}
		}
	}
	return w
}

// angleGap is the absolute difference of two angles, in 0..π.
func angleGap(a, b float64) float64 {
	d := math.Mod(math.Abs(a-b), 2*math.Pi)
	if d > math.Pi {
		d = 2*math.Pi - d
	}
	return d
}

// garmentLook is the toon look of the outfit's materials: the clothing's, from the model's cloth material, with the clothing preset's ramp and rim colour.
func garmentLook(cloth scenemodel.Material) ToonLook {
	l := toonLookOfMaterial(cloth)
	l.Part = "cloth"
	p := toonPresets[toonCloth]
	l.Ramp, l.RimColor = p.Ramp, p.RimColor
	return l
}

// addOutfit adds the pieces, and the pieces cut from the model's own clothing, as drawables beside host's, skinned to host's skin: a piece bound to the body takes the body's weights nearest each vertex, a rigid one its bone's alone, the skirt hangs from the rig's skirt chains, and a cut piece keeps the weights it had. cloth is the model's clothing material, whose toon look the pieces take. It reports the rigid vertices and those of them bound to more than one bone.
func addOutfit(b *scenemodel.Built, host *scenemodel.Drawable, pieces []garment.Piece, cut []meshPiece, surf *bodySurface, cloth scenemodel.Material, rep *OutfitReport, compact bool) error {
	skin := host.Skin
	byName := map[string]uint16{}
	for i, j := range skin.Joints {
		if j != nil {
			byName[j.Name] = uint16(i)
		}
	}
	var blended []blendPoint
	armJoint := map[uint16]bool{}
	for name, i := range byName {
		for _, k := range []string{"UpperArm", "LowerArm", "Hand", "Thumb", "Index", "Middle", "Ring", "Little"} {
			if strings.Contains(name, k) {
				armJoint[i] = true
			}
		}
	}
	hips, ok := byName["Hips"]
	if !ok {
		return errors.New("template body: the rig has no Hips joint")
	}
	hp := skin.Joints[hips].WorldMatrix().TransformPoint(math3d.Vec3{})
	axis := [2]float64{float64(hp.X), float64(hp.Z)}
	chains := skirtChains(skin, axis, compact)
	parent := host.Node.Parent()
	if parent == nil {
		parent = host.Node
	}
	var meshID, matID uint32
	for _, d := range b.Drawables {
		if d == nil {
			continue
		}
		for _, p := range d.Parts {
			meshID, matID = max(meshID, p.MeshID), max(matID, p.MaterialID)
			for _, l := range p.LODs {
				meshID = max(meshID, l.MeshID)
			}
		}
	}
	look := garmentLook(cloth)
	mats := map[string]uint32{}
	drawables := map[bool]*scenemodel.Drawable{}
	drawable := func(sheer bool) (*scenemodel.Drawable, math3d.Mat4, error) {
		if d, ok := drawables[sheer]; ok {
			inv, _ := d.Node.WorldMatrix().Inverse()
			return d, inv, nil
		}
		name := outfitName
		if sheer {
			name = outfitSheerName
		}
		node := scene3d.NewNode(name)
		if err := parent.AddChild(node); err != nil {
			return nil, math3d.Mat4{}, err
		}
		inv, ok := node.WorldMatrix().Inverse()
		if !ok {
			return nil, math3d.Mat4{}, errors.New("template body: the outfit's node is singular")
		}
		d := &scenemodel.Drawable{Node: node, Object: host.Object, Skin: skin}
		drawables[sheer] = d
		b.Drawables = append(b.Drawables, d)
		return d, inv, nil
	}
	for _, pc := range pieces {
		rep.Pieces = append(rep.Pieces, pc.Name)
		for _, pt := range pc.Parts {
			gm := pt.Mesh
			sheer := pt.Material.Alpha < 1
			d, inv, err := drawable(sheer)
			if err != nil {
				return err
			}
			var mesh render3d.Mesh
			ps := &scenemodel.PartSkin{}
			bone, parent, hasBone := uint16(0), uint16(0), false
			if gm.Bind == garment.BindBone || gm.Bind == garment.BindBlend {
				if bone, hasBone = byName[gm.Bone]; !hasBone {
					return fmt.Errorf("template body: the rig has no %s joint for the %s", gm.Bone, pt.Name)
				}
			}
			if gm.Bind == garment.BindBlend || gm.Bind == garment.BindTransferLimb {
				if bone, hasBone = byName[gm.Bone]; !hasBone {
					return fmt.Errorf("template body: the rig has no %s joint for the %s", gm.Bone, pt.Name)
				}
				if parent, hasBone = byName[gm.Parent]; !hasBone {
					return fmt.Errorf("template body: the rig has no %s joint for the %s", gm.Parent, pt.Name)
				}
			}
			for v, p := range gm.Pos {
				mesh.Positions = append(mesh.Positions, inv.TransformPoint(v32(p)))
				n, _ := normalToWorld(inv, v32(gm.Nrm[v]))
				mesh.Normals = append(mesh.Normals, n)
				mesh.UVs = append(mesh.UVs, math3d.Vec2{X: float32(gm.UV[v][0]), Y: float32(gm.UV[v][1])})
				var j [4]uint16
				var w math3d.Vec4
				switch gm.Bind {
				case garment.BindBone:
					j[0], w = bone, math3d.Vec4{X: 1}
					rep.Rigid++
				case garment.BindBlend:
					h := float32(gm.Hang[v])
					j[0], j[1], w = bone, parent, math3d.Vec4{X: h, Y: 1 - h}
					blended = append(blended, blendPoint{p, map[uint16]float64{bone: float64(h), parent: 1 - float64(h)}})
				case garment.BindSkirt:
					a := math.Mod(math.Atan2(p[0]-axis[0], p[2]-axis[1])+2*math.Pi, 2*math.Pi)
					cw := skirtWeights(chains, hips, a, gm.Hang[v])
					// Keep the waistband on the body. Finish the handoff before the first swinging folds so the four-weight limit does not split a fold across the hips and two moving chains.
					transition := .25
					if len(chains) > 0 {
						transition = .13
					}
					if k := smoothstep(0, transition, gm.Hang[v]); k < 1 {
						// Anchor both compact layers to the same pelvis transform instead of sampling different thighs through the waistband.
						bw := map[uint16]float64{hips: 1}
						if !compact {
							_, bw = surf.at(p)
							for jt := range bw {
								if armJoint[jt] {
									delete(bw, jt)
								}
							}
						}
						sum := 0.0
						for _, x := range bw {
							sum += x
						}
						for jt := range cw {
							cw[jt] *= k
						}
						for jt, x := range bw {
							cw[jt] += (1 - k) * x / math.Max(sum, 1e-9)
						}
					}
					j, w = top4Joints(cw)
				case garment.BindTransferLimb:
					_, bw := surf.at(p)
					sum := 0.0
					for jt, x := range bw {
						if !armJoint[jt] && jt != parent {
							delete(bw, jt)
							continue
						}
						sum += x
					}
					// Where the body is the torso's, the sleeve's own share of the arm and the shoulder makes up the rest.
					h := gm.Hang[v]
					if sum < 1 {
						bw[bone] += (1 - sum) * h
						bw[parent] += (1 - sum) * (1 - h)
					}
					j, w = top4Joints(bw)
				case garment.BindTransfer:
					_, bw := surf.at(p)
					if len(bw) == 0 {
						bw = map[uint16]float64{hips: 1}
					}
					j, w = top4Joints(bw)
				default:
					_, bw := surf.at(p)
					// The torso's clothing never follows the arms: near the armpits the body's weights would drag the blouse into the sleeves as they swing.
					for jt := range bw {
						if armJoint[jt] {
							delete(bw, jt)
						}
					}
					if len(bw) == 0 {
						bw = map[uint16]float64{hips: 1}
					}
					// Clothing lying over a sleeve, such as the collar on the shoulders, takes the sleeve's weights there, so the sleeve does not swing through it.
					if bp, d := nearestBlend(blended, p); gm.Overlies && d < blendReach {
						k := 1 - smoothstep(blendReach/3, blendReach, d)
						sum := 0.0
						for _, x := range bw {
							sum += x
						}
						for jt := range bw {
							bw[jt] *= (1 - k) / math.Max(sum, 1e-9)
						}
						for jt, x := range bp.w {
							bw[jt] += k * x
						}
					}
					j, w = top4Joints(bw)
				}
				ps.Joints = append(ps.Joints, j)
				ps.Weights = append(ps.Weights, w)
			}
			if gm.Bind == garment.BindBone {
				for _, w := range ps.Weights {
					if w.X != 1 || w.Y != 0 || w.Z != 0 || w.W != 0 {
						rep.RigidOff++
					}
				}
			}
			for _, t := range gm.Tris {
				mesh.Indices = append(mesh.Indices, uint32(t[0]), uint32(t[1]), uint32(t[2]))
			}
			rep.Parts++
			rep.Triangles += len(gm.Tris)
			rep.Quads += gm.Quads
			mat := garmentMat(pt.Material, look)
			id, ok := mats[mat.Name]
			if !ok {
				matID++
				id = matID
				mats[mat.Name] = id
				b.Materials++
			}
			meshID++
			d.Parts = append(d.Parts, scenemodel.Part{Mesh: mesh, MeshID: meshID, MaterialID: id, Skin: ps, Material: mat})
			b.Meshes++
		}
	}
	for _, mc := range cut {
		d, inv, err := drawable(mc.mat.Alpha < 1)
		if err != nil {
			return err
		}
		var mesh render3d.Mesh
		for v, p := range mc.pos {
			mesh.Positions = append(mesh.Positions, inv.TransformPoint(v32(p)))
			n, _ := normalToWorld(inv, v32(mc.nrm[v]))
			mesh.Normals = append(mesh.Normals, n)
			mesh.UVs = append(mesh.UVs, math3d.Vec2{X: mc.uv[v][0], Y: mc.uv[v][1]})
			mesh.Indices = append(mesh.Indices, uint32(v))
		}
		mat := garmentMat(mc.mat, look)
		id, ok := mats[mat.Name]
		if !ok {
			matID++
			id = matID
			mats[mat.Name] = id
			b.Materials++
		}
		meshID++
		d.Parts = append(d.Parts, scenemodel.Part{Mesh: mesh, MeshID: meshID, MaterialID: id, Skin: &scenemodel.PartSkin{Joints: slices.Clone(mc.joints), Weights: slices.Clone(mc.weights)}, Material: mat})
		b.Meshes++
		rep.Parts++
		rep.Triangles += len(mc.pos) / 3
	}
	return nil
}

// blendReach is how near a sleeve the clothing over it takes the sleeve's weights, wholly within a third of it.
const blendReach = 0.024

// blendPoint is a vertex of a piece bound between two bones, and its weights.
type blendPoint struct {
	p [3]float64
	w map[uint16]float64
}

// nearestBlend is the point of ps nearest p and its distance.
func nearestBlend(ps []blendPoint, p [3]float64) (blendPoint, float64) {
	best, bd := blendPoint{}, math.Inf(1)
	for _, q := range ps {
		if d := vec3Len(sub3(p, q.p)); d < bd {
			best, bd = q, d
		}
	}
	return best, bd
}

// garmentMat is a piece's material in the outfit's toon look: its flat colour, times its texture when it has one, blended when sheer, drawn from both sides, as many pieces are single sheets.
func garmentMat(gm garment.Material, look ToonLook) scenemodel.Material {
	m := scenemodel.Material{
		Name:        garmentMaterial + gm.Name,
		BaseColor:   math3d.Vec4{X: float32(srgbToLinear(gm.Color[0])), Y: float32(srgbToLinear(gm.Color[1])), Z: float32(srgbToLinear(gm.Color[2])), W: float32(gm.Alpha)},
		Roughness:   1,
		DoubleSided: true,
	}
	if gm.Texture != nil {
		m.BaseColorTexture = &scenemodel.Texture{Name: m.Name, Image: gm.Texture, Sampler: render3d.SamplerLinearRepeat(), Mipmaps: true}
	}
	if gm.Alpha < 1 {
		// A sheer piece shows its outside alone: its inside's faces, shaded away from the light, would grey it a second time through itself.
		m.AlphaMode = render3d.AlphaBlend
		m.DoubleSided = false
	}
	l := look
	// NSGo Game draws no outline round a blended surface, so a sheer piece's look has none: one would not match the material it draws, and the exported file would carry the piece without its toon look.
	if gm.Outline == 0 || gm.Alpha < 1 {
		l.Outline = nil
	} else if l.Outline != nil {
		o := *l.Outline
		o.Width *= float32(gm.Outline)
		l.Outline = &o
	}
	l.apply(&m)
	return m
}

// rasterGarment labels the outfit's pieces in a view's raster.
const rasterGarment uint8 = rasterSkin + 1

// outfitBand is a band of heights the outfit is compared with the concept in: the clothing its pieces show there against the concept's, both less what the model's hair hides.
type outfitBand struct {
	name   string
	lo, hi float64
}

// outfitIoU compares the outfit with the concept in each view, band by band of height: the top down to the blouse's hem, the sash, the skirt and the boots. In each band the model's clothing is the pixels its pieces show, and the concept's those of its foreground that are not skin, both less what the model's remaining parts (its hair) cover. It returns each band's IoU in the front and back views, and each view's overlay of the whole outfit: grey where both show clothing, red where only the model does and blue where only the concept does.
func outfitIoU(views []*conceptView, parts []mvPart, body *basebody.Body, covered []bool, pieces []garment.Piece, m garment.Measures, sk *basebody.Skeleton) (map[string][2]float64, [2]image.Image) {
	bands := []outfitBand{
		{"top", m.BlouseHem, sk.Pos("Neck")[1]},
		{"sash", m.SashBottom, m.BlouseHem},
		{"skirt", m.BootTop + 0.02, m.SashBottom},
		{"boots", math.Inf(-1), m.BootTop + 0.02},
	}
	out := map[string][2]float64{}
	var over [2]image.Image
	tris := outfitTris(pieces, false)
	for vi, cv := range views {
		r := newBodyRaster(cv.fr, cv.w, cv.h, 1)
		r.drawParts(parts, true)
		for _, t := range tris {
			r.tri(t[0], t[1], t[2], rasterGarment)
		}
		r.drawBody(body, covered)
		all, allRef := media.NewMask(cv.w, cv.h), media.NewMask(cv.w, cv.h)
		for _, bd := range bands {
			model, ref := media.NewMask(cv.w, cv.h), media.NewMask(cv.w, cv.h)
			for y := range cv.h {
				if _, wy := cv.fr.world(0, float64(y)+0.5, 1); wy < bd.lo || wy >= bd.hi {
					continue
				}
				for x := range cv.w {
					i := y*cv.w + x
					if r.label[i] == rasterCover {
						continue
					}
					model.Bits[i] = r.label[i] == rasterGarment
					ref.Bits[i] = cv.fg.Bits[i] && !cv.skin.Bits[i]
					all.Bits[i] = all.Bits[i] || model.Bits[i]
					allRef.Bits[i] = allRef.Bits[i] || ref.Bits[i]
				}
			}
			v := out[bd.name]
			v[vi] = round4Topo(media.CompareMasks(model, ref, 1).IoU)
			out[bd.name] = v
		}
		c := media.CompareMasks(all, allRef, 8)
		over[vi] = media.DrawSilhouetteOverlay(cv.img, cv.img.Bounds(), all, allRef, c)
	}
	return out, over
}

// outfitSkirtJoints completes the selected sectors used by autorig when the input model had little or no skirt. Sample the fitted garment in its own hang coordinates so a layered or asymmetric hem determines the chain length.
func outfitSkirtJoints(skin *scenemodel.Skin, sk *basebody.Skeleton, pieces []garment.Piece, compact bool) ([]basebody.Joint, []AutoRigChain, error) {
	hips := slices.IndexFunc(sk.Joints, func(j basebody.Joint) bool { return j.Name == "Hips" })
	if hips < 0 {
		return nil, nil, errors.New("template body: missing Hips")
	}
	axis := sk.Joints[hips].Pos
	const sectors = 8
	const step = 2 * math.Pi / sectors
	type sample struct{ radius, y, weight float64 }
	var ring [sectors][3]sample
	for _, piece := range pieces {
		for _, part := range piece.Parts {
			m := part.Mesh
			if m.Bind != garment.BindSkirt {
				continue
			}
			for i, p := range m.Pos {
				x, z := p[0]-axis[0], p[2]-axis[2]
				sector := int(math.Round(math.Atan2(x, z)/step)+sectors) % sectors
				for k, depth := range [3]float64{.08, .5, .97} {
					w := 1 - math.Abs(m.Hang[i]-depth)/.12
					if w <= 0 {
						continue
					}
					s := &ring[sector][k]
					s.radius += w * math.Hypot(x, z)
					s.y += w * p[1]
					s.weight += w
				}
			}
		}
	}
	taken := map[string]bool{}
	for _, j := range skin.Joints {
		if j == nil || j.Name != "Hips" {
			continue
		}
		root := j
		for root.Parent() != nil {
			root = root.Parent()
		}
		root.Walk(func(n *scene3d.Node) bool {
			taken[n.Name] = true
			return true
		})
		break
	}
	joints := slices.Clone(sk.Joints)
	var added []AutoRigChain
	for n, sector := range ring {
		if compact && n%2 == 0 {
			continue
		}
		if sector[0].weight == 0 || sector[1].weight == 0 || sector[2].weight == 0 {
			continue
		}
		prefix := fmt.Sprintf("Skirt%d", n)
		chain := AutoRigChain{Kind: "skirt", Helper: prefix + "_root"}
		if slices.ContainsFunc(skin.Joints, func(node *scene3d.Node) bool { return node != nil && node.Name == chain.Helper }) {
			continue
		}
		angle := float64(n) * step
		for q, s := range sector {
			name := fmt.Sprintf("%s_%d", prefix, q)
			if taken[name] || taken[chain.Helper] {
				return nil, nil, fmt.Errorf("template body: node name conflicts with %s skirt chain", prefix)
			}
			radius := s.radius / s.weight
			pos := basebody.V3{axis[0] + math.Sin(angle)*radius, s.y / s.weight, axis[2] + math.Cos(angle)*radius}
			if q == 0 {
				joints = append(joints, basebody.Joint{Name: chain.Helper, Parent: hips, Pos: pos})
			}
			joints = append(joints, basebody.Joint{Name: name, Parent: len(joints) - 1, Pos: pos})
			chain.Joints = append(chain.Joints, name)
		}
		added = append(added, chain)
	}
	return joints, added, nil
}
