# Generated assets

`kiln gen` asks generative providers for what Kiln cannot model itself: concept images and character turnarounds from an OpenAI-compatible images API, and textured 3D models from Tencent Hunyuan 3D on TokenHub. `kiln character` chains them from a `*.character.yaml`, or from a model and concept art already made, to a game-ready character. Every request is billed by the provider, so Kiln sends each one at most once and records how every file was made.

## From a character to a game asset

```sh
kiln spec character
kiln gen keys set openai
kiln gen keys set hunyuan
kiln character mira.character.yaml -dry-run
kiln character mira.character.yaml
```

`kiln spec character` lists the file's keys. The front view is generated from the description; every other view is an edit of that front image, which keeps the face, outfit and colours the same across views. Every prompt adds the scaffolding a reconstruction needs, whatever the description says: the file's A- or T-pose, the whole figure, an orthographic camera and a plain white background.

`kiln character` writes into `out/<name>/`, one file per step, each step reading the one before:

| Step | Output | Made by |
|---|---|---|
| views | `views/<view>.png` | `kiln gen turnaround`, or copied from `source.views` |
| model | `<name>.glb` | Hunyuan, or `source.mesh` read in place |
| mesh | `<name>-mesh.glb` | `kiln mesh`: on the ground, as tall as the character's `height` however wide its arms or props reach, decimated to `game.tris`, the face kept finer |
| texture | `<name>-textured.glb` | `kiln project -flatten -fill texture`: the front, back and side views, their painted shading flattened, over the generated colours, whose lighting the generator baked in; what no view sees keeps the model's own texture matched to the views |
| toon | `<name>-toon.glb` | `kiln mesh -toon` when `game.look` is toon: face, skin, hair and cloth toon materials, as `VRMC_materials_mtoon` and in the materials' extras, that every later file carries; `game.toonFlat` sets `-toon-flat`, where 0 keeps the views' painted shading, sheen and highlights |
| rig | `<name>-rigged.glb` | `kiln rig -chains` with `game.chains`, whose springs it writes as `VRMC_springBone`; with `parts.body`, `-body` fitted to the front and back views, and `-outfit` with `parts.outfit` |
| expressions | `<name>-face.glb` | `kiln mesh -add-shapes` with `game.expressions`, and `vrm` first when they are left out and the face is painted on the texture; with `parts.face`, `kiln mesh -face-parts` and always `vrm`, and with `parts.hair` also `-hair-parts` on the back view; failing when the shapes make the model too big for NSGo Game |
| clips | `<name>-clips.glb` | `kiln clip` for each of `game.clips`, then every clip played through the springs with NSGo Game's spring simulation and their swing keyed, so a player without spring bones still shows hair and skirt move; a walk, run or idle is played a few cycles first so the swing loops |
| export | `export/<name>.glb`, `.vrm`, `-usd.glb` | `kiln mesh -lods` with `game.lods`, the face shapes on the finest level only and every level keeping the springs; `kiln vrm` with `game.authors`, which a VRM's meta requires; one level for Apple's USDZ converter, checked for what it cannot carry. Each `.glb` is loaded back, and a LOD level far over its ratio is warned about |
| scene | `<name>.scene.yaml` | `kiln import -look` with `game.look` |
| turntable | `turntable/` | `kiln turntable` framed on the bounding box, so a prop held out to one side keeps the figure large, an MP4 when ffmpeg is on `PATH`, else a GIF |
| review | `review/` | `kiln views`, a face close-up framed on the rig's head, a contact sheet of each clip seen from the side, and `score.json`, `kiln score` of the exported face against the front view |

The turntable and review render at 720x960 (`-size`), supersampled twice (`-ss`) and with 4x multisampling; on `-device cpu`, `-ss 1` makes them several times faster.

The height is set before anything else, so the rig's springs and the clips' strides are in metres. The exported clips key the springs' swing and the files keep the springs too: a game that simulates them, as an NSGo Game animation graph with `springBones: fromGLTF` does, masks the spring joints out of the clips, or they swing twice. Without `game.authors` no `.vrm` is written, and the run warns. NSGo Game does not yet read a toon material from a loaded glTF, so in a game the exported files draw with their PBR fallback until it does; `kiln import -look toon` and `kiln render` read the toon looks. `game.rig: false` builds a prop or a creature without rig, expressions, clips or VRM; an empty list, such as `clips: []`, turns its step off; `-until <step>` stops early.

