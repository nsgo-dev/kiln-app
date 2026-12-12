package cli

import (
	"math"
	"slices"
	"strings"

	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/math3d"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

// Thresholds of the chain and timing checks of check -anim-contacts.
const (
	// chainHitTol is how far, in metres, a vertex a hair or skirt chain swings may sink into one of its chain's colliders before it counts, the tolerance kiln clip's spring bake reports hairHits and skirtHits with.
	chainHitTol = 0.001
	// chainShare is the least weight a vertex gives one chain's joints to count as swung by it.
	chainShare = 0.5
	// accentKey is how deep, as a share of the lower of the two speed peaks either side, a dip in the motion's speed must reach to count as a key pose rather than a wobble between them.
	accentKey = 0.7
)

// animChainHits is one skin's hair or skirt chains passing into the colliders their spring setup gives them: the frames and their count.
type animChainHits struct {
	Object string   `json:"object"`
	Kind   string   `json:"kind"`
	Frames [][2]int `json:"frames"`
	Count  int      `json:"count"`
}

// animTiming is the spacing of the skinned bodies' motion, the hair and skirt chains left out: the frames of the key poses, where the speed of the skin relative to its centre dips; the peak speed between each two, in metres per second; and the largest ratio of the peak of one span to the next, above 2 when the clip has an anticipation leading slowly into a fast move or a follow-through settling slowly out of one.
type animTiming struct {
	KeyPoses  []int     `json:"keyPoses"`
	Peaks     []float64 `json:"peaks"`
	PeakRatio float64   `json:"peakRatio"`
}

// chainCheck counts, over a clip's frames, the frames in which a skin's chain vertices are inside their chains' colliders.
type chainCheck struct {
	pose  *scene.SkinPose
	verts []chainVert
	// chains is each chain's kind, hair or skirt, and colliders.
	chains []chainCols
	frames map[string][]int
	// body is a sample of the vertices no chain swings, by surface and vertex, and last their world positions at the previous frame.
	body [][2]int
	last [][3]float64
}

type chainVert struct{ surf, v, chain int }

type chainCols struct {
	kind string
	cols []chainCollider
}

type chainCollider struct {
	joint     int
	capsule   bool
	off, tail math3d.Vec3
	radius    float32
}

// newChainChecks prepares the chain checks of every skin of sc whose model has a spring setup, with the skins posed at rest.
func newChainChecks(sc *scene.Scene, skins []*skinCheck) []*chainCheck {
	var out []*chainCheck
	for _, k := range skins {
		p := k.pose
		c := &chainCheck{pose: p, frames: map[string][]int{}}
		joint := map[string]int{}
		for i, j := range p.Joints {
			joint[j.Name] = i
		}
		var sb *gltf.VRMCSpringBone
		if m := sc.Built.Models[p.Object]; m != nil && m.Doc != nil {
			sb, _ = m.Doc.SpringBone()
		}
		chainOf := map[int]int{}
		if sb != nil {
			doc := sc.Built.Models[p.Object].Doc
			name := func(n int) string {
				if n < 0 || n >= len(doc.Nodes) {
					return ""
				}
				return doc.Nodes[n].Name
			}
			for _, sp := range sb.Springs {
				cc := chainCols{kind: "skirt"}
				for _, g := range sp.ColliderGroups {
					if g < 0 || g >= len(sb.ColliderGroups) {
						continue
					}
					for _, ci := range sb.ColliderGroups[g].Colliders {
						if ci < 0 || ci >= len(sb.Colliders) {
							continue
						}
						col := sb.Colliders[ci]
						j, ok := joint[name(col.Node)]
						if !ok || (col.Shape.Kind != gltf.VRMCColliderSphere && col.Shape.Kind != gltf.VRMCColliderCapsule) {
							continue
						}
						cc.cols = append(cc.cols, chainCollider{joint: j, capsule: col.Shape.Kind == gltf.VRMCColliderCapsule, off: col.Shape.Offset, tail: col.Shape.Tail, radius: col.Shape.Radius})
					}
				}
				for _, sj := range sp.Joints {
					n := name(sj.Node)
					if strings.HasPrefix(n, "Hair") {
						cc.kind = "hair"
					}
					if j, ok := joint[n]; ok {
						chainOf[j] = len(c.chains)
					}
				}
				c.chains = append(c.chains, cc)
			}
		}
		for si, sf := range p.Surfaces {
			for v := range sf.Verts {
				share := map[int]float32{}
				for e, ji := range sf.Joints[v] {
					if ch, ok := chainOf[int(ji)]; ok {
						share[ch] += sf.Weights[v][e]
					}
				}
				best, bw := -1, float32(0)
				for ch, w := range share {
					if w > bw || (w == bw && ch < best) {
						best, bw = ch, w
					}
				}
				if best >= 0 && bw >= chainShare {
					c.verts = append(c.verts, chainVert{si, v, best})
				} else if len(share) == 0 && v%5 == 0 {
					c.body = append(c.body, [2]int{si, v})
				}
			}
		}
		out = append(out, c)
	}
	return out
}

// frame checks frame n at the pose the skin checks last updated, and returns the mean speed in metres per frame of the body vertices relative to their centre since the frame before, 0 on the first.
func (c *chainCheck) frame(n int) float64 {
	p := c.pose
	mats := map[int]math3d.Mat4{}
	world := func(j int) math3d.Mat4 {
		m, ok := mats[j]
		if !ok {
			m = p.JointMatrix(j)
			mats[j] = m
		}
		return m
	}
	hit := map[string]bool{}
	for _, cv := range c.verts {
		cc := c.chains[cv.chain]
		if hit[cc.kind] {
			continue
		}
		w := p.Surfaces[cv.surf].Verts[cv.v]
		at := math3d.Vec3{X: float32(w[0]), Y: float32(w[1]), Z: float32(w[2])}
		for _, col := range cc.cols {
			m := world(col.joint)
			a := m.TransformPoint(col.off)
			b := a
			if col.capsule {
				b = m.TransformPoint(col.tail)
			}
			scale := m.TransformPoint(math3d.Vec3{X: 1}).Sub(m.TransformPoint(math3d.Vec3{})).Len()
			if float64(at.Sub(closestOnSeg(a, b, at)).Len()) < float64(col.radius*scale)-chainHitTol {
				hit[cc.kind] = true
				break
			}
		}
	}
	for kind := range hit {
		c.frames[kind] = append(c.frames[kind], n)
	}
	cur := make([][3]float64, len(c.body))
	var mid, prev [3]float64
	for i, b := range c.body {
		cur[i] = p.Surfaces[b[0]].Verts[b[1]]
		for d := range 3 {
			mid[d] += cur[i][d] / float64(len(cur))
		}
	}
	speed := 0.0
	if len(c.last) == len(cur) && len(cur) > 0 {
		for i := range c.last {
			for d := range 3 {
				prev[d] += c.last[i][d] / float64(len(cur))
			}
		}
		for i := range cur {
			var s float64
			for d := range 3 {
				dd := (cur[i][d] - mid[d]) - (c.last[i][d] - prev[d])
				s += dd * dd
			}
			speed += math.Sqrt(s) / float64(len(cur))
		}
	}
	c.last = cur
	return speed
}

// closestOnSeg returns the point of the segment from a to b nearest p.
func closestOnSeg(a, b, p math3d.Vec3) math3d.Vec3 {
	ab := b.Sub(a)
	l := ab.LenSq()
	if l < 1e-12 {
		return a
	}
	t := min(1, max(0, p.Sub(a).Dot(ab)/l))
	return a.Add(ab.Scale(t))
}

// chainFindings reports each skin's chain hits over the clip.
func chainFindings(checks []*chainCheck) []animChainHits {
	out := []animChainHits{}
	for _, c := range checks {
		for _, kind := range []string{"hair", "skirt"} {
			if f := c.frames[kind]; len(f) > 0 {
				out = append(out, animChainHits{Object: c.pose.Object, Kind: kind, Frames: diag.Ranges(f), Count: len(f)})
			}
		}
	}
	return out
}

// timingOf measures the spacing of speeds, the body's speed in metres per frame from each of frames frames to the next, at fps frames a second: the key poses are the dips between speed peaks deeper than accentKey of the lower peak, and the clip's first and last frames.
func timingOf(speeds []float64, fps float64, frames int) *animTiming {
	if len(speeds) < 3 {
		return nil
	}
	// valleys and peaks alternate: v0 p0 v1 p1 ... vn, each a frame index into speeds.
	valleys := []int{0}
	var peaks []int
	top := 0
	for i := 1; i < len(speeds); i++ {
		if speeds[i] > speeds[top] {
			top = i
		}
		if i < len(speeds)-1 && speeds[i] <= speeds[i-1] && speeds[i] < speeds[i+1] {
			peaks = append(peaks, top)
			valleys = append(valleys, i)
			top = i
		}
	}
	peaks = append(peaks, top)
	valleys = append(valleys, len(speeds)-1)
	// Merge the spans either side of the shallowest valley not deep enough to be a key pose, until every inner valley is.
	for {
		worst, depth := -1, 0.0
		for v := 1; v < len(valleys)-1; v++ {
			lo := min(speeds[peaks[v-1]], speeds[peaks[v]])
			if lo <= 0 {
				continue
			}
			if d := speeds[valleys[v]] / lo; d > accentKey && d > depth {
				worst, depth = v, d
			}
		}
		if worst < 0 {
			break
		}
		if speeds[peaks[worst]] > speeds[peaks[worst-1]] {
			peaks[worst-1] = peaks[worst]
		}
		peaks = slices.Delete(peaks, worst, worst+1)
		valleys = slices.Delete(valleys, worst, worst+1)
	}
	t := &animTiming{}
	for i, v := range valleys {
		// speeds[i] is the step from frame i+1 to frame i+2, 1-based, the pose a dip there passes slowest.
		f := v + 2
		if i == 0 {
			f = 1
		} else if i == len(valleys)-1 {
			f = frames
		}
		t.KeyPoses = append(t.KeyPoses, f)
	}
	for i, pk := range peaks {
		t.Peaks = append(t.Peaks, r6(speeds[pk]*fps))
		if i > 0 {
			a, b := speeds[peaks[i-1]], speeds[pk]
			if lo := min(a, b); lo > 0 {
				t.PeakRatio = max(t.PeakRatio, max(a, b)/lo)
			}
		}
	}
	t.PeakRatio = r6(t.PeakRatio)
	return t
}
