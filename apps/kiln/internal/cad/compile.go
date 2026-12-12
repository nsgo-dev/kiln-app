package cad

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/resource"
	"github.com/nsgo-dev/game/pkg/scenemodel"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
)

// DefaultMaterialName is the name assigned when a part specifies no material.
const DefaultMaterialName = "default"

// CompiledMaterial is a validated PBR material ready for glTF export.
type CompiledMaterial struct {
	Name     string
	Material scenemodel.Material
}

// CompiledPart is one watertight solid part in metres (world space).
type CompiledPart struct {
	Name     string
	Material string
	Mesh     *PolyMesh
	Bounds   BBox
	Topology TopologyReport
	Span     Span
}

// CompiledAssembly is the complete compiled output of a *.cad.yaml document.
type CompiledAssembly struct {
	Name        string
	Units       string
	UnitScale   float64
	Materials   []CompiledMaterial
	MaterialMap map[string]CompiledMaterial
	Parts       []CompiledPart
	Bounds      BBox
	Volume      float64
	SurfaceArea float64
	Triangles   int
	Vertices    int
	Watertight  bool
}

const maxTemplateDepth = 16

// MeshLoader reads the model file at path and returns its triangles in metres in kiln's +Y-up frame.
type MeshLoader func(path string) (verts [][3]float64, tris [][3]int32, err error)

// CompileOptions supplies what compiling needs from outside the CAD kernel.
type CompileOptions struct {
	// LoadMesh reads the file of every mesh part; without it a mesh part is an error.
	LoadMesh MeshLoader
	// Context, when non-nil, stops CAD compilation promptly when cancelled.
	Context context.Context
}

// Compile compiles doc without a mesh loader; see CompileWith.
func Compile(doc *Doc) (*CompiledAssembly, []diag.Diagnostic) {
	return CompileWith(doc, CompileOptions{})
}

// CompileWith evaluates parameters, expands templates/groups/patterns, resolves
// relational placement (on/align), converts units to metres, and validates
// watertight manifold topology on every part.
func CompileWith(doc *Doc, opts CompileOptions) (*CompiledAssembly, []diag.Diagnostic) {
	if doc == nil {
		return nil, []diag.Diagnostic{{
			Severity: diag.Error,
			Code:     diag.CodeSchema,
			Stage:    diag.StageCAD,
			Message:  "nil CAD document",
		}}
	}

	c := &compiler{
		doc:       doc,
		templates: make(map[string]TemplateDecl, len(doc.Templates)),
		matMap:    make(map[string]CompiledMaterial),
		vars:      make(map[string]float64),
		zUp:       doc.ZUp,
		opts:      opts,
	}

	unitScale, ok := UnitScale(doc.Units)
	if !ok {
		c.err(diag.CodeSchema, Span{Line: 1, Col: 1}, "units", "", fmt.Sprintf("unknown units %q", doc.Units), "use m, mm, cm or in")
		return nil, c.sortedDiags()
	}

	// Default material.
	defMat := CompiledMaterial{
		Name: DefaultMaterialName,
		Material: scenemodel.Material{
			BaseColor: math3d.Vec4{X: 0.65, Y: 0.68, Z: 0.72, W: 1},
			Roughness: 0.45,
			Metallic:  0.1,
		},
	}
	c.materials = append(c.materials, defMat)
	c.matMap[DefaultMaterialName] = defMat

	// Compile declared materials.
	for _, md := range doc.Materials {
		cm, ok := c.compileMaterial(md)
		if !ok {
			continue
		}
		if md.Name == DefaultMaterialName {
			c.materials[0] = cm
			c.matMap[DefaultMaterialName] = cm
		} else {
			c.materials = append(c.materials, cm)
			c.matMap[md.Name] = cm
		}
	}

	// Register templates.
	for _, td := range doc.Templates {
		c.templates[td.Name] = td
	}

	// Evaluate top-level params in declaration order.
	for _, pd := range doc.Params {
		v, err := EvalExpr(pd.Expr.Raw, c.vars)
		if err != nil {
			c.err(diag.CodeCADExpr, pd.Expr.Span, "params."+pd.Name, "", fmt.Sprintf("parameter %q: %v", pd.Name, err), "")
			continue
		}
		c.vars[pd.Name] = v
	}

	if diag.HasErrors(c.diags) {
		return nil, c.sortedDiags()
	}

	// Build parts in document units.
	scope := make(map[string]BBox)
	built := c.buildPartList(doc.Parts, c.vars, scope, "", DefaultMaterialName, 0)
	if c.cancelled() {
		return nil, nil
	}
	if diag.HasErrors(c.diags) {
		return nil, c.sortedDiags()
	}

	// Convert all parts to metres and verify watertight manifold topology.
	scaleMat := Mat4Scale(Vec3{unitScale, unitScale, unitScale})
	asm := &CompiledAssembly{
		Name:        doc.Name,
		Units:       doc.Units,
		UnitScale:   unitScale,
		Materials:   c.materials,
		MaterialMap: c.matMap,
		Bounds:      EmptyBBox(),
		Watertight:  len(built) > 0,
	}
	if asm.Units == "" {
		asm.Units = "m"
	}

	for _, bp := range built {
		if c.cancelled() {
			return nil, nil
		}
		if unitScale != 1.0 {
			bp.Mesh.Transform(scaleMat)
		}
		bp.Mesh.SetDefaultMaterial(bp.Material)
		bp.Bounds = bp.Mesh.Bounds()
		bp.Topology = bp.Mesh.CheckTopology()
		if !bp.Topology.Watertight || bp.Topology.NonManifoldEdges > 0 || bp.Topology.BoundaryEdges > 0 {
			asm.Watertight = false
			c.err(diag.CodeCADNonManifold, bp.Span, "parts", bp.Name,
				fmt.Sprintf("part %q is not watertight/manifold (boundary=%d, nonManifold=%d, orientErr=%d)",
					bp.Name, bp.Topology.BoundaryEdges, bp.Topology.NonManifoldEdges, bp.Topology.OrientationErrors),
				"check profile orientation, non-zero dimensions, and non-self-intersecting geometry")
		} else if n, at := bp.Mesh.SelfIntersections(); n > 0 {
			// A watertight mesh that crosses itself bounds no solid: slicers, STEP readers and volume all misread it.
			asm.Watertight = false
			at = at.Scale(1 / unitScale)
			c.err(diag.CodeCADGeometry, bp.Span, "parts", bp.Name,
				fmt.Sprintf("part %q passes through itself near [%.4g, %.4g, %.4g] %s (%d crossing triangle pairs), so it bounds no solid", bp.Name, at.X, at.Y, at.Z, cmp.Or(doc.Units, "m"), n),
				"check the primitive's dimensions, such as a sweep whose radius is wider than its path's bend")
		}
		asm.Parts = append(asm.Parts, bp)
		asm.Bounds.ExpandBox(bp.Bounds)
		asm.Volume += bp.Topology.Volume
		asm.SurfaceArea += bp.Topology.SurfaceArea
		asm.Triangles += bp.Topology.Triangles
		asm.Vertices += bp.Topology.Vertices
	}

	return asm, c.sortedDiags()
}

type compiler struct {
	doc       *Doc
	templates map[string]TemplateDecl
	materials []CompiledMaterial
	matMap    map[string]CompiledMaterial
	vars      map[string]float64
	diags     []diag.Diagnostic
	anonSeq   int
	// zUp reads the file's coordinates with +Z up (frame.go).
	zUp  bool
	opts CompileOptions
}

func (c *compiler) cancelled() bool {
	return c.opts.Context != nil && c.opts.Context.Err() != nil
}

func (c *compiler) nextAnon(prefix string) string {
	c.anonSeq++
	return fmt.Sprintf("%s_%d", prefix, c.anonSeq)
}

func (c *compiler) err(code string, sp Span, field, obj, msg, fix string) {
	c.diags = append(c.diags, diag.Diagnostic{
		Severity: diag.Error,
		Code:     code,
		Stage:    diag.StageCAD,
		File:     c.doc.File,
		Line:     sp.Line,
		Column:   sp.Col,
		Field:    field,
		Object:   obj,
		Message:  msg,
		Fix:      fix,
	})
}

func (c *compiler) warn(code string, sp Span, field, obj, msg, fix string) {
	c.err(code, sp, field, obj, msg, fix)
	c.diags[len(c.diags)-1].Severity = diag.Warning
}

func (c *compiler) sortedDiags() []diag.Diagnostic {
	if len(c.diags) == 0 {
		return nil
	}
	diag.Sort(c.diags)
	return c.diags
}

func (c *compiler) eval(e Expr, vars map[string]float64, field, obj string) (float64, bool) {
	v, err := EvalExpr(e.Raw, vars)
	if err != nil {
		c.err(diag.CodeCADExpr, e.Span, field, obj, err.Error(), "")
		return 0, false
	}
	return v, true
}

