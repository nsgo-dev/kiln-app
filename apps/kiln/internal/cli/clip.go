package cli

import (
	"errors"
	"flag"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/game/pkg/anim3d"
	"github.com/nsgo-dev/game/pkg/gltf"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/anim"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/media"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

var clipCommand = &command{
	name:    "clip",
	args:    "walk|run|idle|idle_alt|attack|attack1|attack2|jump|hit|cast|mirror|reverse|retime|loop|join|springs|graph|face <model.glb>",
	summary: "Bake facial expressions, generate a humanoid rig's walk or run with footstep events, its idle or idle_alt with planted feet, or its attacks, jump, hit reaction or cast with hit, takeoff, landing and cast events, its fingers, wrists, eyes, jaw and blink keyed along on a full VRM skeleton, mirror, reverse, retime or loop a clip, crossfade two clips with their events, bake its hair and skirt springs into a clip, or play an NSGo Game animation graph with its machine events and morph weights, as a named glTF animation a cutscene's gltfClip plays, with the hair and skirt chains' swing simulated into it",
	define:  defineClip,
}

// clipFlags are the flags each clip operation takes, besides -o, -name, -fps and -json.
var clipFlags = map[string][]string{
	anim.GaitWalk:    {"map", "cycles", "stride", "travel-speed", "cadence", "step-height", "bounce", "arm-swing", "foot-roll", "flat-feet", "in-place", "ground-scene", "ground", "stairs", "platform-anim"},
	anim.GaitRun:     {"map", "cycles", "stride", "travel-speed", "cadence", "step-height", "bounce", "arm-swing", "foot-roll", "flat-feet", "in-place", "ground-scene", "ground", "stairs", "platform-anim"},
	anim.GaitIdle:    {"map", "duration", "sway"},
	anim.GaitIdleAlt: {"map", "duration"},
	anim.GaitAttack:  {"map", "duration", "intensity", "side"},
	anim.GaitAttack1: {"map", "duration", "intensity", "side"},
	anim.GaitAttack2: {"map", "duration", "intensity", "side"},
	anim.GaitJump:    {"map", "duration", "intensity", "height", "distance", "in-place", "land", "side"},
	anim.GaitHit:     {"map", "duration", "intensity"},
	anim.GaitCast:    {"map", "duration", "intensity"},
	anim.EditMirror:  {"clip", "map"},
	anim.EditReverse: {"clip"},
	anim.EditRetime:  {"clip", "speed", "trim"},
	anim.EditLoop:    {"clip", "map", "blend"},
	anim.EditJoin:    {"clip", "next", "map", "blend", "anchor", "match"},
	clipSprings:      {"clip", "map"},
	clipFace:         {},
	clipGraph:        {"graph", "state", "set", "duration"},
}

// clipGenerated are the clip operations that generate a clip rather than edit one.
var clipGenerated = []string{anim.GaitWalk, anim.GaitRun, anim.GaitIdle, anim.GaitIdleAlt, anim.GaitAttack, anim.GaitAttack1, anim.GaitAttack2, anim.GaitJump, anim.GaitHit, anim.GaitCast}

// clipGraph is the clip operation that samples an animation graph, and clipSprings the one that only bakes a clip's springs.
const (
	clipFace    = "face"
	clipGraph   = "graph"
	clipSprings = "springs"
)

// clipCommon are the flags every clip operation takes.
var clipCommon = []string{"o", "name", "fps", "json", "springs", "spring-loop", "expressions"}

type clipResult struct {
	result
	Op          string            `json:"op"`
	Input       string            `json:"input"`
	Output      string            `json:"output,omitempty"`
	Clip        string            `json:"clip,omitempty"`
	Replaced    []string          `json:"replaced,omitempty"`
	Expressions int               `json:"expressions,omitempty"`
	Gait        *anim.GaitReport  `json:"gait,omitempty"`
	Edit        *anim.EditReport  `json:"edit,omitempty"`
	Graph       *anim.GraphReport `json:"graph,omitempty"`
	// Springs is what the spring bake simulated, absent when the rig has no chains or -springs is off.
	Springs *anim.SpringReport `json:"springs,omitempty"`
}

func defineClip(a *app, fs *flag.FlagSet) func(args []string) error {
	var (
		out, name, src, mapFile, trim     string
		graphFile, state, expressions     string
		groundScene, ground, platformAnim string
		springs, springLoop               string
		sets                              graphSettings
		fps, cycles                       int
		g                                 anim.GaitOptions
		e                                 anim.EditOptions
		asJSON                            bool
	)
	fs.StringVar(&expressions, "expressions", "", "bake morph.<name> tracks from an animation YAML `file` over the output, or alone with clip face")
	fs.StringVar(&out, "o", "", "output `file` (.glb): the rig with the clip added, which may be the input (default <input stem>.clips.glb)")
	fs.StringVar(&name, "name", "", "`name` of the written clip, replacing one of that name (default the operation's name for a generated clip, the -state or graph for graph, else the edited clip's)")
	fs.StringVar(&src, "clip", "", "mirror, reverse, retime, loop, join: the rig's clip `name` to edit")
	fs.StringVar(&e.Anchor, "anchor", "hips", "join: align `hips`, a planted foot (left or right), or auto-detect shared support")
	fs.Float64Var(&e.Match, "match", 0, "join: search up to `seconds` into the next clip for the closest pose and motion, trimming earlier keys and events")
	fs.StringVar(&e.Next, "next", "", "join: second clip `name` on the same rig")
	fs.StringVar(&mapFile, "map", "auto", "bone map: auto, or a boneMap YAML `file` mapping humanoid roles to the rig's bones")
	fs.IntVar(&fps, "fps", 30, "keyframes `N` per second; a cycle or idle is rounded to whole frames of it so it loops on a frame")
	fs.IntVar(&cycles, "cycles", 1, "walk, run: `N` cycles of two steps")
	fs.StringVar(&platformAnim, "platform-anim", "", "walk, run: timeline cutscene `file` carrying the rig with the rigid motion of -ground")
	fs.BoolVar(&g.Stairs, "stairs", false, "walk, run: fit footfalls to level treads and clear risers on -ground")
	fs.StringVar(&groundScene, "ground-scene", "", "walk, run: rest terrain scene `file` in rig coordinates, with -ground")
	fs.StringVar(&ground, "ground", "", "walk, run: visible support mesh `id` in -ground-scene, incompatible with -in-place")
	fs.Float64Var(&g.TravelSpeed, "travel-speed", 0, "walk, run: target ground speed in `m/s` before in-place removal, instead of -stride; optionally set -cadence")
	fs.Float64Var(&g.Stride, "stride", 0, "walk, run: `metres` one foot travels per cycle (default 1.3 leg lengths walking, 1.9 running)")
	fs.Float64Var(&g.Cadence, "cadence", 0, "walk, run: `steps` per minute (default 110 walking and 165 running for 0.9 m legs, scaling with the square root of leg length)")
	fs.Float64Var(&g.StepHeight, "step-height", 0, "walk, run: `metres` a swinging foot lifts (default 0.08 leg lengths walking, 0.22 running)")
	fs.Float64Var(&g.Bounce, "bounce", 0, "walk, run: `metres` the hips rise and fall either side of their mean (default 0.02 leg lengths walking, 0.04 running)")
	fs.Float64Var(&g.ArmSwing, "arm-swing", 0, "walk, run: `degrees` the arms swing either side of hanging (default 18 walking, 32 running)")
	fs.Float64Var(&g.FootRoll, "foot-roll", 0, "walk, run: `degrees` the heel rises as the foot peels off its toe, after striking with its heel and rolling flat (default 30 walking, 40 running; the heel strike is half of it walking and a quarter running)")
	fs.BoolVar(&g.FlatFeet, "flat-feet", false, "walk, run: keep each foot flat for its whole contact instead of rolling it heel to toe")
	fs.BoolVar(&g.InPlace, "in-place", false, "walk, run: keep the hips over the origin, the planted feet sliding back, for sprites and engines that move the character themselves; jump: jump straight up")
	fs.Float64Var(&g.Duration, "duration", 4, "idle: `seconds`, holding two breaths and one weight shift; idle_alt: seconds of its two looks round (default 6); attack, attack1, attack2, hit, cast: seconds from standing to standing (default 1, 1.3, 1.4, 0.9 and 1.5 for 0.9 m legs, scaling with the square root of leg length); jump: seconds in all, the ground phases stretched around the flight; graph: seconds the graph plays")
	fs.Float64Var(&g.Intensity, "intensity", 1, "attack, attack1, attack2, jump, hit, cast: `factor` scaling how far the body moves from standing: the swing's arcs and twist, the crouch and landing depths")
	fs.StringVar(&g.Side, "side", "", "attack, attack1, attack2: the arm that swings, `left` or right (default right, left for attack2's overhead chop); jump -land one: the foot that lands first (default right)")
	fs.StringVar(&g.Land, "land", "both", "jump: `both` feet land together, or one, the -side foot first and the other a few frames later")
	fs.Float64Var(&g.Height, "height", 0, "jump: `metres` the hips rise above where they leave the ground (default 0.35 leg lengths), setting the time in the air")
	fs.Float64Var(&g.Distance, "distance", 0, "jump: `metres` forward the jump lands (default 0.8 leg lengths)")
	fs.StringVar(&graphFile, "graph", "", "graph: the NSGo Game animation graph `file` (*.animgraph.yaml) to play on the rig, whose clips, masks and parameters are checked against it")
	fs.StringVar(&state, "state", "", "graph: start every machine layer that has the state `name` in it, instead of at its entry")
	fs.Var(&sets, "set", "graph: give a parameter a value, `name=value`, repeatable: a number, from:to for a float ramped over -duration (a sweep across a blend space), true or false for a bool, or the seconds at which a trigger fires")
	fs.Float64Var(&g.Sway, "sway", 0, "idle: `metres` the hips shift side to side (default 0.025 leg lengths)")
	fs.Float64Var(&e.Speed, "speed", 1, "retime: playback rate `factor`; 2 plays twice as fast in half the time")
	fs.StringVar(&trim, "trim", "", "retime: `start,end` seconds of the clip to keep (default all of it)")
	fs.Float64Var(&e.Blend, "blend", 0, "loop or join: `seconds` to ease into the first pose or overlap with the next clip (default a quarter of the shorter length)")
	fs.StringVar(&springs, "springs", anim.SpringsBake, "the springs of the rig's VRMC_springBone setup, which kiln rig -chains writes for its hair and skirt chains: `bake` simulates their swing over the clip and keys it in, colliding with the legs, hips, head, neck and chest; live keys only the skirt helpers' following of the thighs and leaves the chains to an engine's springs; off leaves them as the clip keys them")
	fs.StringVar(&springLoop, "spring-loop", "auto", "-springs bake: `auto`, yes or no: whether the clip is a cycle, whose springs are played over until they swing the same way each time so it still loops; auto takes walk, run, idle, idle_alt and loop as cycles, the attacks, jump, hit and cast not, and other clips by whether their last pose is their first")
	fs.BoolVar(&asJSON, "json", false, "write one JSON document to stdout, also on failure")
	return func(args []string) error {
		ops := slices.Sorted(func(yield func(string) bool) {
			for op := range clipFlags {
				if !yield(op) {
					return
				}
			}
		})
		if len(args) != 2 {
			return usagef("clip takes an operation (%s) and a rig .glb, got %q", strings.Join(ops, ", "), args)
		}
		op, in := args[0], args[1]
		allowed, ok := clipFlags[op]
		if !ok {
			return usagef("unknown clip operation %q: want %s", op, strings.Join(ops, ", "))
		}
		var wrong []string
		var travelSpeedSet bool
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "travel-speed" {
				travelSpeedSet = true
			}
			if op == clipFace && (f.Name == "springs" || f.Name == "spring-loop") {
				wrong = append(wrong, "-"+f.Name)
			}
			if !slices.Contains(clipCommon, f.Name) && !slices.Contains(allowed, f.Name) {
				wrong = append(wrong, "-"+f.Name)
			}
		})
		if len(wrong) > 0 {
			return usagef("clip %s does not take %s", op, strings.Join(wrong, ", "))
		}
		if !strings.EqualFold(filepath.Ext(in), ".glb") {
			return usagef("%q must be a .glb, which clip adds the clip to", in)
		}
		if out == "" {
			out = strings.TrimSuffix(in, filepath.Ext(in)) + ".clips.glb"
		}
		if !strings.EqualFold(filepath.Ext(out), ".glb") {
			return usagef("-o %q must end with .glb", out)
		}
		if springs != anim.SpringsBake && springs != anim.SpringsLive && springs != anim.SpringsOff {
			return usagef("-springs must be bake, live or off, got %q", springs)
		}
		if springLoop != "auto" && springLoop != "yes" && springLoop != "no" {
			return usagef("-spring-loop must be auto, yes or no, got %q", springLoop)
		}
		if op == clipSprings && springs == anim.SpringsOff {
			return usagef("clip springs bakes or clears the springs, so it takes -springs bake or live")
		}
		if fps < 1 || fps > 240 {
			return usagef("-fps must be 1 to 240, got %d", fps)
		}
		if platformAnim != "" && ground == "" {
			return usagef("-platform-anim requires -ground-scene and -ground")
		}
		if g.Stairs && ground == "" {
			return usagef("-stairs requires -ground-scene and -ground")
		}
		if (groundScene == "") != (ground == "") || (ground != "" && g.InPlace) {
			return usagef("-ground-scene and -ground must be used together without -in-place")
		}
		gen := slices.Contains(clipGenerated, op)
		graph := op == clipGraph
		if graph && graphFile == "" {
			return usagef("clip graph needs -graph, the animation graph to play")
		}
		if op == clipFace && expressions == "" {
			return usagef("clip face needs -expressions")
		}
		if !gen && !graph && op != clipFace && src == "" {
			return usagef("clip %s needs -clip, the clip to edit", op)
		}
		if e.Match < 0 || math.IsNaN(e.Match) || math.IsInf(e.Match, 0) {
			return usagef("-match must be finite and nonnegative")
		}
		if e.Anchor != "auto" && e.Anchor != "hips" && e.Anchor != "left" && e.Anchor != "right" {
			return usagef("-anchor must be auto, hips, left or right")
		}
		if op == anim.EditJoin && e.Next == "" {
			return usagef("clip join needs -next, the second clip")
		}
		if math.IsNaN(e.Blend) || math.IsInf(e.Blend, 0) {
			return usagef("-blend must be finite")
		}
		if cycles < 1 || cycles > 100 {
			return usagef("-cycles must be 1 to 100, got %d", cycles)
		}
		for _, v := range []struct {
			flag string
			val  float64
		}{{"stride", g.Stride}, {"cadence", g.Cadence}, {"step-height", g.StepHeight}, {"bounce", g.Bounce}, {"arm-swing", g.ArmSwing}, {"foot-roll", g.FootRoll}, {"sway", g.Sway}, {"height", g.Height}, {"distance", g.Distance}, {"blend", e.Blend}} {
			if v.val < 0 {
				return usagef("-%s must not be negative, got %g", v.flag, v.val)
			}
		}
		if travelSpeedSet && (!(g.TravelSpeed > 0) || math.IsInf(g.TravelSpeed, 0) || g.Stride != 0 || math.IsNaN(g.Cadence) || math.IsInf(g.Cadence, 0)) {
			return usagef("-travel-speed needs a positive finite speed, a finite cadence and no -stride")
		}
		if g.Duration <= 0 || e.Speed <= 0 {
			return usagef("-duration and -speed must be positive")
		}
		if g.FootRoll >= 80 {
			return usagef("-foot-roll must be under 80 degrees, got %g", g.FootRoll)
		}
		if g.Intensity <= 0 || g.Intensity > 2 {
			return usagef("-intensity must be above 0 and at most 2, got %g", g.Intensity)
		}
		if g.Side != "" && g.Side != "left" && g.Side != "right" {
			return usagef("-side must be left or right, got %q", g.Side)
		}
		if g.Land != "one" && g.Land != "both" {
			return usagef("-land must be one or both, got %q", g.Land)
		}
		if op == anim.GaitJump && g.Land == "both" {
			side := false
			fs.Visit(func(f *flag.Flag) { side = side || f.Name == "side" })
			if side {
				return usagef("clip jump takes -side only with -land one, whose leading foot it picks")
			}
		}
		if gen && op != anim.GaitWalk && op != anim.GaitRun && op != anim.GaitIdle {
			// An action's length defaults from the rig, and idle_alt's to its own, not the idle's 4 s.
			set := false
			fs.Visit(func(f *flag.Flag) { set = set || f.Name == "duration" })
			if !set {
				g.Duration = 0
			}
		}
		if trim != "" {
			parts := strings.Split(trim, ",")
			var err error
			if len(parts) == 2 {
				if e.Start, err = strconv.ParseFloat(strings.TrimSpace(parts[0]), 64); err == nil {
					e.End, err = strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
				}
			}
			if len(parts) != 2 || err != nil || e.Start < 0 || e.End <= e.Start {
				return usagef("-trim must be start,end seconds with 0 <= start < end, got %q", trim)
			}
		}
		if name == "" {
			switch {
			case gen || op == clipFace:
				name = op
			case op == anim.EditJoin:
				name = src + "_" + e.Next
			case graph && state != "":
				name = state
			case graph:
				name = op
			default:
				name = src
			}
		}
		doc := clipResult{result: result{Version: jsonVersion, Command: "clip"}, Op: op, Input: in}
		fail := func(err error) error {
			doc.Error = err.Error()
			return a.finish(asJSON, &doc, &doc.result)
		}
		bm, d, err := loadBoneMap(mapFile)
		if d != nil {
			doc.Diagnostics = append(doc.Diagnostics, *d)
			return a.finish(asJSON, &doc, &doc.result)
		}
		if err != nil {
			return fail(err)
		}
		glb, err := os.ReadFile(in)
		if err != nil {
			return fail(err)
		}
		model, err := gltf.Load(glb, nil)
		if err != nil {
			return fail(fmt.Errorf("load %s: %w", in, err))
		}
		var an scene.GLBNodeAnimation
		var summary string
		switch {
		case op == clipFace:
			springs = anim.SpringsOff
		case graph:
			data, err := os.ReadFile(graphFile)
			if err != nil {
				return fail(err)
			}
			gr, gdoc, ds := anim.CheckGraph(graphFile, data, in)
			if gr == nil {
				doc.Diagnostics = append(doc.Diagnostics, ds...)
				return a.finish(asJSON, &doc, &doc.result)
			}
			var rep anim.GraphReport
			an, rep, err = anim.GraphClip(gdoc, gr, anim.GraphOptions{State: state, Set: sets, Duration: g.Duration, FPS: fps})
			if err != nil {
				return fail(err)
			}
			rep.Graph = graphFile
			doc.Graph = &rep
			summary = fmt.Sprintf("%.4g s, %d frames", rep.Duration, rep.Frames)
			for _, layer := range slices.Sorted(maps.Keys(rep.States)) {
				summary += fmt.Sprintf(", %s: %s", layer, strings.Join(rep.States[layer], " > "))
			}
		case gen:
			g.Kind, g.Map, g.FPS, g.Cycles = op, bm, fps, cycles
			if ground != "" {
				sc, ds, err := scene.Load(groundScene, scene.LoadOptions{})
				doc.Diagnostics = append(doc.Diagnostics, ds...)
				if err != nil {
					return fail(err)
				}
				if diag.HasErrors(ds) {
					return a.finish(asJSON, &doc, &doc.result)
				}
				mesh := scene.ObjectWorldMesh(sc, ground)
				surface := newAnimFrameMesh(mesh).mesh()
				if surface.Empty() {
					return fail(fmt.Errorf("-ground %q must name a visible object with triangles", ground))
				}
				g.Ground = surface.HeightAt
				if platformAnim != "" {
					motion, ds, err := anim.Load(platformAnim, sc, anim.Options{FPS: fps})
					doc.Diagnostics = append(doc.Diagnostics, ds...)
					if err != nil {
						return fail(err)
					}
					if diag.HasErrors(ds) || motion == nil {
						return a.finish(asJSON, &doc, &doc.result)
					}
					defer motion.Reset()
					motion.Reset()
					support, err := newPlatform(sc, mesh)
					if err != nil {
						return fail(err)
					}
					g.Platform = support.sampler(sc, motion)
				}
			}
			var rep anim.GaitReport
			an, rep, err = anim.Gait(model, g)
			if err != nil {
				return fail(err)
			}
			doc.Gait = &rep
			summary = fmt.Sprintf("%.4g s, %d frames, plant error %.2g m", rep.Duration, rep.Frames, rep.PlantError)
			for _, e := range rep.Events {
				summary += fmt.Sprintf(", %s at %.4g s", e.Name, e.Time)
			}
			if op == anim.GaitJump {
				summary += fmt.Sprintf(", %.4g m high, %.4g m forward", rep.Height, rep.Distance)
			}
			if op == anim.GaitWalk || op == anim.GaitRun {
				summary += fmt.Sprintf(", stride %.4g m, %.4g steps/min", rep.Stride, rep.Cadence)
				if !rep.InPlace {
					summary += fmt.Sprintf(", %.4g m/s", rep.Speed)
				}
			}
		default:
			e.Op, e.Clip, e.Map, e.FPS = op, src, bm, fps
			if op == clipSprings {
				// The springs are baked into the clip resampled as it is.
				e.Op, e.Speed, e.Start, e.End = anim.EditRetime, 1, 0, 0
			}
			var rep anim.EditReport
			an, rep, err = anim.EditClip(model, e)
			if err != nil {
				return fail(err)
			}
			rep.Op = op
			if op == anim.EditJoin {
				src += " and " + e.Next
				if e.Match > 0 {
					src += fmt.Sprintf(" from %.6g s", rep.NextStart)
				}
			}
			doc.Edit = &rep
			summary = fmt.Sprintf("%s of %s, %.4g s, %d frames", op, src, rep.Duration, rep.Frames)
			for _, e := range rep.Events {
				summary += fmt.Sprintf(", %s at %.4g s", e.Name, e.Time)
			}
		}
		an.Name = name
		if springs != anim.SpringsOff {
			loop := springLoop == "yes"
			if springLoop == "auto" {
				switch op {
				case anim.GaitWalk, anim.GaitRun, anim.GaitIdle, anim.GaitIdleAlt, anim.EditLoop:
					loop = g.Ground == nil
				case anim.GaitAttack, anim.GaitAttack1, anim.GaitAttack2, anim.GaitJump, anim.GaitHit, anim.GaitCast:
				default:
					loop = anim.ClipLoops(model, an)
				}
			}
			var rep *anim.SpringReport
			an, rep, err = anim.BakeSprings(model, an, anim.SpringOptions{Loop: loop, Map: bm, Live: springs == anim.SpringsLive})
			if errors.Is(err, anim.ErrNoSpringSetup) && op != clipSprings {
				doc.Diagnostics = append(doc.Diagnostics, diag.Diagnostic{Severity: diag.Warning, Code: diag.CodeExportAttributeDropped, Stage: diag.StageExport, File: in,
					Message: "the hair and skirt chains hang still in the clip: " + err.Error(), Fix: "rig the model again with kiln rig -chains hair,skirt, or pass -springs off"})
				err = nil
			}
			if err != nil {
				return fail(err)
			}
			doc.Springs = rep
			if rep != nil && rep.Outdated {
				doc.Diagnostics = append(doc.Diagnostics, diag.Diagnostic{Severity: diag.Warning, Code: diag.CodeExportAttributeDropped, Stage: diag.StageExport, File: in,
					Message: "the rig's spring setup, chains and hair weights are from an older kiln rig, so the hair and skirt swing as they did then", Fix: "rig the model again with kiln rig -chains hair,skirt"})
			}
			switch {
			case rep == nil && op == clipSprings:
				return fail(fmt.Errorf("clip springs: %s has no VRMC_springBone setup; rig it with kiln rig -chains hair,skirt", in))
			case rep != nil && springs == anim.SpringsLive:
				summary += fmt.Sprintf(", %d spring chains left live", rep.Chains)
			case rep != nil:
				summary += fmt.Sprintf(", %d spring chains baked (swing %.3g deg", rep.Chains, rep.Swing)
				if rep.Loop {
					summary += fmt.Sprintf(", loop seam %.2g deg", rep.Seam)
				}
				summary += ")"
			}
		}
		if expressions != "" {
			data, err := os.ReadFile(expressions)
			if err != nil {
				return fail(err)
			}
			count, err := anim.BakeExpressions(model, &an, data, fps)
			if err != nil {
				return fail(fmt.Errorf("%s: %w", expressions, err))
			}
			if op == clipFace {
				summary = fmt.Sprintf("%.4g s, %d frames", an.Times[len(an.Times)-1], len(an.Times))
			}
			summary += fmt.Sprintf(", %d expression tracks", count)
			doc.Expressions = count
		}
		if doc.Graph != nil {
			doc.Graph.RestoreCurves(&an, model, doc.Springs != nil, expressions != "")
		} else if op == anim.EditRetime {
			doc.Edit.RestoreCurves(&an, model, doc.Springs != nil, expressions != "")
		}
		outBytes, replaced, err := scene.AppendGLBAnimations(glb, []scene.GLBNodeAnimation{an})
		if err != nil {
			return fail(err)
		}
		if err := media.WriteFile(out, outBytes); err != nil {
			return fail(err)
		}
		doc.Output, doc.Clip, doc.Replaced = out, name, replaced
		if !asJSON {
			fmt.Fprintf(a.stdout, "%s (%s: %s)\n", out, name, summary)
		}
		return a.finish(asJSON, &doc, &doc.result)
	}
}

// loadBoneMap reads a boneMap file, or returns nil for auto, with a load error located in the file as a diagnostic.
func loadBoneMap(file string) (*anim3d.BoneMap, *diag.Diagnostic, error) {
	if file == "" || file == "auto" {
		return nil, nil, nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, nil, err
	}
	bm, err := anim3d.DecodeBoneMap(data)
	if err != nil {
		if d, ok := diag.FromLoadErr(err, diag.StageParse); ok {
			d.File = file
			return nil, &d, nil
		}
		return nil, nil, fmt.Errorf("%s: %w", file, err)
	}
	return &bm, nil, nil
}
