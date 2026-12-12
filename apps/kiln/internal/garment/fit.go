package garment

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/basebody"
)

// Measures are the outfit's sizes, heights in world Y and lengths in metres, and its sRGB colours. Defaults gives the template's; a fit to a concept replaces those it reads.
type Measures struct {
	// BlouseHem is where the blouse ends over the sash, and SashBottom where the sash ends and the skirt starts.
	BlouseHem, SashBottom float64
	// Sleeve is how far down the upper arm the puff sleeve reaches, a share of the bone from the shoulder; Puff is the sleeve's widest radius and Cuff the cuff's length along the arm.
	Sleeve, Puff, Cuff float64
	// CollarBack is the height of the sailor collar's back flap's hem, CollarV of the point its front lapels meet at, and CollarFlap the flap's half width.
	CollarBack, CollarV, CollarFlap float64
	// Tiers are the skirt's layers from the outermost in.
	Tiers []Tier
	// BootTop is the height of the boots' cuffs' tops and BootCuff of their lower edges.
	BootTop, BootCuff float64
	// BootHalf are the boot shafts' half widths across X by height, in increasing height; empty takes the leg's with ease.
	BootHalf [][2]float64
	// BowTail is the height the bow's tails hang to, and BowSpan how far each loop reaches from the knot; 0 takes the template's.
	BowTail, BowSpan float64
	// BootFlare is how far the boots' cuffs stand off the shaft at their lower edge and their top; zero takes the template's.
	BootFlare [2]float64
	// Brooch is the brooch's shell's radius, at least the template's.
	Brooch float64
	// Buttons are the blouse's buttons' places on its front: their X off the middle and their heights.
	Buttons [][2]float64
	// The colours: the blouse's white, the trim's cyan, the sash's, the boots' white and their cuffs' cyan, the brooch's shell and the pearls'.
	White, Trim, SashColor, Boot, BootTrim, Shell, Pearl [3]float64
}

// Tier is one layer of the skirt: its hem's height at the front, the sides and the back, its half widths at the hem across X and Z, how many folds it has round and how deep they go, its colour, and whether it is sheer.
type Tier struct {
	Name                       string
	HemFront, HemSide, HemBack float64
	HalfX, HalfZ               float64
	Folds                      int
	Ruffle                     float64
	Color                      [3]float64
	Sheer                      bool
	// Waves trims the tier's hem with the wave band, the tier's height of it in metres; 0 has none.
	Waves float64
}

// hem is the tier's hem height at angle a about the hips: the front's at 0, the sides' at ±π/2 and the back's at π, blended smoothly between.
func (t Tier) hem(a float64) float64 {
	c := math.Cos(a)
	side := t.HemSide
	if c >= 0 {
		w := c * c
		if t.Sheer {
			// The sheer's front stays short across the front and drops only toward the sides.
			w = math.Pow(c, 0.6)
		}
		return lerp(side, t.HemFront, w)
	}
	return lerp(side, t.HemBack, c*c)
}

// Defaults are the template's measures on skeleton sk: the tide healer's outfit at its proportions.
func Defaults(sk *basebody.Skeleton) Measures {
	hips, spine, chest := sk.Pos("Hips"), sk.Pos("Spine"), sk.Pos("Chest")
	upper := sk.Pos("UpperChest")
	knee := sk.Pos("LeftLowerLeg")
	ankle := sk.Pos("LeftFoot")
	H := sk.Height
	waist := lerp(spine[1], chest[1], 0.1)
	m := Measures{
		BlouseHem:  waist + 0.012*H,
		SashBottom: waist - 0.03*H,
		Sleeve:     0.5,
		Puff:       0.042 * H,
		Cuff:       0.026 * H,
		CollarBack: lerp(chest[1], upper[1], 0.35),
		CollarV:    lerp(chest[1], upper[1], 0.75),
		CollarFlap: 0.085 * H,
		BootTop:    lerp(ankle[1], knee[1], 0.88),
		BootCuff:   lerp(ankle[1], knee[1], 0.66),
		BowTail:    lerp(hips[1], knee[1], 0.35),
		Buttons:    [][2]float64{{0.028 * H, lerp(chest[1], upper[1], 0.25)}, {0.028 * H, lerp(spine[1], chest[1], 0.75)}},
		White:      srgb(0xf6f2f5),
		Trim:       srgb(0x86c8d6),
		SashColor:  srgb(0x8cc6d8),
		Boot:       srgb(0xf0eaec),
		BootTrim:   srgb(0x9fd3de),
		Shell:      srgb(0xf5a593),
		Pearl:      srgb(0xf7f1ee),
	}
	hem := lerp(knee[1], hips[1], 0.45)
	m.Tiers = []Tier{
		{Name: "Overskirt", HemFront: hem + 0.07*H, HemSide: hem + 0.01*H, HemBack: hem + 0.005*H, HalfX: 0.17 * H, HalfZ: 0.15 * H, Folds: 9, Ruffle: 0.01 * H, Color: srgb(0xa6d6e6), Sheer: true},
		{Name: "Ruffle", HemFront: hem + 0.05*H, HemSide: hem + 0.05*H, HemBack: hem + 0.05*H, HalfX: 0.135 * H, HalfZ: 0.12 * H, Folds: 18, Ruffle: 0.011 * H, Color: srgb(0xf3eef3)},
		{Name: "Waves", HemFront: hem + 0.012*H, HemSide: hem + 0.012*H, HemBack: hem + 0.012*H, HalfX: 0.155 * H, HalfZ: 0.14 * H, Folds: 18, Ruffle: 0.01 * H, Color: srgb(0x74b6c8), Waves: 0.028 * H},
		{Name: "Petticoat", HemFront: hem - 0.02*H, HemSide: hem - 0.02*H, HemBack: hem - 0.02*H, HalfX: 0.155 * H, HalfZ: 0.14 * H, Folds: 24, Ruffle: 0.008 * H, Color: srgb(0xebe6ec)},
	}
	return m
}

