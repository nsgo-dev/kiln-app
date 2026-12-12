package cli

import (
	"encoding/json"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/scene3d"
	"github.com/nsgo-dev/game/pkg/scenemodel"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/render"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

// Cells of the toon figure's texture atlas, each a 16-texel square of one colour.
const (
	cellSkin = iota
	cellHair
	cellCloth
	cellEye
	cellBrooch
	cellCount
)

var toonFigureColors = [cellCount]color.NRGBA{
	cellSkin:  {R: 246, G: 216, B: 200, A: 255},
	cellHair:  {R: 150, G: 176, B: 200, A: 255},
	cellCloth: {R: 70, G: 120, B: 210, A: 255},
	cellEye:   {R: 40, G: 50, B: 110, A: 255},
	// Near enough the skin's tone, triangle by triangle, to pass for skin, but much more saturated.
	cellBrooch: {R: 240, G: 180, B: 150, A: 255},
}

// toonFigureMesh is an upright 1.18 m figure as an image-to-3D generator makes one: one surface, split only where its colour changes, a cloth body with an orange brooch on skin legs, a skin neck and a head whose front is skin with two painted eyes and whose top and back are hair, each triangle's UVs inside its colour's cell.
func toonFigureMesh() render3d.Mesh {
	var m render3d.Mesh
	type key struct {
		p    math3d.Vec3
		cell int
	}
	ids := map[key]uint32{}
	add := func(ps [3]math3d.Vec3, ns [3]math3d.Vec3, cell int) {
		u0 := (float32(cell) + 0.5) / cellCount
		w := 0.4 / float32(cellCount)
		for k := range 3 {
			id, ok := ids[key{ps[k], cell}]
			if !ok {
				id = uint32(len(m.Positions))
				ids[key{ps[k], cell}] = id
				p := ps[k]
				m.Positions = append(m.Positions, p)
				m.Normals = append(m.Normals, ns[k])
				// UVs that vary over the surface inside the cell, so triangles cover texels and shared vertices keep one UV.
				m.UVs = append(m.UVs, math3d.Vec2{X: u0 + w*float32(math.Sin(float64(37*p.X+11*p.Z))), Y: 0.5 + 0.4*float32(math.Sin(float64(29*p.Y+7*p.Z)))})
			}
			m.Indices = append(m.Indices, id)
		}
	}
	const segs = 32
	// A cylinder from y0 to y1, its cells by height.
	cylinder := func(r, y0, y1 float32, rings int, cell func(y float32, a float64) int) {
		for i := range rings {
			ya, yb := y0+(y1-y0)*float32(i)/float32(rings), y0+(y1-y0)*float32(i+1)/float32(rings)
			for j := range segs {
				a0, a1 := 2*math.Pi*float64(j)/segs, 2*math.Pi*float64((j+1)%segs)/segs
				p := func(a float64, y float32) math3d.Vec3 {
					return math3d.Vec3{X: r * float32(math.Sin(a)), Y: y, Z: r * float32(math.Cos(a))}
				}
				n := func(a float64) math3d.Vec3 { return math3d.Vec3{X: float32(math.Sin(a)), Z: float32(math.Cos(a))} }
				c := cell((ya+yb)/2, (a0+a1)/2)
				add([3]math3d.Vec3{p(a0, ya), p(a1, ya), p(a1, yb)}, [3]math3d.Vec3{n(a0), n(a1), n(a1)}, c)
				add([3]math3d.Vec3{p(a0, ya), p(a1, yb), p(a0, yb)}, [3]math3d.Vec3{n(a0), n(a1), n(a0)}, c)
			}
		}
	}
	cylinder(0.12, 0, 0.95, 40, func(y float32, a float64) int {
		switch {
		case y < 0.35:
			return cellSkin
		case y > 0.8 && y < 0.88 && (a < 0.4 || a > 2*math.Pi-0.4):
			return cellBrooch
		}
		return cellCloth
	})
	cylinder(0.035, 0.95, 1.03, 6, func(float32, float64) int { return cellSkin })
	// The head: a sphere of radius 0.08 at y = 1.1.
	center := math3d.Vec3{Y: 1.1}
	const rings = 32
	headCell := func(p math3d.Vec3) int {
		d := p.Sub(center)
		for _, ex := range []float32{-0.03, 0.03} {
			if dx, dy := d.X-ex, d.Y-0.01; d.Z > 0.05 && dx*dx+dy*dy < 0.014*0.014 {
				return cellEye
			}
		}
		if d.Z > 0.025 && d.Y < 0.045 {
			return cellSkin
		}
		return cellHair
	}
	for i := range rings {
		t0, t1 := math.Pi*float64(i)/rings, math.Pi*float64(i+1)/rings
		for j := range segs * 2 {
			a0, a1 := 2*math.Pi*float64(j)/(segs*2), 2*math.Pi*float64((j+1)%(segs*2))/(segs*2)
			dir := func(t, a float64) math3d.Vec3 {
				if t == 0 || t == math.Pi {
					return math3d.Vec3{Y: float32(math.Cos(t))}
				}
				return math3d.Vec3{X: float32(math.Sin(t) * math.Sin(a)), Y: float32(math.Cos(t)), Z: float32(math.Sin(t) * math.Cos(a))}
			}
			ds := [4]math3d.Vec3{dir(t0, a0), dir(t1, a0), dir(t1, a1), dir(t0, a1)}
			var ps [4]math3d.Vec3
			for k := range ps {
				ps[k] = center.Add(ds[k].Scale(0.08 - mouthDent(ds[k])))
			}
			ctr := ps[0].Add(ps[1]).Add(ps[2]).Add(ps[3]).Scale(0.25)
			c := headCell(ctr)
			// The poles' quads are triangles.
			if i < rings-1 {
				add([3]math3d.Vec3{ps[0], ps[1], ps[2]}, [3]math3d.Vec3{ds[0], ds[1], ds[2]}, c)
			}
			if i > 0 {
				add([3]math3d.Vec3{ps[0], ps[2], ps[3]}, [3]math3d.Vec3{ds[0], ds[2], ds[3]}, c)
			}
		}
	}
	return m
}

// mouthDent is how far the toon figure's head sinks in, in metres, along direction d from its centre: a groove one ring of vertices wide across the lower front of the face, where a generator models the line of the lips.
func mouthDent(d math3d.Vec3) float32 {
	if d.Z > 0.8 && math.Abs(float64(d.X)) < 0.3 && math.Abs(float64(d.Y+0.45)) < 0.05 {
		return 0.003
	}
	return 0
}

// writeToonFigure writes the toon figure as a .glb with one blended, double-sided material over its atlas and a flat normal map, as a generator's single material, and returns its path.
func writeToonFigure(t *testing.T, dir string) string {
	t.Helper()
	atlas := image.NewNRGBA(image.Rect(0, 0, 16*cellCount, 16))
	normal := image.NewNRGBA(atlas.Rect)
	for y := range 16 {
		for x := range 16 * cellCount {
			atlas.SetNRGBA(x, y, toonFigureColors[x/16])
			normal.SetNRGBA(x, y, color.NRGBA{R: 128, G: 128, B: 255, A: 255})
		}
	}
	root := scene3d.NewNode("root")
	layer := scene3d.NewNode("main")
	_ = root.AddChild(layer)
	n := scene3d.NewNode("figure")
	_ = layer.AddChild(n)
	mat := scenemodel.Material{
		Name:             "Material.001",
		BaseColor:        math3d.Vec4{X: 1, Y: 1, Z: 1, W: 1},
		BaseColorTexture: &scenemodel.Texture{Name: "albedo", Image: atlas},
		NormalTexture:    &scenemodel.Texture{Name: "normal", Image: normal},
		Roughness:        0.6,
		AlphaMode:        render3d.AlphaBlend,
		DoubleSided:      true,
	}
	d := &scenemodel.Drawable{Node: n, Object: "figure", Parts: []scenemodel.Part{{Mesh: toonFigureMesh(), MeshID: 1, Material: mat, MaterialID: 1}}}
	b := &scenemodel.Built{
		Drawables: []*scenemodel.Drawable{d},
		Layers:    map[string]*scene3d.Node{"main": layer},
		Objects:   map[string]*scene3d.Node{"figure": n},
	}
	data, err := scene.EncodeGLBFull(b, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "figure.glb")
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// glbMaterialsJSON is the materials of the .glb at path, by name.
func glbMaterialsJSON(t *testing.T, path string) map[string]map[string]json.RawMessage {
	t.Helper()
	doc, _ := glbParts(t, path)
	var mats []map[string]json.RawMessage
	if err := json.Unmarshal(doc["materials"], &mats); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]json.RawMessage{}
	for _, m := range mats {
		var name string
		_ = json.Unmarshal(m["name"], &name)
		out[name] = m
	}
	return out
}

// partCells counts, per material name, the atlas cells the triangles of b's parts sample at their UV centroids.
func partCells(t *testing.T, path string) map[string][cellCount]int {
	t.Helper()
	dir := filepath.Dir(path)
	sc, ds, err := scene.LoadBytes(filepath.Join(dir, "w.scene.yaml"), scene.WrapModelYAML("w", "w", filepath.Base(path)), scene.LoadOptions{FS: os.DirFS(dir)})
	if err != nil || diag.HasErrors(ds) {
		t.Fatalf("load %s: %v %v", path, err, ds)
	}
	doc := sc.Built.Models["w"].Doc
	out := map[string][cellCount]int{}
	for _, d := range sc.Built.Drawables {
		ni := -1
		for i, node := range sc.Built.Models["w"].Nodes {
			if node == d.Node {
				ni = i
			}
		}
		if ni < 0 {
			continue
		}
		prims := doc.Meshes[doc.Nodes[ni].Mesh].Primitives
		for pi, p := range d.Parts {
			name := doc.Materials[prims[pi].Material].Name
			counts := out[name]
			for k := 0; k+2 < len(p.Mesh.Indices); k += 3 {
				u := (p.Mesh.UVs[p.Mesh.Indices[k]].X + p.Mesh.UVs[p.Mesh.Indices[k+1]].X + p.Mesh.UVs[p.Mesh.Indices[k+2]].X) / 3
				counts[min(int(u*cellCount), cellCount-1)]++
			}
			out[name] = counts
		}
	}
	return out
}

func TestMeshToonCLI(t *testing.T) {
	dir := t.TempDir()
	in := writeToonFigure(t, dir)
	out := filepath.Join(dir, "toon.glb")
	code, stdout, stderr := runCapture(t, "mesh", in, "-toon", "-o", out, "-json")
	if code != ExitOK {
		t.Fatalf("mesh -toon: exit %d, stdout=%s stderr=%s", code, stdout, stderr)
	}
	var res meshResult
	decodeOne(t, stdout, &res)
	if res.Toon == nil || len(res.Toon.Parts) != 4 || res.Toon.Head == nil {
		t.Fatalf("toon report = %+v", res.Toon)
	}
	h := res.Toon.Head
	t.Logf("head %+v, face vertices %d, mouth texels %d", *h, res.Toon.FaceVertices, res.Toon.MouthTexels)
	if math.Abs(float64(h.Center[1]-1.1)) > 0.04 || h.ChinY < 0.99 || h.ChinY > 1.07 || h.NeckY >= h.ChinY || h.Facing[2] < 0.9 {
		t.Errorf("head = %+v, want it around y = 1.1 facing +Z, the chin above the neck", *h)
	}
	if res.Toon.FaceVertices == 0 || res.Toon.MouthTexels == 0 {
		t.Errorf("face vertices %d, mouth texels %d, want both", res.Toon.FaceVertices, res.Toon.MouthTexels)
	}

	cells := partCells(t, out)
	t.Logf("cells by part: %v", cells)
	if c := cells["face"]; c[cellEye] == 0 || c[cellSkin] == 0 || c[cellHair]+c[cellCloth] > 0 {
		t.Errorf("face = %v, want the face's skin and its painted eyes only", c)
	}
	if c := cells["hair"]; c[cellHair] == 0 || c[cellEye]+c[cellSkin]+c[cellCloth] > 0 {
		t.Errorf("hair = %v, want hair only", c)
	}
	if c := cells["skin"]; c[cellSkin] == 0 || c[cellEye]+c[cellHair]+c[cellCloth]+c[cellBrooch] > 0 {
		t.Errorf("skin = %v, want neck and legs only", c)
	}
	if c := cells["cloth"]; c[cellCloth] == 0 || c[cellBrooch] == 0 || c[cellEye]+c[cellHair]+c[cellSkin] > 0 {
		t.Errorf("cloth = %v, want the cloth and its brooch only", c)
	}

	mats := glbMaterialsJSON(t, out)
	for _, name := range []string{"face", "skin", "hair", "cloth"} {
		m := mats[name]
		if m == nil {
			t.Fatalf("no %s material in %v", name, mats)
		}
		var extras map[string]scene.ToonLook
		if err := json.Unmarshal(m["extras"], &extras); err != nil || extras[scene.ToonExtrasKey].Part != name {
			t.Errorf("%s extras = %s", name, m["extras"])
		}
		if !strings.Contains(string(m["extensions"]), "VRMC_materials_mtoon") {
			t.Errorf("%s has no MToon: %s", name, m["extensions"])
		}
	}
	if a := string(mats["hair"]["alphaMode"]); a != "" && a != `"OPAQUE"` {
		t.Errorf("hair alphaMode = %s, want opaque", a)
	}
	// Cel shading reads neither normal nor metal-roughness maps, so no part carries them.
	for name, m := range mats {
		if m["normalTexture"] != nil || strings.Contains(string(m["pbrMetallicRoughness"]), "metallicRoughnessTexture") {
			t.Errorf("%s kept a normal %s or metal-roughness map: %s", name, m["normalTexture"], m["pbrMetallicRoughness"])
		}
	}

	// kiln import stages the model for toon shading with its own looks, laying no material over them, and Kiln draws each part with its look.
	scenePath := filepath.Join(dir, "toon.scene.yaml")
	code, stdout, stderr = runCapture(t, "import", out, "-o", scenePath, "-json")
	if code != ExitOK {
		t.Fatalf("import: exit %d, stderr=%s", code, stderr)
	}
	var imp importResult
	decodeOne(t, stdout, &imp)
	sceneYAML, _ := os.ReadFile(scenePath)
	if len(imp.MaterialFiles) != 1 || strings.Contains(string(sceneYAML), "materialOverlay") || !strings.Contains(string(sceneYAML), "tonemapping: none") {
		t.Errorf("import of a model with toon looks: files %v\n%s", imp.MaterialFiles, sceneYAML)
	}
	for _, d := range imp.Diagnostics {
		if strings.Contains(d.Message, "VRMC_materials_mtoon") {
			t.Errorf("import warns about the MToon Kiln wrote: %s", d.Message)
		}
	}
	sc, ds, err := scene.Load(scenePath, scene.LoadOptions{})
	if err != nil || diag.HasErrors(ds) {
		t.Fatalf("load: %v %v", err, ds)
	}
	widths := map[float32]bool{}
	for _, d := range sc.Built.Drawables {
		if d.Object != "toon" {
			continue
		}
		for _, p := range d.Parts {
			if p.Material.Shading != scenemodel.MaterialToon {
				t.Errorf("a part draws with shading %v, want toon", p.Material.Shading)
			}
			widths[p.Material.OutlineWidth] = true
		}
	}
	if len(widths) != 4 {
		t.Errorf("outline widths %v, want the four parts' own", widths)
	}

	// The hair's angel ring is a toon strand highlight the shader draws: it lights a band of the hair beyond its plain cel shading.
	var hair []*scenemodel.Material
	for _, d := range sc.Built.Drawables {
		for i := range d.Parts {
			if m := &d.Parts[i].Material; m.Toon.SpecularStrands && m.Toon.Specular != (math3d.Vec3{}) {
				hair = append(hair, m)
			}
		}
	}
	if len(hair) == 0 {
		t.Fatal("no part draws the hair's strand highlight")
	}
	frame := func(spec math3d.Vec3) *image.RGBA {
		for _, m := range hair {
			m.Toon.Specular = spec
		}
		sess, err := render.NewSession(sc.Built, render.Options{W: 64, H: 64, MSAA: 1})
		if err != nil {
			t.Fatal(err)
		}
		defer sess.Close()
		// Close on the head from in front and above, where the key light reaches the crown.
		head := math3d.Vec3{X: h.Center[0], Y: h.Center[1], Z: h.Center[2]}
		cam := scene3d.NewPerspectiveCamera(head.Add(math3d.Vec3{Y: 0.2, Z: 0.25}), 40*math.Pi/180, 1, 0.01, 10)
		cam.LookAt(head, math3d.Vec3{Y: 1})
		img, _, err := sess.Frame(cam)
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	spec := hair[0].Toon.Specular
	ring, plain := frame(spec), frame(math3d.Vec3{})
	brighter := 0
	for i := 0; i < len(ring.Pix); i += 4 {
		if int(ring.Pix[i])+int(ring.Pix[i+1])+int(ring.Pix[i+2]) > int(plain.Pix[i])+int(plain.Pix[i+1])+int(plain.Pix[i+2])+30 {
			brighter++
		}
	}
	if brighter < 20 {
		t.Errorf("the hair's angel ring lights %d pixels, want a visible band", brighter)
	}

	// A later pass keeps the looks, and -target-tris with -toon counts the whole model.
	dec := filepath.Join(dir, "dec.glb")
	if code, stdout, stderr := runCapture(t, "mesh", out, "-decimate", "0.5", "-o", dec); code != ExitOK {
		t.Fatalf("mesh -decimate: exit %d, %s %s", code, stdout, stderr)
	}
	for name, m := range glbMaterialsJSON(t, dec) {
		if !strings.Contains(string(m["extras"]), scene.ToonExtrasKey) {
			t.Errorf("%s lost its look in a later kiln mesh pass", name)
		}
	}
	// -target-tris with -toon budgets the whole model exactly, and -protect head moves the budget from the clothes to the face and hair, as on the unsplit model.
	budget := filepath.Join(dir, "budget.glb")
	code, stdout, stderr = runCapture(t, "mesh", in, "-toon", "-target-tris", "4000", "-protect", "head", "-o", budget, "-json")
	if code != ExitOK {
		t.Fatalf("mesh -toon -target-tris: exit %d, %s", code, stderr)
	}
	var bres meshResult
	decodeOne(t, stdout, &bres)
	if bres.AfterTriangles > 4000 || bres.AfterTriangles < 3990 {
		t.Errorf("-toon -target-tris 4000 left %d triangles, want 4000 over the whole model, never more", bres.AfterTriangles)
	}
	full := map[string]int{}
	for _, p := range bres.Toon.Parts {
		full[p.Material] = p.Triangles
	}
	kept := map[string]float64{}
	for name, c := range partCells(t, budget) {
		n := 0
		for _, k := range c {
			n += k
		}
		kept[name] = float64(n) / float64(full[name])
	}
	t.Logf("share kept by part: %v", kept)
	if kept["face"] <= kept["cloth"] || kept["hair"] <= kept["cloth"] {
		t.Errorf("-protect head kept %v of each part, want the face and hair finer than the clothes", kept)
	}
	if gaps := partBorderGaps(t, budget); gaps > 0 {
		t.Errorf("%d vertices on a part's border meet no other part after decimation", gaps)
	}

	// -look pbr would light the parts' own toon looks with the physically based rig, which blows them out.
	if code, _, stderr := runCapture(t, "import", out, "-look", "pbr", "-o", filepath.Join(dir, "pbr.scene.yaml")); code != ExitUsage || !strings.Contains(stderr, "toon looks") {
		t.Errorf("import -look pbr of a -toon model: exit %d, %s; want it refused", code, stderr)
	}
}

// partBorderGaps counts the vertex positions on the open border of a part of the toon figure's .glb at path that no other part has, where the parts would show a gap; the open ends of the figure's tubes, at y = 0, 0.95 and 1.03, are its own borders and do not count.
func partBorderGaps(t *testing.T, path string) int {
	t.Helper()
	dir := filepath.Dir(path)
	sc, ds, err := scene.LoadBytes(filepath.Join(dir, "g.scene.yaml"), scene.WrapModelYAML("g", "g", filepath.Base(path)), scene.LoadOptions{FS: os.DirFS(dir)})
	if err != nil || diag.HasErrors(ds) {
		t.Fatalf("load %s: %v %v", path, err, ds)
	}
	type edge [2]math3d.Vec3
	var parts []*scenemodel.Part
	for _, d := range sc.Built.Drawables {
		for pi := range d.Parts {
			parts = append(parts, &d.Parts[pi])
		}
	}
	owners := map[math3d.Vec3]map[int]bool{}
	for i, p := range parts {
		for _, v := range p.Mesh.Positions {
			if owners[v] == nil {
				owners[v] = map[int]bool{}
			}
			owners[v][i] = true
		}
	}
	gaps := 0
	for _, p := range parts {
		count := map[edge]int{}
		idx := p.Mesh.Indices
		for k := 0; k+2 < len(idx); k += 3 {
			for e := range 3 {
				a, b := p.Mesh.Positions[idx[k+e]], p.Mesh.Positions[idx[k+(e+1)%3]]
				if b.X < a.X || (b.X == a.X && (b.Y < a.Y || (b.Y == a.Y && b.Z < a.Z))) {
					a, b = b, a
				}
				count[edge{a, b}]++
			}
		}
		border := map[math3d.Vec3]bool{}
		for e, n := range count {
			if n == 1 {
				border[e[0]], border[e[1]] = true, true
			}
		}
		for v := range border {
			if len(owners[v]) < 2 && !slices.ContainsFunc([]float32{0, 0.95, 1.03}, func(y float32) bool { return math.Abs(float64(v.Y-y)) < 1e-4 }) {
				gaps++
			}
		}
	}
	return gaps
}

func TestMeshToonDebugAndFlagsCLI(t *testing.T) {
	dir := t.TempDir()
	in := writeToonFigure(t, dir)
	out := filepath.Join(dir, "debug.glb")
	if code, _, stderr := runCapture(t, "mesh", in, "-toon", "-toon-debug", "-toon-lines", "1", "-o", out); code != ExitOK {
		t.Fatalf("mesh -toon -toon-debug: exit %d, %s", code, stderr)
	}
	for name, m := range glbMaterialsJSON(t, out) {
		if m["pbrMetallicRoughness"] != nil && strings.Contains(string(m["pbrMetallicRoughness"]), "baseColorTexture") {
			t.Errorf("%s keeps its texture under -toon-debug", name)
		}
	}
	for _, args := range [][]string{
		{"-toon-face", "0.5"},
		{"-toon", "-toon-ring", "2"},
		{"-toon", "-toon-face", "-0.1"},
		{"-toon", "-o", filepath.Join(dir, "x.obj")},
		{"-toon", "-repair"},
		{"-toon", "-subdivide", "1"},
		{"-toon", "-mirror", "x"},
		{"-toon", "-unwrap-uv"},
		{"-toon", "-free-seams", "-target-tris", "500"},
	} {
		full := append([]string{"mesh", in}, args...)
		if !strings.Contains(strings.Join(args, " "), "-o") {
			full = append(full, "-o", filepath.Join(dir, "x.glb"))
		}
		if code, _, _ := runCapture(t, full...); code != ExitUsage {
			t.Errorf("%v: exit %d, want ExitUsage", args, code)
		}
	}

	// The mouth is inked only to stand in for the shading -toon-face smooths away.
	code, stdout, stderr := runCapture(t, "mesh", in, "-toon", "-toon-face", "0", "-o", filepath.Join(dir, "noface.glb"), "-json")
	if code != ExitOK {
		t.Fatalf("mesh -toon -toon-face 0: exit %d, %s", code, stderr)
	}
	var res meshResult
	decodeOne(t, stdout, &res)
	if res.Toon == nil || res.Toon.MouthTexels != 0 || res.Toon.FaceVertices != 0 {
		t.Errorf("-toon-face 0 report = %+v, want no face normals and no mouth ink", res.Toon)
	}
}
