package cli

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nsgo-dev/game/pkg/anim3d"
	"github.com/nsgo-dev/game/pkg/gltf"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/anim"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/media"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

var retargetCommand = &command{
	name:    "retarget",
	args:    "-from <clips.glb|.gltf|.bvh> -to <rig.glb> -o <out.glb>",
	summary: "Transfer humanoid motion, clip events and named morph targets from glTF or motion from BVH onto another humanoid rig",
	define:  defineRetarget,
}

type retargetResult struct {
	result
	From     string   `json:"from"`
	To       string   `json:"to"`
	Output   string   `json:"output,omitempty"`
	Replaced []string `json:"replaced,omitempty"`
	anim.RetargetReport
}

func defineRetarget(a *app, fs *flag.FlagSet) func(args []string) error {
	var (
		from, to, out    string
		mapFile, fromMap string
		clips            string
		fps              int
		asJSON           bool
	)
	fs.StringVar(&from, "from", "", "source model `file` (.glb or .gltf) whose animations to carry over, or a .bvh motion capture")
	fs.StringVar(&to, "to", "", "target rigged model `file` (.glb)")
	fs.StringVar(&out, "o", "", "output `file` (.glb): the target with the retargeted clips added (default <target stem>.retargeted.glb)")
	fs.StringVar(&clips, "clip", "", "comma-separated source clip `names` (default every named clip); for a .bvh, the name its motion is written as (default the file's stem)")
	fs.StringVar(&mapFile, "map", "auto", "target bone map: auto, or a boneMap YAML `file` mapping humanoid roles to the target's bones")
	fs.StringVar(&fromMap, "from-map", "auto", "source bone map: auto, or a boneMap YAML `file`")
	fs.IntVar(&fps, "fps", 30, "keyframes per `second` of the written clips")
	fs.BoolVar(&asJSON, "json", false, "write one JSON document to stdout, also on failure")
	return func(args []string) error {
		if len(args) != 0 {
			return usagef("retarget takes no positional arguments, got %q", args)
		}
		if from == "" || to == "" {
			return usagef("retarget needs -from and -to")
		}
		ext := strings.ToLower(filepath.Ext(from))
		if ext != ".glb" && ext != ".gltf" && ext != ".bvh" {
			return usagef("-from %q must end with .glb, .gltf or .bvh", from)
		}
		if ext == ".bvh" && strings.Contains(clips, ",") {
			return usagef("-clip names the one clip a .bvh is written as, got %q", clips)
		}
		if !strings.EqualFold(filepath.Ext(to), ".glb") {
			return usagef("-to %q must be a .glb, which retarget adds the clips to", to)
		}
		if out == "" {
			out = strings.TrimSuffix(to, filepath.Ext(to)) + ".retargeted.glb"
		}
		if !strings.EqualFold(filepath.Ext(out), ".glb") {
			return usagef("-o %q must end with .glb", out)
		}
		if fps < 1 || fps > 240 {
			return usagef("-fps must be 1 to 240, got %d", fps)
		}
		doc := retargetResult{result: result{Version: jsonVersion, Command: "retarget"}, From: from, To: to}
		fail := func(err error) error {
			doc.Error = err.Error()
			return a.finish(asJSON, &doc, &doc.result)
		}
		glb, err := os.ReadFile(to)
		if err != nil {
			return fail(err)
		}
		dst, err := gltf.Load(glb, nil)
		if err != nil {
			return fail(fmt.Errorf("load %s: %w", to, err))
		}
		opts := anim.RetargetOptions{FPS: fps}
		if clips != "" {
			for c := range strings.SplitSeq(clips, ",") {
				if c = strings.TrimSpace(c); c != "" {
					opts.Clips = append(opts.Clips, c)
				}
			}
		}
		for _, m := range []struct {
			file string
			dst  **anim3d.BoneMap
		}{{mapFile, &opts.TargetMap}, {fromMap, &opts.SourceMap}} {
			bm, d, err := loadBoneMap(m.file)
			if d != nil {
				doc.Diagnostics = append(doc.Diagnostics, *d)
				return a.finish(asJSON, &doc, &doc.result)
			}
			if err != nil {
				return fail(err)
			}
			*m.dst = bm
		}
		var anims []scene.GLBNodeAnimation
		var rep anim.RetargetReport
		if ext == ".bvh" {
			data, rerr := os.ReadFile(from)
			if rerr != nil {
				return fail(rerr)
			}
			b, perr := anim.ParseBVH(data)
			if perr != nil {
				return fail(fmt.Errorf("%s: %w", from, perr))
			}
			name := clips
			if name == "" {
				name = strings.TrimSuffix(filepath.Base(from), filepath.Ext(from))
			}
			anims, rep, err = anim.RetargetBVH(b, name, dst, opts)
		} else {
			src, lerr := gltf.LoadFS(os.DirFS(filepath.Dir(from)), filepath.Base(from))
			if lerr != nil {
				return fail(fmt.Errorf("load %s: %w", from, lerr))
			}
			anims, rep, err = anim.Retarget(src, dst, opts)
		}
		doc.RetargetReport = rep
		if err != nil {
			return fail(err)
		}
		for _, role := range rep.TargetOnly {
			doc.Diagnostics = append(doc.Diagnostics, diag.Diagnostic{Severity: diag.Warning, Code: diag.CodeRetargetUnmapped, Stage: diag.StageAnim, File: to, Field: "bones." + role,
				Message: fmt.Sprintf("humanoid role %s maps to a bone here but not on the source model, so the bone keeps its rest pose", role),
				Fix:     "name the bone in a boneMap file passed with -from-map, or ignore it when the source rig has no such bone"})
		}
		if len(rep.Dropped) > 0 {
			doc.Diagnostics = append(doc.Diagnostics, droppedDiagnostic(from, rep.Dropped))
		}
		outBytes, replaced, err := scene.AppendGLBAnimations(glb, anims)
		if err != nil {
			return fail(err)
		}
		if err := media.WriteFile(out, outBytes); err != nil {
			return fail(err)
		}
		doc.Output, doc.Replaced = out, replaced
		if !asJSON {
			names := make([]string, len(rep.Clips))
			for i, c := range rep.Clips {
				names[i] = c.Name
			}
			fmt.Fprintf(a.stdout, "%s (%d bones, %d clips: %s)\n", out, len(rep.Bones), len(rep.Clips), strings.Join(names, ", "))
		}
		return a.finish(asJSON, &doc, &doc.result)
	}
}

