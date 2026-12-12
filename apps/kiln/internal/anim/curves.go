package anim

import (
	"math"
	"slices"

	"github.com/nsgo-dev/game/pkg/gltf"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

type curvePlayback struct {
	source             string
	loop               bool
	start, stop, speed float32
}

// RestoreCurves runs after spring and expression baking, which both require the regular sample grid. Keep their computed channels authoritative.
func (r curvePlayback) RestoreCurves(out *scene.GLBNodeAnimation, doc *gltf.Document, springs, expressions bool) {
	if r.source == "" || len(out.Times) == 0 {
		return
	}
	duration := out.Times[len(out.Times)-1]
	end := r.stop
	if end == 0 {
		end = duration * r.speed
	}
	if !(end > r.start && r.speed > 0) || math.IsInf(float64(end), 0) {
		return
	}
	for _, a := range doc.Animations {
		if a.Name != r.source {
			continue
		}
		for _, ch := range a.Channels {
			if len(ch.Times) == 0 || ch.Stride <= 0 || (ch.Path == gltf.PathWeights && expressions) || (ch.Path != gltf.PathWeights && springs) {
				continue
			}
			c := scene.GLBNodeChannel{Node: ch.TargetNode, Path: string(ch.Path), Interpolation: string(ch.Interpolation)}
			switch ch.Interpolation {
			case gltf.InterpolationStep:
				if !copySteps(&c, ch, r.start, end, a.Duration, r.loop) {
					continue
				}
			case gltf.InterpolationLinear:
				if r.loop && end >= a.Duration || !copyLinear(&c, ch, r.start, end) {
					continue
				}
			case gltf.InterpolationCubicSpline:
				if r.loop && end > a.Duration || !copyCubic(&c, ch, r.start, end, r.speed) {
					continue
				}
				if r.loop && end == a.Duration {
					w, n := ch.Stride, len(c.Values)
					if !slices.Equal(c.Values[w:2*w], c.Values[n-2*w:n-w]) {
						continue
					}
				}
			default:
				continue
			}
			if !retimeKeys(c.Times, r.start, r.speed, duration) {
				continue
			}
			idx := slices.IndexFunc(out.Channels, func(x scene.GLBNodeChannel) bool { return x.Node == c.Node && x.Path == c.Path })
			if idx < 0 {
				out.Channels = append(out.Channels, c)
			} else {
				out.Channels[idx] = c
			}
		}
		return
	}
}

// Include a final key even for a trimmed hold so the animation retains its requested duration. At a loop boundary the first key wins.
func copySteps(dst *scene.GLBNodeChannel, ch gltf.AnimationChannel, start, end, duration float32, loop bool) bool {
	if len(ch.Values) != len(ch.Times)*ch.Stride {
		return false
	}
	periods := 1
	if loop && duration > 0 {
		// Very short cycles can expand into millions of keys. Fall back to the sampled channel when the expanded data would exceed the bake budget.
		n := math.Floor(float64(end)/float64(duration)) + 1
		if n*float64(len(ch.Values)) > 1<<24 {
			return false
		}
		periods = int(n)
		if float32(periods)*duration <= end {
			periods++
		}
	}
	for cycle := range periods {
		base := float32(cycle) * duration
		for i, t := range ch.Times {
			at := base + t
			if cycle == 0 && i+1 < len(ch.Times) && ch.Times[i+1] <= start {
				continue
			}
			if i == 0 || at <= start {
				at = max(base, start)
			}
			if at > end || cycle+1 < periods && at >= float32(cycle+1)*duration {
				break
			}
			if n := len(dst.Times); n > 0 && at <= dst.Times[n-1] {
				return false
			}
			dst.Times = append(dst.Times, at)
			dst.Values = append(dst.Values, ch.Values[i*ch.Stride:(i+1)*ch.Stride]...)
		}
	}
	if dst.Times[len(dst.Times)-1] < end {
		dst.Times = append(dst.Times, end)
		dst.Values = append(dst.Values, dst.Values[len(dst.Values)-ch.Stride:]...)
	}
	return true
}

// Convert source times only after clipping. If float32 cannot distinguish adjacent keys, keep the regular bake.
func retimeKeys(times []float32, start, speed, duration float32) bool {
	for i, t := range times {
		times[i] = (t - start) / speed
		if i == len(times)-1 {
			times[i] = duration
		}
		if i > 0 && !(times[i] > times[i-1]) {
			return false
		}
	}
	return true
}

func clippedTimes(times []float32, start, end float32) []float32 {
	first, exact := slices.BinarySearch(times, start)
	if exact {
		first++
	}
	last, _ := slices.BinarySearch(times, end)
	keys := make([]float32, 1, last-first+2)
	keys[0] = start
	keys = append(keys, times[first:last]...)
	return append(keys, end)
}

// Keep sharp changes of direction between bake frames. Only the two cut points need interpolation.
func copyLinear(dst *scene.GLBNodeChannel, ch gltf.AnimationChannel, start, end float32) bool {
	if len(ch.Values) != len(ch.Times)*ch.Stride {
		return false
	}
	dst.Times = clippedTimes(ch.Times, start, end)
	for _, t := range dst.Times {
		if i, exact := slices.BinarySearch(ch.Times, t); exact {
			dst.Values = append(dst.Values, ch.Values[i*ch.Stride:(i+1)*ch.Stride]...)
			continue
		}
		s := ch.Sample(t)
		switch ch.Path {
		case gltf.PathRotation:
			v := s.Rotation
			dst.Values = append(dst.Values, v.X, v.Y, v.Z, v.W)
		case gltf.PathTranslation:
			v := s.Translation
			dst.Values = append(dst.Values, v.X, v.Y, v.Z)
		case gltf.PathScale:
			v := s.Scale
			dst.Values = append(dst.Values, v.X, v.Y, v.Z)
		case gltf.PathWeights:
			dst.Values = append(dst.Values, s.Weights...)
		default:
			return false
		}
	}
	return true
}

func copyCubic(dst *scene.GLBNodeChannel, ch gltf.AnimationChannel, start, end, speed float32) bool {
	w := ch.Stride
	if len(ch.Times) < 2 || len(ch.Values) != 3*w*len(ch.Times) {
		return false
	}
	dst.Times = clippedTimes(ch.Times, start, end)
	dst.Values = make([]float32, 3*w*len(dst.Times))
	for i, t := range dst.Times {
		key := dst.Values[3*w*i : 3*w*(i+1)]
		k, exact := slices.BinarySearch(ch.Times, t)
		switch {
		case exact:
			copy(key, ch.Values[3*w*k:])
			// glTF clamps before the first key and after the last, regardless of unused endpoint tangents.
			if k == 0 && i != 0 {
				clear(key[:w])
			}
			if k == len(ch.Times)-1 && i != len(dst.Times)-1 {
				clear(key[2*w:])
			}
		case k == 0 || k == len(ch.Times):
			value := 3*w*min(k, len(ch.Times)-1) + w
			copy(key[w:2*w], ch.Values[value:])
		case ch.Path == gltf.PathRotation:
			// Normalizing a new quaternion key would change the polynomial on the remaining segment.
			return false
		default:
			cubicBoundary(key, ch, k, t)
		}
		// glTF tangents are derivatives per second. The new clip traverses speed source seconds per second.
		for j := range w {
			key[j] *= speed
			key[2*w+j] *= speed
			if math.IsInf(float64(key[j]), 0) || math.IsInf(float64(key[2*w+j]), 0) {
				return false
			}
		}
	}
	return true
}

// Evaluate a Hermite segment and its derivative at a trim boundary between keys k-1 and k.
func cubicBoundary(key []float32, ch gltf.AnimationChannel, k int, t float32) {
	w := ch.Stride
	dt := float64(ch.Times[k]) - float64(ch.Times[k-1])
	u := (float64(t) - float64(ch.Times[k-1])) / dt
	left, right := ch.Values[3*w*(k-1):], ch.Values[3*w*k:]
	for j := range w {
		p, q := float64(left[w+j]), float64(right[w+j])
		m, n := float64(left[2*w+j])*dt, float64(right[j])*dt
		a, b := 2*(p-q)+m+n, 3*(q-p)-2*m-n
		key[w+j] = float32(((a*u+b)*u+m)*u + p)
		slope := float32(((3*a*u+2*b)*u + m) / dt)
		key[j], key[2*w+j] = slope, slope
	}
}
