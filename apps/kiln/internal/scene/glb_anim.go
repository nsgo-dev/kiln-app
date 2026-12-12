package scene

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
)

// GLBNodeChannel is one sampled node track of a GLBNodeAnimation: Path "rotation" holds four values (x, y, z, w) per time, "translation" and "scale" three, and "weights" one scalar per morph target.
type GLBNodeChannel struct {
	Node   int
	Path   string
	Values []float32
	// Times overrides the shared sample grid for an authored curve. Cubic keys store an incoming tangent, value and outgoing tangent.
	Times         []float32
	Interpolation string
}

// GLBNodeAnimation is a glTF animation whose channels target node indices of an existing document.
type GLBNodeAnimation struct {
	Name     string
	Times    []float32
	Channels []GLBNodeChannel
	// Events are written to the animation's extras as NSGo Game clip events, which anim3d.ClipFromGLTF attaches to the clip.
	Events []GLBClipEvent
}

// GLBClipEvent is a named event at Time seconds into a GLBNodeAnimation, with an optional payload and structured data.
type GLBClipEvent struct {
	Time    float32        `json:"time"`
	Name    string         `json:"name"`
	Payload string         `json:"payload,omitempty"`
	Data    map[string]any `json:"data,omitempty"`
}

// AppendGLBAnimations adds anims to the binary glTF glb, leaving every other part of it as it was, and returns the new file and the names of the animations it replaced: an existing animation with the name of a new one is dropped, so a clip player that looks a clip up by name finds the new one.
func AppendGLBAnimations(glb []byte, anims []GLBNodeAnimation) ([]byte, []string, error) {
	if len(glb) < 20 || binary.LittleEndian.Uint32(glb[0:4]) != 0x46546C67 || binary.LittleEndian.Uint32(glb[16:20]) != 0x4E4F534A {
		return nil, nil, errors.New("append glb animations: not a binary glTF with a JSON chunk")
	}
	jLen := int(binary.LittleEndian.Uint32(glb[12:16]))
	if 20+jLen > len(glb) {
		return nil, nil, errors.New("append glb animations: truncated JSON chunk")
	}
	var bin []byte
	if rest := glb[20+jLen:]; len(rest) >= 8 {
		bLen := int(binary.LittleEndian.Uint32(rest[0:4]))
		if 8+bLen > len(rest) || binary.LittleEndian.Uint32(rest[4:8]) != 0x004E4942 {
			return nil, nil, errors.New("append glb animations: malformed BIN chunk")
		}
		bin = append([]byte(nil), rest[8:8+bLen]...)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(glb[20:20+jLen], &doc); err != nil {
		return nil, nil, fmt.Errorf("append glb animations: %w", err)
	}
	var (
		buffers     []map[string]json.RawMessage
		bufferViews []json.RawMessage
		accessors   []json.RawMessage
		animations  []json.RawMessage
		nodes       []json.RawMessage
	)
	for key, dst := range map[string]any{"buffers": &buffers, "bufferViews": &bufferViews, "accessors": &accessors, "animations": &animations, "nodes": &nodes} {
		if raw, ok := doc[key]; ok {
			if err := json.Unmarshal(raw, dst); err != nil {
				return nil, nil, fmt.Errorf("append glb animations: %s: %w", key, err)
			}
		}
	}
	// The GLB's own buffer is the first, without a uri; one is added when the file has none.
	if len(buffers) == 0 {
		buffers = []map[string]json.RawMessage{{}}
	} else if _, external := buffers[0]["uri"]; external {
		return nil, nil, errors.New("append glb animations: the first buffer has a uri, so it is not the GLB's BIN chunk")
	}

	newNames := map[string]bool{}
	for _, a := range anims {
		newNames[a.Name] = true
	}
	var replaced []string
	kept := animations[:0]
	for _, raw := range animations {
		var a struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(raw, &a); err == nil && a.Name != "" && newNames[a.Name] {
			replaced = append(replaced, a.Name)
			continue
		}
		kept = append(kept, raw)
	}
	animations = kept

	// addAccessor appends values as a tightly packed float accessor of type typ in its own buffer view and returns its index.
	addAccessor := func(values []float32, typ string, comps int, minmax bool) int {
		for len(bin)%4 != 0 {
			bin = append(bin, 0)
		}
		off := len(bin)
		for _, v := range values {
			bin = binary.LittleEndian.AppendUint32(bin, math.Float32bits(v))
		}
		bv, _ := json.Marshal(map[string]any{"buffer": 0, "byteOffset": off, "byteLength": 4 * len(values)})
		bufferViews = append(bufferViews, bv)
		acc := map[string]any{"bufferView": len(bufferViews) - 1, "componentType": 5126, "count": len(values) / comps, "type": typ}
		if minmax {
			lo, hi := values[0], values[0]
			for _, v := range values {
				lo, hi = min(lo, v), max(hi, v)
			}
			acc["min"], acc["max"] = []float32{lo}, []float32{hi}
		}
		ab, _ := json.Marshal(acc)
		accessors = append(accessors, ab)
		return len(accessors) - 1
	}
	// Decode morph metadata only for weight tracks. glTF stores their frame vectors as one flat SCALAR accessor.
	var meshes []struct {
		Primitives []struct{ Targets []json.RawMessage }
	}
	for _, a := range anims {
		if len(a.Times) == 0 {
			return nil, nil, fmt.Errorf("append glb animations: %q has no keyframes", a.Name)
		}
		sharedInput := -1
		type sampler struct {
			Input         int    `json:"input"`
			Output        int    `json:"output"`
			Interpolation string `json:"interpolation"`
		}
		type target struct {
			Node int    `json:"node"`
			Path string `json:"path"`
		}
		type channel struct {
			Sampler int    `json:"sampler"`
			Target  target `json:"target"`
		}
		var samplers []sampler
		var channels []channel
		for _, ch := range a.Channels {
			if ch.Node < 0 || ch.Node >= len(nodes) {
				return nil, nil, fmt.Errorf("append glb animations: %q: node %d is out of range", a.Name, ch.Node)
			}
			typ, comps := "VEC3", 3
			switch ch.Path {
			case "translation", "scale":
			case "rotation":
				typ, comps = "VEC4", 4
			case "weights":
				if meshes == nil {
					if err := json.Unmarshal(doc["meshes"], &meshes); err != nil {
						return nil, nil, fmt.Errorf("append glb animations: morph meshes: %w", err)
					}
				}
				var node struct{ Mesh *int }
				if err := json.Unmarshal(nodes[ch.Node], &node); err != nil || node.Mesh == nil || *node.Mesh < 0 || *node.Mesh >= len(meshes) {
					return nil, nil, fmt.Errorf("append glb animations: node %d has no morph mesh", ch.Node)
				}
				prims := meshes[*node.Mesh].Primitives
				if len(prims) == 0 || len(prims[0].Targets) == 0 {
					return nil, nil, fmt.Errorf("append glb animations: node %d has no morph targets", ch.Node)
				}
				typ, comps = "SCALAR", len(prims[0].Targets)
			default:
				return nil, nil, fmt.Errorf("append glb animations: %q: unsupported path %q", a.Name, ch.Path)
			}
			times, input := a.Times, sharedInput
			if ch.Times != nil {
				times = ch.Times
				if len(times) == 0 {
					return nil, nil, fmt.Errorf("append glb animations: %q: empty channel times", a.Name)
				}
				for i, t := range times {
					if t < 0 || math.IsNaN(float64(t)) || math.IsInf(float64(t), 0) || i > 0 && t <= times[i-1] {
						return nil, nil, fmt.Errorf("append glb animations: %q: invalid channel time at key %d", a.Name, i)
					}
				}
				input = addAccessor(times, "SCALAR", 1, true)
			} else if sharedInput < 0 {
				sharedInput = addAccessor(times, "SCALAR", 1, true)
				input = sharedInput
			}
			mode, width := ch.Interpolation, comps
			switch mode {
			case "":
				mode = "LINEAR"
			case "LINEAR", "STEP":
			case "CUBICSPLINE":
				if len(times) < 2 {
					return nil, nil, fmt.Errorf("append glb animations: %q: cubic channel needs two keys", a.Name)
				}
				width *= 3
			default:
				return nil, nil, fmt.Errorf("append glb animations: %q: unknown interpolation %q", a.Name, mode)
			}
			if len(ch.Values) != width*len(times) {
				return nil, nil, fmt.Errorf("append glb animations: %q: node %d %s has %d values for %d times", a.Name, ch.Node, ch.Path, len(ch.Values), len(times))
			}
			if typ == "SCALAR" {
				comps = 1
			}
			samplers = append(samplers, sampler{Input: input, Output: addAccessor(ch.Values, typ, comps, false), Interpolation: mode})
			channels = append(channels, channel{Sampler: len(samplers) - 1, Target: target{Node: ch.Node, Path: ch.Path}})
		}
		type extras struct {
			Events []GLBClipEvent `json:"events"`
		}
		var ex *extras
		if len(a.Events) > 0 {
			ex = &extras{a.Events}
		}
		ab, err := json.Marshal(struct {
			Name     string    `json:"name"`
			Channels []channel `json:"channels"`
			Samplers []sampler `json:"samplers"`
			Extras   *extras   `json:"extras,omitempty"`
		}{a.Name, channels, samplers, ex})
		if err != nil {
			return nil, nil, err
		}
		animations = append(animations, ab)
	}
	bl, _ := json.Marshal(len(bin))
	buffers[0]["byteLength"] = bl
	for key, v := range map[string]any{"buffers": buffers, "bufferViews": bufferViews, "accessors": accessors, "animations": animations} {
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, nil, err
		}
		doc[key] = raw
	}
	jb, err := json.Marshal(doc)
	if err != nil {
		return nil, nil, err
	}
	return packGLB(jb, bin), replaced, nil
}

