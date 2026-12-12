package scene

import (
	"fmt"

	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/sceneformat"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
)

// handledModelExtensions are the glTF extensions NSGo Game's loader reads, decodes or converts, so a model using them renders as authored. They do not all survive a written .glb: NSGo Game's exporter writes back only unlit, emissive strength, clearcoat, transmission, ior, sheen, diffuse transmission with the volume that makes it solid, and texture transform, so variants, lightmaps and VRMC spring bones are dropped by kiln mesh and kiln export without this warning. Lights from KHR_lights_punctual are reported by checkModelObject instead, since they depend on modelLights.
var handledModelExtensions = map[string]bool{
	"KHR_materials_unlit":             true,
	"KHR_materials_emissive_strength": true,
	"KHR_materials_clearcoat":         true,
	"KHR_materials_transmission":      true,
	"KHR_materials_ior":               true,
	"KHR_materials_sheen":             true,
	// KHR_materials_diffuse_transmission is read as subsurface scattering, which KHR_materials_volume makes solid; a volume without it is not handled.
	"KHR_materials_diffuse_transmission":   true,
	"KHR_materials_variants":               true,
	"KHR_texture_basisu":                   true,
	"KHR_texture_transform":                true,
	"KHR_mesh_quantization":                true,
	"KHR_draco_mesh_compression":           true,
	"EXT_meshopt_compression":              true,
	"KHR_meshopt_compression":              true,
	"KHR_lights_punctual":                  true,
	gltf.ExtMOZLightmap:                    true,
	gltf.ExtLightmap:                       true,
	gltf.ExtVRMCSpringBone:                 true,
	gltf.ExtVRMCSpringBoneExtendedCollider: true,
	gltf.ExtMaterialsPBRSpecularGlossiness: true,
	// MSFT_lod, as kiln mesh -lods writes it: the finest level draws, as a render of the model should show it, and NSGo Game reads the coarser levels through the import sidecar written beside the file.
	"MSFT_lod": true,
}

// UnhandledModelExtensions returns the extensions doc declares in extensionsUsed that NSGo Game ignores, in the order the file lists them. Their data, such as KHR_materials_specular's specular colour, neither renders nor survives kiln mesh or kiln export.
func UnhandledModelExtensions(doc *gltf.Document) []string {
	if doc == nil {
		return nil
	}
	var out []string
	for _, ext := range doc.ExtensionsUsed {
		if !handledModelExtensions[ext] && (ext != extMToon || !mtoonFromToonLooks(doc)) && (ext != extVolume || !volumeOnlyForSubsurface(doc)) {
			out = append(out, ext)
		}
	}
	return out
}

// extVolume is the glTF extension that gives a material a thickness; NSGo Game reads it only as the radius of a subsurface from KHR_materials_diffuse_transmission, and writes it for a solid subsurface.
const extVolume = "KHR_materials_volume"

// volumeOnlyForSubsurface reports whether every material of doc with a KHR_materials_volume extension also has KHR_materials_diffuse_transmission, so the volume only makes its subsurface solid, which NSGo Game reads and writes again.
func volumeOnlyForSubsurface(doc *gltf.Document) bool {
	any := false
	for i := range doc.Materials {
		m := &doc.Materials[i]
		if m.Volume == nil {
			continue
		}
		if m.DiffuseTransmission == nil {
			return false
		}
		any = true
	}
	return any
}

// mtoonFromToonLooks reports whether every material of doc with a VRMC_materials_mtoon extension also carries a ToonLook, which Kiln draws and writes the extension from again, so the extension loses nothing.
func mtoonFromToonLooks(doc *gltf.Document) bool {
	any := false
	for i := range doc.Materials {
		m := &doc.Materials[i]
		if _, ok := m.Extensions[extMToon]; !ok {
			continue
		}
		if _, ok := toonLookOf(m); !ok {
			return false
		}
		any = true
	}
	return any
}

// checkModelExtensions warns about the glTF extensions o's model uses that Kiln drops, since a generated model's look can depend on them (a specular colour factor of 2, say) while nothing else would say they were lost.
func (s *Scene) checkModelExtensions(o *sceneformat.ObjectDoc) (diag.Diagnostic, bool) {
	doc, err := s.Assets.Model(o.Model)
	if err != nil {
		return diag.Diagnostic{}, false
	}
	exts := UnhandledModelExtensions(doc)
	if len(exts) == 0 {
		return diag.Diagnostic{}, false
	}
	noun, fix := "extension", "bake what the extension adds into the base colour, metallic-roughness and normal textures, or re-export the model without it"
	if len(exts) > 1 {
		noun, fix = "extensions", "bake what the extensions add into the base colour, metallic-roughness and normal textures, or re-export the model without them"
	}
	d := diag.Diagnostic{
		Severity: diag.Warning,
		Code:     diag.CodeModelDroppedContent,
		Stage:    diag.StageBuild,
		File:     s.Path,
		Object:   o.ID,
		Message:  fmt.Sprintf("model %q uses the glTF %s %s, which Kiln ignores when it renders the model and drops when it writes it", o.Model, noun, joinEnglish(exts)),
		Fix:      fix,
	}
	d.Field, d.Line, d.Column = s.Locate(o.ID, "model")
	return d, true
}
