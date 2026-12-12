package scene

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/nsgo-dev/game/pkg/loaderr"
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/scene3d"
	"github.com/nsgo-dev/game/pkg/sceneformat"
	"github.com/nsgo-dev/game/pkg/scenemodel"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
)

// SculptVersion is the only *.sculpt.yaml format version kiln reads.
const SculptVersion = 1

// SculptMinResolution and SculptMaxResolution bound a sculpt's resolution, the voxels along the longest side of its sampled box.
const (
	SculptMinResolution = 12
	SculptMaxResolution = 1024
)

// SculptMaxSampledTriangles is the most triangles Polygonize extracts. The triangles budget decimates only after extraction, so the peak memory of kiln sculpt follows the sampled triangles, about 1 GB per million: 6.2 million sampled triangles at resolution 512 peaked at 5.6 GB. A sphere filling its box samples about 7.3 million at resolution 1024.
const SculptMaxSampledTriangles = 8_000_000

// SculptDoc describes a declarative SDF / Metaball smooth-blend organic sculpt, the kiln-only *.sculpt.yaml format documented in docs/authoring.md.
type SculptDoc struct {
	Version int    `yaml:"version"`
	Name    string `yaml:"name"`
	// Params are named numbers any number of the file may use in an expression, each a number or an expression over the seed and earlier params; ParseSculpt leaves them holding the values the document was built with.
	Params map[string]float64 `yaml:"params"`
	// Seed keys the rand, randint and jitter calls of the file's expressions; kiln sculpt -seed replaces it.
	Seed int64 `yaml:"seed"`
	// Palette is a .hex palette file, relative to this file, holding every colour the file may write; kiln check, kiln sculpt and pkg/kiln builds enforce it (LintPalette).
	Palette            string           `yaml:"palette"`
	Resolution         int              `yaml:"resolution"`         // voxel resolution along longest axis (default 48, SculptMinResolution..SculptMaxResolution)
	Triangles          int              `yaml:"triangles"`          // optional QEM decimation target for the extracted mesh; 0 keeps every triangle
	Smoothness         float64          `yaml:"smoothness"`         // default polynomial smooth-blend radius k (metres)
	Mirror             string           `yaml:"mirror"`             // optional "", "x", "y", or "z"
	Color              string           `yaml:"color"`              // optional hex #rrggbb base color
	Roughness          *float64         `yaml:"roughness"`          // optional 0..1
	Metallic           *float64         `yaml:"metallic"`           // optional 0..1
	AORadius           *float64         `yaml:"aoRadius"`           // optional > 0 (metres); nil uses auto radius from sculpt span and voxel
	AOStrength         *float64         `yaml:"aoStrength"`         // optional 0..1 (glTF occlusionTexture strength); nil uses 1
	AODarken           *float64         `yaml:"aoDarken"`           // optional 0..1; darkens BaseColor in occluded crevices when baking AO
	CurvatureRoughness *float64         `yaml:"curvatureRoughness"` // optional -1..1; shifts Roughness by SDF curvature when baking ORM (positive: smoother convex edges, rougher crevices)
	Materials          []SculptMaterial `yaml:"materials"`          // optional named materials primitives refer to, in list order
	SkinBlend          *float64         `yaml:"skinBlend"`          // optional weight blend radius (metres) independent of each primitive's k; nil uses max(smoothness, 2 voxels)
	ColorBlend         *float64         `yaml:"colorBlend"`         // optional colour and material blend radius (metres) every primitive uses instead of its k; nil keeps each primitive's k
	Bones              []SculptBone     `yaml:"bones"`              // optional skeleton, parents before children
	Groups             []SculptGroup    `yaml:"groups"`             // optional blend groups primitives join with their group key, at most SculptMaxGroups
	// Frames are optional local coordinate systems, parents first, at most SculptMaxFrames (sculpt_frame.go); a primitive, group or bone binds one with its frame key and is written in its coordinates.
	Frames []SculptFrame `yaml:"frames"`
	// Poses maps a pose name to the frames it changes, each entry replacing the pos or rot it sets.
	Poses      map[string]map[string]SculptFramePose `yaml:"poses"`
	Primitives []SculptPrimitive                     `yaml:"primitives"`
	// Profiles are named radius, width and twist curves with a section and edge that a tube written with from takes with its profile key, replacing the built-in profile of the same name (sculpt_tube_profile.go).
	Profiles []SculptTubeProfile `yaml:"profiles"`
	// Detail moves the whole sculpt's folded surface by noise, cellular patterns or stripes evaluated in sculpt space (sculpt_detail.go).
	Detail []SculptDetail `yaml:"detail"`
	// Shapes are named shape keys, each a change to frames and primitives that kiln sculpt writes as a morph target of the mesh (sculpt_shape.go).
	Shapes []SculptShape `yaml:"shapes"`
	// Pose names the entry of Poses CompileSculpt applies ("" for none), set by kiln sculpt -pose rather than by the file.
	Pose string `yaml:"-"`
	// shapeFrames are the frame changes of the shape this document is a copy for, applied over Pose, and shapePath that shape's field path; both empty outside CompileSculptShapes.
	shapeFrames map[string]SculptFramePose
	shapePath   string
	// draft enables fast draft compilation (set by CompileSculptDraftCtx on a shallow copy).
	draft bool
}

// SculptMaxGroups is the most blend groups a sculpt declares.
const SculptMaxGroups = 256

// SculptGroup is one blend group of a SculptDoc: its members fold in file order into a field of their own, each with its own op and k, and that field then enters the document's fold once, at the position of the group's first member, combined by Op over K. Blend groups do not nest. Frame is the frame of the members that set none.
type SculptGroup struct {
	Name       string   `yaml:"name"`
	Op         string   `yaml:"op"`         // union (default), subtract, intersect
	K          *float64 `yaml:"k"`          // blend radius (metres) of the whole group into the sculpt; nil uses doc Smoothness
	ColorBlend *float64 `yaml:"colorBlend"` // colour and material blend radius (metres) of the group into the sculpt; nil uses doc ColorBlend, then K
	Frame      string   `yaml:"frame"`      // optional frame of the members that set no frame of their own
	// Surface is fused (the default), folding the group into the sculpt's one surface, or separate, polygonizing it as its own shells (sculpt_shell.go), which Shells makes one of the whole group ("group", the default) or one of each member ("member"), sampled at Resolution (the document's when nil) and smoothed by Smooth Taubin iterations (0 when nil). Blend gives each shell the fillet the fused group makes with the sculpt over K, so it meets the main solid without a crease.
	Surface    string `yaml:"surface"`
	Shells     string `yaml:"shells"`
	Resolution *int   `yaml:"resolution"`
	Smooth     *int   `yaml:"smooth"`
	Blend      bool   `yaml:"blend"`
	// Detail moves the group's whole surface by noise or stripes evaluated in sculpt space (sculpt_detail.go).
	Detail []SculptDetail `yaml:"detail"`
}

// SculptBone is one bone of a SculptDoc's skeleton: a joint at Head, pointing at Tail, under the bone Parent names (a root when empty), both in the coordinates of Frame when set. Orient "bone" turns the joint's rest axes to the bone (see boneRestRotation); the default, "world", leaves them on the sculpt's axes.
type SculptBone struct {
	Name   string     `yaml:"name"`
	Parent string     `yaml:"parent"`
	Head   [3]float64 `yaml:"head"`
	Tail   [3]float64 `yaml:"tail"`
	Frame  string     `yaml:"frame"`
	Orient string     `yaml:"orient"`
}

// SculptMaterial is one named material of a SculptDoc; a key it leaves out falls back to the document's color, roughness, metallic, aoDarken or curvatureRoughness.
type SculptMaterial struct {
	Name               string   `yaml:"name"`
	Color              string   `yaml:"color"`              // optional hex #rrggbb
	Roughness          *float64 `yaml:"roughness"`          // optional 0..1
	Metallic           *float64 `yaml:"metallic"`           // optional 0..1
	AODarken           *float64 `yaml:"aoDarken"`           // optional 0..1
	CurvatureRoughness *float64 `yaml:"curvatureRoughness"` // optional -1..1
	// Alpha is the material's opacity from 0 to 1; below 1 the material blends over what is behind it. DoubleSided draws back faces too, for open-looking thin parts seen from inside such as a skirt's lining. Unlit draws the base colour plus emissive without lighting, for eye highlights and flat anime fills. Emissive is the sRGB colour the surface gives off, times EmissiveStrength (1 when nil). Clearcoat, Sheen and Subsurface are a material file's keys of the same names. The pinned NSGo Game writes each of these to the .glb. Toon, outline, rim and anisotropy settings remain on the scene.
	Alpha              *float64          `yaml:"alpha"`
	DoubleSided        bool              `yaml:"doubleSided"`
	Unlit              bool              `yaml:"unlit"`
	Emissive           string            `yaml:"emissive"`
	EmissiveStrength   *float64          `yaml:"emissiveStrength"`
	Clearcoat          *float64          `yaml:"clearcoat"`          // optional 0..1
	ClearcoatRoughness *float64          `yaml:"clearcoatRoughness"` // optional 0..1
	Sheen              *SculptSheen      `yaml:"sheen"`
	Subsurface         *SculptSubsurface `yaml:"subsurface"`
}

// SculptSheen is a material's sheen, the soft grazing-angle glow of cloth, felt and feathers: Color (sRGB #rrggbb, white when empty) times Strength (1 when nil), at Roughness (resource.DefaultSheenRoughness when nil).
type SculptSheen struct {
	Color     string   `yaml:"color"`
	Strength  *float64 `yaml:"strength"`
	Roughness *float64 `yaml:"roughness"`
}

// SculptSubsurface is a material's subsurface scattering, for skin, wax and leaves: Amount of the diffuse light comes back tinted by Color (sRGB #rrggbb, white when empty), through a thin surface when Radius is 0 and around a solid's lit side above 0.
type SculptSubsurface struct {
	Amount float64 `yaml:"amount"`
	Color  string  `yaml:"color"`
	Radius float64 `yaml:"radius"`
}

// SculptPrimitive is one signed-distance primitive combined into a SculptDoc.
type SculptPrimitive struct {
	// Name is an optional identifier, unique among the primitives and made of A-Z, a-z, 0-9, _, . and -, that diagnostics and the -json reports print after the primitive's path, "primitives[i](name)", so a finding can be traced back to the part it is about; copy j of a repeated primitive is "name#j".
	Name       string     `yaml:"name"`
	Shape      string     `yaml:"shape"`      // sphere, ellipsoid, capsule, box, torus, tube
	Op         string     `yaml:"op"`         // union (default), subtract, intersect, paint
	K          *float64   `yaml:"k"`          // smooth blend radius (metres); nil uses doc Smoothness
	ColorBlend *float64   `yaml:"colorBlend"` // colour and material blend radius (metres); nil uses doc ColorBlend, then K
	Pos        [3]float64 `yaml:"pos"`        // center for sphere/ellipsoid/box/torus
	Radius     float64    `yaml:"-"`          // sphere/capsule/torus major radius, a tube's constant radius; ParseSculpt sets it from the file's radius when that is a number
	// RadiusIn is the file's radius, a number or, on a tube written with from, [t, value] keys.
	RadiusIn   SculptCurve `yaml:"radius"`
	RadiusB    float64     `yaml:"radiusB"`    // optional end radius for tapered capsule (0 uses Radius)
	TubeRadius float64     `yaml:"tubeRadius"` // torus minor radius
	Radii      [3]float64  `yaml:"radii"`      // ellipsoid half-axes
	Size       [3]float64  `yaml:"size"`       // box full dimensions
	Round      float64     `yaml:"round"`      // optional box rounding bevel radius
	A          [3]float64  `yaml:"a"`          // capsule start point
	B          [3]float64  `yaml:"b"`          // capsule end point
	Mirror     *bool       `yaml:"mirror"`     // override doc mirror for this primitive
	Material   string      `yaml:"material"`   // optional name from SculptDoc.Materials; "" uses the document's material
	Color      string      `yaml:"color"`      // optional hex #rrggbb overriding the material colour for this primitive only
	Bone       string      `yaml:"bone"`       // optional bone from SculptDoc.Bones the primitive's surface follows
	MirrorBone string      `yaml:"mirrorBone"` // optional bone the mirrored reflection follows instead of Bone
	Group      string      `yaml:"group"`      // optional name from SculptDoc.Groups the primitive folds into; its k and op then blend it within the group
	Frame      string      `yaml:"frame"`      // optional name from SculptDoc.Frames whose coordinates the primitive is written in; "" uses its group's frame, then sculpt space
	// Sharp keeps the primitive's creases and corners crisp: the mesher places the vertices of the cells within 1.5 voxels of its own surface on its creases and corners (dual contouring) and splits the normals along creases sharper than 30 degrees. It does not change k, so a crisp join needs k 0 on the primitive. A paint refuses it.
	Sharp bool `yaml:"sharp"`
	// SharpWith names primitives folded before this one, in the same group or both outside groups, that it joins with a hard, crisp seam: its k fades to 0 where the solid it joins is one of theirs, and the mesher creases the cells near both surfaces, while its other joins keep its k and its own edges stay as they are unless Sharp is also set.
	SharpWith []string `yaml:"sharpWith"`
	// Rot rotates the primitive by these angles in radians about the X, Y and Z axes, applied in that order about fixed axes (Rz * Ry * Rx), the convention of a scene object's rotX, rotY and rotZ. A sphere, ellipsoid, box or torus turns about its pos, a capsule about the midpoint of a and b and a tube about the centroid of its points; a sphere is unchanged by it.
	Rot [3]float64 `yaml:"rot"`
	// Points, Up and Closed are a tube's: the control points its centre line passes through, the reference for its cross-section's orientation at the first point, and whether the last point joins back to the first. Every other shape refuses them.
	Points []SculptTubePoint `yaml:"points"`
	Up     *[3]float64       `yaml:"up"`
	Closed bool              `yaml:"closed"`
	// From, To or Dir and Length, Bend and Segments write a tube without points: kiln places Segments control points (8 when 0) evenly along the curve from From to To (or along Dir for Length metres), its tip moved by Bend's part across that line, and takes their radius, width and twist from the curves RadiusIn, Width and Twist over the fraction t of the length, and from Profile, the name of a profile, for the keys the tube leaves out (sculpt_tube_profile.go).
	From     *[3]float64 `yaml:"from"`
	To       *[3]float64 `yaml:"to"`
	Dir      *[3]float64 `yaml:"dir"`
	Length   float64     `yaml:"length"`
	Bend     [3]float64  `yaml:"bend"`
	Segments int         `yaml:"segments"`
	Width    SculptCurve `yaml:"width"`
	Twist    SculptCurve `yaml:"twist"`
	Profile  string      `yaml:"profile"`
	// Section is a tube's cross-section, stadium (the default), ellipse or lens, and Edge the half-thickness of a lens's rim, and the rounding of an ellipse's outline and of both one's ends, as a fraction of the radius (sculptDefaultEdge when nil).
	Section string   `yaml:"section"`
	Edge    *float64 `yaml:"edge"`
	// Snap moves the primitive to a set distance from the solid the primitives before it built: its pos, a capsule's a (b following by the same offset), or every point of a tube.
	Snap *SculptSnap `yaml:"snap"`
	// Gradient colours a tube along its length, and Bones binds it to a chain of bones along it, each [t, value] keys over the fraction of its length (sculpt_tube_ramp.go). Gather folds a tube's ribbon into a frill (sculpt_tube_gather.go).
	Gradient SculptKeys        `yaml:"gradient"`
	Bones    SculptKeys        `yaml:"bones"`
	Gather   *SculptTubeGather `yaml:"gather"`
	// Outline, Thickness, Wrap and Aspect are a panel's: a thin sheet cut from a 2D outline, flat or wrapped about its Y axis (sculpt_panel.go).
	Outline   [][]float64  `yaml:"outline"`
	Thickness float64      `yaml:"thickness"`
	Wrap      [][2]float64 `yaml:"wrap"`
	Aspect    *float64     `yaml:"aspect"`
	// Conform lays a panel's sheet that many metres off the solid built before it (sculpt_conform.go), and Roll rolls its rim into a bead of that radius.
	Conform *float64 `yaml:"conform"`
	Roll    float64  `yaml:"roll"`
	// Trim colours a band along the edge of a tube's ribbon or a panel (sculpt_trim.go).
	Trim *SculptTrim `yaml:"trim"`
	// Strands makes a tube a set of strands filling the sheet between guide curves (sculpt_strands.go), and Locks a set of locks of hair laid over a scalp (sculpt_locks.go).
	Strands *SculptStrands `yaml:"strands"`
	Locks   *SculptLocks   `yaml:"locks"`
	// Repeat expands the primitive into copies with stepped offset, rotation, scale and colour (sculpt_repeat.go), each taking the primitive's other keys.
	Repeat *SculptRepeat `yaml:"repeat"`
	// Detail moves the primitive's surface by noise or stripes evaluated in its own frame (sculpt_detail.go).
	Detail []SculptDetail `yaml:"detail"`
	// keys is the set of keys the primitive's mapping in the file sets, which ParseSculpt records so a key set to its zero value (`pos: [0, 0, 0]` on a tube, `closed: false` on a sphere) is refused like any other value; nil for a primitive built in code, which then counts a key as set when its value is not zero.
	keys map[string]bool
	// generated is whether resolveTubeParams made the tube's points from its from, to and profile keys rather than the file listing them.
	generated bool
	// curves are a generated tube's radius, width and twist along its length, which compileTube samples between the generated points.
	curves *tubeCurves
	// pointFrames are the frames the tube's points name, nil when none does (expandSculptPrimitives).
	pointFrames []tubePointFrame
}

