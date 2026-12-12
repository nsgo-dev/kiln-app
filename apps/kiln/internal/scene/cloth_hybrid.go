package scene

import (
	"fmt"
	"math"
	"slices"

	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/scenemodel"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/basebody"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/garment"
)

// clothAccessories are the garment library's pieces rebuilt clothing takes in place of the model's own: small, hard-edged pieces the reconstruction renders as blobs, and the boots, whose shafts it wrinkles. They are fitted to the model's clothing, and the trinkets ride their bones rigidly.
var clothAccessories = []string{garment.PieceBoots, garment.PieceBracelet, garment.PieceBrooch, garment.PieceButtons, garment.PieceBow}

// clothTrinkets are the accessories bound wholly to one bone.
var clothTrinkets = []string{garment.PieceBracelet, garment.PieceBrooch, garment.PieceButtons, garment.PieceBow}

// buildClothAccessories fits clothAccessories to the model's clothing, the trinkets bound rigidly to their bones.
func buildClothAccessories(parts []mvPart, replaced [][]bool, sk *basebody.Skeleton, tubes []basebody.Tube, views []*conceptView) ([]garment.Piece, garment.Measures, OutfitMeasures, error) {
	var ref garment.Reference
	if r := newClothReference(parts, replaced); r != nil {
		ref = r
	}
	pieces, m, meas, err := buildOutfit(clothAccessories, sk, tubes, views, ref)
	if err != nil {
		return nil, m, meas, err
	}
	for _, pc := range pieces {
		if !slices.Contains(clothTrinkets, pc.Name) {
			continue
		}
		for i := range pc.Parts {
			if pc.Parts[i].Mesh.Bone != "" {
				pc.Parts[i].Mesh.Bind = garment.BindBone
			}
		}
	}
	return pieces, m, meas, nil
}

// accessoryReach is how near an accessory a separate small piece of the model's clothing or skin lies when it is the model's own blob of that accessory.
const accessoryReach = 0.05

// replacedByAccessories marks in replaced the model's own versions of the accessories: its clothing wholly below the knee, the boots, and the small separate pieces of its clothing and skin round a trinket, such as a bracelet or the brooch. It returns how many triangles it marked.
func replacedByAccessories(parts []mvPart, replaced [][]bool, pieces []garment.Piece, knee float64) int {
	var centres [][3]float64
	for _, pc := range pieces {
		if !slices.Contains(clothTrinkets, pc.Name) || pc.Name == garment.PieceButtons || pc.Name == garment.PieceBow {
			continue
		}
		var c [3]float64
		n := 0
		for _, pt := range pc.Parts {
			for _, p := range pt.Mesh.Pos {
				c = add3(c, p)
				n++
			}
		}
		if n > 0 {
			centres = append(centres, scale3(c, 1/float64(n)))
		}
	}
	marked := 0
	for pi, mp := range parts {
		if mp.kind != "cloth" && mp.kind != "skin" {
			continue
		}
		tris := clothTris(&mp)
		w := weldPoints(mp.world)
		u := newIntUnionFind(len(w))
		for _, t := range tris {
			u.join(w[t[0]], w[t[1]])
			u.join(w[t[1]], w[t[2]])
		}
		type comp struct {
			top, area float64
			c         [3]float64
		}
		cs := map[int]*comp{}
		for _, t := range tris {
			r := u.find(w[t[0]])
			c := cs[r]
			if c == nil {
				c = &comp{top: math.Inf(-1)}
				cs[r] = c
			}
			a := triArea3(mp.world[t[0]], mp.world[t[1]], mp.world[t[2]])
			c.area += a
			for _, v := range t {
				c.top = math.Max(c.top, mp.world[v][1])
				c.c = add3(c.c, scale3(mp.world[v], a/3))
			}
		}
		gone := map[int]bool{}
		for r, c := range cs {
			centre := scale3(c.c, 1/math.Max(c.area, 1e-12))
			if mp.kind == "cloth" && c.top < knee {
				gone[r] = true
				continue
			}
			if c.area > 0.02 {
				continue
			}
			for _, q := range centres {
				if vec3Len(sub3(centre, q)) < accessoryReach {
					gone[r] = true
				}
			}
		}
		if len(gone) == 0 {
			continue
		}
		if replaced[pi] == nil {
			replaced[pi] = make([]bool, len(tris))
		}
		for ti, t := range tris {
			if gone[u.find(w[t[0]])] && !replaced[pi][ti] {
				replaced[pi][ti] = true
				marked++
			}
		}
	}
	return marked
}

