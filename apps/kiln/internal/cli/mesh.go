package cli

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"image"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/scenemodel"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/anim"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/media"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

var meshCommand = &command{
	name:    "mesh",
	args:    "<scene.yaml|model.glb|.gltf|.obj|.stl>",
	summary: "Run geometry modifiers (repair, Loop subdivision, mirror, Taubin smoothing, taper, twist, bend, QEM decimation, LOD chains, auto-UV unwrap, center, ground, normalize-size) and export to .glb, which keeps skins, vertex colours and PBR maps, or .obj, .stl, .3mf or .step, which warn about what they drop",
	define:  defineMesh,
}

type lodLevelResult struct {
	Level int     `json:"level"`
	Ratio float64 `json:"ratio"`
	// File is the file holding the level: the one .glb of the whole chain, or a file of its own in the other formats.
	File string `json:"file"`
	// MinScreenRatio is the import sidecar's threshold for the level in a .glb chain: the smallest share of the viewport height at which the engine draws it.
	MinScreenRatio *float32 `json:"minScreenRatio,omitempty"`
	// Sidecars are the files an .obj level references, written beside it: its material library and base colour maps.
	Sidecars  []string `json:"sidecars,omitempty"`
	Triangles int      `json:"triangles"`
	// KeptTriangles are the triangles of Triangles that every level draws undecimated: a painted face's decals.
	KeptTriangles int `json:"keptTriangles,omitempty"`
	Vertices      int `json:"vertices"`
	Bytes         int `json:"bytes,omitempty"`
	// Target is the triangle count -lods asked of the level, when it named one rather than a ratio.
	Target int `json:"target,omitempty"`
	// Deviation is how far the level lies from the model it was decimated from.
	Deviation *scene.Deviation `json:"deviation,omitempty"`
	// FreeSeams says the level was decimated across the UV seams and its texture coordinates projected back from the source, as -free-seams does, which kiln does by itself for a level that holding the seams kept well past its target.
	FreeSeams bool `json:"freeSeams,omitempty"`
}

type meshResult struct {
	result
	Input string `json:"input"`
	File  string `json:"file,omitempty"`
	// Sidecars are the files an .obj output references, written beside it: its material library and base colour maps.
	Sidecars []string `json:"sidecars,omitempty"`
	Format   string   `json:"format,omitempty"`
	Bytes    int      `json:"bytes,omitempty"`
	scene.MeshProcessReport
	LODManifest string           `json:"lodManifest,omitempty"`
	LODs        []lodLevelResult `json:"lods,omitempty"`
	// LODNodes are the nodes of a .glb LOD chain that hold coarser levels, as MSFT_lod alternates.
	LODNodes []scene.GLBLODChain           `json:"lodNodes,omitempty"`
	Bounds   *scene.Box                    `json:"bounds,omitempty"`
	Topology map[string]scene.TopologyInfo `json:"topology,omitempty"`
	// ImportSidecar is the NSGo Game import sidecar written beside a .glb LOD chain.
	ImportSidecar string           `json:"importSidecar,omitempty"`
	Collision     *collisionReport `json:"collision,omitempty"`
	Textures      *textureReport   `json:"textures,omitempty"`
	// Shapes are the morph targets -add-shape and -add-shapes added.
	Shapes []scene.AddedShape `json:"shapes,omitempty"`
	// Face is where -add-shapes found the face it generated its shapes on.
	Face *scene.FaceLandmarks `json:"face,omitempty"`
	// FaceParts is where -face-parts placed the concept's face and what it replaced.
	FaceParts *scene.FacePartsReport `json:"faceParts,omitempty"`
	// HairParts is what -hair-parts built in place of the model's hair.
	HairParts *scene.HairPartsReport `json:"hairParts,omitempty"`
	// Deviation is how far -decimate or -target-tris moved the surface.
	Deviation *scene.Deviation `json:"deviation,omitempty"`
	// Report is the -report sheet.
	Report string `json:"report,omitempty"`
	// Toon is what -toon split the model into and did to it.
	Toon *scene.ToonReport `json:"toon,omitempty"`
}

// shapeFlag is the repeatable -add-shape name=file flag, in the order given.
type shapeFlag []shapeSource

type shapeSource struct{ name, path string }

func (f *shapeFlag) String() string {
	if f == nil {
		return ""
	}
	parts := make([]string, len(*f))
	for i, s := range *f {
		parts[i] = s.name + "=" + s.path
	}
	return strings.Join(parts, " ")
}

func (f *shapeFlag) Set(v string) error {
	name, path, ok := strings.Cut(v, "=")
	name, path = strings.TrimSpace(name), strings.TrimSpace(path)
	if !ok || name == "" || path == "" {
		return fmt.Errorf("want name=file, got %q", v)
	}
	if !shapeNameRE.MatchString(name) {
		return fmt.Errorf("a shape's name is made of letters, digits, _, . and -, got %q", name)
	}
	for _, s := range *f {
		if s.name == name {
			return fmt.Errorf("shape %q is given twice", name)
		}
	}
	*f = append(*f, shapeSource{name, path})
	return nil
}

var shapeNameRE = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// meshSceneObjectKinds are the scenemodel.ExportReport.Skipped kinds that name scene objects rather than data of a mesh. kiln mesh writes the visible meshes only, in every output format, so leaving these out is not reported.
var meshSceneObjectKinds = map[string]bool{
	"camera":           true,
	"light":            true,
	"terrain":          true,
	"decal":            true,
	"fog_volume":       true,
	"particles3d":      true,
	"reflection_probe": true,
	"light_probe_grid": true,
}

// meshSkipFix is the fix for each remaining Skipped kind that has one; kinds without a remedy in kiln, such as a custom shader or a lightmap, get none.
var meshSkipFix = map[string]string{
	"ktx2_texture":     "convert the texture to PNG or JPEG, which the .glb output embeds",
	"lod":              "the output keeps LOD 0 only; write a LOD chain with -lods",
	"animation_events": "animate a node or morph weight in the clip; glTF keeps events only on an animation with channels",
}

