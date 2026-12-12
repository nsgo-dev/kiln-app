package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/game/pkg/scene3d"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/anim"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/author"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/features"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/render"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

// inspectCommand reports what a scene built, measured on the CPU, with every diagnostic.
var inspectCommand = &command{
	name:    "inspect",
	args:    "<scene.yaml | file.cad.yaml | file.sculpt.yaml | file.assembly.yaml | file.glb | file.gltf | file.obj | file.stl>",
	summary: "Report the built scene's counts, bounds, camera, lights, islands and, with -anim, its animation over every frame, with every diagnostic, and measure clearances, sections and wall thickness of a scene or model; CPU only unless -render",
	define:  defineInspect,
}

// checkCommand runs every check that needs no rendering and reports only the findings.
var checkCommand = &command{
	name:    "check",
	args:    "<scene.yaml | file.cad.yaml | file.sculpt.yaml | file.assembly.yaml | file.glb | file.gltf | file.obj | file.stl | file.animgraph.yaml | directory>...",
	summary: "Check the scene and the -anim cutscene on the CPU (schema, lint, build, framing, animation sweep over every frame), a model's build findings, clearances, walls and budget, or an animation graph against its model, and print the findings; with several files or a directory, check each and report them together; exit 1 on any error",
	define:  defineCheck,
}

// inspectResult is the JSON document kiln inspect -json writes.
type inspectResult struct {
	result
	Scene     inspectScene        `json:"scene"`
	Camera    *scene.CameraInfo   `json:"camera,omitempty"`
	Nodes     []scene.NodeInfo    `json:"nodes,omitempty"`
	Lights    []scene.LightInfo   `json:"lights"`
	Islands   []scene.Island      `json:"islands"`
	Lightmaps *scene.LightmapInfo `json:"lightmaps,omitempty"`
	// Skins has one record per skin of the scene, glTF and envelope alike; present with -skins.
	Skins []scene.SkinInfo `json:"skins,omitempty"`
	// Animation is what the sweep over every frame measured; present with -anim.
	Animation *anim.Analysis `json:"animation,omitempty"`
	// Tracks holds, for each -track id, its world position at every frame: tracks[id][n-1] is frame n.
	Tracks     map[string][]scene.Vec        `json:"tracks,omitempty"`
	TrackStats map[string]trackStatsInfo     `json:"trackStats,omitempty"`
	Picks      []scene.PickResult            `json:"picks,omitempty"`
	Measure    *scene.MeasureResult          `json:"measure,omitempty"`
	Topology   map[string]scene.TopologyInfo `json:"topology,omitempty"`
	Contacts   *contactsInfo                 `json:"contacts,omitempty"`
	Section    *sectionInfo                  `json:"section,omitempty"`
	// Thickness is each object's wall thickness, keyed by object id; present with -thickness.
	Thickness map[string]wallInfo `json:"thickness,omitempty"`
	// Print is the model's 3D printability against a process; present with -print.
	Print *printInfo `json:"print,omitempty"`
	// Features is each object's recognised geometry in the file's units; present with -features.
	Features *features.Report `json:"features,omitempty"`
	Render   *inspectRender   `json:"render,omitempty"`
}

// trackStatsInfo summarises displacement, root motion and peak velocity over a -track object's path.
type trackStatsInfo struct {
	StartPos       scene.Vec `json:"startPos"`
	EndPos         scene.Vec `json:"endPos"`
	NetDelta       scene.Vec `json:"netDelta"`
	PlanarDistance float64   `json:"planarDistance"`
	LoopGap        float64   `json:"loopGap"`
	TotalDistance  float64   `json:"totalDistance"`
	MaxStep        float64   `json:"maxStep"`
	MaxSpeed       float64   `json:"maxSpeed"`
	PeakFrame      int       `json:"peakFrame,omitempty"`
}

// inspectScene says what was inspected and at which pose, with the scene's size.
type inspectScene struct {
	File string `json:"file"`
	Anim string `json:"anim,omitempty"`
	// Time is the pose time in seconds; Frame is the 1-based frame it came from when -frame was given.
	Time        float64       `json:"time"`
	Frame       int           `json:"frame,omitempty"`
	GOARCH      string        `json:"goarch"`
	Counts      *scene.Counts `json:"counts,omitempty"`
	WorldBounds *scene.Box    `json:"worldBounds,omitempty"`
	// Asset is what check -budget measures: the visible parts, of the .glb a model file builds.
	Asset *scene.AssetStats `json:"asset,omitempty"`
}

// inspectRender is what kiln inspect -render measured on one rendered frame.
type inspectRender struct {
	Width            int    `json:"width"`
	Height           int    `json:"height"`
	SS               int    `json:"ss"`
	MSAA             int    `json:"msaa"`
	FXAA             bool   `json:"fxaa"`
	FogShadowSamples int    `json:"fogShadowSamples"`
	PixelSHA256      string `json:"pixelSha256"`
	MS               int64  `json:"ms"`
	deviceDoc
	renderStats
}

