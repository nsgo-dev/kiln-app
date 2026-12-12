package loader

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/kiln-app/apps/kiln/pkg/kiln"
)

func kilnExamplePath(t *testing.T, rel string) string {
	t.Helper()
	p := filepath.Join("..", "..", "..", "kiln", "examples", filepath.FromSlash(rel))
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("example asset %q not found: %v", p, err)
	}
	return p
}

func TestLoadSceneAndSculptExamples(t *testing.T) {
	t.Run("scene.yaml", func(t *testing.T) {
		p := kilnExamplePath(t, "pelican/pelican.scene.yaml")
		anim := kilnExamplePath(t, "pelican/pelican.cutscene.yaml")
		asset, err := Load(p, anim)
		if err != nil {
			t.Fatalf("Load(%q) error = %v", p, err)
		}
		if asset.Kind != kiln.AssetScene {
			t.Fatalf("Kind = %q, want %q", asset.Kind, kiln.AssetScene)
		}
		if asset.AnimPath != anim {
			t.Fatalf("AnimPath = %q, want %q", asset.AnimPath, anim)
		}
		if asset.Scene == nil || asset.Scene.Built() == nil {
			t.Fatal("expected non-nil built scene")
		}
		if !asset.HasBounds {
			t.Fatal("expected valid world bounds")
		}
		if asset.DisplayName() != "pelican.scene.yaml" {
			t.Fatalf("DisplayName() = %q, want pelican.scene.yaml", asset.DisplayName())
		}
	})

	t.Run("sculpt.yaml", func(t *testing.T) {
		p := kilnExamplePath(t, "sculpt/hard-surface.sculpt.yaml")
		asset, err := Load(p, "")
		if err != nil {
			t.Fatalf("Load(%q) error = %v", p, err)
		}
		if asset.Kind != kiln.AssetSculpt {
			t.Fatalf("Kind = %q, want %q", asset.Kind, kiln.AssetSculpt)
		}
		if asset.Scene == nil || asset.Scene.Built() == nil {
			t.Fatal("expected non-nil built sculpt scene")
		}
		if !asset.Scene.Built().HasSceneLighting() {
			t.Fatal("expected studio lighting to be applied to sculpt asset")
		}
		if !asset.HasBounds {
			t.Fatal("expected valid bounds for sculpt asset")
		}
	})
}

