package hairgen

import (
	"errors"
	"fmt"
	"image"
	"math"
	"slices"
)

// Spec is what Build reads.
type Spec struct {
	Front, Back image.Image
	// Frame maps the front view's pixels to world X and Y, as the face parts registered it.
	Frame Frame
	// Chin is the face's chin height, which sets the hair's scale; Eyes the eyes' height, where the fringe and the side locks part, or zero to take it at a share of the head.
	Chin, Eyes float64
	// Hairline is the height above which the head template is painted the hair's colour on the forehead, which the cap covers; zero leaves the cap to the views' hair.
	Hairline float64
	// Scalp is the head template's skin, which the hair lies on; Body is the rest of the character the hair clears and hides behind.
	Scalp, Body []Tri
	// Kinds are the clump kinds to build; nil builds all.
	Kinds []Kind
	// MaxChains bounds the spring chains: neighbouring clumps share one past it.
	MaxChains int
	// Joints are the rig's joints the colliders hang on, by humanoid role (Head, Neck, Chest, LeftUpperArm, RightUpperArm), at rest in world space.
	Joints map[string]V3
	// Mesh is the generated model's hair FromMesh rebuilds.
	Mesh *MeshHair
}

// Chain is one spring chain down a clump or neighbouring clumps: its joints from root to the tail, at rest in world space.
type Chain struct {
	Kind   Kind
	Joints []V3
}

// Collider is a sphere, when A equals B, or a capsule from A to B, at rest in world space, on the joint with humanoid role Bone.
type Collider struct {
	Bone   string
	A, B   V3
	Radius float64
}

// Hair is what Build made.
type Hair struct {
	Clumps []Clump
	// Cap is the darker layer under the clumps, closing the gaps between them.
	Cap Mesh
	// Pin is the hairpin the front view wears in the hair, rigid on the head, with its gem's triangles first and its pearls' after GemTris.
	Pin     Mesh
	GemTris int
	Chains  []Chain
	// Colliders keep the chains off the head, neck and shoulders.
	Colliders []Collider
	// Texture is the hair's colour by its UV: U across a clump, its outer face left of 0.5 and its under face right, V down it from the crown.
	Texture               *image.RGBA
	Base, Under           RGB
	Gem, Pearl            RGB
	Report                Report
	shell                 *shell
	front, back           *view
	wFront, wBack         *worldMask
	frontS, frontCX       float64
	scalp                 *cylMap
	neckR, shoulder, chin float64
	// backCX is the back view's column the front's centre maps to.
	backCX float64
	// spans and weight are the rig's: each clump's swung stretch, and the bones and weights a point a share of the way down a chain takes.
	spans  []clumpSpan
	weight func(g int, f float64) ([2]int, [2]float64)
	// capBottom is the cap's lowest height at each of its columns.
	capBottom []float64
	// mesh is the generated hair FromMesh rebuilt, which Score measures the clumps against too.
	mesh *MeshHair
}

// Report is how well the hair matches the views.
type Report struct {
	// Tips is how many tips the views' hair shows along its lower edge round the head, and Hung how many clumps hang from them, one each outside the fringe, which is swept from the parting instead; Ahoge whether the hair has an ahoge; Clumps how many clumps the hair has, the fringe's strands and the ahoge's included, by kind in Kinds.
	Tips   int            `json:"tips"`
	Hung   int            `json:"hung"`
	Ahoge  bool           `json:"ahoge"`
	Clumps int            `json:"clumps"`
	Kinds  map[string]int `json:"kinds"`
	Chains int            `json:"chains"`
	Joints int            `json:"joints"`
	// FrontIoU and BackIoU are how much the hair seen from the front and back, behind the head and body, and the views' hair overlap.
	FrontIoU float64 `json:"frontIoU"`
	BackIoU  float64 `json:"backIoU"`
	// MeshFrontIoU and MeshBackIoU are, for hair FromMesh rebuilt, how much it and the generated hair overlap seen from the front and back, behind the head and body.
	MeshFrontIoU float64 `json:"meshFrontIoU,omitempty"`
	MeshBackIoU  float64 `json:"meshBackIoU,omitempty"`
	Triangles    int     `json:"triangles"`
	Pin          bool    `json:"pin"`
}

