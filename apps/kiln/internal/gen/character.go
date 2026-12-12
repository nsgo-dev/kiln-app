package gen

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"go.yaml.in/yaml/v3"

	"github.com/nsgo-dev/game/pkg/loaderr"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/autorig"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/diag"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/formspec"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/garment"
	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

// CharacterVersion is the *.character.yaml version kiln reads.
const CharacterVersion = 1

// Views a turnaround can draw, front first.
var CharacterViews = []string{"front", "back", "left", "right", "left_front", "right_front"}

// DefaultViews are drawn when a character names none.
var DefaultViews = []string{"front", "back", "left", "right"}

// Character is a *.character.yaml file: who to draw, turned into the prompts of kiln gen turnaround and kiln character.
type Character struct {
	Version     int             `yaml:"version"`
	Name        string          `yaml:"name"`
	Description string          `yaml:"description"`
	Style       string          `yaml:"style"`
	Height      float64         `yaml:"height"`
	Palette     []string        `yaml:"palette"`
	Hair        string          `yaml:"hair"`
	Outfit      []string        `yaml:"outfit"`
	Props       []string        `yaml:"props"`
	Avoid       []string        `yaml:"avoid"`
	Views       []string        `yaml:"views"`
	Pose        string          `yaml:"pose"`
	Image       CharacterImage  `yaml:"image"`
	Mesh        CharacterMesh   `yaml:"mesh"`
	Source      CharacterSource `yaml:"source"`
	Parts       CharacterParts  `yaml:"parts"`
	Game        CharacterGame   `yaml:"game"`
}

// CharacterParts names the parts kiln character builds itself rather than takes from the generated model.
type CharacterParts struct {
	Body   *CharacterBody  `yaml:"body"`
	Face   *CharacterFace  `yaml:"face"`
	Hair   []CharacterHair `yaml:"hair"`
	Outfit []string        `yaml:"outfit"`
	// OutfitFit says what parts.outfit's pieces are shaped after beyond the body and the views: OutfitFitMesh takes the generated model's clothing.
	OutfitFit string `yaml:"outfitFit"`
	// ClothFrom says what the clothing is rebuilt from: ClothFromMesh rebuilds the generated model's own clothing as clean cel clothing.
	ClothFrom string `yaml:"clothFrom"`
	// Surface says whose surfaces the character shows: SurfaceParts the parts' own, SurfaceModel the generated model's textured ones, which the parts then only rig.
	Surface string `yaml:"surface"`
}

// The values parts.surface takes.
const (
	SurfaceParts = "parts"
	SurfaceModel = "model"
)

// Surfaces are the values parts.surface takes, the default first.
var Surfaces = []string{SurfaceParts, SurfaceModel}

// KeepsSurface reports whether the parts only rig the generated model's own textured skin, face, hair and clothing rather than replace them.
func (c *Character) KeepsSurface() bool { return c.Parts.Surface == SurfaceModel }

// OutfitPieces are the pieces parts.outfit names: the garment library's, and generated, which keeps the generated model's clothing where no library piece stands in for it.
var OutfitPieces = append(slices.Clone(garment.Pieces), scene.PieceGenerated)

// OutfitFits are the values parts.outfitFit takes.
var OutfitFits = []string{scene.OutfitFitMesh}

// ClothFroms are the values parts.clothFrom takes.
var ClothFroms = []string{scene.ClothFromMesh}

// CharacterBody builds the body from a template fitted to the concept's front and back views, with a full VRM skeleton, in place of the generated model's skin; the generated clothing stays on it as shells.
type CharacterBody struct {
	Template string `yaml:"template"`
}

// BodyTemplates are the bodies parts.body.template names.
var BodyTemplates = []string{"anime-female"}

// CharacterHair is one kind of hair clump built in place of the generated model's hair: the clumps of a kind are read from the views, or, with From mesh, rebuilt from the model's own hair.
type CharacterHair struct {
	Kind   string `yaml:"kind"`
	Clumps string `yaml:"clumps"`
	Wave   string `yaml:"wave"`
	From   string `yaml:"from"`
}

// HairSources are what parts.hair builds the clumps from: the views' outline, or the generated model's own hair, cleaned and rebuilt as clumps along its locks.
var HairSources = []string{"views", "mesh"}

// HairKinds are the hair clump kinds parts.hair lists: the ahoge over the crown, the fringe over the brow, the side locks beside the face and the back layers.
var HairKinds = []string{"ahoge", "fringe", "side", "back"}

// CharacterFace builds the face from a head template and the front view's eyes, brows and mouth drawn again as layered parts, in place of the generated model's face and its decals.
type CharacterFace struct {
	Eyes  string `yaml:"eyes"`
	Brows string `yaml:"brows"`
	Mouth string `yaml:"mouth"`
	Blush *bool  `yaml:"blush"`
}

// FaceAuto is the one value a face part's eyes, brows and mouth take: read from the front view.
const FaceAuto = "auto"

