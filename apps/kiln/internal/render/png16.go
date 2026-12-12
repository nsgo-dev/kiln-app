package render

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"time"

	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/scene3d"
	"github.com/nsgo-dev/game/pkg/sceneformat"
	"github.com/nsgo-dev/game/pkg/scenemodel"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

func (s *Session) openPNG16(w, h, msaa int, depthFmt gpu.TextureFormat) error {
	sr, err := s.openTarget(w, h, gpu.FormatDepth24Plus, 1, msaa, depthFmt)
	if err != nil {
		return err
	}
	dev := sr.Device()
	if !dev.SupportsFormat(gpu.FormatRGBA16Float) {
		sr.Close()
		return errors.New("render: software device does not support FormatRGBA16Float for -format png16")
	}
	rt, err := dev.CreateRenderTarget(nil, gpu.RenderTargetDesc{
		Label:       "kiln.png16",
		Width:       uint32(w),
		Height:      uint32(h),
		ColorFormat: gpu.FormatRGBA16Float,
		DepthFormat: depthFmt,
		SampleCount: msaa,
	})
	if err != nil {
		sr.Close()
		return fmt.Errorf("render: png16 target: %w", err)
	}
	r, err := scenemodel.NewRenderer(nil, dev, s.built, scenemodel.RendererOptions{
		Label:                  "kiln",
		ColorFormat:            gpu.FormatRGBA16Float,
		DepthFormat:            depthFmt,
		SampleCount:            msaa,
		ShadowResolution:       uint32(s.opts.ShadowRes),
		FogVolumeShadowSamples: s.opts.FogShadowSamples,
		LinearOutput:           true,
		OutlinePixelScale:      float32(s.opts.SS),
	})
	if err != nil {
		_ = rt.Close()
		sr.Close()
		return fmt.Errorf("render: %w", err)
	}
	if got := r.SampleCount(); got != msaa {
		_ = r.Close()
		_ = rt.Close()
		sr.Close()
		return fmt.Errorf("render: the scene renderer resolved msaa %d to %d", msaa, got)
	}
	shading, _ := ParseShading(s.opts.Shading)
	r.SetShading(shading)
	if s.opts.DepthFar > 0 {
		r.SetDepthRange(s.opts.DepthNear, s.opts.DepthFar)
	}
	r.SetViewport(float32(w), float32(h))
	s.sr, s.hdrRT, s.r = sr, rt, r
	return nil
}

// FrameImage renders one frame in the session's configured format, returning the output image (*image.RGBA for png, *image.RGBA64 for png16) alongside an 8-bit *image.RGBA preview for contact sheets, GIFs and diagnostics.
func (s *Session) FrameImage(cam *scene3d.Camera) (image.Image, *image.RGBA, Stats, error) {
	if s.opts.Format == FormatPNG16 {
		img16, img8, st, err := s.Frame16(cam)
		return img16, img8, st, err
	}
	img, st, err := s.Frame(cam)
	return img, img, st, err
}

