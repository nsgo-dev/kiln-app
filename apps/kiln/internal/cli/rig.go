package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/game/pkg/gltf"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/anim"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/autorig"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/garment"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/media"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/render"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

var rigCommand = &command{
	name:    "rig",
	args:    "<model.glb|.gltf|.obj|.stl>",
	summary: "Fit a humanoid skeleton named for NSGo Game's humanoid roles, or a quadruped one, to an unskinned mesh and weight it by geodesic voxel binding, so kiln retarget and gltfClip animate it",
	define:  defineRig,
}

type rigResult struct {
	result
	Input  string `json:"input"`
	Output string `json:"output,omitempty"`
	// Preview is the -preview image of the skin weights, each bone in its report colour.
	Preview  string `json:"preview,omitempty"`
	Template string `json:"template"`
	scene.AutoRigReport
	// Body is the template body -body built in place of the model's own body.
	Body *scene.TemplateBodyReport `json:"body,omitempty"`
	// SpringBones is the chains' springs as the VRMC_springBone extension written into the output, joints and colliders by node index.
	SpringBones json.RawMessage `json:"springBones,omitempty"`
}

// landmarkFlag is the repeatable -landmark name=x,y,z flag.
type landmarkFlag map[string][3]float64

func (l *landmarkFlag) String() string {
	if l == nil || len(*l) == 0 {
		return ""
	}
	parts := make([]string, 0, len(*l))
	for _, k := range sortedKeys(*l) {
		p := (*l)[k]
		parts = append(parts, fmt.Sprintf("%s=%g,%g,%g", k, p[0], p[1], p[2]))
	}
	return strings.Join(parts, " ")
}

func (l *landmarkFlag) Set(s string) error {
	name, val, ok := strings.Cut(s, "=")
	name = strings.TrimSpace(name)
	if !ok || name == "" {
		return fmt.Errorf("want name=x,y,z, got %q", s)
	}
	if !slices.Contains(autorig.LandmarkNames, name) && !slices.Contains(autorig.QuadrupedLandmarkNames, name) {
		return fmt.Errorf("unknown landmark %q (want one of %s; or for a quadruped %s)", name, strings.Join(autorig.LandmarkNames, ", "), strings.Join(autorig.QuadrupedLandmarkNames, ", "))
	}
	parts := strings.Split(val, ",")
	if len(parts) != 3 {
		return fmt.Errorf("%s: want x,y,z in metres, got %q", name, val)
	}
	var p [3]float64
	for i, part := range parts {
		v, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("%s: want three finite numbers, got %q", name, val)
		}
		p[i] = v
	}
	if *l == nil {
		*l = landmarkFlag{}
	}
	if _, dup := (*l)[name]; dup {
		return fmt.Errorf("%s is set twice", name)
	}
	(*l)[name] = p
	return nil
}