// HasBlush reports whether the face parts paint the front view's blush.
func (f *CharacterFace) HasBlush() bool { return f.Blush == nil || *f.Blush }

// CharacterSource points at a model and concept images made elsewhere, such as an earlier Hunyuan job, so kiln character builds from them without generating anything. Paths are relative to the character file; ParseCharacter resolves them.
type CharacterSource struct {
	Mesh  string             `yaml:"mesh"`
	Views CharacterViewFiles `yaml:"views"`
}

// CharacterViewFiles are concept images by view.
type CharacterViewFiles struct {
	Front      string `yaml:"front"`
	Back       string `yaml:"back"`
	Left       string `yaml:"left"`
	Right      string `yaml:"right"`
	LeftFront  string `yaml:"left_front"`
	RightFront string `yaml:"right_front"`
}

// Files returns the views given, keyed by view name, and their names in CharacterViews order.
func (v *CharacterViewFiles) Files() (map[string]*string, []string) {
	all := map[string]*string{"front": &v.Front, "back": &v.Back, "left": &v.Left, "right": &v.Right, "left_front": &v.LeftFront, "right_front": &v.RightFront}
	m := map[string]*string{}
	var names []string
	for _, n := range CharacterViews {
		if *all[n] != "" {
			m[n] = all[n]
			names = append(names, n)
		}
	}
	return m, names
}

// Local reports whether the character's model comes from source.mesh, so no step calls a provider.
func (c *Character) Local() bool { return c.Source.Mesh != "" }

// CharacterGame sets how kiln character turns the model into a game asset. A list left out takes its default; an empty list ([]) turns its step off.
type CharacterGame struct {
	Tris        int       `yaml:"tris"`
	LODs        []float64 `yaml:"lods"`
	Texture     int       `yaml:"texture"`
	Project     *bool     `yaml:"project"`
	Rig         *bool     `yaml:"rig"`
	Chains      []string  `yaml:"chains"`
	Expressions []string  `yaml:"expressions"`
	Look        string    `yaml:"look"`
	// ToonFlat is the share by which the toon look's base colour moves to a delit cel albedo, kiln mesh -toon-flat; nil keeps its default.
	ToonFlat *float64 `yaml:"toonFlat"`
	Clips    []string `yaml:"clips"`
	Export   []string `yaml:"export"`
	// Authors go into the .vrm's meta, which VRM requires to name at least one.
	Authors []string `yaml:"authors"`
	// ExpressionsDefaulted records that game.expressions was left out, so kiln character may add vrm when the model's face is painted in its texture.
	ExpressionsDefaulted bool `yaml:"-"`
	// ChainsDefaulted records that game.chains was left out, so parts.hair may take the hair chains off it.
	ChainsDefaulted bool `yaml:"-"`
}

// Game defaults: a commercial anime hero's budget, a three-level LOD chain, a 2K atlas and every rig, face, clip and export kiln makes.
var (
	DefaultGameLODs        = []float64{1, 0.5, 0.25}
	DefaultGameClips       = []string{"idle", "idle_alt", "walk", "run", "jump", "attack1", "attack2", "hit", "cast"}
	DefaultGameExpressions = []string{"visemes", "arkit"}
	GameClips              = []string{"idle", "idle_alt", "walk", "run", "jump", "attack", "attack1", "attack2", "hit", "cast"}
	GameExports            = []string{"glb", "vrm", "usd"}
	GameLooks              = []string{"toon", "pbr"}
)

// Game defaults that are numbers.
const (
	DefaultGameTris    = 40000
	DefaultGameTexture = 2048
	DefaultGameLook    = "toon"
)

// CharacterImage picks the image model and its settings.
type CharacterImage struct {
	Model   string `yaml:"model"`
	Size    string `yaml:"size"`
	Quality string `yaml:"quality"`
}

// CharacterMesh picks the image-to-3D model and its settings.
type CharacterMesh struct {
	Model string `yaml:"model"`
	Faces int    `yaml:"faces"`
	PBR   *bool  `yaml:"pbr"`
}

// Defaults of a character.
const (
	DefaultHeight     = 1.6
	DefaultImageSize  = "1024x1536"
	DefaultQuality    = "high"
	DefaultCharPose   = "a"
	defaultMeshFormat = "GLB"
)

// DefaultCharFaces keeps a character within a hero game budget that rigging and real-time rendering handle, where Hunyuan's own default is several hundred thousand faces.
const DefaultCharFaces = 100000

var yamlLine = regexp.MustCompile(`^line (\d+): (.*)$`)

