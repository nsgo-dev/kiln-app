package garment

import (
	"math"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/basebody"
)

// The blouse's ease over the torso: at the neckline, the chest and the hem, which flares as a cropped jacket's does.
const (
	blouseNeckEase  = 0.004
	blouseChestEase = 0.012
	blouseHemEase   = 0.022
	// blouseSegs is how many points the blouse's rings have round the torso.
	blouseSegs = 64
)

// neckline is the height of the blouse's neckline: a little above the neck joint, where the neck meets the shoulders.
func (f *fitter) neckline() float64 {
	return f.sk.Pos("Neck")[1] + 0.02*f.H/1.55
}

// neckAt is the neck's cross-section at height y.
func (f *fitter) neckAt(y float64) section {
	st := f.tubes[basebody.TubeNeck].Stations
	keys := make([]float64, len(st))
	for i, s := range st {
		keys[i] = s.C[1]
	}
	return stationsAt(st, keys, y)
}

// blouseRadius is the centre at height y the blouse lies round, and how far out from it, in horizontal direction d, it lies: over the torso, and over the neck above the torso's top.
func (f *fitter) blouseRadius(y float64, d V3) (V3, float64) {
	s := f.torsoAt(y)
	top, hem := f.neckline(), f.m.BlouseHem
	chest := f.sk.Pos("Chest")[1]
	ease := blouseChestEase
	if y > chest {
		ease = lerp(blouseChestEase, blouseNeckEase, smoothstep(chest, top, y))
	} else {
		ease = lerp(blouseHemEase, blouseChestEase, smoothstep(hem, chest, y))
	}
	if f.ref != nil && y > chest-0.05 {
		// Fitted to a reference the sleeves follow the arms' skin; the blouse keeps close under the armpits, leaving the sleeves room to swing past it.
		ease *= lerp(1, 0.3, smoothstep(0.55, 0.95, math.Abs(d[0])))
	}
	r := s.radius(d)
	c := s.C
	if st := f.tubes[basebody.TubeTorso].Stations; y > st[len(st)-1].C[1] {
		n := f.neckAt(y)
		// From the torso's top up, the neck, blended so the shoulders slope into it.
		w := smoothstep(st[len(st)-1].C[1], top, y)
		r = lerp(math.Max(r, n.radius(d)), n.radius(d), w)
		c = lerp3(c, n.C, w)
	}
	return c, r + ease
}

// blouse is the blouse's body, its puff sleeves and their cuffs.
func (f *fitter) blouse() []Part {
	top, hem := f.neckline(), f.m.BlouseHem-0.006
	const rows = 18
	g := grid{closed: true}
	for r := 0; r <= rows; r++ {
		y := lerp(hem, top, float64(r)/rows)
		var row []V3
		var uv [][2]float64
		for k := range blouseSegs {
			a := 2 * math.Pi * float64(k) / blouseSegs
			d := dirAt(a)
			c, rad := f.blouseRadius(y, d)
			p := add(V3{c[0], y, c[2]}, scale(d, rad))
			row = append(row, p)
			uv = append(uv, [2]float64{float64(k) / blouseSegs, float64(r) / rows})
		}
		g.rows = append(g.rows, row)
		g.uv = append(g.uv, uv)
	}
	axis := func(p V3) V3 { return V3{f.axis[0], p[1], f.axis[1]} }
	body := g.mesh(func(p, n V3) bool { return dot(n, sub(p, axis(p))) > 0 })
	f.shell = append(f.shell, trisOf(body)...)
	parts := []Part{{Name: "Blouse", Mesh: body, Material: f.mat("Blouse", f.m.White), Covers: true}}
	var cuffs [2]Mesh
	for k := range 2 {
		s, c := f.sleeve(k)
		f.shell = append(f.shell, trisOf(s)...)
		cuffs[k] = c
		// Each sleeve goes with its shoulder and upper arm alone, never the chest, so its inside does not fold into the torso as the arm swings.
		parts = append(parts, Part{Name: "Sleeve" + [2]string{"L", "R"}[k], Mesh: s, Material: f.mat("Sleeves", f.m.White), Covers: true})
	}
	// The cuffs go wholly with the upper arms; one mesh per side, as a part has one bone.
	for k, c := range cuffs {
		c.Bind, c.Bone = BindBone, sides[k]+"UpperArm"
		parts = append(parts, Part{Name: "Cuff" + [2]string{"L", "R"}[k], Mesh: c, Material: f.mat("Cuffs", f.m.Trim), Covers: true})
	}
	parts = append(parts, f.placket()...)
	return append(parts, f.jabot())
}

