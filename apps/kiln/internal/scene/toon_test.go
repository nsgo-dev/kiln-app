package scene

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/scenemodel"
)

func TestToonLookApply(t *testing.T) {
	l := ToonLook{Toon: ToonBands{Bands: 2, Smoothness: 0.9, Threshold: -0.3, ShadowColor: "#ffffff", Rim: 0.2}, Outline: &ToonOutline{Color: "#000000", Width: 1.5}}
	m := scenemodel.Material{Rim: render3d.RimFeature{Amount: 1}}
	l.apply(&m)
	if m.Shading != scenemodel.MaterialToon || m.Toon.Bands != 2 || m.Toon.Rim != 0.2 {
		t.Fatalf("toon = %+v, shading %v", m.Toon, m.Shading)
	}
	if m.Toon.Smoothness != 0.5 {
		t.Errorf("smoothness 0.9 = %v, want it clamped to 0.5", m.Toon.Smoothness)
	}
	if m.Toon.Threshold == nil || *m.Toon.Threshold != -0.3 {
		t.Errorf("threshold = %v, want -0.3", m.Toon.Threshold)
	}
	if m.Toon.ShadowColor != (math3d.Vec3{X: 1, Y: 1, Z: 1}) {
		t.Errorf("shadow colour = %v, want linear white", m.Toon.ShadowColor)
	}
	if !m.OutlineScreen || m.OutlineWidth != 1.5 || m.OutlineColor != (math3d.Vec4{W: 1}) {
		t.Errorf("outline = %v %v %v", m.OutlineColor, m.OutlineWidth, m.OutlineScreen)
	}
	// A look without an outline takes away the one the material had.
	(ToonLook{Toon: ToonBands{Bands: 3}}).apply(&m)
	if m.OutlineWidth != 0 || m.OutlineColor.W != 0 {
		t.Errorf("outline kept: %v %v", m.OutlineColor, m.OutlineWidth)
	}
}

// toonTestGLB is a binary glTF of the JSON document js with an empty binary chunk.
func toonTestGLB(t *testing.T, js string) []byte {
	t.Helper()
	return packGLB([]byte(js), []byte{0, 0, 0, 0})
}

