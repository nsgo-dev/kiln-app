package scene

import (
	"strconv"
	"strings"

	"github.com/nsgo-dev/game/pkg/loaderr"
	"github.com/nsgo-dev/game/pkg/sceneformat"
	"go.yaml.in/yaml/v3"
)

// walkDoc calls fn for every object of doc depth first in document order, with its parent object (nil at the top of a layer) and its loaderr path, such as "layers[0].objects[3].children[1]".
func walkDoc(doc *sceneformat.SceneDoc, fn func(o, parent *sceneformat.ObjectDoc, path string)) {
	if doc == nil {
		return
	}
	var walk func(objs []sceneformat.ObjectDoc, parent *sceneformat.ObjectDoc, base, key string)
	walk = func(objs []sceneformat.ObjectDoc, parent *sceneformat.ObjectDoc, base, key string) {
		for i := range objs {
			o := &objs[i]
			p := loaderr.Join(base, key, i)
			fn(o, parent, p)
			walk(o.Children, o, p, "children")
		}
	}
	for li := range doc.Layers {
		walk(doc.Layers[li].Objects, nil, loaderr.Path("layers", li), "objects")
	}
}

// objectPaths returns the object ids of doc in document order and the loaderr path of each id. When an id repeats, its first occurrence wins.
func objectPaths(doc *sceneformat.SceneDoc) (order []string, paths map[string]string) {
	paths = make(map[string]string)
	walkDoc(doc, func(o, _ *sceneformat.ObjectDoc, path string) {
		order = append(order, o.ID)
		if _, dup := paths[o.ID]; !dup {
			paths[o.ID] = path
		}
	})
	return order, paths
}

// ObjectPath returns the loaderr path of the object id in the scene file, such as "layers[0].objects[3].children[1]". An id that an instanced scene introduced ("outer/inner") resolves to the instancing object "outer", the closest place in this file. It reports false for an id the file does not hold.
func (s *Scene) ObjectPath(id string) (string, bool) {
	if p, ok := s.paths[id]; ok {
		return p, true
	}
	for i := strings.LastIndexByte(id, '/'); i > 0; i = strings.LastIndexByte(id[:i], '/') {
		if p, ok := s.paths[id[:i]]; ok {
			return p, true
		}
	}
	return "", false
}

// Locate returns the loaderr path of field (a path relative to the object, such as "csg.points[2]", or "" for the object itself) on the object id, and the 1-based line and column of that path in the scene file. A field the file does not spell out resolves to the object's own line, as loaderr.FindField does. An unknown id gives "", 0, 0.
func (s *Scene) Locate(id, field string) (path string, line, col int) {
	base, ok := s.ObjectPath(id)
	if !ok {
		return "", 0, 0
	}
	path = joinField(base, field)
	line, col = loaderr.FindField(s.Data, path)
	return path, line, col
}

// joinField appends field, a path as loaderr.Path writes it, to base.
func joinField(base, field string) string {
	switch {
	case field == "":
		return base
	case base == "":
		return field
	case field[0] == '[':
		return base + field
	}
	return base + "." + field
}

// pointerPath converts a JSON Pointer (RFC 6901) into the document value v, as jsonschema.DecodeYAML returns it, into a loaderr path: a step into an array is an index, any other a key. A step past what v holds is an index when it is a decimal number.
func pointerPath(v any, ptr string) string {
	if ptr == "" {
		return ""
	}
	steps := strings.Split(strings.TrimPrefix(ptr, "/"), "/")
	parts := make([]any, 0, len(steps))
	for _, step := range steps {
		step = strings.ReplaceAll(strings.ReplaceAll(step, "~1", "/"), "~0", "~")
		switch cur := v.(type) {
		case map[string]any:
			parts = append(parts, step)
			v = cur[step]
		case []any:
			i, err := strconv.Atoi(step)
			if err != nil || i < 0 {
				parts = append(parts, step)
				v = nil
				continue
			}
			parts = append(parts, i)
			v = nil
			if i < len(cur) {
				v = cur[i]
			}
		default:
			if i, err := strconv.Atoi(step); err == nil && i >= 0 {
				parts = append(parts, i)
			} else {
				parts = append(parts, step)
			}
			v = nil
		}
	}
	return loaderr.Path(parts...)
}

// scalarAt returns the text of the scalar at path, a loaderr path such as "layers[0].objects[3].z", in the YAML document root, as the file spells it, so a finding can quote a value that parsing converted, such as a fraction an integer field truncated. It reports false when the path does not lead to a scalar.
func scalarAt(root *yaml.Node, path string) (string, bool) {
	n := nodeAtPath(root, path)
	if n == nil || n.Kind != yaml.ScalarNode {
		return "", false
	}
	return n.Value, true
}

func nodeAtPath(root *yaml.Node, path string) *yaml.Node {
	if root == nil || len(root.Content) == 0 {
		return nil
	}
	n := root.Content[0]
	for _, seg := range strings.Split(path, ".") {
		key, rest, _ := strings.Cut(seg, "[")
		if key != "" {
			if n = mappingValue(n, key); n == nil {
				return nil
			}
		}
		for rest != "" {
			idx, after, ok := strings.Cut(rest, "]")
			i, err := strconv.Atoi(idx)
			if !ok || err != nil || n.Kind != yaml.SequenceNode || i < 0 || i >= len(n.Content) {
				return nil
			}
			n = n.Content[i]
			rest = strings.TrimPrefix(after, "[")
		}
	}
	return n
}

// mappingValue returns the value under key in the mapping n, or nil.
func mappingValue(n *yaml.Node, key string) *yaml.Node {
	if n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}
