package cli

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/scene3d"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/anim"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/cad"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

// Thresholds of check -anim-contacts. The default ground is y = 0.
const (
	// groundTol is how far below the ground an object may dip, and how far below it an object may rest at rest and still count as above it.
	groundTol = 1e-3
	// plantTol is how near the ground, above or below, a vertex is planted on it.
	plantTol = 5e-3
	// slideTol is the horizontal drift in metres of a planted vertex that counts as sliding.
	slideTol = 0.01
	// popFactor is how many times the median of its neighbouring steps a frame-to-frame step must be to count as a pop, so smooth motion of any speed passes.
	popFactor = 4
	// popMoveFrac and popTurnDeg are the smallest pops: a move of this fraction of the object's rest size, or a turn of this many degrees, in one frame.
	popMoveFrac = 0.25
	popTurnDeg  = 30
)

// animContactsInfo is what check -anim-contacts found over every frame of the clip, one entry per finding.
type animContactsInfo struct {
	Ground        string          `json:"ground,omitempty"`
	Frames        int             `json:"frames"`
	Intersections []animIntersect `json:"intersections"`
	BelowGround   []animDepth     `json:"belowGround"`
	Slides        []animSlide     `json:"slides"`
	Pops          []animPop       `json:"pops"`
	// SkinCollapses and SkinIntersections are the skin-collapse and skin-self-intersect findings.
	SkinCollapses     []animSkinCollapse  `json:"skinCollapses"`
	SkinIntersections []animSkinIntersect `json:"skinIntersections"`
	// ChainHits are the frames in which a skin's hair or skirt chains pass into the colliders of their spring setup, and Timing the spacing of the skinned bodies' motion, absent without a skin.
	ChainHits              []animChainHits      `json:"chainHits"`
	Timing                 *animTiming          `json:"timing,omitempty"`
	ClothPairIntersections []animClothIntersect `json:"clothPairIntersections,omitempty"`
	ClothIntersections     []animClothIntersect `json:"clothIntersections,omitempty"`
}

type clothCrossing struct {
	Triangles [2]int    `json:"triangles"`
	Point     scene.Vec `json:"point"`
}

// animClothIntersect counts strict crossings within a cloth grid or between two grids when Other is set. Point is a world-space witness at the first peak time. Frames include the time up to the next output sample.
type animClothIntersect struct {
	Object        string          `json:"object"`
	Other         string          `json:"other,omitempty"`
	Frames        [][2]int        `json:"frames"`
	MaxPairs      int             `json:"maxPairs"`
	MaxFrame      int             `json:"maxFrame"`
	MaxTime       float64         `json:"maxTimeSeconds"`
	Point         scene.Vec       `json:"point"`
	PeakCrossings []clothCrossing `json:"peakCrossings"`
	frames        []int
}

func (h *animClothIntersect) measure(m scene.WorldMesh, frame int, at time.Duration) {
	pairs, hits := toPolyMesh(m).IndexedCrossings()
	h.record(pairs, hits, frame, at)
}

func (h *animClothIntersect) record(pairs int, hits []cad.FaceCrossing, frame int, at time.Duration) {
	if pairs == 0 {
		return
	}
	if len(h.frames) == 0 || h.frames[len(h.frames)-1] != frame {
		h.frames = append(h.frames, frame)
	}
	if pairs > h.MaxPairs {
		h.MaxPairs, h.MaxFrame, h.MaxTime, h.Point = pairs, frame, at.Seconds(), v6(hits[0].Point)
		h.PeakCrossings = h.PeakCrossings[:0]
		for _, hit := range hits {
			h.PeakCrossings = append(h.PeakCrossings, clothCrossing{Triangles: hit.Faces, Point: v6(hit.Point)})
		}
	}
}

// animIntersect is a pair of objects whose meshes overlap in some frames though they do not at rest: the frames, and the deepest vertex of either inside the other, with its frame and where it is.
type animIntersect struct {
	PartA        string    `json:"partA"`
	PartB        string    `json:"partB"`
	Frames       [][2]int  `json:"frames"`
	Depth        float64   `json:"depth"`
	DeepestFrame int       `json:"deepestFrame"`
	Point        scene.Vec `json:"point"`
}