// sets reports whether the primitive sets key: the file names it, or its value is not zero (nonZero).
func (p *SculptPrimitive) sets(key string, nonZero bool) bool { return nonZero || p.keys[key] }

type compiledPrim struct {
	shape string
	op    string
	k     float64
	// cb is the band the primitive's colour and material blend over, its colorBlend (the document's when it sets none) or else k; the distance and the bone weights keep k. ownCB is whether the primitive sets colorBlend itself, which SculptColorBlendDiagnostics checks has an edge to apply to.
	cb         float64
	ownCB      bool
	pos        [3]float64
	a, b       [3]float64
	r1, r2     float64
	radii      [3]float64
	halfSize   [3]float64
	round      float64
	mirrorAxis string
	// mat is the primitive's index into SculptField.materials (0 is the document's own material), color its linear surface colour, and paints whether it adds colour and material weight: every union does, and a subtract or intersect only when it sets material or color, painting the surface it cuts.
	mat    int
	color  math3d.Vec4
	paints bool
	// bone and mirrorBone index SculptField.bones, -1 for none: the bone the primitive's own surface follows, and the one its mirrored reflection follows.
	bone, mirrorBone int
	// weighs is whether the primitive takes bone weight in the skin's weight fold, independent of paints: every union does, and a subtract or intersect only when it binds a bone or mirrorBone, so the surface it cuts follows that bone, while an unbound cut keeps the weights of what it cuts whatever its colour.
	weighs bool
	// rot is the primitive's rotation (row-major, its columns the primitive's own axes in sculpt space), and rotated whether evalPrim turns an ellipsoid, box or torus by it about pos; a capsule's rotation is applied to a and b when compiling, and a sphere has none to apply.
	rotated bool
	rot     [3][3]float64
	// tube is a tube's centre line divided into sub-segments, nil for every other shape.
	tube *compiledTube
	// panel is a panel's sheet in its own frame (pos, rot), nil for every other shape.
	panel *compiledPanel
	// group indexes SculptField.groups, -1 for a primitive outside every group.
	group int32
	// sharp is the primitive's sharp key: the mesher places the vertices near its surface on creases and corners (sculpt_sharp.go).
	sharp bool
	// detail is the primitive's surface detail, nil for none.
	detail *compiledDetail
	// pairs are the primitives its sharpWith names (every copy of a repeated one), which it joins with a hard seam (joinK), and seamOnly whether sharpWith rather than sharp made it sharp, so only the cells near one of their surfaces too are creased.
	pairs    []int32
	seamOnly bool
	// trim colours a band along the edge of a tube's ribbon or a panel (sculpt_trim.go), nil for none.
	trim *compiledTrim
	// sdf replaces the shape's distance with an outside signed distance field (PolygonizeSDF), the shape then only bounding it.
	sdf func(x, y, z float64) float64
}

// compiledGroup is one compiled blend group: its members (indices into SculptField.prims, in file order) fold into the group's own field, which joins the document's fold by op over k. cb is the band its colour and material blend over and ownCB whether the group sets colorBlend itself; paints and weighs are whether any member paints or weighs.
type compiledGroup struct {
	name           string
	op             string
	k, cb          float64
	ownCB          bool
	members        []int32
	paints, weighs bool
	// separate is whether the group is polygonized as its own shells rather than folded into the sculpt, perMember whether each member makes a shell, blend whether each shell carries its fillet with the main solid (sculpt_shell.go), res the shells' resolution (0 for the document's), resKey the field it was set at, and smooth their Taubin iterations.
	separate, perMember, blend bool
	res                        int
	resKey                     string
	smooth                     int
	// detail is the group's surface detail, applied to its folded field before it joins the sculpt; nil for none.
	detail *compiledDetail
}

// SculptFieldError is a problem with the sculpt document's value at Field, a loaderr path such as "primitives[2].radius" ("" for the whole document).
type SculptFieldError struct {
	Field string
	Msg   string
	// Fix is the change that resolves it, when the message alone does not say.
	Fix string
}

func (e *SculptFieldError) Error() string {
	if e.Field == "" {
		return e.Msg
	}
	return e.Field + ": " + e.Msg
}

func sculptFieldErr(field, format string, args ...any) error {
	return &SculptFieldError{Field: field, Msg: fmt.Sprintf(format, args...)}
}

// sculptFieldErrFix is sculptFieldErr with the fix the diagnostic offers.
func sculptFieldErrFix(field, fix, format string, args ...any) error {
	return &SculptFieldError{Field: field, Msg: fmt.Sprintf(format, args...), Fix: fix}
}

// checkFinite reports the first NaN or infinite value of field, so a bad number names its key instead of surfacing later as an empty surface or a missing union.
func checkFinite(field string, vs ...float64) error {
	for _, v := range vs {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return sculptFieldErr(field, "must be a finite number, got %v", v)
		}
	}
	return nil
}

var yamlLineRE = regexp.MustCompile(`^line (\d+): (.*)$`)

// ParseSculpt decodes a *.sculpt.yaml document strictly: an unknown or misspelt key, a value of the wrong type and a version other than SculptVersion are each an error diagnostic on its line.
func ParseSculpt(file string, data []byte) (*SculptDoc, []diag.Diagnostic) {
	return ParseSculptVars(file, data, Vars{})
}

// ParseSculptVars is ParseSculpt with v replacing the file's params and seed.
func ParseSculptVars(file string, data []byte, v Vars) (*SculptDoc, []diag.Diagnostic) {
	var doc SculptDoc
	if ds := decodeStrict(file, "sculpt", data, &doc, &v); ds != nil {
		return nil, ds
	}
	if v.Seed != nil {
		doc.Seed = *v.Seed
	}
	recordSculptKeys(data, &doc)
	for i := range doc.Primitives {
		if p := &doc.Primitives[i]; p.RadiusIn.Keys == nil {
			p.Radius = p.RadiusIn.Num
		}
	}
	if doc.Version != SculptVersion {
		line, col := loaderr.FindField(data, "version")
		return nil, []diag.Diagnostic{{Severity: diag.Error, Code: diag.CodeSchema, Stage: diag.StageSchema, File: file, Line: line, Column: col, Field: "version",
			Message: fmt.Sprintf("version is %d; kiln reads sculpt files of version %d", doc.Version, SculptVersion), Fix: fmt.Sprintf("set version: %d", SculptVersion)}}
	}
	return &doc, nil
}

// recordSculptKeys records on each of doc's primitives the keys its mapping in data sets. data has already decoded into doc, so it parses; a primitive whose mapping cannot be found keeps no keys.
func recordSculptKeys(data []byte, doc *SculptDoc) {
	var root yaml.Node
	if yaml.Unmarshal(data, &root) != nil || len(root.Content) == 0 {
		return
	}
	deref := func(n *yaml.Node) *yaml.Node {
		for n != nil && n.Kind == yaml.AliasNode {
			n = n.Alias
		}
		return n
	}
	top := deref(root.Content[0])
	if top == nil || top.Kind != yaml.MappingNode {
		return
	}
	for k := 0; k+1 < len(top.Content); k += 2 {
		if top.Content[k].Value != "primitives" {
			continue
		}
		seq := deref(top.Content[k+1])
		if seq == nil || seq.Kind != yaml.SequenceNode || len(seq.Content) != len(doc.Primitives) {
			return
		}
		for i, item := range seq.Content {
			item = deref(item)
			if item == nil || item.Kind != yaml.MappingNode {
				continue
			}
			keys := make(map[string]bool, len(item.Content)/2)
			for j := 0; j+1 < len(item.Content); j += 2 {
				keys[item.Content[j].Value] = true
			}
			doc.Primitives[i].keys = keys
		}
		return
	}
}

// yamlErrLine returns the line number a yaml.v3 syntax error names ("yaml: line 3: ..."), or 0.
func yamlErrLine(msg string) int {
	if m := yamlLineRE.FindStringSubmatch(strings.TrimPrefix(msg, "yaml: ")); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 0
}

// SculptDiagnostic turns a BuildSculptMesh error into an error diagnostic, placed on the line of the field a SculptFieldError names.
func SculptDiagnostic(file string, data []byte, err error) diag.Diagnostic {
	d := diag.Diagnostic{Severity: diag.Error, Code: diag.CodeBuildFailed, Stage: diag.StageBuild, File: file, Message: err.Error()}
	var fe *SculptFieldError
	if errors.As(err, &fe) && fe.Field != "" {
		d.Field = fe.Field
		d.Line, d.Column = sculptFindField(data, fe.Field)
		d.Fix = fe.Fix
		// The document may not compile, so the names come from a lenient read of the file.
		var named struct {
			Primitives []struct {
				Name  string `yaml:"name"`
				Shape string `yaml:"shape"`
				Group string `yaml:"group"`
				Frame string `yaml:"frame"`
			} `yaml:"primitives"`
		}
		if yaml.Unmarshal(data, &named) == nil {
			names := make([]string, len(named.Primitives))
			for i, p := range named.Primitives {
				name := ""
				if sculptNameRE.MatchString(p.Name) {
					name = p.Name
				}
				names[i] = sculptTag(name, p.Shape, p.Group, p.Frame)
			}
			if label := labelSculptPath(fe.Field, names); label != fe.Field {
				d.Message = strings.Replace(d.Message, fe.Field, label, 1)
			}
		}
	}
	return d
}

// SculptField is a compiled sculpt document: its primitives, materials and sampling grid, ready to polygonise and to answer distance and blend-weight queries in the sculpt's own space.
type SculptField struct {
	prims []compiledPrim
	// groups are the blend groups in file order, and order the primitives in the order the fold visits them: file order, except that each group's members come together, in file order, at the position of its first member.
	groups    []compiledGroup
	order     []int32
	materials []sculptSurface
	minB      [3]float64
	voxel     float64
	nx        int
	ny        int
	nz        int
	mirAx     int
	half      int
	// res is the resolution the grid was sized for, and span and inflation the unpadded longest side of the sampled box and the most the smooth unions can swell the surface, from which sculptPadVoxel sizes the grid for any resolution.
	res       int
	span      float64
	inflation float64
	// bones is the skeleton in file order (parents first) and skinBlend the blend radius of the skin weights, both unused without bones.
	bones     []sculptBone
	skinBlend float64
	// snaps lists every anchor surface snapping moved, in file order, in sculpt space.
	snaps []SculptSnapUse
	// frames are the compiled local frames in file order, pose applied.
	frames []sculptFrame
	// paths is each primitive's field path, "primitives[i]" or a repeated copy's "primitives[i]#j", and srcs the index i in the file's primitives list.
	paths []string
	srcs  []int
	// names is each authored primitive's name, "" for one without, indexed like the file's primitives list; label prints a path with it. tags is the name, or sculptTag's label of a primitive without one, which tag prints a path with for diagnostics and legends.
	names []string
	tags  []string
	// shells are the separate groups' shells in group declaration order, then member order (sculpt_shell.go), and primShell each primitive's surface tag: 0 for the main solid, k for shells[k-1]; both nil without separate groups. noMain is whether every solid primitive is in a separate group, so the main solid has no surface. resKey is the field that set res, "" for the document's resolution.
	shells    []sculptShell
	primShell []int32
	noMain    bool
	resKey    string
	// clip is, for a blend shell, 1 + the index of the group whose shell it is: the field is then the fused sculpt's cut to where that group's field is within the group's k, the fillet's reach (sculpt_shell.go). 0 for every other field.
	clip int
	// sharp lists every sharp primitive of the sculpt in file order with the boxes their gate tests a cell against, sized for this field's voxel; only those this field's fold visits gate its cells (sculpt_sharp.go).
	sharp []sculptSharpPrim
	// detail is the document's surface detail, applied to the whole folded field in sculpt space; nil for none.
	detail *compiledDetail
	// noDetail leaves every detail layer out of the field, its intervals and its bounds: the field a snap reads, which targets the base surface.
	noDetail bool
	// normalLayers adds the `layer: normal` detail layers to the field and its bounds: the field BakeSculptNormals reads, on a copy of the meshed one.
	normalLayers bool
	// aoRadius and aoStrength are the document's AO bake settings (0 and 1 when unset), and hasAOSettings / hasORMSettings record whether the file opted into automatic AO or ORM baking.
	aoRadius       float64
	aoStrength     float64
	hasAOSettings  bool
	hasORMSettings bool
	// draft enables fast draft extraction and painting (no sharp QEF, no Newton projection, brick-pruned single-pass painting).
	draft bool
}

// sculptBone is one compiled bone: parent indexes SculptField.bones (-1 for a root) and head and tail are in sculpt space.
type sculptBone struct {
	name       string
	parent     int
	head, tail [3]float64
	// alongBone turns the joint's rest axes to the bone (orient: bone).
	alongBone bool
}

