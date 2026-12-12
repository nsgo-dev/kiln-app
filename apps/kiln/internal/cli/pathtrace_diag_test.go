package cli

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
)

// pathtraceScene writes a scene with a brushed gold ball, a glass ball, a vertex-colored felt floor, an area light and a depth-of-field camera: -renderer pathtrace draws the metal, the glass, the vertex colors, the floor's sheen and subsurface and the area light as the rasterizer does, but not the anisotropy or the depth of field.
func pathtraceScene(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"materials/gold.material.yaml":  "type: material\nversion: 1\nname: Gold\nbaseColor: '#ffc356'\nmetallic: 1\nroughness: 0.3\nanisotropy:\n  strength: 0.6\n",
		"materials/glass.material.yaml": "type: material\nversion: 1\nname: Glass\nbaseColor: '#ffffff'\ntransmission: 1\nior: 1.5\nroughness: 0.05\n",
		"bob.animation.yaml":            "type: animation\nversion: 1\nlength: 1\ntracks:\n  - property: rotY\n    keys: [{time: 0, value: 0}, {time: 1, value: 1}]\n",
		"pt.cutscene.yaml":              "version: 2\nkind: timeline\nscene: pt.scene.yaml\nlength: 250ms\ntracks:\n  - id: bob\n    kind: animation\n    target: gold\n    clips:\n      - start: 0s\n        duration: 250ms\n        animation: bob.animation.yaml\n",
		"materials/clay.material.yaml":  "type: material\nversion: 1\nname: Clay\nbaseColor: '#b0b0b0'\nroughness: 0.8\nvertexColors: true\nsheen: {strength: 0.3}\nsubsurface: {amount: 0.1}\n",
		"pt.scene.yaml": `version: 4
name: Pathtrace limits
layers:
  - name: main
    objects:
      - id: cam
        "y": 1
        posZ: 4
        rotX: -0.2
        camera:
          fov: 45
          current: true
          dof:
            focusDistance: 4
            maxBlur: 6
      - id: panel
        "y": 3
        rotX: -1.57
        light:
          kind: area
          intensity: 30
          size: [2, 2]
      - id: floor
        scaleX: 4
        scaleZ: 4
        mesh: plane
        material: materials/clay.material.yaml
      - id: gold
        x: -0.6
        "y": 0.5
        mesh: sphere
        material: materials/gold.material.yaml
      - id: glass
        x: 0.6
        "y": 0.5
        mesh: sphere
        material: materials/glass.material.yaml
`,
	}
	for name, data := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "pt.scene.yaml")
}

// pathtraceFindings returns the unrendered-field warnings of ds by field.
func pathtraceFindings(ds []diag.Diagnostic) map[string]diag.Diagnostic {
	out := map[string]diag.Diagnostic{}
	for _, d := range ds {
		if d.Code == diag.CodeUnrenderedField && d.Stage == diag.StageRender {
			out[d.Field] = d
		}
	}
	return out
}