// eyeY is the eyes' height: Eyes, or a share of the way from the figure's top, at pixel row top, down the head's headPx.
func (s Spec) eyeY(top, headPx float64) float64 {
	if s.Eyes != 0 {
		return s.Eyes
	}
	_, y := s.Frame.World(0, top+0.62*headPx)
	return y
}

func (s Spec) wants(k Kind) bool { return s.Kinds == nil || slices.Contains(s.Kinds, k) }

// views reads the hair off sp's front and back views: the view geometry Build and FromMesh share.
type views struct {
	// chinPx is the chin's row in the front view, headPx the head's height there, bandF the lowest row the hair is read down to.
	chinPx, headPx, bandF float64
	// f2bv maps the front view's pixels to the back view's.
	f2bv func(x, y float64) (float64, float64)
}

// readViews reads the hair off sp's views into a new Hair.
func readViews(sp Spec) (*Hair, views, error) {
	var vs views
	if len(sp.Scalp) == 0 {
		return nil, vs, errors.New("hairgen: no scalp")
	}
	px := sp.Frame.Scale()
	if px <= 0 {
		return nil, vs, errors.New("hairgen: the front view's frame is singular")
	}
	h := &Hair{front: newView(sp.Front), back: newView(sp.Back)}
	fv, bv := h.front, h.back
	if fv.bottom <= fv.top || bv.bottom <= bv.top {
		return nil, vs, errors.New("hairgen: a view has no figure")
	}
	// The head's scale: the figure's top to the chin, in the front view's pixels.
	_, chinPx := sp.Frame.Pixel(0, sp.Chin)
	headPx := chinPx - fv.top
	if headPx <= 0 {
		return nil, vs, fmt.Errorf("hairgen: the chin, %.3f m, is above the front view's figure", sp.Chin)
	}
	// The back view is the front's figure seen from behind: its own pixels map to the front's by the figures' heights and centres, mirrored.
	s := (fv.bottom - fv.top) / (bv.bottom - bv.top)
	bandF := chinPx + 0.85*headPx
	bcx := bv.cx
	f2bv := func(x, y float64) (float64, float64) { return bcx - (x-fv.cx)/s, bv.top + (y-fv.top)/s }
	H := bv.bottom - bv.top
	collar := bv.collarColor(bv.top+0.17*H, bv.top+0.26*H)
	if err := fv.readHair(bandF, collar); err != nil {
		return nil, vs, fmt.Errorf("front view: %w", err)
	}
	_, bandB := f2bv(0, bandF)
	if err := bv.readHair(bandB, collar); err != nil {
		return nil, vs, fmt.Errorf("back view: %w", err)
	}
	// A silhouette is the same from in front and behind, mirrored: centre the back's hair on the front's, which the figures' own centres, with their arms and hems, need not.
	if mf, okF := fv.hairMid(fv.top, chinPx); okF {
		_, b0 := f2bv(0, fv.top)
		_, b1 := f2bv(0, chinPx)
		if mb, okB := bv.hairMid(b0, b1); okB {
			bcx = mb - (fv.cx-mf)/s
		}
	}
	h.backCX = bcx
	return h, views{chinPx: chinPx, headPx: headPx, bandF: bandF, f2bv: f2bv}, nil
}