// meshPiece is a piece cut from the model's own clothing to be drawn with the outfit: its triangles at rest in world space, each corner its own vertex with the weights it had.
type meshPiece struct {
	name    string
	pos     [][3]float64
	nrm     [][3]float64
	uv      [][2]float32
	joints  [][4]uint16
	weights []math3d.Vec4
	mat     garment.Material
}

// cutSplits takes the report's splits out of their parts as mesh pieces, marking their triangles in replaced so removeSkin drops them from the parts. Call it once the clothing's weights are final. It returns the pieces and how many triangles they took.
func (r *ClothReport) cutSplits(parts []mvPart, replaced [][]bool) ([]meshPiece, int) {
	var out []meshPiece
	n := 0
	for _, sp := range r.splits {
		mp := parts[sp.pi]
		p := &mp.d.Parts[mp.pi]
		tris := clothTris(&mp)
		if replaced[sp.pi] == nil {
			replaced[sp.pi] = make([]bool, len(tris))
		}
		wm := mp.d.Node.WorldMatrix()
		piece := meshPiece{name: sp.mat.Name, mat: sp.mat}
		for k, ti := range sp.tris {
			if replaced[sp.pi][ti] {
				continue
			}
			replaced[sp.pi][ti] = true
			n++
			if sp.sub > 1 {
				piece.subdivide(mp, p, wm, tris[ti], ti, sp)
				continue
			}
			for j, v := range tris[ti] {
				piece.pos = append(piece.pos, mp.world[v])
				var nw [3]float64
				if v < len(p.Mesh.Normals) {
					if q, ok := normalToWorld(wm, p.Mesh.Normals[v]); ok {
						nw = [3]float64{float64(q.X), float64(q.Y), float64(q.Z)}
					}
				}
				piece.nrm = append(piece.nrm, nw)
				piece.uv = append(piece.uv, sp.uv[k][j])
				if p.Skin != nil && v < len(p.Skin.Joints) {
					piece.joints = append(piece.joints, p.Skin.Joints[v])
					piece.weights = append(piece.weights, p.Skin.Weights[v])
				} else {
					piece.joints = append(piece.joints, [4]uint16{})
					piece.weights = append(piece.weights, math3d.Vec4{X: 1})
				}
			}
		}
		if len(piece.pos) > 0 {
			out = append(out, piece)
		}
	}
	return out, n
}

// trinketGap is how far off the clothing a trinket's nearest point sits.
const trinketGap = 0.002

// seatTrinkets moves each rigid trinket on the chest or the back along the body's facing, as a whole, until its deepest point sits trinketGap off the outside of ref, the model's clothing: the library places them on its own blouse, which the model's clothing may stand out from or fall inside. The brooch moves as one; each button alone; the bow back from the clothing behind.
func seatTrinkets(pieces []garment.Piece, ref *clothReference, axisZ float64) {
	if ref == nil {
		return
	}
	seat := func(ms []*garment.Mesh, dz float64) {
		shift := math.Inf(-1)
		for _, m := range ms {
			for _, p := range m.Pos {
				o := garment.V3{p[0], p[1], axisZ}
				hs := ref.Hits(o, garment.V3{0, 0, dz}, 0.4)
				if len(hs) == 0 {
					continue
				}
				surf := axisZ + dz*hs[len(hs)-1].T
				shift = math.Max(shift, dz*(surf-p[2])+trinketGap)
			}
		}
		if math.IsInf(shift, -1) {
			return
		}
		for _, m := range ms {
			for i := range m.Pos {
				m.Pos[i][2] += dz * shift
			}
		}
	}
	for _, pc := range pieces {
		var ms []*garment.Mesh
		for i := range pc.Parts {
			ms = append(ms, &pc.Parts[i].Mesh)
		}
		switch pc.Name {
		case garment.PieceBrooch:
			seat(ms, 1)
		case garment.PieceButtons:
			for _, m := range ms {
				seat([]*garment.Mesh{m}, 1)
			}
		}
	}
}

