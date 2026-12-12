package scene

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"

	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/scenemodel"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
)

// WorldMesh is the triangles an object draws at the current pose, in world space, with vertices welded by position unless a caller requests the original cloth topology.
type WorldMesh struct {
	Object string
	Verts  [][3]float64
	Tris   [][3]int32
}

// worldMeshBuilder welds the triangles of one or more drawables into a WorldMesh.
type worldMeshBuilder struct {
	m     WorldMesh
	index map[quantVert]int32
}

func (b *worldMeshBuilder) add(d *scenemodel.Drawable) {
	if b.index == nil {
		b.index = make(map[quantVert]int32)
	}
	intern := func(p math3d.Vec3) int32 {
		k := quantizeWorld(p)
		if i, ok := b.index[k]; ok {
			return i
		}
		i := int32(len(b.m.Verts))
		b.index[k] = i
		b.m.Verts = append(b.m.Verts, [3]float64{float64(p.X), float64(p.Y), float64(p.Z)})
		return i
	}
	var jm []math3d.Mat4
	for pi := range d.Parts {
		mesh := d.Parts[pi].Mesh
		world := partWorldPositions(d, pi, &jm)
		n := len(world) / 3
		if len(mesh.Indices) >= 3 {
			n = len(mesh.Indices) / 3
		}
		for t := range n {
			i0, i1, i2 := t*3, t*3+1, t*3+2
			if len(mesh.Indices) >= 3 {
				i0, i1, i2 = int(mesh.Indices[t*3]), int(mesh.Indices[t*3+1]), int(mesh.Indices[t*3+2])
			}
			if i0 >= len(world) || i1 >= len(world) || i2 >= len(world) {
				continue
			}
			v0, v1, v2 := intern(world[i0]), intern(world[i1]), intern(world[i2])
			if v0 == v1 || v1 == v2 || v2 == v0 {
				continue
			}
			b.m.Tris = append(b.m.Tris, [3]int32{v0, v1, v2})
		}
	}
}

// WorldMeshes returns one WorldMesh per visible object that draws triangles, owned as AnalyzeTopology owns them (the drawable's object, else its node's name), in the order the scene first draws each.
func WorldMeshes(s *Scene) []WorldMesh {
	return worldMeshes(s, "")
}

// ClothWorldMesh preserves the original grid indices, including collapsed faces. Position welding would make the reported face IDs change during playback.
func ClothWorldMesh(c *scenemodel.Cloth) WorldMesh {
	d := c.Drawable
	if d == nil || d.Node == nil || !nodeChainVisible(d.Node) || len(d.Parts) != 1 {
		return WorldMesh{}
	}
	var joints []math3d.Mat4
	positions := partWorldPositions(d, 0, &joints)
	indices := d.Parts[0].Mesh.Indices
	m := WorldMesh{Object: c.Object, Verts: make([][3]float64, len(positions)), Tris: make([][3]int32, len(indices)/3)}
	for i, v := range positions {
		m.Verts[i] = [3]float64{float64(v.X), float64(v.Y), float64(v.Z)}
	}
	for i := range m.Tris {
		m.Tris[i] = [3]int32{int32(indices[3*i]), int32(indices[3*i+1]), int32(indices[3*i+2])}
	}
	return m
}

// ObjectWorldMesh evaluates just one visible object's triangles, excluding separately owned children.
func ObjectWorldMesh(s *Scene, id string) WorldMesh {
	if id != "" {
		if meshes := worldMeshes(s, id); len(meshes) > 0 {
			return meshes[0]
		}
	}
	return WorldMesh{}
}

func worldMeshes(s *Scene, only string) []WorldMesh {
	if s == nil || s.Built == nil {
		return nil
	}
	var order []string
	byObj := make(map[string]*worldMeshBuilder)
	for _, d := range s.Built.Drawables {
		if d == nil || d.Node == nil || !nodeChainVisible(d.Node) {
			continue
		}
		id := d.Object
		if id == "" {
			id = d.Node.Name
		}
		if id == "" || (only != "" && id != only) {
			continue
		}
		b := byObj[id]
		if b == nil {
			b = &worldMeshBuilder{m: WorldMesh{Object: id}}
			byObj[id] = b
			order = append(order, id)
		}
		b.add(d)
	}
	out := make([]WorldMesh, 0, len(order))
	for _, id := range order {
		if m := byObj[id].m; len(m.Tris) > 0 {
			out = append(out, m)
		}
	}
	return out
}