// animDepth is an object above the ground at rest that dips under it: the frames, its lowest point and that point's frame.
type animDepth struct {
	Object       string    `json:"object"`
	Frames       [][2]int  `json:"frames"`
	Depth        float64   `json:"depth"`
	DeepestFrame int       `json:"deepestFrame"`
	Point        scene.Vec `json:"point"`
}

// animSlide is an object whose planted vertices drift along the ground: the frames they drift in and the largest drift of one of them in metres.
type animSlide struct {
	Object string   `json:"object"`
	Frames [][2]int `json:"frames"`
	Drift  float64  `json:"drift"`
}

// animPop is an object that jumps between frames: the pairs of frames it jumps between, and its largest jump in metres and in degrees, 0 when it only turns or only moves.
type animPop struct {
	Object  string   `json:"object"`
	Frames  [][2]int `json:"frames"`
	MaxMove float64  `json:"maxMove"`
	MaxTurn float64  `json:"maxTurn"`
}

// animFrameMesh is one object's world mesh at one frame, with its bounds and lowest vertex.
type animFrameMesh struct {
	id       string
	m        scene.WorldMesh
	lo, hi   cad.Vec3
	low      int // index of the lowest vertex
	moved    bool
	spatial  *cad.SpatialMesh
	restSize float64
}

func newAnimFrameMesh(m scene.WorldMesh) *animFrameMesh {
	f := &animFrameMesh{id: m.Object, m: m}
	inf := math.Inf(1)
	f.lo, f.hi = cad.Vec3{X: inf, Y: inf, Z: inf}, cad.Vec3{X: -inf, Y: -inf, Z: -inf}
	for i, v := range m.Verts {
		f.lo = cad.Vec3{X: min(f.lo.X, v[0]), Y: min(f.lo.Y, v[1]), Z: min(f.lo.Z, v[2])}
		f.hi = cad.Vec3{X: max(f.hi.X, v[0]), Y: max(f.hi.Y, v[1]), Z: max(f.hi.Z, v[2])}
		if v[1] < m.Verts[f.low][1] {
			f.low = i
		}
	}
	return f
}

func (f *animFrameMesh) mesh() *cad.SpatialMesh {
	if f.spatial == nil {
		f.spatial = cad.NewSpatialMesh(toPolyMesh(f.m))
	}
	return f.spatial
}

func (f *animFrameMesh) overlaps(g *animFrameMesh) bool {
	return f.lo.X <= g.hi.X+contactTol && g.lo.X <= f.hi.X+contactTol &&
		f.lo.Y <= g.hi.Y+contactTol && g.lo.Y <= f.hi.Y+contactTol &&
		f.lo.Z <= g.hi.Z+contactTol && g.lo.Z <= f.hi.Z+contactTol
}

// Outside the named mesh no surface supports the vertex. In particular, never fall back to a phantom plane at the edge of a bridge.
func groundGap(surface *cad.SpatialMesh, v [3]float64) float64 {
	if surface == nil {
		return v[1]
	}
	y, ok := surface.HeightAt(v[0], v[2])
	if !ok {
		return math.Inf(1)
	}
	return v[1] - y
}

func (f *animFrameMesh) groundContact(surface *cad.SpatialMesh) (int, float64) {
	if surface == nil {
		return f.low, f.lo.Y
	}
	index, gap := -1, math.Inf(1)
	for i, v := range f.m.Verts {
		if d := groundGap(surface, v); d < gap {
			index, gap = i, d
		}
	}
	return index, gap
}

// animPlant is a run of frames in which one vertex of an object stays planted on the ground: where it was planted, and where it was last.
type animPlant struct {
	vert, nverts int
	x, z         float64
	at           [3]float64
	first, last  int
	drift        float64
}

// plantStep is how far in metres a planted vertex's index may land from where the vertex was a frame before before the plant looks for it by position: WorldMeshes welds vertices by position, so a skinned mesh's vertex indices shift whenever a pose makes two of them meet or part, and a vertex then within plantStep of the last position is taken for the planted one.
const plantStep = 0.02

// dist3 is the distance between a and b.
func dist3(a, b [3]float64) float64 {
	return math.Sqrt((a[0]-b[0])*(a[0]-b[0]) + (a[1]-b[1])*(a[1]-b[1]) + (a[2]-b[2])*(a[2]-b[2]))
}

