// Package anim plays a kiln animation, an NSGo Game timeline cutscene (*.cutscene.yaml), on a scene kiln built. Load checks the cutscene and the animation files it names against the scene and reports every problem as a located diagnostic; the Clip it returns poses the scene at any time through cutscene.TimelinePlayer.Seek, a pure function of time; Sweep poses every frame for the IK, seam and pivot checks.
package anim

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/game/pkg/cutscene"
	"github.com/nsgo-dev/game/pkg/loaderr"
	"github.com/nsgo-dev/game/pkg/particles"
	"github.com/nsgo-dev/game/pkg/resource"
	"github.com/nsgo-dev/game/pkg/scene3d"
	"github.com/nsgo-dev/game/pkg/scenemodel"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

// Frame rates kiln accepts.
const (
	DefaultFPS = 12  // the frame rate when -fps is not given
	MaxFPS     = 240 // the highest -fps
)

// What moves an object, as AnimatedBy reports it: the kind of the cutscene track.
const (
	ByActor      = string(cutscene.TrackActor)
	ByAnimation  = string(cutscene.TrackAnimation)
	ByIK         = string(cutscene.TrackIK)
	ByActivation = string(cutscene.TrackActivation)
	ByAim        = string(cutscene.TrackAim)
	BySplineIK   = string(cutscene.TrackSplineIK)
	ByRagdoll    = string(cutscene.TrackRagdoll)
	ByCopy       = string(cutscene.TrackCopy)
	ByDriver     = string(cutscene.TrackDriver)
	ByParent     = string(cutscene.TrackParent)
	BySpring     = string(cutscene.TrackSpring)
	BySimulation = string(cutscene.TrackSimulation)
	ByStretch    = string(cutscene.TrackStretch)
)

// is3DAnimProperty reports whether a resource.Animation track property is supported by NSGo Game's 3D timeline player: transform fields, light.*, camera.*, material.*, or morph.*.
func is3DAnimProperty(prop string, isFrame, isColor bool) bool {
	if isFrame {
		return false
	}
	if slices.Contains(TransformProps, prop) {
		return !isColor
	}
	if strings.HasPrefix(prop, "light.") || strings.HasPrefix(prop, "material.") {
		return true
	}
	if strings.HasPrefix(prop, "camera.") || strings.HasPrefix(prop, "morph.") {
		return !isColor
	}
	return false
}

// TransformProps are the animation properties that move a 3D object, in the order the authoring guide lists them. Rotations are radians.
var TransformProps = []string{"x", "y", "posZ", "rotX", "rotY", "rotZ", "scaleX", "scaleY", "scaleZ"}

var propList = strings.Join(TransformProps, ", ")

// minBone is the shortest bone, in metres, an ik track may have.
const minBone = 1e-6

// Fixes of the findings Load reports.
const (
	fixCutscene = "correct the field; see the animation chapter of the authoring guide"
	fixKind     = "kiln plays timeline cutscenes: set version: 2 and kind: timeline, with length and tracks"
)

// Options configures Load and LoadFS.
type Options struct {
	// FPS is the frame rate: frame n is posed at t = (n-1)/FPS. Zero means DefaultFPS.
	FPS int
	// Loop says the clip repeats, so the pose at t = length must equal the pose at t = 0; Sweep then checks the seam.
	Loop bool
	// Aspect is the viewport's width over its height, which a cutscene camera projects with. Zero means 16/9.
	Aspect float32
	// FS, when non-nil, is the filesystem used by LoadFS to read the cutscene and its referenced animation files.
	FS fs.FS
}

// Clip is a timeline cutscene bound to a built scene by NSGo Game's timeline player.
type Clip struct {
	File     string            // the cutscene file as given to Load
	Data     []byte            // its bytes
	Cutscene cutscene.Cutscene // as cutscene.Parse read it
	// Root is the directory the cutscene's paths (scene, animation) resolve against: the one from which scene names the scene being rendered, else the cutscene's own directory.
	Root  string
	Anims []*AnimFile // the animation files the cutscene plays, in the order it names them

	FPS    int
	Loop   bool
	Frames int // round(length × FPS); frame n (1..Frames) is posed at Time(n)

	sc     *scene.Scene
	aspect float32 // Options.Aspect
	player *cutscene.TimelinePlayer
	anims  map[string]*AnimFile // by the clean path the cutscene names
	by     map[string][]string  // object id -> what moves it
	// modelNodes holds the node-path ids of glTF model nodes the cutscene names, in the order it first names them.
	modelNodes []string
}

// AnimFile is one *.animation.yaml file a cutscene plays.
type AnimFile struct {
	Path string // as the cutscene names it, cleaned, relative to Clip.Root
	File string // the path on disk, for diagnostics
	Data []byte
	Anim *resource.Animation
}

