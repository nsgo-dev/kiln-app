package garment

import (
	"math"
	"sort"
)

// The boots' ease over the leg, and their rings' points round.
const (
	// bootSlant is how much higher the cuff stands at the back than at the front.
	bootSlant = 0.013
	bootEase  = 0.005
	bootSegs  = 36
)

// legAt is side k's leg's cross-section at height y.
func (f *fitter) legAt(k int, y float64) section {
	st := f.tubes[sideTube("leg", k)].Stations
	keys := make([]float64, len(st))
	for i, s := range st {
		keys[i] = -s.C[1]
	}
	return stationsAt(st, keys, -y)
}

// bootHalf is the boot shaft's half width across X at height y: the concept's, read into Measures.BootHalf, or the leg's with ease.
func (f *fitter) bootHalf(k int, y float64) float64 {
	leg := f.legAt(k, y)
	least := leg.radius(V3{1, 0, 0}) + bootEase
	hs := f.m.BootHalf
	if len(hs) == 0 {
		return least
	}
	i := sort.Search(len(hs), func(i int) bool { return hs[i][0] >= y })
	var h float64
	switch {
	case i == 0:
		h = hs[0][1]
	case i == len(hs):
		h = hs[len(hs)-1][1]
	default:
		a, b := hs[i-1], hs[i]
		h = lerp(a[1], b[1], (y-a[0])/(b[0]-a[0]))
	}
	// The concept's outline takes in its shading's soft edge: the boot is drawn a little inside it.
	return math.Max(0.92*h, least)
}

// bootRing is side k's boot shaft's ring at height y, ease further out.
func (f *fitter) bootRing(k int, y, ease float64) []V3 {
	leg := f.legAt(k, y)
	hx := f.bootHalf(k, y)
	ratio := leg.radius(V3{0, 0, 1}) / math.Max(leg.radius(V3{1, 0, 0}), 1e-6)
	hz := math.Max(hx*ratio, leg.radius(V3{0, 0, 1})+bootEase)
	var row []V3
	for i := range bootSegs {
		a := 2 * math.Pi * float64(i) / bootSegs
		d := dirAt(a)
		sx, cz := d[0]/(hx+ease), d[2]/(hz+ease)
		r := 1 / math.Sqrt(sx*sx+cz*cz)
		// The cuff's rim rises toward the back, as boots' do; the shaft below it eases into the slant.
		lift := bootSlant * (1 - d[2]) / 2 * clamp((y-f.m.BootCuff+0.06)/0.06, 0, 1)
		row = append(row, add(V3{leg.C[0], y + lift, leg.C[2]}, scale(d, r)))
	}
	return row
}

