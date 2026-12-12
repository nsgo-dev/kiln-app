package scene

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"slices"
	"strings"

	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/sceneformat"
	"github.com/nsgo-dev/game/pkg/scenemodel"
	"github.com/nsgo-dev/nsgo/core"
)

// ToonExtrasKey is the key of a glTF material's extras that carries its ToonLook. NSGo Game's material overlay is one material file per scene object, so a model whose skin, hair and clothes shade differently carries the look of each material in the file itself: Kiln draws it from there, and every .glb Kiln writes keeps it.
const ToonExtrasKey = "kilnToon"

// extMToon is the VRM 1.0 toon material extension, which Kiln writes beside the extras so VRM and MToon renderers draw the same look.
const extMToon = "VRMC_materials_mtoon"

// ToonLook is the cel shading of one glTF material, in the terms of an NSGo Game material file's shading: toon, toon and outline blocks. Ramp, RimColor and OutlineMask go beyond what NSGo Game's toon shading draws: Kiln keeps them in the extras and writes them into VRMC_materials_mtoon, so MToon renderers draw them now and NSGo Game can read them once it can.
type ToonLook struct {
	// Part names what the material covers, such as face, skin, hair or cloth.
	Part    string       `json:"part,omitempty"`
	Toon    ToonBands    `json:"toon"`
	Outline *ToonOutline `json:"outline,omitempty"`
	Ramp    *ToonRamp    `json:"ramp,omitempty"`
	// RimColor is the sRGB colour of the rim light, as #rrggbb, at the strength Toon.Rim gives it; NSGo Game's rim is white.
	RimColor string `json:"rimColor,omitempty"`
	// OutlineMask, when set, says the outline's width varies over the material by its vertex colour's alpha.
	OutlineMask *ToonOutlineMask `json:"outlineMask,omitempty"`
}

// ToonRamp is the colour the light takes across the lit side to the shadow side, one row of a character's ramp texture: a cel renderer that reads it shades with these colours instead of Toon's bands, such as a warm band at the skin's terminator.
type ToonRamp struct {
	// Row is the material's row in the ramp texture of the model, which holds one row per part.
	Row int `json:"row"`
	// Stops are the ramp's colours from the darkest, each starting at its N·L.
	Stops []ToonRampStop `json:"stops"`
}

// ToonRampStop is a colour of a ramp, from N·L At on: the sRGB share of the light a surface turned that far toward it receives, as #rrggbb. The steps between stops are as soft as Toon.Smoothness.
type ToonRampStop struct {
	At    float32 `json:"at"`
	Color string  `json:"color"`
}

// ToonOutlineMask is an outline whose width follows the alpha of the material's vertex colour (glTF COLOR_0), which for an opaque material shades nothing: at each vertex the width is Outline.Width times alpha times Max, so alpha 0 draws none, as on lashes, 1/Max the width Outline gives and 1 the widest, as under a chin. NSGo Game draws one width per material, Outline.Width.
type ToonOutlineMask struct {
	Max float32 `json:"max"`
}

// ToonBands is a material file's toon block.
type ToonBands struct {
	Bands      int     `json:"bands"`
	Smoothness float32 `json:"smoothness,omitempty"`
	// Threshold is the N·L at which the darkest band ends.
	Threshold float32 `json:"threshold"`
	// ShadowColor is the sRGB share of each light the darkest band still receives, as #rrggbb.
	ShadowColor string  `json:"shadowColor,omitempty"`
	Rim         float32 `json:"rim,omitempty"`
	// Specular is the sRGB colour of a cel highlight, as #rrggbb, times each light's colour; "" draws none.
	Specular           string  `json:"specular,omitempty"`
	SpecularSize       float32 `json:"specularSize,omitempty"`
	SpecularSmoothness float32 `json:"specularSmoothness,omitempty"`
	// SpecularStrands draws the highlight as a band across strands running along the part's local Y axis, as on hair, instead of a spot.
	SpecularStrands bool `json:"specularStrands,omitempty"`
}

// ToonOutline is a material file's outline block, its width in pixels at the render target's height.
type ToonOutline struct {
	Color string  `json:"color"`
	Width float32 `json:"width"`
}

