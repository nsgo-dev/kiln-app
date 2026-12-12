package basebody

import (
	"errors"
	"fmt"
	"math"
)

// Station is one ring of a tube: its centre, its cross-section's axes U and V, perpendicular to the tube and to each other, the half sizes A along U and B along V, and the superellipse's exponent N, 2 for an ellipse and more for a squarer section.
type Station struct {
	C, U, V V3
	A, B, N float64
	// Bone is the joint whose bone the ring lies on and T how far along it, 0 at its head; the fit reads them to tell which rings it may measure.
	Bone string
	T    float64
}

// Point is the ring's point at angle th, measured from U toward V.
func (s Station) Point(th float64) V3 {
	c, sn := math.Cos(th), math.Sin(th)
	e := 2 / max(s.N, 1e-3)
	x := s.A * math.Copysign(math.Pow(math.Abs(c), e), c)
	y := s.B * math.Copysign(math.Pow(math.Abs(sn), e), sn)
	return add(s.C, add(scale(s.U, x), scale(s.V, y)))
}

// Tube is a ring loft: Ring vertices round each station, quads between consecutive stations, and both ends closed by quads across the end ring.
type Tube struct {
	Name     string
	Ring     int
	Stations []Station
}

// The tubes' names: the torso, the neck, and per side the arm, which runs on into the palm, the five fingers, the leg and the foot.
const (
	TubeTorso = "torso"
	TubeNeck  = "neck"
)

// TubeName is the name of side k's part, such as "armL" for the left arm.
func TubeName(part string, k int) string { return part + [2]string{"L", "R"}[k] }

// ring sizes, fixed for the template so its topology never changes.
const (
	torsoRing  = 24
	neckRing   = 16
	limbRing   = 16
	fingerRing = 8
	footRing   = 12
)

// Layout is the template's tubes on skeleton sk, sized by the template's proportions of an anime figure as tall as sk. Every skeleton gives the same tubes with the same stations, so the mesh's topology, UVs and weights hold for any fit; a fit changes only the stations' centres and sizes.
func Layout(sk *Skeleton) []Tube {
	H := sk.Height
	var tubes []Tube
	tubes = append(tubes, torsoTube(sk), neckTube(sk))
	for k := range 2 {
		tubes = append(tubes, armTube(sk, k))
		side := sides[k]
		hf := sk.Hand[k]
		wrist := sk.Pos(side + "Hand")
		tp := thumbPolyline(wrist, hf)
		tubes = append(tubes, fingerTube(TubeName("thumb", k), side+"Thumb", ThumbSegments[:], tp, hf, 0.062*hf.Length, hf.Palm))
		for fi, name := range Fingers {
			f := fingerShapes[fi]
			fp := fingerPolyline(wrist, hf, f)
			tubes = append(tubes, fingerTube(TubeName(lower(name), k), side+name, FingerSegments[:], fp, hf, f.radius*hf.Length, hf.Thumb))
		}
	}
	for k := range 2 {
		tubes = append(tubes, legTube(sk, k, H), footTube(sk, k, H))
	}
	return tubes
}

func lower(s string) string {
	if s == "" {
		return s
	}
	b := []byte(s)
	if b[0] >= 'A' && b[0] <= 'Z' {
		b[0] += 'a' - 'A'
	}
	return string(b)
}

// frame sets each station's U and V from its tangent along the tube and a hint for V, which the tube's ring keeps toward: V is the hint less its part along the tangent, U is V × tangent.
func frame(st []Station, hint func(i int) V3) {
	for i := range st {
		var t V3
		switch {
		case len(st) == 1:
			t = V3{0, 1, 0}
		case i == 0:
			t = sub(st[1].C, st[0].C)
		case i == len(st)-1:
			t = sub(st[i].C, st[i-1].C)
		default:
			t = add(norm(sub(st[i].C, st[i-1].C)), norm(sub(st[i+1].C, st[i].C)))
		}
		t = norm(t)
		h := hint(i)
		v := sub(h, scale(t, dot(h, t)))
		if length(v) < 1e-9 {
			v = V3{0, 0, 1}
		}
		v = norm(v)
		st[i].V, st[i].U = v, norm(cross(v, t))
	}
}

