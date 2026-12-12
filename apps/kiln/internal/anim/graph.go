package anim

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/game/pkg/anim3d"
	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/loaderr"
	"github.com/nsgo-dev/game/pkg/resource"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

// IsGraphFile reports whether path names an NSGo Game animation graph, *.animgraph.yaml or *.animgraph.yml.
func IsGraphFile(path string) bool {
	l := strings.ToLower(path)
	return strings.HasSuffix(l, ".animgraph.yaml") || strings.HasSuffix(l, ".animgraph.yml")
}

// GraphModelPath resolves an animation graph's model reference: relative to the graph's own directory, or else to the nearest directory above it where it exists, as an NSGo Game project's paths start at its root. The first candidate is returned when none exists.
func GraphModelPath(graphFile, model string) string {
	if filepath.IsAbs(model) {
		return model
	}
	rel := filepath.FromSlash(model)
	dir := filepath.Dir(graphFile)
	first := filepath.Join(dir, rel)
	for {
		p := filepath.Join(dir, rel)
		if _, err := os.Stat(p); err == nil {
			return p
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return first
		}
		dir = parent
	}
}

// LoadGraphModel loads the glTF, GLB, OBJ or STL model at path with NSGo Game's model loader.
func LoadGraphModel(path string) (*gltf.Document, error) {
	return gltf.LoadModelFS(os.DirFS(filepath.Dir(path)), filepath.Base(path))
}

// CheckGraph validates the animation graph at file, whose content is data, as NSGo Game's game check does: the strict schema, then its clips, bone masks, parameters, transition conditions and modifiers bound to a model with anim3d.ParseGraph. The model is the one at modelPath, or with modelPath empty the one the graph's model names. It returns the bound graph and its model, both nil when a diagnostic is an error.
func CheckGraph(file string, data []byte, modelPath string) (*anim3d.Graph, *gltf.Document, []diag.Diagnostic) {
	located := func(err error, stage string) []diag.Diagnostic {
		d, ok := diag.FromLoadErr(err, stage)
		if !ok {
			d = diag.Diagnostic{Severity: diag.Error, Code: diag.CodeAnimParse, Stage: stage, Message: err.Error()}
		}
		d.File = file
		return []diag.Diagnostic{d}
	}
	ag, err := resource.ParseAs[*resource.AnimGraph](data)
	if err != nil {
		return nil, nil, located(err, diag.StageAnim)
	}
	if modelPath == "" {
		modelPath = GraphModelPath(file, ag.Model)
	}
	doc, err := LoadGraphModel(modelPath)
	if err != nil {
		line, col := loaderr.FindField(data, "model")
		code, fix := diag.CodeAnimParse, "fix the model file, or name another"
		if errors.Is(err, fs.ErrNotExist) {
			code, fix = diag.CodeMissingAsset, "name the graph's model relative to the graph file or to a directory above it, such as the project root"
		}
		return nil, nil, []diag.Diagnostic{{Severity: diag.Error, Code: code, Stage: diag.StageAnim, File: file, Line: line, Column: col, Field: "model", Message: fmt.Sprintf("cannot load the model %s: %v", modelPath, err), Fix: fix}}
	}
	g, err := anim3d.ParseGraph(data, doc)
	if err != nil {
		return nil, nil, located(err, diag.StageAnim)
	}
	return g, doc, nil
}

// GraphSetting is a value -set gives a graph parameter: a float From, ramping linearly to To over the clip, a bool, or for a trigger the time in seconds it fires.
type GraphSetting struct {
	Name     string
	From, To float64
	// IsBool is whether the value is true or false, which is Bool.
	IsBool, Bool bool
}