func (c *compiler) evalOpt(e Expr, def float64, vars map[string]float64, field, obj string) (float64, bool) {
	if !e.Set {
		return def, true
	}
	return c.eval(e, vars, field, obj)
}

func (c *compiler) evalIntOpt(e Expr, def int, vars map[string]float64, field, obj string) (int, bool) {
	if !e.Set {
		return def, true
	}
	v, ok := c.eval(e, vars, field, obj)
	if !ok {
		return 0, false
	}
	return int(math.Round(v)), true
}

func (c *compiler) evalVec3(ve Vec3Expr, vars map[string]float64, field, obj string) (Vec3, bool) {
	x, okX := c.eval(ve.X, vars, field, obj)
	y, okY := c.eval(ve.Y, vars, field, obj)
	z, okZ := c.eval(ve.Z, vars, field, obj)
	return Vec3{x, y, z}, okX && okY && okZ
}

func (c *compiler) evalVec2Slice(es []Vec2Expr, vars map[string]float64, field, obj string) ([]Vec2, bool) {
	out := make([]Vec2, 0, len(es))
	okAll := true
	for _, p := range es {
		x, okX := c.eval(p.X, vars, field, obj)
		y, okY := c.eval(p.Y, vars, field, obj)
		if !okX || !okY {
			okAll = false
			continue
		}
		out = append(out, Vec2{x, y})
	}
	return out, okAll
}

func (c *compiler) evalVec3Slice(es []Vec3Expr, vars map[string]float64, field, obj string) ([]Vec3, bool) {
	out := make([]Vec3, 0, len(es))
	okAll := true
	for _, p := range es {
		v, ok := c.evalVec3(p, vars, field, obj)
		if !ok {
			okAll = false
			continue
		}
		out = append(out, v)
	}
	return out, okAll
}

func (c *compiler) buildPartList(decls []PartDecl, vars map[string]float64, scope map[string]BBox, namePrefix, inheritedMat string, depth int) []CompiledPart {
	var out []CompiledPart
	for _, pd := range decls {
		parts := c.buildPart(pd, vars, scope, namePrefix, inheritedMat, depth)
		if len(parts) == 0 {
			continue
		}
		// Register the local name's combined BBox in scope for subsequent parts' on/align.
		if pd.Name != "" {
			bb := EmptyBBox()
			for _, p := range parts {
				bb.ExpandBox(p.Mesh.Bounds())
			}
			scope[pd.Name] = bb
			if namePrefix != "" {
				scope[namePrefix+"."+pd.Name] = bb
			}
		}
		out = append(out, parts...)
	}
	return out
}

func (c *compiler) buildPart(pd PartDecl, vars map[string]float64, scope map[string]BBox, namePrefix, inheritedMat string, depth int) []CompiledPart {
	if c.cancelled() {
		return nil
	}
	localName := pd.Name
	if localName == "" {
		base := pd.Primitive
		if base == "" {
			base = pd.Use
		}
		if base == "" {
			base = "group"
		}
		localName = c.nextAnon(base)
	}
	fullName := localName
	if namePrefix != "" {
		fullName = namePrefix + "." + localName
	}

	matName := inheritedMat
	if pd.Material != "" {
		if _, ok := c.matMap[pd.Material]; !ok {
			c.err(diag.CodeCADRef, pd.Span, "material", fullName, fmt.Sprintf("unknown material %q", pd.Material), "declare it under top-level materials:")
			return nil
		}
		matName = pd.Material
	}

	var items []CompiledPart
	switch {
	case pd.Primitive != "":
		mesh, ok := c.buildPrimitive(pd, vars, fullName)
		if !ok {
			return nil
		}
		items = []CompiledPart{{
			Name:     fullName,
			Material: matName,
			Mesh:     mesh,
			Span:     pd.Span,
		}}

	case pd.Use != "":
		if depth >= maxTemplateDepth {
			c.err(diag.CodeCADRef, pd.Span, "use", fullName, fmt.Sprintf("template expansion exceeded max depth (%d) for %q", maxTemplateDepth, pd.Use), "remove circular template references")
			return nil
		}
		tmpl, ok := c.templates[pd.Use]
		if !ok {
			c.err(diag.CodeCADRef, pd.Span, "use", fullName, fmt.Sprintf("unknown template %q", pd.Use), "declare it under top-level templates:")
			return nil
		}
		childVars := make(map[string]float64, len(vars)+len(tmpl.Params)+len(pd.With))
		for k, v := range vars {
			childVars[k] = v
		}
		// Evaluate template default params first, then override with caller's `with:`.
		withOverride := make(map[string]ParamDecl, len(pd.With))
		for _, w := range pd.With {
			withOverride[w.Name] = w
		}
		for _, tp := range tmpl.Params {
			if ov, has := withOverride[tp.Name]; has {
				v, ok := c.eval(ov.Expr, vars, "with."+ov.Name, fullName)
				if !ok {
					return nil
				}
				childVars[tp.Name] = v
				delete(withOverride, tp.Name)
			} else {
				v, ok := c.eval(tp.Expr, childVars, "templates."+tmpl.Name+".params."+tp.Name, fullName)
				if !ok {
					return nil
				}
				childVars[tp.Name] = v
			}
		}
		// Any additional `with:` params not declared as defaults in template.
		for _, w := range pd.With {
			if _, remaining := withOverride[w.Name]; !remaining {
				continue
			}
			v, ok := c.eval(w.Expr, vars, "with."+w.Name, fullName)
			if !ok {
				return nil
			}
			childVars[w.Name] = v
		}
		childScope := make(map[string]BBox)
		items = c.buildPartList(tmpl.Parts, childVars, childScope, fullName, matName, depth+1)

	case len(pd.Parts) > 0:
		childScope := make(map[string]BBox)
		items = c.buildPartList(pd.Parts, vars, childScope, fullName, matName, depth+1)
	}

	if len(items) == 0 {
		return nil
	}

	// 0. Apply sequential hard-surface modifiers and manifold booleans in local part space, up to the first op in the world frame.
	localOps, worldOps := pd.Ops, []OpDecl(nil)
	if k := slices.IndexFunc(pd.Ops, func(o OpDecl) bool { return o.World }); k >= 0 {
		localOps, worldOps = pd.Ops[:k], pd.Ops[k:]
	}
	if len(localOps) > 0 {
		if !c.applyOps(items, localOps, 0, vars, scope, matName, fullName, depth) {
			return nil
		}
	}

	// 1. Apply local transforms: scale -> mirror -> rot/rotDeg -> move/pos.
	if !c.applyTransforms(items, pd, vars, fullName) {
		return nil
	}

	// 2. Apply relational placement: `on` and `align`.
	if pd.On.Set {
		if !c.applyOn(items, pd.On, vars, scope, fullName) {
			return nil
		}
	}
	if pd.Align.Set {
		if !c.applyAlign(items, pd.Align, vars, scope, fullName) {
			return nil
		}
	}

	// 3. Ops in the world frame run on the placed part, before it is repeated.
	if len(worldOps) > 0 {
		if !c.applyOps(items, worldOps, len(localOps), vars, scope, matName, fullName, depth) {
			return nil
		}
	}

	// 4. Apply pattern expansion.
	if pd.Pattern.Set {
		expanded, ok := c.applyPattern(items, pd.Pattern, vars, fullName)
		if !ok {
			return nil
		}
		items = expanded
	}

	return items
}