func defineMesh(a *app, fs *flag.FlagSet) func(args []string) error {
	var (
		out           string
		onlyStr       string
		repair        bool
		subdivide     int
		decimate      float64
		targetTris    int
		lodsStr       string
		lodShapes     int
		maxError      float64
		mirrorAxis    string
		smoothIters   int
		taperStr      string
		twistStr      string
		bendStr       string
		unwrapUV      bool
		uvSize        int
		center        bool
		ground        bool
		normalizeSize float64
		normHeight    float64
		axes          meshAxisFlags
		clipMode      string
		collisionStr  string
		protectStr    string
		cleanupStr    string
		minIsland     float64
		reportPath    string
		freeSeams     bool
		keepSeams     bool
		lodLayout     string
		textures      textureFlags
		addShapes     shapeFlag
		presetsStr    string
		facePartsPath string
		faceBlush     bool
		hairPartsPath string
		hairKinds     string
		hairFrom      string
		keepSurface   bool
		toon          bool
		toonFace      float64
		toonRing      float64
		toonLines     float64
		toonFlat      float64
		toonDebug     bool
		asJSON        bool
	)
	fs.StringVar(&out, "o", "", "output mesh `file` ending in "+meshFormatExts+" (default out/<name>-processed.glb, or out/<name>-lods/<name>.glb with -lods); with -lods also a directory for <name>.glb")
	fs.StringVar(&onlyStr, "only", "", "comma-separated object `ids` (and descendants) to process from a scene file")
	fs.BoolVar(&repair, "repair", false, "before the other modifiers, weld vertices within 0.01 mm (or a millionth of the model's size), drop degenerate and duplicate triangles, orient each object's surface consistently and outward and fill its holes (planar ones by ear clipping, others as a fan); refused on skinned parts")
	fs.IntVar(&subdivide, "subdivide", 0, fmt.Sprintf("Loop subdivision levels `N` (1-%d)", render3d.MaxSubdivideLevels))
	fs.Float64Var(&decimate, "decimate", 0, "QEM decimation target triangle `ratio` in (0, 1) (excludes -target-tris and -lods)")
	fs.IntVar(&targetTris, "target-tris", 0, "QEM decimation target triangle count `N` per mesh part (excludes -decimate and -lods)")
	fs.StringVar(&lodsStr, "lods", "", "comma-separated `levels` of a LOD chain, finest first, each a triangle ratio in (0, 1] or a whole triangle count above 1 for the whole model (e.g. 1.0,0.5,0.25,0.1 or 30000,15000,5000): a .glb holds every level as <node>_LOD<n> nodes (see -lod-layout) sharing one copy of the textures, with a <file>.import.yaml giving NSGo Game the screen-ratio thresholds; other formats write a file per level and lods.json; excludes -decimate and -target-tris")
	fs.IntVar(&lodShapes, "lod-shapes", 0, "keep morph targets on the `N` finest levels of -lods only, so a face's expressions, which only show up close, do not multiply the file by the level count; face decals keep theirs on every level, so a painted face still blinks and speaks at a distance (0 keeps them on every level)")
	fs.Float64Var(&maxError, "max-error", 0, "maximum object-space geometric error in `metres` during decimation (0 unlimited)")
	fs.StringVar(&mirrorAxis, "mirror", "", "mirror across the plane through the origin normal to `axis` (x, y or z): keeps the side holding most of the geometry, cuts it at the plane, drops faces lying in the plane and welds the seam, interpolating vertex colours, UVs, normals and tangents at the cut; refused on skinned parts, whose joints have no left/right map")
	fs.IntVar(&smoothIters, "smooth", 0, "Taubin volume-preserving smoothing iterations `N` (0-50) for organic rounding")
	fs.StringVar(&taperStr, "taper", "", "linearly taper cross-section along `axis:factor` (e.g. y:-0.4 narrows top to 60%, y:0.5 flares top to 150%)")
	fs.StringVar(&twistStr, "twist", "", "twist geometry smoothly around `axis:degrees` (e.g. y:90)")
	fs.StringVar(&bendStr, "bend", "", "bend geometry into an arc along `axis:degrees` (e.g. y:45)")
	fs.BoolVar(&unwrapUV, "unwrap-uv", false, "generate non-overlapping planar UV charts and replace UVs/UV2s; refused on parts whose material samples texture maps through UVs")
	fs.IntVar(&uvSize, "uv-size", defaultUVSize, uvSizeUsage)
	fs.BoolVar(&center, "center", false, "center world-space geometry at X=0, Z=0 (and Y=0 unless -ground)")
	fs.BoolVar(&ground, "ground", false, "shift world-space geometry vertically so minY == 0")
	fs.Float64Var(&normalizeSize, "normalize-size", 0, "uniformly scale geometry so its largest dimension equals `metres`")
	fs.Float64Var(&normHeight, "normalize-height", 0, "uniformly scale geometry so its height (Y extent) equals `metres`, however wide its arms or props reach (excludes -normalize-size)")
	axes.define(fs)
	fs.StringVar(&clipMode, "model-clips", "keep", "`mode` for the glTF animations the models carry: keep writes them into a .glb, drop leaves them out")
	fs.StringVar(&collisionStr, "collision", "", collisionUsage)
	fs.StringVar(&protectStr, "protect", "", protectUsage)
	fs.StringVar(&lodLayout, "lod-layout", lodLayoutAuto, lodLayoutUsage)
	fs.BoolVar(&keepSeams, "keep-seams", false, "with a .glb -lods chain, keep every level's UV seams even when they hold a level well past its target; without it, such a level is decimated across them as -free-seams does, and the level's freeSeams in the JSON says so")
	fs.BoolVar(&freeSeams, "free-seams", false, "decimate across UV seams and give each new triangle the UVs of the source chart under it, so a model cut into many small charts, as image-to-3D generators unwrap theirs, reaches small budgets with its own textures; the texture stretches a little along seams where decimation moved the surface")
	fs.StringVar(&cleanupStr, "cleanup", "", cleanupUsage)
	fs.Float64Var(&minIsland, "min-island", scene.DefaultMinIsland, "with -cleanup islands, the `share` of its object's bounding box diagonal, in (0, 1), under which a shell other than the largest is an island")
	fs.StringVar(&reportPath, "report", "", "with -decimate, -target-tris or -lods, also write a PNG `file` comparing the model before decimation with each result from the front, the side and at the head, labelled with triangle counts and the largest sampled deviation from the source in millimetres")
	textures.define(fs)
	fs.Var(&addShapes, "add-shape", "add a morph target `name=file` (repeatable) that moves each vertex to where file, the model deformed with the same meshes and vertices (such as a kiln mesh -bend output or a posed copy from another tool), holds it at rest, before the other modifiers, so decimation and -lods carry it; needs a .glb output")
	fs.StringVar(&presetsStr, "add-shapes", "", "add preset morph target `sets`, comma-separated: visemes (the 15 Oculus viseme_ shapes) and arkit (ARKit's 52 blend shapes), generated procedurally on the face found on the model's head (Y up, facing +Z or -Z), after any -add-shape and before the other modifiers; approximations for an artist to refine; needs a .glb output")
	fs.StringVar(&facePartsPath, "face-parts", "", "replace the face of a rigged character facing +Z with the parts design's, from the concept's front view `image`: a head template fitted to the model's head, under its hair, with eyes, lashes, brows and a mouth redrawn from the concept as meshes of their own on a crisp atlas, jaw and eye joints under the Head joint, and the -add-shapes sets moving those parts alone (vrm also adds neutral); needs -add-shapes and a .glb output")
	fs.BoolVar(&faceBlush, "face-blush", true, "with -face-parts, paint the concept's blush on the face's skin")
	fs.StringVar(&hairPartsPath, "hair-parts", "", "with -face-parts, replace the model's hair with the parts design's, from the concept's front view and this back view `image`: anime clumps swept over the face's head template, one per tip along the views' hair, over a darker cap, with a cel hair material, the hairpin the front view wears, and a spring chain Hair<n>_0 to _2 down each clump with colliders fitted to the head, neck and shoulders, written as the VRMC_springBone setup; needs a rig without hair chains (kiln rig -chains skirt)")
	fs.StringVar(&hairFrom, "hair-from", "views", "with -hair-parts, what the clumps are built from: `views`, the front and back views' outline, or mesh, the model's own hair, rebuilt as clean clumps that follow its locks")
	fs.BoolVar(&keepSurface, "parts-keep-surface", false, "with -face-parts, -hair-parts and -hair-from mesh, keep the model's own painted face and textured hair: the head template is only fitted, to place the hair's chains, which are traced along the model's locks as -hair-from mesh traces them, join the rig under the Head joint with their colliders and spring setup, and weight the model's hair to the lock nearest each vertex; the -add-shapes sets move the painted face as without -face-parts")
	fs.StringVar(&hairKinds, "hair-kinds", "", "with -hair-parts, the clump `kinds` to build, comma-separated, of ahoge, fringe, side and back; all when empty")
	fs.BoolVar(&toon, "toon", false, "before decimation, split a generated character's one material into face, skin, hair and cloth by its texture colours and the head found at the top of the model, each with a toon look of its own (warm skin shadows, cool hair and cloth shadows, outlines in the part's own hue) in the material's extras and as VRMC_materials_mtoon, which kiln render and import read; the look carries a shade ramp, a rim colour and, on the face and hair, an outline width mask in the vertex colours' alpha, thicker under the chin, thinner at hair tips and none on lashes; the parts draw a delit albedo (-toon-flat) without metal-roughness or normal maps, which the .glb leaves out; hair is opaque; needs a .glb output; the decimation and -lods treat the parts as one surface, so -target-tris counts the whole model and -protect weights it as before")
	fs.Float64Var(&toonFace, "toon-face", 0.85, "with -toon, the `share` (0-1) by which the face's normals turn toward an ellipsoid around the head, so bands cross the face as they cross a ball, without nose and cheek shadows, and the outline does not trace the nose and lips; the lips' groove, which no longer shades, is inked into the face's base colour by the same share")
	fs.Float64Var(&toonRing, "toon-ring", 0.6, "with -toon, the `strength` (0-1) of the angel ring painted into the hair's base colour: a band of sheen around the crown, broken by the strands")
	fs.Float64Var(&toonLines, "toon-lines", 0, "with -toon, the `strength` (0-1) of ink painted into the clothes' base colour along folds and hems")
	fs.Float64Var(&toonFlat, "toon-flat", 1, "with -toon, the `share` (0-1) by which the base colour moves to a delit cel albedo: the shading the generator painted in divided out within each colour region, so the toon bands are the only shading, while stripes, trims, a gem or painted eyes keep theirs; the plain area of each region takes one colour and hair loses its painted sheen")
	fs.BoolVar(&toonDebug, "toon-debug", false, "with -toon, paint each part a flat colour instead of its texture (face red, skin orange, hair green, cloth blue) to check the split")
	fs.BoolVar(&asJSON, "json", false, "write one JSON document to stdout, also on failure")
	return func(args []string) error {
		var presets []string
		if strings.TrimSpace(presetsStr) != "" {
			var err error
			if presets, err = scene.ParseFaceShapeSets(presetsStr); err != nil {
				return usagef("-add-shapes: %v", err)
			}
		}
		if clipMode != "keep" && clipMode != "drop" {
			return usagef("-model-clips must be keep or drop, got %q", clipMode)
		}
		colMode, cerr := parseCollisionFlag(collisionStr)
		if cerr != nil {
			return cerr
		}
		if len(args) != 1 {
			return usagef("mesh takes one scene or model file, got %d arguments", len(args))
		}
		if err := checkUVSize(fs, uvSize, unwrapUV); err != nil {
			return err
		}
		if subdivide < 0 || subdivide > render3d.MaxSubdivideLevels {
			return usagef("-subdivide must be between 0 and %d, got %d", render3d.MaxSubdivideLevels, subdivide)
		}
		if decimate != 0 && targetTris != 0 {
			return usagef("-decimate and -target-tris cannot be used together")
		}
		var lodTargets []lodTarget
		if strings.TrimSpace(lodsStr) != "" {
			if decimate != 0 || targetTris != 0 {
				return usagef("-lods cannot be used with -decimate or -target-tris")
			}
			var err error
			if lodTargets, err = parseLODTargets(lodsStr); err != nil {
				return err
			}
		}
		if lodShapes < 0 || lodShapes > 0 && len(lodTargets) == 0 {
			return usagef("-lod-shapes needs -lods and a count of levels from 1, got %d", lodShapes)
		}
		if decimate != 0 && (math.IsNaN(decimate) || math.IsInf(decimate, 0) || decimate <= 0 || decimate >= 1) {
			return usagef("-decimate must be in (0, 1), got %v", decimate)
		}
		if targetTris < 0 {
			return usagef("-target-tris must be non-negative, got %d", targetTris)
		}
		if math.IsNaN(maxError) || math.IsInf(maxError, 0) || maxError < 0 {
			return usagef("-max-error must be non-negative, got %v", maxError)
		}
		if math.IsNaN(normalizeSize) || math.IsInf(normalizeSize, 0) || normalizeSize < 0 {
			return usagef("-normalize-size must be non-negative, got %v", normalizeSize)
		}
		if math.IsNaN(normHeight) || math.IsInf(normHeight, 0) || normHeight < 0 {
			return usagef("-normalize-height must be non-negative, got %v", normHeight)
		}
		if normHeight > 0 && normalizeSize > 0 {
			return usagef("-normalize-height cannot be used with -normalize-size")
		}
		var orgOpts scene.OrganicDeformOptions
		mirrorAxis = strings.ToLower(strings.TrimSpace(mirrorAxis))
		if mirrorAxis != "" {
			if mirrorAxis != "x" && mirrorAxis != "y" && mirrorAxis != "z" {
				return usagef("-mirror must be x, y or z, got %q", mirrorAxis)
			}
			orgOpts.MirrorAxis = mirrorAxis
		}
		if smoothIters < 0 || smoothIters > 50 {
			return usagef("-smooth must be between 0 and 50, got %d", smoothIters)
		}
		orgOpts.SmoothIterations = smoothIters
		if strings.TrimSpace(taperStr) != "" {
			ax, val, perr := parseAxisValue("-taper", taperStr)
			if perr != nil {
				return perr
			}
			orgOpts.TaperAxis, orgOpts.TaperFactor = ax, float32(val)
		}
		if strings.TrimSpace(twistStr) != "" {
			ax, val, perr := parseAxisValue("-twist", twistStr)
			if perr != nil {
				return perr
			}
			orgOpts.TwistAxis, orgOpts.TwistDeg = ax, float32(val)
		}
		if strings.TrimSpace(bendStr) != "" {
			ax, val, perr := parseAxisValue("-bend", bendStr)
			if perr != nil {
				return perr
			}
			orgOpts.BendAxis, orgOpts.BendDeg = ax, float32(val)
		}

		inPath := args[0]
		inExt := strings.ToLower(filepath.Ext(inPath))
		stem := sceneBase(inPath)
		if inExt == ".glb" || inExt == ".gltf" || inExt == ".obj" || inExt == ".stl" {
			stem = strings.TrimSuffix(filepath.Base(inPath), filepath.Ext(inPath))
		}

		var format string
		var lodDir, lodStem, lodExt string
		if len(lodTargets) > 0 {
			if out == "" {
				lodDir = filepath.Join("out", stem+"-lods")
				lodStem = stem
				lodExt = ".glb"
				format = "glb"
			} else {
				ext := strings.ToLower(filepath.Ext(out))
				f, ok := meshFormat(out)
				switch {
				case ok:
					lodDir = filepath.Dir(out)
					lodStem = strings.TrimSuffix(filepath.Base(out), filepath.Ext(out))
					lodExt = ext
					format = f
				case ext == "":
					lodDir = out
					lodStem = stem
					lodExt = ".glb"
					format = "glb"
				default:
					return usagef("-o %q with -lods must be a directory or end with %s", out, meshFormatExts)
				}
			}
		} else {
			if out == "" {
				out = filepath.Join("out", stem+"-processed.glb")
			}
			f, ok := meshFormat(out)
			if !ok {
				return usagef("-o %q must end with %s", out, meshFormatExts)
			}
			format = f
		}
		if err := axes.check(format); err != nil {
			return err
		}
		if colMode != nil && format != "glb" {
			return usagef("-collision needs a .glb output, which alone carries collision nodes")
		}
		texOpts, err := textures.options(format)
		if err != nil {
			return err
		}
		protect, err := parseProtectFlag(protectStr)
		if err != nil {
			return err
		}
		if err := checkToonFlags(fs, toon, format, toonFace, toonRing, toonLines, toonFlat, repair, subdivide, mirrorAxis, unwrapUV); err != nil {
			return err
		}
		decimating := decimate != 0 || targetTris != 0 || len(lodTargets) > 0
		if freeSeams && !decimating {
			return usagef("-free-seams needs -decimate, -target-tris or -lods")
		}
		if err := parseLODLayout(lodLayout); err != nil {
			return err
		}
		if lodLayout != lodLayoutAuto && (len(lodTargets) == 0 || format != "glb") {
			return usagef("-lod-layout needs -lods and a .glb output")
		}
		if keepSeams && (len(lodTargets) == 0 || format != "glb" || freeSeams) {
			return usagef("-keep-seams needs -lods and a .glb output, and excludes -free-seams")
		}
		if freeSeams && toon {
			// -toon decimates the parts it splits as one surface (scene.MeshProcessOptions.JoinParts), a path -free-seams does not reach.
			return usagef("-free-seams does not combine with -toon, which decimates the parts it splits as one surface")
		}
		if len(protect) > 0 && !decimating {
			return usagef("-protect needs -decimate, -target-tris or -lods, the decimation it weights")
		}
		cleanup, err := parseCleanupFlag(cleanupStr)
		if err != nil {
			return err
		}
		minIslandSet := false
		fs.Visit(func(f *flag.Flag) { minIslandSet = minIslandSet || f.Name == "min-island" })
		if math.IsNaN(minIsland) || minIsland <= 0 || minIsland >= 1 {
			return usagef("-min-island must be in (0, 1), got %v", minIsland)
		}
		if minIslandSet && !cleanup.Islands {
			return usagef("-min-island needs -cleanup islands or all")
		}
		cleanup.MinIsland = minIsland
		if reportPath != "" {
			if !decimating {
				return usagef("-report needs -decimate, -target-tris or -lods, the decimation it compares")
			}
			if !strings.EqualFold(filepath.Ext(reportPath), ".png") {
				return usagef("-report %q must end with .png", reportPath)
			}
		}
		if len(addShapes) > 0 && format != "glb" {
			return usagef("-add-shape needs a .glb output, which alone carries morph targets")
		}
		if len(presets) > 0 && format != "glb" {
			return usagef("-add-shapes needs a .glb output, which alone carries morph targets")
		}
		var concept, backView image.Image
		var hairLooks map[uint32]scene.ToonLook
		if hairPartsPath != "" {
			if facePartsPath == "" {
				return usagef("-hair-parts needs -face-parts, the head template the hair lies on")
			}
			var err error
			if backView, err = readImage(hairPartsPath); err != nil {
				return usagef("-hair-parts: %v", err)
			}
		}
		if hairFrom != "views" && hairFrom != "mesh" {
			return usagef("-hair-from takes views or mesh, got %q", hairFrom)
		}
		var kinds []string
		if hairKinds != "" {
			for _, k := range strings.Split(hairKinds, ",") {
				if _, ok := scene.HairPartsKinds[k]; !ok {
					return usagef("-hair-kinds takes ahoge, fringe, side and back, got %q", k)
				}
				kinds = append(kinds, k)
			}
		}
		if keepSurface && (facePartsPath == "" || hairPartsPath == "" || hairFrom != "mesh" || hairKinds != "") {
			return usagef("-parts-keep-surface rigs the model's own hair, so it needs -face-parts, -hair-parts and -hair-from mesh, and takes no -hair-kinds")
		}
		if facePartsPath != "" {
			if len(presets) == 0 {
				return usagef("-face-parts needs -add-shapes, the shapes that move the parts")
			}
			var err error
			if concept, err = readImage(facePartsPath); err != nil {
				return usagef("-face-parts: %v", err)
			}
		}

		modelInput := isMeshModel(inPath)
		if modelInput && strings.TrimSpace(onlyStr) != "" {
			return usagef("-only applies only to *.scene.yaml inputs")
		}
		sc, ds, err := loadMeshInput(inPath)
		if err != nil && sc == nil {
			return err
		}

		doc := meshResult{
			result: result{Version: jsonVersion, Command: "mesh", Diagnostics: ds},
			Input:  inPath,
			Format: format,
		}
		if diag.HasErrors(ds) || sc == nil || sc.Built == nil {
			return a.finish(asJSON, &doc, &doc.result)
		}

		onlyIDs, err := parseListFlag("-only", onlyStr)
		if err != nil {
			return err
		}
		restoreVis, err := scene.ApplyVisibility(sc.Built, onlyIDs, nil)
		if err != nil {
			return usagef("%v", err)
		}
		defer restoreVis()

		// The shapes join the model before any modifier, so decimation and the LOD levels carry them like the targets it came with.
		for _, src := range addShapes {
			shp, sds, err := loadMeshInput(src.path)
			if err != nil && shp == nil {
				return fmt.Errorf("-add-shape %s: %w", src.name, err)
			}
			if diag.HasErrors(sds) || shp == nil || shp.Built == nil {
				doc.Diagnostics = append(doc.Diagnostics, sds...)
				return a.finish(asJSON, &doc, &doc.result)
			}
			if !isMeshModel(src.path) {
				restoreShape, err := scene.ApplyVisibility(shp.Built, onlyIDs, nil)
				if err != nil {
					return usagef("-add-shape %s: %v", src.name, err)
				}
				defer restoreShape()
			}
			added, err := scene.AddMorphShape(sc.Built, shp.Built, src.name)
			if err != nil {
				return usagef("-add-shape %s=%s: %v", src.name, src.path, err)
			}
			doc.Shapes = append(doc.Shapes, added)
		}
		if concept != nil && keepSurface {
			hrep, err := scene.RigHairFromMesh(sc.Built, concept, backView)
			if err != nil {
				return usagef("-hair-parts %s: %v", hairPartsPath, err)
			}
			doc.HairParts = hrep
			if len(presets) > 0 {
				added, face, err := scene.AddFaceShapes(sc.Built, presets)
				if err != nil {
					return usagef("-add-shapes %s: %v", strings.Join(presets, ","), err)
				}
				doc.Shapes = append(doc.Shapes, added...)
				doc.Face = face
			}
		} else if concept != nil {
			added, parts, err := scene.AddFaceParts(sc.Built, concept, presets, faceBlush)
			if err != nil {
				return usagef("-face-parts %s: %v", facePartsPath, err)
			}
			doc.Shapes = append(doc.Shapes, added...)
			doc.FaceParts = parts
			if backView != nil {
				add := scene.AddHairParts
				if hairFrom == "mesh" {
					add = scene.AddHairFromMesh
				}
				hrep, looks, err := add(sc.Built, concept, backView, parts, kinds)
				if err != nil {
					return usagef("-hair-parts %s: %v", hairPartsPath, err)
				}
				doc.HairParts, hairLooks = hrep, looks
				if err := writeHairOverlays(out, hrep); err != nil {
					return err
				}
			}
		} else if len(presets) > 0 {
			added, face, err := scene.AddFaceShapes(sc.Built, presets)
			if err != nil {
				return usagef("-add-shapes %s: %v", strings.Join(presets, ","), err)
			}
			doc.Shapes = append(doc.Shapes, added...)
			doc.Face = face
		}

		// The models' clips key their nodes' local transforms, which -center, -ground, -normalize-size and -normalize-height bake into the vertices, so those leave the clips out.
		var modelAnims []scenemodel.GLBAnimation
		if format == "glb" && clipMode == "keep" {
			modelClips, drops := scene.ModelClips(sc.Built, 30)
			baked := center || ground || normalizeSize > 0 || normHeight > 0
			for _, dr := range drops {
				doc.Diagnostics = append(doc.Diagnostics, animDropped(inPath, dr.Object, dr.Clip, dr.What))
			}
			for _, mc := range modelClips {
				if baked {
					doc.Diagnostics = append(doc.Diagnostics, animDropped(inPath, mc.Object, mc.Animation.Name, "every channel, since -center, -ground, -normalize-size and -normalize-height bake the nodes it moves into the vertices"))
					continue
				}
				modelAnims = append(modelAnims, mc.Animation)
			}
		}

		// dropped records each export-attribute-dropped warning once, however many LOD files repeat it.
		dropped := map[string]bool{}
		warnDropped := func(object, what, fix string) {
			msg := fmt.Sprintf("the %s output drops %s", format, what)
			if object != "" {
				msg = fmt.Sprintf("%s: %s", object, msg)
			}
			if dropped[msg] {
				return
			}
			dropped[msg] = true
			doc.Diagnostics = append(doc.Diagnostics, diag.Diagnostic{
				Severity: diag.Warning,
				Code:     diag.CodeExportAttributeDropped,
				Stage:    diag.StageExport,
				Object:   object,
				Message:  msg,
				Fix:      fix,
			})
		}
		// encodeCurrent encodes the meshes for the output file encodePath, leaving in encodedFiles the files to write beside it.
		var encodePath string
		var encodedFiles []scene.MeshFile
		encodeCurrent := func() ([]byte, error) {
			switch format {
			case "glb":
				var out []byte
				var report scenemodel.ExportReport
				if len(modelAnims) > 0 || scene.NeedsFullGLBExport(sc.Built) {
					// The same exporter as kiln export for skins, PBR maps and the models' clips, whose channels hold local transforms a flattened file has no nodes for; see scene.NeedsFullGLBExport.
					var err error
					if out, report, err = scene.ExportGLB(sc.Built, modelAnims); err != nil {
						return nil, err
					}
				} else {
					var buf bytes.Buffer
					if err := scenemodel.ExportGLB(sc.Built, &buf, scenemodel.ExportOptions{Flatten: true, Report: &report}); err != nil {
						return nil, err
					}
					out, report.Skipped = buf.Bytes(), scene.ExportedSkips(report.Skipped)
				}
				for _, sk := range report.Skipped {
					if meshSceneObjectKinds[sk.Kind] {
						continue
					}
					what := strings.ReplaceAll(sk.Kind, "_", " ")
					if sk.Detail != "" {
						what += " (" + sk.Detail + ")"
					}
					warnDropped(sk.Target, what, meshSkipFix[sk.Kind])
				}
				return out, nil
			default:
				for _, dr := range scene.MeshFormatDrops(sc.Built, format) {
					warnDropped(dr.Object, dr.What, "write .glb to keep skins, vertex colours and every PBR map")
				}
				b, _, files, eds, err := encodeMeshFile(sc.Built, format, inPath, encodePath, axes.set(scene.SolidOptions{Name: stem, MaterialNames: scene.MaterialNames(sc)}))
				doc.Diagnostics = append(doc.Diagnostics, eds...)
				encodedFiles = files
				return b, err
			}
		}
		// toonLooks are the looks -toon gave the parts it made, by MaterialID; every .glb written also keeps the looks the input's materials carry.
		toonLooks := maps.Clone(hairLooks)
		if format == "glb" {
			encodeMeshes := encodeCurrent
			encodeCurrent = func() ([]byte, error) {
				return scene.EncodeGLBToon(sc.Built, toonLooks, encodeMeshes)
			}
		}
		if texOpts.Active() {
			encodeMeshes := encodeCurrent
			encodeCurrent = func() ([]byte, error) {
				b, err := encodeMeshes()
				if err != nil {
					return nil, err
				}
				return applyTextureOptions(b, texOpts, &doc.Textures)
			}
		}
		// colliders, fitted once the modifiers ran and before any LOD decimates the meshes, go into every .glb written.
		var colliders *collisionOutput
		if colMode != nil {
			encodeMeshes := encodeCurrent
			encodeCurrent = func() ([]byte, error) {
				b, err := encodeMeshes()
				if err != nil {
					return nil, err
				}
				return colliders.apply(b)
			}
		}
		// A rigged model's springs name its joints, which the modifiers and the LOD levels, skinned to the same joints, keep, so every .glb written carries them.
		if format == "glb" && inExt == ".glb" {
			encodeMeshes := encodeCurrent
			encodeCurrent = func() ([]byte, error) {
				b, err := encodeMeshes()
				if err != nil {
					return nil, err
				}
				src, rerr := os.ReadFile(inPath)
				if rerr != nil {
					return b, nil
				}
				carried, _, cerr := scene.CarryGLBSpringBones(src, b)
				if cerr != nil {
					warnDropped(stem, "VRMC_springBone ("+cerr.Error()+")", "rig the output again with kiln rig -chains")
					return b, nil
				}
				return carried, nil
			}
		}
		// The hair parts' chains are new joints the input's springs know nothing of: the setup is fitted again over the output, the hair's colliders the ones fitted to its template.
		if hp := doc.HairParts; hp != nil && format == "glb" {
			encodeMeshes := encodeCurrent
			encodeCurrent = func() ([]byte, error) {
				b, err := encodeMeshes()
				if err != nil {
					return nil, err
				}
				return hairSpringSetup(b, hp)
			}
		}
		fitColliders := func() error {
			if colMode == nil {
				return nil
			}
			var err error
			if colliders, err = fitCollision(sc, *colMode, sanitizeFilePart(stem)); err != nil {
				return usagef("%v", err)
			}
			doc.Collision = &colliders.report
			if !asJSON {
				colliders.summary(a.stdout)
			}
			return nil
		}
		// refuse turns a modifier ApplyMeshModifiers will not run into a mesh-modifier-unsupported error, which exits 1 with the JSON document.
		refuse := func(err error) (bool, error) {
			if d, ok := uvSizeDiagnostic(err, inPath); ok {
				doc.Diagnostics = append(doc.Diagnostics, d)
				return true, a.finish(asJSON, &doc, &doc.result)
			}
			if pe, ok := errors.AsType[*scene.ProtectPresetError](err); ok {
				doc.Diagnostics = append(doc.Diagnostics, diag.Diagnostic{
					Severity: diag.Error,
					Code:     diag.CodeMeshModifierUnsupported,
					Stage:    diag.StageMesh,
					File:     inPath,
					Message:  pe.Error(),
					Fix:      "stand the character along +Y facing +Z or -Z, or name the regions as x,y,z,radius",
				})
				return true, a.finish(asJSON, &doc, &doc.result)
			}
			me, ok := errors.AsType[*scene.MeshModifierError](err)
			if !ok {
				return false, err
			}
			fix := fmt.Sprintf("drop %s for this input", me.Modifier)
			if !modelInput {
				fix += ", or process the other objects alone with -only"
			}
			doc.Diagnostics = append(doc.Diagnostics, diag.Diagnostic{
				Severity: diag.Error,
				Code:     diag.CodeMeshModifierUnsupported,
				Stage:    diag.StageMesh,
				Object:   me.Object,
				Message:  me.Error(),
				Fix:      fix,
			})
			return true, a.finish(asJSON, &doc, &doc.result)
		}
		if toon {
			trep, looks, terr := scene.ToonCharacter(sc.Built, scene.ToonOptions{Face: float32(toonFace), Ring: float32(toonRing), Lines: float32(toonLines), Flat: float32(toonFlat), Debug: toonDebug})
			if terr != nil {
				if done, ferr := refuse(terr); done {
					return ferr
				}
				return terr
			}
			maps.Copy(looks, hairLooks)
			doc.Toon, toonLooks = &trep, looks
			if !asJSON {
				for _, p := range trep.Parts {
					fmt.Fprintf(a.stdout, "toon %s: %d triangles\n", p.Material, p.Triangles)
				}
			}
		}
		restBounds := func() *scene.Box {
			wb, ok := scene.RestWorldBounds(sc.Built)
			if !ok {
				return nil
			}
			return &scene.Box{Min: scene.Vec{round4(wb.Min.X), round4(wb.Min.Y), round4(wb.Min.Z)}, Max: scene.Vec{round4(wb.Max.X), round4(wb.Max.Y), round4(wb.Max.Z)}}
		}

		if len(lodTargets) > 0 {
			baseRep, err := scene.ApplyMeshModifiers(sc.Built, scene.MeshProcessOptions{
				Repair:          repair,
				Cleanup:         cleanup,
				SubdivideLevels: subdivide,
				Organic:         orgOpts,
				UnwrapUV:        unwrapUV,
				UnwrapAtlasSize: uvSize,
				UnwrapAtlasMax:  uvSize,
				Center:          center,
				Ground:          ground,
				NormalizeSize:   float32(normalizeSize),
				NormalizeHeight: float32(normHeight),
			})
			if err != nil {
				if done, ferr := refuse(err); done {
					return ferr
				}
				return err
			}
			doc.MeshProcessReport = baseRep
			if err := fitColliders(); err != nil {
				return err
			}
			doc.Bounds = restBounds()
			doc.Topology = scene.AnalyzeTopology(sc)
			lodRatios, err := resolveLODTargets(lodTargets, baseRep.AfterTriangles)
			if err != nil {
				return err
			}
			// Presets resolve once on the base model rather than once per level.
			if protect, err = scene.ResolveProtectRegions(sc.Built, protect); err != nil {
				if done, ferr := refuse(err); done {
					return ferr
				}
				return err
			}
			doc.Protected = protect
			measure, err := newLODMeasure(sc.Built, inPath, lodTargets, reportPath, baseRep.AfterTriangles, freeSeams)
			if err != nil {
				return err
			}

			if err := os.MkdirAll(lodDir, 0o755); err != nil {
				return err
			}
			if format == "glb" {
				return writeMeshLODChain(a, &doc, sc, lodRatios, lodShapes, maxError, freeSeams, keepSeams, lodLayout, protect, toon, baseRep, filepath.Join(lodDir, lodStem+".glb"), len(modelAnims) == 0 && !scene.NeedsFullGLBExport(sc.Built), encodeCurrent, &encodePath, refuse, measure, asJSON)
			}
			restoreBase := scene.SnapshotDrawableMeshes(sc.Built)
			// Every level draws the face decals whole (see scene.CaptureFaceDecalParts).
			decals := scene.CaptureFaceDecalParts(sc.Built)
			decalTris, _ := countLODParts(decals)
			for i, ratio := range lodRatios {
				restoreBase()
				tris, verts := baseRep.AfterTriangles, baseRep.AfterVertices
				if ratio < 1.0 {
					lrep, lerr := scene.ApplyMeshModifiersProtected(context.Background(), sc.Built, scene.MeshProcessOptions{
						DecimateRatio: float32(ratio),
						MaxError:      float32(maxError),
						FreeSeams:     freeSeams,
						JoinParts:     toon,
					}, protect)
					if lerr != nil {
						if done, ferr := refuse(lerr); done {
							return ferr
						}
						return fmt.Errorf("lod %d (ratio %g): %w", i, ratio, lerr)
					}
					dt, dv := restoreFaceDecals(sc.Built, decals)
					tris, verts = lrep.AfterTriangles+dt, lrep.AfterVertices+dv
				}
				lodPath := filepath.Join(lodDir, fmt.Sprintf("%s_lod%d%s", lodStem, i, lodExt))
				encodePath, encodedFiles = lodPath, nil
				outBytes, eerr := encodeCurrent()
				if eerr != nil {
					return fmt.Errorf("lod %d: %w", i, eerr)
				}
				if diag.HasErrors(doc.Diagnostics) {
					diag.Sort(doc.Diagnostics)
					return a.finish(asJSON, &doc, &doc.result)
				}
				if err := media.WriteFile(lodPath, outBytes); err != nil {
					return err
				}
				sidecars, err := writeMeshFiles(lodPath, encodedFiles)
				if err != nil {
					return err
				}
				lv := lodLevelResult{
					Level:         i,
					Ratio:         ratio,
					File:          lodPath,
					Sidecars:      sidecars,
					Triangles:     tris,
					KeptTriangles: decalTris,
					Vertices:      verts,
					Bytes:         len(outBytes),
				}
				if err := measure.level(sc.Built, &lv); err != nil {
					return err
				}
				doc.LODs = append(doc.LODs, lv)
				if !asJSON {
					fmt.Fprintf(a.stdout, "lod%d (%.0f%%): %s (%d triangles, %d bytes)\n", i, ratio*100, lodPath, tris, len(outBytes))
				}
			}
			restoreBase()
			doc.Diagnostics = append(doc.Diagnostics, measure.diagnostics()...)

			manPath, err := writeLODManifest(lodDir, inPath, format, doc.LODs)
			if err != nil {
				return err
			}
			doc.LODManifest = manPath
			if doc.Report, err = measure.write(len(lodRatios)); err != nil {
				return err
			}
			return a.finish(asJSON, &doc, &doc.result)
		}

		opts := scene.MeshProcessOptions{
			Repair:          repair,
			Cleanup:         cleanup,
			SubdivideLevels: subdivide,
			DecimateRatio:   float32(decimate),
			TargetTriangles: targetTris,
			MaxError:        float32(maxError),
			FreeSeams:       freeSeams,
			JoinParts:       toon,
			Organic:         orgOpts,
			UnwrapUV:        unwrapUV,
			UnwrapAtlasSize: uvSize,
			UnwrapAtlasMax:  uvSize,
			Center:          center,
			Ground:          ground,
			NormalizeSize:   float32(normalizeSize),
			NormalizeHeight: float32(normHeight),
		}
		procRep, err := decimateMeasured(sc.Built, opts, protect, reportPath, &doc)
		if err != nil {
			if done, ferr := refuse(err); done {
				return ferr
			}
			return err
		}
		doc.MeshProcessReport = procRep
		if err := fitColliders(); err != nil {
			return err
		}

		encodePath = out
		outBytes, err := encodeCurrent()
		if err != nil {
			return err
		}
		if diag.HasErrors(doc.Diagnostics) {
			diag.Sort(doc.Diagnostics)
			return a.finish(asJSON, &doc, &doc.result)
		}
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		if err := media.WriteFile(out, outBytes); err != nil {
			return err
		}
		if doc.Sidecars, err = writeMeshFiles(out, encodedFiles); err != nil {
			return err
		}
		doc.File = out
		doc.Bytes = len(outBytes)
		doc.Bounds = restBounds()
		doc.Topology = scene.AnalyzeTopology(sc)

		if !asJSON {
			fmt.Fprintf(a.stdout, "%s (%d -> %d triangles, %d bytes)\n", out, procRep.BeforeTriangles, procRep.AfterTriangles, doc.Bytes)
			doc.Textures.summary(a.stdout)
		}
		return a.finish(asJSON, &doc, &doc.result)
	}
}