// ParseCharacter decodes a *.character.yaml strictly, fills its defaults and checks it.
func ParseCharacter(file string, data []byte) (*Character, []diag.Diagnostic) {
	var c Character
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
		var te *yaml.TypeError
		var ds []diag.Diagnostic
		msgs := []string{err.Error()}
		if errors.As(err, &te) {
			msgs = te.Errors
		}
		for _, m := range msgs {
			d := diag.Diagnostic{Severity: diag.Error, Code: diag.CodeSchema, Stage: diag.StageSchema, File: file, Message: strings.TrimPrefix(m, "yaml: ")}
			if sm := yamlLine.FindStringSubmatch(d.Message); sm != nil {
				d.Line, _ = strconv.Atoi(sm[1])
				d.Message = sm[2]
			}
			ds = append(ds, d)
		}
		return nil, ds
	}
	var ds []diag.Diagnostic
	bad := func(field, fix, format string, args ...any) {
		line, col := loaderr.FindField(data, field)
		ds = append(ds, diag.Diagnostic{Severity: diag.Error, Code: diag.CodeSchema, Stage: diag.StageSchema, File: file, Line: line, Column: col, Field: field, Message: fmt.Sprintf(format, args...), Fix: fix})
	}
	if c.Version != CharacterVersion {
		bad("version", fmt.Sprintf("set version: %d", CharacterVersion), "version is %d; kiln reads character files of version %d", c.Version, CharacterVersion)
	}
	if strings.TrimSpace(c.Name) == "" {
		bad("name", "name the character", "the character has no name")
	}
	// A character built from source.mesh sends no prompt, so it needs no description.
	if strings.TrimSpace(c.Description) == "" && c.Source.Mesh == "" {
		bad("description", "describe the character in a sentence or two, or point source.mesh at a model", "the character has no description")
	}
	if c.Height == 0 {
		c.Height = DefaultHeight
	}
	if c.Height < 0.05 || c.Height > 100 {
		bad("height", "give the standing height in metres", "height %g m is outside 0.05-100", c.Height)
	}
	if c.Pose == "" {
		c.Pose = DefaultCharPose
	}
	if c.Pose != "a" && c.Pose != "t" {
		bad("pose", "use a or t", "unknown pose %q", c.Pose)
	}
	if len(c.Views) == 0 {
		c.Views = slices.Clone(DefaultViews)
	}
	seen := map[string]bool{}
	for _, v := range c.Views {
		if !slices.Contains(CharacterViews, v) {
			bad("views", "use "+strings.Join(CharacterViews, ", "), "unknown view %q", v)
		} else if seen[v] {
			bad("views", "list each view once", "view %s is listed twice", v)
		}
		seen[v] = true
	}
	if !seen["front"] {
		bad("views", "add front: the other views are drawn from it", "views must include front")
	}
	for _, p := range c.Palette {
		if strings.TrimSpace(p) == "" {
			bad("palette", "give each colour as #rrggbb or a word", "the palette has an empty colour")
		}
	}
	if c.Image.Size == "" {
		c.Image.Size = DefaultImageSize
	}
	if err := ValidImageSize(c.Image.Size); err != nil {
		bad("image.size", "write WxH such as 1024x1536, or auto", "%v", err)
	}
	if c.Image.Quality == "" {
		c.Image.Quality = DefaultQuality
	}
	if c.Mesh.Model != "" && !slices.Contains(HunyuanModels, c.Mesh.Model) {
		bad("mesh.model", "use "+strings.Join(HunyuanModels, ", "), "unknown mesh model %q", c.Mesh.Model)
	}
	if c.Mesh.Faces != 0 && (c.Mesh.Faces < 3000 || c.Mesh.Faces > 1500000) {
		bad("mesh.faces", "give 3000-1500000, or leave it out for 100000", "faces %d is outside 3000-1500000", c.Mesh.Faces)
	}
	parseSource(&c, file, bad)
	parseGame(&c, bad)
	parseParts(&c, bad)
	if len(ds) > 0 {
		diag.Sort(ds)
		return nil, ds
	}
	return &c, nil
}

// parseSource resolves source paths against the character file's directory and checks that they exist; given views replace the views to draw.
func parseSource(c *Character, file string, bad func(field, fix, format string, args ...any)) {
	dir := filepath.Dir(file)
	resolve := func(field string, p *string) {
		if *p == "" {
			return
		}
		if !filepath.IsAbs(*p) {
			*p = filepath.Join(dir, filepath.FromSlash(*p))
		}
		if st, err := os.Stat(*p); err != nil || st.IsDir() {
			bad(field, "give a file path relative to the character file", "%s is not a file", *p)
		}
	}
	resolve("source.mesh", &c.Source.Mesh)
	files, names := c.Source.Views.Files()
	for _, n := range names {
		resolve("source.views."+n, files[n])
	}
	if len(names) == 0 {
		return
	}
	if files["front"] == nil {
		bad("source.views", "add a front image: the model and the projection start from it", "source.views has no front")
	}
	c.Views = names
}

