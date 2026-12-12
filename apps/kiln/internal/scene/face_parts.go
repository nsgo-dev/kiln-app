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

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/basebody"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/faceart"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/media"
)

// facePartsName names the drawable AddFaceParts adds, and prefixes its materials.
const facePartsName = "FaceParts"

// facePartsSkin is the material of the head template's skin, the one face part with an outline.
const facePartsSkin = facePartsName + "Skin"

// facePartsSkinFront is the template's skin round the eyes and mouth, drawn without an outline.
const facePartsSkinFront = facePartsName + "SkinFront"

// The joints AddFaceParts adds under the head when the rig has none: the jaw and the eyes, by the names VRM's humanoid bones take.
const (
	jawJoint      = "Jaw"
	rightEyeJoint = "RightEye"
	leftEyeJoint  = "LeftEye"
)

// FacePartsReport is what AddFaceParts did: where it placed the concept's face on the model, how well the concept's head and the model's lined up, and how the model's face was replaced.
type FacePartsReport struct {
	// Frame maps concept pixels to world X and Y: X = Frame[0]*px + Frame[1]*py + Frame[2], Y = Frame[3]*px + Frame[4]*py + Frame[5].
	Frame [6]float64 `json:"frame"`
	// IoU is how much of the concept's head silhouette, down to its chin, and the model's overlap once registered.
	IoU   float64 `json:"iou"`
	Chin  float64 `json:"chin"`
	Crown float64 `json:"crown"`
	// Hairline is the height above which the head template's skin is painted the hair's colour on the forehead.
	Hairline float64 `json:"hairline"`
	// EyeRight, EyeLeft and Mouth are the features' centres seen from the front, in metres.
	EyeRight [2]float64 `json:"eyeRight"`
	EyeLeft  [2]float64 `json:"eyeLeft"`
	Mouth    [2]float64 `json:"mouth"`
	// Removed is how many of the model's face triangles the template replaced, Conformed how many template vertices moved under the hair.
	Removed   int    `json:"removed"`
	Conformed int    `json:"conformed"`
	Triangles int    `json:"triangles"`
	Atlas     string `json:"atlas"`
}

// isFacePartsName reports whether name is one AddFaceParts gives its node.
func isFacePartsName(name string) bool { return name == facePartsName }

// AddFaceParts replaces the model's face with the parts design's: a head template fitted to the model's head, its eyes, lashes, brows and mouth drawn from the concept's front view, concept, as meshes of their own on a crisp atlas, moved by the shapes of sets on themselves alone; blush paints the concept's blush on the skin. The model's hair and body stay; the face triangles the template covers go.
func AddFaceParts(b *scenemodel.Built, concept image.Image, sets []string, blush bool) ([]AddedShape, *FacePartsReport, error) {
	f, err := fitFaceKit(b, concept, blush)
	if err != nil {
		return nil, nil, err
	}
	m, r, cf, fr, kit, rep, chin, hairline, faceIdx, hairIdx, skin := f.m, f.r, f.cf, f.fr, f.kit, f.rep, f.chin, f.hairline, f.faceIdx, f.hairIdx, f.skin
	rest := make([][]faceart.V3, len(kit.Parts))
	for i, p := range kit.Parts {
		rest[i] = p.Pos
	}
	boxes := [][4]float64{eyeRegion(cf, fr), mouthRegion(cf, fr)}
	for i := range m.parts {
		switch i {
		case faceIdx:
			rep.Removed += removeCoveredFace(m.parts[i], m.world[i], kit.Head, chin, boxes, true)
			if HasTemplateBody(b) {
				rep.Removed += removeUnderChin(m.parts[i], m.world[i], kit.Head, chin)
			}
		case hairIdx:
			rep.Removed += removeStrayHair(m.parts[i], m.world[i], partColor(r, hairIdx), kit.Head.Spec.Origin, boxes[0])
		default:
			// The model's split into parts by colour may give the face's edges to the skin: what lies on the template's eyes and mouth goes too.
			rep.Removed += removeCoveredFace(m.parts[i], m.world[i], kit.Head, chin, boxes, false)
		}
	}
	face := m.parts[faceIdx].d.Parts[m.parts[faceIdx].pi].Material
	// The skin colour is read before the face's triangles go, from the raster drawn with them.
	parts, err := addFacePartsDrawable(b, kit, skin, face, r, faceIdx, hairIdx, hairline, boxes)
	if err != nil {
		return nil, nil, err
	}
	for _, p := range parts {
		rep.Triangles += len(p.part.Mesh.Indices) / 3
	}
	rep.Atlas = fmt.Sprintf("%dx%d", faceart.AtlasSize, faceart.AtlasSize)
	shapes := facePartsShapes(kit, rest, parts, sets)
	added, err := AddShapeDeltas(b, shapes, true)
	if err != nil {
		return nil, nil, err
	}
	return added, rep, nil
}

// faceFit is the head template fitted to a model's head and registered to the concept's front view, before anything of the model changes.
type faceFit struct {
	m                *faceMesh
	r                *faceRaster
	cf               *faceart.Face
	fr               faceart.Frame
	kit              *faceart.Kit
	rep              *FacePartsReport
	chin, hairline   float64
	faceIdx, hairIdx int
	// skin is the template's head skin, moved under the model's hair where it pokes through.
	skin []faceart.V3
}