// nearestVert returns the index of the vertex of verts nearest at and its distance.
func nearestVert(verts [][3]float64, at [3]float64) (int, float64) {
	best, bd := -1, math.Inf(1)
	for i, v := range verts {
		dx, dy, dz := v[0]-at[0], v[1]-at[1], v[2]-at[2]
		if d := dx*dx + dy*dy + dz*dz; d < bd {
			best, bd = i, d
		}
	}
	return best, math.Sqrt(bd)
}

// animContactFindings poses every frame of the clip and reports, as sweep warnings located on the track that moves the object:
//   - anim-intersect: two objects whose meshes are apart at rest overlap in some frames; an object and one under it are not compared, as a joint and its bone overlap by design.
//   - anim-below-ground: an object at or above its support surface at rest dips under it.
//   - anim-slide: a vertex planted on the ground drifts along it before it lifts, as a foot that slides.
//   - anim-pop: an object moves or turns between two frames by far more than over the frames around them.
//   - skin-collapse: the skin around a joint shrinks under 40% of its rest cross-section, as linear blend skinning pinches a joint twisted far about its length.
//   - cloth-intersect: two visible cloth grids cross, including in the initial pose.
//   - cloth-self-intersect: nonadjacent triangles of a cloth3d grid cross in a simulated pose.
//   - skin-self-intersect: the triangles of a skinned object that one joint weighs most cross those of another joint that is neither the same nor its parent or child, or of another part of the object such as a garment, which they do not at rest.
//
// It leaves the scene in the pose Load found it in.
func animContactFindings(c *anim.Clip, sc *scene.Scene, ground, platform string) (*animContactsInfo, []diag.Diagnostic, error) {
	info := &animContactsInfo{Frames: c.Frames, Intersections: []animIntersect{}, BelowGround: []animDepth{}, Slides: []animSlide{}, Pops: []animPop{}, SkinCollapses: []animSkinCollapse{}, SkinIntersections: []animSkinIntersect{}, ChainHits: []animChainHits{}}
	if sc == nil || sc.Built == nil || c.Frames < 1 {
		return info, nil, nil
	}
	c.Reset()
	defer c.Reset()

	type pairKey struct{ a, b string }
	rest := map[string]*animFrameMesh{}
	var order []string
	for _, m := range scene.WorldMeshes(sc) {
		f := newAnimFrameMesh(m)
		rest[f.id] = f
		order = append(order, f.id)
	}
	var surface *cad.SpatialMesh
	var support rigidPlatform
	if platform != "" {
		ground = platform
		if rest[ground] == nil {
			return nil, nil, usagef("-anim-platform %q needs a visible scene mesh", ground)
		}
		var err error
		support, err = newPlatform(sc, rest[ground].m)
		if err != nil {
			return nil, nil, usagef("-anim-platform: %v", err)
		}
	}
	label := "y = 0"
	if ground != "" {
		g := rest[ground]
		if g == nil || g.mesh().Empty() {
			return nil, nil, usagef("-anim-ground %q must name a visible object with triangles", ground)
		}
		surface = g.mesh()
		info.Ground = ground
		label = fmt.Sprintf("mesh %q", ground)
		if platform != "" {
			label = fmt.Sprintf("moving platform %q", ground)
		}
	}
	restGap := make(map[string]float64, len(rest))
	for _, id := range order {
		if id != ground {
			_, restGap[id] = rest[id].groundContact(surface)
		}
	}
	index := map[string]int{}
	for i, id := range order {
		index[id] = i
	}
	skins := newSkinChecks(sc)
	chains := newChainChecks(sc, skins)
	var speeds []float64
	cloth := map[string]*animClothIntersect{}
	clothPairs := map[[2]string]*animClothIntersect{}
	for _, sheet := range sc.Built.ClothList {
		cloth[sheet.Object] = &animClothIntersect{Object: sheet.Object}
	}
	restHit := map[pairKey]bool{}
	for i, a := range order {
		for _, b := range order[i+1:] {
			if fa, fb := rest[a], rest[b]; fa.overlaps(fb) && cad.QueryPair(fa.mesh(), fb.mesh(), contactTol, 0).State == cad.ContactIntersecting {
				restHit[pairKey{a, b}] = true
			}
		}
	}
	node := func(id string) *scene3d.Node { return sc.Built.Objects[id] }
	related := func(a, b string) bool {
		na, nb := node(a), node(b)
		if na == nil || nb == nil {
			return false
		}
		for n := na.Parent(); n != nil; n = n.Parent() {
			if n == nb {
				return true
			}
		}
		for n := nb.Parent(); n != nil; n = n.Parent() {
			if n == na {
				return true
			}
		}
		return false
	}

	type hit struct {
		frames []int
		depth  float64
		frame  int
		point  cad.Vec3
	}
	hits := map[pairKey]*hit{}
	var hitOrder []pairKey
	below := map[string]*hit{}
	plants := map[string]*animPlant{}
	slides := map[string]*animSlide{}
	slideFrames := map[string][]int{}
	poses := map[string][]math3d.Transform{} // per scene object that draws, its world transform at every frame
	closePlant := func(id string) {
		p := plants[id]
		delete(plants, id)
		if p == nil || p.last == p.first || p.drift <= slideTol {
			return
		}
		s := slides[id]
		if s == nil {
			s = &animSlide{Object: id}
			slides[id] = s
		}
		s.Drift = max(s.Drift, p.drift)
		for n := p.first; n <= p.last; n++ {
			slideFrames[id] = append(slideFrames[id], n)
		}
	}

	for n := 1; n <= c.Frames; n++ {
		c.Pose(c.Time(n))
		for _, k := range skins {
			k.frame(n)
		}
		if len(chains) > 0 {
			speed := 0.0
			for _, ch := range chains {
				speed += ch.frame(n)
			}
			if n > 1 {
				speeds = append(speeds, speed/float64(len(chains)))
			}
		}
		frame := map[string]*animFrameMesh{}
		var ids []string
		for _, m := range scene.WorldMeshes(sc) {
			f := newAnimFrameMesh(m)
			if r := rest[f.id]; r == nil || !slices.Equal(r.m.Verts, f.m.Verts) {
				f.moved = true
			}
			frame[f.id] = f
			ids = append(ids, f.id)
		}
		var toRest math3d.Transform
		if platform != "" {
			g := frame[platform]
			if g == nil {
				return nil, nil, usagef("-anim-platform %q disappeared at frame %d", platform, n)
			}
			delta, err := support.delta(g.m)
			if err != nil {
				return nil, nil, usagef("-anim-platform at frame %d: %v", n, err)
			}
			toRest = delta.Inverse()
		} else if ground != "" {
			g := frame[ground]
			if g == nil || g.moved || !slices.Equal(g.m.Tris, rest[ground].m.Tris) {
				return nil, nil, usagef("-anim-ground %q must remain static and visible throughout the clip (frame %d)", ground, n)
			}
		}
		for _, id := range order {
			if nd := node(id); nd != nil {
				poses[id] = append(poses[id], nd.WorldTransform())
			}
		}
		// Intersections, in the rest order of the objects.
		for i, a := range order {
			fa := frame[a]
			if fa == nil {
				continue
			}
			for _, b := range order[i+1:] {
				fb := frame[b]
				k := pairKey{a, b}
				if fb == nil || (!fa.moved && !fb.moved) || restHit[k] || !fa.overlaps(fb) || related(a, b) {
					continue
				}
				q := cad.QueryPair(fa.mesh(), fb.mesh(), contactTol, 0)
				if q.State != cad.ContactIntersecting {
					continue
				}
				h := hits[k]
				if h == nil {
					h = &hit{depth: -1}
					hits[k] = h
					hitOrder = append(hitOrder, k)
				}
				h.frames = append(h.frames, n)
				if q.Penetration > h.depth {
					h.depth, h.frame, h.point = q.Penetration, n, q.PointB
				}
			}
		}
		for _, id := range ids {
			f, r := frame[id], rest[id]
			if r == nil || id == ground || restGap[id] < -groundTol {
				continue
			}
			// Keep intersection tests and reported positions in world space. Only the ground queries and planted coordinates follow the support.
			worldVerts := f.m.Verts
			if platform != "" {
				relative := *f
				relative.m.Verts = make([][3]float64, len(worldVerts))
				for i, v := range worldVerts {
					point := toRest.TransformPoint(platformPoint(v))
					relative.m.Verts[i] = [3]float64{float64(point.X), float64(point.Y), float64(point.Z)}
				}
				f = &relative
			}
			// Below the ground.
			vertex, gap := f.groundContact(surface)
			if vertex < 0 {
				closePlant(id)
				continue
			}
			low := f.m.Verts[vertex]
			if gap < -groundTol {
				h := below[id]
				if h == nil {
					h = &hit{depth: -1}
					below[id] = h
				}
				h.frames = append(h.frames, n)
				if -gap > h.depth {
					world := worldVerts[vertex]
					h.depth, h.frame, h.point = -gap, n, cad.Vec3{X: world[0], Y: world[1], Z: world[2]}
				}
			}
			// Planted vertices that drift.
			if p := plants[id]; p != nil {
				vi := -1
				if len(f.m.Verts) == p.nverts {
					vi = p.vert
				}
				if vi < 0 || dist3(f.m.Verts[vi], p.at) > plantStep {
					if near, d := nearestVert(f.m.Verts, p.at); d <= plantStep {
						vi = near
					}
				}
				if vi >= 0 && p.last == n-1 && math.Abs(groundGap(surface, f.m.Verts[vi])) <= plantTol {
					v := f.m.Verts[vi]
					p.last, p.at, p.vert, p.nverts = n, v, vi, len(f.m.Verts)
					p.drift = max(p.drift, math.Hypot(v[0]-p.x, v[2]-p.z))
					continue
				}
				closePlant(id)
			}
			if math.Abs(gap) <= plantTol {
				plants[id] = &animPlant{vert: vertex, nverts: len(f.m.Verts), x: low[0], z: low[2], at: low, first: n, last: n}
			}
		}
		if len(cloth) > 0 {
			measureClothInterval(c, sc, cloth, clothPairs, n)
		}
	}
	for _, id := range order {
		closePlant(id)
	}

	var ds []diag.Diagnostic
	// The located object of a pair is the one a track moves, the later one when both or neither are.
	moved := func(id string) bool { return len(c.AnimatedBy(id)) > 0 }
	for _, k := range hitOrder {
		h := hits[k]
		info.Intersections = append(info.Intersections, animIntersect{PartA: k.a, PartB: k.b, Frames: diag.Ranges(h.frames), Depth: r6(h.depth), DeepestFrame: h.frame, Point: v6(h.point)})
		obj, other := k.b, k.a
		if !moved(k.b) && moved(k.a) {
			obj, other = k.a, k.b
		}
		msg := fmt.Sprintf("%q and %q intersect in %d of %d frames, though they are apart at rest", k.a, k.b, len(h.frames), c.Frames)
		if h.depth > 0 {
			msg += fmt.Sprintf("; deepest %s m at frame %d, at %s", num(r6(h.depth)), h.frame, fmtVec(v6(h.point)))
		}
		ds = append(ds, c.Warning(diag.CodeAnimIntersect, obj, msg,
			fmt.Sprintf("key %q to pass clear of %q in those frames, or move one of them at rest so their paths do not cross", obj, other), h.frames))
	}
	for _, id := range order {
		h := below[id]
		if h == nil {
			continue
		}
		info.BelowGround = append(info.BelowGround, animDepth{Object: id, Frames: diag.Ranges(h.frames), Depth: r6(h.depth), DeepestFrame: h.frame, Point: v6(h.point)})
		ds = append(ds, c.Warning(diag.CodeAnimBelowGround, id,
			fmt.Sprintf("%q dips under the ground (%s) in %d of %d frames, %s m deep at frame %d, at %s", id, label, len(h.frames), c.Frames, num(r6(h.depth)), h.frame, fmtVec(v6(h.point))),
			fmt.Sprintf("raise %q by at least %s m in those frames", id, num(r6(h.depth))), h.frames))
	}
	for _, id := range order {
		s := slides[id]
		if s == nil {
			continue
		}
		s.Drift = r6(s.Drift)
		s.Frames = diag.Ranges(slideFrames[id])
		info.Slides = append(info.Slides, *s)
		ds = append(ds, c.Warning(diag.CodeAnimSlide, id,
			fmt.Sprintf("%q slides along the ground: a vertex planted on it drifts up to %s m before it lifts", id, num(s.Drift)),
			fmt.Sprintf("hold %q in place horizontally while it touches the ground, for a foot by keying its ik goal still over those frames", id), slideFrames[id]))
	}
	for _, id := range order {
		if p, frames := popsOf(poses[id], rest[id]); p != nil {
			p.Object = id
			info.Pops = append(info.Pops, *p)
			var jump []string
			if p.MaxMove > 0 {
				jump = append(jump, fmt.Sprintf("moves %s m", num(p.MaxMove)))
			}
			if p.MaxTurn > 0 {
				jump = append(jump, fmt.Sprintf("turns %.3g°", p.MaxTurn))
			}
			ds = append(ds, c.Warning(diag.CodeAnimPop, id,
				fmt.Sprintf("%q jumps between frames: it %s in one frame, over %d times as far as in the frames around it", id, strings.Join(jump, " and "), popFactor),
				fmt.Sprintf("spread the change of %q over several frames: add keys around the jump, or space its keys further apart", id), frames))
		}
	}
	info.ChainHits = chainFindings(chains)
	for _, h := range info.ChainHits {
		var frames []int
		for _, r := range h.Frames {
			for f := r[0]; f <= r[1]; f++ {
				frames = append(frames, f)
			}
		}
		ds = append(ds, c.Warning(diag.CodeAnimIntersect, h.Object,
			fmt.Sprintf("%q: its %s chains pass into their spring colliders in %d of %d frames", h.Object, h.Kind, h.Count, c.Frames),
			fmt.Sprintf("give the %s colliders room in those frames, or move the body less there", h.Kind), frames))
	}
	fps := float64(c.FPS)
	if fps <= 0 {
		fps = anim.DefaultFPS
	}
	info.Timing = timingOf(speeds, fps, c.Frames)
	for _, id := range order {
		h := cloth[id]
		if h == nil || len(h.frames) == 0 {
			continue
		}
		h.Frames = diag.Ranges(h.frames)
		info.ClothIntersections = append(info.ClothIntersections, *h)
		ds = append(ds, c.Warning(diag.CodeClothSelfIntersect, id,
			fmt.Sprintf("cloth %q crosses itself in %d of %d frame intervals, up to %d triangle pairs at %s s (frame %d) near %s (triangles %d and %d)", id, len(h.frames), c.Frames, h.MaxPairs, num(h.MaxTime), h.MaxFrame, fmtVec(h.Point), h.PeakCrossings[0].Triangles[0], h.PeakCrossings[0].Triangles[1]),
			"check cloth3d.selfContact and particleRadius, try sweptSelfContact for fast folds or meshSelfContact for triangle crossings, then increase substeps", h.frames))
	}
	for i, a := range sc.Built.ClothList {
		for _, b := range sc.Built.ClothList[i+1:] {
			h := clothPairs[[2]string{a.Object, b.Object}]
			if h == nil {
				continue
			}
			h.Frames = diag.Ranges(h.frames)
			info.ClothPairIntersections = append(info.ClothPairIntersections, *h)
			ids := h.PeakCrossings[0].Triangles
			fix := "use cloth-separate to clear any initial overlap and set the same nonempty cloth3d.contactGroup on both to enable mutual contact"
			if a.SoftWorld == b.SoftWorld {
				fix = "use cloth-separate to clear any initial overlap, check collision masks and increase substeps for fast folds"
			}
			ds = append(ds, c.Warning(diag.CodeClothIntersect, h.Object,
				fmt.Sprintf("cloth %q crosses %q in %d of %d frame intervals, up to %d triangle pairs at %s s (frame %d) near %s (triangles %d and %d)", h.Object, h.Other, len(h.frames), c.Frames, h.MaxPairs, num(h.MaxTime), h.MaxFrame, fmtVec(h.Point), ids[0], ids[1]),
				fix, h.frames))
		}
	}
	var sds []diag.Diagnostic
	info.SkinCollapses, info.SkinIntersections, sds = skinFindings(c, skins)
	ds = append(ds, sds...)
	return info, ds, nil
}

