package scene

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"slices"
	"testing"

	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/scene3d"
	"github.com/nsgo-dev/game/pkg/scenemodel"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/garment"
)

// clothSheet is a 0.4 m square of clothing below the neck whose surface is jittered, which the rebuild keeps, and whose texture bakes light into it: teal on the left with a white stripe, white on the right. A separate shard lies beside it.
func clothSheet() (mvPart, *image.NRGBA) {
	const n, size, tex = 40, 0.4, 256
	var m render3d.Mesh
	for j := 0; j <= n; j++ {
		for i := 0; i <= n; i++ {
			jit := 0.004 * float64(1-2*((i+j)%2))
			m.Positions = append(m.Positions, math3d.Vec3{X: float32(size * float64(i) / n), Y: float32(0.6 + size*float64(j)/n), Z: float32(jit)})
			m.UVs = append(m.UVs, math3d.Vec2{X: float32(i) / n, Y: float32(j) / n})
			m.Normals = append(m.Normals, math3d.Vec3{Z: 1})
		}
	}
	for j := 0; j < n; j++ {
		for i := 0; i < n; i++ {
			a := uint32(j*(n+1) + i)
			m.Indices = append(m.Indices, a, a+1, a+n+1, a+1, a+n+2, a+n+1)
		}
	}
	s := uint32(len(m.Positions))
	for _, p := range [][3]float32{{0.5, 0.7, 0}, {0.51, 0.7, 0}, {0.5, 0.71, 0}} {
		m.Positions = append(m.Positions, math3d.Vec3{X: p[0], Y: p[1], Z: p[2]})
		m.UVs = append(m.UVs, math3d.Vec2{X: 0.99, Y: 0.99})
		m.Normals = append(m.Normals, math3d.Vec3{Z: 1})
	}
	m.Indices = append(m.Indices, s, s+1, s+2)
	img := image.NewNRGBA(image.Rect(0, 0, tex, tex))
	for y := 0; y < tex; y++ {
		for x := 0; x < tex; x++ {
			light := 0.92 + 0.08*math.Sin(float64(x)/9)*math.Cos(float64(y)/13)
			c := [3]float64{0.55, 0.78, 0.86}
			if x >= tex/2 {
				c = [3]float64{0.93, 0.92, 0.95}
			} else if y >= 120 && y < 124 {
				c = [3]float64{0.97, 0.97, 0.98}
			}
			img.SetNRGBA(x, y, color.NRGBA{uint8(255 * math.Min(1, c[0]*light)), uint8(255 * math.Min(1, c[1]*light)), uint8(255 * math.Min(1, c[2]*light)), 255})
		}
	}
	node := scene3d.NewNode("cloth")
	d := &scenemodel.Drawable{Node: node, Parts: []scenemodel.Part{{Mesh: m, Material: scenemodel.Material{BaseColor: math3d.Vec4{X: 1, Y: 1, Z: 1, W: 1}, BaseColorTexture: &scenemodel.Texture{Image: img}}}}}
	mp := mvPart{d: d, kind: "cloth"}
	for _, v := range m.Positions {
		mp.world = append(mp.world, [3]float64{float64(v.X), float64(v.Y), float64(v.Z)})
	}
	return mp, img
}

func TestRebuildClothFlattensAndCleans(t *testing.T) {
	mp, src := clothSheet()
	parts := []mvPart{mp}
	rep := rebuildCloth(parts, nil, 1.2, 0.6, 0.5, 0.3)
	if rep.Dropped != 1 {
		t.Errorf("dropped %d triangles, want the one shard", rep.Dropped)
	}
	for i, p := range parts[0].world {
		if q := mp.d.Parts[0].Mesh.Positions[i]; float64(q.Z) != p[2] {
			t.Fatalf("vertex %d moved", i)
		}
	}
	out := parts[0].d.Parts[0].Material.BaseColorTexture.Image
	if out == image.Image(src) {
		t.Fatal("the texture was not redrawn")
	}
	// The baked light is gone: each half away from the stripe and the seam is one flat colour.
	flat := func(x0, x1, y0, y1 int) map[color.Color]bool {
		seen := map[color.Color]bool{}
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				seen[out.At(x, y)] = true
			}
		}
		return seen
	}
	if c := flat(10, 110, 10, 100); len(c) != 1 {
		t.Errorf("the teal half has %d colours, want 1", len(c))
	}
	if c := flat(146, 246, 10, 246); len(c) != 1 {
		t.Errorf("the white half has %d colours, want 1", len(c))
	}
	// The stripe on the teal stays as a light line.
	lum := func(x, y int) float64 {
		r, g, b, _ := out.At(x, y).RGBA()
		return float64(r+g+b) / 3 / 65535
	}
	if lum(60, 121) < lum(60, 60)+0.1 {
		t.Errorf("the stripe is gone: %.2f on teal %.2f", lum(60, 121), lum(60, 60))
	}
	// Teal and white cover the sheet, but for the stripe's own band.
	top := []int{}
	for _, r := range rep.Regions {
		top = append(top, r.Triangles)
	}
	slices.Sort(top)
	if n := len(top); n < 2 || top[n-1]+top[n-2] < 95*(40*40*2)/100 {
		t.Errorf("regions %+v, want teal and white over the sheet", rep.Regions)
	}
}

