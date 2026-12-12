// Package garment builds a character's clothing from a library of parametric pieces fitted to the template body of package basebody: a blouse with puff sleeves and cuffs, a sailor collar, a sash, a tiered skirt with a sheer overskirt, boots, and the rigid trinkets pinned to them. Each piece is a clean quad mesh with its own flat cel colour, or a small texture drawn here for a pattern such as a collar's stripes or a hem's waves, and says how it is bound: to the body's weights near it, wholly to one bone, or to the skirt's chains.
package garment

import (
	"fmt"
	"image"
	"math"
	"slices"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/basebody"
)

// V3 is a point or direction in the body's world: Y up, the character facing +Z with its left toward +X.
type V3 = [3]float64

// Pieces are the library's pieces, in the order Build builds them: the rigid ones first, then the skirt, then the top, as later pieces lie on earlier ones.
var Pieces = []string{PieceBoots, PieceBracelet, PieceBrooch, PieceButtons, PieceSkirt, PieceBow, PieceBlouse, PieceSailorCollar, PieceSash}

// The library's pieces.
const (
	PieceBlouse       = "blouse"
	PieceSailorCollar = "sailor-collar"
	PieceSash         = "sash"
	PieceSkirt        = "skirt"
	PieceBow          = "bow"
	PieceBoots        = "boots"
	PieceBracelet     = "bracelet"
	PieceBrooch       = "brooch"
	PieceButtons      = "buttons"
)

// Binding says how a piece's vertices are skinned.
type Binding int

const (
	// BindBody takes each vertex's weights from the body's surface nearest it, as a shell over the body moves.
	BindBody Binding = iota
	// BindBone binds every vertex wholly to Mesh.Bone.
	BindBone
	// BindSkirt hangs each vertex from the skirt's chains by its angle round the hips and Mesh.Hang, how far down the skirt it lies.
	BindSkirt
	// BindBlend shares each vertex between Mesh.Bone, by Mesh.Hang, and Mesh.Parent, by the rest.
	BindBlend
	// BindTransfer takes each vertex's weights from the body's surface nearest it, the arms' included: the shell moves as the skin under it does, so layered shells over one place move alike and never cross each other or the body.
	BindTransfer
	// BindTransferLimb takes the body's weights nearest each vertex from the limb's bones and its shoulder alone, as a sleeve over the arm: where the body there is the torso's, it falls back on BindBlend's share of Mesh.Bone and Mesh.Parent by Mesh.Hang, so the sleeve never folds into itself where it lies against the chest.
	BindTransferLimb
)

// transferred are the pieces a fit to a reference binds by BindTransfer: every piece lying on the body, so they follow the skin as the reference's clothing did, rather than riding rigid bones that cut through the skin and each other at the joints.
var transferred = []string{PieceBlouse, PieceSailorCollar, PieceSash, PieceBoots, PieceButtons, PieceBrooch, PieceBow}

// Material is a piece's surface: a flat sRGB colour, times Texture's texels when there is one, its alpha below 1 for a sheer cloth, and its outline as a share of the clothing's, none at zero.
type Material struct {
	Name    string
	Color   [3]float64
	Alpha   float64
	Texture image.Image
	Outline float64
	// Shade is the sRGB share of the light the shadow side keeps, the toon look's shadow colour; zero takes the clothing's.
	Shade [3]float64
}

// Mesh is one part of a piece at rest, in world space: triangles whose corners run counter-clockwise seen from the side the normals face, with a UV and a normal per vertex.
type Mesh struct {
	Pos  []V3
	Nrm  []V3
	UV   [][2]float64
	Tris [][3]int
	// Quads counts the quads the triangles were split from, two triangles each.
	Quads int
	// Bind is how the part is skinned, Bone its one bone for BindBone, and Hang each vertex's depth down the skirt for BindSkirt, 0 at the waist and 1 at the hem, or Bone's share for BindBlend.
	Bind Binding
	Bone string
	// Parent is the second bone of BindBlend, which takes each vertex's share 1 - Hang.
	Parent string
	// Overlies marks a BindBody mesh lying over BindBlend pieces, such as the collar over the sleeves: near them it takes their weights.
	Overlies bool
	Hang     []float64
}

// Part is one mesh of a piece in one material.
type Part struct {
	Name     string
	Mesh     Mesh
	Material Material
	// Covers says the part is opaque and lies close enough over the body that the body's faces under it may go.
	Covers bool
}

// Piece is one garment of the outfit: its library name and its parts.
type Piece struct {
	Name  string
	Parts []Part
}

// Spec is what Build fits the outfit to.
type Spec struct {
	// Skeleton and Tubes are the fitted template body's skeleton and ring loft.
	Skeleton *basebody.Skeleton
	Tubes    []basebody.Tube
	// Pieces names the library pieces to build; empty builds them all.
	Pieces []string
	// Measures are the outfit's sizes and colours, read off the concept; Defaults gives the template's.
	Measures Measures
	// Ref, when set, is the generated model's clothing: the pieces take their volume, hems, folds and sizes from it, over Measures.
	Ref Reference
}