// along is the point t of the way along the polyline's segment from pts[i] to pts[i+1].
func along(pts []V3, i int, t float64) V3 {
	return add(pts[i], scale(sub(pts[i+1], pts[i]), t))
}

func torsoTube(sk *Skeleton) Tube {
	hips, spine, chest, upper, neck := sk.Pos("Hips"), sk.Pos("Spine"), sk.Pos("Chest"), sk.Pos("UpperChest"), sk.Pos("Neck")
	hw := length(sub(sk.Pos("LeftUpperLeg"), sk.Pos("RightUpperLeg"))) / 2
	sw := length(sub(sk.Pos("LeftUpperArm"), sk.Pos("RightUpperArm"))) / 2
	H := sk.Height
	bottom := sub(hips, V3{0, 0.05 * H, 0})
	spec := []struct {
		c    V3
		a, b float64
		bone string
		t    float64
	}{
		{bottom, 1.0 * hw, 0.78 * hw, "Hips", 0},
		{add(bottom, scale(sub(hips, bottom), 0.55)), 1.42 * hw, 0.92 * hw, "Hips", 0},
		{hips, 1.6 * hw, 0.98 * hw, "Hips", 0},
		{along([]V3{hips, spine}, 0, 0.5), 1.45 * hw, 0.88 * hw, "Hips", 0.5},
		{spine, 1.2 * hw, 0.78 * hw, "Spine", 0},
		{along([]V3{spine, chest}, 0, 0.5), 0.6 * sw, 0.48 * sw, "Spine", 0.5},
		{chest, 0.68 * sw, 0.56 * sw, "Chest", 0},
		{along([]V3{chest, upper}, 0, 0.5), 0.72 * sw, 0.55 * sw, "Chest", 0.5},
		{upper, 0.74 * sw, 0.5 * sw, "UpperChest", 0},
		{along([]V3{upper, neck}, 0, 0.55), 0.6 * sw, 0.42 * sw, "UpperChest", 0.55},
		{along([]V3{upper, neck}, 0, 0.9), 0.32 * sw, 0.3 * sw, "UpperChest", 0.9},
	}
	t := Tube{Name: TubeTorso, Ring: torsoRing}
	for _, s := range spec {
		t.Stations = append(t.Stations, Station{C: s.c, A: s.a, B: s.b, N: 2.5, Bone: s.bone, T: s.t})
	}
	frame(t.Stations, func(int) V3 { return V3{0, 0, 1} })
	return t
}

func neckTube(sk *Skeleton) Tube {
	upper, neck, head := sk.Pos("UpperChest"), sk.Pos("Neck"), sk.Pos("Head")
	r := 0.024 * sk.Height
	t := Tube{Name: TubeNeck, Ring: neckRing}
	pts := []V3{along([]V3{upper, neck}, 0, 0.55), neck, head, add(head, scale(sub(head, neck), 0.45))}
	type st struct {
		seg  int
		t, r float64
		bone string
	}
	for _, s := range []st{{0, 0, 1.25, "UpperChest"}, {0, 0.5, 1.08, "UpperChest"}, {1, 0, 1, "Neck"}, {1, 0.3, 0.97, "Neck"}, {1, 0.6, 0.96, "Neck"}, {1, 0.85, 0.97, "Neck"}, {2, 0, 0.98, "Head"}, {2, 0.5, 0.95, "Head"}, {2, 1, 0.8, "Head"}} {
		t.Stations = append(t.Stations, Station{C: along(pts, s.seg, s.t), A: r * s.r, B: 0.92 * r * s.r, N: 2, Bone: s.bone, T: s.t})
	}
	frame(t.Stations, func(int) V3 { return V3{0, 0, 1} })
	return t
}

// limbStation is a ring of a limb: on segment seg of the limb's polyline at t, with radius r as a share of the height, depth the share of r its section reaches front to back, on bone.
type limbStation struct {
	seg     int
	t, r, d float64
	bone    string
}