// The model's skin kept under the clothing reads its covering region's colour from a swatch: one flat colour, not a stretch across the atlas.
func TestRebuildClothPaintsKeptSkin(t *testing.T) {
	mp, _ := clothSheet()
	m := &mp.d.Parts[0].Mesh
	for i := range m.UVs {
		m.UVs[i] = math3d.Vec2{X: 0.75 * m.UVs[i].X, Y: 0.75 * m.UVs[i].Y}
	}
	var sm render3d.Mesh
	for _, p := range [][3]float32{{0.05, 0.7, -0.005}, {0.08, 0.7, -0.005}, {0.05, 0.73, -0.005}} {
		sm.Positions = append(sm.Positions, math3d.Vec3{X: p[0], Y: p[1], Z: p[2]})
		sm.UVs = append(sm.UVs, math3d.Vec2{X: 0.9, Y: 0.9})
		sm.Normals = append(sm.Normals, math3d.Vec3{Z: 1})
	}
	sm.Indices = []uint32{0, 1, 2}
	img := mp.d.Parts[0].Material.BaseColorTexture.Image
	mp.d.Parts = append(mp.d.Parts, scenemodel.Part{Mesh: sm, Material: scenemodel.Material{BaseColorTexture: &scenemodel.Texture{Image: img}}})
	skin := mvPart{d: mp.d, pi: 1, kind: "skin"}
	for _, v := range sm.Positions {
		skin.world = append(skin.world, [3]float64{float64(v.X), float64(v.Y), float64(v.Z)})
	}
	parts := []mvPart{mp, skin}
	rep := rebuildCloth(parts, nil, 1.2, 0.6, 0.5, 0.3)
	rest := rep.paintKept(parts, [][]bool{nil, {true}})
	if rest[1][0] {
		t.Fatal("the kept skin was left for recolourKept")
	}
	uv := mp.d.Parts[1].Mesh.UVs
	if uv[0] != uv[1] || uv[0] != uv[2] {
		t.Fatalf("the kept skin spans the atlas: %v", uv)
	}
	out := mp.d.Parts[1].Material.BaseColorTexture.Image
	w := out.Bounds().Dx()
	if got, want := out.At(int(uv[0].X*float32(w)), int(uv[0].Y*float32(w))), out.At(40, 40); got != want {
		t.Errorf("the kept skin reads %v, want the teal region's %v", got, want)
	}
}

// TestSheerGarmentKeepsToonLook checks that a sheer piece with an outline still exports its toon look: a blended surface draws no outline, so a look with one would not match the material and the file would carry the piece unshaded.
func TestSheerGarmentKeepsToonLook(t *testing.T) {
	var cloth scenemodel.Material
	toonPresets[toonCloth].apply(&cloth)
	look := garmentLook(cloth)
	look.Outline = &ToonOutline{Color: "#324552", Width: 1.5}
	var parts []scenemodel.Part
	for i, a := range []float64{1, 0.55} {
		m := garmentMat(garment.Material{Name: fmt.Sprintf("Piece%d", i), Color: [3]float64{0.6, 0.75, 0.85}, Alpha: a, Outline: 1}, look)
		parts = append(parts, scenemodel.Part{MaterialID: uint32(i + 1), Material: m})
	}
	b := &scenemodel.Built{Drawables: []*scenemodel.Drawable{{Node: scene3d.NewNode(outfitName), Parts: parts}}}
	looks := partToonLooks(b, nil)
	for _, p := range parts {
		if _, ok := looks[p.MaterialID]; !ok {
			t.Errorf("%s (alpha %v) has no toon look to export", p.Material.Name, p.Material.BaseColor.W)
		}
	}
}

// The collar's texture is the outside's colour below the edge and the collar's above it, the stripes in trim at their distances from the edge.
func TestCollarTextureStripes(t *testing.T) {
	outside, collar, trim := color.NRGBA{R: 240, G: 240, B: 245, A: 255}, color.NRGBA{R: 120, G: 200, B: 220, A: 255}, color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	img := collarTexture(outside, collar, trim, collarStripesDefault)
	w := img.Bounds().Dx()
	at := func(d float64) color.NRGBA {
		return img.At(int(float64(collarU(d))*float64(w)), 0).(color.NRGBA)
	}
	for _, c := range []struct {
		d    float64
		want color.NRGBA
	}{{-0.008, outside}, {0.004, collar}, {0.013, trim}, {0.019, collar}, {0.025, trim}, {0.045, collar}} {
		if got := at(c.d); got != c.want {
			t.Errorf("%.3f m from the edge: %v, want %v", c.d, got, c.want)
		}
	}
	if u := collarU(1); u >= 1 {
		t.Errorf("U %v far past the band wraps", u)
	}
}

func TestDistanceTransform(t *testing.T) {
	const w, h = 7, 5
	seed := make([]bool, w*h)
	seed[2*w+1] = true
	d := distanceTransform(seed, w, h)
	for y := range h {
		for x := range w {
			want := math.Hypot(float64(x-1), float64(y-2))
			if math.Abs(d[y*w+x]-want) > 1e-9 {
				t.Fatalf("(%d,%d): %v, want %v", x, y, d[y*w+x], want)
			}
		}
	}
	if d := distanceTransform(make([]bool, 4), 2, 2); !math.IsInf(d[0], 1) {
		t.Errorf("no seed: %v, want +Inf", d[0])
	}
}
