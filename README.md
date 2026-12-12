<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/banner/en-dark.webp">
    <source media="(prefers-color-scheme: light)" srcset=".github/banner/en-light.webp">
    <img alt="Kiln" src=".github/banner/en-light.webp" width="100%">
  </picture>
</p>

<p align="center">
  <strong>English</strong> |
  <a href="README.zh-CN.md">简体中文</a>
</p>

<p align="center">
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/license-Apache--2.0-blue"></a>
</p>

<p align="center">
  Headless 3D modeling, rendering and animation for agents, built on <a href="https://github.com/nsgo-dev/nsgo-game">NSGo Game</a>.
</p>

<p align="center">
  <img src="docs/images/pelican.gif" alt="A pelican pedalling a bicycle, rendered by kiln">
</p>

An agent writes a scene as an NSGo Game scene file and its motion as a timeline cutscene. Kiln renders frames, GIFs or MP4s on the CPU with no window or GPU, and reports findings with file, line and suggested fixes so the agent can iterate in a closed loop.

## Features

- **Headless CPU rendering**: Rasterize with MSAA, FXAA, HDR/OpenEXR AOVs, shading modes, overlays, panoramas and motion blur, preview 200k–1M triangle models rapidly with the multi-core `-fast` tile rasterizer, or run offline CPU path tracing with denoising, which shades the rasterizer's materials (sheen and subsurface included), textures, alpha, area lights and animated poses, and warns about the anisotropy and depth of field it cannot draw. Render commands default to `-device auto`, which renders on the machine's GPU when there is one; `sprite` and `batch`, whose output ships as game assets, default to the bit-exact `-device cpu`.
- **Line-accurate diagnostics**: Catch wrong units, floating parts, out-of-reach IK, open loops and game-asset budget violations before rendering.
- **Declarative SDF sculpting**: Extract watertight organic or hard-surface meshes from `*.sculpt.yaml` with smooth blends, sharp creases, detail layers, texture baking, auto-skinning and shape keys written as named morph targets.
- **Reference comparison and fitting**: Measure orthographic silhouettes of scenes, sculpts, CAD models, hybrid assemblies and `.glb`/`.obj`/`.stl` assets against `*.reference.yaml` or direct `-ref-front`/`-ref-side` images, and fit sculpt or CAD parameters with bounded deterministic search, for a sculpt deriving what to vary from the mismatched regions (`compare -suggest`, `fit -auto`).
- **Asset pipeline**: Scaffold projects, bake lightmaps, high-to-low PBR maps and spritesheets, synthesize tileable procedural PBR textures from presets or `*.texture.yaml` layer stacks, assemble hybrid sculpt + CAD assets, run mesh modifiers and LOD chains, auto-rig humanoid and quadruped meshes and preview their skin weights, generate walk, run and idle clips with heel-to-toe planted feet and attack and jump clips with gameplay events for humanoid rigs, mirror, reverse, retime and loop clips, retarget humanoid clips and BVH motion capture between rigs, preview materials, import `.glb`, `.obj` and `.stl`, and export those or `.3mf` for printing and `.step` assemblies of B-rep solids with exact cylinders, cones, spheres and tori for CAD.
- **2D scenes and game sprites**: Render NSGo Game 2D scenes (sprite layers, tilemaps, 2D cameras and timelines) with line-accurate diagnostics, and bake 3D assets into tightly framed spritesheets with TexturePacker atlases NSGo Game loads directly: several clips, mirrored directions, attachment points and hitboxes per frame, or many props in one atlas, optionally as trimmed pixel art with palettes, dithering and outlines, rendering cells in parallel.
- **Free asset libraries**: Search Poly Haven, ambientCG, Sketchfab, Poly Pizza, the Smithsonian, NASA, Objaverse and Gazebo Fuel for CC0, CC-BY and public-domain models, materials and HDRIs, and download them with their licence, credit and file hashes, ready to import, assign or use as a sky.
- **Embeddable Go library and NSGo component**: Check sources, read format specs, build draft or full assets from disk or `fs.FS` with cancellation and bounded caching, and render `*image.RGBA` frames via `pkg/kiln`, or embed interactive transparent 3D models directly in NSGo interfaces via `pkg/modelview`.

## Install

Kiln requires the Go version in `apps/kiln/go.mod`. From a clone of this repository:

```sh
cd apps/kiln
go install ./cmd/kiln
```

`kiln preview` shows models and scenes in `kiln-preview`, a desktop viewer built with NSGo that needs a display. Install it next to `kiln`, from the same clone:

```sh
cd apps/preview
go install ./cmd/kiln-preview
```