// apply gives m the look's toon shading and outline, leaving its colours, textures and alpha as they are. The shadow colour's share comes from the key light alone, so a fill or back rim light adds nothing where it does not reach.
func (l ToonLook) apply(m *scenemodel.Material) {
	m.Shading = scenemodel.MaterialToon
	th := l.Toon.Threshold
	m.Toon = scenemodel.ToonShading{
		Bands:              l.Toon.Bands,
		Rim:                clamp32(l.Toon.Rim, 0, 1),
		Smoothness:         clamp32(l.Toon.Smoothness, 0, 0.5),
		Threshold:          &th,
		ShadowColorKeyOnly: true,
	}
	if c, ok := linearRGB(l.Toon.ShadowColor); ok {
		m.Toon.ShadowColor = math3d.Vec3{X: c[0], Y: c[1], Z: c[2]}
	}
	if c, ok := linearRGB(l.Toon.Specular); ok {
		m.Toon.Specular = math3d.Vec3{X: c[0], Y: c[1], Z: c[2]}
		m.Toon.SpecularSize, m.Toon.SpecularSmoothness, m.Toon.SpecularStrands = clamp32(l.Toon.SpecularSize, 0, 1), clamp32(l.Toon.SpecularSmoothness, 0, 0.5), l.Toon.SpecularStrands
	}
	m.OutlineColor, m.OutlineWidth, m.OutlineScreen = math3d.Vec4{}, 0, false
	if o := l.Outline; o != nil && o.Width > 0 {
		if c, ok := linearRGB(o.Color); ok {
			m.OutlineColor = math3d.Vec4{X: c[0], Y: c[1], Z: c[2], W: 1}
			m.OutlineWidth, m.OutlineScreen = o.Width, true
		}
	}
}

// linearRGB parses a CSS colour into linear RGB.
func linearRGB(s string) ([3]float32, bool) {
	if s == "" {
		return [3]float32{}, false
	}
	c, err := core.ParseColor(s)
	if err != nil {
		return [3]float32{}, false
	}
	r, g, b, _ := c.Components()
	return [3]float32{srgbToLinear32(float32(r)), srgbToLinear32(float32(g)), srgbToLinear32(float32(b))}, true
}

func srgbToLinear32(v float32) float32 {
	if v <= 0.04045 {
		return v / 12.92
	}
	return float32(math.Pow((float64(v)+0.055)/1.055, 2.4))
}

func clamp32(v, lo, hi float32) float32 {
	return min(max(v, lo), hi)
}

// toonLookOf returns the ToonLook a glTF material's extras carry.
func toonLookOf(m *gltf.Material) (ToonLook, bool) {
	if m == nil || len(bytes.TrimSpace(m.Extras)) == 0 {
		return ToonLook{}, false
	}
	var ex map[string]json.RawMessage
	if json.Unmarshal(m.Extras, &ex) != nil {
		return ToonLook{}, false
	}
	raw, ok := ex[ToonExtrasKey]
	if !ok {
		return ToonLook{}, false
	}
	var l ToonLook
	if json.Unmarshal(raw, &l) != nil || l.Toon.Bands == 0 {
		return ToonLook{}, false
	}
	return l, true
}

// HasToonMaterials reports whether doc has a material, and every one of its materials has, a ToonLook in its extras.
func HasToonMaterials(doc *gltf.Document) bool {
	if doc == nil || len(doc.Materials) == 0 {
		return false
	}
	for i := range doc.Materials {
		if _, ok := toonLookOf(&doc.Materials[i]); !ok {
			return false
		}
	}
	return true
}

// ApplyModelToon gives the parts of every model object that names no material file the ToonLook their glTF material's extras carry, and returns how many parts took one. A material file, laid over the model or replacing its materials, is the scene's own choice and wins.
//
// NSGo Game's own glTF loader reads neither these extras nor VRMC_materials_mtoon yet (https://github.com/nsgo-dev/nsgo-game/issues/3904), so a game loading the file draws one look per object; until it does, the looks hold inside Kiln and in MToon renderers.
func ApplyModelToon(b *scenemodel.Built, doc *sceneformat.SceneDoc) int {
	withMaterial := map[string]bool{}
	modelNode := map[string]string{}
	if doc != nil {
		walkDoc(doc, func(o, _ *sceneformat.ObjectDoc, _ string) {
			if o.Material != "" {
				withMaterial[o.ID] = true
			}
			if o.ModelNode != "" {
				modelNode[o.ID] = o.ModelNode
			}
		})
	}
	n := 0
	forEachModelPartLook(b, modelNode, func(d *scenemodel.Drawable, pi int, l ToonLook, _ string) {
		if withMaterial[d.Object] {
			return
		}
		l.apply(&d.Parts[pi].Material)
		n++
	})
	return n
}