// checkResult is the JSON document kiln check -json writes.
type checkResult struct {
	result
	Scene string `json:"scene"`
	Anim  string `json:"anim,omitempty"`
	// Print is the measurement the -print diagnostics come from; present with -print.
	Print *printInfo `json:"print,omitempty"`
	// AnimContacts is what -anim-contacts found over every frame; present with -anim-contacts.
	AnimContacts *animContactsInfo `json:"animContacts,omitempty"`
	// Collision is how the models' collision nodes cover what the scene draws; present when a model has some.
	Collision *collisionReport `json:"collision,omitempty"`
}

func defineInspect(a *app, fs *flag.FlagSet) func(args []string) error {
	c := addCommon(fs, true, true)
	var (
		doRender, nodes, topology, skins bool
		featuresOn                       bool
		track                            string
		pickStr                          string
		measureStr                       string
		view                             string
		orbitStr                         string
		camPosStr                        string
		lookAtStr                        string
		focalLength                      float64
		isolateStr                       string
		hideStr                          string
	)
	fs.BoolVar(&doRender, "render", false, "also render one frame at -size and -ss: adds the render stats, each node's visibleAfterRender and the empty-render check. It costs as much as kiln render")
	fs.StringVar(&track, "track", "", "comma-separated object `ids` whose world position is reported at every frame of -anim")
	fs.BoolVar(&nodes, "nodes", false, "add one record per object: world transform, bounds, triangles and where it lands on screen")
	fs.BoolVar(&skins, "skins", false, "add one record per skin: its joints with their glTF names, the ids a cutscene names them by, parents, rest positions and weight shares, its parts, vertices, most influences per vertex and weight problems")
	fs.BoolVar(&topology, "topology", false, "audit world-space mesh topology and 3D-printability per object (surface area, signed volume, boundary edges, non-manifold edges, watertightness, inverted winding, connected shells)")
	fs.StringVar(&pickStr, "pick", "", "semicolon-separated screen pixel coordinates `x,y[;x2,y2...]` in -size to raycast against exact mesh triangles")
	fs.StringVar(&measureStr, "measure", "", "two comma-separated object `idA,idB` whose closest world-space surface distance is measured")
	fs.StringVar(&view, "view", "", "standard viewpoint `preset` (front, back, right, left, top, bottom or iso) instead of the scene camera; excludes -camera")
	fs.StringVar(&orbitStr, "orbit", "", "free orbit camera `az,el[,dist]` in degrees circling -look-at, else the scene centre, with the scene camera's field of view (40 degrees without one) unless -focal-length; excludes -camera and -view")
	fs.StringVar(&camPosStr, "cam-pos", "", "free camera world position `x,y,z` in metres; excludes -camera, -view and -orbit")
	fs.StringVar(&lookAtStr, "look-at", "", "aim the camera at world point `x,y,z` in metres; -orbit circles it")
	fs.Float64Var(&focalLength, "focal-length", 0, "override perspective camera lens focal length in `mm` (35mm full-frame equivalent)")
	fs.StringVar(&isolateStr, "isolate", "", "comma-separated object `ids` to isolate during inspection")
	fs.StringVar(&hideStr, "hide", "", "comma-separated object `ids` to hide during inspection")
	fs.BoolVar(&featuresOn, "features", false, "recognise each object's planar regions, cylindrical bores and bosses (axis, diameter, depth, through or blind), mirror symmetry planes, Euler characteristic, genus and bounds, in the file's declared units")
	var sf spatialFlags
	sf.defineInspect(fs)
	var pf printFlags
	pf.define(fs, &sf)
	return func(args []string) error {
		if err := c.validate(fs); err != nil {
			return err
		}
		if len(args) != 1 {
			return usagef("inspect takes one scene or model file, got %d arguments", len(args))
		}
		if err := requireModelVars(sf.vars, args[0]); err != nil {
			return err
		}
		if scene.IsScene2DFile(args[0]) {
			return inspect2D(a, fs, c, doRender, track, args[0])
		}
		plane, err := sf.validate()
		if err != nil {
			return err
		}
		ps, err := pf.resolve(fs, &sf)
		if err != nil {
			return err
		}
		measureA, measureB, err := parseMeasurePair(measureStr)
		if err != nil {
			return err
		}
		if isModelFile(args[0]) {
			return inspectModel(a, fs, c, args[0], sf, plane, measureA, measureB, topology, featuresOn, isolateStr, hideStr, ps)
		}
		if c.tSet && c.anim == "" {
			return usagef("-t needs -anim: without an animation nothing moves")
		}
		tracked, err := parseIDs(track)
		if err != nil {
			return err
		}
		if len(tracked) > 0 && c.anim == "" {
			return usagef("-track needs -anim, whose frames it samples")
		}
		view = strings.ToLower(strings.TrimSpace(view))
		if view != "" {
			if !scene.ValidView(view) {
				return usagef("-view must be front, back, right, left, top, bottom or iso, got %q", view)
			}
			if c.camera != "" {
				return usagef("-view and -camera cannot be used together")
			}
		}
		camOpts := &outputFlags{view: view, focalLength: focalLength}
		if strings.TrimSpace(orbitStr) != "" {
			if c.camera != "" {
				return usagef("-orbit and -camera cannot be used together")
			}
			if view != "" {
				return usagef("-orbit and -view cannot be used together")
			}
			az, el, dist, oerr := parseOrbit(orbitStr)
			if oerr != nil {
				return oerr
			}
			camOpts.orbitSet, camOpts.orbitAz, camOpts.orbitEl, camOpts.orbitDist = true, az, el, dist
		}
		if strings.TrimSpace(camPosStr) != "" {
			if c.camera != "" {
				return usagef("-cam-pos and -camera cannot be used together")
			}
			if view != "" {
				return usagef("-cam-pos and -view cannot be used together")
			}
			if camOpts.orbitSet {
				return usagef("-cam-pos and -orbit cannot be used together")
			}
			v, verr := parseVec3Flag("-cam-pos", camPosStr)
			if verr != nil {
				return verr
			}
			camOpts.camPosSet, camOpts.camPos = true, v
		}
		if strings.TrimSpace(lookAtStr) != "" {
			v, verr := parseVec3Flag("-look-at", lookAtStr)
			if verr != nil {
				return verr
			}
			camOpts.lookAtSet, camOpts.lookAt = true, v
		}
		if focalLength != 0 && (math.IsNaN(focalLength) || math.IsInf(focalLength, 0) || focalLength < 4 || focalLength > 1000) {
			return usagef("-focal-length must be between 4 and 1000 mm, got %v", focalLength)
		}
		pickPts, err := parsePickPoints(pickStr, c.size.W, c.size.H)
		if err != nil {
			return err
		}
		scenePath := args[0]
		in, err := loadRenderInputs(scenePath, c)
		if err != nil {
			return err
		}
		doc := inspectResult{
			result: result{Version: jsonVersion, Command: "inspect", BuildCache: in.buildCache, Diagnostics: in.ds},
			Scene:  inspectScene{File: scenePath, Anim: c.anim, Time: c.t, GOARCH: runtime.GOARCH},
			Lights: []scene.LightInfo{}, Islands: []scene.Island{},
		}
		if in.sc.Built == nil {
			return a.finishReport(c.json, &doc, &doc.result, nil)
		}
		isoIDs, err := parseListFlag("-isolate", isolateStr)
		if err != nil {
			return err
		}
		hideIDs, err := parseListFlag("-hide", hideStr)
		if err != nil {
			return err
		}
		restoreVis, err := scene.ApplyVisibility(in.sc.Built, isoIDs, hideIDs)
		if err != nil {
			return usagef("%v", err)
		}
		defer restoreVis()
		opts := scene.InspectOptions{Width: c.size.W, Height: c.size.H, ShadowRes: c.shadow, Nodes: nodes}
		var t time.Duration
		if in.clip != nil {
			if t, err = c.poseTime(in.clip); err != nil {
				return err
			}
			doc.Scene.Frame, doc.Scene.Time = c.frame, t.Seconds()
			// Sweep poses every frame and puts the scene back, so the pose to inspect comes after it.
			analysis, sds := anim.Sweep(in.clip, tracked)
			doc.Diagnostics = append(doc.Diagnostics, sds...)
			doc.Animation = analysis
			doc.Tracks = roundTracks(analysis.Tracks)
			doc.TrackStats = computeTrackStats(analysis.Tracks, analysis.FPS, analysis.Loop)
			in.clip.Pose(t)
			opts.AnimatedBy = in.clip.AnimatedBy
			opts.Camera, opts.CameraTrack = cutsceneCamera(in.clip, t)
		}
		if camOpts.view != "" || camOpts.orbitSet || camOpts.camPosSet || camOpts.lookAtSet || camOpts.focalLength > 0 {
			if vcam, trk, ok := resolveCamera(in.sc, in.clip, nil, t, float32(c.size.W)/float32(c.size.H), camOpts); ok {
				opts.Camera = vcam
				if trk != "" {
					opts.CameraTrack = trk
				} else if camOpts.view != "" {
					opts.CameraTrack = camOpts.view
				}
			}
		}
		rep, ids := scene.Inspect(in.sc, opts)
		doc.Diagnostics = append(doc.Diagnostics, in.poseFindings(ids)...)
		doc.Scene.Counts, doc.Scene.WorldBounds, doc.Scene.Asset = &rep.Counts, rep.WorldBounds, scene.MeasureAsset(in.sc)
		doc.Camera, doc.Nodes, doc.Lights, doc.Islands, doc.Lightmaps = rep.Camera, rep.Nodes, rep.Lights, rep.Islands, rep.Lightmaps
		if len(pickPts) > 0 {
			cam := opts.Camera
			if cam == nil {
				cam, _ = in.sc.Built.ActiveCamera(float32(c.size.W) / float32(c.size.H))
			}
			if cam == nil {
				doc.Diagnostics = append(doc.Diagnostics, noCameraDiag(scenePath))
			} else {
				doc.Picks = scene.PickPixels(in.sc, cam, c.size.W, c.size.H, pickPts)
			}
		}
		if err := runSpatialInspect(&doc, in.sc, sf, plane, measureA, measureB); err != nil {
			return err
		}
		if topology {
			doc.Topology = scene.AnalyzeTopology(in.sc)
		}
		if ps != nil {
			run, err := runPrint(in.sc, ps)
			if err != nil {
				return err
			}
			doc.Print = run.info
		}
		if featuresOn {
			doc.Features = featuresOf(in.sc, "m", 1)
		}
		if skins {
			doc.Skins = scene.Skins(in.sc)
		}
		if doRender && rep.Camera != nil {
			if err := renderOnce(&doc, in, c, opts.Camera, scenePath, t); err != nil {
				return err
			}
		}
		diag.Sort(doc.Diagnostics)
		return a.finishReport(c.json, &doc, &doc.result, func(w io.Writer) { writeInspectSummary(w, &doc) })
	}
}