// parseGame fills the game settings' defaults and checks them.
func parseGame(c *Character, bad func(field, fix, format string, args ...any)) {
	g := &c.Game
	if g.Tris == 0 {
		g.Tris = DefaultGameTris
	}
	if g.Tris < 1000 || g.Tris > 1000000 {
		bad("game.tris", "give 1000-1000000 triangles", "tris %d is outside 1000-1000000", g.Tris)
	}
	if g.LODs == nil {
		g.LODs = slices.Clone(DefaultGameLODs)
	}
	for i, r := range g.LODs {
		if r <= 0 || r > 1 || (i > 0 && r >= g.LODs[i-1]) {
			bad("game.lods", "give decreasing ratios in (0, 1], such as [1, 0.5, 0.25]", "lods %v are not decreasing ratios in (0, 1]", g.LODs)
			break
		}
	}
	if g.Texture == 0 {
		g.Texture = DefaultGameTexture
	}
	if g.Texture < 256 || g.Texture > 4096 || g.Texture&(g.Texture-1) != 0 {
		bad("game.texture", "give a power of two from 256 to 4096", "texture %d is not a power of two from 256 to 4096", g.Texture)
	}
	if g.Chains == nil {
		g.Chains = slices.Clone(autorig.ChainKinds)
		g.ChainsDefaulted = true
	}
	checkWords(bad, "game.chains", g.Chains, autorig.ChainKinds)
	if g.Expressions == nil {
		g.Expressions = slices.Clone(DefaultGameExpressions)
		g.ExpressionsDefaulted = true
	}
	checkWords(bad, "game.expressions", g.Expressions, scene.FaceShapeSets)
	if g.Look == "" {
		g.Look = DefaultGameLook
	}
	if !slices.Contains(GameLooks, g.Look) {
		bad("game.look", "use "+strings.Join(GameLooks, " or "), "unknown look %q", g.Look)
	}
	if f := g.ToonFlat; f != nil && (*f < 0 || *f > 1 || g.Look != "toon") {
		bad("game.toonFlat", "give a share from 0 to 1, with the toon look", "toonFlat %g is outside 0-1 or the look is not toon", *f)
	}
	if g.Clips == nil {
		g.Clips = slices.Clone(DefaultGameClips)
	}
	checkWords(bad, "game.clips", g.Clips, GameClips)
	if g.Export == nil {
		g.Export = slices.Clone(GameExports)
	}
	checkWords(bad, "game.export", g.Export, GameExports)
	for _, au := range g.Authors {
		if strings.TrimSpace(au) == "" {
			bad("game.authors", "name each author, or leave game.authors out", "game.authors lists an empty author")
			break
		}
	}
}

// parseParts fills the parts' defaults and checks them.
func parseParts(c *Character, bad func(field, fix, format string, args ...any)) {
	parseBody(c, bad)
	parseHair(c, bad)
	parseOutfit(c, bad)
	parseSurface(c, bad)
	f := c.Parts.Face
	if f == nil {
		return
	}
	for _, w := range []struct {
		field string
		v     *string
	}{{"parts.face.eyes", &f.Eyes}, {"parts.face.brows", &f.Brows}, {"parts.face.mouth", &f.Mouth}} {
		if *w.v == "" {
			*w.v = FaceAuto
		}
		if *w.v != FaceAuto {
			bad(w.field, "use auto: the front view's are read", "%s is %q; only auto is supported", w.field, *w.v)
		}
	}
	if c.Local() && c.Source.Views.Front == "" {
		bad("parts.face", "add source.views.front, the concept the face is read from", "parts.face reads the front view, and source.views has none")
	}
	if g := &c.Game; g.Rig != nil && !*g.Rig {
		bad("parts.face", "leave game.rig on, or drop parts.face", "parts.face needs the rig's head joint, and game.rig is off")
	}
	if c.Game.Expressions != nil && len(c.Game.Expressions) == 0 && !c.Game.ExpressionsDefaulted {
		bad("parts.face", "leave game.expressions out or list a set, or drop parts.face", "parts.face is built in the expressions step, and game.expressions is []")
	}
}

// parseSurface checks parts.surface: keeping the model's surfaces, the parts rig them, so the body must be there and nothing may replace the clothing or rebuild the hair's surface.
func parseSurface(c *Character, bad func(field, fix, format string, args ...any)) {
	pt := &c.Parts
	if pt.Surface == "" {
		pt.Surface = SurfaceParts
	}
	if !slices.Contains(Surfaces, pt.Surface) {
		bad("parts.surface", "use "+strings.Join(Surfaces, " or "), "parts.surface is %q", pt.Surface)
		return
	}
	if pt.Surface != SurfaceModel {
		return
	}
	switch {
	case pt.Body == nil:
		bad("parts.surface", "add parts.body: {}, whose skeleton and weights the model's surface takes", "parts.surface: model rigs the model with the template body, and parts.body is absent")
	case pt.Outfit != nil || pt.ClothFrom != "":
		bad("parts.surface", "drop parts.outfit and parts.clothFrom", "parts.surface: model keeps the model's clothing, which parts.outfit and parts.clothFrom replace")
	}
	if pt.Face != nil && len(pt.Hair) == 0 {
		bad("parts.face", "add parts.hair: [{from: mesh}], or drop parts.face", "parts.surface: model keeps the model's painted face, which parts.face only measures to hang the hair's chains, and parts.hair is absent")
	}
	if len(pt.Hair) > 0 && (c.HairFrom() != "mesh" || len(c.HairKindsOf()) > 0) {
		bad("parts.hair", "use hair: [{from: mesh}]", "parts.surface: model rigs the model's own hair along its locks, which needs parts.hair from: mesh without kinds")
	}
}