// Load reads the timeline cutscene at file and binds it to the built scene sc. It reports every problem as a diagnostic located in the cutscene or in the animation file at fault: anim-parse and keys-invalid for files NSGo Game does not accept, anim-scene-mismatch when the cutscene's scene is not sc, missing-asset, anim-node-missing, anim-bad-prop, ik-chain-broken, ik-target-in-chain, scaled-joint and anim-rejected for what does not fit the scene. The Clip is nil when any of them is an error or nothing was built. The error is non-nil only when file cannot be read.
func Load(file string, sc *scene.Scene, o Options) (*Clip, []diag.Diagnostic, error) {
	if o.FS != nil {
		return LoadFS(o.FS, file, sc, o)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, nil, err
	}
	return loadBytes(file, data, nil, sc, o)
}

// LoadFS reads the timeline cutscene at file from fsys and binds it to the built scene sc. Animation paths inside the cutscene resolve relative to the cutscene's directory (or an ancestor directory in fsys that matches sc.Path).
func LoadFS(fsys fs.FS, file string, sc *scene.Scene, o Options) (*Clip, []diag.Diagnostic, error) {
	if fsys == nil {
		return nil, nil, errors.New("anim: nil filesystem")
	}
	clean := path.Clean(filepath.ToSlash(file))
	if !fs.ValidPath(clean) || clean == "." {
		return nil, nil, fmt.Errorf("anim: invalid cutscene path %q", file)
	}
	data, err := fs.ReadFile(fsys, clean)
	if err != nil {
		return nil, nil, err
	}
	return loadBytes(clean, data, fsys, sc, o)
}

func loadBytes(file string, data []byte, fsys fs.FS, sc *scene.Scene, o Options) (*Clip, []diag.Diagnostic, error) {
	if o.FPS == 0 {
		o.FPS = DefaultFPS
	}
	if o.Aspect <= 0 {
		o.Aspect = 16.0 / 9
	}
	l := &loader{file: file, data: data, fsys: fsys, sc: sc, anims: map[string]*AnimFile{}, by: map[string][]string{}}
	c, err := cutscene.Parse(data)
	if err != nil {
		e, ok := loaderr.As(loaderr.Locate(err, file, data, fixCutscene))
		if !ok {
			e = &loaderr.Error{Problem: err.Error(), Fix: fixCutscene}
		}
		e.File = file
		d, _ := diag.FromLoadErr(e, diag.StageAnim)
		return nil, []diag.Diagnostic{d}, nil
	}
	l.c = &c
	if c.EffectiveKind() != cutscene.KindTimeline {
		l.errorf(diag.CodeAnimParse, "kind", "", fixKind, "%s is a video cutscene; kiln plays timeline cutscenes", file)
		return nil, l.sorted(), nil
	}
	l.matchScene()
	if sc != nil && sc.Built2D != nil {
		return l.load2D(o)
	}
	if sc == nil || sc.Built == nil {
		return nil, l.sorted(), nil
	}
	l.check()
	if diag.HasErrors(l.ds) {
		return nil, l.sorted(), nil
	}
	clip := &Clip{
		File: file, Data: data, Cutscene: c, Root: l.root,
		FPS: o.FPS, Loop: o.Loop, Frames: int(math.Round(time.Duration(c.Length).Seconds() * float64(o.FPS))),
		sc: sc, aspect: o.Aspect, anims: l.anims, by: l.by, modelNodes: l.modelNodes,
	}
	for _, p := range l.order {
		clip.Anims = append(clip.Anims, l.anims[p])
	}
	target := &cutscene.Scene3DTarget{Built: sc.Built, Doc: sc.Doc, Aspect: o.Aspect}
	if _, ok := sc.Built.ActiveCamera(o.Aspect); ok {
		// blendOut blends into the camera kiln renders through without a cutscene camera: the scene's current one, as the cutscene poses it.
		target.GameplayCamera = func() scene3d.Camera {
			cam, _ := sc.Built.ActiveCamera(o.Aspect)
			return *cam
		}
	}
	var playerFS fs.FS
	cutsceneRel := filepath.ToSlash(file)
	if fsys != nil {
		playerFS = fsys
		if l.root != "" && l.root != "." {
			if sub, err := fs.Sub(fsys, l.root); err == nil {
				playerFS = sub
				cutsceneRel = strings.TrimPrefix(cutsceneRel, l.root+"/")
			}
		}
	} else {
		playerFS = os.DirFS(l.root)
		if r, err := filepath.Rel(filepath.FromSlash(l.root), file); err == nil && !strings.HasPrefix(r, "..") {
			cutsceneRel = filepath.ToSlash(r)
		}
	}
	p, err := cutscene.NewTimelinePlayer(c, cutscene.TimelineTarget{
		Scene3D:      target,
		FS:           playerFS,
		CutscenePath: cutsceneRel,
		LoadAnimation: func(p string) (*resource.Animation, error) {
			if a := l.anims[p]; a != nil {
				return a.Anim, nil
			}
			return nil, fmt.Errorf("animation %q was not loaded", p)
		},
		// A scene file attaches no state machine, so the player would refuse every state clip; actorState already warns about each, and the rest of the clip plays.
		OnActorState: func(string, string) {},
	})
	if err != nil {
		l.rejected(err)
		return nil, l.sorted(), nil
	}
	clip.player = p
	return clip, l.sorted(), nil
}

