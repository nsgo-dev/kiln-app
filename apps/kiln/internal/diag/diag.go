// Package diag holds the diagnostics every kiln stage reports: one finding with a severity, a stable code, the stage that found it, and where it is in the file.
package diag

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/game/pkg/loaderr"
)

// Severities. An error makes a command exit 1; a warning or info never does.
const (
	Error   = "error"
	Warning = "warning"
	Info    = "info"
)

// Stages, the step of the pipeline that produced a diagnostic.
const (
	StageSchema  = "schema"
	StageParse   = "parse"
	StageLint    = "lint"
	StageBuild   = "build"
	StageScene   = "scene"
	StageAnim    = "anim"
	StageSweep   = "sweep"
	StageInspect = "inspect"
	StageRender  = "render"
	StageBake    = "bake"
	StageMesh    = "mesh"
	StageExport  = "export"
	StageCompare = "compare"
	StageFit     = "fit"
	StageCAD     = "cad"
)

// Codes. A code is a stable kebab-case id that agents and tests match on; its meaning never changes once released.
const (
	// schema and parse
	CodeSchema = "schema"
	CodeParse  = "parse"

	// document-level lint
	CodeRadiansExpected   = "radians-expected"
	CodeZIsDrawOrder      = "z-is-draw-order"
	CodeRotationIs2D      = "rotation-is-2d"
	CodeCSGFirstOpIgnored = "csg-first-op-ignored"
	CodeCSGDisjointUnion  = "csg-disjoint-union"
	CodePolygonWinding    = "polygon-winding"
	CodeScaledParent      = "scaled-parent"
	CodeUnrenderedField   = "unrendered-field"
	CodeExtraShadowLight  = "extra-shadow-light"
	CodeParticlesIdle     = "particles-idle"
	CodeCameraUnknown     = "camera-unknown" // -camera names no camera object

	// build
	CodeBuildFailed         = "build-failed"
	CodeCSGFailed           = "csg-failed"
	CodeMissingAsset        = "missing-asset"
	CodeObjectSkipped       = "object-skipped"
	CodeModelDroppedContent = "model-dropped-content"
	CodeModelConverted      = "model-material-converted"

	// scene, checked on the built scene
	CodeNoCamera     = "no-camera"
	CodeNoLights     = "no-lights"
	CodeOutsideView  = "outside-view"
	CodeBehindCamera = "behind-camera"
	CodeTooSmall     = "too-small"
	CodeCameraInside = "camera-inside"
	CodeFloatingPart = "floating-part"
	CodeCoarseShadow = "coarse-shadow"
	// skins, checked on the built scene
	CodeSkinWeightsInvalid    = "skin-weights-invalid"
	CodeSkinJointUnweighted   = "skin-joint-unweighted"
	CodeSkinInfluencesDropped = "skin-influences-dropped"
	CodeSkinVertexUnweighted  = "skin-vertex-unweighted"
	CodeSkinWeightBleed       = "skin-weight-bleed"
	CodeSkinJointOutside      = "skin-joint-outside"

	// animation: the cutscene and its animation files against the scene
	CodeAnimParse         = "anim-parse"
	CodeAnimSceneMismatch = "anim-scene-mismatch"
	CodeAnimNodeMissing   = "anim-node-missing"
	CodeAnimBadProp       = "anim-bad-prop"
	CodeAnimRejected      = "anim-rejected"
	CodeAnimUnsupported   = "anim-unsupported"
	CodeKeysInvalid       = "keys-invalid"
	CodeIKChainBroken     = "ik-chain-broken"
	CodeIKTargetInChain   = "ik-target-in-chain"
	CodeScaledJoint       = "scaled-joint"
	CodePivotOffAxis      = "pivot-off-axis"
	CodeRetargetUnmapped  = "retarget-unmapped"
	CodeRetargetDropped   = "retarget-dropped-channel"

	// sweep over every frame
	CodeIKUnreachable   = "ik-unreachable"
	CodeIKNearLimit     = "ik-near-limit"
	CodeIKFlip          = "ik-flip"
	CodeIKError         = "ik-error"
	CodeLoopSeam        = "loop-seam"
	CodeCycleSeam       = "cycle-seam"
	CodeExtrapolateHeld = "extrapolate-held"
	// per-frame spatial checks, opt-in through kiln check -anim-contacts
	CodeAnimIntersect      = "anim-intersect"
	CodeAnimBelowGround    = "anim-below-ground"
	CodeAnimSlide          = "anim-slide"
	CodeAnimPop            = "anim-pop"
	CodeSkinCollapse       = "skin-collapse"
	CodeSkinSelfIntersect  = "skin-self-intersect"
	CodeClothSelfIntersect = "cloth-self-intersect"
	CodeClothIntersect     = "cloth-intersect"

	// render
	CodeEmptyRender        = "empty-render"
	CodeBlankRender        = "blank-render"
	CodeProbesBaked        = "probes-baked"
	CodeProbeBakeFailed    = "probe-bake-failed"
	CodePanoramaOrtho      = "panorama-ortho"
	CodePanoramaFOVIgnored = "panorama-fov-ignored"

	// bake
	CodeBakeNoStatic = "bake-no-static"
	CodeBakeFailed   = "bake-failed"
	// kiln bakemaps
	CodeBakeInputIgnored     = "bake-input-ignored"
	CodeBakeUVCoverageLow    = "bake-uv-coverage-low"
	CodeBakeSkinTransferFail = "bake-skin-transfer-failed"
	// kiln project
	CodeProjectUnseen       = "project-unseen"
	CodeProjectRegistration = "project-registration"

	// game asset budget / readiness checks
	CodeBudgetExceeded     = "budget-exceeded"
	CodeAssetMissingUV     = "asset-missing-uv"
	CodeAssetNotWatertight = "asset-not-watertight"
	CodeAssetNotGrounded   = "asset-not-grounded"
	CodeTexelDensitySpread = "texel-density-spread"
	CodePBRAlbedoRange     = "pbr-albedo-range"
	CodePBRMetallicRange   = "pbr-metallic-range"
	// style lock: a colour the file writes that its palette does not hold
	CodePaletteColor = "palette-color"
	// geometric checks on the built model, opt-in through kiln check flags
	CodePartsIntersect    = "parts-intersect"
	CodeClearanceTooSmall = "clearance-too-small"
	CodeWallTooThin       = "wall-too-thin"
	// 3D-printability checks against a process, through kiln check -print
	CodePrintNotWatertight = "print-not-watertight"
	CodePrintNeedsSupport  = "print-needs-support"
	CodePrintBridgeTooLong = "print-bridge-too-long"
	CodePrintHoleTooSmall  = "print-hole-too-small"
	CodePrintPinTooThin    = "print-pin-too-thin"
	CodePrintTooLarge      = "print-too-large"
	// game collision checks of a model's collision nodes against its visual mesh, through kiln check
	CodeColliderMissesMesh  = "collider-misses-mesh"
	CodeColliderOvershoots  = "collider-overshoots"
	CodeColliderCoverageLow = "collider-coverage-low"

	// mesh modifiers and mesh export
	CodeMeshModifierUnsupported = "mesh-modifier-unsupported"
	CodeExportAttributeDropped  = "export-attribute-dropped"
	CodeExportNotSolid          = "export-not-solid"
	CodeExportAnimDropped       = "export-anim-dropped"
	// kiln mesh and kiln bakemaps -lods
	CodeLODSkipped       = "lod-skipped"
	CodeLODTargetMissed  = "lod-target-missed"
	CodeLODFirstNodeOnly = "lod-first-node-only"
	CodeLODSceneSiblings = "lod-scene-siblings"
	// kiln rig
	CodeRigFitFailed          = "rig-fit-failed"
	CodeRigLandmarkEstimated  = "rig-landmark-estimated"
	CodeRigOrientationSuspect = "rig-orientation-suspect"
	CodeVRMUnsupported        = "vrm-unsupported"
	CodeVRMPoseTorn           = "vrm-pose-torn"
	CodeVRMNotTPose           = "vrm-not-t-pose"

	// sculpt
	CodeSculptColorTextureSkipped = "sculpt-color-texture-skipped"
	CodeSculptColorTextureSize    = "sculpt-color-texture-size"
	CodeSculptThinFeature         = "sculpt-thin-feature"
	CodeSculptColorBlendIgnored   = "sculpt-color-blend-ignored"
	CodeSculptEmptyGroup          = "sculpt-empty-group"
	CodeSculptShellEmpty          = "sculpt-shell-empty"
	CodeSculptPaintUnused         = "sculpt-paint-unused"
	CodeSculptFragment            = "sculpt-fragment"
	CodeSculptPrimitiveBuried     = "sculpt-primitive-buried"
	CodeSculptSharpUnused         = "sculpt-sharp-unused"
	CodeSculptDetailUndersampled  = "sculpt-detail-undersampled"
	CodeSculptDetailUnbaked       = "sculpt-detail-unbaked"
	CodeSculptNormalMapMiss       = "sculpt-normal-map-miss"
	CodeSculptNormalMapCoarse     = "sculpt-normal-map-coarse"
	CodeSculptShapeNoEffect       = "sculpt-shape-no-effect"
	CodeSculptShapeUnmatched      = "sculpt-shape-unmatched"
	CodeSculptShapeSelfIntersect  = "sculpt-shape-self-intersect"
	CodeSculptShapeDropped        = "sculpt-shape-dropped"

	// reference comparison
	CodeReferenceInvalid = "reference-invalid"
	CodeReferenceMask    = "reference-mask"
	CodeReferenceClipped = "reference-clipped"

	// fitting to references
	CodeFitParamAtBound    = "fit-param-at-bound"
	CodeFitParamUnobserved = "fit-param-unobserved"
	CodeFitNoImprovement   = "fit-no-improvement"

	// cad
	CodeCADExpr         = "cad-expr"
	CodeCADRef          = "cad-ref"
	CodeCADGeometry     = "cad-geometry"
	CodeCADNonManifold  = "cad-non-manifold"
	CodeCADNoEffect     = "cad-no-effect"
	CodeCADBevelClamped = "cad-bevel-clamped"
)