// popsOf finds the steps between consecutive poses that are popFactor times the median of the up to four steps around them, and at least the smallest pop for an object of rest's size. It returns nil when there is none, else the pop and its frames, both frames of each step.
func popsOf(poses []math3d.Transform, rest *animFrameMesh) (*animPop, []int) {
	if len(poses) < 2 || rest == nil {
		return nil, nil
	}
	size := math.Sqrt((rest.hi.X-rest.lo.X)*(rest.hi.X-rest.lo.X) + (rest.hi.Y-rest.lo.Y)*(rest.hi.Y-rest.lo.Y) + (rest.hi.Z-rest.lo.Z)*(rest.hi.Z-rest.lo.Z))
	moves := make([]float64, len(poses)-1)
	turns := make([]float64, len(poses)-1)
	for i := range moves {
		a, b := poses[i], poses[i+1]
		moves[i] = float64(b.Pos.Sub(a.Pos).Len())
		dot := math.Abs(float64(a.Rot.X*b.Rot.X + a.Rot.Y*b.Rot.Y + a.Rot.Z*b.Rot.Z + a.Rot.W*b.Rot.W))
		turns[i] = 2 * math.Acos(min(dot, 1)) * 180 / math.Pi
	}
	around := func(v []float64, i int) float64 {
		var near []float64
		for j := max(0, i-2); j <= min(len(v)-1, i+2); j++ {
			if j != i {
				near = append(near, v[j])
			}
		}
		slices.Sort(near)
		if len(near) == 0 {
			return 0
		}
		if len(near)%2 == 1 {
			return near[len(near)/2]
		}
		return (near[len(near)/2-1] + near[len(near)/2]) / 2
	}
	var p *animPop
	var frames []int
	for i := range moves {
		move := moves[i] > popMoveFrac*size && moves[i] > popFactor*around(moves, i)
		turn := turns[i] > popTurnDeg && turns[i] > popFactor*around(turns, i)
		if !move && !turn {
			continue
		}
		if p == nil {
			p = &animPop{}
		}
		if move {
			p.MaxMove = max(p.MaxMove, r6(moves[i]))
		}
		if turn {
			p.MaxTurn = max(p.MaxTurn, math.Round(turns[i]*1000)/1000)
		}
		frames = append(frames, i+1, i+2)
	}
	if p != nil {
		p.Frames = diag.Ranges(frames)
	}
	return p, frames
}

