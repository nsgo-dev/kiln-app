package cli

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d/lightbake"
	"github.com/nsgo-dev/game/pkg/scene3d"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/anim"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/media"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/render"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

const (
	rendererRaster    = "raster"
	rendererPathtrace = "pathtrace"
)

// outputFlags holds the render-output flags shared by kiln render and kiln frames (but not check or inspect).
type outputFlags struct {
	// seedModel is whether -seed also seeds the sculpt or assembly input (kiln render), so the raster renderer takes it too.
	seedModel      bool
	transparent    bool
	format         string
	shading        string
	renderer       string
	spp            int
	bounces        int
	seed           uint64
	probes         string
	motionBlur     int
	shutter        float64
	panorama       string
	motionPath     string
	motionPathIDs  []string
	regionStr      string
	region         image.Rectangle
	depthRangeStr  string
	depthNear      float32
	depthFar       float32
	passesStr      string
	passes         []string
	wireframe      bool
	wireframeColor string
	wireColor      color.RGBA
	view           string
	frameObject    string
	exposureEV     float64
	exposureSet    bool
	tonemap        string
	gamma          float64
	grid           bool
	bounds         bool
	guides         bool
	stamp          bool
	skeleton       bool
	gizmos         bool
	colliders      bool
	isolateStr     string
	hideStr        string
	isolateIDs     []string
	hideIDs        []string
	stereo         string
	ipd            float64
	convergence    float64
	studio         bool
	orbitStr       string
	orbitSet       bool
	orbitAz        float32
	orbitEl        float32
	orbitDist      float32
	camPosStr      string
	camPosSet      bool
	camPos         math3d.Vec3
	lookAtStr      string
	lookAtSet      bool
	lookAt         math3d.Vec3
	focalLength    float64
	matcap         string
	denoise        bool
	bgColorStr     string
	bgColorSet     bool
	bgColor        color.RGBA
	bgImagePath    string
	bgImg          image.Image
	fast           bool
}

func addOutputFlags(fs *flag.FlagSet) *outputFlags {
	o := &outputFlags{
		format:     render.FormatPNG,
		shading:    render.ShadingLit,
		renderer:   rendererRaster,
		spp:        64,
		bounces:    3,
		seed:       1,
		probes:     "auto",
		motionBlur: 1,
		shutter:    render.DefaultShutter,
		wireColor:  render.DefaultWireframeColor,
		ipd:        render.DefaultIPD,
	}
	fs.BoolVar(&o.transparent, "transparent", false, "write the background as alpha 0 while preserving lighting; pathtrace renders two passes and requires PNG and a solid sky or inactive sky IBL")
	fs.StringVar(&o.bgColorStr, "bg-color", "", "composite the render (with sky IBL preserved) over a solid `#rrggbb` backdrop colour; excludes -transparent and -bg-image")
	fs.StringVar(&o.bgImagePath, "bg-image", "", "composite the render (with sky IBL preserved) over a resized PNG/JPEG backplate `file`; excludes -transparent and -bg-color")
	fs.StringVar(&o.format, "format", render.FormatPNG, "output image `format`: png (8-bit sRGB), png16 (16-bit tone-mapped PNG), hdr (linear Radiance .hdr) or exr (linear half-float OpenEXR .exr)")
	fs.StringVar(&o.shading, "shading", render.ShadingLit, "shading `mode`: lit, clay, unlit, depth, normal, id, face-orientation, uv (UV checker), matcap, ao or weights (skin weights, a colour per joint)")
	fs.StringVar(&o.matcap, "matcap", "", "MatCap `preset` for -shading matcap: clay (default), pearl, chrome or normal")
	fs.BoolVar(&o.fast, "fast", false, "use the multi-core CPU fast high-poly preview rasterizer instead of the full software GPU pipeline (supports lit, clay, matcap, normal, silhouette, unlit and depth shading)")
	fs.StringVar(&o.renderer, "renderer", rendererRaster, "renderer `backend`: raster (software GPU) or pathtrace (offline CPU path tracer; without anisotropy or depth of field)")
	fs.IntVar(&o.spp, "spp", 64, fmt.Sprintf("path tracer samples per pixel `N` (1-%d; needs -renderer pathtrace)", lightbake.MaxCameraSamples))
	fs.IntVar(&o.bounces, "bounces", 3, fmt.Sprintf("path tracer indirect bounces `N` (0-%d; needs -renderer pathtrace)", lightbake.MaxCameraBounces))
	fs.Uint64Var(&o.seed, "seed", 1, "path tracer deterministic random `seed` (positive; needs -renderer pathtrace)")
	fs.BoolVar(&o.denoise, "denoise", false, "apply a deterministic edge-stopping A-Trous wavelet denoiser guided by geometry buffers (needs -renderer pathtrace)")
	fs.StringVar(&o.probes, "probes", "auto", "unbaked reflectionProbe and lightProbeGrid `mode`: auto (bake at authored pose, cached by scene hash) or off")
	fs.IntVar(&o.motionBlur, "motion-blur", 1, fmt.Sprintf("sub-frame motion-blur samples `N` per frame (1-%d, 1 disables motion blur; needs -anim). CPU time grows linearly with N; small frames render up to 4 sub-frames in parallel, so their wall-clock time grows more slowly", render.MaxMotionBlurSamples))
	fs.Float64Var(&o.shutter, "shutter", render.DefaultShutter, "shutter open fraction `F` of one frame interval (0 < F <= 1; needs -anim)")
	fs.StringVar(&o.panorama, "panorama", "", "panoramic projection `mode`: equirect renders a 360x180 equirectangular image from 6 cube faces of ceil(W/pi) px (needs 2:1 -size)")
	fs.StringVar(&o.motionPath, "motion-path", "", "comma-separated object `ids` whose animated world-space path is drawn over the rendered image (needs -anim)")
	fs.StringVar(&o.regionStr, "region", "", "crop render to sub-rectangle `X,Y,W,H` in output pixels (0 <= X,Y; W,H > 0; inside -size), matching full-frame projection and shadows")
	fs.StringVar(&o.depthRangeStr, "depth-range", "", "linear view-depth range `near,far` (0 < near < far) for -shading depth")
	fs.StringVar(&o.passesStr, "passes", "", "comma-separated AOV `passes` to write in one run (beauty, unlit, depth, normal, id, ao, or all); writes <out>.<pass>.png or packs all passes as named channels into one file when -format exr, and records idMap when id is included")
	fs.BoolVar(&o.wireframe, "wireframe", false, "overlay depth-tested 1 px triangle edges on top of the output image (independent of -ss)")
	fs.StringVar(&o.wireframeColor, "wireframe-color", "", "hex `#rrggbb` colour for -wireframe edges (default #141820; needs -wireframe)")
	fs.BoolVar(&o.grid, "grid", false, "overlay a depth-tested 1 m floor grid on y=0 with RGB world origin axes (X red, Y green, Z blue)")
	fs.BoolVar(&o.bounds, "bounds", false, "overlay world-space AABB wireframes around every visible drawable object")
	fs.BoolVar(&o.guides, "guides", false, "overlay composition guides: rule-of-thirds lines, center crosshair, and action/title safe frames")
	fs.BoolVar(&o.stamp, "stamp", false, "burn a metadata strip (scene, size, frame/time, camera, shading) into the bottom of the frame")
	fs.BoolVar(&o.skeleton, "skeleton", false, "overlay X-ray armature bones and joint diamonds for skinned rigs (or parent-child rig links)")
	fs.BoolVar(&o.gizmos, "gizmos", false, "overlay wireframe gizmos for scene lights (sun/point/spot/area) and non-active cameras")
	fs.BoolVar(&o.colliders, "colliders", false, "overlay the colliders NSGo Game builds from the models' collision nodes (-col, -colonly, -boxcolonly and the like, as kiln mesh -collision writes), green for solid ones and amber for triggers, darker where the model hides them")
	fs.StringVar(&o.view, "view", "", "standard Blender-style viewpoint `preset` auto-framed to the scene (or -frame-object): front, back, right, left, top, bottom (orthographic) or iso (3/4 perspective); excludes -camera")
	fs.StringVar(&o.frameObject, "frame-object", "", "auto-frame the camera tightly around object `id` and its descendants (like Blender Numpad .)")
	fs.Float64Var(&o.exposureEV, "exposure", 0, "color management exposure compensation in stops `EV` (overrides scene exposure; 0 EV = 1.0x, +1 EV = 2.0x)")
	fs.StringVar(&o.tonemap, "tonemap", "", "color management view transform `curve`: none, reinhard, aces, neutral, agx or falsecolor (exposure heatmap)")
	fs.Float64Var(&o.gamma, "gamma", 0, "display `gamma` override (positive, e.g. 2.2; 0 uses exact sRGB OETF or scene value)")
	fs.StringVar(&o.isolateStr, "isolate", "", "comma-separated object `ids` to isolate (render only these objects and descendants, keeping lights and cameras)")
	fs.StringVar(&o.hideStr, "hide", "", "comma-separated object `ids` (and descendants) to hide from rendering")
	fs.StringVar(&o.stereo, "stereo", "", "stereoscopic 3D `mode`: sbs (side-by-side 2WxH), tb (top-bottom Wx2H) or anaglyph (red-cyan WxH)")
	fs.Float64Var(&o.ipd, "ipd", render.DefaultIPD, "interocular distance in `metres` between left and right stereo cameras (default 0.065; needs -stereo)")
	fs.Float64Var(&o.convergence, "convergence", 0, "stereo convergence distance in `metres` (0 keeps parallel eyes; needs -stereo)")
	fs.BoolVar(&o.studio, "studio", false, "override scene lighting with a calibrated 3-point studio lookdev rig (warm key, cool fill, back rim) and neutral backdrop")
	fs.StringVar(&o.orbitStr, "orbit", "", "free orbit camera `az,el[,dist]` in degrees (azimuth 0=+Z, elevation -89..89, optional radius metres) circling -look-at, else the centre of the scene or -frame-object, with the scene camera's field of view (40 degrees without one) unless -focal-length; excludes -camera and -view")
	fs.StringVar(&o.camPosStr, "cam-pos", "", "free camera world position `x,y,z` in metres aimed at -look-at or the scene center, with the scene camera's field of view (40 degrees without one) unless -focal-length; excludes -camera, -view and -orbit")
	fs.StringVar(&o.lookAtStr, "look-at", "", "aim the camera at world point `x,y,z` in metres; -orbit circles it")
	fs.Float64Var(&o.focalLength, "focal-length", 0, "override perspective camera lens focal length in `mm` (35mm full-frame equivalent, e.g. 24 wide, 50 standard, 85 portrait)")
	return o
}