func glbJSON(t *testing.T, glb []byte) map[string]json.RawMessage {
	t.Helper()
	n := int(binary.LittleEndian.Uint32(glb[12:16]))
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(glb[20:20+n], &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestWriteGLBToon(t *testing.T) {
	in := toonTestGLB(t, `{"asset":{"version":"2.0"},"extensionsUsed":["KHR_texture_transform"],"materials":[
		{"name":"hair","pbrMetallicRoughness":{"baseColorTexture":{"index":3,"texCoord":0}},"extras":{"note":"keep"}},
		{"name":"cloth"},
		{"name":"other","extras":{"note":"untouched"}}]}`)
	looks := map[string]ToonLook{
		"hair":  {Part: "hair", Toon: ToonBands{Bands: 2, Smoothness: 0.05, Threshold: 0.05, ShadowColor: "#a9b2dc", Rim: 0.2}, Outline: &ToonOutline{Color: "#2a404d", Width: 1.62}},
		"cloth": {Part: "cloth", Toon: ToonBands{Bands: 2, Threshold: -0.25}},
	}
	out, err := WriteGLBToon(in, looks)
	if err != nil {
		t.Fatal(err)
	}
	// Writing again changes nothing: the looks replace themselves and the extension is declared once.
	again, err := WriteGLBToon(out, looks)
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != string(out) {
		t.Error("a second WriteGLBToon changed the file")
	}
	doc := glbJSON(t, out)
	var used []string
	_ = json.Unmarshal(doc["extensionsUsed"], &used)
	if len(used) != 2 || used[1] != extMToon {
		t.Errorf("extensionsUsed = %v", used)
	}
	var mats []struct {
		Name       string                     `json:"name"`
		Extras     map[string]json.RawMessage `json:"extras"`
		Extensions map[string]json.RawMessage `json:"extensions"`
	}
	if err := json.Unmarshal(doc["materials"], &mats); err != nil {
		t.Fatal(err)
	}
	if string(mats[0].Extras["note"]) != `"keep"` {
		t.Errorf("hair extras lost their note: %s", mats[0].Extras)
	}
	var hair ToonLook
	if err := json.Unmarshal(mats[0].Extras[ToonExtrasKey], &hair); err != nil || hair.Outline == nil || hair.Outline.Width != 1.62 || hair.Toon.ShadowColor != "#a9b2dc" {
		t.Errorf("hair look = %+v (%v)", hair, err)
	}
	var mt map[string]any
	if err := json.Unmarshal(mats[0].Extensions[extMToon], &mt); err != nil {
		t.Fatal(err)
	}
	if mt["specVersion"] != "1.0" || mt["outlineWidthMode"] != "screenCoordinates" || math.Abs(mt["outlineWidthFactor"].(float64)-1.62/1080) > 1e-6 {
		t.Errorf("hair MToon = %v", mt)
	}
	if tex, _ := mt["shadeMultiplyTexture"].(map[string]any); tex == nil || tex["index"] != 3.0 {
		t.Errorf("shadeMultiplyTexture = %v, want the base colour texture", mt["shadeMultiplyTexture"])
	}
	if mt["shadingShiftFactor"].(float64) != -0.05 {
		t.Errorf("shadingShiftFactor = %v, want -threshold", mt["shadingShiftFactor"])
	}
	var cloth map[string]any
	_ = json.Unmarshal(mats[1].Extensions[extMToon], &cloth)
	if cloth["outlineWidthMode"] != "none" || cloth["shadeMultiplyTexture"] != nil {
		t.Errorf("untextured cloth without an outline: MToon = %v", cloth)
	}
	if _, ok := mats[2].Extensions[extMToon]; ok || string(mats[2].Extras["note"]) != `"untouched"` || mats[2].Extras[ToonExtrasKey] != nil {
		t.Errorf("material without a look changed: %+v", mats[2])
	}
	// No look for any material leaves the bytes as they are.
	if same, err := WriteGLBToon(in, map[string]ToonLook{"nothing": {}}); err != nil || string(same) != string(in) {
		t.Errorf("unmatched looks rewrote the file (%v)", err)
	}
	if _, err := WriteGLBToon([]byte("not a glb"), looks); err == nil {
		t.Error("WriteGLBToon accepted a file that is not a glb")
	}
}

func TestToonLookOfAndMToonExtension(t *testing.T) {
	withLook := gltf.Material{Name: "hair", Extras: json.RawMessage(`{"kilnToon":{"toon":{"bands":2,"threshold":0.1}}}`), Extensions: map[string]json.RawMessage{extMToon: json.RawMessage(`{}`)}}
	if l, ok := toonLookOf(&withLook); !ok || l.Toon.Bands != 2 || l.Toon.Threshold != 0.1 {
		t.Errorf("toonLookOf = %+v %v", l, ok)
	}
	for _, extras := range []string{``, `[1]`, `{"kilnToon":{"toon":{"bands":0}}}`, `{"other":1}`} {
		if _, ok := toonLookOf(&gltf.Material{Extras: json.RawMessage(extras)}); ok {
			t.Errorf("toonLookOf(%q) found a look", extras)
		}
	}
	doc := &gltf.Document{ExtensionsUsed: []string{extMToon}, Materials: []gltf.Material{withLook}}
	if exts := UnhandledModelExtensions(doc); len(exts) != 0 {
		t.Errorf("MToon written from toon looks reported as dropped: %v", exts)
	}
	if !HasToonMaterials(doc) {
		t.Error("HasToonMaterials = false for a model whose one material has a look")
	}
	doc.Materials = append(doc.Materials, gltf.Material{Name: "vroid", Extensions: map[string]json.RawMessage{extMToon: json.RawMessage(`{}`)}})
	if exts := UnhandledModelExtensions(doc); len(exts) != 1 || exts[0] != extMToon {
		t.Errorf("MToon of another tool not reported: %v", exts)
	}
	if HasToonMaterials(doc) {
		t.Error("HasToonMaterials = true with a material without a look")
	}
}

// TestVolumeForSubsurfaceIsHandled checks that KHR_materials_volume goes unreported when it only makes a subsurface solid, as NSGo Game's exporter writes it, and is reported on a material without one.
func TestVolumeForSubsurfaceIsHandled(t *testing.T) {
	doc := &gltf.Document{ExtensionsUsed: []string{"KHR_materials_diffuse_transmission", extVolume}, Materials: []gltf.Material{{Name: "wax", DiffuseTransmission: &gltf.DiffuseTransmission{Factor: 0.5}, Volume: &gltf.Volume{}}}}
	if exts := UnhandledModelExtensions(doc); len(exts) != 0 {
		t.Errorf("a solid subsurface's volume reported as dropped: %v", exts)
	}
	doc.Materials = append(doc.Materials, gltf.Material{Name: "glass", Volume: &gltf.Volume{}})
	if exts := UnhandledModelExtensions(doc); len(exts) != 1 || exts[0] != extVolume {
		t.Errorf("a volume without a subsurface not reported: %v", exts)
	}
}

func TestToonFaceNormal(t *testing.T) {
	h := toonHeadShape{center: math3d.Vec3{Y: 1}, radii: math3d.Vec3{X: 0.1, Y: 0.12, Z: 0.1}, facing: math3d.Vec3{Z: 1}, chinY: 0.9, neckY: 0.86}
	// The side of a nose at the front of the face faces sideways; turned fully, it faces the front as a ball would there.
	p := math3d.Vec3{Y: 1, Z: 0.1}
	side := math3d.Vec3{X: 1}
	if n := h.faceNormal(p, side, 1); n.Dot(math3d.Vec3{Z: 1}) < 0.999 {
		t.Errorf("fully turned normal = %v, want +Z", n)
	}
	if n := h.faceNormal(p, side, 0); n != side {
		t.Errorf("share 0 changed the normal to %v", n)
	}
	half := h.faceNormal(p, side, 0.5)
	if half.Dot(side) < 0.6 || half.Dot(math3d.Vec3{Z: 1}) < 0.6 {
		t.Errorf("half turned normal = %v, want between +X and +Z", half)
	}
	// Under the chin, at the neck, the mesh keeps its own normal.
	if n := h.faceNormal(math3d.Vec3{Y: 0.86, Z: 0.05}, side, 1); n.Dot(side) < 0.999 {
		t.Errorf("normal at the neck = %v, want it kept", n)
	}
}

func TestPaintToonTriangle(t *testing.T) {
	tex := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for i := range tex.Pix {
		tex.Pix[i] = 100
	}
	p := scenemodel.Part{Mesh: render3d.Mesh{
		Positions: []math3d.Vec3{{}, {X: 1}, {Y: 1}},
		UVs:       []math3d.Vec2{{X: 0.25, Y: 0.25}, {X: 0.75, Y: 0.25}, {X: 0.25, Y: 0.75}},
		Indices:   []uint32{0, 1, 2},
	}}
	d := &scenemodel.Drawable{Parts: []scenemodel.Part{p}}
	s := &toonSrc{d: d, tex: tex, wpos: p.Mesh.Positions, wnrm: []math3d.Vec3{{Z: 1}, {Z: 1}, {Z: 1}}}
	dst := image.NewNRGBA(tex.Rect)
	copy(dst.Pix, tex.Pix)
	n := paintToonTriangle(s, &toonTri{v: [3]uint32{0, 1, 2}}, dst, func(_, _ math3d.Vec3, c [3]float32) ([3]float32, bool) {
		return [3]float32{1, 0, 0}, true
	})
	if n == 0 {
		t.Fatal("painted no texel")
	}
	if got := dst.NRGBAAt(3, 3); got != (color.NRGBA{R: 255, A: 100}) {
		t.Errorf("texel inside the triangle = %v, want red", got)
	}
	// Texels well past the hypotenuse, more than the texel of widening, stay as they were.
	if got := dst.NRGBAAt(6, 6); got != (color.NRGBA{R: 100, G: 100, B: 100, A: 100}) {
		t.Errorf("texel outside the triangle = %v", got)
	}
}

func TestToonSubPartKeepsSkinAndTurnsNormals(t *testing.T) {
	p := scenemodel.Part{
		Mesh: render3d.Mesh{
			Positions: []math3d.Vec3{{}, {X: 1}, {Y: 1}, {X: 1, Y: 1}},
			Normals:   []math3d.Vec3{{Z: 1}, {Z: 1}, {Z: 1}, {Z: 1}},
			UVs:       []math3d.Vec2{{}, {X: 1}, {Y: 1}, {X: 1, Y: 1}},
			Indices:   []uint32{0, 1, 2, 1, 3, 2},
		},
		VertexColors: []math3d.Vec4{{X: 1}, {Y: 1}, {Z: 1}, {W: 1}},
		Skin:         &scenemodel.PartSkin{Joints: [][4]uint16{{0}, {1}, {2}, {3}}, Weights: []math3d.Vec4{{X: 1}, {X: 1}, {X: 1}, {X: 1}}},
		Material:     scenemodel.Material{Roughness: 0.4},
	}
	turned := make([]math3d.Vec3, 4)
	turned[3] = math3d.Vec3{X: 1}
	sub, ok := toonSubPart(&p, []int{0, 1}, 1, turned, true, nil)
	if !ok {
		t.Fatal("no part for triangle 1")
	}
	if len(sub.Mesh.Positions) != 3 || len(sub.Mesh.Indices) != 3 || sub.Mesh.Positions[1] != (math3d.Vec3{X: 1, Y: 1}) {
		t.Errorf("mesh = %+v", sub.Mesh)
	}
	if sub.Skin == nil || sub.Skin.Joints[1] != [4]uint16{3} || len(sub.VertexColors) != 3 || sub.VertexColors[1].W != 1 {
		t.Errorf("skin %+v, colours %v did not follow the vertices", sub.Skin, sub.VertexColors)
	}
	if sub.Mesh.Normals[1] != (math3d.Vec3{X: 1}) || sub.Mesh.Normals[0] != (math3d.Vec3{Z: 1}) {
		t.Errorf("normals = %v, want vertex 3 turned and the rest kept", sub.Mesh.Normals)
	}
	if sub.Material.Roughness != 0.4 {
		t.Error("material not kept")
	}
	if _, ok := toonSubPart(&p, []int{0, 0}, 1, nil, false, nil); ok {
		t.Error("made a part with no triangles")
	}
}

func TestToonCharacterRefusesLODs(t *testing.T) {
	b := colorBuilt(render3d.Mesh{
		Positions: []math3d.Vec3{{}, {X: 1}, {Y: 1}},
		Indices:   []uint32{0, 1, 2},
	}, nil)
	b.Drawables[0].Parts[0].LODs = []scenemodel.PartLOD{{}}
	_, _, err := ToonCharacter(b, ToonOptions{})
	if me, ok := errors.AsType[*MeshModifierError](err); !ok || me.Modifier != "-toon" {
		t.Errorf("err = %v, want a -toon MeshModifierError", err)
	}
}

func TestOutlineColorKeepsHue(t *testing.T) {
	skin := outlineColor([3]float32{0.95, 0.8, 0.72})
	hair := outlineColor([3]float32{0.6, 0.7, 0.8})
	for _, c := range []struct{ name, got string }{{"skin", skin}, {"hair", hair}} {
		var r, g, b int
		if _, err := fmt.Sscanf(c.got, "#%02x%02x%02x", &r, &g, &b); err != nil {
			t.Fatalf("%s outline %q: %v", c.name, c.got, err)
		}
		if max(r, g, b) > 127 {
			t.Errorf("%s outline %s is not dark", c.name, c.got)
		}
		if c.name == "skin" && !(r > g && g > b) {
			t.Errorf("skin outline %s lost the skin's warm hue", c.got)
		}
		if c.name == "hair" && !(b > r) {
			t.Errorf("hair outline %s lost the hair's blue", c.got)
		}
	}
}
