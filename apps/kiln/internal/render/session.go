// Package render turns a built scene into pixels on the NSGo software GPU, or on request on NSGo's headless hardware renderer: one Session per scene renders frames one after another on one device, with MSAA, integer supersampling and a guard against frames where nothing was drawn.
package render

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"time"

	"github.com/nsgo-dev/game/pkg/particles"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/scene3d"
	"github.com/nsgo-dev/game/pkg/sceneformat"
	"github.com/nsgo-dev/game/pkg/scenemodel"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

const (
	// MaxSS is the largest supersampling factor.
	MaxSS = 3
	// MaxInternalEdge is the largest internal (supersampled) width or height in pixels.
	MaxInternalEdge = 8192
	// FormatPNG writes 8-bit sRGB PNG frames (default).
	FormatPNG = "png"
	// FormatPNG16 writes 16-bit tone-mapped PNG frames from a linear RGBA16Float render.
	FormatPNG16 = "png16"
	// FormatHDR writes unclamped scene-referred Radiance RGBE (.hdr) files from linear HDR radiance.
	FormatHDR = "hdr"
	// FormatEXR writes unclamped scene-referred half-float RGBA OpenEXR (.exr) files from linear HDR radiance.
	FormatEXR = "exr"
	// Shading modes matching scenemodel.Shading plus clay override.
	ShadingLit    = "lit"
	ShadingClay   = "clay"
	ShadingUnlit  = "unlit"
	ShadingDepth  = "depth"
	ShadingNormal = "normal"
	ShadingID     = "id"
)

// ParseShading converts a -shading flag value into a scenemodel.Shading.
func ParseShading(s string) (scenemodel.Shading, error) {
	switch s {
	case "", ShadingLit, ShadingClay, ShadingFaceOrientation, ShadingUV, ShadingMatcap, ShadingAO, ShadingWeights:
		return scenemodel.ShadingLit, nil
	case ShadingUnlit:
		return scenemodel.ShadingUnlit, nil
	case ShadingDepth:
		return scenemodel.ShadingDepth, nil
	case ShadingNormal:
		return scenemodel.ShadingNormal, nil
	case ShadingID:
		return scenemodel.ShadingObjectID, nil
	default:
		return scenemodel.ShadingLit, fmt.Errorf("render: shading %q must be lit, clay, unlit, depth, normal, id, face-orientation, uv, matcap, ao or weights", s)
	}
}

// ClearColor is the color the frame is cleared to before the sky and the scene draw; a scene with a solid-color sky clears to that color instead.
var ClearColor = core.RGB(0x10141c)

// ErrEmptyRender means a frame drew nothing: no drawable survived culling, or every pixel still holds the clear color. A draw the GPU drops, such as a pipeline that does not fit the pass, is reported by the device's LastError instead, so the clear-color check is a last guard for a blank frame with another cause.
var ErrEmptyRender = errors.New("render: nothing was drawn")

// FXAAMode selects whether Session runs the CPU FXAA pass on the downsampled output image.
type FXAAMode int

const (
	// FXAAAuto follows the scene's environment.antialiasing (on for fxaa, off otherwise).
	FXAAAuto FXAAMode = iota
	// FXAAOn forces the FXAA pass on regardless of the scene.
	FXAAOn
	// FXAAOff forces the FXAA pass off regardless of the scene.
	FXAAOff
)

// Options configures a Session.
type Options struct {
	// W and H are the output size in pixels.
	W, H int
	// SS is the supersampling factor 1..MaxSS: the frame is rendered at W·SS x H·SS and box-averaged down to W x H. Zero means 1.
	SS int
	// MSAA is the multisample count, 1 or 4, the software GPU's only counts. Zero means the scene's environment.antialiasing: 4 for msaa2x and msaa4x (the software GPU has no 2x), otherwise 1; when that 4 meets a scene with local fog volumes, SSR or depth of field, which need a single-sampled renderer, it falls back to 1.
	MSAA int
	// FXAA controls the CPU FXAA post pass on the W x H output image: FXAAAuto (default) follows environment.antialiasing, FXAAOn forces it on, FXAAOff forces it off.
	FXAA FXAAMode
	// ShadowRes is the width and height in texels of the directional and spot shadow maps, a power of two in [render3d.MinShadowResolution, render3d.MaxShadowResolution]. Zero means scenemodel.DefaultShadowResolution.
	ShadowRes int
	// FogShadowSamples is how many points along each local fog volume ray sample the directional shadow map for light shafts, in [0, render3d.MaxFogVolumeShadowSamples]; 0 disables shadow sampling.
	FogShadowSamples int
	// Transparent leaves the background (sky and clear color) at alpha 0 while keeping sky IBL lighting on surfaces.
	Transparent bool
	// Format selects "png" (8-bit, default) or "png16" (16-bit tone-mapped PNG from a linear RGBA16Float render).
	Format string
	// Shading selects "lit" (default), "clay", "unlit", "depth", "normal", "id", "face-orientation", "uv", "matcap" or "ao".
	Shading string
	// Matcap selects the MatCap preset ("clay", "pearl", "chrome", "normal") when Shading == ShadingMatcap.
	Matcap string
	// Region optionally crops rendering to a sub-rectangle of the W x H frame (in output pixels), preserving full-frame projection, LOD and shadows. The zero rectangle renders the whole frame.
	Region image.Rectangle
	// DepthNear and DepthFar optionally override the linear depth range of ShadingDepth (both zero means use the camera's near and far planes).
	DepthNear, DepthFar float32
	// ExposureSet / ExposureEV, ToneMap ("none", "reinhard", "aces", "neutral", "agx", "falsecolor") and Gamma optionally override scene Color Management without editing the scene file.
	ExposureSet bool
	ExposureEV  float32
	ToneMap     string
	Gamma       float32
	// Device selects the render device: DeviceCPU (the default for ""), DeviceGPU or DeviceAuto. Session.DeviceInfo reports the device it chose.
	Device string
	// Particles3D, when non-nil, returns before every frame the particle emitters to draw besides the scene's own, such as a cutscene's control-track particles3d clips (anim.Clip.ActiveParticles3D).
	Particles3D func() []*particles.Emitter3D
}