func (o *outputFlags) validate(fs *flag.FlagSet, c *common) error {
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })

	o.format = strings.ToLower(strings.TrimSpace(o.format))
	if err := render.ValidateFormat(o.format); err != nil {
		return usagef("-%s", err.Error())
	}
	if o.transparent && o.format == render.FormatHDR {
		return usagef("-transparent cannot be used with -format hdr (Radiance HDR has no alpha channel; use png, png16 or exr)")
	}
	o.shading = strings.ToLower(strings.TrimSpace(o.shading))
	if o.fast {
		if err := render.ValidateFastShading(o.shading); err != nil {
			return usagef("-shading with -fast must be lit, clay, matcap, normal, silhouette, unlit or depth, got %q", o.shading)
		}
	} else if _, err := render.ParseShading(o.shading); err != nil {
		return usagef("-shading must be lit, clay, unlit, depth, normal, id, face-orientation, uv, matcap, ao or weights, got %q", o.shading)
	}
	o.matcap = strings.ToLower(strings.TrimSpace(o.matcap))
	if o.matcap != "" {
		if o.shading != render.ShadingMatcap {
			return usagef("-matcap needs -shading matcap")
		}
		if err := render.ValidateMatcap(o.matcap); err != nil {
			return usagef("-%v", err)
		}
	}
	o.renderer = strings.ToLower(strings.TrimSpace(o.renderer))
	if o.fast {
		if o.renderer == rendererPathtrace {
			return usagef("-fast cannot be used with -renderer pathtrace")
		}
		if o.format != render.FormatPNG {
			return usagef("-fast requires -format png, got %q", o.format)
		}
		for _, name := range []string{"passes", "panorama", "stereo"} {
			if set[name] {
				return usagef("-%s cannot be used with -fast", name)
			}
		}
		if o.motionBlur > 1 {
			return usagef("-motion-blur cannot be used with -fast")
		}
	}
	switch o.renderer {
	case rendererRaster:
		for _, name := range []string{"spp", "bounces", "seed", "denoise"} {
			if set[name] && (name != "seed" || !o.seedModel) {
				return usagef("-%s needs -renderer pathtrace", name)
			}
		}
	case rendererPathtrace:
		if o.transparent && o.format != render.FormatPNG {
			return usagef("transparent path tracing requires -format png")
		}
		for _, name := range []string{"msaa", "ss", "fxaa", "shading", "fog-shadow-samples", "bg-color", "bg-image", "panorama", "probes", "depth-range", "passes"} {
			if set[name] {
				return usagef("-%s does not apply to -renderer pathtrace", name)
			}
		}
		if o.format == render.FormatPNG16 {
			return usagef("-format png16 does not apply to -renderer pathtrace (use png, hdr or exr)")
		}
		if o.spp < 1 || o.spp > lightbake.MaxCameraSamples {
			return usagef("-spp must be between 1 and %d, got %d", lightbake.MaxCameraSamples, o.spp)
		}
		if o.bounces < 0 || o.bounces > lightbake.MaxCameraBounces {
			return usagef("-bounces must be between 0 and %d, got %d", lightbake.MaxCameraBounces, o.bounces)
		}
		if o.seed == 0 {
			return usagef("-seed must be positive")
		}
		if c.size.W > lightbake.MaxCameraImageSize || c.size.H > lightbake.MaxCameraImageSize {
			return usagef("-size must be at most %dx%d with -renderer pathtrace, got %s", lightbake.MaxCameraImageSize, lightbake.MaxCameraImageSize, c.size.String())
		}
	default:
		return usagef("-renderer must be %q or %q, got %q", rendererRaster, rendererPathtrace, o.renderer)
	}
	o.probes = strings.ToLower(strings.TrimSpace(o.probes))
	if o.probes != "auto" && o.probes != "off" {
		return usagef("-probes must be auto or off, got %q", o.probes)
	}
	o.panorama = strings.ToLower(strings.TrimSpace(o.panorama))
	if o.panorama != "" && o.panorama != render.PanoramaEquirect {
		return usagef("-panorama must be %q, got %q", render.PanoramaEquirect, o.panorama)
	}
	if o.panorama == render.PanoramaEquirect {
		if c.size.W != 2*c.size.H {
			return usagef("-panorama equirect requires a 2:1 -size (W == 2*H), got %dx%d (for example %dx%d)", c.size.W, c.size.H, 2*c.size.H, c.size.H)
		}
		face := render.PanoramaFaceSize(c.size.W)
		if face*c.ss > maxEdge {
			return usagef("-panorama equirect with -size %s and -ss %d needs %dx%d faces, larger than %dx%d", c.size.String(), c.ss, face*c.ss, face*c.ss, maxEdge, maxEdge)
		}
	}
	if o.motionBlur < 1 || o.motionBlur > render.MaxMotionBlurSamples {
		return usagef("-motion-blur must be between 1 and %d, got %d", render.MaxMotionBlurSamples, o.motionBlur)
	}
	if math.IsNaN(o.shutter) || math.IsInf(o.shutter, 0) || o.shutter <= 0 || o.shutter > 1 {
		return usagef("-shutter must be in (0, 1], got %v", o.shutter)
	}
	if c.anim == "" {
		var bad []string
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "motion-blur" || f.Name == "shutter" {
				bad = append(bad, "-"+f.Name)
			}
		})
		if len(bad) == 1 {
			return usagef("%s needs -anim, the cutscene it blurs", bad[0])
		}
		if len(bad) == 2 {
			return usagef("%s need -anim, the cutscene they blur", strings.Join(bad, " and "))
		}
	}
	ids, err := parseIDs(o.motionPath)
	if err != nil {
		return err
	}
	if len(ids) > 0 && c.anim == "" {
		return usagef("-motion-path needs -anim, whose frames it samples")
	}
	if len(ids) > 0 && o.panorama != "" {
		return usagef("-motion-path cannot be used with -panorama")
	}
	if len(ids) > 0 && render.IsLinearFormat(o.format) {
		return usagef("-motion-path cannot be used with linear HDR -format %s", o.format)
	}
	o.motionPathIDs = ids
	if strings.TrimSpace(o.regionStr) != "" {
		if o.panorama != "" {
			return usagef("-region cannot be used with -panorama")
		}
		rect, err := parseRegion(o.regionStr, c.size.W, c.size.H)
		if err != nil {
			return err
		}
		o.region = rect
	}
	if strings.TrimSpace(o.depthRangeStr) != "" {
		near, far, err := parseDepthRange(o.depthRangeStr)
		if err != nil {
			return err
		}
		o.depthNear, o.depthFar = near, far
	}
	if strings.TrimSpace(o.passesStr) != "" {
		if set["shading"] {
			return usagef("-passes and -shading cannot be used together")
		}
		if o.panorama != "" {
			return usagef("-passes cannot be used with -panorama")
		}
		passes, err := parsePasses(o.passesStr)
		if err != nil {
			return err
		}
		o.passes = passes
	}
	if o.wireframe {
		if o.panorama != "" {
			return usagef("-wireframe cannot be used with -panorama")
		}
		if render.IsLinearFormat(o.format) {
			return usagef("-wireframe cannot be used with linear HDR -format %s", o.format)
		}
	} else if strings.TrimSpace(o.wireframeColor) != "" {
		return usagef("-wireframe-color needs -wireframe")
	}
	if strings.TrimSpace(o.wireframeColor) != "" {
		col, err := parseHexColor(o.wireframeColor)
		if err != nil {
			return err
		}
		o.wireColor = col
	}
	o.view = strings.ToLower(strings.TrimSpace(o.view))
	if o.view != "" {
		if !scene.ValidView(o.view) {
			return usagef("-view must be front, back, right, left, top, bottom or iso, got %q", o.view)
		}
		if c.camera != "" {
			return usagef("-view and -camera cannot be used together")
		}
	}
	if strings.TrimSpace(o.orbitStr) != "" {
		if c.camera != "" {
			return usagef("-orbit and -camera cannot be used together")
		}
		if o.view != "" {
			return usagef("-orbit and -view cannot be used together")
		}
		az, el, dist, err := parseOrbit(o.orbitStr)
		if err != nil {
			return err
		}
		o.orbitSet, o.orbitAz, o.orbitEl, o.orbitDist = true, az, el, dist
	}
	if strings.TrimSpace(o.camPosStr) != "" {
		if c.camera != "" {
			return usagef("-cam-pos and -camera cannot be used together")
		}
		if o.view != "" {
			return usagef("-cam-pos and -view cannot be used together")
		}
		if o.orbitSet {
			return usagef("-cam-pos and -orbit cannot be used together")
		}
		v, err := parseVec3Flag("-cam-pos", o.camPosStr)
		if err != nil {
			return err
		}
		o.camPosSet, o.camPos = true, v
	}
	if strings.TrimSpace(o.lookAtStr) != "" {
		v, err := parseVec3Flag("-look-at", o.lookAtStr)
		if err != nil {
			return err
		}
		o.lookAtSet, o.lookAt = true, v
	}
	if set["focal-length"] && (math.IsNaN(o.focalLength) || math.IsInf(o.focalLength, 0) || o.focalLength < 4 || o.focalLength > 1000) {
		return usagef("-focal-length must be between 4 and 1000 mm, got %v", o.focalLength)
	}
	o.frameObject = strings.TrimSpace(o.frameObject)
	o.exposureSet = set["exposure"]
	if o.exposureSet && (math.IsNaN(o.exposureEV) || math.IsInf(o.exposureEV, 0)) {
		return usagef("-exposure must be a finite EV value, got %v", o.exposureEV)
	}
	o.tonemap = strings.ToLower(strings.TrimSpace(o.tonemap))
	if o.tonemap != "" {
		if _, _, err := render.ParseToneMap(o.tonemap); err != nil {
			return usagef("-%v", err)
		}
	}
	if set["gamma"] && (math.IsNaN(o.gamma) || math.IsInf(o.gamma, 0) || o.gamma <= 0) {
		return usagef("-gamma must be positive, got %v", o.gamma)
	}
	if (o.grid || o.bounds || o.skeleton || o.gizmos || o.colliders) && o.panorama != "" {
		return usagef("-grid, -bounds, -skeleton, -gizmos and -colliders cannot be used with -panorama")
	}
	if (o.grid || o.bounds || o.guides || o.stamp || o.skeleton || o.gizmos || o.colliders) && render.IsLinearFormat(o.format) {
		return usagef("viewport overlays (-grid, -bounds, -guides, -stamp, -skeleton, -gizmos, -colliders) cannot be used with linear HDR -format %s", o.format)
	}
	var verr error
	if o.isolateIDs, verr = parseListFlag("-isolate", o.isolateStr); verr != nil {
		return verr
	}
	if o.hideIDs, verr = parseListFlag("-hide", o.hideStr); verr != nil {
		return verr
	}
	o.stereo = strings.ToLower(strings.TrimSpace(o.stereo))
	if err := render.ValidateStereo(o.stereo); err != nil {
		return usagef("-%v", err)
	}
	if o.stereo == "" {
		if set["ipd"] {
			return usagef("-ipd needs -stereo")
		}
		if set["convergence"] {
			return usagef("-convergence needs -stereo")
		}
	} else {
		if o.panorama != "" {
			return usagef("-stereo cannot be used with -panorama")
		}
		if !o.region.Empty() {
			return usagef("-stereo cannot be used with -region")
		}
		if render.IsLinearFormat(o.format) {
			return usagef("-stereo cannot be used with linear HDR -format %s", o.format)
		}
		if math.IsNaN(o.ipd) || math.IsInf(o.ipd, 0) || o.ipd <= 0 {
			return usagef("-ipd must be positive, got %v", o.ipd)
		}
		if math.IsNaN(o.convergence) || math.IsInf(o.convergence, 0) || o.convergence < 0 {
			return usagef("-convergence must be non-negative, got %v", o.convergence)
		}
	}
	if strings.TrimSpace(o.bgColorStr) != "" {
		if o.transparent {
			return usagef("-bg-color and -transparent cannot be used together")
		}
		if strings.TrimSpace(o.bgImagePath) != "" {
			return usagef("-bg-color and -bg-image cannot be used together")
		}
		if render.IsLinearFormat(o.format) {
			return usagef("-bg-color cannot be used with linear HDR -format %s", o.format)
		}
		col, err := parseNamedHexColor("-bg-color", o.bgColorStr)
		if err != nil {
			return err
		}
		o.bgColorSet, o.bgColor = true, col
	}
	if strings.TrimSpace(o.bgImagePath) != "" {
		if o.transparent {
			return usagef("-bg-image and -transparent cannot be used together")
		}
		if render.IsLinearFormat(o.format) {
			return usagef("-bg-image cannot be used with linear HDR -format %s", o.format)
		}
		bf, err := os.Open(o.bgImagePath)
		if err != nil {
			return usagef("-bg-image: %v", err)
		}
		bgIm, _, derr := image.Decode(bf)
		_ = bf.Close()
		if derr != nil {
			return usagef("-bg-image %q: %v", o.bgImagePath, derr)
		}
		o.bgImg = bgIm
	}
	return nil
}

