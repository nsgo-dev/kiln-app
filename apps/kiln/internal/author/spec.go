// Package author implements the shared authoring pipeline behind both pkg/kiln
// and the kiln CLI: format specifications, fs.FS-confined source loading with
// dependency tracking, cancellable full and draft builds, bounded disk caching,
// and non-rendering diagnostics checks.
package author

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/nsgo-dev/game/pkg/cutscene"
	"github.com/nsgo-dev/game/pkg/jsonschema"
	"github.com/nsgo-dev/game/pkg/resource"
	"github.com/nsgo-dev/game/pkg/sceneformat"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/cad"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/formspec"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/gen"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

// formatNames are the authoring formats kiln schema and kiln spec describe, in the order they list them: kiln's own, then NSGo Game's.
var formatNames = []string{"cad", "sculpt", "assembly", "reference", "texture", "character", "batch", "scene", "material", "animation", "cutscene"}

// Formats returns the names of the authoring formats described by Spec and Schema in canonical order.
func Formats() []string {
	return slices.Clone(formatNames)
}

// ValidFormat reports whether name is a known authoring format.
func ValidFormat(name string) bool {
	return slices.Contains(formatNames, name)
}

// Spec returns the compact language reference `kiln spec <name>` prints.
// When name is empty, it returns the format index `kiln spec` prints.
func Spec(name string) (string, error) {
	if name == "" {
		return SpecIndex()
	}
	if !ValidFormat(name) {
		return "", fmt.Errorf("unknown format %q (want %s)", name, strings.Join(formatNames, ", "))
	}
	if g, ok := gameFormats[name]; ok {
		return gameSpec(name, g)
	}
	f, err := kilnFormat(name)
	if err != nil {
		return "", err
	}
	return formspec.Spec(f), nil
}

// SpecIndex returns the one-line-per-format index printed by `kiln spec` without arguments.
func SpecIndex() (string, error) {
	var b strings.Builder
	b.WriteString("kiln spec <format> prints a format's reference; kiln schema <format> its JSON Schema.\n")
	for _, name := range formatNames {
		title, err := formatTitle(name)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "%s: %s\n", name, strings.TrimPrefix(title, "kiln "+name+": "))
	}
	return b.String(), nil
}

// Specs returns a map from every format name in Formats() to its language reference.
func Specs() (map[string]string, error) {
	out := make(map[string]string, len(formatNames))
	for _, name := range formatNames {
		text, err := Spec(name)
		if err != nil {
			return nil, err
		}
		out[name] = text
	}
	return out, nil
}

// Schema returns the indented JSON Schema of format name ("scene" when empty).
func Schema(name string) ([]byte, error) {
	if name == "" {
		name = "scene"
	}
	if !ValidFormat(name) {
		return nil, fmt.Errorf("unknown format %q (want %s)", name, strings.Join(formatNames, ", "))
	}
	if g, ok := gameFormats[name]; ok {
		s, err := g.schema()
		if err != nil {
			return nil, err
		}
		return s.Marshal()
	}
	f, err := kilnFormat(name)
	if err != nil {
		return nil, err
	}
	return formspec.JSONSchema(f)
}

// KilnFormat returns the formspec description of one of Kiln's own formats.
func KilnFormat(name string) (*formspec.Format, error) {
	return kilnFormat(name)
}

// IsGameFormat reports whether name is one of NSGo Game's upstream formats.
func IsGameFormat(name string) bool {
	_, ok := gameFormats[name]
	return ok
}

// GameFormatExample returns the embedded YAML example for an NSGo Game format.
func GameFormatExample(name string) string {
	return gameFormats[name].example
}

// GameFormatSchema returns the parsed jsonschema.Schema for an NSGo Game format.
func GameFormatSchema(name string) (*jsonschema.Schema, error) {
	g, ok := gameFormats[name]
	if !ok {
		return nil, fmt.Errorf("no game format %q", name)
	}
	return g.schema()
}

func kilnFormat(name string) (*formspec.Format, error) {
	switch name {
	case "cad":
		return cad.Format(), nil
	case "sculpt":
		return scene.SculptFormat()
	case "assembly":
		return scene.AssemblyFormat()
	case "reference":
		return scene.ReferenceFormat()
	case "texture":
		return scene.TextureFormat()
	case "character":
		return gen.CharacterFormat()
	case "batch":
		return BatchFormat()
	}
	return nil, fmt.Errorf("no kiln format %q", name)
}