// ParseGraphSetting parses -set's name=value: value is a number, from:to for a float ramp, true or false for a bool, or the seconds at which a trigger fires.
func ParseGraphSetting(s string) (GraphSetting, error) {
	name, val, ok := strings.Cut(s, "=")
	name = strings.TrimSpace(name)
	if !ok || name == "" {
		return GraphSetting{}, fmt.Errorf("want name=value, got %q", s)
	}
	set := GraphSetting{Name: name}
	val = strings.TrimSpace(val)
	if b, err := strconv.ParseBool(val); err == nil && (val == "true" || val == "false") {
		set.IsBool, set.Bool = true, b
		return set, nil
	}
	from, to, ramp := strings.Cut(val, ":")
	var err error
	if set.From, err = strconv.ParseFloat(from, 64); err != nil || math.IsNaN(set.From) || math.IsInf(set.From, 0) {
		return set, fmt.Errorf("%s: want a number, from:to, true or false, got %q", name, val)
	}
	set.To = set.From
	if ramp {
		if set.To, err = strconv.ParseFloat(to, 64); err != nil || math.IsNaN(set.To) || math.IsInf(set.To, 0) {
			return set, fmt.Errorf("%s: want from:to numbers, got %q", name, val)
		}
	}
	return set, nil
}

// GraphOptions are what GraphClip plays a graph with.
type GraphOptions struct {
	// State starts every machine layer that has a state of this name in it, at once; empty starts each at its entry.
	State string
	// Set gives parameters their values; parameters not set keep the graph's defaults.
	Set      []GraphSetting
	Duration float64 // seconds
	FPS      int
}

// GraphReport is what kiln clip graph reports of the clip it sampled.
type GraphReport struct {
	curvePlayback
	Graph    string  `json:"graph"`
	Duration float64 `json:"duration"`
	Frames   int     `json:"frames"`
	// States lists, for each machine layer, the states it played in order.
	States map[string][]string  `json:"states,omitempty"`
	Events []scene.GLBClipEvent `json:"events,omitempty"`
}

