package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/game/pkg/gltf"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
)

// TestCADAndSculptGLBKeepCoatSheenSubsurface builds a CAD file and a sculpt whose materials set clearcoat, sheen and a thin subsurface, and checks the .glb each writes carries them as KHR_materials_clearcoat, KHR_materials_sheen and KHR_materials_diffuse_transmission, and verifies solid scattering survives export.
func TestCADAndSculptGLBKeepCoatSheenSubsurface(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"bike.cad.yaml": `version: 1
materials:
  paint: {subsurface: {amount: 0.4, radius: 0.05}, color: '#c02020', clearcoat: 0.9, clearcoatRoughness: 0.1}
  felt: {color: '#f0f0f0', sheen: {strength: 0.3, roughness: 0.6}, subsurface: {amount: 0.2, color: '#ff8866'}}
parts:
  - {name: frame, primitive: box, size: [1, 0.2, 0.2], material: paint}
  - {name: seat, primitive: box, size: [0.3, 0.1, 0.2], material: felt, on: frame}
`,
		"bird.sculpt.yaml": `version: 1
resolution: 20
materials:
  - {name: paint, subsurface: {amount: 0.4, radius: 0.05}, clearcoat: 0.9, clearcoatRoughness: 0.1}
  - {name: feathers, sheen: {strength: 0.3, roughness: 0.6}, subsurface: {amount: 0.2, color: '#ff8866'}}
primitives:
  - {shape: sphere, pos: [0, 0, 0], radius: 0.2, material: paint}
  - {shape: sphere, pos: [0.25, 0, 0], radius: 0.15, material: feathers}
`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ cmd, in, out, coat, sheen string }{
		{"cad", "bike.cad.yaml", "bike.glb", "paint", "felt"},
		{"sculpt", "bird.sculpt.yaml", "bird.glb", "bird_paint", "bird_feathers"},
	} {
		if code, out, errOut := runCapture(t, c.cmd, filepath.Join(dir, c.in), "-o", filepath.Join(dir, c.out)); code != ExitOK {
			t.Fatalf("%s: exit %d\n%s\n%s", c.cmd, code, out, errOut)
		}
		gdoc, err := gltf.LoadFS(os.DirFS(dir), c.out)
		if err != nil {
			t.Fatal(err)
		}
		byName := map[string]gltf.Material{}
		var names []string
		for _, m := range gdoc.Materials {
			byName[m.Name] = m
			names = append(names, m.Name)
		}
		assertSolidSubsurface(t, byName[c.coat], .4, .05)
		if m, ok := byName[c.coat]; !ok || m.Clearcoat == nil || m.Clearcoat.Factor != 0.9 || m.Clearcoat.RoughnessFactor != 0.1 {
			t.Errorf("%s: material %q of %v has clearcoat %+v, want 0.9 at roughness 0.1", c.cmd, c.coat, names, m.Clearcoat)
		}
		if m, ok := byName[c.sheen]; !ok || m.Sheen == nil || m.Sheen.RoughnessFactor != 0.6 || m.DiffuseTransmission == nil || m.DiffuseTransmission.Factor != 0.2 {
			t.Errorf("%s: material %q of %v has sheen %+v and diffuse transmission %+v, want roughness 0.6 and factor 0.2", c.cmd, c.sheen, names, m.Sheen, m.DiffuseTransmission)
		}
	}

	solid := "version: 1\nresolution: 20\nmaterials:\n  - {name: pouch, subsurface: {amount: 0.15, radius: 0.01}}\nprimitives:\n  - {shape: sphere, pos: [0, 0, 0], radius: 0.2, material: pouch}\n"
	if err := os.WriteFile(filepath.Join(dir, "pouch.sculpt.yaml"), []byte(solid), 0o644); err != nil {
		t.Fatal(err)
	}
	_, stdout, _ := runCapture(t, "check", filepath.Join(dir, "pouch.sculpt.yaml"), "-json")
	var res struct{ Diagnostics []diag.Diagnostic }
	decodeOne(t, stdout, &res)
	var drops []diag.Diagnostic
	for _, d := range res.Diagnostics {
		if d.Code == diag.CodeExportAttributeDropped {
			drops = append(drops, d)
		}
	}
	if len(drops) != 0 {
		t.Errorf("unexpected solid subsurface warning: %+v", drops)
	}
}

func assertSolidSubsurface(t *testing.T, m gltf.Material, amount, radius float32) {
	t.Helper()
	if m.DiffuseTransmission == nil || m.DiffuseTransmission.Factor != amount || m.Volume == nil || m.Volume.ThicknessFactor != radius || m.Volume.AttenuationDistance != radius {
		t.Errorf("%s: diffuse transmission %+v volume %+v, want amount %g and radius %g", m.Name, m.DiffuseTransmission, m.Volume, amount, radius)
	}
}
