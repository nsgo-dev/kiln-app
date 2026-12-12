package scene

import (
	"errors"
	"fmt"
	"image"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/scene3d"
	"github.com/nsgo-dev/game/pkg/scenemodel"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/basebody"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/garment"
)

// bodyName names the drawable AddTemplateBody adds, and prefixes its material.
const bodyName = "Body"

// bodySkinMaterial is the template body's one material: the skin, a flat colour.
const bodySkinMaterial = bodyName + "Skin"

// isBodyMaterial reports whether name is the template body's material.
func isBodyMaterial(name string) bool { return name == bodySkinMaterial }

// rigChainJoint matches the secondary chains' joints and the skirt's helpers, which the body leaves to the springs.
var rigChainJoint = regexp.MustCompile(`^(Hair|Skirt)\d+_(\d+|root)$`)

// TemplateBodyOptions steer AddTemplateBody.
type TemplateBodyOptions struct {
	// Landmarks are the rig's landmarks by package autorig's names, in the rig's frame: the skeleton the body is built on.
	Landmarks map[string][3]float64
	// Front and Back are the concept's front and back views; with them the body's visible skin is fitted to the concept's, without them it keeps the template's proportions.
	Front, Back image.Image
	// Fit, when not nil, searches the fit's parameters; it is given the cost of a set of them and their starting values, and returns the best. AddTemplateBody measures the concept itself; the search only refines it.
	Fit func(cost func([]float64) float64, start, lo, hi, step []float64) []float64
	// Outfit names the garment library's pieces (package garment) to build over the body in place of the model's clothing; PieceGenerated among them keeps the model's clothing no piece stands in for. Empty keeps the model's clothing as shells, as before.
	Outfit []string
	// OutfitFit, when OutfitFitMesh, fits the outfit's pieces to the generated model's clothing: they take its volume, hems, folds and sizes, while keeping their own clean meshes and colours. Empty fits them to the body and the concept alone.
	OutfitFit string
	// ClothFrom, when ClothFromMesh, rebuilds the model's own clothing as clean cel clothing in place of the outfit's pieces; it keeps the clothing's design, layers and weights.
	ClothFrom string
	// SkirtChains fills missing secondary chains from the fitted skirt when requested by the rig command.
	SkirtChains bool
	// CompactSkirt uses the four diagonal sectors for fitted garments.
	CompactSkirt bool
	// CompactFingers adds only the root of each finger chain.
	CompactFingers bool
	// KeepSurface keeps the model's own textured skin and clothing: the fitted body lends them its skeleton and weights and adds no surface of its own. It takes neither Outfit nor ClothFrom.
	KeepSurface bool
}

// TemplateBodyReport says what AddTemplateBody built.
type TemplateBodyReport struct {
	// AddedChains are the fitted skirt chains appended to the rig report.
	AddedChains []AutoRigChain `json:"-"`
	// Joints counts the skin's joints, Added those the template body and outfit added.
	Joints int `json:"joints"`
	Added  int `json:"added"`
	// Quads and Triangles count the body's faces once the covered ones are gone; QuadRatio is the share of them that are quads.
	Quads     int     `json:"quads"`
	Triangles int     `json:"triangles"`
	QuadRatio float64 `json:"quadRatio"`
	// Covered counts the quads under opaque clothing the body dropped, Replaced the model's skin triangles the body replaced, and Reweighted the clothing vertices that took the body's weights.
	Covered    int `json:"covered"`
	Replaced   int `json:"replaced"`
	Reweighted int `json:"reweighted"`
	// Skin is the body's skin colour, sRGB #rrggbb.
	Skin string `json:"skin"`
	// Fit is how the body's visible skin matches the concept's, when it was fitted.
	Fit *BodyFitReport `json:"fit,omitempty"`
	// Overlays are the front and back views' skin compared, the model's over the concept's, when the body was fitted.
	Overlays [2]image.Image `json:"-"`
	// Cloth is what rebuilding the model's clothing did, when ClothFrom asked for it.
	Cloth *ClothReport `json:"cloth,omitempty"`
	// Outfit is what the outfit built, when Outfit named pieces.
	Outfit *OutfitReport `json:"outfit,omitempty"`
	// OutfitOverlays are the front and back views' clothing compared with the concept's, as Overlays are, when the outfit was fitted.
	OutfitOverlays [2]image.Image `json:"-"`
}

// mvPart is one part of the rigged model AddTemplateBody works on: its triangles' world positions, its toon part's name and its vertices' joints.
type mvPart struct {
	d     *scenemodel.Drawable
	pi    int
	kind  string // cloth, skin, face or hair
	world [][3]float64
}

// toonPartKind is the toon part a material's name says, the name less a "-n" suffix.
func toonPartKind(name string) string {
	for _, k := range toonPartNames {
		if name == k {
			return k
		}
		if len(name) > len(k)+1 && name[:len(k)+1] == k+"-" {
			return k
		}
	}
	return ""
}