// FramesExact reports whether the cutscene's length is a whole number of frames, which a loop needs so its last frame is one frame before the seam.
func (c *Clip) FramesExact() bool {
	return int64(c.Cutscene.Length)*int64(c.FPS)%int64(time.Second) == 0
}

// Length returns the cutscene's length.
func (c *Clip) Length() time.Duration { return time.Duration(c.Cutscene.Length) }

// Time returns the time frame n (1-based) is posed at, (n-1)/FPS rounded to the nanosecond, computed from the whole number n so every frame's time is exact and independent of the others.
func (c *Clip) Time(n int) time.Duration {
	return time.Duration(math.Round(float64(n-1) * float64(time.Second) / float64(c.FPS)))
}

// ParticleStep is the fixed step Pose replays the scene's particles3d emitters with, the 60 Hz NSGo Game's player steps a control track's particles3d clips with.
const ParticleStep = time.Second / 60

// Pose sets the scene to the cutscene's pose at t, clamped to [0, Length]: cutscene.TimelinePlayer.Seek, which evaluates all 3D timeline tracks and depends only on t, plus Built.SeekTime for smoke domains, fixed-step cloth simulation and particle replay. The emitters of control tracks are the player's; ActiveParticles3D returns them.
func (c *Clip) Pose(t time.Duration) {
	c.player.Seek(t)
	if c.sc != nil && c.sc.Built != nil {
		c.sc.Built.SeekTime(t)
		at := min(max(t, 0), c.Length())
		c.sc.Built.SimulateTo(at)
		c.sc.Built.SeekParticles(at, ParticleStep)
	}
}

// Reset puts the scene back in the pose it had when Load bound the cutscene.
func (c *Clip) Reset() {
	c.player.Reset()
	if c.sc != nil && c.sc.Built != nil {
		c.sc.Built.SeekTime(0)
		c.sc.Built.SimulateTo(0)
		c.sc.Built.SeekParticles(0, ParticleStep)
	}
}

// ActiveParticles3D returns the particles3d emitters of the control-track clips active at the current pose, for render.Options.Particles3D to draw beside the scene's own emitters.
func (c *Clip) ActiveParticles3D() []*particles.Emitter3D {
	return c.player.ActiveParticleEmitters3D()
}

// Camera returns the cutscene camera to render the current pose through, as NSGo Game's timeline player places it: from the start of the first camera clip on, the latest clip to have started holds the view, kept at its last pose after it ends until another clip starts, and blendOut blends from there into the scene's current camera at the end. Before any camera clip has started, and in a cutscene without one, kiln renders through the scene's current camera instead (ok is false). Call it after Pose(t).
func (c *Clip) Camera(t time.Duration) (*scene3d.Camera, bool) {
	if c.cameraTrack(t) < 0 {
		return nil, false
	}
	cam, ok := c.player.Camera3D()
	if !ok {
		return nil, false
	}
	return &cam, true
}

// cameraTrack returns the index of the camera track that holds the view at t, as the player's camera evaluation decides it: camera tracks in file order, each clip of a track from its start on, so the last track with a clip that has started wins. It is -1 before any camera clip has started.
func (c *Clip) cameraTrack(t time.Duration) int {
	held := -1
	for i, tr := range c.Cutscene.Tracks {
		if tr.Kind != cutscene.TrackCamera {
			continue
		}
		for _, cl := range tr.Clips {
			if t < time.Duration(cl.Start) {
				break
			}
			held = i
		}
	}
	return held
}

// CameraTrack returns, for reports, the label of the camera track that holds the view at t (see Camera); "" when the scene's camera does.
func (c *Clip) CameraTrack(t time.Duration) string {
	i := c.cameraTrack(t)
	if i < 0 {
		return ""
	}
	return trackLabel(c.Cutscene.Tracks[i], i)
}

// covers reports whether clip cl is active at t on a cutscene of the given length, as the timeline player decides it: start <= t < start+duration, and a clip that ends at the length also covers t = length.
func covers(cl cutscene.Clip, t, length time.Duration) bool {
	start := time.Duration(cl.Start)
	end := start + time.Duration(cl.Duration)
	return t >= start && (t < end || t == length && end == length)
}

// AnimatedBy returns the kinds of the tracks that move or show the object id (actor, animation, ik, activation), in that order, or nil when no track does.
func (c *Clip) AnimatedBy(id string) []string {
	return slices.Clone(c.by[id])
}