`parts: {body: {}}` replaces the generated model's skin with a template body: quad tubes with fixed topology fitted to the skin the front and back views show, a full VRM skeleton with upper chest, fingers and toes, and one flat skin colour, which the face parts set to the face's. The generated clothing stays, weighted to the body near it, and the body's faces under it go; skin the generated texture spilt onto the clothing and hair stays as it was.

Experimental, opt-in: `parts: {outfit: [...]}` replaces the generated model's clothing with garments built over the template body from a piece library: `boots`, `bracelet`, `brooch`, `buttons`, `skirt`, `bow`, `blouse`, `sailor-collar` and `sash`, their hems, widths, cuffs and colours read from the front and back views. Their materials are flat cel colours with clean drawn detail, such as the collar's stripes and the skirt's wave trim, rather than the projected texture; rigid pieces ride one bone each, the skirt's tiers the skirt chains, the rest the body under them, whose faces they cover go. The generated clothing goes with them, and so does hair lying on them below the neckline; `generated` keeps the generated clothing no piece covers. It needs `parts.body`. With `parts.outfitFit: mesh` the pieces are fitted to the generated clothing instead of to the views' silhouettes: the skirt's tiers take its volume, hem and fold count, and the sleeves, boots, brooch and bow their sizes, while the body's weights are carried onto everything but the skirt.

Experimental, opt-in: `parts: {clothFrom: mesh}` keeps the generated model's own clothing, with every layer, ruffle and panel of its design and its weights, but rebuilds it as clean cel clothing: the reconstruction's shards go, it is shaded smoothly over its own unchanged surface, and its texture, whose baked light reads as glass, is redrawn in a few flat colours taken from the concept views, so its tiers stay apart: the skirt's coloured band gets a drawn wave border, the light trim lines on the coloured cloth above the hips, such as a collar's stripes, are kept, and the model's skin showing through the folds takes the clothing's colour. It needs `parts.body` and takes the place of `parts.outfit`.

Experimental, opt-in: `parts: {surface: model}` keeps the generated model's own textured skin, face, hair and clothing, and takes only the parts' rig: `parts.body`'s skeleton, with UpperChest, fingers and toes, and its weights carried onto the model's skin and clothing, the skirt's layers over the thighs keeping the rig's own; and, with `parts: {face: {}, hair: [{from: mesh}]}`, the hair's chains traced along the model's own locks with their colliders, the face fitted only to place them and the model's hair weighted to the lock nearest each vertex. The painted face keeps its decals and expressions. It needs `parts.body` and takes neither `parts.outfit` nor `parts.clothFrom`; with `game.toonFlat: 0` the projected views' painting stays as it was before the delit cel albedo.

`parts: {face: {}}` replaces the generated model's face with one built for the character: a head template fitted to the model's head under its hair, with eyes, lashes, brows and a mouth redrawn from the front view as meshes of their own, eye and jaw joints, and all 18 VRM expressions moving them, where the painted face's decals would only cover the texture. Its `eyes`, `brows` and `mouth` take only `auto` for now, read from the front view; `blush: false` leaves the cheeks unpainted.

`parts.hair` lists the clump kinds, of `ahoge`, `fringe`, `side` and `back`, that replace the generated model's hair: anime clumps swept over the face's head template, one per tip the front and back views show along the hair's lower edge outside the fringe, a fringe swept from the parting into points at the brow, a lock down the far temple and a curled ahoge strand, with a flat cel hair colour, a darker under-layer, the hairpin the front view wears kept rigid on the head, and a spring chain down each clump that swings clear of colliders fitted inside the head, neck and shoulders. It needs `parts.face` and `source.views.back`; kiln rig's own hair chains are left out of `game.chains`. The `expressions` step writes each view's hair over the built hair beside the model, as `<name>-face-hair-front.png` and `-back.png`, and its report's `hairParts` gives the tips, clumps by kind, chains and how much the hair matches each view. An entry with `from: mesh`, such as `hair: [{from: mesh}]`, rebuilds the generated model's own hair instead, keeping its design: what of it is not hair goes (skin and hairpin colour spilt onto it, islands, what hangs below the views' hair), its facets and ragged edges are smoothed into the hair's body in the views' cel colours, and each lock's end gets a swept clump on its own spring chain; it leaves out `kind` to keep every kind. Without `parts.hair` the generated model keeps its own hair.

`kiln score <name>.glb -concept front.png [-vrm <name>.vrm]` measures a face against its concept: whether it still draws face decals, the gradient energy of the irises' edges on a 1200 px close-up brought down to the concept's scale against the concept's own, whether a full blink shows any iris and changes the close-up anywhere but the eyes, how many of VRM's 18 presets are bound, and how far the eyes and mouth sit from the concept's, in head heights, once the faces' skin is laid over each other. The concept is never enlarged, and the renders it measures stay in `-dir`.

