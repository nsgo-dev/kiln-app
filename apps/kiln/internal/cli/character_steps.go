package cli

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/game/pkg/gltf"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/anim"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/gen"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

// The steps after the model turn it into a game asset, each by running another kiln command through sub on the newest model, p.cur.

// joinNums writes numbers as a comma-separated flag value.
func joinNums(fs []float64) string {
	parts := make([]string, len(fs))
	for i, f := range fs {
		parts[i] = num(f)
	}
	return strings.Join(parts, ",")
}

// chainStep runs the kiln command args as a local step that reads p.cur and reads, and writes out, which then becomes p.cur.
func (p *characterRun) chainStep(step, out, note string, args []string, reads ...string) (characterStep, error) {
	st, err := p.local(step, inputsOf(args, append([]string{p.cur}, reads...)...), note, []string{out}, func() error { return p.sub(args...) })
	if err == nil {
		p.cur = out
	}
	return st, err
}

// joinNotes joins the notes that are not empty.
func joinNotes(notes ...string) string {
	return strings.Join(slices.DeleteFunc(notes, func(s string) bool { return s == "" }), "; ")
}

// meshStep scales the model to the character's height on the ground first, so every later step, the clips' strides and the rig's springs included, works in metres, then decimates it to the budget, keeping the face finer where kiln mesh can. It scales by the height, not the largest extent, since a T-pose's arms or a prop held sideways can reach wider than the character is tall.
func (p *characterRun) meshStep() (characterStep, error) {
	g := &p.c.Game
	out := p.file("-mesh.glb")
	// A generated model's UV atlas is cut into many charts; decimating across their seams keeps the budget for the shape.
	args := []string{"mesh", p.cur, "-o", out, "-center", "-ground", "-normalize-height", num(p.c.Height), "-target-tris", strconv.Itoa(g.Tris), "-protect", "head", "-max-texture", strconv.Itoa(g.Texture), "-free-seams"}
	return p.chainStep(stepMesh, out, "", args)
}

// projectViews are the views kiln project paints: the orthographic ones.
var projectViews = []string{"front", "back", "left", "right"}

// textureStep paints the concept views over the generated colours, whose lighting the generator baked in.
func (p *characterRun) textureStep() (characterStep, error) {
	out := p.file("-textured.glb")
	args := []string{"project", p.cur, "-o", out, "-size", strconv.Itoa(p.c.Game.Texture)}
	var views []string
	for _, v := range p.c.Views {
		if slices.Contains(projectViews, v) {
			path := gen.ViewPath(p.viewsDir, v)
			args = append(args, "-view", v+"="+path)
			views = append(views, path)
		}
	}
	if len(views) == 0 {
		return characterStep{State: "skipped", Note: "no front, back, left or right view to paint"}, nil
	}
	// Flatten the shading painted into the views and, where no view sees, keep the model's own texture matched to the views' colours, rather than spreading the seen colours over the hidden parts.
	args = append(args, "-flatten", "-fill", "texture")
	// kiln project -parts splits the model into part materials, and so does kiln mesh -toon, which splits every material it is given again: only one of them may split, and the toon step's split is the one that carries the toon looks.
	if p.c.Game.Look != "toon" {
		args = append(args, "-parts")
	}
	return p.chainStep(stepTexture, out, "", args, views...)
}

// toonStep splits the model into face, skin, hair and cloth, each with a toon material of its own, before the rig, so every later file carries them.
func (p *characterRun) toonStep() (characterStep, error) {
	out := p.file("-toon.glb")
	args := []string{"mesh", p.cur, "-o", out, "-toon"}
	if f := p.c.Game.ToonFlat; f != nil {
		args = append(args, "-toon-flat", num(*f))
	}
	return p.chainStep(stepToon, out, "", args)
}

// rigReport is the file the rig step keeps kiln rig's report in, which the review step frames the face from.
func (p *characterRun) rigReport() string { return p.file("-rig.json") }