func TestPathtraceDiagnosticsCLI(t *testing.T) {
	sc := pathtraceScene(t)
	want := map[string]string{"anisotropy": "gold", "dof": "cam"}

	code, stdout, stderr := runCapture(t, "render", sc, "-renderer", "pathtrace", "-spp", "1", "-bounces", "0", "-size", "16x9", "-o", filepath.Join(t.TempDir(), "pt.png"), "-json")
	if code != ExitOK {
		t.Fatalf("render -renderer pathtrace: exit %d, stderr=%s", code, stderr)
	}
	var doc renderResult
	decodeOne(t, stdout, &doc)
	got := pathtraceFindings(doc.Diagnostics)
	for field, obj := range want {
		d, ok := got[field]
		if !ok {
			t.Errorf("pathtrace: no %s warning; diagnostics: %+v", field, doc.Diagnostics)
			continue
		}
		if d.Severity != diag.Warning || d.Object != obj || !strings.Contains(d.Message, `"`+obj+`"`) {
			t.Errorf("pathtrace %s warning = %+v, want a warning about %q", field, d, obj)
		}
	}
	for field := range got {
		if _, ok := want[field]; !ok {
			t.Errorf("pathtrace: unexpected %s warning: %+v", field, got[field])
		}
	}

	code, stdout, stderr = runCapture(t, "render", sc, "-size", "16x9", "-o", filepath.Join(t.TempDir(), "raster.png"), "-json")
	if code != ExitOK {
		t.Fatalf("render: exit %d, stderr=%s", code, stderr)
	}
	var rdoc renderResult
	decodeOne(t, stdout, &rdoc)
	if got := pathtraceFindings(rdoc.Diagnostics); len(got) != 0 {
		t.Errorf("raster render has path tracer warnings: %+v", got)
	}

	// frames reports them once for the sequence.
	fdir := t.TempDir()
	code, stdout, stderr = runCapture(t, "frames", sc, "-renderer", "pathtrace", "-spp", "1", "-bounces", "0", "-size", "16x9", "-anim", filepath.Join(filepath.Dir(sc), "pt.cutscene.yaml"), "-fps", "4", "-o", fdir, "-json")
	if code != ExitOK {
		t.Fatalf("frames -renderer pathtrace: exit %d, stderr=%s", code, stderr)
	}
	var fdoc framesResult
	decodeOne(t, stdout, &fdoc)
	if got := pathtraceFindings(fdoc.Diagnostics); len(got) != len(want) {
		t.Errorf("frames pathtrace warnings = %v, want %d", slices.Collect(maps.Keys(got)), len(want))
	}
}

func TestPathtraceDiagnosticsMaterialCLI(t *testing.T) {
	sc := pathtraceScene(t)
	gold := filepath.Join(filepath.Dir(sc), "materials", "gold.material.yaml")
	code, stdout, stderr := runCapture(t, "material", gold, "-renderer", "pathtrace", "-spp", "1", "-bounces", "0", "-size", "16x16", "-o", filepath.Join(t.TempDir(), "m.png"), "-json")
	if code != ExitOK {
		t.Fatalf("material -renderer pathtrace: exit %d, stderr=%s", code, stderr)
	}
	var doc materialResult
	decodeOne(t, stdout, &doc)
	got := pathtraceFindings(doc.Diagnostics)
	d, ok := got["anisotropy"]
	if !ok || d.File != gold || d.Object != "" || strings.Contains(d.Message, "specimen") {
		t.Errorf("material pathtrace anisotropy warning = %+v (ok %v), want one about %s", d, ok, gold)
	}
	if len(got) != 1 {
		t.Errorf("material pathtrace warnings = %+v, want only anisotropy", got)
	}
}

func TestPathtraceDiagnosticsBatchCLI(t *testing.T) {
	sc := pathtraceScene(t)
	dir := filepath.Dir(sc)
	man := filepath.Join(dir, "jobs.yaml")
	out := t.TempDir()
	data := "scene: pt.scene.yaml\nsize: 16x9\njobs:\n  - name: traced\n    renderer: pathtrace\n    spp: 1\n    o: " + filepath.ToSlash(filepath.Join(out, "traced.png")) + "\n  - name: raster\n    o: " + filepath.ToSlash(filepath.Join(out, "raster.png")) + "\n"
	if err := os.WriteFile(man, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runCapture(t, "batch", man, "-json")
	if code != ExitOK {
		t.Fatalf("batch: exit %d, stderr=%s", code, stderr)
	}
	var doc batchResult
	decodeOne(t, stdout, &doc)
	got := pathtraceFindings(doc.Diagnostics)
	if len(got) != 2 {
		t.Errorf("batch pathtrace warnings = %v, want 2", slices.Collect(maps.Keys(got)))
	}
	for _, d := range got {
		if !strings.HasPrefix(d.Message, "traced: ") {
			t.Errorf("batch warning %q does not name the traced job", d.Message)
		}
	}
}
