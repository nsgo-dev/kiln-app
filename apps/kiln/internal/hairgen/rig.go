package hairgen

import (
	"math"
	"slices"
)

// chainJoints is how many joints a chain has: two that swing and the tail.
const chainJoints = 3

// chainBlend is the share of a chain's hanging length over which a vertex's weight passes from one joint to the next.
const chainBlend = 0.15

// clumpSpan is the stretch of a clump its chain swings, by arc length from the crown.
type clumpSpan struct{ s0, s1 float64 }

// rig hangs a spring chain down each clump from where it leaves the scalp, at most MaxChains, neighbouring clumps of a kind sharing one past that, weights the clumps and the cap to the head and the chains, and fits the colliders the chains swing clear of.
func (h *Hair) rig(sp Spec, scalp, body *cylMap, headM float64) {
	// groups[g] are the clumps one chain swings, in order round the head.
	type group struct{ clumps []int }
	var groups []group
	order := make([]int, 0, len(h.Clumps))
	for i := range h.Clumps {
		order = append(order, i)
	}
	for _, i := range order {
		groups = append(groups, group{clumps: []int{i}})
	}
	maxChains := sp.MaxChains
	if maxChains <= 0 {
		maxChains = len(groups)
	}
	width := func(g group) float64 {
		w := 0.0
		for _, i := range g.clumps {
			w += h.Clumps[i].Length
		}
		return w
	}
	for len(groups) > maxChains {
		// Merge the neighbouring pair of one kind with the least hair between them.
		best, bw := -1, math.Inf(1)
		for k := 0; k+1 < len(groups); k++ {
			a, b := groups[k], groups[k+1]
			if h.Clumps[a.clumps[0]].Kind != h.Clumps[b.clumps[0]].Kind {
				continue
			}
			if w := width(a) + width(b); w < bw {
				best, bw = k, w
			}
		}
		if best < 0 {
			// Only clumps of different kinds neighbour each other: the shortest goes without a chain.
			s := 0
			for k := range groups {
				if width(groups[k]) < width(groups[s]) {
					s = k
				}
			}
			groups = slices.Delete(groups, s, s+1)
			continue
		}
		groups[best].clumps = append(groups[best].clumps, groups[best+1].clumps...)
		groups = slices.Delete(groups, best+1, best+2)
	}
	// Each chain runs down its group's longest clump.
	spans := make([]clumpSpan, len(h.Clumps))
	for i := range h.Clumps {
		c := &h.Clumps[i]
		s0 := min(c.detach, 0.6*c.Length)
		spans[i] = clumpSpan{s0, c.Length}
	}
	for g, gr := range groups {
		lead := gr.clumps[0]
		for _, i := range gr.clumps {
			if h.Clumps[i].Length > h.Clumps[lead].Length {
				lead = i
			}
		}
		c := &h.Clumps[lead]
		sp0 := spans[lead]
		ch := Chain{Kind: c.Kind}
		for k := range chainJoints {
			f := float64(k) / float64(chainJoints-1)
			ch.Joints = append(ch.Joints, c.spineAt(lerp(sp0.s0, sp0.s1, f)))
		}
		h.Chains = append(h.Chains, ch)
		for _, i := range gr.clumps {
			h.Clumps[i].Chain = g
		}
	}
	// The first bone of chain g's joints, after the head's 0.
	first := make([]int, len(h.Chains))
	n := 1
	for g, ch := range h.Chains {
		first[g] = n
		n += len(ch.Joints)
	}
	// weight is the bones and weights of a point f of the way down its chain's hanging part, negative above it.
	weight := func(g int, f float64) ([2]int, [2]float64) {
		if g < 0 {
			return [2]int{0, 0}, [2]float64{1, 0}
		}
		j0 := first[g]
		b := chainBlend
		switch {
		case f < -b:
			return [2]int{0, 0}, [2]float64{1, 0}
		case f < b:
			w := smoothstep(-b, b, f)
			return [2]int{0, j0}, [2]float64{1 - w, w}
		case f < 0.5-b:
			return [2]int{j0, 0}, [2]float64{1, 0}
		case f < 0.5+b:
			w := smoothstep(0.5-b, 0.5+b, f)
			return [2]int{j0, j0 + 1}, [2]float64{1 - w, w}
		default:
			return [2]int{j0 + 1, 0}, [2]float64{1, 0}
		}
	}
	for i := range h.Clumps {
		c := &h.Clumps[i]
		sp0 := spans[i]
		for v := range c.Mesh.Pos {
			sArc := c.Mesh.UV[v][1] * vScale
			if c.Kind == KindAhoge {
				sArc -= 0.02 * vScale
			}
			f := (sArc - sp0.s0) / max(sp0.s1-sp0.s0, 1e-6)
			c.Mesh.Bones[v], c.Mesh.Weights[v] = weight(c.Chain, f)
		}
	}
	h.spans, h.weight = spans, weight
	if h.shell == nil {
		// Over rebuilt hair the cap follows the clump nearest each of its points.
		for v, p := range h.Cap.Pos {
			if bn, bw, ok := h.nearestClumpWeight(p); ok {
				h.Cap.Bones[v], h.Cap.Weights[v] = bn, bw
			}
		}
	} else {
		h.weighCap(spans, weight)
	}
	h.Colliders = fitColliders(sp, scalp, headM)
	h.shoulder = math.Inf(1)
	for _, c := range h.Colliders {
		if c.Bone == "Neck" {
			h.neckR = c.Radius
		}
	}
	for _, role := range []string{"LeftUpperArm", "RightUpperArm"} {
		if p, ok := sp.Joints[role]; ok {
			h.shoulder = min(h.shoulder, p[1])
		}
	}
	if math.IsInf(h.shoulder, 1) {
		h.shoulder = sp.Chin - 0.5*headM
	}
	if h.neckR == 0 {
		h.neckR = 0.2 * headM
	}
}

