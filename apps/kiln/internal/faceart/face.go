// Package faceart reads an anime face from a concept image's front view as vector shapes, the eyes, brows and mouth, and redraws them crisply into a face parts atlas, so a character's face is art drawn at the atlas's resolution rather than pixels copied from a projected texture.
package faceart

import (
	"image"
	"math"
)

// Pt is a point in the concept image's pixels, y down.
type Pt struct{ X, Y float64 }

func (p Pt) add(q Pt) Pt           { return Pt{p.X + q.X, p.Y + q.Y} }
func (p Pt) sub(q Pt) Pt           { return Pt{p.X - q.X, p.Y - q.Y} }
func (p Pt) scale(s float64) Pt    { return Pt{p.X * s, p.Y * s} }
func lerpPt(a, b Pt, t float64) Pt { return Pt{a.X + (b.X-a.X)*t, a.Y + (b.Y-a.Y)*t} }

// RGB is an sRGB colour, each channel 0 to 1.
type RGB [3]float64

// Ellipse is an axis-aligned ellipse.
type Ellipse struct {
	C      Pt
	RX, RY float64
}

// Eye is one eye as the concept draws it. Upper and Lower are the fissure's edges, the line where the lid meets the eye, sampled at EyeSamples even steps from the inner corner (toward the nose) to the outer one; both start at Inner and end at Outer.
type Eye struct {
	Inner, Outer Pt
	Upper, Lower []Pt
	// Lash is the upper lash line's thickness above Upper at each sample, in pixels.
	Lash []float64
	// Wing is the tip of the lash line's flick past the outer corner, Outer when it has none.
	Wing Pt
	// LowerLash is the lower lid line's thickness at each sample, 0 where the concept draws none.
	LowerLash  []float64
	Iris       Ellipse
	Pupil      Ellipse
	Highlights []Ellipse
	// IrisTop and IrisBottom are the iris's colour at its top and bottom, the gradient anime irises are drawn with; IrisRim is its outline.
	IrisTop, IrisBottom, IrisRim, PupilColor RGB
	LashColor, LowerLashColor, White         RGB
}

// Width is the fissure's width from corner to corner.
func (e *Eye) Width() float64 { return math.Hypot(e.Outer.X-e.Inner.X, e.Outer.Y-e.Inner.Y) }

// Center is the middle of the fissure's box.
func (e *Eye) Center() Pt {
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range append(append([]Pt{}, e.Upper...), e.Lower...) {
		x0, y0, x1, y1 = min(x0, p.X), min(y0, p.Y), max(x1, p.X), max(y1, p.Y)
	}
	return Pt{(x0 + x1) / 2, (y0 + y1) / 2}
}

// Grow scales the eye about the middle of its fissure, sx across and sy up and down, its lids, lashes, iris, pupil and highlights with it.
func (e *Eye) Grow(sx, sy float64) {
	c := e.Center()
	at := func(p Pt) Pt { return Pt{c.X + (p.X-c.X)*sx, c.Y + (p.Y-c.Y)*sy} }
	el := func(q Ellipse) Ellipse { return Ellipse{C: at(q.C), RX: q.RX * sx, RY: q.RY * sy} }
	e.Inner, e.Outer, e.Wing = at(e.Inner), at(e.Outer), at(e.Wing)
	for i := range e.Upper {
		e.Upper[i] = at(e.Upper[i])
	}
	for i := range e.Lower {
		e.Lower[i] = at(e.Lower[i])
	}
	e.Iris, e.Pupil = el(e.Iris), el(e.Pupil)
	for i := range e.Highlights {
		e.Highlights[i] = el(e.Highlights[i])
	}
}

// Brow is one eyebrow: its centre line from the inner end to the outer one and its thickness there.
type Brow struct {
	Line  []Pt
	Thick []float64
	Color RGB
}

// Mouth is the closed mouth the concept draws: its line from the character's right corner to its left one (image left to right), the line's thickness and colour, and the lower lip's tint under it.
type Mouth struct {
	Line   []Pt
	Thick  float64
	Color  RGB
	Lip    RGB
	Center Pt
}

// Face is a concept face read as vector shapes, in the concept image's pixels. Eyes[0] and Brows[0] are on the image's left, the character's right.
type Face struct {
	Eyes  [2]Eye
	Brows [2]Brow
	Mouth Mouth
	// Skin is the face's base colour and Blush the cheeks'; BlushAt are the blush centres and BlushR their radius.
	Skin, Blush RGB
	BlushAt     [2]Pt
	BlushR      float64
	// Nose is the nose tip's mark.
	Nose Pt
	// Chin is the lowest point of the face's skin on its centre line, Top the top of the figure above it.
	Chin, Top Pt
	// Hairline is the highest skin on the centre line above the brows, where the hair starts on the forehead.
	Hairline Pt
	// Figure is the subject's box in the image.
	Figure image.Rectangle
}

// EyeSamples is how many points Eye.Upper, Eye.Lower and the lash profiles hold.
const EyeSamples = 17

// HeadHeight is the distance from the top of the figure to the chin, the scale the score tool measures face positions in.
func (f *Face) HeadHeight() float64 { return f.Chin.Y - f.Top.Y }

// browShade is how much darker than the hair a hair-tinted brow is drawn.
const browShade = 0.3

// TintBrows colours both brows from hair, the hair's colour a little darker and deeper, as anime brows are drawn: a concept's thin brows read as a blend of their paint and the skin around them, too grey to redraw.
func (f *Face) TintBrows(hair RGB) {
	c := saturate(mixRGBs(hair, RGB{}, browShade), 1.4)
	for k := range f.Brows {
		f.Brows[k].Color = c
	}
}