func (p *characterRun) rigStep() (characterStep, error) {
	out := p.file("-rigged.glb")
	args := []string{"rig", p.cur, "-o", out}
	if len(p.c.Game.Chains) > 0 {
		args = append(args, "-chains", strings.Join(p.c.Game.Chains, ","))
	}
	inputs := []string{p.cur}
	if p.c.Parts.Body != nil {
		front, back := gen.ViewPath(p.viewsDir, "front"), gen.ViewPath(p.viewsDir, "back")
		args = append(args, "-body", "-body-front", front, "-body-back", back)
		if len(p.c.Parts.Outfit) > 0 {
			args = append(args, "-outfit", strings.Join(p.c.Parts.Outfit, ","))
			if p.c.Parts.OutfitFit != "" {
				args = append(args, "-outfit-fit", p.c.Parts.OutfitFit)
			}
		}
		if p.c.Parts.ClothFrom != "" {
			args = append(args, "-cloth-from", p.c.Parts.ClothFrom)
		}
		if p.c.KeepsSurface() {
			args = append(args, "-body-keep-surface")
		}
		inputs = append(inputs, front, back)
	}
	// The springs' version stands for the rig's chains and weights: a work dir rigged before they changed is rigged again.
	settings := append(slices.Clone(args), fmt.Sprintf("springs=%d", anim.SpringSetupVersion))
	st, err := p.local(stepRig, inputsOf(settings, inputs...), "", []string{out, p.rigReport()}, func() error {
		data, err := p.subOut(args...)
		if err != nil {
			return err
		}
		return os.WriteFile(p.rigReport(), data, 0o644)
	})
	if err == nil {
		p.cur = out
	}
	return st, err
}

// expressionsStep adds the face shapes. They are dense morph targets on every vertex of each part they move, so the file grows with the budget times the shapes; a model NSGo Game would refuse for its size fails here, where the fix is plain, rather than in the clips step that loads it next.
func (p *characterRun) expressionsStep() (characterStep, error) {
	g := &p.c.Game
	out := p.file("-face.glb")
	sets := g.Expressions
	inputs := []string{p.cur}
	// A face built from parts carries every VRM expression, and its shapes move it alone.
	var parts []string
	if f := p.c.Parts.Face; f != nil {
		if !slices.Contains(sets, "vrm") {
			sets = append([]string{"vrm"}, sets...)
		}
		front := gen.ViewPath(p.viewsDir, "front")
		parts = []string{"-face-parts", front, "-face-blush=" + strconv.FormatBool(f.HasBlush())}
		inputs = append(inputs, front)
		// The hair is built on the face's head template, in the same pass that lays it, from where its registration placed the concept.
		if len(p.c.Parts.Hair) > 0 {
			back := gen.ViewPath(p.viewsDir, "back")
			parts = append(parts, "-hair-parts", back, "-hair-kinds", strings.Join(p.c.HairKindsOf(), ","))
			if from := p.c.HairFrom(); from != gen.HairSources[0] {
				parts = append(parts, "-hair-from", from)
			}
			// Over the model's own surface the face is only measured, to place the hair's chains along the model's locks, and the painted face keeps its decals.
			if p.c.KeepsSurface() {
				parts = append(parts, "-parts-keep-surface")
			}
			inputs = append(inputs, back)
		}
	}
	key := append([]string{"mesh", p.cur, "-o", out, "-add-shapes", strings.Join(sets, ",")}, parts...)
	// Whether the face is painted follows from the model alone, so it is looked for only when the step runs, not on every run that finds the step's output current.
	detect := g.ExpressionsDefaulted && !slices.Contains(sets, "vrm")
	if detect {
		key = append(key, "vrm if painted")
	}
	st, err := p.local(stepExpressions, inputsOf(key, inputs...), "", []string{out}, func() error {
		if detect && paintedFace(p.cur) {
			sets = append([]string{"vrm"}, sets...)
		}
		args := append([]string{"mesh", p.cur, "-o", out, "-add-shapes", strings.Join(sets, ",")}, parts...)
		if err := p.sub(args...); err != nil {
			return err
		}
		if _, err := convertToGLB(out, ""); err != nil {
			return fmt.Errorf("NSGo Game cannot load %s with the %s shapes on %d triangles (%w); lower game.tris or drop a set from game.expressions", out, strings.Join(sets, " and "), g.Tris, err)
		}
		return nil
	})
	if err == nil {
		p.cur = out
	}
	return st, err
}