func defineRig(a *app, fs *flag.FlagSet) func(args []string) error {
	var (
		out, template, up, front, orient          string
		preview, view, chains                     string
		bodyFront, bodyBack, bodyOverlay          string
		outfit, outfitFit, clothFrom              string
		voxels                                    int
		landmarks                                 landmarkFlag
		asJSON, body, bodyKeep                    bool
		compactHair, compactFingers, compactSkirt bool
	)
	prevSz := size{W: 480, H: 480}
	fs.StringVar(&out, "o", "", "output `file` (.glb) (default out/<name>-rigged.glb)")
	fs.StringVar(&template, "template", autorig.TemplateHumanoid, "skeleton `template` to fit: humanoid, standing in a T-, A- or I-pose, or quadruped, standing on four legs and facing the -front axis")
	fs.StringVar(&up, "up", "+y", "`axis` the character stands along in the loaded model, after its format's own frame (an .stl is read Z-up): +x, -x, +y, -y, +z or -z; the output stands along +Y")
	fs.StringVar(&front, "front", "+z", "`axis` the character faces in the loaded model: +x, -x, +y, -y, +z or -z; the output faces +Z")
	fs.Var(&landmarks, "landmark", "place a landmark at `name=x,y,z` metres in the loaded model's frame instead of where the fit finds it: a humanoid's crotch, armpit.L/R, hips, spine, chest, neck, head, headTop, clavicle, shoulder, elbow, wrist, handTip, hip, knee, ankle or toe, a quadruped's pelvis, spine, chest, neck, head, nose, tailBase, tail1, tail2, tailTip, scapula, shoulder, elbow, wrist, frontPaw, frontToe, hip, knee, hock, hindPaw or hindToe, limbs with .L or .R (the character's left and right); repeatable")
	fs.IntVar(&voxels, "voxels", autorig.DefaultResolution, fmt.Sprintf("voxels `N` along the character's height that the fit and the weights work at (%d-%d)", autorig.MinResolution, autorig.MaxResolution))
	fs.StringVar(&chains, "chains", "", "add secondary bone `kinds` to a humanoid, comma-separated, where the mesh has them hanging loose: hair (chains Hair<k>_0 to _2 under Head down the hair every eighth of the way round the head but the face, k eighths of a turn from the front toward the character's left, the locks either side of the face only where kiln mesh -toon named the face and skin parts, and Hair9_0 to _2 up a lock standing out from the top, such as an ahoge) and skirt (chains Skirt<n>_0 to _2 down a skirt or dress all round, each under a helper Skirt<n>_root under Hips that kiln clip turns to follow the thighs; -outfit skirt supplies missing sectors from the fitted tiers), for spring tracks to swing; the output carries them as the VRMC_springBone springs kiln clip bakes and kiln vrm exports, kept out of the head, chest and legs by colliders")
	fs.StringVar(&orient, "orient", "world", "joint rest `axes`: world keeps the world axes; bone turns each joint's +Y along its bone with +Z to the front, as a sculpt's orient: bone")
	fs.StringVar(&preview, "preview", "", "also render the skin weights to PNG `file`: each vertex in the colour of its bones, blended by weight, the colours listed with the bones in -json, so a joint that pulls on the wrong part shows")
	fs.Var(&prevSz, "size", "-preview size `WxH`")
	fs.StringVar(&view, "view", "", "look at the -preview from the `preset` front, back, right (or side), left, top, bottom (orthographic) or iso, or from az,el in degrees, instead of the studio camera at 32,22")
	fs.BoolVar(&compactHair, "compact-hair", false, "with hair chains, fit up to five side and back chains without separate cheek or crown chains")
	fs.BoolVar(&compactSkirt, "compact-skirt", false, "with skirt chains, fit four diagonal sectors instead of eight")
	fs.BoolVar(&compactFingers, "compact-fingers", false, "with -body, add only one joint per finger, keeping existing joints")
	fs.BoolVar(&body, "body", false, "replace a humanoid's body with the parts design's template body once rigged: a quad ring loft with the full VRM humanoid skeleton below the face (UpperChest, fifteen finger bones a hand and the toes), its skin a flat colour; the model's skin it replaces goes, its clothing stays as shells weighted to the body near it, and the body's faces under the clothing go. The model needs the toon parts kiln mesh -toon names")
	fs.BoolVar(&bodyKeep, "body-keep-surface", false, "with -body, keep the model's own textured skin and clothing: the fitted body lends them its skeleton (UpperChest, fingers, toes) and weights, the skin taking them where it lies on the body, and adds no surface of its own; not with -outfit or -cloth-from")
	fs.StringVar(&bodyFront, "body-front", "", "with -body, fit the body's visible skin to the concept's front view, image `file`, as the model stands in it")
	fs.StringVar(&bodyBack, "body-back", "", "with -body, fit the body's visible skin to the concept's back view, image `file`, too; -body-front and -body-back go together")
	fs.StringVar(&bodyOverlay, "body-overlay", "", "with -body-front, also write the visible skin's comparison with the concept's to `prefix`-front.png and -back.png: grey where both show skin, red where only the model does, blue where only the concept does")
	fs.StringVar(&outfit, "outfit", "", "experimental, opt-in: with -body, build the outfit from the garment library's `pieces`, comma-separated, fitted to the body and, with -body-front, the concept, in place of the model's clothing: "+strings.Join(garment.Pieces, ", ")+"; "+scene.PieceGenerated+" keeps the model's clothing that lies away from every piece built. The body's faces under the opaque pieces go; the skirt hangs from the Skirt chains, the boots, cuffs, buttons, brooch, bow and bracelet each wholly from one bone. With -body-overlay, the outfit's comparison with the concept's clothing goes to prefix-outfit-front.png and -back.png")
	fs.StringVar(&clothFrom, "cloth-from", "", "with -body, `mode` "+scene.ClothFromMesh+" rebuilds the model's own clothing as clean cel clothing: shards dropped, its shading smoothed and the texture redrawn in flat colours with clean trim lines; not with -outfit")
	fs.StringVar(&outfitFit, "outfit-fit", "", "with -outfit, `mode` "+scene.OutfitFitMesh+" fits the pieces to the model's own clothing before it goes: each takes the clothing's volume, hems, folds and sizes, and keeps its own clean mesh, UVs and flat colours")
	fs.BoolVar(&asJSON, "json", false, "write one JSON document to stdout, also on failure")
	return func(args []string) error {
		if len(args) != 1 {
			return usagef("rig takes one model file, got %d arguments", len(args))
		}
		names := autorig.TemplateLandmarks(template)
		if names == nil {
			return usagef("-template must be %s, got %q", strings.Join(autorig.Templates, " or "), template)
		}
		for _, name := range sortedKeys(landmarks) {
			if !slices.Contains(names, name) {
				return usagef("-landmark %s is not a %s landmark (want one of %s)", name, template, strings.Join(names, ", "))
			}
		}
		var chainKinds []string
		if chains != "" {
			if template != autorig.TemplateHumanoid {
				return usagef("-chains needs -template humanoid")
			}
			for _, k := range strings.Split(chains, ",") {
				k = strings.TrimSpace(k)
				if !slices.Contains(autorig.ChainKinds, k) {
					return usagef("-chains takes %s, got %q", strings.Join(autorig.ChainKinds, " and "), k)
				}
				if !slices.Contains(chainKinds, k) {
					chainKinds = append(chainKinds, k)
				}
			}
		}
		if orient != "world" && orient != "bone" {
			return usagef("-orient must be world or bone, got %q", orient)
		}
		var viewPreset string
		if (bodyFront != "") != (bodyBack != "") {
			return usagef("-body-front and -body-back go together")
		}
		if bodyOverlay != "" && bodyFront == "" {
			return usagef("-body-overlay compares the body with the concept, so it needs -body-front and -body-back")
		}
		if bodyFront != "" && !body {
			return usagef("-body-front and -body-back fit the template body, so they need -body")
		}
		if bodyKeep && (!body || outfit != "" || clothFrom != "") {
			return usagef("-body-keep-surface needs -body, and takes neither -outfit nor -cloth-from")
		}
		if compactFingers && !body {
			return usagef("-compact-fingers needs -body")
		}
		if compactHair && !slices.Contains(chainKinds, autorig.ChainHair) {
			return usagef("-compact-hair needs hair in -chains")
		}
		skirtChains := slices.Contains(chainKinds, autorig.ChainSkirt)
		if compactSkirt && !skirtChains {
			return usagef("-compact-skirt needs skirt in -chains")
		}
		var pieces []string
		if outfit != "" {
			if !body {
				return usagef("-outfit dresses the template body, so it needs -body")
			}
			for _, p := range strings.Split(outfit, ",") {
				p = strings.TrimSpace(p)
				if !slices.Contains(garment.Pieces, p) && p != scene.PieceGenerated {
					return usagef("-outfit takes %s or %s, got %q", strings.Join(garment.Pieces, ", "), scene.PieceGenerated, p)
				}
				if !slices.Contains(pieces, p) {
					pieces = append(pieces, p)
				}
			}
		}
		if outfitFit != "" && (outfit == "" || outfitFit != scene.OutfitFitMesh) {
			return usagef("-outfit-fit takes %s, with -outfit; got %q", scene.OutfitFitMesh, outfitFit)
		}
		if clothFrom != "" && (!body || outfit != "" || clothFrom != scene.ClothFromMesh) {
			return usagef("-cloth-from takes %s, with -body and without -outfit; got %q", scene.ClothFromMesh, clothFrom)
		}
		if body && template != autorig.TemplateHumanoid {
			return usagef("-body builds a humanoid's body, so it needs -template humanoid")
		}
		viewAz, viewEl := float32(32), float32(22)
		if view != "" {
			if preview == "" {
				return usagef("-view turns the -preview, so it needs -preview <file>")
			}
			var err error
			if viewPreset, viewAz, viewEl, err = parseSculptView(view); err != nil {
				return err
			}
		}
		if preview != "" && !strings.EqualFold(filepath.Ext(preview), ".png") {
			return usagef("-preview %q must end with .png", preview)
		}
		if voxels < autorig.MinResolution || voxels > autorig.MaxResolution {
			return usagef("-voxels must be %d to %d, got %d", autorig.MinResolution, autorig.MaxResolution, voxels)
		}
		if _, err := scene.RigTurn(up, front); err != nil {
			return usagef("%v", err)
		}
		inPath := args[0]
		switch strings.ToLower(filepath.Ext(inPath)) {
		case ".glb", ".gltf", ".obj", ".stl":
		default:
			return usagef("rig takes a .glb, .gltf, .obj or .stl model, got %q", inPath)
		}
		stem := strings.TrimSuffix(filepath.Base(inPath), filepath.Ext(inPath))
		if out == "" {
			out = filepath.Join("out", stem+"-rigged.glb")
		}
		if !strings.EqualFold(filepath.Ext(out), ".glb") {
			return usagef("-o %q must end with .glb", out)
		}
		abs, err := filepath.Abs(inPath)
		if err != nil {
			return err
		}
		if _, err := os.Stat(abs); err != nil {
			return err
		}
		dir := filepath.Dir(abs)
		id := sanitizeFilePart(stem)
		wrapper := filepath.Join(dir, "_kiln_rig_wrapper.scene.yaml")
		sc, ds, err := scene.LoadBytes(wrapper, scene.WrapModelYAML(id, id, filepath.Base(abs)), scene.LoadOptions{FS: os.DirFS(dir)})
		ds = scene.WrappedModelDiagnostics(wrapper, inPath, ds)
		if err != nil && sc == nil {
			return err
		}
		doc := rigResult{result: result{Version: jsonVersion, Command: "rig", Diagnostics: ds}, Input: inPath, Template: template}
		if diag.HasErrors(ds) || sc == nil || sc.Built == nil {
			return a.finish(asJSON, &doc, &doc.result)
		}
		// A replacement skirt needs chains fitted to its own hem, not to the discarded source garment.
		if skirtChains && slices.Contains(pieces, garment.PieceSkirt) && !slices.Contains(pieces, scene.PieceGenerated) {
			chainKinds = slices.DeleteFunc(chainKinds, func(k string) bool { return k == autorig.ChainSkirt })
		}
		rep, err := scene.AutoRig(sc, id, scene.AutoRigOptions{Template: template, Up: up, Front: front, Resolution: voxels, Landmarks: landmarks, OrientBone: orient == "bone", Chains: chainKinds, CompactSkirt: compactSkirt, CompactHair: compactHair})
		doc.AutoRigReport = rep
		if err != nil {
			fix := "set the landmarks the fit could not find with -landmark name=x,y,z"
			if errors.Is(err, scene.ErrAlreadySkinned) {
				fix = "kiln rig binds an unskinned mesh; retarget the model's own skeleton with kiln retarget, or write its rest pose with kiln mesh -o <file>.obj and rig that"
			}
			doc.Diagnostics = append(doc.Diagnostics, diag.Diagnostic{Severity: diag.Error, Code: diag.CodeRigFitFailed, Stage: diag.StageMesh, File: inPath, Message: err.Error(), Fix: fix})
			return a.finish(asJSON, &doc, &doc.result)
		}
		for _, w := range rep.Warnings {
			d := diag.Diagnostic{Severity: diag.Warning, Code: diag.CodeRigLandmarkEstimated, Stage: diag.StageMesh, File: inPath, Message: w.Message, Fix: "check the joints in a render, and set any that are off with -landmark name=x,y,z"}
			if len(w.Landmarks) > 0 {
				d.Field = "landmark." + w.Landmarks[0]
			}
			if w.Kind == "orientation" {
				d.Code, d.Fix = diag.CodeRigOrientationSuspect, "pass the axis the character faces with -front (and stands along with -up)"
			}
			doc.Diagnostics = append(doc.Diagnostics, d)
		}
		if len(rep.DroppedLODs) > 0 {
			doc.Diagnostics = append(doc.Diagnostics, diag.Diagnostic{Severity: diag.Warning, Code: diag.CodeExportAttributeDropped, Stage: diag.StageExport, File: inPath,
				Message: fmt.Sprintf("the coarser LOD levels of %s are dropped, since a skinned part has none", strings.Join(rep.DroppedLODs, ", ")),
				Fix:     "rebuild the LOD chain from the rigged model with kiln mesh -lods"})
		}
		if body {
			br, err := addRigBody(sc, rep, bodyFront, bodyBack, scene.TemplateBodyOptions{Outfit: pieces, OutfitFit: outfitFit, ClothFrom: clothFrom, SkirtChains: skirtChains, CompactSkirt: compactSkirt, CompactFingers: compactFingers, KeepSurface: bodyKeep})
			if err != nil {
				doc.Diagnostics = append(doc.Diagnostics, diag.Diagnostic{Severity: diag.Error, Code: diag.CodeRigFitFailed, Stage: diag.StageMesh, File: inPath, Message: err.Error(), Fix: "check the rig's landmarks in a -preview, and set any that are off with -landmark name=x,y,z"})
				return a.finish(asJSON, &doc, &doc.result)
			}
			doc.Body = br
			doc.Chains = append(doc.Chains, br.AddedChains...)
			if bodyOverlay != "" && br.Fit != nil {
				for i, v := range []string{"front", "back"} {
					if err := writePNGFile(bodyOverlay+"-"+v+".png", br.Overlays[i]); err != nil {
						return err
					}
					if br.Outfit != nil && br.OutfitOverlays[i] != nil {
						if err := writePNGFile(bodyOverlay+"-outfit-"+v+".png", br.OutfitOverlays[i]); err != nil {
							return err
						}
					}
				}
			}
			doc.AutoRigReport.Bones = appendBodyBones(doc.AutoRigReport.Bones, sc)
		}
		doc.Diagnostics = append(doc.Diagnostics, scene.SkinCheckDiagnostics(sc)...)
		data, err := scene.EncodeGLBFull(sc.Built, nil)
		if err != nil {
			doc.Error = err.Error()
			return a.finish(asJSON, &doc, &doc.result)
		}
		if len(doc.Chains) > 0 {
			// The chains go into the file as VRMC_springBone, so kiln clip, kiln vrm and NSGo Game's spring bones all read the one setup rather than fitting their own.
			var gd *gltf.Document
			if gd, err = gltf.Load(data, nil); err == nil {
				if doc.SpringBones, err = anim.AutoSpringSetup(gd, nil); err == nil && doc.SpringBones != nil {
					data, err = scene.SetGLBExtension(data, gltf.ExtVRMCSpringBone, doc.SpringBones)
				}
			}
			if err != nil {
				doc.Error = err.Error()
				return a.finish(asJSON, &doc, &doc.result)
			}
		}
		if err := media.WriteFile(out, data); err != nil {
			doc.Error = err.Error()
			return a.finish(asJSON, &doc, &doc.result)
		}
		doc.Output = out
		if preview != "" {
			wb, ok, err := scene.TargetBounds(sc.Built, "")
			if err != nil || !ok {
				return fmt.Errorf("preview: the rigged model has no bounds: %v", err)
			}
			aspect := float32(prevSz.W) / float32(prevSz.H)
			cam := scene.OrbitCamera(wb, viewAz, viewEl, 0, 38, aspect)
			if viewPreset != "" {
				if cam, err = scene.ViewCamera(wb, viewPreset, aspect); err != nil {
					return err
				}
			}
			img, _ := render.RenderSkinWeights(sc.Built, cam, prevSz.W, prevSz.H, image.Rect(0, 0, prevSz.W, prevSz.H))
			if err := writePNGFile(preview, img); err != nil {
				return err
			}
			doc.Preview = preview
			for i := range doc.Bones {
				doc.Bones[i].Color = render.WeightColorHex(i)
			}
		}
		if !asJSON {
			estimated := 0
			for _, l := range rep.Landmarks {
				if l.Source == autorig.Estimated {
					estimated++
				}
			}
			fmt.Fprintf(a.stdout, "%s (%d bones, %d vertices, %d landmarks estimated)\n", out, len(doc.Bones), rep.Vertices, estimated)
			for _, pr := range rep.Props {
				fmt.Fprintf(a.stdout, "  %s holds a rigid part of %d vertices, from %v to %v, bound wholly to it\n", pr.Bone, pr.Vertices, pr.Min, pr.Max)
			}
			if doc.Preview != "" {
				fmt.Fprintln(a.stdout, doc.Preview)
				for _, b := range doc.Bones {
					fmt.Fprintf(a.stdout, "  %s %s\n", b.Color, b.Name)
				}
			}
		}
		return a.finish(asJSON, &doc, &doc.result)
	}
}