// onFront is a point standing off the blouse's front by lift, x off its middle at height y, its normal, and its torso bone.
func (f *fitter) onFront(x, y, lift float64) (V3, V3, bool) {
	p, n, ok := f.onBlouse(x, y)
	return add(p, scale(n, lift)), n, ok
}

// placket is the band down the blouse's front from under the jabot to its hem, standing a little off it, with a row of small pearl buttons, all on the torso.
func (f *fitter) placket() []Part {
	const half, lift, rows = 0.011, 0.0025, 16
	top, bot := f.m.CollarV-0.05, f.m.BlouseHem+0.004
	g := grid{}
	for r := 0; r <= rows; r++ {
		y := lerp(top, bot, float64(r)/rows)
		var row []V3
		var uv [][2]float64
		for _, x := range []float64{-half, -half * 0.5, 0, half * 0.5, half} {
			p, _, ok := f.onFront(x, y, lift)
			if !ok {
				return nil
			}
			row = append(row, p)
			uv = append(uv, [2]float64{0.5, 0.5})
		}
		g.rows = append(g.rows, row)
		g.uv = append(g.uv, uv)
	}
	m := g.mesh(func(p, n V3) bool { return n[2] > 0 })
	bone := f.torsoBone((top + bot) / 2)
	m.Bind, m.Bone = BindBone, bone
	var pearls Mesh
	for i := range 3 {
		y := lerp(top-0.012, bot+0.012, float64(i)/2)
		p, n, ok := f.onFront(0, y, lift)
		if !ok {
			continue
		}
		pearls.appendMesh(sphere(add(p, scale(n, 0.004)), 0.0055, 6, 12))
	}
	pearls.Bind, pearls.Bone = BindBone, bone
	return []Part{
		{Name: "Placket", Mesh: m, Material: f.mat("Blouse", f.m.White)},
		{Name: "PlacketPearls", Mesh: pearls, Material: f.mat("Pearls", f.m.Pearl)},
	}
}

// jabot is the frill under the collar's V: three gathered tiers of ruffle cascading down the chest, each wider than the one above, on the torso.
func (f *fitter) jabot() Part {
	var m Mesh
	const cols, rows = 40, 5
	for k := range 3 {
		y0 := f.m.CollarV - 0.006 - 0.02*float64(k)
		var g grid
		for r := 0; r <= rows; r++ {
			u := float64(r) / rows
			y := y0 - 0.03*u
			half := lerp(0.007, 0.024+0.006*float64(k), u)
			var row []V3
			var uv [][2]float64
			for c := 0; c <= cols; c++ {
				x := lerp(-half, half, float64(c)/cols)
				// Gathers: the frill ripples out from the chest more toward its edge.
				ripple := 0.5 + 0.5*math.Cos(7*math.Pi*float64(c)/cols+float64(k))
				p, _, ok := f.onFront(x, y, 0.012+0.004*float64(2-k)+u*(0.004+0.008*ripple))
				if !ok {
					continue
				}
				row = append(row, p)
				uv = append(uv, [2]float64{0.5, 0.5})
			}
			if len(row) != cols+1 {
				break
			}
			g.rows = append(g.rows, row)
			g.uv = append(g.uv, uv)
		}
		if len(g.rows) > 1 {
			m.appendMesh(g.mesh(func(p, n V3) bool { return n[2] > 0 }))
		}
	}
	m.Bind, m.Bone = BindBone, f.torsoBone(f.m.CollarV)
	return Part{Name: "Jabot", Mesh: m, Material: f.mat("Jabot", f.m.White)}
}

