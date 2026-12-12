package scene

import (
	"fmt"
	"image"
	"image/draw"
	"math"
	"slices"

	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/scenemodel"
)

// Toon parts, in the order ToonCharacter numbers them.
const (
	toonCloth = iota
	toonSkin
	toonFace
	toonHair
	toonPartCount
)

var toonPartNames = [toonPartCount]string{"cloth", "skin", "face", "hair"}

// toonPresets are the looks of the parts. Skin and face shadows are warm, the skin's a pale rose rather than peach, since a generator's albedo is already orange where the skin turns from its light and a peach shadow would deepen it to tan; and the face's darkest band starts past the terminator, so the face is mostly lit and its shadow is a soft blush rather than a grey patch; hair and cloth shadows are cool, as anime colour scripts paint them. Outline colours are filled in from each part's own colour.
//
// Each part has a row of the model's ramp, the same two bands with, on skin and face, a warmer band just short of the terminator where light scattered under the skin reddens it, and a rim tinted as the part is lit: cool on hair and cloth, warm on skin. The hair's outline thins toward the strands' ends and the face's thickens under the chin (toonOutlineAlpha).
var toonPresets = [toonPartCount]ToonLook{
	toonCloth: {
		Toon: ToonBands{Bands: 2, Smoothness: 0.06, Threshold: 0.05, ShadowColor: "#b8a6d0", Rim: 0.15}, Outline: &ToonOutline{Width: 1.5},
		Ramp:     &ToonRamp{Row: toonCloth, Stops: []ToonRampStop{{At: -1, Color: "#b8a6d0"}, {At: 0.05, Color: "#ffffff"}}},
		RimColor: "#e6ecff",
	},
	toonSkin: {
		Toon: ToonBands{Bands: 2, Smoothness: 0.08, Threshold: 0, ShadowColor: "#e2c4d4", Rim: 0.1}, Outline: &ToonOutline{Width: 1.2},
		Ramp:     &ToonRamp{Row: toonSkin, Stops: []ToonRampStop{{At: -1, Color: "#e2c4d4"}, {At: -0.06, Color: "#f4c6bc"}, {At: 0, Color: "#ffffff"}}},
		RimColor: "#ffe6dc",
	},
	toonFace: {
		Toon: ToonBands{Bands: 2, Smoothness: 0.1, Threshold: -0.3, ShadowColor: "#f2cbbf", Rim: 0.05}, Outline: &ToonOutline{Width: 0.7},
		Ramp:        &ToonRamp{Row: toonFace, Stops: []ToonRampStop{{At: -1, Color: "#f2cbbf"}, {At: -0.36, Color: "#f8c8bc"}, {At: -0.3, Color: "#ffffff"}}},
		RimColor:    "#ffe8e0",
		OutlineMask: &ToonOutlineMask{Max: toonChinOutline},
	},
	toonHair: {
		Toon: ToonBands{Bands: 2, Smoothness: 0.05, Threshold: 0.05, ShadowColor: "#a9b2dc", Rim: 0.2}, Outline: &ToonOutline{Width: 1.6},
		Ramp:        &ToonRamp{Row: toonHair, Stops: []ToonRampStop{{At: -1, Color: "#a9b2dc"}, {At: 0.05, Color: "#ffffff"}}},
		RimColor:    "#dcf0ff",
		OutlineMask: &ToonOutlineMask{Max: 1},
	},
}

// Outline mask shapes: the face's outline under the chin is toonChinOutline times its width, fading to its width over the lower toonChinReach of the face below its centre; the hair's thins to toonHairTipOutline of its width over the lowest toonHairTipReach of the hair's height; the face's painted lines darker than toonInkLuma, lashes and brows, draw none.
const (
	toonChinOutline    = 1.4
	toonChinReach      = 0.35
	toonHairTipOutline = 0.35
	toonHairTipReach   = 0.4
	toonInkLuma        = 0.3
)

// toonDebugColors are the flat sRGB colours ToonOptions.Debug paints the parts.
var toonDebugColors = [toonPartCount][3]float32{
	toonCloth: {0.35, 0.55, 0.95},
	toonSkin:  {0.95, 0.65, 0.45},
	toonFace:  {0.95, 0.3, 0.45},
	toonHair:  {0.3, 0.85, 0.45},
}

// ToonOptions selects what ToonCharacter does besides splitting the parts.
type ToonOptions struct {
	// Face is the share, 0 to 1, by which the face's normals turn toward those of an ellipsoid around the head, so cel bands cross the face as they cross a ball, without the shadows of the nose, lips and cheeks, and the inverted-hull outline does not trace them.
	Face float32
	// Ring is the strength, 0 to 1, of the hair's angel ring: a cel highlight the toon shader draws as a band across the strands, which rings the crown and slides along the hair as the view and the light move.
	Ring float32
	// Lines is the strength, 0 to 1, of the ink painted into the clothes' base colour texture along creases.
	Lines float32
	// Flat is the share, 0 to 1, by which the base colour texture moves to flat cel colours: the painted lighting divided out, then a few flat colours per region of each part (flattenToonTextures).
	Flat float32
	// Debug paints each part a flat colour instead of its texture, to check the split.
	Debug bool
}

// ToonPartReport is one part ToonCharacter made.
type ToonPartReport struct {
	Part      string   `json:"part"`
	Material  string   `json:"material"`
	Triangles int      `json:"triangles"`
	Look      ToonLook `json:"look"`
	// Colors are the part's flat cel colours, as #rrggbb.
	Colors []string `json:"colors,omitempty"`
}

// ToonHead is the head ToonCharacter found, in rest world coordinates.
type ToonHead struct {
	Center [3]float32 `json:"center"`
	Radii  [3]float32 `json:"radii"`
	// Facing is the horizontal direction the face looks.
	Facing [3]float32 `json:"facing"`
	ChinY  float32    `json:"chinY"`
	NeckY  float32    `json:"neckY"`
}

// ToonReport is what ToonCharacter did.
type ToonReport struct {
	Parts        []ToonPartReport `json:"parts"`
	Head         *ToonHead        `json:"head,omitempty"`
	FaceVertices int              `json:"faceVertices,omitempty"`
	LineTexels   int              `json:"lineTexels,omitempty"`
	MouthTexels  int              `json:"mouthTexels,omitempty"`
}

// toonSrc is one part of b ToonCharacter splits, with its vertices at their rest world placement.
type toonSrc struct {
	d    *scenemodel.Drawable
	pi   int
	wpos []math3d.Vec3
	wnrm []math3d.Vec3
	// inv takes a world direction back to the part's own space, one per vertex.
	inv []math3d.Mat4
	// tex is the base colour texture's image as NRGBA, or nil.
	tex *image.NRGBA
	// factor is the base colour factor in sRGB.
	factor [3]float32
	tri0   int
}

// toonTri is one triangle of the model.
type toonTri struct {
	src      int
	v        [3]uint32
	centroid math3d.Vec3
	// normal is the triangle's unit geometric normal.
	normal math3d.Vec3
	color  [3]float32
	area   float32
	part   uint8
}