// paintedFace reports whether the model at path has eyes and a mouth painted in its texture, which the vrm set moves with decals; the model's own load errors surface in the step that adds the shapes.
func paintedFace(path string) bool {
	sc, ds, err := loadMeshInput(path)
	if err != nil || diag.HasErrors(ds) || sc == nil || sc.Built == nil {
		return false
	}
	return scene.HasPaintedFace(sc.Built)
}

// clipsFile, beside the clips model, lists each clip's length, which the review step plays it for.
func (p *characterRun) clipsFile() string { return p.file("-clips.json") }

// characterClip is one clip in the clips file.
type characterClip struct {
	Name     string  `json:"name"`
	Duration float64 `json:"duration"`
	// Travel is how far forward (+Z) the hips move over the clip, and Lift how high a jump rises, in metres; the review frames them.
	Travel float64 `json:"travel,omitempty"`
	Lift   float64 `json:"lift,omitempty"`
	// SpringSeam, HairHits and SkirtHits are what kiln clip's spring bake reported: a cycle's largest chain turn across its loop before closing it, in degrees, and the keys a hair or skirt chain passes into its colliders.
	SpringSeam float64 `json:"springSeam,omitempty"`
	HairHits   int     `json:"hairHits,omitempty"`
	SkirtHits  int     `json:"skirtHits,omitempty"`
}

func (p *characterRun) clipsStep() (characterStep, error) {
	out := p.file("-clips.glb")
	settings := []string{"clips=" + strings.Join(p.c.Game.Clips, ","), "springs=baked"}
	note := ""
	in := p.cur
	st, err := p.local(stepClips, inputsOf(settings, in), note, []string{out, p.clipsFile()}, func() error {
		var clips []characterClip
		src := in
		for _, c := range p.c.Game.Clips {
			args := []string{"clip", c, src, "-o", out}
			data, err := p.subOut(args...)
			if err != nil {
				return err
			}
			var doc clipResult
			if err := json.Unmarshal(data, &doc); err != nil {
				return fmt.Errorf("kiln clip %s: %w", c, err)
			}
			if doc.Gait == nil || doc.Gait.Duration <= 0 {
				return fmt.Errorf("kiln clip %s reported no duration", c)
			}
			gr := doc.Gait
			cl := characterClip{Name: c, Duration: gr.Duration, Lift: gr.Height}
			if !gr.InPlace {
				cl.Travel = max(gr.Speed*gr.Duration, gr.Distance)
			}
			if sp := doc.Springs; sp != nil {
				cl.SpringSeam, cl.HairHits, cl.SkirtHits = sp.Seam, sp.HairHits, sp.SkirtHits
			}
			clips = append(clips, cl)
			if doc.Springs != nil {
				// kiln clip bakes the rig's hair and skirt springs into every clip, so a game without spring bones and the review show them moving.
				note = fmt.Sprintf("%d spring chains baked into every clip", doc.Springs.Chains)
			}
			src = out
		}
		data, err := json.MarshalIndent(clips, "", "  ")
		if err != nil {
			return err
		}
		return os.WriteFile(p.clipsFile(), append(data, '\n'), 0o644)
	})
	if st.State == "ran" {
		st.Note = note
	}
	if err == nil {
		p.cur = out
	}
	return st, err
}