func armTube(sk *Skeleton, k int) Tube {
	side := sides[k]
	hf := sk.Hand[k]
	wrist := sk.Pos(side + "Hand")
	knuckles := handPoint(wrist, hf, palmLength, 0, 0)
	pts := []V3{sk.Pos(side + "Shoulder"), sk.Pos(side + "UpperArm"), sk.Pos(side + "LowerArm"), wrist, knuckles}
	H := sk.Height
	ua, la, hd := side+"UpperArm", side+"LowerArm", side+"Hand"
	spec := []limbStation{
		{0, 0.35, 0.02, 0.9, side + "Shoulder"}, {0, 0.75, 0.024, 0.95, side + "Shoulder"},
		{1, 0, 0.025, 1, ua}, {1, 0.12, 0.024, 1, ua}, {1, 0.3, 0.022, 1, ua}, {1, 0.5, 0.021, 1, ua}, {1, 0.7, 0.019, 1, ua}, {1, 0.88, 0.0165, 1, ua},
		{2, 0, 0.016, 1, la}, {2, 0.12, 0.0165, 1, la}, {2, 0.3, 0.017, 0.95, la}, {2, 0.5, 0.016, 0.9, la}, {2, 0.7, 0.0145, 0.85, la}, {2, 0.88, 0.0128, 0.8, la},
	}
	t := Tube{Name: TubeName("arm", k), Ring: limbRing}
	for _, s := range spec {
		t.Stations = append(t.Stations, Station{C: along(pts, s.seg, s.t), A: s.r * H, B: s.d * s.r * H, N: 2, Bone: s.bone, T: s.t})
	}
	// The palm, from the wrist to the knuckles: flat across the thumb's axis, with a dome past the knuckles.
	L := hf.Length
	pw, pd := palmWidth/2*L, palmDepth/2*L
	wr := 0.0122 * H
	for _, s := range []struct{ t, w, d float64 }{{0, wr, 0.82 * wr}, {0.18, 0.75 * pw, 0.85 * pd}, {0.45, 0.95 * pw, pd}, {0.75, pw, pd}, {0.97, 0.98 * pw, 0.92 * pd}} {
		t.Stations = append(t.Stations, Station{C: along(pts, 3, s.t), A: s.w, B: s.d, N: 2.6, Bone: hd, T: s.t})
	}
	end := add(knuckles, scale(hf.Along, 0.03*L))
	t.Stations = append(t.Stations, Station{C: end, A: 0.85 * pw, B: 0.6 * pd, N: 2.6, Bone: hd, T: 1.07})
	// The palm's V is its normal, so its width lies across the thumb's axis; of the normal's two senses, the one toward the arm's front, so the forearm's turn to it stays short.
	palm := hf.Palm
	if palm[2] < 0 {
		palm = scale(palm, -1)
	}
	frame(t.Stations, func(i int) V3 {
		// The arm's V faces the front, and the forearm turns toward the palm's toward the wrist, its width coming round to the palm's as a turned forearm's does.
		s := t.Stations[i]
		switch s.Bone {
		case hd:
			return palm
		case la:
			w := smoothstep(0.1, 1.05, s.T)
			return norm(add(scale(V3{0, 0, 1}, 1-w), scale(palm, w)))
		}
		return V3{0, 0, 1}
	})
	// The wrist's ring carries on from the forearm's last one, its frame now the palm's.
	for i := 1; i < len(t.Stations); i++ {
		if t.Stations[i].Bone == hd && t.Stations[i-1].Bone == la {
			t.Stations[i].A, t.Stations[i].B = 0.94*t.Stations[i-1].A, 0.94*t.Stations[i-1].B
			break
		}
	}
	return t
}

// fingerFlat is a finger's half width across the hand, along its rings' V toward the thumb, as a share of its radius through the palm.
const fingerFlat = 0.66