// ValidShadowRes reports whether res is 0 or a shadow-map resolution scenemodel.Renderer accepts: a power of two in [render3d.MinShadowResolution, render3d.MaxShadowResolution].
func ValidShadowRes(res int) bool {
	return res == 0 || (res >= int(render3d.MinShadowResolution) && res <= int(render3d.MaxShadowResolution) && res&(res-1) == 0)
}

// IsLinearFormat reports whether f is a floating-point linear HDR format ("hdr" or "exr").
func IsLinearFormat(f string) bool {
	return f == FormatHDR || f == FormatEXR
}

func (o Options) normalized() (Options, error) {
	if o.SS == 0 {
		o.SS = 1
	}
	dev, err := ParseDevice(o.Device)
	if err != nil {
		return o, err
	}
	o.Device = dev
	if o.MSAA != 0 && o.MSAA != 1 && o.MSAA != 4 {
		return o, fmt.Errorf("render: msaa %d is not 1 or 4", o.MSAA)
	}
	if o.FXAA != FXAAAuto && o.FXAA != FXAAOn && o.FXAA != FXAAOff {
		return o, fmt.Errorf("render: fxaa mode %d is invalid", o.FXAA)
	}
	if !ValidShadowRes(o.ShadowRes) {
		return o, fmt.Errorf("render: shadow resolution %d is not a power of two in [%d, %d]", o.ShadowRes, render3d.MinShadowResolution, render3d.MaxShadowResolution)
	}
	if o.FogShadowSamples < 0 || o.FogShadowSamples > render3d.MaxFogVolumeShadowSamples {
		return o, fmt.Errorf("render: fog shadow samples %d is outside 0..%d", o.FogShadowSamples, render3d.MaxFogVolumeShadowSamples)
	}
	if o.Format == "" {
		o.Format = FormatPNG
	}
	if o.Format != FormatPNG && o.Format != FormatPNG16 && o.Format != FormatHDR && o.Format != FormatEXR {
		return o, fmt.Errorf("render: format %q must be %q, %q, %q or %q", o.Format, FormatPNG, FormatPNG16, FormatHDR, FormatEXR)
	}
	if o.Transparent && o.Format == FormatHDR {
		return o, errors.New("render: -transparent cannot be used with -format hdr (Radiance HDR has no alpha channel; use -format png, png16 or exr)")
	}
	if o.Shading == "" {
		o.Shading = ShadingLit
	}
	if _, err := ParseShading(o.Shading); err != nil {
		return o, err
	}
	if o.W <= 0 || o.H <= 0 {
		return o, fmt.Errorf("render: size %dx%d must be positive", o.W, o.H)
	}
	frame := image.Rect(0, 0, o.W, o.H)
	if o.Region == (image.Rectangle{}) {
		o.Region = frame
	} else if o.Region.Empty() || !o.Region.In(frame) {
		return o, fmt.Errorf("render: region %v must be non-empty and inside %dx%d", o.Region, o.W, o.H)
	}
	if o.DepthNear != 0 || o.DepthFar != 0 {
		if o.DepthNear <= 0 || o.DepthFar <= o.DepthNear {
			return o, fmt.Errorf("render: depth range [%g, %g] must satisfy 0 < near < far", o.DepthNear, o.DepthFar)
		}
	}
	if o.ToneMap != "" {
		if _, _, err := ParseToneMap(o.ToneMap); err != nil {
			return o, fmt.Errorf("render: %w", err)
		}
	}
	if o.Gamma < 0 || math.IsNaN(float64(o.Gamma)) || math.IsInf(float64(o.Gamma), 0) {
		return o, fmt.Errorf("render: gamma %g must be positive", o.Gamma)
	}
	if o.SS < 1 || o.SS > MaxSS {
		return o, fmt.Errorf("render: supersampling %d is outside 1..%d", o.SS, MaxSS)
	}
	if o.Region.Dx()*o.SS > MaxInternalEdge || o.Region.Dy()*o.SS > MaxInternalEdge {
		return o, fmt.Errorf("render: internal size %dx%d exceeds %d pixels per edge", o.Region.Dx()*o.SS, o.Region.Dy()*o.SS, MaxInternalEdge)
	}
	return o, nil
}