// Build fits the pieces spec names to its body.
func Build(spec Spec) ([]Piece, error) {
	if spec.Skeleton == nil || len(spec.Tubes) == 0 {
		return nil, fmt.Errorf("garment: no body to fit")
	}
	want := spec.Pieces
	if len(want) == 0 {
		want = Pieces
	}
	for _, w := range want {
		if !slices.Contains(Pieces, w) {
			return nil, fmt.Errorf("garment: no piece %q in the library; use %v", w, Pieces)
		}
	}
	f, err := newFitter(spec)
	if err != nil {
		return nil, err
	}
	var out []Piece
	for _, name := range Pieces {
		if !slices.Contains(want, name) {
			continue
		}
		var parts []Part
		switch name {
		case PieceBlouse:
			parts = f.blouse()
		case PieceSailorCollar:
			parts = f.sailorCollar()
		case PieceSash:
			parts = f.sash()
		case PieceSkirt:
			parts = f.skirt()
		case PieceBow:
			parts = f.bow()
		case PieceBoots:
			parts = f.boots()
		case PieceBracelet:
			parts = f.bracelet()
		case PieceBrooch:
			parts = f.brooch()
		case PieceButtons:
			parts = f.buttons()
		}
		if spec.Ref != nil && slices.Contains(transferred, name) {
			for i := range parts {
				m := &parts[i].Mesh
				// The blouse's body keeps the torso's weights alone: near the armpits the arms' would fold it into itself as they swing.
				if parts[i].Name == "Blouse" {
					continue
				}
				if m.Bind == BindBlend {
					m.Bind = BindTransferLimb
				} else {
					m.Bind = BindTransfer
				}
			}
		}
		for i := range parts {
			if err := parts[i].Mesh.check(); err != nil {
				return nil, fmt.Errorf("garment: %s %s: %w", name, parts[i].Name, err)
			}
		}
		out = append(out, Piece{Name: name, Parts: parts})
	}
	return out, nil
}

// check reports a mesh with no triangles, an index out of range or a coordinate that is not finite.
func (m *Mesh) check() error {
	if len(m.Tris) == 0 {
		return fmt.Errorf("no triangles")
	}
	if len(m.Nrm) != len(m.Pos) || len(m.UV) != len(m.Pos) || (m.Bind == BindSkirt && len(m.Hang) != len(m.Pos)) {
		return fmt.Errorf("attributes do not match the %d vertices", len(m.Pos))
	}
	for _, t := range m.Tris {
		for _, v := range t {
			if v < 0 || v >= len(m.Pos) {
				return fmt.Errorf("index %d out of range", v)
			}
		}
	}
	for _, p := range m.Pos {
		for _, c := range p {
			if math.IsNaN(c) || math.IsInf(c, 0) {
				return fmt.Errorf("a vertex is not finite")
			}
		}
	}
	return nil
}

