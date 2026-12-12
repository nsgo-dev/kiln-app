package cli

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

const stackScene = `version: 4
layers:
  - name: main
    objects:
      - id: wall
        components:
          cloth3d: {width: 1, height: 1, cols: 2, rows: 2, contactGroup: layers}
      - id: sheet # keep this comment
        components:
          cloth3d: {width: 1, height: 1, cols: 2, rows: 2, contactGroup: layers, pins: [top]}
`

func TestClothSeparate(t *testing.T) {
	dir := t.TempDir()
	run := func(in, out string, options ...string) clothSeparation {
		t.Helper()
		code, stdout, stderr := runCLIForTest(t, append([]string{"cloth-separate", in, "-object", "sheet", "-o", out, "-json"}, options...)...)
		if code != ExitOK {
			t.Fatalf("%d: %s %s", code, stdout, stderr)
		}
		var rep clothSeparation
		decodeOne(t, stdout, &rep)
		return rep
	}
	in := writeTestFile(t, filepath.Join(dir, "original.scene.yaml"), stackScene)
	out := filepath.Join(dir, "clear.scene.yaml")
	r := run(in, out)
	if math.Abs(math.Abs(r.Translation[1])-.08) > 1e-5 || r.Translation[0] != 0 || r.Translation[2] != 0 {
		t.Fatal(r.Translation)
	}
	if string(readFile(t, in)) != stackScene || !bytes.Contains(readFile(t, out), []byte("# keep this comment")) {
		t.Fatal("lost scene content")
	}
	again := filepath.Join(dir, "again.scene.yaml")
	if run(out, again).Translation != (scene.Vec{}) || !bytes.Equal(readFile(t, out), readFile(t, again)) {
		t.Fatal("second pass changed the scene")
	}
	third := writeTestFile(t, filepath.Join(dir, "stack.scene.yaml"), stackScene+`      - id: third
        "y": 0.14
        components:
          cloth3d: {width: 1, height: 1, cols: 2, rows: 2}
`)
	if d := run(third, filepath.Join(dir, "lift.scene.yaml"), "-along", "y", "-gap", "0.1").Translation[1]; math.Abs(d-.24) > 1e-5 {
		t.Fatalf("moved into third sheet: %g", d)
	}
}

func TestClothSeparateNested(t *testing.T) {
	dir := t.TempDir()
	src := stackScene[:strings.Index(stackScene, "      - id: sheet")] + `      - id: holder
        rotZ: 1.57079632679
        scaleX: 2
        children:
          - id: sheet
            components:
              cloth3d: {width: 0.5, height: 1, cols: 2, rows: 2}
`
	in := writeTestFile(t, filepath.Join(dir, "in.scene.yaml"), src)
	out := filepath.Join(dir, "clear.scene.yaml")
	code, stdout, stderr := runCLIForTest(t, "cloth-separate", in, "-object", "sheet", "-o", out, "-along", "-y", "-json")
	if code != ExitOK {
		t.Fatalf("%s %s", stdout, stderr)
	}
	sc, _, err := scene.Load(out, scene.LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if x := sc.Built.Cloths["sheet"].Node.Local.Pos.X; math.Abs(float64(x)+.29) > 1e-5 {
		t.Fatalf("parent-local translation %g", x)
	}
}

func TestClothSeparateRefusals(t *testing.T) {
	dir := t.TempDir()
	in := writeTestFile(t, filepath.Join(dir, "in.scene.yaml"), stackScene)
	out := filepath.Join(dir, "out.scene.yaml")
	for _, args := range [][]string{{"-o", in}, {"-o", out, "-gap", "NaN"}, {"-o", out, "-along", "xy"}} {
		if code, _, _ := runCLIForTest(t, append([]string{"cloth-separate", in, "-object", "sheet"}, args...)...); code == ExitOK {
			t.Fatal(args)
		}
	}
	if string(readFile(t, in)) != stackScene {
		t.Fatal("overwrote input")
	}
	constrained := writeTestFile(t, filepath.Join(dir, "locked.scene.yaml"), strings.Replace(stackScene, "# keep this comment", "\n        limits: {\"y\": {min: 0, max: 0}}", 1))
	if code, _, _ := runCLIForTest(t, "cloth-separate", constrained, "-object", "sheet", "-along", "y", "-o", out); code != ExitFailed {
		t.Fatal("ignored transform limits")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("wrote an invalid output")
	}
}