// forEachModelPartLook calls fn with every part of b's model objects whose glTF material carries a ToonLook, with the look and the glTF material's name. modelNode names the model node of the objects that place one node of their model.
func forEachModelPartLook(b *scenemodel.Built, modelNode map[string]string, fn func(d *scenemodel.Drawable, pi int, l ToonLook, name string)) {
	if b == nil || len(b.Models) == 0 {
		return
	}
	for _, d := range b.Drawables {
		if d == nil || d.Node == nil {
			continue
		}
		m := b.Models[d.Object]
		if m == nil || m.Doc == nil || len(m.Doc.Materials) == 0 {
			continue
		}
		ni := slices.Index(m.Nodes, d.Node)
		if ni < 0 && modelNode[d.Object] != "" && b.Objects[d.Object] == d.Node {
			ni = scenemodel.FindNode(m.Doc, modelNode[d.Object])
		}
		if ni < 0 || ni >= len(m.Doc.Nodes) || m.Doc.Nodes[ni].Mesh < 0 || m.Doc.Nodes[ni].Mesh >= len(m.Doc.Meshes) {
			continue
		}
		var mats []int
		for _, p := range m.Doc.Meshes[m.Doc.Nodes[ni].Mesh].Primitives {
			if p.Mode == gltf.ModeTriangles || p.Mode == gltf.ModeTriangleStrip || p.Mode == gltf.ModeTriangleFan {
				mats = append(mats, p.Material)
			}
		}
		// Build makes one part per triangle primitive, in order; a drawable that does not match is left alone rather than given another primitive's look.
		if len(mats) != len(d.Parts) {
			continue
		}
		for pi, mi := range mats {
			if mi < 0 || mi >= len(m.Doc.Materials) {
				continue
			}
			if l, ok := toonLookOf(&m.Doc.Materials[mi]); ok {
				fn(d, pi, l, m.Doc.Materials[mi].Name)
			}
		}
	}
}

// toonMaterial is the look a part's material draws with and the name it is exported under.
type toonMaterial struct {
	look ToonLook
	name string
}

// partToonLooks returns, by MaterialID, the looks the parts of b draw with: those of extra, which a caller gave parts it made itself (ToonCharacter), and those of the models' glTF materials, for the parts that still draw with them. A part whose object names a material file, or whose shading a later step changed, draws something else and is left out.
func partToonLooks(b *scenemodel.Built, extra map[uint32]ToonLook) map[uint32]toonMaterial {
	out := map[uint32]toonMaterial{}
	forEachModelPartLook(b, nil, func(d *scenemodel.Drawable, pi int, l ToonLook, name string) {
		p := &d.Parts[pi]
		if _, done := out[p.MaterialID]; done || !drawsLook(p.Material, l) {
			return
		}
		if p.Material.Name != "" {
			name = p.Material.Name
		}
		out[p.MaterialID] = toonMaterial{look: l, name: name}
	})
	if b != nil {
		for _, d := range b.Drawables {
			if d == nil {
				continue
			}
			for pi := range d.Parts {
				p := &d.Parts[pi]
				if l, ok := extra[p.MaterialID]; ok && drawsLook(p.Material, l) {
					out[p.MaterialID] = toonMaterial{look: l, name: p.Material.Name}
					continue
				}
				// The face decals the vrm preset adds and the face parts carry the look of the face they lie on or replace, the template body the look of the skin it replaces and the outfit's pieces the clothing's, which no glTF material of the model holds yet.
				if _, done := out[p.MaterialID]; !done && (strings.HasPrefix(p.Material.Name, faceDecalsName) || strings.HasPrefix(p.Material.Name, facePartsName) || isBodyMaterial(p.Material.Name) || isGarmentMaterial(p.Material.Name)) && p.Material.Shading == scenemodel.MaterialToon {
					l := toonLookOfMaterial(p.Material)
					l.Part = "face"
					switch {
					case isBodyMaterial(p.Material.Name):
						l.Part = "skin"
					case isGarmentMaterial(p.Material.Name):
						pr := toonPresets[toonCloth]
						l.Part, l.Ramp, l.RimColor = "cloth", pr.Ramp, pr.RimColor
					}
					if drawsLook(p.Material, l) {
						out[p.MaterialID] = toonMaterial{look: l, name: p.Material.Name}
					}
				}
			}
		}
	}
	return out
}