// isMeshModel reports whether path names a model file kiln mesh loads on its own rather than a scene.
func isMeshModel(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".glb", ".gltf", ".obj", ".stl":
		return true
	}
	return false
}

// loadMeshInput loads the scene or model file kiln mesh works on, a model through a wrapper scene beside it.
func loadMeshInput(path string) (*scene.Scene, []diag.Diagnostic, error) {
	if !isMeshModel(path) {
		return scene.Load(path, scene.LoadOptions{})
	}
	absModel, err := filepath.Abs(path)
	if err != nil {
		return nil, nil, err
	}
	if _, err := os.Stat(absModel); err != nil {
		return nil, nil, err
	}
	mDir := filepath.Dir(absModel)
	mStem := sanitizeFilePart(strings.TrimSuffix(filepath.Base(absModel), filepath.Ext(absModel)))
	wrapper := filepath.Join(mDir, "_kiln_mesh_wrapper.scene.yaml")
	sc, ds, err := scene.LoadBytes(wrapper, scene.WrapModelYAML(mStem, mStem, filepath.Base(absModel)), scene.LoadOptions{FS: os.DirFS(mDir)})
	return sc, scene.WrappedModelDiagnostics(wrapper, path, ds), err
}

func parseAxisValue(flagName, s string) (string, float64, error) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 2 {
		return "", 0, usagef("%s expects axis:value (e.g. y:45), got %q", flagName, s)
	}
	ax := strings.ToLower(strings.TrimSpace(parts[0]))
	if ax != "x" && ax != "y" && ax != "z" {
		return "", 0, usagef("%s axis must be x, y or z, got %q", flagName, parts[0])
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return "", 0, usagef("%s value must be finite, got %q", flagName, parts[1])
	}
	return ax, v, nil
}