// sculptSurface is one material a sculpt can assign: index 0 is the document's own material (color, roughness and metallic at the top level), followed by SculptDoc.Materials in list order.
type sculptSurface struct {
	name      string
	mat       scenemodel.Material
	aoDarken  float64
	curvRough float64
}

// sculptDefaultColor is the linear base colour of a sculpt that sets no colour anywhere.
var sculptDefaultColor = math3d.Vec4{X: 0.72, Y: 0.70, Z: 0.68, W: 1}

// SculptDefaultMaterialName is the name kiln reports for a sculpt's document-level material, which primitives without a material key use.
const SculptDefaultMaterialName = "default"

// BuildSculptMesh evaluates doc's smooth-blended signed distance field on a padded voxel grid and extracts a watertight, outward-wound, analytical-normal triangle mesh via Surface Nets. A value problem is a *SculptFieldError naming its field, and a surface that does not come out closed is an error rather than a mesh with holes.
func BuildSculptMesh(doc *SculptDoc, resOverride int) (render3d.Mesh, math3d.AABB, error) {
	f, err := CompileSculpt(doc, resOverride)
	if err != nil {
		return render3d.Mesh{}, math3d.AABB{}, err
	}
	return f.Polygonize()
}

// parseSculptColor parses an sRGB '#rrggbb' (the '#' optional) into a linear RGBA colour with alpha 1.
func parseSculptColor(field, s string) (math3d.Vec4, error) {
	raw := strings.TrimPrefix(strings.TrimSpace(s), "#")
	v, err := strconv.ParseUint(raw, 16, 32)
	if len(raw) != 6 || err != nil {
		return math3d.Vec4{}, sculptFieldErr(field, "must be an sRGB '#rrggbb', got %q", s)
	}
	return math3d.Vec4{X: srgbByteToLinear(uint8(v >> 16)), Y: srgbByteToLinear(uint8(v >> 8)), Z: srgbByteToLinear(uint8(v)), W: 1}, nil
}

func srgbByteToLinear(v uint8) float32 {
	x := float64(v) / 255.0
	if x <= 0.04045 {
		return float32(x / 12.92)
	}
	return float32(math.Pow((x+0.055)/1.055, 2.4))
}

// sculptUnit checks an optional roughness or metallic value and returns it, or def when v is nil.
func sculptUnit(field string, v *float64, def float32) (float32, error) {
	if v == nil {
		return def, nil
	}
	if !(*v >= 0 && *v <= 1) {
		return 0, sculptFieldErr(field, "must be between 0 and 1, got %v", *v)
	}
	return float32(*v), nil
}

// sculptSignedUnit checks an optional value in [-1, 1] and returns it, or def when v is nil.
func sculptSignedUnit(field string, v *float64, def float64) (float64, error) {
	if v == nil {
		return def, nil
	}
	if !(*v >= -1 && *v <= 1) {
		return 0, sculptFieldErr(field, "must be between -1 and 1, got %v", *v)
	}
	return *v, nil
}

// compileSculptMaterials validates the document-level material and doc.Materials and returns them as sculptSurfaces (the document's first) with a name-to-index map, in which SculptDefaultMaterialName is the document's material and is reserved.
func compileSculptMaterials(doc *SculptDoc) ([]sculptSurface, map[string]int, error) {
	base := scenemodel.Material{BaseColor: sculptDefaultColor, Roughness: 0.55}
	if strings.TrimSpace(doc.Color) != "" {
		c, err := parseSculptColor("color", doc.Color)
		if err != nil {
			return nil, nil, err
		}
		base.BaseColor = c
	}
	var err error
	if base.Roughness, err = sculptUnit("roughness", doc.Roughness, base.Roughness); err != nil {
		return nil, nil, err
	}
	if base.Metallic, err = sculptUnit("metallic", doc.Metallic, base.Metallic); err != nil {
		return nil, nil, err
	}
	baseAODarken32, err := sculptUnit("aoDarken", doc.AODarken, 0)
	if err != nil {
		return nil, nil, err
	}
	baseCurvRough, err := sculptSignedUnit("curvatureRoughness", doc.CurvatureRoughness, 0)
	if err != nil {
		return nil, nil, err
	}
	surfaces := []sculptSurface{{name: SculptDefaultMaterialName, mat: base, aoDarken: float64(baseAODarken32), curvRough: baseCurvRough}}
	// The document's material is reachable by its reported name too, so `material: default` on a primitive means the same as leaving the key out, and no declared material can share that name in -json or the .glb.
	byName := map[string]int{SculptDefaultMaterialName: 0}
	for i, m := range doc.Materials {
		field := func(key string) string { return loaderr.Path("materials", i, key) }
		name := strings.TrimSpace(m.Name)
		if name == "" {
			return nil, nil, sculptFieldErr(field("name"), "every material needs a name")
		}
		if name == SculptDefaultMaterialName {
			return nil, nil, sculptFieldErr(field("name"), "%q names the document's own material (color, roughness and metallic at the top of the file); give this material another name", name)
		}
		if _, dup := byName[name]; dup {
			return nil, nil, sculptFieldErr(field("name"), "material %q is declared twice", name)
		}
		mat := base
		if strings.TrimSpace(m.Color) != "" {
			if mat.BaseColor, err = parseSculptColor(field("color"), m.Color); err != nil {
				return nil, nil, err
			}
		}
		if mat.Roughness, err = sculptUnit(field("roughness"), m.Roughness, base.Roughness); err != nil {
			return nil, nil, err
		}
		if mat.Metallic, err = sculptUnit(field("metallic"), m.Metallic, base.Metallic); err != nil {
			return nil, nil, err
		}
		matAODarken32, err := sculptUnit(field("aoDarken"), m.AODarken, baseAODarken32)
		if err != nil {
			return nil, nil, err
		}
		matCurvRough, err := sculptSignedUnit(field("curvatureRoughness"), m.CurvatureRoughness, baseCurvRough)
		if err != nil {
			return nil, nil, err
		}
		if err := compileSculptMaterialLook(field, &m, &mat); err != nil {
			return nil, nil, err
		}
		byName[name] = len(surfaces)
		surfaces = append(surfaces, sculptSurface{name: name, mat: mat, aoDarken: float64(matAODarken32), curvRough: matCurvRough})
	}
	return surfaces, byName, nil
}

// CompileSculpt validates doc and compiles it into a SculptField, sizing the sampling grid for resOverride (or the document's resolution when 0). A value problem is a *SculptFieldError naming its field.
func CompileSculpt(doc *SculptDoc, resOverride int) (*SculptField, error) {
	return CompileSculptCtx(context.Background(), doc, resOverride)
}