// sleeveSegs is how many points a sleeve's rings have round the arm, and sleeveGathers how many gathers it has at each end.
const (
	sleeveSegs    = 40
	sleeveGathers = 10
)

// sleeve is side k's puff sleeve, from inside the blouse at the shoulder to its cuff, and the cuff.
func (f *fitter) sleeve(k int) (Mesh, Mesh) {
	side := sides[k]
	tube := sideTube("arm", k)
	st := f.tubes[tube].Stations
	keys := limbKeys(st)
	shoulder := f.alongLimb(tube, f.sk.Pos(side+"UpperArm"))
	elbow := f.alongLimb(tube, f.sk.Pos(side+"LowerArm"))
	end := lerp(shoulder, elbow, f.m.Sleeve)
	cuffLo, cuffHi := end-0.35*f.m.Cuff, end+0.65*f.m.Cuff
	start := keys[0]
	const rows = 22
	// inward, when above 0, is the share of the puff the sleeve's side toward the body gives up, so the puff stands out to the side and over the shoulder, clear of the torso the arm swings against.
	ring := func(s, extra, gather, inward float64) ([]V3, [][2]float64) {
		sec := stationsAt(st, keys, s)
		in := norm(V3{f.axis[0] - sec.C[0], 0, f.axis[1] - sec.C[2]})
		var row []V3
		var uv [][2]float64
		for i := range sleeveSegs {
			th := 2 * math.Pi * float64(i) / sleeveSegs
			d := add(scale(sec.U, math.Cos(th)), scale(sec.V, math.Sin(th)))
			e := extra
			if inward > 0 && extra > 0.008 {
				e = 0.008 + (extra-0.008)*(1-inward*smoothstep(0, 0.8, dot(d, in)))
			}
			r := sec.radius(d) + e + gather*math.Cos(float64(sleeveGathers)*th)
			row = append(row, add(sec.C, scale(d, r)))
			uv = append(uv, [2]float64{float64(i) / sleeveSegs, 0})
		}
		return row, uv
	}
	cuffR := func(s float64) float64 {
		sec := stationsAt(st, keys, s)
		return math.Max(sec.A, sec.B)
	}
	cuffEase := 0.01
	g := grid{closed: true}
	for r := 0; r <= rows; r++ {
		t := float64(r) / rows
		s := lerp(start, cuffLo+0.006, t)
		// The puff: none inside the blouse, swelling past the shoulder, gathered into the cuff.
		u := clamp((s-start)/(cuffLo-start), 0, 1)
		puff := f.m.Puff - cuffR(s)
		bump := math.Pow(math.Sin(math.Pi*clamp((u-0.05)/0.95, 0, 1)), 0.5)
		extra := 0.008 + 1.15*math.Max(puff, 0)*bump
		if u > 0.85 {
			// Into the cuff, just inside it.
			extra = lerp(extra, cuffEase-0.003, smoothstep(0.85, 1, u))
		}
		gather := 0.003 * (1 - bump) * smoothstep(0.1, 0.4, u)
		inward := 0.0
		if f.ref != nil {
			inward = 0.7
		}
		row, uv := ring(s, extra, gather, inward)
		// The upper arm's share: the shoulder's inside the blouse, the arm's from just past the shoulder joint.
		w := smoothstep(shoulder-0.02, shoulder+0.05, s)
		hang := make([]float64, len(row))
		for i := range uv {
			uv[i][1] = t
			hang[i] = w
		}
		g.rows = append(g.rows, row)
		g.uv = append(g.uv, uv)
		g.hang = append(g.hang, hang)
	}
	axisAt := func(p V3) V3 {
		s := f.alongLimb(tube, p)
		return stationsAt(st, keys, s).C
	}
	if f.ref != nil {
		// Fitted to a reference, the sleeve moves as the skin under it does, so its rings hidden inside the blouse's shoulder, which would follow the chest there, go: the sleeve starts where it leaves the blouse.
		g = f.outsideBlouse(g)
	}
	sleeve := g.mesh(func(p, n V3) bool { return dot(n, sub(p, axisAt(p))) > 0 })
	sleeve.Bind, sleeve.Bone, sleeve.Parent = BindBlend, side+"UpperArm", side+"Shoulder"
	// The cuff: a band round the arm with a rolled lip at each end turning in toward the arm.
	cg := grid{closed: true}
	profile := []struct{ s, e, v float64 }{
		{cuffLo + 0.004, cuffEase - 0.004, 0}, {cuffLo, cuffEase, 0.08}, {cuffLo + 0.003, cuffEase + 0.003, 0.15},
		{cuffHi - 0.003, cuffEase + 0.003, 0.85}, {cuffHi, cuffEase, 0.92}, {cuffHi - 0.004, cuffEase - 0.005, 1},
	}
	for _, pr := range profile {
		row, uv := ring(pr.s, pr.e, 0, 0)
		for i := range uv {
			uv[i][1] = pr.v
		}
		cg.rows = append(cg.rows, row)
		cg.uv = append(cg.uv, uv)
	}
	cuff := cg.mesh(func(p, n V3) bool { return dot(n, sub(p, axisAt(p))) > 0 })
	// The cuff's pearl, on the outside of the arm.
	sec := stationsAt(st, keys, (cuffLo+cuffHi)/2)
	out := norm(V3{sec.C[0] - f.axis[0], 0, sec.C[2] - f.axis[1]})
	outR := sec.radius(out) + cuffEase + 0.004
	cuff.appendMesh(sphere(add(sec.C, scale(out, outR)), 0.0065, 6, 12))
	return sleeve, cuff
}