// parseBody fills the body part's defaults and checks it.
func parseBody(c *Character, bad func(field, fix, format string, args ...any)) {
	b := c.Parts.Body
	if b == nil {
		return
	}
	if b.Template == "" {
		b.Template = BodyTemplates[0]
	}
	if !slices.Contains(BodyTemplates, b.Template) {
		bad("parts.body.template", "use "+strings.Join(BodyTemplates, " or "), "parts.body.template is %q", b.Template)
	}
	if c.Local() && (c.Source.Views.Front == "" || c.Source.Views.Back == "") {
		bad("parts.body", "add source.views.front and source.views.back, the concept the body is fitted to", "parts.body is fitted to the front and back views, and source.views lacks one")
	}
	if g := &c.Game; g.Rig != nil && !*g.Rig {
		bad("parts.body", "leave game.rig on, or drop parts.body", "parts.body is built in the rig step, and game.rig is off")
	}
}

// parseHair fills the hair clumps' defaults and checks them, and takes kiln rig's hair chains off the rig, since the clumps hang their own.
func parseHair(c *Character, bad func(field, fix, format string, args ...any)) {
	hs := c.Parts.Hair
	if len(hs) == 0 {
		return
	}
	seen := map[string]bool{}
	for i := range hs {
		h := &hs[i]
		field := fmt.Sprintf("parts.hair[%d]", i)
		if h.From == "" {
			h.From = HairSources[0]
		}
		if !slices.Contains(HairSources, h.From) {
			bad(field+".from", "use "+strings.Join(HairSources, " or "), "hair source %q is not one of %s", h.From, strings.Join(HairSources, ", "))
		} else if h.From != hs[0].From && hs[0].From != "" {
			bad(field+".from", "build all the hair from one source", "parts.hair[0] is built from %s and %s from %s", hs[0].From, field, h.From)
		}
		// Rebuilt from the model's hair, an entry without a kind keeps every kind.
		if h.Kind == "" && h.From == "mesh" {
			continue
		}
		if !slices.Contains(HairKinds, h.Kind) {
			bad(field+".kind", "use "+strings.Join(HairKinds, ", "), "hair kind %q is not one of %s", h.Kind, strings.Join(HairKinds, ", "))
		} else if seen[h.Kind] {
			bad(field+".kind", "list each kind once", "hair kind %q is listed twice", h.Kind)
		}
		seen[h.Kind] = true
		for _, w := range []struct {
			name string
			v    *string
		}{{"clumps", &h.Clumps}, {"wave", &h.Wave}} {
			if *w.v == "" {
				*w.v = FaceAuto
			}
			if *w.v != FaceAuto {
				bad(field+"."+w.name, "use auto: the views' are read", "%s.%s is %q; only auto is supported", field, w.name, *w.v)
			}
		}
	}
	if c.Parts.Face == nil {
		bad("parts.hair", "add parts.face: {}, whose head template the hair lies on", "parts.hair lies on the face parts' head, and parts has no face")
	}
	if c.Local() && c.Source.Views.Back == "" {
		bad("parts.hair", "add source.views.back, the concept the back of the hair is read from", "parts.hair reads the back view, and source.views has none")
	}
	g := &c.Game
	if g.ChainsDefaulted {
		g.Chains = slices.DeleteFunc(g.Chains, func(k string) bool { return k == "hair" })
	} else if slices.Contains(g.Chains, "hair") {
		bad("game.chains", "drop hair from game.chains: the clumps hang their own chains", "parts.hair hangs a chain down each clump, and game.chains adds kiln rig's hair chains too")
	}
}

// HairKindsOf are the kinds parts.hair lists, in its order, or nil for every kind when an entry names none.
func (c *Character) HairKindsOf() []string {
	var out []string
	for _, h := range c.Parts.Hair {
		if h.Kind == "" {
			return nil
		}
		out = append(out, h.Kind)
	}
	return out
}

// HairFrom is what parts.hair builds the clumps from, one of HairSources.
func (c *Character) HairFrom() string {
	if len(c.Parts.Hair) == 0 || c.Parts.Hair[0].From == "" {
		return HairSources[0]
	}
	return c.Parts.Hair[0].From
}

