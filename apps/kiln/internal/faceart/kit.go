package faceart

import (
	"errors"
	"fmt"
	"math"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/basebody"
)

// V3 and V2 are world points, in metres, Y up and the face toward +Z.
type (
	V3 = basebody.V3
	V2 = basebody.V2
)

// Frame maps the concept image's pixels onto the world's X and Y as seen from the front: X = A[0]*px + A[1]*py + A[2] and Y = A[3]*px + A[4]*py + A[5].
type Frame struct{ A [6]float64 }

// World is concept pixel p in world X and Y.
func (f Frame) World(p Pt) V2 {
	return V2{f.A[0]*p.X + f.A[1]*p.Y + f.A[2], f.A[3]*p.X + f.A[4]*p.Y + f.A[5]}
}

// Pixel is the concept pixel at world (x, y).
func (f Frame) Pixel(x, y float64) Pt {
	a := f.A
	det := a[0]*a[4] - a[1]*a[3]
	dx, dy := x-a[2], y-a[5]
	return Pt{(a[4]*dx - a[1]*dy) / det, (-a[3]*dx + a[0]*dy) / det}
}

// Scale is the metres one concept pixel spans.
func (f Frame) Scale() float64 { return math.Sqrt(math.Abs(f.A[0]*f.A[4] - f.A[1]*f.A[3])) }

// Layer is what a part of the kit is and so how it is drawn: the skin opaque and lit, the eyes' whites opaque, the rest blended over what is behind them.
type Layer int

const (
	LayerSkin Layer = iota
	LayerWhite
	LayerIris
	LayerLines
	LayerMouth
	LayerCavity
)

// Bone is a joint a kit vertex is bound to.
type Bone int

const (
	BoneHead Bone = iota
	BoneJaw
	BoneEyeRight
	BoneEyeLeft
)

// Part is one mesh of the kit at rest: its triangles counter-clockwise seen from the front, each vertex's normal, UV and the two bones it follows with their weights.
type Part struct {
	Name    string
	Layer   Layer
	Pos     []V3
	Nrm     []V3
	UV      []V2
	Tris    [][3]int
	Bones   [][2]Bone
	Weights [][2]float64
	// src is each vertex's place in its cell's source space, which UV maps through the atlas.
	src  []V2
	cell int
}

// Lids is how far an eye's lids have closed: the upper lid Close of the way from its rest to the line the lids meet on, the lower lid Lower times that; the line lies At of the way up the eye's box, bowed up at its middle by Arc of the eye's half height (down when negative) and tilted down toward the nose by Tilt half heights.
type Lids struct{ Close, Lower, At, Arc, Tilt float64 }

// MouthShape is the drawn mouth: its upper and lower edges Up and Down of its half width above and below its line at the middle, its width scaled by Width and its corners lifted by Lift half widths. The zero value is the mouth at rest.
type MouthShape struct{ Up, Down, Width, Lift float64 }

// State is an expression of the kit: the lids, the mouth, where each iris looks (Look[k] of the eye's half width across, toward the character's left, and up), the irises grown by Iris of their size and each brow's inner and outer end raised by Brows[k] of the eye's half height. Eyes and brows index 0 is the character's right.
type State struct {
	Lids  [2]Lids
	Mouth MouthShape
	Look  [2][2]float64
	Iris  float64
	Brows [2][2]float64
}

// Kit is a face built from the parts design: the head template fitted to a model, the eyes, lashes, brows and mouth drawn from the concept as meshes of their own, their atlas, and how each moves for a State.
type Kit struct {
	Head  *basebody.Head
	Face  *Face
	Frame Frame
	Parts []Part
	Cells []Cell
	// RestLift is the concept mouth's corners' height above its middle, in its half widths.
	RestLift float64
	skin     basebody.Mesh
	eyes     [2]eyeKit
	brows    [2]browKit
	mouth    mouthKit
}

// KitSpec is what NewKit fits the kit from: the concept face and where its pixels lie in the world, and the head's shape, measured from the model the face goes on.
type KitSpec struct {
	Face  *Face
	Frame Frame
	Shape basebody.Shape
}