// AddTemplateBody replaces the rigged model's body with the parts design's template body: a quad ring loft with the full VRM humanoid skeleton below the face, on the rig's landmarks, sized to the concept's visible skin. The model's skin it replaces goes, its clothing stays as shells bound to the body's weights near it, and the body's faces under opaque clothing go too, so no skin shows through. sc must be rigged by AutoRig, its parts named by kiln mesh -toon.
func AddTemplateBody(sc *Scene, o TemplateBodyOptions) (TemplateBodyReport, error) {
	var rep TemplateBodyReport
	if sc == nil || sc.Built == nil {
		return rep, errors.New("template body: no model")
	}
	b := sc.Built
	var skin *scenemodel.Skin
	var host *scenemodel.Drawable
	for _, d := range b.Drawables {
		if d != nil && d.Skin != nil && d.Node != nil && nodeChainVisible(d.Node) {
			skin, host = d.Skin, d
			break
		}
	}
	if skin == nil {
		return rep, errors.New("template body: the model has no skin; rig it first")
	}
	lm := map[string]basebody.V3{}
	for k, v := range o.Landmarks {
		lm[k] = v
	}
	sk, err := basebody.NewSkeleton(lm)
	if err != nil {
		return rep, fmt.Errorf("template body: %w", err)
	}
	looks := partToonLooks(b, nil)
	var parts []mvPart
	var skinMat *scenemodel.Material
	for _, d := range b.Drawables {
		if d == nil || d.Node == nil || !nodeChainVisible(d.Node) || d.Skin != skin {
			continue
		}
		wm := d.Node.WorldMatrix()
		for pi := range d.Parts {
			p := &d.Parts[pi]
			name := p.Material.Name
			if tm, ok := looks[p.MaterialID]; ok {
				name = tm.name
			}
			mp := mvPart{d: d, pi: pi, kind: toonPartKind(name)}
			for _, v := range p.Mesh.Positions {
				w := wm.TransformPoint(v)
				mp.world = append(mp.world, [3]float64{float64(w.X), float64(w.Y), float64(w.Z)})
			}
			if mp.kind == "skin" && skinMat == nil {
				m := p.Material
				skinMat = &m
			}
			parts = append(parts, mp)
		}
	}
	if skinMat == nil {
		return rep, errors.New("template body: the model has no skin part; give it toon parts with kiln mesh -toon first")
	}
	tubes := basebody.Layout(sk)
	var views []*conceptView
	if o.Front != nil && o.Back != nil {
		if sk, tubes, rep.Fit, views, err = fitBodyToConcept(lm, parts, o); err != nil {
			return rep, err
		}
	}
	if o.KeepSurface {
		if len(o.Outfit) > 0 || o.ClothFrom != "" {
			return rep, errors.New("template body: keeping the model's surface takes neither an outfit nor rebuilt clothing")
		}
		return rigModelSurface(rep, skin, sk, tubes, parts, o.CompactFingers)
	}
	if o.ClothFrom == ClothFromMesh {
		rep.Cloth = rebuildCloth(parts, views, sk.Pos("Neck")[1]+0.02*sk.Height/1.55, sk.Pos("Hips")[1], sk.Pos("LeftLowerLeg")[1])
	}
	// Which of the model's skin the body replaces, read off the body before it is kept inside the clothing; the skin it leaves, spilt onto the clothing, covers the body as the clothing does.
	first, err := basebody.Build(tubes)
	if err != nil {
		return rep, err
	}
	replaced, kept := replacedSkin(parts, newBodySurface(first, nil, nil, nil), triangleTubes(first, tubes), sleeveEnds(parts, sk), sk.Pos("Head")[1], views)
	if rep.Cloth != nil {
		rep.Cloth.SkinOnCloth = keepUnderCloth(parts, replaced, kept, sk.Pos("Hips")[1])
	}
	// The outfit's pieces stand in for the model's clothing: they hide the body, and the model's clothing goes but for what a generated piece keeps.
	var pieces []garment.Piece
	var outfitM garment.Measures
	var outfitTop [][3][3]float64
	if len(o.Outfit) > 0 {
		var meas OutfitMeasures
		var ref garment.Reference
		if o.OutfitFit == OutfitFitMesh {
			if r := newClothReference(parts, replaced); r != nil {
				ref = r
			}
		}
		if pieces, outfitM, meas, err = buildOutfit(o.Outfit, sk, tubes, views, ref); err != nil {
			return rep, err
		}
		rep.Outfit = &OutfitReport{Measures: meas}
		rep.Outfit.GeneratedKept = replacedClothing(parts, replaced, pieces, slices.Contains(o.Outfit, PieceGenerated), sk.Pos("Neck")[1]+0.02*sk.Height/1.55)
		kept = make([][]bool, len(parts))
		outfitTop = outfitTris(pieces, true)
	}
	cover := coverSurface(parts, replaced, outfitTop)
	keepInside(tubes, cover)
	body, err := basebody.Build(tubes)
	if err != nil {
		return rep, err
	}
	infl, err := basebody.Weights(body, sk)
	if err != nil {
		return rep, err
	}
	had := len(skin.Joints)
	joints := sk.Joints
	if o.SkirtChains && len(pieces) > 0 {
		joints, rep.AddedChains, err = outfitSkirtJoints(skin, sk, pieces, o.CompactSkirt)
		if err != nil {
			return rep, err
		}
	}
	jointOf, added, err := addBodyJoints(skin, joints, o.CompactFingers)
	if err != nil {
		return rep, err
	}
	if o.CompactFingers {
		mergeCompactInfluences(infl, jointOf)
	}
	rep.Added = added
	rep.Joints = len(skin.Joints)
	covered := coveredQuads(body, cover)
	hideShodFeet(body, tubes, views, covered)
	// The body's surface whole, weighted, before the covered faces go: the clothing reads its weights.
	surf := newBodySurface(body, infl, jointOf, covered)
	rep.Reweighted = reweighClothing(parts, skin, surf, had, nil)
	if rep.Cloth != nil {
		kept = rep.Cloth.paintKept(parts, kept)
	}
	recolourKept(parts, kept)
	if rep.Outfit != nil {
		for pi, mp := range parts {
			if mp.kind == "cloth" {
				for _, r := range replaced[pi] {
					if r {
						rep.Outfit.GeneratedDropped++
					}
				}
			}
		}
	}
	rep.Replaced = removeSkin(parts, replaced)
	rep.Covered = 0
	for _, c := range covered {
		if c {
			rep.Covered++
		}
	}
	if rep.Fit != nil {
		iou, over := bodySkinIoU(views, parts, body, covered, lm["head"][1], outfitTris(pieces, false))
		rep.Fit.IoUFront, rep.Fit.IoUBack = iou[0], iou[1]
		rep.Overlays = over
		if rep.Outfit != nil {
			rep.Outfit.IoU, rep.OutfitOverlays = outfitIoU(views, parts, body, covered, pieces, outfitM, sk)
		}
	}
	col := skinColour(parts)
	rep.Skin = hexRGB(col)
	if err := addBodyDrawable(b, host, body, infl, jointOf, covered, *skinMat, col); err != nil {
		return rep, err
	}
	if rep.Outfit != nil {
		cloth := *skinMat
		for _, mp := range parts {
			if mp.kind == "cloth" {
				cloth = mp.d.Parts[mp.pi].Material
				break
			}
		}
		if err := addOutfit(b, host, pieces, surf, cloth, rep.Outfit, o.CompactSkirt); err != nil {
			return rep, err
		}
	}
	dropEmptyParts(b)
	rep.Quads = len(body.Quads) - rep.Covered
	rep.QuadRatio = 1
	return rep, nil
}

// mergeCompactInfluences coalesces each influence's joints that the compact skin maps to one, before the body and its clothing sample it.
func mergeCompactInfluences(infl []basebody.Influence, jointOf []uint16) {
	for i, in := range infl {
		var merged basebody.Influence
		n := 0
		for k, w := range in.Weights {
			if w == 0 {
				continue
			}
			joint := in.Joints[k]
			at := 0
			for at < n && jointOf[merged.Joints[at]] != jointOf[joint] {
				at++
			}
			if at == n {
				merged.Joints[at] = joint
				n++
			}
			merged.Weights[at] += w
		}
		infl[i] = merged
	}
}

