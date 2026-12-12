package hairgen

import (
	"cmp"
	"math"
	"slices"
)

// capCols is how many columns the cap has round the head.
const capCols = 180

// buildCap lays the darker layer under the clumps: the shell sunk under their inner faces, from the crown down to the line joining the valleys between tips, never lower than the hair hangs, so it shows only in the gaps between clumps. Over the forehead it ends at hairline less capMargin instead, when that is set, leaving the forehead to the fringe's strands. It returns the cap's lowest height at each of its columns too.
func buildCap(s *shell, scalp *cylMap, tips []tip, thick, inner, hairline float64) (Mesh, []float64) {
	var m Mesh
	valley := func(th float64) float64 {
		for _, t := range tips {
			from := t.at - math.Mod(t.at-t.from+4*math.Pi, 2*math.Pi)
			to := t.at + math.Mod(t.to-t.at+4*math.Pi, 2*math.Pi)
			d := math.Mod(th-from+4*math.Pi, 2*math.Pi)
			if d <= to-from {
				return lerp(s.bottomAt(from), s.bottomAt(to), d/max(to-from, 1e-9))
			}
		}
		return s.bottomAt(th)
	}
	yTop := s.y(s.top)
	const rows = 40
	_ = inner
	sink := capSink
	start := make([]int, capCols)
	bottoms := make([]float64, capCols)
	for i := range capCols {
		th := (float64(i) + 0.5) / capCols * 2 * math.Pi
		yb := max(s.bottomAt(th), valley(th)-0.25*thick)
		if hairline != 0 {
			hl := hairline - capMargin
			yb = lerp(yb, hl, smoothstep(0.45, 0.8, math.Cos(th)))
			if math.Cos(th) > 0 {
				yb = min(yb, hl)
			}
		}
		bottoms[i] = yb
		start[i] = len(m.Pos)
		arc := 0.0
		var prev V3
		for r := 0; r <= rows; r++ {
			f := float64(r) / rows
			y := lerp(yTop, yb, f)
			p := s.point(th, y, max(s.rhoAt(th, y)-sink, 0.001))
			if hairline != 0 {
				if v, ok := scalp.at(th, y); ok {
					p = s.point(th, y, max(s.rhoAt(th, y)-sink, v+0.002))
				}
			}
			if r > 0 {
				arc += length(sub(p, prev))
			}
			prev = p
			// The crown, where no strand lies over it yet, is the hair's lit face; under the strands, its under side.
			u := 0.75
			if arc < crownArc+crownFade {
				u = 0.25
			}
			m.vertex(p, [2]float64{u, arc / vScale})
		}
	}
	// The crown closes over one vertex.
	top := m.vertex(V3{s.ax, yTop + 0.2*thick, s.az}, [2]float64{0.75, 0})
	for i := range capCols {
		a, b := start[i], start[(i+1)%capCols]
		m.Tris = append(m.Tris, [3]int{top, b, a})
		for r := range rows {
			m.Tris = append(m.Tris, [3]int{a + r, b + r, a + r + 1}, [3]int{a + r + 1, b + r, b + r + 1})
		}
	}
	m.smoothNormals(func(v int) V3 { return V3{0, 1, 0} })
	return m, bottoms
}