// parseOutfit checks the outfit's pieces: known, each once, on the template body.
func parseOutfit(c *Character, bad func(field, fix, format string, args ...any)) {
	o := c.Parts.Outfit
	if fit := c.Parts.OutfitFit; fit != "" {
		if !slices.Contains(OutfitFits, fit) {
			bad("parts.outfitFit", "use "+strings.Join(OutfitFits, ", "), "parts.outfitFit is %q", fit)
		} else if len(o) == 0 {
			bad("parts.outfitFit", "add parts.outfit, the pieces it fits", "parts.outfitFit fits parts.outfit's pieces, and parts.outfit is absent")
		}
	}
	if from := c.Parts.ClothFrom; from != "" {
		switch {
		case !slices.Contains(ClothFroms, from):
			bad("parts.clothFrom", "use "+strings.Join(ClothFroms, ", "), "parts.clothFrom is %q", from)
		case len(o) > 0:
			bad("parts.clothFrom", "drop parts.outfit or parts.clothFrom", "parts.clothFrom rebuilds the generated clothing, which parts.outfit replaces")
		case c.Parts.Body == nil:
			bad("parts.clothFrom", "add parts.body: {}", "parts.clothFrom rebuilds the clothing on the template body, and parts.body is absent")
		}
	}
	if o == nil {
		return
	}
	if c.Parts.Body == nil {
		bad("parts.outfit", "add parts.body, the body the outfit is fitted to", "parts.outfit is fitted to the template body, and parts.body is absent")
	}
	if len(o) == 0 {
		bad("parts.outfit", "name its pieces: "+strings.Join(OutfitPieces, ", "), "parts.outfit is empty")
	}
	for i, n := range o {
		if !slices.Contains(OutfitPieces, n) {
			bad("parts.outfit", "use "+strings.Join(OutfitPieces, ", "), "parts.outfit names %q", n)
		} else if slices.Contains(o[:i], n) {
			bad("parts.outfit", "name it once", "parts.outfit names %q twice", n)
		}
	}
}

// checkWords checks that a list holds known words, each once.
func checkWords(bad func(field, fix, format string, args ...any), field string, words, known []string) {
	seen := map[string]bool{}
	for _, w := range words {
		switch {
		case !slices.Contains(known, w):
			bad(field, "use "+strings.Join(known, ", "), "unknown %s %q", strings.TrimPrefix(field, "game."), w)
		case seen[w]:
			bad(field, "list each once", "%s %q is listed twice", strings.TrimPrefix(field, "game."), w)
		}
		seen[w] = true
	}
}

// Rigged reports whether the rig step runs; the expressions, clips and VRM need it.
func (g *CharacterGame) Rigged() bool { return g.Rig == nil || *g.Rig }

// ProjectViews reports whether the texture step paints the concept views onto the model.
func (g *CharacterGame) ProjectViews() bool { return g.Project == nil || *g.Project }

// Subject is the character's description as the prompts state it.
func (c *Character) Subject() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s.", strings.TrimSpace(c.Name), strings.TrimSuffix(strings.TrimSpace(c.Description), "."))
	if c.Style != "" {
		fmt.Fprintf(&b, "\nStyle: %s.", strings.TrimSuffix(strings.TrimSpace(c.Style), "."))
	}
	if c.Hair != "" {
		fmt.Fprintf(&b, "\nHair: %s.", strings.TrimSuffix(strings.TrimSpace(c.Hair), "."))
	}
	if len(c.Outfit) > 0 {
		fmt.Fprintf(&b, "\nOutfit: %s.", strings.Join(c.Outfit, "; "))
	}
	if len(c.Props) > 0 {
		fmt.Fprintf(&b, "\nProps, held or worn by the character, never drawn beside the figure: %s.", strings.Join(c.Props, "; "))
	}
	if len(c.Palette) > 0 {
		fmt.Fprintf(&b, "\nColour palette: %s.", strings.Join(c.Palette, ", "))
	}
	return b.String()
}

// viewText says where the camera is for each view, in the character's own left and right.
var viewText = map[string]string{
	"front":       "front view: the character faces the camera directly",
	"back":        "back view: seen directly from behind, the back of the head and outfit fully visible, the face not visible",
	"left":        "left side view: an exact profile seen from the character's left side, the character facing the left edge of the image",
	"right":       "right side view: an exact profile seen from the character's right side, the character facing the right edge of the image",
	"left_front":  "three-quarter view from the character's front left, turned 45 degrees",
	"right_front": "three-quarter view from the character's front right, turned 45 degrees",
}

// poseText is the pose every view shares.
var poseText = map[string]string{
	"a": "standing upright in a neutral A-pose: arms straight and angled about 45 degrees down and away from the body, palms facing the thighs, fingers together, legs straight and slightly apart, feet flat, neutral expression, mouth closed",
	"t": "standing upright in a neutral T-pose: arms straight out to the sides at shoulder height, palms down, legs straight and slightly apart, feet flat, neutral expression, mouth closed",
}

