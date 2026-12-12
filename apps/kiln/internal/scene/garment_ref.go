package scene

import (
	"slices"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/garment"
)

// OutfitFitMesh is TemplateBodyOptions.OutfitFit's value that fits the outfit's pieces to the generated model's clothing.
const OutfitFitMesh = "mesh"

// clothReference is the generated model's clothing in world space, which garment.Reference answers ray queries on: its triangles and each one's base colour.
type clothReference struct {
	bvh   *surfaceBVH
	color [][3]float64
}

// newClothReference gathers the parts kiln mesh -toon calls cloth, and the skin the body does not replace, which lies on the clothing, such as a peach brooch taken for skin; replaced marks the skin's triangles by part. It is nil when there is no clothing.
func newClothReference(parts []mvPart, replaced [][]bool) *clothReference {
	var tris [][3][3]float64
	var cols [][3]float64
	for pi, mp := range parts {
		if mp.kind != "cloth" && mp.kind != "skin" {
			continue
		}
		t := -1
		forTris(mp, func(a, b, c int) {
			t++
			if mp.kind == "skin" && (replaced[pi] == nil || replaced[pi][t]) {
				return
			}
			tris = append(tris, [3][3]float64{mp.world[a], mp.world[b], mp.world[c]})
			col, ok := texelAt(mp, a, b, c)
			if !ok {
				bc := mp.d.Parts[mp.pi].Material.BaseColor
				col = [3]float64{linearToSRGB(float64(bc.X)), linearToSRGB(float64(bc.Y)), linearToSRGB(float64(bc.Z))}
			}
			cols = append(cols, col)
		})
	}
	if len(cols) == 0 {
		return nil
	}
	return &clothReference{bvh: newSurfaceBVH(tris), color: cols}
}

// Hits implements garment.Reference.
func (r *clothReference) Hits(o, d garment.V3, maxT float64) []garment.Hit {
	var out []garment.Hit
	r.bvh.walk(o, d, 0, maxT, func(ti int32) bool {
		t := &r.bvh.tris[ti]
		if s, ok := rayTri(o, d, t); ok && s > 0 && s <= maxT {
			n := cross3(sub3(t[1], t[0]), sub3(t[2], t[0]))
			if l := vec3Len(n); l > 0 {
				n = scale3(n, 1/l)
			}
			out = append(out, garment.Hit{T: s, N: n, Color: r.color[ti]})
		}
		return true
	})
	slices.SortFunc(out, func(a, b garment.Hit) int {
		if a.T < b.T {
			return -1
		}
		if a.T > b.T {
			return 1
		}
		return 0
	})
	return out
}