// fingerTube lofts a finger along pl, its base and three joints and tip, with radius r at its base tapering toward the tip; bones names its three bones by prefix and suffixes. Its first ring lies inside the palm, and a dome closes its tip.
func fingerTube(name, prefix string, segs []string, pl [4]V3, hf HandFrame, r float64, hint V3) Tube {
	t := Tube{Name: name, Ring: fingerRing}
	d0 := norm(sub(pl[1], pl[0]))
	t.Stations = append(t.Stations, Station{C: sub(pl[0], scale(d0, 0.05*hf.Length)), A: 0.9 * r, B: 0.9 * r, N: 2, Bone: prefix + segs[0], T: -0.1})
	for seg := range 3 {
		for _, f := range []float64{0.12, 0.5, 0.88} {
			c := along(pl[:], seg, f)
			share := (float64(seg) + f) / 3
			rr := r * (1 - 0.25*share)
			if f != 0.5 {
				// The knuckles stand a little proud of the finger's length.
				rr *= 1.04
			}
			// Narrower across the hand than through it, so neighbouring fingers part along their length rather than reading as one mitten.
			t.Stations = append(t.Stations, Station{C: c, A: rr, B: fingerFlat * rr, N: 2, Bone: prefix + segs[seg], T: f})
		}
	}
	dl := norm(sub(pl[3], pl[2]))
	tip := r * 0.72
	t.Stations = append(t.Stations, Station{C: add(pl[3], scale(dl, -0.15*tip)), A: 0.85 * tip, B: 0.75 * tip, N: 2, Bone: prefix + segs[2], T: 1})
	t.Stations = append(t.Stations, Station{C: add(pl[3], scale(dl, 0.25*tip)), A: 0.45 * tip, B: 0.4 * tip, N: 2, Bone: prefix + segs[2], T: 1.1})
	frame(t.Stations, func(int) V3 { return hint })
	return t
}

func legTube(sk *Skeleton, k int, H float64) Tube {
	side := sides[k]
	hip, knee, ankle := sk.Pos(side+"UpperLeg"), sk.Pos(side+"LowerLeg"), sk.Pos(side+"Foot")
	top := add(hip, V3{0, 0.045 * H, 0})
	low := add(ankle, V3{0, -0.6 * (ankle[1] - sk.Pos(side + "Toes")[1]), 0})
	pts := []V3{top, hip, knee, ankle, low}
	ul, ll, ft := side+"UpperLeg", side+"LowerLeg", side+"Foot"
	spec := []limbStation{
		{0, 0, 0.038, 0.9, ul},
		{1, 0, 0.041, 0.95, ul}, {1, 0.1, 0.040, 0.97, ul}, {1, 0.25, 0.037, 0.97, ul}, {1, 0.4, 0.034, 0.97, ul}, {1, 0.55, 0.031, 0.97, ul}, {1, 0.7, 0.028, 0.97, ul}, {1, 0.82, 0.0255, 0.98, ul}, {1, 0.92, 0.0245, 1, ul},
		{2, 0, 0.0245, 1, ll}, {2, 0.08, 0.025, 1, ll}, {2, 0.2, 0.0265, 1.02, ll}, {2, 0.35, 0.026, 1.02, ll}, {2, 0.5, 0.0235, 1, ll}, {2, 0.65, 0.0205, 0.98, ll}, {2, 0.8, 0.0175, 0.95, ll}, {2, 0.92, 0.0158, 0.95, ll},
		{3, 0, 0.0152, 1, ft}, {3, 0.5, 0.0148, 1, ft}, {3, 1, 0.011, 0.9, ft},
	}
	t := Tube{Name: TubeName("leg", k), Ring: limbRing}
	for _, s := range spec {
		t.Stations = append(t.Stations, Station{C: along(pts, s.seg, s.t), A: s.r * H, B: s.d * s.r * H, N: 2, Bone: s.bone, T: s.t})
	}
	frame(t.Stations, func(int) V3 { return V3{0, 0, 1} })
	return t
}