// toonLookOfMaterial is the ToonLook m shades with, its outline included.
func toonLookOfMaterial(m scenemodel.Material) ToonLook {
	l := ToonLook{Toon: ToonBands{Bands: m.Toon.Bands, Smoothness: m.Toon.Smoothness, Rim: m.Toon.Rim}}
	if m.Toon.Threshold != nil {
		l.Toon.Threshold = *m.Toon.Threshold
	}
	if sc := m.Toon.ShadowColor; sc != (math3d.Vec3{}) {
		l.Toon.ShadowColor = srgbHex(sc.X, sc.Y, sc.Z)
	}
	if sp := m.Toon.Specular; sp != (math3d.Vec3{}) {
		l.Toon.Specular = srgbHex(sp.X, sp.Y, sp.Z)
		l.Toon.SpecularSize, l.Toon.SpecularSmoothness, l.Toon.SpecularStrands = m.Toon.SpecularSize, m.Toon.SpecularSmoothness, m.Toon.SpecularStrands
	}
	if m.HasOutline() && m.OutlineScreen {
		l.Outline = &ToonOutline{Color: srgbHex(m.OutlineColor.X, m.OutlineColor.Y, m.OutlineColor.Z), Width: m.OutlineWidth}
	}
	return l
}

// srgbHex writes a linear colour as sRGB "#rrggbb".
func srgbHex(r, g, b float32) string {
	return fmt.Sprintf("#%02x%02x%02x", unit8(linearToSRGB(float64(r))), unit8(linearToSRGB(float64(g))), unit8(linearToSRGB(float64(b))))
}

// drawsLook reports whether m shades as l gives a material to.
func drawsLook(m scenemodel.Material, l ToonLook) bool {
	want := m
	l.apply(&want)
	if m.Shading != want.Shading || m.OutlineColor != want.OutlineColor || m.OutlineWidth != want.OutlineWidth || m.OutlineScreen != want.OutlineScreen {
		return false
	}
	a, w := m.Toon, want.Toon
	if (a.Threshold == nil) != (w.Threshold == nil) || (a.Threshold != nil && *a.Threshold != *w.Threshold) {
		return false
	}
	a.Threshold, w.Threshold = nil, nil
	return a == w
}

// toonNameMark joins a material's name to its MaterialID in the names EncodeGLBToon exports parts under, which no other material has.
const toonNameMark = "#kiln-toon:"

// ExportedMaterialName is the name a material named name while EncodeGLBToon's encode runs, such as one an export report names, is exported under.
func ExportedMaterialName(name string) string {
	if i := strings.Index(name, toonNameMark); i >= 0 {
		return name[:i]
	}
	return name
}