// Stats describes one rendered frame.
type Stats struct {
	// Width and Height are the output size; SS and MSAA are the supersampling factor and multisample count it was rendered with; FXAA reports whether the FXAA pass ran.
	Width, Height, SS, MSAA int
	FXAA                    bool
	FogShadowSamples        int
	// TotalItems, VisibleItems and CulledItems count draw items before and after culling.
	TotalItems, VisibleItems, CulledItems int
	// DrawCalls is the number of draw calls of the main pass plan.
	DrawCalls int
	// Triangles is the number of triangles submitted by the visible items and particles.
	Triangles uint64
	// Particles counts the live 3D particles drawn, and Emitters the particles3d emitters that could have drawn them: the scene's and those of Options.Particles3D.
	Particles, Emitters int
	// Elapsed is the wall time of the frame, from prepare to the downsampled image.
	Elapsed time.Duration
	// Device and Backend are the session's DeviceInfo.Device and DeviceInfo.Backend.
	Device, Backend string
}

// Session renders frames of one built scene on one device and scene renderer: every frame, pass and sub-frame of a session renders on the same device. A Session is not safe for concurrent use.
type Session struct {
	built        *scenemodel.Built
	opts         Options
	info         DeviceInfo
	sr           renderTarget
	post         *scenemodel.PostTarget
	hdrRT        *gpu.RenderTarget // offscreen RGBA16Float target for FormatPNG16 / HDR / EXR
	msaaRT       *gpu.RenderTarget // offscreen multisampled RGBA8 target of a hardware session, whose surface is single-sampled
	readScratch  []byte
	r            *scenemodel.Renderer
	auxSR        renderTarget // lazy single-sampled RGBA8 renderer for AOV passes, on the session's device
	auxR         *scenemodel.Renderer
	restoreClay  func()
	restoreColor func()
	depthFormat  gpu.TextureFormat
	closed       bool
}

// NewSession validates o and creates the device and scene renderer for b. The returned Session's Options carry the resolved MSAA, and DeviceInfo the device: with DeviceGPU and no hardware GPU it fails with ErrNoHardwareGPU; with DeviceAuto, and with DeviceGPU for a configuration the hardware renderer cannot draw, it renders on the software GPU and says why in DeviceInfo.Fallback.
func NewSession(b *scenemodel.Built, o Options) (*Session, error) {
	if b == nil {
		return nil, errors.New("render: nil scene")
	}
	o, err := o.normalized()
	if err != nil {
		return nil, err
	}
	s := &Session{built: b, opts: o, info: CPUDeviceInfo(o.Device, "")}
	if o.Device != DeviceCPU {
		if cpuRasterShading(o.Shading) {
			s.info = CPUDeviceInfo(o.Device, "-shading "+o.Shading+" is drawn by kiln's CPU rasterizer")
		} else {
			s.info = DeviceInfo{Requested: o.Device, Device: DeviceGPU}
		}
	}
	s.restoreColor = ApplyColorManagementOverride(b, o)
	if o.Shading == ShadingClay {
		s.restoreClay = ApplyClayOverride(b)
	}
	msaa, fromScene := o.MSAA, o.MSAA == 0
	if fromScene {
		msaa = 1
		if b.Environment.Antialiasing.IsMSAA() {
			msaa = 4
		}
	}
	needsSingleSample := len(b.FogVolumes) > 0 || len(b.SmokeDomains) > 0 || b.Environment.HasSSR || anyCameraHasDOF(b)
	openMSAA := func(msaa int) (int, error) {
		err := s.open(msaa)
		if err != nil && fromScene && msaa > 1 && needsSingleSample {
			msaa = 1
			err = s.open(msaa)
		}
		return msaa, err
	}
	firstMSAA := msaa
	msaa, err = openMSAA(msaa)
	if err != nil && s.info.Device == DeviceGPU {
		var noGPU noHardwareGPUError
		switch {
		case errors.As(err, &noGPU) && o.Device == DeviceGPU:
			err = fmt.Errorf("%w: %v", ErrNoHardwareGPU, noGPU.err)
		case errors.As(err, &noGPU):
			s.info = CPUDeviceInfo(o.Device, "no hardware GPU: "+noGPU.err.Error())
		default:
			s.info = CPUDeviceInfo(o.Device, "the hardware renderer cannot draw this configuration: "+err.Error())
		}
		if s.info.Device == DeviceCPU {
			msaa, err = openMSAA(firstMSAA)
		}
	}
	if err != nil {
		if s.restoreClay != nil {
			s.restoreClay()
			s.restoreClay = nil
		}
		if s.restoreColor != nil {
			s.restoreColor()
			s.restoreColor = nil
		}
		return nil, err
	}
	s.opts.MSAA = msaa
	if s.info.Device == DeviceGPU {
		adapter := s.sr.Device().Adapter()
		s.info.Backend, s.info.Adapter = string(adapter.API), adapter.Description
	}
	if s.opts.FXAA == FXAAAuto {
		if (s.opts.Shading == ShadingLit || s.opts.Shading == ShadingClay || s.opts.Shading == ShadingUnlit) && b.Environment.Antialiasing.UsesFXAA() {
			s.opts.FXAA = FXAAOn
		} else {
			s.opts.FXAA = FXAAOff
		}
	}
	return s, nil
}