// Diagnostic is one finding. Its JSON form is part of kiln's machine output: fields are only added, never renamed.
type Diagnostic struct {
	Severity string   `json:"severity"` // Error, Warning or Info
	Code     string   `json:"code"`     // one of the Code constants
	Stage    string   `json:"stage"`    // one of the Stage constants
	File     string   `json:"file,omitempty"`
	Line     int      `json:"line,omitempty"`   // 1-based, 0 when unknown
	Column   int      `json:"column,omitempty"` // 1-based, 0 when unknown
	Field    string   `json:"field,omitempty"`  // loaderr path, e.g. layers[0].objects[3].csg.radius or tracks[2].clips[0].pole
	Object   string   `json:"object,omitempty"` // object id the finding is about
	Frames   [][2]int `json:"frames,omitempty"` // merged 1-based inclusive frame ranges, for sweep diagnostics
	Message  string   `json:"message"`
	Fix      string   `json:"fix,omitempty"`
	Suggest  *Suggest `json:"suggest,omitempty"`
}

// Suggest is a concrete edit that resolves a diagnostic: move Object by PosDelta (metres, parent space of the object's rest pose).
type Suggest struct {
	Object   string     `json:"object"`
	PosDelta [3]float32 `json:"posDelta"`
}

// FromLoadErr returns err as an error-severity diagnostic when err's chain holds a *loaderr.Error, keeping its file, position, field and fix. The code follows the stage: CodeSchema for StageSchema, CodeAnimParse for StageAnim, CodeParse for every other stage; a caller that needs another code sets it on the result.
func FromLoadErr(err error, stage string) (Diagnostic, bool) {
	e, ok := loaderr.As(err)
	if !ok {
		return Diagnostic{}, false
	}
	code := CodeParse
	switch stage {
	case StageSchema:
		code = CodeSchema
	case StageAnim:
		code = CodeAnimParse
	}
	msg := e.Problem
	switch {
	case msg != "":
	case e.Err != nil:
		msg = e.Err.Error()
	default:
		msg = "invalid value"
	}
	if e.Expected != "" {
		msg += "; expected " + e.Expected
	}
	return Diagnostic{
		Severity: Error,
		Code:     code,
		Stage:    stage,
		File:     e.File,
		Line:     e.Line,
		Column:   e.Column,
		Field:    e.Field,
		Message:  msg,
		Fix:      e.Fix,
	}, true
}