## Usage

From `apps/kiln`, run the pelican example:

```sh
kiln check   examples/pelican/pelican.scene.yaml -anim examples/pelican/pelican.cutscene.yaml -loop
kiln inspect examples/pelican/pelican.scene.yaml -anim examples/pelican/pelican.cutscene.yaml -loop -track ankle_r,pedal_r_foot -json
kiln render  examples/pelican/pelican.scene.yaml -anim examples/pelican/pelican.cutscene.yaml -loop -frame 7 -size 480x270
kiln frames  examples/pelican/pelican.scene.yaml -anim examples/pelican/pelican.cutscene.yaml -loop -size 480x270 -ss 2 -gif
```

Every command but `mcp`, `schema` and `spec` accepts `-json` and prints exactly one JSON document to stdout, including on failure. Run `kiln help <command>` or see the [Command reference](docs/cli-reference.md) for all flags.

| Command | Purpose |
| --- | --- |
| `init` | Scaffold a `character`, `prop`, `scene` or `sculpt` project. |
| `check` | Validate scenes, animations, game-asset budgets, clearances, wall thickness and 3D printability for FDM, SLA or SLS; exits 1 on errors. |
| `inspect` | Emit JSON counts, bounds, islands, picks, clearances, contacts, sections, wall thickness, printability, skins, topology and recognised features (planes, bores, bosses, symmetry, genus) of scenes, sculpts, CAD models, assemblies and imported models. |
| `render`, `frames` | Render stills of scenes or model files, or sequences, with AOVs, overlays, path tracing, GIF or MP4. |
| `views`, `turntable`, `sprite` | Render turnaround sheets, 360° orbits or directional spritesheets with JSON atlases. |
| `material`, `texture`, `batch`, `bake`, `bakemaps`, `project` | Preview standalone or procedural materials, synthesize procedural PBR maps from presets or layer stacks, run YAML render queues, bake lightmaps/probes, bake high-to-low PBR maps or paint concept images onto a model's UV atlas. |
| `assets` | Search free model, material and HDRI libraries, download assets with their licence and credit, and manage the API keys some libraries need. |
| `gen`, `character` | Generate concept images and character turnarounds through an OpenAI-compatible images API and 3D models through Tencent Hunyuan 3D, or run a `*.character.yaml` from turnaround to model, scene and turntable. |
| `import`, `mesh`, `export` | Import models, run mesh/LOD modifiers or export `.glb`, `.obj`, `.stl`, `.3mf` and `.step`. |
| `sculpt`, `cad`, `assemble` | Build organic `*.sculpt.yaml` meshes, parametric `*.cad.yaml` hard-surface parts or hybrid `*.assembly.yaml` assets. |
| `draw` | Write a dimensioned SVG engineering drawing: third-angle views with hidden lines, bore and boss callouts and a title block. |
| `uv`, `scopes`, `diff` | Audit UV layouts, inspect exposure/clipping histograms or diff two PNG renders. |
| `reference`, `compare`, `fit` | Turn a concept sheet into reference masks and a `*.reference.yaml`, compare silhouettes against it or direct `-ref-*` images, and fit sculpt or CAD parameters. |
| `preview` | Show a model or scene in the `kiln-preview` desktop window, reusing the open window. |
| `mcp` | Serve `check`, `inspect`, `build`, `render`, `views` and `compare` as MCP tools over stdio. |
| `spec`, `schema` | Print a compact language reference or the JSON Schema of kiln's `cad`, `sculpt`, `assembly`, `reference`, `texture` and `character` files or NSGo Game's `scene`, `material`, `animation` and `cutscene` files. |

`check` and `inspect` finish well under a second. Render time scales with both triangles and pixels, so set a `triangles` budget on high-poly sculpts before rendering often. With `-device cpu`, output is bit-exact within one `GOARCH`, recorded alongside frame hashes in `manifest.json`.

For a person to look at what an agent just wrote, `kiln preview` opens it in the `kiln-preview` window, or switches the window that is already open to it and brings that window to the front; the window reloads the asset whenever its files change. `-new-window` opens another window instead.

```sh
kiln preview examples/pelican/pelican.scene.yaml -anim examples/pelican/pelican.cutscene.yaml
```

For an agent without a shell, add `kiln mcp` to the client's MCP configuration; it serves the author, look and compare loop, and every other command is CLI-only. Each tool takes a file `path` or inline YAML `text`, with `dir` as the working directory that relative paths resolve against, plus any other flags of the command in `args`, and returns the command's `-json` document; `render`, `views` and `compare` can also return the PNG itself and `build` its preview, and `views` and `compare` take a `path` but no `text`. Each format's `kiln spec` and `kiln schema` are resources at `kiln://spec/<format>` and `kiln://schema/<format>`.