// boots are the two boots: each a shaft with a turned-down cuff, its trim and pearls, wholly on the lower leg, and a foot wholly on the foot with its sole's trim in its texture.
func (f *fitter) boots() []Part {
	var parts []Part
	for k := range 2 {
		side := sides[k]
		ankle := f.sk.Pos(side + "Foot")
		top, cuffLo := f.m.BootTop, f.m.BootCuff
		lo := ankle[1] - 0.012
		axis := func(p V3) V3 { c := f.legAt(k, p[1]).C; return V3{c[0], p[1], c[2]} }
		outward := func(p, n V3) bool { return dot(n, sub(p, axis(p))) > 0 }
		// The shaft, from inside the cuff down into the foot.
		g := grid{closed: true}
		const rows = 16
		for r := 0; r <= rows; r++ {
			t := float64(r) / rows
			y := lerp(top-0.008, lo, t)
			g.rows = append(g.rows, f.bootRing(k, y, 0))
			g.uv = append(g.uv, ringUV(bootSegs, t))
		}
		shaft := g.mesh(outward)
		// The cuff: a band standing off the shaft, with a lip turning in at the top; the trim along its lower edge and a rolled white piping round its top.
		lowE, topE := 0.008, 0.014
		if fl := f.m.BootFlare; fl != ([2]float64{}) {
			lowE, topE = fl[0], fl[1]
		}
		cg := grid{closed: true}
		for _, pr := range []struct{ y, e, v float64 }{
			{cuffLo + 0.004, lowE - 0.005, 0}, {cuffLo, lowE, 0.05}, {lerp(cuffLo, top, 0.5), (lowE + topE) / 2, 0.5}, {top, topE, 0.95}, {top - 0.006, math.Min(topE, lowE) - 0.004, 1},
		} {
			cg.rows = append(cg.rows, f.bootRing(k, pr.y, pr.e))
			cg.uv = append(cg.uv, ringUV(bootSegs, pr.v))
		}
		cuff := cg.mesh(outward)
		tg := grid{closed: true}
		for _, pr := range []struct{ y, e, v float64 }{{cuffLo + 0.008, lerp(lowE, topE, 0.1) + 0.0035, 0}, {cuffLo + 0.004, lowE + 0.0055, 0.5}, {cuffLo - 0.001, lowE + 0.0035, 1}} {
			tg.rows = append(tg.rows, f.bootRing(k, pr.y, pr.e))
			tg.uv = append(tg.uv, ringUV(bootSegs, pr.v))
		}
		trim := tg.mesh(outward)
		pg := grid{closed: true}
		for _, pr := range []struct{ y, e, v float64 }{{top - 0.007, topE + 0.0015, 0}, {top - 0.002, topE + 0.0035, 0.5}, {top + 0.002, topE, 0.8}, {top - 0.003, math.Min(topE, lowE) - 0.002, 1}} {
			pg.rows = append(pg.rows, f.bootRing(k, pr.y, pr.e))
			pg.uv = append(pg.uv, ringUV(bootSegs, pr.v))
		}
		trim.appendMesh(pg.mesh(outward))
		// Two pearls on the cuff's outer front.
		var pearls Mesh
		d := norm(V3{0.75 * [2]float64{1, -1}[k], 0, 0.66})
		for _, y := range []float64{lerp(cuffLo, top, 0.32), lerp(cuffLo, top, 0.68)} {
			ring := f.bootRing(k, y, lerp(lowE, topE, (y-cuffLo)/math.Max(top-cuffLo, 1e-3))-0.002)
			c := axis(V3{0, y, 0})
			best := ring[0]
			for _, p := range ring {
				if dot(sub(p, c), d) > dot(sub(best, c), d) {
					best = p
				}
			}
			pearls.appendMesh(sphere(add(best, scale(d, 0.003)), 0.0065, 6, 12))
		}
		for _, m := range []*Mesh{&shaft, &cuff, &trim, &pearls} {
			m.Bind, m.Bone = BindBone, side+"LowerLeg"
		}
		foot := f.bootFoot(k)
		foot.Bind, foot.Bone = BindBone, side+"Foot"
		footMat := f.mat("BootFoot", [3]float64{1, 1, 1})
		footMat.Texture = soleBand(f.m.Boot, f.m.BootTrim)
		sfx := [2]string{"L", "R"}[k]
		if f.ref != nil {
			// Fitted to a reference, the shaft and the foot are one mesh in the foot's material, the shaft on the texture's plain white, so where the foot rises into the shaft at the ankle the two are one surface moving as the skin under it does.
			for i := range shaft.UV {
				shaft.UV[i][0] = 0.25
			}
			shaft.appendMesh(foot)
			parts = append(parts, Part{Name: "Boot" + sfx, Mesh: shaft, Material: footMat, Covers: true})
		} else {
			parts = append(parts, Part{Name: "BootShaft" + sfx, Mesh: shaft, Material: f.mat("Boots", f.m.Boot), Covers: true}, Part{Name: "BootFoot" + sfx, Mesh: foot, Material: footMat, Covers: true})
		}
		parts = append(parts,
			Part{Name: "BootCuff" + sfx, Mesh: cuff, Material: f.mat("BootCuffs", f.m.BootTrim), Covers: true},
			Part{Name: "BootTrim" + sfx, Mesh: trim, Material: f.mat("BootTrim", f.m.White)},
			Part{Name: "BootPearls" + sfx, Mesh: pearls, Material: f.mat("Pearls", f.m.Pearl)},
		)
	}
	return parts
}

// ringUV are a closed ring's UVs at v.
func ringUV(n int, v float64) [][2]float64 {
	out := make([][2]float64, n)
	for i := range out {
		out[i] = [2]float64{float64(i) / float64(n), v}
	}
	return out
}