// renderOnce renders the scene's current pose, at t of the cutscene when there is one, for kiln inspect -render and records the stats and which nodes survived culling.
func renderOnce(doc *inspectResult, in *renderInputs, c *common, overrideCam *scene3d.Camera, scenePath string, t time.Duration) error {
	sess, err := render.NewSession(in.sc.Built, withParticles(c.renderOptions(), in.clip))
	if err != nil {
		return err
	}
	info := sess.DeviceInfo()
	cam := overrideCam
	if cam == nil {
		var ok bool
		cam, _, ok = frameCamera(in.clip, t, sess)
		if !ok {
			return errors.Join(errors.New("the scene has no camera"), sess.Close())
		}
	}
	img, st, ferr := sess.Frame(cam)
	if ferr != nil && !errors.Is(ferr, render.ErrEmptyRender) {
		return errors.Join(ferr, sess.Close())
	}
	for i := range doc.Nodes {
		v := sess.Visible(doc.Nodes[i].ID)
		doc.Nodes[i].VisibleAfterRender = &v
	}
	if err := sess.Close(); err != nil {
		return err
	}
	if ferr != nil {
		doc.Diagnostics = append(doc.Diagnostics, emptyRenderDiag(scenePath, nil, st))
	}
	doc.Render = &inspectRender{
		Width: c.size.W, Height: c.size.H, SS: c.ss, MSAA: st.MSAA, FXAA: st.FXAA, FogShadowSamples: st.FogShadowSamples,
		PixelSHA256: render.PixelHash(img), MS: st.Elapsed.Milliseconds(),
		deviceDoc:   deviceDocOf(info),
		renderStats: *statsOf(st),
	}
	return nil
}