```json
{
  "mcpServers": {
    "kiln": { "command": "kiln", "args": ["mcp"] }
  }
}
```

## Go Library

Embed Kiln's headless renderer directly from Go by importing `github.com/nsgo-dev/kiln-app/apps/kiln/pkg/kiln`:

```go
sc, ds, err := kiln.LoadModel("model.glb", kiln.ModelOptions{NormalizeSize: 2.0, StudioLighting: true})
// Or load a scene from disk / fs.FS:
// sc, ds, err := kiln.LoadScene("scene.yaml", kiln.SceneOptions{BakeProbes: true})
// cs, cds, err := kiln.LoadCutscene("clip.cutscene.yaml", sc, kiln.CutsceneOptions{FPS: 24, Loop: true})

sess, err := kiln.NewSession(sc, kiln.SessionOptions{
    Width:       640,
    Height:      360,
    Transparent: true, // alpha-premultiplied *image.RGBA with alpha-0 background
    MSAA:        4,
})
defer sess.Close()

bounds, _, _ := sc.Bounds("")
cam := kiln.OrbitCamera(bounds, 35, 20, 0, 40, 640.0/360.0)
img, stats, err := sess.Render(cam)
```

`pkg/kiln` never writes to `os.Stdout`/`os.Stderr` or calls `os.Exit`, returns structured `[]kiln.Diagnostic` findings, and keeps poses deterministic across repeated or out-of-order `Cutscene.Seek(t)` calls. Use `kiln.Check`/`CheckFS`, `kiln.Spec`/`Specs`/`Schema`, and `kiln.Build`/`BuildFS` (with `context.Context`, `QualityDraft`, dependency tracking, and an optional bounded `CacheDir`) to run the same authoring loop in-process as the CLI. Sessions default to `kiln.DeviceAuto`, which renders on the GPU when the machine has one and the program links a GPU backend with `import _ "github.com/nsgo-dev/kiln-app/apps/kiln/pkg/kiln/gpu"` (NSGo apps link one already), and on the CPU otherwise; set `Device: kiln.DeviceCPU` for bit-exact pixels. For NSGo UI applications, `github.com/nsgo-dev/kiln-app/apps/kiln/pkg/modelview` embeds any Kiln source with transparent compositing, still-at-rest rendering (no GPU surface until spinning or dragged), background draft-to-full builds, off-thread CPU fallback, and windowless `RenderStill` (see `apps/kiln/examples/modelview`). A program that links Kiln can be the `kiln` command itself instead of shipping the executable, through `github.com/nsgo-dev/kiln-app/apps/kiln/pkg/kilncli`: `kilncli.Dispatch()` on the first line of `main` runs the CLI when the program is started as `kiln`, `kilncli.Link(dir)` keeps a `kiln` entry for it in a directory of its own to put on its agents' `PATH`, `kilncli.Run` runs one command in-process, and `kilncli.Skill()`, which `kiln skill` prints, is the agent skill that teaches the workflow. The program links a GPU backend itself.

## Documentation

- [Authoring scenes for kiln](docs/authoring.md): conventions, sculpt and reference formats, animation, determinism and diagnostic codes.
- [Command reference](docs/cli-reference.md): generated reference of every command and flag.
- [Free 3D assets](docs/assets.md): search, download and use library assets, their licences and API keys.
- [Generated assets](docs/generate.md): concept images, turnarounds and 3D models from generative providers, their cost, cache and provenance.
- [The pelican example](apps/kiln/examples/pelican/README.md): walkthrough of the demo scene.
- [The hop example](apps/kiln/examples/hop/README.md): a small 2D scene with a sprite atlas and a timeline cutscene.
- [Architecture](ARCHITECTURE.md): package map, boundaries, core flows and design subjects.
- [Agent guide](AGENTS.md): repository rules and verification workflow.

## Development

The CLI and library live in `apps/kiln`, and the desktop viewer in `apps/preview`, a module of its own where the same commands apply:

```sh
cd apps/kiln
go vet ./...
go test ./...
```

After changing a command or flag, regenerate [docs/cli-reference.md](docs/cli-reference.md) with `go test ./internal/cli -run TestReference -update`. See [ARCHITECTURE.md](ARCHITECTURE.md) and [AGENTS.md](AGENTS.md) before making changes.

## License

Licensed under the [Apache-2.0 License](LICENSE).