// nearestClumpWeight is the bones and weights of the chained clump's spine point nearest p, false when no clump hangs from a chain.
func (h *Hair) nearestClumpWeight(p V3) ([2]int, [2]float64, bool) {
	best, bk, bd := -1, 0, math.Inf(1)
	for i := range h.Clumps {
		c := &h.Clumps[i]
		if c.Kind == KindAhoge || c.Chain < 0 {
			continue
		}
		for k := range c.spine {
			if d := length(sub(c.spine[k], p)); d < bd {
				best, bk, bd = i, k, d
			}
		}
	}
	if best < 0 {
		return [2]int{}, [2]float64{}, false
	}
	c := &h.Clumps[best]
	sp0 := h.spans[best]
	bn, bw := h.weight(c.Chain, (c.arc[bk]-sp0.s0)/max(sp0.s1-sp0.s0, 1e-6))
	return bn, bw, true
}

// WeighPoints weights points of a surface the hair stands in for, such as the generated model's own textured hair, as the rebuilt hair's cap is weighted: each to the chained clump's spine point nearest it, bone 0 being the head and then the chains' joints in order. A point gets the head alone when no clump hangs from a chain.
func (h *Hair) WeighPoints(pts []V3) ([][2]int, [][2]float64) {
	bones, weights := make([][2]int, len(pts)), make([][2]float64, len(pts))
	for v, p := range pts {
		bn, bw, ok := h.nearestClumpWeight(p)
		if !ok {
			bn, bw = [2]int{0, 0}, [2]float64{1, 0}
		}
		bones[v], weights[v] = bn, bw
	}
	return bones, weights
}

// weighCap weights the cap like the clump over it at each angle, by height, so its lower edge swings with them.
func (h *Hair) weighCap(spans []clumpSpan, weight func(g int, f float64) ([2]int, [2]float64)) {
	for v, p := range h.Cap.Pos {
		th, y, _ := h.shell.polar(p)
		best, bd := -1, math.Inf(1)
		for i := range h.Clumps {
			c := &h.Clumps[i]
			if c.Kind == KindAhoge || c.Chain < 0 {
				continue
			}
			// The clump's middle at this height.
			for k := range c.spine {
				if c.spine[k][1] <= y {
					t2, _, _ := h.shell.polar(c.spine[k])
					d := math.Abs(math.Mod(t2-th+3*math.Pi, 2*math.Pi) - math.Pi)
					if d < bd {
						best, bd = i, d
					}
					break
				}
			}
		}
		if best < 0 {
			continue
		}
		c := &h.Clumps[best]
		sArc := c.Length
		for k := range c.spine {
			if c.spine[k][1] <= y {
				sArc = c.arc[k]
				break
			}
		}
		sp0 := spans[best]
		h.Cap.Bones[v], h.Cap.Weights[v] = weight(c.Chain, (sArc-sp0.s0)/max(sp0.s1-sp0.s0, 1e-6))
	}
}