// buildPin finds the front view's hairpin, its gem the brightest, most saturated mark in the hair above the eyes and its pearls the white marks under it, and builds it on the hair where the view shows it: a water drop and a row of pearls, rigid on the head.
func buildPin(h *Hair, sp Spec, headM float64) (Mesh, int, bool) {
	fv := h.front
	gem := make([]bool, fv.w*fv.h)
	_, chinPx := sp.Frame.Pixel(0, sp.Chin)
	eyeRow := fv.top + 0.55*(chinPx-fv.top)
	// The gem stands out of the hair: well more saturated than the hair's own colour, and small.
	var sats []float64
	for y := int(fv.top); y < int(eyeRow); y++ {
		for x := range fv.w {
			if i := y*fv.w + x; fv.hair[i] {
				_, s, _ := hsv(fv.px[i])
				sats = append(sats, s)
			}
		}
	}
	if len(sats) == 0 {
		return Mesh{}, 0, false
	}
	slices.Sort(sats)
	minS := max(0.45, sats[len(sats)/2]+0.2)
	for y := int(fv.top); y < int(eyeRow); y++ {
		for x := range fv.w {
			i := y*fv.w + x
			if !fv.hair[i] {
				continue
			}
			hh, s, v := hsv(fv.px[i])
			gem[i] = s > minS && v > 0.7 && hh > 185 && hh < 225
		}
	}
	lab, sizes := label(fv.w, fv.h, gem)
	best := 0
	for l := 1; l < len(sizes); l++ {
		if sizes[l] > sizes[best] {
			best = l
		}
	}
	if best == 0 || sizes[best] < 40 || float64(sizes[best]) > 0.03*float64(len(sats)) {
		return Mesh{}, 0, false
	}
	x0, y0, x1, y1 := fv.w, fv.h, -1, -1
	var gcs []RGB
	for i, l := range lab {
		if l == int32(best) {
			x, y := i%fv.w, i/fv.w
			x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
			gcs = append(gcs, fv.px[i])
		}
	}
	h.Gem = medianRGB(gcs)
	gw, gh := float64(x1-x0+1), float64(y1-y0+1)
	// The pearls: white marks just under the gem.
	white := make([]bool, fv.w*fv.h)
	for y := y1 - int(0.3*gh); y < y1+int(0.9*gh) && y < fv.h; y++ {
		for x := x0 - int(0.6*gw); x <= x1+int(0.6*gw); x++ {
			if x < 0 || x >= fv.w || y < 0 {
				continue
			}
			c := fv.px[y*fv.w+x]
			_, s, v := hsv(c)
			white[y*fv.w+x] = s < 0.12 && v > 0.82 && fv.sil[y*fv.w+x]
		}
	}
	wl, ws := label(fv.w, fv.h, white)
	type pearl struct{ x, y, r float64 }
	var pearls []pearl
	var pcs []RGB
	acc := make([][3]float64, len(ws))
	for i, l := range wl {
		if l > 0 {
			acc[l][0] += float64(i % fv.w)
			acc[l][1] += float64(i / fv.w)
			acc[l][2]++
		}
	}
	for l := 1; l < len(ws); l++ {
		if ws[l] < 12 || float64(ws[l]) > 0.8*gw*gh {
			continue
		}
		pearls = append(pearls, pearl{acc[l][0] / acc[l][2], acc[l][1] / acc[l][2], math.Sqrt(acc[l][2] / math.Pi)})
	}
	for i, l := range wl {
		if l > 0 && ws[l] >= 12 {
			pcs = append(pcs, fv.px[i])
		}
	}
	h.Pearl = RGB{0.96, 0.94, 0.92}
	if len(pcs) > 0 {
		h.Pearl = medianRGB(pcs)
	}
	// The pearls nearest the gem's foot, a small cluster drawn in toward it as the concept's sit against the drop.
	foot := [2]float64{float64(x0+x1) / 2, float64(y1)}
	dist := func(p pearl) float64 { return math.Hypot(p.x-foot[0], p.y-foot[1]) }
	slices.SortFunc(pearls, func(a, b pearl) int { return cmp.Compare(dist(a), dist(b)) })
	if len(pearls) > 3 {
		pearls = pearls[:3]
	}
	for i := range pearls {
		pearls[i].x = lerp(foot[0], pearls[i].x, 0.7)
		pearls[i].y = lerp(foot[1], pearls[i].y, 0.7)
		pearls[i].r *= 0.75
	}
	px := sp.Frame.Scale()
	// Where on the hair: the shell's front point at the gem's place, off the clumps' surface.
	// Over hair FromMesh rebuilt there is no shell: the scalp stands in for it.
	ax, az := h.scalp.ax, h.scalp.az
	rho := func(th, y float64) float64 {
		if h.shell != nil {
			return h.shell.rhoAt(th, y)
		}
		v, _ := h.scalp.at(th, y)
		return v
	}
	surf := func(x, y float64) (V3, V3) {
		best, bd := 0.0, math.Inf(1)
		for k := 0; k <= 720; k++ {
			th := -math.Pi/2 + float64(k)/720*math.Pi
			p := h.scalp.point(th, y, rho(th, y))
			if d := math.Abs(p[0] - x); d < bd {
				best, bd = th, d
			}
		}
		p := h.scalp.point(best, y, rho(best, y))
		n := norm(V3{p[0] - ax, 0, p[2] - az})
		return p, n
	}
	_ = surf
	// The pin lies on whatever the front sees there, the hair or, past its edge, the skin.
	front := func(x, y float64) (V3, V3) {
		best := math.Inf(-1)
		test := func(t Tri) {
			a, b, c := t[0], t[1], t[2]
			d := (b[0]-a[0])*(c[1]-a[1]) - (c[0]-a[0])*(b[1]-a[1])
			if math.Abs(d) < 1e-14 {
				return
			}
			u := ((x-a[0])*(c[1]-a[1]) - (c[0]-a[0])*(y-a[1])) / d
			v := ((b[0]-a[0])*(y-a[1]) - (x-a[0])*(b[1]-a[1])) / d
			if u < 0 || v < 0 || u+v > 1 {
				return
			}
			best = max(best, a[2]+u*(b[2]-a[2])+v*(c[2]-a[2]))
		}
		for i := range h.Clumps {
			cm := &h.Clumps[i].Mesh
			for _, t := range cm.Tris {
				test(Tri{cm.Pos[t[0]], cm.Pos[t[1]], cm.Pos[t[2]]})
			}
		}
		// Over rebuilt hair the cap is the hair's lit surface between the strands.
		if h.shell == nil {
			for _, t := range h.Cap.Tris {
				test(Tri{h.Cap.Pos[t[0]], h.Cap.Pos[t[1]], h.Cap.Pos[t[2]]})
			}
		}
		for _, t := range sp.Scalp {
			test(t)
		}
		if math.IsInf(best, -1) {
			p, n := surf(x, y)
			return p, n
		}
		p := V3{x, y, best}
		return p, norm(V3{p[0] - ax, 0, p[2] - az})
	}
	out := 0.004 * headM
	var m Mesh
	gx, gy := sp.Frame.World(float64(x0+x1+1)/2, float64(y0+y1+1)/2)
	c, n := front(gx, gy)
	rw, rh := 0.5*gw*px, 0.5*gh*px
	c = add(c, scale(n, out+0.5*rw))
	// The drop: round below, pointed above, half as deep as it is wide.
	const lat, lon = 14, 16
	start := len(m.Pos)
	side := norm(cross(V3{0, 1, 0}, n))
	for i := 0; i <= lat; i++ {
		t := float64(i) / lat // 0 bottom, 1 top
		yy := -rh + 2*rh*t
		// A drop's width: a circle below its middle narrowing to a point.
		var rad float64
		if t < 0.45 {
			q := 1 - t/0.45
			rad = rw * math.Sqrt(max(1-q*q, 0))
		} else {
			rad = rw * math.Pow(1-(t-0.45)/0.55, 1.4)
		}
		for j := 0; j < lon; j++ {
			ph := float64(j) / lon * 2 * math.Pi
			p := add(c, add(scale(side, rad*math.Cos(ph)), scale(n, 0.5*rad*math.Sin(ph))))
			p[1] += yy
			m.vertex(p, [2]float64{0.25, 0.25})
		}
	}
	for i := range lat {
		for j := range lon {
			a, b := start+i*lon+j, start+i*lon+(j+1)%lon
			cc, d := a+lon, b+lon
			m.Tris = append(m.Tris, [3]int{a, b, cc}, [3]int{b, d, cc})
		}
	}
	gemTris := len(m.Tris)
	for _, p := range pearls {
		wx, wy := sp.Frame.World(p.x, p.y)
		pc, pn := front(wx, wy)
		r := max(p.r*px, 0.003*headM)
		pc = add(pc, scale(pn, out+r))
		sphere(&m, pc, r)
	}
	m.smoothNormals(func(int) V3 { return n })
	return m, gemTris, true
}

// sphere adds a UV sphere at c of radius r.
func sphere(m *Mesh, c V3, r float64) {
	const lat, lon = 8, 12
	start := len(m.Pos)
	for i := 0; i <= lat; i++ {
		ph := math.Pi * float64(i) / lat
		for j := 0; j < lon; j++ {
			th := 2 * math.Pi * float64(j) / lon
			m.vertex(add(c, V3{r * math.Sin(ph) * math.Cos(th), -r * math.Cos(ph), r * math.Sin(ph) * math.Sin(th)}), [2]float64{0.75, 0.75})
		}
	}
	for i := range lat {
		for j := range lon {
			a, b := start+i*lon+j, start+i*lon+(j+1)%lon
			m.Tris = append(m.Tris, [3]int{a, a + lon, b}, [3]int{b, a + lon, b + lon})
		}
	}
}