// sash is the satin sash round the waist, from under the blouse's hem to over the skirt's waist.
func (f *fitter) sash() []Part {
	top, bottom := f.m.BlouseHem+0.012, f.m.SashBottom-0.006
	const rows = 8
	g := grid{closed: true}
	for r := 0; r <= rows; r++ {
		t := float64(r) / rows
		y := lerp(bottom, top, t)
		var row []V3
		var uv [][2]float64
		for k := range blouseSegs {
			a := 2 * math.Pi * float64(k) / blouseSegs
			d := dirAt(a)
			s := f.torsoAt(y)
			// A satin band, a little fuller in the middle of its height.
			rad := s.radius(d) + 0.013 + 0.004*math.Sin(math.Pi*t)
			row = append(row, add(V3{s.C[0], y, s.C[2]}, scale(d, rad)))
			uv = append(uv, [2]float64{float64(k) / blouseSegs, t})
		}
		g.rows = append(g.rows, row)
		g.uv = append(g.uv, uv)
	}
	m := g.mesh(func(p, n V3) bool { return dot(n, sub(p, V3{f.axis[0], p[1], f.axis[1]})) > 0 })
	return []Part{{Name: "Sash", Mesh: m, Material: f.mat("Sash", f.m.SashColor), Covers: true}}
}

// The sailor collar's sizes: how far it lies over the blouse, how many columns round and rows across it has, and the widest angle from the front, in radians, its lapels' inner edge leaves the neckline at.
const (
	collarLift  = 0.008
	collarCols  = 180
	collarRows  = 12
	collarNeckA = 0.95
	// collarGap is the angle either side of the front the lapels stop short of, where the brooch covers their meeting.
	collarGap = 0.05
)