func TestLoadOBJCADAssemblyAndUnlitScene(t *testing.T) {
	dir := t.TempDir()

	// Standalone .obj cube.
	objPath := filepath.Join(dir, "box.obj")
	objData := `
v -0.5 0.0 -0.5
v  0.5 0.0 -0.5
v  0.5 1.0 -0.5
v -0.5 1.0 -0.5
v -0.5 0.0  0.5
v  0.5 0.0  0.5
v  0.5 1.0  0.5
v -0.5 1.0  0.5
f 1 2 3 4
f 5 8 7 6
f 1 5 6 2
f 2 6 7 3
f 3 7 8 4
f 4 8 5 1
`
	if err := os.WriteFile(objPath, []byte(objData), 0o644); err != nil {
		t.Fatal(err)
	}
	objAsset, err := Load(objPath, "")
	if err != nil {
		t.Fatalf("Load(obj) error = %v", err)
	}
	if objAsset.Kind != kiln.AssetModel || !objAsset.HasBounds || !objAsset.Scene.Built().HasSceneLighting() {
		t.Fatalf("unexpected obj asset state: kind=%q hasBounds=%v lit=%v", objAsset.Kind, objAsset.HasBounds, objAsset.Scene.Built().HasSceneLighting())
	}

	// Parametric *.cad.yaml.
	cadPath := filepath.Join(dir, "block.cad.yaml")
	cadYAML := `version: 1
name: block
units: m
parts:
  - name: body
    primitive: box
    size: [1.0, 0.5, 0.8]
`
	if err := os.WriteFile(cadPath, []byte(cadYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	cadAsset, err := Load(cadPath, "")
	if err != nil {
		t.Fatalf("Load(cad) error = %v", err)
	}
	if cadAsset.Kind != kiln.AssetCAD || !cadAsset.HasBounds || !cadAsset.Scene.Built().HasSceneLighting() {
		t.Fatalf("unexpected cad asset state: kind=%q hasBounds=%v lit=%v", cadAsset.Kind, cadAsset.HasBounds, cadAsset.Scene.Built().HasSceneLighting())
	}

	// Hybrid *.assembly.yaml referencing the CAD part.
	asmPath := filepath.Join(dir, "unit.assembly.yaml")
	asmYAML := `version: 1
name: unit
parts:
  - id: base
    cad: block.cad.yaml
`
	if err := os.WriteFile(asmPath, []byte(asmYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	asmAsset, err := Load(asmPath, "")
	if err != nil {
		t.Fatalf("Load(assembly) error = %v", err)
	}
	if asmAsset.Kind != kiln.AssetAssembly || !asmAsset.HasBounds || !asmAsset.Scene.Built().HasSceneLighting() {
		t.Fatalf("unexpected assembly asset state: kind=%q hasBounds=%v lit=%v", asmAsset.Kind, asmAsset.HasBounds, asmAsset.Scene.Built().HasSceneLighting())
	}

	// Unlit *.scene.yaml should automatically receive studio lighting.
	unlitScenePath := filepath.Join(dir, "unlit.scene.yaml")
	unlitYAML := `
version: 4
name: unlit
layers:
  - name: main
    objects:
      - id: cube
        mesh: box
`
	if err := os.WriteFile(unlitScenePath, []byte(unlitYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	unlitAsset, err := Load(unlitScenePath, "")
	if err != nil {
		t.Fatalf("Load(unlit scene) error = %v", err)
	}
	if !unlitAsset.Scene.Built().HasSceneLighting() {
		t.Fatal("expected unlit scene to receive default studio lighting")
	}
}

func TestLoadErrors(t *testing.T) {
	if _, err := Load("", ""); err == nil {
		t.Fatal("expected error for empty asset path")
	}
	if _, err := Load("model.txt", ""); err == nil {
		t.Fatal("expected error for unsupported format")
	}
	p := kilnExamplePath(t, "pelican/pelican.scene.yaml")
	if _, err := Load(p, filepath.Join(t.TempDir(), "missing.cutscene.yaml")); err == nil {
		t.Fatal("expected error for missing -anim file")
	}
}

func TestLoadCutsceneAndStudioLightingToggle(t *testing.T) {
	p := kilnExamplePath(t, "pelican/pelican.scene.yaml")
	anim := kilnExamplePath(t, "pelican/pelican.cutscene.yaml")
	asset, err := Load(p, anim)
	if err != nil {
		t.Fatalf("Load error = %v", err)
	}
	if asset.Animation == nil {
		t.Fatal("expected cutscene animation to be loaded")
	}
	if asset.Animation.Duration() <= 0 {
		t.Fatalf("expected positive animation duration, got %v", asset.Animation.Duration())
	}
	asset.Animation.Seek(asset.Animation.Duration() / 2)
	asset.Animation.Reset()

	// Pelican scene has its own lighting, so StudioLighting starts false.
	if asset.StudioLighting {
		t.Fatal("expected lit scene to start with StudioLighting=false")
	}
	origCount := len(asset.Scene.Built().Lights)
	if !asset.SetStudioLighting(true) || !asset.StudioLighting {
		t.Fatal("expected SetStudioLighting(true) to enable studio rig")
	}
	if len(asset.Scene.Built().Lights) != 3 {
		t.Fatalf("expected 3 studio lights, got %d", len(asset.Scene.Built().Lights))
	}
	if !asset.SetStudioLighting(false) || asset.StudioLighting {
		t.Fatal("expected SetStudioLighting(false) to restore scene lighting")
	}
	if len(asset.Scene.Built().Lights) != origCount {
		t.Fatalf("expected restored light count %d, got %d", origCount, len(asset.Scene.Built().Lights))
	}
}

func TestLoadEmbeddedGLTFAnimation(t *testing.T) {
	dir := t.TempDir()
	gltfPath := filepath.Join(dir, "mover.gltf")

	// Build binary buffer:
	// 0..36: 3 triangle vertices (9 float32)
	// 36..44: 2 keyframe times [0.0, 2.0] (2 float32)
	// 44..68: 2 translation vectors [0,0,0], [2,0,0] (6 float32)
	var buf []byte
	appendF32 := func(vals ...float32) {
		var tmp [4]byte
		for _, v := range vals {
			binary.LittleEndian.PutUint32(tmp[:], math.Float32bits(v))
			buf = append(buf, tmp[:]...)
		}
	}
	appendF32(
		0, 0, 0,
		1, 0, 0,
		0, 1, 0,
	)
	appendF32(0, 2)
	appendF32(
		0, 0, 0,
		2, 0, 0,
	)
	uri := "data:application/octet-stream;base64," + base64.StdEncoding.EncodeToString(buf)

	gltfJSON := fmt.Sprintf(`{
  "asset": { "version": "2.0" },
  "scene": 0,
  "scenes": [{ "nodes": [0] }],
  "nodes": [{ "name": "mover", "mesh": 0, "weights": [0.25], "translation": [0, 0, 0] }],
  "meshes": [{
    "primitives": [{
      "attributes": { "POSITION": 0 },
      "targets": [{ "POSITION": 0 }]
    }]
  }],
  "buffers": [{ "uri": %q, "byteLength": %d }],
  "bufferViews": [
    { "buffer": 0, "byteOffset": 0,  "byteLength": 36 },
    { "buffer": 0, "byteOffset": 36, "byteLength": 8  },
    { "buffer": 0, "byteOffset": 44, "byteLength": 24 }
  ],
  "accessors": [
    { "bufferView": 0, "componentType": 5126, "count": 3, "type": "VEC3", "min": [0,0,0], "max": [1,1,0] },
    { "bufferView": 1, "componentType": 5126, "count": 2, "type": "SCALAR", "min": [0], "max": [2] },
    { "bufferView": 2, "componentType": 5126, "count": 2, "type": "VEC3" }
  ],
  "animations": [{
    "name": "slide",
    "samplers": [{ "input": 1, "output": 2, "interpolation": "LINEAR" }, { "input": 1, "output": 1 }],
    "channels": [{ "sampler": 0, "target": { "node": 0, "path": "translation" } }, { "sampler": 1, "target": { "node": 0, "path": "weights" } }]
  }]
}`, uri, len(buf))

	if err := os.WriteFile(gltfPath, []byte(gltfJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	asset, err := Load(gltfPath, "")
	if err != nil {
		t.Fatalf("Load(animated gltf) error = %v", err)
	}
	if asset.Animation == nil {
		t.Fatal("expected embedded glTF animation to be detected")
	}
	if asset.Animation.Name() != "slide" {
		t.Fatalf("Animation.Name() = %q, want slide", asset.Animation.Name())
	}
	if asset.Animation.Duration() != 2*time.Second {
		t.Fatalf("Animation.Duration() = %v, want 2s", asset.Animation.Duration())
	}

	asset.Animation.Seek(time.Second)
	d := asset.Scene.Built().Drawables[0]
	checkWeight := func(w float32) {
		t.Helper()
		if got := d.MorphWeights(); len(got) != 1 || got[0] != w {
			t.Fatalf("morph weights %v want %g", got, w)
		}
	}
	checkWeight(1)
	asset.Animation.Seek(500 * time.Millisecond)
	checkWeight(.5)
	asset.Animation.Reset()
	checkWeight(.25)
	asset.Animation.Seek(time.Second)
	var movedX float32
	for _, m := range asset.Scene.Built().Models {
		if len(m.Nodes) > 0 && m.Nodes[0] != nil {
			movedX = m.Nodes[0].Local.Pos.X
		}
	}
	if math.Abs(float64(movedX-1.0)) > 1e-4 {
		t.Fatalf("node X at t=1s = %v, want 1.0", movedX)
	}
}

func TestSweptClothPlayback(t *testing.T) {
	for _, mode := range []string{"sweptSelfContact", "meshSelfContact", "contactGroup"} {
		t.Run(mode, func(t *testing.T) { testClothPlayback(t, mode) })
	}
}
func testClothPlayback(t *testing.T, mode string) {
	dir := t.TempDir()
	write := func(name, source string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(source), 0644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	setting, other := mode+": true", ""
	if mode == "contactGroup" {
		setting = "contactGroup: layers, rate: 47.5"
		other = `      - id: banner
        "y": 1.1
        components:
          cloth3d: {width: 1, height: 1.5, cols: 4, rows: 6, pins: [topLeft, topRight], contactGroup: layers}
`
	}
	scene := write("flag.scene.yaml", `version: 4
layers:
  - name: main
    objects:
      - id: cam
        posZ: 5
        camera: {current: true}
      - id: flag
        rotX: -1.56
        components:
          cloth3d: {width: 1, height: 1.5, cols: 8, rows: 12, pins: [topLeft, topRight], disableBending: true, `+setting+`, particleRadius: 0.0625}
`+other)
	write("pan.animation.yaml", `type: animation
version: 1
length: 1
tracks:
  - property: x
    keys: [{time: 0, value: 0}, {time: 1, value: 0.1}]
`)
	cut := write("flag.cutscene.yaml", `version: 2
kind: timeline
scene: flag.scene.yaml
length: 1s
tracks:
  - id: pan
    kind: animation
    target: cam
    clips:
      - {start: 0s, duration: 1s, animation: pan.animation.yaml}
`)
	asset, err := Load(scene, cut)
	if err != nil {
		t.Fatal(err)
	}
	flag := asset.Scene.Built().Cloths["flag"]
	if flag == nil || !flag.SoftWorld.SweptSelfContact || asset.Animation == nil {
		t.Fatal("missing swept cloth playback")
	}
	want := 0
	if mode == "meshSelfContact" {
		want = 192
	}
	if mode == "contactGroup" {
		banner := asset.Scene.Built().Cloths["banner"]
		if banner == nil || banner.SoftWorld != flag.SoftWorld || flag.Rate != 60 {
			t.Fatal("missing shared solver")
		}
		want = 192 + 48
	}
	if got := len(flag.SoftWorld.ContactTriangles); got != want {
		t.Fatalf("contact triangles = %d, want %d", got, want)
	}
	tip := &flag.SoftWorld.Particles[flag.Grid.Index(8, 12)]
	rest := tip.Pos
	asset.Animation.Seek(time.Second / 2)
	half := tip.Pos
	if half == rest {
		t.Fatal("cloth did not move")
	}
	asset.Animation.Seek(time.Second)
	asset.Animation.Seek(time.Second / 2)
	if tip.Pos != half {
		t.Fatal("rewind changed cloth pose")
	}
	asset.Animation.Reset()
	if tip.Pos != rest {
		t.Fatal("reset lost bind pose")
	}
}