// trackLabel names track i of a cutscene for messages: its id, else its name, else tracks[i].
func trackLabel(tr cutscene.Track, i int) string {
	switch {
	case tr.ID != "":
		return tr.ID
	case tr.Name != "":
		return tr.Name
	}
	return loaderr.Path("tracks", i)
}

// loader collects what Load finds.
type loader struct {
	file  string
	data  []byte
	fsys  fs.FS
	c     *cutscene.Cutscene
	sc    *scene.Scene
	root  string
	anims map[string]*AnimFile // nil for a file that failed
	order []string             // anims keys in the order the cutscene names them
	by    map[string][]string
	ds    []diag.Diagnostic
	// modelNodes holds the node-path ids of glTF model nodes resolved so far, in the order the cutscene first names them.
	modelNodes []string
}

func (l *loader) sorted() []diag.Diagnostic {
	diag.Sort(l.ds)
	return l.ds
}

// add reports a finding on field of the cutscene file.
func (l *loader) add(sev, code, field, object, fix, format string, args ...any) {
	l.ds = append(l.ds, newDiag(sev, code, diag.StageAnim, l.file, l.data, field, object, fmt.Sprintf(format, args...), fix, nil))
}

func (l *loader) errorf(code, field, object, fix, format string, args ...any) {
	l.add(diag.Error, code, field, object, fix, format, args...)
}

// newDiag returns a diagnostic located on field of file, whose bytes are data.
func newDiag(sev, code, stage, file string, data []byte, field, object, msg, fix string, frames []int) diag.Diagnostic {
	d := diag.Diagnostic{Severity: sev, Code: code, Stage: stage, File: file, Field: field, Object: object, Frames: diag.Ranges(frames), Message: msg, Fix: fix}
	d.Locate(data)
	if d.Line == 0 {
		d.Line, d.Column = 1, 1
	}
	return d
}

// matchScene sets the root the cutscene's paths resolve against, with / between directories on every system so reported paths and manifest.json are alike on Windows, and reports anim-scene-mismatch when its scene does not name the scene being rendered. The root is the cutscene's directory or the nearest directory above it from which scene names that scene, so a cutscene written for an NSGo Game project, whose paths start at the project's root, resolves too.
func (l *loader) matchScene() {
	if l.fsys != nil {
		dir := path.Dir(l.file)
		l.root = dir
		if l.sc == nil {
			return
		}
		want := path.Clean(filepath.ToSlash(l.sc.Path))
		ref := l.c.Scene
		if ref != "" && !strings.HasPrefix(ref, "/") {
			d := dir
			for {
				cand := path.Clean(path.Join(d, ref))
				if cand == want {
					l.root = d
					return
				}
				if d == "." || d == "/" {
					break
				}
				d = path.Dir(d)
			}
		}
		rel := path.Base(want)
		fix := fmt.Sprintf("set scene: %s, the scene's path from the cutscene's directory", rel)
		if ref == "" {
			l.add(diag.Warning, diag.CodeAnimSceneMismatch, "scene", "", fix, "the cutscene names no scene; kiln plays it on %s", l.sc.Path)
			return
		}
		l.add(diag.Warning, diag.CodeAnimSceneMismatch, "scene", "", fix+", or render the scene the cutscene was written for", "scene %q does not name %s, the scene being rendered, from the cutscene's directory or any directory above it", ref, l.sc.Path)
		return
	}
	dir := filepath.Dir(l.file)
	l.root = filepath.ToSlash(dir)
	if l.sc == nil {
		return
	}
	want, err := os.Stat(l.sc.Path)
	if err != nil {
		return
	}
	ref := l.c.Scene
	if ref != "" && !filepath.IsAbs(filepath.FromSlash(ref)) {
		for d := dir; ; d = filepath.Join(d, "..") {
			if fi, err := os.Stat(filepath.Join(d, filepath.FromSlash(ref))); err == nil && os.SameFile(fi, want) {
				l.root = filepath.ToSlash(d)
				return
			}
			abs, err1 := filepath.Abs(d)
			up, err2 := filepath.Abs(filepath.Join(d, ".."))
			if err1 != nil || err2 != nil || abs == up {
				break
			}
		}
	}
	rel := filepath.Base(l.sc.Path)
	if a, err1 := filepath.Abs(dir); err1 == nil {
		if b, err2 := filepath.Abs(l.sc.Path); err2 == nil {
			if r, err := filepath.Rel(a, b); err == nil {
				rel = filepath.ToSlash(r)
			}
		}
	}
	fix := fmt.Sprintf("set scene: %s, the scene's path from the cutscene's directory", rel)
	if ref == "" {
		l.add(diag.Warning, diag.CodeAnimSceneMismatch, "scene", "", fix, "the cutscene names no scene; kiln plays it on %s", l.sc.Path)
		return
	}
	l.add(diag.Warning, diag.CodeAnimSceneMismatch, "scene", "", fix+", or render the scene the cutscene was written for", "scene %q does not name %s, the scene being rendered, from the cutscene's directory or any directory above it", ref, l.sc.Path)
}