func parseListFlag(flagName, s string) ([]string, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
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
	if len(ids) == 0 {
		return nil, usagef("%s %q names no object", flagName, s)
	}
	return ids, nil
}

// buildStampText constructs a compact uppercase metadata burn-in string for -stamp.
func buildStampText(scenePath string, w, h, frame int, tSec float64, camName, shading string) string {
	parts := []string{
		sceneBase(scenePath),
		fmt.Sprintf("%dX%d", w, h),
	}
	if frame > 0 {
		parts = append(parts, fmt.Sprintf("F:%d T:%.2fS", frame, tSec))
	} else if tSec > 0 {
		parts = append(parts, fmt.Sprintf("T:%.2fS", tSec))
	}
	if camName != "" {
		parts = append(parts, "CAM:"+camName)
	}
	if shading != "" && shading != render.ShadingLit {
		parts = append(parts, shading)
	}
	return strings.ToUpper(strings.Join(parts, " | "))
}

// applyPostOverlays applies all requested viewport overlays (grid, bounds, wireframe, skeleton, gizmos, colliders, motion-path, guides, stamp) in deterministic order onto sf.img and sf.preview.
func applyPostOverlays(sf *sampledFrame, sc *scene.Scene, c *common, o *outputFlags, tracks map[string][][3]float32, fps int, loop bool, currentFrame int, scenePath string, tSec float64) {
	if sf == nil || sf.img == nil {
		return
	}
	needCopy := o.bgColorSet || o.bgImg != nil || o.grid || o.bounds || o.wireframe || o.skeleton || o.gizmos || o.colliders || len(o.motionPathIDs) > 0 || o.guides || o.stamp
	if !needCopy {
		return
	}
	// Make writable copies so we never mutate the software GPU surface buffer in place.
	switch im := sf.img.(type) {
	case *image.RGBA:
		cp := image.NewRGBA(im.Bounds())
		copy(cp.Pix, im.Pix)
		sf.img, sf.preview = cp, cp
	case *image.RGBA64:
		cp := image.NewRGBA64(im.Bounds())
		copy(cp.Pix, im.Pix)
		sf.img = cp
		if sf.preview != nil {
			prev := image.NewRGBA(sf.preview.Bounds())
			copy(prev.Pix, sf.preview.Pix)
			sf.preview = prev
		}
	}
	drawBoth := func(fn func(image.Image)) {
		fn(sf.img)
		if sf.preview != nil && sf.preview != sf.img {
			fn(sf.preview)
		}
	}
	if o.bgColorSet {
		drawBoth(func(dst image.Image) {
			media.CompositeOverColor(dst, o.bgColor)
		})
	} else if o.bgImg != nil {
		drawBoth(func(dst image.Image) {
			media.CompositeOverImage(dst, o.bgImg)
		})
	}
	if o.grid || o.bounds {
		drawBoth(func(dst image.Image) {
			render.DrawDebugOverlays(dst, sc.Built, sf.cam, c.size.W, c.size.H, o.region, o.grid, o.bounds)
		})
	}
	if o.wireframe {
		drawBoth(func(dst image.Image) {
			render.DrawWireframe(dst, sc.Built, sf.cam, render.WireframeOptions{Color: o.wireColor, FullW: c.size.W, FullH: c.size.H, Region: o.region})
		})
	}
	if o.skeleton || o.gizmos {
		drawBoth(func(dst image.Image) {
			render.DrawRigAndSceneGizmos(dst, sc.Built, sf.cam, c.size.W, c.size.H, o.region, o.skeleton, o.gizmos)
		})
	}
	if o.colliders {
		segs := colliderSegments(sc)
		drawBoth(func(dst image.Image) {
			render.DrawSegments(dst, sc.Built, sf.cam, c.size.W, c.size.H, o.region, segs)
		})
	}
	if len(o.motionPathIDs) > 0 && sf.cam != nil {
		paths := projectMotionPaths(sf.cam, c.size.W, c.size.H, o.motionPathIDs, tracks)
		if !o.region.Empty() {
			for pi := range paths {
				for k := range paths[pi].Points {
					paths[pi].Points[k].X -= o.region.Min.X
					paths[pi].Points[k].Y -= o.region.Min.Y
				}
			}
		}
		mopts := media.MotionPathOptions{FPS: fps, Loop: loop, CurrentFrame: currentFrame}
		drawBoth(func(dst image.Image) {
			media.DrawMotionPaths(dst, paths, mopts)
		})
	}
	if o.guides {
		drawBoth(media.DrawGuides)
	}
	if o.stamp {
		camName := sf.track
		if camName == "" {
			if o.view != "" {
				camName = o.view
			} else if cObj, ok := sc.Built.ActiveCameraObject(); ok {
				camName = cObj.Object
			}
		}
		outW, outH := o.outputSize(c)
		txt := buildStampText(scenePath, outW, outH, currentFrame, tSec, camName, o.shading)
		drawBoth(func(dst image.Image) {
			media.DrawStamp(dst, txt)
		})
	}
}

