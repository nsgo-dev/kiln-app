package render

import (
	"testing"

	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/scenemodel"
)

// strandScene is a thin, tilted strand, like a lock of hair, in front of a white sky.
const strandScene = `version: 4
name: Strand
environment:
  sky:
    kind: color
    color: "#ffffff"
  tonemapping: none
layers:
  - name: main
    objects:
      - id: cam
        posZ: 4
        camera:
          fov: 40
          current: true
      - id: strand
        rotZ: 0.5
        csg:
          shape: box
          size: [0.12, 2.2, 0.12]
`

// TestScreenOutlineKeepsWidthWhenSupersampled checks that a screen-space outline is as wide in the output with -ss as without it: unscaled, it came out a third as wide at -ss 3 and broke up along thin parts such as hair, and scaled twice it came out three times as wide.
func TestScreenOutlineKeepsWidthWhenSupersampled(t *testing.T) {
	const width = 1.5
	ink := func(ss int) float64 {
		b := buildScene(t, []byte(strandScene), "strand.scene.yaml")
		parts := 0
		for _, d := range b.Drawables {
			for i := range d.Parts {
				d.Parts[i].Material = scenemodel.Material{
					BaseColor:     math3d.Vec4{X: 1, Y: 1, Z: 1, W: 1},
					Unlit:         true,
					AlphaMode:     render3d.AlphaOpaque,
					OutlineColor:  math3d.Vec4{W: 1},
					OutlineWidth:  width,
					OutlineScreen: true,
				}
				parts++
			}
		}
		if parts == 0 {
			t.Fatal("the strand scene draws nothing")
		}
		s, err := NewSession(b, Options{W: 64, H: 36, SS: ss, MSAA: 1})
		if err != nil {
			t.Fatal(err)
		}
		cam, _ := s.Camera()
		img, _, err := s.Frame(cam)
		if cerr := s.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			t.Fatal(err)
		}
		// The ink is the outline's area in output pixels: the darkness of every pixel darker than the white strand and sky.
		var sum float64
		for i := 1; i < len(img.Pix); i += 4 {
			sum += max(0, 200-float64(img.Pix[i])) / 200
		}
		return sum
	}
	one := ink(1)
	if one < 20 {
		t.Fatalf("the strand's outline covers %.1f pixels at -ss 1, want a visible line", one)
	}
	for _, ss := range []int{2, 3} {
		if r := ink(ss) / one; r < 0.8 || r > 1.25 {
			t.Errorf("-ss %d draws %.2f times the outline of -ss 1, want about the same", ss, r)
		}
	}
}