// Build makes the hair.
func Build(sp Spec) (*Hair, error) {
	h, vs, err := readViews(sp)
	if err != nil {
		return nil, err
	}
	fv, bv := h.front, h.back
	headPx, bandF, f2bv := vs.headPx, vs.bandF, vs.f2bv
	// The views' hair on a world grid a millimetre a cell.
	topX, topY := sp.Frame.World(fv.cx, fv.top)
	_, botY := sp.Frame.World(fv.cx, bandF)
	const cell = 0.001
	half := 0.3
	wm := func(sample func(x, y float64) bool) *worldMask {
		m := &worldMask{x0: topX - half, y0: topY + 0.01, px: cell, w: int(2 * half / cell), h: int((topY + 0.01 - botY) / cell)}
		m.bits = make([]bool, m.w*m.h)
		for j := range m.h {
			for i := range m.w {
				x, y := m.x0+(float64(i)+0.5)*cell, m.y0-(float64(j)+0.5)*cell
				fx, fy := sp.Frame.Pixel(x, y)
				m.bits[j*m.w+i] = sample(fx, fy)
			}
		}
		return m
	}
	at := func(v *view, x, y float64) bool {
		i, j := int(math.Floor(x)), int(math.Floor(y))
		return i >= 0 && j >= 0 && i < v.w && j < v.h && v.hair[j*v.w+i]
	}
	h.wFront = wm(func(x, y float64) bool { return at(fv, x, y) })
	h.wBack = wm(func(x, y float64) bool { bx, by := f2bv(x, y); return at(bv, bx, by) })
	headM := (topY - sp.Chin)
	openR := 0.02 * headM
	of, ob := h.wFront.opened(openR), h.wBack.opened(openR)

	// The head's axis: the scalp's middle across and front to back.
	var ax float64
	zlo, zhi := math.Inf(1), math.Inf(-1)
	n := 0
	for _, t := range sp.Scalp {
		for _, p := range t {
			ax += p[0]
			n++
			zlo, zhi = min(zlo, p[2]), max(zhi, p[2])
		}
	}
	ax /= float64(n)
	az := (zlo + zhi) / 2
	scalp := newCylMap(ax, az, botY, topY+0.01, 0.002)
	for _, t := range sp.Scalp {
		scalp.draw(t, 1)
	}
	body := newCylMap(ax, az, botY, topY+0.01, 0.002)
	for _, t := range sp.Body {
		body.draw(t, 0.11*headM/0.2)
	}
	thick := 0.045 * headM
	// The clumps stand about this far proud of the shell on average.
	outset := 0.025 * headM
	sh := buildShell(shellSpec{ax: ax, az: az, front: of, back: ob, frontFull: h.wFront, backFull: h.wBack, scalp: scalp, cl: body, thick: thick, yLo: botY, yHi: topY + 0.01, backVolume: 0.95, frontVolume: 0.55, outset: outset, chin: sp.Chin})
	if sh.top < 0 {
		return nil, errors.New("hairgen: the views' hair has no rows")
	}
	h.shell, h.scalp, h.chin = sh, scalp, sp.Chin
	tips := findTips(sh, 0.018*headM)
	h.Report.Tips = len(tips)
	onScalp := func(p V3) bool {
		th, y, r := scalp.polar(p)
		v, ok := scalp.at(th, y)
		return ok && r-v < 2.2*thick
	}
	// The eyes' height parts the fringe from the side locks: what hangs in front no lower than a little under it is fringe.
	eyeY := sp.eyeY(fv.top, headPx)
	kindOf := func(t tip) Kind {
		c := math.Cos(t.at)
		switch {
		case c > 0.35 && t.y > eyeY-0.1*headM:
			return KindFringe
		case c < -0.2:
			return KindBack
		default:
			return KindSide
		}
	}
	styles := map[Kind]clumpStyle{
		KindBack:   {bulge: 0.04 * headM, inner: 0.016 * headM, lift: 0, wave: 0.012 * headM, flick: 0.025 * headM},
		KindSide:   {bulge: 0.04 * headM, inner: 0.016 * headM, lift: 0.006 * headM, wave: 0.01 * headM, flick: 0.018 * headM},
		KindFringe: {bulge: 0.02 * headM, inner: 0.01 * headM, lift: 0.012 * headM, wave: 0, flick: 0.008 * headM},
	}
	h.Cap, h.capBottom = buildCap(sh, scalp, tips, thick, styles[KindBack].inner, sp.Hairline)
	// The fringe is swept from the parting rather than hung from the crown.
	front, partX, partSide := h.buildFace(sp, headM, thick)
	for i, t := range tips {
		k := kindOf(t)
		if k == KindFringe || !sp.wants(k) {
			continue
		}
		st := styles[k]
		// Neighbours alternate a hair's breadth in and out, so where they overlap one lies cleanly over the other.
		if i%2 == 1 {
			st.lift += 0.006 * headM
		}
		h.Clumps = append(h.Clumps, buildClump(sh, t, k, st, 0.18, float64(i)*1.7, onScalp))
		h.Report.Hung++
	}
	for _, c := range front {
		if sp.wants(c.Kind) {
			h.Clumps = append(h.Clumps, c)
		}
	}
	if sp.wants(KindAhoge) {
		h.Clumps = append(h.Clumps, h.buildAhogeStrands(partX, partSide, headM)...)
		h.Report.Ahoge = true
	}
	h.paint(sp)
	h.rig(sp, scalp, body, headM)
	h.Pin, h.GemTris, h.Report.Pin = buildPin(h, sp, headM)
	h.Report.Clumps = len(h.Clumps)
	h.Report.Kinds = map[string]int{}
	for _, c := range h.Clumps {
		h.Report.Kinds[c.Kind.String()]++
		h.Report.Triangles += len(c.Mesh.Tris)
	}
	h.Report.Triangles += len(h.Cap.Tris) + len(h.Pin.Tris)
	h.Report.Chains = len(h.Chains)
	for _, c := range h.Chains {
		h.Report.Joints += len(c.Joints)
	}
	return h, nil
}