// sailorCollar is the sailor collar: a flap over the back, square at its hem, and two lapels over the shoulders meeting at a point on the chest, lying on the blouse and the sleeves, with two stripes along its outer edge.
func (f *fitter) sailorCollar() []Part {
	if len(f.shell) == 0 {
		f.blouse()
	}
	upper := f.sk.Pos("UpperChest")
	centre := V3{upper[0], upper[1] - 0.01, upper[2]}
	neck := f.neckline()
	vY := f.m.CollarV
	back := f.m.CollarBack
	// The flap's side edges: where the back's surface is the flap's half width out.
	sec := f.torsoAt(back)
	flapA := math.Pi - math.Atan2(f.m.CollarFlap, sec.radius(V3{0, 0, -1}))
	// Each column's hits down the blouse from the neckline, by the ray's elevation, with the distance along them from the neckline: the collar's edges are drawn in that distance, so it spreads over the shoulders as far as down the back.
	type hit struct {
		p, n V3
		s    float64
	}
	// sAt is the distance along the column's hits at which at first holds, interpolated, or the last hit's.
	sAt := func(hs []hit, at func(h hit) float64, want float64) float64 {
		for i := 1; i < len(hs); i++ {
			a, b := at(hs[i-1]), at(hs[i])
			if (a-want)*(b-want) <= 0 && a != b {
				return lerp(hs[i-1].s, hs[i].s, (want-a)/(b-a))
			}
		}
		return hs[len(hs)-1].s
	}
	shoulderR := (math.Abs(f.sk.Pos("LeftUpperArm")[0]-f.axis[0])+math.Abs(f.sk.Pos("RightUpperArm")[0]-f.axis[0]))/2 + 0.02*f.H/1.55
	const lapelA = 1.25
	var rows [][]V3
	var cols []float64
	for c := 0; c <= collarCols; c++ {
		th := collarGap + (2*math.Pi-2*collarGap)*float64(c)/collarCols
		a := th
		if a > math.Pi {
			a = 2*math.Pi - a
		}
		d0 := dirAt(th)
		var hs []hit
		for e := 80.0; e >= -70; e -= 0.5 {
			el := e * math.Pi / 180
			d := norm(add(scale(d0, math.Cos(el)), V3{0, math.Sin(el), 0}))
			p, n, ok := farthestHit(f.shell, centre, d, 0.4)
			if !ok || p[1] > neck || (len(hs) > 0 && p[1] > hs[len(hs)-1].p[1]) {
				continue
			}
			h := hit{p: p, n: n}
			if len(hs) > 0 {
				h.s = hs[len(hs)-1].s + length(sub(p, hs[len(hs)-1].p))
			}
			hs = append(hs, h)
		}
		if len(hs) < 4 {
			continue
		}
		y := func(h hit) float64 { return h.p[1] }
		rad := func(h hit) float64 { return math.Hypot(h.p[0]-centre[0], h.p[2]-centre[2]) }
		sV := sAt(hs, y, vY)
		sBack := sAt(hs, y, back)
		// Over the shoulders the collar reaches the sleeves' seams, but no lower than the lapels' point in front or the flap behind.
		sSide := sAt(hs, rad, shoulderR)
		if a < math.Pi/2 {
			sSide = math.Min(sSide, sAt(hs, y, vY-0.012))
		} else {
			sSide = math.Min(sSide, sBack)
		}
		// The rim of the blouse's neckline is ragged where the rays graze it; the collar starts just below.
		sIn := 0.006
		if a < collarNeckA {
			sIn = math.Max(sIn, sV*(1-math.Sin(a*math.Pi/2/collarNeckA)))
		}
		var sOut float64
		switch {
		case a <= lapelA:
			sOut = lerp(sV+0.004, sSide, math.Sin(a*math.Pi/2/lapelA))
		case a < flapA-0.06:
			sOut = sSide
		case a < flapA:
			sOut = lerp(sSide, sBack, smoothstep(flapA-0.06, flapA, a))
		default:
			sOut = sBack
		}
		if sOut-sIn < 0.004 {
			continue
		}
		var col []V3
		for r := 0; r <= collarRows; r++ {
			t := float64(r) / collarRows
			want := lerp(sIn, sOut, t)
			j := 1
			for j < len(hs)-1 && hs[j].s < want {
				j++
			}
			h0, h1 := hs[j-1], hs[j]
			w := 0.0
			if h1.s > h0.s {
				w = clamp((want-h0.s)/(h1.s-h0.s), 0, 1)
			}
			p := lerp3(h0.p, h1.p, w)
			n := norm(lerp3(h0.n, h1.n, w))
			// Between two hits the chord can cut under the sleeves' puffs: the collar lies on the outermost surface along the chord point's ray.
			if q, qn, ok := farthestHit(f.shell, centre, norm(sub(p, centre)), 0.4); ok {
				p, n = q, qn
			}
			// The collar's inner edge stands a little off the neck.
			lift := collarLift + 0.003*(1-t)
			col = append(col, add(p, scale(n, lift)))
		}
		rows = append(rows, col)
		cols = append(cols, th)
	}
	// rows holds columns; the grid wants rows across the columns.
	g := grid{}
	for r := 0; r <= collarRows; r++ {
		var row []V3
		for c := range rows {
			row = append(row, rows[c][r])
		}
		g.rows = append(g.rows, row)
	}
	m := g.mesh(func(p, n V3) bool {
		return dot(n, sub(p, centre)) > 0
	})
	// The stripes' coordinate: each vertex's distance from the outer edge, along the columns' last points.
	edge := g.rows[collarRows]
	for r := range g.rows {
		for c := range g.rows[r] {
			v := r*len(g.rows[r]) + c
			p := m.Pos[v]
			best := math.Inf(1)
			for i := 0; i+1 < len(edge); i++ {
				best = min(best, segDist(p, edge[i], edge[i+1]))
			}
			m.UV[v] = [2]float64{cols[c] / (2 * math.Pi), clamp(best/stripeSpan, 0.002, 0.998)}
		}
	}
	m.Bind, m.Overlies = BindBody, true
	mat := f.mat("Collar", [3]float64{1, 1, 1})
	mat.Texture = stripes(f.m.Trim, f.m.White)
	return []Part{{Name: "Collar", Mesh: m, Material: mat, Covers: true}}
}