// ToonCharacter splits the visible meshes of b, an upright character from an image-to-3D generator with one material over a texture atlas, into face, skin, hair and cloth parts by the colours of their texture and the head it finds, gives each a material of its own carrying its ToonLook, keeps the hair opaque, turns the face normals toward a head ellipsoid (opts.Face), gives the hair a strand highlight for its angel ring (opts.Ring) and paints crease ink into the clothes (opts.Lines). It returns the looks by the MaterialID of the parts that draw them, for EncodeGLBToon. Parts with morph targets or levels of detail are refused, as their targets and levels cannot follow the split.
func ToonCharacter(b *scenemodel.Built, opts ToonOptions) (ToonReport, map[uint32]ToonLook, error) {
	var rep ToonReport
	if b == nil {
		return rep, nil, fmt.Errorf("toon: nil scene")
	}
	opts.Face, opts.Ring, opts.Lines, opts.Flat = clamp32(opts.Face, 0, 1), clamp32(opts.Ring, 0, 1), clamp32(opts.Lines, 0, 1), clamp32(opts.Flat, 0, 1)

	srcIdx := map[*scenemodel.Part]int{}
	var srcs []toonSrc
	texCache := map[*scenemodel.Texture]*image.NRGBA{}
	for _, d := range b.Drawables {
		if d == nil || d.Node == nil || !nodeChainVisible(d.Node) {
			continue
		}
		for pi := range d.Parts {
			p := &d.Parts[pi]
			if len(p.Mesh.Positions) == 0 {
				continue
			}
			if len(d.MorphTargetNames()) > 0 {
				return rep, nil, &MeshModifierError{Object: d.Object, Part: pi, Modifier: "-toon", Msg: "the part has morph targets, which cannot follow it into the parts it splits into; run -toon before adding them"}
			}
			if len(p.LODs) > 0 {
				return rep, nil, &MeshModifierError{Object: d.Object, Part: pi, Modifier: "-toon", Msg: "the part has levels of detail, which cannot follow it into the parts it splits into; run -toon on the finest level and -lods with it"}
			}
			if len(p.Mesh.Indices) == 0 {
				p.Mesh.Indices = make([]uint32, len(p.Mesh.Positions))
				for i := range p.Mesh.Indices {
					p.Mesh.Indices[i] = uint32(i)
				}
			}
			if len(p.Mesh.Normals) != len(p.Mesh.Positions) {
				p.Mesh.Normals = toonVertexNormals(p.Mesh.Positions, p.Mesh.Indices)
			}
			s := toonSrc{d: d, pi: pi, factor: linearToSRGB3(p.Material.BaseColor)}
			if t := p.Material.BaseColorTexture; t != nil && t.Image != nil {
				img, ok := texCache[t]
				if !ok {
					img = toNRGBA(t.Image)
					texCache[t] = img
				}
				s.tex = img
			}
			n := len(p.Mesh.Positions)
			s.wpos, s.wnrm, s.inv = make([]math3d.Vec3, n), make([]math3d.Vec3, n), make([]math3d.Mat4, n)
			srcIdx[p] = len(srcs)
			srcs = append(srcs, s)
		}
	}
	if len(srcs) == 0 {
		return rep, nil, fmt.Errorf("toon: the scene draws no mesh")
	}
	forEachRestWorldVertex(b, func(d *scenemodel.Drawable, pi, v int, wp math3d.Vec3, m math3d.Mat4) {
		si, ok := srcIdx[&d.Parts[pi]]
		if !ok {
			return
		}
		s := &srcs[si]
		s.wpos[v] = wp
		s.wnrm[v] = normalize3(m.TransformDir(d.Parts[pi].Mesh.Normals[v]))
		inv, ok := m.Inverse()
		if !ok {
			inv = math3d.Mat4Identity()
		}
		s.inv[v] = inv
	})

	// Triangles, their colours and the welded vertices that join them across UV seams and parts.
	var tris []toonTri
	for si := range srcs {
		s := &srcs[si]
		p := &s.d.Parts[s.pi]
		s.tri0 = len(tris)
		idx := p.Mesh.Indices
		for t := 0; t+2 < len(idx); t += 3 {
			v := [3]uint32{idx[t], idx[t+1], idx[t+2]}
			a, bb, c := s.wpos[v[0]], s.wpos[v[1]], s.wpos[v[2]]
			cr := bb.Sub(a).Cross(c.Sub(a))
			tri := toonTri{src: si, v: v, centroid: a.Add(bb).Add(c).Scale(1.0 / 3), normal: normalize3(cr), area: cr.Len() / 2}
			tri.color = s.triColor(p.Mesh.UVs, v)
			tris = append(tris, tri)
		}
	}
	weld, nWeld := weldToonVertices(srcs)
	triWeld := func(t int) [3]int32 {
		tr := &tris[t]
		w := weld[tr.src]
		return [3]int32{w[tr.v[0]], w[tr.v[1]], w[tr.v[2]]}
	}

	box, ok := RestWorldBounds(b)
	if !ok || box.Max.Y <= box.Min.Y {
		return rep, nil, fmt.Errorf("toon: the model has no height")
	}
	head, skin := findToonHead(tris, box)
	rep.Head = &ToonHead{
		Center: [3]float32{head.center.X, head.center.Y, head.center.Z},
		Radii:  [3]float32{head.radii.X, head.radii.Y, head.radii.Z},
		Facing: [3]float32{head.facing.X, head.facing.Y, head.facing.Z},
		ChinY:  head.chinY,
		NeckY:  head.neckY,
	}
	classifyToonParts(tris, skin, head, box, nWeld, triWeld)

	// Face normals, per source vertex a face triangle uses.
	faceNormals := make([][]math3d.Vec3, len(srcs))
	if opts.Face > 0 {
		for t := range tris {
			tr := &tris[t]
			if tr.part != toonFace {
				continue
			}
			s := &srcs[tr.src]
			if faceNormals[tr.src] == nil {
				faceNormals[tr.src] = make([]math3d.Vec3, len(s.wpos))
			}
			for _, v := range tr.v {
				if faceNormals[tr.src][v] != (math3d.Vec3{}) {
					continue
				}
				wn := head.faceNormal(s.wpos[v], s.wnrm[v], opts.Face)
				faceNormals[tr.src][v] = normalize3(s.inv[v].TransformDir(wn))
				rep.FaceVertices++
			}
		}
	}

	// Flat cel colours, which the paint below then reads.
	var flatColors [toonPartCount][]string
	flattened := map[*scenemodel.Texture]bool{}
	if opts.Flat > 0 && !opts.Debug {
		var flat map[*image.NRGBA]*image.NRGBA
		flat, flatColors = flattenToonTextures(srcs, tris, opts.Flat)
		for si := range srcs {
			if f, ok := flat[srcs[si].tex]; ok {
				srcs[si].tex = f
			}
		}
		for t, img := range texCache {
			if f, ok := flat[img]; ok {
				texCache[t], flattened[t] = f, true
			}
		}
	}

	// Texture paint: crease ink into cloth texels and the mouth into face texels, read from the original images and written to copies, so texels two triangles share are painted once.
	painted := map[*image.NRGBA]*image.NRGBA{}
	copyOf := func(img *image.NRGBA) *image.NRGBA {
		if c, ok := painted[img]; ok {
			return c
		}
		c := image.NewNRGBA(img.Bounds())
		copy(c.Pix, img.Pix)
		painted[img] = c
		return c
	}
	var crease []float32
	if (opts.Lines > 0 || opts.Face > 0) && !opts.Debug {
		crease = creaseField(srcs, tris, weld, nWeld, triWeld, box.Max.Y-box.Min.Y)
	}
	// The mouth: turning the face's normals toward the ellipsoid takes away the shading that drew the groove of the lips, so the groove is inked into the face's base colour as the line an anime face draws, in proportion to opts.Face.
	if opts.Face > 0 && !opts.Debug {
		right := normalize3(math3d.Vec3{Y: 1}.Cross(head.facing))
		for t := range tris {
			tr := &tris[t]
			s := &srcs[tr.src]
			if tr.part != toonFace || s.tex == nil {
				continue
			}
			c := tr.centroid
			off := c.Sub(head.center)
			if c.Y <= head.chinY || c.Y >= head.center.Y || off.Dot(head.facing) <= 0 || float32(math.Abs(float64(off.Dot(right)))) > 0.45*head.radii.X {
				continue
			}
			w := weld[tr.src]
			cv := [3]float32{crease[w[tr.v[0]]], crease[w[tr.v[1]]], crease[w[tr.v[2]]]}
			if max(cv[0], cv[1], cv[2]) < mouthInkStart {
				continue
			}
			rep.MouthTexels += paintToonTriangleBary(s, tr, copyOf(s.tex), func(bary [3]float32, col [3]float32) ([3]float32, bool) {
				k := bary[0]*cv[0] + bary[1]*cv[1] + bary[2]*cv[2]
				ink := smoothstep32(mouthInkStart, mouthInkFull, k) * opts.Face
				if ink <= 0 {
					return col, false
				}
				return [3]float32{col[0] * (1 - 0.45*ink), col[1] * (1 - 0.62*ink), col[2] * (1 - 0.58*ink)}, true
			})
		}
	}
	if opts.Lines > 0 && !opts.Debug {
		for t := range tris {
			tr := &tris[t]
			s := &srcs[tr.src]
			if tr.part != toonCloth || s.tex == nil {
				continue
			}
			w := weld[tr.src]
			cv := [3]float32{crease[w[tr.v[0]]], crease[w[tr.v[1]]], crease[w[tr.v[2]]]}
			if max(cv[0], cv[1], cv[2]) < creaseInkStart {
				continue
			}
			rep.LineTexels += paintToonTriangleBary(s, tr, copyOf(s.tex), func(bary [3]float32, c [3]float32) ([3]float32, bool) {
				k := bary[0]*cv[0] + bary[1]*cv[1] + bary[2]*cv[2]
				ink := smoothstep32(creaseInkStart, creaseInkFull, k) * opts.Lines
				if ink <= 0 {
					return c, false
				}
				return [3]float32{c[0] * (1 - 0.6*ink), c[1] * (1 - 0.62*ink), c[2] * (1 - 0.55*ink)}, true
			})
		}
	}
	newTex := map[*scenemodel.Texture]*scenemodel.Texture{}
	for t, img := range texCache {
		c, ok := painted[img]
		if !ok && flattened[t] {
			c, ok = img, true
		}
		if ok {
			nt := *t
			nt.Image = c
			nt.Name = t.Name + " (toon)"
			newTex[t] = &nt
		}
	}
	alpha := toonOutlineAlpha(srcs, tris, head)

	// Looks, with outline colours from the parts' own colours.
	var looks [toonPartCount]ToonLook
	for k := range toonPartCount {
		looks[k] = toonPresets[k]
		looks[k].Part = toonPartNames[k]
		o := *looks[k].Outline
		o.Color = outlineColor(meanPartColor(tris, uint8(k)))
		looks[k].Outline = &o
	}
	if opts.Ring > 0 && !opts.Debug {
		looks[toonHair].Toon = hairRing(looks[toonHair].Toon, meanPartColor(tris, toonHair), opts.Ring)
	}

	// Split each source part into its toon parts.
	nSrcMats := map[uint32]int{}
	for si := range srcs {
		p := &srcs[si].d.Parts[srcs[si].pi]
		if _, ok := nSrcMats[p.MaterialID]; !ok {
			nSrcMats[p.MaterialID] = len(nSrcMats)
		}
	}
	matName := func(si int, k uint8) string {
		if len(nSrcMats) == 1 {
			return toonPartNames[k]
		}
		return fmt.Sprintf("%s-%d", toonPartNames[k], nSrcMats[srcs[si].d.Parts[srcs[si].pi].MaterialID])
	}
	outLooks := map[string]ToonLook{}
	counts := map[string]int{}
	type newParts struct {
		d     *scenemodel.Drawable
		parts []scenemodel.Part
	}
	byDrawable := map[*scenemodel.Drawable]*newParts{}
	var order []*newParts
	for si := range srcs {
		s := &srcs[si]
		np, ok := byDrawable[s.d]
		if !ok {
			np = &newParts{d: s.d}
			byDrawable[s.d] = np
			order = append(order, np)
		}
		p := &s.d.Parts[s.pi]
		nTri := len(p.Mesh.Indices) / 3
		triPart := make([]int, nTri)
		for t := range nTri {
			triPart[t] = int(tris[s.tri0+t].part)
		}
		for k := range uint8(toonPartCount) {
			var a []float32
			if looks[k].OutlineMask != nil {
				a = alpha[k][si]
			}
			sub, ok := toonSubPart(p, triPart, int(k), faceNormals[si], k == toonFace, a)
			if !ok {
				continue
			}
			m := &sub.Material
			if nt, ok := newTex[m.BaseColorTexture]; ok {
				m.BaseColorTexture = nt
			}
			name := matName(si, k)
			m.Name = name
			switch k {
			case toonHair:
				// Hair draws opaque, writing depth, so strands sort and outline as solid geometry.
				m.AlphaMode, m.AlphaHash, m.DepthWrite, m.Blend = render3d.AlphaOpaque, false, scenemodel.DepthWriteAuto, scenemodel.MaterialBlendNormal
			case toonFace:
				// A face drawn without its normal map keeps the smooth shading the turned normals give it.
				m.NormalTexture = nil
			}
			// A cel-shaded part draws neither metalness, roughness nor a normal map.
			m.MetallicRoughnessTexture, m.RoughnessTexture, m.NormalTexture, m.NormalScale = nil, nil, nil, 0
			sub.Mesh.Tangents = nil
			if opts.Debug {
				c := toonDebugColors[k]
				m.BaseColorTexture = nil
				m.BaseColor = math3d.Vec4{X: srgbToLinear32(c[0]), Y: srgbToLinear32(c[1]), Z: srgbToLinear32(c[2]), W: 1}
			}
			looks[k].apply(m)
			outLooks[name] = looks[k]
			counts[name] += len(sub.Mesh.Indices) / 3
			np.parts = append(np.parts, sub)
		}
	}
	// The new parts replace the drawables' old ones, numbered after every mesh and material b already has.
	var nextMesh, nextMat uint32
	for _, d := range b.Drawables {
		if d == nil {
			continue
		}
		for _, p := range d.Parts {
			nextMesh, nextMat = max(nextMesh, p.MeshID+1), max(nextMat, p.MaterialID+1)
		}
	}
	matIDs := map[string]uint32{}
	for _, np := range order {
		for i := range np.parts {
			np.parts[i].MeshID = nextMesh
			nextMesh++
			id, ok := matIDs[np.parts[i].Material.Name]
			if !ok {
				id = nextMat
				nextMat++
				matIDs[np.parts[i].Material.Name] = id
			}
			np.parts[i].MaterialID = id
		}
		np.d.Parts = np.parts
	}
	meshes, mats := map[uint32]bool{}, map[uint32]bool{}
	for _, d := range b.Drawables {
		if d == nil {
			continue
		}
		for _, p := range d.Parts {
			meshes[p.MeshID], mats[p.MaterialID] = true, true
		}
	}
	b.Meshes, b.Materials = len(meshes), len(mats)

	names := make([]string, 0, len(outLooks))
	byID := make(map[uint32]ToonLook, len(outLooks))
	for n := range outLooks {
		names = append(names, n)
		byID[matIDs[n]] = outLooks[n]
	}
	slices.Sort(names)
	for _, n := range names {
		pr := ToonPartReport{Part: outLooks[n].Part, Material: n, Triangles: counts[n], Look: outLooks[n]}
		if k := slices.Index(toonPartNames[:], pr.Part); k >= 0 {
			pr.Colors = flatColors[k]
		}
		rep.Parts = append(rep.Parts, pr)
	}
	return rep, byID, nil
}