// defaultUVSize is the texture size -unwrap-uv pads its charts for unless -uv-size says otherwise.
const defaultUVSize = scene.DefaultUVSize

const uvSizeUsage = "with -unwrap-uv, scale the UV charts to fill the UV square and keep 8 texels between them for a texture of `texels` per side, a power of two from 64 to 4096, whatever the size of the model"

// checkUVSize refuses a -uv-size that is not a power of two from 64 to 4096, or that is given without -unwrap-uv, which it would not change.
func checkUVSize(fs *flag.FlagSet, n int, unwrapUV bool) error {
	if n < 64 || n > 4096 || n&(n-1) != 0 {
		return usagef("-uv-size must be a power of two from 64 to 4096, got %d", n)
	}
	set := false
	fs.Visit(func(f *flag.Flag) { set = set || f.Name == "uv-size" })
	if set && !unwrapUV {
		return usagef("-uv-size needs -unwrap-uv")
	}
	return nil
}

// uvSizeDiagnostic turns the *scene.AtlasTooSmallError of a part whose charts do not fit -uv-size into a mesh-modifier-unsupported error.
func uvSizeDiagnostic(err error, file string) (diag.Diagnostic, bool) {
	ae, ok := errors.AsType[*scene.AtlasTooSmallError](err)
	if !ok {
		return diag.Diagnostic{}, false
	}
	return diag.Diagnostic{
		Severity: diag.Error,
		Code:     diag.CodeMeshModifierUnsupported,
		Stage:    diag.StageMesh,
		File:     file,
		Object:   ae.Object,
		Message:  ae.Error(),
		Fix:      fmt.Sprintf("raise -uv-size to %d or more, or cut the number of charts with -decimate or -target-tris", min(ae.Size*2, 4096)),
	}, true
}