// Frame16 renders the scene into a linear RGBA16Float target, tone-maps on the CPU with Environment.ToneMap, supersample-averages in float space, and returns both the 16-bit *image.RGBA64 and an 8-bit *image.RGBA quantisation.
func (s *Session) Frame16(cam *scene3d.Camera) (*image.RGBA64, *image.RGBA, Stats, error) {
	if s.closed {
		return nil, nil, Stats{}, errors.New("render: Frame16 on a closed session")
	}
	if cam == nil {
		return nil, nil, Stats{}, errors.New("render: nil camera")
	}
	if s.hdrRT == nil {
		return nil, nil, Stats{}, errors.New("render: Frame16 requires FormatPNG16")
	}
	start := time.Now()
	rcam := s.regionCamera(cam)
	ps, err := s.prepareFresh(s.r, rcam)
	if err != nil {
		return nil, nil, Stats{}, fmt.Errorf("render: %w", err)
	}

	rw, rh := s.outW()*s.opts.SS, s.outH()*s.opts.SS
	dev := s.sr.Device()
	enc := dev.BeginEncoder()

	var closers []func() error
	defer func() {
		for _, c := range closers {
			_ = c()
		}
	}()

	if err := s.r.RecordDepthPrepass(enc); err != nil {
		return nil, nil, Stats{}, fmt.Errorf("render: %w", err)
	}

	depthStore := gpu.StoreDiscard
	if s.r.HasSSR() || anyCameraHasDOF(s.built) || len(s.built.FogVolumes) > 0 || len(s.built.SmokeDomains) > 0 {
		depthStore = gpu.StoreStore
	}
	passDesc := gpu.RenderPassDesc{
		Label: "kiln.png16",
		ColorAttachments: []gpu.ColorAttachment{{
			Texture:       s.hdrRT.Color,
			ResolveTarget: s.hdrRT.Resolve,
			LoadOp:        gpu.LoadClear,
			StoreOp:       gpu.StoreStore,
			ClearColor:    core.Color(0),
		}},
		DepthStencil: &gpu.DepthStencilAttachment{
			Texture:      s.hdrRT.Depth,
			DepthLoadOp:  gpu.LoadClear,
			DepthStoreOp: depthStore,
			ClearDepth:   1,
		},
	}

	if s.opts.Transparent {
		s.r.RecordShadows(enc)
		if s.r.HasTransmission() {
			if err := s.r.RecordTransmissionBackground(enc, core.Color(0), func(*gpu.RenderPass) {}); err != nil {
				return nil, nil, Stats{}, fmt.Errorf("render: %w", err)
			}
		}
		pass := enc.BeginRenderPass(passDesc)
		if pass == nil {
			return nil, nil, Stats{}, errors.New("render: failed to begin png16 transparent render pass")
		}
		s.r.Draw(pass)
		pass.End()
	} else {
		s.r.RecordScene(enc, passDesc)
	}

	readTex := s.hdrRT.Color
	if s.hdrRT.Resolve != nil {
		readTex = s.hdrRT.Resolve
	}
	if !s.opts.Transparent {
		if s.r.HasSSR() {
			ssrOut, err := dev.CreateRenderTarget(nil, gpu.RenderTargetDesc{
				Label: "kiln.png16.ssr", Width: uint32(rw), Height: uint32(rh), ColorFormat: gpu.FormatRGBA16Float,
			})
			if err != nil {
				return nil, nil, Stats{}, fmt.Errorf("render: %w", err)
			}
			closers = append(closers, ssrOut.Close)
			if err := s.r.RecordPost(enc, readTex, s.hdrRT.Depth, ssrOut.Color); err != nil {
				return nil, nil, Stats{}, fmt.Errorf("render: %w", err)
			}
			readTex = ssrOut.Color
		}
		if dof, hasDOF := s.dofFor(rcam); hasDOF && (s.opts.Shading == ShadingLit || s.opts.Shading == ShadingClay) {
			dofPass, err := render3d.NewDepthOfFieldPass(nil, dev, render3d.DepthOfFieldPassOptions{
				Label: "kiln.png16.dof", Width: uint32(rw), Height: uint32(rh),
				ColorFormat: gpu.FormatRGBA16Float, OutputFormat: gpu.FormatRGBA16Float, Config: dof,
			})
			if err != nil {
				return nil, nil, Stats{}, fmt.Errorf("render: %w", err)
			}
			closers = append(closers, dofPass.Close)
			dofOut, err := dev.CreateRenderTarget(nil, gpu.RenderTargetDesc{
				Label: "kiln.png16.dof.out", Width: uint32(rw), Height: uint32(rh), ColorFormat: gpu.FormatRGBA16Float,
			})
			if err != nil {
				return nil, nil, Stats{}, fmt.Errorf("render: %w", err)
			}
			closers = append(closers, dofOut.Close)
			if err := dofPass.Apply(dev, enc, readTex, s.hdrRT.Depth, dofOut.Color); err != nil {
				return nil, nil, Stats{}, fmt.Errorf("render: %w", err)
			}
			readTex = dofOut.Color
		}
		if s.built.Environment.HasBloom {
			bloomPass, err := render3d.NewBloomPass(nil, dev, render3d.BloomPassOptions{
				Label: "kiln.png16.bloom", Width: uint32(rw), Height: uint32(rh),
				ColorFormat: gpu.FormatRGBA16Float, OutputFormat: gpu.FormatRGBA16Float,
				Config: s.built.Environment.Bloom,
			})
			if err != nil {
				return nil, nil, Stats{}, fmt.Errorf("render: %w", err)
			}
			closers = append(closers, bloomPass.Close)
			bloomOut, err := dev.CreateRenderTarget(nil, gpu.RenderTargetDesc{
				Label: "kiln.png16.bloom.out", Width: uint32(rw), Height: uint32(rh), ColorFormat: gpu.FormatRGBA16Float,
			})
			if err != nil {
				return nil, nil, Stats{}, fmt.Errorf("render: %w", err)
			}
			closers = append(closers, bloomOut.Close)
			if err := bloomPass.Apply(dev, enc, readTex, bloomOut.Color); err != nil {
				return nil, nil, Stats{}, fmt.Errorf("render: %w", err)
			}
			readTex = bloomOut.Color
		}
	}

	dev.Submit(enc.Finish())

	var readErr error
	s.readScratch = s.readScratch[:0]
	dev.ReadTexture(readTex, gpu.TextureRegion{Width: uint32(rw), Height: uint32(rh)}, func(raw []byte, err error) {
		readErr = err
		s.readScratch = append(s.readScratch[:0], raw...)
	})
	s.sr.WaitIdle()
	if err := s.sr.LastError(); err != nil {
		return nil, nil, Stats{}, fmt.Errorf("render: %s gpu: %w", s.deviceLabel(), err)
	}
	if readErr != nil {
		return nil, nil, Stats{}, fmt.Errorf("render: png16 readback: %w", readErr)
	}
	if want := rw * rh * 8; len(s.readScratch) < want {
		return nil, nil, Stats{}, fmt.Errorf("render: png16 readback returned %d bytes, want %d", len(s.readScratch), want)
	}

	img16, img8, allClear := s.resolvePNG16(s.readScratch, rw, rh)
	empty := ps.VisibleItems == 0 && ps.Particles == 0 || allClear
	if s.opts.FXAA == FXAAOn {
		img8 = render3d.ApplyFXAA(img8, render3d.DefaultFXAAOptions())
	}
	st := Stats{
		Width: s.outW(), Height: s.outH(), SS: s.opts.SS, MSAA: s.opts.MSAA,
		FXAA: s.opts.FXAA == FXAAOn, FogShadowSamples: s.opts.FogShadowSamples,
		TotalItems: ps.TotalItems, VisibleItems: ps.VisibleItems, CulledItems: ps.CulledItems,
		DrawCalls: ps.TotalDrawCalls, Triangles: ps.Triangles, Particles: ps.Particles, Emitters: s.emitters(),
		Elapsed: time.Since(start), Device: s.info.Device, Backend: s.info.Backend,
	}
	if empty {
		return img16, img8, st, ErrEmptyRender
	}
	return img16, img8, st, nil
}