func footTube(sk *Skeleton, k int, H float64) Tube {
	side := sides[k]
	ankle, toes := sk.Pos(side+"Foot"), sk.Pos(side+"Toes")
	fwd := sub(toes, ankle)
	fwd[1] = 0
	fl := length(fwd)
	if fl < 1e-6 {
		fwd, fl = V3{0, 0, 1}, 0.1*H
	}
	fwd = norm(fwd)
	sole := toes[1]
	rise := ankle[1] - sole
	heel := add(V3{ankle[0], sole + 0.45*rise, ankle[2]}, scale(fwd, -0.32*fl))
	tip := add(toes, scale(fwd, 0.55*fl))
	tip[1] = sole + 0.3*rise
	ball := V3{toes[0], sole + 0.42*rise, toes[2]}
	pts := []V3{heel, ball, tip}
	w := 0.03 * H
	spec := []struct {
		seg     int
		t, w, h float64
		bone    string
	}{
		{0, 0, 0.6, 0.55, side + "Foot"}, {0, 0.08, 0.85, 0.85, side + "Foot"}, {0, 0.3, 0.95, 1, side + "Foot"}, {0, 0.6, 1, 0.9, side + "Foot"}, {0, 0.85, 1.05, 0.75, side + "Foot"},
		{1, 0, 1.08, 0.66, side + "Toes"}, {1, 0.15, 1.08, 0.62, side + "Toes"}, {1, 0.55, 0.98, 0.52, side + "Toes"}, {1, 0.88, 0.8, 0.42, side + "Toes"}, {1, 1, 0.45, 0.25, side + "Toes"},
	}
	t := Tube{Name: TubeName("foot", k), Ring: footRing}
	for _, s := range spec {
		t.Stations = append(t.Stations, Station{C: along(pts, s.seg, s.t), A: s.w * w, B: s.h * 0.75 * rise, N: 2.4, Bone: s.bone, T: s.t})
	}
	frame(t.Stations, func(int) V3 { return V3{0, 1, 0} })
	return t
}

// Body is the template body's mesh at rest: quads whose corners run counter-clockwise seen from outside, a vertex normal and UV each, and for every vertex its tube, station and place round the ring.
type Body struct {
	Tubes []Tube
	Pos   []V3
	Nrm   []V3
	UV    []V2
	Quads [][4]int
	// Tube, Station and K are each vertex's tube, station within it and index round the ring; the seam's second copy has K equal to the ring's size.
	Tube, Station, K []int
	// QuadTube is each quad's tube; Cap marks the quads that close a tube's ends.
	QuadTube []int
	Cap      []bool
	// first is each tube's first vertex.
	first []int
}

// Vertex is the vertex of tube ti at station si and ring index k, k from 0 to the ring's size, the last the seam's copy of the first.
func (b *Body) Vertex(ti, si, k int) int {
	return b.first[ti] + si*(b.Tubes[ti].Ring+1) + k
}

// uvGrid is the atlas's cells per side: each tube takes one cell, which its ring's angle spans across and its length up.
const uvGrid = 5

// Build makes the body's mesh from its tubes.
func Build(tubes []Tube) (*Body, error) {
	if len(tubes) > uvGrid*uvGrid {
		return nil, fmt.Errorf("basebody: %d tubes, more than the atlas's %d cells", len(tubes), uvGrid*uvGrid)
	}
	b := &Body{Tubes: tubes}
	for ti, t := range tubes {
		if t.Ring < 4 || t.Ring%2 != 0 {
			return nil, fmt.Errorf("basebody: tube %s has a ring of %d, not an even number from 4", t.Name, t.Ring)
		}
		if len(t.Stations) < 2 {
			return nil, fmt.Errorf("basebody: tube %s has %d stations", t.Name, len(t.Stations))
		}
		b.first = append(b.first, len(b.Pos))
		cu, cv := float64(ti%uvGrid)/uvGrid, float64(ti/uvGrid)/uvGrid
		pad := 0.004
		cell := 1.0/uvGrid - 2*pad
		for si, s := range t.Stations {
			for k := 0; k <= t.Ring; k++ {
				th := 2 * math.Pi * float64(k%t.Ring) / float64(t.Ring)
				p := s.Point(th)
				if bad(p) {
					return nil, fmt.Errorf("basebody: tube %s station %d is not finite", t.Name, si)
				}
				b.Pos = append(b.Pos, p)
				b.UV = append(b.UV, V2{cu + pad + cell*float64(k)/float64(t.Ring), cv + pad + cell*float64(si)/float64(len(t.Stations)-1)})
				b.Tube, b.Station, b.K = append(b.Tube, ti), append(b.Station, si), append(b.K, k)
			}
		}
		// Which way the ring winds round the tube, so every quad faces out.
		flip := false
		if len(t.Stations) > 1 {
			s0, s1 := t.Stations[0], t.Stations[1]
			p0, p1, p2 := s0.Point(0), s0.Point(2*math.Pi/float64(t.Ring)), s1.Point(0)
			n := cross(sub(p1, p0), sub(p2, p0))
			flip = dot(n, sub(p0, s0.C)) < 0
		}
		quad := func(q [4]int) {
			if flip {
				q = [4]int{q[0], q[3], q[2], q[1]}
			}
			b.Quads, b.QuadTube, b.Cap = append(b.Quads, q), append(b.QuadTube, ti), append(b.Cap, false)
		}
		for si := 0; si+1 < len(t.Stations); si++ {
			for k := range t.Ring {
				quad([4]int{b.Vertex(ti, si, k), b.Vertex(ti, si, k+1), b.Vertex(ti, si+1, k+1), b.Vertex(ti, si+1, k)})
			}
		}
		// The ends: a ladder of quads across each end ring, pairing point i with its mirror N-1-i.
		n := t.Ring
		last := len(t.Stations) - 1
		capQuad := func(si, inner int, q [4]int) {
			// Facing away from the next station in.
			out := sub(t.Stations[si].C, t.Stations[inner].C)
			n := cross(sub(b.Pos[q[2]], b.Pos[q[0]]), sub(b.Pos[q[3]], b.Pos[q[1]]))
			if dot(n, out) < 0 {
				q = [4]int{q[0], q[3], q[2], q[1]}
			}
			b.Quads, b.QuadTube, b.Cap = append(b.Quads, q), append(b.QuadTube, ti), append(b.Cap, true)
		}
		for i := 0; i < n/2-1; i++ {
			a, c := i, n-2-i
			capQuad(0, 1, [4]int{b.Vertex(ti, 0, a), b.Vertex(ti, 0, a+1), b.Vertex(ti, 0, c), b.Vertex(ti, 0, c+1)})
			capQuad(last, last-1, [4]int{b.Vertex(ti, last, a), b.Vertex(ti, last, a+1), b.Vertex(ti, last, c), b.Vertex(ti, last, c+1)})
		}
	}
	b.normals()
	return b, nil
}