// checkToonFlags refuses the -toon flags outside their range, without -toon, or with an output or a modifier -toon cannot work with: the parts it makes are materials of a .glb, and -repair, -subdivide, -mirror and -unwrap-uv, which run in the same pass, would fill holes at the parts' borders, split or move the UVs its paint follows, or mirror one side's paint onto the other.
func checkToonFlags(fs *flag.FlagSet, toon bool, format string, face, ring, lines, flat float64, repair bool, subdivide int, mirror string, unwrap bool) error {
	for _, f := range []struct {
		name string
		v    float64
	}{{"-toon-face", face}, {"-toon-ring", ring}, {"-toon-lines", lines}, {"-toon-flat", flat}} {
		if math.IsNaN(f.v) || f.v < 0 || f.v > 1 {
			return usagef("%s must be between 0 and 1, got %v", f.name, f.v)
		}
	}
	if !toon {
		var set []string
		fs.Visit(func(f *flag.Flag) {
			if strings.HasPrefix(f.Name, "toon-") {
				set = append(set, "-"+f.Name)
			}
		})
		if len(set) > 0 {
			return usagef("%s needs -toon", strings.Join(set, ", "))
		}
		return nil
	}
	if format != "glb" {
		return usagef("-toon needs a .glb output, which alone carries the parts' looks")
	}
	switch {
	case repair:
		return usagef("-toon cannot run with -repair; repair the model in an earlier kiln mesh pass")
	case subdivide > 0:
		return usagef("-toon cannot run with -subdivide; subdivide the model in an earlier kiln mesh pass")
	case mirror != "":
		return usagef("-toon cannot run with -mirror; mirror the model in an earlier kiln mesh pass")
	case unwrap:
		return usagef("-toon cannot run with -unwrap-uv, which would move the UVs of its painted texture")
	}
	return nil
}