// object returns the built node of id, a scene object or a glTF model node named by node-path id ("<object>/<node name>" or "<object>/#<index>", see scene.ResolveNode), reporting anim-node-missing on field (of the animation file af, or of the cutscene when af is nil) when the scene has none.
func (l *loader) object(id, field string, af *AnimFile) (*scene3d.Node, bool) {
	r := l.sc.LookupNode(id)
	if r.Node != nil {
		if r.Model != "" && !slices.Contains(l.modelNodes, id) {
			l.modelNodes = append(l.modelNodes, id)
		}
		return r.Node, true
	}
	msg := fmt.Sprintf("no object %q in the scene", id)
	fix := "name an object id from the scene file"
	switch {
	case r.Model != "":
		msg, fix = r.Problem, r.Fix
	case slices.Contains(l.sc.Skipped, id):
		msg = fmt.Sprintf("object %q was left out of the build because it failed", id)
	}
	if r.Model == "" {
		if r.Fix != "" {
			fix = r.Fix
		} else if near := nearest(id, l.sc.Order); near != "" {
			fix = fmt.Sprintf("the nearest id is %q", near)
		}
	}
	l.report(diag.Error, diag.CodeAnimNodeMissing, field, id, af, msg, fix)
	return nil, false
}

// report adds a finding on field of the animation file af, or of the cutscene when af is nil.
func (l *loader) report(sev, code, field, object string, af *AnimFile, msg, fix string) {
	if af != nil {
		l.ds = append(l.ds, newDiag(sev, code, diag.StageAnim, af.File, af.Data, field, object, msg, fix, nil))
		return
	}
	l.add(sev, code, field, object, fix, "%s", msg)
}

// moves records that a track of kind moves the object id.
func (l *loader) moves(id, kind string) {
	if id == "" || slices.Contains(l.by[id], kind) {
		return
	}
	l.by[id] = append(l.by[id], kind)
	order := []string{ByActor, ByAnimation, ByIK, ByActivation, ByAim, BySplineIK, ByRagdoll, ByCopy, ByDriver, ByParent, BySpring, BySimulation, ByStretch}
	slices.SortFunc(l.by[id], func(a, b string) int { return slices.Index(order, a) - slices.Index(order, b) })
}

// check checks every track against the scene.
func (l *loader) check() {
	for ti := range l.c.Tracks {
		tr := &l.c.Tracks[ti]
		tp := loaderr.Path("tracks", ti)
		for ci, cl := range tr.Clips {
			if cl.Action.Is2DOnly() {
				l.errorf(diag.CodeAnimRejected, loaderr.Join(tp, "clips", ci, "action"), tr.Target, "use the 3D actions: shot, move, orbit, dolly or useCamera on camera tracks, move3d on actor tracks",
					"action %q is a 2D action; kiln plays cutscenes on 3D scenes", cl.Action)
			}
			if tr.Kind == cutscene.TrackActor {
				l.actorState(tp, ci, tr.Target, cl)
			}
			if (tr.Kind == cutscene.TrackSound || tr.Kind == cutscene.TrackMusic) && cl.Source != "" {
				l.audio(cl.Source, loaderr.Join(tp, "clips", ci, "source"))
			}
			if cl.Path != "" {
				l.object(cl.Path, loaderr.Join(tp, "clips", ci, "path"), nil)
			}
			if cl.Parent != "" {
				l.object(cl.Parent, loaderr.Join(tp, "clips", ci, "parent"), nil)
			}
			// cutscene.Parse allows a clip target only on the kinds that name an object there (the goal of an aim or stretch clip, the source of a copy clip, a particle control clip's object); camera and ik clips are checked with their track.
			if cl.Target != "" && tr.Kind != cutscene.TrackCamera && tr.Kind != cutscene.TrackIK {
				l.object(cl.Target, loaderr.Join(tp, "clips", ci, "target"), nil)
			}
		}
		switch tr.Kind {
		case cutscene.TrackActor, cutscene.TrackActivation,
			cutscene.TrackAim, cutscene.TrackRagdoll, cutscene.TrackCopy,
			cutscene.TrackDriver, cutscene.TrackParent:
			if tr.Target != "" {
				if _, ok := l.object(tr.Target, loaderr.Join(tp, "target"), nil); ok {
					l.moves(tr.Target, string(tr.Kind))
				}
			}
		case cutscene.TrackStretch:
			if tr.Object != "" {
				if _, ok := l.object(tr.Object, loaderr.Join(tp, "object"), nil); ok {
					l.moves(tr.Object, ByStretch)
				}
			}
		case cutscene.TrackSplineIK:
			for ci, id := range tr.Chain {
				if _, ok := l.object(id, loaderr.Join(tp, "chain", ci), nil); ok {
					l.moves(id, BySplineIK)
				}
			}
		case cutscene.TrackSpring:
			if tr.Root != "" {
				if _, ok := l.object(tr.Root, loaderr.Join(tp, "root"), nil); ok {
					l.moves(tr.Root, BySpring)
				}
			}
			if tr.Tip != "" {
				l.object(tr.Tip, loaderr.Join(tp, "tip"), nil)
			}
			if tr.Spring != nil {
				for ci, col := range tr.Spring.Colliders {
					if col.Object != "" {
						l.object(col.Object, loaderr.Join(tp, "spring", "colliders", ci, "object"), nil)
					}
				}
			}
		case cutscene.TrackSimulation:
			// NSGo Game's player replays a physics3d world the game supplies; a scene file cannot declare dynamic bodies, so kiln has none to give it.
			l.errorf(diag.CodeAnimUnsupported, tp, "", "remove the simulation track, or key the falling objects with an animation track; a scene file cannot declare dynamic rigid bodies",
				"simulation track %q replays a physics world the game supplies; kiln has none, so nothing would move", trackLabel(*tr, ti))
		case cutscene.TrackAnimation:
			l.animationTrack(ti, tr)
		case cutscene.TrackControl:
			if tr.Target != "" {
				l.object(tr.Target, loaderr.Join(tp, "target"), nil)
			}
		case cutscene.TrackCamera:
			for ci, cl := range tr.Clips {
				if cl.Target != "" {
					l.object(cl.Target, loaderr.Join(tp, "clips", ci, "target"), nil)
				}
			}
		case cutscene.TrackIK:
			l.ikTrack(ti, tr)
		}
	}
}