// droppedDiagnostic warns that the source clips move bones whose motion the written clips leave out, listing them: those with no humanoid role first, then those whose role the target does not map.
func droppedDiagnostic(from string, dropped []anim.RetargetDropped) diag.Diagnostic {
	var noRole, noTarget []string
	for _, d := range dropped {
		if d.Role == "" {
			noRole = append(noRole, d.Bone)
		} else {
			noTarget = append(noTarget, d.Bone+" ("+d.Role+")")
		}
	}
	var parts []string
	if len(noRole) > 0 {
		parts = append(parts, fmt.Sprintf("%d with no humanoid role: %s", len(noRole), listNames(noRole, 12)))
	}
	if len(noTarget) > 0 {
		parts = append(parts, fmt.Sprintf("%d whose role the target model does not map: %s", len(noTarget), listNames(noTarget, 12)))
	}
	return diag.Diagnostic{Severity: diag.Warning, Code: diag.CodeRetargetDropped, Stage: diag.StageAnim, File: from,
		Message: fmt.Sprintf("the source clips move %d bones whose motion is not carried over, %s", len(dropped), strings.Join(parts, "; ")),
		Fix:     "map the bones' roles in a boneMap file passed with -from-map for the source or -map for the target; bones the humanoid profile has no role for, such as fingers, toes and shoulders, cannot be carried over"}
}

// listNames joins names, ending with a count of the rest after the first n.
func listNames(names []string, n int) string {
	if len(names) <= n {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:n], ", "), len(names)-n)
}