// fitFaceKit registers the concept's front view to the model's head and fits the head template to it, leaving b unchanged.
func fitFaceKit(b *scenemodel.Built, concept image.Image, blush bool) (*faceFit, error) {
	cf, err := faceart.Detect(concept)
	if err != nil {
		return nil, fmt.Errorf("face parts: the concept's face: %w", err)
	}
	cf.Symmetrize()
	cf.LowerBrows()
	cf.RoundInnerCorners()
	if !blush {
		cf.BlushR = 0
	}
	m := restFaceMesh(b)
	hf, err := paintedHead(b, m.world)
	if err != nil {
		return nil, fmt.Errorf("face parts: %w", err)
	}
	hgt := hf.top - hf.neck
	px := hgt / 720
	half := 0.75 * hgt
	top := hf.top + 0.02*hgt
	w, h := int(math.Ceil(2*half/px)), int(math.Ceil((top-hf.neck+rasterBelow*hgt)/px))
	r := newFaceRaster(hf.cx-half, top, px, w, h)
	r.draw(m, hf.neck-rasterBelow*hgt, top, false)
	faceIdx, hairIdx := frontParts(r, hf)
	if faceIdx < 0 {
		return nil, errors.New("face parts: no surface faces forward between the eyes")
	}
	if hairIdx >= 0 {
		cf.TintBrows(partColor(r, hairIdx))
	}
	// The face alone, wherever the hair hides it, for the head's depth.
	only := &faceMesh{parts: []drawablePart{m.parts[faceIdx]}, world: [][][3]float64{m.world[faceIdx]}, normals: [][][3]float64{m.normals[faceIdx]}}
	rf := newFaceRaster(r.x0, r.y0, px, w, h)
	rf.draw(only, hf.neck-rasterBelow*hgt, top, false)
	rep := &FacePartsReport{}
	fr, iou, err := registerConceptHead(r, rf, concept, cf, hf)
	if err != nil {
		return nil, err
	}
	// The silhouettes place the face's height and size; across, the eyes straddle the head joint, as on any character built facing front, however the hair falls to one side.
	mid := (fr.World(cf.Eyes[0].Center())[0] + fr.World(cf.Eyes[1].Center())[0]) / 2
	fr.A[2] += hf.cx - mid
	rep.Frame, rep.IoU = fr.A, round4Topo(iou)
	shape, chin, crown, hairline, err := measureHeadShape(r, rf, fr, cf, hf)
	if err != nil {
		return nil, err
	}
	rep.Chin, rep.Crown, rep.Hairline = r6s(chin), r6s(crown), r6s(hairline)
	kit, err := faceart.NewKit(faceart.KitSpec{Face: cf, Frame: fr, Shape: shape})
	if err != nil {
		return nil, fmt.Errorf("face parts: %w", err)
	}
	if err := kit.Fits(); err != nil {
		return nil, err
	}
	for k, at := range []*[2]float64{&rep.EyeRight, &rep.EyeLeft} {
		c := fr.World(cf.Eyes[k].Center())
		*at = [2]float64{r6s(c[0]), r6s(c[1])}
	}
	mc := fr.World(cf.Mouth.Center)
	rep.Mouth = [2]float64{r6s(mc[0]), r6s(mc[1])}
	skin := slices.Clone(kit.Parts[0].Pos)
	if hairIdx >= 0 {
		rep.Conformed = conformUnderHair(skin, kit.Head.Spec.Origin, m.world[hairIdx], m.parts[hairIdx])
	}
	return &faceFit{m: m, r: r, cf: cf, fr: fr, kit: kit, rep: rep, chin: chin, hairline: hairline, faceIdx: faceIdx, hairIdx: hairIdx, skin: skin}, nil
}

// restFaceMesh is every visible part of b at rest in world space.
func restFaceMesh(b *scenemodel.Built) *faceMesh {
	m := &faceMesh{parts: visibleDrawableParts(b)}
	jms := map[*scenemodel.Skin][]math3d.Mat4{}
	m.world = make([][][3]float64, len(m.parts))
	m.normals = make([][][3]float64, len(m.parts))
	for k, dp := range m.parts {
		p := &dp.d.Parts[dp.pi]
		mv := restVertexMatrices(dp.d, p, jms)
		wp := make([][3]float64, len(p.Mesh.Positions))
		var wn [][3]float64
		if len(p.Mesh.Normals) == len(wp) {
			wn = make([][3]float64, len(wp))
		}
		for v, pos := range p.Mesh.Positions {
			mm := mv(v)
			q := mm.TransformPoint(pos)
			wp[v] = [3]float64{float64(q.X), float64(q.Y), float64(q.Z)}
			if wn != nil {
				n := mm.Mat3().MulVec3(p.Mesh.Normals[v])
				wn[v] = unit3([3]float64{float64(n.X), float64(n.Y), float64(n.Z)})
			}
		}
		m.world[k], m.normals[k] = wp, wn
	}
	return m
}

// frontParts are the parts most often nearest the front between the eyes, the face, and over the crown, the hair; -1 for none.
func frontParts(r *faceRaster, hf headFrame) (face, hair int) {
	count := func(y0, y1 float64) int {
		n := map[int32]int{}
		for y := y0; y < y1; y += r.px {
			for x := hf.cx - 3*r.px; x <= hf.cx+3*r.px; x += r.px {
				if at, ok := r.at(x, y); ok && r.part[at] >= 0 {
					n[r.part[at]]++
				}
			}
		}
		best, bn := -1, 0
		for p, c := range n {
			if c > bn || c == bn && int(p) < best {
				best, bn = int(p), c
			}
		}
		return best
	}
	hgt := hf.top - hf.neck
	face = count(hf.neck+0.3*hgt, hf.neck+0.55*hgt)
	hair = count(hf.top-0.08*hgt, hf.top)
	if hair == face {
		hair = -1
	}
	return face, hair
}