// triColor is the sRGB colour of triangle v: the texture at its centroid and at three points between the centroid and its corners, which a triangle straddling two painted areas averages, times the base colour factor.
func (s *toonSrc) triColor(uvs []math3d.Vec2, v [3]uint32) [3]float32 {
	if s.tex == nil || len(uvs) <= int(max(v[0], v[1], v[2])) {
		return s.factor
	}
	a, b, c := uvs[v[0]], uvs[v[1]], uvs[v[2]]
	ctr := math3d.Vec2{X: (a.X + b.X + c.X) / 3, Y: (a.Y + b.Y + c.Y) / 3}
	var sum [3]float32
	for _, uv := range []math3d.Vec2{ctr, lerp2(ctr, a, 0.6), lerp2(ctr, b, 0.6), lerp2(ctr, c, 0.6)} {
		px := sampleNRGBA(s.tex, uv)
		for k := range 3 {
			sum[k] += px[k]
		}
	}
	return [3]float32{sum[0] / 4 * s.factor[0], sum[1] / 4 * s.factor[1], sum[2] / 4 * s.factor[2]}
}

func lerp2(a, b math3d.Vec2, t float32) math3d.Vec2 {
	return math3d.Vec2{X: a.X + (b.X-a.X)*t, Y: a.Y + (b.Y-a.Y)*t}
}