// actorState reports the state an actor clip asks of an anim3d state machine or animation graph: a game attaches those in code, never in a scene file, so NSGo Game's player has none to drive and the clip changes nothing.
func (l *loader) actorState(tp string, ci int, target string, cl cutscene.Clip) {
	cp := loaderr.Join(tp, "clips", ci)
	switch {
	case cl.Action == cutscene.ActionState:
		l.add(diag.Warning, diag.CodeAnimUnsupported, loaderr.Join(cp, "action"), target, "key the pose with an animation track (an animation file, or gltfClip on a glTF model), or remove the clip",
			"state clip %q plays an animation state machine, which a scene file cannot attach; kiln leaves %q as it is", cl.State, target)
	case cl.State != "":
		l.add(diag.Warning, diag.CodeAnimUnsupported, loaderr.Join(cp, "state"), target, "key the pose with an animation track, or remove state; the move itself plays",
			"state %q plays an animation state machine, which a scene file cannot attach; kiln moves %q without it", cl.State, target)
	}
}

// audio reports missing-asset, as a warning since kiln renders no sound, when the sound or music file src names, relative to the root, does not exist. A URI, such as an asset: path, is the game's to resolve.
func (l *loader) audio(src, field string) {
	if strings.Contains(src, ":") {
		return
	}
	clean := path.Clean(filepath.ToSlash(src))
	if strings.HasPrefix(clean, "/") || !fs.ValidPath(clean) || clean == "." {
		l.add(diag.Warning, diag.CodeMissingAsset, field, "", fmt.Sprintf("write the path relative to %s, with / between directories and no ..", l.root), "audio source %q is not a relative path inside %s", src, l.root)
		return
	}
	file := path.Join(l.root, clean)
	var err error
	if l.fsys != nil {
		_, err = fs.Stat(l.fsys, file)
	} else {
		_, err = os.Stat(file)
	}
	if err != nil {
		l.add(diag.Warning, diag.CodeMissingAsset, field, "", fmt.Sprintf("add %s, or name an existing audio file relative to %s", file, l.root), "cannot read audio %s: %v", file, unwrapPathError(err))
	}
}