// registerConceptHead lines the concept's head, its figure from the top down to its chin, up with the model's seen from the front, and returns the map from concept pixels to the world.
func registerConceptHead(r, rf *faceRaster, concept image.Image, cf *faceart.Face, hf headFrame) (faceart.Frame, float64, error) {
	mask, _ := media.KeyMask(concept, concept.Bounds(), media.KeyAuto, nil, media.ReferenceBackgroundTolerance)
	media.DropSmallParts(mask, 0.05)
	cb := concept.Bounds()
	cw, ch := cb.Dx(), cb.Dy()
	// The model's chin: down the centre line, where the face's surface steps back to the neck below it.
	col := int((hf.cx - r.x0) / r.px)
	chinRow := -1
	for j := r.h - 2; j > 0; j-- {
		at := j*r.w + col
		if rf.part[at] < 0 || math.IsInf(rf.depth[at], -1) {
			continue
		}
		if chinRow < 0 {
			chinRow = j
		}
		above := rf.depth[at-r.w]
		if !math.IsInf(above, -1) && above-rf.depth[at] > 6*r.px {
			chinRow = j - 1
			break
		}
	}
	topRow := -1
	for j := 0; j < r.h && topRow < 0; j++ {
		for i := range r.w {
			if r.part[j*r.w+i] >= 0 {
				topRow = j
				break
			}
		}
	}
	if chinRow <= topRow || topRow < 0 {
		return faceart.Frame{}, 0, errors.New("face parts: no chin on the model's head")
	}
	ctop, cchin := cf.Top.Y, cf.Chin.Y
	s0 := float64(chinRow-topRow) / (cchin - ctop)
	// initial maps a concept pixel into the raster's pixels, its top and chin on the model's.
	initial := func(p faceart.Pt) (float64, float64) {
		return float64(col) + 0.5 + (p.X-cf.Chin.X)*s0, float64(topRow) + (p.Y-ctop)*s0
	}
	model := make([]bool, r.w*r.h)
	img := make([]bool, r.w*r.h)
	for j := topRow; j <= chinRow; j++ {
		for i := range r.w {
			model[j*r.w+i] = r.part[j*r.w+i] >= 0
			x := int(math.Floor(cf.Chin.X + (float64(i)+0.5-float64(col)-0.5)/s0))
			y := int(math.Floor(ctop + (float64(j)+0.5-float64(topRow))/s0))
			if x >= 0 && y >= 0 && x < cw && y < ch && y <= int(cchin) {
				img[j*r.w+i] = mask.Bits[y*mask.W+x]
			}
		}
	}
	reg, _, iou := registerView(model, img, r.w, r.h, ProjectOptions{}.withDefaults())
	world := func(p faceart.Pt) faceart.V2 {
		x, y := initial(p)
		mx, my := reg.inverse(x, y)
		return faceart.V2{r.x0 + mx*r.px, r.y0 - my*r.px}
	}
	o, ex, ey := world(faceart.Pt{}), world(faceart.Pt{X: 1}), world(faceart.Pt{Y: 1})
	return faceart.Frame{A: [6]float64{ex[0] - o[0], ey[0] - o[0], o[0], ex[1] - o[1], ey[1] - o[1], o[1]}}, iou, nil
}

// measureHeadShape measures the head template's cross-sections off the model's face: its width where the face shows, its depth at the centre line beside the nose, and how flat it is from the depth across it, from the concept's chin up to where the hair covers the face, then a dome closing under the hair at the crown.
// faceStep is the step back in depth between neighbouring pixels that marks the face's edge over something behind it.
const faceStep = 0.012