func (c *compiler) buildPrimitive(pd PartDecl, vars map[string]float64, obj string) (*PolyMesh, bool) {
	kind := strings.ToLower(strings.TrimSpace(pd.Primitive))
	var (
		mesh *PolyMesh
		err  error
	)
	switch kind {
	case "box", "cube":
		var w, h, d float64
		if pd.Size.Set {
			sz, ok := c.evalVec3(pd.Size, vars, "size", obj)
			if !ok {
				return nil, false
			}
			sz = c.extent(sz)
			w, h, d = sz.X, sz.Y, sz.Z
		} else {
			var okW, okH, okD bool
			w, okW = c.evalOpt(pd.Width, 1, vars, "width", obj)
			h, okH = c.evalOpt(pd.Height, 1, vars, "height", obj)
			d, okD = c.evalOpt(pd.Depth, 1, vars, "depth", obj)
			if !okW || !okH || !okD {
				return nil, false
			}
		}
		mesh, err = Box(w, h, d)

	case "cylinder":
		r, okR := c.evalOpt(pd.Radius, 0.5, vars, "radius", obj)
		h, okH := c.evalOpt(pd.Height, 1.0, vars, "height", obj)
		segs, okS := c.evalIntOpt(pd.Segments, 32, vars, "segments", obj)
		if !okR || !okH || !okS {
			return nil, false
		}
		mesh, err = Cylinder(r, h, segs)

	case "cone", "frustum":
		rBotExpr := pd.RadiusBottom
		if !rBotExpr.Set {
			rBotExpr = pd.Radius
		}
		rBot, okB := c.evalOpt(rBotExpr, 0.5, vars, "radiusBottom", obj)
		rTop, okT := c.evalOpt(pd.RadiusTop, 0, vars, "radiusTop", obj)
		h, okH := c.evalOpt(pd.Height, 1.0, vars, "height", obj)
		segs, okS := c.evalIntOpt(pd.Segments, 32, vars, "segments", obj)
		if !okB || !okT || !okH || !okS {
			return nil, false
		}
		mesh, err = Cone(rBot, rTop, h, segs)

	case "sphere":
		r, okR := c.evalOpt(pd.Radius, 0.5, vars, "radius", obj)
		segs, okS := c.evalIntOpt(pd.Segments, 32, vars, "segments", obj)
		rings, okRi := c.evalIntOpt(pd.Rings, 16, vars, "rings", obj)
		if !okR || !okS || !okRi {
			return nil, false
		}
		mesh, err = Sphere(r, segs, rings)

	case "torus":
		maj, okMaj := c.evalOpt(pd.MajorRadius, 0.5, vars, "majorRadius", obj)
		min, okMin := c.evalOpt(pd.MinorRadius, 0.15, vars, "minorRadius", obj)
		majSegs, okMS := c.evalIntOpt(pd.MajorSegments, 32, vars, "majorSegments", obj)
		minSegs, okNS := c.evalIntOpt(pd.MinorSegments, 16, vars, "minorSegments", obj)
		if !okMaj || !okMin || !okMS || !okNS {
			return nil, false
		}
		mesh, err = Torus(maj, min, majSegs, minSegs)

	case "pipe", "tube":
		outR, okO := c.evalOpt(pd.OuterRadius, 0.5, vars, "outerRadius", obj)
		inR, okI := c.evalOpt(pd.InnerRadius, 0.3, vars, "innerRadius", obj)
		h, okH := c.evalOpt(pd.Height, 1.0, vars, "height", obj)
		segs, okS := c.evalIntOpt(pd.Segments, 32, vars, "segments", obj)
		if !okO || !okI || !okH || !okS {
			return nil, false
		}
		mesh, err = Pipe(outR, inR, h, segs)

	case "extrude2d":
		outer, okP := c.evalProfile(pd.Profile, true, vars, "profile", obj)
		h, okH := c.evalOpt(pd.Height, 1.0, vars, "height", obj)
		if !okP || !okH {
			return nil, false
		}
		var holes [][]Vec2
		for hi, hExpr := range pd.Holes {
			hp, ok := c.evalProfile(hExpr, true, vars, fmt.Sprintf("holes[%d]", hi), obj)
			if !ok {
				return nil, false
			}
			holes = append(holes, hp)
		}
		mesh, err = Extrude2D(outer, holes, h)

	case "revolve", "lathe":
		prof, okP := c.evalProfile(pd.Profile, false, vars, "profile", obj)
		segs, okS := c.evalIntOpt(pd.Segments, 32, vars, "segments", obj)
		if !okP || !okS {
			return nil, false
		}
		var ang float64
		if pd.Angle.Set {
			var ok bool
			ang, ok = c.eval(pd.Angle, vars, "angle", obj)
			if !ok {
				return nil, false
			}
		} else if pd.AngleDeg.Set {
			deg, ok := c.eval(pd.AngleDeg, vars, "angleDeg", obj)
			if !ok {
				return nil, false
			}
			ang = deg * math.Pi / 180.0
		}
		mesh, err = Revolve(prof, segs, ang)

	case "loft":
		var secs [][]Vec3
		for si, sExpr := range pd.Sections {
			pts, ok := c.evalVec3Slice(sExpr, vars, fmt.Sprintf("sections[%d]", si), obj)
			if !ok {
				return nil, false
			}
			for i := range pts {
				pts[i] = c.pt(pts[i])
			}
			secs = append(secs, pts)
		}
		mesh, err = Loft(secs, pd.Closed)

	case "sweep":
		prof, okP := c.evalProfile(pd.Profile, true, vars, "profile", obj)
		endSc, okES := c.evalOpt(pd.EndScale, 1.0, vars, "endScale", obj)
		if !okP || !okES {
			return nil, false
		}
		if !pd.Profile.Set {
			if !pd.Radius.Set {
				c.err(diag.CodeCADGeometry, pd.Span, "profile", obj, "sweep needs a profile or a radius", "give profile: [[x, y], ...] or radius: r for a circle")
				return nil, false
			}
			r, okR := c.eval(pd.Radius, vars, "radius", obj)
			segs, okS := c.evalIntOpt(pd.Segments, 16, vars, "segments", obj)
			if !okR || !okS {
				return nil, false
			}
			if r <= 0 || segs < 3 {
				c.err(diag.CodeCADGeometry, pd.Span, "radius", obj, fmt.Sprintf("a circular sweep profile needs a positive radius and at least 3 segments, got radius %g and %d segments", r, segs), "")
				return nil, false
			}
			for i := range segs {
				th := 2 * math.Pi * float64(i) / float64(segs)
				prof = append(prof, Vec2{r * math.Cos(th), r * math.Sin(th)})
			}
		} else if pd.Radius.Set {
			c.err(diag.CodeCADGeometry, pd.Radius.Span, "radius", obj, "sweep takes a profile or a radius, not both", "")
			return nil, false
		}
		closed := pd.Closed
		var path []Vec3
		if pd.PathCurve.Set {
			pts, full, ok := c.curvePoints(pd.PathCurve, vars, obj)
			if !ok {
				return nil, false
			}
			path, closed = pts, closed || full
		} else {
			pts, ok := c.evalVec3Slice(pd.Path, vars, "path", obj)
			if !ok {
				return nil, false
			}
			for i := range pts {
				pts[i] = c.pt(pts[i])
			}
			path = pts
		}
		var twist float64
		if pd.Twist.Set {
			var ok bool
			twist, ok = c.eval(pd.Twist, vars, "twist", obj)
			if !ok {
				return nil, false
			}
		} else if pd.TwistDeg.Set {
			deg, ok := c.eval(pd.TwistDeg, vars, "twistDeg", obj)
			if !ok {
				return nil, false
			}
			twist = deg * math.Pi / 180.0
		}
		opts := SweepOptions{EndScale: endSc, Twist: twist, Closed: closed}
		if pd.ProfileAxis.Set {
			axis, ok := c.evalVec3(pd.ProfileAxis, vars, "profileAxis", obj)
			if !ok {
				return nil, false
			}
			axis = c.pt(axis)
			opts.ProfileAxis = &axis
		}
		if len(pd.PathScales) > 0 {
			if pd.EndScale.Set {
				c.err(diag.CodeCADGeometry, pd.EndScale.Span, "endScale", obj, "sweep takes pathScales or endScale, not both", "")
				return nil, false
			}
			scales, ok := c.evalVec2Slice(pd.PathScales, vars, "pathScales", obj)
			if !ok {
				return nil, false
			}
			opts.PathScales = scales
		}
		if pd.Sag.Set {
			sag, ok := c.eval(pd.Sag, vars, "sag", obj)
			if !ok {
				return nil, false
			}
			if sag < 0 || math.IsNaN(sag) || math.IsInf(sag, 0) {
				c.err(diag.CodeCADGeometry, pd.Sag.Span, "sag", obj, "sag must be finite and nonnegative", "")
				return nil, false
			}
			if sag > 0 {
				if closed || pd.PathCurve.Set || len(path) != 2 || (path[0].X == path[1].X && path[0].Z == path[1].Z) || len(opts.PathScales) != 0 {
					c.err(diag.CodeCADGeometry, pd.Sag.Span, "sag", obj, "sag needs two horizontally separated endpoints on an open sweep without pathScales", "use endScale for taper")
					return nil, false
				}
				// Keep the support points exact and sample the midpoint even on sloping spans.
				const spans = 24
				a, b := path[0], path[1]
				path = make([]Vec3, spans+1)
				path[0], path[spans] = a, b
				for i := 1; i < spans; i++ {
					t := float64(i) / spans
					path[i] = a.Lerp(b, t)
					path[i].Y -= 4 * t * (1 - t) * sag
				}
			}
		}
		mesh, err = Sweep(prof, path, opts)

	case "gear":
		teeth, okTe := c.evalIntOpt(pd.Teeth, 12, vars, "teeth", obj)
		mod, okM := c.evalOpt(pd.Module, 0.02, vars, "module", obj)
		thickExpr := pd.Thickness
		if !thickExpr.Set {
			thickExpr = pd.Height
		}
		thick, okTh := c.evalOpt(thickExpr, 0.05, vars, "thickness", obj)
		bore, okB := c.evalOpt(pd.BoreRadius, 0, vars, "boreRadius", obj)
		boreSegs, okBS := c.evalIntOpt(pd.BoreSegments, 24, vars, "boreSegments", obj)
		if !okTe || !okM || !okTh || !okB || !okBS {
			return nil, false
		}
		var pa float64
		if pd.PressureAngle.Set {
			var ok bool
			pa, ok = c.eval(pd.PressureAngle, vars, "pressureAngle", obj)
			if !ok {
				return nil, false
			}
		} else if pd.PressureAngleDeg.Set {
			deg, ok := c.eval(pd.PressureAngleDeg, vars, "pressureAngleDeg", obj)
			if !ok {
				return nil, false
			}
			pa = deg * math.Pi / 180.0
		}
		mesh, err = Gear(GearOptions{
			Teeth:         teeth,
			Module:        mod,
			Thickness:     thick,
			PressureAngle: pa,
			BoreRadius:    bore,
			BoreSegs:      boreSegs,
		})

	case "mesh":
		if mesh = c.buildMesh(pd, obj); mesh == nil {
			return nil, false
		}

	case "thread":
		if pd.Size.Set {
			mesh, err = c.buildISOThread(pd, vars, obj)
			if mesh == nil && err == nil {
				return nil, false
			}
			break
		}
		if pd.Length.Set || pd.Internal || pd.LeftHand || pd.Chamfer != nil {
			c.err(diag.CodeSchema, pd.Span, "size", obj, "length, internal, hand and chamfer shape an ISO thread, which needs size", "give size: the nominal diameter, such as 8 for M8 in mm")
			return nil, false
		}
		r, okR := c.evalOpt(pd.Radius, 0.05, vars, "radius", obj)
		pitch, okPi := c.evalOpt(pd.Pitch, 0.015, vars, "pitch", obj)
		turns, okTu := c.evalIntOpt(pd.Turns, 4, vars, "turns", obj)
		depth, okD := c.evalOpt(pd.Depth, 0, vars, "depth", obj)
		segs, okS := c.evalIntOpt(pd.Segments, 24, vars, "segments", obj)
		if !okR || !okPi || !okTu || !okD || !okS {
			return nil, false
		}
		mesh, err = Thread(ThreadOptions{
			Radius: r,
			Pitch:  pitch,
			Turns:  turns,
			Depth:  depth,
			Segs:   segs,
		})

	case "text":
		if pd.Text == "" {
			c.err(diag.CodeSchema, pd.Span, "text", obj, "text needs text: the string to write", "")
			return nil, false
		}
		size := 1.0
		if pd.Size.Set {
			v, ok := c.eval(pd.Size.X, vars, "size", obj)
			if !ok {
				return nil, false
			}
			size = v
		}
		depth, okD := c.evalOpt(pd.Depth, size/5, vars, "depth", obj)
		segs, okS := c.evalIntOpt(pd.Segments, 4, vars, "segments", obj)
		if !okD || !okS {
			return nil, false
		}
		mesh, err = Text(TextOptions{Text: pd.Text, Font: pd.Font, Size: size, Depth: depth, Align: pd.TextAlign, Segs: segs})

	default:
		c.err(diag.CodeCADGeometry, pd.Span, "primitive", obj,
			fmt.Sprintf("unknown primitive %q", pd.Primitive),
			"supported primitives: box, cylinder, cone, sphere, torus, pipe, extrude2d, revolve, loft, sweep, gear, thread, text, mesh")
		return nil, false
	}

	if err != nil {
		c.err(diag.CodeCADGeometry, pd.Span, "primitive", obj, err.Error(), "")
		return nil, false
	}
	if kind != "mesh" && (pd.File != "" || pd.Repair) {
		c.err(diag.CodeSchema, pd.Span, "file", obj, fmt.Sprintf("file and repair apply to mesh, not %s", kind), "")
		return nil, false
	}
	if pd.Axis != "" {
		switch kind {
		case "cylinder", "cone", "frustum", "pipe", "tube", "thread":
		default:
			c.err(diag.CodeSchema, pd.Span, "axis", obj, fmt.Sprintf("axis applies to cylinder, cone and pipe, not %s", kind), "turn other primitives with rot or rotDeg")
			return nil, false
		}
	}
	if d := c.axisDir(pd.Axis); d.Y < 0.5 {
		// Laid on its side, the ends are no longer the top and bottom faces.
		mesh.Transform(yOnto(d))
		end := "cap"
		if kind == "pipe" || kind == "tube" {
			end = "rim"
		}
		for i, f := range mesh.Faces {
			if f.Tag == "top" || f.Tag == "bottom" {
				mesh.Faces[i].Tag = end
			}
		}
	}
	return mesh, true
}