// rigModelSurface gives the model's own skin and clothing the fitted body's skeleton and weights without building the body's surface: the joints the body adds (UpperChest, fingers, toes) join the skin, the clothing near the body takes its weights as with a built body, and the model's skin takes them outright where it lies on the body, so its painted texture stays while its limbs, hands and feet bend as the template's do.
func rigModelSurface(rep TemplateBodyReport, skin *scenemodel.Skin, sk *basebody.Skeleton, tubes []basebody.Tube, parts []mvPart, compact bool) (TemplateBodyReport, error) {
	// Inside the model's skin and clothing, so the weights the surfaces read come from the body just under them.
	keepInside(tubes, coverSurface(parts, make([][]bool, len(parts)), nil))
	body, err := basebody.Build(tubes)
	if err != nil {
		return rep, err
	}
	infl, err := basebody.Weights(body, sk)
	if err != nil {
		return rep, err
	}
	had := len(skin.Joints)
	jointOf, added, err := addBodyJoints(skin, sk.Joints, compact)
	if err != nil {
		return rep, err
	}
	if compact {
		mergeCompactInfluences(infl, jointOf)
	}
	rep.Added, rep.Joints = added, len(skin.Joints)
	surf := newBodySurface(body, infl, jointOf, nil)
	// The clothing between the hips and the knees, the skirt's layers over the thighs, keeps the rig's weights: taking the thighs' would swing it with each stride into the skirt chains' swing, and swell the thighs' colliders the chains swing clear of.
	hips, knee := sk.Pos("Hips")[1], max(sk.Pos("LeftLowerLeg")[1], sk.Pos("RightLowerLeg")[1])
	rep.Reweighted = reweighClothing(parts, skin, surf, had, func(p [3]float64) bool { return p[1] < hips && p[1] > knee }) + reweighSkin(parts, skin, surf)
	rep.Skin = hexRGB(skinColour(parts))
	return rep, nil
}

// reweighSkin gives the model's skin, the parts kiln mesh -toon calls skin, the body's weights where it lies within reweighNear of the body, blending to its own by reweighFar; unlike clothing it takes every joint of the body there, fingers and toes included. It returns how many vertices it changed.
func reweighSkin(parts []mvPart, skin *scenemodel.Skin, surf *bodySurface) int {
	n := 0
	for _, mp := range parts {
		if mp.kind != "skin" {
			continue
		}
		ps := mp.d.Parts[mp.pi].Skin
		if ps == nil {
			continue
		}
		for v, p := range mp.world {
			if chained(skin, ps.Joints[v], ps.Weights[v]) {
				continue
			}
			d, bw := surf.at(p)
			if len(bw) == 0 || d >= reweighFar {
				continue
			}
			f := 1 - smoothstep(reweighNear, reweighFar, d)
			w := map[uint16]float64{}
			own := [4]float32{ps.Weights[v].X, ps.Weights[v].Y, ps.Weights[v].Z, ps.Weights[v].W}
			for k := range 4 {
				if own[k] > 0 {
					w[ps.Joints[v][k]] += float64(own[k]) * (1 - f)
				}
			}
			sum := 0.0
			for _, x := range bw {
				sum += x
			}
			if sum < 1e-6 {
				continue
			}
			for j, x := range bw {
				w[j] += x / sum * f
			}
			ps.Joints[v], ps.Weights[v] = top4Joints(w)
			n++
		}
	}
	return n
}

// addBodyJoints gives skin the skeleton's joints it lacks, at their rest places with the world rotation of their parents' rest, bound so the body lies at rest where it was built: UpperChest goes between the chest and the neck and shoulders, the fingers under the hands and the toes under the feet. It returns each skeleton joint's index in the skin and how many it added.
func addBodyJoints(skin *scenemodel.Skin, joints []basebody.Joint, compact bool) ([]uint16, int, error) {
	byName := map[string]int{}
	for i, j := range skin.Joints {
		if j != nil {
			byName[j.Name] = i
		}
	}
	for len(skin.InverseBind) < len(skin.Joints) {
		skin.InverseBind = append(skin.InverseBind, math3d.Mat4Identity())
	}
	out := make([]uint16, len(joints))
	added := 0
	for i, j := range joints {
		if at, ok := byName[j.Name]; ok {
			out[i] = uint16(at)
			continue
		}
		if j.Parent < 0 {
			return nil, 0, fmt.Errorf("template body: the rig has no %s joint", j.Name)
		}
		if compact && (strings.HasSuffix(j.Name, "Intermediate") || strings.HasSuffix(j.Name, "Distal") || strings.HasSuffix(j.Name, "ThumbProximal")) {
			out[i] = out[j.Parent]
			continue
		}
		parent := skin.Joints[out[j.Parent]]
		inv, ok := parent.WorldMatrix().Inverse()
		if !ok {
			return nil, 0, fmt.Errorf("template body: the %s joint's transform is singular", parent.Name)
		}
		n := scene3d.NewNode(j.Name)
		n.SetPosition(inv.TransformPoint(v32(j.Pos)))
		if err := parent.AddChild(n); err != nil {
			return nil, 0, err
		}
		// UpperChest takes the chest's children above it: the neck and the shoulders.
		if j.Name == "UpperChest" {
			for _, c := range slices.Clone(parent.Children()) {
				if c != n && (c.Name == "Neck" || c.Name == "LeftShoulder" || c.Name == "RightShoulder") {
					if err := c.SetParent(n, true); err != nil {
						return nil, 0, err
					}
				}
			}
		}
		m, ok := n.WorldMatrix().Inverse()
		if !ok {
			return nil, 0, fmt.Errorf("template body: the %s joint's transform is singular", j.Name)
		}
		if len(skin.Joints) >= math.MaxUint16 {
			return nil, 0, errors.New("template body: too many joints")
		}
		skin.Joints = append(skin.Joints, n)
		skin.InverseBind = append(skin.InverseBind, m)
		if len(skin.JointNodes) > 0 {
			skin.JointNodes = append(skin.JointNodes, -1)
		}
		out[i] = uint16(len(skin.Joints) - 1)
		byName[j.Name] = int(out[i])
		added++
	}
	return out, added, nil
}

// coverSurface is what hides the body in world space: extra, the parts kiln mesh -toon calls cloth, and the skin parts' triangles the body does not replace, replaced marking them by part and triangle.
func coverSurface(parts []mvPart, replaced [][]bool, extra [][3][3]float64) *surfaceBVH {
	tris := slices.Clone(extra)
	for pi, mp := range parts {
		if mp.kind != "cloth" && mp.kind != "skin" {
			continue
		}
		t := 0
		forTris(mp, func(a, b, c int) {
			if replaced[pi] == nil || !replaced[pi][t] {
				tris = append(tris, [3][3]float64{mp.world[a], mp.world[b], mp.world[c]})
			}
			t++
		})
	}
	if len(tris) == 0 {
		return nil
	}
	return newSurfaceBVH(tris)
}

