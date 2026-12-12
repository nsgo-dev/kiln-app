package cli

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

const animContactsScene = `version: 4
name: Drop
layers:
  - name: main
    objects:
      - id: cam
        "y": 1
        posZ: 6
        camera: {fov: 60, current: true}
      - id: sun
        rotX: -0.7
        light: {kind: directional}
      - id: ground
        "y": -0.05
        csg: {shape: box, size: [4, 0.1, 4]}
      - id: box
        "y": 2
        csg: {shape: box, size: [0.3, 0.3, 0.3]}
      - id: twinA
        "x": 1.5
        "y": 1
        csg: {shape: box, size: [0.3, 0.3, 0.3]}
      - id: twinB
        "x": 1.6
        "y": 1
        csg: {shape: box, size: [0.3, 0.3, 0.3]}
      - id: crate
        "x": -1.5
        "y": 0.15
        csg: {shape: box, size: [0.3, 0.3, 0.3]}
      - id: chest
        posZ: 1.5
        "y": 0.5
        mesh: box
        scaleX: 0.4
        scaleY: 0.4
        scaleZ: 0.4
        children:
          - id: lid
            "y": 1.05
            mesh: box
`

// The box sinks through the ground and back up and flips over in one frame; the twins overlap at rest and move together; the crate is pushed along the ground; the lid sinks into the chest it is a child of.
const animContactsCutscene = `version: 2
kind: timeline
scene: drop.scene.yaml
length: 1s
tracks:
  - id: sink
    kind: animation
    target: box
    clips:
      - {start: 0s, duration: 1s, animation: sink.animation.yaml}
  - id: twinA
    kind: animation
    target: twinA
    clips:
      - {start: 0s, duration: 1s, animation: rise.animation.yaml}
  - id: twinB
    kind: animation
    target: twinB
    clips:
      - {start: 0s, duration: 1s, animation: rise.animation.yaml}
  - id: push
    kind: animation
    target: crate
    clips:
      - {start: 0s, duration: 1s, animation: push.animation.yaml}
  - id: close
    kind: animation
    target: lid
    clips:
      - {start: 0s, duration: 1s, animation: close.animation.yaml}
`

func writeAnimContactsFixture(t *testing.T) (scene, cut string) {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"drop.scene.yaml":    animContactsScene,
		"drop.cutscene.yaml": animContactsCutscene,
		"sink.animation.yaml": `type: animation
version: 1
length: 1
tracks:
  - property: "y"
    keys: [{time: 0, value: 0.4}, {time: 0.5, value: -0.3, interp: linear}, {time: 1, value: 0.4}]
  - property: rotX
    keys: [{time: 0, value: 0}, {time: 0.25, value: 0}, {time: 0.26, value: 3.0}, {time: 1, value: 3.0}]
`,
		"rise.animation.yaml": `type: animation
version: 1
length: 1
tracks:
  - property: "y"
    keys: [{time: 0, value: 1}, {time: 1, value: 1.5}]
`,
		"push.animation.yaml": `type: animation
version: 1
length: 1
tracks:
  - property: "x"
    keys: [{time: 0, value: -1.5}, {time: 1, value: -1.2}]
`,
		"close.animation.yaml": `type: animation
version: 1
length: 1
tracks:
  - property: "y"
    keys: [{time: 0, value: 1.05}, {time: 1, value: 0.25}]
`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "drop.scene.yaml"), filepath.Join(dir, "drop.cutscene.yaml")
}

