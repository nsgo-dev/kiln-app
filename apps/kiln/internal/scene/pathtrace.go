package scene

import (
	"fmt"
	"strings"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
)

// pathtraceListMax is how many object ids a path tracer diagnostic names before it counts the rest.
const pathtraceListMax = 5

// PathtraceDiagnostics warns about what -renderer pathtrace draws differently from the rasterizer in s as it stands (after visibility, -camera and -studio changes): NSGo Game's lightbake.RenderCamera shades the rasterizer's metallic-roughness BSDF with its textures, alpha, vertex colors, area lights and the current skin and morph pose, sheen and subsurface included, but not anisotropy, and ignores depth of field. allCameras checks every camera's depth of field instead of only the active camera's. Each finding is one warning naming the objects it affects, in Built order.
func PathtraceDiagnostics(s *Scene, allCameras bool) []diag.Diagnostic {
	if s == nil || s.Built == nil {
		return nil
	}
	b := s.Built
	type finding struct {
		field, message, fix string
		ids                 []string
		seen                map[string]bool
	}
	findings := []*finding{
		{field: "anisotropy", message: "anisotropy is not traced under -renderer pathtrace, so anisotropic highlights render isotropic", fix: "use the raster renderer for anisotropic materials"},
		{field: "dof", message: "depth of field is not modeled under -renderer pathtrace, so the render stays sharp at every distance", fix: "use the raster renderer for depth of field, or remove the camera's dof"},
	}
	const (
		fAnisotropy = iota
		fDOF
	)
	add := func(i int, id string) {
		f := findings[i]
		if f.seen == nil {
			f.seen = map[string]bool{}
		}
		if f.seen[id] {
			return
		}
		f.seen[id] = true
		f.ids = append(f.ids, id)
	}
	for _, d := range b.Drawables {
		if d == nil || d.Node == nil || !d.Node.EffectiveVisible() || !d.Node.EffectiveEnabled() {
			continue
		}
		for pi := range d.Parts {
			p := &d.Parts[pi]
			if p.Material.Anisotropy.Strength != 0 {
				add(fAnisotropy, d.Object)
			}
		}
	}
	active, _ := b.ActiveCameraObject()
	for _, c := range b.Cameras {
		if c == nil || c.Doc.DOF == nil || c.Doc.DOF.MaxBlur <= 0 {
			continue
		}
		if allCameras || c == active {
			add(fDOF, c.Object)
		}
	}
	var ds []diag.Diagnostic
	for _, f := range findings {
		if len(f.ids) == 0 {
			continue
		}
		d := diag.Diagnostic{
			Severity: diag.Warning,
			Code:     diag.CodeUnrenderedField,
			Stage:    diag.StageRender,
			File:     s.Path,
			Field:    f.field,
			Message:  f.message + ": " + quoteIDs(f.ids),
			Fix:      f.fix,
		}
		if len(f.ids) == 1 {
			d.Object = f.ids[0]
		}
		ds = append(ds, d)
	}
	return ds
}

// quoteIDs quotes the first pathtraceListMax ids and counts the rest.
func quoteIDs(ids []string) string {
	n := min(len(ids), pathtraceListMax)
	q := make([]string, n)
	for i := range n {
		q[i] = fmt.Sprintf("%q", ids[i])
	}
	s := strings.Join(q, ", ")
	if rest := len(ids) - n; rest > 0 {
		s += fmt.Sprintf(" and %d more", rest)
	}
	return s
}