// gameFormat is one of NSGo Game's formats, described from the JSON Schema of the Go type its loader decodes.
type gameFormat struct {
	root    string
	title   string
	notes   []string
	example string
	schema  func() (*jsonschema.Schema, error)
}

const gameTypes = "Types: s string, b bool, i integer, n number, [t] list, {name:t} mapping. ! required."

// skyKindKeys are the colour and image keys of an environment sky each kind reads, in the order kiln spec scene lists them; sceneformat refuses them on the other kinds, except that physical accepts top and ignores it.
var skyKindKeys = []struct {
	Kind string
	Keys []string
}{
	{"color", []string{"color"}},
	{"gradient", []string{"zenith", "horizon", "ground"}},
	{"hdr", []string{"hdr"}},
	{"procedural", []string{"top", "horizon", "ground"}},
	{"physical", nil},
}

// skyNote is the line of kiln spec scene that says which sky keys each kind reads.
func skyNote() string {
	var b strings.Builder
	b.WriteString("Sky keys by kind:")
	for i, k := range skyKindKeys {
		if i > 0 {
			b.WriteByte(';')
		}
		b.WriteString(" " + k.Kind)
		if len(k.Keys) == 0 {
			b.WriteString(" none")
		}
		for _, key := range k.Keys {
			b.WriteString(" " + key)
		}
	}
	b.WriteString(". horizonCurve shapes procedural skies, sunDiskScale procedural and physical ones, rotation every kind but color.")
	return b.String()
}

var gameFormats = map[string]gameFormat{
	"scene": {
		root:  "Scene",
		title: "kiln scene: *.scene.yaml, NSGo Game scenes (version 4) of objects, cameras, lights, materials and models; check with kiln check <file>, render with kiln render <file>",
		notes: []string{"Axes: +Y up, +Z toward the default camera. Lengths m, rot* and angles rad unless named *Deg. " + gameTypes + " Full descriptions: kiln schema scene.", skyNote()},
		schema: func() (*jsonschema.Schema, error) {
			return sceneformat.SceneSchema(nil)
		},
	},
	"material": {
		root:  "Material",
		title: "kiln material: *.material.yaml, NSGo Game surface materials a scene object names with material: <path>; preview with kiln material <file>",
		notes: []string{
			"Colours are CSS colours such as '#rrggbb'; factors run 0..1. " + gameTypes + " Full descriptions: kiln schema material.",
			"The raster renderers draw every key. -renderer pathtrace shades the rasterizer's metallic-roughness model from baseColor, texture, procedural, metallic, roughness, clearcoat, clearcoatRoughness, sheen, subsurface, transmission, ior, emissive, opacity, alpha, doubleSided, unlit, vertexColors, filter, repeat, uv (triplanar included) and the normal, orm, metallic, roughness and emissive maps; it ignores the other keys, including anisotropy, blend, toon shading, toon, outline, rim, backlight and shader.",
			"On an object with a model or gridMap, material replaces every glTF material, textures included; add materialOverlay: true to the object to keep them and lay only the file's shading, toon, outline and rim over each.",
		},
		example: `type: material
version: 1
name: Glass
baseColor: '#dfe8ee'
roughness: 0.05
transmission: 0.9
ior: 1.5
`,
		schema: func() (*jsonschema.Schema, error) {
			return resource.KindSchema(resource.KindMaterial, jsonschema.Options{})
		},
	},
	"animation": {
		root:  "Animation",
		title: "kiln animation: *.animation.yaml, NSGo Game keyframe clips a cutscene's animation track plays; check with kiln check <scene> -anim <cutscene>",
		notes: []string{
			"Times and length s. Values are the scene's own transform fields (x, y, posZ, rotX..rotZ rad, scaleX..scaleZ) or 3D property paths (light.*, camera.*, material.*, morph.*). " + gameTypes + " Full descriptions: kiln schema animation.",
			"A track's extrapolate continues past its last key only up to length: a cutscene clip that plays the animation longer without loop holds the value at length, so set length to the time the clip plays and let the keys cover one cycle.",
		},
		example: `type: animation
version: 1
name: Spin
length: 2
loop: true
tracks:
  - target: wheel
    property: rotZ
    keys: [{time: 0, value: 0}, {time: 2, value: -6.2831855}]
`,
		schema: func() (*jsonschema.Schema, error) {
			return resource.KindSchema(resource.KindAnimation, jsonschema.Options{})
		},
	},
	"cutscene": {
		root:  "Cutscene",
		title: "kiln cutscene: *.cutscene.yaml, NSGo Game timeline cutscenes of camera, animation and property tracks over a scene; render with kiln frames <scene> -anim <file>",
		notes: []string{"Durations are Go duration strings such as 1.5s or 250ms. " + gameTypes + " Full descriptions: kiln schema cutscene."},
		example: `version: 2
kind: timeline
scene: bike.scene.yaml
length: 2s
tracks:
  - id: spin
    kind: animation
    target: bike
    clips:
      - {start: 0s, duration: 2s, animation: spin.animation.yaml}
`,
		schema: func() (*jsonschema.Schema, error) {
			return cutscene.Schema(cutscene.CurrentVersion, jsonschema.Options{})
		},
	},
}