func TestCheckAnimContacts(t *testing.T) {
	sc, cut := writeAnimContactsFixture(t)
	code, out, errOut := runCLIForTest(t, "check", sc, "-anim", cut, "-anim-contacts", "-json")
	if code != ExitOK {
		t.Fatalf("check exit %d: %s %s", code, out, errOut)
	}
	var doc checkResult
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, out)
	}
	got := map[string][]diag.Diagnostic{}
	for _, d := range doc.Diagnostics {
		if strings.HasPrefix(d.Code, "anim-") {
			got[d.Code+" "+d.Object] = append(got[d.Code+" "+d.Object], d)
		}
	}
	want := []string{"anim-intersect box", "anim-below-ground box", "anim-pop box", "anim-slide crate"}
	for _, k := range want {
		if len(got[k]) != 1 {
			t.Errorf("want one %s, got %v", k, got[k])
		}
	}
	if len(got) != len(want) {
		t.Errorf("want only %v, got %v", want, got)
	}
	// The box passes through the 0.1 m ground slab on the way down and on the way up, not while it is wholly under it.
	if d := got["anim-intersect box"]; len(d) == 1 {
		if len(d[0].Frames) != 2 || d[0].Field != "tracks[0].clips[0].animation" || !strings.Contains(d[0].Message, `"ground" and "box"`) {
			t.Errorf("anim-intersect: %+v", d[0])
		}
	}
	if d := got["anim-pop box"]; len(d) == 1 && (len(d[0].Frames) != 1 || d[0].Frames[0] != [2]int{4, 5}) {
		t.Errorf("anim-pop frames: %v", d[0].Frames)
	}
	if d := got["anim-slide crate"]; len(d) == 1 && d[0].Field != "tracks[3].clips[0].animation" {
		t.Errorf("anim-slide field: %s", d[0].Field)
	}
	ac := doc.AnimContacts
	if ac == nil || ac.Frames != 12 || len(ac.Intersections) != 1 || len(ac.BelowGround) != 1 || len(ac.Slides) != 1 || len(ac.Pops) != 1 {
		t.Fatalf("animContacts: %+v", ac)
	}
	if s := ac.Slides[0]; s.Drift < 0.25 || s.Drift > 0.31 {
		t.Errorf("crate drift %v, want about 0.3 m", s.Drift)
	}
	if p := ac.Pops[0]; p.MaxMove != 0 || p.MaxTurn < 170 {
		t.Errorf("pop %+v, want a turn of about 172° and no move", p)
	}
}

func TestCheckAnimContactsOptIn(t *testing.T) {
	sc, cut := writeAnimContactsFixture(t)
	code, out, _ := runCLIForTest(t, "check", sc, "-anim", cut, "-json")
	if code != ExitOK || strings.Contains(out, `"anim-`) || strings.Contains(out, "animContacts") {
		t.Fatalf("check without -anim-contacts reported per-frame contacts (exit %d): %s", code, out)
	}
	code, _, errOut := runCLIForTest(t, "check", sc, "-anim-contacts")
	if code != ExitUsage || !strings.Contains(errOut, "-anim-contacts needs -anim") {
		t.Fatalf("-anim-contacts without -anim: exit %d, %s", code, errOut)
	}
}

func TestAnimGroundSlopeAndGaps(t *testing.T) {
	// A steep ramp over a second, lower face. The deepest vertex isn't the one lowest in world space.
	ramp := newAnimFrameMesh(scene.WorldMesh{
		Verts: [][3]float64{{0, 0, 0}, {2, 2, 0}, {0, 0, 2}, {0, -1, 0}, {2, -1, 0}, {0, -1, 2}},
		Tris:  [][3]int32{{0, 2, 1}, {3, 5, 4}},
	}).mesh()
	foot := newAnimFrameMesh(scene.WorldMesh{Verts: [][3]float64{{.1, .1, .25}, {1, .89, .25}, {1.5, -2, 1.5}}})
	i, d := foot.groundContact(ramp)
	if i != 1 || math.Abs(d+.11) > 1e-8 {
		t.Fatalf("deepest vertex %d, clearance %g", i, d)
	}
	if d := groundGap(ramp, [3]float64{1.5, 0, 1.5}); !math.IsInf(d, 1) {
		t.Fatalf("false ground across a gap: %v", d)
	}
	if i, d := foot.groundContact(nil); i != 2 || d != -2 {
		t.Fatalf("fallback vertex %d, clearance %g", i, d)
	}
}