// vrmArgs is the kiln command that writes in as a VRM to out, with the character's name and game.authors in its meta, or nil with the reason when it cannot: the character names no author, which a VRM's meta requires.
func (p *characterRun) vrmArgs(in, out string) ([]string, string) {
	if len(p.c.Game.Authors) == 0 {
		return nil, "a VRM's meta needs an author: list them in game.authors"
	}
	args := []string{"vrm", in, "-o", out, "-name", p.c.Name}
	for _, au := range p.c.Game.Authors {
		args = append(args, "-author", au)
	}
	return args, ""
}

// lodSlack is how far past its ratio a LOD level may land before the export step warns: UV seams and borders hold back the decimator a little on every model.
const lodSlack = 0.1

// exportStep writes the deliverables into export/: the game .glb with its LOD chain and import sidecar, a .vrm and a USD-ready .glb, one level with no LOD nodes, which Apple's USDZ tools would show all at once. They carry the materials of the model they come from: the toon look only when the toon step gave the model toon materials.
func (p *characterRun) exportStep() (characterStep, error) {
	g := &p.c.Game
	dir := filepath.Join(p.dir, "export")
	var runs [][]string
	var outputs, notes []string
	var usd, lodGLB string
	for _, kind := range g.Export {
		switch kind {
		case "glb":
			out := filepath.Join(dir, p.name+".glb")
			args := []string{"mesh", p.cur, "-o", out}
			// Level 0 is the budget mesh the mesh step already decimated, the face kept finer; the coarser levels are seen from too far for a finer face to show, so they decimate evenly and land near their ratios.
			if len(g.LODs) > 1 {
				args = append(args, "-lods", joinNums(g.LODs))
				lodGLB = out
				// Expressions show only up close: the finest level alone carries them, which keeps the file within what NSGo Game loads, and the coarser ones the face decals' alone.
				if g.Rigged() && len(g.Expressions) > 0 {
					args = append(args, "-lod-shapes", "1")
				}
			} else if len(g.LODs) == 1 && g.LODs[0] < 1 {
				args = append(args, "-decimate", num(g.LODs[0]))
			}
			runs, outputs = append(runs, args), append(outputs, out)
		case "vrm":
			out := filepath.Join(dir, p.name+".vrm")
			args, why := p.vrmArgs(p.cur, out)
			if args == nil {
				notes = append(notes, "no .vrm: "+why)
				p.doc.Warnings = append(p.doc.Warnings, "no "+out+": "+why)
				continue
			}
			runs, outputs = append(runs, args), append(outputs, out)
		case "usd":
			usd = filepath.Join(dir, p.name+"-usd.glb")
			runs, outputs = append(runs, []string{"mesh", p.cur, "-o", usd}), append(outputs, usd)
		}
	}
	var settings []string
	for _, r := range runs {
		settings = append(settings, strings.Join(r, " "))
	}
	in := p.cur
	var made []string
	st, err := p.local(stepExport, inputsOf(settings, in), joinNotes(notes...), outputs, func() error {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		for _, r := range runs {
			data, err := p.subOut(r...)
			if err != nil {
				return err
			}
			if r[0] == "mesh" && r[2] == "-o" && r[3] == lodGLB {
				made = append(made, p.checkLODs(data)...)
			}
		}
		// A file NSGo Game refuses, such as one past its decoded geometry cap, fails here rather than in the game.
		for _, out := range outputs {
			if strings.HasSuffix(out, ".glb") {
				if _, err := convertToGLB(out, ""); err != nil {
					return fmt.Errorf("NSGo Game cannot load %s: %w", out, err)
				}
			}
			if fi, err := os.Stat(out); err == nil {
				made = append(made, fmt.Sprintf("%s %.1f MB", filepath.Base(out), float64(fi.Size())/1e6))
			}
		}
		return nil
	})
	if st.State == "ran" {
		st.Note = joinNotes(append(notes, made...)...)
	}
	if err == nil && usd != "" && st.State != "planned" {
		issues, err := usdIssues(usd)
		if err != nil {
			return st, err
		}
		for _, is := range issues {
			p.doc.Warnings = append(p.doc.Warnings, usd+" is not USD-ready: "+is)
		}
	}
	return st, err
}