// Options returns the session's options with defaults applied.
func (s *Session) Options() Options { return s.opts }

// DeviceInfo returns the device the session renders on.
func (s *Session) DeviceInfo() DeviceInfo { return s.info }

// noHardwareGPUError is the hardware renderer's constructor failing: the machine or the program has no hardware GPU.
type noHardwareGPUError struct{ err error }

func (e noHardwareGPUError) Error() string { return e.err.Error() }

// openTarget makes the session's main renderer with a surface of surfaceDepth and surfaceMSAA and, on a hardware device, checks it can draw the session's frames of w x h with msaa and depth; a failing constructor is returned as noHardwareGPUError.
func (s *Session) openTarget(w, h int, surfaceDepth gpu.TextureFormat, surfaceMSAA, msaa int, depth gpu.TextureFormat) (renderTarget, error) {
	t, err := s.newTarget(w, h, surfaceDepth, surfaceMSAA)
	if err != nil {
		return nil, noHardwareGPUError{err}
	}
	if s.info.Device == DeviceGPU {
		if gap := hardwareGap(t.Device(), s.opts, w, h, msaa, depth); gap != "" {
			t.Close()
			return nil, errors.New(gap)
		}
	}
	return t, nil
}

func anyCameraHasDOF(b *scenemodel.Built) bool {
	for _, c := range b.Cameras {
		if _, ok := c.DepthOfField(nil, 1); ok {
			return true
		}
	}
	return false
}

func (s *Session) outW() int { return s.opts.Region.Dx() }
func (s *Session) outH() int { return s.opts.Region.Dy() }

func (s *Session) regionCamera(cam *scene3d.Camera) *scene3d.Camera {
	if s.opts.Region == image.Rect(0, 0, s.opts.W, s.opts.H) {
		return cam
	}
	regional := *cam
	fw, fh := float32(s.opts.W), float32(s.opts.H)
	regional.Projection.Region = scene3d.ProjectionRegion{
		MinX: float32(s.opts.Region.Min.X) / fw,
		MinY: float32(s.opts.Region.Min.Y) / fh,
		MaxX: float32(s.opts.Region.Max.X) / fw,
		MaxY: float32(s.opts.Region.Max.Y) / fh,
	}
	return &regional
}

func (s *Session) open(msaa int) error {
	w, h := s.outW()*s.opts.SS, s.outH()*s.opts.SS
	hasVolumes := len(s.built.FogVolumes) > 0 || len(s.built.SmokeDomains) > 0
	if s.opts.Transparent && hasVolumes {
		return errors.New("render: -transparent cannot be used with local fog volumes or smoke domains")
	}
	shading, _ := ParseShading(s.opts.Shading)
	isLit := shading == scenemodel.ShadingLit
	hasSSR := isLit && s.built.Environment.HasSSR
	hasDOF := isLit && anyCameraHasDOF(s.built)
	if hasSSR && msaa > 1 {
		return errors.New("render: environment.ssr requires -msaa 1")
	}
	if hasDOF && msaa > 1 {
		return errors.New("render: camera.dof requires -msaa 1")
	}
	depthFmt := gpu.FormatDepth24Plus
	if hasSSR || hasDOF || (isLit && hasVolumes) {
		depthFmt = gpu.FormatDepth32Float
	}
	s.depthFormat = depthFmt

	if s.opts.Format == FormatPNG16 || IsLinearFormat(s.opts.Format) || s.opts.ToneMap == ToneMapFalseColor {
		return s.openPNG16(w, h, msaa, depthFmt)
	}

	usePost := isLit && !s.opts.Transparent && (s.built.Environment.RequiresToneMapPass() || hasVolumes)
	if usePost {
		sr, err := s.openTarget(w, h, gpu.FormatDepth24Plus, 1, msaa, depthFmt)
		if err != nil {
			return err
		}
		dev := sr.Device()
		post, err := scenemodel.NewPostTarget(nil, dev, s.built, scenemodel.PostTargetOptions{
			Label:        "kiln.post",
			Width:        w,
			Height:       h,
			SampleCount:  msaa,
			TargetFormat: gpu.FormatUndefined,
			DepthFormat:  depthFmt,
		})
		if err != nil {
			sr.Close()
			return fmt.Errorf("render: %w", err)
		}
		if got := post.SampleCount(); got != msaa {
			_ = post.Close()
			sr.Close()
			return fmt.Errorf("render: the HDR target resolved msaa %d to %d", msaa, got)
		}
		r, err := scenemodel.NewRenderer(nil, dev, s.built, scenemodel.RendererOptions{
			Label:                  "kiln",
			ColorFormat:            post.ColorFormat(),
			DepthFormat:            post.DepthFormat(),
			SampleCount:            msaa,
			ShadowResolution:       uint32(s.opts.ShadowRes),
			FogVolumeShadowSamples: s.opts.FogShadowSamples,
			LinearOutput:           true,
			OutlinePixelScale:      float32(s.opts.SS),
		})
		if err != nil {
			_ = post.Close()
			sr.Close()
			return fmt.Errorf("render: %w", err)
		}
		if got := r.SampleCount(); got != msaa {
			_ = r.Close()
			_ = post.Close()
			sr.Close()
			return fmt.Errorf("render: the scene renderer resolved msaa %d to %d", msaa, got)
		}
		r.SetViewport(float32(w), float32(h))
		s.sr, s.post, s.r = sr, post, r
		return nil
	}

	// The hardware renderer's surface is single-sampled, so a multisampled hardware frame renders into msaaRT and resolves there.
	surfaceDepth, surfaceMSAA := depthFmt, msaa
	if s.info.Device == DeviceGPU && msaa > 1 {
		surfaceDepth, surfaceMSAA = gpu.FormatUndefined, 1
	}
	sr, err := s.openTarget(w, h, surfaceDepth, surfaceMSAA, msaa, depthFmt)
	if err != nil {
		return err
	}
	var msaaRT *gpu.RenderTarget
	if s.info.Device == DeviceGPU && msaa > 1 {
		msaaRT, err = sr.Device().CreateRenderTarget(nil, gpu.RenderTargetDesc{
			Label:       "kiln.msaa",
			Width:       uint32(w),
			Height:      uint32(h),
			ColorFormat: sr.Device().SurfaceFormat(),
			DepthFormat: depthFmt,
			SampleCount: msaa,
		})
		if err != nil {
			sr.Close()
			return fmt.Errorf("render: msaa target: %w", err)
		}
	}
	closeAll := func() {
		if msaaRT != nil {
			_ = msaaRT.Close()
		}
		sr.Close()
	}
	r, err := scenemodel.NewRenderer(nil, sr.Device(), s.built, scenemodel.RendererOptions{
		Label:                  "kiln",
		DepthFormat:            depthFmt,
		SampleCount:            msaa,
		ShadowResolution:       uint32(s.opts.ShadowRes),
		FogVolumeShadowSamples: s.opts.FogShadowSamples,
		OutlinePixelScale:      float32(s.opts.SS),
	})
	if err != nil {
		closeAll()
		return fmt.Errorf("render: %w", err)
	}
	if got := r.SampleCount(); got != msaa {
		_ = r.Close()
		closeAll()
		return fmt.Errorf("render: the scene renderer resolved msaa %d to %d", msaa, got)
	}
	r.SetShading(shading)
	if s.opts.DepthFar > 0 {
		r.SetDepthRange(s.opts.DepthNear, s.opts.DepthFar)
	}
	s.sr, s.post, s.msaaRT, s.r = sr, nil, msaaRT, r
	return nil
}