// CompileSculptCtx is CompileSculpt that stops promptly when ctx is cancelled.
func CompileSculptCtx(ctx context.Context, doc *SculptDoc, resOverride int) (*SculptField, error) {
	draft := doc != nil && doc.draft
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if doc == nil || len(doc.Primitives) == 0 {
		return nil, sculptFieldErr("primitives", "the sculpt has no primitives")
	}
	res := doc.Resolution
	if resOverride > 0 {
		res = resOverride
	}
	if res == 0 {
		res = 48
	}
	if res < SculptMinResolution || res > SculptMaxResolution {
		return nil, sculptFieldErr("resolution", "must be between %d and %d, got %d", SculptMinResolution, SculptMaxResolution, res)
	}
	docMirror := strings.ToLower(strings.TrimSpace(doc.Mirror))
	if docMirror != "" && !slices.Contains(sculptAxes, docMirror) {
		return nil, sculptFieldErr("mirror", "must be x, y or z, got %q", doc.Mirror)
	}
	if err := checkFinite("smoothness", doc.Smoothness); err != nil {
		return nil, err
	}
	defaultK := doc.Smoothness
	if defaultK < 0 {
		return nil, sculptFieldErr("smoothness", "must be non-negative, got %v", defaultK)
	}
	surfaces, matByName, err := compileSculptMaterials(doc)
	if err != nil {
		return nil, err
	}
	frames, err := compileSculptFrames(doc)
	if err != nil {
		return nil, err
	}
	bones, boneByName, err := compileSculptBones(doc, frames)
	if err != nil {
		return nil, err
	}
	if doc.Triangles < 0 {
		return nil, sculptFieldErr("triangles", "must be positive, or absent to keep every triangle, got %d", doc.Triangles)
	}
	if doc.SkinBlend != nil {
		if err := checkFinite("skinBlend", *doc.SkinBlend); err != nil {
			return nil, err
		}
		if *doc.SkinBlend <= 0 {
			return nil, sculptFieldErr("skinBlend", "must be positive, got %v", *doc.SkinBlend)
		}
	}

	var aoRadius float64
	if doc.AORadius != nil {
		if err := checkFinite("aoRadius", *doc.AORadius); err != nil {
			return nil, err
		}
		if *doc.AORadius <= 0 {
			return nil, sculptFieldErr("aoRadius", "must be positive, got %v", *doc.AORadius)
		}
		aoRadius = *doc.AORadius
	}
	aoStrength := 1.0
	if doc.AOStrength != nil {
		s, err := sculptUnit("aoStrength", doc.AOStrength, 1)
		if err != nil {
			return nil, err
		}
		aoStrength = float64(s)
	}
	hasAOSettings := doc.AORadius != nil || doc.AOStrength != nil
	hasORMSettings := false
	for _, s := range surfaces {
		if s.aoDarken > 0 {
			hasAOSettings = true
		}
		if s.curvRough != 0 {
			hasORMSettings = true
		}
	}

	var docCB *float64
	if doc.ColorBlend != nil {
		if err := checkColorBlend("colorBlend", *doc.ColorBlend); err != nil {
			return nil, err
		}
		docCB = doc.ColorBlend
	}
	groups, groupByName, err := compileSculptGroups(doc, defaultK, docCB, frames, docMirror)
	if err != nil {
		return nil, err
	}
	// A primitive is written in its own frame, else in its group's.
	frameOf := func(i int, p *SculptPrimitive) (*repeatXform, error) {
		if strings.TrimSpace(p.Frame) != "" {
			return frames.xform(loaderr.Path("primitives", i, "frame"), p.Frame)
		}
		if g, ok := groupByName[strings.TrimSpace(p.Group)]; ok {
			return frames.xform(loaderr.Path("groups", g, "frame"), doc.Groups[g].Frame)
		}
		return nil, nil
	}
	names, err := sculptPrimitiveNames(doc)
	if err != nil {
		return nil, err
	}
	expanded, err := expandSculptPrimitives(doc, frameOf, frames.xform)
	if err != nil {
		return nil, err
	}

	prims := make([]compiledPrim, 0, len(expanded))
	paths := make([]string, 0, len(expanded))
	srcs := make([]int, 0, len(expanded))
	minB := [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}
	maxB := [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	maxK := defaultK
	tubeSegs := 0
	var snaps []SculptSnapUse

	expandBounds := func(lo, hi [3]float64) {
		for k := range 3 {
			if lo[k] < minB[k] {
				minB[k] = lo[k]
			}
			if hi[k] > maxB[k] {
				maxB[k] = hi[k]
			}
		}
	}

	for i := range expanded {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		e := &expanded[i]
		p := e.p
		xf := e.xf
		field := func(key string) string { return e.sub(key) }
		for _, fv := range []struct {
			key string
			vs  []float64
		}{
			{"pos", p.Pos[:]}, {"radius", []float64{p.Radius}}, {"radiusB", []float64{p.RadiusB}}, {"tubeRadius", []float64{p.TubeRadius}},
			{"radii", p.Radii[:]}, {"size", p.Size[:]}, {"round", []float64{p.Round}}, {"a", p.A[:]}, {"b", p.B[:]}, {"rot", p.Rot[:]},
		} {
			if err := checkFinite(field(fv.key), fv.vs...); err != nil {
				return nil, err
			}
		}
		sh := strings.ToLower(strings.TrimSpace(p.Shape))
		if sh != "tube" {
			switch {
			case p.sets("points", len(p.Points) > 0):
				return nil, sculptFieldErr(field("points"), "only a tube has points, not a %s", p.Shape)
			case p.sets("up", p.Up != nil):
				return nil, sculptFieldErr(field("up"), "only a tube has up, not a %s", p.Shape)
			case p.sets("closed", p.Closed):
				return nil, sculptFieldErr(field("closed"), "only a tube can be closed, not a %s", p.Shape)
			}
		}
		op := strings.ToLower(strings.TrimSpace(p.Op))
		if op == "" {
			op = "union"
		}
		if !slices.Contains(sculptPrimOps, op) {
			return nil, sculptFieldErr(field("op"), "unknown op %q (want union, subtract, intersect or paint)", p.Op)
		}
		if i == 0 && op != "union" {
			// The first primitive starts the solid, so a subtract, intersect or paint there has nothing to act on.
			return nil, sculptFieldErr(field("op"), "the first primitive must be a union (it starts the solid), got %q", op)
		}
		paint := op == "paint"
		if paint {
			// A paint primitive never enters the distance fold, so it has no blend radius and cannot join a group's fold, and it exists only to colour, so it must say with what.
			switch {
			case p.K != nil:
				return nil, sculptFieldErrFix(field("k"), "drop k: colorBlend sets how wide the paint's edge fades", "a paint primitive does not change the surface, so it has no k")
			case p.Sharp:
				return nil, sculptFieldErrFix(field("sharp"), "drop sharp", "sharp has no effect on a paint primitive, which never moves the surface")
			case len(p.SharpWith) > 0:
				return nil, sculptFieldErrFix(field("sharpWith"), "drop sharpWith", "a paint primitive never joins the surface, so it has no seam to sharpen")
			case len(p.Detail) > 0:
				return nil, sculptFieldErrFix(field("detail"), "drop detail, or put it on the primitives whose surface it should move", "a paint primitive does not change the surface, so it has no detail")
			case strings.TrimSpace(p.Group) != "":
				return nil, sculptFieldErrFix(field("group"), "drop group: a paint colours whatever surface its shape reaches, whichever primitives made it", "a paint primitive does not change the surface, so it cannot join a blend group's fold")
			case strings.TrimSpace(p.Color) == "" && strings.TrimSpace(p.Material) == "" && (xf == nil || xf.fade == nil):
				return nil, sculptFieldErrFix(field("op"), "set color or material on it", "a paint primitive only colours the surface, so it needs a color or a material to paint with")
			}
		}
		kVal := defaultK
		if p.K != nil {
			if err := checkFinite(field("k"), *p.K); err != nil {
				return nil, err
			}
			if *p.K < 0 {
				return nil, sculptFieldErr(field("k"), "must be non-negative, got %v", *p.K)
			}
			kVal = *p.K
		}
		if paint {
			kVal = 0
		}
		mAxis := docMirror
		if p.Mirror != nil && !*p.Mirror {
			mAxis = ""
		}

		// A paint's colour band defaults to the document's colorBlend, then 0, a hard edge where its shape crosses the surface; every other primitive's falls back to its k.
		cp := compiledPrim{shape: sh, op: op, k: kVal, cb: kVal, pos: p.Pos, mirrorAxis: mAxis, bone: -1, mirrorBone: -1, group: -1, sharp: p.Sharp || len(p.SharpWith) > 0, seamOnly: !p.Sharp && len(p.SharpWith) > 0}
		// groupOp is the op the primitive's surface reaches the sculpt with: its group's, or its own outside a group.
		groupOp := op
		if name := strings.TrimSpace(p.Group); name != "" {
			g, ok := groupByName[name]
			if !ok {
				return nil, sculptFieldErr(field("group"), "unknown group %q (declare it under groups)", p.Group)
			}
			cp.group = int32(g)
			grp := &groups[g]
			if len(grp.members) == 0 {
				if op != "union" {
					// The first member starts the group's solid, as the first primitive starts the sculpt's.
					return nil, sculptFieldErr(field("op"), "the first member of group %q must be a union (it starts the group's solid), got %q; the group's own op says how the group joins the sculpt", grp.name, op)
				}
				if i == 0 && grp.op != "union" {
					return nil, sculptFieldErr(loaderr.Path("groups", g, "op"), "group %q holds the first primitive, so it starts the solid and must be a union, got %q", grp.name, grp.op)
				}
			}
			if grp.perMember && op != "union" {
				return nil, sculptFieldErr(field("op"), "group %q makes a shell of each member (shells: member), so every member is a surface of its own and must be a union, got %q", grp.name, op)
			}
			grp.members = append(grp.members, int32(i))
			groupOp = grp.op
		}
		// sep is whether the primitive is part of a separate group's shells rather than the sculpt's main solid, whose padding and bounds it then leaves alone.
		sep := cp.group >= 0 && groups[cp.group].separate
		if !sep {
			maxK = math.Max(maxK, kVal)
			if cp.group >= 0 {
				// A smooth union inside the group swells the group's surface by up to its k/4, and the group's own blend adds up to k_g/4 on top.
				maxK = math.Max(maxK, kVal+groups[cp.group].k)
			}
		}
		switch {
		case p.ColorBlend != nil:
			if err := checkColorBlend(field("colorBlend"), *p.ColorBlend); err != nil {
				return nil, err
			}
			cp.cb = *p.ColorBlend
			cp.ownCB = true
		case docCB != nil:
			cp.cb = *docCB
		}
		for _, b := range []struct {
			key, name string
			dst       *int
		}{{"bone", p.Bone, &cp.bone}, {"mirrorBone", p.MirrorBone, &cp.mirrorBone}} {
			name := strings.TrimSpace(b.name)
			if name == "" {
				continue
			}
			if len(bones) == 0 {
				return nil, sculptFieldErr(field(b.key), "names bone %q, but the sculpt declares no bones", name)
			}
			idx, ok := boneByName[name]
			if !ok {
				return nil, sculptFieldErr(field(b.key), "unknown bone %q (declare it under bones)", name)
			}
			*b.dst = idx
		}
		if cp.mirrorBone >= 0 && mAxis == "" {
			return nil, sculptFieldErr(field("mirrorBone"), "the primitive is not mirrored, so it has no reflection to bind; set the document's mirror, or drop mirrorBone")
		}
		if name := strings.TrimSpace(p.Material); name != "" {
			idx, ok := matByName[name]
			if !ok {
				return nil, sculptFieldErr(field("material"), "unknown material %q (declare it under materials)", p.Material)
			}
			cp.mat = idx
		}
		cp.color = surfaces[cp.mat].mat.BaseColor
		if strings.TrimSpace(p.Color) != "" {
			if cp.color, err = parseSculptColor(field("color"), p.Color); err != nil {
				return nil, err
			}
		}
		fades := xf != nil && xf.fade != nil
		if fades {
			cp.color = xf.color(cp.color)
		}
		// Inside a subtract or intersect group even a union member is part of a cut, so like a cut it paints and weighs only when it sets them; a repeat's colour fade sets a colour.
		union := op == "union" && groupOp == "union"
		cp.paints = union || strings.TrimSpace(p.Material) != "" || strings.TrimSpace(p.Color) != "" || fades
		cp.weighs = union || cp.bone >= 0 || cp.mirrorBone >= 0
		if cp.group >= 0 {
			grp := &groups[cp.group]
			grp.paints = grp.paints || cp.paints
			grp.weighs = grp.weighs || cp.weighs
		}
		// Surface snapping (sculpt_snap.go) reads the solid the primitives before this one built, so it runs here in file order, after rot has turned the shape and before its bounds are taken.
		var primSnap *resolvedSnap
		if p.Snap != nil {
			if p.Snap.Off {
				return nil, sculptFieldErrFix(field("snap"), "drop snap from the primitive, or write it on the point you mean", "snap: false keeps a tube point where it is written when its tube snaps; on a primitive it means nothing")
			}
			if primSnap, err = compileSnap(field("snap"), p.Snap, groupByName); err != nil {
				return nil, err
			}
			e.frameDir(primSnap)
		}
		pointSnaps := make([]*resolvedSnap, len(p.Points))
		anyPointSnap := false
		for j := range p.Points {
			if ps := p.Points[j].Snap; ps != nil && sh == "tube" {
				if pointSnaps[j], err = compileSnap(e.sub("points", j, "snap"), ps, groupByName); err != nil {
					return nil, err
				}
				e.frameDir(pointSnaps[j])
				anyPointSnap = anyPointSnap || !ps.Off
			}
		}
		snapper := &snapContext{prims: prims, groups: groups, i: i, path: e.path, uses: &snaps}
		switch sh {
		case "sphere":
			if p.Radius <= 0 {
				return nil, sculptFieldErr(field("radius"), "sphere radius must be positive")
			}
			cp.r1 = p.Radius
		case "ellipsoid":
			if p.Radii[0] <= 0 || p.Radii[1] <= 0 || p.Radii[2] <= 0 {
				return nil, sculptFieldErr(field("radii"), "ellipsoid radii must be positive")
			}
			cp.radii = p.Radii
		case "capsule":
			if p.Radius <= 0 {
				return nil, sculptFieldErr(field("radius"), "capsule radius must be positive")
			}
			r2 := p.RadiusB
			if r2 <= 0 {
				r2 = p.Radius
			}
			cp.a, cp.b, cp.r1, cp.r2 = p.A, p.B, p.Radius, r2
			if p.Rot != [3]float64{} {
				// A capsule turns about the midpoint of its segment: rotating its ends there rotates the whole shape, so evalPrim needs no frame for it.
				rot := sculptRotation(p.Rot)
				var mid [3]float64
				for c := range 3 {
					mid[c] = (p.A[c] + p.B[c]) * 0.5
				}
				cp.a, cp.b = rotateAbout(rot, mid, p.A), rotateAbout(rot, mid, p.B)
			}
		case "box":
			if p.Size[0] <= 0 || p.Size[1] <= 0 || p.Size[2] <= 0 {
				return nil, sculptFieldErr(field("size"), "box size must be positive")
			}
			cp.halfSize = [3]float64{p.Size[0] * 0.5, p.Size[1] * 0.5, p.Size[2] * 0.5}
			cp.round = math.Max(0, p.Round)
		case "torus":
			if p.Radius <= 0 || p.TubeRadius <= 0 {
				return nil, sculptFieldErr(field("radius"), "torus radius and tubeRadius must be positive")
			}
			cp.r1, cp.r2 = p.Radius, p.TubeRadius
		case "tube":
			var snapPts func([][3]float64) error
			if primSnap != nil || anyPointSnap {
				snapPts = func(pts [][3]float64) error {
					for j := range pts {
						rs := primSnap
						if ps := pointSnaps[j]; ps != nil {
							rs = ps
						}
						if rs == nil || rs.off {
							continue
						}
						var err error
						if pts[j], err = snapper.apply(rs, e.sub("points", j, "pos"), fmt.Sprintf("points[%d]", j), pts[j]); err != nil {
							return err
						}
					}
					return nil
				}
			}
			if cp.tube, err = compileTube(e.path, &p, tubeSegs, xf, snapPts, draft); err != nil {
				return nil, err
			}
			if err := compileTubeRamps(e.sub, &p, cp.tube, cp.tube.pointT, boneByName, mAxis != ""); err != nil {
				return nil, err
			}
			if cp.tube.chain != nil {
				cp.weighs = true
				if cp.group >= 0 {
					groups[cp.group].weighs = true
				}
			}
			tubeSegs += len(cp.tube.segs)
		case "panel":
			for _, fv := range []struct {
				key string
				set bool
			}{{"radius", p.Radius != 0}, {"radii", p.Radii != [3]float64{}}, {"size", p.Size != [3]float64{}}, {"a", p.A != [3]float64{}}, {"b", p.B != [3]float64{}}, {"tubeRadius", p.TubeRadius != 0}} {
				if p.sets(fv.key, fv.set) {
					return nil, sculptFieldErrFix(field(fv.key), "drop "+fv.key+": a panel's outline and thickness give its shape", "a panel takes no %s", fv.key)
				}
			}
			if cp.panel, err = compilePanel(e.sub, &p); err != nil {
				return nil, err
			}
		default:
			return nil, sculptFieldErr(field("shape"), "unknown shape %q (want sphere, ellipsoid, capsule, box, torus, tube or panel)", p.Shape)
		}
		if sh != "panel" {
			for _, fv := range []struct {
				key string
				set bool
			}{{"outline", len(p.Outline) > 0}, {"thickness", p.Thickness != 0}, {"wrap", len(p.Wrap) > 0}, {"aspect", p.Aspect != nil}, {"conform", p.Conform != nil}, {"roll", p.Roll != 0}} {
				if p.sets(fv.key, fv.set) {
					return nil, sculptFieldErr(field(fv.key), "only a panel has %s, not a %s", fv.key, p.Shape)
				}
			}
		}
		if sh != "tube" {
			if p.Gather != nil {
				return nil, sculptFieldErr(field("gather"), "only a tube's ribbon gathers, not a %s", p.Shape)
			}
			if err := compileTubeRamps(e.sub, &p, nil, nil, boneByName, false); err != nil {
				return nil, err
			}
		}
		// A sphere is the same shape whatever its rotation, and a capsule's is already in a and b, so only an ellipsoid, box or torus evaluates in a rotated frame.
		if p.Rot != [3]float64{} && (sh == "ellipsoid" || sh == "box" || sh == "torus" || sh == "panel") {
			cp.rotated, cp.rot = true, sculptRotation(p.Rot)
		}
		if xf != nil && sh != "tube" {
			// A repeated copy is the primitive, turned by its own rot, then scaled, turned and moved by the repeat; its snap then moves the copy.
			xf.apply(&cp)
		}
		if primSnap != nil && sh != "tube" {
			// The anchor is pos, or a capsule's a with b following by the same offset so the capsule keeps its length and direction.
			anchor, key := &cp.pos, "pos"
			if sh == "capsule" {
				anchor, key = &cp.a, "a"
			}
			q, err := snapper.apply(primSnap, field(key), key, *anchor)
			if err != nil {
				return nil, err
			}
			if sh == "capsule" {
				cp.b = [3]float64{cp.b[0] + q[0] - cp.a[0], cp.b[1] + q[1] - cp.a[1], cp.b[2] + q[2] - cp.a[2]}
			}
			*anchor = q
		}
		if cp.trim, err = compileTrim(e.sub, p.Trim, sh); err != nil {
			return nil, err
		}
		if cp.trim != nil && cp.op == "paint" {
			return nil, sculptFieldErr(field("trim"), "a paint has no edge of its own to trim; trim the cloth it colours")
		}
		if sh == "panel" && p.Conform != nil {
			if err := conformPanel(&cp, snapper, field("conform"), *p.Conform); err != nil {
				return nil, err
			}
		}
		if cp.detail, err = compileDetail(e.path, p.Detail, primDetailFrame(&p, &cp, xf), int64(e.j), cp.tube); err != nil {
			return nil, err
		}
		lo, hi := primBounds(&cp)
		if cp.group >= 0 {
			if gdet := groups[cp.group].detail; gdet != nil {
				// The group's detail moves every member's surface by up to its amplitude.
				for c := range 3 {
					lo[c] -= gdet.amp
					hi[c] += gdet.amp
				}
			}
		}

		if op == "union" && groupOp == "union" && !sep {
			expandBounds(lo, hi)
			if mAxis != "" {
				mlo, mhi := lo, hi
				ax := axisIdx(mAxis)
				mlo[ax], mhi[ax] = -hi[ax], -lo[ax]
				expandBounds(mlo, mhi)
			}
		}
		if cp.pairs, err = sharpPairs(doc, prims, srcs, e.src, cp.group); err != nil {
			return nil, err
		}
		prims = append(prims, cp)
		paths = append(paths, e.path)
		srcs = append(srcs, e.src)
	}
	order := make([]int32, 0, len(prims))
	placed := make([]bool, len(groups))
	for i := range prims {
		g := prims[i].group
		switch {
		case g < 0:
			order = append(order, int32(i))
		case groups[g].separate:
			// A separate group's members make shells of their own (sculpt_shell.go) and stay out of the main solid's fold.
		case !placed[g]:
			placed[g] = true
			order = append(order, groups[g].members...)
		}
	}
	noMain, err := checkMainStart(prims, groups, order, paths)
	if err != nil {
		return nil, err
	}
	mirAx := -1
	if docMirror != "" {
		mirAx = axisIdx(docMirror)
	}
	docDetail, err := compileDetail("", doc.Detail, detailFrame{s: 1, fold: mirAx}, 0, nil)
	if err != nil {
		return nil, err
	}
	if noMain {
		// Every solid primitive is in a separate group: the main grid, which then samples nothing, spans them all so the reported resolution and voxel stay meaningful.
		minB, maxB = shellBounds(prims, groups, docDetail, func(int32) bool { return true }, true)
	} else if docDetail != nil && docDetail.amp > 0 {
		for c := range 3 {
			minB[c] -= docDetail.amp
			maxB[c] += docDetail.amp
		}
	}
	dims := sizeSculptGrid(minB, maxB, maxK, res, mirAx)
	skinBlend := math.Max(defaultK, 2*dims.voxel)
	if doc.SkinBlend != nil {
		skinBlend = *doc.SkinBlend
	}
	f := &SculptField{prims: prims, groups: groups, order: order, materials: surfaces, mirAx: mirAx, res: res, bones: bones, skinBlend: skinBlend, snaps: snaps, frames: frames.list, paths: paths, srcs: srcs, names: names, tags: sculptPrimitiveTags(doc, names), noMain: noMain, detail: docDetail, aoRadius: aoRadius, aoStrength: aoStrength, hasAOSettings: hasAOSettings, hasORMSettings: hasORMSettings}
	for k := range f.snaps {
		f.snaps[k].Field = labelSculptPath(f.snaps[k].Field, names)
	}
	f.setGrid(dims)
	f.compileShells(res, docMirror)
	if draft {
		f.prepareDraft(docMirror, minB, maxB, maxK)
	}
	return f, nil
}

// sculptGridDims is a sampling grid sized for one surface: the padded box's lower corner, the voxel, the grid's node counts, the node index of the mirror plane (0 without one), and the unpadded longest side and inflation sculptPadVoxel sized it from.
type sculptGridDims struct {
	minB             [3]float64
	voxel            float64
	nx, ny, nz, half int
	span, inflation  float64
}

// sizeSculptGrid sizes the grid of resolution res for a surface within [minB, maxB] that smooth unions of radius up to maxK can swell, symmetric about the plane normal to axis mirAx (-1 for none).
func sizeSculptGrid(minB, maxB [3]float64, maxK float64, res, mirAx int) sculptGridDims {
	// A mirrored sculpt is symmetric about its plane, so the grid must be too: extend the bounds to mirror each other on that axis.
	if mirAx >= 0 {
		h := math.Max(math.Abs(minB[mirAx]), math.Abs(maxB[mirAx]))
		minB[mirAx], maxB[mirAx] = -h, h
	}

	span := [3]float64{maxB[0] - minB[0], maxB[1] - minB[1], maxB[2] - minB[2]}
	rawSpan := math.Max(span[0], math.Max(span[1], span[2]))
	inflation := math.Max(maxK, rawSpan*0.08)
	pad, _ := sculptPadVoxel(rawSpan, inflation, res)
	for c := range 3 {
		minB[c] -= pad
		maxB[c] += pad
		span[c] = maxB[c] - minB[c]
	}
	voxel := math.Max(span[0], math.Max(span[1], span[2])) / float64(res)

	nx := max(4, int(math.Ceil(span[0]/voxel)))
	ny := max(4, int(math.Ceil(span[1]/voxel)))
	nz := max(4, int(math.Ceil(span[2]/voxel)))
	// Put a grid node exactly on the mirror plane: an even voxel count centred on 0 along the mirror axis, so node i and node n-i mirror each other.
	half := 0
	if mirAx >= 0 {
		n := []*int{&nx, &ny, &nz}[mirAx]
		*n += *n % 2
		half = *n / 2
		minB[mirAx] = -float64(half) * voxel
	}
	return sculptGridDims{minB: minB, voxel: voxel, nx: nx, ny: ny, nz: nz, half: half, span: rawSpan, inflation: inflation}
}

// setGrid makes d the field's sampling grid, and sizes the sharp primitives' gates for its voxel: a shell's grid has its own.
func (f *SculptField) setGrid(d sculptGridDims) {
	f.minB, f.voxel, f.nx, f.ny, f.nz, f.half, f.span, f.inflation = d.minB, d.voxel, d.nx, d.ny, d.nz, d.half, d.span, d.inflation
	if f.draft {
		f.sharp = nil
		return
	}
	f.sharp = compileSharpGates(f.prims, f.order, d.voxel)
}

// compileSculptGroups validates doc.Groups, each frame among frames, and returns them compiled, without members yet, with a name-to-index map. A group's k defaults to defaultK and its colour band to docCB, then its k, as a primitive's do.
func compileSculptGroups(doc *SculptDoc, defaultK float64, docCB *float64, frames *sculptFrames, docMirror string) ([]compiledGroup, map[string]int, error) {
	if len(doc.Groups) > SculptMaxGroups {
		return nil, nil, sculptFieldErr("groups", "declares %d groups, more than the %d a sculpt may have", len(doc.Groups), SculptMaxGroups)
	}
	groups := make([]compiledGroup, 0, len(doc.Groups))
	byName := make(map[string]int, len(doc.Groups))
	for i, g := range doc.Groups {
		field := func(key string) string { return loaderr.Path("groups", i, key) }
		name := strings.TrimSpace(g.Name)
		if name == "" {
			return nil, nil, sculptFieldErr(field("name"), "every group needs a name")
		}
		if _, dup := byName[name]; dup {
			return nil, nil, sculptFieldErr(field("name"), "group %q is declared twice", name)
		}
		op := strings.ToLower(strings.TrimSpace(g.Op))
		if op == "" {
			op = "union"
		}
		if !slices.Contains(sculptGroupOps, op) {
			return nil, nil, sculptFieldErr(field("op"), "unknown op %q (want union, subtract or intersect)", g.Op)
		}
		gx, err := frames.xform(field("frame"), g.Frame)
		if err != nil {
			return nil, nil, err
		}
		cg := compiledGroup{name: name, op: op, k: defaultK}
		// A group's detail is evaluated in sculpt space, or in the group's frame when it sets one, so a pose that moves the members carries the pattern with them; the point is folded first onto the frame's side of the document's mirror plane, so a mirrored sculpt stays symmetric.
		fr := detailFrame{s: 1, fold: -1}
		if gx != nil {
			fr.origin, fr.rotated, fr.rot, fr.s = gx.point([3]float64{}), gx.rotated, gx.r, gx.s
		}
		if docMirror != "" {
			fr.fold = axisIdx(docMirror)
		}
		if cg.detail, err = compileDetail(loaderr.Path("groups", i), g.Detail, fr, 0, nil); err != nil {
			return nil, nil, err
		}
		if g.K != nil {
			if err := checkFinite(field("k"), *g.K); err != nil {
				return nil, nil, err
			}
			if *g.K < 0 {
				return nil, nil, sculptFieldErr(field("k"), "must be non-negative, got %v", *g.K)
			}
			cg.k = *g.K
		}
		cg.cb = cg.k
		switch {
		case g.ColorBlend != nil:
			if err := checkColorBlend(field("colorBlend"), *g.ColorBlend); err != nil {
				return nil, nil, err
			}
			cg.cb, cg.ownCB = *g.ColorBlend, true
		case docCB != nil:
			cg.cb = *docCB
		}
		if err := compileGroupSurface(&cg, &g, field); err != nil {
			return nil, nil, err
		}
		byName[name] = len(groups)
		groups = append(groups, cg)
	}
	return groups, byName, nil
}

// checkColorBlend refuses a colorBlend at field that is not finite or is negative.
func checkColorBlend(field string, v float64) error {
	if err := checkFinite(field, v); err != nil {
		return err
	}
	if v < 0 {
		return sculptFieldErr(field, "must be non-negative, got %v", v)
	}
	return nil
}

// sculptPadVoxel is the padding around a sampled box whose longest side is span and the voxel size at resolution res (up to rounding, which CompileSculpt takes from the padded box itself). The bounds are padded by the most a chain of smooth unions can grow the surface (inflation: each polynomial smin adds at most k/4, and a chain of them stays below the largest k), plus 2.5 exterior voxels so the outer grid layer is always outside and the mesh is closed. The voxel size depends on the padded span, so pad >= inflation + 2.5 * (span + 2*pad) / res is solved for pad.
func sculptPadVoxel(span, inflation float64, res int) (pad, voxel float64) {
	pad = (inflation + 2.5*span/float64(res)) / (1 - 5/float64(res))
	return pad, (span + 2*pad) / float64(res)
}

// Resolution is the resolution the field's grid was sized for, and Voxel the edge of one voxel in metres.
func (f *SculptField) Resolution() int { return f.res }

// Voxel is the edge of one of the field's voxels in metres.
func (f *SculptField) Voxel() float64 { return f.voxel }

// sculptThinVoxels is how many voxels across a primitive must be for the grid to keep its shape: Surface Nets places one vertex per voxel, so a thinner primitive comes out thinner than authored, in pieces or not at all.
const sculptThinVoxels = 2

// primThickness is the smallest width of a primitive's solid: its smallest diameter, a box's smallest side with its bevel, or a torus's tube. A capsule is measured at its thicker end, so a tapered one, such as a horn or a claw narrowing to a point on purpose, is thin only when its thick end is, and a tube at its thickest point, twice its largest radius: a flat ribbon is as thin as its radius makes it, whatever its width.
func primThickness(cp *compiledPrim) float64 {
	switch cp.shape {
	case "sphere":
		return 2 * cp.r1
	case "ellipsoid":
		return 2 * math.Min(cp.radii[0], math.Min(cp.radii[1], cp.radii[2]))
	case "capsule":
		return 2 * math.Max(cp.r1, cp.r2)
	case "box":
		return 2*math.Min(cp.halfSize[0], math.Min(cp.halfSize[1], cp.halfSize[2])) + 2*cp.round
	case "torus":
		return 2 * cp.r2
	case "tube":
		return 2 * cp.tube.rmax
	case "panel":
		return 2 * cp.panel.half * cp.panel.scale
	}
	return math.Inf(1)
}

// SculptThinDiagnostics warns, with sculpt-thin-feature on the primitive's line, about every primitive thinner than two of the field's voxels, which the grid cannot keep: Polygonize still gives a closed surface, but the primitive comes out thinner, broken into pieces or missing, and a cut that thin may not cut at all. The fix names the resolution that samples it, or how thick it must be at SculptMaxResolution.
func SculptThinDiagnostics(file string, data []byte, f *SculptField) []diag.Diagnostic {
	out, _ := SculptThinDiagnosticsCtx(context.Background(), file, data, f)
	return out
}

// SculptThinDiagnosticsCtx is SculptThinDiagnostics stopping with ctx's error between primitives, since measuring a large sculpt's tube tips takes a while.
func SculptThinDiagnosticsCtx(ctx context.Context, file string, data []byte, f *SculptField) ([]diag.Diagnostic, error) {
	var out []diag.Diagnostic
	// tipped marks the authored primitives whose tube tip is reported already, so the copies of a repeated tube report their rounded tips once.
	tipped := map[int]bool{}
	for i := range f.prims {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		cp := &f.prims[i]
		if cp.op == "paint" {
			// A paint adds no geometry, so the grid has nothing of it to keep.
			continue
		}
		t := primThickness(cp)
		field := f.paths[i]
		line, col := sculptFindField(data, field)
		sf, setRes := f.gridOf(i)
		if t >= sculptThinVoxels*sf.voxel {
			if tipped[f.srcs[i]] {
				continue
			}
			if d, ok := sf.tubeTipDiagnostic(file, field, f.tag(field), line, col, cp); ok {
				tipped[f.srcs[i]] = true
				out = append(out, d)
			}
			continue
		}
		out = append(out, diag.Diagnostic{
			Severity: diag.Warning,
			Code:     diag.CodeSculptThinFeature,
			Stage:    diag.StageBuild,
			File:     file,
			Line:     line,
			Column:   col,
			Field:    field,
			Message:  fmt.Sprintf("%s (%s %s) is %.3g m thick, less than two voxels of %.3g m at resolution %d, so it may come out thinner, in pieces or not at all", f.tag(field), cp.op, cp.shape, t, sf.voxel, sf.res),
			Fix:      sf.thinFix(setRes, cp, t),
		})
	}
	return out, nil
}

// gridOf is the field whose grid samples primitive i, the main solid's or, for a member of a separate group, its shell's, with the key that sets that grid's resolution.
func (f *SculptField) gridOf(i int) (sf *SculptField, setRes string) {
	if f.primShell != nil && f.primShell[i] > 0 {
		sh := &f.shells[f.primShell[i]-1]
		return sh.field, fmt.Sprintf("group %q's resolution", f.groups[sh.group].name)
	}
	return f, "resolution"
}

// resolutionFor is the lowest resolution above the grid's whose voxel is at most voxel, or 0 when even SculptMaxResolution's is larger.
func (f *SculptField) resolutionFor(voxel float64) int {
	for res := f.res + 1; res <= SculptMaxResolution; res++ {
		if _, v := sculptPadVoxel(f.span, f.inflation, res); v <= voxel {
			return res
		}
	}
	return 0
}

// thinFix is the fix for primitive cp, t thick, that the grid samples too coarsely: the resolution (set by setRes) that samples it in two voxels, or how thick it must be at SculptMaxResolution.
func (f *SculptField) thinFix(setRes string, cp *compiledPrim, t float64) string {
	if res := f.resolutionFor(t / sculptThinVoxels); res > 0 {
		return fmt.Sprintf("set %s to %d or more, or make the %s at least %.3g m thick", setRes, res, cp.shape, sculptThinVoxels*f.voxel) + f.separateHint(cp, t)
	}
	_, v := sculptPadVoxel(f.span, f.inflation, SculptMaxResolution)
	return fmt.Sprintf("make the %s at least %.3g m thick: even resolution %d samples voxels of %.3g m", cp.shape, sculptThinVoxels*v, SculptMaxResolution, v) + f.separateHint(cp, t)
}

// separateHint is the fix, appended to another, of a part t thick that a fused union blend group holds: the group made a separate surface at the resolution whose voxels its own bounds give sample t in two, so the part gets a fine grid of its own instead of the whole sculpt being sampled finer. It is "" outside such a group, or when no resolution samples it.
func (f *SculptField) separateHint(cp *compiledPrim, t float64) string {
	if cp.group < 0 || int(cp.group) >= len(f.groups) {
		return ""
	}
	g := &f.groups[cp.group]
	if g.separate || g.op != "union" || len(g.members) == 0 {
		return ""
	}
	maxK := 0.0
	for _, m := range g.members {
		maxK = math.Max(maxK, f.prims[m].k)
	}
	lo, hi := shellBounds(f.prims, f.groups, f.detail, func(i int32) bool { return slices.Contains(g.members, i) }, false)
	if lo[0] > hi[0] {
		return ""
	}
	for res := SculptMinResolution; res <= SculptMaxResolution; res++ {
		if sizeSculptGrid(lo, hi, maxK, res, -1).voxel <= t/sculptThinVoxels {
			return fmt.Sprintf("; or, if group %q need not blend into the rest of the sculpt, give it surface: separate and resolution: %d, so it is a surface of its own sampled on a grid of its own", g.name, res)
		}
	}
	return ""
}

// SculptColorBlendDiagnostics warns, with sculpt-color-blend-ignored on the key's line, about every primitive whose own colorBlend changes nothing: a primitive's colorBlend is the band of its colour edge against the solid the primitives before it built, the way k is for its shape, so the first primitive's has no edge to blend, and a subtract or intersect that sets neither color nor material does not paint, keeping the colour of what it cuts, as does a member of a subtract or intersect group none of whose members paints. The edge between a primitive and a later one that touches it follows the later one's colorBlend.
func SculptColorBlendDiagnostics(file string, data []byte, f *SculptField) []diag.Diagnostic {
	var out []diag.Diagnostic
	// reason says why primitive i's own colorBlend changes nothing, if it does not; positional marks the reasons that hold for one copy of a repeated primitive only, because it starts the solid or its group.
	reason := func(i int) (why, fix string, positional, ignored bool) {
		cp := &f.prims[i]
		switch {
		case i == 0:
			return "the first primitive starts the solid, so it has no colour edge of its own: each edge blends over the colorBlend of the later primitive that meets it",
				"set colorBlend on the primitives that meet it, or the document's colorBlend for every edge; or drop this one", true, true
		case cp.group >= 0 && f.groups[cp.group].members[0] == int32(i):
			return fmt.Sprintf("the first member of group %q starts the group's solid, so it has no colour edge of its own: an edge inside the group blends over the colorBlend of the later member that meets it, and the group's edge against the rest of the sculpt over the group's colorBlend", f.groups[cp.group].name),
				"set colorBlend on the members that meet it, or on the group; or drop this one", true, true
		case !cp.paints && cp.op == "union" && cp.group >= 0:
			// A union member of a subtract or intersect group that does not paint still bounds, over its colorBlend, the colour of the members that do, so its colorBlend has no effect only when none of them paints.
			g := &f.groups[cp.group]
			if g.paints {
				return "", "", false, false
			}
			return fmt.Sprintf("no member of the %s group %q sets color or material, so the group does not paint and the surface it cuts keeps the colour of what it cuts", g.op, g.name),
				"set color or material on a member to paint the cut, or drop colorBlend", false, true
		case !cp.paints:
			return fmt.Sprintf("a %s that sets neither color nor material does not paint, so the surface it cuts keeps the colour of what it cuts", cp.op),
				"set color or material on it to paint the cut, or drop colorBlend", false, true
		}
		return "", "", false, false
	}
	// The copies of a repeated primitive share the authored colorBlend key and lie next to each other in f.prims, so each run of one authored primitive gets at most one warning, and only when no copy's colour edge follows the key: copy #0 may start the solid or its group while the later copies still blend over it.
	for i := 0; i < len(f.prims); {
		end := i + 1
		for end < len(f.prims) && f.srcs[end] == f.srcs[i] {
			end++
		}
		if !f.prims[i].ownCB {
			i = end
			continue
		}
		at, why, fix, atPositional, all := -1, "", "", false, true
		for j := i; j < end; j++ {
			w, fx, positional, ignored := reason(j)
			if !ignored {
				all = false
				break
			}
			// Name the first copy whose reason holds for every copy: a positional reason holds for one copy only, so with two or more copies all ignored another copy gives the reason that covers them all.
			if at < 0 || (atPositional && !positional) {
				at, why, fix, atPositional = j, w, fx, positional
			}
		}
		if all {
			out = append(out, colorBlendIgnored(file, data, f.paths[at]+".colorBlend", f.tag(f.paths[at]+".colorBlend"), why, fix))
		}
		i = end
	}
	for gi := range f.groups {
		g := &f.groups[gi]
		if !g.ownCB || len(g.members) == 0 {
			continue
		}
		var why, fix string
		switch {
		case g.members[0] == 0:
			why = fmt.Sprintf("group %q holds the first primitive, so it starts the solid and has no colour edge of its own against the rest of the sculpt", g.name)
			fix = "set colorBlend on the primitives or groups that meet it, or the document's colorBlend; or drop this one"
		case !g.paints:
			why = fmt.Sprintf("no member of the %s group %q sets color or material, so the group does not paint and the surface it cuts keeps the colour of what it cuts", g.op, g.name)
			fix = "set color or material on a member to paint the cut, or drop colorBlend"
		default:
			continue
		}
		out = append(out, colorBlendIgnored(file, data, loaderr.Path("groups", gi, "colorBlend"), loaderr.Path("groups", gi, "colorBlend"), why, fix))
	}
	return out
}

// colorBlendIgnored is the sculpt-color-blend-ignored warning on the colorBlend at field.
func colorBlendIgnored(file string, data []byte, field, label, why, fix string) diag.Diagnostic {
	line, col := sculptFindField(data, field)
	return diag.Diagnostic{
		Severity: diag.Warning,
		Code:     diag.CodeSculptColorBlendIgnored,
		Stage:    diag.StageBuild,
		File:     file,
		Line:     line,
		Column:   col,
		Field:    field,
		Message:  fmt.Sprintf("%s has no effect: %s", label, why),
		Fix:      fix,
	}
}

// SculptGroupDiagnostics warns, with sculpt-empty-group on the group's line, about every declared blend group no primitive joins, which changes nothing.
func SculptGroupDiagnostics(file string, data []byte, f *SculptField) []diag.Diagnostic {
	var out []diag.Diagnostic
	for gi := range f.groups {
		g := &f.groups[gi]
		if len(g.members) > 0 {
			continue
		}
		field := loaderr.Path("groups", gi)
		line, col := loaderr.FindField(data, field)
		out = append(out, diag.Diagnostic{
			Severity: diag.Warning,
			Code:     diag.CodeSculptEmptyGroup,
			Stage:    diag.StageBuild,
			File:     file,
			Line:     line,
			Column:   col,
			Field:    field,
			Message:  fmt.Sprintf("group %q has no members, so it changes nothing", g.name),
			Fix:      fmt.Sprintf("set group: %s on the primitives that belong to it, or drop the group", g.name),
		})
	}
	return out
}

// tubeTipDiagnostic is the sculpt-thin-feature info about a tube that is thick enough but tapers to an open end thinner than two voxels, or whose lens section thins to a rim that fine: a tip or a rim is meant to be thin, so it is not a warning, but the grid rounds it off shorter or blunter than written.
func (f *SculptField) tubeTipDiagnostic(file, field, label string, line, col int, cp *compiledPrim) (diag.Diagnostic, bool) {
	if cp.tube == nil {
		return diag.Diagnostic{}, false
	}
	var ends []string
	if !cp.tube.closed {
		for k, r := range cp.tube.tips {
			if 2*r < sculptThinVoxels*f.voxel {
				ends = append(ends, [2]string{"first", "last"}[k])
			}
		}
	}
	rim := 2 * cp.tube.edge * cp.tube.rmax
	thinRim := cp.tube.section == tubeLens && rim < sculptThinVoxels*f.voxel
	if len(ends) == 0 && !thinRim {
		return diag.Diagnostic{}, false
	}
	var msg, fix string
	switch {
	case len(ends) > 0:
		msg = fmt.Sprintf("%s (%s tube) tapers at its %s point to less than two voxels of %.3g m at resolution %d, so the tip comes out rounded off and a little shorter than written", label, cp.op, strings.Join(ends, " and "), f.voxel, f.res)
		if thinRim {
			msg += fmt.Sprintf(", and its lens rim, at most %.3g m thick, comes out blunter", rim)
		}
		fix = "nothing, if the tip is meant to be fine; raise resolution for a sharper one"
	default:
		msg = fmt.Sprintf("%s (%s tube) has a lens rim at most %.3g m thick, less than two voxels of %.3g m at resolution %d, so the rim comes out blunter and a little narrower than written", label, cp.op, rim, f.voxel, f.res)
		fix = "nothing, if the rim is meant to be fine; raise resolution to keep it, or edge to thicken it"
	}
	return diag.Diagnostic{
		Severity: diag.Info,
		Code:     diag.CodeSculptThinFeature,
		Stage:    diag.StageBuild,
		File:     file,
		Line:     line,
		Column:   col,
		Field:    field,
		Message:  msg,
		Fix:      fix,
	}, true
}

// gridCoord is the world coordinate of grid node i on axis c; on the mirror axis it is an exact integer multiple of the voxel, so mirrored nodes sample exactly mirrored points.
func (f *SculptField) gridCoord(c, i int) float64 {
	if c == f.mirAx {
		return float64(i-f.half) * f.voxel
	}
	return f.minB[c] + float64(i)*f.voxel
}

// primDistance is primitive i's signed distance at (x, y, z), joined with its reflection by a hard union when it mirrors, and whether the reflection was the nearer of the two.
func (f *SculptField) primDistance(i int, x, y, z float64) (float64, bool) {
	return f.primDistanceSegs(i, nil, x, y, z)
}

// primDistanceOf is primDistance's distance evaluating a tube over only the sub-segments segs lists (all of them when nil), as a region's sculptKeep gives them.
func (f *SculptField) primDistanceOf(i int, segs []int32, x, y, z float64) float64 {
	d, _ := f.primDistanceSegs(i, segs, x, y, z)
	return d
}

// evalPrimSegs is evalPrim with a tube evaluated over only the sub-segments segs lists, all of them when nil.
func evalPrimSegs(p *compiledPrim, segs []int32, x, y, z float64) float64 {
	if p.tube != nil {
		return p.tube.eval(segs, x, y, z)
	}
	return evalPrim(p, x, y, z)
}

// primDistanceSegs is primDistance with a tube evaluated over only the sub-segments segs lists, all of them when nil.
func (f *SculptField) primDistanceSegs(i int, segs []int32, x, y, z float64) (float64, bool) {
	cp := &f.prims[i]
	dp := evalPrimSegs(cp, segs, x, y, z)
	if cp.mirrorAxis == "" {
		return f.primDetail(cp, dp, x, y, z), false
	}
	ax := axisIdx(cp.mirrorAxis)
	m := [3]float64{x, y, z}
	m[ax] = -m[ax]
	// Join a primitive and its reflection with a hard union: a smooth one would inflate every primitive near the plane by up to k/4 and bridge it to its own reflection. The primitive's op blends the pair into the rest of the field.
	dm := evalPrimSegs(cp, segs, m[0], m[1], m[2])
	d := math.Min(dp, dm)
	// The detail displaces the joined pair once, at the point folded onto the primitive's own side of the plane, so the reflection carries the reflected pattern and a primitive centred on the plane one continuous symmetric pattern; displacing each half before the union would keep only the higher of two patterns there, a surface that only rises.
	if cp.detail != nil && !f.noDetail {
		q := [3]float64{x, y, z}
		if (cp.detail.origin[ax] >= 0) != (q[ax] >= 0) {
			q = m
		}
		d = f.primDetail(cp, d, q[0], q[1], q[2])
	}
	return d, dm < dp
}

// SDF is the sculpt's signed distance at (x, y, z) in sculpt space: the primitives other than paints folded in file order, the first starting the solid, a union as a smooth minimum, a subtract as smax(d, -dp) and an intersect as smax(d, dp). A blend group's members fold the same way into the group's own field, the first starting it, and the group's field enters the sculpt's fold once, at its first member's position, by the group's op over its k.
func (f *SculptField) SDF(x, y, z float64) float64 {
	return f.sdfOf(nil, x, y, z)
}

// sculptCombine folds the operand dp into the solid d by op over the blend radius k.
func sculptCombine(d, dp float64, op string, k float64) float64 {
	switch op {
	case "subtract":
		return smax(d, -dp, k)
	case "intersect":
		return smax(d, dp, k)
	}
	return smin(d, dp, k)
}

// foldItem is the n-th primitive the fold visits and the tube sub-segments to evaluate it over: of keep when not nil, else of the whole field.
func (f *SculptField) foldItem(keep *sculptKeep, n int) (int, []int32) {
	if keep == nil {
		return int(f.order[n]), nil
	}
	return int(keep.prims[n]), keep.tubeSegs(n)
}

// foldLen is how many primitives the fold visits: those keep lists, or all of them when nil.
func (f *SculptField) foldLen(keep *sculptKeep) int {
	if keep == nil {
		return len(f.order)
	}
	return len(keep.prims)
}

// groupEnds reports whether the n-th visited primitive, a member of a group, is the last of its group the fold visits, so the group's field joins the sculpt after it.
func (f *SculptField) groupEnds(keep *sculptKeep, n int) bool {
	if n+1 >= f.foldLen(keep) {
		return true
	}
	i, _ := f.foldItem(keep, n)
	j, _ := f.foldItem(keep, n+1)
	return f.prims[j].group != f.prims[i].group
}

// Primitives is the number of primitives, the length Blend's weight vector needs.
func (f *SculptField) Primitives() int { return len(f.prims) }

// Blend writes into w (one entry per primitive) how much each primitive owns the surface at (x, y, z), by running SDF's fold with a weight vector alongside the distance: the first primitive starts with all the weight, and each later primitive that paints takes the share of the weight the smooth minimum or maximum gives its operand, h²/2 for the losing operand with h = max(band-|a-b|, 0)/band, so the weights change smoothly across the band and always sum to 1. A band of 0 is a hard step whose ties keep the existing weights. A subtract or intersect primitive paints only when it sets material or color, so a plain cut leaves the colour of what it cuts. The colour and material weights blend over each primitive's colorBlend, which is its k unless the file sets one, so a smooth shape join can carry a crisp colour edge or a hard one a soft gradient. With weights set the fold runs for bone weights instead, over k, where a primitive takes its share when it weighs rather than when it paints, so a cut bound to a bone owns the surface it cuts whatever its colour. The distance always follows each primitive's own k, while the weights blend over max(band, minK), so a caller can widen the colour or weight transitions without moving the surface. When mirrored is not nil, mirrored[i] reports whether primitive i's reflection rather than the primitive itself was the nearer.
//
// A blend group runs the same fold over its members, giving them shares that sum to 1 within the group, and then takes the share own its field wins against the sculpt's by the same rule over the group's colorBlend (or max(k, minK) for bones): the members' shares are scaled by own and the earlier primitives' by 1 - own. Within the group every union member takes its share, painting or not, and a subtract or intersect member only when it paints (or weighs); a member that does not paint (or weigh) then gives up its share, which the earlier primitives keep, so where it is the surface that surface keeps the colour (and bones) of the solid before the group, whatever the members' order, and the weights still sum to 1.
//
// A paint primitive does not take part in the distance: its share is paintShare of its own operand over max(colorBlend, minK), applied like any other primitive's (the weights before it scaled by 1 - own), so a later paint overrides an earlier one and a later primitive paints over it as usual. Without a bone it takes no share of the bone weights.
func (f *SculptField) Blend(x, y, z, minK float64, w []float64, mirrored []bool, weights bool) {
	mode := blendColour
	if weights {
		mode = blendBones
	}
	f.blendOf(nil, x, y, z, minK, w, mirrored, mode)
}

// blendMode is which weights blendOf folds: the colour and material weights (blendColour), the bone weights (blendBones), or the shape weights (blendShape), which say which primitive made the surface at a point and back the ownership views of kiln sculpt.
type blendMode int

const (
	blendColour blendMode = iota
	blendBones
	blendShape
)

// shapeBlend writes into w the shape weights at (x, y, z): Blend's fold over k in which every primitive but a paint takes its share, a cut whatever it binds or paints, so a cut owns the surface it cuts and a paint, which changes no surface, owns none of it, however it is coloured or bound.
func (f *SculptField) shapeBlend(x, y, z float64, w []float64) {
	f.blendOf(nil, x, y, z, 0, w, nil, blendShape)
}

// contributes is whether primitive cp takes its share in the fold of mode: when it paints for colour, when it weighs for bones, and unless it is a paint for the shape.
func (mode blendMode) contributes(cp *compiledPrim) bool {
	switch mode {
	case blendBones:
		return cp.weighs
	case blendShape:
		return cp.op != "paint"
	}
	return cp.paints
}

// blendShare is the share of the weight the operand b takes from the solid a in a smooth minimum (or maximum when isMax) over band: it wins outright, loses, or shares inside the band.
func blendShare(a, b, band float64, isMax bool) float64 {
	solidWins := a <= b
	if isMax {
		solidWins = a >= b
	}
	if band <= 1e-6 {
		if (isMax && b > a) || (!isMax && b < a) {
			return 1
		}
		return 0
	}
	h := math.Max(band-math.Abs(a-b), 0) / band
	m := h * h * 0.5
	if !solidWins {
		return 1 - m
	}
	return m
}

// paintShare is the share of the surface a paint primitive takes where its operand is dp, over its colour band: all of it at dp <= -band/2, none at dp >= band/2, and blendShare's quadratic ramp between, half at dp = 0. A band of 0 paints exactly where dp <= 0.
func paintShare(dp, band float64) float64 {
	h := band / 2
	if h <= 1e-6 {
		if dp <= 0 {
			return 1
		}
		return 0
	}
	return blendShare(0, dp, h, false)
}

// blendOf is Blend folding only the primitives keep lists, and of each tube only the sub-segments it lists, or every primitive when keep is nil. colorBound returns a keep inside whose ball blendOf's colour weights (minK 0, weights false) equal Blend's exactly; mirrored is written only for the kept primitives.
func (f *SculptField) blendOf(keep *sculptKeep, x, y, z, minK float64, w []float64, mirrored []bool, mode blendMode) {
	clear(w)
	n := f.foldLen(keep)
	d, gd := 1e9, 0.0
	// top is the highest index of a primitive the sculpt's fold holds weight for, so scaling the earlier weights visits w[:top+1]; the primitives it has not reached hold 0.
	top := -1
	contributes := mode.contributes
	for kn := range n {
		i, segs := f.foldItem(keep, kn)
		cp := &f.prims[i]
		dp, mir := f.primDistanceSegs(i, segs, x, y, z)
		if mirrored != nil {
			mirrored[i] = mir
		}
		if cp.op == "paint" {
			// A paint takes its share from its own operand alone, whatever the solid there, and leaves d as it is; without a bone it leaves the bone weights alone.
			if contributes(cp) {
				if own := paintShare(dp, math.Max(cp.cb, minK)); own != 0 {
					for j := 0; j <= top; j++ {
						w[j] *= 1 - own
					}
					w[i] = own
				}
			}
			top = max(top, i)
			continue
		}
		if cp.group >= 0 {
			g := &f.groups[cp.group]
			if int32(i) == g.members[0] {
				gd = dp
				w[i] = 1
			} else {
				a, b := gd, dp
				if cp.op == "subtract" {
					b = -dp
				}
				k := f.joinK(cp, gd, x, y, z)
				// A union member owns the group's surface where it wins, whether or not it paints, so it takes its share here and joinGroup hands the share of one that does not paint (or weigh) back to the solid before the group; a cut inside the group takes one only when it contributes, keeping the colour of what it cuts as a plain cut does.
				if cp.op == "union" || contributes(cp) {
					band := cp.cb
					if mode != blendColour {
						band = k
					}
					if own := blendShare(a, b, math.Max(band, minK), cp.op != "union"); own != 0 {
						for _, m := range g.members {
							if int(m) == i {
								break
							}
							w[m] *= 1 - own
						}
						w[i] = own
					}
				}
				gd = sculptCombine(gd, dp, cp.op, k)
			}
			if !f.groupEnds(keep, kn) {
				continue
			}
			gd = f.groupDetail(g, gd, x, y, z)
			f.joinGroup(g, d, gd, top, minK, w, mode)
			if g.members[0] == 0 {
				d = gd
			} else {
				d = sculptCombine(d, gd, g.op, g.k)
			}
			top = max(top, int(g.members[len(g.members)-1]))
			continue
		}
		if i == 0 {
			d = dp
			w[0] = 1
			top = 0
			continue
		}
		// a is the existing solid's operand and b the primitive's, as the smooth min or max sees them.
		a, b := d, dp
		isMax := cp.op != "union"
		if cp.op == "subtract" {
			b = -dp
		}
		k := f.joinK(cp, d, x, y, z)
		if contributes(cp) {
			band := cp.cb
			if mode != blendColour {
				band = k
			}
			if own := blendShare(a, b, math.Max(band, minK), isMax); own != 0 {
				// Without groups top is i-1; a group's later members can lie beyond i.
				for j := 0; j <= top; j++ {
					w[j] *= 1 - own
				}
				w[i] = own
			}
		}
		top = max(top, i)
		d = sculptCombine(a, dp, cp.op, k)
	}
}

// joinGroup turns the weights the group's members hold within the group into their shares of the sculpt as the group's field gd joins the solid d: own, the share gd wins over the group's band, is split among the members that paint (or weigh) by their shares, and the weights of the primitives the sculpt's fold already holds, up to index top, keep the rest.
func (f *SculptField) joinGroup(g *compiledGroup, d, gd float64, top int, minK float64, w []float64, mode blendMode) {
	var held float64
	for _, m := range g.members {
		if !mode.contributes(&f.prims[m]) {
			w[m] = 0
		}
		held += w[m]
	}
	if g.members[0] == 0 {
		// The group starts the solid and holds all of it, and it is a union group, whose union members always contribute and whose cuts take a share only when they do.
		return
	}
	own := 0.0
	// A group holds no paint, so in the shape fold it always takes its share.
	if (mode == blendBones && g.weighs) || (mode == blendColour && g.paints) || mode == blendShape {
		band := g.cb
		if mode != blendColour {
			band = g.k
		}
		b := gd
		if g.op == "subtract" {
			b = -gd
		}
		own = blendShare(d, b, math.Max(band, minK), g.op != "union")
	}
	if own == 0 || held == 0 {
		for _, m := range g.members {
			w[m] = 0
		}
		return
	}
	scale := 1 - own*held
	for j := 0; j <= top; j++ {
		if f.prims[j].group != f.prims[g.members[0]].group {
			w[j] *= scale
		}
	}
	for _, m := range g.members {
		w[m] *= own
	}
}

// errSculptEmpty and errSculptNoTriangles are the errors of a surface that extracts nothing.
var (
	errSculptEmpty       = errors.New("sculpt produced empty surface (primitives may be too small for resolution)")
	errSculptNoTriangles = errors.New("sculpt produced zero triangles")
)

// Polygonize samples the field on its padded voxel grid and extracts a watertight, outward-wound, analytical-normal triangle mesh via Surface Nets; a surface that does not come out closed is an error rather than a mesh with holes.
//
// It samples only the 8x8x8-cell bricks whose interval bound (sculptGrid) does not exclude the surface, evaluating each with the primitives that can change the field there, and walks the cells, faces and edges of those bricks in the order a sweep of the whole grid would. Every other cell has corners of one sign and adds nothing, so the mesh is the one the whole grid gives, while the time and memory follow the surface's area.
//
// A cell within 1.5 voxels of a sharp primitive's own surface places its vertex by dual contouring instead (sculpt_sharp.go), on the crease or corner its surface makes; the quads at those feature vertices split along the crease, and after the closed-mesh check their normals split per side of each crease, so the mesh is closed by index before the split and by position after it.
//
// A surface that would sample more than SculptMaxSampledTriangles is a *SculptFieldError on resolution, found from the sampled corners before any vertex is placed.
//
// A sculpt with separate groups gives the main solid followed by every shell (sculpt_shell.go), each extracted on its own grid, as one mesh of separate closed surfaces; the limit counts them all.
func (f *SculptField) Polygonize() (render3d.Mesh, math3d.AABB, error) {
	m, box, _, err := f.PolygonizeStats()
	return m, box, err
}

// PolygonizeStats is Polygonize that also reports how many vertices dual contouring placed on creases and corners, across the main solid and every shell.
func (f *SculptField) PolygonizeStats() (render3d.Mesh, math3d.AABB, SculptExtraction, error) {
	return f.PolygonizeStatsCtx(context.Background())
}

// PolygonizeStatsCtx is PolygonizeStats that stops promptly when ctx is cancelled and leaves no workers running.
func (f *SculptField) PolygonizeStatsCtx(ctx context.Context) (render3d.Mesh, math3d.AABB, SculptExtraction, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return render3d.Mesh{}, math3d.AABB{}, SculptExtraction{}, err
	}
	if !f.HasShells() {
		return f.extractCtx(ctx, SculptMaxSampledTriangles)
	}
	pieces, ext, err := f.polygonizeShellsCtx(ctx, SculptMaxSampledTriangles)
	if err != nil {
		return render3d.Mesh{}, math3d.AABB{}, ext, err
	}
	m, _ := mergePieces(pieces)
	return m, m.Bounds(), ext, nil
}