// sampleNRGBA is the sRGB colour of img's texel under uv, wrapping.
func sampleNRGBA(img *image.NRGBA, uv math3d.Vec2) [3]float32 {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	x := int(math.Floor(float64(uv.X-float32(math.Floor(float64(uv.X)))) * float64(w)))
	y := int(math.Floor(float64(uv.Y-float32(math.Floor(float64(uv.Y)))) * float64(h)))
	x, y = min(max(x, 0), w-1), min(max(y, 0), h-1)
	o := y*img.Stride + x*4
	return [3]float32{float32(img.Pix[o]) / 255, float32(img.Pix[o+1]) / 255, float32(img.Pix[o+2]) / 255}
}

func toNRGBA(src image.Image) *image.NRGBA {
	if n, ok := src.(*image.NRGBA); ok && n.Rect.Min == (image.Point{}) {
		return n
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Rect, src, b.Min, draw.Src)
	return dst
}

func linearToSRGB3(c math3d.Vec4) [3]float32 {
	f := func(v float32) float32 {
		v = clamp32(v, 0, 1)
		if v <= 0.0031308 {
			return v * 12.92
		}
		return float32(1.055*math.Pow(float64(v), 1/2.4) - 0.055)
	}
	return [3]float32{f(c.X), f(c.Y), f(c.Z)}
}

func normalize3(v math3d.Vec3) math3d.Vec3 {
	l := v.Len()
	if l < 1e-12 {
		return math3d.Vec3{Y: 1}
	}
	return v.Scale(1 / l)
}

func smoothstep32(e0, e1, x float32) float32 {
	if e1 == e0 {
		if x < e0 {
			return 0
		}
		return 1
	}
	t := clamp32((x-e0)/(e1-e0), 0, 1)
	return t * t * (3 - 2*t)
}

// toonVertexNormals is the unit area-weighted vertex normals of a triangle list.
func toonVertexNormals(pos []math3d.Vec3, idx []uint32) []math3d.Vec3 {
	n := make([]math3d.Vec3, len(pos))
	for t := 0; t+2 < len(idx); t += 3 {
		a, b, c := pos[idx[t]], pos[idx[t+1]], pos[idx[t+2]]
		fn := b.Sub(a).Cross(c.Sub(a))
		for k := range 3 {
			n[idx[t+k]] = n[idx[t+k]].Add(fn)
		}
	}
	for i := range n {
		n[i] = normalize3(n[i])
	}
	return n
}

// weldToonVertices numbers the vertices of srcs by rest world position, so vertices a UV seam or a part boundary duplicates share a number.
func weldToonVertices(srcs []toonSrc) ([][]int32, int) {
	var box math3d.AABB
	first := true
	for _, s := range srcs {
		for _, p := range s.wpos {
			if first {
				box, first = math3d.AABB{Min: p, Max: p}, false
				continue
			}
			box.Min, box.Max = box.Min.Min(p), box.Max.Max(p)
		}
	}
	diag := float64(box.Max.Sub(box.Min).Len())
	scale := 1e5 / max(diag, 1e-9)
	type key [3]int64
	ids := map[key]int32{}
	out := make([][]int32, len(srcs))
	for si, s := range srcs {
		out[si] = make([]int32, len(s.wpos))
		for v, p := range s.wpos {
			k := key{int64(math.Round(float64(p.X) * scale)), int64(math.Round(float64(p.Y) * scale)), int64(math.Round(float64(p.Z) * scale))}
			id, ok := ids[k]
			if !ok {
				id = int32(len(ids))
				ids[k] = id
			}
			out[si][v] = id
		}
	}
	return out, len(ids)
}

// toonHeadShape is the head of the character: an ellipsoid at center with radii, facing the horizontal direction facing, its chin at chinY and the narrowest part of its neck at neckY.
type toonHeadShape struct {
	center, radii, facing math3d.Vec3
	chinY, neckY          float32
}

// roughSkin reports whether an sRGB colour is in the range of skin tones a generator paints: a red-to-yellow hue, some but not much saturation, and not dark.
func roughSkin(c [3]float32) bool {
	h, s, v := hsv(c)
	return (h <= 50 || h >= 345) && s >= 0.1 && s <= 0.62 && v >= 0.42
}

func hsv(c [3]float32) (h, s, v float32) {
	mx, mn := max(c[0], c[1], c[2]), min(c[0], c[1], c[2])
	v = mx
	if mx <= 0 {
		return 0, 0, 0
	}
	s = (mx - mn) / mx
	d := mx - mn
	if d <= 1e-6 {
		return 0, s, v
	}
	switch mx {
	case c[0]:
		h = 60 * float32(math.Mod(float64((c[1]-c[2])/d), 6))
	case c[1]:
		h = 60 * ((c[2]-c[0])/d + 2)
	default:
		h = 60 * ((c[0]-c[1])/d + 4)
	}
	if h < 0 {
		h += 360
	}
	return h, s, v
}

func hsvToRGB(h, s, v float32) [3]float32 {
	c := v * s
	hp := float64(h) / 60
	x := c * float32(1-math.Abs(math.Mod(hp, 2)-1))
	var r, g, b float32
	switch {
	case hp < 1:
		r, g = c, x
	case hp < 2:
		r, g = x, c
	case hp < 3:
		g, b = c, x
	case hp < 4:
		g, b = x, c
	case hp < 5:
		r, b = x, c
	default:
		r, b = c, x
	}
	m := v - c
	return [3]float32{r + m, g + m, b + m}
}

func colorDist(a, b [3]float32) float32 {
	d0, d1, d2 := a[0]-b[0], a[1]-b[1], a[2]-b[2]
	return float32(math.Sqrt(float64(d0*d0 + d1*d1 + d2*d2)))
}