// checkLODs reads kiln mesh's report of a LOD chain, warns about each level that kept more than lodSlack past its ratio, and returns the levels' triangle counts, their share of level 0 and the coarser levels' largest deviation from it for the step's note.
func (p *characterRun) checkLODs(data []byte) []string {
	var doc struct {
		LODs []lodLevelResult `json:"lods"`
	}
	if json.Unmarshal(data, &doc) != nil || len(doc.LODs) == 0 {
		return nil
	}
	base := doc.LODs[0].Triangles
	counts := make([]string, len(doc.LODs))
	var devs []string
	for i, l := range doc.LODs {
		counts[i] = fmt.Sprintf("%d (%.0f%%)", l.Triangles, 100*float64(l.Triangles)/float64(max(base, 1)))
		// The face decals every level keeps whole are no part of the share a level decimates to.
		kept := l.KeptTriangles
		want := float64(base-kept) * l.Ratio / doc.LODs[0].Ratio
		if i > 0 && float64(l.Triangles-kept) > want*(1+lodSlack) {
			p.doc.Warnings = append(p.doc.Warnings, fmt.Sprintf("LOD %d kept %d triangles, %.0f%% of level 0 against its ratio of %g: seams or borders held the decimator back", i, l.Triangles, 100*float64(l.Triangles)/float64(base), l.Ratio))
		}
		if i > 0 && l.Deviation != nil {
			devs = append(devs, fmt.Sprintf("%.1f", l.Deviation.Max*1000))
		}
	}
	out := []string{"LOD triangles " + strings.Join(counts, "/")}
	if len(devs) > 0 {
		out = append(out, "LOD max deviation "+strings.Join(devs, "/")+" mm")
	}
	return out
}

// usdIssues lists what in a .glb Apple's USDZ converter cannot carry over: required or compression extensions, textures other than PNG and JPEG, more than four joint influences a vertex, and primitives other than triangle lists.
func usdIssues(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) < 20 || binary.LittleEndian.Uint32(data[0:4]) != 0x46546C67 || binary.LittleEndian.Uint32(data[16:20]) != 0x4E4F534A {
		return nil, errors.New(path + " is not a binary glTF")
	}
	n := int(binary.LittleEndian.Uint32(data[12:16]))
	if 20+n > len(data) {
		return nil, errors.New(path + ": truncated JSON chunk")
	}
	var doc struct {
		ExtensionsUsed     []string `json:"extensionsUsed"`
		ExtensionsRequired []string `json:"extensionsRequired"`
		Images             []struct {
			MIMEType string `json:"mimeType"`
			URI      string `json:"uri"`
		} `json:"images"`
		Meshes []struct {
			Name       string `json:"name"`
			Primitives []struct {
				Mode       *int           `json:"mode"`
				Attributes map[string]int `json:"attributes"`
			} `json:"primitives"`
		} `json:"meshes"`
	}
	if err := json.Unmarshal(data[20:20+n], &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var issues []string
	if len(doc.ExtensionsRequired) > 0 {
		issues = append(issues, "it requires "+strings.Join(doc.ExtensionsRequired, ", "))
	}
	for _, e := range doc.ExtensionsUsed {
		if slices.Contains([]string{"KHR_draco_mesh_compression", "EXT_meshopt_compression", "KHR_mesh_quantization", "KHR_texture_basisu", "EXT_texture_webp", "EXT_texture_avif"}, e) && !slices.Contains(doc.ExtensionsRequired, e) {
			issues = append(issues, "it uses "+e)
		}
	}
	for i, im := range doc.Images {
		if im.MIMEType != "" && im.MIMEType != "image/png" && im.MIMEType != "image/jpeg" {
			issues = append(issues, fmt.Sprintf("image %d is %s, not PNG or JPEG", i, im.MIMEType))
		}
	}
	for _, m := range doc.Meshes {
		for _, pr := range m.Primitives {
			if _, ok := pr.Attributes["JOINTS_1"]; ok {
				issues = append(issues, "mesh "+m.Name+" weighs a vertex to more than four joints")
				break
			}
			if pr.Mode != nil && *pr.Mode != 4 {
				issues = append(issues, fmt.Sprintf("mesh %s draws mode %d, not triangles", m.Name, *pr.Mode))
				break
			}
		}
	}
	return issues, nil
}