func add(a, b V3) V3           { return V3{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func sub(a, b V3) V3           { return V3{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func scale(a V3, s float64) V3 { return V3{a[0] * s, a[1] * s, a[2] * s} }
func dot(a, b V3) float64      { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func length(a V3) float64      { return math.Sqrt(dot(a, a)) }
func cross(a, b V3) V3 {
	return V3{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}
func norm(a V3) V3 {
	l := length(a)
	if l < 1e-12 {
		return V3{}
	}
	return scale(a, 1/l)
}
func lerp(a, b, t float64) float64 { return a + (b-a)*t }
func lerp3(a, b V3, t float64) V3  { return add(a, scale(sub(b, a), t)) }
func clamp(x, lo, hi float64) float64 {
	return math.Min(math.Max(x, lo), hi)
}
func smoothstep(e0, e1, x float64) float64 {
	t := clamp((x-e0)/(e1-e0), 0, 1)
	return t * t * (3 - 2*t)
}

// dirAt is the horizontal unit direction at angle a about the vertical: 0 toward +Z, the front, π/2 toward +X, the character's left.
func dirAt(a float64) V3 { return V3{math.Sin(a), 0, math.Cos(a)} }

// grid is a mesh being built as rows of points: each row a ring or a strip of points, consecutive rows joined by quads.
type grid struct {
	rows [][]V3
	uv   [][][2]float64
	hang [][]float64
	// closed rows join their last point to their first.
	closed bool
}

// mesh joins the grid's rows into quads, two triangles each, facing the side out gives for a point and its quad's normal: a quad whose normal points against out(p) is wound the other way.
func (g *grid) mesh(out func(p, n V3) bool) Mesh {
	var m Mesh
	idx := make([][]int, len(g.rows))
	for r, row := range g.rows {
		for k, p := range row {
			idx[r] = append(idx[r], len(m.Pos))
			m.Pos = append(m.Pos, p)
			uv := [2]float64{}
			if g.uv != nil {
				uv = g.uv[r][k]
			}
			m.UV = append(m.UV, uv)
			if g.hang != nil {
				m.Hang = append(m.Hang, g.hang[r][k])
			}
		}
	}
	for r := 0; r+1 < len(g.rows); r++ {
		n := min(len(g.rows[r]), len(g.rows[r+1]))
		last := n - 1
		if g.closed {
			last = n
		}
		for k := 0; k < last; k++ {
			k1 := (k + 1) % n
			a, b, c, d := idx[r][k], idx[r][k1], idx[r+1][k1], idx[r+1][k]
			m.quad(a, b, c, d, out)
		}
	}
	m.normals()
	return m
}

// quad adds quad a, b, c, d as two triangles along its shorter diagonal, wound so its normal agrees with out.
func (m *Mesh) quad(a, b, c, d int, out func(p, n V3) bool) {
	pa, pb, pc, pd := m.Pos[a], m.Pos[b], m.Pos[c], m.Pos[d]
	n := cross(sub(pc, pa), sub(pd, pb))
	ctr := scale(add(add(pa, pb), add(pc, pd)), 0.25)
	if out != nil && !out(ctr, n) {
		b, d = d, b
		pb, pd = pd, pb
	}
	if length(sub(pa, pc)) <= length(sub(pb, pd)) {
		m.Tris = append(m.Tris, [3]int{a, b, c}, [3]int{a, c, d})
	} else {
		m.Tris = append(m.Tris, [3]int{a, b, d}, [3]int{b, c, d})
	}
	m.Quads++
}

// normals sets each vertex's normal from the triangles round it, vertices at one place sharing theirs.
func (m *Mesh) normals() {
	at := map[[3]int64]int{}
	key := func(p V3) [3]int64 {
		return [3]int64{int64(math.Round(p[0] * 1e5)), int64(math.Round(p[1] * 1e5)), int64(math.Round(p[2] * 1e5))}
	}
	weld := make([]int, len(m.Pos))
	for i, p := range m.Pos {
		k := key(p)
		if j, ok := at[k]; ok {
			weld[i] = j
		} else {
			at[k] = i
			weld[i] = i
		}
	}
	acc := make([]V3, len(m.Pos))
	for _, t := range m.Tris {
		n := cross(sub(m.Pos[t[1]], m.Pos[t[0]]), sub(m.Pos[t[2]], m.Pos[t[0]]))
		for _, v := range t {
			acc[weld[v]] = add(acc[weld[v]], n)
		}
	}
	m.Nrm = make([]V3, len(m.Pos))
	for i := range m.Pos {
		n := norm(acc[weld[i]])
		if n == (V3{}) {
			n = V3{0, 1, 0}
		}
		m.Nrm[i] = n
	}
}

// appendMesh adds o's vertices and triangles to m.
func (m *Mesh) appendMesh(o Mesh) {
	base := len(m.Pos)
	m.Pos = append(m.Pos, o.Pos...)
	m.Nrm = append(m.Nrm, o.Nrm...)
	m.UV = append(m.UV, o.UV...)
	m.Hang = append(m.Hang, o.Hang...)
	for _, t := range o.Tris {
		m.Tris = append(m.Tris, [3]int{t[0] + base, t[1] + base, t[2] + base})
	}
	m.Quads += o.Quads
}

// ellipsoid is a closed quad sphere round c with radii r along the axes x, y and z, rows×segs quads, its UV running round and up.
func ellipsoid(c V3, x, y, z V3, r V3, rows, segs int) Mesh {
	g := grid{closed: true}
	for i := 0; i <= rows; i++ {
		lat := -math.Pi/2 + math.Pi*float64(i)/float64(rows)
		var row []V3
		var uv [][2]float64
		for k := 0; k < segs; k++ {
			lon := 2 * math.Pi * float64(k) / float64(segs)
			p := add(c, add(add(scale(x, r[0]*math.Cos(lat)*math.Cos(lon)), scale(y, r[1]*math.Sin(lat))), scale(z, r[2]*math.Cos(lat)*math.Sin(lon))))
			row = append(row, p)
			uv = append(uv, [2]float64{float64(k) / float64(segs), float64(i) / float64(rows)})
		}
		g.rows = append(g.rows, row)
		g.uv = append(g.uv, uv)
	}
	return g.mesh(func(p, n V3) bool { return dot(n, sub(p, c)) > 0 })
}

// sphere is a quad sphere of radius r round c.
func sphere(c V3, r float64, rows, segs int) Mesh {
	return ellipsoid(c, V3{1, 0, 0}, V3{0, 1, 0}, V3{0, 0, 1}, V3{r, r, r}, rows, segs)
}

// frameOf returns two unit directions perpendicular to n and to each other.
func frameOf(n V3) (V3, V3) {
	up := V3{0, 1, 0}
	if math.Abs(dot(up, n)) > 0.9 {
		up = V3{1, 0, 0}
	}
	u := norm(cross(up, n))
	return u, norm(cross(n, u))
}

// srgb is a #rrggbb colour as sRGB in 0..1.
func srgb(hex uint32) [3]float64 {
	return [3]float64{float64(hex>>16&0xff) / 255, float64(hex>>8&0xff) / 255, float64(hex&0xff) / 255}
}