// forTris calls fn with each triangle's vertices of the part.
func forTris(mp mvPart, fn func(a, b, c int)) {
	m := &mp.d.Parts[mp.pi].Mesh
	n := len(m.Positions)
	if len(m.Indices) == 0 {
		for t := 0; t+2 < n; t += 3 {
			fn(t, t+1, t+2)
		}
		return
	}
	for t := 0; t+2 < len(m.Indices); t += 3 {
		a, bb, c := int(m.Indices[t]), int(m.Indices[t+1]), int(m.Indices[t+2])
		if a < n && bb < n && c < n {
			fn(a, bb, c)
		}
	}
}

// bodyClearance is how far inside the clothing the body keeps where the clothing covers it.
const bodyClearance = 0.004

// keepInside pulls every ring point the clothing covers back inside it: a point whose ray out from its ring's centre meets the clothing before the point and bodyClearance past it moves in to bodyClearance short of it, so a sleeve, a cuff or a boot is never pierced at rest.
func keepInside(tubes []basebody.Tube, cover *surfaceBVH) {
	if cover == nil {
		return
	}
	for ti := range tubes {
		t := &tubes[ti]
		for si := range t.Stations {
			s := &t.Stations[si]
			// The smallest share of the ring's size any of its points may keep, so the ring stays round rather than dented by one fold.
			shrink := 1.0
			for k := range t.Ring {
				th := 2 * math.Pi * float64(k) / float64(t.Ring)
				p := s.Point(th)
				d := sub3(p, s.C)
				r := vec3Len(d)
				if r < 1e-9 {
					continue
				}
				dir := scale3(d, 1/r)
				if hit, ok := firstHit(cover, s.C, dir, r+bodyClearance); ok {
					shrink = min(shrink, max(hit-bodyClearance, 0.3*r)/r)
				}
			}
			s.A *= shrink
			s.B *= shrink
		}
	}
}

// firstHit is the distance along the ray from o in unit direction d to the nearest triangle of b within max, false when there is none.
func firstHit(b *surfaceBVH, o, d [3]float64, maxT float64) (float64, bool) {
	best := math.Inf(1)
	b.walk(o, d, 0, maxT, func(ti int32) bool {
		if t, ok := rayTri(o, d, &b.tris[ti]); ok && t >= 0 && t < best {
			best = t
		}
		return true
	})
	return best, best <= maxT
}

// bodySurface is the body's triangles with their joints and weights, for the clothing's and the model's skin's queries.
type bodySurface struct {
	bvh   *surfaceBVH
	tris  [][3]int
	joint [][4]uint16
	w     [][4]float64
	// hidden marks the triangles of the quads the clothing covers.
	hidden []bool
}

func newBodySurface(body *basebody.Body, infl []basebody.Influence, jointOf []uint16, covered []bool) *bodySurface {
	s := &bodySurface{tris: body.Triangles()}
	// Triangles splits each quad in two, in order.
	if covered != nil {
		for i := range s.tris {
			s.hidden = append(s.hidden, covered[i/2])
		}
	}
	var tris [][3][3]float64
	for _, t := range s.tris {
		tris = append(tris, [3][3]float64{body.Pos[t[0]], body.Pos[t[1]], body.Pos[t[2]]})
	}
	s.bvh = newSurfaceBVH(tris)
	if covered == nil {
		s.hidden = make([]bool, len(s.tris))
	}
	for _, in := range infl {
		var j [4]uint16
		for k := range 4 {
			j[k] = jointOf[in.Joints[k]]
		}
		s.joint, s.w = append(s.joint, j), append(s.w, in.Weights)
	}
	return s
}

// at is the body's nearest point to p, its distance and the joint weights there, blended across its triangle.
func (s *bodySurface) at(p [3]float64) (float64, map[uint16]float64) {
	d, w, _ := s.near(p)
	return d, w
}

// near is at, and whether the nearest point is on a quad the clothing covers.
func (s *bodySurface) near(p [3]float64) (float64, map[uint16]float64, bool) {
	ti, _ := s.bvh.closest(p, nil)
	if ti < 0 {
		return math.Inf(1), nil, false
	}
	t := s.tris[ti]
	tr := s.bvh.tris[ti]
	q, u, v := closestPointOnTri(p, tr[0], tr[1], tr[2])
	bw := [3]float64{1 - u - v, u, v}
	w := map[uint16]float64{}
	for c := range 3 {
		if s.w == nil {
			break
		}
		for k := range 4 {
			if x := s.w[t[c]][k] * bw[c]; x > 0 {
				w[s.joint[t[c]][k]] += x
			}
		}
	}
	return vec3Len(sub3(p, q)), w, s.hidden[ti]
}

// Clothing within reweighNear of the body takes the body's weights, and beyond reweighFar keeps its own, blending between, so a sleeve, cuff or boot moves with the limb it covers.
const (
	reweighNear = 0.03
	reweighFar  = 0.07
)

// reweighClothing blends the weights of the clothing near the body toward the body's, leaving the hair's and skirt's chains to their springs. Of the body's joints a vertex takes only its own and those the body added, the first of them at index had: a sleeve then moves with the upper chest and a cuff with the fingers, while a skirt's waist the rig gave the hips alone does not start following a thigh. It leaves the vertices skip reports, when given. It returns how many vertices it changed.
func reweighClothing(parts []mvPart, skin *scenemodel.Skin, surf *bodySurface, had int, skip func([3]float64) bool) int {
	n := 0
	for _, mp := range parts {
		if mp.kind != "cloth" {
			continue
		}
		ps := mp.d.Parts[mp.pi].Skin
		if ps == nil {
			continue
		}
		for v, p := range mp.world {
			if chained(skin, ps.Joints[v], ps.Weights[v]) || skip != nil && skip(p) {
				continue
			}
			d, bw := surf.at(p)
			if bw == nil || d >= reweighFar {
				continue
			}
			f := 1 - smoothstep(reweighNear, reweighFar, d)
			w := map[uint16]float64{}
			own := [4]float32{ps.Weights[v].X, ps.Weights[v].Y, ps.Weights[v].Z, ps.Weights[v].W}
			for k := range 4 {
				if own[k] > 0 {
					w[ps.Joints[v][k]] += float64(own[k]) * (1 - f)
				}
			}
			mine := map[uint16]float64{}
			sum := 0.0
			for j, x := range bw {
				if _, ok := w[j]; ok || int(j) >= had {
					mine[j] = x
					sum += x
				}
			}
			if sum < 1e-6 {
				continue
			}
			for j, x := range mine {
				w[j] += x / sum * f
			}
			ps.Joints[v], ps.Weights[v] = top4Joints(w)
			n++
		}
	}
	return n
}