// sceneStep lays the finished model in a studio scene in the character's look; the model is already at height on the ground.
func (p *characterRun) sceneStep() (characterStep, error) {
	args := []string{"import", p.cur, "-o", p.scene, "-look", p.c.Game.Look}
	return p.local(stepScene, inputsOf(args, p.cur), "", []string{p.scene}, func() error { return p.sub(args...) })
}

// target is the scene object the import made for the model, which the review frames.
func (p *characterRun) target() string {
	return sanitizeFilePart(strings.TrimSuffix(filepath.Base(p.cur), filepath.Ext(p.cur)))
}

func (p *characterRun) turntable() (characterStep, error) {
	lookPath := p.a.lookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	anim := filepath.Join(p.turnDir, "anim.gif")
	flagAnim, note := "-gif", ""
	if _, err := lookPath("ffmpeg"); p.mp4 && err == nil {
		anim, flagAnim = filepath.Join(p.turnDir, "anim.mp4"), "-mp4"
	} else if p.mp4 {
		note = "ffmpeg is not on PATH, so the turntable is a GIF"
	}
	// kiln turntable frames a scene's subject without its floor. The bounding box frames it tighter than its sphere, which a prop held out to one side widens, so the figure stays large in the portrait frame.
	args := append([]string{"turntable", p.scene, "-o", p.turnDir, flagAnim, "-frames", strconv.Itoa(p.frames), "-size", p.size.String(), "-fit", "box", "-margin", turntableMargin}, p.antialias()...)
	settings := args[4:len(args):len(args)]
	return p.local(stepTurntable, inputsOf(settings, p.scene, p.cur), note, []string{anim, filepath.Join(p.turnDir, "contact.png")}, func() error {
		return p.sub(append(args, "-device", p.device)...)
	})
}

// turntableMargin leaves a thin border around the bounding box's corners at the angle where they reach furthest.
const turntableMargin = "1.05"

// antialias is the -ss and -msaa every turntable and review render takes: a toon model's outlines and thin props stair-step without them.
func (p *characterRun) antialias() []string {
	return []string{"-ss", strconv.Itoa(p.ss), "-msaa", "4"}
}

// reviewFPS is the frame rate of the clips' contact sheets: enough frames to read a step or a swing.
const reviewFPS = 8