// ViewPrompt is the prompt for one view of a turnaround. The front is generated from the subject; every other view edits the front image, so it describes the view and repeats the subject to keep details. The scaffolding (pose, whole figure, orthographic, plain white background) is always added, since a mesh reconstruction needs it.
func ViewPrompt(subject, view, pose string, avoid []string) string {
	if pose == "" {
		pose = DefaultCharPose
	}
	var b strings.Builder
	if view == "front" {
		b.WriteString("Character turnaround reference sheet, single figure, ")
	} else {
		b.WriteString("The same character as in the reference image, identical design, face, proportions, colours, outfit, accessories and props; redraw it as the ")
	}
	b.WriteString(viewText[view])
	b.WriteString(".\n")
	b.WriteString(strings.TrimSpace(subject))
	b.WriteString("\nPose: ")
	b.WriteString(poseText[pose])
	b.WriteString(".\nFraming: the whole figure from the top of the head to the soles of the feet, centred, nothing cropped, orthographic camera at chest height, no perspective distortion, same scale as a model sheet.\n")
	b.WriteString("Background: plain pure white (#FFFFFF), no floor, no shadow, no scenery, no text, no labels, no watermark, no border.\n")
	b.WriteString("Lighting: even, soft and frontal, so colours read true.\n")
	avoidAll := append([]string{"extra limbs", "extra fingers", "multiple characters", "cropped feet", "dynamic pose", "motion blur"}, avoid...)
	b.WriteString("Avoid: ")
	b.WriteString(strings.Join(avoidAll, ", "))
	b.WriteString(".")
	return b.String()
}