// SetGLBExtension sets the root extension name of the binary glTF glb to value and lists it in extensionsUsed, leaving every other part of the file as it was.
func SetGLBExtension(glb []byte, name string, value json.RawMessage) ([]byte, error) {
	if len(glb) < 20 || binary.LittleEndian.Uint32(glb[0:4]) != 0x46546C67 || binary.LittleEndian.Uint32(glb[16:20]) != 0x4E4F534A {
		return nil, errors.New("set glb extension: not a binary glTF with a JSON chunk")
	}
	jLen := int(binary.LittleEndian.Uint32(glb[12:16]))
	if 20+jLen > len(glb) {
		return nil, errors.New("set glb extension: truncated JSON chunk")
	}
	var bin []byte
	if rest := glb[20+jLen:]; len(rest) >= 8 {
		bLen := int(binary.LittleEndian.Uint32(rest[0:4]))
		if 8+bLen > len(rest) || binary.LittleEndian.Uint32(rest[4:8]) != 0x004E4942 {
			return nil, errors.New("set glb extension: malformed BIN chunk")
		}
		bin = rest[8 : 8+bLen]
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(glb[20:20+jLen], &doc); err != nil {
		return nil, fmt.Errorf("set glb extension: %w", err)
	}
	exts := map[string]json.RawMessage{}
	var used []string
	if raw, ok := doc["extensions"]; ok {
		if err := json.Unmarshal(raw, &exts); err != nil {
			return nil, fmt.Errorf("set glb extension: extensions: %w", err)
		}
	}
	if raw, ok := doc["extensionsUsed"]; ok {
		if err := json.Unmarshal(raw, &used); err != nil {
			return nil, fmt.Errorf("set glb extension: extensionsUsed: %w", err)
		}
	}
	exts[name] = value
	if !slices.Contains(used, name) {
		used = append(used, name)
	}
	for key, v := range map[string]any{"extensions": exts, "extensionsUsed": used} {
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		doc[key] = raw
	}
	jb, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return packGLB(jb, bin), nil
}