// flattenUnder smooths the model's clothing round the brooch at c, of radius R, into a plain surface: the reconstruction's jabot and ribbons under its own brooch, which it renders as white sticks the library's brooch would sit among. The welded surface there is relaxed toward its neighbours' mean, the clothing outside the zone and the collar holding it in place and the body holding it out, so thin folds and slabs shrink into the surface between; the zone's triangles but the collar's are then drawn apart in the clothing's white, taking the reconstruction's specks of the brooch's colours with them. It returns how many vertices moved.
func (r *ClothReport) flattenUnder(parts []mvPart, c [3]float64, R float64, body *bodySurface) int {
	const (
		iterations = 60
		// clearance is the least the relaxed clothing keeps off the body, as the blouse there does.
		clearance = 0.045
	)
	in := func(p [3]float64) bool {
		return math.Abs(p[0]-c[0]) < 2.4*R && p[1] > c[1]-3.5*R && p[1] < c[1]+0.8*R && p[2] > c[2]-0.08
	}
	moved := 0
	for pi := range parts {
		mp := &parts[pi]
		if mp.kind != "cloth" {
			continue
		}
		m := &mp.d.Parts[mp.pi].Mesh
		inv, ok := mp.d.Node.WorldMatrix().Inverse()
		if !ok {
			continue
		}
		tris := clothTris(mp)
		w := weldPoints(mp.world)
		// The collar inside its outline stands out on purpose and holds still; what of its triangles lies outside the outline relaxes with the rest.
		fixed := map[int]bool{}
		inSplit := make([]bool, len(tris))
		for _, sp := range r.splits {
			if sp.pi != pi {
				continue
			}
			for k, ti := range sp.tris {
				inSplit[ti] = true
				for j, v := range tris[ti] {
					if sp.uv[k][j][0] > collarU(0) {
						fixed[w[v]] = true
					}
				}
			}
		}
		pos := map[int][3]float64{}
		nb := map[int]map[int]bool{}
		for _, t := range tris {
			for k := range 3 {
				a, b := w[t[k]], w[t[(k+1)%3]]
				for _, e := range [2][2]int{{a, b}, {b, a}} {
					if nb[e[0]] == nil {
						nb[e[0]] = map[int]bool{}
					}
					nb[e[0]][e[1]] = true
				}
			}
		}
		var free []int
		for v, p := range mp.world {
			pos[w[v]] = p
			if w[v] == v && in(p) && !fixed[v] {
				free = append(free, v)
			}
		}
		if len(free) == 0 {
			continue
		}
		for range iterations {
			next := map[int][3]float64{}
			for _, v := range free {
				var mean [3]float64
				for u := range nb[v] {
					mean = add3(mean, pos[u])
				}
				if k := len(nb[v]); k > 0 {
					next[v] = add3(scale3(pos[v], 0.5), scale3(mean, 0.5/float64(k)))
				}
			}
			for v, p := range next {
				pos[v] = p
			}
		}
		movedV := make([]bool, len(mp.world))
		n := 0
		// Relaxing shrinks the chest's curve too: a point it moves nearer the body than clearance goes only as far as keeps it clear.
		for _, v := range free {
			o, q := mp.world[v], pos[v]
			if d, _ := body.at(q); d >= clearance {
				continue
			}
			lo, hi := 0.0, 1.0
			for range 12 {
				t := (lo + hi) / 2
				if d, _ := body.at(add3(o, scale3(sub3(q, o), t))); d >= clearance {
					lo = t
				} else {
					hi = t
				}
			}
			pos[v] = add3(o, scale3(sub3(q, o), lo))
		}
		for v := range mp.world {
			q := pos[w[v]]
			if q == mp.world[v] {
				continue
			}
			mp.world[v] = q
			m.Positions[v] = inv.TransformPoint(v32(q))
			movedV[v] = true
			n++
		}
		if n == 0 {
			continue
		}
		smoothClothNormals(mp)
		moved += n
		if wc, ok := r.whites[pi]; ok {
			sp := clothSplit{pi: pi, mat: garment.Material{Name: "ClothWhite", Color: wc, Alpha: 1, Outline: 1}}
			for ti, t := range tris {
				if !inSplit[ti] && (movedV[t[0]] || movedV[t[1]] || movedV[t[2]]) {
					sp.tris = append(sp.tris, ti)
					sp.uv = append(sp.uv, [3][2]float32{})
				}
			}
			r.splits = append(r.splits, sp)
		}
	}
	return moved
}