// dofFor returns the camera's resolved depth-of-field config when cam matches a built camera object that enables DOF.
func (s *Session) dofFor(cam *scene3d.Camera) (render3d.DepthOfFieldConfig, bool) {
	if s.built == nil || cam == nil {
		return render3d.DepthOfFieldConfig{}, false
	}
	for _, c := range s.built.Cameras {
		if c == nil || c.Doc.DOF == nil || c.Doc.DOF.MaxBlur <= 0 || c.Node == nil {
			continue
		}
		if c.Node.WorldTransform().Pos == cam.Pos {
			return c.DepthOfField(cam, float32(s.opts.SS))
		}
	}
	return render3d.DepthOfFieldConfig{}, false
}

// Camera returns the scene's active camera with the session's aspect ratio. Call it after posing the scene, so an animated camera node is read at its current transform.
func (s *Session) Camera() (*scene3d.Camera, bool) {
	return s.built.ActiveCamera(float32(s.opts.W) / float32(s.opts.H))
}

// Frame renders the scene's current pose from cam and returns the W x H image. It returns ErrEmptyRender, together with the image and stats, when nothing was drawn.
func (s *Session) Frame(cam *scene3d.Camera) (*image.RGBA, Stats, error) {
	if s.closed {
		return nil, Stats{}, errors.New("render: Frame on a closed session")
	}
	if cam == nil {
		return nil, Stats{}, errors.New("render: nil camera")
	}
	switch s.opts.Shading {
	case ShadingFaceOrientation, ShadingUV, ShadingMatcap, ShadingAO, ShadingWeights:
		start := time.Now()
		var (
			img   *image.RGBA
			empty bool
		)
		switch s.opts.Shading {
		case ShadingFaceOrientation:
			img, empty = RenderFaceOrientation(s.built, cam, s.opts.W, s.opts.H, s.opts.Region)
		case ShadingUV:
			img, empty = RenderUVChecker(s.built, cam, s.opts.W, s.opts.H, s.opts.Region)
		case ShadingMatcap:
			img, empty = RenderMatcap(s.built, cam, s.opts.W, s.opts.H, s.opts.Region, s.opts.Matcap)
		case ShadingAO:
			img, empty = RenderAO(s.built, cam, s.opts.W, s.opts.H, s.opts.Region)
		case ShadingWeights:
			img, empty = RenderSkinWeights(s.built, cam, s.opts.W, s.opts.H, s.opts.Region)
		}
		st := Stats{Width: s.outW(), Height: s.outH(), SS: 1, MSAA: 1, Elapsed: time.Since(start), Device: s.info.Device, Backend: s.info.Backend}
		if empty {
			return img, st, ErrEmptyRender
		}
		return img, st, nil
	}
	if s.opts.Format == FormatPNG16 || IsLinearFormat(s.opts.Format) || s.opts.ToneMap == ToneMapFalseColor {
		_, img8, st, err := s.Frame16(cam)
		return img8, st, err
	}
	start := time.Now()
	rcam := s.regionCamera(cam)
	ps, err := s.prepareFresh(s.r, rcam)
	if err != nil {
		return nil, Stats{}, fmt.Errorf("render: %w", err)
	}
	bg := s.r.ClearColor(ClearColor)
	if s.opts.Transparent {
		bg = core.Color(0)
	}
	dev := s.sr.Device()
	enc := dev.BeginEncoder()

	var closers []func() error
	defer func() {
		for _, c := range closers {
			_ = c()
		}
	}()

	var dof render3d.DepthOfFieldConfig
	var hasDOF bool
	if s.opts.Shading == ShadingLit || s.opts.Shading == ShadingClay {
		dof, hasDOF = s.dofFor(rcam)
	}
	switch {
	case s.opts.Transparent:
		closers, err = s.recordTransparent(enc)
	case s.post != nil:
		closers, err = s.recordHDR(enc, bg, dof, hasDOF)
	default:
		closers, err = s.recordDirect(enc, bg, dof, hasDOF)
	}
	if err != nil {
		return nil, Stats{}, fmt.Errorf("render: %w", err)
	}
	dev.Submit(enc.Finish())
	s.sr.WaitIdle()
	if err := s.sr.LastError(); err != nil {
		return nil, Stats{}, fmt.Errorf("render: %s gpu: %w", s.deviceLabel(), err)
	}
	var raw *image.RGBA
	if s.msaaRT != nil {
		raw, err = readRGBA8(s.sr, s.msaaRT.Resolve, s.outW()*s.opts.SS, s.outH()*s.opts.SS)
	} else {
		raw, err = surfaceImage(s.sr)
	}
	if err != nil {
		return nil, Stats{}, fmt.Errorf("render: %s gpu readback: %w", s.deviceLabel(), err)
	}
	checkBg := bg
	if s.post != nil && s.built.Environment.SkyKind == sceneformat.SkyColor {
		checkBg = s.built.Environment.SkyClearColor
	}
	empty := ps.VisibleItems == 0 && ps.Particles == 0 || uniform(raw, rgba8(checkBg))
	img := downsample(raw, s.opts.SS)
	if (s.opts.Shading == ShadingLit || s.opts.Shading == ShadingClay) && s.built.Environment.ScreenEffects != nil && s.built.Environment.ScreenEffects.Len() > 0 {
		if img == raw {
			cp := image.NewRGBA(raw.Bounds())
			copy(cp.Pix, raw.Pix)
			img = cp
		}
		if img, err = s.built.ApplyScreenEffects(img); err != nil {
			return nil, Stats{}, fmt.Errorf("render: screen effects: %w", err)
		}
	}
	if s.opts.FXAA == FXAAOn {
		img = render3d.ApplyFXAA(img, render3d.DefaultFXAAOptions())
	}
	st := Stats{
		Width: s.outW(), Height: s.outH(), SS: s.opts.SS, MSAA: s.opts.MSAA,
		FXAA: s.opts.FXAA == FXAAOn, FogShadowSamples: s.opts.FogShadowSamples,
		TotalItems: ps.TotalItems, VisibleItems: ps.VisibleItems, CulledItems: ps.CulledItems,
		DrawCalls: ps.TotalDrawCalls, Triangles: ps.Triangles, Particles: ps.Particles, Emitters: s.emitters(),
		Elapsed: time.Since(start), Device: s.info.Device, Backend: s.info.Backend,
	}
	if empty {
		return img, st, ErrEmptyRender
	}
	return img, st, nil
}