// Seek in chronological order across different cloth rates. Only cloth diagnostics consume these poses. Other tests compare the original output frames.
func measureClothInterval(c *anim.Clip, sc *scene.Scene, hits map[string]*animClothIntersect, pairs map[[2]string]*animClothIntersect, frame int) {
	at, end := c.Time(frame), c.Length()
	if frame < c.Frames {
		end = min(end, c.Time(frame+1))
	}
	// At each tick compare both current meshes, even when only one sheet stepped.
	sample := func(t time.Duration) {
		meshes := make([]*cad.PolyMesh, len(sc.Built.ClothList))
		for i, sheet := range sc.Built.ClothList {
			m := scene.ClothWorldMesh(sheet)
			if len(m.Tris) == 0 {
				continue
			}
			mesh := toPolyMesh(m)
			meshes[i] = mesh
			count, points := mesh.IndexedCrossings()
			hits[sheet.Object].record(count, points, frame, t)
			for j, prev := range meshes[:i] {
				if prev == nil {
					continue
				}
				count, points := prev.CrossingsWith(mesh)
				if count == 0 {
					continue
				}
				key := [2]string{sc.Built.ClothList[j].Object, sheet.Object}
				if pairs[key] == nil {
					pairs[key] = &animClothIntersect{Object: key[0], Other: key[1]}
				}
				pairs[key].record(count, points, frame, t)
			}
		}
	}
	sample(at)
	for at < end {
		next := end
		for _, sheet := range sc.Built.ClothList {
			// SimulateTo floors elapsed seconds times Rate. Round up to reach the first nanosecond of the next tick.
			tick := math.Ceil(float64(sheet.Steps()+1) * float64(time.Second) / sheet.Rate)
			if tick < float64(next) {
				next = max(at+1, time.Duration(tick))
			}
		}
		if next >= end {
			return
		}
		c.Pose(next)
		sample(next)
		at = next
	}
}