func parseHexColor(s string) (color.RGBA, error) {
	return parseNamedHexColor("-wireframe-color", s)
}

func parseNamedHexColor(flagName, s string) (color.RGBA, error) {
	raw := strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(raw) != 6 {
		return color.RGBA{}, usagef("%s must be #rrggbb, got %q", flagName, s)
	}
	v, err := strconv.ParseUint(raw, 16, 32)
	if err != nil {
		return color.RGBA{}, usagef("%s must be #rrggbb, got %q", flagName, s)
	}
	return color.RGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 255}, nil
}

// applyWireframeOverlay draws depth-tested wireframe edges onto img (and preview when distinct).
func applyWireframeOverlay(img image.Image, preview *image.RGBA, sc *scene.Scene, cam *scene3d.Camera, fullW, fullH int, region image.Rectangle, col color.RGBA) (image.Image, *image.RGBA) {
	if sc == nil || sc.Built == nil || cam == nil || img == nil {
		return img, preview
	}
	opts := render.WireframeOptions{Color: col, FullW: fullW, FullH: fullH, Region: region}
	switch im := img.(type) {
	case *image.RGBA:
		cp := image.NewRGBA(im.Bounds())
		copy(cp.Pix, im.Pix)
		render.DrawWireframe(cp, sc.Built, cam, opts)
		return cp, cp
	case *image.RGBA64:
		cp := image.NewRGBA64(im.Bounds())
		copy(cp.Pix, im.Pix)
		render.DrawWireframe(cp, sc.Built, cam, opts)
		prev := preview
		if preview != nil {
			prev = image.NewRGBA(preview.Bounds())
			copy(prev.Pix, preview.Pix)
			render.DrawWireframe(prev, sc.Built, cam, opts)
		}
		return cp, prev
	default:
		return img, preview
	}
}