func (c *compiler) applyTransforms(items []CompiledPart, pd PartDecl, vars map[string]float64, obj string) bool {
	mat := Mat4Identity()
	changed := false

	if pd.Scale.Set {
		sc, ok := c.evalVec3(pd.Scale, vars, "scale", obj)
		if !ok {
			return false
		}
		sc = c.extent(sc)
		if sc.X == 0 || sc.Y == 0 || sc.Z == 0 {
			c.err(diag.CodeCADGeometry, pd.Scale.Span, "scale", obj, "scale components must be non-zero", "")
			return false
		}
		mat = Mat4Scale(sc).Mul(mat)
		changed = true
	}

	if pd.Mirror[0] || pd.Mirror[1] || pd.Mirror[2] {
		ms := Vec3{1, 1, 1}
		for a, on := range pd.Mirror {
			if on {
				k, _ := c.axisIndex(a)
				ms.SetAxis(k, -1)
			}
		}
		mat = Mat4Scale(ms).Mul(mat)
		changed = true
	}

	if pd.Rot.Set {
		r, ok := c.evalVec3(pd.Rot, vars, "rot", obj)
		if !ok {
			return false
		}
		mat = c.rotation(Mat4RotateEuler(r)).Mul(mat)
		changed = true
	} else if pd.RotDeg.Set {
		rd, ok := c.evalVec3(pd.RotDeg, vars, "rotDeg", obj)
		if !ok {
			return false
		}
		rad := rd.Scale(math.Pi / 180.0)
		mat = c.rotation(Mat4RotateEuler(rad)).Mul(mat)
		changed = true
	}

	if pd.Move.Set {
		mv, ok := c.evalVec3(pd.Move, vars, "move", obj)
		if !ok {
			return false
		}
		mat = Mat4Translate(c.pt(mv)).Mul(mat)
		changed = true
	}

	if changed {
		for i := range items {
			items[i].Mesh.Transform(mat)
		}
	}
	return true
}

func combinedBounds(items []CompiledPart) BBox {
	bb := EmptyBBox()
	for _, it := range items {
		bb.ExpandBox(it.Mesh.Bounds())
	}
	return bb
}

func (c *compiler) applyOn(items []CompiledPart, on OnSpec, vars map[string]float64, scope map[string]BBox, obj string) bool {
	targetBB, ok := scope[on.Target]
	if !ok {
		c.err(diag.CodeCADRef, on.Span, "on", obj, fmt.Sprintf("on target part %q not found (must be declared earlier in the same scope)", on.Target), "")
		return false
	}
	off, ok := c.evalOpt(on.Offset, 0, vars, "on.offset", obj)
	if !ok {
		return false
	}
	cur := combinedBounds(items)
	var delta Vec3
	on.Face = c.axisLabel(strings.ToLower(strings.TrimSpace(on.Face)))
	switch strings.ToLower(strings.TrimSpace(on.Face)) {
	case "", "top", "+y":
		delta.Y = targetBB.Max.Y - cur.Min.Y + off
	case "bottom", "-y":
		delta.Y = targetBB.Min.Y - cur.Max.Y - off
	case "right", "+x":
		delta.X = targetBB.Max.X - cur.Min.X + off
	case "left", "-x":
		delta.X = targetBB.Min.X - cur.Max.X - off
	case "front", "+z":
		delta.Z = targetBB.Max.Z - cur.Min.Z + off
	case "back", "-z":
		delta.Z = targetBB.Min.Z - cur.Max.Z - off
	}
	for i := range items {
		items[i].Mesh.Translate(delta)
	}
	return true
}