// chained reports whether a vertex is weighted to any chain joint.
func chained(skin *scenemodel.Skin, j [4]uint16, w math3d.Vec4) bool {
	ws := [4]float32{w.X, w.Y, w.Z, w.W}
	for k := range 4 {
		if ws[k] > 0 && int(j[k]) < len(skin.Joints) && skin.Joints[j[k]] != nil && rigChainJoint.MatchString(skin.Joints[j[k]].Name) {
			return true
		}
	}
	return false
}

// top4Joints keeps the four heaviest joints of w, ties broken by index, scaled to sum to 1.
func top4Joints(w map[uint16]float64) ([4]uint16, math3d.Vec4) {
	type jw struct {
		j uint16
		w float64
	}
	var all []jw
	for j, x := range w {
		if x > 1e-6 {
			all = append(all, jw{j, x})
		}
	}
	sort.Slice(all, func(a, b int) bool {
		if all[a].w != all[b].w {
			return all[a].w > all[b].w
		}
		return all[a].j < all[b].j
	})
	all = all[:min(4, len(all))]
	sum := 0.0
	for _, x := range all {
		sum += x.w
	}
	var js [4]uint16
	var ws [4]float32
	for k, x := range all {
		js[k], ws[k] = x.j, float32(x.w/sum)
	}
	return js, math3d.Vec4{X: ws[0], Y: ws[1], Z: ws[2], W: ws[3]}
}

// replacedNear is how close to the body a skin vertex of the model must lie to count toward its patch being replaced.
const replacedNear = 0.03

// Skin the replaced patches leave within neckSpill of the body's neck goes: slivers between the neck, the collar and the hair. The face's downward triangles and the hair's skin-coloured ones below the head joint within jawSpill of the neck go too: the generated jaw's underside, which a built face's chin leaves showing as slivers, and skin spilt onto the hair beside the neck.
const (
	neckSpill = 0.04
	jawSpill  = 0.06
	// warmSpill is how much redder than blue a hair texel must be to be skin the texture spilt onto the hair.
	warmSpill = 0.12
)

// underJaw marks the face part's downward-facing triangles, or the hair part's warm ones, below head and within jawSpill of the body's neck, nearest giving a point's distance to the body and the tube it is nearest; nil when there are none.
func underJaw(mp mvPart, nearest func([3]float64) (float64, string), head float64) []bool {
	var out []bool
	found := false
	forTris(mp, func(a, b, c int) {
		p := scale3(add3(add3(mp.world[a], mp.world[b]), mp.world[c]), 1.0/3)
		hit := false
		// Of the face, the underside alone, a triangle facing down; of the hair, what the texture coloured warm as skin.
		n := cross3(sub3(mp.world[b], mp.world[a]), sub3(mp.world[c], mp.world[a]))
		l := vec3Len(n)
		pick := l > 0 && n[1]/l < -0.3
		if mp.kind == "hair" {
			col, ok := texelAt(mp, a, b, c)
			pick = ok && col[0]-col[2] > warmSpill
		}
		if p[1] < head && pick {
			d, tn := nearest(p)
			hit = tn == basebody.TubeNeck && d < jawSpill
		}
		found = found || hit
		out = append(out, hit)
	})
	if !found {
		return nil
	}
	return out
}

// sleeveReach is how far from an arm's bones the clothing counts as its sleeve, and sleeveBin the steps along the arm its extent is read in.
const (
	sleeveReach = 0.05
	sleeveBin   = 0.01
)

// sleeveEnd is how far down one arm, from the shoulder along its bones, its sleeve reaches unbroken.
type sleeveEnd struct {
	bones [3][3]float64
	end   float64
}

// along is p's distance down the arm's bones to its nearest point on them, and its distance from that point.
func (e sleeveEnd) along(p [3]float64) (float64, float64) {
	best, at, s := math.Inf(1), 0.0, 0.0
	for k := range 2 {
		a, b := e.bones[k], e.bones[k+1]
		ab := sub3(b, a)
		l := vec3Len(ab)
		if l < 1e-9 {
			continue
		}
		t := math.Max(0, math.Min(l, dot3(sub3(p, a), ab)/l))
		if d := vec3Len(sub3(p, add3(a, scale3(ab, t/l)))); d < best {
			best, at = d, s+t
		}
		s += l
	}
	return at, best
}

// covers reports whether a triangle lies within the sleeve: all its corners above its end and within sleeveReach of the arm's bones. Skin the generated texture painted on a sleeve's cuff stays there, as clothing, rather than leaving the cuff torn along the colours' edge.
func (e sleeveEnd) covers(ps ...[3]float64) bool {
	if e.end <= 0 {
		return false
	}
	for _, p := range ps {
		if s, d := e.along(p); s >= e.end || d > sleeveReach {
			return false
		}
	}
	return true
}

// sleeveEnds reads each arm's sleeve off the clothing: the run of sleeveBin steps down the arm from the shoulder in which some clothing lies within sleeveReach of its bones, so a bracelet further down is not taken for it.
func sleeveEnds(parts []mvPart, sk *basebody.Skeleton) [2]sleeveEnd {
	var out [2]sleeveEnd
	for k, side := range []string{"Left", "Right"} {
		e := sleeveEnd{bones: [3][3]float64{sk.Pos(side + "UpperArm"), sk.Pos(side + "LowerArm"), sk.Pos(side + "Hand")}}
		bins := map[int]bool{}
		for _, mp := range parts {
			if mp.kind != "cloth" {
				continue
			}
			for _, p := range mp.world {
				if s, d := e.along(p); d <= sleeveReach && s > 0 {
					bins[int(s/sleeveBin)] = true
				}
			}
		}
		n := 0
		for bins[n] {
			n++
		}
		e.end = float64(n) * sleeveBin
		out[k] = e
	}
	return out
}

