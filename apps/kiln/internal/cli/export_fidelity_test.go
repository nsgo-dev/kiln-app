package cli

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/game/pkg/anim3d"
	"github.com/nsgo-dev/game/pkg/gltf"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
)

// exportGLB runs kiln export with args and returns its JSON result and the written file.
func exportGLB(t *testing.T, dir, out string, args ...string) (exportResult, *gltf.Document) {
	t.Helper()
	full := append([]string{"export"}, args...)
	full = append(full, "-o", filepath.Join(dir, out), "-json")
	code, stdout, stderr := runCapture(t, full...)
	if code != ExitOK {
		t.Fatalf("%v: exit %d\n%s\n%s", full, code, stdout, stderr)
	}
	var res exportResult
	decodeOne(t, stdout, &res)
	gdoc, err := gltf.LoadFS(os.DirFS(dir), out)
	if err != nil {
		t.Fatalf("load %s: %v", out, err)
	}
	return res, gdoc
}

func nodeNames(gdoc *gltf.Document) []string {
	var names []string
	for _, n := range gdoc.Nodes {
		names = append(names, n.Name)
	}
	return names
}

// TestExportGLBKeepsVertexColorsAndTextures exports a scene without skins or non-baseColor maps, which kiln once wrote with an exporter that dropped COLOR_0 and every texture, and reports the lights a .glb has no place for.
func TestExportGLBKeepsVertexColorsAndTextures(t *testing.T) {
	dir := t.TempDir()
	writeColoredSphereGLB(t, filepath.Join(dir, "ball.glb"))
	if err := os.MkdirAll(filepath.Join(dir, "textures"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeSolidPNG(t, filepath.Join(dir, "textures", "red.png"), color.RGBA{R: 200, A: 255})
	files := map[string]string{
		"red.material.yaml": "type: material\nversion: 1\nname: Red\ntexture: textures/red.png\n",
		"ball.scene.yaml": `version: 4
name: Ball
layers:
  - name: main
    objects:
      - id: cam
        posZ: 4
        camera: {current: true}
      - id: sun
        rotX: -0.7
        light: {kind: directional}
      - id: ball
        model: ball.glb
      - id: crate
        x: 2
        mesh: box
        material: red.material.yaml
`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	res, gdoc := exportGLB(t, dir, "ball.glb.out.glb", filepath.Join(dir, "ball.scene.yaml"))
	colors := 0
	for _, m := range gdoc.Meshes {
		for _, p := range m.Primitives {
			if len(p.Colors0) > 0 {
				colors++
			}
		}
	}
	if colors == 0 {
		t.Errorf("no primitive carries COLOR_0")
	}
	textured := slices.ContainsFunc(gdoc.Materials, func(m gltf.Material) bool { return m.BaseColorTexture != nil })
	if len(gdoc.Images) == 0 || !textured {
		t.Errorf("images = %d, base colour textured material = %v; want crate's texture embedded", len(gdoc.Images), textured)
	}
	var lights []diag.Diagnostic
	for _, d := range res.Diagnostics {
		if d.Code == diag.CodeExportAttributeDropped {
			lights = append(lights, d)
		}
	}
	if len(lights) != 1 || lights[0].Severity != diag.Info || !strings.Contains(lights[0].Message, "light: sun") {
		t.Errorf("export-attribute-dropped = %+v, want one info naming the light sun", lights)
	}

	// A model's glTF material names survive a re-export, so an engine can rebind its materials by name.
	if err := os.WriteFile(filepath.Join(dir, "replay.scene.yaml"), []byte("version: 4\nname: Replay\nlayers:\n  - name: main\n    objects:\n      - id: actor\n        model: ball.glb.out.glb\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, rdoc := exportGLB(t, dir, "replay.glb", filepath.Join(dir, "replay.scene.yaml"))
	var names []string
	for _, m := range rdoc.Materials {
		names = append(names, m.Name)
	}
	if !slices.Contains(names, "red.material.yaml") {
		t.Errorf("re-exported material names = %v, want the model's red.material.yaml kept", names)
	}
}

// TestExportGLBKeepsModelClips exports a scene whose model carries a glTF clip, with export and mesh, and checks the clip reaches the file and the JSON counts what was written.
func TestExportGLBKeepsModelClips(t *testing.T) {
	dir := writeHero(t)
	exportGLB(t, dir, "posed.glb", filepath.Join(dir, "hero.scene.yaml"), "-anim", filepath.Join(dir, "pose.cutscene.yaml"), "-fps", "10")
	if err := os.WriteFile(filepath.Join(dir, "replay.scene.yaml"), []byte("version: 4\nname: Replay\nlayers:\n  - name: main\n    objects:\n      - id: actor\n        model: posed.glb\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	replay := filepath.Join(dir, "replay.scene.yaml")
	res, gdoc := exportGLB(t, dir, "replay.glb", replay)
	if len(gdoc.Animations) != 1 || res.Animations != 1 || !slices.Equal(res.AnimationNames, []string{"pose"}) {
		t.Fatalf("file animations %d, JSON animations %d %v; want the model's clip pose in both", len(gdoc.Animations), res.Animations, res.AnimationNames)
	}
	rotated := map[string]bool{}
	for _, ch := range gdoc.Animations[0].Channels {
		if ch.Path == gltf.PathRotation && ch.TargetNode >= 0 {
			rotated[gdoc.Nodes[ch.TargetNode].Name] = true
		}
	}
	if !rotated["j_tip"] {
		t.Errorf("rotated nodes %v, want the joint j_tip", rotated)
	}

	res, gdoc = exportGLB(t, dir, "still.glb", replay, "-model-clips", "drop")
	if len(gdoc.Animations) != 0 || res.Animations != 0 {
		t.Errorf("-model-clips drop: file animations %d, JSON %d; want 0", len(gdoc.Animations), res.Animations)
	}

	out := filepath.Join(dir, "mesh.glb")
	if code, stdout, stderr := runCapture(t, "mesh", filepath.Join(dir, "posed.glb"), "-o", out, "-json"); code != ExitOK {
		t.Fatalf("mesh: exit %d\n%s\n%s", code, stdout, stderr)
	}
	mdoc, err := gltf.LoadFS(os.DirFS(dir), "mesh.glb")
	if err != nil {
		t.Fatal(err)
	}
	if len(mdoc.Animations) != 1 {
		t.Errorf("mesh animations = %d, want 1", len(mdoc.Animations))
	}
	code, stdout, _ := runCapture(t, "mesh", filepath.Join(dir, "posed.glb"), "-ground", "-o", out, "-json")
	var mres meshResult
	decodeOne(t, stdout, &mres)
	if code != ExitOK || codesOf(mres.Diagnostics)[diag.CodeExportAnimDropped] != 1 {
		t.Errorf("mesh -ground: exit %d, diagnostics %+v; want one export-anim-dropped", code, mres.Diagnostics)
	}
}

// TestExportGLBReportsDroppedTracks exports a cutscene keying a material colour beside a scale and toggling visibility, which a glTF clip cannot carry, and a signal marker, which it carries as a clip event.
func TestExportGLBReportsDroppedTracks(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"s.scene.yaml": `version: 4
name: Drop
layers:
  - name: main
    objects:
      - id: cam
        "y": 1
        posZ: 4
        camera: {fov: 50, current: true}
      - id: sun
        rotX: -0.7
        light: {kind: directional}
      - id: box
        csg: {shape: box, size: [0.3, 0.3, 0.3]}
`,
		"col.animation.yaml": "type: animation\nversion: 1\nlength: 1\ntracks:\n  - property: material.baseColor\n    colors: [{time: 0, color: \"#ff0000\"}, {time: 1, color: \"#0000ff\"}]\n  - property: scaleY\n    keys: [{time: 0, value: 1}, {time: 1, value: 2}]\n",
		"col.cutscene.yaml": `version: 2
kind: timeline
scene: s.scene.yaml
length: 1s
tracks:
  - id: c
    kind: animation
    target: box
    clips:
      - {start: 0s, duration: 1s, animation: col.animation.yaml}
  - id: vis
    kind: activation
    target: box
    clips:
      - {start: 0.5s, duration: 0.5s}
  - id: cues
    kind: signal
    markers:
      - {at: 0.25s, name: footstep}
`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	res, gdoc := exportGLB(t, dir, "col.glb", filepath.Join(dir, "s.scene.yaml"), "-anim", filepath.Join(dir, "col.cutscene.yaml"))
	if len(gdoc.Animations) != 1 || res.Animations != 1 {
		t.Fatalf("animations: file %d, JSON %d; want 1", len(gdoc.Animations), res.Animations)
	}
	var msgs []string
	for _, d := range res.Diagnostics {
		if d.Code == diag.CodeExportAnimDropped {
			if d.Object != "box" || d.Severity != diag.Warning {
				t.Errorf("export-anim-dropped = %+v, want a warning on box", d)
			}
			msgs = append(msgs, d.Message)
		}
	}
	joined := strings.Join(msgs, "\n")
	if len(msgs) != 2 || !strings.Contains(joined, "material.baseColor") || !strings.Contains(joined, "activation") {
		t.Errorf("export-anim-dropped messages:\n%s\nwant material.baseColor and the activation track", joined)
	}
	clip, err := anim3d.ClipFromGLTF(gdoc, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(clip.Events) != 1 || clip.Events[0].Name != "footstep" || math.Abs(float64(clip.Events[0].Time)-0.25) > 1e-6 {
		t.Errorf("clip events = %+v, want footstep at 0.25 s", clip.Events)
	}

	// A selection carries neither the camera nor the light, nor reports the light.
	res, gdoc = exportGLB(t, dir, "only.glb", filepath.Join(dir, "s.scene.yaml"), "-only", "box")
	if names := nodeNames(gdoc); !slices.Equal(names, []string{"box"}) {
		t.Errorf("-only box nodes = %v, want [box]", names)
	}
	if len(res.Diagnostics) != 0 {
		t.Errorf("-only box diagnostics = %+v, want none", res.Diagnostics)
	}
}

// writeMorphTriangleGLTF writes a glTF triangle with one morph target that lifts it 1 m along +Z, and the animation "Wave" whose LINEAR weights channel ramps the target from 0 to 1 over 1 s.
func writeMorphTriangleGLTF(t *testing.T, path string) {
	t.Helper()
	var buf []byte
	put := func(vs ...float32) {
		for _, v := range vs {
			buf = binary.LittleEndian.AppendUint32(buf, math.Float32bits(v))
		}
	}
	put(0, 0, 0, 1, 0, 0, 0, 1, 0) // positions, 0..36
	put(0, 0, 1, 0, 0, 1, 0, 0, 1) // morph target, 36..72
	put(0, 1)                      // times, 72..80
	put(0, 1)                      // weights, 80..88
	view := func(off, n int) map[string]any {
		return map[string]any{"buffer": 0, "byteOffset": off, "byteLength": n}
	}
	acc := func(v, count int, typ string, mn, mx []float32) map[string]any {
		return map[string]any{"bufferView": v, "componentType": 5126, "count": count, "type": typ, "min": mn, "max": mx}
	}
	doc := map[string]any{
		"asset":  map[string]any{"version": "2.0"},
		"scene":  0,
		"scenes": []any{map[string]any{"nodes": []int{0}}},
		"nodes":  []any{map[string]any{"name": "part", "mesh": 0}},
		"meshes": []any{map[string]any{"weights": []float32{0}, "primitives": []any{map[string]any{
			"attributes": map[string]int{"POSITION": 0},
			"targets":    []any{map[string]int{"POSITION": 1}},
		}}}},
		"accessors": []any{
			acc(0, 3, "VEC3", []float32{0, 0, 0}, []float32{1, 1, 0}),
			acc(1, 3, "VEC3", []float32{0, 0, 1}, []float32{0, 0, 1}),
			acc(2, 2, "SCALAR", []float32{0}, []float32{1}),
			acc(3, 2, "SCALAR", []float32{0}, []float32{1}),
		},
		"bufferViews": []any{view(0, 36), view(36, 36), view(72, 8), view(80, 8)},
		"buffers":     []any{map[string]any{"byteLength": len(buf), "uri": "data:application/octet-stream;base64," + base64.StdEncoding.EncodeToString(buf)}},
		"animations": []any{map[string]any{
			"name":     "Wave",
			"samplers": []any{map[string]any{"input": 2, "output": 3}},
			"channels": []any{map[string]any{"sampler": 0, "target": map[string]any{"node": 0, "path": "weights"}}},
		}},
	}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestExportGLBKeepsModelMorphClips exports a scene whose model animates morph target weights and checks the file carries the targets and the weights channel, with nothing reported dropped.
func TestExportGLBKeepsModelMorphClips(t *testing.T) {
	dir := t.TempDir()
	writeMorphTriangleGLTF(t, filepath.Join(dir, "wave.gltf"))
	if err := os.WriteFile(filepath.Join(dir, "wave.scene.yaml"), []byte("version: 4\nname: Wave\nlayers:\n  - name: main\n    objects:\n      - id: flag\n        model: wave.gltf\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, gdoc := exportGLB(t, dir, "wave.glb", filepath.Join(dir, "wave.scene.yaml"))
	if n := codesOf(res.Diagnostics)[diag.CodeExportAnimDropped]; n != 0 {
		t.Errorf("export-anim-dropped = %d, diagnostics %+v; want none", n, res.Diagnostics)
	}
	targets := slices.ContainsFunc(gdoc.Meshes, func(m gltf.Mesh) bool {
		return slices.ContainsFunc(m.Primitives, func(p gltf.Primitive) bool { return len(p.Targets) == 1 })
	})
	if !targets {
		t.Errorf("no primitive carries the morph target")
	}
	if len(gdoc.Animations) != 1 || !slices.ContainsFunc(gdoc.Animations[0].Channels, func(ch gltf.AnimationChannel) bool { return ch.Path == gltf.PathWeights }) {
		t.Fatalf("animations = %+v, want Wave with a weights channel", gdoc.Animations)
	}
}

// TestExportGLBKeepsCoatSheenAndSubsurface exports material files with clearcoat, sheen and a thin subsurface, which the .glb keeps as KHR_materials_clearcoat, KHR_materials_sheen and KHR_materials_diffuse_transmission without a warning, and a solid subsurface stored with KHR_materials_volume.
func TestExportGLBKeepsCoatSheenAndSubsurface(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"paint.material.yaml": "type: material\nversion: 1\nname: Paint\nbaseColor: '#c02020'\nclearcoat: 0.8\nclearcoatRoughness: 0.1\n",
		"felt.material.yaml":  "type: material\nversion: 1\nname: Felt\nbaseColor: '#f0f0f0'\nsheen: {color: '#ffffff', strength: 0.3, roughness: 0.6}\nsubsurface: {amount: 0.2, color: '#ff8866'}\n",
		"wax.material.yaml":   "type: material\nversion: 1\nname: Wax\nbaseColor: '#f0e0c0'\nsubsurface: {amount: 0.5, radius: 0.05}\n",
		"bike.scene.yaml": `version: 4
name: Bike
layers:
  - name: main
    objects:
      - id: frame
        mesh: box
        material: paint.material.yaml
      - id: seat
        x: 2
        mesh: box
        material: felt.material.yaml
      - id: candle
        x: 4
        mesh: box
        material: wax.material.yaml
`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	res, gdoc := exportGLB(t, dir, "bike.glb", filepath.Join(dir, "bike.scene.yaml"))
	var drops []diag.Diagnostic
	for _, d := range res.Diagnostics {
		if d.Code == diag.CodeExportAttributeDropped && strings.Contains(d.Message, "material property") {
			drops = append(drops, d)
		}
	}
	if len(drops) != 0 {
		t.Errorf("unexpected material drops: %+v", drops)
	}
	byName := map[string]gltf.Material{}
	for _, m := range gdoc.Materials {
		byName[m.Name] = m
	}
	assertSolidSubsurface(t, byName["wax.material.yaml"], .5, .05)
	if m := byName["paint.material.yaml"]; m.Clearcoat == nil || m.Clearcoat.Factor != 0.8 {
		t.Errorf("paint clearcoat = %+v, want factor 0.8", m.Clearcoat)
	}
	if m := byName["felt.material.yaml"]; m.Sheen == nil || m.Sheen.RoughnessFactor != 0.6 || m.DiffuseTransmission == nil || m.DiffuseTransmission.Factor != 0.2 {
		t.Errorf("felt sheen = %+v, diffuse transmission = %+v, want roughness 0.6 and factor 0.2", m.Sheen, m.DiffuseTransmission)
	}
}