func formatTitle(name string) (string, error) {
	if g, ok := gameFormats[name]; ok {
		return g.title, nil
	}
	f, err := kilnFormat(name)
	if err != nil {
		return "", err
	}
	return f.Title, nil
}

// gameSpec renders the JSON Schema of an NSGo Game format as a reference in the same notation as kiln's own formats: the file's keys, then each definition's, every key with its type, without descriptions.
func gameSpec(name string, g gameFormat) (string, error) {
	data, err := Schema(name)
	if err != nil {
		return "", err
	}
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(g.title + "\n")
	for _, n := range g.notes {
		b.WriteString(n + "\n")
	}
	writeSchemaObject(&b, g.root, root)
	defs, _ := root["definitions"].(map[string]any)
	names := make([]string, 0, len(defs))
	for k := range defs {
		names = append(names, k)
	}
	slices.Sort(names)
	for _, n := range names {
		if d, ok := defs[n].(map[string]any); ok {
			writeSchemaObject(&b, strings.TrimSuffix(n, "Doc"), d)
		}
	}
	if g.example != "" {
		b.WriteString("Example:\n" + g.example)
	}
	return b.String(), nil
}

func writeSchemaObject(b *strings.Builder, name string, s map[string]any) {
	props, _ := s["properties"].(map[string]any)
	if len(props) == 0 {
		fmt.Fprintf(b, "%s: %s\n", name, schemaLabel(s))
		return
	}
	req := map[string]bool{}
	if r, ok := s["required"].([]any); ok {
		for _, x := range r {
			req[x.(string)] = true
		}
	}
	keys := make([]string, 0, len(props))
	for k := range props {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	fmt.Fprintf(b, "%s: ", name)
	for i, k := range keys {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(k)
		if req[k] {
			b.WriteByte('!')
		}
		b.WriteByte(':')
		p, _ := props[k].(map[string]any)
		b.WriteString(schemaLabel(p))
	}
	b.WriteByte('\n')
}

func schemaLabel(s map[string]any) string {
	if ref, ok := s["$ref"].(string); ok {
		return strings.TrimSuffix(ref[strings.LastIndex(ref, "/")+1:], "Doc")
	}
	if c, ok := s["const"]; ok {
		return fmt.Sprint(c)
	}
	if e, ok := s["enum"].([]any); ok {
		vs := make([]string, len(e))
		for i, v := range e {
			vs[i] = fmt.Sprint(v)
		}
		return strings.Join(vs, "|")
	}
	for _, k := range []string{"anyOf", "oneOf"} {
		if alts, ok := s[k].([]any); ok {
			ls := make([]string, len(alts))
			for i, a := range alts {
				am, _ := a.(map[string]any)
				ls[i] = schemaLabel(am)
			}
			return strings.Join(ls, "|")
		}
	}
	switch t := s["type"].(type) {
	case string:
		switch t {
		case "string":
			return "s"
		case "number":
			return "n"
		case "integer":
			return "i"
		case "boolean":
			return "b"
		case "array":
			items, _ := s["items"].(map[string]any)
			return "[" + schemaLabel(items) + "]"
		case "object":
			if ap, ok := s["additionalProperties"].(map[string]any); ok {
				return "{name:" + schemaLabel(ap) + "}"
			}
			if props, ok := s["properties"].(map[string]any); ok && len(props) > 0 {
				var b strings.Builder
				writeSchemaObject(&b, "", s)
				return "{" + strings.TrimSuffix(strings.TrimPrefix(b.String(), ": "), "\n") + "}"
			}
			return "{}"
		}
		return t
	case []any:
		ls := make([]string, len(t))
		for i, x := range t {
			ls[i] = schemaLabel(map[string]any{"type": x})
		}
		return strings.Join(ls, "|")
	}
	return "any"
}