// The kit's offsets in front of the skin, so its layers stack without fighting for depth.
const (
	browLift  = 0.0004
	lashLift  = 0.0006
	mouthLift = 0.0005
	lineLift  = 0.0008
	irisLift  = 0.0003
)

// headNStep is how many cells along each face's edge a finer head grid adds, up to maxHeadN.
const (
	headNStep = 6
	maxHeadN  = 60
)

// NewKit builds the kit s describes.
func NewKit(s KitSpec) (*Kit, error) {
	f, fr := s.Face, s.Frame
	if f == nil {
		return nil, errors.New("faceart: no face")
	}
	k := &Kit{Face: f, Frame: fr}
	w := func(ps []Pt) []V2 {
		out := make([]V2, len(ps))
		for i, p := range ps {
			out[i] = fr.World(p)
		}
		return out
	}
	spec := basebody.HeadSpec{Shape: s.Shape}
	for e := range 2 {
		spec.Eyes[e] = basebody.EyeSpec{Upper: w(f.Eyes[e].Upper), Lower: w(f.Eyes[e].Lower)}
	}
	seam := w(f.Mouth.Line)
	if seam[0][0] > seam[len(seam)-1][0] {
		for i, j := 0, len(seam)-1; i < j; i, j = i+1, j-1 {
			seam[i], seam[j] = seam[j], seam[i]
		}
	}
	spec.Mouth = basebody.MouthSpec{Seam: seam}
	nose := fr.World(f.Nose)
	spec.Nose = nose
	spec.NoseHeight = 0.12 * f.Eyes[0].Width() * fr.Scale()
	// The origin sits level with the eyes, at the middle of the head's depth there, which sees the whole face at a steep angle.
	eyeY := (fr.World(f.Eyes[0].Center())[1] + fr.World(f.Eyes[1].Center())[1]) / 2
	rows := s.Shape.Rows
	if len(rows) < 3 {
		return nil, errors.New("faceart: the head's shape has no rows")
	}
	r, ok := rowAt(s.Shape, eyeY)
	if !ok {
		return nil, fmt.Errorf("faceart: the eyes, at %.3f m, are outside the head's shape", eyeY)
	}
	spec.Origin = V3{s.Shape.CX, eyeY, (r.Front + r.Back) / 2}
	lat := func(y float64) float64 {
		rr, ok := rowAt(s.Shape, y)
		if !ok {
			return math.Copysign(math.Pi/2, y-eyeY)
		}
		return math.Atan2(y-eyeY, rr.Front-spec.Origin[2])
	}
	chin := rows[0].Y
	browTop := math.Inf(-1)
	for _, b := range f.Brows {
		for _, p := range b.Line {
			browTop = max(browTop, fr.World(p)[1])
		}
	}
	top := browTop + 0.15*(eyeY-chin)
	// The island reaches past the hairline, so the forehead's skin and the hair's edge are painted on it rather than on the top face's coarser texels.
	if f.Hairline.Y > 0 {
		top = max(top, fr.World(f.Hairline)[1]+0.01)
	}
	spec.FrontLow = max(lat(chin+0.04*(eyeY-chin))-0.05, -1.3)
	spec.FrontHigh = min(lat(top), 1.2)
	spec.FrontHalfAngle = 85 * math.Pi / 180
	// Large eyes set close together, as anime eyes are, may leave no room between them on the default grid for their edge loops: the head is then built on a finer one.
	h, err := basebody.NewHead(spec)
	for n := basebody.DefaultHeadN + headNStep; errors.Is(err, basebody.ErrFeaturesTooClose) && n <= maxHeadN; n += headNStep {
		spec.N = n
		h, err = basebody.NewHead(spec)
	}
	if err != nil {
		return nil, err
	}
	k.Head = h
	k.skin = h.Mesh()
	k.RestLift = restLift(seam)
	k.addSkin()
	for e := range 2 {
		if err := k.addEye(e); err != nil {
			return nil, err
		}
	}
	for b := range 2 {
		k.addBrow(b)
	}
	k.addMouth()
	k.layout()
	return k, nil
}

// rowAt is the head shape's cross-section at y, through the template's own spline.
func rowAt(s basebody.Shape, y float64) (basebody.Row, bool) { return s.At(y) }