func defineCheck(a *app, fs *flag.FlagSet) func(args []string) error {
	c := addCommon(fs, false, false)
	var (
		budgetPreset string
		limits       scene.BudgetOptions
	)
	fs.StringVar(&budgetPreset, "budget", "", "game-asset budget `preset`: mobile (5k tris, 10k verts, 2 mats, 8 draw calls, 64 bones, 1024 texels, 4 MiB textures), desktop (30k, 60k, 8, 32, 128, 2048, 32 MiB) or hero (100k, 200k, 16, 64, 256, 4096, 128 MiB); each also requires UVs and checks -pbr-ranges")
	fs.IntVar(&limits.MaxTriangles, "max-tris", 0, "fail if visible triangle count exceeds `N` (overrides -budget)")
	fs.IntVar(&limits.MaxVertices, "max-verts", 0, "fail if visible vertex count, after UV and normal seams split vertices, exceeds `N` (overrides -budget)")
	fs.IntVar(&limits.MaxMaterials, "max-materials", 0, "fail if distinct material count exceeds `N` (overrides -budget)")
	fs.IntVar(&limits.MaxDrawCalls, "max-draw-calls", 0, "fail if visible mesh parts, one draw call each, exceed `N` (overrides -budget)")
	fs.IntVar(&limits.MaxBones, "max-bones", 0, "fail if total skin bone count exceeds `N` (overrides -budget)")
	fs.IntVar(&limits.MaxTextureSize, "max-texture-size", 0, "fail if a texture's longer side exceeds `texels` (overrides -budget)")
	fs.Float64Var(&limits.MaxTextureMB, "max-texture-mb", 0, "fail if the textures' estimated GPU memory, block-compressed (BC7 or ASTC 4x4, a byte per texel) with full mip chains, exceeds `MiB` (overrides -budget)")
	fs.Float64Var(&limits.MaxTexelSpread, "max-texel-spread", 0, "fail if the highest texel density of a textured part is more than `ratio` times the lowest")
	fs.BoolVar(&limits.RequireUV, "require-uv", false, "fail if any visible mesh part lacks UV coordinates")
	fs.BoolVar(&limits.RequireWatertight, "require-watertight", false, "fail if any visible mesh is non-watertight or has inverted winding")
	fs.BoolVar(&limits.RequireGrounded, "require-grounded", false, "fail if asset bottom minY deviates from y=0 by more than 0.01 m")
	fs.BoolVar(&limits.PBRRanges, "pbr-ranges", false, "warn on materials whose mean base colour is outside the PBR albedo range (sRGB 30 to 240) or whose metalness is mostly neither 0 nor 1")
	var animContacts bool
	var animGround, animPlatform string
	fs.StringVar(&animPlatform, "anim-platform", "", "with -anim-contacts, measure sliding and penetration relative to a moving rigid mesh by object ID")
	fs.StringVar(&animGround, "anim-ground", "", "with -anim-contacts, measure foot sliding and penetration against the upper surface of a static scene mesh by object ID")
	fs.BoolVar(&animContacts, "anim-contacts", false, "with -anim, pose every frame and warn on objects that intersect though apart at rest, dip under y=0, slide while planted on it, or jump between frames, and on skin that collapses around a twisted joint or passes through itself, and on cloth3d folds that cross themselves at simulation ticks between or on output frames")
	var colliderTol float64
	fs.Float64Var(&colliderTol, "collider-tolerance", 0, "how far, in `metres`, a model's collision node may reach past its visual mesh before a collider-overshoots warning (0: 5% of the model's longest side)")
	var sf spatialFlags
	sf.defineCheck(fs)
	var pf printFlags
	pf.define(fs, &sf)
	checkOne := func(a *app, path string) error {
		if animPlatform != "" && animGround != "" {
			return usagef("choose either -anim-platform or -anim-ground")
		}
		if (animGround != "" || animPlatform != "") && (!animContacts || c.anim == "" || isModelFile(path) || scene.IsScene2DFile(path) || anim.IsGraphFile(path)) {
			return usagef("-anim-ground or -anim-platform needs a 3D scene, -anim and -anim-contacts")
		}
		if err := requireModelVars(sf.vars, path); err != nil {
			return err
		}
		if sf.palette != "" && !isCADFile(path) && !isSculptFile(path) && !isAssemblyFile(path) {
			return usagef("-palette checks the colours of a *.cad.yaml, *.sculpt.yaml or *.assembly.yaml file, and %s is not one; check a *.texture.yaml with kiln texture -palette", path)
		}
		if scene.IsScene2DFile(path) {
			return check2D(a, fs, c, path)
		}
		if anim.IsGraphFile(path) {
			return checkGraph(a, fs, c, path)
		}
		if _, err := sf.validate(); err != nil {
			return err
		}
		ps, err := pf.resolve(fs, &sf)
		if err != nil {
			return err
		}
		if math.IsNaN(colliderTol) || math.IsInf(colliderTol, 0) || colliderTol < 0 {
			return usagef("-collider-tolerance must be a non-negative number of metres, got %v", colliderTol)
		}
		if limits.Invalid() {
			return usagef("budget limits (-max-tris, -max-verts, -max-materials, -max-draw-calls, -max-bones, -max-texture-size, -max-texture-mb, -max-texel-spread) must be non-negative")
		}
		var bOpts scene.BudgetOptions
		if strings.TrimSpace(budgetPreset) != "" {
			var berr error
			bOpts, berr = scene.BudgetPreset(strings.ToLower(strings.TrimSpace(budgetPreset)))
			if berr != nil {
				return usagef("-budget: %v", berr)
			}
		}
		bOpts = bOpts.Merge(limits)
		// Share internal/author.Check with pkg/kiln.Check for everything not requiring CLI-only flags (-print, -anim-contacts, or model -budget).
		if !animContacts && ps == nil && (!bOpts.Active() || !isModelFile(path)) {
			if isModelFile(path) {
				if err := rejectSceneFlags(fs, path); err != nil {
					return err
				}
			}
			res, err := author.Check(context.Background(), path, author.CheckOptions{
				Camera:            c.camera,
				Width:             c.size.W,
				Height:            c.size.H,
				ShadowRes:         c.shadow,
				Anim:              c.anim,
				FPS:               c.fps,
				Loop:              c.loop,
				Params:            sf.vars.params,
				Seed:              sf.vars.seed.ptr(),
				MinClearance:      sf.minClearance,
				MinWall:           sf.minWall,
				Palette:           sf.palette,
				ColliderTolerance: colliderTol,
				Budget:            bOpts,
			})
			if err != nil {
				if ue, ok := errors.AsType[*author.UsageError](err); ok {
					return usagef("%s", ue.Msg)
				}
				return err
			}
			doc := checkResult{
				result:    result{Version: jsonVersion, Command: "check", Diagnostics: res.Diagnostics},
				Scene:     path,
				Anim:      c.anim,
				Collision: res.Collision,
			}
			return a.finishReport(c.json, &doc, &doc.result, func(w io.Writer) { writeCollisionSummary(w, doc.Collision) })
		}
		if isModelFile(path) {
			return checkModel(a, fs, c, path, sf, ps, bOpts, colliderTol)
		}
		if animContacts && c.anim == "" {
			return usagef("-anim-contacts needs -anim, the cutscene to sweep")
		}
		scenePath := path
		in, err := loadRenderInputs(scenePath, c)
		if err != nil {
			return err
		}
		doc := checkResult{result: result{Version: jsonVersion, Command: "check", BuildCache: in.buildCache, Diagnostics: in.ds}, Scene: scenePath, Anim: c.anim}
		if in.sc.Built != nil {
			opts := scene.InspectOptions{Width: c.size.W, Height: c.size.H, ShadowRes: c.shadow}
			if in.clip != nil {
				_, sds := anim.Sweep(in.clip, nil)
				doc.Diagnostics = append(doc.Diagnostics, sds...)
				if animContacts {
					info, cds, err := animContactFindings(in.clip, in.sc, animGround, animPlatform)
					if err != nil {
						return err
					}
					doc.AnimContacts = info
					doc.Diagnostics = append(doc.Diagnostics, cds...)
				}
				// The framing checks look at the first frame, through the camera it renders through.
				in.clip.Pose(0)
				opts.Camera, opts.CameraTrack = cutsceneCamera(in.clip, 0)
			}
			_, ids := scene.Inspect(in.sc, opts)
			doc.Diagnostics = append(doc.Diagnostics, in.poseFindings(ids)...)
			if bOpts.Active() {
				doc.Diagnostics = append(doc.Diagnostics, scene.CheckBudget(in.sc, bOpts)...)
			}
			ds, info, err := modelFindings(scenePath, in.sc, sceneLocator(in.sc), sf, ps)
			if err != nil {
				return err
			}
			doc.Diagnostics, doc.Print = append(doc.Diagnostics, ds...), info
			cds, cr := colliderFindings(scenePath, in.sc, colliderTol)
			doc.Diagnostics, doc.Collision = append(doc.Diagnostics, cds...), cr
			diag.Sort(doc.Diagnostics)
		}
		return a.finishReport(c.json, &doc, &doc.result, func(w io.Writer) { writeCollisionSummary(w, doc.Collision) })
	}
	return func(args []string) error {
		if err := c.validate(fs); err != nil {
			return err
		}
		files, many, err := checkFiles(args)
		if err != nil {
			return err
		}
		if !many {
			return checkOne(a, files[0])
		}
		return checkMany(a, c, files, checkOne)
	}
}