// broochAt is the centre and size of the outfit's brooch shell, false without one.
func broochAt(pieces []garment.Piece) ([3]float64, float64, bool) {
	for _, pc := range pieces {
		for _, pt := range pc.Parts {
			if pt.Name != "Shell" {
				continue
			}
			lo, hi := [3]float64{1e9, 1e9, 1e9}, [3]float64{-1e9, -1e9, -1e9}
			for _, p := range pt.Mesh.Pos {
				for k := range 3 {
					lo[k], hi[k] = math.Min(lo[k], p[k]), math.Max(hi[k], p[k])
				}
			}
			return scale3(add3(lo, hi), 0.5), math.Max(hi[0]-lo[0], hi[1]-lo[1]) / 2, true
		}
	}
	return [3]float64{}, 0, false
}

// blobArea is the area below which a separate piece of the model's skin lying on its clothing is not skin but a trinket the segmentation took for it, such as a pearl on a cuff, whose texture reads as a tan stain.
const blobArea = 0.003

// Pieces of skin up to seamArea between seamBelow under the neckline and seamAbove over it are the model's own neck and chest left in the collar's opening, which the body's neck replaces: they show as peach shards along the collar.
const (
	seamArea  = 0.01
	seamBelow = 0.1
	seamAbove = 0.06
)

// pearlsFromBlobs turns the small separate pieces of skin the body leaves between hips and neckline, lying on the clothing, into pearls: each piece goes and a pearl the size of a cuff's or a button's takes its place, on the bone most of it was weighted to, standing off the clothing as far as the piece did. Pieces about the neckline, up to seamArea, are slivers of the seam between the collar and the neck, and those where pieces, the buttons, already stand go too, without a pearl. It returns the pearls as one piece.
func pearlsFromBlobs(parts []mvPart, replaced, kept [][]bool, hips, neckline float64, pearl [3]float64, pieces []garment.Piece) garment.Piece {
	out := garment.Piece{Name: "pearls"}
	// A library piece already there, such as a button, stands for the blob.
	var taken [][3]float64
	for _, pc := range pieces {
		if pc.Name != garment.PieceButtons {
			continue
		}
		for _, pt := range pc.Parts {
			var c [3]float64
			for _, p := range pt.Mesh.Pos {
				c = add3(c, scale3(p, 1/float64(len(pt.Mesh.Pos))))
			}
			taken = append(taken, c)
		}
	}
	for pi, mp := range parts {
		if mp.kind != "skin" {
			continue
		}
		ps := mp.d.Parts[mp.pi].Skin
		tris := clothTris(&mp)
		w := weldPoints(mp.world)
		u := newIntUnionFind(len(w))
		for _, t := range tris {
			u.join(w[t[0]], w[t[1]])
			u.join(w[t[1]], w[t[2]])
		}
		type blob struct {
			area, alive float64
			c           [3]float64
			lo, hi      [3]float64
			tris        []int
			bones       map[uint16]float64
		}
		bs := map[int]*blob{}
		for ti, t := range tris {
			r := u.find(w[t[0]])
			b := bs[r]
			if b == nil {
				b = &blob{lo: [3]float64{1e9, 1e9, 1e9}, hi: [3]float64{-1e9, -1e9, -1e9}, bones: map[uint16]float64{}}
				bs[r] = b
			}
			a := triArea3(mp.world[t[0]], mp.world[t[1]], mp.world[t[2]])
			b.area += a
			if replaced[pi] == nil || !replaced[pi][ti] {
				b.alive += a
			}
			b.tris = append(b.tris, ti)
			for _, v := range t {
				b.c = add3(b.c, scale3(mp.world[v], a/3))
				for k := range 3 {
					b.lo[k], b.hi[k] = math.Min(b.lo[k], mp.world[v][k]), math.Max(b.hi[k], mp.world[v][k])
				}
				if ps != nil && v < len(ps.Weights) {
					wv := [4]float32{ps.Weights[v].X, ps.Weights[v].Y, ps.Weights[v].Z, ps.Weights[v].W}
					for k := range 4 {
						b.bones[ps.Joints[v][k]] += float64(wv[k]) * a
					}
				}
			}
		}
		for _, b := range bs {
			c := scale3(b.c, 1/math.Max(b.area, 1e-12))
			seam := c[1] > neckline-seamBelow && c[1] < neckline+seamAbove && b.area < seamArea
			if (b.area >= blobArea && !seam) || b.alive < 0.5*b.area || c[1] < hips || c[1] > neckline+seamAbove {
				continue
			}
			if replaced[pi] == nil {
				replaced[pi] = make([]bool, len(tris))
			}
			for _, ti := range b.tris {
				replaced[pi][ti] = true
				if kept[pi] != nil {
					kept[pi][ti] = false
				}
			}
			if seam || slices.ContainsFunc(taken, func(q [3]float64) bool { return math.Hypot(q[0]-c[0], q[1]-c[1]) < 0.025 }) {
				continue
			}
			bone, bw := uint16(0), -1.0
			for j, x := range b.bones {
				if x > bw || (x == bw && j < bone) {
					bone, bw = j, x
				}
			}
			if int(bone) >= len(mp.d.Skin.Joints) || mp.d.Skin.Joints[bone] == nil {
				continue
			}
			ext := math.Max(b.hi[0]-b.lo[0], math.Max(b.hi[1]-b.lo[1], b.hi[2]-b.lo[2]))
			r := math.Min(0.0075, math.Max(0.005, 0.35*ext))
			// The pearl's centre where the piece's was, at its outside.
			out.Parts = append(out.Parts, garment.Pearl(fmt.Sprintf("Pearl%d", len(out.Parts)), c, r, mp.d.Skin.Joints[bone].Name, pearl))
		}
	}
	return out
}