// findToonHead finds the head of an upright character standing on +Y, and returns it with the skin flag of each triangle. Skin is first a rough range of tones; the head is the skin and other surface in the top of the model, the face the skin there, the chin the height at which the face's skin narrows into the neck and the neck where it is narrowest; skin is then the triangles whose colour is near the face's median.
func findToonHead(tris []toonTri, box math3d.AABB) (toonHeadShape, []bool) {
	top, height := box.Max.Y, box.Max.Y-box.Min.Y
	// The skull's vertical axis: the centroid of the top seventh, as -protect head finds it.
	var cx, cz, cw float64
	for i := range tris {
		if c := tris[i].centroid; c.Y >= top-height/7 {
			w := float64(tris[i].area)
			cx, cz, cw = cx+float64(c.X)*w, cz+float64(c.Z)*w, cw+w
		}
	}
	axis := math3d.Vec3{X: (box.Min.X + box.Max.X) / 2, Z: (box.Min.Z + box.Max.Z) / 2}
	if cw > 0 {
		axis = math3d.Vec3{X: float32(cx / cw), Z: float32(cz / cw)}
	}
	horiz := func(p math3d.Vec3) float32 {
		dx, dz := p.X-axis.X, p.Z-axis.Z
		return float32(math.Sqrt(float64(dx*dx + dz*dz)))
	}

	rough := make([]bool, len(tris))
	for i := range tris {
		rough[i] = roughSkin(tris[i].color)
	}
	// Skin near the axis in the top quarter: face, ears and neck, without the hands of a raised arm.
	bandLo := top - height/4
	reach := height / 9
	inBand := func(i int) bool {
		c := tris[i].centroid
		return rough[i] && c.Y >= bandLo && horiz(c) <= reach
	}
	// The face looks where the normals of that skin point on the whole: the neck and ears turn every way and cancel, the face does not. Its normals hold better than its centroid's offset from the axis when a fringe covers one cheek.
	var fx, fz float64
	for i := range tris {
		if inBand(i) {
			w := float64(tris[i].area)
			fx, fz = fx+float64(tris[i].normal.X)*w, fz+float64(tris[i].normal.Z)*w
		}
	}
	facing := math3d.Vec3{Z: 1}
	if f := (math3d.Vec3{X: float32(fx), Z: float32(fz)}); f.Len() > 0 {
		facing = normalize3(f)
	}
	// Widths are measured across the facing.
	right := normalize3(math3d.Vec3{Y: 1}.Cross(facing))
	nBins := 60
	binH := (top - bandLo) / float32(nBins)
	minX, maxX := make([]float32, nBins), make([]float32, nBins)
	area := make([]float32, nBins)
	for i := range minX {
		minX[i], maxX[i] = float32(math.Inf(1)), float32(math.Inf(-1))
	}
	for i := range tris {
		if !inBand(i) {
			continue
		}
		c := tris[i].centroid
		bin := min(int((c.Y-bandLo)/binH), nBins-1)
		lat := c.Sub(axis).Dot(right)
		minX[bin], maxX[bin] = min(minX[bin], lat), max(maxX[bin], lat)
		area[bin] += tris[i].area
	}
	width := func(i int) float32 {
		if area[i] <= 0 {
			return 0
		}
		return maxX[i] - minX[i]
	}
	// The widest skin bin is the face; below it the width falls to the chin and the neck, and rises again at the shoulders.
	widest := -1
	for i := nBins - 1; i >= 0; i-- {
		if widest < 0 || width(i) > width(widest) {
			widest = i
		}
	}
	shape := toonHeadShape{facing: facing}
	faceW := float32(0)
	if widest >= 0 {
		faceW = width(widest)
	}
	chin, neck := -1, -1
	if widest > 0 && faceW > 0 {
		for i := widest - 1; i >= 0; i-- {
			w := width(i)
			if chin < 0 && w > 0 && w < 0.55*faceW {
				chin = i
			}
			if chin >= 0 {
				// The neck is within a short reach of the chin; below it, a neckline opening onto the chest narrows the skin further.
				if float32(chin-i)*binH > height/40 {
					break
				}
				if neck < 0 || (w > 0 && w <= width(neck)) {
					neck = i
				}
				if neck >= 0 && w > 1.35*width(neck) {
					break
				}
			}
		}
	}
	if chin < 0 || neck < 0 || faceW <= 0 {
		// No face to measure: an anime head is about a sixth of the height.
		shape.chinY = top - height/6.5
		shape.neckY = shape.chinY - height/40
		faceW = height / 10
	} else {
		shape.chinY = bandLo + (float32(chin)+0.5)*binH
		shape.neckY = bandLo + (float32(neck)+0.5)*binH
	}
	// The face's top: the highest skin in reach above the chin.
	faceTop := shape.chinY
	for i := range tris {
		c := tris[i].centroid
		if rough[i] && c.Y > faceTop && horiz(c) <= reach {
			faceTop = c.Y
		}
	}
	rx := max(faceW/2, height/40)
	ry := max((faceTop-shape.chinY)/2, rx)
	shape.center = math3d.Vec3{X: axis.X, Y: (faceTop + shape.chinY) / 2, Z: axis.Z}
	shape.radii = math3d.Vec3{X: rx, Y: ry, Z: rx}

	// Skin: the rough tones near the colour of the cheeks, the lower front of the face that neither hair nor painted features cover, and about as saturated, which takes out a blonde or ginger hair whose hue is in the rough range and an orange accessory.
	var ref [3]float64
	var refW float64
	for i := range tris {
		c := tris[i].centroid
		if rough[i] && c.Y > shape.chinY && c.Y < shape.center.Y && c.Sub(shape.center).Dot(facing) > 0.5*rx {
			w := float64(tris[i].area)
			for k := range 3 {
				ref[k] += float64(tris[i].color[k]) * w
			}
			refW += w
		}
	}
	skin := rough
	if refW > 0 {
		rc := [3]float32{float32(ref[0] / refW), float32(ref[1] / refW), float32(ref[2] / refW)}
		_, rs, _ := hsv(rc)
		skin = make([]bool, len(tris))
		for i := range tris {
			_, ts, _ := hsv(tris[i].color)
			skin[i] = rough[i] && colorDist(tris[i].color, rc) < 0.35 && ts <= rs+0.25
		}
	}
	return shape, skin
}