// Locate sets d's line and column from where d.Field is in data, a YAML or JSON document, when d has a field and no line yet. A field missing from data resolves to its nearest enclosing value, as loaderr.FindField does.
func (d *Diagnostic) Locate(data []byte) {
	if d.Line != 0 || d.Field == "" || data == nil {
		return
	}
	d.Line, d.Column = loaderr.FindField(data, d.Field)
}

// String returns d as one line of text, "file:line:col: severity code: message [frames a-b,c]; fix: F", leaving out the position parts that are unknown.
func (d Diagnostic) String() string {
	var b strings.Builder
	if d.File != "" || d.Line > 0 {
		if d.File != "" {
			b.WriteString(d.File)
		} else {
			b.WriteString("<input>")
		}
		if d.Line > 0 {
			b.WriteByte(':')
			b.WriteString(strconv.Itoa(d.Line))
			if d.Column > 0 {
				b.WriteByte(':')
				b.WriteString(strconv.Itoa(d.Column))
			}
		}
		b.WriteString(": ")
	}
	b.WriteString(d.Severity)
	b.WriteByte(' ')
	b.WriteString(d.Code)
	b.WriteString(": ")
	b.WriteString(d.Message)
	if len(d.Frames) > 0 {
		b.WriteString(" [frames ")
		b.WriteString(FormatRanges(d.Frames))
		b.WriteByte(']')
	}
	if d.Fix != "" {
		b.WriteString("; fix: ")
		b.WriteString(d.Fix)
	}
	return b.String()
}

