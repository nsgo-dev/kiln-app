package scene

import (
	"bytes"
	"fmt"
	"strconv"

	"github.com/nsgo-dev/game/pkg/math3d"
	"go.yaml.in/yaml/v3"
)

// TranslateCloth returns a new scene document. A translation moves the entire rest grid including its pins.
func (s *Scene) TranslateCloth(id string, delta math3d.Vec3) ([]byte, error) {
	c := s.Built.Cloths[id]
	path, ok := s.paths[id]
	if !ok || c == nil {
		return nil, fmt.Errorf("cloth %q must be declared directly in this scene", id)
	}
	if len(c.Node.Children()) != 0 {
		return nil, fmt.Errorf("moving cloth %q would move its children", id)
	}
	if parent := c.Node.Parent(); parent != nil {
		inv, ok := parent.WorldMatrix().Inverse()
		if !ok {
			return nil, fmt.Errorf("cloth %q has a singular parent transform", id)
		}
		delta = inv.TransformDir(delta)
	}
	var root yaml.Node
	if err := yaml.Unmarshal(s.Data, &root); err != nil {
		return nil, err
	}
	obj := nodeAtPath(&root, path)
	if obj == nil || obj.Kind != yaml.MappingNode || obj.Anchor != "" {
		return nil, fmt.Errorf("cannot edit shared or indirect cloth %q", id)
	}
	pos := c.Node.Local.Pos.Add(delta)
	for i, key := range []string{"x", "y", "posZ"} {
		if [3]float32{delta.X, delta.Y, delta.Z}[i] == 0 {
			continue
		}
		value := mappingValue(obj, key)
		if value == nil {
			value = &yaml.Node{Kind: yaml.ScalarNode}
			obj.Content = append(obj.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value)
		}
		if value.Kind != yaml.ScalarNode || value.Anchor != "" {
			return nil, fmt.Errorf("cannot edit shared coordinate %s.%s", id, key)
		}
		value.Tag = "!!float"
		value.Style = 0
		value.Value = strconv.FormatFloat(float64([3]float32{pos.X, pos.Y, pos.Z}[i]), 'g', -1, 32)
	}
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(&root); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
