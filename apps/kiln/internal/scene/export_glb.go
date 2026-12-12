package scene

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"

	"github.com/nsgo-dev/game/pkg/scenemodel"
)

// NeedsFullGLBExport reports whether b contains glTF skins, non-baseColor PBR maps, unlit materials or KHR_materials_transmission (factor or map), which kiln mesh and sculpt write with EncodeGLBFull rather than flattened, so a skinned or mapped asset keeps its hierarchy, skin and maps.
func NeedsFullGLBExport(b *scenemodel.Built) bool {
	if b == nil {
		return false
	}
	if len(b.Skins) > 0 {
		return true
	}
	for _, d := range b.Drawables {
		if d == nil || d.Node == nil || !nodeChainVisible(d.Node) {
			continue
		}
		if d.Skin != nil {
			return true
		}
		for pi := range d.Parts {
			p := &d.Parts[pi]
			if p.Skin != nil {
				return true
			}
			m := p.Material
			if m.NormalTexture != nil || m.MetallicRoughnessTexture != nil || m.RoughnessTexture != nil ||
				m.OcclusionTexture != nil || m.EmissiveTexture != nil || m.Unlit ||
				m.Transmission > 0 || m.TransmissionTexture != nil {
				return true
			}
		}
	}
	return false
}

// EncodeGLBFull serializes b with scenemodel.ExportGLB: rigid and skinned meshes with COLOR_0, glTF skins, PBR maps with their samplers and KHR_texture_transform, unlit, transmissive, clearcoat, sheen and thin or solid subsurface materials, the toon looks its parts draw with (EncodeGLBToon), a standalone roughness map composed into a metallic-roughness map, scene cameras, the cutscene camera node and the TRS animation clips anims. A material map that carries only KTX2 data is an error, since the exporter embeds PNG images only and would drop it.
func EncodeGLBFull(b *scenemodel.Built, anims []scenemodel.GLBAnimation) ([]byte, error) {
	out, _, err := ExportGLB(b, anims)
	return out, err
}

// ExportGLB is EncodeGLBFull that also returns what the exporter wrote and what it left out (ExportedSkips), so a caller can report the counts it wrote and every dropped attribute.
func ExportGLB(b *scenemodel.Built, anims []scenemodel.GLBAnimation) ([]byte, scenemodel.ExportReport, error) {
	var report scenemodel.ExportReport
	if b == nil {
		return nil, report, errors.New("scene: nil built scene")
	}
	// The exporter writes no material extras, so EncodeGLBToon writes the looks the parts draw with into what it wrote.
	out, err := EncodeGLBToon(b, nil, func() ([]byte, error) {
		var buf bytes.Buffer
		err := scenemodel.ExportGLB(b, &buf, scenemodel.ExportOptions{Animations: anims, Cameras: true, Report: &report})
		return buf.Bytes(), err
	})
	report.Skipped = ExportedSkips(report.Skipped)
	if err != nil {
		return nil, report, err
	}
	for _, sk := range report.Skipped {
		if sk.Kind == "ktx2_texture" {
			return nil, report, fmt.Errorf("scene: material %q: %s carries only KTX2 data, which a GLB export cannot embed", sk.Target, sk.Detail)
		}
	}
	return out, report, nil
}

// ExportedSkips is skipped, what scenemodel.ExportGLB reported leaving out while EncodeGLBToon's encode ran, as the written file has it: each target under the name its material is exported under, without the toon shading and outline EncodeGLBToon writes into the extras of a material it marked.
func ExportedSkips(skipped []scenemodel.ExportSkipped) []scenemodel.ExportSkipped {
	out := skipped[:0:0]
	for _, sk := range skipped {
		if sk.Kind == "material_property" && (sk.Detail == "shading: toon" || sk.Detail == "outline") && strings.Contains(sk.Target, toonNameMark) {
			continue
		}
		sk.Target = ExportedMaterialName(sk.Target)
		out = append(out, sk)
	}
	return out
}

func packGLB(jsonBytes, binBytes []byte) []byte {
	jPad := (4 - len(jsonBytes)%4) % 4
	bPad := (4 - len(binBytes)%4) % 4
	jLen := len(jsonBytes) + jPad
	bLen := len(binBytes) + bPad
	total := 12 + 8 + jLen
	if len(binBytes) > 0 {
		total += 8 + bLen
	}
	out := make([]byte, 0, total)
	var hdr [12]byte
	binary.LittleEndian.PutUint32(hdr[0:4], 0x46546C67) // "glTF"
	binary.LittleEndian.PutUint32(hdr[4:8], 2)
	binary.LittleEndian.PutUint32(hdr[8:12], uint32(total))
	out = append(out, hdr[:]...)

	var ch [8]byte
	binary.LittleEndian.PutUint32(ch[0:4], uint32(jLen))
	binary.LittleEndian.PutUint32(ch[4:8], 0x4E4F534A) // "JSON"
	out = append(out, ch[:]...)
	out = append(out, jsonBytes...)
	for range jPad {
		out = append(out, 0x20)
	}
	if len(binBytes) > 0 {
		binary.LittleEndian.PutUint32(ch[0:4], uint32(bLen))
		binary.LittleEndian.PutUint32(ch[4:8], 0x004E4942) // "BIN\0"
		out = append(out, ch[:]...)
		out = append(out, binBytes...)
		for range bPad {
			out = append(out, 0x00)
		}
	}
	return out
}
