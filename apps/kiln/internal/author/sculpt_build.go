package author

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/nsgo-dev/game/pkg/scenemodel"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

// SculptOptions are the build settings of kiln sculpt's flags, which an assembly's sculpt part sets with build:, so the CLI and the library build a sculpt the same way.
type SculptOptions struct {
	Resolution    int
	Smooth        int
	Decimate      float64
	TargetTris    int
	UnwrapUV      bool
	Center        bool
	Ground        bool
	NormalizeSize float64
	// ColorTexture, NormalMap, AOMap and ORMMap are auto, off or a texture size, as their flags take them.
	ColorTexture string
	NormalMap    string
	AOMap        string
	ORMMap       string
	AORadius     float64
	// AOStrength is -1 for the file's aoStrength or 1.
	AOStrength   float64
	Pose         string
	PreviewShape string
	// Format is the output's format; only a .glb carries materials, baked maps and morph targets.
	Format string
	// UVAtlas is the texture size the UV charts are packed for when UnwrapUV is set and no map bakes; 0 leaves it to the unwrapper.
	UVAtlas int
	// Vars replace the file's params and seed: kiln sculpt's -param and -seed, or an assembly part's params and the assembly's seed.
	Vars scene.Vars
	// Name names the mesh of a file that sets no name.
	Name string
}

// DefaultSculptOptions are kiln sculpt's flag defaults.
func DefaultSculptOptions() SculptOptions {
	return SculptOptions{Smooth: 2, ColorTexture: "auto", NormalMap: "auto", AOMap: "auto", ORMMap: "auto", AOStrength: -1, Format: "glb"}
}

// AssemblySculptOptions are the kiln sculpt settings a sculpt part builds with: kiln sculpt's defaults, then the part's material, bakePBR and texSize, then its build.
func AssemblySculptOptions(part scene.AssemblyPart) SculptOptions {
	o := DefaultSculptOptions()
	texSize := part.TexSize
	if texSize == 0 {
		texSize = 512
	}
	if part.Material != "" {
		// The procedural material replaces the sculpt's own, so only its UVs are needed.
		o.ColorTexture, o.NormalMap, o.AOMap, o.ORMMap = "off", "off", "off", "off"
		o.UnwrapUV, o.UVAtlas = true, texSize
	}
	if part.BakePBR {
		size := strconv.Itoa(texSize)
		o.ColorTexture, o.NormalMap, o.AOMap, o.ORMMap = size, size, size, size
	}
	if bd := part.Build; bd != nil {
		o.Resolution, o.Decimate, o.TargetTris, o.AORadius, o.Pose = bd.Resolution, bd.Decimate, bd.TargetTris, bd.AORadius, bd.Pose
		if bd.Smooth != nil {
			o.Smooth = *bd.Smooth
		}
		if bd.AOStrength != nil {
			o.AOStrength = *bd.AOStrength
		}
		for _, m := range []struct {
			dst *string
			v   string
		}{{&o.ColorTexture, bd.ColorTexture}, {&o.NormalMap, bd.NormalMap}, {&o.AOMap, bd.AOMap}, {&o.ORMMap, bd.ORMMap}} {
			if m.v != "" {
				*m.dst = m.v
			}
		}
	}
	return o
}

// SculptBuild is a sculpt file built as kiln sculpt writes it: extracted, decimated, unwrapped, painted, baked, skinned and morphed.
type SculptBuild struct {
	Name    string
	Scene   *scene.Scene
	Field   *scene.SculptField
	Process scene.MeshProcessReport
	Paint   scene.SculptPaint
	Morphs  *scene.SculptMorphs
	Own     *scene.SculptOwnership
	// Sampled is the triangles every surface extracted, or -1 when Process.BeforeTriangles counts them.
	Sampled int
	// ShapeIdx is the index of PreviewShape among the file's shapes, or -1.
	ShapeIdx int
}

// SculptReport is what BuildSculpt records of a build for kiln sculpt's report; kiln sculpt -json documents each field.
type SculptReport struct {
	Diagnostics      []diag.Diagnostic
	Params           map[string]float64
	Seed             int64
	Pose             string
	Snaps            []scene.SculptSnapUse
	Frames           []scene.SculptFrameInfo
	Shells           []scene.SculptShellInfo
	MainSurface      *scene.SculptSurfaceInfo
	FeatureVertices  int
	Resolution       int
	Voxel            float64
	Materials        []scene.SculptMaterialUse
	Paints           []scene.SculptPaintUse
	VertexColors     bool
	ColorTexture     *scene.SculptColorTexture
	NormalMap        *scene.SculptNormalMap
	AOMap            *scene.SculptAOMap
	ORMMap           *scene.SculptORMMap
	Bones            []scene.SculptBoneInfo
	MaxInfluences    int
	Shapes           []scene.SculptShapeInfo
	Owners           []scene.SculptOwnerUse
	SampledTriangles int
	Triangles        int
	Vertices         int
	UVCharts         int
}

