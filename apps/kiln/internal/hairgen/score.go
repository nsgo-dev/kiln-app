package hairgen

import (
	"image"
	"math"
	"slices"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/media"
)

// silhouette is what a view sees of the hair: drawn orthographically at the view's own pixels with the scalp and the body in front of it where they are nearer, the hair's pixels left showing.
func (h *Hair) silhouette(sp Spec, back bool) media.Mask {
	v := h.front
	if back {
		v = h.back
	}
	fv, bv := h.front, h.back
	s := (fv.bottom - fv.top) / (bv.bottom - bv.top)
	project := func(p V3) (float64, float64, float64) {
		x, y := sp.Frame.Pixel(p[0], p[1])
		if back {
			return h.backCX - (x-fv.cx)/s, bv.top + (y-fv.top)/s, -p[2]
		}
		return x, y, p[2]
	}
	w, hh := v.w, v.h
	depth := make([]float64, w*hh)
	for i := range depth {
		depth[i] = math.Inf(-1)
	}
	isHair := make([]bool, w*hh)
	draw := func(t Tri, hair bool) {
		var xs, ys, zs [3]float64
		for k, p := range t {
			xs[k], ys[k], zs[k] = project(p)
		}
		x0, x1 := int(math.Floor(min(xs[0], xs[1], xs[2]))), int(math.Ceil(max(xs[0], xs[1], xs[2])))
		y0, y1 := int(math.Floor(min(ys[0], ys[1], ys[2]))), int(math.Ceil(max(ys[0], ys[1], ys[2])))
		area := (xs[1]-xs[0])*(ys[2]-ys[0]) - (xs[2]-xs[0])*(ys[1]-ys[0])
		if math.Abs(area) < 1e-12 {
			return
		}
		for y := max(y0, 0); y <= min(y1, hh-1); y++ {
			for x := max(x0, 0); x <= min(x1, w-1); x++ {
				px, py := float64(x)+0.5, float64(y)+0.5
				b1 := ((px-xs[0])*(ys[2]-ys[0]) - (xs[2]-xs[0])*(py-ys[0])) / area
				b2 := ((xs[1]-xs[0])*(py-ys[0]) - (px-xs[0])*(ys[1]-ys[0])) / area
				b0 := 1 - b1 - b2
				if b0 < 0 || b1 < 0 || b2 < 0 {
					continue
				}
				z := b0*zs[0] + b1*zs[1] + b2*zs[2]
				i := y*w + x
				if z > depth[i] {
					depth[i], isHair[i] = z, hair
				}
			}
		}
	}
	for _, t := range sp.Scalp {
		draw(t, false)
	}
	for _, t := range sp.Body {
		draw(t, false)
	}
	for _, m := range h.meshes() {
		for _, t := range m.Tris {
			draw(Tri{m.Pos[t[0]], m.Pos[t[1]], m.Pos[t[2]]}, true)
		}
	}
	return media.Mask{W: w, H: hh, Bits: isHair}
}

// meshes are every hair mesh, the pin's included.
func (h *Hair) meshes() []*Mesh {
	out := []*Mesh{&h.Cap, &h.Pin}
	for i := range h.Clumps {
		out = append(out, &h.Clumps[i].Mesh)
	}
	return out
}

// Score measures the hair's silhouette against each view's, seen past sp.Scalp and sp.Body, into Report.
func (h *Hair) Score(sp Spec) {
	for k, v := range []*view{h.front, h.back} {
		got := h.silhouette(sp, k == 1)
		c := media.CompareMasks(got, media.Mask{W: v.w, H: v.h, Bits: v.hair}, 0)
		if k == 0 {
			h.Report.FrontIoU = round4(c.IoU)
		} else {
			h.Report.BackIoU = round4(c.IoU)
		}
	}
	if h.mesh != nil {
		var built []Tri
		for _, m := range h.meshes() {
			for _, t := range m.Tris {
				built = append(built, Tri{m.Pos[t[0]], m.Pos[t[1]], m.Pos[t[2]]})
			}
		}
		// Under the views' lowest hair the model's hair-coloured triangles are its clothing, which FromMesh drops.
		occ := append(slices.Clone(sp.Scalp), sp.Body...)
		floor := h.hairFloor(sp) - meshFloorMargin
		h.Report.MeshFrontIoU = round4(orthoIoU(built, h.mesh.Tris, occ, false, floor))
		h.Report.MeshBackIoU = round4(orthoIoU(built, h.mesh.Tris, occ, true, floor))
	}
}