// reviewStep renders what a person checks before shipping: the views sheet, a close-up of the face and a contact sheet of every clip.
func (p *characterRun) reviewStep() (characterStep, error) {
	dir := filepath.Join(p.dir, "review")
	views, face := filepath.Join(dir, "views.png"), filepath.Join(dir, "face.png")
	outputs := []string{views, face}
	reads := []string{p.scene, p.cur}
	var clips []characterClip
	hasClips := p.c.Game.Rigged() && len(p.c.Game.Clips) > 0
	if hasClips {
		reads = append(reads, p.clipsFile())
		if data, err := os.ReadFile(p.clipsFile()); err == nil {
			if err := json.Unmarshal(data, &clips); err != nil {
				return characterStep{}, fmt.Errorf("%s: %w", p.clipsFile(), err)
			}
		}
		for _, c := range p.c.Game.Clips {
			outputs = append(outputs, filepath.Join(dir, "clips", c, "contact.png"))
		}
	}
	if p.c.Game.Rigged() {
		reads = append(reads, p.rigReport())
	}
	// The face's score against the front view, for a character exported as a .glb with a face to score.
	front := gen.ViewPath(p.viewsDir, "front")
	exported := filepath.Join(p.dir, "export", p.name+".glb")
	score := filepath.Join(dir, "score.json")
	scored := p.c.Game.Rigged() && slices.Contains(p.c.Game.Export, "glb") && allExist(front)
	if scored {
		reads = append(reads, front)
		outputs = append(outputs, score)
	}
	target := p.target()
	aa := p.antialias()
	settings := append([]string{"size=" + p.size.String(), "target=" + target, "fps=" + strconv.Itoa(reviewFPS)}, aa...)
	return p.local(stepReview, inputsOf(settings, reads...), "", outputs, func() error {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		if err := p.sub(append([]string{"views", p.scene, "-o", views, "-target", target, "-size", p.size.String(), "-device", p.device}, aa...)...); err != nil {
			return err
		}
		eye, at := p.faceCamera()
		side := strconv.Itoa(min(p.size.W, p.size.H))
		if err := p.sub(append([]string{"render", p.scene, "-o", face, "-size", side + "x" + side, "-cam-pos", eye, "-look-at", at, "-device", p.device}, aa...)...); err != nil {
			return err
		}
		frameSize := size{W: max(max(p.size.W, p.size.H)/2, 16), H: max(min(p.size.W, p.size.H)/2, 12)}
		for _, c := range clips {
			cut, err := p.writeClipCutscene(c)
			if err != nil {
				return err
			}
			eye, at := p.clipCamera(c, frameSize)
			if err := p.sub(append([]string{"frames", p.scene, "-anim", cut, "-o", filepath.Join(dir, "clips", c.Name), "-fps", strconv.Itoa(reviewFPS), "-size", frameSize.String(), "-cam-pos", eye, "-look-at", at, "-device", p.device}, aa...)...); err != nil {
				return err
			}
		}
		if scored {
			args := []string{"score", exported, "-concept", front, "-o", score, "-device", p.device}
			if vrm := filepath.Join(p.dir, "export", p.name+".vrm"); allExist(vrm) {
				args = append(args, "-vrm", vrm)
			}
			if err := p.sub(args...); err != nil {
				return err
			}
		}
		return nil
	})
}

// faceCamera places the face close-up's camera in front of the rig's Head bone, at the eyes, a third of the way from its joint to the top of the head, as far away as frames the head and the hair around it; without a rig report it takes the head as the top eighth of the height.
func (p *characterRun) faceCamera() (eye, at string) {
	h := p.c.Height
	center := [3]float64{0, h * 0.9, 0}
	length := h / 8
	if data, err := os.ReadFile(p.rigReport()); err == nil {
		var doc rigResult
		if json.Unmarshal(data, &doc) == nil {
			for _, b := range doc.Bones {
				if b.Name != "Head" {
					continue
				}
				d := [3]float64{b.Tail[0] - b.Head[0], b.Tail[1] - b.Head[1], b.Tail[2] - b.Head[2]}
				if l := math.Sqrt(d[0]*d[0] + d[1]*d[1] + d[2]*d[2]); l > 0 {
					length = l
					center = [3]float64{b.Head[0] + d[0]*0.35, b.Head[1] + d[1]*0.35, b.Head[2] + d[2]*0.35}
				}
			}
		}
	}
	return vec3(center[0], center[1], center[2]+length*3.2), vec3(center[0], center[1], center[2])
}

// vec3 writes a point as a flag value.
func vec3(x, y, z float64) string {
	r := func(f float64) string { return num(math.Round(f*1e4) / 1e4) }
	return r(x) + "," + r(y) + "," + r(z)
}

// clipCamera looks at the character's left side from far enough that the whole clip stays in a frame of fs: its travel forward and a jump's rise, under the vertical field of view kiln import gives the scene's camera.
func (p *characterRun) clipCamera(c characterClip, fs size) (eye, at string) {
	const fov = 40 * math.Pi / 180
	h := p.c.Height
	tanV := math.Tan(fov / 2)
	tanH := tanV * float64(fs.W) / float64(fs.H)
	// The body reaches about 0.45 of its height ahead of and behind the hips, arms and skirt included.
	wide, tall := c.Travel+0.9*h, 1.15*h+c.Lift
	d := max(wide/2/tanH, tall/2/tanV)
	y, z := tall/2-0.05*h, c.Travel/2
	return vec3(d, y+0.1*h, z), vec3(0, y, z)
}

