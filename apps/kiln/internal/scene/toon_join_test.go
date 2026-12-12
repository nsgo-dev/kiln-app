package scene

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"slices"
	"testing"

	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/scene3d"
	"github.com/nsgo-dev/game/pkg/scenemodel"
)

// splitSphere is a UV sphere of radius 1 split at y = 0.3 into a top part and a bottom part, which share the positions along the cut, as kiln mesh -toon splits one surface.
func splitSphere() (top, bottom render3d.Mesh) {
	const rings, segs = 24, 48
	pt := func(i, j int) math3d.Vec3 {
		if i == 0 || i == rings {
			return math3d.Vec3{Y: float32(1 - 2*(i/rings))}
		}
		t, a := math.Pi*float64(i)/rings, 2*math.Pi*float64(j%segs)/segs
		return math3d.Vec3{X: float32(math.Sin(t) * math.Sin(a)), Y: float32(math.Cos(t)), Z: float32(math.Sin(t) * math.Cos(a))}
	}
	add := func(m *render3d.Mesh, ps ...math3d.Vec3) {
		for _, p := range ps {
			m.Indices = append(m.Indices, uint32(len(m.Positions)))
			m.Positions = append(m.Positions, p)
			m.Normals = append(m.Normals, p)
		}
	}
	for i := range rings {
		for j := range segs {
			a, b, c, d := pt(i, j), pt(i+1, j), pt(i+1, j+1), pt(i, j+1)
			m := &bottom
			if (a.Y+b.Y+c.Y+d.Y)/4 > 0.3 {
				m = &top
			}
			if i < rings-1 {
				add(m, a, b, c)
			}
			if i > 0 {
				add(m, a, c, d)
			}
		}
	}
	return weldMesh(top), weldMesh(bottom)
}

// weldMesh merges m's vertices that share a position and normal.
func weldMesh(m render3d.Mesh) render3d.Mesh {
	var out render3d.Mesh
	ids := map[math3d.Vec3]uint32{}
	for _, i := range m.Indices {
		p := m.Positions[i]
		id, ok := ids[p]
		if !ok {
			id = uint32(len(out.Positions))
			ids[p] = id
			out.Positions = append(out.Positions, p)
			out.Normals = append(out.Normals, m.Normals[i])
		}
		out.Indices = append(out.Indices, id)
	}
	return out
}

func twoPartBuilt(top, bottom render3d.Mesh) *scenemodel.Built {
	b := colorBuilt(top, nil)
	d := b.Drawables[0]
	d.Parts = append(d.Parts, scenemodel.Part{Mesh: bottom, MeshID: 2, MaterialID: 2})
	return b
}

