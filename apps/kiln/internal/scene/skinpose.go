package scene

import (
	"fmt"

	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/scenemodel"
)

// SkinPose is one skin of the built scene with the geometry it deforms, which Update refreshes to the current pose, for kiln check's per-frame skin checks.
type SkinPose struct {
	// Object is the scene object the skin deforms.
	Object string
	// Joints are the skin's joints with their ids and parents, in skin order.
	Joints []SkinJoint
	// JointPos and JointRot are each joint's world position and rotation at the pose of the last Update.
	JointPos []math3d.Vec3
	JointRot []math3d.Quat
	// Surfaces are the skinned parts the skin deforms, in draw order.
	Surfaces []*SkinSurface

	skin *scenemodel.Skin
}

// SkinSurface is one skinned part: its triangles, each vertex's four joints and normalised weights, and its world vertices at the pose of the last Update.
type SkinSurface struct {
	// Name is the drawable's node name, with "#<part>" when the drawable has several parts.
	Name    string
	Tris    [][3]int32
	Joints  [][4]uint16
	Weights [][4]float32
	Verts   [][3]float64

	d  *scenemodel.Drawable
	pi int
}

// SkinPoses returns every skin of s that deforms at least one skinned part, posed at the current pose.
func SkinPoses(s *Scene) []*SkinPose {
	if s == nil || s.Built == nil {
		return nil
	}
	var out []*SkinPose
	for _, r := range sceneSkins(s.Built) {
		p := &SkinPose{Object: r.object, Joints: s.skinJoints(r), skin: r.skin}
		for _, d := range r.draws {
			if d.Node == nil || !nodeChainVisible(d.Node) {
				continue
			}
			for pi := range d.Parts {
				if !skinnedPart(d, pi) {
					continue
				}
				part := &d.Parts[pi]
				name := d.Node.Name
				if len(d.Parts) > 1 {
					name = fmt.Sprintf("%s#%d", name, pi)
				}
				sf := &SkinSurface{Name: name, d: d, pi: pi, Joints: part.Skin.Joints, Weights: make([][4]float32, len(part.Skin.Weights))}
				for v, w := range part.Skin.Weights {
					n := render3d.NormalizeSkinWeights(w)
					sf.Weights[v] = [4]float32{n.X, n.Y, n.Z, n.W}
				}
				nv := len(part.Mesh.Positions)
				if idx := part.Mesh.Indices; len(idx) >= 3 {
					for t := 0; t+2 < len(idx); t += 3 {
						a, b, c := int32(idx[t]), int32(idx[t+1]), int32(idx[t+2])
						if int(a) < nv && int(b) < nv && int(c) < nv && a != b && b != c && c != a {
							sf.Tris = append(sf.Tris, [3]int32{a, b, c})
						}
					}
				} else {
					for t := 0; t+2 < nv; t += 3 {
						sf.Tris = append(sf.Tris, [3]int32{int32(t), int32(t + 1), int32(t + 2)})
					}
				}
				if len(sf.Tris) > 0 {
					p.Surfaces = append(p.Surfaces, sf)
				}
			}
		}
		if len(p.Surfaces) > 0 {
			p.Update()
			out = append(out, p)
		}
	}
	return out
}

// Update poses the joints and surfaces of p at the scene's current pose.
func (p *SkinPose) Update() {
	p.JointPos = p.JointPos[:0]
	p.JointRot = p.JointRot[:0]
	for _, j := range p.skin.Joints {
		var t math3d.Transform
		t.Rot = math3d.QuatIdentity()
		if j != nil {
			t = j.WorldTransform()
		}
		p.JointPos = append(p.JointPos, t.Pos)
		p.JointRot = append(p.JointRot, t.Rot)
	}
	jms := map[*scenemodel.Drawable]*[]math3d.Mat4{}
	for _, sf := range p.Surfaces {
		jm := jms[sf.d]
		if jm == nil {
			jm = new([]math3d.Mat4)
			jms[sf.d] = jm
		}
		world := partWorldPositions(sf.d, sf.pi, jm)
		sf.Verts = sf.Verts[:0]
		for _, w := range world {
			sf.Verts = append(sf.Verts, [3]float64{float64(w.X), float64(w.Y), float64(w.Z)})
		}
	}
}

// JointMatrix returns joint i's world matrix at the scene's current pose, scale included, the identity for a missing joint.
func (p *SkinPose) JointMatrix(i int) math3d.Mat4 {
	if i < 0 || i >= len(p.skin.Joints) || p.skin.Joints[i] == nil {
		return math3d.Mat4Identity()
	}
	return p.skin.Joints[i].WorldMatrix()
}