// writeClipCutscene writes the timeline that plays clip c on the model for its length, beside the scene, whose file it names. A clip that keys the face's blink shape also gets a morph track playing it, in an animation file beside the cutscene: NSGo Game's timeline plays a gltfClip's joints but not its morph weights.
func (p *characterRun) writeClipCutscene(c characterClip) (string, error) {
	path := p.file("." + c.Name + ".cutscene.yaml")
	length := strconv.FormatFloat(c.Duration, 'f', 4, 64) + "s"
	body := fmt.Sprintf("version: 2\nkind: timeline\nscene: %s\nlength: %s\ntracks:\n  - id: play\n    kind: animation\n    target: %s\n    clips:\n      - {start: 0s, duration: %s, gltfClip: %s}\n", filepath.Base(p.scene), length, p.target(), length, c.Name)
	keys, err := clipBlink(p.cur, c.Name)
	if err != nil {
		return "", err
	}
	if len(keys) > 0 {
		face := p.file("." + c.Name + ".blink.animation.yaml")
		var b strings.Builder
		fmt.Fprintf(&b, "type: animation\nversion: 1\nlength: %s\ntracks:\n- target: %s\n  property: morph.blink\n  keys:\n", strconv.FormatFloat(c.Duration, 'f', 4, 64), p.target())
		end, _ := strconv.ParseFloat(strconv.FormatFloat(c.Duration, 'f', 4, 64), 64)
		for _, k := range keys {
			// Keys on the timeline's 4-decimal length, the last one at its end.
			t, _ := strconv.ParseFloat(strconv.FormatFloat(k[0], 'f', 4, 64), 64)
			fmt.Fprintf(&b, "  - {time: %s, value: %s}\n", strconv.FormatFloat(min(t, end), 'f', -1, 64), strconv.FormatFloat(k[1], 'f', 4, 64))
		}
		if err := os.WriteFile(face, []byte(b.String()), 0o644); err != nil {
			return "", err
		}
		body += fmt.Sprintf("  - id: blink\n    kind: animation\n    target: %s\n    clips:\n      - {start: 0s, duration: %s, animation: %s}\n", p.target(), length, filepath.Base(face))
	}
	return path, os.WriteFile(path, []byte(body), 0o644)
}

// clipBlink returns the keys, as time and weight, of the blink morph target in the clip named name of the model glb, nil when the clip keys no blink.
func clipBlink(glb, name string) ([][2]float64, error) {
	data, err := os.ReadFile(glb)
	if err != nil {
		return nil, err
	}
	doc, err := gltf.Load(data, nil)
	if err != nil {
		return nil, fmt.Errorf("load %s: %w", glb, err)
	}
	for _, an := range doc.Animations {
		if an.Name != name {
			continue
		}
		for _, ch := range an.Channels {
			if ch.Path != gltf.PathWeights || ch.TargetNode < 0 || ch.TargetNode >= len(doc.Nodes) || ch.Stride <= 0 || ch.Interpolation == gltf.InterpolationCubicSpline {
				continue
			}
			m := doc.Nodes[ch.TargetNode].Mesh
			if m < 0 || m >= len(doc.Meshes) {
				continue
			}
			bi := slices.Index(doc.Meshes[m].MorphTargetNames(), "blink")
			if bi < 0 || bi >= ch.Stride || len(ch.Values) < len(ch.Times)*ch.Stride {
				continue
			}
			var keys [][2]float64
			for k, t := range ch.Times {
				keys = append(keys, [2]float64{float64(t), float64(ch.Values[k*ch.Stride+bi])})
			}
			if slices.ContainsFunc(keys, func(k [2]float64) bool { return k[1] > 0 }) {
				return keys, nil
			}
		}
	}
	return nil, nil
}