// EncodeGLBToon runs encode, which writes b to a binary glTF, and writes into the result the looks b's parts draw with (partToonLooks of extra): each exported material gets its part's look in its extras and as VRMC_materials_mtoon, with the outline width mask of a look that has one baked from its parts' vertex colours (outlineMaskImage). The exporter writes no material extras and renames materials that share a name, so the parts are exported under names that carry their MaterialID, matched to their looks by those, then given back their own names, a material that shares one taking the next free ".001", ".002", ... suffix as the exporter does. An encode nested in another keeps the names the outer one gave, which writes the looks.
//
// A cel-shaded part draws neither metalness, roughness nor a normal map, so while encode runs those parts lose them and the tangents only a normal map reads, and the file carries none of them; b keeps them.
func EncodeGLBToon(b *scenemodel.Built, extra map[uint32]ToonLook, encode func() ([]byte, error)) ([]byte, error) {
	looks := partToonLooks(b, extra)
	if len(looks) == 0 {
		return encode()
	}
	type saved struct {
		p    *scenemodel.Part
		name string
		mat  scenemodel.Material
		tan  []math3d.Vec4
		lods [][]math3d.Vec4
	}
	var restore []saved
	byName := map[string]ToonLook{}
	rename := map[string]string{}
	masked := map[string][]*scenemodel.Part{}
	var maskNames []string
	for _, d := range b.Drawables {
		if d == nil {
			continue
		}
		for pi := range d.Parts {
			p := &d.Parts[pi]
			tm, ok := looks[p.MaterialID]
			if !ok || strings.Contains(p.Material.Name, toonNameMark) {
				continue
			}
			base := tm.name
			if base == "" {
				base = fmt.Sprintf("material_%d", p.MaterialID)
			}
			marked := fmt.Sprintf("%s%s%d", base, toonNameMark, p.MaterialID)
			sv := saved{p: p, name: p.Material.Name, mat: p.Material, tan: p.Mesh.Tangents}
			for li := range p.LODs {
				sv.lods = append(sv.lods, p.LODs[li].Mesh.Tangents)
				p.LODs[li].Mesh.Tangents = nil
			}
			restore = append(restore, sv)
			p.Material.Name = marked
			p.Material.MetallicRoughnessTexture, p.Material.RoughnessTexture = nil, nil
			p.Material.NormalTexture, p.Material.NormalScale = nil, 0
			p.Mesh.Tangents = nil
			byName[marked], rename[marked] = tm.look, base
			if tm.look.OutlineMask != nil {
				if _, ok := masked[marked]; !ok {
					maskNames = append(maskNames, marked)
				}
				masked[marked] = append(masked[marked], p)
			}
		}
	}
	defer func() {
		for _, s := range restore {
			s.mat.Name = s.name
			s.p.Material = s.mat
			s.p.Mesh.Tangents = s.tan
			for li, t := range s.lods {
				s.p.LODs[li].Mesh.Tangents = t
			}
		}
	}()
	glb, err := encode()
	if err != nil || len(byName) == 0 {
		return glb, err
	}
	masks := map[string][]byte{}
	for _, name := range maskNames {
		img := outlineMaskImage(masked[name], outlineMaskSize)
		if img == nil {
			continue
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return nil, err
		}
		masks[name] = buf.Bytes()
	}
	return writeGLBToon(glb, byName, rename, masks)
}

// outlineMaskSize is the side of the outline width masks EncodeGLBToon bakes: the alpha varies smoothly between vertices, so it needs far fewer texels than the base colour.
const outlineMaskSize = 512

// outlineMaskGutter is how many texels outlineMaskImage grows the charts by, so filtering at a chart's edge reads its own width.
const outlineMaskGutter = 4

// outlineMaskImage bakes the vertex colour alpha of parts into their texture space, size texels square, as grey (MToon reads the green channel), grown by outlineMaskGutter texels into the space around the charts, which is otherwise 1, the full width. It is nil when no part has both vertex colours and texture coordinates.
func outlineMaskImage(parts []*scenemodel.Part, size int) *image.Gray {
	img := image.NewGray(image.Rect(0, 0, size, size))
	set := make([]bool, size*size)
	any := false
	for _, p := range parts {
		m := p.Mesh
		n := len(m.Positions)
		if len(p.VertexColors) != n || len(m.UVs) != n {
			continue
		}
		any = true
		for t := 0; t+2 < len(m.Indices); t += 3 {
			v := [3]uint32{m.Indices[t], m.Indices[t+1], m.Indices[t+2]}
			rasterUVTriangle([3]math3d.Vec2{m.UVs[v[0]], m.UVs[v[1]], m.UVs[v[2]]}, size, size, func(x, y int, bary [3]float32) {
				o := y*size + x
				if set[o] {
					return
				}
				a := bary[0]*p.VertexColors[v[0]].W + bary[1]*p.VertexColors[v[1]].W + bary[2]*p.VertexColors[v[2]].W
				img.Pix[o] = uint8(clamp32(a, 0, 1)*255 + 0.5)
				set[o] = true
			})
		}
	}
	if !any {
		return nil
	}
	for range outlineMaskGutter {
		grown := slices.Clone(set)
		next := slices.Clone(img.Pix)
		for y := range size {
			for x := range size {
				o := y*size + x
				if set[o] {
					continue
				}
				for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
					nx, ny := x+d[0], y+d[1]
					if nx >= 0 && nx < size && ny >= 0 && ny < size && set[ny*size+nx] {
						next[o], grown[o] = img.Pix[ny*size+nx], true
						break
					}
				}
			}
		}
		set, img.Pix = grown, next
	}
	for o, ok := range set {
		if !ok {
			img.Pix[o] = 255
		}
	}
	return img
}