func (c *compiler) applyAlign(items []CompiledPart, al AlignSpec, vars map[string]float64, scope map[string]BBox, obj string) bool {
	cur := combinedBounds(items)
	var delta Vec3

	axes := [3]struct {
		idx  int
		name string
		spec AxisAlignSpec
	}{
		{0, "x", al.X},
		{1, "y", al.Y},
		{2, "z", al.Z},
	}

	for _, ax := range axes {
		if !ax.spec.Set {
			continue
		}
		// An axis that points the other way in kiln's frame swaps min and max and negates coordinates.
		k, sign := c.axisIndex(ax.idx)
		flip := func(a string) string {
			switch {
			case sign > 0:
				return a
			case a == "min":
				return "max"
			case a == "max":
				return "min"
			}
			return a
		}
		curVal := bboxAnchor(cur, k, flip(ax.spec.Anchor))
		off, ok := c.evalOpt(ax.spec.Offset, 0, vars, "align."+ax.name+".offset", obj)
		if !ok {
			return false
		}
		off *= sign
		var targetVal float64
		if ax.spec.ToKeyword != "" {
			tName := ax.spec.Target
			if tName == "" {
				tName = al.Target
			}
			if tName == "" {
				c.err(diag.CodeCADRef, ax.spec.Span, "align."+ax.name, obj,
					fmt.Sprintf("align.%s=%q requires a target part (set align.target or align.%s.target)", ax.name, ax.spec.ToKeyword, ax.name), "")
				return false
			}
			tBB, ok := scope[tName]
			if !ok {
				c.err(diag.CodeCADRef, ax.spec.Span, "align."+ax.name, obj,
					fmt.Sprintf("align target part %q not found (must be declared earlier in the same scope)", tName), "")
				return false
			}
			targetVal = bboxAnchor(tBB, k, flip(ax.spec.ToKeyword))
		} else {
			v, ok := c.eval(ax.spec.ToValue, vars, "align."+ax.name, obj)
			if !ok {
				return false
			}
			targetVal = sign * v
		}
		delta.SetAxis(k, targetVal-curVal+off)
	}

	for i := range items {
		items[i].Mesh.Translate(delta)
	}
	return true
}

func bboxAnchor(b BBox, axis int, anchor string) float64 {
	switch anchor {
	case "min":
		return b.Min.Axis(axis)
	case "max":
		return b.Max.Axis(axis)
	default:
		return 0.5 * (b.Min.Axis(axis) + b.Max.Axis(axis))
	}
}

func (c *compiler) applyPattern(items []CompiledPart, pat PatternSpec, vars map[string]float64, obj string) ([]CompiledPart, bool) {
	// copyAt appends a copy of every item moved by delta.
	var out []CompiledPart
	copyAt := func(i int, delta Vec3) {
		for _, it := range items {
			cp := it
			cp.Name = fmt.Sprintf("%s_%d", it.Name, i)
			cp.Mesh = it.Mesh.Clone()
			cp.Mesh.Translate(delta)
			out = append(out, cp)
		}
	}
	checkCount := func(n int, sp Span) bool {
		if n < 1 {
			c.err(diag.CodeCADGeometry, sp, "pattern.count", obj, fmt.Sprintf("pattern count must be >= 1, got %d", n), "")
			return false
		}
		if n > 4096 {
			c.err(diag.CodeCADGeometry, sp, "pattern.count", obj, fmt.Sprintf("pattern count %d exceeds limit 4096", n), "")
			return false
		}
		return true
	}
	var step Vec3
	if pat.Step.Set {
		v, ok := c.evalVec3(pat.Step, vars, "pattern.step", obj)
		if !ok {
			return nil, false
		}
		step = c.pt(v)
	}

	switch pat.Kind {
	case "points":
		if !checkCount(len(pat.Points), pat.Span) {
			return nil, false
		}
		pts, ok := c.evalVec3Slice(pat.Points, vars, "pattern.points", obj)
		if !ok {
			return nil, false
		}
		for i, p := range pts {
			copyAt(i, c.pt(p))
		}
		return out, true

	case "grid":
		cv, ok := c.evalVec3(pat.Counts, vars, "pattern.count", obj)
		if !ok {
			return nil, false
		}
		cv = c.extent(cv)
		var n [3]int
		for a := range 3 {
			f := cv.Axis(a)
			if f != math.Trunc(f) {
				c.err(diag.CodeCADGeometry, pat.Counts.Span, "pattern.count", obj, fmt.Sprintf("grid counts must be whole numbers, got %g", f), "")
				return nil, false
			}
			n[a] = int(f)
			if !checkCount(n[a], pat.Counts.Span) {
				return nil, false
			}
		}
		if !checkCount(n[0]*n[1]*n[2], pat.Counts.Span) {
			return nil, false
		}
		var startOff Vec3
		if pat.CenterLinear {
			for a := range 3 {
				startOff.SetAxis(a, -0.5*float64(n[a]-1)*step.Axis(a))
			}
		}
		i := 0
		for ix := range n[0] {
			for iy := range n[1] {
				for iz := range n[2] {
					copyAt(i, startOff.Add(Vec3{float64(ix) * step.X, float64(iy) * step.Y, float64(iz) * step.Z}))
					i++
				}
			}
		}
		return out, true
	}

	count, ok := c.evalIntOpt(pat.Count, 1, vars, "pattern.count", obj)
	if !ok || !checkCount(count, pat.Count.Span) {
		return nil, false
	}
	switch pat.Kind {
	case "linear":
		startOff := Vec3{}
		if pat.CenterLinear && count > 1 {
			startOff = step.Scale(-0.5 * float64(count-1))
		}
		for i := range count {
			copyAt(i, startOff.Add(step.Scale(float64(i))))
		}

	case "radial":
		var center Vec3
		if pat.CenterPoint.Set {
			v, ok := c.evalVec3(pat.CenterPoint, vars, "pattern.center", obj)
			if !ok {
				return nil, false
			}
			center = c.pt(v)
		}
		rad, okR := c.evalOpt(pat.Radius, 0, vars, "pattern.radius", obj)
		if !okR {
			return nil, false
		}
		startAng, ok := c.evalAngle(pat.StartAngle, pat.StartAngleDeg, 0, vars, "pattern.startAngle", obj)
		if !ok {
			return nil, false
		}
		sweepAng, ok := c.evalAngle(pat.Angle, pat.AngleDeg, 2*math.Pi, vars, "pattern.angle", obj)
		if !ok {
			return nil, false
		}
		fullCircle := math.Abs(sweepAng-2*math.Pi) < 1e-9
		rotate := true
		if pat.Rotate != nil {
			rotate = *pat.Rotate
		}
		// The first copy sits along +X, or along the up axis when turning about X.
		axisName := pat.Axis
		if axisName == "" {
			axisName = c.upAxis()
		}
		axisVec, radDir := c.axisDir(axisName), Vec3{1, 0, 0}
		if axisName == "x" {
			radDir = c.axisDir(c.upAxis())
		}

		denom := float64(count)
		if !fullCircle && count > 1 {
			denom = float64(count - 1)
		}
		for i := range count {
			th := startAng + sweepAng*float64(i)/denom
			rotM := Mat4RotateAxisAngle(axisVec, th)
			radOff := rotM.TransformPoint(radDir.Scale(rad))
			for _, it := range items {
				cp := it
				cp.Name = fmt.Sprintf("%s_%d", it.Name, i)
				cp.Mesh = it.Mesh.Clone()
				if rotate {
					// Rotate around center, then apply radial offset.
					tMat := Mat4Translate(center.Add(radOff)).Mul(rotM).Mul(Mat4Translate(center.Neg()))
					cp.Mesh.Transform(tMat)
				} else {
					// Translate copy around center without changing part orientation.
					curC := it.Mesh.Bounds().Center()
					rel := curC.Sub(center)
					newC := center.Add(rotM.TransformPoint(rel)).Add(radOff)
					cp.Mesh.Translate(newC.Sub(curC))
				}
				out = append(out, cp)
			}
		}
	}
	return out, true
}