// orthoIoU is how much a and b overlap above the height floor, seen orthographically along Z from in front, or from behind, each past the occluders occ, on a grid of a millimetre and a half.
func orthoIoU(a, b, occ []Tri, back bool, floor float64) float64 {
	const cell = 0.0015
	x0, x1, y0, y1 := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for _, ts := range [][]Tri{a, b} {
		for _, t := range ts {
			for _, p := range t {
				x0, x1, y0, y1 = min(x0, p[0]), max(x1, p[0]), min(y0, p[1]), max(y1, p[1])
			}
		}
	}
	y0 = max(y0, floor)
	if x1 <= x0 || y1 <= y0 {
		return 0
	}
	w, hh := int((x1-x0)/cell)+2, int((y1-y0)/cell)+2
	mask := func(hair []Tri) []bool {
		depth := make([]float64, w*hh)
		for i := range depth {
			depth[i] = math.Inf(-1)
		}
		on := make([]bool, w*hh)
		draw := func(t Tri, isHair bool) {
			var xs, ys, zs [3]float64
			for k, p := range t {
				xs[k], ys[k], zs[k] = (p[0]-x0)/cell, (y1-p[1])/cell, p[2]
				if back {
					zs[k] = -p[2]
				}
			}
			area := (xs[1]-xs[0])*(ys[2]-ys[0]) - (xs[2]-xs[0])*(ys[1]-ys[0])
			if math.Abs(area) < 1e-12 {
				return
			}
			i0, i1 := max(int(math.Floor(min(xs[0], xs[1], xs[2]))), 0), min(int(math.Ceil(max(xs[0], xs[1], xs[2]))), w-1)
			j0, j1 := max(int(math.Floor(min(ys[0], ys[1], ys[2]))), 0), min(int(math.Ceil(max(ys[0], ys[1], ys[2]))), hh-1)
			for j := j0; j <= j1; j++ {
				for i := i0; i <= i1; i++ {
					px, py := float64(i)+0.5, float64(j)+0.5
					b1 := ((px-xs[0])*(ys[2]-ys[0]) - (xs[2]-xs[0])*(py-ys[0])) / area
					b2 := ((xs[1]-xs[0])*(py-ys[0]) - (px-xs[0])*(ys[1]-ys[0])) / area
					b0 := 1 - b1 - b2
					if b0 < 0 || b1 < 0 || b2 < 0 {
						continue
					}
					z := b0*zs[0] + b1*zs[1] + b2*zs[2]
					if k := j*w + i; z > depth[k] {
						depth[k], on[k] = z, isHair
					}
				}
			}
		}
		for _, t := range occ {
			draw(t, false)
		}
		for _, t := range hair {
			draw(t, true)
		}
		return on
	}
	ma, mb := mask(a), mask(b)
	inter, union := 0, 0
	for i := range ma {
		if ma[i] && mb[i] {
			inter++
		}
		if ma[i] || mb[i] {
			union++
		}
	}
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

// Overlays draw each view's hair over the hair Build made, as media.DrawSilhouetteOverlay shows them.
func (h *Hair) Overlays(sp Spec) (front, back *image.RGBA) {
	out := [2]*image.RGBA{}
	for k, img := range []image.Image{sp.Front, sp.Back} {
		v := h.front
		if k == 1 {
			v = h.back
		}
		got := h.silhouette(sp, k == 1)
		ref := media.Mask{W: v.w, H: v.h, Bits: v.hair}
		c := media.CompareMasks(got, ref, 8)
		out[k] = media.DrawSilhouetteOverlay(img, img.Bounds(), got, ref, c)
	}
	return out[0], out[1]
}

func round4(v float64) float64 { return math.Round(v*1e4) / 1e4 }