// animationTrack loads the animation files of an animation track and checks what they key.
func (l *loader) animationTrack(ti int, tr *cutscene.Track) {
	tp := loaderr.Path("tracks", ti)
	_, targetOK := l.object(tr.Target, loaderr.Join(tp, "target"), nil)
	for ci, cl := range tr.Clips {
		if cl.GLTFClip != "" {
			if targetOK {
				l.moves(tr.Target, ByAnimation)
			}
			continue
		}
		af := l.animation(cl.Animation, loaderr.Join(tp, "clips", ci, "animation"))
		if af == nil {
			continue
		}
		for k := range af.Anim.Tracks {
			at := &af.Anim.Tracks[k]
			kp := loaderr.Path("tracks", k)
			if !is3DAnimProperty(at.Property, at.IsFrameTrack(), at.IsColorTrack()) {
				l.ds = append(l.ds, newDiag(diag.Error, diag.CodeAnimBadProp, diag.StageAnim, af.File, af.Data, loaderr.Join(kp, "property"), cmpOr(at.Target, tr.Target),
					fmt.Sprintf("property %q does not animate a 3D object", at.Property), "key one of "+propList+", or a light.*, camera.*, material.* or morph.* property; rotations are radians", nil))
				continue
			}
			id := tr.Target
			if at.Target != "" {
				id = at.Target
				if _, ok := l.object(id, loaderr.Join(kp, "target"), af); !ok {
					continue
				}
			} else if !targetOK {
				continue
			}
			l.moves(id, ByAnimation)
		}
	}
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// animation reads and parses the animation file the cutscene names as rel on field, once per path; it returns nil, after reporting why, when the file is missing or NSGo Game does not accept it.
func (l *loader) animation(rel, field string) *AnimFile {
	clean := path.Clean(rel)
	if af, seen := l.anims[clean]; seen {
		return af
	}
	l.anims[clean] = nil
	if strings.HasPrefix(rel, "/") || slices.Contains(strings.Split(rel, "/"), "..") || !fs.ValidPath(clean) || clean == "." {
		l.errorf(diag.CodeAnimParse, field, "", fmt.Sprintf("write the path relative to %s, with / between directories and no ..", l.root), "animation path %q is not a relative path inside %s", rel, l.root)
		return nil
	}
	file := path.Join(l.root, clean)
	var (
		data []byte
		err  error
	)
	if l.fsys != nil {
		data, err = fs.ReadFile(l.fsys, file)
	} else {
		data, err = os.ReadFile(file)
	}
	if err != nil {
		l.errorf(diag.CodeMissingAsset, field, "", fmt.Sprintf("create %s, or name an existing *.animation.yaml relative to %s", file, l.root), "cannot read animation %s: %v", file, unwrapPathError(err))
		return nil
	}
	a, err := resource.ParseAs[*resource.Animation](data)
	if err != nil {
		e, ok := loaderr.As(loaderr.Locate(err, file, data, "correct the field; see the animation resource format in the authoring guide"))
		if !ok {
			e = &loaderr.Error{Problem: err.Error()}
		}
		e.File = file
		d, _ := diag.FromLoadErr(e, diag.StageAnim)
		if e.Field == "keys" || strings.Contains(e.Field, ".keys") {
			d.Code = diag.CodeKeysInvalid
		}
		if d.Line == 0 {
			d.Line, d.Column = 1, 1
		}
		l.ds = append(l.ds, d)
		return nil
	}
	af := &AnimFile{Path: clean, File: file, Data: data, Anim: a}
	l.anims[clean] = af
	l.order = append(l.order, clean)
	return af
}

// unwrapPathError drops the operation and path a *fs.PathError repeats.
func unwrapPathError(err error) error {
	if pe, ok := err.(*fs.PathError); ok {
		return pe.Err
	}
	return err
}

// ikTrack checks an ik track's chain and goals against the scene: the joints exist and form a parent chain with bones of some length, upper scales every axis alike, and no target moves with the chain.
func (l *loader) ikTrack(ti int, tr *cutscene.Track) {
	tp := loaderr.Path("tracks", ti)
	if len(tr.Chain) > 0 {
		// Arbitrary-length chain IK (FABRIK/CCD): check the chain objects and targets, and let TimelinePlayer validate chain structure.
		for ci, id := range tr.Chain {
			if _, ok := l.object(id, loaderr.Join(tp, "chain", ci), nil); ok && ci < len(tr.Chain)-1 {
				l.moves(id, ByIK)
			}
		}
		for ci, cl := range tr.Clips {
			if cl.Target != "" {
				l.object(cl.Target, loaderr.Join(tp, "clips", ci, "target"), nil)
			}
		}
		return
	}
	name := trackLabel(*tr, ti)
	upper, okU := l.object(tr.Upper, loaderr.Join(tp, "upper"), nil)
	lower, okL := l.object(tr.Lower, loaderr.Join(tp, "lower"), nil)
	end, okE := l.object(tr.End, loaderr.Join(tp, "end"), nil)
	targets := make([]*scene3d.Node, len(tr.Clips))
	for ci, cl := range tr.Clips {
		if cl.Target != "" {
			targets[ci], _ = l.object(cl.Target, loaderr.Join(tp, "clips", ci, "target"), nil)
		}
	}
	if !okU || !okL || !okE {
		return
	}
	ok := true
	if lower.Parent() != upper {
		ok = false
		l.errorf(diag.CodeIKChainBroken, loaderr.Join(tp, "lower"), tr.Lower, "make the knee object a direct child of the hip object in the scene, or name the right objects", "ik %q: lower %q is not a child of upper %q", name, tr.Lower, tr.Upper)
	}
	if end.Parent() != lower {
		ok = false
		l.errorf(diag.CodeIKChainBroken, loaderr.Join(tp, "end"), tr.End, "make the ankle object a direct child of the knee object in the scene, or name the right objects", "ik %q: end %q is not a child of lower %q", name, tr.End, tr.Lower)
	}
	if ok {
		if lower.Local.Pos.Len() < minBone {
			ok = false
			l.errorf(diag.CodeIKChainBroken, loaderr.Join(tp, "lower"), tr.Lower, "offset the knee object from the hip object", "ik %q: lower %q sits on upper %q, so the upper bone has no length", name, tr.Lower, tr.Upper)
		}
		if end.Local.Pos.Len() < minBone {
			ok = false
			l.errorf(diag.CodeIKChainBroken, loaderr.Join(tp, "end"), tr.End, "offset the ankle object from the knee object", "ik %q: end %q sits on lower %q, so the lower bone has no length", name, tr.End, tr.Lower)
		}
	}
	if s := upper.Local.Scale; !uniformScale(s.X, s.Y, s.Z) {
		ok = false
		l.errorf(diag.CodeScaledJoint, loaderr.Join(tp, "upper"), tr.Upper, "keep the upper joint unscaled (or uniformly scaled) and put the scale on a leaf child that holds the geometry",
			"ik %q: upper %q has non-uniform scale [%g, %g, %g]; NSGo Game's ik track needs it to scale every axis alike", name, tr.Upper, s.X, s.Y, s.Z)
	}
	for ci, t := range targets {
		if t != nil && (t == upper || t.IsDescendantOf(upper)) {
			ok = false
			l.errorf(diag.CodeIKTargetInChain, loaderr.Join(tp, "clips", ci, "target"), tr.Clips[ci].Target, "target an object outside the chain's subtree, such as a foot marker on the pedal", "ik %q: target %q moves with the chain it drives", name, tr.Clips[ci].Target)
		}
	}
	if ok {
		l.moves(tr.Upper, ByIK)
		l.moves(tr.Lower, ByIK)
	}
}

// uniformScale reports whether a scale is alike on every axis within float32 rounding, as NSGo Game's ik track requires of its upper joint.
func uniformScale(x, y, z float32) bool {
	const tol = 1e-4
	near := func(a, b float32) bool {
		d := math.Abs(float64(a - b))
		return d <= tol*math.Max(1, math.Max(math.Abs(float64(a)), math.Abs(float64(b))))
	}
	return near(x, y) && near(y, z)
}

// rejected reports an error of cutscene.NewTimelinePlayer as anim-rejected on the track or clip at fault. Load checks what it can itself first (objects, chains, scales, targets), so this covers the rest, such as a useCamera target that is not a camera. The player gives each refusal its field path as a cutscene.TimelineFieldError; the finding stays on the clip, or the track, that the path lies in.
func (l *loader) rejected(err error) {
	msg := strings.TrimPrefix(err.Error(), "cutscene: ")
	field := ""
	if fe := (*cutscene.TimelineFieldError)(nil); errors.As(err, &fe) {
		field = l.trackOrClip(fe.Field)
	}
	l.errorf(diag.CodeAnimRejected, field, "", "correct the track so it fits the scene; the message is NSGo Game's timeline player's", "%s", msg)
}

// trackOrClip returns the clip, else the track, of the cutscene that field lies in, or "" when it lies in neither.
func (l *loader) trackOrClip(field string) string {
	in := func(base string) bool { return field == base || strings.HasPrefix(field, base+".") }
	for ti, tr := range l.c.Tracks {
		tp := loaderr.Path("tracks", ti)
		if !in(tp) {
			continue
		}
		for ci := range tr.Clips {
			if cp := loaderr.Join(tp, "clips", ci); in(cp) {
				return cp
			}
		}
		return tp
	}
	return ""
}

// nearest returns the candidate closest to s by edit distance, or "" when there is none.
func nearest(s string, candidates []string) string {
	best, bestD := "", 0
	for _, c := range candidates {
		if d := editDistance(strings.ToLower(s), strings.ToLower(c)); best == "" || d < bestD {
			best, bestD = c, d
		}
	}
	return best
}

// editDistance is the Levenshtein distance between a and b, in bytes.
func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// SampleGLTFAnimation samples c at fps frames per second into a glTF animation ready for scenemodel.EncodeGLB, restoring the rest pose afterward.
func (c *Clip) SampleGLTFAnimation(fps int) (scenemodel.GLBAnimation, error) {
	if c == nil || c.player == nil || c.sc == nil || c.sc.Built == nil {
		return scenemodel.GLBAnimation{}, errors.New("anim: clip is not bound to a built scene")
	}
	defer c.Reset()
	return cutscene.SampleGLTFAnimation(c.player, c.sc.Built, fps)
}