func (c *compiler) compileMaterial(md MaterialDecl) (CompiledMaterial, bool) {
	mat := scenemodel.Material{
		BaseColor: math3d.Vec4{X: 0.65, Y: 0.68, Z: 0.72, W: 1},
		Roughness: 0.45,
		Metallic:  0.0,
	}
	if strings.TrimSpace(md.Color) != "" {
		rgba, err := parseHexColorLinear(md.Color)
		if err != nil {
			c.err(diag.CodeSchema, md.Span, "materials."+md.Name+".color", md.Name, err.Error(), "use #rrggbb or #rrggbbaa")
			return CompiledMaterial{}, false
		}
		mat.BaseColor = rgba
	}
	if md.Roughness != nil {
		mat.Roughness = float32(*md.Roughness)
	}
	if md.Metallic != nil {
		mat.Metallic = float32(*md.Metallic)
	}
	if md.Alpha != nil {
		mat.BaseColor.W = float32(*md.Alpha)
	}
	if mat.BaseColor.W < 0.999 {
		mat.AlphaMode = render3d.AlphaBlend
	}
	if strings.TrimSpace(md.Emissive) != "" {
		em, err := parseHexColorLinear(md.Emissive)
		if err != nil {
			c.err(diag.CodeSchema, md.Span, "materials."+md.Name+".emissive", md.Name, err.Error(), "use #rrggbb")
			return CompiledMaterial{}, false
		}
		intensity := float32(1.0)
		if md.EmissiveIntensity != nil {
			intensity = float32(*md.EmissiveIntensity)
		}
		mat.Emissive = math3d.Vec3{X: em.X * intensity, Y: em.Y * intensity, Z: em.Z * intensity}
	}
	if md.Transmission != nil && *md.Transmission > 0 {
		mat.Transmission = float32(*md.Transmission)
	}
	if md.Clearcoat != nil {
		mat.Clearcoat = float32(*md.Clearcoat)
	}
	if md.ClearcoatRoughness != nil {
		mat.ClearcoatRoughness = float32(*md.ClearcoatRoughness)
	}
	if sh := md.Sheen; sh != nil {
		// As a material file's sheen: the colour times the strength, white, 1 and resource.DefaultSheenRoughness when left out.
		col := math3d.Vec4{X: 1, Y: 1, Z: 1}
		if strings.TrimSpace(sh.Color) != "" {
			var err error
			if col, err = parseHexColorLinear(sh.Color); err != nil {
				c.err(diag.CodeSchema, sh.Span, "materials."+md.Name+".sheen.color", md.Name, err.Error(), "use #rrggbb")
				return CompiledMaterial{}, false
			}
		}
		strength, rough := float32(1), resource.DefaultSheenRoughness
		if sh.Strength != nil {
			strength = float32(*sh.Strength)
		}
		if sh.Roughness != nil {
			rough = float32(*sh.Roughness)
		}
		mat.Sheen = render3d.SheenFeature{Color: [3]float32{col.X * strength, col.Y * strength, col.Z * strength}, Roughness: rough}
	}
	if ss := md.Subsurface; ss != nil {
		col := math3d.Vec4{X: 1, Y: 1, Z: 1}
		if strings.TrimSpace(ss.Color) != "" {
			var err error
			if col, err = parseHexColorLinear(ss.Color); err != nil {
				c.err(diag.CodeSchema, ss.Span, "materials."+md.Name+".subsurface.color", md.Name, err.Error(), "use #rrggbb")
				return CompiledMaterial{}, false
			}
		}
		mat.Subsurface.Color = [3]float32{col.X, col.Y, col.Z}
		if ss.Amount != nil {
			mat.Subsurface.Amount = float32(*ss.Amount)
		}
		if ss.Radius != nil && *ss.Radius > 0 {
			us, _ := UnitScale(c.doc.Units)
			mat.Subsurface.Radius = float32(*ss.Radius * us)
		}
	}
	return CompiledMaterial{Name: md.Name, Material: mat}, true
}

func parseHexColorLinear(s string) (math3d.Vec4, error) {
	h := strings.TrimPrefix(strings.TrimSpace(s), "#")
	switch len(h) {
	case 3:
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2], 'f', 'f'})
	case 6:
		h += "ff"
	case 8:
	default:
		return math3d.Vec4{}, fmt.Errorf("invalid hex color %q", s)
	}
	parseByte := func(sub string) (float64, error) {
		v, err := strconv.ParseUint(sub, 16, 8)
		if err != nil {
			return 0, fmt.Errorf("invalid hex color %q", s)
		}
		return float64(v) / 255.0, nil
	}
	r, err := parseByte(h[0:2])
	if err != nil {
		return math3d.Vec4{}, err
	}
	g, err := parseByte(h[2:4])
	if err != nil {
		return math3d.Vec4{}, err
	}
	b, err := parseByte(h[4:6])
	if err != nil {
		return math3d.Vec4{}, err
	}
	a, err := parseByte(h[6:8])
	if err != nil {
		return math3d.Vec4{}, err
	}
	return math3d.Vec4{
		X: float32(srgbToLinear(r)),
		Y: float32(srgbToLinear(g)),
		Z: float32(srgbToLinear(b)),
		W: float32(a),
	}, nil
}