// classifyToonParts sets each triangle's part. Above the neck, skin near the head is face, and the other surface splits by connected regions: a small region mostly bordered by face, such as an eye, a brow or a mouth painted on, is face, a region neither of the hair's colour nor reaching the crown is an accessory and cloth, and the rest is hair. Hair then grows down over connected surface of its colour, for hair longer than the neck, and the rest is skin or cloth.
func classifyToonParts(tris []toonTri, skin []bool, head toonHeadShape, box math3d.AABB, nWeld int, triWeld func(int) [3]int32) {
	height := box.Max.Y - box.Min.Y
	nearHead := func(p math3d.Vec3) bool {
		dx, dz := p.X-head.center.X, p.Z-head.center.Z
		return dx*dx+dz*dz <= (2.2*head.radii.X)*(2.2*head.radii.X)
	}
	// Triangles by welded vertex, for adjacency.
	start := make([]int32, nWeld+1)
	for t := range tris {
		for _, w := range triWeld(t) {
			start[w+1]++
		}
	}
	for i := range nWeld {
		start[i+1] += start[i]
	}
	fill := slices.Clone(start[:nWeld])
	adj := make([]int32, start[nWeld])
	for t := range tris {
		for _, w := range triWeld(t) {
			adj[fill[w]] = int32(t)
			fill[w]++
		}
	}
	neighbours := func(t int, fn func(int)) {
		for _, w := range triWeld(t) {
			for _, n := range adj[start[w]:start[w+1]] {
				if int(n) != t {
					fn(int(n))
				}
			}
		}
	}

	inHead := make([]bool, len(tris))
	for t := range tris {
		c := tris[t].centroid
		inHead[t] = c.Y > head.neckY && nearHead(c)
		switch {
		case skin[t] && inHead[t]:
			tris[t].part = toonFace
		case skin[t]:
			tris[t].part = toonSkin
		default:
			tris[t].part = toonCloth
		}
	}
	// Regions of the non-skin surface above the neck.
	comp := make([]int32, len(tris))
	for i := range comp {
		comp[i] = -1
	}
	type region struct {
		tris            []int
		faceBorder, all int
		front           float32
	}
	var regions []region
	var headOther int
	for t := range tris {
		if !inHead[t] || skin[t] || comp[t] >= 0 {
			continue
		}
		id := int32(len(regions))
		r := region{}
		stack := []int{t}
		comp[t] = id
		for len(stack) > 0 {
			cur := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			r.tris = append(r.tris, cur)
			neighbours(cur, func(n int) {
				switch {
				case inHead[n] && !skin[n]:
					if comp[n] < 0 {
						comp[n] = id
						stack = append(stack, n)
					}
				default:
					r.all++
					if tris[n].part == toonFace {
						r.faceBorder++
					}
				}
			})
		}
		var fw float32
		for _, rt := range r.tris {
			c := tris[rt].centroid
			r.front += c.Sub(head.center).Dot(head.facing) * tris[rt].area
			fw += tris[rt].area
		}
		if fw > 0 {
			r.front /= fw
		}
		headOther += len(r.tris)
		regions = append(regions, r)
	}
	// The hair is the largest region and those of its colour or reaching the top of the head; another region, such as a clip, a ribbon or a brooch at the collar, is an accessory, drawn as cloth.
	largest := -1
	for i, r := range regions {
		if largest < 0 || len(r.tris) > len(regions[largest].tris) {
			largest = i
		}
	}
	var hairRef [3]float32
	if largest >= 0 {
		hairRef = regionColor(tris, regions[largest].tris)
	}
	crown := box.Max.Y - height/14
	for i, r := range regions {
		part := uint8(toonHair)
		switch {
		case len(r.tris)*8 < headOther && r.all > 0 && float32(r.faceBorder) >= 0.6*float32(r.all) && r.front > 0:
			part = toonFace
		case i != largest && colorDist(regionColor(tris, r.tris), hairRef) > 0.2 && !slices.ContainsFunc(r.tris, func(t int) bool { return tris[t].centroid.Y >= crown }):
			part = toonCloth
		}
		for _, t := range r.tris {
			tris[t].part = part
		}
	}
	markPaintedFeatures(tris, head)
	// Hair below the neck: connected surface of the hair's colour, down to the waist.
	hairMean := meanPartColor(tris, toonHair)
	var queue []int
	for t := range tris {
		if tris[t].part == toonHair {
			queue = append(queue, t)
		}
	}
	waist := box.Max.Y - 0.55*height
	for len(queue) > 0 {
		cur := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		neighbours(cur, func(n int) {
			tr := &tris[n]
			if tr.part != toonCloth || tr.centroid.Y < waist || colorDist(tr.color, hairMean) > 0.12 {
				return
			}
			tr.part = toonHair
			queue = append(queue, n)
		})
	}
	// Skin regions below the head that are as a whole much more saturated than the face are an accessory, such as an orange brooch or button: its shaded side passes the per-triangle test, but its mean stays orange, while arms and legs, shaded as they are, stay near the face's saturation.
	faceRef := meanPartColor(tris, toonFace)
	_, faceSat, _ := hsv(faceRef)
	seen := make([]bool, len(tris))
	for t := range tris {
		if tris[t].part != toonSkin || seen[t] {
			continue
		}
		region := []int{t}
		seen[t] = true
		for i := 0; i < len(region); i++ {
			neighbours(region[i], func(n int) {
				if !seen[n] && tris[n].part == toonSkin {
					seen[n] = true
					region = append(region, n)
				}
			})
		}
		rc := regionColor(tris, region)
		_, rs, _ := hsv(rc)
		if rs > faceSat+0.1 {
			for _, r := range region {
				tris[r].part = toonCloth
			}
		}
	}
}

// markPaintedFeatures turns to face the hair triangles that lie on the face's own surface: eyes, brows and lashes a generator paints onto the face, which touch the hair at their corners and so join its region. The face's surface is mapped on a grid across the front of the head as the depth, along the facing, of its skin, filled in over the holes the features leave; a triangle in the eye and brow band that lies on that surface, rather than in front of it as a fringe does or behind it as the back of the hair does, and inside the face, with skin on both sides of it and below, is a feature.
func markPaintedFeatures(tris []toonTri, head toonHeadShape) {
	const cells = 24
	rx, ry := head.radii.X, head.radii.Y
	right := normalize3(math3d.Vec3{Y: 1}.Cross(head.facing))
	lo, hi := head.chinY, head.center.Y+0.45*ry
	if hi <= lo || rx <= 0 {
		return
	}
	cellOf := func(c math3d.Vec3) (int, int, float32, bool) {
		d := c.Sub(head.center)
		lat := d.Dot(right)
		x := int((lat/(1.2*rx) + 1) / 2 * cells)
		y := int((c.Y - lo) / (hi - lo) * cells)
		if x < 0 || x >= cells || y < 0 || y >= cells {
			return 0, 0, 0, false
		}
		return x, y, d.Dot(head.facing), true
	}
	depth := make([]float32, cells*cells)
	has := make([]bool, cells*cells)
	for i := range tris {
		if tris[i].part != toonFace {
			continue
		}
		x, y, dp, ok := cellOf(tris[i].centroid)
		if !ok || dp <= 0 {
			continue
		}
		if k := y*cells + x; !has[k] || dp > depth[k] {
			depth[k], has[k] = dp, true
		}
	}
	// A feature lies inside the face: skin on either side of it across the face and below it, which the hair at the sides of the face does not have.
	inside := make([]bool, cells*cells)
	for y := range cells {
		for x := range cells {
			left, right, below := false, false, false
			for i := range x {
				left = left || has[y*cells+i]
			}
			for i := x + 1; i < cells; i++ {
				right = right || has[y*cells+i]
			}
			for j := range y {
				below = below || has[j*cells+x]
			}
			inside[y*cells+x] = left && right && below
		}
	}
	// Fill the holes: a cell takes the mean of its known neighbours, a ring at a time, which spans a painted eye a quarter of the face wide.
	for range 5 {
		next, nextHas := slices.Clone(depth), slices.Clone(has)
		for y := range cells {
			for x := range cells {
				if has[y*cells+x] {
					continue
				}
				var sum float32
				n := 0
				for _, o := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
					nx, ny := x+o[0], y+o[1]
					if nx >= 0 && nx < cells && ny >= 0 && ny < cells && has[ny*cells+nx] {
						sum += depth[ny*cells+nx]
						n++
					}
				}
				if n >= 2 {
					next[y*cells+x], nextHas[y*cells+x] = sum/float32(n), true
				}
			}
		}
		depth, has = next, nextHas
	}
	for i := range tris {
		if tris[i].part != toonHair {
			continue
		}
		c := tris[i].centroid
		if math.Abs(float64(c.Sub(head.center).Dot(right))) > float64(rx) {
			continue
		}
		x, y, dp, ok := cellOf(c)
		if !ok || !has[y*cells+x] || !inside[y*cells+x] {
			continue
		}
		if s := depth[y*cells+x]; dp >= s-0.2*rx && dp <= s+0.05*rx {
			tris[i].part = toonFace
		}
	}
}

// regionColor is the area-weighted mean sRGB colour of the triangles ts.
func regionColor(tris []toonTri, ts []int) [3]float32 {
	var sum [3]float64
	var w float64
	for _, t := range ts {
		a := float64(tris[t].area)
		for c := range 3 {
			sum[c] += float64(tris[t].color[c]) * a
		}
		w += a
	}
	if w <= 0 {
		return [3]float32{0.5, 0.5, 0.5}
	}
	return [3]float32{float32(sum[0] / w), float32(sum[1] / w), float32(sum[2] / w)}
}

// meanPartColor is the area-weighted mean sRGB colour of the triangles of part k.
func meanPartColor(tris []toonTri, k uint8) [3]float32 {
	var sum [3]float64
	var w float64
	for i := range tris {
		if tris[i].part != k {
			continue
		}
		a := float64(tris[i].area)
		for c := range 3 {
			sum[c] += float64(tris[i].color[c]) * a
		}
		w += a
	}
	if w <= 0 {
		return [3]float32{0.5, 0.5, 0.5}
	}
	return [3]float32{float32(sum[0] / w), float32(sum[1] / w), float32(sum[2] / w)}
}