// textureSizes validates the texture-size settings and returns them in texels (0 for auto and off) with the explicit size they share.
func (o SculptOptions) textureSizes() (sizes [4]int, explicit int, err error) {
	specs := [4]struct{ name, v string }{{"-color-texture", o.ColorTexture}, {"-normal-map", o.NormalMap}, {"-ao-map", o.AOMap}, {"-orm-map", o.ORMMap}}
	explicitName := ""
	for i, spec := range specs {
		if sizes[i], err = ParseTextureSize(spec.name, spec.v); err != nil {
			return sizes, 0, err
		}
		if sizes[i] == 0 {
			continue
		}
		if explicit > 0 && sizes[i] != explicit {
			return sizes, 0, usageErrf("%s %d and %s %d must be the same size: the baked textures share one UV atlas", explicitName, explicit, spec.name, sizes[i])
		}
		explicitName, explicit = spec.name, sizes[i]
	}
	for i, spec := range specs {
		if sizes[i] > 0 && o.Format != "glb" {
			return sizes, 0, usageErrf("%s %s needs a .glb output; an .%s carries no materials", spec.name, spec.v, o.Format)
		}
	}
	return sizes, explicit, nil
}

// Validate checks the settings as kiln sculpt checks its flags.
func (o SculptOptions) Validate() error {
	if o.Resolution != 0 && (o.Resolution < scene.SculptMinResolution || o.Resolution > scene.SculptMaxResolution) {
		return usageErrf("-resolution must be between %d and %d, got %d", scene.SculptMinResolution, scene.SculptMaxResolution, o.Resolution)
	}
	if o.Smooth < 0 || o.Smooth > 50 {
		return usageErrf("-smooth must be between 0 and 50, got %d", o.Smooth)
	}
	if o.Decimate != 0 && o.TargetTris != 0 {
		return usageErrf("-decimate and -target-tris cannot be used together")
	}
	if o.Decimate != 0 && (math.IsNaN(o.Decimate) || math.IsInf(o.Decimate, 0) || o.Decimate <= 0 || o.Decimate >= 1) {
		return usageErrf("-decimate must be in (0, 1), got %v", o.Decimate)
	}
	if o.TargetTris < 0 {
		return usageErrf("-target-tris must be non-negative, got %d", o.TargetTris)
	}
	if math.IsNaN(o.NormalizeSize) || math.IsInf(o.NormalizeSize, 0) || o.NormalizeSize < 0 {
		return usageErrf("-normalize-size must be non-negative, got %v", o.NormalizeSize)
	}
	if math.IsNaN(o.AORadius) || math.IsInf(o.AORadius, 0) || o.AORadius < 0 {
		return usageErrf("-ao-radius must be non-negative, got %v", o.AORadius)
	}
	if o.AOStrength != -1 && (math.IsNaN(o.AOStrength) || math.IsInf(o.AOStrength, 0) || o.AOStrength < 0 || o.AOStrength > 1) {
		return usageErrf("-ao-strength must be between 0 and 1 (or -1 for default), got %v", o.AOStrength)
	}
	return nil
}