func srgbToLinear(c float64) float64 {
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

func (c *compiler) checkOptMaterial(mat string, sp Span, field, obj string) bool {
	if mat == "" {
		return true
	}
	if _, ok := c.matMap[mat]; !ok {
		c.err(diag.CodeCADRef, sp, field, obj, fmt.Sprintf("unknown material %q", mat), "declare it under top-level materials:")
		return false
	}
	return true
}

func (c *compiler) evalRegion(rs RegionSpec, vars map[string]float64, field, obj string) (RegionFilter, bool) {
	var rf RegionFilter
	if !rs.Set {
		return rf, true
	}
	if rs.Min.Set {
		v, ok := c.evalVec3(rs.Min, vars, field+".min", obj)
		if !ok {
			return rf, false
		}
		rf.Min = v
		rf.HasMin = [3]bool{true, true, true}
	}
	if rs.Max.Set {
		v, ok := c.evalVec3(rs.Max, vars, field+".max", obj)
		if !ok {
			return rf, false
		}
		rf.Max = v
		rf.HasMax = [3]bool{true, true, true}
	}
	if rs.MinX.Set {
		v, ok := c.eval(rs.MinX, vars, field+".minX", obj)
		if !ok {
			return rf, false
		}
		rf.Min.X = v
		rf.HasMin[0] = true
	}
	if rs.MaxX.Set {
		v, ok := c.eval(rs.MaxX, vars, field+".maxX", obj)
		if !ok {
			return rf, false
		}
		rf.Max.X = v
		rf.HasMax[0] = true
	}
	if rs.MinY.Set {
		v, ok := c.eval(rs.MinY, vars, field+".minY", obj)
		if !ok {
			return rf, false
		}
		rf.Min.Y = v
		rf.HasMin[1] = true
	}
	if rs.MaxY.Set {
		v, ok := c.eval(rs.MaxY, vars, field+".maxY", obj)
		if !ok {
			return rf, false
		}
		rf.Max.Y = v
		rf.HasMax[1] = true
	}
	if rs.MinZ.Set {
		v, ok := c.eval(rs.MinZ, vars, field+".minZ", obj)
		if !ok {
			return rf, false
		}
		rf.Min.Z = v
		rf.HasMin[2] = true
	}
	if rs.MaxZ.Set {
		v, ok := c.eval(rs.MaxZ, vars, field+".maxZ", obj)
		if !ok {
			return rf, false
		}
		rf.Max.Z = v
		rf.HasMax[2] = true
	}
	return c.region(rf), true
}

func (c *compiler) evalEdgeSelector(d EdgeSelectorDecl, defaultKind string, vars map[string]float64, field, obj string) (EdgeSelector, bool) {
	if !d.Set {
		return EdgeSelector{Kind: defaultKind}, true
	}
	if len(d.Union) > 0 {
		subs := make([]EdgeSelector, 0, len(d.Union))
		for i, u := range d.Union {
			s, ok := c.evalEdgeSelector(u, defaultKind, vars, fmt.Sprintf("%s[%d]", field, i), obj)
			if !ok {
				return EdgeSelector{}, false
			}
			subs = append(subs, s)
		}
		return EdgeSelector{Union: subs, Invert: d.Invert}, true
	}
	minAng, ok1 := c.evalOpt(d.MinAngleDeg, 0, vars, field+".minAngleDeg", obj)
	maxAng, ok2 := c.evalOpt(d.MaxAngleDeg, 0, vars, field+".maxAngleDeg", obj)
	reg, ok3 := c.evalRegion(d.Region, vars, field+".region", obj)
	if !ok1 || !ok2 || !ok3 {
		return EdgeSelector{}, false
	}
	kind := d.Kind
	if kind == "" {
		kind = defaultKind
	}
	return EdgeSelector{
		Kind:        kind,
		Axis:        c.axisLabel(strings.ToLower(strings.TrimSpace(d.Axis))),
		MinAngleDeg: minAng,
		MaxAngleDeg: maxAng,
		Material:    d.Material,
		Tag:         d.Tag,
		Region:      reg,
		Invert:      d.Invert,
	}, true
}

func (c *compiler) evalFaceSelector(d FaceSelectorDecl, defaultKind string, vars map[string]float64, field, obj string) (FaceSelector, bool) {
	if !d.Set {
		return FaceSelector{Kind: defaultKind}, true
	}
	if len(d.Union) > 0 {
		subs := make([]FaceSelector, 0, len(d.Union))
		for i, u := range d.Union {
			s, ok := c.evalFaceSelector(u, defaultKind, vars, fmt.Sprintf("%s[%d]", field, i), obj)
			if !ok {
				return FaceSelector{}, false
			}
			subs = append(subs, s)
		}
		return FaceSelector{Union: subs, Invert: d.Invert}, true
	}
	var norm Vec3
	hasNorm := false
	if d.Normal.Set {
		v, ok := c.evalVec3(d.Normal, vars, field+".normal", obj)
		if !ok {
			return FaceSelector{}, false
		}
		norm = c.pt(v)
		hasNorm = true
	}
	reg, ok := c.evalRegion(d.Region, vars, field+".region", obj)
	if !ok {
		return FaceSelector{}, false
	}
	kind := d.Kind
	if kind == "" {
		kind = defaultKind
	}
	return FaceSelector{
		Kind:      kind,
		Axis:      c.axisLabel(strings.ToLower(strings.TrimSpace(d.Axis))),
		HasNormal: hasNorm,
		Normal:    norm,
		Material:  d.Material,
		Tag:       d.Tag,
		Region:    reg,
		Invert:    d.Invert,
	}, true
}

// applyOps runs ops in order; first is the index of ops[0] in the part's ops list, for diagnostics.
func (c *compiler) applyOps(items []CompiledPart, ops []OpDecl, first int, vars map[string]float64, scope map[string]BBox, inheritedMat, obj string, depth int) bool {
	for oi, op := range ops {
		opField := fmt.Sprintf("ops[%d]", first+oi)
		switch op.Op {
		case "bevel":
			w, okW := c.eval(op.Width, vars, opField+".width", obj)
			segs, okS := c.evalIntOpt(op.Segments, 1, vars, opField+".segments", obj)
			sel, okE := c.evalEdgeSelector(op.Edges, "sharp", vars, opField+".edges", obj)
			if !okW || !okS || !okE {
				return false
			}
			clamp := true
			if op.Clamp != nil {
				clamp = *op.Clamp
			}
			for i := range items {
				res, br, err := Bevel(items[i].Mesh, BevelOptions{
					Edges:    sel,
					Width:    w,
					Segments: segs,
					Clamp:    clamp,
				})
				if err != nil {
					code := diag.CodeCADGeometry
					if strings.Contains(err.Error(), "non-manifold") {
						code = diag.CodeCADNonManifold
					}
					c.err(code, op.Span, opField, items[i].Name, err.Error(), "check bevel width, segments, and edge selector")
					return false
				}
				switch {
				case br.Edges == 0:
					sp := op.Edges.Span
					if !op.Edges.Set {
						sp = op.Span
					}
					c.warn(diag.CodeCADNoEffect, sp, opField+".edges", items[i].Name,
						fmt.Sprintf("bevel on part %q matches no edge, so it changes nothing", items[i].Name),
						"widen the edge selector or its region; edges between coplanar faces are never bevelled")
				case br.Width < w*(1-1e-9):
					c.warn(diag.CodeCADBevelClamped, op.Width.Span, opField+".width", items[i].Name,
						fmt.Sprintf("bevel on part %q asked for width %.6g but applied %.6g, the most its %d edges allow before a face folds", items[i].Name, w, br.Width, br.Edges),
						fmt.Sprintf("use width: %.4g or less, or select fewer short edges; clamp: false applies the full width and may fold faces", br.Width))
				}
				items[i].Mesh = res
			}

		case "shell", "solidify":
			th, okT := c.eval(op.Thickness, vars, opField+".thickness", obj)
			if !okT {
				return false
			}
			if !c.checkOptMaterial(op.InnerMaterial, op.Span, opField+".innerMaterial", obj) {
				return false
			}
			var openSel FaceSelector
			hasOpen := op.OpenFaces.Set
			if hasOpen {
				var okF bool
				openSel, okF = c.evalFaceSelector(op.OpenFaces, "top", vars, opField+".openFaces", obj)
				if !okF {
					return false
				}
			}
			for i := range items {
				res, err := Shell(items[i].Mesh, ShellOptions{
					Thickness:     th,
					OpenTop:       op.OpenTop,
					HasOpenFaces:  hasOpen,
					OpenFaces:     openSel,
					InnerMaterial: op.InnerMaterial,
				})
				var fold *ShellFoldError
				if errors.As(err, &fold) {
					units := cmp.Or(c.doc.Units, "m")
					fix := "thin the wall"
					if fold.MaxThickness != 0 {
						fix = fmt.Sprintf("use thickness: %.3g or less", fold.MaxThickness)
					}
					c.err(diag.CodeCADGeometry, op.Thickness.Span, opField+".thickness", items[i].Name,
						fmt.Sprintf("shell on part %q with thickness %g %s passes through itself near [%.4g, %.4g, %.4g] %s (%d crossing triangle pairs): the wall is thicker than the part there", items[i].Name, th, units, fold.At.X, fold.At.Y, fold.At.Z, units, fold.Crossings),
						fix)
					return false
				}
				if err != nil {
					c.err(diag.CodeCADGeometry, op.Span, opField, items[i].Name, err.Error(), "check shell thickness and openFaces")
					return false
				}
				items[i].Mesh = res
			}

		case "inset":
			amt, okA := c.eval(op.Amount, vars, opField+".amount", obj)
			dep, okD := c.evalOpt(op.Depth, 0, vars, opField+".depth", obj)
			sel, okF := c.evalFaceSelector(op.Faces, "all", vars, opField+".faces", obj)
			if !okA || !okD || !okF {
				return false
			}
			if !c.checkOptMaterial(op.Material, op.Span, opField+".material", obj) ||
				!c.checkOptMaterial(op.SideMaterial, op.Span, opField+".sideMaterial", obj) {
				return false
			}
			for i := range items {
				res, err := Inset(items[i].Mesh, InsetOptions{
					Faces:        sel,
					Amount:       amt,
					Depth:        dep,
					Material:     op.Material,
					SideMaterial: op.SideMaterial,
				})
				if err != nil {
					c.err(diag.CodeCADGeometry, op.Span, opField, items[i].Name, err.Error(), "check inset amount, depth, and faces selector")
					return false
				}
				items[i].Mesh = res
			}

		case "extrude":
			dist, okD := c.eval(op.Distance, vars, opField+".distance", obj)
			sc, okS := c.evalOpt(op.Scale, 1.0, vars, opField+".scale", obj)
			sel, okF := c.evalFaceSelector(op.Faces, "top", vars, opField+".faces", obj)
			if !okD || !okS || !okF {
				return false
			}
			if !c.checkOptMaterial(op.Material, op.Span, opField+".material", obj) ||
				!c.checkOptMaterial(op.SideMaterial, op.Span, opField+".sideMaterial", obj) {
				return false
			}
			for i := range items {
				res, err := Extrude(items[i].Mesh, ExtrudeOptions{
					Faces:        sel,
					Distance:     dist,
					Scale:        sc,
					Material:     op.Material,
					SideMaterial: op.SideMaterial,
				})
				if err != nil {
					c.err(diag.CodeCADGeometry, op.Span, opField, items[i].Name, err.Error(), "check extrude distance, scale, and faces selector")
					return false
				}
				items[i].Mesh = res
			}

		case "remesh":
			res, ok := c.evalIntOpt(op.Resolution, 64, vars, opField+".resolution", obj)
			if !ok {
				return false
			}
			for i := range items {
				out, err := Remesh(items[i].Mesh, res)
				if err != nil {
					c.err(diag.CodeCADGeometry, op.Span, opField, items[i].Name, err.Error(), "use a resolution of 12 to 1024 on a closed part")
					return false
				}
				items[i].Mesh = out
			}

		case "subsurf":
			lv, okL := c.evalIntOpt(op.Levels, 1, vars, opField+".levels", obj)
			if !okL {
				return false
			}
			crease := true
			if op.Crease != nil {
				crease = *op.Crease
			}
			smooth := true
			if op.Smooth != nil {
				smooth = *op.Smooth
			}
			for i := range items {
				res, err := Subsurf(items[i].Mesh, SubsurfOptions{
					Levels: lv,
					Crease: crease,
					Smooth: smooth,
				})
				if err != nil {
					c.err(diag.CodeCADGeometry, op.Span, opField, items[i].Name, err.Error(), "use levels in 1..4")
					return false
				}
				items[i].Mesh = res
			}

		case "draft":
			var ang float64
			okA := true
			if op.Angle.Set {
				ang, okA = c.eval(op.Angle, vars, opField+".angle", obj)
			} else {
				var deg float64
				deg, okA = c.eval(op.AngleDeg, vars, opField+".angleDeg", obj)
				ang = deg * math.Pi / 180
			}
			sel, okF := c.evalFaceSelector(op.Faces, "sides", vars, opField+".faces", obj)
			if !okA || !okF {
				return false
			}
			for i := range items {
				neutral, okN := c.evalOpt(op.Neutral, items[i].Mesh.Bounds().Min.Y, vars, opField+".neutral", obj)
				if !okN {
					return false
				}
				res, n, err := Draft(items[i].Mesh, DraftOptions{Faces: sel, Angle: ang, Neutral: neutral})
				if err != nil {
					c.err(diag.CodeCADGeometry, op.Span, opField, items[i].Name, err.Error(), "draft vertical faces (faces: sides, inner) with a smaller angle, or move neutral")
					return false
				}
				if n == 0 {
					c.warn(diag.CodeCADNoEffect, op.Span, opField+".faces", items[i].Name,
						fmt.Sprintf("draft on part %q matches no face, so it changes nothing", items[i].Name), "select vertical faces, such as sides or inner")
				}
				items[i].Mesh = res
			}

		case "hull":
			for i := range items {
				meshes := []*PolyMesh{items[i].Mesh}
				if len(op.Parts) > 0 {
					toolParts, ok := c.buildTools(op, items[i], vars, scope, inheritedMat, depth)
					if !ok {
						return false
					}
					for _, tp := range toolParts {
						meshes = append(meshes, tp.Mesh)
					}
				}
				res, err := Hull(meshes)
				if err != nil {
					c.err(diag.CodeCADGeometry, op.Span, opField, items[i].Name, err.Error(), "hull parts that span a volume, not points on one plane or line")
					return false
				}
				items[i].Mesh = res
			}

		case "union", "subtract", "intersect":
			var boolOp BooleanOp
			switch op.Op {
			case "union":
				boolOp = BoolUnion
			case "subtract":
				boolOp = BoolSubtract
			case "intersect":
				boolOp = BoolIntersect
			}
			clearance, okC := c.evalOpt(op.Clearance, 0, vars, opField+".clearance", obj)
			if !okC {
				return false
			}
			for i := range items {
				toolParts, ok := c.buildTools(op, items[i], vars, scope, inheritedMat, depth)
				if !ok {
					return false
				}
				toolMeshes := make([]*PolyMesh, 0, len(toolParts))
				partBounds := items[i].Mesh.Bounds()
				missed := false
				for ti, tp := range toolParts {
					tp.Mesh.SetDefaultMaterial(tp.Material)
					if clearance != 0 {
						grown, err := OffsetSolid(tp.Mesh, clearance)
						if err != nil {
							c.err(diag.CodeCADGeometry, op.Clearance.Span, opField+".clearance", items[i].Name, fmt.Sprintf("%s tool %q: %v", op.Op, tp.Name, err), "use a smaller negative clearance")
							return false
						}
						tp.Mesh = grown
					}
					toolMeshes = append(toolMeshes, tp.Mesh)
					if boolOp != BoolUnion && !boxesOverlap(partBounds, tp.Mesh.Bounds(), 0) {
						missed = true
						c.warn(diag.CodeCADNoEffect, tp.Span, fmt.Sprintf("%s.parts[%d]", opField, ti), items[i].Name,
							fmt.Sprintf("%s tool %q does not reach part %q: the tool spans %s and the part %s", op.Op, tp.Name, items[i].Name, c.fmtBBox(tp.Mesh.Bounds()), c.fmtBBox(partBounds)),
							"tools sit in the part's local space, before the part's own rot, move, on and align: place the tool relative to the part's origin, align it to self, or set frame: world on the op")
					}
				}
				res, err := BooleanBatch(items[i].Mesh, toolMeshes, boolOp)
				if err != nil {
					code := diag.CodeCADGeometry
					if strings.Contains(err.Error(), "non-manifold") {
						code = diag.CodeCADNonManifold
					}
					c.err(code, op.Span, opField, items[i].Name, err.Error(), "ensure boolean operands are valid watertight solids with non-degenerate overlap")
					return false
				}
				if boolOp == BoolSubtract && !missed {
					before, after := items[i].Mesh.CheckTopology().Volume, res.CheckTopology().Volume
					if math.Abs(before-after) <= 1e-9*math.Max(1, math.Abs(before)) {
						c.warn(diag.CodeCADNoEffect, op.Span, opField, items[i].Name,
							fmt.Sprintf("subtract removed nothing from part %q: its tools touch the part without cutting into it", items[i].Name),
							"tools sit in the part's local space, before its rot, move, on and align: make each tool overlap the part")
					}
				}
				items[i].Mesh = res
			}
		}
		// Every op must leave a closed manifold, so a break is reported where it happens rather than at export.
		for i := range items {
			if rep := items[i].Mesh.CheckTopology(); !rep.Watertight {
				c.err(diag.CodeCADNonManifold, op.Span, opField, items[i].Name,
					fmt.Sprintf("%s on part %q left it open or non-manifold (boundary=%d, nonManifold=%d, orientErr=%d)",
						op.Op, items[i].Name, rep.BoundaryEdges, rep.NonManifoldEdges, rep.OrientationErrors),
					"check the op's selector and dimensions against the part's geometry")
				return false
			}
			// Shell checks its own folds, a hull is convex, and booleans of solids that do not cross themselves return one that does not.
			if op.Op == "shell" || op.Op == "solidify" || op.Op == "hull" || op.Op == "union" || op.Op == "subtract" || op.Op == "intersect" {
				continue
			}
			if n, at := items[i].Mesh.SelfIntersections(); n > 0 {
				c.err(diag.CodeCADGeometry, op.Span, opField, items[i].Name,
					fmt.Sprintf("%s on part %q made it pass through itself near [%.4g, %.4g, %.4g] %s (%d crossing triangle pairs), so it bounds no solid", op.Op, items[i].Name, at.X, at.Y, at.Z, cmp.Or(c.doc.Units, "m"), n),
					selfIntersectFix(op.Op))
				return false
			}
		}
	}
	return true
}

// selfIntersectFix names the usual cause of a fold for the op that made it.
func selfIntersectFix(op string) string {
	switch op {
	case "inset":
		return "use a smaller amount or select fewer faces: an inset wider than a face, such as a bevel's strip that top or sides also selects, turns it inside out; a region narrows the selector"
	case "extrude":
		return "use a shorter distance or a scale nearer 1, or select faces whose extrusions do not meet"
	case "bevel":
		return "use a narrower width, or leave clamp at true so corners never pass each other"
	case "draft":
		return "use a smaller angle, or move neutral nearer the faces' middle"
	}
	return "check the op's dimensions against the part's geometry"
}

// buildTools builds an op's tool parts in item's local space, where self is the item's current bounds.
func (c *compiler) buildTools(op OpDecl, item CompiledPart, vars map[string]float64, scope map[string]BBox, inheritedMat string, depth int) ([]CompiledPart, bool) {
	toolScope := make(map[string]BBox, len(scope)+1)
	for k, v := range scope {
		toolScope[k] = v
	}
	toolScope["self"] = item.Mesh.Bounds()
	toolParts := c.buildPartList(op.Parts, vars, toolScope, item.Name+"."+op.Op, inheritedMat, depth+1)
	return toolParts, !diag.HasErrors(c.diags)
}

// fmtBBox formats b as its min and max corners for a diagnostic.
func fmtBBox(b BBox) string {
	return fmt.Sprintf("[%.4g, %.4g, %.4g]..[%.4g, %.4g, %.4g]", b.Min.X, b.Min.Y, b.Min.Z, b.Max.X, b.Max.Y, b.Max.Z)
}

// buildISOThread builds a thread given by its nominal diameter, size, as an ISO metric thread; it returns nil and no error after reporting a diagnostic.
func (c *compiler) buildISOThread(pd PartDecl, vars map[string]float64, obj string) (*PolyMesh, error) {
	if pd.Radius.Set || pd.Turns.Set || pd.Depth.Set {
		c.err(diag.CodeSchema, pd.Span, "size", obj, "an ISO thread (size) takes length and pitch, not radius, turns or depth", "drop radius, turns and depth, or size for the plain helical thread")
		return nil, nil
	}
	d, ok := c.eval(pd.Size.X, vars, "size", obj)
	if !ok {
		return nil, nil
	}
	var pitch float64
	if pd.Pitch.Set {
		if pitch, ok = c.eval(pd.Pitch, vars, "pitch", obj); !ok {
			return nil, nil
		}
	} else {
		us, _ := UnitScale(c.doc.Units)
		mm := d * us * 1000
		p, listed := ISOCoarsePitch(mm)
		if !listed {
			c.err(diag.CodeSchema, pd.Size.Span, "pitch", obj, fmt.Sprintf("M%g has no ISO coarse pitch to default to", mm), "give pitch")
			return nil, nil
		}
		pitch = p / (us * 1000)
	}
	length, okL := c.evalOpt(pd.Length, 2*d, vars, "length", obj)
	segs, okS := c.evalIntOpt(pd.Segments, 48, vars, "segments", obj)
	if !okL || !okS {
		return nil, nil
	}
	chamfer := pd.Chamfer == nil || *pd.Chamfer
	return ISOThread(ISOThreadOptions{Diameter: d, Pitch: pitch, Length: length, Internal: pd.Internal, LeftHand: pd.LeftHand, Chamfer: chamfer, Segs: segs})
}
