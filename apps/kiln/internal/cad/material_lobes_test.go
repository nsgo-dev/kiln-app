package cad

import (
	"math"
	"strings"
	"testing"

	"github.com/nsgo-dev/game/pkg/resource"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
)

// TestCompileMaterialCoatSheenSubsurface compiles clearcoat, sheen and subsurface into the material a part draws with: the sheen colour times its strength in linear light, the defaults of a material file for keys left out, and a solid subsurface's radius in metres.
func TestCompileMaterialCoatSheenSubsurface(t *testing.T) {
	src := `version: 1
units: mm
materials:
  paint:
    color: '#c02020'
    clearcoat: 0.9
    clearcoatRoughness: 0.15
  felt:
    sheen: {color: '#ffffff', strength: 0.3, roughness: 0.7}
    subsurface: {amount: 0.2}
  plain_sheen:
    sheen: {}
  pouch:
    subsurface: {amount: 0.15, color: '#ff8866', radius: 5}
parts:
  - {name: a, primitive: box, size: [10, 10, 10], material: paint}
`
	doc, ds := Parse("lobes.cad.yaml", []byte(src))
	if len(ds) != 0 {
		t.Fatalf("parse diags: %+v", ds)
	}
	asm, cds := Compile(doc)
	var warns []diag.Diagnostic
	for _, d := range cds {
		if d.Severity == diag.Error {
			t.Fatalf("compile error: %+v", d)
		}
		warns = append(warns, d)
	}
	if len(warns) != 0 {
		t.Fatalf("unexpected material warnings: %+v", warns)
	}
	near := func(a, b float32) bool { return math.Abs(float64(a-b)) < 1e-6 }
	paint := asm.MaterialMap["paint"].Material
	if !near(paint.Clearcoat, 0.9) || !near(paint.ClearcoatRoughness, 0.15) {
		t.Errorf("paint clearcoat = %g, %g; want 0.9, 0.15", paint.Clearcoat, paint.ClearcoatRoughness)
	}
	felt := asm.MaterialMap["felt"].Material
	if felt.Sheen.Color != [3]float32{0.3, 0.3, 0.3} || !near(felt.Sheen.Roughness, 0.7) {
		t.Errorf("felt sheen = %+v, want color 0.3 and roughness 0.7", felt.Sheen)
	}
	if !near(felt.Subsurface.Amount, 0.2) || felt.Subsurface.Color != [3]float32{1, 1, 1} || felt.Subsurface.Radius != 0 {
		t.Errorf("felt subsurface = %+v, want amount 0.2, white, thin", felt.Subsurface)
	}
	if s := asm.MaterialMap["plain_sheen"].Material.Sheen; s.Color != [3]float32{1, 1, 1} || s.Roughness != resource.DefaultSheenRoughness {
		t.Errorf("plain sheen = %+v, want white at the default roughness", s)
	}
	pouch := asm.MaterialMap["pouch"].Material.Subsurface
	if !near(pouch.Radius, 0.005) || pouch.Color[0] != 1 || pouch.Color[2] >= pouch.Color[1] {
		t.Errorf("pouch subsurface = %+v, want radius 0.005 m tinted toward red", pouch)
	}
}

// TestParseMaterialCoatSheenSubsurfaceErrors reports out-of-range and unknown keys of the new material blocks on their fields.
func TestParseMaterialCoatSheenSubsurfaceErrors(t *testing.T) {
	for _, tc := range []struct{ material, field, want string }{
		{"clearcoat: 1.5", "materials.m.clearcoat", "clearcoat must be in [0, 1]"},
		{"clearcoatRoughness: -0.1", "materials.m.clearcoatRoughness", "clearcoatRoughness must be in [0, 1]"},
		{"sheen: {strength: 2}", "materials.m.sheen.strength", "sheen strength must be in [0, 1]"},
		{"sheen: {gloss: 1}", "materials.m.sheen.gloss", `unknown sheen key "gloss"`},
		{"sheen: 0.3", "materials.m.sheen", "sheen must be a mapping"},
		{"subsurface: {amount: 1.2}", "materials.m.subsurface.amount", "subsurface amount must be in [0, 1]"},
		{"subsurface: {amount: 0.2, radius: -1}", "materials.m.subsurface.radius", "subsurface radius must be >= 0"},
	} {
		src := "version: 1\nmaterials:\n  m:\n    " + tc.material + "\nparts:\n  - {name: a, primitive: box, size: [1, 1, 1], material: m}\n"
		_, ds := Parse("bad.cad.yaml", []byte(src))
		if len(ds) != 1 || ds[0].Field != tc.field || !strings.Contains(ds[0].Message, tc.want) {
			t.Errorf("%s: diags = %+v, want one on %s containing %q", tc.material, ds, tc.field, tc.want)
		}
	}
	src := "version: 1\nmaterials:\n  m:\n    sheen: {color: '#zzzzzz'}\nparts:\n  - {name: a, primitive: box, size: [1, 1, 1], material: m}\n"
	doc, ds := Parse("bad.cad.yaml", []byte(src))
	if len(ds) != 0 {
		t.Fatalf("parse diags: %+v", ds)
	}
	if _, cds := Compile(doc); len(cds) != 1 || cds[0].Field != "materials.m.sheen.color" || cds[0].Severity != diag.Error {
		t.Errorf("bad sheen color diags = %+v, want one error on materials.m.sheen.color", cds)
	}
}