// finishReport ends inspect and check: with -json it writes doc, whose embedded result is r, as finish does; without it, it writes summary (when set) and then every diagnostic, one line each, to stdout, since the findings are the command's output. r.Error goes to stderr either way. It returns errReported when any diagnostic is an error or r.Error is set.
func (a *app) finishReport(asJSON bool, doc any, r *result, summary func(io.Writer)) error {
	if asJSON {
		return a.finish(true, doc, r)
	}
	if r.Diagnostics == nil {
		r.Diagnostics = []diag.Diagnostic{}
	}
	failed := diag.HasErrors(r.Diagnostics) || r.Error != ""
	r.OK = !failed
	if summary != nil {
		summary(a.stdout)
	}
	for _, d := range r.Diagnostics {
		fmt.Fprintln(a.stdout, d.String())
	}
	if r.Error != "" {
		fmt.Fprintf(a.stderr, "kiln %s: %s\n", r.Command, r.Error)
	}
	if failed {
		return errReported
	}
	return nil
}

// writeInspectSummary writes the text form of an inspect report: a few lines of facts before the diagnostics.
func writeInspectSummary(w io.Writer, doc *inspectResult) {
	if n := doc.Scene.Counts; n != nil {
		fmt.Fprintf(w, "scene: %d objects, %d drawables, %d triangles, %d lights, %d cameras", n.Objects, n.Drawables, n.Triangles, n.Lights, n.Cameras)
		if n.Emitters > 0 {
			fmt.Fprintf(w, ", %d particles3d emitters", n.Emitters)
		}
		fmt.Fprintln(w)
	}
	if b := doc.Scene.WorldBounds; b != nil {
		fmt.Fprintf(w, "bounds: %s to %s\n", fmtVec(b.Min), fmtVec(b.Max))
	}
	if as := doc.Scene.Asset; as != nil {
		fmt.Fprintf(w, "asset: %d triangles, %d vertices, %d materials, %d draw calls, %d bones, %d morphs, %d textures", as.Triangles, as.Vertices, as.Materials, as.DrawCalls, as.Bones, as.Morphs, len(as.Textures))
		if len(as.Textures) > 0 {
			fmt.Fprintf(w, " (%.1f MiB block-compressed, %.1f MiB RGBA8)", float64(as.CompressedTextureBytes)/(1<<20), float64(as.TextureBytes)/(1<<20))
		}
		if as.TexelSpread > 0 {
			fmt.Fprintf(w, ", texel density spread %gx", as.TexelSpread)
		}
		fmt.Fprintln(w)
		for _, t := range as.Textures {
			fmt.Fprintf(w, "  texture %s: %dx%d %s\n", t.Name, t.Width, t.Height, strings.Join(t.Slots, ", "))
		}
	}
	if cam := doc.Camera; cam != nil {
		fmt.Fprintf(w, "camera: %s at %s looking %s\n", cam.Object, fmtVec(cam.Position), fmtVec(cam.Forward))
	}
	for _, l := range doc.Lights {
		line := fmt.Sprintf("light: %s %s", l.ID, l.Kind)
		if l.ShadowActive {
			line += fmt.Sprintf(", shadow map %d px", l.ShadowMapPx)
			if l.ShadowTexelWorld > 0 {
				line += fmt.Sprintf(" at %g m per texel", l.ShadowTexelWorld)
			}
		}
		fmt.Fprintln(w, line)
	}
	if doc.Scene.Counts != nil {
		floating := 0
		for _, is := range doc.Islands {
			if !is.Grounded {
				floating++
			}
		}
		fmt.Fprintf(w, "islands: %d, %d not grounded\n", len(doc.Islands), floating)
	}
	if lm := doc.Lightmaps; lm != nil {
		fmt.Fprintf(w, "lightmaps: %d atlas(es), %d object(s), probe grid %v\n", lm.Atlases, len(lm.LightmappedObjects), lm.ProbeGrid)
	}
	for _, sk := range doc.Skins {
		fmt.Fprintf(w, "skin %s %q: %d joints, %d parts, %d vertices, up to %d influences per vertex, %d invalid weights, %d with influences past the fourth dropped\n", sk.Object, sk.Name, len(sk.Joints), sk.Parts, sk.Vertices, sk.MaxInfluences, sk.Weights.Invalid+sk.Weights.LengthMismatch, sk.Weights.Dropped)
		for _, j := range sk.Joints {
			fmt.Fprintf(w, "  joint %d %s: parent %d, rest %s, %d vertices, weight share %g\n", j.Index, j.ID, j.Parent, fmtVec(j.RestPos), j.Vertices, j.WeightShare)
		}
	}
	for _, p := range doc.Picks {
		if p.Hit {
			fmt.Fprintf(w, "pick (%d,%d): %s at %s normal %s (dist %g m)\n", p.X, p.Y, p.Object, fmtVec(*p.Pos), fmtVec(*p.Normal), p.Distance)
		} else {
			fmt.Fprintf(w, "pick (%d,%d): miss\n", p.X, p.Y)
		}
	}
	if m := doc.Measure; m != nil {
		switch {
		case m.Intersecting && m.Penetration > 0:
			fmt.Fprintf(w, "measure %s -> %s: 0 m (intersecting, %g m deep, at %s)\n", m.A, m.B, m.Penetration, fmtVec(m.PointA))
		case m.Intersecting:
			fmt.Fprintf(w, "measure %s -> %s: 0 m (intersecting, at %s)\n", m.A, m.B, fmtVec(m.PointA))
		default:
			fmt.Fprintf(w, "measure %s -> %s: %g m (touching %v, delta %s)\n", m.A, m.B, m.Distance, m.Touching, fmtVec(m.Delta))
		}
	}
	for _, id := range sortedKeys(doc.Topology) {
		tp := doc.Topology[id]
		fmt.Fprintf(w, "topology %s: area %g m2, vol %g m3, boundary %d, non-manifold %d, watertight %v, inverted %v, shells %d\n",
			id, tp.SurfaceArea, tp.Volume, tp.BoundaryEdges, tp.NonManifoldEdges, tp.Watertight, tp.InvertedWinding, tp.Shells)
		for k, sh := range tp.ShellList {
			fmt.Fprintf(w, "  shell %d: %d triangles, bounds %s..%s, centroid %s\n", k, sh.Triangles, fmtVec(sh.Bounds.Min), fmtVec(sh.Bounds.Max), fmtVec(sh.Centroid))
		}
	}
	writeSpatialSummary(w, doc)
	writePrintSummary(w, doc.Print)
	writeFeaturesSummary(w, doc.Features)
	if an := doc.Animation; an != nil {
		fmt.Fprintf(w, "animation: %g s, %d frames at %d fps, loop %v\n", an.Length, an.Frames, an.FPS, an.Loop)
	}
	for _, id := range sortedKeys(doc.Tracks) {
		pts := doc.Tracks[id]
		if len(pts) > 0 {
			fmt.Fprintf(w, "track %s: frame 1 %s, frame %d %s\n", id, fmtVec(pts[0]), len(pts), fmtVec(pts[len(pts)-1]))
		}
	}
	if r := doc.Render; r != nil {
		fmt.Fprintf(w, "render: %dx%d ss %d, %d of %d items visible, %d triangles, %d ms\n", r.Width, r.Height, r.SS, r.VisibleItems, r.TotalItems, r.Triangles, r.MS)
	}
}