// segDist is the distance from p to the segment a, b.
func segDist(p, a, b V3) float64 {
	ab := sub(b, a)
	l := dot(ab, ab)
	t := 0.0
	if l > 1e-12 {
		t = clamp(dot(sub(p, a), ab)/l, 0, 1)
	}
	return length(sub(p, add(a, scale(ab, t))))
}

// onBlouse is the point of the blouse's outside the ray from inside the torso at height y, x off its middle, toward the front meets, and the blouse's normal there.
func (f *fitter) onBlouse(x, y float64) (V3, V3, bool) {
	s := f.torsoAt(y)
	o := V3{s.C[0] + x, y, s.C[2]}
	return farthestHit(f.shell, o, V3{0, 0, 1}, 0.3)
}

// torsoBone is the torso's bone at height y.
func (f *fitter) torsoBone(y float64) string {
	switch {
	case y >= f.sk.Pos("UpperChest")[1]:
		return "UpperChest"
	case y >= f.sk.Pos("Chest")[1]:
		return "Chest"
	case y >= f.sk.Pos("Spine")[1]:
		return "Spine"
	}
	return "Hips"
}

// buttons are the blouse's pearl buttons, a pair at each of the measured places, each wholly on the torso's bone beside it.
func (f *fitter) buttons() []Part {
	if len(f.shell) == 0 {
		f.blouse()
	}
	var parts []Part
	for i, b := range f.m.Buttons {
		for _, s := range []float64{1, -1} {
			p, n, ok := f.onBlouse(s*b[0], b[1])
			if !ok {
				continue
			}
			const r = 0.0075
			m := sphere(add(p, scale(n, r*1.1)), r, 6, 12)
			m.Bind, m.Bone = BindBone, f.torsoBone(b[1])
			parts = append(parts, Part{Name: "Button" + string(rune('A'+i)) + map[float64]string{1: "L", -1: "R"}[s], Mesh: m, Material: f.mat("Pearls", f.m.Pearl)})
		}
	}
	return parts
}