// restLift is how far seam's ends stand above its middle, in its half widths.
func restLift(seam []V2) float64 {
	a, b := seam[0], seam[len(seam)-1]
	mid := basebody.Polyline(seam)(0.5)
	hw := (b[0] - a[0]) / 2
	if hw <= 0 {
		return 0
	}
	return ((a[1]+b[1])/2 - mid[1]) / hw
}

// skinAt is the head's skin at world (x, y) seen from the front, and its normal; outside the face's front it falls back to the plane at the face's centre.
func (k *Kit) skinAt(x, y float64) (V3, V3) {
	p, n, ok := k.Head.SkinAt(x, y)
	if !ok {
		return V3{x, y, k.Head.Spec.Origin[2]}, V3{0, 0, 1}
	}
	return p, n
}

func (k *Kit) addSkin() {
	m := k.skin
	p := Part{Name: "skin", Layer: LayerSkin, Pos: m.Pos, Nrm: m.Nrm, UV: m.UV, cell: -1}
	for _, q := range m.Quads {
		p.Tris = append(p.Tris, [3]int{q[0], q[1], q[2]}, [3]int{q[0], q[2], q[3]})
	}
	for v := range m.Pos {
		jw := k.Head.Jaw[m.From[v]]
		p.Bones = append(p.Bones, [2]Bone{BoneHead, BoneJaw})
		p.Weights = append(p.Weights, [2]float64{1 - jw, jw})
	}
	k.Parts = append(k.Parts, p)
}

// grid adds to p a cols x rows grid of vertices at(i, j) gives, with src(i, j) their place in the cell's source space, and its quads; it returns the first vertex's index.
func (p *Part) grid(cols, rows int, at func(i, j int) (pos, nrm V3, src V2)) int {
	base := len(p.Pos)
	for j := 0; j <= rows; j++ {
		for i := 0; i <= cols; i++ {
			pos, nrm, src := at(i, j)
			p.Pos = append(p.Pos, pos)
			p.Nrm = append(p.Nrm, nrm)
			p.src = append(p.src, src)
		}
	}
	for j := range rows {
		for i := range cols {
			a := base + j*(cols+1) + i
			b, c, d := a+1, a+cols+2, a+cols+1
			p.Tris = append(p.Tris, [3]int{a, b, c}, [3]int{a, c, d})
		}
	}
	return base
}

// bind binds every vertex of p from base on to bone b alone.
func (p *Part) bind(base int, b Bone) {
	for range p.Pos[base:] {
		p.Bones = append(p.Bones, [2]Bone{b, b})
		p.Weights = append(p.Weights, [2]float64{1, 0})
	}
}

// faceFront turns each triangle of p to face +Z, the way the face's art is seen.
// faceFrontSrc winds p's triangles toward the viewer by their source coordinates rather than their positions, for a part that is flat at rest and opens only when posed: its source's X runs with world X and its Y against world Y.
func (p *Part) faceFrontSrc() {
	for t, tri := range p.Tris {
		a, b, c := p.src[tri[0]], p.src[tri[1]], p.src[tri[2]]
		if (b[0]-a[0])*(a[1]-c[1])-(a[1]-b[1])*(c[0]-a[0]) < 0 {
			p.Tris[t] = [3]int{tri[0], tri[2], tri[1]}
		}
	}
}

func (p *Part) faceFront() {
	for t, tri := range p.Tris {
		a, b, c := p.Pos[tri[0]], p.Pos[tri[1]], p.Pos[tri[2]]
		if (b[0]-a[0])*(c[1]-a[1])-(b[1]-a[1])*(c[0]-a[0]) < 0 {
			p.Tris[t] = [3]int{tri[0], tri[2], tri[1]}
		}
	}
}

func sub3(a, b V3) V3           { return V3{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func add3(a, b V3) V3           { return V3{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func scale3(a V3, s float64) V3 { return V3{a[0] * s, a[1] * s, a[2] * s} }
func len3(a V3) float64         { return math.Sqrt(a[0]*a[0] + a[1]*a[1] + a[2]*a[2]) }
func norm3(a V3) V3 {
	if l := len3(a); l > 0 {
		return scale3(a, 1/l)
	}
	return a
}
func lerp(a, b, t float64) float64 { return a + (b-a)*t }