// cutsceneCamera returns the cutscene camera the pose at t is seen through and its track's label, or nil when the scene's camera is.
func cutsceneCamera(clip *anim.Clip, t time.Duration) (*scene3d.Camera, string) {
	if cam, ok := clip.Camera(t); ok {
		return cam, clip.CameraTrack(t)
	}
	return nil, ""
}

// parseIDs splits a comma-separated list of object ids, dropping blanks and repeats.
func parseIDs(s string) ([]string, error) {
	var ids []string
	for part := range strings.SplitSeq(s, ",") {
		id := strings.TrimSpace(part)
		if id == "" {
			continue
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if s != "" && len(ids) == 0 {
		return nil, usagef("-track %q names no object", s)
	}
	return ids, nil
}

// roundTracks rounds every tracked position to 4 decimals, as every float of the inspect report is.
func roundTracks(tracks map[string][][3]float32) map[string][]scene.Vec {
	if len(tracks) == 0 {
		return nil
	}
	out := make(map[string][]scene.Vec, len(tracks))
	for id, pts := range tracks {
		v := make([]scene.Vec, len(pts))
		for i, p := range pts {
			for k := range p {
				v[i][k] = round4(p[k])
			}
		}
		out[id] = v
	}
	return out
}

func round4(v float32) float64 {
	r := math.Round(float64(v)*1e4) / 1e4
	if r == 0 {
		return 0
	}
	return r
}

func fmtVec(v scene.Vec) string {
	return fmt.Sprintf("[%g, %g, %g]", v[0], v[1], v[2])
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func parsePickPoints(s string, w, h int) ([][2]int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	var pts [][2]int
	for _, tok := range strings.Split(s, ";") {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		xy := strings.Split(tok, ",")
		if len(xy) != 2 {
			return nil, usagef("-pick expects x,y[;x2,y2...], got %q", s)
		}
		x, err1 := strconv.Atoi(strings.TrimSpace(xy[0]))
		y, err2 := strconv.Atoi(strings.TrimSpace(xy[1]))
		if err1 != nil || err2 != nil || x < 0 || x >= w || y < 0 || y >= h {
			return nil, usagef("-pick pixel %q must be integers inside %dx%d", tok, w, h)
		}
		pts = append(pts, [2]int{x, y})
	}
	if len(pts) == 0 {
		return nil, usagef("-pick %q names no pixel", s)
	}
	return pts, nil
}

func parseMeasurePair(s string) (string, string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", "", nil
	}
	parts := strings.Split(s, ",")
	if len(parts) != 2 {
		return "", "", usagef("-measure expects two object ids idA,idB, got %q", s)
	}
	a, b := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
	if a == "" || b == "" {
		return "", "", usagef("-measure expects two non-empty object ids idA,idB, got %q", s)
	}
	return a, b, nil
}

func computeTrackStats(tracks map[string][][3]float32, fps int, loop bool) map[string]trackStatsInfo {
	if len(tracks) == 0 || fps <= 0 {
		return nil
	}
	out := make(map[string]trackStatsInfo, len(tracks))
	for id, pts := range tracks {
		var total, maxStep float64
		peakFrame := 0
		stepDist := func(a, b [3]float32) float64 {
			dx := float64(b[0] - a[0])
			dy := float64(b[1] - a[1])
			dz := float64(b[2] - a[2])
			return math.Sqrt(dx*dx + dy*dy + dz*dz)
		}
		for i := 1; i < len(pts); i++ {
			d := stepDist(pts[i-1], pts[i])
			total += d
			if d > maxStep {
				maxStep = d
				peakFrame = i + 1
			}
		}
		if loop && len(pts) >= 2 {
			d := stepDist(pts[len(pts)-1], pts[0])
			total += d
			if d > maxStep {
				maxStep = d
				peakFrame = 1
			}
		}
		var startV, endV, netV scene.Vec
		var planar, loopGap float64
		if len(pts) > 0 {
			p0, pN := pts[0], pts[len(pts)-1]
			startV = scene.Vec{round4(p0[0]), round4(p0[1]), round4(p0[2])}
			endV = scene.Vec{round4(pN[0]), round4(pN[1]), round4(pN[2])}
			dx, dy, dz := float64(pN[0]-p0[0]), float64(pN[1]-p0[1]), float64(pN[2]-p0[2])
			netV = scene.Vec{round4(float32(dx)), round4(float32(dy)), round4(float32(dz))}
			planar = math.Hypot(dx, dz)
			loopGap = math.Sqrt(dx*dx + dy*dy + dz*dz)
		}
		out[id] = trackStatsInfo{
			StartPos:       startV,
			EndPos:         endV,
			NetDelta:       netV,
			PlanarDistance: round4(float32(planar)),
			LoopGap:        round4(float32(loopGap)),
			TotalDistance:  round4(float32(total)),
			MaxStep:        round4(float32(maxStep)),
			MaxSpeed:       round4(float32(maxStep * float64(fps))),
			PeakFrame:      peakFrame,
		}
	}
	return out
}