// brooch is the scallop shell where the collar's lapels meet, with a pearl under it, wholly on the upper chest.
func (f *fitter) brooch() []Part {
	if len(f.shell) == 0 {
		f.blouse()
	}
	y := f.m.CollarV + 0.006
	p, n, ok := f.onBlouse(0, y)
	if !ok {
		return nil
	}
	R := math.Max(0.033, f.m.Brooch)
	if f.ref != nil {
		// The blouse's normal at the collar's point tips up toward the neck, which lays the fan flat; the reference's shell stands facing forward.
		n = norm(V3{n[0], 0.25 * n[1], n[2]})
	}
	base := add(p, scale(n, collarLift+0.012))
	m := shell(base, n, R)
	pearl := sphere(add(add(base, V3{0, -0.02 * R / 0.033, 0}), scale(n, 0.005)), 0.0075*math.Sqrt(R/0.033), 6, 12)
	var tails Mesh
	for _, sd := range []float64{1, -1} {
		tails.appendMesh(broochTail(base, n, R, sd))
	}
	bone := f.torsoBone(y)
	m.Bind, m.Bone = BindBone, bone
	pearl.Bind, pearl.Bone = BindBone, bone
	tails.Bind, tails.Bone = BindBone, bone
	return []Part{
		{Name: "Shell", Mesh: m, Material: f.mat("Shell", f.m.Shell)},
		{Name: "BroochPearl", Mesh: pearl, Material: f.mat("Pearls", f.m.Pearl)},
		{Name: "BroochTails", Mesh: tails, Material: f.mat("BroochTails", f.m.Trim)},
	}
}

// broochTail is one of the two ribbon tails hanging from under the shell toward side sd, +1 the character's left: a strip a fifth of the shell's size wide, reaching down and out about its size, its end cut in a notch, lying just off the chest along n.
func broochTail(base, n V3, R, sd float64) Mesh {
	n = norm(n)
	right := norm(cross(V3{0, 1, 0}, n))
	if length(right) < 0.5 {
		right = V3{1, 0, 0}
	}
	down := norm(cross(right, n))
	if down[1] > 0 {
		down = scale(down, -1)
	}
	const rows = 8
	g := grid{}
	along := norm(add(scale(down, 0.85), scale(right, 0.5*sd)))
	across := norm(cross(n, along))
	for r := 0; r <= rows; r++ {
		t := float64(r) / rows
		w := R * lerp(0.17, 0.22, t)
		// The tail leaves from behind the shell's hinge and arcs a little outward as it falls.
		c := add(add(base, scale(along, 1.15*R*t)), scale(right, sd*0.12*R*t*t))
		c = add(c, scale(n, 0.004+0.003*(1-t)))
		var row []V3
		var uv [][2]float64
		for _, e := range []float64{-1, 0, 1} {
			p := add(c, scale(across, e*w))
			if r == rows && e == 0 {
				// The notch.
				p = sub(p, scale(along, 0.18*R))
			}
			row = append(row, p)
			uv = append(uv, [2]float64{(e + 1) / 2, t})
		}
		g.rows = append(g.rows, row)
		g.uv = append(g.uv, uv)
	}
	return g.mesh(func(p, nn V3) bool { return dot(nn, n) > 0 })
}