func (s *Session) recordDirect(enc *gpu.Encoder, bg core.Color, dof render3d.DepthOfFieldConfig, hasDOF bool) (closers []func() error, err error) {
	dev := s.sr.Device()
	w, h := uint32(s.outW()*s.opts.SS), uint32(s.outH()*s.opts.SS)
	if err := s.r.RecordDepthPrepass(enc); err != nil {
		return nil, err
	}
	if !s.r.HasSSR() && !hasDOF {
		s.r.RecordScene(enc, s.mainPassDesc("kiln", bg))
		return nil, nil
	}
	// SSR and DOF read the scene's colour and depth, so the scene draws offscreen in the surface format the renderer was built for, and the last pass writes the surface.
	sceneRT, err := dev.CreateRenderTarget(nil, gpu.RenderTargetDesc{
		Label:       "kiln.scene",
		Width:       w,
		Height:      h,
		ColorFormat: dev.SurfaceFormat(),
		DepthFormat: s.depthFormat,
	})
	if err != nil {
		return closers, err
	}
	closers = append(closers, sceneRT.Close)
	s.r.RecordScene(enc, gpu.RenderPassDesc{
		Label:            "kiln",
		ColorAttachments: []gpu.ColorAttachment{{Texture: sceneRT.Color, LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore, ClearColor: bg}},
		DepthStencil:     &gpu.DepthStencilAttachment{Texture: sceneRT.Depth, DepthLoadOp: gpu.LoadClear, DepthStoreOp: gpu.StoreStore, ClearDepth: 1},
	})
	colorTex := sceneRT.Color
	if s.r.HasSSR() {
		if !hasDOF {
			return closers, s.r.RecordPost(enc, sceneRT.Color, sceneRT.Depth, nil)
		}
		ssrRT, err := dev.CreateRenderTarget(nil, gpu.RenderTargetDesc{
			Label:       "kiln.ssr.out",
			Width:       w,
			Height:      h,
			ColorFormat: dev.SurfaceFormat(),
		})
		if err != nil {
			return closers, err
		}
		closers = append(closers, ssrRT.Close)
		if err := s.r.RecordPost(enc, sceneRT.Color, sceneRT.Depth, ssrRT.Color); err != nil {
			return closers, err
		}
		colorTex = ssrRT.Color
	}
	dofPass, err := render3d.NewDepthOfFieldPass(nil, dev, render3d.DepthOfFieldPassOptions{
		Label:        "kiln.dof",
		Width:        w,
		Height:       h,
		ColorFormat:  gpu.FormatUndefined,
		OutputFormat: gpu.FormatUndefined,
		Config:       dof,
	})
	if err != nil {
		return closers, err
	}
	closers = append(closers, dofPass.Close)
	return closers, dofPass.Apply(dev, enc, colorTex, sceneRT.Depth, nil)
}