func parsePasses(s string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, raw := range strings.Split(s, ",") {
		p := strings.ToLower(strings.TrimSpace(raw))
		if p == "" {
			return nil, usagef("-passes has an empty entry in %q", s)
		}
		if p == "all" {
			for _, ap := range render.AllPasses {
				if !seen[ap] {
					seen[ap] = true
					out = append(out, ap)
				}
			}
			continue
		}
		if !slices.Contains(render.AllPasses, p) {
			return nil, usagef("-passes: unknown pass %q (want beauty, unlit, depth, normal, id, ao or all)", p)
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out, nil
}

func (o *outputFlags) wantsBeauty() bool {
	return len(o.passes) == 0 || slices.Contains(o.passes, render.PassBeauty)
}

func (o *outputFlags) auxPasses() []string {
	var out []string
	for _, p := range o.passes {
		if p != render.PassBeauty {
			out = append(out, p)
		}
	}
	return out
}

func (o *outputFlags) wantsIDMap() bool {
	return o.shading == render.ShadingID || slices.Contains(o.passes, render.PassID)
}

// passOutputPath derives "<dir>/<stem>.<pass>.png" from basePath (for example "out/scene.png" -> "out/scene.depth.png").
func passOutputPath(basePath, pass string) string {
	ext := filepath.Ext(basePath)
	stem := strings.TrimSuffix(basePath, ext)
	return stem + "." + pass + ".png"
}

func parseRegion(s string, fullW, fullH int) (image.Rectangle, error) {
	parts := strings.Split(strings.TrimSpace(s), ",")
	if len(parts) != 4 {
		return image.Rectangle{}, usagef("-region must be X,Y,W,H, got %q", s)
	}
	var vals [4]int
	for i, p := range parts {
		v, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			return image.Rectangle{}, usagef("-region must be integers X,Y,W,H, got %q", s)
		}
		vals[i] = v
	}
	x, y, w, h := vals[0], vals[1], vals[2], vals[3]
	if x < 0 || y < 0 || w <= 0 || h <= 0 || x+w > fullW || y+h > fullH {
		return image.Rectangle{}, usagef("-region %d,%d,%d,%d must be non-empty and inside %dx%d", x, y, w, h, fullW, fullH)
	}
	return image.Rect(x, y, x+w, y+h), nil
}

func parseDepthRange(s string) (float32, float32, error) {
	parts := strings.Split(strings.TrimSpace(s), ",")
	if len(parts) != 2 {
		return 0, 0, usagef("-depth-range must be near,far, got %q", s)
	}
	near, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 32)
	far, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 32)
	if err1 != nil || err2 != nil || math.IsNaN(near) || math.IsNaN(far) || math.IsInf(near, 0) || math.IsInf(far, 0) || near <= 0 || far <= near {
		return 0, 0, usagef("-depth-range must satisfy 0 < near < far, got %q", s)
	}
	return float32(near), float32(far), nil
}

func (o *outputFlags) outputSize(c *common) (int, int) {
	w, h := c.size.W, c.size.H
	if !o.region.Empty() {
		w, h = o.region.Dx(), o.region.Dy()
	}
	switch o.stereo {
	case render.StereoSBS:
		return w * 2, h
	case render.StereoTB:
		return w, h * 2
	default:
		return w, h
	}
}

func (o *outputFlags) regionSlice() []int {
	if o.region.Empty() {
		return nil
	}
	return []int{o.region.Min.X, o.region.Min.Y, o.region.Dx(), o.region.Dy()}
}

func (o *outputFlags) depthRangeSlice() []float32 {
	if o.depthFar <= 0 {
		return nil
	}
	return []float32{o.depthNear, o.depthFar}
}

// prepareMotionPaths validates ids against the scene and sweeps the animation once to collect world-space trajectories (restoring the rest pose).
func prepareMotionPaths(sc *scene.Scene, clip *anim.Clip, ids []string) (map[string][][3]float32, error) {
	if len(ids) == 0 || clip == nil {
		return nil, nil
	}
	for _, id := range ids {
		if sc.Built.Objects[id] == nil {
			return nil, usagef("-motion-path: unknown object id %q", id)
		}
	}
	analysis, _ := anim.Sweep(clip, ids)
	return analysis.Tracks, nil
}

// projectMotionPaths projects swept world positions through cam into w x h screen coordinates.
func projectMotionPaths(cam *scene3d.Camera, w, h int, ids []string, tracks map[string][][3]float32) []media.MotionPath {
	if cam == nil || len(ids) == 0 || len(tracks) == 0 {
		return nil
	}
	view := cam.ViewMatrix()
	fw, fh := float32(w), float32(h)
	out := make([]media.MotionPath, 0, len(ids))
	for _, id := range ids {
		worldPts := tracks[id]
		pts := make([]media.MotionPathPoint, len(worldPts))
		for i, wp := range worldPts {
			p := math3d.Vec3{X: wp[0], Y: wp[1], Z: wp[2]}
			inFront := view.TransformPoint(p).Z < -1e-6
			if inFront {
				sc, _, _ := cam.WorldToScreen(p, fw, fh)
				pts[i] = media.MotionPathPoint{
					X:       int(math.Round(float64(sc.X))),
					Y:       int(math.Round(float64(sc.Y))),
					InFront: true,
				}
			}
		}
		out = append(out, media.MotionPath{ID: id, Points: pts})
	}
	return out
}

// poseFrameIndex returns the 1-based frame index for kiln render's current pose (-frame if set, else nearest frame to t).
func poseFrameIndex(c *common, clip *anim.Clip, t time.Duration) int {
	if clip == nil || clip.Frames <= 0 {
		return 0
	}
	if c.frame > 0 {
		return c.frame
	}
	n := int(math.Round(t.Seconds()*float64(clip.FPS))) + 1
	if n < 1 {
		return 1
	}
	if n > clip.Frames {
		return clip.Frames
	}
	return n
}

// applyMotionPathOverlay draws projected motion paths onto img (and preview when distinct) at the output resolution (offsetting into region when -region is active).
func applyMotionPathOverlay(img image.Image, preview *image.RGBA, cam *scene3d.Camera, fullW, fullH int, region image.Rectangle, ids []string, tracks map[string][][3]float32, fps int, loop bool, currentFrame int) (image.Image, *image.RGBA) {
	if len(ids) == 0 || cam == nil || img == nil {
		return img, preview
	}
	paths := projectMotionPaths(cam, fullW, fullH, ids, tracks)
	if !region.Empty() {
		for pi := range paths {
			for k := range paths[pi].Points {
				paths[pi].Points[k].X -= region.Min.X
				paths[pi].Points[k].Y -= region.Min.Y
			}
		}
	}
	opts := media.MotionPathOptions{FPS: fps, Loop: loop, CurrentFrame: currentFrame}
	switch im := img.(type) {
	case *image.RGBA:
		cp := image.NewRGBA(im.Bounds())
		copy(cp.Pix, im.Pix)
		media.DrawMotionPaths(cp, paths, opts)
		return cp, cp
	case *image.RGBA64:
		cp := image.NewRGBA64(im.Bounds())
		copy(cp.Pix, im.Pix)
		media.DrawMotionPaths(cp, paths, opts)
		prev := preview
		if preview != nil {
			prev = image.NewRGBA(preview.Bounds())
			copy(prev.Pix, preview.Pix)
			media.DrawMotionPaths(prev, paths, opts)
		}
		return cp, prev
	default:
		return img, preview
	}
}

func (o *outputFlags) sessionOptions(c *common) render.Options {
	opts := c.renderOptions()
	opts.Transparent = o.transparent || o.bgColorSet || o.bgImg != nil
	opts.Format = o.format
	opts.Shading = o.shading
	opts.Matcap = o.matcap
	opts.Region = o.region
	opts.DepthNear, opts.DepthFar = o.depthNear, o.depthFar
	opts.ExposureSet, opts.ExposureEV = o.exposureSet, float32(o.exposureEV)
	opts.ToneMap = o.tonemap
	opts.Gamma = float32(o.gamma)
	if o.panorama == render.PanoramaEquirect {
		f := render.PanoramaFaceSize(c.size.W)
		opts.W, opts.H = f, f
	}
	return opts
}