// autoExposureEV meters the n linear pixels in raw the way render3d.AutoExposurePass does, by the geometric mean of their Rec. 709 luminance clamped to [2^-14, 2^14], and returns environment.autoExposure's target exposure in stops. A headless frame has no history, so it is fully adapted, as PostTarget.ConvergeAutoExposure makes it on the 8-bit path. Pixels the scene left empty are the background composited after tone mapping, so they are not metered; a color sky is metered where it shows, as the display pass sees it.
func (s *Session) autoExposureEV(raw []byte, n int) float32 {
	env := s.built.Environment
	isColorSky := env.SkyKind == sceneformat.SkyColor
	const logMin, logMax = -14.0, 14.0
	var sum float64
	var count int
	for i := range n {
		off := i * 8
		r := sanitizeF32(render3d.HalfToFloat32(binary.LittleEndian.Uint16(raw[off+0:])))
		g := sanitizeF32(render3d.HalfToFloat32(binary.LittleEndian.Uint16(raw[off+2:])))
		b := sanitizeF32(render3d.HalfToFloat32(binary.LittleEndian.Uint16(raw[off+4:])))
		a := clamp01f32(render3d.HalfToFloat32(binary.LittleEndian.Uint16(raw[off+6:])))
		switch {
		case isColorSky && !s.opts.Transparent:
			inv := 1 - a
			r, g, b = r+inv*env.SkyColor.X, g+inv*env.SkyColor.Y, b+inv*env.SkyColor.Z
		case a <= 0:
			continue
		case a < 1:
			r, g, b = r/a, g/a, b/a
		}
		lum := 0.2126*float64(r) + 0.7152*float64(g) + 0.0722*float64(b)
		sum += min(max(math.Log2(max(lum, 0)), logMin), logMax)
		count++
	}
	if count == 0 {
		return env.AutoExposure.TargetEV(1)
	}
	return env.AutoExposure.TargetEV(float32(math.Exp2(sum / float64(count))))
}