// hairSpringSetup writes the spring setup of data, a model -hair-parts built hair on, fitted over its chains with the hair's colliders, its fringe and side chains stiffer beside the face.
func hairSpringSetup(data []byte, hp *scene.HairPartsReport) ([]byte, error) {
	gd, err := gltf.Load(data, nil)
	if err != nil {
		return nil, err
	}
	o := anim.SpringSetupOptions{FaceLocks: hp.FaceLocks}
	for _, c := range hp.Colliders {
		o.HairColliders = append(o.HairColliders, anim.ExplicitCollider{Bone: c.Bone, A: c.A, B: c.B, Radius: c.Radius})
	}
	sb, err := anim.SpringSetup(gd, nil, o)
	if err != nil || sb == nil {
		return data, err
	}
	return scene.SetGLBExtension(data, gltf.ExtVRMCSpringBone, sb)
}

// writeHairOverlays writes, beside out, each view's hair drawn over the hair -hair-parts built.
func writeHairOverlays(out string, hp *scene.HairPartsReport) error {
	stem := strings.TrimSuffix(out, filepath.Ext(out))
	for k, name := range []string{"front", "back"} {
		if hp.Overlays[k] == nil {
			continue
		}
		if err := media.WritePNG(stem+"-hair-"+name+".png", hp.Overlays[k]); err != nil {
			return err
		}
	}
	return nil
}