// replacedSkin marks, by part and triangle, the model's skin the body stands in for: each connected patch of skin triangles, welded by position, most of whose vertices lie within replacedNear of the body and, when the concept's views are given, on the skin either view shows. A patch goes whole, so a generated limb wider than the body's leaves nothing outside it; what stays is skin colour the generated texture spilt onto the hair, a boot or a brooch.
//
// A small piece of the clothing the body's fingers are nearest to all over, within fingerStray, goes too: it is a generated hand's tip the texture coloured as cloth, which would stick out past the body's fingers. tube names the tube of each of the body's surface triangles. kept marks, likewise, the triangles of replaced patches that stay as clothing.
func replacedSkin(parts []mvPart, surf *bodySurface, tube []string, sleeves [2]sleeveEnd, head float64, views []*conceptView) (out, kept [][]bool) {
	out, kept = make([][]bool, len(parts)), make([][]bool, len(parts))
	// nearest is the distance from p to the body and the tube it is nearest.
	nearest := func(p [3]float64) (float64, string) {
		ti, _ := surf.bvh.closest(p, nil)
		if ti < 0 {
			return math.Inf(1), ""
		}
		t := surf.bvh.tris[ti]
		q, _, _ := closestPointOnTri(p, t[0], t[1], t[2])
		return vec3Len(sub3(p, q)), tube[ti]
	}
	for pi, mp := range parts {
		if mp.kind == "cloth" {
			out[pi] = strayFingerTips(mp, surf, func(ti int) bool { return isFingerTube(tube[ti]) })
			continue
		}
		if mp.kind == "face" || mp.kind == "hair" {
			out[pi] = underJaw(mp, nearest, head)
			continue
		}
		if mp.kind != "skin" {
			continue
		}
		weld := weldPoints(mp.world)
		uf := newIntUnionFind(len(mp.world))
		forTris(mp, func(a, b, c int) {
			uf.join(weld[a], weld[b])
			uf.join(weld[a], weld[c])
		})
		total, near, shown := map[int]int{}, map[int]int{}, map[int]int{}
		for v, p := range mp.world {
			r := uf.find(weld[v])
			total[r]++
			if d, _ := surf.at(p); d < replacedNear {
				near[r]++
			}
			for _, cv := range views {
				u, y, _ := cv.fr.pixel(p, 1)
				x, yy := int(u), int(y)
				if x >= 0 && yy >= 0 && x < cv.w && yy < cv.h && cv.skin.Bits[yy*cv.w+x] {
					shown[r]++
					break
				}
			}
		}
		forTris(mp, func(a, b, c int) {
			r := uf.find(weld[a])
			hit := 2*near[r] > total[r] && (views == nil || 2*shown[r] > total[r])
			keep := false
			c3 := scale3(add3(add3(mp.world[a], mp.world[b]), mp.world[c]), 1.0/3)
			d, tn := nearest(c3)
			switch {
			case hit && (sleeves[0].covers(mp.world[a], mp.world[b], mp.world[c]) || sleeves[1].covers(mp.world[a], mp.world[b], mp.world[c])):
				hit, keep = false, true
			case !hit && tn == basebody.TubeNeck && d < neckSpill:
				hit = true
			}
			out[pi] = append(out[pi], hit)
			kept[pi] = append(kept[pi], keep)
		})
	}
	return out, kept
}

// fingerStray is how far past the body's fingers a piece of clothing may reach and still be a generated hand's tip; fingerStrayVerts is the most vertices such a piece has.
const (
	fingerStray      = 0.08
	fingerStrayVerts = 400
)

// strayFingerTips marks the cloth part's triangles in welded pieces of at most fingerStrayVerts vertices whose every vertex lies within fingerStray of the body and nearest one of its fingers, finger marking the body's surface triangles that are, or nil when none is.
func strayFingerTips(mp mvPart, surf *bodySurface, finger func(int) bool) []bool {
	weld := weldPoints(mp.world)
	uf := newIntUnionFind(len(mp.world))
	forTris(mp, func(a, b, c int) {
		uf.join(weld[a], weld[b])
		uf.join(weld[a], weld[c])
	})
	total, off := map[int]int{}, map[int]bool{}
	for v, p := range mp.world {
		r := uf.find(weld[v])
		total[r]++
		if off[r] {
			continue
		}
		ti, _ := surf.bvh.closest(p, nil)
		if ti < 0 || !finger(int(ti)) {
			off[r] = true
			continue
		}
		tr := surf.bvh.tris[ti]
		q, _, _ := closestPointOnTri(p, tr[0], tr[1], tr[2])
		off[r] = vec3Len(sub3(p, q)) > fingerStray
	}
	var out []bool
	found := false
	forTris(mp, func(a, b, c int) {
		r := uf.find(weld[a])
		hit := !off[r] && total[r] <= fingerStrayVerts
		found = found || hit
		out = append(out, hit)
	})
	if !found {
		return nil
	}
	return out
}

// triangleTubes names the tube of each of the body's surface triangles, in Triangles' order.
func triangleTubes(body *basebody.Body, tubes []basebody.Tube) []string {
	var out []string
	for _, ti := range body.QuadTube {
		out = append(out, tubes[ti].Name, tubes[ti].Name)
	}
	return out
}

// isFingerTube reports whether a tube is a finger's or thumb's.
func isFingerTube(n string) bool {
	return !strings.HasPrefix(n, "arm") && !strings.HasPrefix(n, "leg") && !strings.HasPrefix(n, "foot") && n != basebody.TubeTorso && n != basebody.TubeNeck
}

// recolourKept gives the skin triangles kept marks, by part and triangle, the colour of the clothing nearest them: each of their vertices takes the texture coordinate of the nearest point of the clothing, whose texture the toon parts share.
func recolourKept(parts []mvPart, kept [][]bool) {
	type ref struct{ pi, a, b, c int }
	var tris [][3][3]float64
	var refs []ref
	for pi, mp := range parts {
		if mp.kind != "cloth" || len(mp.d.Parts[mp.pi].Mesh.UVs) != len(mp.world) {
			continue
		}
		forTris(mp, func(a, b, c int) {
			tris = append(tris, [3][3]float64{mp.world[a], mp.world[b], mp.world[c]})
			refs = append(refs, ref{pi, a, b, c})
		})
	}
	if len(tris) == 0 {
		return
	}
	bvh := newSurfaceBVH(tris)
	for pi, mp := range parts {
		m := &mp.d.Parts[mp.pi].Mesh
		if kept[pi] == nil || len(m.UVs) != len(mp.world) {
			continue
		}
		t := 0
		forTris(mp, func(a, b, c int) {
			if kept[pi][t] {
				for _, v := range [3]int{a, b, c} {
					ti, _ := bvh.closest(mp.world[v], nil)
					if ti < 0 {
						continue
					}
					tr, r := bvh.tris[ti], refs[ti]
					_, u, w := closestPointOnTri(mp.world[v], tr[0], tr[1], tr[2])
					uv := parts[r.pi].d.Parts[parts[r.pi].pi].Mesh.UVs
					m.UVs[v] = math3d.Vec2{X: uv[r.a].X*float32(1-u-w) + uv[r.b].X*float32(u) + uv[r.c].X*float32(w), Y: uv[r.a].Y*float32(1-u-w) + uv[r.b].Y*float32(u) + uv[r.c].Y*float32(w)}
				}
			}
			t++
		})
	}
}