// appendGLBImage adds a PNG image, with a texture that samples it, to the glTF document doc whose binary chunk is bin, and returns the texture's index.
func appendGLBImage(doc map[string]json.RawMessage, bin *[]byte, data []byte) (int, error) {
	var views, images, textures []json.RawMessage
	for _, f := range []struct {
		key string
		dst *[]json.RawMessage
	}{{"bufferViews", &views}, {"images", &images}, {"textures", &textures}} {
		if raw, ok := doc[f.key]; ok {
			if err := json.Unmarshal(raw, f.dst); err != nil {
				return 0, fmt.Errorf("write glb toon: %s: %w", f.key, err)
			}
		}
	}
	for len(*bin)%4 != 0 {
		*bin = append(*bin, 0)
	}
	off := len(*bin)
	*bin = append(*bin, data...)
	views = append(views, json.RawMessage(fmt.Sprintf(`{"buffer":0,"byteOffset":%d,"byteLength":%d}`, off, len(data))))
	images = append(images, json.RawMessage(fmt.Sprintf(`{"bufferView":%d,"mimeType":"image/png"}`, len(views)-1)))
	textures = append(textures, json.RawMessage(fmt.Sprintf(`{"source":%d}`, len(images)-1)))
	var buffers []map[string]json.RawMessage
	if raw, ok := doc["buffers"]; ok {
		if err := json.Unmarshal(raw, &buffers); err != nil {
			return 0, fmt.Errorf("write glb toon: buffers: %w", err)
		}
	}
	if len(buffers) == 0 {
		buffers = append(buffers, map[string]json.RawMessage{})
	}
	buffers[0]["byteLength"] = json.RawMessage(fmt.Sprint(len(*bin)))
	var err error
	for key, v := range map[string]any{"bufferViews": views, "images": images, "textures": textures, "buffers": buffers} {
		if doc[key], err = json.Marshal(v); err != nil {
			return 0, err
		}
	}
	return len(textures) - 1, nil
}

// WriteGLBToon writes looks into the binary glTF glb, by material name: each named material gets the look in its extras, merged with the extras it has, and a VRMC_materials_mtoon extension, so it keeps its look through Kiln and draws the same in MToon renderers. Materials without a look, and every other part of the file, stay as they are.
func WriteGLBToon(glb []byte, looks map[string]ToonLook) ([]byte, error) {
	return writeGLBToon(glb, looks, nil, nil)
}