func TestCheckAnimContactsGroundMesh(t *testing.T) {
	sc, cut := writeAnimContactsFixture(t)
	// Raise the platform and the sliding crate by 30 cm. The falling box still follows the original trajectory.
	body := strings.NewReplacer(`"y": -0.05`, `"y": 0.25`, `"y": 0.15`, `"y": 0.45`).Replace(animContactsScene)
	if err := os.WriteFile(sc, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	check := func(extra ...string) *animContactsInfo {
		t.Helper()
		code, out, errOut := runCLIForTest(t, append([]string{"check", sc, "-anim", cut, "-anim-contacts", "-json"}, extra...)...)
		if code != ExitOK {
			t.Fatalf("check exit %d: %s", code, errOut)
		}
		var result checkResult
		decodeOne(t, out, &result)
		if result.AnimContacts == nil {
			t.Fatal("missing sweep")
		}
		return result.AnimContacts
	}
	flat := check()
	raised := check("-anim-ground", "ground")
	if flat.Ground != "" || len(flat.Slides) != 0 || raised.Ground != "ground" || len(raised.Slides) != 1 || raised.Slides[0].Object != "crate" || raised.Slides[0].Drift < .25 {
		t.Fatalf("unexpected slides: %v, %v", flat.Slides, raised.Slides)
	}
	if len(flat.BelowGround) != 1 || len(raised.BelowGround) != 1 || raised.BelowGround[0].Object != "box" || math.Abs(raised.BelowGround[0].Depth-flat.BelowGround[0].Depth-.3) > 1e-5 {
		t.Fatalf("unexpected penetrations: %v, %v", flat.BelowGround, raised.BelowGround)
	}
	for _, flags := range [][]string{
		{"-anim-ground", "ground"},
		{"-anim-contacts", "-anim-ground", "missing"},
		{"-anim-contacts", "-anim-ground", "crate"},
	} {
		code, _, msg := runCLIForTest(t, append([]string{"check", sc, "-anim", cut}, flags...)...)
		if code != ExitUsage || !strings.Contains(msg, "-anim-ground") {
			t.Fatalf("flags %v: exit %d, %s", flags, code, msg)
		}
	}
}

func TestCheckAnimContactsPlatform(t *testing.T) {
	sc, cut := writeAnimContactsFixture(t)
	// Move the ground out from under the stationary crate and raise it during the second half.
	writeTestFile(t, cut, `version: 2
kind: timeline
scene: drop.scene.yaml
length: 1s
tracks:
  - id: lift
    kind: animation
    target: ground
    clips:
      - {start: 0s, duration: 1s, animation: lift.animation.yaml}
`)
	writeTestFile(t, filepath.Join(filepath.Dir(sc), "lift.animation.yaml"), `type: animation
version: 1
length: 1
tracks:
  - property: "x"
    keys: [{time: 0, value: 0}, {time: 0.5, value: -0.3}, {time: 1, value: -0.3}]
  - property: "y"
    keys: [{time: 0, value: -0.05}, {time: 0.5, value: -0.05}, {time: 0.9, value: 0.05}, {time: 1, value: 0.05}]
`)
	args := []string{"check", sc, "-anim", cut, "-anim-contacts", "-anim-platform", "ground"}
	code, out, msg := runCapture(t, append(args, "-json")...)
	if code != ExitOK {
		t.Fatalf("check: %d %s", code, msg)
	}
	var result checkResult
	decodeOne(t, out, &result)
	info := result.AnimContacts
	if info == nil || len(info.Slides) != 1 || info.Slides[0].Object != "crate" || math.Abs(info.Slides[0].Drift-.3) > 1e-4 {
		t.Fatalf("relative drift: %+v", info)
	}
	if len(info.BelowGround) != 1 || info.BelowGround[0].Object != "crate" || math.Abs(info.BelowGround[0].Depth-.1) > 1e-4 || info.BelowGround[0].Point[0] > -1.34 {
		t.Fatalf("penetration in world coordinates: %+v", info.BelowGround)
	}
	for _, extra := range [][]string{{"-anim-ground", "ground"}, {"-anim-platform", "missing"}} {
		if code, _, msg := runCapture(t, append(args, extra...)...); code != ExitUsage || !strings.Contains(msg, "-anim-platform") {
			t.Fatalf("%v: %d %s", extra, code, msg)
		}
	}
}

func TestClothCrossings(t *testing.T) {
	sheet := scene.WorldMesh{Object: "flag", Verts: [][3]float64{{0, 0, 0}, {1, 0, 0}, {0, 1, 0}, {1, 1, 0}, {.25, .25, -1}, {.25, .25, 1}, {.5, .25, 0}}, Tris: [][3]int32{{0, 1, 2}, {2, 1, 3}, {4, 5, 6}}}
	var hit animClothIntersect
	hit.measure(sheet, 2, time.Second)
	hit.measure(sheet, 2, time.Second+1)
	hit.measure(sheet, 3, 2*time.Second)
	sheet.Verts[4][2] = 1
	hit.measure(sheet, 4, 3*time.Second)
	sheet.Verts[4][2] = -1
	hit.measure(sheet, 5, 4*time.Second)
	if hit.MaxPairs != 1 || hit.MaxFrame != 2 || hit.MaxTime != 1 || hit.Point[2] != 0 || len(hit.frames) != 3 || hit.frames[2] != 5 {
		t.Fatalf("crossings: %+v", hit)
	}
}

func TestSeparateClothTriangles(t *testing.T) {
	a := scene.WorldMesh{Verts: [][3]float64{{0, 0, 0}, {1, 0, 0}, {0, 1, 0}}, Tris: [][3]int32{{0, 0, 1}, {0, 1, 2}}}
	b := scene.WorldMesh{Verts: [][3]float64{{.25, .25, -1}, {.25, .25, 1}, {.5, .25, 0}}, Tris: [][3]int32{{0, 1, 2}}}
	mesh := toPolyMesh(a)
	count, hits := mesh.CrossingsWith(toPolyMesh(b))
	if count != 1 || len(hits) != 1 || hits[0].Faces != [2]int{1, 0} || hits[0].Point.Z != 0 {
		t.Fatalf("lost face indices: %+v", hits)
	}
	b.Verts[0][2] = 0
	for _, other := range []scene.WorldMesh{a, b} {
		if n, _ := mesh.CrossingsWith(toPolyMesh(other)); n != 0 {
			t.Fatal("mere contact counted as crossing")
		}
	}
}

func TestClothCrossingIndices(t *testing.T) {
	// Face zero is collapsed. Twenty parallel vertical triangles pierce face one in reverse spatial order.
	sheet := scene.WorldMesh{Verts: [][3]float64{{0, 0, 0}, {1, 0, 0}, {0, 1, 0}}, Tris: [][3]int32{{0, 0, 1}, {0, 1, 2}}}
	for i := range 20 {
		x := float64(20-i) * .03
		n := int32(len(sheet.Verts))
		sheet.Verts = append(sheet.Verts, [3]float64{x, .1, -1}, [3]float64{x, .1, 1}, [3]float64{x, .2, 0})
		sheet.Tris = append(sheet.Tris, [3]int32{n, n + 1, n + 2})
	}
	var hit animClothIntersect
	hit.measure(sheet, 1, 0)
	if hit.MaxPairs != 20 || len(hit.PeakCrossings) != 16 || hit.Point != hit.PeakCrossings[0].Point {
		t.Fatalf("bad peak: %+v", hit)
	}
	for i, h := range hit.PeakCrossings {
		if h.Triangles != [2]int{1, 2 + i} || math.Abs(h.Point[0]-float64(20-i)*.03) > 1e-6 || h.Point[2] != 0 {
			t.Fatalf("sample %d: %+v", i, h)
		}
	}
}

func TestCheckAnimContactsCloth(t *testing.T) {
	dir := t.TempDir()
	const sheet = `version: 4
name: Fold
layers:
  - name: main
    objects:
      - id: cam
        posZ: 5
        camera: {current: true}
      - id: flag
        "y": 2
        rotX: -1.56
        components:
          cloth3d:
            width: 1
            height: 1.5
            cols: 8
            rows: 12
            disableBending: true
            pins: [topLeft, topRight]
`
	cut := writeTestFile(t, filepath.Join(dir, "fold.cutscene.yaml"), `version: 2
kind: timeline
scene: fold.scene.yaml
length: 1s
tracks:
  - id: pan
    kind: animation
    target: cam
    clips:
      - {start: 0s, duration: 1s, animation: pan.animation.yaml}
`)
	writeTestFile(t, filepath.Join(dir, "pan.animation.yaml"), `type: animation
version: 1
length: 1
tracks:
  - property: x
    keys: [{time: 0, value: 0}, {time: 1, value: 0.1}]
`)
	var paired []animClothIntersect
	check := func(src, fps string) []animClothIntersect {
		t.Helper()
		path := writeTestFile(t, filepath.Join(dir, "fold.scene.yaml"), src)
		code, out, msg := runCLIForTest(t, "check", path, "-anim", cut, "-anim-contacts", "-fps", fps, "-json")
		if code != ExitOK {
			t.Fatalf("check %d: %s", code, msg)
		}
		var doc checkResult
		decodeOne(t, out, &doc)
		if doc.AnimContacts == nil {
			t.Fatal("missing contact sweep")
		}
		paired = doc.AnimContacts.ClothPairIntersections
		pairWarnings := 0
		for _, d := range doc.Diagnostics {
			if d.Code == diag.CodeClothIntersect {
				pairWarnings++
				if d.Object != "flag" || d.Severity != diag.Warning {
					t.Fatalf("paired warning: %+v", d)
				}
			}
		}
		if pairWarnings != len(paired) {
			t.Fatalf("got %d warnings for %+v", pairWarnings, paired)
		}
		hits := doc.AnimContacts.ClothIntersections
		warnings := 0
		for _, d := range doc.Diagnostics {
			if d.Code == diag.CodeClothSelfIntersect {
				warnings++
				if (d.Object != "flag" && d.Object != "banner") || d.Severity != diag.Warning {
					t.Fatalf("cloth warning: %+v", d)
				}
			}
		}
		if warnings != len(hits) {
			t.Fatalf("got %d warnings for %+v", warnings, hits)
		}
		return hits
	}
	if hits := check(strings.Replace(sheet, "-1.56", "1.56", 1), "24"); len(hits) != 0 {
		t.Fatalf("hanging sheet: %+v", hits)
	}
	slow := check(sheet, "1")
	if len(slow) != 1 || len(slow[0].Frames) != 1 || slow[0].Frames[0] != [2]int{1, 1} {
		t.Fatalf("missing fold within the only output frame: %+v", slow)
	}
	hits := check(sheet, "24")
	if len(hits) != 1 || hits[0].Object != "flag" || hits[0].MaxPairs < 1 || len(hits[0].Frames) == 0 || hits[0].Frames[0][0] <= 1 || hits[0].MaxFrame < hits[0].Frames[0][0] || hits[0].MaxFrame > 24 || hits[0].Point[1] <= 0 {
		t.Fatalf("folding sheet: %+v", hits)
	}
	if len(hits[0].PeakCrossings) != min(16, hits[0].MaxPairs) || !slices.Equal(hits[0].PeakCrossings, slow[0].PeakCrossings) {
		t.Fatal("missing or unstable cloth witnesses")
	}
	if slow[0].MaxTime <= 0 || slow[0].MaxTime >= 1 || slow[0].MaxTime != hits[0].MaxTime || slow[0].MaxPairs != hits[0].MaxPairs {
		t.Fatalf("peak changed with frame rate: %+v vs %+v", slow, hits)
	}
	// The two step clocks interleave. Advancing one must not skip a tick on the other.
	banner := strings.Replace(sheet[strings.Index(sheet, "      - id: flag"):], "id: flag", "id: banner\n        x: 3", 1)
	banner = strings.Replace(banner, "cols: 8", "rate: 47.5\n            cols: 8", 1)
	for _, fps := range []string{"1", "24", "120"} {
		both := check(sheet+banner, fps)
		if len(paired) != 0 || len(both) != 2 || both[0].Object != "flag" || both[1].Object != "banner" || both[0].MaxTime != slow[0].MaxTime || both[0].MaxPairs != slow[0].MaxPairs || both[1].MaxTime <= 0 {
			t.Fatalf("interleaved rates at %s fps: %+v", fps, both)
		}
	}
	// A horizontal sheet falls through the upper edge of the vertical one between output frames.
	vertical := strings.Replace(sheet, "-1.56", "1.56", 1)
	horizontal := strings.NewReplacer("x: 3", "x: 0.04\n        posZ: -0.31", `"y": 2`, `"y": 2.91`, "rotX: -1.56", "rotX: 0").Replace(banner)
	var first animClothIntersect
	for _, fps := range []string{"1", "24", "120"} {
		check(vertical+horizontal, fps)
		if len(paired) != 1 || paired[0].Object != "flag" || paired[0].Other != "banner" || paired[0].MaxTime <= 0 || paired[0].MaxTime >= 1 || len(paired[0].PeakCrossings) != 16 {
			t.Fatalf("missing sheet crossing at %s fps: %+v", fps, paired)
		}
		if fps == "1" {
			first = paired[0]
		} else if first.MaxTime != paired[0].MaxTime || first.MaxPairs != paired[0].MaxPairs || !slices.Equal(first.PeakCrossings, paired[0].PeakCrossings) {
			t.Fatalf("sheet peak changed at %s fps", fps)
		}
	}
	grouped := strings.ReplaceAll(vertical+horizontal, "width: 1", "contactGroup: layers\n            width: 1")
	for _, fps := range []string{"1", "24", "120"} {
		self := check(grouped, fps)
		if len(paired) > 0 || len(self) > 0 {
			t.Fatalf("contact group at %s fps: self %+v pair %+v", fps, self, paired)
		}
	}
	check(vertical+strings.Replace(horizontal, "2.91", "1.39", 1), "1")
	if len(paired) != 1 || paired[0].MaxTime != 0 || paired[0].MaxFrame != 1 {
		t.Fatalf("missing initial crossing: %+v", paired)
	}
	// A diameter of one grid spacing keeps the two sides of this fold apart.
	protected := strings.Replace(sheet, "disableBending: true", "disableBending: true\n            selfContact: true\n            particleRadius: 0.0625", 1)
	// With only one substep several folds pass through the endpoint test. Particle contact can still leave gaps between triangles.
	fast := strings.Replace(protected, "particleRadius: 0.0625", "particleRadius: 0.0625\n            rate: 20\n            substeps: 1", 1)
	discrete := check(fast, "24")
	swept := check(strings.Replace(fast, "selfContact", "sweptSelfContact", 1), "24")
	if len(discrete) != 1 || len(swept) > 0 && swept[0].MaxPairs >= discrete[0].MaxPairs {
		t.Fatalf("fast fold did not improve: discrete %+v swept %+v", discrete, swept)
	}
	for _, fps := range []string{"1", "24", "120"} {
		if got := check(strings.Replace(fast, "selfContact", "meshSelfContact", 1), fps); len(got) != 0 {
			t.Fatalf("mesh contact at %s fps left crossings: %+v", fps, got)
		}
	}
	for _, mode := range []string{"selfContact", "sweptSelfContact", "meshSelfContact"} {
		if got := check(strings.Replace(protected, "selfContact", mode, 1), "24"); len(got) != 0 {
			t.Fatalf("%s left crossings: %+v", mode, got)
		}
	}
}
