package scene

import (
	"encoding/binary"
	"encoding/json"
	"slices"
	"testing"
)

// TestSetGLBExtension sets a root extension on a GLB that already has others: they and every other part of the JSON and the BIN chunk are kept, the new one is listed in extensionsUsed once, and setting it again replaces it.
func TestSetGLBExtension(t *testing.T) {
	bin := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	src := `{"asset":{"version":"2.0"},"extensionsUsed":["KHR_materials_unlit","VRMC_vrm"],"extensions":{"VRMC_vrm":{"specVersion":"1.0"}},"buffers":[{"byteLength":8}]}`
	glb := packGLB([]byte(src), bin)
	for _, v := range []string{`{"specVersion":"1.0","springs":[]}`, `{"specVersion":"1.0","springs":[{"name":"Hair0"}]}`} {
		out, err := SetGLBExtension(glb, "VRMC_springBone", json.RawMessage(v))
		if err != nil {
			t.Fatal(err)
		}
		jLen := int(binary.LittleEndian.Uint32(out[12:16]))
		var doc struct {
			Asset          map[string]string          `json:"asset"`
			ExtensionsUsed []string                   `json:"extensionsUsed"`
			Extensions     map[string]json.RawMessage `json:"extensions"`
			Buffers        []map[string]int           `json:"buffers"`
		}
		if err := json.Unmarshal(out[20:20+jLen], &doc); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(doc.ExtensionsUsed, []string{"KHR_materials_unlit", "VRMC_vrm", "VRMC_springBone"}) {
			t.Errorf("extensionsUsed = %v", doc.ExtensionsUsed)
		}
		if string(doc.Extensions["VRMC_vrm"]) != `{"specVersion":"1.0"}` || string(doc.Extensions["VRMC_springBone"]) != v || len(doc.Extensions) != 2 {
			t.Errorf("extensions = %s", doc.Extensions)
		}
		if doc.Asset["version"] != "2.0" || len(doc.Buffers) != 1 || doc.Buffers[0]["byteLength"] != 8 {
			t.Errorf("asset %v, buffers %v", doc.Asset, doc.Buffers)
		}
		if rest := out[20+jLen:]; len(rest) != 16 || binary.LittleEndian.Uint32(rest[4:8]) != 0x004E4942 || !slices.Equal(rest[8:], bin) {
			t.Errorf("BIN chunk = %v", rest)
		}
		glb = out
	}
}

func TestGLBAnimationCurveValidation(t *testing.T) {
	glb := packGLB([]byte(`{"asset":{"version":"2.0"},"nodes":[{}]}`), nil)
	for _, c := range []GLBNodeChannel{
		{Interpolation: "STEP", Times: []float32{0, 0}},
		{Interpolation: "STEP", Times: []float32{0, -1}},
		{Interpolation: "STEP", Times: []float32{}},
		{Interpolation: "CUBICSPLINE", Times: []float32{0, 1}},
		{Interpolation: "BEZIER"},
	} {
		c.Path, c.Values = "translation", make([]float32, 6)
		if _, _, err := AppendGLBAnimations(glb, []GLBNodeAnimation{{Name: "invalid", Times: []float32{0, 1}, Channels: []GLBNodeChannel{c}}}); err == nil {
			t.Errorf("accepted invalid curve %+v", c)
		}
	}
}