var characterFormat = sync.OnceValues(func() (*formspec.Format, error) {
	words := formspec.List(formspec.Str())
	root, _, err := formspec.FromStruct(reflect.TypeFor[Character](), formspec.StructOptions{
		Name: func(n string) string {
			if n == "Character" {
				return "File"
			}
			return strings.TrimPrefix(n, "Character")
		},
		Notes: map[string]formspec.Note{
			"Character.version":         {Required: true, Doc: "1"},
			"Character.name":            {Required: true},
			"Character.description":     {Required: true, Doc: "who they are and what they look like"},
			"Character.style":           {Doc: "art style, such as anime game character, cel shaded"},
			"Character.height":          {Default: "1.6", Unit: "m", Doc: "standing height; kiln character scales the model to it"},
			"Character.palette":         {Type: words, Doc: "#rrggbb or colour words"},
			"Character.outfit":          {Type: words, Doc: "garment layers"},
			"Character.props":           {Type: words},
			"Character.avoid":           {Type: words, Doc: "what no view may show"},
			"Character.views":           {Type: formspec.List(formspec.Enum(CharacterViews...)), Default: "[front,back,left,right]", Doc: "front is generated, the others edited from it"},
			"Character.pose":            {Default: "a", Enum: []string{"a", "t"}},
			"CharacterImage.model":      {Default: "gpt-image-2"},
			"CharacterImage.size":       {Default: DefaultImageSize, Doc: "WxH or auto"},
			"CharacterImage.quality":    {Default: DefaultQuality, Doc: "low, medium, high or auto"},
			"CharacterMesh.model":       {Default: "hy-3d-3.1", Enum: HunyuanModels},
			"CharacterMesh.faces":       {Doc: "3000-1500000; 100000 when absent, the provider's default for hy-3d-express"},
			"CharacterMesh.pbr":         {Default: "true", Doc: "PBR materials"},
			"CharacterSource.mesh":      {Doc: "a model already generated, relative to this file; kiln character then calls no provider"},
			"CharacterSource.views":     {Doc: "concept images by view, relative to this file; they replace views and are painted onto the model"},
			"CharacterParts.body":       {Doc: "build the body from a template fitted to the front and back views, with a full VRM skeleton down to the fingers, in place of the model's skin; the model's clothing stays as shells over it"},
			"CharacterBody.template":    {Default: "anime-female", Enum: BodyTemplates},
			"CharacterParts.outfit":     {Type: formspec.List(formspec.Enum(OutfitPieces...)), Doc: "experimental: build these garments over the template body from a piece library, fitted to the front and back views, in place of the model's clothing; generated keeps the model's clothing no piece covers"},
			"CharacterParts.clothFrom":  {Enum: ClothFroms, Doc: "experimental: mesh rebuilds the generated model's own clothing as clean cel clothing, its shards dropped, its shading smoothed and its texture redrawn in flat colours with clean trim; needs parts.body, not parts.outfit"},
			"CharacterParts.outfitFit":  {Enum: OutfitFits, Doc: "experimental: mesh shapes the outfit's pieces after the generated model's clothing, its volume, hems, folds and sizes, keeping their clean meshes and colours; needs parts.outfit and source.mesh or a generated model"},
			"CharacterParts.surface":    {Default: SurfaceParts, Enum: Surfaces, Doc: "experimental: model keeps the generated model's own textured skin, face, hair and clothing, which the parts only rig: parts.body gives them its skeleton and weights, and parts.hair from: mesh hangs its chains along the model's own locks; needs parts.body, not parts.outfit or parts.clothFrom"},
			"CharacterParts.face":       {Doc: "build the face from a head template and the front view's eyes, brows and mouth, with eye and jaw bones and every VRM expression, in place of the model's face"},
			"CharacterParts.hair":       {Doc: "build the hair from the front and back views as anime clumps on the face parts' head, one per tip the views show, with a cel hair material and a spring chain down each clump, in place of the model's hair; needs parts.face and source.views.back"},
			"CharacterHair.kind":        {Enum: HairKinds, Doc: "the ahoge, the fringe, the side locks or the back layers; with from: mesh, leave it out to keep every kind"},
			"CharacterHair.from":        {Default: "views", Enum: HairSources, Doc: "views reads the clumps off the views' outline; mesh rebuilds the model's own hair as clean cel hair, its locks swept as clumps"},
			"CharacterHair.clumps":      {Default: FaceAuto, Enum: []string{FaceAuto}, Doc: "one clump per tip the views show"},
			"CharacterHair.wave":        {Default: FaceAuto, Enum: []string{FaceAuto}, Doc: "a gentle wave down each clump, sized to the head"},
			"CharacterFace.eyes":        {Default: FaceAuto, Enum: []string{FaceAuto}, Doc: "read from the front view"},
			"CharacterFace.brows":       {Default: FaceAuto, Enum: []string{FaceAuto}, Doc: "read from the front view"},
			"CharacterFace.mouth":       {Default: FaceAuto, Enum: []string{FaceAuto}, Doc: "read from the front view"},
			"CharacterFace.blush":       {Default: "true", Doc: "paint the front view's blush"},
			"CharacterGame.tris":        {Default: strconv.Itoa(DefaultGameTris), Doc: "triangle budget of the full-detail mesh, 1000-1000000"},
			"CharacterGame.lods":        {Type: formspec.List(formspec.Num()), Default: "[1,0.5,0.25]", Doc: "decreasing triangle ratios of the exported LOD chain; [] exports one level"},
			"CharacterGame.texture":     {Default: strconv.Itoa(DefaultGameTexture), Unit: "px", Doc: "atlas size the views are painted into, a power of two"},
			"CharacterGame.project":     {Default: "true", Doc: "paint the views onto the model, replacing its generated colours"},
			"CharacterGame.rig":         {Default: "true", Doc: "rig a humanoid; off for props and creatures, which then get no expressions, clips or VRM"},
			"CharacterGame.chains":      {Type: words, Default: "[hair,skirt]", Doc: "secondary bone chains kiln rig adds; [] adds none"},
			"CharacterGame.expressions": {Type: words, Default: "[visemes,arkit]", Doc: "face shape sets, with vrm first when left out and the face is painted in the texture; [] adds none"},
			"CharacterGame.look":        {Default: DefaultGameLook, Enum: GameLooks},
			"CharacterGame.toonFlat":    {Default: "1", Doc: "with the toon look, the share (0-1) by which the base colour moves to a delit cel albedo; 0 keeps the painted shading, sheen and highlights of the projected views"},
			"CharacterGame.clips":       {Type: formspec.List(formspec.Enum(GameClips...)), Default: "[idle,idle_alt,walk,run,jump,attack1,attack2,hit,cast]", Doc: "motions written into the rig, attack the same swing as attack1 under the older name; [] writes none"},
			"CharacterGame.export":      {Type: formspec.List(formspec.Enum(GameExports...)), Default: "[glb,vrm,usd]", Doc: "deliverables in export/: glb with LODs, vrm, and usd, a glTF for Apple's USDZ converter"},
		},
	})
	if err != nil {
		return nil, err
	}
	return &formspec.Format{
		Name:  "character",
		Title: "kiln character: *.character.yaml, a character described for kiln gen turnaround and kiln character, which generate its views, model, scene and turntable",
		Notes: []string{
			"Every view is prompted in the file's pose, whole, orthographic, on plain white; the front is generated and the others edited from it.",
			"Types: s string, i integer, n number, b bool, [t] list. ! required, =default, a|b choice.",
		},
		Root: root,
		Example: `version: 1
name: Mira
description: a young tide healer with a calm smile
style: anime game character, cel shaded
height: 1.6
palette: ["#2b6f9e", "#f4efe6", "#d9a441"]
hair: long silver-blue hair in a low ponytail
outfit: [white hooded robe with blue trim, brown leather boots]
props: [short coral staff]
avoid: [weapons other than the staff]
`,
	}, nil
})

// CharacterFormat returns the description of *.character.yaml, read from the Go types ParseCharacter decodes.
func CharacterFormat() (*formspec.Format, error) { return characterFormat() }