// DebugProfile is the shell's lower edge, the height the hair hangs to, at each degree round the head from the front toward +X, for tuning.

// HidesOnNeck reports whether p lies round the neck between the collar and the chin, where the concept shows bare neck or hair: what a body of its own leaves of the model there, the model's own hair and clothing pressed to the neck, goes.
func (h *Hair) HidesOnNeck(p V3) bool {
	if h.shell == nil {
		return false
	}
	th, y, r := h.shell.polar(p)
	return y > h.shoulder+0.075 && y < h.chin+0.01 && r < 0.11 && (r < h.neckR+0.02 || math.Cos(th) < 0.75)
}

// Hides reports whether p, a point of the model the hair replaces, lies where the hair now is: outside the scalp over the head, as the model's own hair and ears do, or behind the neck within the hair hanging there, above the shoulders.
func (h *Hair) Hides(p V3) bool {
	s := h.shell
	if s == nil {
		// Over hair FromMesh rebuilt: what of the model stands outside the scalp above the chin, its ears and the skin its hair hid.
		th, y, r := h.scalp.polar(p)
		if y < h.chin {
			return false
		}
		v, ok := h.scalp.at(th, y)
		return ok && v > 0 && r > v+0.002
	}
	th, y, r := s.polar(p)
	if y > s.y(s.top)+0.02 {
		return false
	}
	// Round the neck under the chin, clear of the collar, the model's hair stands a little off the neck all round and out over the shoulders at the sides, however high the hair now ends there.
	if y > h.shoulder+0.06 && y < h.chin+0.01 && r > h.neckR+0.004 {
		if r < h.neckR+0.02 || math.Cos(th) < 0.75 && r < 0.11 {
			return true
		}
	}
	if y < min(s.bottomAt(th), s.underAt(th))-0.01 {
		return false
	}
	if v, ok := h.scalp.at(th, y); ok && v > 0 {
		return r > v-0.002
	}
	// Behind the neck the model's hair hangs down to the shoulders, within the hair there now.
	return y >= h.shoulder+0.03 && math.Cos(th) < -0.3 && r > max(1.25*h.neckR, h.neckR+0.015) && r < s.rhoAt(th, y)+0.02
}