func measureHeadShape(r, rf *faceRaster, fr faceart.Frame, cf *faceart.Face, hf headFrame) (shape basebody.Shape, chin, crown, hairline float64, err error) {
	chin = fr.World(cf.Chin)[1]
	mouthY := fr.World(cf.Mouth.Center)[1]
	cx := hf.cx
	depth := func(x, y float64) (float64, bool) {
		at, ok := rf.at(x, y)
		if !ok || math.IsInf(rf.depth[at], -1) {
			return 0, false
		}
		return rf.depth[at], true
	}
	var rows []basebody.Row
	const step = 0.003
	var faceTop float64
	for y := chin + step; y < hf.top; y += step {
		// The face's extent across this row, from the centre out.
		// Below the mouth a step back in depth ends it too: there the neck, part of the same mesh, lies behind the jaw's edge.
		jaw := y < mouthY
		edge := func(dir float64) (float64, bool) {
			last, prev := cx, math.NaN()
			for x := cx; ; x += dir * r.px {
				z, ok := depth(x, y)
				if !ok {
					return last, false
				}
				if jaw && !math.IsNaN(prev) && prev-z > faceStep {
					return last, true
				}
				last, prev = x, z
			}
		}
		lo, stepL := edge(-1)
		hi, _ := edge(1)
		hv := max(cx-lo, hi-cx)
		zl, okl := depth(cx-0.012, y)
		zr, okr := depth(cx+0.012, y)
		if hv < 0.015 || !okl || !okr {
			if len(rows) > 3 {
				break
			}
			continue
		}
		front := (zl+zr)/2 + 0.0012
		// Where the face's edge is the model's silhouette, the template keeps to it; under the hair it reaches a little past.
		pad := 0.006
		if at, ok := r.at(lo-2*r.px, y); stepL || ok && math.IsInf(r.depth[at], -1) {
			pad = 0.0005
		}
		hw := hv + pad
		back := front - 2.1*hw
		// The flatness: the exponent that puts the surface at the depth measured 0.6 of the way out.
		n := 2.4
		z6l, ok1 := depth(cx-0.6*hv, y)
		z6r, ok2 := depth(cx+0.6*hv, y)
		if ok1 && ok2 {
			zc, hd := (front+back)/2, (front-back)/2
			dz := min(max(((z6l+z6r)/2-zc)/hd, 0.05), 0.999)
			dx := 0.6 * hv / hw
			lo, hiN := 1.6, 6.0
			for range 40 {
				mid := (lo + hiN) / 2
				if math.Pow(dx, mid)+math.Pow(dz, mid) > 1 {
					lo = mid
				} else {
					hiN = mid
				}
			}
			n = (lo + hiN) / 2
		}
		rows = append(rows, basebody.Row{Y: y, HalfWidth: hw, Front: front, Back: back, N: n})
		faceTop = y
	}
	if len(rows) < 8 {
		return basebody.Shape{}, 0, 0, 0, fmt.Errorf("face parts: the model's face measures only %d rows", len(rows))
	}
	// Smooth the measures over a few rows; a mesh's facets show in them.
	sm := slices.Clone(rows)
	for i := range rows {
		var acc basebody.Row
		nn := 0.0
		for j := max(i-2, 0); j <= min(i+2, len(rows)-1); j++ {
			acc.HalfWidth += rows[j].HalfWidth
			acc.Front += rows[j].Front
			acc.Back += rows[j].Back
			acc.N += rows[j].N
			nn++
		}
		sm[i] = basebody.Row{Y: rows[i].Y, HalfWidth: acc.HalfWidth / nn, Front: acc.Front / nn, Back: acc.Back / nn, N: acc.N / nn}
	}
	rows = sm
	// The chin's tip.
	c0 := rows[0]
	tipZ := c0.Front
	if z, ok := depth(cx, chin+0.001); ok {
		tipZ = z
	}
	rows = append([]basebody.Row{{Y: chin, HalfWidth: 0.004, Front: tipZ, Back: tipZ - 0.03, N: 2}}, rows...)
	// The dome: from the last measured row, closing an ellipse to the crown under the hair.
	last := rows[len(rows)-1]
	crown = hf.top - 0.012
	zc := (last.Front + last.Back) / 2
	for y := faceTop + 0.006; y < crown; y += 0.006 {
		t := (y - faceTop) / (crown - faceTop)
		s := math.Sqrt(max(1-t*t, 0))
		rows = append(rows, basebody.Row{Y: y, HalfWidth: last.HalfWidth * s, Front: zc + (last.Front-zc)*s, Back: zc - (zc-last.Back)*s, N: lerp(last.N, 2, t)})
	}
	rows = append(rows, basebody.Row{Y: crown, HalfWidth: 0.002, Front: zc + 0.002, Back: zc - 0.002, N: 2})
	// The hairline: the higher of the concept's and the highest the model's face shows on the centre line; a model's forehead may belong to its hair part.
	hairline = max(faceTop, fr.World(cf.Hairline)[1])
	for y := faceTop; y < hf.top; y += r.px {
		if _, ok := depth(cx, y); ok {
			hairline = max(hairline, y)
		}
	}
	return basebody.Shape{CX: cx, Rows: rows}, chin, crown, hairline, nil
}

// hairClear is how far under the hair the template's skin stays.
const hairClear = 0.0015

// conformUnderHair pulls every skin vertex that lies outside the hair's inner surface, looking out from origin, back under it, and returns how many moved.
func conformUnderHair(skin []faceart.V3, origin faceart.V3, hair [][3]float64, dp drawablePart) int {
	idx := dp.d.Parts[dp.pi].Mesh.Indices
	type tri struct{ a, b, c [3]float64 }
	var tris []tri
	for t := 0; t+2 < len(idx); t += 3 {
		tris = append(tris, tri{hair[idx[t]], hair[idx[t+1]], hair[idx[t+2]]})
	}
	moved := 0
	for v, p := range skin {
		d := sub3(p, origin)
		dist := norm3(d)
		if dist == 0 {
			continue
		}
		dir := scale3(d, 1/dist)
		best := math.Inf(1)
		for _, t := range tris {
			if h, ok := rayTriangle(origin, dir, t.a, t.b, t.c); ok && h < best {
				best = h
			}
		}
		if best < dist+hairClear {
			skin[v] = add3(origin, scale3(dir, best-hairClear))
			moved++
		}
	}
	return moved
}

// rayTriangle is the distance along the ray from o in unit direction d to triangle abc, Möller and Trumbore's test.
func rayTriangle(o, d, a, b, c [3]float64) (float64, bool) {
	e1, e2 := sub3(b, a), sub3(c, a)
	pv := cross3(d, e2)
	det := dot3(e1, pv)
	if math.Abs(det) < 1e-14 {
		return 0, false
	}
	inv := 1 / det
	tv := sub3(o, a)
	u := dot3(tv, pv) * inv
	if u < 0 || u > 1 {
		return 0, false
	}
	qv := cross3(tv, e1)
	w := dot3(d, qv) * inv
	if w < 0 || u+w > 1 {
		return 0, false
	}
	t := dot3(e2, qv) * inv
	return t, t > 1e-6
}

// faceReach is how far outside the template a face triangle may lie and still be one it replaces.
const faceReach = 0.015