// fitter builds the pieces on one body.
type fitter struct {
	sk    *basebody.Skeleton
	tubes map[string]basebody.Tube
	m     Measures
	H     float64
	// ref is the clothing the pieces are fitted to, nil for none.
	ref Reference
	// axis is the hips' vertical axis, X and Z.
	axis [2]float64
	// blouseShell is the blouse's outer surface, which the collar lies on, once the blouse is built.
	shell []tri
	// skirtEnv is the skirt's outermost radius at an angle and height, 0 where it does not hang, and skirtCentre its axis at a height, once the skirt is built.
	skirtEnv    func(a, y float64) float64
	skirtCentre func(y float64) V3
}

func newFitter(spec Spec) (*fitter, error) {
	f := &fitter{sk: spec.Skeleton, tubes: map[string]basebody.Tube{}, m: spec.Measures, H: spec.Skeleton.Height, ref: spec.Ref}
	for _, t := range spec.Tubes {
		f.tubes[t.Name] = t
	}
	for _, n := range []string{basebody.TubeTorso, "armL", "armR", "legL", "legR", "footL", "footR"} {
		if _, ok := f.tubes[n]; !ok {
			return nil, fmt.Errorf("garment: the body has no %s tube", n)
		}
	}
	if len(f.m.Tiers) == 0 && f.m.White == ([3]float64{}) {
		f.m = Defaults(f.sk)
	}
	h := f.sk.Pos("Hips")
	f.axis = [2]float64{h[0], h[2]}
	if f.ref != nil {
		f.fitMeasures()
		dbg("measures sleeve %.3f puff %.4f bootTop %.3f bootCuff %.3f flare %v brooch %.4f bowSpan %.3f half %v", f.m.Sleeve, f.m.Puff, f.m.BootTop, f.m.BootCuff, f.m.BootFlare, f.m.Brooch, f.m.BowSpan, f.m.BootHalf)
	}
	return f, nil
}

// section is a tube's cross-section: its centre, axes and half sizes.
type section struct {
	C, U, V V3
	A, B, N float64
}

// radius is how far the section's outline lies from its centre in horizontal direction d, which it is taken to lie across.
func (s section) radius(d V3) float64 {
	u, v := math.Abs(dot(d, s.U)), math.Abs(dot(d, s.V))
	n := max(s.N, 1)
	q := math.Pow(u/max(s.A, 1e-6), n) + math.Pow(v/max(s.B, 1e-6), n)
	if q <= 0 {
		return s.A
	}
	return math.Pow(q, -1/n)
}

// point is the section's outline in direction d from its centre.
func (s section) point(d V3) V3 { return add(s.C, scale(d, s.radius(d))) }

// torsoAt is the torso's cross-section at height y, its stations interpolated; clamped to the torso's ends.
func (f *fitter) torsoAt(y float64) section {
	st := f.tubes[basebody.TubeTorso].Stations
	keys := make([]float64, len(st))
	for i, s := range st {
		keys[i] = s.C[1]
	}
	return stationsAt(st, keys, y)
}

// stationsAt interpolates stations st at k, keys giving each station's key in increasing order.
func stationsAt(st []basebody.Station, keys []float64, k float64) section {
	at := func(s basebody.Station) section { return section{s.C, s.U, s.V, s.A, s.B, s.N} }
	if k <= keys[0] {
		return at(st[0])
	}
	for i := 1; i < len(st); i++ {
		if k <= keys[i] {
			a, b := st[i-1], st[i]
			t := 0.0
			if keys[i] > keys[i-1] {
				t = (k - keys[i-1]) / (keys[i] - keys[i-1])
			}
			return section{lerp3(a.C, b.C, t), norm(lerp3(a.U, b.U, t)), norm(lerp3(a.V, b.V, t)), lerp(a.A, b.A, t), lerp(a.B, b.B, t), lerp(a.N, b.N, t)}
		}
	}
	return at(st[len(st)-1])
}

// limbAt is the cross-section of the limb tube named name at distance s along its stations' centres from its first, and that distance's whole length.
func (f *fitter) limbAt(name string, s float64) section {
	st := f.tubes[name].Stations
	return stationsAt(st, limbKeys(st), s)
}

// limbKeys are the distances of a tube's stations along their centres from the first.
func limbKeys(st []basebody.Station) []float64 {
	d := make([]float64, len(st))
	for i := 1; i < len(st); i++ {
		d[i] = d[i-1] + length(sub(st[i].C, st[i-1].C))
	}
	return d
}

// alongLimb is the distance along limb name's stations of the point on them nearest p.
func (f *fitter) alongLimb(name string, p V3) float64 {
	st := f.tubes[name].Stations
	keys := limbKeys(st)
	best, at := math.Inf(1), 0.0
	for i := 1; i < len(st); i++ {
		a, b := st[i-1].C, st[i].C
		ab := sub(b, a)
		l := length(ab)
		if l < 1e-9 {
			continue
		}
		t := clamp(dot(sub(p, a), ab)/(l*l), 0, 1)
		if d := length(sub(p, lerp3(a, b, t))); d < best {
			best, at = d, keys[i-1]+t*l
		}
	}
	return at
}

// sides are the two sides' bone prefixes and landmark suffixes, the left first.
var sides = [2]string{"Left", "Right"}

func sideTube(part string, k int) string { return part + [2]string{"L", "R"}[k] }