// polygonize is Polygonize refusing a surface of more than maxTris sampled triangles.
func (f *SculptField) polygonize(maxTris int) (render3d.Mesh, math3d.AABB, error) {
	m, box, _, err := f.extract(maxTris)
	return m, box, err
}

// extract is polygonize with the extraction's feature counts.
func (f *SculptField) extract(maxTris int) (render3d.Mesh, math3d.AABB, SculptExtraction, error) {
	return f.extractCtx(context.Background(), maxTris)
}

func (f *SculptField) extractCtx(ctx context.Context, maxTris int) (render3d.Mesh, math3d.AABB, SculptExtraction, error) {
	g, err := newSculptGridCtx(ctx, f)
	if err != nil {
		return render3d.Mesh{}, math3d.AABB{}, SculptExtraction{}, err
	}
	return f.extractGridCtx(ctx, g, maxTris)
}

// sampledLimitErr is the error of a surface that would sample tris triangles, more than the maxTris it may.
func (f *SculptField) sampledLimitErr(tris, maxTris int) error {
	// The surface's triangles grow with the square of the resolution; the margin covers the rounding of the grid.
	fit := max(SculptMinResolution, int(float64(f.res)*math.Sqrt(float64(maxTris)/float64(tris))*0.97))
	key := f.resKey
	if key == "" {
		key = "resolution"
	}
	return sculptFieldErr(key, "resolution %d samples about %d triangles, more than the %d kiln sculpt extracts: the triangles budget decimates only after extraction, so memory grows with the sampled triangles, about 1 GB per million; set resolution to about %d or less", f.res, tris, maxTris, fit)
}