// GraphClip plays g, bound to doc, from its first pose for o.Duration seconds, updating it every 1/o.FPS seconds with the o.Set values (a ramp at its value for each frame time, a trigger fired on the first frame at or after its time), and returns the poses as a LINEAR glTF animation on doc's nodes: what the game would see with those inputs, so a cutscene's gltfClip previews a state, a blend-space sample or a sweep across one. Modifiers, which need the game's targets and rays, are not applied.
func GraphClip(doc *gltf.Document, g *anim3d.Graph, o GraphOptions) (scene.GLBNodeAnimation, GraphReport, error) {
	var none scene.GLBNodeAnimation
	rep := GraphReport{}
	if o.FPS <= 0 || o.Duration <= 0 {
		return none, rep, errors.New("clip graph: fps and duration must be positive")
	}
	types := map[string]string{}
	var declared []string
	for _, p := range g.Resource().Params {
		types[p.Name] = p.Type
		declared = append(declared, p.Name)
	}
	for _, s := range o.Set {
		typ, ok := types[s.Name]
		if !ok {
			return none, rep, fmt.Errorf("clip graph: -set %s: the graph declares no parameter %q (it declares %v)", s.Name, s.Name, declared)
		}
		if (typ == "bool") != s.IsBool {
			if s.IsBool {
				return none, rep, fmt.Errorf("clip graph: -set %s: a %s parameter takes a number, not true or false", s.Name, typ)
			}
			return none, rep, fmt.Errorf("clip graph: -set %s: a bool parameter takes true or false", s.Name)
		}
		if typ == "trigger" && s.From != s.To {
			return none, rep, fmt.Errorf("clip graph: -set %s: a trigger takes the seconds at which it fires, not a ramp", s.Name)
		}
	}
	var machines, states []string
	for _, l := range g.Resource().Root.Layers {
		if l.Machine != nil {
			machines = append(machines, l.Name)
			for _, st := range l.Machine.States {
				states = append(states, l.Name+"/"+st.Name)
			}
		}
	}
	if o.State != "" {
		started := false
		for _, layer := range machines {
			if m := g.Machine(layer); m != nil && m.HasState(o.State) {
				m.SetState(o.State, 0)
				started = true
			}
		}
		if !started {
			return none, rep, fmt.Errorf("clip graph: -state %s: no machine layer of the graph has that state (it has %v)", o.State, states)
		}
	}
	rig, err := anim3d.NewRigAllSkins(doc)
	if err != nil {
		return none, rep, fmt.Errorf("clip graph: %w", err)
	}
	rp := newRigPose(rig)
	times := frameTimes(o.Duration, o.FPS)
	fired := map[string]bool{}
	apply := func(t float64) {
		for _, s := range o.Set {
			switch types[s.Name] {
			case "bool":
				g.SetBool(s.Name, s.Bool)
			case "trigger":
				if !fired[s.Name] && t >= s.From-1e-9 {
					fired[s.Name] = true
					g.Trigger(s.Name)
				}
			default:
				v := s.From
				if s.To != s.From {
					v += (s.To - s.From) * t / o.Duration
				}
				g.SetFloat(s.Name, float32(v))
			}
		}
	}
	rep.States = map[string][]string{}
	note := func() {
		for _, layer := range machines {
			st := g.LayerState(layer)
			if seq := rep.States[layer]; len(seq) == 0 || seq[len(seq)-1] != st {
				rep.States[layer] = append(seq, st)
			}
		}
	}
	var c sampledClip
	// Discard notifications queued before this recording began.
	morphs := make(map[int][]float32)
	g.DrainEvents()
	prev := 0.0
	for i, t := range times {
		apply(t)
		var pose anim3d.Pose
		if i == 0 {
			pose = g.Update(0)
		} else {
			pose = g.Update(time.Duration(math.Round((t - prev) * float64(time.Second))))
		}
		// A source timestamp repeats on each loop and has no unique mapping through a blend. Record the frame that received the event.
		for _, fired := range g.DrainEvents() {
			e := fired.Event
			rep.Events = append(rep.Events, scene.GLBClipEvent{Time: float32(t), Name: e.Name, Payload: e.Payload, Data: e.Data})
		}
		for node, sample := range pose.Morphs {
			width := len(sample.Weights)
			values, ok := morphs[node]
			if !ok {
				rest := gltf.ResolveWeights(doc, node)
				if width == 0 || width != len(rest) || width > math.MaxUint32/4/len(times) {
					return none, rep, fmt.Errorf("clip graph: invalid morph track on node %d", node)
				}
				// A target may first appear mid-take or disappear when a transition ends.
				values = slices.Repeat(rest, len(times))
				morphs[node] = values
			}
			if width != len(values)/len(times) {
				return none, rep, fmt.Errorf("clip graph: morph width changed on node %d", node)
			}
			copy(values[i*width:], sample.Weights)
		}
		prev = t
		note()
		frame := slices.Clone(rp.restLocal)
		for j := range min(len(frame), len(pose.Joints)) {
			frame[j] = pose.Joints[j]
		}
		c.times = append(c.times, t)
		c.frames = append(c.frames, frame)
	}
	if len(rep.States) == 0 {
		rep.States = nil
	}
	rep.Duration, rep.Frames = r6(times[len(times)-1]), len(times)
	an := rp.animation("", c)
	for _, node := range slices.Sorted(maps.Keys(morphs)) {
		an.Channels = append(an.Channels, scene.GLBNodeChannel{Node: node, Path: "weights", Values: morphs[node]})
	}
	an.Events = rep.Events
	rep.curvePlayback = directGraphClip(g)
	return an, rep, nil
}

// Only a single clip with a fixed playback rate maps graph time directly to authored keys.
func directGraphClip(g *anim3d.Graph) curvePlayback {
	layers := g.Resource().Root.Layers
	if len(layers) != 1 {
		return curvePlayback{}
	}
	l := layers[0]
	if l.Mode == "additive" || l.WeightParam != "" || l.Weight != nil && *l.Weight != 1 || l.Mask != nil || l.TimeScale != nil || l.TimeSeek != nil {
		return curvePlayback{}
	}
	if l.Machine == nil {
		return curvePlayback{source: l.Clip, loop: l.Loop == nil || *l.Loop, speed: 1}
	}
	if len(l.Machine.Transitions) == 0 {
		for _, s := range l.Machine.States {
			if s.Name == g.LayerState(l.Name) && s.TimeScale == nil && s.TimeSeek == nil && s.Speed >= 0 {
				speed := s.Speed
				if speed == 0 {
					speed = 1
				}
				return curvePlayback{source: s.Clip, loop: s.Loop == nil || *s.Loop, speed: speed}
			}
		}
	}
	return curvePlayback{}
}