// panoramaCameraCheck validates the camera for -panorama equirect, returning an optional warning (explicit FOV ignored) or error (orthographic camera).
func panoramaCameraCheck(sc *scene.Scene, cam *scene3d.Camera, track string, warnedFOV *bool) (diag.Diagnostic, bool, bool) {
	if cam.Projection.Kind == scene3d.ProjectionOrthographic {
		d := diag.Diagnostic{
			Severity: diag.Error,
			Code:     diag.CodePanoramaOrtho,
			Stage:    diag.StageScene,
			File:     sc.Path,
			Message:  "-panorama equirect cannot render through an orthographic camera: a panorama needs a single perspective eye point",
			Fix:      "set projection: perspective on the camera, or omit -panorama",
		}
		if track == "" {
			if cObj, ok := sc.Built.ActiveCameraObject(); ok {
				d.Object = cObj.Object
				d.Field, d.Line, d.Column = sc.Locate(cObj.Object, "camera.projection")
			}
		}
		return d, true, true
	}
	if !*warnedFOV && track == "" {
		if cObj, ok := sc.Built.ActiveCameraObject(); ok && cObj.Doc.FOV != nil {
			*warnedFOV = true
			d := diag.Diagnostic{
				Severity: diag.Warning,
				Code:     diag.CodePanoramaFOVIgnored,
				Stage:    diag.StageScene,
				File:     sc.Path,
				Object:   cObj.Object,
				Message:  fmt.Sprintf("camera %q sets fov, which -panorama equirect ignores (each cube face uses 90 degrees)", cObj.Object),
				Fix:      "remove fov on the camera, or expect it to have no effect in panoramic renders",
			}
			d.Field, d.Line, d.Column = sc.Locate(cObj.Object, "camera.fov")
			return d, true, false
		}
	}
	return diag.Diagnostic{}, false, false
}

// sampledFrame is the output of renderSampledFrame for one frame time t.
type sampledFrame struct {
	img     image.Image
	linear  *render.LinearImage
	preview *image.RGBA
	cam     *scene3d.Camera
	track   string
	stats   render.Stats
	extra   []diag.Diagnostic
	noCam   bool
}

// writeSampledOutput writes sf to path in format ("png", "png16", "hdr", or "exr") and returns its deterministic pixel hash.
func writeSampledOutput(path, format string, sf *sampledFrame) (string, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	switch format {
	case render.FormatHDR:
		var buf bytes.Buffer
		if err := render.EncodeHDR(&buf, sf.linear); err != nil {
			return "", err
		}
		if err := media.WriteFile(path, buf.Bytes()); err != nil {
			return "", err
		}
		return render.PixelHashLinear(sf.linear), nil
	case render.FormatEXR:
		exrImg := &media.LinearImage{Width: sf.linear.Width, Height: sf.linear.Height, Pix: sf.linear.Pix}
		if err := media.WriteEXR(path, exrImg); err != nil {
			return "", err
		}
		return render.PixelHashLinear(sf.linear), nil
	default:
		if err := media.WritePNG(path, sf.img); err != nil {
			return "", err
		}
		return render.PixelHashImage(sf.img), nil
	}
}

func srgbByteToLinear(v uint8) float32 {
	x := float64(v) / 255.0
	if x <= 0.04045 {
		return float32(x / 12.92)
	}
	return float32(math.Pow((x+0.055)/1.055, 2.4))
}

// writeMultiLayerEXR packs the beauty linear image (when requested) and all auxiliary AOV passes into a single multi-layer OpenEXR file.
func writeMultiLayerEXR(path string, o *outputFlags, sf *sampledFrame, auxImgs map[string]*image.RGBA) (string, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	var w, h int
	var channels []media.EXRChannel
	var hash string
	if o.wantsBeauty() && sf != nil && sf.linear != nil {
		w, h = sf.linear.Width, sf.linear.Height
		n := w * h
		rCh := make([]float32, n)
		gCh := make([]float32, n)
		bCh := make([]float32, n)
		aCh := make([]float32, n)
		for i := range n {
			rCh[i] = sf.linear.Pix[i*4]
			gCh[i] = sf.linear.Pix[i*4+1]
			bCh[i] = sf.linear.Pix[i*4+2]
			aCh[i] = sf.linear.Pix[i*4+3]
		}
		channels = append(channels,
			media.EXRChannel{Name: "R", Data: rCh},
			media.EXRChannel{Name: "G", Data: gCh},
			media.EXRChannel{Name: "B", Data: bCh},
			media.EXRChannel{Name: "A", Data: aCh},
		)
		hash = render.PixelHashLinear(sf.linear)
	}
	for _, p := range o.auxPasses() {
		img := auxImgs[p]
		if img == nil {
			continue
		}
		if w == 0 || h == 0 {
			w, h = img.Bounds().Dx(), img.Bounds().Dy()
		}
		if hash == "" {
			hash = render.PixelHashImage(img)
		}
		n := w * h
		switch p {
		case render.PassDepth:
			zCh := make([]float32, n)
			for i := range n {
				zCh[i] = float32(img.Pix[i*4]) / 255.0
			}
			channels = append(channels, media.EXRChannel{Name: "depth.Z", Data: zCh})
		case render.PassNormal:
			xCh := make([]float32, n)
			yCh := make([]float32, n)
			zCh := make([]float32, n)
			for i := range n {
				xCh[i] = float32(img.Pix[i*4])/255.0*2.0 - 1.0
				yCh[i] = float32(img.Pix[i*4+1])/255.0*2.0 - 1.0
				zCh[i] = float32(img.Pix[i*4+2])/255.0*2.0 - 1.0
			}
			channels = append(channels,
				media.EXRChannel{Name: "normal.X", Data: xCh},
				media.EXRChannel{Name: "normal.Y", Data: yCh},
				media.EXRChannel{Name: "normal.Z", Data: zCh},
			)
		case render.PassUnlit:
			rCh := make([]float32, n)
			gCh := make([]float32, n)
			bCh := make([]float32, n)
			for i := range n {
				rCh[i] = srgbByteToLinear(img.Pix[i*4])
				gCh[i] = srgbByteToLinear(img.Pix[i*4+1])
				bCh[i] = srgbByteToLinear(img.Pix[i*4+2])
			}
			channels = append(channels,
				media.EXRChannel{Name: "unlit.R", Data: rCh},
				media.EXRChannel{Name: "unlit.G", Data: gCh},
				media.EXRChannel{Name: "unlit.B", Data: bCh},
			)
		case render.PassID:
			rCh := make([]float32, n)
			gCh := make([]float32, n)
			bCh := make([]float32, n)
			for i := range n {
				rCh[i] = float32(img.Pix[i*4]) / 255.0
				gCh[i] = float32(img.Pix[i*4+1]) / 255.0
				bCh[i] = float32(img.Pix[i*4+2]) / 255.0
			}
			channels = append(channels,
				media.EXRChannel{Name: "id.R", Data: rCh},
				media.EXRChannel{Name: "id.G", Data: gCh},
				media.EXRChannel{Name: "id.B", Data: bCh},
			)
		case render.PassAO:
			yCh := make([]float32, n)
			for i := range n {
				yCh[i] = float32(img.Pix[i*4]) / 255.0
			}
			channels = append(channels, media.EXRChannel{Name: "ao.Y", Data: yCh})
		}
	}
	if err := media.WriteMultiLayerEXR(path, w, h, channels); err != nil {
		return "", err
	}
	return hash, nil
}

// sampleFunc renders one sample of the scene's current pose through cam: the image (nil for linear formats), the linear image (linear formats only), the 8-bit preview and the stats. The images may live in the session's buffers until its next frame.
type sampleFunc func(cam *scene3d.Camera) (image.Image, *render.LinearImage, *image.RGBA, render.Stats, error)

// cameraFunc returns the camera a sample posed at at renders through, the cutscene camera track holding the view, and false when there is none.
type cameraFunc func(at time.Duration) (*scene3d.Camera, string, bool)