// extractGrid is extract over g, the field's sampled grid.
func (f *SculptField) extractGrid(g *sculptGrid, maxTris int) (render3d.Mesh, math3d.AABB, SculptExtraction, error) {
	return f.extractGridCtx(context.Background(), g, maxTris)
}

func (f *SculptField) extractGridCtx(ctx context.Context, g *sculptGrid, maxTris int) (render3d.Mesh, math3d.AABB, SculptExtraction, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return render3d.Mesh{}, math3d.AABB{}, SculptExtraction{}, err
	}
	nx, ny, nz := f.nx, f.ny, f.nz
	tris, err := g.sampledTrianglesCtx(ctx)
	if err != nil {
		return render3d.Mesh{}, math3d.AABB{}, SculptExtraction{}, err
	}
	if tris > maxTris {
		return render3d.Mesh{}, math3d.AABB{}, SculptExtraction{}, f.sampledLimitErr(tris, maxTris)
	}

	// Eliminate 2x2 checkerboard sign faces so every dual quad edge has manifold incidence == 2 (guaranteeing watertightness). A face is resolved by moving its inside corner closest to the surface just outside. The move only ever turns inside corners outside, never back, so the passes converge: each one that changes anything removes at least one inside corner. A face with corners of both signs lies in a cell with corners of both signs, so only the live bricks hold one; the cells around a moved corner may gain corners of both signs, so their bricks become live, and the sweep reaches them as it would on the whole grid.
	resolveCheckerboard := func(c [4][3]int) bool {
		var v [4]*float64
		for i, p := range c {
			v[i] = g.at(p[0], p[1], p[2])
		}
		s0, s1, s2, s3 := *v[0] < 0, *v[1] < 0, *v[2] < 0, *v[3] < 0
		if s0 != s3 || s1 != s2 || s0 == s1 {
			return false
		}
		best := -1
		for i := range v {
			if *v[i] < 0 && (best < 0 || *v[i] > *v[best]) {
				best = i
			}
		}
		*v[best] = 1e-6
		g.activateAround(c[best][0], c[best][1], c[best][2])
		return true
	}
	for {
		changed := false
		// The three face orientations in turn, each swept in z, y, x order: faces normal to x, to y and to z.
		for _, face := range [3][2][3]int{{{0, 1, 0}, {0, 0, 1}}, {{1, 0, 0}, {0, 0, 1}}, {{1, 0, 0}, {0, 1, 0}}} {
			u, w := face[0], face[1]
			for z := range nz {
				if err := ctx.Err(); err != nil {
					return render3d.Mesh{}, math3d.AABB{}, SculptExtraction{}, err
				}
				for y := range ny {
					g.eachLiveCell(y, z, func(x int) {
						if resolveCheckerboard([4][3]int{
							{x, y, z},
							{x + u[0], y + u[1], z + u[2]},
							{x + w[0], y + w[1], z + w[2]},
							{x + u[0] + w[0], y + u[1] + w[1], z + u[2] + w[2]},
						}) {
							changed = true
						}
					})
				}
			}
		}
		if !changed {
			break
		}
	}

	// Surface Nets pass 1: place one vertex inside every sign-changing cell (placeCellVertex), each live brick on its own core with the primitives its bound keeps. cellVert holds, per active brick and cell, the vertex's index in its brick's list and then in the mesh. A cell a sharp primitive gates (sharpGate) gets its vertex from dual contouring, and counts toward the feature vertices of every sharp primitive that gates it.
	type brickVerts struct {
		pos, nrm []math3d.Vec3
		feat     []bool
		gated    []bool
		sharpHit []int
	}
	cellVert := make([]int32, len(g.actives)*sculptBrickCells)
	verts := make([]brickVerts, len(g.actives))
	if err := parallelCtx(ctx, len(g.actives), func(s int) {
		b := int(g.actives[s])
		bx, by, bz := b%g.pbx, (b/g.pbx)%g.pby, b/(g.pbx*g.pby)
		keep := g.keeps[g.page[b]]
		evalSDF := func(x, y, z float64) float64 { return f.sdfOf(keep, x, y, z) }
		cv := cellVert[s*sculptBrickCells : (s+1)*sculptBrickCells]
		if !g.isLive(b) {
			for i := range cv {
				cv[i] = -1
			}
			return
		}
		bv := &verts[s]
		var hits []int32
		for lz := range sculptBrick {
			if ctx.Err() != nil {
				return
			}
			for ly := range sculptBrick {
				for lx := range sculptBrick {
					li := (lz*sculptBrick+ly)*sculptBrick + lx
					cv[li] = -1
					x, y, z := bx*sculptBrick+lx, by*sculptBrick+ly, bz*sculptBrick+lz
					if x >= nx || y >= ny || z >= nz {
						continue
					}
					var cval [2][2][2]float64
					for dz := range 2 {
						for dy := range 2 {
							for dx := range 2 {
								cval[dx][dy][dz] = *g.at(x+dx, y+dy, z+dz)
							}
						}
					}
					if !cellCrosses(&cval) {
						continue
					}
					hits = f.sharpGate(x, y, z, hits[:0])
					pos, nrm, feature, ok := f.placeCellVertex(evalSDF, &cval, x, y, z, len(hits) > 0)
					if !ok {
						continue
					}
					if feature {
						if bv.sharpHit == nil {
							bv.sharpHit = make([]int, len(f.sharp))
						}
						for _, h := range hits {
							bv.sharpHit[h]++
						}
					}
					cv[li] = int32(len(bv.pos))
					bv.pos = append(bv.pos, pos)
					bv.nrm = append(bv.nrm, nrm)
					bv.feat = append(bv.feat, feature)
					bv.gated = append(bv.gated, len(hits) > 0)
				}
			}
		}
	}); err != nil {
		return render3d.Mesh{}, math3d.AABB{}, SculptExtraction{}, err
	}
	// Number the vertices in the z, y, x order of their cells across the whole grid.
	var positions []math3d.Vec3
	var normals []math3d.Vec3
	var feature, gated []bool
	anyGated := false
	ext := SculptExtraction{SharpFeatures: make([]int, len(f.sharp))}
	for z := range nz {
		if err := ctx.Err(); err != nil {
			return render3d.Mesh{}, math3d.AABB{}, SculptExtraction{}, err
		}
		for y := range ny {
			g.eachLiveCell(y, z, func(x int) {
				s, li := g.cellSlot(x, y, z)
				c := &cellVert[int(s)*sculptBrickCells+li]
				if *c < 0 {
					return
				}
				ft := verts[s].feat[*c]
				if ft {
					ext.FeatureVertices++
				}
				feature = append(feature, ft)
				gt := verts[s].gated[*c]
				anyGated = anyGated || gt
				gated = append(gated, gt)
				*c, positions, normals = int32(len(positions)), append(positions, verts[s].pos[*c]), append(normals, verts[s].nrm[*c])
			})
		}
	}
	// The per-sharp-primitive counts are integers summed brick by brick in brick order.
	for s := range verts {
		for h, n := range verts[s].sharpHit {
			ext.SharpFeatures[h] += n
		}
	}
	if ext.FeatureVertices == 0 {
		feature = nil
	}
	if !anyGated {
		gated = nil
	}
	if len(positions) < 4 {
		return render3d.Mesh{}, math3d.AABB{}, ext, errSculptEmpty
	}
	vertAt := func(x, y, z int) int32 {
		s, li := g.cellSlot(x, y, z)
		if s < 0 {
			return -1
		}
		return cellVert[int(s)*sculptBrickCells+li]
	}

	// Surface Nets pass 2: emit one outward-oriented quad (2 triangles) per sign-changing interior grid edge.
	var indices []uint32
	emitQuad := func(v0, v1, v2, v3 int32, flip bool) {
		if v0 < 0 || v1 < 0 || v2 < 0 || v3 < 0 {
			return
		}
		if flip {
			v1, v3 = v3, v1
		}
		indices = appendQuad(indices, f.quadDiagonal(positions, gated, v0, v1, v2, v3), v0, v1, v2, v3)
	}
	// A sign-changing edge lies in the cell at its lower corner, which therefore has corners of both signs and is in a live brick; edges on the grid's lower faces have no quad of four cells around them.
	// X-aligned edges (x -> x+1) shared by 4 cells around (y-1..y, z-1..z).
	for z := 1; z < nz; z++ {
		if err := ctx.Err(); err != nil {
			return render3d.Mesh{}, math3d.AABB{}, SculptExtraction{}, err
		}
		for y := 1; y < ny; y++ {
			g.eachLiveCell(y, z, func(x int) {
				va := *g.at(x, y, z)
				vb := *g.at(x+1, y, z)
				if (va < 0) == (vb < 0) {
					return
				}
				// if va < 0 && vb >= 0, outward is +X -> (c0,c1,c2,c3); else flip
				emitQuad(vertAt(x, y-1, z-1), vertAt(x, y, z-1), vertAt(x, y, z), vertAt(x, y-1, z), va >= 0)
			})
		}
	}
	// Y-aligned edges (y -> y+1) shared by 4 cells around (x-1..x, z-1..z).
	for z := 1; z < nz; z++ {
		if err := ctx.Err(); err != nil {
			return render3d.Mesh{}, math3d.AABB{}, SculptExtraction{}, err
		}
		for y := range ny {
			g.eachLiveCell(y, z, func(x int) {
				if x == 0 {
					return
				}
				va := *g.at(x, y, z)
				vb := *g.at(x, y+1, z)
				if (va < 0) == (vb < 0) {
					return
				}
				emitQuad(vertAt(x-1, y, z-1), vertAt(x-1, y, z), vertAt(x, y, z), vertAt(x, y, z-1), va >= 0)
			})
		}
	}
	// Z-aligned edges (z -> z+1) shared by 4 cells around (x-1..x, y-1..y).
	for z := range nz {
		if err := ctx.Err(); err != nil {
			return render3d.Mesh{}, math3d.AABB{}, SculptExtraction{}, err
		}
		for y := 1; y < ny; y++ {
			g.eachLiveCell(y, z, func(x int) {
				if x == 0 {
					return
				}
				va := *g.at(x, y, z)
				vb := *g.at(x, y, z+1)
				if (va < 0) == (vb < 0) {
					return
				}
				emitQuad(vertAt(x-1, y-1, z), vertAt(x, y-1, z), vertAt(x, y, z), vertAt(x-1, y, z), va >= 0)
			})
		}
	}

	if len(indices) < 3 {
		return render3d.Mesh{}, math3d.AABB{}, ext, errSculptNoTriangles
	}
	if boundary, nonManifold := countOpenEdges(indices); boundary > 0 || nonManifold > 0 {
		return render3d.Mesh{}, math3d.AABB{}, ext, fmt.Errorf("sculpt surface is not closed (%d boundary edges, %d non-manifold edges); raise resolution or simplify the primitives", boundary, nonManifold)
	}

	mesh := render3d.Mesh{
		Positions: positions,
		Normals:   normals,
		Indices:   indices,
	}
	if feature != nil {
		splitCreaseNormals(&mesh, feature)
	}
	return mesh, mesh.Bounds(), ext, nil
}