Existing views are kept, so a hand-fixed view survives; when the character file changed after they were drawn, the run says so. The model is made again only when the views or mesh settings it came from changed, and a model placed or edited by hand is kept. Every later step records its settings and the hashes of the files it read in `steps.json`, and reruns only when one of them changed, so a new clip redoes the clips and everything after them but keeps the mesh, rig and face, and a run that stopped resumes where it stopped. `-force` redoes every step but takes unchanged requests from the cache; `-regenerate` pays again.

## From a model already generated

A `source` block builds from files already on disk, relative to the character file, such as a Hunyuan job run elsewhere and the art it came from. No step then sends a request or reads a key, and the file needs no description:

```yaml
version: 1
name: Tide Healer
height: 1.55
source:
  mesh: hunyuan/mv.glb
  views: {front: art/front.png, back: art/back.png}
game: {tris: 40000, clips: [idle, walk, run, attack, jump], authors: [Mira Studio]}
```

The steps run alone too:

```sh
kiln gen image a lighthouse keeper, anime concept art -o keeper.png
kiln gen image mira.character.yaml -ref style.png
kiln gen turnaround mira.character.yaml -o out/mira/views
kiln gen model out/mira/views -o out/mira/mira.glb
```

`-ref` sends reference images to `/v1/images/edits` instead of generating from the prompt alone. `kiln gen model` takes a front image or a turnaround directory, and kiln checks that it can load the model it gets back. It leaves the face count to Hunyuan, several hundred thousand by default; `kiln character` asks for 100000, a hero game budget the rig step handles, unless the file sets `mesh.faces`.

## Cost and reruns

- `-dry-run` prints each request as it would be sent, with images shown by name, size and hash, and sends nothing; it does not read the key, so it never prompts for the keychain.
- A request is keyed by everything that decides its result: endpoint, model, prompt, parameters and the hashes of its input images. An output whose provenance carries the same key is left alone; otherwise a result already paid for comes from `<user cache dir>/kiln/gen`.
- Only a 429, which says the provider refused the request, is retried. Anything else after a request was sent may have been billed, so kiln reports it instead.
- A Hunyuan job's id is recorded before kiln waits for it. A run that times out or is interrupted leaves the job running at the provider, and the next run waits for that job instead of submitting a new one, for as long as TokenHub keeps it (24 hours).

## Multi-view models

Hunyuan's `multi_view_images` takes only public URLs, and Kiln has no image host of its own, since publishing unreleased concept art is the user's decision. Without one, `kiln gen model` sends only the front and says which views it left out. Pass `-view back=https://...` for images already online, or set `KILN_GEN_UPLOAD_CMD` to a command that publishes `{file}` and prints its URL; it runs through the shell with the path quoted.

## Keys and endpoints

```sh
kiln gen keys list
kiln gen keys base openai https://gateway.example/v1
kiln gen keys remove openai
```

Keys live where `kiln assets` keys do: the environment first (`KILN_OPENAI_API_KEY`, then `OPENAI_API_KEY`; `KILN_HUNYUAN_API_KEY`, then `TOKENHUB_API_KEY`), then the system keychain, then a private `credentials.yaml`. `keys set` reads the key from the terminal or stdin, never from an argument, and no command prints more than its last four characters. Base URLs come from `-base-url`, `KILN_OPENAI_BASE_URL` (or `OPENAI_BASE_URL`) and `KILN_HUNYUAN_BASE_URL`, then `gen.yaml` beside the credentials; a trailing `/v1` is dropped, so any OpenAI-compatible gateway works. TokenHub's submit and query paths follow its published API, and `KILN_HUNYUAN_SUBMIT_PATH` and `KILN_HUNYUAN_QUERY_PATH` move them for a gateway that maps them elsewhere. None of these commands run under `kiln mcp`.

## Provenance and licence

Beside each generated file, `<file>.gen.yaml` records the provider, model, endpoint, operation, prompt and any revised prompt, parameters, the role and SHA-256 of each input image (a URL without its query), the provider's request and job ids, the request key, when it was generated, the provider's terms and the file's own hash. It never holds a key, image bytes or a signed link.

Its licence is `generated`: what the provider's terms allow, not a library licence. The NSGo Game import sidecar beside the file credits the provider and model under `LicenseRef-Kiln-Generated` with the terms page as its source, so `go tool game release` accepts it and `go tool game credits` lists it. Whether a generated asset may ship in a given product is for its owner to check against those terms.