// outlineColor is the ink of a part of colour c: its hue, deeper and darker, as anime outlines are coloured lines rather than black.
func outlineColor(c [3]float32) string {
	h, s, v := hsv(c)
	rgb := hsvToRGB(h, clamp32(s*1.4+0.15, 0, 0.85), clamp32(v*0.42, 0.12, 0.45))
	return fmt.Sprintf("#%02x%02x%02x", byte(rgb[0]*255+0.5), byte(rgb[1]*255+0.5), byte(rgb[2]*255+0.5))
}

// faceNormal turns n, the normal at p, toward the head ellipsoid's normal there by share, fading out over the chin into the neck so the shading under the jaw and the neck below it stays the mesh's own.
func (h toonHeadShape) faceNormal(p, n math3d.Vec3, share float32) math3d.Vec3 {
	d := p.Sub(h.center)
	e := normalize3(math3d.Vec3{X: d.X / (h.radii.X * h.radii.X), Y: d.Y / (h.radii.Y * h.radii.Y), Z: d.Z / (h.radii.Z * h.radii.Z)})
	w := share * smoothstep32(h.neckY, h.chinY+0.35*(h.center.Y-h.chinY), p.Y)
	return normalize3(n.Scale(1 - w).Add(e.Scale(w)))
}

// Angel ring shape: the strand highlight's size and edge softness, in NSGo Game's toon specular terms, and how far the hair's own colour is lifted toward white to colour it.
const (
	ringSize       = 0.06
	ringSmoothness = 0.03
	ringLift       = 0.75
)

// hairRing returns t with the angel ring of hair of mean sRGB colour hairMean at strength: a strand highlight, which the toon shader draws as a band across strands running along the part's local Y axis, so on upright hair it rings the crown. Its colour is the hair's own lifted toward white, so it reads as a sheen on that hair rather than a white stripe.
func hairRing(t ToonBands, hairMean [3]float32, strength float32) ToonBands {
	var c [3]float32
	for i := range 3 {
		c[i] = srgbToLinear32(1-(1-hairMean[i])*(1-ringLift)) * strength
	}
	t.Specular = srgbHex(c[0], c[1], c[2])
	t.SpecularSize, t.SpecularSmoothness, t.SpecularStrands = ringSize, ringSmoothness, true
	return t
}

// toonLuma is the luma of an sRGB colour.
func toonLuma(c [3]float32) float32 {
	return 0.299*c[0] + 0.587*c[1] + 0.114*c[2]
}

// paintToonTriangle paints the texels of dst under triangle tr's UV footprint, widened by a texel so neighbouring charts leave no unpainted seam, with fn of the texel's rest world position and normal and its original colour.
func paintToonTriangle(s *toonSrc, tr *toonTri, dst *image.NRGBA, fn func(p, n math3d.Vec3, c [3]float32) ([3]float32, bool)) int {
	return paintToonTriangleBary(s, tr, dst, func(b [3]float32, c [3]float32) ([3]float32, bool) {
		p := s.wpos[tr.v[0]].Scale(b[0]).Add(s.wpos[tr.v[1]].Scale(b[1])).Add(s.wpos[tr.v[2]].Scale(b[2]))
		n := normalize3(s.wnrm[tr.v[0]].Scale(b[0]).Add(s.wnrm[tr.v[1]].Scale(b[1])).Add(s.wnrm[tr.v[2]].Scale(b[2])))
		return fn(p, n, c)
	})
}

// paintToonTriangleBary rasterizes triangle tr in s's texture space and sets each texel of dst it covers to fn of the texel's barycentric coordinates and its colour in s.tex, returning how many it changed.
func paintToonTriangleBary(s *toonSrc, tr *toonTri, dst *image.NRGBA, fn func(b [3]float32, c [3]float32) ([3]float32, bool)) int {
	uvs := s.d.Parts[s.pi].Mesh.UVs
	if len(uvs) <= int(max(tr.v[0], tr.v[1], tr.v[2])) {
		return 0
	}
	changed := 0
	rasterUVTriangle([3]math3d.Vec2{uvs[tr.v[0]], uvs[tr.v[1]], uvs[tr.v[2]]}, s.tex.Rect.Dx(), s.tex.Rect.Dy(), func(tx, ty int, bary [3]float32) {
		o := ty*s.tex.Stride + tx*4
		c := [3]float32{float32(s.tex.Pix[o]) / 255, float32(s.tex.Pix[o+1]) / 255, float32(s.tex.Pix[o+2]) / 255}
		nc, ok := fn(bary, c)
		if !ok {
			return
		}
		for k := range 3 {
			dst.Pix[o+k] = byte(clamp32(nc[k], 0, 1)*255 + 0.5)
		}
		changed++
	})
	return changed
}

// rasterUVTriangle calls fn with every texel of an iw x ih image that the triangle of texture coordinates uv covers, widened by three quarters of a texel so neighbouring charts leave no unpainted seam, and the texel's barycentric coordinates, clamped into the triangle. A triangle off the unit square is drawn where it wraps to.
func rasterUVTriangle(uv [3]math3d.Vec2, iw, ih int, fn func(tx, ty int, bary [3]float32)) {
	w, h := float32(iw), float32(ih)
	var px, py [3]float32
	for k := range 3 {
		px[k], py[k] = uv[k].X*w, uv[k].Y*h
	}
	ox := float32(math.Floor(float64(min(px[0], px[1], px[2]) / w)))
	oy := float32(math.Floor(float64(min(py[0], py[1], py[2]) / h)))
	for k := range 3 {
		px[k] -= ox * w
		py[k] -= oy * h
	}
	area := (px[1]-px[0])*(py[2]-py[0]) - (px[2]-px[0])*(py[1]-py[0])
	if math.Abs(float64(area)) < 1e-9 {
		return
	}
	x0, x1 := int(math.Floor(float64(min(px[0], px[1], px[2])-1))), int(math.Ceil(float64(max(px[0], px[1], px[2])+1)))
	y0, y1 := int(math.Floor(float64(min(py[0], py[1], py[2])-1))), int(math.Ceil(float64(max(py[0], py[1], py[2])+1)))
	// The signed distance in texels from each edge, positive inside.
	edgeLen := [3]float32{}
	for k := range 3 {
		a, b := (k+1)%3, (k+2)%3
		edgeLen[k] = float32(math.Hypot(float64(px[b]-px[a]), float64(py[b]-py[a])))
	}
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			cx, cy := float32(x)+0.5, float32(y)+0.5
			var bary [3]float32
			inside := true
			for k := range 3 {
				a, b := (k+1)%3, (k+2)%3
				e := (px[b]-px[a])*(cy-py[a]) - (py[b]-py[a])*(cx-px[a])
				bary[k] = e / area
				if edgeLen[k] > 0 && bary[k]*float32(math.Abs(float64(area)))/edgeLen[k] < -0.75 {
					inside = false
				}
			}
			if !inside {
				continue
			}
			for k := range 3 {
				bary[k] = max(bary[k], 0)
			}
			sum := bary[0] + bary[1] + bary[2]
			if sum <= 0 {
				continue
			}
			fn(((x%iw)+iw)%iw, ((y%ih)+ih)%ih, [3]float32{bary[0] / sum, bary[1] / sum, bary[2] / sum})
		}
	}
}

// creaseInkStart and creaseInkFull are the groove depths, as a share of creaseField's radius, at which ink begins and reaches full strength, on the clothes and, as mouthInkStart and mouthInkFull, at the mouth.
const (
	creaseInkStart = 0.06
	creaseInkFull  = 0.16
	mouthInkStart  = 0.06
	mouthInkFull   = 0.2
)