// WrapSculptAsScene wraps generated sculpt parts as a minimal built *Scene, one drawable whose parts get MeshID and MaterialID 1, 2, ... in order, so kiln's mesh modifiers (smooth, decimate, unwrap-uv, ground, center), topology analyzer, and GLB/OBJ/STL exporters work seamlessly on it.
func WrapSculptAsScene(name string, parts []scenemodel.Part) *Scene {
	if name == "" {
		name = "sculpt"
	}
	root := scene3d.NewNode("main")
	n := scene3d.NewNode(name)
	_ = root.AddChild(n)
	d := &scenemodel.Drawable{Node: n, Object: name}
	b := &scenemodel.Built{Drawables: []*scenemodel.Drawable{d}}
	setSculptParts(b, d, parts)
	b.Layers = map[string]*scene3d.Node{"main": root}
	b.Objects = map[string]*scene3d.Node{name: n}
	return &Scene{Path: name + ".sculpt.yaml", Built: b}
}

// setSculptParts makes parts d's only parts, numbering their meshes and materials 1, 2, ... so ExportGLB writes each as its own mesh primitive and material.
func setSculptParts(b *scenemodel.Built, d *scenemodel.Drawable, parts []scenemodel.Part) {
	d.Parts = parts
	for i := range d.Parts {
		d.Parts[i].MeshID = uint32(i + 1)
		d.Parts[i].MaterialID = uint32(i + 1)
	}
	b.Meshes = len(parts)
	b.Materials = len(parts)
}