// mainPassDesc is the render pass of the main scene draw: the surface, or the offscreen multisampled target of a hardware session.
func (s *Session) mainPassDesc(label string, bg core.Color) gpu.RenderPassDesc {
	desc := gpu.RenderPassDesc{
		Label:            label,
		ColorAttachments: []gpu.ColorAttachment{{LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore, ClearColor: bg}},
		DepthStencil:     &gpu.DepthStencilAttachment{DepthLoadOp: gpu.LoadClear, DepthStoreOp: gpu.StoreDiscard, ClearDepth: 1},
	}
	if s.msaaRT != nil {
		desc.ColorAttachments[0].Texture = s.msaaRT.Color
		desc.ColorAttachments[0].ResolveTarget = s.msaaRT.Resolve
		desc.DepthStencil.Texture = s.msaaRT.Depth
	}
	return desc
}

// deviceLabel names the session's device in errors.
func (s *Session) deviceLabel() string {
	if s.info.Device == DeviceGPU {
		return "hardware"
	}
	return "software"
}

func (s *Session) recordHDR(enc *gpu.Encoder, bg core.Color, dof render3d.DepthOfFieldConfig, hasDOF bool) (closers []func() error, err error) {
	dev := s.sr.Device()
	if err := s.r.RecordDepthPrepass(enc); err != nil {
		return nil, err
	}
	s.r.RecordScene(enc, s.post.RenderPassDesc(bg))
	colorTex := s.post.HDRTarget().ColorTexture()
	w, h := s.post.HDRTarget().Width(), s.post.HDRTarget().Height()
	if s.r.HasSSR() {
		ssrOut, err := dev.CreateRenderTarget(nil, gpu.RenderTargetDesc{Label: "kiln.ssr.out", Width: w, Height: h, ColorFormat: s.post.ColorFormat()})
		if err != nil {
			return closers, err
		}
		closers = append(closers, ssrOut.Close)
		if err := s.r.RecordPost(enc, colorTex, s.post.DepthTexture(), ssrOut.Color); err != nil {
			return closers, err
		}
		colorTex = ssrOut.Color
	}
	if hasDOF {
		dofPass, err := render3d.NewDepthOfFieldPass(nil, dev, render3d.DepthOfFieldPassOptions{
			Label: "kiln.dof", Width: w, Height: h, ColorFormat: s.post.ColorFormat(), OutputFormat: s.post.ColorFormat(), Config: dof,
		})
		if err != nil {
			return closers, err
		}
		closers = append(closers, dofPass.Close)
		blurred, err := dev.CreateRenderTarget(nil, gpu.RenderTargetDesc{Label: "kiln.dof.out", Width: w, Height: h, ColorFormat: s.post.ColorFormat()})
		if err != nil {
			return closers, err
		}
		closers = append(closers, blurred.Close)
		if err := dofPass.Apply(dev, enc, colorTex, s.post.DepthTexture(), blurred.Color); err != nil {
			return closers, err
		}
		colorTex = blurred.Color
	}
	if s.post.HasBloom() {
		colorTex, err = s.post.ApplyBloom(enc, colorTex)
		if err != nil {
			return closers, err
		}
	}
	// Each kiln frame is rendered on its own, so auto exposure converges on it instead of adapting from the frame before; frames then do not depend on render order or on which replica drew them.
	if err := s.post.ConvergeAutoExposure(enc, colorTex); err != nil {
		return closers, err
	}
	pass := enc.BeginRenderPass(gpu.RenderPassDesc{ColorAttachments: []gpu.ColorAttachment{{LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore}}})
	if pass == nil {
		return closers, errors.New("failed to begin post tonemap pass")
	}
	if err := s.post.ResolveTexture(pass, colorTex); err != nil {
		pass.End()
		return closers, err
	}
	pass.End()
	return closers, nil
}