// Sort orders ds by file, line, column, code and object, then by the remaining fields, so the same findings always come out in the same order.
func Sort(ds []Diagnostic) {
	slices.SortStableFunc(ds, compare)
}

func compare(a, b Diagnostic) int {
	return cmp.Or(
		cmp.Compare(a.File, b.File),
		cmp.Compare(a.Line, b.Line),
		cmp.Compare(a.Column, b.Column),
		cmp.Compare(a.Code, b.Code),
		cmp.Compare(a.Object, b.Object),
		cmp.Compare(severityRank(a.Severity), severityRank(b.Severity)),
		cmp.Compare(a.Stage, b.Stage),
		cmp.Compare(a.Field, b.Field),
		slices.CompareFunc(a.Frames, b.Frames, func(x, y [2]int) int {
			return cmp.Or(cmp.Compare(x[0], y[0]), cmp.Compare(x[1], y[1]))
		}),
		cmp.Compare(a.Message, b.Message),
		cmp.Compare(a.Fix, b.Fix),
	)
}

// severityRank puts errors before warnings before infos when everything else ties.
func severityRank(s string) int {
	switch s {
	case Error:
		return 0
	case Warning:
		return 1
	case Info:
		return 2
	}
	return 3
}

// HasErrors reports whether any diagnostic in ds has error severity.
func HasErrors(ds []Diagnostic) bool {
	return slices.ContainsFunc(ds, func(d Diagnostic) bool { return d.Severity == Error })
}

// Ranges merges frame numbers into sorted inclusive ranges: 1,2,3,7,9,10 gives [1,3] [7,7] [9,10]. Duplicates are merged; frames is not modified.
func Ranges(frames []int) [][2]int {
	if len(frames) == 0 {
		return nil
	}
	fs := slices.Clone(frames)
	slices.Sort(fs)
	fs = slices.Compact(fs)
	out := [][2]int{{fs[0], fs[0]}}
	for _, f := range fs[1:] {
		last := &out[len(out)-1]
		if f == last[1]+1 {
			last[1] = f
			continue
		}
		out = append(out, [2]int{f, f})
	}
	return out
}

// FormatRanges writes ranges as text: [1,3] [7,7] gives "1-3,7".
func FormatRanges(ranges [][2]int) string {
	var b strings.Builder
	for i, r := range ranges {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(r[0]))
		if r[1] != r[0] {
			b.WriteByte('-')
			b.WriteString(strconv.Itoa(r[1]))
		}
	}
	return b.String()
}
