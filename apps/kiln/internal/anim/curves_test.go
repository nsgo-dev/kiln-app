package anim

import (
	"math"
	"slices"
	"testing"

	"github.com/nsgo-dev/game/pkg/gltf"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

func TestTrimCubicMorphAcrossInteriorKey(t *testing.T) {
	src := gltf.AnimationChannel{Path: gltf.PathWeights, Stride: 2, Interpolation: gltf.InterpolationCubicSpline,
		Times:  []float32{0, .5, 1.5},
		Values: []float32{0, 0, 0, 1, 1, -2, .25, 1, .6, .25, -1, .5, 0, -1, 0, .5, 0, 0},
	}
	orig := slices.Clone(src.Values)
	var dst scene.GLBNodeChannel
	if !copyCubic(&dst, src, .25, 1.25, 2) || !retimeKeys(dst.Times, .25, 2, .5) {
		t.Fatal("cannot trim morph curve")
	}
	if !slices.Equal(dst.Times, []float32{0, .125, .5}) || !slices.Equal(src.Values, orig) {
		t.Fatalf("keys %v or source changed", dst.Times)
	}
	trim := src
	trim.Times, trim.Values = dst.Times, dst.Values
	for i := range 65 {
		at := float32(i) / 128
		got, want := trim.Sample(at).Weights, src.Sample(.25+2*at).Weights
		for j := range want {
			if math.Abs(float64(got[j]-want[j])) > 1e-5 {
				t.Fatalf("morph at %g got %v want %v", at, got, want)
			}
		}
	}
}

func TestCubicRotationRetime(t *testing.T) {
	src := gltf.AnimationChannel{Path: gltf.PathRotation, Stride: 4, Interpolation: gltf.InterpolationCubicSpline,
		Times: []float32{0, 1}, Values: []float32{0, 0, 0, 0, 0, 0, 0, 1, 0, 2, 0, 0, 0, -1, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0}}
	var dst scene.GLBNodeChannel
	if !copyCubic(&dst, src, 0, 1, 2) || dst.Values[9] != 4 || dst.Values[13] != -2 {
		t.Fatalf("incorrect quaternion derivatives %v", dst.Values)
	}
	if copyCubic(&scene.GLBNodeChannel{}, src, .25, 1, 2) {
		t.Fatal("a cut through a normalized quaternion curve needs sampled poses")
	}
}