// Visible reports whether any part of the scene object objectID survived culling in the most recent frame.
func (s *Session) Visible(objectID string) bool {
	return s.r != nil && s.r.Visible(objectID)
}

// prepareFresh prepares r to draw the scene's current pose, with the emitters of Options.Particles3D, through cam after clearing what r kept from its earlier frames: the level each object drew at, which LOD hysteresis holds inside its deadband, and the visibility and visibility-range hysteresis history. A frame so depends only on the pose, the camera and the session options, never on the frames before it, so frames render the same alone, in any order, or on separate replicas of the scene.
// emitters counts the particles3d emitters a frame draws from: the scene's and those Options.Particles3D returns.
func (s *Session) emitters() int {
	n := len(s.built.Emitters3D)
	if s.opts.Particles3D != nil {
		n += len(s.opts.Particles3D())
	}
	return n
}

func (s *Session) prepareFresh(r *scenemodel.Renderer, cam *scene3d.Camera) (render3d.RenderStats, error) {
	if s.opts.Particles3D != nil {
		r.SetParticles3D(s.opts.Particles3D()...)
	}
	r.ResetLODHistory()
	r.ResetVisibility()
	return r.PrepareScene(cam)
}

// recordTransparent draws the scene over transparent black without the skybox so background pixels stay alpha 0 while sky IBL still lights surfaces.
func (s *Session) recordTransparent(enc *gpu.Encoder) (closers []func() error, err error) {
	if err := s.r.RecordDepthPrepass(enc); err != nil {
		return nil, err
	}
	s.r.RecordShadows(enc)
	if s.r.HasTransmission() {
		if err := s.r.RecordTransmissionBackground(enc, core.Color(0), func(*gpu.RenderPass) {}); err != nil {
			return nil, err
		}
	}
	pass := enc.BeginRenderPass(s.mainPassDesc("kiln.transparent", core.Color(0)))
	if pass == nil {
		return nil, errors.New("failed to begin transparent render pass")
	}
	s.r.Draw(pass)
	pass.End()
	return nil, nil
}

// Close releases the scene renderer, post target, offscreen targets, then the device. It is safe to call more than once.
func (s *Session) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	var err error
	if s.r != nil {
		err = errors.Join(err, s.r.Close())
	}
	if s.auxR != nil {
		err = errors.Join(err, s.auxR.Close())
	}
	if s.post != nil {
		err = errors.Join(err, s.post.Close())
	}
	if s.hdrRT != nil {
		err = errors.Join(err, s.hdrRT.Close())
	}
	if s.msaaRT != nil {
		err = errors.Join(err, s.msaaRT.Close())
	}
	if s.sr != nil {
		s.sr.Close()
	}
	if s.auxSR != nil {
		s.auxSR.Close()
	}
	if s.restoreClay != nil {
		s.restoreClay()
		s.restoreClay = nil
	}
	if s.restoreColor != nil {
		s.restoreColor()
		s.restoreColor = nil
	}
	s.r, s.auxR, s.post, s.hdrRT, s.msaaRT, s.sr, s.auxSR = nil, nil, nil, nil, nil, nil, nil
	return err
}

// rgba8 converts c (0xRRGGBBAA) to the 8-bit pixel the software device stores when it clears an RGBA8 target with c (nsgo internal/driver/gpu_software.go clearColorBuffer).
func rgba8(c core.Color) color.RGBA {
	return color.RGBA{R: uint8(c >> 24), G: uint8(c >> 16), B: uint8(c >> 8), A: uint8(c)}
}

// uniform reports whether every pixel of img equals c.
func uniform(img *image.RGBA, c color.RGBA) bool {
	b := img.Bounds()
	want := [4]uint8{c.R, c.G, c.B, c.A}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		row := img.Pix[img.PixOffset(b.Min.X, y):img.PixOffset(b.Max.X, y)]
		for i := 0; i < len(row); i += 4 {
			if [4]uint8(row[i:i+4]) != want {
				return false
			}
		}
	}
	return true
}

// downsample box-averages each n x n block of src into one pixel, rounding to nearest, so the result is exact integer arithmetic on every architecture. With n == 1 it returns src.
func downsample(src *image.RGBA, n int) *image.RGBA {
	if n == 1 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx()/n, b.Dy()/n
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	area := uint32(n * n)
	for y := range h {
		for x := range w {
			var sum [4]uint32
			for sy := range n {
				off := src.PixOffset(b.Min.X+x*n, b.Min.Y+y*n+sy)
				for sx := range n {
					p := src.Pix[off+sx*4 : off+sx*4+4]
					sum[0] += uint32(p[0])
					sum[1] += uint32(p[1])
					sum[2] += uint32(p[2])
					sum[3] += uint32(p[3])
				}
			}
			d := dst.Pix[dst.PixOffset(x, y):]
			for c := range 4 {
				d[c] = uint8((sum[c] + area/2) / area)
			}
		}
	}
	return dst
}