// removeSkin drops the triangles replaced marks, by part and triangle, and returns how many went.
func removeSkin(parts []mvPart, replaced [][]bool) int {
	n := 0
	for pi, mp := range parts {
		if replaced[pi] == nil {
			continue
		}
		m := &mp.d.Parts[mp.pi].Mesh
		var keep []uint32
		t := 0
		forTris(mp, func(a, b, c int) {
			if replaced[pi][t] {
				n++
			} else {
				keep = append(keep, uint32(a), uint32(b), uint32(c))
			}
			t++
		})
		m.Indices = keep
		if len(keep) == 0 {
			// Gone whole: dropEmptyParts drops it once nothing indexes the drawable's parts.
			m.Positions = nil
		}
		mp.d.Parts[mp.pi].LODs = nil
	}
	return n
}

// dropEmptyParts drops the parts removeSkin left without triangles.
func dropEmptyParts(b *scenemodel.Built) {
	for _, d := range b.Drawables {
		if d == nil {
			continue
		}
		n := len(d.Parts)
		d.Parts = slices.DeleteFunc(d.Parts, func(p scenemodel.Part) bool { return len(p.Mesh.Positions) == 0 })
		b.Meshes -= n - len(d.Parts)
	}
}

// weldPoints maps each point to the first point at its place, to a tenth of a millimetre.
func weldPoints(ps [][3]float64) []int {
	out := make([]int, len(ps))
	seen := map[[3]int64]int{}
	for i, p := range ps {
		k := [3]int64{int64(math.Round(p[0] * 1e4)), int64(math.Round(p[1] * 1e4)), int64(math.Round(p[2] * 1e4))}
		if j, ok := seen[k]; ok {
			out[i] = j
			continue
		}
		seen[k] = i
		out[i] = i
	}
	return out
}

// intUnionFind is a disjoint-set forest over 0..n-1.
type intUnionFind struct{ parent []int }

func newIntUnionFind(n int) *intUnionFind {
	u := &intUnionFind{parent: make([]int, n)}
	for i := range u.parent {
		u.parent[i] = i
	}
	return u
}

func (u *intUnionFind) find(i int) int {
	for u.parent[i] != i {
		u.parent[i] = u.parent[u.parent[i]]
		i = u.parent[i]
	}
	return i
}

func (u *intUnionFind) join(a, b int) {
	ra, rb := u.find(a), u.find(b)
	if ra != rb {
		if ra < rb {
			u.parent[rb] = ra
		} else {
			u.parent[ra] = rb
		}
	}
}

// coveredReach is how far out from the body the clothing that covers it may lie.
const coveredReach = 0.12

// coveredQuads marks the body's quads the opaque clothing hides: every corner's ray out along its normal meets the clothing within coveredReach. A quad next to one that shows stays, so the opening of a sleeve or a boot never shows a gap as the limb turns in it.
func coveredQuads(body *basebody.Body, cover *surfaceBVH) []bool {
	out := make([]bool, len(body.Quads))
	if cover == nil {
		return out
	}
	hidden := make([]bool, len(body.Pos))
	for v, p := range body.Pos {
		n := body.Nrm[v]
		o := add3(p, scale3(n, 1e-4))
		_, hidden[v] = firstHit(cover, o, n, coveredReach)
	}
	for qi, q := range body.Quads {
		out[qi] = hidden[q[0]] && hidden[q[1]] && hidden[q[2]] && hidden[q[3]]
	}
	// Keep a ring of covered quads round every one that shows.
	shows := map[int]bool{}
	for qi, q := range body.Quads {
		if !out[qi] {
			for _, v := range q {
				shows[body.Weld(v)] = true
			}
		}
	}
	for qi, q := range body.Quads {
		if !out[qi] {
			continue
		}
		for _, v := range q {
			if shows[body.Weld(v)] {
				out[qi] = false
				break
			}
		}
	}
	return out
}

// hideShodFeet hides, besides covered, the quads of the body's feet no vertex of which either concept view shows as skin: a shod foot's toes that reach past the shoe's front.
func hideShodFeet(body *basebody.Body, tubes []basebody.Tube, views []*conceptView, covered []bool) {
	if len(views) == 0 {
		return
	}
	bare := func(p [3]float64) bool {
		for _, cv := range views {
			u, y, _ := cv.fr.pixel(p, 1)
			x, yy := int(u), int(y)
			if x >= 0 && yy >= 0 && x < cv.w && yy < cv.h && cv.skin.Bits[yy*cv.w+x] {
				return true
			}
		}
		return false
	}
	for qi, q := range body.Quads {
		if covered[qi] || !strings.HasPrefix(tubes[body.QuadTube[qi]].Name, "foot") {
			continue
		}
		covered[qi] = !bare(body.Pos[q[0]]) && !bare(body.Pos[q[1]]) && !bare(body.Pos[q[2]]) && !bare(body.Pos[q[3]])
	}
}

// skinColour is the model's skin colour, sRGB in 0..1: the median of its skin parts' texels at their triangles' centres, or a pale skin tone when it has none to read.
func skinColour(parts []mvPart) [3]float64 {
	var cs [][3]float64
	for _, mp := range parts {
		if mp.kind != "skin" {
			continue
		}
		p := &mp.d.Parts[mp.pi]
		tex := p.Material.BaseColorTexture
		if tex == nil || tex.Image == nil || len(p.Mesh.UVs) != len(p.Mesh.Positions) {
			continue
		}
		forTris(mp, func(a, b, c int) {
			if col, ok := texelAt(mp, a, b, c); ok {
				cs = append(cs, col)
			}
		})
	}
	if len(cs) < 8 {
		return [3]float64{0.98, 0.86, 0.8}
	}
	var out [3]float64
	for k := range 3 {
		ch := make([]float64, len(cs))
		for i, c := range cs {
			ch[i] = c[k]
		}
		slices.Sort(ch)
		out[k] = ch[len(ch)/2]
	}
	return out
}