// renderSampledFrame renders one output frame at time t, handling -renderer pathtrace, -format hdr|exr|png16|png, -panorama equirect, and -motion-blur N. pool, when non-nil, holds replicas of sc that -motion-blur may render sub-frames on in parallel (see parallelSubframes); nil keeps every sub-frame on sc.
func renderSampledFrame(
	sc *scene.Scene,
	clip *anim.Clip,
	sess *render.Session,
	pool *subframePool,
	c *common,
	o *outputFlags,
	t time.Duration,
	warnedFOV *bool,
) (*sampledFrame, error) {
	isLinear := render.IsLinearFormat(o.format)
	renderEyeOrStereo, pickCam := sampleRenderer(sc, clip, sess, c, o)

	sf := &sampledFrame{}
	if o.motionBlur <= 1 || clip == nil {
		if clip != nil {
			clip.Pose(t)
		}
		cam, trk, ok := pickCam(t)
		if !ok {
			sf.noCam = true
			return sf, nil
		}
		sf.cam, sf.track = cam, trk
		if o.panorama == render.PanoramaEquirect {
			if d, has, isErr := panoramaCameraCheck(sc, cam, trk, warnedFOV); has {
				sf.extra = append(sf.extra, d)
				if isErr {
					return sf, nil
				}
			}
		}
		var err error
		sf.img, sf.linear, sf.preview, sf.stats, err = renderEyeOrStereo(cam)
		return sf, err
	}

	// Motion blur: evaluate frame-time cameraTrack and frameCam first (for manifest & motion-path overlay), then accumulate N sub-frame samples.
	clip.Pose(t)
	fc, trk, ok := pickCam(t)
	if !ok {
		sf.noCam = true
		return sf, nil
	}
	fcCopy := *fc
	sf.cam, sf.track = &fcCopy, trk
	times := render.SubFrameTimes(t, clip.Length(), clip.FPS, o.motionBlur, o.shutter, clip.Loop)
	outW, outH := o.outputSize(c)
	acc := newSampleAccumulator(outW, outH, o.format)
	start := time.Now()
	if w := parallelSubframes(pool, sc, c, o); w >= 2 {
		reps, err := pool.replicas(w)
		if err != nil {
			return sf, err
		}
		failed, err := acc.addParallel(reps, times, c, o)
		// Leave the main scene posed where the serial loop leaves it, so callers see the same state either way.
		clip.Pose(times[len(times)-1])
		if failed {
			if err == nil {
				sf.noCam = true
			}
			return sf, err
		}
	} else {
		for _, tk := range times {
			clip.Pose(tk)
			cam, sampleTrk, ok := pickCam(tk)
			if !ok {
				sf.noCam = true
				return sf, nil
			}
			if o.panorama == render.PanoramaEquirect {
				if d, has, isErr := panoramaCameraCheck(sc, cam, sampleTrk, warnedFOV); has {
					sf.extra = append(sf.extra, d)
					if isErr {
						return sf, nil
					}
				}
			}
			sImg, sLin, sPrev, sst, serr := renderEyeOrStereo(cam)
			if serr != nil && !errors.Is(serr, render.ErrEmptyRender) {
				return sf, serr
			}
			acc.add(sImg, sLin, sPrev, sst, serr)
		}
	}
	if isLinear {
		sf.linear, sf.preview = acc.lin.Resolve()
	} else {
		sf.img, sf.preview = acc.acc.Resolve()
	}
	acc.last.Elapsed = time.Since(start)
	sf.stats = acc.last
	if acc.empty == len(times) {
		return sf, render.ErrEmptyRender
	}
	return sf, nil
}

// sampleRenderer returns the functions renderSampledFrame renders one sample with and picks a sample's camera with, bound to one scene, its clip and its session (nil for the path tracer).
func sampleRenderer(sc *scene.Scene, clip *anim.Clip, sess *render.Session, c *common, o *outputFlags) (sampleFunc, cameraFunc) {
	isLinear := render.IsLinearFormat(o.format)
	renderOne := func(cam *scene3d.Camera) (image.Image, *render.LinearImage, *image.RGBA, render.Stats, error) {
		if o.fast {
			img, st, err := render.FastPreview(sc.Built, cam, render.FastPreviewOptions{
				W:           c.size.W,
				H:           c.size.H,
				Region:      o.region,
				Shading:     o.shading,
				Matcap:      o.matcap,
				Transparent: o.transparent || o.bgColorSet || o.bgImg != nil,
			})
			return img, nil, img, st, err
		}
		if o.renderer == rendererPathtrace {
			t0 := time.Now()
			restoreColor := render.ApplyColorManagementOverride(sc.Built, o.sessionOptions(c))
			defer restoreColor()
			ptW, ptH := c.size.W, c.size.H
			ptCam := cam
			if !o.region.Empty() {
				ptW, ptH = o.region.Dx(), o.region.Dy()
				rcam := *cam
				fw, fh := float32(c.size.W), float32(c.size.H)
				rcam.Projection.Region = scene3d.ProjectionRegion{
					MinX: float32(o.region.Min.X) / fw,
					MinY: float32(o.region.Min.Y) / fh,
					MaxX: float32(o.region.Max.X) / fw,
					MaxY: float32(o.region.Max.Y) / fh,
				}
				ptCam = &rcam
			}
			ptOpts := lightbake.CameraRenderOptions{
				Width:      ptW,
				Height:     ptH,
				Samples:    o.spp,
				Bounces:    o.bounces,
				DirectOnly: o.bounces == 0,
				Seed:       o.seed,
			}
			var ci *lightbake.CameraImage
			var mask *image.Alpha
			var err error
			if o.transparent {
				ci, mask, err = render.TraceTransparent(sc.Built, ptCam, ptOpts)
			} else {
				ci, err = lightbake.RenderCamera(sc.Built, ptCam, ptOpts)
			}
			if err != nil {
				return nil, nil, nil, render.Stats{}, err
			}
			if o.denoise {
				ci = render.DenoiseCameraImage(sc.Built, cam, c.size.W, c.size.H, o.region, ci)
			}
			if mask != nil {
				img := ci.ToneMap(sc.Built.Environment.ToneMap)
				if o.tonemap == render.ToneMapFalseColor {
					img = render.FalseColorImage(render.LinearFromCameraImage(ci), sc.Built.Environment.ToneMap.Exposure)
				}
				draw.DrawMask(img, img.Bounds(), img, image.Point{}, mask, image.Point{}, draw.Src)
				return img, nil, img, render.Stats{Width: ptW, Height: ptH, SS: 1, MSAA: 1, Elapsed: time.Since(t0)}, nil
			}
			if isLinear || o.tonemap == render.ToneMapFalseColor {
				lin := render.LinearFromCameraImage(ci)
				if o.tonemap == render.ToneMapFalseColor {
					fc := render.FalseColorImage(lin, sc.Built.Environment.ToneMap.Exposure)
					return fc, nil, fc, render.Stats{
						Width: ptW, Height: ptH, SS: 1, MSAA: 1,
						Elapsed: time.Since(t0),
					}, nil
				}
				prev := ci.ToneMap(sc.Built.Environment.ToneMap)
				return nil, lin, prev, render.Stats{
					Width: ptW, Height: ptH, SS: 1, MSAA: 1,
					Elapsed: time.Since(t0),
				}, nil
			}
			ptImg := ci.ToneMap(sc.Built.Environment.ToneMap)
			return ptImg, nil, ptImg, render.Stats{
				Width: ptW, Height: ptH, SS: 1, MSAA: 1,
				Elapsed: time.Since(t0),
			}, nil
		}
		if isLinear {
			if o.panorama == render.PanoramaEquirect {
				lin, prev, st, err := sess.PanoramaFrameLinear(cam, c.size.W, c.size.H)
				return nil, lin, prev, st, err
			}
			lin, prev, st, err := sess.FrameLinear(cam)
			return nil, lin, prev, st, err
		}
		if o.panorama == render.PanoramaEquirect {
			img, prev, st, err := sess.PanoramaFrame(cam, c.size.W, c.size.H)
			return img, nil, prev, st, err
		}
		img, prev, st, err := sess.FrameImage(cam)
		return img, nil, prev, st, err
	}
	renderEyeOrStereo := func(cam *scene3d.Camera) (image.Image, *render.LinearImage, *image.RGBA, render.Stats, error) {
		if o.stereo == "" {
			return renderOne(cam)
		}
		lCam, rCam := render.StereoCameras(cam, float32(o.ipd), float32(o.convergence))
		lImg, _, lPrev, lSt, lErr := renderOne(lCam)
		if lErr != nil && !errors.Is(lErr, render.ErrEmptyRender) {
			return nil, nil, nil, render.Stats{}, lErr
		}
		// Copy left eye immediately so rendering right eye does not overwrite the surface buffer.
		lPrevCopy := image.NewRGBA(lPrev.Bounds())
		copy(lPrevCopy.Pix, lPrev.Pix)
		var l16Copy *image.RGBA64
		if im16, ok := lImg.(*image.RGBA64); ok {
			l16Copy = image.NewRGBA64(im16.Bounds())
			copy(l16Copy.Pix, im16.Pix)
		}
		rImg, _, rPrev, rSt, rErr := renderOne(rCam)
		if rErr != nil && !errors.Is(rErr, render.ErrEmptyRender) {
			return nil, nil, nil, render.Stats{}, rErr
		}
		prev := render.ComposeStereoRGBA(lPrevCopy, rPrev, o.stereo)
		var outImg image.Image = prev
		if l16Copy != nil {
			if r16, ok := rImg.(*image.RGBA64); ok {
				outImg = render.ComposeStereoRGBA64(l16Copy, r16, o.stereo)
			}
		}
		outW, outH := o.outputSize(c)
		st := lSt
		st.Width, st.Height = outW, outH
		st.DrawCalls += rSt.DrawCalls
		st.Triangles += rSt.Triangles
		st.Elapsed += rSt.Elapsed
		if errors.Is(lErr, render.ErrEmptyRender) && errors.Is(rErr, render.ErrEmptyRender) {
			return outImg, nil, prev, st, render.ErrEmptyRender
		}
		return outImg, nil, prev, st, nil
	}
	pickCam := func(at time.Duration) (*scene3d.Camera, string, bool) {
		return resolveCamera(sc, clip, sess, at, float32(c.size.W)/float32(c.size.H), o)
	}
	return renderEyeOrStereo, pickCam
}