// bootFoot is side k's boot's foot: the body's foot tube eased out and closed at the heel and the toe, rising at the ankle into the shaft. Its U runs round the foot from its frame's U, so the sole lies about U = 0.75.
func (f *fitter) bootFoot(k int) Mesh {
	st := f.tubes[sideTube("foot", k)].Stations
	ankle := f.sk.Pos(sides[k] + "Foot")
	const ease = 0.006
	ring := func(s section, scaleR, ease float64, lift float64) []V3 {
		var row []V3
		for i := range bootSegs {
			th := 2 * math.Pi * float64(i) / bootSegs
			c, sn := math.Cos(th), math.Sin(th)
			e := 2 / math.Max(s.N, 1e-3)
			x := (s.A*scaleR + ease) * math.Copysign(math.Pow(math.Abs(c), e), c)
			y := (s.B*scaleR + ease) * math.Copysign(math.Pow(math.Abs(sn), e), sn)
			// The upper half rises toward the ankle to meet the shaft.
			if sn > 0 {
				y += lift * sn
			}
			row = append(row, add(s.C, add(scale(s.U, x), scale(s.V, y))))
		}
		return row
	}
	at := func(i int) section {
		s := st[i]
		return section{s.C, s.U, s.V, s.A, s.B, s.N}
	}
	g := grid{closed: true}
	n := len(st)
	// The heel's cap.
	heel := at(0)
	dir := norm(sub(st[0].C, st[1].C))
	pole := func(s section, d V3, out float64) []V3 {
		p := add(s.C, scale(d, out))
		row := make([]V3, bootSegs)
		for i := range row {
			row[i] = p
		}
		return row
	}
	g.rows = append(g.rows, pole(heel, dir, 0.012), ring(section{add(heel.C, scale(dir, 0.008)), heel.U, heel.V, heel.A, heel.B, heel.N}, 0.6, ease, 0))
	for i := range n {
		s := at(i)
		// How much the station lies under the ankle, where the boot rises to meet the shaft.
		lift := 0.0
		if d := math.Hypot(s.C[0]-ankle[0], s.C[2]-ankle[2]); d < 0.06 {
			lift = (ankle[1] - s.C[1]) * (1 - smoothstep(0.02, 0.06, d))
		}
		// Slimmer toward the toe, for a boot's tapered vamp rather than the foot's round toes.
		t := float64(i) / float64(n-1)
		g.rows = append(g.rows, ring(s, lerp(0.9, 0.6, smoothstep(0.2, 1, t)), ease, math.Max(lift, 0)))
	}
	tip := at(n - 1)
	tdir := norm(sub(st[n-1].C, st[n-2].C))
	g.rows = append(g.rows, ring(section{add(tip.C, scale(tdir, 0.008)), tip.U, tip.V, tip.A, tip.B, tip.N}, 0.45, ease*0.8, 0), pole(tip, tdir, 0.02))
	for r := range g.rows {
		g.uv = append(g.uv, ringUV(bootSegs, float64(r)/float64(len(g.rows)-1)))
	}
	// Over a reference the foot takes its shape: the vamp's taper and the toe's point, but never in through the foot.
	if f.ref != nil {
		f.conformRings(&g, 0.004, 0.02)
	}
	centre := func(p V3) V3 {
		best, bc := math.Inf(1), st[0].C
		for i := 0; i+1 < n; i++ {
			q := st[i].C
			if d := length(sub(p, q)); d < best {
				best, bc = d, q
			}
		}
		return bc
	}
	return g.mesh(func(p, nn V3) bool { return dot(nn, sub(p, centre(p))) > 0 })
}

// bracelet is the pearl bracelet on the left wrist: pearls and smaller cyan beads round the forearm by the wrist and a small shell charm, wholly on the forearm.
func (f *fitter) bracelet() []Part {
	tube := sideTube("arm", 0)
	st := f.tubes[tube].Stations
	keys := limbKeys(st)
	at := f.alongLimb(tube, f.sk.Pos("LeftHand")) - 0.05
	sec := stationsAt(st, keys, at)
	var pearls, beads Mesh
	const n = 12
	for i := range n {
		th := 2 * math.Pi * float64(i) / n
		d := add(scale(sec.U, math.Cos(th)), scale(sec.V, math.Sin(th)))
		r := 0.0068
		if i%2 == 1 {
			r = 0.0052
		}
		p := add(sec.C, scale(d, sec.radius(d)+r+0.001))
		if i%2 == 0 {
			pearls.appendMesh(sphere(p, r, 6, 12))
		} else {
			beads.appendMesh(sphere(p, r, 6, 12))
		}
	}
	// The charm faces out of the arm's front.
	out := norm(add(sec.V, scale(sec.U, -0.3)))
	if out[2] < 0 {
		out = scale(out, -1)
	}
	charm := shell(add(sec.C, scale(out, sec.radius(out)+0.012)), out, 0.011)
	parts := []Part{
		{Name: "BraceletPearls", Mesh: pearls, Material: f.mat("Pearls", f.m.Pearl)},
		{Name: "BraceletBeads", Mesh: beads, Material: f.mat("Beads", f.m.Trim)},
		{Name: "BraceletCharm", Mesh: charm, Material: f.mat("Charm", srgb(0xf3e3d6))},
	}
	for i := range parts {
		parts[i].Mesh.Bind, parts[i].Mesh.Bone = BindBone, "LeftLowerArm"
	}
	return parts
}