// subdivide adds triangle ti, corners t of part p, to the piece split sp.sub times along each edge: positions, normals and weights blended across it, the UV of each new corner from sp.uvAt.
func (piece *meshPiece) subdivide(mp mvPart, p *scenemodel.Part, wm math3d.Mat4, t [3]int, ti int, sp clothSplit) {
	n := sp.sub
	type corner struct {
		pos, nrm [3]float64
		w        map[uint16]float64
	}
	var cs [3]corner
	for j, v := range t {
		cs[j].pos = mp.world[v]
		if v < len(p.Mesh.Normals) {
			if q, ok := normalToWorld(wm, p.Mesh.Normals[v]); ok {
				cs[j].nrm = [3]float64{float64(q.X), float64(q.Y), float64(q.Z)}
			}
		}
		cs[j].w = map[uint16]float64{}
		if p.Skin != nil && v < len(p.Skin.Joints) {
			ws := p.Skin.Weights[v]
			for k, x := range [4]float32{ws.X, ws.Y, ws.Z, ws.W} {
				if x > 0 {
					cs[j].w[p.Skin.Joints[v][k]] += float64(x)
				}
			}
		}
	}
	at := func(i, j int) {
		b := [3]float64{float64(n-i-j) / float64(n), float64(i) / float64(n), float64(j) / float64(n)}
		var pos, nrm [3]float64
		w := map[uint16]float64{}
		for k := range 3 {
			pos = add3(pos, scale3(cs[k].pos, b[k]))
			nrm = add3(nrm, scale3(cs[k].nrm, b[k]))
			for jt, x := range cs[k].w {
				w[jt] += x * b[k]
			}
		}
		if l := vec3Len(nrm); l > 0 {
			nrm = scale3(nrm, 1/l)
		}
		piece.pos = append(piece.pos, pos)
		piece.nrm = append(piece.nrm, nrm)
		piece.uv = append(piece.uv, sp.uvAt(ti, pos))
		if len(w) == 0 {
			piece.joints = append(piece.joints, [4]uint16{})
			piece.weights = append(piece.weights, math3d.Vec4{X: 1})
			return
		}
		js, ws := top4Joints(w)
		piece.joints = append(piece.joints, js)
		piece.weights = append(piece.weights, ws)
	}
	for i := 0; i < n; i++ {
		for j := 0; i+j < n; j++ {
			at(i, j)
			at(i+1, j)
			at(i, j+1)
			if i+j+1 < n {
				at(i+1, j)
				at(i+1, j+1)
				at(i, j+1)
			}
		}
	}
}