// creaseField is the depth of the groove at each welded vertex: how far the surface around it, smoothed over a radius of a 150th of the model's height, lies in front of it along its normal, as a share of that radius; folds and hems score high, open surface near zero, ridges below zero. The smoothing is repeated averaging over neighbours, as many rounds as spread it over the radius at the mesh's edge length, so the field measures folds of one size on a dense mesh and a coarse one alike.
func creaseField(srcs []toonSrc, tris []toonTri, weld [][]int32, nWeld int, triWeld func(int) [3]int32, height float32) []float32 {
	pos := make([]math3d.Vec3, nWeld)
	nrm := make([]math3d.Vec3, nWeld)
	for si, s := range srcs {
		for v, w := range weld[si] {
			pos[w] = s.wpos[v]
			nrm[w] = nrm[w].Add(s.wnrm[v])
		}
	}
	type edge struct{ a, b int32 }
	seen := map[edge]bool{}
	nbr := make([][]int32, nWeld)
	var edgeSum float64
	for t := range tris {
		w := triWeld(t)
		for k := range 3 {
			a, b := w[k], w[(k+1)%3]
			if a == b {
				continue
			}
			e := edge{min(a, b), max(a, b)}
			if seen[e] {
				continue
			}
			seen[e] = true
			nbr[a] = append(nbr[a], b)
			nbr[b] = append(nbr[b], a)
			edgeSum += float64(pos[a].Sub(pos[b]).Len())
		}
	}
	field := make([]float32, nWeld)
	if len(seen) == 0 || height <= 0 {
		return field
	}
	radius := height / 150
	meanEdge := float32(edgeSum / float64(len(seen)))
	rounds := 2
	if meanEdge > 0 {
		rounds = int(min(max(math.Round(float64(2*radius*radius/(meanEdge*meanEdge))), 2), 80))
	}
	smooth := slices.Clone(pos)
	next := make([]math3d.Vec3, nWeld)
	for range rounds {
		for v := range nWeld {
			if len(nbr[v]) == 0 {
				next[v] = smooth[v]
				continue
			}
			var sum math3d.Vec3
			for _, u := range nbr[v] {
				sum = sum.Add(smooth[u])
			}
			next[v] = smooth[v].Scale(0.5).Add(sum.Scale(0.5 / float32(len(nbr[v]))))
		}
		smooth, next = next, smooth
	}
	for v := range nWeld {
		field[v] = smooth[v].Sub(pos[v]).Dot(normalize3(nrm[v])) / radius
	}
	return field
}

// toonSubPart is the triangles of p whose triPart entry is k, as a part of their own with the vertices they use renumbered in first-use order, their skin influences and vertex colours following them; normals, when not nil, replaces the normals of the vertices it has an entry for, and alpha, when not nil, the vertex colours' alpha, the vertices without colours taking white. It reports false when no triangle is k.
func toonSubPart(p *scenemodel.Part, triPart []int, k int, normals []math3d.Vec3, useNormals bool, alpha []float32) (scenemodel.Part, bool) {
	m := p.Mesh
	n := len(m.Positions)
	remap := make([]int32, n)
	for i := range remap {
		remap[i] = -1
	}
	var out render3d.Mesh
	var vc []math3d.Vec4
	var sk *scenemodel.PartSkin
	if p.Skin != nil && len(p.Skin.Joints) == n && len(p.Skin.Weights) == n {
		sk = &scenemodel.PartSkin{}
	}
	any := false
	for t, tp := range triPart {
		if tp != k {
			continue
		}
		any = true
		for c := range 3 {
			src := m.Indices[3*t+c]
			if remap[src] < 0 {
				remap[src] = int32(len(out.Positions))
				out.Positions = append(out.Positions, m.Positions[src])
				if len(m.Normals) == n {
					nn := m.Normals[src]
					if useNormals && normals != nil && normals[src] != (math3d.Vec3{}) {
						nn = normals[src]
					}
					out.Normals = append(out.Normals, nn)
				}
				if len(m.UVs) == n {
					out.UVs = append(out.UVs, m.UVs[src])
				}
				if len(m.UV2s) == n {
					out.UV2s = append(out.UV2s, m.UV2s[src])
				}
				if len(m.Tangents) == n {
					out.Tangents = append(out.Tangents, m.Tangents[src])
				}
				if len(m.Colors) == n {
					out.Colors = append(out.Colors, m.Colors[src])
				}
				if len(m.LinearColors) == n {
					out.LinearColors = append(out.LinearColors, m.LinearColors[src])
				}
				switch {
				case len(alpha) == n:
					c := math3d.Vec4{X: 1, Y: 1, Z: 1}
					if len(p.VertexColors) == n {
						c = p.VertexColors[src]
					}
					c.W = alpha[src]
					vc = append(vc, c)
				case len(p.VertexColors) == n:
					vc = append(vc, p.VertexColors[src])
				}
				if sk != nil {
					sk.Joints = append(sk.Joints, p.Skin.Joints[src])
					sk.Weights = append(sk.Weights, p.Skin.Weights[src])
				}
			}
			out.Indices = append(out.Indices, uint32(remap[src]))
		}
	}
	if !any {
		return scenemodel.Part{}, false
	}
	// A fresh part: the source's resource keys name its whole mesh and its material, which this part no longer is.
	return scenemodel.Part{Mesh: out, VertexColors: vc, Material: p.Material, Lightmap: p.Lightmap, Skin: sk}, true
}

// toonOutlineAlpha is, for the parts whose look has an outline mask, each source vertex's outline width as that mask's vertex alpha (ToonOutlineMask), by part and source: the hair's thins toward its lowest ends, the face's widens under the chin, and a vertex of the face's painted ink, a lash or a brow, has none. A vertex no triangle of the part uses keeps 1.
func toonOutlineAlpha(srcs []toonSrc, tris []toonTri, head toonHeadShape) [toonPartCount][][]float32 {
	var out [toonPartCount][][]float32
	hairTop, hairLow := float32(math.Inf(-1)), float32(math.Inf(1))
	for t := range tris {
		if tris[t].part != toonHair {
			continue
		}
		for _, v := range tris[t].v {
			y := srcs[tris[t].src].wpos[v].Y
			hairTop, hairLow = max(hairTop, y), min(hairLow, y)
		}
	}
	for _, k := range []uint8{toonFace, toonHair} {
		m := toonPresets[k].OutlineMask
		if m == nil || m.Max <= 0 {
			continue
		}
		out[k] = make([][]float32, len(srcs))
		for si := range srcs {
			a := make([]float32, len(srcs[si].wpos))
			for i := range a {
				a[i] = 1
			}
			out[k][si] = a
		}
		for t := range tris {
			tr := &tris[t]
			if tr.part != k {
				continue
			}
			s := &srcs[tr.src]
			for _, v := range tr.v {
				y := s.wpos[v].Y
				var w float32
				switch k {
				case toonHair:
					tip := float32(0)
					if hairTop > hairLow {
						tip = smoothstep32(1-toonHairTipReach, 1, (hairTop-y)/(hairTop-hairLow))
					}
					w = 1 - (1-toonHairTipOutline)*tip
				case toonFace:
					w = 1 + (toonChinOutline-1)*(1-smoothstep32(head.chinY, head.chinY+toonChinReach*(head.center.Y-head.chinY), y))
				}
				a := w / m.Max
				if k == toonFace && toonLuma(tr.color) < toonInkLuma {
					a = 0
				}
				// A vertex shared with ink keeps none; otherwise every triangle gives it the same.
				if out[k][tr.src][v] != 0 {
					out[k][tr.src][v] = a
				}
			}
		}
	}
	return out
}