// SubtreeMesh returns the visible triangles of object id and every object under it, and the object's world position, which stands in for an empty pivot that draws nothing.
func SubtreeMesh(s *Scene, id string) (WorldMesh, Vec, error) {
	if s == nil || s.Built == nil {
		return WorldMesh{}, Vec{}, fmt.Errorf("scene is not built")
	}
	root := s.Built.Objects[id]
	if root == nil {
		return WorldMesh{}, Vec{}, fmt.Errorf("unknown object id %q", id)
	}
	b := worldMeshBuilder{m: WorldMesh{Object: id}}
	for _, d := range s.Built.Drawables {
		if d != nil && d.Node != nil && nodeChainVisible(d.Node) && isDescendantOrSelf(d.Node, root) {
			b.add(d)
		}
	}
	p := root.WorldTransform().Pos
	return b.m, Vec{float64(p.X), float64(p.Y), float64(p.Z)}, nil
}

// LoadMeshTriangles loads the standalone model at path (.stl, .obj, .glb or .gltf) in its format's default frame (see MeshFrame) and returns the triangles of every visible object, in world metres with +Y up, welded by position as WorldMeshes welds them. It is the mesh loader of CAD mesh parts. Every coordinate is rounded to the power of ten nearest a millionth of the model's size, which removes the float32 noise of the frame's rotation and scale (an STL corner at 20 mm otherwise arrives as 0.020000003 m and its floor at 2e-9 m), so the CAD booleans meet the exact coincidences a file with round coordinates has instead of near misses they cannot resolve.
func LoadMeshTriangles(modelPath string) ([][3]float64, [][3]int32, error) {
	abs, err := filepath.Abs(modelPath)
	if err != nil {
		return nil, nil, err
	}
	return LoadMeshTrianglesFS(os.DirFS(filepath.Dir(abs)), filepath.Base(abs))
}

// LoadMeshTrianglesFS is LoadMeshTriangles reading the standalone model name from fsys.
func LoadMeshTrianglesFS(fsys fs.FS, name string) ([][3]float64, [][3]int32, error) {
	sc, ds, err := LoadModelFS(fsys, name, ImportOptions{})
	if err != nil {
		return nil, nil, err
	}
	for _, d := range ds {
		if d.Severity == diag.Error {
			return nil, nil, errors.New(d.Message)
		}
	}
	var verts [][3]float64
	var tris [][3]int32
	for _, m := range WorldMeshes(sc) {
		base := int32(len(verts))
		verts = append(verts, m.Verts...)
		for _, t := range m.Tris {
			tris = append(tris, [3]int32{t[0] + base, t[1] + base, t[2] + base})
		}
	}
	if len(tris) == 0 {
		return nil, nil, fmt.Errorf("%s has no visible triangles", path.Base(filepath.ToSlash(name)))
	}
	lo, hi := verts[0], verts[0]
	for _, v := range verts {
		for k := range 3 {
			lo[k], hi[k] = min(lo[k], v[k]), max(hi[k], v[k])
		}
	}
	size := math.Sqrt((hi[0]-lo[0])*(hi[0]-lo[0]) + (hi[1]-lo[1])*(hi[1]-lo[1]) + (hi[2]-lo[2])*(hi[2]-lo[2]))
	if size > 0 {
		// Dividing by the inverse, a whole number for any grid up to 1 m, gives the double nearest the rounded decimal.
		inv := math.Pow(10, -math.Round(math.Log10(1e-6*size)))
		for i := range verts {
			for k := range 3 {
				verts[i][k] = math.Round(verts[i][k]*inv) / inv
			}
		}
	}
	return verts, tris, nil
}