func bad(p V3) bool {
	for _, c := range p {
		if math.IsNaN(c) || math.IsInf(c, 0) {
			return true
		}
	}
	return false
}

// normals sets each vertex normal from the side quads round it, the seam's two copies sharing theirs, so the cel shading and the outline see no seam; the caps keep to their own.
func (b *Body) normals() {
	acc := make([]V3, len(b.Pos))
	for qi, q := range b.Quads {
		if b.Cap[qi] {
			continue
		}
		n := cross(sub(b.Pos[q[2]], b.Pos[q[0]]), sub(b.Pos[q[3]], b.Pos[q[1]]))
		for _, v := range q {
			acc[b.weld(v)] = add(acc[b.weld(v)], n)
		}
	}
	b.Nrm = make([]V3, len(b.Pos))
	for v := range b.Pos {
		n := acc[b.weld(v)]
		if length(n) < 1e-12 {
			// A cap's own vertex: out along the tube.
			t := b.Tubes[b.Tube[v]]
			s := t.Stations[b.Station[v]]
			n = sub(b.Pos[v], s.C)
		}
		b.Nrm[v] = norm(n)
	}
}

// weld is the vertex v stands for: the seam's copy is its ring's first point.
func (b *Body) weld(v int) int {
	if b.K[v] == b.Tubes[b.Tube[v]].Ring {
		return v - b.K[v]
	}
	return v
}

// Weld is the vertex v shares its place with, the seam's copy mapped to its ring's first point, and v itself otherwise.
func (b *Body) Weld(v int) int { return b.weld(v) }

// TubeIndex is the index of the tube named name, -1 when there is none.
func (b *Body) TubeIndex(name string) int {
	for i, t := range b.Tubes {
		if t.Name == name {
			return i
		}
	}
	return -1
}

// Triangles splits each quad along its shorter diagonal.
func (b *Body) Triangles() [][3]int {
	out := make([][3]int, 0, 2*len(b.Quads))
	for _, q := range b.Quads {
		if length(sub(b.Pos[q[0]], b.Pos[q[2]])) <= length(sub(b.Pos[q[1]], b.Pos[q[3]])) {
			out = append(out, [3]int{q[0], q[1], q[2]}, [3]int{q[0], q[2], q[3]})
		} else {
			out = append(out, [3]int{q[0], q[1], q[3]}, [3]int{q[1], q[2], q[3]})
		}
	}
	return out
}

// errNoBody is returned for a body without vertices.
var errNoBody = errors.New("basebody: the body has no vertices")