// countOpenEdges counts the undirected edges of the triangle list indices used by one triangle (boundary) and by more than two (non-manifold); a closed manifold surface has neither.
func countOpenEdges(indices []uint32) (boundary, nonManifold int) {
	uses := make(map[[2]uint32]int, len(indices))
	for t := 0; t+2 < len(indices); t += 3 {
		for k := range 3 {
			a, b := indices[t+k], indices[t+(k+1)%3]
			if a > b {
				a, b = b, a
			}
			uses[[2]uint32{a, b}]++
		}
	}
	for _, n := range uses {
		switch {
		case n == 1:
			boundary++
		case n > 2:
			nonManifold++
		}
	}
	return boundary, nonManifold
}

func axisIdx(ax string) int {
	switch ax {
	case "x":
		return 0
	case "y":
		return 1
	default:
		return 2
	}
}

func clampF64(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Polynomial smooth minimum (Inigo Quilez smin).
func smin(a, b, k float64) float64 {
	if k <= 1e-6 {
		return min(a, b)
	}
	h := max(k-math.Abs(a-b), 0) / k
	return min(a, b) - h*h*k*0.25
}

func smax(a, b, k float64) float64 {
	return -smin(-a, -b, k)
}

// sculptRotation is the rotation matrix of a primitive's rot (row-major, mapping the primitive's own axes into sculpt space), from the same quaternion NSGo Game builds for a scene object's rotX, rotY and rotZ, renormalised in float64 so the matrix is orthonormal and the primitive's distance stays exact: a rotation preserves distances, so a rotated primitive's SDF never overestimates the distance to its surface.
//
// Each angle is first reduced to [-pi, pi] in float64: a finite angle beyond the float32 range would otherwise narrow to an infinity whose sine is NaN and leave the primitive empty, and a large angle keeps its precision. An angle already in that range is unchanged, so it turns the primitive exactly as a scene object.
func sculptRotation(r [3]float64) [3][3]float64 {
	a := func(v float64) float32 { return float32(math.Remainder(v, 2*math.Pi)) }
	q := sceneformat.ObjectLocalTransform3D(&sceneformat.ObjectDoc{RotX: a(r[0]), RotY: a(r[1]), RotZ: a(r[2])}).Rot
	x, y, z, w := float64(q.X), float64(q.Y), float64(q.Z), float64(q.W)
	n := math.Sqrt(x*x + y*y + z*z + w*w)
	x, y, z, w = x/n, y/n, z/n, w/n
	return [3][3]float64{
		{1 - 2*(y*y+z*z), 2 * (x*y - w*z), 2 * (x*z + w*y)},
		{2 * (x*y + w*z), 1 - 2*(x*x+z*z), 2 * (y*z - w*x)},
		{2 * (x*z - w*y), 2 * (y*z + w*x), 1 - 2*(x*x+y*y)},
	}
}

// primShapeBounds is the exact axis-aligned box of a compiled primitive's shape in sculpt space, its rotation included, before any mirror and without its detail (or a conservative one for a tapered capsule, padded by its larger radius at both ends).
func primShapeBounds(cp *compiledPrim) (lo, hi [3]float64) {
	var ext [3]float64
	bevel := 0.0
	r := &cp.rot
	switch cp.shape {
	case "sphere":
		ext = [3]float64{cp.r1, cp.r1, cp.r1}
	case "ellipsoid":
		for c := range 3 {
			ext[c] = cp.radii[c]
			if cp.rotated {
				// Along world axis c the ellipsoid reaches the length of row c of R * diag(radii).
				ext[c] = math.Sqrt(sq(r[c][0]*cp.radii[0]) + sq(r[c][1]*cp.radii[1]) + sq(r[c][2]*cp.radii[2]))
			}
		}
	case "capsule":
		rMax := math.Max(cp.r1, cp.r2)
		for c := range 3 {
			lo[c] = math.Min(cp.a[c], cp.b[c]) - rMax
			hi[c] = math.Max(cp.a[c], cp.b[c]) + rMax
		}
		return lo, hi
	case "box":
		for c := range 3 {
			ext[c] = cp.halfSize[c]
			if cp.rotated {
				// The box's corners reach |row c of R| . halfSize along world axis c.
				ext[c] = math.Abs(r[c][0])*cp.halfSize[0] + math.Abs(r[c][1])*cp.halfSize[1] + math.Abs(r[c][2])*cp.halfSize[2]
			}
		}
		// The bevel is a sphere swept around the box, the same in every direction.
		bevel = cp.round
	case "tube":
		return tubeBounds(cp.tube)
	case "panel":
		return panelBounds(cp)
	case "torus":
		// The tube's centre is a circle of radius r1 about the torus's own Y axis n (column 1 of R, +Y unrotated): along world axis c it reaches r1 * sqrt(1 - n[c]^2), and the tube adds r2 in every direction.
		n := [3]float64{0, 1, 0}
		if cp.rotated {
			n = [3]float64{r[0][1], r[1][1], r[2][1]}
		}
		for c := range 3 {
			ext[c] = cp.r1*math.Sqrt(math.Max(0, 1-n[c]*n[c])) + cp.r2
		}
	}
	for c := range 3 {
		lo[c], hi[c] = cp.pos[c]-ext[c]-bevel, cp.pos[c]+ext[c]+bevel
	}
	return lo, hi
}

// primBounds is the axis-aligned box of a compiled primitive's solid in sculpt space with its detail: the exact box of its shape (primShapeBounds) grown by the most its detail layers can move the surface.
func primBounds(cp *compiledPrim) (lo, hi [3]float64) {
	lo, hi = primShapeBounds(cp)
	if cp.detail != nil {
		for c := range 3 {
			lo[c] -= cp.detail.amp
			hi[c] += cp.detail.amp
		}
	}
	return lo, hi
}

// rotateAbout turns p by r about the point c.
func rotateAbout(r [3][3]float64, c, p [3]float64) [3]float64 {
	d := [3]float64{p[0] - c[0], p[1] - c[1], p[2] - c[2]}
	var out [3]float64
	for i := range 3 {
		out[i] = c[i] + r[i][0]*d[0] + r[i][1]*d[1] + r[i][2]*d[2]
	}
	return out
}

func sq(v float64) float64 { return v * v }

// local is (x, y, z) relative to p's pos in p's own frame: the transpose of its rotation applied to the offset, which is the inverse since the rotation is orthonormal.
func (p *compiledPrim) local(x, y, z float64) (float64, float64, float64) {
	px, py, pz := x-p.pos[0], y-p.pos[1], z-p.pos[2]
	if !p.rotated {
		return px, py, pz
	}
	r := &p.rot
	return r[0][0]*px + r[1][0]*py + r[2][0]*pz, r[0][1]*px + r[1][1]*py + r[2][1]*pz, r[0][2]*px + r[1][2]*py + r[2][2]*pz
}

func evalPrim(p *compiledPrim, x, y, z float64) float64 {
	if p.sdf != nil {
		return p.sdf(x, y, z)
	}
	switch p.shape {
	case "sphere":
		dx, dy, dz := x-p.pos[0], y-p.pos[1], z-p.pos[2]
		return math.Sqrt(dx*dx+dy*dy+dz*dz) - p.r1
	case "ellipsoid":
		px, py, pz := p.local(x, y, z)
		rx, ry, rz := p.radii[0], p.radii[1], p.radii[2]
		k0 := math.Sqrt((px/rx)*(px/rx) + (py/ry)*(py/ry) + (pz/rz)*(pz/rz))
		if k0 < 1e-9 {
			return -math.Min(rx, math.Min(ry, rz))
		}
		k1 := math.Sqrt((px/(rx*rx))*(px/(rx*rx)) + (py/(ry*ry))*(py/(ry*ry)) + (pz/(rz*rz))*(pz/(rz*rz)))
		return k0 * (k0 - 1.0) / k1
	case "capsule":
		pax, pay, paz := x-p.a[0], y-p.a[1], z-p.a[2]
		bax, bay, baz := p.b[0]-p.a[0], p.b[1]-p.a[1], p.b[2]-p.a[2]
		b2 := bax*bax + bay*bay + baz*baz
		h := 0.0
		if b2 > 1e-12 {
			h = clampF64((pax*bax+pay*bay+paz*baz)/b2, 0, 1)
		}
		dx, dy, dz := pax-bax*h, pay-bay*h, paz-baz*h
		r := p.r1 + (p.r2-p.r1)*h
		return math.Sqrt(dx*dx+dy*dy+dz*dz) - r
	case "box":
		px, py, pz := p.local(x, y, z)
		qx := math.Abs(px) - p.halfSize[0]
		qy := math.Abs(py) - p.halfSize[1]
		qz := math.Abs(pz) - p.halfSize[2]
		ox, oy, oz := math.Max(qx, 0), math.Max(qy, 0), math.Max(qz, 0)
		return math.Sqrt(ox*ox+oy*oy+oz*oz) + math.Min(math.Max(qx, math.Max(qy, qz)), 0) - p.round
	case "torus":
		px, py, pz := p.local(x, y, z)
		qx := math.Sqrt(px*px+pz*pz) - p.r1
		return math.Sqrt(qx*qx+py*py) - p.r2
	case "tube":
		return p.tube.eval(nil, x, y, z)
	case "panel":
		lx, ly, lz := p.local(x, y, z)
		return p.panel.dist([3]float64{lx, ly, lz})
	default:
		return 1e9
	}
}