// TestJoinPartsDecimation checks that JoinParts decimates a drawable's parts to the exact budget, spends it as on one surface, and keeps the parts meeting along their border.
func TestJoinPartsDecimation(t *testing.T) {
	top, bottom := splitSphere()
	before := [2]int{len(top.Indices) / 3, len(bottom.Indices) / 3}
	b := twoPartBuilt(top, bottom)
	const target = 600
	rep, err := ApplyMeshModifiersCtx(context.Background(), b, MeshProcessOptions{TargetTriangles: target, JoinParts: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.AfterTriangles != target {
		t.Errorf("after = %d triangles, want %d", rep.AfterTriangles, target)
	}
	parts := b.Drawables[0].Parts
	if len(parts) != 2 || len(parts[0].Mesh.Indices) == 0 || len(parts[1].Mesh.Indices) == 0 || len(parts[0].Mesh.Colors) != 0 {
		t.Fatalf("parts after the joined decimation: %d, colours %d", len(parts), len(parts[0].Mesh.Colors))
	}
	for i, p := range parts {
		if p.MaterialID != uint32(i+1) {
			t.Errorf("part %d has material %d, want its own", i, p.MaterialID)
		}
	}
	// The border: every position of one part on the cut is a position of the other.
	other := map[math3d.Vec3]bool{}
	for _, p := range parts[1].Mesh.Positions {
		other[p] = true
	}
	open := borderPositions(parts[0].Mesh)
	if len(open) == 0 {
		t.Fatal("the top part has no border")
	}
	for p := range open {
		if !other[p] {
			t.Errorf("border vertex %v of the top part is not on the bottom part", p)
		}
	}
	t.Logf("before %v, after %d + %d", before, len(parts[0].Mesh.Indices)/3, len(parts[1].Mesh.Indices)/3)
}

// TestJoinPartsProtected checks that a protected region draws budget from one part to the other when the parts are decimated joined, as it would on one surface.
func TestJoinPartsProtected(t *testing.T) {
	share := func(join bool) float64 {
		top, bottom := splitSphere()
		n := len(top.Indices) / 3
		b := twoPartBuilt(top, bottom)
		region := ProtectRegion{Center: math3d.Vec3{Y: 1}, Radius: 1.1, Weight: 4}
		if _, err := ApplyMeshModifiersProtected(context.Background(), b, MeshProcessOptions{DecimateRatio: 0.2, JoinParts: join}, []ProtectRegion{region}); err != nil {
			t.Fatal(err)
		}
		return float64(len(b.Drawables[0].Parts[0].Mesh.Indices)/3) / float64(n)
	}
	apart, joined := share(false), share(true)
	if joined <= apart*1.2 {
		t.Errorf("protected top kept %.3f of its triangles joined, %.3f apart; want the joined decimation to keep clearly more", joined, apart)
	}
}

// borderPositions is the positions on m's open edges.
func borderPositions(m render3d.Mesh) map[math3d.Vec3]bool {
	type edge [2]math3d.Vec3
	count := map[edge]int{}
	for k := 0; k+2 < len(m.Indices); k += 3 {
		for e := range 3 {
			a, b := m.Positions[m.Indices[k+e]], m.Positions[m.Indices[k+(e+1)%3]]
			if b.X < a.X || (b.X == a.X && (b.Y < a.Y || (b.Y == a.Y && b.Z < a.Z))) {
				a, b = b, a
			}
			count[edge{a, b}]++
		}
	}
	out := map[math3d.Vec3]bool{}
	for e, n := range count {
		if n == 1 {
			out[e[0]], out[e[1]] = true, true
		}
	}
	return out
}

// TestEncodeGLBToonBindsLooksByMaterial checks that two characters whose materials share names keep their own looks through an export that renames one, and that a plain material sharing a name with a toon one takes no look.
func TestEncodeGLBToonBindsLooksByMaterial(t *testing.T) {
	tri := render3d.Mesh{Positions: []math3d.Vec3{{}, {X: 1}, {Y: 1}}, Normals: []math3d.Vec3{{Z: 1}, {Z: 1}, {Z: 1}}, Indices: []uint32{0, 1, 2}}
	root := scene3d.NewNode("root")
	layer := scene3d.NewNode("main")
	_ = root.AddChild(layer)
	b := &scenemodel.Built{Layers: map[string]*scene3d.Node{"main": layer}, Objects: map[string]*scene3d.Node{}}
	add := func(obj string, parts ...scenemodel.Part) {
		n := scene3d.NewNode(obj)
		_ = layer.AddChild(n)
		b.Drawables = append(b.Drawables, &scenemodel.Drawable{Node: n, Object: obj, Parts: parts})
		b.Objects[obj] = n
	}
	look := func(width float32) ToonLook {
		return ToonLook{Part: "hair", Toon: ToonBands{Bands: 2, Threshold: 0.1, ShadowColor: "#a9b2dc"}, Outline: &ToonOutline{Color: "#203040", Width: width}}
	}
	part := func(mesh, mat uint32, name string, l *ToonLook) scenemodel.Part {
		p := scenemodel.Part{Mesh: tri, MeshID: mesh, MaterialID: mat, Material: scenemodel.Material{Name: name, BaseColor: math3d.Vec4{X: 1, Y: 1, Z: 1, W: 1}}}
		if l != nil {
			l.apply(&p.Material)
		}
		return p
	}
	l1, l2 := look(1), look(2)
	add("prop", part(1, 1, "hair", nil))
	add("a", part(2, 2, "hair", &l1))
	add("b", part(3, 3, "hair", &l2))
	out, err := EncodeGLBToon(b, map[uint32]ToonLook{2: l1, 3: l2}, func() ([]byte, error) {
		var buf bytes.Buffer
		err := scenemodel.ExportGLB(b, &buf, scenemodel.ExportOptions{})
		return buf.Bytes(), err
	})
	if err != nil {
		t.Fatal(err)
	}
	var mats []struct {
		Name   string                     `json:"name"`
		Extras map[string]json.RawMessage `json:"extras"`
	}
	if err := json.Unmarshal(glbJSON(t, out)["materials"], &mats); err != nil {
		t.Fatal(err)
	}
	widths := map[string]float32{}
	for _, m := range mats {
		var l ToonLook
		if raw, ok := m.Extras[ToonExtrasKey]; ok {
			if err := json.Unmarshal(raw, &l); err != nil {
				t.Fatal(err)
			}
			widths[m.Name] = l.Outline.Width
		} else {
			widths[m.Name] = 0
		}
	}
	want := map[string]float32{"hair": 0, "hair.001": 1, "hair.002": 2}
	if len(widths) != len(want) {
		t.Fatalf("materials %v, want %v", widths, want)
	}
	for n, w := range want {
		if got, ok := widths[n]; !ok || got != w {
			t.Errorf("material %q outline width %v (present %v), want %v; all %v", n, got, ok, w, widths)
		}
	}
	for _, d := range b.Drawables {
		if d.Parts[0].Material.Name != "hair" {
			t.Errorf("%s's material is named %q after the export, want its name back", d.Object, d.Parts[0].Material.Name)
		}
	}
}

// TestStudioLightingDimsOnlyAllToon checks that the studio rig drops to toon intensity only when every lit part is toon shaded.
func TestStudioLightingDimsOnlyAllToon(t *testing.T) {
	tri := render3d.Mesh{Positions: []math3d.Vec3{{}, {X: 1}, {Y: 1}}, Indices: []uint32{0, 1, 2}}
	key := func(b *scenemodel.Built) (float32, render3d.ToneMapOperator) {
		restore := ApplyStudioLighting(b)
		defer restore()
		return *b.Lights[0].Doc.Intensity, b.Environment.ToneMap.Operator
	}
	_, pbrOp := key(colorBuilt(tri, nil))
	b := colorBuilt(tri, nil)
	(ToonLook{Toon: ToonBands{Bands: 2}}).apply(&b.Drawables[0].Parts[0].Material)
	toonKey, toonOp := key(b)
	if toonKey > 1 || toonOp != render3d.ToneMapNone {
		t.Errorf("all toon: key %v, tone map %v; want the dimmed rig without tone mapping", toonKey, toonOp)
	}
	unlit := scenemodel.Part{Mesh: tri, MeshID: 2, MaterialID: 2, Material: scenemodel.Material{Unlit: true}}
	b.Drawables[0].Parts = append(b.Drawables[0].Parts, unlit)
	if k, _ := key(b); k != toonKey {
		t.Errorf("an unlit part changed the key to %v", k)
	}
	b.Drawables[0].Parts = append(b.Drawables[0].Parts, scenemodel.Part{Mesh: tri, MeshID: 3, MaterialID: 3})
	if k, op := key(b); k < 2 || op != pbrOp {
		t.Errorf("toon beside PBR: key %v, tone map %v; want the full rig", k, op)
	}
}

// TestExportedSkipsDropsEncodedToonLooks checks that the toon shading and outline ExportGLB reports dropping are not reported for a material EncodeGLBToon writes its look into, but are for a toon material it has no look for, under the name the material is exported with.
func TestExportedSkipsDropsEncodedToonLooks(t *testing.T) {
	tri := render3d.Mesh{Positions: []math3d.Vec3{{}, {X: 1}, {Y: 1}}, Normals: []math3d.Vec3{{Z: 1}, {Z: 1}, {Z: 1}}, Indices: []uint32{0, 1, 2}}
	layer := scene3d.NewNode("main")
	b := &scenemodel.Built{Layers: map[string]*scene3d.Node{"main": layer}, Objects: map[string]*scene3d.Node{}}
	look := ToonLook{Toon: ToonBands{Bands: 2, Threshold: 0.1}, Outline: &ToonOutline{Color: "#203040", Width: 1}}
	for i, name := range []string{"skin", "cloth"} {
		p := scenemodel.Part{Mesh: tri, MeshID: uint32(i + 1), MaterialID: uint32(i + 1), Material: scenemodel.Material{Name: name, BaseColor: math3d.Vec4{X: 1, Y: 1, Z: 1, W: 1}}}
		look.apply(&p.Material)
		n := scene3d.NewNode(name)
		_ = layer.AddChild(n)
		b.Drawables = append(b.Drawables, &scenemodel.Drawable{Node: n, Object: name, Parts: []scenemodel.Part{p}})
		b.Objects[name] = n
	}
	var report scenemodel.ExportReport
	if _, err := EncodeGLBToon(b, map[uint32]ToonLook{1: look}, func() ([]byte, error) {
		var buf bytes.Buffer
		err := scenemodel.ExportGLB(b, &buf, scenemodel.ExportOptions{Report: &report})
		return buf.Bytes(), err
	}); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, sk := range ExportedSkips(report.Skipped) {
		got = append(got, sk.Target+": "+sk.Detail)
	}
	if want := []string{"cloth: shading: toon", "cloth: outline"}; !slices.Equal(got, want) {
		t.Errorf("skips = %q, want %q", got, want)
	}
}