// writeGLBToon is WriteGLBToon that adds masks, PNG images by material name, to the file as the outlineWidthMultiplyTexture of those materials' MToon and, when masks is not nil, stores the toon materials' data in fewer bytes (shrinkGLBToon), then renames each material rename names to the name it maps to, or when another material of the file has that name, the name with the first free ".001", ".002", ... suffix.
func writeGLBToon(glb []byte, looks map[string]ToonLook, rename map[string]string, masks map[string][]byte) ([]byte, error) {
	if len(looks) == 0 {
		return glb, nil
	}
	if len(glb) < 20 || binary.LittleEndian.Uint32(glb[0:4]) != 0x46546C67 || binary.LittleEndian.Uint32(glb[16:20]) != 0x4E4F534A {
		return nil, errors.New("write glb toon: not a binary glTF with a JSON chunk")
	}
	jLen := int(binary.LittleEndian.Uint32(glb[12:16]))
	if 20+jLen > len(glb) {
		return nil, errors.New("write glb toon: truncated JSON chunk")
	}
	var bin []byte
	if rest := glb[20+jLen:]; len(rest) >= 8 {
		bLen := int(binary.LittleEndian.Uint32(rest[0:4]))
		if 8+bLen > len(rest) || binary.LittleEndian.Uint32(rest[4:8]) != 0x004E4942 {
			return nil, errors.New("write glb toon: malformed BIN chunk")
		}
		// Clipped, so an image appended to it never writes into glb.
		bin = slices.Clip(rest[8 : 8+bLen])
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(glb[20:20+jLen], &doc); err != nil {
		return nil, fmt.Errorf("write glb toon: %w", err)
	}
	var materials []map[string]json.RawMessage
	if raw, ok := doc["materials"]; ok {
		if err := json.Unmarshal(raw, &materials); err != nil {
			return nil, fmt.Errorf("write glb toon: materials: %w", err)
		}
	}
	changed := false
	toonMats, maskedMats := map[int]bool{}, map[int]bool{}
	for mi, m := range materials {
		var name string
		if raw, ok := m["name"]; ok {
			_ = json.Unmarshal(raw, &name)
		}
		l, ok := looks[name]
		if !ok {
			continue
		}
		extras := map[string]json.RawMessage{}
		if raw, ok := m["extras"]; ok {
			// Extras that are not an object cannot hold the look beside them; they give way to it.
			_ = json.Unmarshal(raw, &extras)
			if extras == nil {
				extras = map[string]json.RawMessage{}
			}
		}
		lb, err := json.Marshal(l)
		if err != nil {
			return nil, err
		}
		extras[ToonExtrasKey] = lb
		if m["extras"], err = json.Marshal(extras); err != nil {
			return nil, err
		}
		exts := map[string]json.RawMessage{}
		if raw, ok := m["extensions"]; ok {
			_ = json.Unmarshal(raw, &exts)
			if exts == nil {
				exts = map[string]json.RawMessage{}
			}
		}
		var maskTex json.RawMessage
		if img, ok := masks[name]; ok && l.OutlineMask != nil {
			idx, err := appendGLBImage(doc, &bin, img)
			if err != nil {
				return nil, err
			}
			maskTex = json.RawMessage(fmt.Sprintf(`{"index":%d}`, idx))
			maskedMats[mi] = true
		}
		toonMats[mi] = true
		if exts[extMToon], err = json.Marshal(mtoonOf(l, baseColorTextureInfo(m), maskTex)); err != nil {
			return nil, err
		}
		if m["extensions"], err = json.Marshal(exts); err != nil {
			return nil, err
		}
		changed = true
	}
	if len(rename) > 0 {
		taken := map[string]bool{}
		names := make([]string, len(materials))
		for i, m := range materials {
			if raw, ok := m["name"]; ok {
				_ = json.Unmarshal(raw, &names[i])
			}
			if _, ok := rename[names[i]]; !ok {
				taken[names[i]] = true
			}
		}
		for i, m := range materials {
			base, ok := rename[names[i]]
			if !ok {
				continue
			}
			name := base
			for n := 1; taken[name]; n++ {
				name = fmt.Sprintf("%s.%03d", base, n)
			}
			taken[name] = true
			raw, err := json.Marshal(name)
			if err != nil {
				return nil, err
			}
			m["name"] = raw
			changed = true
		}
	}
	if !changed {
		return glb, nil
	}
	var err error
	if doc["materials"], err = json.Marshal(materials); err != nil {
		return nil, err
	}
	// The export EncodeGLBToon writes, which bakes masks, is stored in fewer bytes; WriteGLBToon, which only adds looks, leaves the rest of the file as it is.
	if masks != nil {
		if bin, err = shrinkGLBToon(doc, bin, toonMats, maskedMats); err != nil {
			return nil, err
		}
	}
	var used []string
	if raw, ok := doc["extensionsUsed"]; ok {
		_ = json.Unmarshal(raw, &used)
	}
	if !slices.Contains(used, extMToon) {
		used = append(used, extMToon)
		if doc["extensionsUsed"], err = json.Marshal(used); err != nil {
			return nil, err
		}
	}
	js, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return packGLB(js, bin), nil
}

// baseColorTextureInfo returns the textureInfo of a glTF material's base colour texture, or nil.
func baseColorTextureInfo(m map[string]json.RawMessage) json.RawMessage {
	var pbr struct {
		BaseColorTexture json.RawMessage `json:"baseColorTexture"`
	}
	if raw, ok := m["pbrMetallicRoughness"]; ok && json.Unmarshal(raw, &pbr) == nil && len(pbr.BaseColorTexture) > 0 {
		return pbr.BaseColorTexture
	}
	return nil
}

// mtoon is the part of VRMC_materials_mtoon 1.0 a ToonLook sets.
type mtoon struct {
	SpecVersion                     string          `json:"specVersion"`
	ShadeColorFactor                [3]float32      `json:"shadeColorFactor"`
	ShadeMultiplyTexture            json.RawMessage `json:"shadeMultiplyTexture,omitempty"`
	ShadingShiftFactor              float32         `json:"shadingShiftFactor"`
	ShadingToonyFactor              float32         `json:"shadingToonyFactor"`
	GIEqualizationFactor            float32         `json:"giEqualizationFactor"`
	MatcapFactor                    [3]float32      `json:"matcapFactor"`
	ParametricRimColorFactor        [3]float32      `json:"parametricRimColorFactor"`
	ParametricRimFresnelPowerFactor float32         `json:"parametricRimFresnelPowerFactor"`
	ParametricRimLiftFactor         float32         `json:"parametricRimLiftFactor"`
	RimLightingMixFactor            float32         `json:"rimLightingMixFactor"`
	OutlineWidthMode                string          `json:"outlineWidthMode"`
	OutlineWidthFactor              float32         `json:"outlineWidthFactor,omitempty"`
	OutlineWidthMultiplyTexture     json.RawMessage `json:"outlineWidthMultiplyTexture,omitempty"`
	OutlineColorFactor              [3]float32      `json:"outlineColorFactor"`
	OutlineLightingMixFactor        float32         `json:"outlineLightingMixFactor"`
}

// mtoonReferenceHeight is the screen height in pixels a ToonOutline's width is converted at: MToon's screen-coordinate outline width is a share of the screen height, where NSGo Game's is pixels.
const mtoonReferenceHeight = 1080

// mtoonOf is l in MToon's terms. MToon's shade colour replaces the lit colour where NSGo Game's shadow colour scales the light, so the base colour texture multiplies the shade colour; MToon's lit-to-shade edge sits at N·L = -shadingShift, and its width, 2(1 - toony) in N·L, follows the band smoothness. maskTex, the textureInfo of the outline mask baked from l.OutlineMask's vertex alpha, or nil, multiplies the outline's width, which the mask's Max then widens to its widest.
func mtoonOf(l ToonLook, baseTex, maskTex json.RawMessage) mtoon {
	shade, ok := linearRGB(l.Toon.ShadowColor)
	if !ok {
		shade = [3]float32{}
	}
	bands := max(l.Toon.Bands, 2)
	toony := 1 - clamp32(l.Toon.Smoothness, 0, 0.5)*2/float32(bands)
	rim := clamp32(l.Toon.Rim, 0, 1)
	mt := mtoon{
		SpecVersion:                     "1.0",
		ShadeColorFactor:                shade,
		ShadeMultiplyTexture:            baseTex,
		ShadingShiftFactor:              clamp32(-l.Toon.Threshold, -1, 1),
		ShadingToonyFactor:              clamp32(toony, 0, 1),
		GIEqualizationFactor:            0.9,
		ParametricRimColorFactor:        [3]float32{rim, rim, rim},
		ParametricRimFresnelPowerFactor: 5,
		RimLightingMixFactor:            1,
		OutlineWidthMode:                "none",
		OutlineLightingMixFactor:        1,
	}
	if c, ok := linearRGB(l.RimColor); ok {
		mt.ParametricRimColorFactor = [3]float32{c[0] * rim, c[1] * rim, c[2] * rim}
	}
	if o := l.Outline; o != nil && o.Width > 0 {
		if c, ok := linearRGB(o.Color); ok {
			mt.OutlineWidthMode = "screenCoordinates"
			mt.OutlineWidthFactor = o.Width / mtoonReferenceHeight
			mt.OutlineColorFactor = c
			if m := l.OutlineMask; m != nil && m.Max > 0 && len(maskTex) > 0 {
				mt.OutlineWidthFactor *= m.Max
				mt.OutlineWidthMultiplyTexture = maskTex
			}
		}
	}
	return mt
}