// shell is a scallop shell of radius R, its hinge at base and its fan opening up and facing n: ribs radiating from the hinge, domed in the middle, closed behind by a flat back.
func shell(base, n V3, R float64) Mesh {
	n = norm(n)
	right := norm(cross(V3{0, 1, 0}, n))
	if length(right) < 0.5 {
		right = V3{1, 0, 0}
	}
	up := norm(cross(n, right))
	const ribs = 9
	const cols = ribs * 6
	const rows = 8
	spread := 0.62 * math.Pi
	at := func(rho, phi float64) V3 {
		// phi is from straight up; the outline scalloped by the ribs.
		rib := math.Abs(math.Cos(float64(ribs) * phi * math.Pi / spread))
		r := R * rho * (0.9 + 0.1*rib)
		h := R * (0.34*(1-rho*rho)*(0.6+0.4*math.Cos(phi)) + 0.06*rib*rho)
		return add(base, add(add(scale(up, r*math.Cos(phi)+0.25*R), scale(right, r*math.Sin(phi))), scale(n, h)))
	}
	g := grid{}
	for i := 0; i <= rows; i++ {
		rho := 0.12 + 0.88*float64(i)/rows
		var row []V3
		var uv [][2]float64
		for c := 0; c <= cols; c++ {
			phi := -spread + 2*spread*float64(c)/cols
			row = append(row, at(rho, phi))
			uv = append(uv, [2]float64{float64(c) / cols, rho})
		}
		g.rows = append(g.rows, row)
		g.uv = append(g.uv, uv)
	}
	front := g.mesh(func(p, nn V3) bool { return dot(nn, n) > 0 })
	// The back: the outline drawn flat.
	bg := grid{}
	for _, rho := range []float64{1, 0.12} {
		var row []V3
		var uv [][2]float64
		for c := 0; c <= cols; c++ {
			phi := -spread + 2*spread*float64(c)/cols
			p := at(rho, phi)
			p = sub(p, scale(n, dot(sub(p, base), n)))
			row = append(row, p)
			uv = append(uv, [2]float64{float64(c) / cols, 0})
		}
		bg.rows = append(bg.rows, row)
		bg.uv = append(bg.uv, uv)
	}
	front.appendMesh(bg.mesh(func(p, nn V3) bool { return dot(nn, n) < 0 }))
	// The hinge: a small rounded knob.
	front.appendMesh(ellipsoid(add(base, add(scale(up, 0.12*R), scale(n, 0.08*R))), right, up, n, V3{0.32 * R, 0.16 * R, 0.14 * R}, 4, 10))
	return front
}

// mat is a piece's opaque material named name in colour c, with the clothing's outline.
func (f *fitter) mat(name string, c [3]float64) Material {
	return Material{Name: name, Color: c, Alpha: 1, Outline: 1}
}

// outsideBlouse drops the grid's leading rings that lie wholly inside the blouse's body, f.shell, keeping the last of them so the sleeve still starts under the blouse.
func (f *fitter) outsideBlouse(g grid) grid {
	inside := func(p V3) bool {
		o := V3{f.axis[0], p[1], f.axis[1]}
		v := V3{p[0] - o[0], 0, p[2] - o[2]}
		r := length(v)
		if r < 1e-6 {
			return true
		}
		q, _, ok := farthestHit(f.shell, o, scale(v, 1/r), 0.5)
		return ok && length(sub(q, o)) > r
	}
	first := 0
	for r := range g.rows {
		all := true
		for _, p := range g.rows[r] {
			if !inside(p) {
				all = false
				break
			}
		}
		if !all {
			break
		}
		first = r
	}
	if first == 0 || first > len(g.rows)-3 {
		return g
	}
	g.rows, g.uv, g.hang = g.rows[first:], g.uv[first:], g.hang[first:]
	return g
}

// Pearl is one pearl of radius r at c, wholly on bone, in colour col.
func Pearl(name string, c V3, r float64, bone string, col [3]float64) Part {
	m := sphere(c, r, 6, 12)
	m.Bind, m.Bone = BindBone, bone
	return Part{Name: name, Mesh: m, Material: Material{Name: "Pearls", Color: col, Alpha: 1, Outline: 1}}
}