// texelAt is the part's base colour texel, sRGB in 0..1, at the centre of the triangle a, b, c, false when it has no texture to read.
func texelAt(mp mvPart, a, b, c int) ([3]float64, bool) {
	p := &mp.d.Parts[mp.pi]
	tex := p.Material.BaseColorTexture
	if tex == nil || tex.Image == nil || len(p.Mesh.UVs) != len(p.Mesh.Positions) {
		return [3]float64{}, false
	}
	bnd := tex.Image.Bounds()
	u := (p.Mesh.UVs[a].X + p.Mesh.UVs[b].X + p.Mesh.UVs[c].X) / 3
	v := (p.Mesh.UVs[a].Y + p.Mesh.UVs[b].Y + p.Mesh.UVs[c].Y) / 3
	x := bnd.Min.X + int(math.Floor(float64(u-float32(math.Floor(float64(u))))*float64(bnd.Dx())))
	y := bnd.Min.Y + int(math.Floor(float64(v-float32(math.Floor(float64(v))))*float64(bnd.Dy())))
	r, g, bb, _ := tex.Image.At(x, y).RGBA()
	return [3]float64{float64(r) / 65535, float64(g) / 65535, float64(bb) / 65535}, true
}

func hexRGB(c [3]float64) string {
	b := func(x float64) int { return int(math.Round(min(max(x, 0), 1) * 255)) }
	return fmt.Sprintf("#%02x%02x%02x", b(c[0]), b(c[1]), b(c[2]))
}

// addBodyDrawable adds the body, less its covered quads, as a drawable beside host's, skinned to host's skin, in a flat skin material with the look of the model's skin, mat.
func addBodyDrawable(b *scenemodel.Built, host *scenemodel.Drawable, body *basebody.Body, infl []basebody.Influence, jointOf []uint16, covered []bool, mat scenemodel.Material, col [3]float64) error {
	parent := host.Node.Parent()
	if parent == nil {
		parent = host.Node
	}
	node := scene3d.NewNode(bodyName)
	if err := parent.AddChild(node); err != nil {
		return err
	}
	inv, ok := node.WorldMatrix().Inverse()
	if !ok {
		return errors.New("template body: the body's node is singular")
	}
	used := make([]int, len(body.Pos))
	for i := range used {
		used[i] = -1
	}
	var mesh render3d.Mesh
	ps := &scenemodel.PartSkin{}
	vert := func(v int) uint32 {
		if used[v] < 0 {
			used[v] = len(mesh.Positions)
			mesh.Positions = append(mesh.Positions, inv.TransformPoint(v32(body.Pos[v])))
			n, _ := normalToWorld(inv, v32(body.Nrm[v]))
			mesh.Normals = append(mesh.Normals, n)
			mesh.UVs = append(mesh.UVs, math3d.Vec2{X: float32(body.UV[v][0]), Y: float32(body.UV[v][1])})
			var j [4]uint16
			var w [4]float32
			for k := range 4 {
				if infl[v].Weights[k] > 0 {
					j[k], w[k] = jointOf[infl[v].Joints[k]], float32(infl[v].Weights[k])
				}
			}
			ps.Joints = append(ps.Joints, j)
			ps.Weights = append(ps.Weights, math3d.Vec4{X: w[0], Y: w[1], Z: w[2], W: w[3]})
		}
		return uint32(used[v])
	}
	for qi, q := range body.Quads {
		if covered[qi] {
			continue
		}
		var tri [][3]int
		if vec3Len(sub3(body.Pos[q[0]], body.Pos[q[2]])) <= vec3Len(sub3(body.Pos[q[1]], body.Pos[q[3]])) {
			tri = [][3]int{{q[0], q[1], q[2]}, {q[0], q[2], q[3]}}
		} else {
			tri = [][3]int{{q[0], q[1], q[3]}, {q[1], q[2], q[3]}}
		}
		for _, t := range tri {
			mesh.Indices = append(mesh.Indices, vert(t[0]), vert(t[1]), vert(t[2]))
		}
	}
	if len(mesh.Indices) == 0 {
		return errors.New("template body: the clothing covers the whole body")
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
	m := mat
	m.Name = bodySkinMaterial
	m.BaseColorTexture = nil
	m.MetallicRoughnessTexture, m.NormalTexture, m.OcclusionTexture = nil, nil, nil
	m.BaseColor = math3d.Vec4{X: float32(srgbToLinear(col[0])), Y: float32(srgbToLinear(col[1])), Z: float32(srgbToLinear(col[2])), W: 1}
	if mat.Shading == scenemodel.MaterialToon {
		l := toonLookOfMaterial(mat)
		l.Part = "skin"
		l.apply(&m)
	}
	dd := &scenemodel.Drawable{Node: node, Object: host.Object, Skin: host.Skin}
	dd.Parts = append(dd.Parts, scenemodel.Part{Mesh: mesh, MeshID: meshID + 1, MaterialID: matID + 1, Skin: ps, Material: m})
	b.Drawables = append(b.Drawables, dd)
	b.Meshes++
	b.Materials++
	return nil
}

// HasTemplateBody reports whether b carries the template body.
func HasTemplateBody(b *scenemodel.Built) bool {
	return slices.ContainsFunc(b.Drawables, isTemplateBody)
}

// isTemplateBody reports whether d is the template body: the drawable AddTemplateBody names, of one untextured part.
func isTemplateBody(d *scenemodel.Drawable) bool {
	return d != nil && d.Node != nil && d.Node.Name == bodyName && len(d.Parts) == 1 && d.Parts[0].Material.BaseColorTexture == nil
}

// SkinJointRests is every joint of b's first skin as a bone at rest: from its place to its first child joint's, or on past its own along its parent's bone when it has none.
func SkinJointRests(b *scenemodel.Built) []AutoRigBone {
	if b == nil || len(b.Skins) == 0 {
		return nil
	}
	sk := b.Skins[0]
	in := map[*scene3d.Node]bool{}
	for _, j := range sk.Joints {
		in[j] = true
	}
	var out []AutoRigBone
	for _, j := range sk.Joints {
		if j == nil {
			continue
		}
		head := j.WorldMatrix().TransformPoint(math3d.Vec3{})
		tail := head
		found := false
		for _, c := range j.Children() {
			if in[c] {
				tail, found = c.WorldMatrix().TransformPoint(math3d.Vec3{}), true
				break
			}
		}
		bn := AutoRigBone{Name: j.Name, Head: vec(head)}
		if p := j.Parent(); p != nil && in[p] {
			bn.Parent = p.Name
			if !found {
				ph := p.WorldMatrix().TransformPoint(math3d.Vec3{})
				d := head.Sub(ph)
				if l := d.Len(); l > 1e-6 {
					tail = head.Add(d.Scale(0.6))
				}
			}
		}
		bn.Tail = vec(tail)
		out = append(out, bn)
	}
	return out
}