func parseOrbit(s string) (az, el, dist float32, err error) {
	parts := strings.Split(s, ",")
	if len(parts) != 2 && len(parts) != 3 {
		return 0, 0, 0, usagef("-orbit expects az,el[,dist] in degrees (optional metres), got %q", s)
	}
	azF, e1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	elF, e2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if e1 != nil || e2 != nil || math.IsNaN(azF) || math.IsInf(azF, 0) || math.IsNaN(elF) || math.IsInf(elF, 0) {
		return 0, 0, 0, usagef("-orbit angles must be finite numbers, got %q", s)
	}
	if elF < -89 || elF > 89 {
		return 0, 0, 0, usagef("-orbit elevation must be between -89 and 89 degrees, got %v", elF)
	}
	var distF float64
	if len(parts) == 3 {
		var e3 error
		distF, e3 = strconv.ParseFloat(strings.TrimSpace(parts[2]), 64)
		if e3 != nil || math.IsNaN(distF) || math.IsInf(distF, 0) || distF <= 0 {
			return 0, 0, 0, usagef("-orbit distance must be positive metres, got %q", parts[2])
		}
	}
	return float32(azF), float32(elF), float32(distF), nil
}

func parseVec3Flag(flagName, s string) (math3d.Vec3, error) {
	parts := strings.Split(s, ",")
	if len(parts) != 3 {
		return math3d.Vec3{}, usagef("%s expects x,y,z in metres, got %q", flagName, s)
	}
	var vals [3]float32
	for i, p := range parts {
		v, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return math3d.Vec3{}, usagef("%s expects three finite numbers x,y,z, got %q", flagName, s)
		}
		vals[i] = float32(v)
	}
	return math3d.Vec3{X: vals[0], Y: vals[1], Z: vals[2]}, nil
}

// resolveCamera chooses the effective camera for a frame according to -orbit, -cam-pos, -view, -frame-object, -look-at, and -focal-length.
func resolveCamera(sc *scene.Scene, clip *anim.Clip, sess *render.Session, at time.Duration, aspect float32, o *outputFlags) (*scene3d.Camera, string, bool) {
	// -orbit and -cam-pos take the scene camera's field of view, so a free camera matches the shot it replaces; -focal-length overrides it, and 40 degrees stands in when the scene has no perspective camera.
	fovDeg := float32(40)
	if o.focalLength > 0 {
		fovDeg = scene.FocalLengthToFOVDeg(o.focalLength)
	} else if sc3, ok := sc.Built.ActiveCamera(aspect); ok && sc3.Projection.Kind == scene3d.ProjectionPerspective {
		fovDeg = math3d.RadToDeg(sc3.Projection.FOVY)
	}
	if o.orbitSet {
		bounds, ok, err := scene.TargetBounds(sc.Built, o.frameObject)
		if err != nil || !ok {
			return nil, "", false
		}
		if o.lookAtSet {
			return scene.OrbitCameraAround(o.lookAt, bounds, o.orbitAz, o.orbitEl, o.orbitDist, fovDeg, aspect), "", true
		}
		return scene.OrbitCamera(bounds, o.orbitAz, o.orbitEl, o.orbitDist, fovDeg, aspect), "", true
	}
	if o.camPosSet {
		target := math3d.Vec3{}
		if o.lookAtSet {
			target = o.lookAt
		} else if bounds, ok, err := scene.TargetBounds(sc.Built, o.frameObject); err == nil && ok {
			target = bounds.Center()
		}
		return scene.FreeCamera(o.camPos, target, fovDeg, aspect), "", true
	}
	if o.view != "" {
		bounds, ok, err := scene.TargetBounds(sc.Built, o.frameObject)
		if err != nil || !ok {
			return nil, "", false
		}
		cam, err := scene.ViewCamera(bounds, o.view, aspect)
		if err != nil {
			return nil, "", false
		}
		if o.focalLength > 0 {
			cam = scene.ApplyFocalLength(cam, o.focalLength)
			if cam.Projection.Kind == scene3d.ProjectionPerspective {
				cam = scene.FrameCameraOn(cam, bounds, aspect)
			}
		}
		if o.lookAtSet {
			cam = scene.AimCameraAt(cam, o.lookAt)
		}
		return cam, "", true
	}
	var cam *scene3d.Camera
	var trk string
	var ok bool
	if sess != nil {
		cam, trk, ok = frameCamera(clip, at, sess)
	} else {
		if clip != nil {
			if c3d, cok := clip.Camera(at); cok {
				cam, trk, ok = c3d, clip.CameraTrack(at), true
			}
		}
		if !ok {
			cam, ok = sc.Built.ActiveCamera(aspect)
		}
	}
	if !ok {
		return nil, "", false
	}
	if o.focalLength > 0 {
		cam = scene.ApplyFocalLength(cam, o.focalLength)
	}
	if o.frameObject != "" {
		bounds, bok, err := scene.TargetBounds(sc.Built, o.frameObject)
		if err != nil || !bok {
			return nil, "", false
		}
		cam = scene.FrameCameraOn(cam, bounds, aspect)
	}
	if o.lookAtSet {
		cam = scene.AimCameraAt(cam, o.lookAt)
	}
	return cam, trk, true
}