// removeCoveredFace drops the triangles of the model's face part that the head template covers: inside it, or within faceReach of its surface above its chin. The neck under the jaw stays. It returns how many it dropped.
// eyeRegion is the world box, x0, y0, x1, y1, around the concept's eyes and brows, with a margin of a quarter of an eye's width.
func eyeRegion(cf *faceart.Face, fr faceart.Frame) [4]float64 {
	box := [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	grow := func(q faceart.Pt) {
		w := fr.World(q)
		box = [4]float64{min(box[0], w[0]), min(box[1], w[1]), max(box[2], w[0]), max(box[3], w[1])}
	}
	m := 0.0
	for _, e := range cf.Eyes {
		for _, q := range slices.Concat(e.Upper, e.Lower, []faceart.Pt{e.Wing}) {
			grow(q)
		}
		m = max(m, e.Width()*fr.Scale()/4)
	}
	for _, b := range cf.Brows {
		for _, q := range b.Line {
			grow(q)
		}
	}
	return [4]float64{box[0] - m, box[1] - m, box[2] + m, box[3] + m}
}

func removeCoveredFace(dp drawablePart, world [][3]float64, head *basebody.Head, chin float64, boxes [][4]float64, whole bool) int {
	p := &dp.d.Parts[dp.pi]
	o := head.Spec.Origin
	var keep []uint32
	removed := 0
	for t := 0; t+2 < len(p.Mesh.Indices); t += 3 {
		a, b, c := world[p.Mesh.Indices[t]], world[p.Mesh.Indices[t+1]], world[p.Mesh.Indices[t+2]]
		cen := scale3(add3(add3(a, b), c), 1.0/3)
		d := sub3(cen, o)
		dist := norm3(d)
		if dist == 0 {
			keep = append(keep, p.Mesh.Indices[t], p.Mesh.Indices[t+1], p.Mesh.Indices[t+2])
			continue
		}
		s := head.Spec.Shape.Cast(o, scale3(d, 1/dist))
		surf := norm3(sub3(s, o))
		near := dist < surf+faceReach
		gone := whole && (dist < surf || near && cen[1] > chin-0.004)
		// Over the eyes and mouth the template's lids and lips move over whatever the model has there, so none of it stays.
		for _, bx := range boxes {
			if cen[0] > bx[0] && cen[0] < bx[2] && cen[1] > bx[1] && cen[1] < bx[3] && cen[2] > o[2] && (whole || near) {
				gone = true
			}
		}
		if gone {
			removed++
			continue
		}
		keep = append(keep, p.Mesh.Indices[t], p.Mesh.Indices[t+1], p.Mesh.Indices[t+2])
	}
	p.Mesh.Indices = keep
	return removed
}

// underChinReach is how far out from the head template's surface, below the chin, the model's face is the jaw's underside.
const underChinReach = 0.06

// removeUnderChin drops the face's triangles below the chin and within underChinReach of the head template, and returns how many went: the generated jaw's underside and the top of its neck, which the template's chin leaves showing as slivers when a template body's neck stands there.
func removeUnderChin(dp drawablePart, world [][3]float64, head *basebody.Head, chin float64) int {
	p := &dp.d.Parts[dp.pi]
	o := head.Spec.Origin
	var keep []uint32
	removed := 0
	for t := 0; t+2 < len(p.Mesh.Indices); t += 3 {
		a, b, c := world[p.Mesh.Indices[t]], world[p.Mesh.Indices[t+1]], world[p.Mesh.Indices[t+2]]
		cen := scale3(add3(add3(a, b), c), 1.0/3)
		d := sub3(cen, o)
		if dist := norm3(d); dist > 0 && cen[1] < chin {
			if s := head.Spec.Shape.Cast(o, scale3(d, 1/dist)); dist < norm3(sub3(s, o))+underChinReach {
				removed++
				continue
			}
		}
		keep = append(keep, p.Mesh.Indices[t], p.Mesh.Indices[t+1], p.Mesh.Indices[t+2])
	}
	p.Mesh.Indices = keep
	return removed
}

// mouthRegion is the world box, x0, y0, x1, y1, around the concept's mouth, with room for it to open.
func mouthRegion(cf *faceart.Face, fr faceart.Frame) [4]float64 {
	box := [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for _, q := range cf.Mouth.Line {
		w := fr.World(q)
		box = [4]float64{min(box[0], w[0]), min(box[1], w[1]), max(box[2], w[0]), max(box[3], w[1])}
	}
	wd := box[2] - box[0]
	return [4]float64{box[0] - 0.35*wd, box[1] - 0.6*wd, box[2] + 0.35*wd, box[3] + 0.3*wd}
}

// removeStrayHair drops the hair's triangles in front of the eyes whose texels are not the hair's colour, hair: the generated model paints the concept's eyes onto strands that cross them, and the template's eyes move under that paint.
func removeStrayHair(dp drawablePart, world [][3]float64, hair faceart.RGB, o faceart.V3, eyes [4]float64) int {
	p := &dp.d.Parts[dp.pi]
	t := p.Material.BaseColorTexture
	if t == nil || t.Image == nil || len(p.Mesh.UVs) != len(world) {
		return 0
	}
	bd := t.Image.Bounds()
	chroma := func(c [3]float64) [3]float64 {
		m := (c[0] + c[1] + c[2]) / 3
		return [3]float64{c[0] - m, c[1] - m, c[2] - m}
	}
	hc := chroma(hair)
	var keep []uint32
	removed := 0
	for i := 0; i+2 < len(p.Mesh.Indices); i += 3 {
		ia, ib, ic := p.Mesh.Indices[i], p.Mesh.Indices[i+1], p.Mesh.Indices[i+2]
		cen := scale3(add3(add3(world[ia], world[ib]), world[ic]), 1.0/3)
		if cen[0] > eyes[0] && cen[0] < eyes[2] && cen[1] > eyes[1] && cen[1] < eyes[3] && cen[2] > o[2] {
			uv := p.Mesh.UVs[ia].Add(p.Mesh.UVs[ib]).Add(p.Mesh.UVs[ic]).Scale(1.0 / 3)
			u, v := float64(uv.X)-math.Floor(float64(uv.X)), float64(uv.Y)-math.Floor(float64(uv.Y))
			cr, cg, cb, _ := t.Image.At(bd.Min.X+min(int(u*float64(bd.Dx())), bd.Dx()-1), bd.Min.Y+min(int(v*float64(bd.Dy())), bd.Dy()-1)).RGBA()
			c := [3]float64{float64(cr) / 65535, float64(cg) / 65535, float64(cb) / 65535}
			cc := chroma(c)
			d := max(math.Abs(cc[0]-hc[0]), math.Abs(cc[1]-hc[1]), math.Abs(cc[2]-hc[2]))
			if d > strayChroma || 0.299*c[0]+0.587*c[1]+0.114*c[2] < 0.25 {
				removed++
				continue
			}
		}
		keep = append(keep, ia, ib, ic)
	}
	p.Mesh.Indices = keep
	return removed
}

// strayChroma is how far a hair texel's chroma may stray from the hair's before removeStrayHair takes it for painted face.
const strayChroma = 0.08

// facePart is one part of the FaceParts drawable: the kit parts it merges, each from offset on.
type facePart struct {
	part   *scenemodel.Part
	kit    []int
	offset []int
	// verts are the kit part's vertices the part holds, in order, nil for all of them.
	verts [][]int
}

// addFacePartsDrawable adds the kit to b as the FaceParts drawable, a part per layer, skinned to the head, jaw and eye joints it adds under the head joint, and returns its parts.
func addFacePartsDrawable(b *scenemodel.Built, kit *faceart.Kit, skin []faceart.V3, face scenemodel.Material, r *faceRaster, faceIdx, hairIdx int, hairline float64, boxes [][4]float64) ([]facePart, error) {
	var body *scenemodel.Drawable
	head := -1
	for _, dr := range b.Drawables {
		if dr == nil || dr.Node == nil || !nodeChainVisible(dr.Node) || dr.Skin == nil {
			continue
		}
		for ji, j := range dr.Skin.Joints {
			if j != nil && j.Name == "Head" {
				body, head = dr, ji
				break
			}
		}
		if head >= 0 {
			break
		}
	}
	if body == nil {
		return nil, errors.New("face parts: the model has no Head joint; rig it first")
	}
	sk := body.Skin
	headNode := sk.Joints[head]
	toBind := headNode.WorldMatrix()
	if head < len(sk.InverseBind) {
		toBind = toBind.Mul(sk.InverseBind[head])
	}
	inv, ok := toBind.Inverse()
	if !ok {
		return nil, errors.New("face parts: the head's rest transform is singular")
	}
	headInv, ok := headNode.WorldMatrix().Inverse()
	if !ok {
		return nil, errors.New("face parts: the head joint's transform is singular")
	}
	// The joints: found by name, or added under the head at the template's jaw pivot and eyeball centres.
	joint := func(name string, at faceart.V3) (int, error) {
		for ji, j := range sk.Joints {
			if j != nil && j.Name == name {
				return ji, nil
			}
		}
		n := scene3d.NewNode(name)
		n.SetPosition(headInv.TransformPoint(v32(at)))
		if err := headNode.AddChild(n); err != nil {
			return 0, err
		}
		jw, ok := n.WorldMatrix().Inverse()
		if !ok {
			return 0, fmt.Errorf("face parts: the %s joint's transform is singular", name)
		}
		for len(sk.InverseBind) < len(sk.Joints) {
			sk.InverseBind = append(sk.InverseBind, math3d.Mat4Identity())
		}
		sk.Joints = append(sk.Joints, n)
		// Bound as the head is, so the parts lie at rest where the head's own vertices do.
		sk.InverseBind = append(sk.InverseBind, jw.Mul(toBind))
		return len(sk.Joints) - 1, nil
	}
	var bones [4]int
	var err error
	bones[faceart.BoneHead] = head
	if bones[faceart.BoneJaw], err = joint(jawJoint, kit.Head.JawPivot); err != nil {
		return nil, err
	}
	if bones[faceart.BoneEyeRight], err = joint(rightEyeJoint, kit.Head.EyeCenter[0]); err != nil {
		return nil, err
	}
	if bones[faceart.BoneEyeLeft], err = joint(leftEyeJoint, kit.Head.EyeCenter[1]); err != nil {
		return nil, err
	}
	parent := body.Node.Parent()
	if parent == nil {
		parent = body.Node
	}
	node := scene3d.NewNode(facePartsName)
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
	// The textures: the atlas, and the skin painted the face's colour, read off the model's face between the eyes.
	atlas := &scenemodel.Texture{Name: facePartsName + "_atlas", Image: kit.Atlas(), Sampler: render3d.SamplerLinearClamp()}
	skinColor := faceSkinColor(r, faceIdx, kit)
	hair := skinColor
	if hairIdx >= 0 {
		hair = partColor(r, hairIdx)
	}
	// A template body takes the face's skin colour, so the neck meets the jaw without a seam.
	for _, dr := range b.Drawables {
		if !isTemplateBody(dr) {
			continue
		}
		for i := range dr.Parts {
			dr.Parts[i].Material.BaseColor = math3d.Vec4{X: float32(srgbToLinear(skinColor[0])), Y: float32(srgbToLinear(skinColor[1])), Z: float32(srgbToLinear(skinColor[2])), W: 1}
		}
	}
	skinTex := &scenemodel.Texture{Name: facePartsName + "_skin", Image: kit.SkinTexture(skinColor, hair, hairline, 1024), Sampler: render3d.SamplerLinearClamp()}
	look := ToonLook{}
	toon := face.Shading == scenemodel.MaterialToon
	if toon {
		look = toonLookOfMaterial(face)
		look.Part = "face"
	}
	// The skin round the eyes and mouth draws without an outline: its lids and lips fold as they move, and an outline would ink every fold.
	skinRest := kit.Parts[0].Pos
	inFront := func(t [3]int) bool {
		c := scale3(add3(add3(skinRest[t[0]], skinRest[t[1]]), skinRest[t[2]]), 1.0/3)
		for _, bx := range boxes {
			if c[0] > bx[0] && c[0] < bx[2] && c[1] > bx[1] && c[1] < bx[3] && c[2] > kit.Head.Spec.Origin[2] {
				return true
			}
		}
		return false
	}
	layers := []struct {
		name  string
		layer faceart.Layer
		tex   *scenemodel.Texture
		alpha render3d.AlphaMode
		front bool
	}{
		{facePartsSkin, faceart.LayerSkin, skinTex, render3d.AlphaOpaque, false},
		{facePartsSkinFront, faceart.LayerSkin, skinTex, render3d.AlphaOpaque, true},
		{facePartsName + "Cavity", faceart.LayerCavity, atlas, render3d.AlphaOpaque, false},
		{facePartsName + "White", faceart.LayerWhite, atlas, render3d.AlphaOpaque, false},
		{facePartsName + "Iris", faceart.LayerIris, atlas, render3d.AlphaBlend, false},
		{facePartsName + "Mouth", faceart.LayerMouth, atlas, render3d.AlphaBlend, false},
		{facePartsName + "Lines", faceart.LayerLines, atlas, render3d.AlphaBlend, false},
	}
	dd := &scenemodel.Drawable{Node: node, Object: body.Object, Skin: sk}
	var out []facePart
	for _, l := range layers {
		fp := facePart{}
		var mesh render3d.Mesh
		ps := &scenemodel.PartSkin{}
		for ki, kp := range kit.Parts {
			if kp.Layer != l.layer {
				continue
			}
			base := len(mesh.Positions)
			pos := kp.Pos
			if ki == 0 {
				pos = skin
			}
			// The skin is split in two by its triangles; each half keeps the vertices its triangles use.
			tris := kp.Tris
			var verts []int
			if kp.Layer == faceart.LayerSkin {
				tris = nil
				for _, t := range kp.Tris {
					if inFront(t) == l.front {
						tris = append(tris, t)
					}
				}
				at := make([]int, len(pos))
				for i := range at {
					at[i] = -1
				}
				for i, t := range tris {
					for c, v := range t {
						if at[v] < 0 {
							at[v] = len(verts)
							verts = append(verts, v)
						}
						t[c] = at[v]
					}
					tris[i] = t
				}
			} else {
				for v := range pos {
					verts = append(verts, v)
				}
			}
			if len(tris) == 0 {
				continue
			}
			fp.kit = append(fp.kit, ki)
			fp.offset = append(fp.offset, base)
			fp.verts = append(fp.verts, verts)
			for _, v := range verts {
				q := pos[v]
				mesh.Positions = append(mesh.Positions, inv.TransformPoint(v32(q)))
				n, _ := normalToWorld(inv, math3d.Vec3{X: float32(kp.Nrm[v][0]), Y: float32(kp.Nrm[v][1]), Z: float32(kp.Nrm[v][2])})
				mesh.Normals = append(mesh.Normals, n)
				mesh.UVs = append(mesh.UVs, math3d.Vec2{X: float32(kp.UV[v][0]), Y: float32(kp.UV[v][1])})
				bw := kp.Weights[v]
				ps.Joints = append(ps.Joints, [4]uint16{uint16(bones[kp.Bones[v][0]]), uint16(bones[kp.Bones[v][1]])})
				ps.Weights = append(ps.Weights, math3d.Vec4{X: float32(bw[0]), Y: float32(bw[1])})
			}
			for _, t := range tris {
				mesh.Indices = append(mesh.Indices, uint32(base+t[0]), uint32(base+t[1]), uint32(base+t[2]))
			}
		}
		if len(mesh.Positions) == 0 {
			continue
		}
		meshID++
		matID++
		mat := scenemodel.Material{Name: l.name, BaseColor: math3d.Vec4{X: 1, Y: 1, Z: 1, W: 1}, BaseColorTexture: l.tex, Roughness: 1, AlphaMode: l.alpha, DoubleSided: l.name != facePartsSkin}
		if toon {
			ll := look
			if l.name != facePartsSkin {
				ll.Outline = nil
			}
			ll.apply(&mat)
		}
		dd.Parts = append(dd.Parts, scenemodel.Part{Mesh: mesh, MeshID: meshID, MaterialID: matID, Skin: ps, Material: mat})
		out = append(out, fp)
	}
	for i := range out {
		out[i].part = &dd.Parts[i]
	}
	b.Drawables = append(b.Drawables, dd)
	b.Meshes += len(dd.Parts)
	b.Materials += len(dd.Parts)
	return out, nil
}

func v32(p [3]float64) math3d.Vec3 {
	return math3d.Vec3{X: float32(p[0]), Y: float32(p[1]), Z: float32(p[2])}
}

// partColor is the median colour of the raster's pixels part draws.
func partColor(r *faceRaster, part int) faceart.RGB {
	var cs [][3]float64
	for at, p := range r.part {
		if int(p) == part {
			cs = append(cs, r.col[at])
		}
	}
	return medianRGB(cs)
}

func medianRGB(cs [][3]float64) faceart.RGB {
	var out faceart.RGB
	if len(cs) == 0 {
		return out
	}
	for c := range 3 {
		vals := make([]float64, len(cs))
		for i, v := range cs {
			vals[i] = v[c]
		}
		slices.Sort(vals)
		out[c] = vals[len(vals)/2]
	}
	return out
}

// faceSkinColor is the colour of the model's face where nothing is painted on it, between the nose and the mouth: the median of its texels there as the front raster r read them, or the concept's skin when that is not the model's face.
func faceSkinColor(r *faceRaster, faceIdx int, kit *faceart.Kit) faceart.RGB {
	f, fr := kit.Face, kit.Frame
	nose, mouth := fr.World(f.Nose), fr.World(f.Mouth.Center)
	var cs [][3]float64
	for y := mouth[1] + 0.3*(nose[1]-mouth[1]); y < mouth[1]+0.7*(nose[1]-mouth[1]); y += r.px {
		for x := nose[0] - 0.008; x <= nose[0]+0.008; x += r.px {
			if at, ok := r.at(x, y); ok && int(r.part[at]) == faceIdx {
				cs = append(cs, r.col[at])
			}
		}
	}
	if len(cs) < 10 {
		return f.Skin
	}
	return medianRGB(cs)
}

// facePartsShapes are the shapes of sets on the kit: each a state of the kit's, its parts' moves from rest; the model's other parts stay.
func facePartsShapes(kit *faceart.Kit, rest [][]faceart.V3, parts []facePart, sets []string) []ShapeDelta {
	still := func([3]float64) [3]float64 { return [3]float64{} }
	deltas := func(st faceart.State, side float64) map[*scenemodel.Part][][3]float64 {
		posed := kit.Posed(st)
		mx := kit.Frame.World(kit.Face.Mouth.Center)[0]
		hw := 0.5 * math.Abs(kit.Frame.World(kit.Face.Mouth.Line[len(kit.Face.Mouth.Line)-1])[0]-kit.Frame.World(kit.Face.Mouth.Line[0])[0])
		out := map[*scenemodel.Part][][3]float64{}
		for _, fp := range parts {
			n := len(fp.part.Mesh.Positions)
			d := make([][3]float64, n)
			for i, ki := range fp.kit {
				for j, v := range fp.verts[i] {
					dv := sub3(posed[ki][v], rest[ki][v])
					// A shape for one side of the mouth moves that side alone.
					if side != 0 {
						dv = scale3(dv, smoothstep(-0.35*hw, 0.35*hw, side*(rest[ki][v][0]-mx)))
					}
					d[fp.offset[i]+j] = dv
				}
			}
			out[fp.part] = d
		}
		return out
	}
	shape := func(name string, st faceart.State, side float64) ShapeDelta {
		return ShapeDelta{Name: name, Delta: still, Exact: deltas(st, side)}
	}
	var out []ShapeDelta
	for _, set := range sets {
		switch set {
		case "vrm":
			exprs := vrmExpressions()
			for _, name := range VRMShapeNames {
				out = append(out, shape(name, kitState(exprs[name]), 0))
			}
			out = append(out, shape("neutral", faceart.State{Mouth: faceart.MouthShape{Width: 1}}, 0))
		case "arkit":
			for _, name := range ARKitShapeNames {
				st, side, ok := arkitDecal(name)
				if !ok {
					out = append(out, ShapeDelta{Name: name, Delta: still})
					continue
				}
				out = append(out, shape(name, kitState(st), side))
			}
		case "visemes":
			for _, name := range VisemeShapeNames {
				sum := map[*scenemodel.Part][][3]float64{}
				for _, c := range visemeMix[name] {
					st, side, ok := arkitDecal(c.shape)
					if !ok {
						continue
					}
					for p, d := range deltas(kitState(st), side) {
						if sum[p] == nil {
							sum[p] = make([][3]float64, len(d))
						}
						for v := range d {
							sum[p][v] = add3(sum[p][v], scale3(d[v], c.w))
						}
					}
				}
				out = append(out, ShapeDelta{Name: name, Delta: still, Exact: sum})
			}
		}
	}
	return out
}

// kitState is decal state st as the kit's: the same lids, mouth, look and brows, which the vrm, ARKit and viseme tables give.
func kitState(st decalState) faceart.State {
	var out faceart.State
	for k := range 2 {
		l := st.lids[k]
		out.Lids[k] = faceart.Lids{Close: l.close, Lower: l.lower, At: l.at, Arc: l.arc, Tilt: l.tilt}
	}
	if st.mouth != (mouthState{}) {
		m := st.mouth
		out.Mouth = faceart.MouthShape{Up: m.up, Down: m.down, Width: m.width, Lift: m.lift}
	}
	out.Look, out.Iris, out.Brows = st.look, st.iris, st.brows
	return out
}

// HasFaceParts reports whether b carries a FaceParts drawable.
func HasFaceParts(b *scenemodel.Built) bool {
	for _, d := range b.Drawables {
		if d != nil && d.Node != nil && strings.HasPrefix(d.Node.Name, facePartsName) {
			return true
		}
	}
	return false
}

// isCodeFaceName reports whether name is a node of a face made in code, face decals or face parts, which every LOD level draws whole with all its shapes.
func isCodeFaceName(name string) bool { return isFaceDecalsName(name) || isFacePartsName(name) }

// isCodeFaceMaterial reports whether a material named name lies on such a face without an outline of its own: the face decals' and the face parts' but the skin's.
func isCodeFaceMaterial(name string) bool {
	return strings.HasPrefix(name, faceDecalsName) || strings.HasPrefix(name, facePartsName) && name != facePartsSkin
}