// resolvePNG16 decodes the rw x rh RGBA16Float buffer, applies CPU tone mapping, composites the background when not transparent, averages each SS x SS block in display-referred float space, and quantises to RGBA64 and RGBA8.
func (s *Session) resolvePNG16(raw []byte, rw, rh int) (*image.RGBA64, *image.RGBA, bool) {
	tm := s.built.Environment.ToneMap
	if !s.built.Environment.ColorAdjust.Enabled {
		tm.Adjust = render3d.ColorAdjust{}
	}
	isFalseColor := s.opts.ToneMap == ToneMapFalseColor
	if env := s.built.Environment; env.HasAutoExposure && !isFalseColor {
		tm.Exposure *= float32(math.Exp2(float64(s.autoExposureEV(raw, rw*rh))))
	}
	mapColor := func(lin math3d.Vec3) math3d.Vec3 {
		if isFalseColor {
			return ApplyFalseColor(lin, tm.Exposure)
		}
		return render3d.ApplyToneMap(lin, tm)
	}
	skyColor := s.built.Environment.SkyColor
	isColorSky := s.built.Environment.SkyKind == sceneformat.SkyColor
	clearC := rgba8(ClearColor)
	clearR := float64(clearC.R) / 255.0
	clearG := float64(clearC.G) / 255.0
	clearB := float64(clearC.B) / 255.0

	display := make([][4]float64, rw*rh)
	allClear := true
	var firstPixel [4]uint16

	for i := range rw * rh {
		off := i * 8
		hr := sanitizeF32(render3d.HalfToFloat32(binary.LittleEndian.Uint16(raw[off+0:])))
		hg := sanitizeF32(render3d.HalfToFloat32(binary.LittleEndian.Uint16(raw[off+2:])))
		hb := sanitizeF32(render3d.HalfToFloat32(binary.LittleEndian.Uint16(raw[off+4:])))
		ha := clamp01f32(render3d.HalfToFloat32(binary.LittleEndian.Uint16(raw[off+6:])))

		var dr, dg, db, da float64
		switch {
		case s.opts.Transparent:
			if ha > 0 {
				lin := math3d.Vec3{X: hr / ha, Y: hg / ha, Z: hb / ha}
				m := mapColor(lin)
				a := float64(ha)
				dr, dg, db, da = float64(m.X)*a, float64(m.Y)*a, float64(m.Z)*a, a
			}
		case isColorSky:
			inv := 1 - ha
			lin := math3d.Vec3{X: hr + inv*skyColor.X, Y: hg + inv*skyColor.Y, Z: hb + inv*skyColor.Z}
			m := mapColor(lin)
			dr, dg, db, da = float64(m.X), float64(m.Y), float64(m.Z), 1
		default:
			switch {
			case ha >= 1:
				m := mapColor(math3d.Vec3{X: hr, Y: hg, Z: hb})
				dr, dg, db, da = float64(m.X), float64(m.Y), float64(m.Z), 1
			case ha <= 0:
				dr, dg, db, da = clearR, clearG, clearB, 1
			default:
				lin := math3d.Vec3{X: hr / ha, Y: hg / ha, Z: hb / ha}
				m := mapColor(lin)
				a := float64(ha)
				inv := 1 - a
				dr = float64(m.X)*a + inv*clearR
				dg = float64(m.Y)*a + inv*clearG
				db = float64(m.Z)*a + inv*clearB
				da = 1
			}
		}
		display[i] = [4]float64{clamp01f64(dr), clamp01f64(dg), clamp01f64(db), clamp01f64(da)}

		q := [4]uint16{quant16(display[i][0]), quant16(display[i][1]), quant16(display[i][2]), quant16(display[i][3])}
		if i == 0 {
			firstPixel = q
		} else if q != firstPixel {
			allClear = false
		}
	}

	// Check whether a uniform image actually matches the expected background color.
	if allClear {
		var bgQ [4]uint16
		switch {
		case s.opts.Transparent:
			bgQ = [4]uint16{0, 0, 0, 0}
		case isColorSky:
			m := render3d.ApplyToneMap(skyColor, tm)
			bgQ = [4]uint16{quant16(float64(m.X)), quant16(float64(m.Y)), quant16(float64(m.Z)), 0xffff}
		default:
			bgQ = [4]uint16{quant16(clearR), quant16(clearG), quant16(clearB), 0xffff}
		}
		if firstPixel != bgQ {
			allClear = false
		}
	}

	w, h, ss := s.outW(), s.outH(), s.opts.SS
	img16 := image.NewRGBA64(image.Rect(0, 0, w, h))
	img8 := image.NewRGBA(image.Rect(0, 0, w, h))
	invArea := 1.0 / float64(ss*ss)
	for y := range h {
		for x := range w {
			var sum [4]float64
			for sy := range ss {
				row := (y*ss + sy) * rw
				for sx := range ss {
					p := display[row+x*ss+sx]
					sum[0] += p[0]
					sum[1] += p[1]
					sum[2] += p[2]
					sum[3] += p[3]
				}
			}
			r, g, b, a := sum[0]*invArea, sum[1]*invArea, sum[2]*invArea, sum[3]*invArea
			r16, g16, b16, a16 := quant16(r), quant16(g), quant16(b), quant16(a)
			// Keep premultiplied invariant r,g,b <= a.
			r16, g16, b16 = min(r16, a16), min(g16, a16), min(b16, a16)
			img16.SetRGBA64(x, y, color.RGBA64{R: r16, G: g16, B: b16, A: a16})

			r8, g8, b8, a8 := quant8(r), quant8(g), quant8(b), quant8(a)
			r8, g8, b8 = min(r8, a8), min(g8, a8), min(b8, a8)
			img8.SetRGBA(x, y, color.RGBA{R: r8, G: g8, B: b8, A: a8})
		}
	}
	return img16, img8, allClear
}

func sanitizeF32(v float32) float32 {
	if math.IsNaN(float64(v)) || v < 0 {
		return 0
	}
	if math.IsInf(float64(v), 0) || v > 65504 {
		return 65504
	}
	return v
}

func clamp01f32(v float32) float32 {
	if math.IsNaN(float64(v)) || v <= 0 {
		return 0
	}
	if v >= 1 {
		return 1
	}
	return v
}

func clamp01f64(v float64) float64 {
	if math.IsNaN(v) || v <= 0 {
		return 0
	}
	if v >= 1 {
		return 1
	}
	return v
}

func quant16(v float64) uint16 {
	return uint16(math.Round(clamp01f64(v) * 65535.0))
}

func quant8(v float64) uint8 {
	return uint8(math.Round(clamp01f64(v) * 255.0))
}