// spineAt is the point arc length s down the clump's middle.
func (c *Clump) spineAt(s float64) V3 {
	for k := 1; k < len(c.arc); k++ {
		if c.arc[k] >= s {
			f := (s - c.arc[k-1]) / max(c.arc[k]-c.arc[k-1], 1e-9)
			return lerp3(c.spine[k-1], c.spine[k], f)
		}
	}
	return c.spine[len(c.spine)-1]
}

// fitColliders fits the colliders to the head template and the body: spheres down the head's axis each as large as fits inside the scalp, a capsule up the neck and one across the shoulders as thick as fit inside the body, so the hair at rest touches none.
func fitColliders(sp Spec, scalp *cylMap, headM float64) []Collider {
	var out []Collider
	var pts []V3
	for _, t := range sp.Scalp {
		pts = append(pts, t[0], t[1], t[2])
	}
	inside := func(c V3, ps []V3) float64 {
		d := math.Inf(1)
		for _, p := range ps {
			d = min(d, length(sub(p, c)))
		}
		return d
	}
	ylo, yhi := math.Inf(1), math.Inf(-1)
	for _, p := range pts {
		ylo, yhi = min(ylo, p[1]), max(yhi, p[1])
	}
	for _, f := range []float64{0.35, 0.55, 0.75} {
		c := V3{scalp.ax, lerp(ylo, yhi, f), scalp.az}
		if r := inside(c, pts); r > 0.01 {
			out = append(out, Collider{Bone: "Head", A: c, B: c, Radius: r})
		}
	}
	var bodyPts []V3
	for _, t := range sp.Body {
		bodyPts = append(bodyPts, t[0], t[1], t[2])
	}
	// segRadius is the tenth percentile of the body's distance from segment a-b among the points beside it: the body's thinnest reach round it, short of stray triangles.
	segRadius := func(a, b V3, reach float64) float64 {
		var ds []float64
		ab := sub(b, a)
		l2 := dot(ab, ab)
		for _, p := range bodyPts {
			t := 0.0
			if l2 > 0 {
				t = dot(sub(p, a), ab) / l2
			}
			if t < 0 || t > 1 {
				continue
			}
			d := length(sub(p, add(a, scale(ab, t))))
			if d < reach {
				ds = append(ds, d)
			}
		}
		if len(ds) < 16 {
			return 0
		}
		slices.Sort(ds)
		return ds[len(ds)/10]
	}
	j := sp.Joints
	if neck, ok := j["Neck"]; ok {
		if head, ok := j["Head"]; ok {
			if r := segRadius(neck, head, 0.4*headM); r > 0 {
				out = append(out, Collider{Bone: "Neck", A: neck, B: head, Radius: r})
			}
		}
	}
	// The shoulders' capsule rides the upper chest where the skeleton has one, as the template body's does, so it turns with the shoulders rather than the waist.
	chest := "Chest"
	if _, ok := j["UpperChest"]; ok {
		chest = "UpperChest"
	}
	if l, ok := j["LeftUpperArm"]; ok {
		if r, ok := j["RightUpperArm"]; ok {
			if rad := segRadius(l, r, 0.5*headM); rad > 0 {
				out = append(out, Collider{Bone: chest, A: l, B: r, Radius: rad})
			}
		}
	}
	if c, ok := j[chest]; ok {
		if n, ok := j["Neck"]; ok {
			if r := segRadius(c, n, 0.6*headM); r > 0 {
				out = append(out, Collider{Bone: chest, A: c, B: n, Radius: r})
			}
		}
	}
	return out
}
