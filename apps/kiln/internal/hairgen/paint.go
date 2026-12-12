package hairgen

import (
	"image"
	"image/color"
	"math"
	"slices"
)

// Texture size: U across a clump, V down it.
const (
	texW = 64
	texH = 256
)

func luma(c RGB) float64 { return 0.299*c[0] + 0.587*c[1] + 0.114*c[2] }

func mixRGB(a, b RGB, t float64) RGB {
	return RGB{lerp(a[0], b[0], t), lerp(a[1], b[1], t), lerp(a[2], b[2], t)}
}

// paint reads the hair's flat colours off the views and paints the texture: the lit colour, the light at the roots, the deeper colour the ends turn, and the darker colour of the hair's underside, each a median over a band of the views' hair by lightness or height, so the shading painted into the views drops out. The lit colour is taken from the light end of the views' hair, as the toon shading darkens it again on the shadow side; the angel ring is the toon shader's strand highlight, not paint.
func (h *Hair) paint(sp Spec) {
	var all []RGB
	type rowed struct {
		c RGB
		f float64
	}
	var byRow []rowed
	for _, v := range []*view{h.front, h.back} {
		lo, hi := math.Inf(1), math.Inf(-1)
		for i, on := range v.hair {
			if on {
				y := float64(i / v.w)
				lo, hi = min(lo, y), max(hi, y)
			}
		}
		for i, on := range v.hair {
			if on {
				all = append(all, v.px[i])
				byRow = append(byRow, rowed{v.px[i], (float64(i/v.w) - lo) / max(hi-lo, 1)})
			}
		}
	}
	slices.SortFunc(all, func(a, b RGB) int {
		if luma(a) < luma(b) {
			return -1
		}
		return 1
	})
	band := func(cs []RGB, a, b float64) RGB {
		return medianRGB(cs[int(a*float64(len(cs))):max(int(b*float64(len(cs))), int(a*float64(len(cs)))+1)])
	}
	h.Base = band(all, 0.62, 0.92)
	h.Under = mixRGB(band(all, 0.3, 0.5), h.Base, 0.4)
	var top, low []RGB
	for _, r := range byRow {
		if r.f < 0.2 {
			top = append(top, r.c)
		}
		if r.f > 0.8 {
			low = append(low, r.c)
		}
	}
	sortL := func(cs []RGB) {
		slices.SortFunc(cs, func(a, b RGB) int {
			if luma(a) < luma(b) {
				return -1
			}
			return 1
		})
	}
	sortL(top)
	sortL(low)
	root, tipc := h.Base, h.Base
	if len(top) > 20 {
		root = band(top, 0.5, 0.85)
	}
	if len(low) > 20 {
		tipc = band(low, 0.25, 0.6)
	}
	img := image.NewRGBA(image.Rect(0, 0, texW, texH))
	for y := range texH {
		v := (float64(y) + 0.5) / texH
		outer := mixRGB(root, h.Base, smoothstep(0.05, 0.3, v))
		outer = mixRGB(outer, tipc, 0.45*smoothstep(0.45, 1, v))
		under := mixRGB(h.Under, mixRGB(tipc, h.Under, 0.5), smoothstep(0.3, 0.9, v))
		for x := range texW {
			u := (float64(x) + 0.5) / texW
			var c RGB
			if u < 0.5 {
				uu := u / 0.5
				// Each strand's edges darken toward the under colour, the shadow between locks.
				c = mixRGB(outer, under, 0.4*(1-smoothstep(0, 0.12, math.Min(uu, 1-uu))))
			} else {
				c = under
			}
			img.SetRGBA(x, y, color.RGBA{u8(c[0]), u8(c[1]), u8(c[2]), 255})
		}
	}
	h.Texture = img
}

func u8(v float64) uint8 { return uint8(math.Round(min(max(v, 0), 1) * 255)) }