// BuildSculpt builds the sculpt file inPath, whose contents are raw, with o as kiln sculpt writes it, recording what kiln sculpt reports in doc: extracted, smoothed and decimated to the file's triangles, unwrapped, painted, baked, with its materials merged, skinned and morphed. It returns nil without an error when doc holds an error diagnostic; a setting kiln sculpt's flags refuse is a *UsageError.
func BuildSculpt(ctx context.Context, inPath string, raw []byte, o SculptOptions, doc *SculptReport) (*SculptBuild, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := o.Validate(); err != nil {
		return nil, err
	}
	texSizes, explicitSize, err := o.textureSizes()
	if err != nil {
		return nil, err
	}
	colorTexSize, normalMapSize, aoMapSize, ormMapSize := texSizes[0], texSizes[1], texSizes[2], texSizes[3]
	format := o.Format

	parsed, diags := scene.ParseSculptVars(inPath, raw, o.Vars)
	if len(diags) > 0 {
		doc.Diagnostics = diags
		return nil, nil
	}
	doc.Params, doc.Seed = parsed.Params, parsed.Seed
	sdoc := *parsed
	if sdoc.Name == "" {
		sdoc.Name = o.Name
	}
	b := &SculptBuild{Name: sdoc.Name, Sampled: -1, ShapeIdx: -1}

	sdoc.Pose = o.Pose
	doc.Pose = o.Pose
	field, err := scene.CompileSculptCtx(ctx, &sdoc, o.Resolution)
	if err != nil {
		if isCanceled(err) {
			return nil, err
		}
		doc.Diagnostics = []diag.Diagnostic{scene.SculptDiagnostic(inPath, raw, err)}
		return nil, nil
	}
	b.Field = field
	shapes, err := scene.CompileSculptShapes(&sdoc, o.Resolution, field)
	if err != nil {
		if isCanceled(err) {
			return nil, err
		}
		doc.Diagnostics = []diag.Diagnostic{scene.SculptDiagnostic(inPath, raw, err)}
		return nil, nil
	}
	if o.PreviewShape != "" {
		var names []string
		for i, s := range shapes {
			names = append(names, s.Name)
			if s.Name == o.PreviewShape {
				b.ShapeIdx = i
			}
		}
		if b.ShapeIdx < 0 {
			if len(names) == 0 {
				return nil, usageErrf("-preview-shape %q: %s declares no shapes", o.PreviewShape, inPath)
			}
			return nil, usageErrf("-preview-shape %q: %s has no such shape; its shapes are %s", o.PreviewShape, inPath, strings.Join(names, ", "))
		}
	}
	doc.Snaps = field.Snaps()
	doc.Frames = field.Frames()
	thin, err := scene.SculptThinDiagnosticsCtx(ctx, inPath, raw, field)
	if err != nil {
		return nil, err
	}
	doc.Diagnostics = append(doc.Diagnostics, thin...)
	doc.Diagnostics = append(doc.Diagnostics, scene.SculptColorBlendDiagnostics(inPath, raw, field)...)
	doc.Diagnostics = append(doc.Diagnostics, scene.SculptGroupDiagnostics(inPath, raw, field)...)
	doc.Diagnostics = append(doc.Diagnostics, scene.SculptDetailDiagnostics(inPath, raw, field)...)
	// The file's triangles budget applies unless a setting sets the decimation.
	decimate, targetTris := o.Decimate, o.TargetTris
	if targetTris == 0 && decimate == 0 {
		targetTris = sdoc.Triangles
	}
	var extraction scene.SculptExtraction
	// The modifiers below smooth and decimate only a sculpt without separate shells, whose shells BuildSculptShellScene has smoothed and decimated one by one.
	smoothAll, decimateAll, targetAll := o.Smooth, decimate, targetTris
	if field.HasShells() {
		var surf scene.SculptSurfaces
		b.Scene, surf, err = scene.BuildSculptShellSceneCtx(ctx, sdoc.Name, field, scene.SculptSurfaceOptions{Smooth: o.Smooth, DecimateRatio: float32(decimate), TargetTriangles: targetTris})
		if err != nil {
			if isCanceled(err) {
				return nil, err
			}
			doc.Diagnostics = append(doc.Diagnostics, scene.SculptDiagnostic(inPath, raw, err))
			return nil, nil
		}
		doc.Shells = surf.Shells
		doc.MainSurface = surf.Main
		extraction = surf.Extraction
		doc.Diagnostics = append(doc.Diagnostics, scene.SculptShellDiagnostics(inPath, raw, surf.Shells)...)
		b.Sampled = surf.SampledTriangles
		smoothAll, decimateAll, targetAll = 0, 0, 0
	} else {
		mesh, _, ext, err := field.PolygonizeStatsCtx(ctx)
		if err != nil {
			if isCanceled(err) {
				return nil, err
			}
			doc.Diagnostics = append(doc.Diagnostics, scene.SculptDiagnostic(inPath, raw, err))
			return nil, nil
		}
		extraction = ext
		b.Scene = scene.WrapSculptAsScene(sdoc.Name, []scenemodel.Part{{Mesh: mesh, Material: field.BaseMaterial()}})
	}
	sc := b.Scene
	doc.FeatureVertices = extraction.FeatureVertices
	doc.Diagnostics = append(doc.Diagnostics, scene.SculptSharpDiagnostics(inPath, raw, field, extraction)...)
	doc.Resolution = field.Resolution()
	// Six significant digits, so a sub-millimetre sculpt's voxel keeps its precision instead of rounding to 0.
	doc.Voxel, _ = strconv.ParseFloat(strconv.FormatFloat(field.Voxel(), 'g', 6, 64), 64)

	// Decide which PBR maps bake onto the shared UV atlas.
	bakeORM := format == "glb" && (ormMapSize > 0 || (o.ORMMap == "auto" && field.HasORMSettings()))
	bakeAO := format == "glb" && (aoMapSize > 0 || (o.AOMap == "auto" && (field.HasAOSettings() || bakeORM)))
	aoDarkenColors := format == "glb" && (bakeAO || bakeORM) && field.HasAODarken() && o.ColorTexture != "off"

	// The colours are baked only when they differ (or when aoDarken modulates them); auto bakes them only for aoDarken, since NSGo Game draws vertex colours on every part, skinned ones included.
	bakeColors := false
	switch {
	case o.ColorTexture == "auto" && aoDarkenColors:
		bakeColors = true
	case colorTexSize > 0 && (field.ColorsVary() || aoDarkenColors):
		bakeColors = true
	case colorTexSize > 0:
		doc.Diagnostics = append(doc.Diagnostics, diag.Diagnostic{
			Severity: diag.Info,
			Code:     diag.CodeSculptColorTextureSkipped,
			Stage:    diag.StageExport,
			File:     inPath,
			Object:   sdoc.Name,
			Message:  fmt.Sprintf("%s: every primitive has the same colour, so -color-texture %d baked no texture; the material's base colour carries it, and the UVs were still unwrapped", sdoc.Name, colorTexSize),
		})
	}
	// The normal map bakes with an explicit size, or by default when a detail layer exists only for it.
	bakeNormals := format == "glb" && (normalMapSize > 0 || (o.NormalMap == "auto" && field.HasNormalLayers()))

	// bakeSize is the smallest texture the charts are packed for and bakeMax the largest: auto grows until the charts fit, an explicit size is kept or refused.
	bakeSize, bakeMax := 0, 0
	// minDensity is the texels per sculpt metre auto asks of the atlas, so the finest normal layer keeps two texels across its finest octave when 2048 allows.
	minDensity := 0.0
	switch {
	case !bakeColors && !bakeNormals && !bakeAO && !bakeORM:
		if o.UnwrapUV && o.UVAtlas > 0 {
			bakeSize, bakeMax = o.UVAtlas, max(o.UVAtlas, 2048)
		}
	case explicitSize > 0:
		bakeSize, bakeMax = explicitSize, explicitSize
	case bakeNormals:
		bakeSize, bakeMax = 1024, 2048
		minDensity = field.NormalLayerDensity()
	default:
		bakeSize, bakeMax = 512, 2048
	}

	rep, err := scene.ApplyMeshModifiersCtx(ctx, sc.Built, scene.MeshProcessOptions{
		DecimateRatio:   float32(decimateAll),
		TargetTriangles: targetAll,
		Organic: scene.OrganicDeformOptions{
			SmoothIterations: smoothAll,
			// A sharp primitive's creases come out as split normals, which smoothing keeps; a sculpt with shells has smoothed each surface already, keeping its creases the same way.
			KeepCreases: field.HasSharp(),
		},
		// The baked texture needs UVs, unwrapped here, before PaintSculpt splits the part by material, so every part indexes one atlas, packed to fill the texture so every chart keeps its own texels. Unwrapping is quadratic in chart size upstream (https://github.com/nsgo-dev/nsgo-game/issues/3616), so it runs after the triangles budget has decimated the mesh.
		UnwrapUV:               o.UnwrapUV || explicitSize > 0 || bakeSize > 0,
		UnwrapAtlasSize:        bakeSize,
		UnwrapAtlasMax:         bakeMax,
		UnwrapMinTexelsPerUnit: minDensity,
		Center:                 o.Center,
		Ground:                 o.Ground,
		NormalizeSize:          float32(o.NormalizeSize),
	})
	if ae, ok := errors.AsType[*scene.AtlasTooSmallError](err); ok {
		doc.Diagnostics = append(doc.Diagnostics, diag.Diagnostic{
			Severity: diag.Error,
			Code:     diag.CodeSculptColorTextureSize,
			Stage:    diag.StageExport,
			File:     inPath,
			Object:   sdoc.Name,
			Message:  fmt.Sprintf("%s: the sculpt's %d UV charts do not fit a %d-texel texture with room between them, so their baked maps would bleed into each other", sdoc.Name, ae.Charts, ae.Size),
			Fix:      "use a larger -color-texture, -normal-map, -ao-map or -orm-map, or -decimate or -target-tris to cut the number of charts",
		})
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	b.Process = rep
	// Colours and materials are evaluated on the final vertices, after the modifiers that move and re-create them. Only .glb carries materials; the other formats stay one welded mesh so the file is watertight by index.
	paint, err := scene.PaintSculptCtx(ctx, sc, field, rep.Transform, format == "glb")
	if err != nil {
		return nil, err
	}
	b.Paint = paint
	doc.Materials = paint.Materials
	doc.Paints = paint.Paints
	doc.Diagnostics = append(doc.Diagnostics, scene.SculptPaintDiagnostics(inPath, raw, paint)...)
	doc.VertexColors = paint.VertexColors
	modulateBase := bakeColors && aoDarkenColors
	if bakeColors && !modulateBase {
		ct, err := scene.BakeSculptColorsCtx(ctx, sc, field, rep.Transform, rep.UVAtlasSize)
		if err != nil {
			return nil, err
		}
		doc.ColorTexture = &ct
		doc.VertexColors = false
	}
	if bakeAO || bakeORM || modulateBase {
		pbrRes, err := scene.BakeSculptPBRCtx(ctx, sc, field, rep.Transform, scene.SculptPBRBakeOptions{
			Size:              rep.UVAtlasSize,
			BakeAO:            bakeAO,
			BakeORM:           bakeORM,
			ModulateBaseColor: modulateBase,
			AORadius:          o.AORadius,
			AOStrength:        o.AOStrength,
			SetAOStrength:     o.AOStrength >= 0,
		})
		if err != nil {
			return nil, err
		}
		doc.AOMap = pbrRes.AO
		doc.ORMMap = pbrRes.ORM
		if pbrRes.ColorTexture != nil {
			doc.ColorTexture = pbrRes.ColorTexture
			doc.VertexColors = false
		}
	}
	switch {
	case bakeNormals:
		nm, err := scene.BakeSculptNormalsCtx(ctx, sc, field, rep.Transform, rep.UVAtlasSize)
		if err != nil {
			return nil, err
		}
		doc.NormalMap = &nm
		if nm.Covered > 0 && float64(nm.Misses) > 0.01*float64(nm.Covered) {
			doc.Diagnostics = append(doc.Diagnostics, diag.Diagnostic{
				Severity: diag.Warning,
				Code:     diag.CodeSculptNormalMapMiss,
				Stage:    diag.StageExport,
				File:     inPath,
				Object:   sdoc.Name,
				Message:  fmt.Sprintf("%s: %d of the normal map's %d covered texels (%.1f%%) found no detailed surface within %.3g m along the mesh normal, so they show the nearest surface's normal instead, which can be the wrong side of a thin part", sdoc.Name, nm.Misses, nm.Covered, 100*float64(nm.Misses)/float64(nm.Covered), nm.Cage),
				Fix:      "decimate less (a larger triangles budget or -target-tris), or raise resolution, so the mesh stays closer to the detailed surface",
			})
		}
		for _, l := range nm.Layers {
			if l.Texels >= scene.SculptNormalMinTexels {
				continue
			}
			line, col := scene.SculptFieldLine(raw, l.Path)
			// The texels across a layer grow with the map's size, so the fix names the smallest size up to the largest map that carries it.
			fix := fmt.Sprintf("raise the layer's scale or lower its octaves, since even a %d-texel map gives its finest octave fewer than %d texels on this surface, or make it layer: mesh at a resolution that samples it", scene.MaxTextureSize, scene.SculptNormalMinTexels)
			for size := nm.Size * 2; size <= scene.MaxTextureSize; size *= 2 {
				if l.Texels*float64(size)/float64(nm.Size) >= scene.SculptNormalMinTexels {
					fix = fmt.Sprintf("use -normal-map %d, or raise the layer's scale or lower its octaves", size)
					break
				}
			}
			doc.Diagnostics = append(doc.Diagnostics, diag.Diagnostic{
				Severity: diag.Warning,
				Code:     diag.CodeSculptNormalMapCoarse,
				Stage:    diag.StageExport,
				File:     inPath,
				Line:     line,
				Column:   col,
				Field:    l.Path,
				Object:   sdoc.Name,
				Message:  fmt.Sprintf("%s: the %d-texel normal map spans this layer's finest octave (%.3g m) with %.2g texels on the surface it moves, fewer than the %d it needs, so the map aliases the layer into noise", l.Path, nm.Size, l.Finest, l.Texels, scene.SculptNormalMinTexels),
				Fix:      fix,
			})
		}
	case field.HasNormalLayers():
		why := "-normal-map off"
		if format != "glb" {
			why = "an ." + format + " carries no normal map"
		}
		doc.Diagnostics = append(doc.Diagnostics, diag.Diagnostic{
			Severity: diag.Warning,
			Code:     diag.CodeSculptDetailUnbaked,
			Stage:    diag.StageExport,
			File:     inPath,
			Object:   sdoc.Name,
			Message:  fmt.Sprintf("%s: the sculpt has detail layers with layer: normal, but %s, so the output shows none of them", sdoc.Name, why),
			Fix:      "write a .glb with -normal-map auto or a size, or make the layers layer: mesh",
		})
	}
	// Once the maps are baked, the parts split by material may draw alike; merging them leaves one primitive per distinct material for the weights, shapes and owners below to read.
	if format == "glb" {
		scene.MergeSculptMaterials(sc, &b.Paint)
	}
	// Bone weights are evaluated on the final, painted parts, like the colours, and the joints are placed through the same transform as the vertices.
	if field.HasBones() {
		skin, err := scene.SkinSculptCtx(ctx, sc, field, rep.Transform)
		if err != nil {
			return nil, err
		}
		doc.Bones = skin.Bones
		doc.MaxInfluences = skin.MaxInfluences
		for _, d := range scene.SkinCheckDiagnostics(sc) {
			d.File = inPath
			doc.Diagnostics = append(doc.Diagnostics, d)
		}
	}
	// The shapes' morph targets follow the final vertices, as the colours and weights do.
	if len(shapes) > 0 {
		if b.Morphs, err = scene.MorphSculptCtx(ctx, sc, field, shapes, rep.Transform, raw); err != nil {
			return nil, err
		}
		shapeCrossings(sc, b.Morphs)
		doc.Shapes = b.Morphs.Shapes
		doc.Diagnostics = append(doc.Diagnostics, scene.SculptShapeDiagnostics(inPath, raw, b.Morphs.Shapes)...)
		if format != "glb" {
			doc.Diagnostics = append(doc.Diagnostics, diag.Diagnostic{
				Severity: diag.Warning,
				Code:     diag.CodeSculptShapeDropped,
				Stage:    diag.StageExport,
				File:     inPath,
				Object:   sdoc.Name,
				Message:  fmt.Sprintf("%s: an .%s carries no morph targets, so the file leaves out the sculpt's %d shapes", sdoc.Name, format, len(shapes)),
				Fix:      "write a .glb to keep them",
			})
		}
	}
	// Ownership is read on the final mesh, so a fragment or a buried primitive is what the file holds.
	if b.Own, err = scene.AnalyzeSculptOwnersCtx(ctx, sc, field, rep.Transform, raw); err != nil {
		return nil, err
	}
	doc.Owners = b.Own.Owners
	doc.Diagnostics = b.Own.Diagnostics(inPath, raw, field, doc.Diagnostics)
	doc.SampledTriangles = rep.BeforeTriangles
	if b.Sampled >= 0 {
		doc.SampledTriangles = b.Sampled
	}
	doc.Triangles = rep.AfterTriangles
	doc.Vertices = rep.AfterVertices
	doc.UVCharts = rep.UVCharts
	return b, nil
}

// isCanceled reports whether err is a cancelled or expired context, which a build returns rather than reports as a diagnostic.
func isCanceled(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// ParseTextureSize validates the value v of a texture-size setting named name (-color-texture, -normal-map, -ao-map or -orm-map) and returns its size in texels, or 0 for auto and off.
func ParseTextureSize(name, v string) (int, error) {
	switch v {
	case "auto", "off":
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || !scene.IsValidBakeSize(n) {
		return 0, usageErrf("%s must be auto, off or a power of two from 64 to %d, got %q", name, scene.MaxTextureSize, v)
	}
	return n, nil
}
