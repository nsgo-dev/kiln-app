# Authoring scenes for kiln

kiln reads four kinds of text file: an NSGo Game scene file (`*.scene.yaml`), which says what exists and where; an optional NSGo Game timeline cutscene (`*.cutscene.yaml`) with the animation files it plays, which say how it moves; kiln's own sculpt file (`*.sculpt.yaml`), which `kiln sculpt` turns into an organic mesh; and kiln's own reference file (`*.reference.yaml`), which places reference images for `kiln compare` and `kiln fit`. This guide covers the conventions they follow, the order kiln combines motion in, what kiln promises about pixels, and every diagnostic it reports. [The command reference](cli-reference.md) lists the commands and flags.

Every YAML file in this guide is a complete file that a test runs through `kiln check` (a sculpt file through `kiln sculpt`, a reference file through its strict parser), and every output block is what `kiln check` prints for it.

## The loop

Work from cheap to expensive. `check` and `inspect` run on the CPU without rendering and take well under a second; a render costs as much for the triangles it draws as for its pixels, so at 480x270 the demo pelican (16,000 triangles) takes a few seconds and a scene of sculpted meshes totalling 540,000 triangles about a minute: give a sculpt a `triangles` budget before rendering it often.

```sh
kiln check   pedal.scene.yaml -anim pedal.cutscene.yaml -loop
kiln inspect pedal.scene.yaml -anim pedal.cutscene.yaml -loop -track ankle,pedal_r_foot -json
kiln render  pedal.scene.yaml -anim pedal.cutscene.yaml -loop -frame 7 -motion-path ankle,pedal_r_foot -size 480x270
kiln frames  pedal.scene.yaml -anim pedal.cutscene.yaml -loop -only 1,7,13,19 -size 480x270
kiln frames  pedal.scene.yaml -anim pedal.cutscene.yaml -loop -size 480x270 -ss 2 -gif
```

1. `check` loads the scene (schema, parse, lint, build), loads the cutscene and its animation files against the built scene, poses every frame, and prints one line per finding: `file:line:col: severity code: message; fix: ...`. It exits 1 on any error. When the cutscene or an animation file has errors, the framing findings (`floating-part`, `outside-view` and the like) are left out, since the parts are not where the animation puts them; fix the animation and run it again. `-anim-contacts` adds checks of the geometry at every frame: objects that are apart at rest but intersect, a part dipping under `y = 0`, a planted vertex sliding along it, a jump between two frames, skin pinched around a joint twisted about its length, and skin passing through itself or a garment over it; each is a warning with its frames.
2. `inspect -json` reports what was built: counts, bounds, the camera, lights, baked lightmaps, islands of touching parts, and with `-anim` the IK reach and seam of the animation; `-track` adds the world position of the listed objects at every frame, `-nodes` a record per object.
3. `render -motion-path` draws the world-space trajectory of the listed objects over one frame (per-frame ticks, per-second labels, current-frame ring) to check arcs, spacing and easing in a single render.
4. `frames -only` renders a few key frames and a contact sheet (`contact.png`) to look at before paying for the whole clip.
5. `frames -gif` renders every frame, the GIF and `manifest.json`.

A sculpt has a loop of its own: `kiln sculpt creature.sculpt.yaml -preview creature.png -preview-by primitive -json` builds the mesh, reports every finding on the line of the primitive it is about, lists in `owners` the share of the mesh's vertices each primitive owns (the primitive that shapes the surface there: a cut owns the face it cuts, and a paint, which shapes nothing, owns none whatever it colours or binds), and colours the preview by the primitive owning each vertex, with `creature.legend.json` naming each colour's primitive, line, vertex share and centroid in the image, so a lump or a stray piece in the picture leads straight to its line. `-preview-by group`, `material` and `bone` colour by blend group, by the material each surface takes and by the bone that most weights it. Give the primitives a `name` and every report prints it after the index. `-view` turns the preview to a part the studio camera hides: `front`, `back`, `right` (or `side`), `left`, `top` and `bottom` are orthographic, `iso` a 3/4 perspective, and `az,el` orbits the studio camera to that azimuth and elevation in degrees (azimuth 0 looks from +Z, 90 from +X); the legend records the view, and its centroids are in that image.

A model built to match drawings has its own step before any of these: `kiln compare model.sculpt.yaml model.reference.yaml` (or a scene with `-target`) measures its silhouettes against the drawings at their own scale, and its regions name the primitive or object to move and by how much, and for a sculpt `kiln fit` then moves the numbers you name until the silhouettes match; see [Reference comparison](#reference-comparison) and [Fitting to references](#fitting-to-references).

## Scene files

A scene is NSGo Game's scene format, version 4, unchanged: `kiln schema` prints its JSON Schema. A scene that passes `kiln check` also loads in NSGo Game.

<!-- kiln: pedal.scene.yaml -->
```yaml
version: 4
name: Pedal
layers:
  - name: main
    objects:
      - id: cam
        x: 1.2
        "y": 0.9
        posZ: 1.6
        rotX: -0.25
        rotY: 0.6
        camera:
          fov: 40
          current: true
      - id: sun
        "y": 3
        rotX: -0.9
        rotY: 0.4
        light:
          kind: directional
          shadows: true
      - id: ground
        scaleX: 1.5
        scaleZ: 1.5
        mesh: plane
      # The stand: a post holding the axle, and a post with a seat holding the hip.
      - id: axle_post
        "y": 0.1925
        posZ: -0.03
        scaleX: 0.03
        scaleY: 0.385
        scaleZ: 0.02
        mesh: box
      - id: axle
        "y": 0.4
        rotX: 1.5708
        csg: {op: union}
        children:
          - id: axle_shape
            csg: {shape: cylinder, radius: 0.015, height: 0.08, segments: 12}
      - id: seat_post
        x: -0.3
        "y": 0.5
        posZ: 0.1
        scaleX: 0.03
        scaleY: 1
        scaleZ: 0.03
        mesh: box
      - id: seat
        x: -0.175
        "y": 1
        posZ: 0.1
        scaleX: 0.28
        scaleY: 0.03
        scaleZ: 0.06
        mesh: box
      # The crank is an unscaled pivot; its arm and pedals are scaled leaves or further pivots.
      - id: crank
        "y": 0.4
        children:
          - id: crank_arm
            scaleX: 0.34
            scaleY: 0.02
            scaleZ: 0.02
            mesh: box
            material: materials/red.material.yaml
          - id: pedal_l
            x: -0.15
            posZ: -0.1
            children:
              - id: spindle_l
                posZ: 0.05
                scaleX: 0.015
                scaleY: 0.015
                scaleZ: 0.1
                mesh: box
              - id: pedal_l_box
                scaleX: 0.08
                scaleY: 0.02
                scaleZ: 0.04
                mesh: box
          - id: pedal_r
            x: 0.15
            posZ: 0.1
            children:
              - id: spindle_r
                posZ: -0.05
                scaleX: 0.015
                scaleY: 0.015
                scaleZ: 0.1
                mesh: box
              - id: pedal_r_box
                scaleX: 0.08
                scaleY: 0.02
                scaleZ: 0.04
                mesh: box
              - id: pedal_r_foot
                "y": 0.02
      # A leg: unscaled joints hip -> knee -> ankle, each bone a scaled leaf turned along it.
      - id: hip
        x: -0.05
        "y": 1
        posZ: 0.1
        children:
          - id: thigh
            x: 0.05
            "y": -0.19
            rotZ: 0.2573
            scaleX: 0.04
            scaleY: 0.393
            scaleZ: 0.04
            mesh: box
          - id: knee
            x: 0.1
            "y": -0.38
            children:
              - id: shin
                x: -0.05
                "y": -0.19
                rotZ: -0.2573
                scaleX: 0.035
                scaleY: 0.393
                scaleZ: 0.035
                mesh: box
              - id: ankle
                x: -0.1
                "y": -0.38
```

A material is a file of its own, named by its path from the scene's directory:

<!-- kiln: materials/red.material.yaml -->
```yaml
type: material
version: 1
name: Red
baseColor: '#c8323c'
roughness: 0.4
```

An object without `material` draws in a plain default material. `kiln spec material` lists every material key, such as `transmission`, `ior` and `clearcoat`, and which of them the path tracer draws.

### Units and axes

- Lengths are metres, +Y is up.
- STL carries no unit, and slicers and CAD tools write and read it in millimetres with +Z up, so kiln does too: `import`, `mesh`, `render`, `inspect` and the other commands that take a model file read an `.stl` that way, and `.stl` outputs are written that way. OBJ and glTF are metres with +Y up. `-unit` and `-up` on `import`, `export` and `mesh` override this for a file that differs. A `model:` an object of a scene file names is read as it is, with no conversion, so place an `.stl` there with `rotX: -1.5707963` and a scale of 0.001, as `kiln import` writes it.
- An `.obj` output writes a material library (`.mtl`) beside it, named after it, with each material's base colour, emission, opacity, roughness and metalness and its base colour map as a PNG; `-json` lists them under `sidecars`. Materials are named after their material files.
- A position is `x`, `"y"` and `posZ`. Scene files write `"y"` quoted, as NSGo Game's own files do, so YAML 1.1 readers do not take it for a boolean. `z` is the 2D draw order, a whole number, and does not move a 3D object (`z-is-draw-order`).
- Rotations are **radians**: `rotX`, `rotY` and `rotZ` about fixed axes, applied X first, then Y, then Z (the rotation Rz·Ry·Rx). `rotation` is the 2D rotation and does nothing in 3D (`rotation-is-2d`). A rotation over a full turn is almost always degrees written by mistake (`radians-expected`). The one angle a scene writes in degrees is a CSG polygon's `spinDegrees`.
- Cameras and lights look down their local -Z. An unrotated camera looks towards -Z with +Y up; `rotX: -0.25` tilts it down, `rotY: 0.6` turns it to the left.
- `mesh:` names a built-in primitive (`box`, `sphere`, `plane`, `capsule`, `cylinder`) of unit size: scale the object to size it.

### Cameras

A scene renders through its `current: true` camera, or the first camera in document order when none is current. `-camera <id>` on `render`, `frames`, `inspect` and `check`, and `camera` in a `kiln batch` job, pick another one by id. Besides the scene's camera objects, a model's glTF camera nodes are cameras too, named `<object>/<node name>`, or `<object>/#<index>` by glTF node index when the name is empty, starts with `#`, contains `/` or is shared by another camera node of the model. A model camera follows its node, so `frames -camera rig/shot -anim take.cutscene.yaml` with an animation track that plays a `gltfClip` on `rig` renders each frame from where that clip has moved the camera. `render -all-cameras` renders every camera, model cameras included, and an unknown id is a `camera-unknown` error that lists the ids there are.

### Pivots, joints and scaled leaves

Anything that turns is an **unscaled empty object** at the point it turns about: a pivot. Its geometry hangs below it on **leaf** children that carry the scale. In the scene above, `crank` is a pivot at the axle holding the scaled leaf `crank_arm` and the pivots `pedal_l` and `pedal_r`; `hip` and `knee` are joints, and `thigh` and `shin` are leaves placed halfway along each bone and turned along it.

A non-uniform scale on an object with children shears the children's rotations, so their world transforms are no longer exact (`scaled-parent`). IK needs exact transforms: NSGo Game's ik track refuses an upper joint that does not scale every axis alike (`scaled-joint`). A spin pivot should sit on the centre of what it turns, or the part wobbles (`pivot-off-axis`, which suggests the offset to move it by).

Parts should touch. kiln groups the drawn parts that touch into islands, measuring the gap between their convex hulls (bounds for a flat part or one whose hull needs more than 256 corners), and an island that touches neither the ground nor anything resting on it is reported with the move that would make it touch (`floating-part`): the spindles in the scene above exist so the pedals are connected to the crank arm.

### CSG

Every object with `mesh:` or a CSG shape is its own drawable; booleans are only for real cuts, such as a hole or a hollow. A CSG primitive can stand on its own, with its transform, material and `csg: {shape: ...}` on one object; a one-child union combiner, as `axle` in the scene above uses, builds the same solid. A `cylinder` or `cone` takes an optional `topRadius` for a tapered tube or a frustum. The rules around combiners:

- A combiner's children are combined in order; the first child's `op` is ignored, so a combiner whose first child subtracts does not subtract anything (`csg-first-op-ignored`). Put the solid first and the cutters after it.
- A union of parts that do not touch costs a boolean and merges separate parts into one mesh (`csg-disjoint-union`): make them separate objects under an empty parent.
- An object is a CSG node, a `mesh:` primitive or a model, never two of them: the scene format refuses `csg` together with `mesh`, `model`, `gridMap` or `terrain` (`parse`).
- A polygon must be a simple outline, and one revolved with `mode: spin` needs every point at x ≥ 0; the scene format refuses others with the point's line (`parse`). A clockwise polygon is reversed for you (`polygon-winding`).
- Round shapes take `segments` and `rings`; a boolean over many triangles can exceed the CSG complexity limit (`csg-failed`), so keep segment counts modest.

## Animation

kiln animates a scene with NSGo Game's timeline cutscenes (`*.cutscene.yaml`, version 2, `kind: timeline`) and the animation resources they play (`*.animation.yaml`): the same files an NSGo Game project plays at run time, read by NSGo Game's own parsers and posed by its timeline player. A file NSGo Game does not accept is an error with its line (`anim-parse`, `keys-invalid`). Lengths are durations such as `2s` or `500ms` in the cutscene and seconds in an animation file; angles are **radians**, as in the scene.

<!-- kiln: pedal.cutscene.yaml scene=pedal.scene.yaml flags=-loop -->
```yaml
version: 2
kind: timeline
scene: pedal.scene.yaml
length: 2s
tracks:
  - id: pedalling
    kind: animation
    target: crank
    clips:
      - {start: 0s, duration: 2s, animation: pedalling.animation.yaml}
  - id: bob
    kind: animation
    target: hip
    clips:
      - {start: 0s, duration: 2s, animation: bob.animation.yaml}
  - id: leg
    kind: ik
    upper: hip
    lower: knee
    end: ankle
    clips:
      - {start: 0s, duration: 2s, target: pedal_r_foot, pole: [0.6, 0.8, 0.1]}
```

<!-- kiln: pedalling.animation.yaml -->
```yaml
type: animation
version: 1
length: 2
tracks:
  # Two turns of the crank, -4π radians, in 2 s; each pedal turns back as much, so it stays level.
  - property: rotZ
    keys: [{time: 0, value: 0}, {time: 2, value: -12.566371}]
  - target: pedal_l
    property: rotZ
    keys: [{time: 0, value: 0}, {time: 2, value: 12.566371}]
  - target: pedal_r
    property: rotZ
    keys: [{time: 0, value: 0}, {time: 2, value: 12.566371}]
```

<!-- kiln: bob.animation.yaml -->
```yaml
type: animation
version: 1
length: 1
loop: true
tracks:
  - property: "y"
    keys: [{time: 0, value: 1, interp: sine_in_out}, {time: 0.5, value: 1.01, interp: sine_in_out}, {time: 1, value: 1}]
```

- `length` is the clip. `-fps` (12 unless given) sets the frame rate: the clip has round(length × fps) frames, and frame n (1 to frames, as in `frame-000001.png`) is posed at t = (n-1)/fps, computed from the whole number n.
- `-loop` says the clip repeats, so the pose at t = length must equal the pose at t = 0; the last frame is not a copy of the first, and the length must be a whole number of frames. kiln then checks the seam (`loop-seam`) and the GIF repeats.
- `scene` names the scene file from the cutscene's directory, or from a directory above it, as in an NSGo Game project whose paths start at its root; the `animation` paths start from the same directory. A cutscene whose `scene` does not name the scene being rendered still plays, with a warning (`anim-scene-mismatch`).
- An `animation` track plays its clips' animation files (or `gltfClip` names on a glTF model) on `target`, and an animation track that names its own `target` moves that object instead. Keys are the values of the scene file's transform fields (`x`, `y`, `posZ`, `rotX`, `rotY`, `rotZ`, `scaleX`, `scaleY`, `scaleZ`) or 3D property paths (`light.*`, `camera.*`, `material.*`, `morph.*`), not offsets from them, with `time`, `value` and `interp` (`linear`, `step`, `smooth`, `bezier`, `sine_in_out` and the other easings). A spin is a linear rotation over whole turns. An animation with `loop: true` repeats inside a longer clip, so it must end where it starts, or for a rotation a whole number of turns from it (`cycle-seam`). A track's `extrapolate` (`linear`, `cycle`, `cycleOffset`, `pingPong`) continues past its last key only up to the animation's `length`; a clip that plays it longer holds from there (`extrapolate-held`), so set `length` to the time the clip plays.
- An `ik` track solves a two-bone chain (`upper`, `lower`, `end`) or a multi-joint `chain`: each clip aims the end joint at its `target` object or `targetPos` world point. For two-bone IK, the knee bends towards `pole`, a world point; put it in the plane of the leg, in front of the knee, so the knee cannot flip. It stays put while the character moves, so a leg that walks past it flips, and `ik-flip` says so. `easeIn` and `easeOut` blend the solve in and out; kiln measures a two-bone chain only where its clip holds at full weight.
- `actor` (`move3d`), `activation`, `aim`, `splineik`, `copy`, `driver`, `parent`, `spring`, `stretch` and `ragdoll` tracks play as in NSGo Game. 2D actions are refused (`anim-rejected`). A `state` clip, or a `move3d` clip's `state`, drives an animation state machine that only game code attaches, and a `simulation` track a physics world it supplies, so kiln reports them (`anim-unsupported`) instead of playing them ([Animation graphs](#animation-graphs) previews a graph's states as clips); `sound` and `music` clips are not heard, but a `source` file that does not exist is `missing-asset`.
- A scene object's `cloth3d` component runs from its rest mesh at t = 0. Set `width`, `height`, `cols` and `rows` for the sheet. For a hanging curtain, rotate it by 1.5707963 radians around X and set `pins: [topLeft, topRight]` and `wind: [0, 0, 3]`. Set `selfContact: true` to separate non-neighbor particles on one sheet. Start with `particleRadius` near half the vertex spacing, such as `0.0625` for a 1 m × 1.5 m sheet with 8 columns and 12 rows. For fast folds, set `sweptSelfContact: true` to check particle paths within each solver substep. If triangles cross between particles, set `meshSelfContact: true` in Kiln or Preview. It includes swept particles and checks moving vertices against faces and edges against edges. All three modes default to off. Mesh contact costs more and cannot untangle existing overlaps or resolve persistent coplanar sliding. For multiple sheets, set `contactGroup: layers` on each sheet that should collide. Each named group enables mesh contact and uses the highest rate, substep count and iteration count of its members. Each sheet keeps its wind, pins and collision masks. Simulation runs independently of output FPS. Seeking backwards replays from rest. Skinned garment meshes continue to follow their bones.
- `particles3d` emitters play from t = 0: a scene emitter with `autostart: true`, replayed at 60 Hz to the pose time (one without autostart never emits, `particles-idle`), and a `control` track's `particles3d` clip, an emitter of its own placed on the clip's `target`. An emitter holds no particles at t = 0, so render a scene of particles with `-anim` and a later `-t`.
- A `camera` track (`shot`, `move`, `orbit`, `dolly` and `useCamera`) takes over the view once its first clip starts, as NSGo Game's timeline player places it: the latest clip to have started holds the view, kept at its last pose after it ends until another clip starts, a later camera track wins over an earlier one, and `blendOut` blends from that shot into the scene's current camera over the end of the cutscene. Before the first camera clip starts, kiln renders through the scene's current camera, or the one `-camera` picks. `render -json`, `inspect -json` (in `camera`) and each frame of `manifest.json` name the camera track a frame was framed through as `cameraTrack`; while a camera track holds the view, `inspect`'s `camera` has no `object`.

### Posing a glTF model's joints

The joints of a skinned `.glb` are nodes of the model, not scene objects, so a track names them by node path: `<object>/<node name>`, where `<object>` is the object with `model:`, or `<object>/#<index>` by glTF node index when the name is empty, starts with `#`, contains `/`, or is shared by several nodes. Every field of a track or clip that names an object takes them, such as a `parent` clip's `parent` (to hold a prop in a hand), an `aim` or `copy` clip's `target` and a spring's `colliders`, as does an animation file's `target` and `inspect -track`. `kiln inspect -skins` lists each skin's joints with the id to use, its parent joint, its rest position and the share of the skin's weight it carries.

This arm is skinned by envelope to three joint objects, and `kiln export arm.scene.yaml -o arm.glb` writes it as a glTF skin whose joints are the nodes `shoulder`, `elbow` and `wrist`:

<!-- kiln: arm.scene.yaml export=arm.glb -->
```yaml
version: 4
name: Arm
layers:
  - name: arm
    objects:
      - id: cam
        "y": 0.8
        posZ: 4
        camera:
          fov: 40
          current: true
      - id: sun
        "y": 5
        rotX: -0.7
        light:
          kind: directional
      - id: shoulder
        "y": 0.1
        children:
          - id: elbow
            "y": 0.5
            children:
              - id: wrist
                "y": 0.5
      - id: sleeve
        "y": 0.6
        mesh: capsule
        skin:
          joints: [shoulder, elbow, wrist]
```

A scene places the model as `puppet`, and a cutscene bends its joints toward a goal with an `ik` track and turns the wrist with an animation clip:

<!-- kiln: puppet.scene.yaml -->
```yaml
version: 4
name: Puppet
layers:
  - name: stage
    objects:
      - id: view
        "y": 0.8
        posZ: 4
        camera:
          fov: 45
          current: true
      - id: key
        "y": 5
        rotX: -0.7
        light:
          kind: directional
      - id: puppet
        model: arm.glb
      - id: goal
        x: 0.6
        "y": 0.7
```

<!-- kiln: reach.cutscene.yaml scene=puppet.scene.yaml -->
```yaml
version: 2
kind: timeline
scene: puppet.scene.yaml
length: 1s
tracks:
  - id: reach
    kind: ik
    upper: puppet/shoulder
    lower: puppet/elbow
    end: puppet/wrist
    clips:
      - {start: 0s, duration: 1s, easeIn: 500ms, target: goal, pole: [0, 0.6, 1]}
  - id: twist
    kind: animation
    target: puppet/wrist
    clips:
      - {start: 0s, duration: 1s, animation: twist.animation.yaml}
```

<!-- kiln: twist.animation.yaml -->
```yaml
type: animation
version: 1
length: 1
tracks:
  - property: rotY
    keys: [{time: 0, value: 0}, {time: 1, value: 0.5}]
```

kiln renders, checks, inspects and exports the pose, and the skinned sleeve's bounds follow the joints. NSGo Game's timeline player and `game check` resolve node paths the same way, so the cutscene plays in the game as it does in kiln, a `spring` track included, whose player walks from its tip up to its root through the model's joints.

<!-- kiln: output inspect puppet.scene.yaml -skins -->
```text
scene: 4 objects, 1 drawables, 2048 triangles, 1 lights, 2 cameras
bounds: [-0.5, -0.4, -0.5] to [0.5, 1.6, 0.5]
asset: 2048 triangles, 1122 vertices, 1 materials, 1 draw calls, 3 bones, 0 morphs, 0 textures
camera: view at [0, 0.8, 4] looking [0, 0, -1]
light: key directional
islands: 1, 0 not grounded
skin puppet "sleeve": 3 joints, 1 parts, 1122 vertices, up to 3 influences per vertex, 0 invalid weights, 0 with influences past the fourth dropped
  joint 0 puppet/shoulder: parent -1, rest [0, 0.1, 0], 759 vertices, weight share 0.4992
  joint 1 puppet/elbow: parent 0, rest [0, 0.6, 0], 759 vertices, weight share 0.3257
  joint 2 puppet/wrist: parent 1, rest [0, 1.1, 0], 462 vertices, weight share 0.1752
```

### Rigging a mesh

`kiln rig` fits a humanoid or quadruped skeleton to an unskinned mesh, such as a generated or scanned character or a sculpt written as an `.obj`, and weights the mesh to it, so `kiln retarget` and `gltfClip` animate it:

```sh
kiln rig goblin.obj -o goblin-rigged.glb -preview goblin-weights.png
kiln retarget -from knight.gltf -to goblin-rigged.glb -o goblin-walk.glb
kiln rig wolf.obj -template quadruped -o wolf-rigged.glb
```

`-outfit` is experimental and opt-in: with `-body`, it swaps a generated model's clothing for garments from a piece library fitted to the template body and the concept views. The pieces are clean cel geometry but not yet as full as the generated clothing, and they intersect the body more in motion, so `kiln rig` and `kiln character` keep the generated clothing unless `-outfit` or `parts.outfit` asks for the library. `-outfit-fit mesh` fits the pieces to the generated clothing they replace, keeping its volume with the library's clean geometry; it still intersects the body more than the generated clothing in motion. `-cloth-from mesh`, with `-body` and instead of `-outfit`, keeps the generated clothing's design and weights but rebuilds it as clean cel clothing: shards dropped, its shading smoothed, the texture redrawn in the concept's flat colours with its light trim lines and a drawn wave border on the skirt's band, the collar's stripes drawn along its edge, the outermost skirt layer drawn sheer, and the boots, bracelet, brooch, buttons and back bow swapped for library pieces fitted to it.

Use `-body -compact-fingers` when the target limits skin joints. Kiln keeps the thumb metacarpal and the other fingers’ proximal joints, merging each finger’s weights there. Each finger can still move as a unit. Existing joints stay intact. A standard 52-joint template with eight four-joint skirt chains drops from 84 to 64 joints. Other chains can raise the count. Verify the exported file with `kiln check dressed.glb -max-bones 64`.

For a full outfit under a 64-joint limit, use `kiln rig parts.glb -body -outfit skirt -chains hair,skirt -compact-fingers -compact-skirt -compact-hair -o dressed.glb`. The four diagonal skirt chains use 16 joints. Up to five side and back hair chains use 15 joints. With the 32-joint compact template that totals at most 63 joints. The skirt has less local motion and the cheek and crown locks have no independent chains. Each compact flag is optional. A replacement skirt uses its own fitted hem for binding. Include `generated` in the outfit to retain original clothing and its existing chains where possible.

For a moving skirt, run `kiln rig parts.glb -body -outfit skirt -chains skirt -o dressed.glb` on a humanoid with a toon skin part. When original clothing is retained, Kiln keeps its chains and fills missing sectors from the new skirt’s waist, middle and hem. Each added sector costs four joints including a thigh-following helper. Check the target’s bone budget. Bake the motion with `kiln clip run dressed.glb -o run.glb`, or use `-springs live` for a player that simulates VRMC spring bones. The fitted tiers share chains and follow the legs. They do not simulate collisions between individual folds.

A humanoid should stand in a T-, A- or I-pose with its arms clear of its body below the armpits, along +Y facing +Z with its left toward +X; `-up` and `-front` name the axes a model stands along and faces when it does not, such as `-up +z -front -y` for a Blender export, and the output is turned to the canonical frame. The fit voxelises the mesh (`-voxels` along its height), so holes, overlapping shells, stray parts and non-manifold edges do not stop it, and finds the crotch, armpits, neck, head top, shoulders, elbows, wrists, knees and ankles from its cross-sections and the paths through its limbs; an arm hanging at the side has its shoulder found at the top of the arm rather than at the armpit. The bones carry the humanoid role names `kiln retarget` maps by, from `Hips` to `RightFoot`, plus `LeftShoulder` and `RightShoulder` clavicles, which retargeting leaves at rest; the head turns about the skull base, above the jaw line, so the whole face turns with it. Clothing is not taken for limbs: an arm is followed only where it leaves the torso at the shoulder, so a wide skirt is not mistaken for one, and a skirt or dress rides `Hips`, so a raised knee passes through it rather than tearing its layers apart. `-chains hair,skirt` adds chains of three joints all round the skirt and down the hair in every eighth of the way round the head that it hangs in, so a bob's sides and back swing apart, plus one up a lock standing out from the top of the head, such as an ahoge (`Skirt<n>_0` to `_2` under `Hips`, `Hair<k>_0` to `_2` under `Head`, k counting eighths from the front toward the character's left, and `Hair9` for the lock), for `kiln clip` springs or spring tracks to swing. The face stands out of the skull as hair does and cannot be told from the locks lying against its cheeks by shape alone, so the face's eighth never gets a chain and the eighths either side of it, the locks framing the face, get theirs only when the model marks its skin, as `kiln mesh -toon` does by naming its parts `face` and `skin`; marked skin is never weighted to a hair chain, so the face turns with the head however the locks swing. Hair need hang only a little below the head's pivot for a chain once the hair at the back hangs well below it, and as far as that otherwise, so a bald head's ears and jowls get none; each skirt chain hangs from a helper joint, `Skirt<n>_root`, at its root's place, which carries the skirt's top where it blends into the chain and which no spring turns, for `kiln clip` to key as a game rig's skirt helper bones are keyed; left unkeyed, it moves with `Hips`. The `.glb` also carries them as `VRMC_springBone` springs, the one setup `kiln clip` bakes, `kiln vrm` exports and NSGo Game and VRM runtimes simulate as they load the model (see [Generating and editing clips](#generating-and-editing-clips) for how it is tuned); `-json` reports them as `springBones`, and `kiln mesh` keeps them through its edits. Each vertex is weighted to at most four bones by distance through the inside of the mesh, not through the air, so an arm resting against the body or two touching legs do not pull on each other; parts no bone passes through, such as a floating hat, are weighted by straight-line distance. A shoe or boot is rigid: below the ankle it follows the foot alone and above it the shin, blending over a short band at the ankle, so a planted foot under a bending knee keeps its sole on the ground. Where smoothing leaves hair and the skin of the nape sharing weight, the lesser share moves onto `Head`, so the hair's swing drags the neck less. A rigid part a hand holds, such as a bow or a sword fused into a generated mesh, is one the surface joins to the body only at the hand and that runs on past the hand and stands off the body, unlike a flap of a garment the hand touches, or a separate part the hand closes round that touches the body nowhere else; it is kept out of the arm's fit and bound wholly to the hand's joint, so it moves without bending, and `-json` lists each as `props`.

`-template quadruped` fits an animal standing on four legs with its head toward +Z: a spine of `Hips`, `Spine`, `Chest`, `Neck` and `Head` along the path through the body from the tail tip to the nose, a tail of `Tail1` to `Tail3`, front legs of shoulder blade, upper and lower leg, foot and toe (`FrontLeftShoulder` to `FrontLeftToe`) and hind legs of upper and lower leg, foot and toe (`HindLeftUpperLeg` to `HindLeftToe`). The legs are found standing apart on the ground and the joints placed along each leg's centre at shares of its height. The bones are named for NSGo Game's quadruped profile roles, with the tail as its `Tail` chain, so a game's quadruped bone map guesses them all; `kiln retarget` maps humanoid roles only, so it carries humanoid motion onto the spine alone, and `kiln clip` gaits need a `-map` naming legs for it.

What the mesh does not show, such as arms fused to the torso or a robe hiding the legs, is placed from body proportions with a `rig-landmark-estimated` warning; a mesh that seems to face backwards is `rig-orientation-suspect`. `-preview` renders the weights, each bone in a colour listed with the bones in `-json` and blended where bones share a vertex, so a joint that pulls on the wrong part shows; `kiln render -shading weights` draws any skinned model the same way, posed. Move joints that are off with `-landmark name=x,y,z`, in the loaded model's frame and repeatable: a humanoid's crotch or armpit refits the joints found from it, any other landmark moves only itself. A mesh that is already skinned is refused; rig its rest pose written with `kiln mesh -o <file>.obj` instead.

The output's skin is checked as `kiln check` checks any skin in a scene: vertices with no weight (`skin-vertex-unweighted`), vertices weighted to joints far apart in the hierarchy such as a hand and a foot (`skin-weight-bleed`), and joints outside the mesh they bend (`skin-joint-outside`).

### Exporting a VRM avatar

`kiln vrm` writes a rigged humanoid as a VRM 1.0 avatar for VRChat-style and VTuber apps: `VRMC_vrm` with the humanoid bone map, its expressions and meta, the rig's own `VRMC_springBone`, the springs its clips were baked with, and every material as `VRMC_materials_mtoon`, toon-shaded with a thin outline.

```sh
kiln rig girl.glb -chains hair,skirt -o out/girl-rigged.glb
kiln mesh out/girl-rigged.glb -add-shapes vrm -o out/girl-face.glb
kiln vrm out/girl-face.glb -author "Ada" -o out/girl.vrm -json
```

- The arms are turned out level and that pose baked in, as VRM asks of a humanoid's rest, the clavicles taking part of the raise; `-json` reports the angle as `turned`. Blend skinning stretches a mesh where its weights change sharply, and when more than 0.1% of the triangles stretch past three times their length, which is a torn sleeve rather than an armpit, `vrm-pose-torn` names the joint they hang on. `-pose rest` keeps the rig's own pose, with a `vrm-not-t-pose` warning when it leaves an arm more than 10 degrees off the X axis.
- Expressions bind to the targets named after VRM's presets (`blink`, `happy`, `aa`, `lookUp` ...), else to the ARKit and viseme names `-add-shapes arkit,visemes` writes; presets with neither are listed as `missing` with an `export-attribute-dropped` warning.
- `-author` is required, and the licence is VRM 1.0's, restrictive until `-avatar-permission`, `-commercial`, `-redistribute` and `-modification` widen it; a generated model's service terms go in `-other-license`.
- A model with no `Hips` to `Head` skin, such as an unrigged or quadruped one, is refused with `vrm-unsupported`. There are no eye, jaw or finger bones, so gaze is by expression.

### Retargeting clips

`kiln retarget` carries the clips of one humanoid model onto another rig and writes them into a copy of the target as named glTF animations, so a `gltfClip` plays them there:

```sh
kiln retarget -from knight.gltf -clip Walk -to human.glb -o human-walk.glb
```

Bones pair up by humanoid role (`Hips`, `Spine`, `LeftUpperArm` and so on), guessed from Mixamo names (`mixamorig:LeftArm`, `mixamorig:LeftUpLeg`), game-style ones (`pelvis`, `thigh_l`, `shin_l`, `forearm_r`, as in `kiln init -template skinned`) or side-suffixed ones (`Hand.R`), or read from a `boneMap` file passed with `-map` for the target and `-from-map` for the source. Each target bone turns as its source bone turns, after a rest correction that points it where the source bone points at rest, so a T-pose rig takes an A-pose rig's motion and the arms come down. When both rigs map `Hips`, the hips also travel as the source's do, scaled by the ratio of rest hip heights; without it, as on an upper-body rig, the other roles still carry over with no root motion. Target bones without a role keep their rest pose. A rig's bones are the joints of all its skins, so a body and garments sharing joints retarget as one; two skins giving one bone name to different nodes, or a bone map naming one bone for two roles, is an error. Both rigs are taken to stand on Y = 0 facing the same way. A target role the source does not map is a `retarget-unmapped` warning; source bones a clip moves that map to no role, or to one the target lacks, are listed in `dropped` and a `retarget-dropped-channel` warning, since their motion is lost; and a clip of the same name already in the target is replaced.

glTF clip events keep their original times, payloads and data. Animated shapes match by exact target name, independent of slot order. When several animated source nodes share a shape, only a unique node-name match resolves it. Unnamed, ambiguous and unmatched shapes keep the destination defaults. Each clip's JSON report includes nonzero `events` and `morphTargets` counts.

A Biovision `.bvh` motion capture is a source too, carried over as one clip named by `-clip` or else the file's stem:

```sh
kiln retarget -from capture.bvh -clip walk -to rig.glb -o rig.glb
```

Its skeleton rests unturned at its offsets, usually a T-pose, with its lowest joint or end site on Y = 0, so the hip height ratio also converts the capture's units; rotation channels compose in their listed order and position channels set a joint's translation, as Blender reads them.

### Generating and editing clips

`kiln clip` writes a walk, run, idle, attack or jump into a humanoid rig as a named glTF animation, or edits one of its clips, so walks and mocap need no hand keying:

```sh
kiln clip walk rig.glb -o rig.glb
kiln clip run rig.glb -o rig.glb -in-place -name run_in_place
kiln clip attack rig.glb -side left -o rig.glb
kiln clip mirror rig.glb -clip walk -name walk_mirrored -o rig.glb
kiln clip join rig.glb -clip walk -next run_in_place -blend 0.2 -name walk_to_run -o rig.glb
```

Use `-travel-speed 1.45` instead of `-stride` to match 1.45 metres per second. Kiln chooses a cadence unless you supply `-cadence`, rounds the cycle to whole frames and adjusts stride to keep the requested speed. With `-in-place`, move the character at that speed in the game.

For a travelling walk or run on a smooth ramp, use `kiln clip walk rig.glb -ground-scene route.scene.yaml -ground ramp -cycles 3 -o uphill.glb`. Align the mesh at rest with the rig's origin and +Z travel direction. Extend it past both ends of the route to support the entire stride. Kiln samples the topmost surface beneath the hips and each foot, tilts each sole along and across the route and preserves heel strike and toe-off. Missing samples or a route that would lift an ankle above the hip stop the bake. Both terrain modes exclude `-in-place`. Check the result in the same scene with `check -anim-contacts -anim-ground ramp`.

For a straight flight of level treads, use `kiln clip walk rig.glb -ground-scene route.scene.yaml -ground flight -stairs -stride 0.8 -cycles 2 -o climb.glb`. Use one mesh for the flight. Set the stride to twice the tread depth for one step per tread. Kiln shifts each landing by up to 24% of the stride to fit the shoe, plans swing clearance over the risers and interpolates hip height between supports. Leave room for the trailing foot at the start and the next landing at the end. If no tread fits, adjust the route or stride. Check the baked mesh, especially for soft shoes or heavily blended ankle weights.

For a moving deck, use `kiln clip walk rig.glb -ground-scene ferry.scene.yaml -ground deck -platform-anim ferry.cutscene.yaml -o ride.glb`. The timeline must cover the gait, including its last key. Keep the deck visible and rigid. It may translate, turn or tilt, including through a parent, while the rig walks or runs over the rest surface. Stride and speed are relative to the deck. Play the baked character at the world origin alongside the deck animation. Parenting it to the moving deck would apply the motion twice.

An explicit bone map takes priority over VRM 1.0 humanoid roles. Without a map, Kiln infers missing roles from joint names. Bones pair up by humanoid role as for `kiln retarget`. A gait needs `Hips` and each leg's `UpperLeg`, `LowerLeg` and `Foot`, and turns the spine, chest, neck, head and arms where the rig has them; the rig faces +Z with its left on +X and stands on Y = 0. Two-bone IK rolls each foot over its contact: it lands on its heel pitched toe up, rolls flat, and peels off its toe at a `-foot-roll` pitch, every point of its sole touching down where it lies with the foot flat, so the foot neither slides nor dips below the ground; then its lift peaks early in the swing, as the heel kicks up, and it reaches its next heel strike. The sole is the lower outline of the skin weighted to the foot, and the roll is held to lifting the heel or toe a person's 0.12 leg lengths, so an oversized boot rolls less. `-flat-feet` instead holds the ankle still with the foot at its rest orientation for the whole contact, as clips before the roll did. while the hips carry the body a stride per cycle, bob, sway and turn, the chest counters them and the arms swing opposite the legs; `-in-place` holds the hips over the origin and lets the planted feet slide back, for sprites and engines that move the character. `-stride`, `-cadence`, `-step-height`, `-bounce` and `-arm-swing` default to values scaled by leg length, the hips sit as low as the longest reach needs so the knees never lock, and a stride the legs cannot reach is an error. An arm held out more than 55 degrees from hanging, as in a T-pose, is lowered first. A cycle starts at the left foot's contact and is rounded to whole frames of `-fps`, so its last pose is its first one stride on; `-cycles` repeats it. An idle holds both feet down through two breaths and one weight shift over `-duration`. An attack swings the `-side` arm out and back at shoulder height behind a turned chest, sweeps it forward and across into the hit as the weight drives forward, and settles back to standing with the feet planted; a jump crouches, pushes off on its toes, flies a ballistic arc under 9.81 m/s² for whole frames that reach `-height` and land `-distance` ahead (`-in-place` jumps straight up), and absorbs the landing, on both feet or, with `-land one`, on the `-side` foot first and the other a few frames later. `-intensity` scales how far either moves from standing, and their `-duration` defaults scale with leg length. Both write clip events into the animation's `extras`, which NSGo Game's `anim3d.ClipFromGLTF` attaches to the clip: `hit` with the side as payload, and `takeoff` and `land`, each on a frame; a one-footed `land` names its foot. Walks and runs emit `footstep` on the first grounded frame of each step with `left` or `right` as payload. The first left strike belongs to frame zero and the closing frame does not repeat it. The report gives the clip's `duration`, the parameters used, its `events`, `hipDrop` and `plantError`, the largest distance between a planted foot's contact and its plant point.

A cutscene plays the clip with `gltfClip: walk` on the model's object for the reported duration, so `check -anim -anim-contacts` verifies it and `export -anim` and `sprite -anim` bake it. The ankles hold still to float precision; skin blended between foot and shin, as a sculpt's `skinBlend` makes it, still lets planted vertices shift a millimetre or two as the shin turns.

On stairs, slopes and bridges, use `kiln check level.scene.yaml -anim walk.cutscene.yaml -anim-contacts -anim-ground deck`. The named object must draw the same stationary mesh for the entire clip. Kiln compares each vertex to the highest triangle directly under its XZ coordinates, measures penetration vertically and tracks horizontal drift. Holes and points outside the mesh have no support. For stacked levels select a separate mesh for the walked surface. For a rigid moving support, replace `-anim-ground deck` with `-anim-platform deck`. Kiln measures sliding and penetration in the platform's rest frame and reports penetration points in world space. Omitting both flags keeps the infinite plane at `y = 0`.

`mirror` reflects every bone's turn through the YZ plane onto its counterpart, paired by role and then by side markers in bone names (`Left`/`Right`, `_l`/`_r`, `.L`/`.R`), so it needs a rig symmetric about X = 0. `reverse` plays a clip backwards, `retime` changes its `-speed` and keeps its `-trim start,end` span, and `loop` eases the last `-blend` seconds into the first pose, keeping the hips' travel as root motion when they move more than a quarter of their height. An edit replaces the clip named `-name`, by default the one it edits. `retime` preserves STEP holds, LINEAR turns and cubic tangents at the new speed. Trimming a cubic position, scale or weight curve keeps the value and slope at each cut. A cut between cubic rotation keys uses samples at `-fps` because inserting a normalized quaternion would change the curve. Spring poses and expression overrides also use samples. It keeps the clip's events: a mirror swaps the side a name, payload or data string names (`left`/`right`, `l`/`r` as a whole word, as in `hit_l` or `footL`), a reverse moves each to the length minus its time, a retime keeps those in its trimmed span at their new times, and a loop those within the clip.

`join` crossfades two clips on the same rig, naming the result `first_second` unless you supply `-name`. The overlap defaults to a quarter of the shorter clip. Set `-blend` in seconds to cover at least two frame intervals at `-fps` and at most the shorter clip. The second skeleton starts at the first duration minus the overlap. Kiln aligns the horizontal positions of the hips at the midpoint (use `-map` if it cannot identify `Hips`), preserves vertical motion and eases each joint between poses. Both event tracks survive the overlap, including simultaneous events. Use `-anchor auto` to detect a single shared support foot. Kiln samples the first and last 80 ms of the overlap on the outgoing and incoming clips respectively, capped at half the overlap. Each ankle must stay within 3.5% of the rest hip-to-ankle height of its rest elevation and move at most 2.5% of that height to qualify. If both or neither qualify, or a leg chain is incomplete, the join uses hips. The JSON edit report names the selected anchor. This assumes upright rigs with a standing rest pose and motion recorded relative to a level floor.

To find a better phase, add `-match 0.6` to search the first 0.6 seconds of the incoming clip. Kiln compares joint positions, rotations and motion at five points across the overlap for each candidate at the output frame rate, including the search boundary. The earliest equal match wins. The JSON edit report includes `nextStart` for a nonzero cut. Earlier keys and events are trimmed, an event on the cut is kept, and the remaining events shift with the clip. Leave the flag off to keep the entire incoming clip. With `-anchor auto`, support detection runs after matching.

When one foot stays planted across the transition, pass `-anchor left` or `-anchor right` to match that foot at the two ends of the overlap instead of matching hips. The support foot follows the path between those contacts and the other leg uses two-bone IK to step into the new stance. This takes a mapped support foot and an opposite leg chain. Check the result with `kiln check -anim-contacts` when strides differ.

Every clip operation simulates a rig's hair and skirt chains over the clip and keys their swing into it (`-springs bake`, the default), so a clip plays with secondary motion wherever a `gltfClip` plays it; `kiln clip springs rig.glb -clip walk` bakes them into a clip already there, such as a retargeted one. The setup is the rig's `VRMC_springBone`, which `kiln rig -chains` fits and `kiln vrm` exports, and NSGo Game simulates as kiln does, so its clips and the live springs swing alike; other VRM runtimes integrate the same settings their own way, so the avatar's hair and skirt may swing differently there. A rig with chains but no setup keeps its chains still with a warning to rig it again, and one whose setup an older `kiln rig` wrote, which the setup's `extras.kilnSprings` version tells, is baked with that setup and a warning; `kiln character` rigs a work dir again when the version changes. Hair is softer than a skirt, so it swings further, and damped more, so it settles sooner, each stiffer at the root than the tip and scaled to the character's height, the skirt held off capsules on the thighs, shins and pelvis and the hair off a sphere on the skull and capsules on the neck and chest, each as thick as the skin around its bone but clear of every chain at rest, so a still pose stays still. Each skirt chain's helper also turns by a share of the thighs' forward or backward swing, so a raised knee lifts the skirt rather than passing straight through it; a chain in front takes half of a forward swing, one at the side a quarter and one behind none, the other way round for a backward swing, each thigh's more on its own side, and no chain turns far from its neighbours, so the layers between them do not shear; a larger share would clear the knees further but fan a layered skirt's frills apart, and each chain's swing is blended with its neighbours', so the skirt and the hair move as one piece rather than scissoring. A rig with no helpers, rigged before they were added, has its chains' roots turned instead, which only an engine whose springs pull toward the animated pose, as NSGo Game's do, keeps. A walk, run, idle or loop is a cycle (`-spring-loop` overrides the guess): it is simulated in the frame travelling with the hips, so a steady speed drags nothing behind, and played over until its springs repeat, so its last pose is still its first; an attack or jump settles from its first pose. `-springs live` keys only the helpers' share of the thighs and leaves the swing to an engine running the written `VRMC_springBone`, such as a VRM runtime or an NSGo Game graph's `springBones` modifier with `fromGLTF: true`; a baked clip already holds the swing, so play it without running the springs too, or they swing it twice. `-springs off` keys none of it. The report's `springs` gives the chains and colliders, the warm-up simulated, the loop `seam` left before it was closed and the largest `swing`.

### Animation graphs

An NSGo Game animation graph (`*.animgraph.yaml`: layers of state machines, blend spaces, one-shots and masks over a model's clips) is what a game plays at run time. `kiln check hero.animgraph.yaml` validates it with NSGo Game's own loader, as `game check` does: the schema, then every clip, mask bone, parameter, condition and modifier against the model `model` names, from the graph's directory or a directory above it such as the project root. Findings are on their lines (`anim-parse`); a model that cannot be found is `missing-asset`.

`kiln clip graph` plays a graph on a rig and bakes its joint poses, blended morph weights and machine events into a named clip, so the usual cutscene tools preview a state or a blend space before the game runs:

```sh
kiln clip graph rig.glb -graph hero.animgraph.yaml -set speed=0:6 -duration 4 -name sweep -o rig.glb
kiln clip graph rig.glb -graph hero.animgraph.yaml -state jump -duration 1 -o rig.glb
```

A single full-weight, unmasked clip without transitions, time scaling nodes or time seeking keeps authored curves at a constant positive state speed. STEP holds can repeat across loops. LINEAR and CUBICSPLINE channels fall back to samples when the edit crosses a loop seam, except for a cubic that ends exactly on a matching loop endpoint. Very short loops also fall back to sampling if expanding a STEP channel would exceed 16,777,216 scalar values.

Each machine layer starts at its entry, or at `-state` in every layer that has it. `-set` gives a parameter a number, a `from:to` ramp over `-duration` (a sweep across a blend space), `true` or `false`, or for a trigger the second it fires; transitions then follow as in the game, and the report lists the states each layer played. The clip and JSON report preserve each event the state machines fire, including its payload and data, at the output frame that received it. Simultaneous events retain layer order. Modifiers (look-at, IK, foot placement, spring bones) need the game's targets and rays, so they are not applied. A cutscene's `gltfClip: sweep` plays the clip, so `frames` renders it and `check -anim -anim-contacts` reports feet that slide at the blend weights where the walk and run do not line up.

### Composition order

Every frame starts from the rest pose the scene file gives, so a frame never depends on the frames before it, and `-only` or `-range` render the same pixels as the whole clip. At each t the timeline player sets the actor tracks, then the animation tracks, then the activation tracks; it then solves the ik tracks in file order, turning the upper and lower joints from wherever the other tracks left them, and last places the cutscene camera. A rotation is Rz·Ry·Rx of `rotX`, `rotY` and `rotZ`, as in the scene file; a property no track keys keeps its rest value. To orbit a camera, turn an empty parent of it, or use a camera track's `orbit`.

## Sculpt files

A sculpt file (`*.sculpt.yaml`) is kiln's own format, not an NSGo Game file: `kiln sculpt` blends signed-distance primitives into one smooth organic surface and writes it as a watertight `.glb`, `.obj` or `.stl` mesh, which a scene file can then load with `model:`. `kiln init -template sculpt` writes a starting creature.

<!-- kiln: blob.sculpt.yaml -->
```yaml
version: 1
name: blob
resolution: 48
smoothness: 0.08
mirror: x
color: '#6e8c78'
primitives:
  - shape: ellipsoid
    pos: [0, 0.5, 0]
    radii: [0.3, 0.4, 0.25]
  - shape: capsule
    a: [0.2, 0.6, 0]
    b: [0.45, 0.35, 0.05]
    radius: 0.07
    radiusB: 0.05
  - shape: torus
    pos: [0, 0.95, 0]
    radius: 0.12
    tubeRadius: 0.03
    rot: [0.3, 0, 0]
    k: 0.04
  - shape: sphere
    op: subtract
    pos: [0.09, 0.7, 0.23]
    radius: 0.04
    k: 0.02
```

Lengths are metres, +Y is up, and positions are in the mesh's own space.

| Key | Meaning |
| --- | --- |
| `version` | Required; `1`. |
| `name` | The mesh and object name; the file name without `.sculpt.yaml` when absent. |
| `resolution` | Voxels along the longest side of the sampled box, 12 to 1024, 48 when absent; `-resolution` overrides it. Detail smaller than about two voxels is lost, and `kiln sculpt` warns `sculpt-thin-feature` about every primitive that thin. Only the parts of the box the surface can pass through are sampled, so time and memory grow with the surface's area rather than the box's volume: the surface has about four times as many triangles each time the resolution doubles. `triangles` decimates only after the whole surface is extracted, so it bounds the file written, not the time or memory: `kiln sculpt` peaks at about 1 GB per million sampled triangles (`-json` reports them as `sampledTriangles`), and a resolution whose surface would sample more than 8 million is an error on this line naming a resolution that fits. A sphere filling its box samples about 7 million at 1024; a busier surface reaches the limit at a lower resolution. |
| `triangles` | Optional triangle budget: `kiln sculpt` decimates the extracted surface to this many triangles with QEM, which keeps the most triangles where the surface curves most, before the colours, materials and bone weights are evaluated on the final vertices. `-target-tris` overrides it and `-decimate` replaces it. |
| `smoothness` | The blend radius k in metres every primitive uses unless it sets its own `k`; 0 (the default) joins shapes with hard edges. |
| `colorBlend` | The radius in metres over which colours and materials blend between primitives, independent of their `k`, for every primitive that sets no `colorBlend` of its own; 0 gives crisp colour edges. When absent, each primitive's colour blends over its `k`. It moves no surface and changes no bone weight. |
| `mirror` | `x`, `y` or `z`: every primitive also exists reflected across the plane through the origin normal to that axis, and the mesh comes out exactly symmetric. |
| `color`, `roughness`, `metallic` | The document's material, which primitives without a `material` use: an sRGB `'#rrggbb'` (light grey when absent), and 0 to 1 (0.55 and 0 when absent). |
| `aoRadius`, `aoStrength`, `aoDarken`, `curvatureRoughness` | Optional SDF ambient-occlusion and ORM bake controls: `aoRadius` (positive metres, automatic when absent), `aoStrength` (0 to 1, 1 when absent), `aoDarken` (0 to 1, darkens baked base colour in occluded crevices), and `curvatureRoughness` (−1 to 1, shifts baked roughness by SDF curvature — positive makes convex edges smoother and concave crevices rougher). Setting `aoRadius`, `aoStrength` or `aoDarken` enables `-ao-map auto`; setting `curvatureRoughness` enables `-orm-map auto`. |
| `materials` | Optional named materials, each a `name` and its own `color`, `roughness`, `metallic`, `aoDarken` and `curvatureRoughness`; a key it leaves out falls back to the document's. The name `default` is reserved for the document's material. |
| `bones` | Optional skeleton, each bone a `name`, a `head` and a `tail` (where the joint sits and where the bone points), a `parent` naming a bone listed before it (a root without), a `frame` whose coordinates `head` and `tail` are written in (sculpt space without), and an `orient`. At most 128 bones; see [Rigging a sculpt](#rigging-a-sculpt). |
| `skinBlend` | The radius in metres over which bone weights blend between primitives, independent of their `k`; the larger of `smoothness` and two voxels when absent. |
| `groups` | Optional blend groups, each a `name`, an `op` (`union`, the default, `subtract` or `intersect`), a `k` (the document's `smoothness` when absent) and a `colorBlend`, which say how the group as a whole joins the sculpt, a `frame` for the members that set none, and a `detail` that moves its whole surface ([Surface detail](#surface-detail)); primitives join one with `group`. A union group can instead be a surface of its own with `surface: separate` (`fused`, the default, folds it into the sculpt's surface), as one shell of the whole group or, with `shells: member`, one shell per member, sampled at its own `resolution` (12 to 1024, the document's when absent) and smoothed by its own `smooth` (0 to 50 Taubin iterations, 0 when absent), and with `blend: true` joining the body with the fused group's fillet. At most 256; see [Blend groups](#blend-groups) and [Separate shells](#separate-shells). |
| `frames` | Optional local coordinate systems, each a `name`, a `parent` naming a frame listed before it, a `pos`, a `rot` and a uniform `scale`, that primitives, groups and bones are written in with `frame`. At most 256; see [Frames and poses](#frames-and-poses). |
| `poses` | Optional named poses, each a map of frame names to the `rot` and `pos` that replace the frame's own while `kiln sculpt -pose <name>` builds the mesh. |
| `shapes` | Optional shape keys, each a named change to frames and primitives that the `.glb` carries as a morph target. At most 64; see [Shape keys](#shape-keys). |
| `profiles` | Optional named tube profiles, each a `name` and any of `radius`, `width`, `twist`, `section` and `edge`, that a tube written with `from` takes with `profile`; one named `leaf`, `quill`, `horn` or `blade` replaces the built-in profile of that name. At most 256; see [Tubes and ribbons](#tubes-and-ribbons). |
| `detail` | Optional document-level surface detail layers (at most 4) that move the whole sculpt's folded surface in sculpt space; see [Surface detail](#surface-detail). |
| `primitives` | The shapes, combined in order into one solid. |

Each primitive has a `shape` and the keys that shape reads:

| `shape` | Keys |
| --- | --- |
| `sphere` | `pos`, `radius` |
| `ellipsoid` | `pos`, `radii` (half-axes along x, y and z) |
| `capsule` | `a` and `b` (the segment's ends), `radius` at `a`, and `radiusB` at `b` for a tapered capsule (`radius` when absent) |
| `box` | `pos`, `size` (full dimensions), `round` (the bevel radius added around it, 0 when absent) |
| `torus` | `pos`, `radius` (centre of the tube, in the XZ plane before any `rot`), `tubeRadius` |
| `tube` | `points`, 2 to 256, each a `pos` the centre line passes through, a `radius`, a `width` (0 when absent), a `twist` in radians (0 when absent) and an optional `frame` the point is written in; or instead `from`, then `to` or `dir` and `length`, with `radius`, `width` and `twist` as numbers or `[t, value]` keys, `bend`, `segments` and `profile`; `section`, `edge`, `up` and `closed` are optional; see [Tubes and ribbons](#tubes-and-ribbons) |

- `name` is an optional identifier for the primitive, made of letters, digits, `_`, `.` and `-` and unique in the file. Diagnostics and `-json` print it after the primitive's path, `primitives[3](wing.l)`, and a repeat's copy j is `name#j`, `primitives[3]#2(wing.l#2)`; a diagnostic's `field` stays the bare path. A primitive without a name is labelled in diagnostics and `-preview-by` legends by its group's name, else its frame's, and its shape, `primitives[2](crest.ellipsoid)`, `primitives[4](head.sphere)` or `primitives[0](sphere)` (characters a name cannot hold become `_`), so a message still says what it is about; `-json`'s `field` keys print only real names.
- `op` is `union` (the default), `subtract`, `intersect` or `paint`. The primitives fold into the solid in file order, so the first must be a union: it starts the solid, and kiln refuses a first `subtract`, `intersect` or `paint`. A `paint` colours the surface inside its shape without moving it; see [Paint](#paint).
- `k` blends this primitive into the solid over k metres instead of `smoothness`. A smooth union also swells the surface by up to k/4 where shapes meet, and a smooth subtract rounds the cut's rim.
- `sharp: true` keeps the primitive's creases and corners crisp. It does not change `k`, so a crisp join needs `k: 0` on the primitive; see [Crisp edges](#crisp-edges).
- `sharpWith: [names]` joins the primitive with a hard, crisp seam to the primitives it names, written before it in the same blend group or both outside groups, while its other joins keep its `k`; see [Crisp edges](#crisp-edges).
- `colorBlend` blends this primitive's colour and material into the solid over that many metres instead of the document's `colorBlend`, or its `k` when neither is set. Like `k` for the shape, it sets the band of this primitive's colour edge against the primitives before it, so the edge between two primitives follows the later one's `colorBlend`. The first primitive's has no edge to apply to, and neither has a subtract or intersect that does not paint, so `kiln sculpt` warns `sculpt-color-blend-ignored` about either; to make every edge around a body crisp, set the document's `colorBlend` or the one on each primitive that meets it.
- `rot: [x, y, z]` turns the primitive by these angles in radians about the X, Y and Z axes, applied in that order about fixed axes (Rz·Ry·Rx), the way a scene object's `rotX`, `rotY` and `rotZ` turn it. An ellipsoid, box or torus turns about its `pos`, a capsule about the midpoint of `a` and `b` and a tube about the centroid of its points, its `up` turning with them; a sphere is the same whatever its `rot`, and accepts the key so a shape can change without dropping it. A rotation keeps every distance, so a rotated primitive blends, cuts, paints and weighs bones exactly as an unrotated one does, and the sampled box grows to hold its rotated extents.
- `mirror: false` keeps one primitive off the document's mirror. A primitive and its reflection join with a hard union, so a shape centred on the plane keeps its size. The reflection is reflected with its rotation, so across `mirror: x` its angles about Y and Z change sign: an arm tilted up and forward on one side is tilted up and forward on the other. So a primitive centred on the plane and turned about either other axis (Y or Z for `mirror: x`) joins its reflection as a cross of two copies tilted opposite ways; give a centred head, beak or tail that tilts sideways or turns `mirror: false`. A turn about the mirror axis alone, such as a nod about X for `mirror: x`, keeps a centred primitive whole.
- `material` names one of `materials` for this primitive (or `default`, the document's material, the same as leaving it out), and `color` overrides the colour of its material for this primitive alone. A subtract or intersect paints the surface it cuts only when it sets one of them; without, the cut keeps the colour of what it cuts into.
- `group` names the blend group the primitive folds into: its `op` and `k` then blend it with the group's members before it, and the group's own `op` and `k` blend the group into the sculpt.
- `snap` places the primitive at a set distance from the solid the primitives before it built; see [Snapping to the surface](#snapping-to-the-surface).
- `frame` names the frame the primitive is written in, so its positions, directions and lengths are that frame's, its group's `frame` when absent, and sculpt space without either; see [Frames and poses](#frames-and-poses).
- `detail` moves the primitive's surface by noise or stripes, the small forms a smooth blend lacks; see [Surface detail](#surface-detail).
- `bone` names the bone the primitive's surface follows, and `mirrorBone`, on a mirrored primitive only, the bone its reflection follows (`bone` when absent), such as `arm.L` and `arm.R`.

Colours blend across each primitive's `colorBlend`, which is its `k` unless the file sets one: where a primitive meets the primitives before it their colours mix over its band, and away from any blend each primitive keeps its own. So an edge follows the later primitive's `colorBlend`, and the first primitive's changes nothing. A `colorBlend` narrower than `k` keeps a smooth shape join with a crisp colour edge, for markings, beaks, eyes, stripes and spots, and a wider one spreads a soft gradient over a hard join, for blush or dusting; it changes neither the surface nor the bone weights. When the primitives' colours differ, the mesh carries them as per-vertex colours (glTF `COLOR_0`) and every material's base colour is white, since glTF multiplies the two. A vertex colour is the field's colour at the vertex, and a triangle interpolates its corners' colours, so a colour edge is only as sharp as the triangles it crosses: after `triangles` or `-decimate` leaves large triangles, it smears across them. With `-color-texture` and a size, a power of two from 64 to 4096, the colours are baked instead into one base-colour texture every material samples, over UVs unwrapped before the mesh is split by material, and the `.glb` carries no `COLOR_0`. Each texel takes the colour the field gives at its own point on the final surface, so a colour edge in the texture is as crisp as `colorBlend` and the texel size allow wherever the vertices fell; a crisp colour edge on a decimated sculpt needs `-color-texture`. When the primitives use more than one material, each triangle goes to the material that owns most of the surface at its centre over the same `colorBlend` weights, so the roughness and metallic change along triangle edges in the middle of the band whatever the texture, and the `.glb` holds one primitive per material, in the order of `materials` after the document's own, named `<name>_<material>`. Materials that draw alike once their maps are baked into the shared atlas, as every material does when the colour, ORM and normal maps all bake, share one primitive, named after the first of them, or `<name>` when all of them merge, so a fully baked sculpt costs one draw call. Colours and materials are evaluated after `-smooth`, `-decimate` and the other modifiers, on the final vertices, and `-json` reports `materials` (each with its triangle count) and `vertexColors`, and, with a texture, `colorTexture` with its `size`, the `coverage` of its texels by triangles and `sampling: field`. The UV charts are packed to fill that texture with 8 texels between them, so every chart keeps texels of its own; when the charts do not fit the size, `kiln sculpt` reports a `sculpt-color-texture-size` error and writes nothing, and `auto` tries 1024 and 2048 before it gives up. When every primitive has the same colour there is nothing to bake: a size still unwraps the UVs, and `kiln sculpt` reports a `sculpt-color-texture-skipped` info. An `.obj` or `.stl` keeps neither and is written as one watertight mesh, which `kiln sculpt` reports as an `export-attribute-dropped` warning.

<!-- kiln: beetle.sculpt.yaml -->
```yaml
version: 1
name: beetle
resolution: 32
smoothness: 0.1
mirror: x
color: '#e0b090'
roughness: 0.6
materials:
  - name: shell
    color: '#2b2b30'
    roughness: 0.25
    metallic: 0.6
  - name: skin
primitives:
  - shape: sphere
    pos: [0, 0.35, 0.45]
    radius: 0.25
    material: skin
  - shape: ellipsoid
    pos: [0, 0.35, -0.1]
    radii: [0.35, 0.28, 0.45]
    material: shell
  - shape: capsule
    a: [0.3, 0.25, 0]
    b: [0.6, 0, 0]
    radius: 0.06
    color: '#c03020'
```

The head and shell blend from skin to dark shell across the 0.1 m band, and the legs are red in the document's material, so the `.glb` has three primitives: `beetle_default` (the legs), `beetle_shell` and `beetle_skin`.

A bird's head joins its beak and eyes over smooth 4 cm unions, while `colorBlend: 0` keeps every colour edge crisp and the beak's own 3 mm softens its base a little:

<!-- kiln: chick.sculpt.yaml flags=-color-texture,512,-target-tris,4000 -->
```yaml
version: 1
name: chick
resolution: 96
smoothness: 0.04
colorBlend: 0
mirror: x
color: '#f2efe6'
primitives:
  - shape: sphere
    pos: [0, 0.3, 0]
    radius: 0.2
  - shape: tube
    color: '#e8a020'
    colorBlend: 0.003
    points:
      - pos: [0, 0.3, 0.15]
        radius: 0.05
      - pos: [0, 0.27, 0.32]
        radius: 0.01
  - shape: sphere
    pos: [0.08, 0.37, 0.15]
    radius: 0.04
    color: '#101010'
```

Decimated to 4,000 triangles, its vertex colours would smear the beak's yellow and the eyes' black over the triangles around them; the 512-texel texture keeps the edges where the field puts them.

### Crisp edges

Surface Nets puts one vertex in every voxel the surface crosses and pulls it toward the nearest surface, and each vertex gets one smooth normal, so even where the field is crisp, at a `k: 0` join, a `round: 0` box or a hard cut, edges come out slightly chamfered and shade as if rounded; `-smooth` then rounds them further. `sharp: true` on a primitive keeps the creases and corners the field gives it:

<!-- kiln: plate.sculpt.yaml -->
```yaml
version: 1
name: plate
resolution: 64
smoothness: 0.02
primitives:
  - shape: box
    size: [0.4, 0.05, 0.3]
    round: 0.003
    sharp: true
  - shape: capsule
    op: subtract
    a: [0.1, -0.1, 0]
    b: [0.1, 0.1, 0]
    radius: 0.04
    k: 0
    sharp: true
```

- `sharp` does not change `k`: a sharp primitive joins the solid over its own `k`, or the document's `smoothness` when it sets none, so the hole above sets `k: 0` and its rims stay crisp although the document's `smoothness` is 0.02. A sharp primitive with a `k` above 0 has a smooth join, which `sharp` leaves smooth, and a later primitive joins it over its own `k`, so a smooth primitive that meets a sharp one rounds that join.
- A box keeps `round` as its edge radius. `round: 0` is a knife edge. A `round` narrower than a voxel, such as the 3 mm above at this resolution, is too narrow for the grid to hold as a bevel: the vertex on such an edge goes onto the round where the faces' planes would meet, within a tenth of a voxel of the surface, so the edge comes out as a crisp crease on the bevel rather than a bevel, and never as a knife edge standing proud of it. A `round` wider than about two voxels is a rounded edge rather than a crease, and one in between may come out either way.
- Only the cells within 1.5 voxels of the primitive's own surface change, so a file without `sharp` gives the same mesh as before. In those cells the vertex goes where the surface's tangent planes meet (dual contouring): on the crease, or on the corner where three faces meet. Its normals then split along every edge whose two faces meet at more than 30 degrees, one normal per side, so a crease shades as a crease. Flat and smoothly curved parts of a sharp primitive come out as without it.
- `-smooth` keeps the creases and corners where they are and smooths around them, and decimation (`triangles`, `-target-tris`, `-lods`) keeps the split normals as seams. Splitting copies the vertices along each crease, so the mesh is closed once welded by position, which is how `topology` in `-json` counts it; an `.obj` lists the copies as separate `v` lines.
- A sharp primitive in a `surface: separate` group keeps its creases on its own shell: the shell's grid places those vertices at its own voxel, the group's `smooth` keeps them as `-smooth` does, and only the shell's own members crease it, so a sharp primitive of the main solid or of another shell never changes it. `featureVertices` counts every surface, a reflected shell's mirror image included.
- `-json` reports `featureVertices`: how many vertices came out on a crease or corner, before decimation. When none near a sharp primitive did, `kiln sculpt` reports `sculpt-sharp-unused` on its `sharp` line: it joins the solid with a `k` above 0, its surface meets nothing at an angle and has no edge the resolution resolves, a later primitive or group with a `k` above 0 rounds it, or a box `round` wider than about two voxels makes its edges round.
- Quads near a crease split along the diagonal that turns no triangle against the surface, and a crease vertex slides along the crease to stay in its own voxel, so a hard cut such as the hole above folds no triangle over. The grid still decides what a sculpt can hold. A blade or slot thinner than a voxel needs a higher resolution, as `sculpt-thin-feature` warns, and a corner or tip that pokes less than a voxel past the samples around it is cut off. Where two creases pass within a voxel of each other, or a crease turns within one, a triangle can still fold over; a higher resolution separates them.
- A `paint` refuses `sharp`, since it never moves the surface.
- A lens tube with `edge: 0` has a knife rim, which `sharp: true` keeps as a crease along the whole rim, as it does a box's edges at `round: 0`.

`k: 0` with `sharp` hardens every join the primitive makes. To harden only some, name them in `sharpWith`: the primitive joins the solid over its `k` as usual, except that the radius fades to 0 where the solid it joins is the surface of one it names, over a band of `k` beside it, and only the cells within 1.5 voxels of both its surface and theirs are creased, so its own edges and its other joins stay as they were (add `sharp: true` to crease its own edges as well). Here a bolt head sits on a plate with a crisp seam, while its join with the boss beside it stays a smooth fillet:

<!-- kiln: bolt.sculpt.yaml -->
```yaml
version: 1
name: bolt
resolution: 96
smoothness: 0.02
primitives:
  - name: plate
    shape: box
    size: [0.4, 0.04, 0.3]
  - name: boss
    shape: capsule
    a: [0.1, 0.02, -0.1]
    b: [0.1, 0.02, 0.1]
    radius: 0.03
    k: 0
  - shape: box
    pos: [0.05, 0.035, 0]
    size: [0.08, 0.03, 0.08]
    round: 0.004
    sharpWith: [plate]
```

- A name names every copy of a repeated primitive. The primitive it names must be written before it, since a primitive joins only the solid the primitives before it built, so the seam is set on the later of the two; and in the same fold, both outside groups or both in one group, since a group joins the sculpt as a whole over the group's own `k`.
- `snap`, `kiln compare` and `kiln fit` read the seam as the mesh has it. When no vertex along the seam comes out on a crease, `kiln sculpt` reports `sculpt-sharp-unused` on the `sharpWith` line.

`apps/kiln/examples/sculpt/hard-surface.sculpt.yaml` builds a machined bracket this way.

### Paint

A primitive with `op: paint` colours the surface inside its shape and changes nothing else: it never enters the distance fold, so a file with paints gives exactly the same vertices and triangles as without them. Use it for markings, blush, breeding plumage, countershading, stripes and dirt, where adding a colour shape that sits inside the body would swell the surface wherever it comes within its `k`. Here the breast and a mirrored cheek patch are painted onto the body without a bump:

<!-- kiln: robin.sculpt.yaml -->
```yaml
version: 1
name: robin
resolution: 48
smoothness: 0.05
mirror: x
color: '#7a6250'
primitives:
  - shape: ellipsoid
    pos: [0, 0.35, 0]
    radii: [0.2, 0.2, 0.26]
    mirror: false
  - shape: sphere
    pos: [0, 0.6, 0.16]
    radius: 0.13
    mirror: false
  - shape: ellipsoid
    op: paint
    pos: [0, 0.4, 0.2]
    radii: [0.16, 0.18, 0.1]
    mirror: false
    colorBlend: 0.04
    color: '#d8602a'
  - shape: sphere
    op: paint
    pos: [0.1, 0.6, 0.24]
    radius: 0.04
    colorBlend: 0.02
    color: '#f0e0d0'
```

- A paint takes any shape, with `rot`, `mirror` and a tube's points as usual, and must set `color` or `material` (or both). It may set `colorBlend` and `bone`; `k` and `group` are errors, since it moves no surface and folds into no group.
- Its colour is all of it where its shape is at least half its `colorBlend` inside, none where it is at least that far outside, and a smooth ramp between, half where the shape's surface crosses the sculpt's. Its `colorBlend` defaults to the document's, then 0, which paints exactly the surface inside the shape.
- Paints apply in file order like any other primitive: a later paint covers an earlier one, and a union after a paint colours the surface it owns as usual.
- A paint with a `material` splits the mesh like any other primitive, each triangle going to the material that owns most of its centre.
- With `bone`, the painted surface follows that bone, over the wider of its `colorBlend` and `skinBlend`; without one, the paint leaves the bone weights as they are.
- `-json` reports `paints`, each paint's index in `primitives` and its `field` path with the final `vertices` it colours, and `kiln sculpt` warns `sculpt-paint-unused` about a paint that colours none: its shape misses the surface, or lies inside the solid deeper than half its `colorBlend`.

### Blend groups

Each primitive blends with everything before it over its own `k`, so a small `k` that keeps a feather from melting into a body also makes neighbouring feathers read as separate lumps. A blend group folds its members into a field of their own, which then joins the sculpt with the group's own `op` and `k`: the parts of a group flow into each other softly while the group meets the rest with a crisp seam, or the reverse. On the left the crest is a group whose fins blend over 3 cm and meet the head with `k: 0`; on the right the same fins, ungrouped, each blend into the head too and melt into it. The two heads stand apart, which `kiln sculpt` reports as a `sculpt-fragment`:

<!-- kiln: crest.sculpt.yaml expect=sculpt-fragment -->
```yaml
version: 1
name: crest
resolution: 128
smoothness: 0.03
color: '#6e8c78'
groups:
  - name: crest
    k: 0
primitives:
  - shape: sphere
    pos: [-0.4, 0.3, 0]
    radius: 0.25
  - {shape: ellipsoid, pos: [-0.4, 0.55, -0.08], radii: [0.025, 0.12, 0.07], rot: [-0.5, 0, 0], group: crest}
  - {shape: ellipsoid, pos: [-0.4, 0.55, 0.02], radii: [0.025, 0.12, 0.07], rot: [-0.2, 0, 0], group: crest}
  - {shape: ellipsoid, pos: [-0.4, 0.53, 0.12], radii: [0.025, 0.1, 0.06], rot: [0.2, 0, 0], group: crest}
  - shape: sphere
    pos: [0.4, 0.3, 0]
    radius: 0.25
  - {shape: ellipsoid, pos: [0.4, 0.55, -0.08], radii: [0.025, 0.12, 0.07], rot: [-0.5, 0, 0]}
  - {shape: ellipsoid, pos: [0.4, 0.55, 0.02], radii: [0.025, 0.12, 0.07], rot: [-0.2, 0, 0]}
  - {shape: ellipsoid, pos: [0.4, 0.53, 0.12], radii: [0.025, 0.1, 0.06], rot: [0.2, 0, 0]}
```

- A group's members fold in file order into the group's field with their own `op` and `k`, the first starting it, so the first member must be a union. The group's field then enters the sculpt's fold once, at the position of its first member, by the group's `op` over its `k`; the members after the first change nothing where they stand in the file. Members need not be next to each other in the file. Blend groups do not nest; frames do, so a group of parts can still sit in a frame inside another frame (see [Frames and poses](#frames-and-poses)).
- A primitive outside every group blends exactly as without groups, so a file without groups gives the same mesh as before.
- A mirrored member joins its reflection with a hard union before it enters the group, so mirrored left and right parts can share one group, or a primitive with `mirror: false` on each side can have a group each.
- A `subtract` group carves several primitives as one cut, such as a mouth of a few spheres, and an `intersect` group trims by their union. Inside such a group a member paints and weighs bones only when it sets `color` or `material` (or `bone`), as a cut does, and a cut that paints takes its members' own colours. Where a member that does not paint (or weigh) is the surface, the cut keeps the colour (and bone) of what it cuts, whatever the members' order, and a member that paints fades into it over that member's `colorBlend`.
- Colours and bone weights blend the same way: the members share the group's surface by their own `colorBlend` (or `k` for bones), and the group shares the sculpt's over its `colorBlend` (or `k`, widened to `skinBlend`, for bones). A group bound to one bone hands all of its share to that bone.
- A group no primitive joins changes nothing, and `kiln sculpt` warns `sculpt-empty-group` on it.

#### Separate shells

A sculpt is one field with one surface, so parts closer than about two voxels weld into one slab however small their `k`: stacked feathers, scales, armour plates, layered cloth, leaves and petals melt together, and raising the resolution of the whole sculpt to keep them apart costs far more than they need. A group with `surface: separate` leaves the sculpt's fold and is polygonized as a closed surface of its own, over its own bounds at its own `resolution`, so overlapping parts stay distinct surfaces, the way they are modelled by hand. On the left three overlapping vanes in a fused group weld into one slab; on the right the same vanes, each its own shell, stay three:

<!-- kiln: vanes.sculpt.yaml -->
```yaml
version: 1
name: vanes
resolution: 128
smoothness: 0.01
color: '#d8d0c0'
groups:
  - name: fused
  - name: layered
    surface: separate
    shells: member
primitives:
  - shape: tube
    group: fused
    up: [0, 1, 0]
    points:
      - {pos: [-0.2, 0, 0], radius: 0.006, width: 0.04}
      - {pos: [-0.2, 0, 0.3], radius: 0.004, width: 0.03}
    repeat: {count: 3, offset: [0.03, 0.014, 0]}
  - shape: tube
    group: layered
    up: [0, 1, 0]
    points:
      - {pos: [0.12, 0, 0], radius: 0.006, width: 0.04}
      - {pos: [0.12, 0, 0.3], radius: 0.004, width: 0.03}
    repeat: {count: 3, offset: [0.03, 0.014, 0]}
```

- When a part of a fused union group, such as a fin, a quill or a thin plate, is too thin for the sculpt's grid, the fix of its `sculpt-thin-feature` warning (and of a `sculpt-fragment` it leaves) also offers `surface: separate` on the group with the group `resolution` that samples it in two voxels of the group's own bounds, which costs far less than raising the whole sculpt's `resolution`.
- `blend: true` keeps a separate group's join with the main solid as the fused group makes it, a fillet over the group's `k`, while the group is meshed at its own `resolution`: a region that needs finer triangles than the body, such as wings or a face, flows into it without the hard line a separate shell otherwise cuts through it. The shell is the fused surface where the group's field is within `k`, closed inside the main solid, so its edge lies on the body where the fillet ends and the main surface takes over; colours and bone weights blend into the body there as in the fused group, and a later primitive that cuts the body cuts the shell too. With `k: 0` it is the plain shell.
- `shells: group`, the default, makes one shell of the group's own field, its members folded with their own `op` and `k` as in any group, so a feather built of a vane and a shaft is one surface. `shells: member` makes one of each member, after its mirror and each copy of its `repeat`, so every member must be a union.
- A shell samples `resolution` voxels along the longest side of its own bounds (with `shells: member`, each member's), so a 15 cm feather at `resolution: 128` samples about 1.4 mm, whatever the size of the sculpt; `sculpt-thin-feature` measures its primitives against that voxel. A mirrored shell that lies on one side of the mirror plane is sampled there and reflected, so its voxel follows the one side.
- The shells are appended to the main surface in group order and then member order, and a group's `k` and `colorBlend` have nothing to join, since the group is not part of the sculpt's surface. Its members' colours, materials and bones still blend among themselves, a paint whose shape reaches a shell paints it in file order as it would the fused group (a paint declared before the group's first member is painted over by the group, a later one paints over it), and the sculpt's other primitives do not: a feather keeps its own colour and bone right down into the body it is stuck into. A snap reaches a separate group only with `to: <group>`, and a primitive in one can snap onto the main solid.
- `-smooth` smooths only the main surface, and a shell only by its group's `smooth`. The `triangles` budget (and `-target-tris`) is shared by the surfaces in proportion to their areas, so every surface ends up about as finely meshed as the others whatever grid it was sampled at, and many small shells sampled finely do not leave the main surface only a sliver of the budget: a surface whose share is at least the triangles it sampled keeps them all and its leftover goes to the others, and no surface is cut below 32 triangles, so a sculpt of many tiny shells can come out slightly over its budget. `-decimate` keeps the same fraction of every surface. Each surface is decimated on its own, so no two ever weld. The 8 million sampled-triangle limit counts them all, and the surfaces take it in order, main solid first: a shell that runs over what the ones before it left is an error on its group's `resolution` naming the 8 million, what each earlier surface took and a resolution that fits what is left, and raising `triangles` does not help, since it decimates only after extraction. The mesh still has one part per material, and each shell is a closed surface of its own, so the mesh stays watertight.
- `-json` reports each shell under `shells` with its `group`, the `member` it is made of with `shells: member`, its `resolution` and `voxel`, the `sampledTriangles` and `triangles` it has and its `area` in square metres, and the main surface's own `sampledTriangles`, `triangles` and `area` under `mainSurface`, and `kiln sculpt` warns `sculpt-shell-empty` on a group (or member) whose shell extracts no surface. A `subtract` or `intersect` group cannot be separate: it cuts the sculpt's surface.

### Frames and poses

A limb, a jaw, a wing, a fork, a wheel or a lid is a sub-assembly that sits at an angle somewhere on the body and hinges about one point. A frame is a coordinate system for writing such a part: a primitive, group or bone with `frame` is written in the frame's coordinates, and the frame places it, so changing the lean of a neck or the bend of a knee changes one frame instead of every number below it. Frames nest under a `parent`, and `poses` turn or move them by name. Here the upper arm hangs from a shoulder frame, the forearm from an elbow frame under it, and the hand from a hand frame under that, each bone and primitive written along its own +X:

<!-- kiln: limb.sculpt.yaml flags=-pose,bent -->
```yaml
version: 1
name: limb
resolution: 64
smoothness: 0.03
color: '#c8a080'
frames:
  - name: shoulder
    pos: [0.18, 0.62, 0]
    rot: [0, 0, -1.1]
  - name: elbow
    parent: shoulder
    pos: [0.28, 0, 0]
  - name: hand
    parent: elbow
    pos: [0.24, 0, 0]
poses:
  bent:
    elbow: {rot: [0, -1.3, 0]}
  wave:
    shoulder: {rot: [0, 0, 0.9]}
    elbow: {rot: [0, 0, 1.2]}
bones:
  - {name: chest, head: [0, 0.3, 0], tail: [0, 0.7, 0]}
  - {name: upperArm, parent: chest, frame: shoulder, head: [0, 0, 0], tail: [0.28, 0, 0]}
  - {name: forearm, parent: upperArm, frame: elbow, head: [0, 0, 0], tail: [0.24, 0, 0]}
primitives:
  - {shape: ellipsoid, pos: [0, 0.45, 0], radii: [0.16, 0.25, 0.12], bone: chest}
  - {shape: capsule, frame: shoulder, a: [0, 0, 0], b: [0.28, 0, 0], radius: 0.05, radiusB: 0.04, bone: upperArm}
  - {shape: capsule, frame: elbow, a: [0, 0, 0], b: [0.24, 0, 0], radius: 0.04, radiusB: 0.03, bone: forearm}
  - {shape: ellipsoid, frame: hand, pos: [0.04, 0, 0], radii: [0.05, 0.025, 0.04], bone: forearm}
```

`kiln sculpt limb.sculpt.yaml` builds the arm hanging out and down; `-pose bent` turns the elbow 1.3 rad forward, moving the forearm, the hand and the forearm bone with it and nothing else, and `-pose wave` raises the arm and lifts the forearm.

`frames` is a list, at most 256, of mappings of these keys; only `name` is required:

| Key | Meaning |
| --- | --- |
| `name` | The frame's name, unique; `default` is reserved. |
| `parent` | A frame listed before this one that it sits in; sculpt space when absent. |
| `pos` | `[x, y, z]` of the frame's origin in its parent's coordinates, 0 when absent. |
| `rot` | `[x, y, z]` in radians the frame turns by about its origin, in the order a primitive's `rot` uses (Rz · Ry · Rx), 0 when absent. |
| `x`, `lookAt` | Instead of `rot`: the direction, in the parent's coordinates, the frame's +X points along, or a point in the parent's coordinates it points at from `pos`. |
| `up` | With `x` or `lookAt`: the direction the frame's +Y leans towards, made perpendicular to +X; when absent, whichever of +Y, +Z and +X is least parallel to +X, in that order on a tie. |
| `scale` | The frame's uniform scale, positive, 1 when absent. |

- A frame's world transform is its parent's, then `pos`, then `rot`, then `scale`: a point p in the frame is at parent(pos + R · scale · p).
- A part is usually easier to aim than to turn by angles: `x: [0.3, 1, 0.1]` lays a limb written along +X along that direction, `lookAt: [0, 1.4, 0.6]` aims a neck or an eye at a point, and `up` sets which way the part's +Y faces about that axis, its roll. The frame's axes are +X, then `up` with its part along +X taken out, then their cross product, so a frame with `x` and `up` is the frame of the `rot` that turns +X and +Y onto them. `x` or `lookAt` together with a `rot` other than 0, both `x` and `lookAt`, `up` without either, a zero `x` or `up`, an `up` parallel to +X, and a `lookAt` at the frame's own `pos` are errors.
- Every position and direction of a framed primitive is read in its frame: `pos`, `a`, `b`, a tube's points and `up`, a snap's `dir`, and a repeat's `offset`, `pivot` and `rot`. The primitive's own `rot` turns it first, about the same point as without a frame, and the frame turns it after. A tube without `up` takes its default orientation in its frame, so it turns with the frame instead of flipping.
- Every length is multiplied by the scale of the frame and its parents: `radius`, `radiusB`, `radii`, `size`, `round`, `tubeRadius`, each tube point's `radius` and `width`, and a tube's `length`, `bend`, `radius` and `width` when it is written with `from`. `k`, `colorBlend`, `skinBlend`, `smoothness` and a snap's `gap` and `reach` are blend and search distances in sculpt metres and are not scaled.
- A repeat makes its copies in the frame, and the frame then places them; a snap runs after both, against the solid in sculpt space; and the document's `mirror` reflects the result. So a framed primitive blends, cuts, paints, snaps and mirrors exactly as the same primitive written out in sculpt coordinates would, and one frame per side with `mirror: false` on each side's parts works as well as `mirror` on the frame-bound parts.
- A group's `frame` places the members that set no `frame` of their own; a member's own `frame` wins.
- A bone's `head` and `tail` are read in its `frame`, so the skeleton moves with the parts it binds and a pose cannot leave a bone behind.
- A tube point may name a `frame` of its own, so one tube can run from a part in one frame to a part in another, and posing either frame moves that end and bends the tube between instead of tearing the tube off the part. Here the neck starts on the body in sculpt space, passes through a point in sculpt space and ends in the head's frame; `-pose look` moves and turns the head, and the neck follows it:

<!-- kiln: neck.sculpt.yaml flags=-pose,look -->
```yaml
version: 1
name: neck
resolution: 64
smoothness: 0.03
color: '#c8a080'
frames:
  - {name: head, pos: [0, 0.75, 0.15]}
poses:
  look:
    head: {pos: [0.15, 0.68, 0.2], rot: [0, 0.6, 0.3]}
primitives:
  - {shape: ellipsoid, pos: [0, 0.35, 0], radii: [0.18, 0.22, 0.25]}
  - {shape: sphere, frame: head, pos: [0, 0, 0], radius: 0.1}
  - shape: tube
    points:
      - {pos: [0, 0.45, 0.08], radius: 0.07}
      - {pos: [0, 0.6, 0.11], radius: 0.055}
      - {pos: [0, -0.04, -0.02], radius: 0.05, frame: head}
```

A point with `frame` is placed by that frame alone, its `pos` read in the frame and its `radius` and `width` multiplied by the frame's scale; a point without one is placed as the tube is, by the tube's `frame`, its group's, or sculpt space. The spline then runs through the placed points as through any others, and the tube's `up` stays in the tube's own frame. A tube whose points name frames cannot have `rot` or `repeat`, which would turn or copy points of different frames as one, and two consecutive points that their frames place together are an error, as two written together are.
- `poses` maps each pose name to frame names, each with a `rot`, a `pos` or both that replace that frame's values (or, instead of `rot`, an `x` or `lookAt` with an optional `up`, which replace the frame's orientation however the frame gives it; a frame with `lookAt` whose pose moves only its `pos` keeps aiming at its point) while `kiln sculpt -pose <name>` builds the mesh; a frame the pose does not list keeps its own, and a pose sets values rather than adding to them. Without `-pose` the frames' own values apply. A pose is a different mesh, built from scratch; to animate a skinned sculpt, pose its bones in a cutscene instead.
- `-json` reports `frames`, each with its `name`, `parent` and `world` transform in sculpt space as a column-major 4×4 matrix with the pose applied, and `pose`, the name `-pose` gave. `snaps` and every diagnostic stay in sculpt space.
- A file without frames, and frames bound to nothing, give exactly the mesh they gave before.

### Tubes and ribbons

A `tube` sweeps a cross-section along a smooth curve through its `points`, so one primitive makes a limb, a neck, a tail or a toe that bends and tapers, or, with a `width`, a flat bill, feather, leaf, fin or ear, without chaining capsules or flattening ellipsoids.

<!-- kiln: tentacle.sculpt.yaml -->
```yaml
version: 1
name: tentacle
resolution: 128
smoothness: 0.03
color: '#8a5a9c'
materials:
  - name: leaf
    color: '#5f9a3c'
    roughness: 0.7
primitives:
  - shape: tube
    points:
      - {pos: [0, 0, 0], radius: 0.07}
      - {pos: [0.12, 0.25, 0], radius: 0.055}
      - {pos: [-0.08, 0.5, 0.04], radius: 0.04, twist: 0.4}
      - {pos: [0.06, 0.75, 0], radius: 0.022}
      - {pos: [0.2, 0.86, -0.02], radius: 0.006}
  - shape: tube
    material: leaf
    up: [0, 1, 0]
    k: 0.02
    points:
      - {pos: [0.1, 0.3, 0.02], radius: 0.012}
      - {pos: [0.25, 0.36, 0.04], radius: 0.01, width: 0.05}
      - {pos: [0.42, 0.37, 0.02], radius: 0.008, width: 0.035, twist: 0.3}
      - {pos: [0.55, 0.33, 0], radius: 0.005, width: 0}
```

- The centre line is a centripetal Catmull-Rom spline through every point, which neither overshoots into loops nor forms cusps where points crowd together; an open tube leaves its first and last point heading straight on from its neighbour. `radius`, `width` and `twist` change smoothly from point to point without overshooting, so a radius tapering to 0 never dips below it.
- Where the radius changes, each straight piece is a round cone, the convex hull of the balls at its ends, so a tapering tube stays smooth through its joints, and a two-point round tube is that round cone (a `capsule` with a `radiusB` is instead swept by a disc whose radius changes along it, which a joint between two tapered capsules shows as a ridge).
- The cross-section is a flat segment `width` long on either side of the centre line, rounded by `radius`: a `width` of 0 is a round tube, and a larger one a ribbon `2 × radius` thick with rounded edges, which keeps that thickness right out to its edge where a flattened ellipsoid would thin to nothing. The ribbon's flat faces face along `up` at the first point (when absent, whichever of +Y, +Z and +X is least parallel to the curve there, in that order on a tie); from there its orientation follows the curve without spinning about it, and `twist` turns it about the curve on top.
- `closed: true` joins the last point back to the first in a smooth loop, for rings and loops of at least 3 points, with no twist jump at the join.
- A tube is one primitive: `op`, `k`, `material`, `color`, `bone`, `mirror` and `rot` apply to all of it, so it blends into the solid in one piece with no bulges or creases between segments, and a bone bends all of it. `kiln sculpt` divides the curve into straight pieces, one for every 2° the curve turns and 5° it twists, and more where the radius or width curves, at most 128 between two points and 65,536 across the sculpt's tubes.
- `sculpt-thin-feature` measures a tube at its thickest point, so a ribbon is as thin as twice its largest `radius`. An open tube that tapers to an end thinner than two voxels, like both tubes above, is reported as an info rather than a warning, since a tip is meant to be fine: the grid rounds it off a little short. Where the taper instead leaves crumbs beside the tip, as the leaf below does at resolution 160, each crumb is a `sculpt-fragment` warning whose fix names the resolution that keeps the tube whole there, and the tip's info becomes a warning with that fix.

#### Tubes from a line

Most blade-like parts (a leaf, petal, feather, fin, ear, horn, claw, tooth or bill) are a straight or gently curved line with a thickness that swells and tapers along it. Instead of listing points, write the line and the profile: `from`, then `to` or `dir` with `length`, and kiln places the points itself. Here a leaf, a petal from a profile the file declares and a horn are one line each:

<!-- kiln: sprig.sculpt.yaml expect=sculpt-fragment,sculpt-thin-feature -->
```yaml
version: 1
name: sprig
resolution: 160
smoothness: 0.015
color: '#8a6a4a'
materials:
  - name: leaf
    color: '#5f9a3c'
    roughness: 0.7
  - name: horn
    color: '#d8ccb0'
profiles:
  - {name: petal, radius: [[0, 0.02], [0.6, 0.04], [1, 0.01]], width: [[0, 0.02], [0.6, 0.3], [1, 0]], section: lens, edge: 0.3}
primitives:
  - {shape: sphere, pos: [0, 0.1, 0], radius: 0.1}
  - {shape: tube, from: [0.05, 0.15, 0], to: [0.32, 0.3, 0], bend: [0, 0.08, 0], profile: leaf, up: [0, 1, 0], material: leaf}
  - {shape: tube, from: [-0.05, 0.15, 0], to: [-0.25, 0.32, 0.05], profile: petal, up: [0, 1, 0], twist: [[0, 0], [1, 0.6]], material: leaf}
  - {shape: tube, from: [0, 0.17, 0.04], dir: [0, 1, 0.3], length: 0.25, bend: [0, 0, -0.12], profile: horn, material: horn}
```

| Key | Meaning |
| --- | --- |
| `from` | Where the tube starts. A tube has `points` or `from`, not both. |
| `to`, or `dir` and `length` | Where it ends, or the direction it leaves in and its length in metres along it. |
| `bend` | Moves the tip by this offset, less its part along the line, with the curve between bending as t²: `[0, 0.08, 0]` arches the leaf up 8 cm at its tip. |
| `segments` | How many points kiln places along the curve, evenly by length, 3 to 64, 8 when absent. They only shape the centre line, the usual smooth spline through them, so raise it for a longer bend; the profile's keys are kept wherever they fall. |
| `radius`, `width`, `twist` | A number, the same all along, or `[t, value]` keys, t from 0 at `from` to 1 at the tip in increasing order, interpolated without overshoot and held flat beyond the first and last key. `radius` is the half-thickness and is required, unless the profile gives it; `width` and `twist` are 0 when absent. The tube is cut into straight pieces at every key and as finely between as the curve turns, so a narrow neck or a sharp peak keeps its value. |
| `profile` | A profile's name: the tube takes the profile's `radius`, `width`, `twist`, `section` and `edge` for each of them it leaves out. A profile's `radius` and `width` are fractions of the tube's length, so one profile fits a 3 cm claw and a 30 cm horn; the tube's own are metres. |

Everything else about the tube then works as on one written with `points`: `up`, `rot`, `frame`, `mirror`, `snap` (moving every generated point), `repeat`, `bone` and the rest.

The built-in profiles are these `profiles` entries, which a file can replace by declaring one of the same name:

<!-- kiln: builtin-profiles.yaml -->
```yaml
profiles:
  - {name: leaf, section: lens, edge: 0.15, radius: [[0, 0.008], [0.35, 0.02], [1, 0.002]], width: [[0, 0.01], [0.35, 0.2], [1, 0]]}
  - {name: quill, section: lens, edge: 0.2, radius: [[0, 0.012], [1, 0.004]], width: [[0, 0.02], [0.2, 0.07], [0.75, 0.06], [1, 0]]}
  - {name: horn, radius: [[0, 0.14], [0.5, 0.08], [1, 0.008]]}
  - {name: blade, section: lens, edge: 0.05, radius: [[0, 0.03], [0.8, 0.025], [1, 0.004]], width: [[0, 0.06], [0.8, 0.07], [1, 0]]}
```

#### Cross-sections

`section` sets the shape across any tube, written with `points` or `from`:

| `section` | Across the tube |
| --- | --- |
| `stadium` (default) | The flat segment `width` long on either side of the centre line, rounded by `radius`: round at `width` 0, and a ribbon `2 × radius` thick right out to its rounded edge, which reads as a strap or a sausage. The ends are round. |
| `lens` | Biconvex: `radius + width` wide on either side and `radius` thick on either side at the centre, thinning along two arcs to a rim `edge × radius` thick on either side. A leaf, feather, fin, blade or bill keeps a crisp silhouette with a soft body, at any resolution that holds its rim. |
| `ellipse` | `radius + width` wide and `radius` thick on either side, for a flattened limb, a tail or a body segment. |

`edge` (0 to 1, 0.2 when absent) is how thick the lens rim stays as a fraction of the radius; it also rounds an ellipse's outline by that much, and the flat ends of a lens or ellipse tube, which end straight across where a stadium ends in a ball. A stadium has no `edge`. `sculpt-thin-feature` measures a lens at its centre thickness and reports a rim thinner than two voxels as an info: the grid keeps it, but blunter than written.

### Snapping to the surface

A smooth union swells the surface where shapes meet and an ellipsoid's distance is only approximate, so working out by hand where a blended body's surface is lands parts slightly inside it, where they sink, or slightly off it, where they float as stubs. `snap` asks kiln instead: it moves a primitive, or each point of a tube, to `gap` metres from the solid the primitives before it built. Here a row of three feathers lies along the flank of a body blended from two ellipsoids, each feather's six points snapped 6 mm off the surface so its 6 mm-thick underside rests on it, following the swell of the chest, and set close enough together that the curve between them stays within 1.5 mm of that gap:

<!-- kiln: wing.sculpt.yaml -->
```yaml
version: 1
name: wing
resolution: 160
smoothness: 0.06
mirror: x
color: '#b8a888'
materials:
  - name: feather
    color: '#5a4a3a'
    roughness: 0.7
primitives:
  - shape: ellipsoid
    pos: [0, 0.4, 0]
    radii: [0.16, 0.18, 0.3]
  - shape: ellipsoid
    pos: [0, 0.48, 0.16]
    radii: [0.13, 0.14, 0.14]
  - shape: tube
    material: feather
    k: 0
    up: [1, 0, 0]
    snap: {gap: 0.006, dir: [1, 0, 0]}
    points:
      - {pos: [0.2, 0.52, 0.12], radius: 0.006, width: 0.01}
      - {pos: [0.2, 0.51, 0.06], radius: 0.006, width: 0.02}
      - {pos: [0.2, 0.5, -0.01], radius: 0.006, width: 0.03}
      - {pos: [0.2, 0.49, -0.07], radius: 0.006, width: 0.03}
      - {pos: [0.2, 0.47, -0.14], radius: 0.006, width: 0.015}
      - {pos: [0.2, 0.45, -0.2], radius: 0.006}
  - shape: tube
    material: feather
    k: 0
    up: [1, 0, 0]
    snap: {gap: 0.006, dir: [1, 0, 0]}
    points:
      - {pos: [0.2, 0.45, 0.1], radius: 0.006, width: 0.01}
      - {pos: [0.2, 0.45, 0.04], radius: 0.006, width: 0.02}
      - {pos: [0.2, 0.44, -0.03], radius: 0.006, width: 0.03}
      - {pos: [0.2, 0.42, -0.09], radius: 0.006, width: 0.03}
      - {pos: [0.2, 0.41, -0.16], radius: 0.006, width: 0.015}
      - {pos: [0.2, 0.39, -0.22], radius: 0.006}
  - shape: tube
    material: feather
    k: 0
    up: [1, 0, 0]
    snap: {gap: 0.006, dir: [1, 0, 0]}
    points:
      - {pos: [0.2, 0.38, 0.08], radius: 0.006, width: 0.01}
      - {pos: [0.2, 0.38, 0.02], radius: 0.006, width: 0.02}
      - {pos: [0.2, 0.37, -0.03], radius: 0.006, width: 0.03}
      - {pos: [0.2, 0.36, -0.09], radius: 0.006, width: 0.03}
      - {pos: [0.2, 0.35, -0.14], radius: 0.006, width: 0.015}
      - {pos: [0.2, 0.33, -0.2], radius: 0.006}
```

`snap` is a mapping of these keys, all optional:

| Key | Meaning |
| --- | --- |
| `gap` | The distance in metres from the surface to put the anchor at, 0 when absent: positive outside, negative inside. |
| `dir` | A direction to move along, any length. Without it the anchor moves to the closest point at the gap. |
| `mode` | `onto` (the default) moves the anchor to the gap from either side, along `dir` the nearer way (`+dir` on a tie); `outside` moves only an anchor closer than the gap (or inside), out along `+dir`, and leaves the rest where they are; `inside` moves only an anchor farther than the gap, in along `+dir`. Without `dir`, `outside` and `inside` move such an anchor to the closest point at the gap. |
| `to` | A blend group: the target is that group's own field, folded over its members before this primitive, instead of the whole solid. |
| `reach` | How far the anchor may move, in metres; the diagonal of the target's bounds when absent. |

- The anchor is a sphere's, ellipsoid's, box's or torus's `pos`, a capsule's `a` (its `b` moves by the same offset, so the capsule keeps its length and direction), or every point of a tube. A point's own `snap` overrides its tube's, `snap: false` on a point keeps it exactly where it is written, and a point can snap when its tube does not.
- The target is the solid the primitives before this one in the file build, folded exactly as the sculpt folds them, smooth-union swell, cuts and approximate ellipsoid distance included, with paints left out. A group counts once its first member is before this primitive, with the members before it. So a snapped primitive is itself part of the target of later snaps, and the first primitive cannot snap.
- Only the anchors snap. A tube's curve between two snapped points is not projected onto the surface, so across a convex surface it cuts inside the gap, and can sink into the target, and across a concave one it floats off; the farther apart the points and the tighter the surface curves, the more. Space a tube's points more closely where the target curves sharply, as the feathers above do with a point every 6 to 7 cm.
- `rot` turns the primitive first, about the point it turns about as written (a tube's centroid, a capsule's midpoint, any other shape's `pos`); the snap then moves the turned shape.
- The document's mirror reflects the snapped primitive as it does any other, and the reflection is not snapped again. Give the target and the snapped primitive the same mirror, as above, so the reflection lands on the target's reflection.
- Without `dir` the anchor takes Newton steps along the field's gradient (a central difference over 1e-5 m), at most 32, until it is within 1e-6 m of the gap; if those do not get there within `reach`, it searches along the gradient at the start instead. With `dir` it steps along the line by 0.9 of its distance from the gap (at least 0.1 mm) and then halves the step 48 times around the crossing, so a thin part of the target narrower than its step can be stepped over. All of it is float64 with fixed steps, independent of `resolution`.
- A snap that finds no point at the gap within `reach` is an error on its line, naming the anchor and the closest it came; point `dir` at the surface or raise `reach`.
- `-json` reports `snaps`, each anchor's field path (such as `primitives[2].points[1].pos`), the `pos` it was snapped to in sculpt space, before `-center`, `-ground` or `-normalize-size` move the mesh, and how far it `moved`, so a scene can place things against the same surface.

### Repeating a primitive

Feathers, scales, spines, teeth, toes, petals, pickets and spokes are rows of near-identical parts whose angle, length and colour change a step at a time. `repeat` writes that row from one primitive: `count` copies, the first exactly as written and each next one stepped further towards the full `offset`, `rot`, `scale` and `color`, so the copies are graded and fanned instead of identical and evenly spaced. Here five ribbon feathers fan through 1.2 rad about their shared root, each shorter than the one before down to 0.7 of the first and fading from the body's white to grey:

<!-- kiln: tailfan.sculpt.yaml -->
```yaml
version: 1
name: tailfan
resolution: 128
smoothness: 0.03
color: '#f2f0ea'
primitives:
  - shape: ellipsoid
    pos: [0, 0.3, 0]
    radii: [0.12, 0.12, 0.2]
  - shape: tube
    k: 0.01
    up: [0, 1, 0]
    repeat: {count: 5, rot: [0, 1.2, 0], pivot: [0, 0.32, -0.15], scale: 0.7, color: '#707070'}
    points:
      - {pos: [0, 0.32, -0.15], radius: 0.012, width: 0.015}
      - {pos: [0.085, 0.34, -0.274], radius: 0.01, width: 0.04}
      - {pos: [0.169, 0.36, -0.398], radius: 0.009, width: 0.03}
      - {pos: [0.209, 0.37, -0.455], radius: 0.004}
```

`repeat` is a mapping of these keys; only `count` is required:

| Key | Meaning |
| --- | --- |
| `count` | How many copies, 2 to 256. |
| `offset` | `[x, y, z]` in metres the last copy moves by, 0 when absent, or keys (below). |
| `rot` | `[x, y, z]` in radians the last copy turns by about `pivot`, in the order `rot` uses (Rz · Ry · Rx), 0 when absent, or keys. |
| `scale` | The last copy's uniform scale about `pivot`, positive, 1 when absent, or keys. |
| `pivot` | The point the copies scale and turn about; when absent, the point the primitive's own `rot` turns it about (a capsule's midpoint, a tube's centroid, any other shape's `pos`). |
| `color` | `'#rrggbb'` the last copy takes, or keys; when absent every copy keeps the primitive's colour. |
| `ease` | How the steps are spaced: `linear` (the default), `in` (t²), `out` (1 − (1 − t)²) or `inOut` (2t² up to one half, then 1 − 2(1 − t)²). |
| `along`, `t`, `align`, `closed` | Place the copies along a curve instead; see [Along a curve](#along-a-curve). |
| `alternate` | Changes every n-th copy, such as every other spoke or every second scale of a staggered row; see below. |

- Copy j of N has t = ease(j / (N − 1)), from exactly 0 for the first to exactly 1 for the last. It is the primitive, turned first by its own `rot`, then scaled by lerp(1, `scale`, t) about `pivot`, turned by t · `rot` about `pivot` and moved by t · `offset`.
- `offset`, `rot`, `scale` and `color` can instead be keys, a list of `[t, value]` pairs at increasing t from 0 to 1: copy j takes the value at its own t, interpolated linearly between the keys around it and held at the first or last key's value beyond them. A key is the copy's whole value, not a fraction of an end value: `scale: [[0, 0.6], [0.5, 1.2], [1, 0.6]]` makes the middle copies the largest, `offset: [[0, [0, 0, 0]], [0.5, [0.3, 0, 0]], [1, [0.3, 0.2, 0]]]` steps the copies along X and then up, and `color: [[0, '#202020'], [1, '#e0e0e0']]` gives each copy the colour at its t, mixed in linear space, whatever the primitive's own colour. A repeat written with end values gives exactly the copies it gave before keys existed.
- `alternate` is a mapping of `every`, `first`, `offset`, `rot`, `scale` and `color`, which change copies `first`, `first` + `every`, `first` + 2 · `every` and so on: `every` is 2 to `count`, 2 when absent, and `first` a copy's index, `every` − 1 when absent, so `every: 2` changes the odd copies and `every: 3` the third, sixth and so on. Its `offset` and `rot` apply after the copy's own, about the same point, its `scale` multiplies the copy's, and its `color` replaces the copy's colour. `alternate: {offset: [0, 0.01, 0]}` lifts every second copy of a row by a centimetre, and `alternate: {scale: 1.4, color: '#c03020'}` makes every other spoke thicker and red.
- Every length scales with the copy (`radius`, `radiusB`, `radii`, `size`, `round`, `tubeRadius`, and each tube point's `radius` and `width`), every position moves with it (`pos`, `a`, `b`, the tube's points), and a tube's `up` turns with it. A tube without `up` keeps the first copy's default orientation, turned, so a fan of ribbons does not flip as it turns past an axis.
- With `color`, copy j's colour is the primitive's (its own `color`, else its material's) mixed with the end colour by t in linear space, as colours blend everywhere else; the first copy has exactly the start colour and the last exactly the end colour. A cut or paint with a repeat `color` paints, as one with its own `color` does.
- Every copy takes the primitive's `op`, `k`, `colorBlend`, `material`, `group`, `bone`, `mirrorBone`, `mirror` and `snap`, and the copies stand in the file where the primitive does, in order. So they fold, blend, join a group, cut, paint and snap exactly as the same primitives written out by hand would: copy j blends with copies 0 to j − 1 like any later primitive, and with `snap` each copy snaps on its own, onto the solid built before it, the earlier copies included.
- All of it is float64, each copy computed from its own index; `jitter` adds a hash of the seeds and that index, never a random draw.
- Every copy counts towards the limits, such as the 65,536 straight pieces of a sculpt's tubes, and a sculpt may have at most 4,096 primitives once its repeats are expanded.
- A copy is named `primitives[i]#j` in diagnostics and `-json` (`snaps`, `paints`, `owners`), followed by `(name#j)` when the primitive has a `name`, such as `primitives[1]#4.pos` for the last copy's snapped anchor, and placed on the authored key's line, or on the `repeat` line for the copy as a whole: `sculpt-thin-feature` warns about each copy that `scale` takes below two voxels by its own name. The rounded-tip info of a repeated tube, like the feathers above, is reported once, for the first copy with such a tip. A repeated primitive's `colorBlend` is warned about by `sculpt-color-blend-ignored` only when it changes no copy: copy #0 of a repeated first primitive or first group member starts the solid, but the later copies have an edge that blends over it.

#### Along a curve

Spines down a back, scales along a tail, teeth round a jaw, buttons down a coat and spokes round a hub follow a curve rather than a straight step. `along` places the copies along a curve at even steps of its length, and with `align: tangent`, the default, turns each copy as the curve turns. Here nine spines run along the caterpillar's body tube, largest in the middle, and every other one leans to the side and turns yellow:

<!-- kiln: caterpillar.sculpt.yaml -->
```yaml
version: 1
name: caterpillar
resolution: 128
smoothness: 0.02
color: '#6f9a40'
primitives:
  - shape: tube
    name: body
    points:
      - {pos: [0, 0.08, -0.3], radius: 0.05}
      - {pos: [0, 0.11, -0.1], radius: 0.07}
      - {pos: [0, 0.09, 0.1], radius: 0.07}
      - {pos: [0, 0.12, 0.3], radius: 0.05}
  - shape: capsule
    a: [0, 0.04, 0]
    b: [0, 0.16, -0.03]
    radius: 0.016
    radiusB: 0.008
    k: 0.01
    repeat:
      count: 9
      along: body
      t: [0.1, 0.9]
      scale: [[0, 0.7], [0.5, 1.3], [1, 0.7]]
      alternate: {rot: [0, 0, 0.5], color: '#e0c040'}
```

| Key | Meaning |
| --- | --- |
| `along` | The curve: a tube's `name`, whose centre line it follows as the tube's own `rot` and `frame` place it, or a list of 2 to 256 `[x, y, z]` points it runs through, in the primitive's frame. Either is a centripetal Catmull-Rom spline through its points, as a tube's centre line is. |
| `t` | `[from, to]`, the stretch of the curve the copies cover, as fractions of its length from 0 at its first point to 1 at its end; `[0, 1]` when absent. `from` may be larger than `to` to run backwards. |
| `align` | `tangent` (the default) turns each copy with the curve's rotation-minimising frame, the frame a tube's ribbon follows; `none` only moves it. |
| `closed` | With listed points, `true` joins the last point back to the first in a smooth loop, of at least 3 points; a named tube is closed or open by its own `closed`. |

- Write the primitive about the origin, as it should sit at its point on the curve with the first copy's orientation: copy j is carried from the origin to its own point and, with `align: tangent`, turned as the curve turns from the first copy's point to its own. The spines above stand on the body because each is written from 4 cm over its point on the centre line, inside the body, to 16 cm over it.
- The copies sit at fractions `from` + (`to` − `from`) · ease(j / (N − 1)) of the curve's length, the first exactly at `from` and the last at `to`. On a closed curve whose `t` covers the whole loop they step by 1 / N instead, so the last does not land on the first.
- `offset`, `rot`, `scale` and `alternate` apply about the origin before the curve places the copy, in the first copy's orientation, so they turn with the curve too: the alternate spines above lean sideways from the body wherever it bends. A repeat along a curve has no `pivot`.
- A named tube may come before or after the primitive in the file and sit in any frame or group, but must not repeat or snap. Its `width`, `twist` and `up` do not change the curve.

### Character detail

Hair, collars and frills need hundreds of thin, slightly different parts. Locks, strands, panels, gathers and trims author them in a few lines, and material keys make them read as cloth and hair. Here a bob of crescent locks is laid over the scalp, a band drapes round the neck with a rolled, striped edge, and two gathered tiers of a half-transparent veil turn slightly apart:

<!-- kiln: tuft.sculpt.yaml -->
```yaml
version: 1
name: tuft
resolution: 100
smoothness: 0.02
color: '#f2d6c4'
materials:
  - {name: hair, color: '#7fb8d8'}
  - {name: collar, color: '#3a7fc0', doubleSided: true}
  - {name: veil, color: '#ffffff', alpha: 0.5}
groups:
  - {name: hair, surface: separate, resolution: 192, k: 0}
primitives:
  - {shape: sphere, pos: [0, 0.3, 0], radius: 0.1}
  - {shape: capsule, a: [0, 0.22, 0], b: [0, 0.05, 0], radius: 0.05}
  - shape: tube
    group: hair
    material: hair
    section: crescent
    edge: 0.4
    radius: [[0, 0.006], [1, 0.002]]
    width: [[0, 0.008], [0.5, 0.025], [1, 0.002]]
    gradient: [[0, '#4f88b8'], [1, '#c8ecf8']]
    locks: {pos: [0, 0.3, 0], radii: [0.1, 0.1, 0.1], around: [0.8, 5.48], count: 10, length: [0.2, 0.24], lift: 0.005, flare: 0.15, flick: 0.02, sway: [0.01, 1], seed: 1}
  - shape: panel
    material: collar
    k: 0
    thickness: 0.01
    conform: 0.001
    roll: 0.004
    trim: {width: 0.006, inset: 0.012, color: '#ffffff'}
    wrap: [[0.05, 0.2], [0.1, 0.17], [0.13, 0.12]]
    outline: [[-0.15, 0], [0.15, 0], [0.15, 0.09, 0.02], [-0.15, 0.09, 0.02]]
  - shape: tube
    material: veil
    k: 0
    closed: true
    up: [0, 0, 1]
    gather: {count: 10, depth: 0.008, flare: 0.01}
    trim: {width: 0.006, color: '#3a7fc0'}
    points:
      - {pos: [0, 0.08, 0.06], radius: 0.005, width: 0.02}
      - {pos: [0.06, 0.08, 0], radius: 0.005, width: 0.02}
      - {pos: [0, 0.08, -0.06], radius: 0.005, width: 0.02}
      - {pos: [-0.06, 0.08, 0], radius: 0.005, width: 0.02}
    repeat: {count: 2, offset: [0, -0.03, 0], scale: 1.15, jitter: {rot: [0, 0.2, 0], seed: 4}}
```

| Key | Meaning |
| --- | --- |
| `locks` | On a tube, replaces its points with `count` locks laid over the scalp ellipsoid `pos`, `radii`: each runs from near `crown` (the scalp's top) over the scalp `lift` m above it towards its azimuth, spread across `around` (radians about +Y from +Z), then hangs `flare` radians out from the vertical until it is its seeded `length` [min, max] m long. `sway: [m, waves]` swings it sideways in an S growing to the tip and `flick` m turns its last 40% out (in when negative). The tube's `radius`, `width` and `twist` run root to tip; write layers (crown, fringe, sides, back) as separate tubes over slightly different scalps. |
| `section: crescent` | A stadium bent across its width so its edges curl `edge` times the half-width towards -`up`: a lock cupping the head, its tips rounded. Locks take the scalp's outward normal as `up`. |
| `strands` | On a tube, replaces its points with `count` (2 to 256) tubes interpolated across the sheet the `guides` (2 to 64 curves, root first) span, looping when `closed`. `clumps` gathers neighbours into that many clumps, whose tips `clump` (0.6) pulls to the clump's centre; `length` is each strand's seeded fraction of its guide's length; `flyaway: [fraction, m]` throws that fraction of strands off by up to m at the tip; `jitter` m offsets every strand, growing to the tip. Each strand or lock is its own copy, `primitives[i]#j`. |
| `gradient` | On a tube, `[[t, '#rrggbb'], ...]`: the colour along it from 0 at its first point to 1 at its end, blended linearly; a point's `color` sets one key instead. On strands and locks, root to tip. |
| `bones` | On a tube, `[[t, bone], ...]`: the surface's weight moves smoothly from bone to bone along it, so a strand or a tail bends with a chain; a point's `bone` sets one key instead. Not on a mirrored tube. |
| `gather` | On a ribbon tube, moves the ribbon along its normal by f^`falloff` · (`flare` + `depth` · sin(2π · `count` · t + `phase`)), f rising from 0 at the edge against cross(tangent, `up`) to 1 at the other: the waves die out at the gathered edge and open towards the free one, which `flare` turns out like a hem. A closed tube needs a whole `count`. The gathered distance is scaled down to stay smooth, so blends with it reach further than their `k`; give it `k: 0` or a separate surface. Few deep waves on tiers that widen down the skirt cascade; per-point `width`s that dip at the sides make a handkerchief hem. |
| `trim` | On a ribbon tube or panel, colours the band `width` m wide starting `inset` m in from the edge: a tube's free edge (the gather's), or a panel's outline, as a hem band or a collar's stripes. |
| `jitter` | In a repeat, `offset`, `rot`, `scale` and `length` (a tube or capsule's, from its first point or `a`) vary each copy by up to ± that much, hashed from the file's `seed`, the jitter's `seed` and the copy's index. |
| `panel` | A shape: the `outline` polygon of `[u, v]` corners, or `[u, v, r]` to round one by r, `thickness` thick. Without `wrap` it lies in XY; with `wrap`, a list of `[r, y]` points, v runs down that meridian and u round the Y axis at its radius, from +Z, so a flat cut becomes a collar, sleeve or skirt panel; `aspect` below 1 flattens its depth. An outline wider than the circumference closes into a seamless band. |
| `conform` | On a panel, lays the sheet that many metres off the solid the primitives before it built, wherever that solid lies within 0.3 times the wrap's largest radius of it: the wrap only places the outline, and the collar, sash or cuff drapes over the body's own shape. Keep it under half the thickness, or give the panel a `k`, so the sheet sinks into the body instead of trapping slivers of air along its rim. |
| `roll` | On a panel, rolls its rim outwards into a bead of that radius, a folded or piped edge. |

- Material `alpha` below 1 writes a blended material, `doubleSided` draws both faces, `unlit` ignores lights, and `emissive` with `emissiveStrength` makes it glow; painting and baking keep the alpha. `clearcoat` lacquers paint, `sheen` gives feathers and felt their soft rim and `subsurface` lets skin and wax scatter light, as the material file keys of the same names do; CAD materials take them too. For solid scattering, set `radius` above 0. The GLB stores the radius in metres as both thickness and attenuation distance in `KHR_materials_volume`. Omit it for thin scattering. Toon shading, outlines and rim light are not exported to `.glb`, so a sculpt has no keys for them.
- Give locks, strands and frills `k: 0`, or a separate group, so they do not melt into each other, and a resolution that holds their thickness: two voxels at least. A separate group with `shells: member` keeps every lock its own shell, so overlapping locks stay distinct.
- An anime head is a recipe rather than a shape: a cranium ellipsoid, a narrower jaw ellipsoid blended in front and below it, a small sphere for the pointed chin, cheek ellipsoids and a tiny nose ellipsoid, all with a small `k` so the face front stays flat. Paint the eyes onto it with layered `op: paint` ellipsoids (white, iris, a darker top and lighter bottom for the iris gradient, pupil, `unlit` highlights) under a thick paint tube for the upper lash line, and bake them with `-color-texture 4096` so their edges stay crisp. [`examples/sculpt/anime-figure.sculpt.yaml`](../apps/kiln/examples/sculpt/anime-figure.sculpt.yaml) builds a whole figure this way.
- `kiln fit` varies a panel's `pos`, `rot`, `thickness`, `conform`, `roll`, `wrap[k][c]` and `outline[k][c]`, and a tube's `locks.pos`, `locks.radii`, `locks.length`, `locks.lift`, `locks.flare`, `locks.flick`, `locks.sway` and `gather.depth`; `-auto` suggests the locks' scalp, lift and lengths and the last point of a panel's wrap, so a skirt's flare and length and the hair's volume fit to concept views.

### Surface detail

Smooth blends give a soft clay surface. `detail` adds the small forms on top of it: pores, scales, bark, hammered metal, rock cracks, wrinkles, creases, ribs and grooves. Each entry is one layer, a pattern n between -1 and 1 that moves the surface along its normal by `amplitude` × n, out where n is positive. The document, each group and each primitive carries at most 4 layers. Here a stone gets a lumpy fbm surface and, around one spot, sharp ridged cracks:

<!-- kiln: stone.sculpt.yaml -->
```yaml
version: 1
name: stone
resolution: 160
color: '#8a8378'
primitives:
  - shape: ellipsoid
    pos: [0, 0.2, 0]
    radii: [0.3, 0.2, 0.25]
    detail:
      - type: fbm
        amplitude: 0.012
        scale: 0.12
        seed: 4
      - type: ridged
        amplitude: 0.006
        scale: 0.05
        octaves: 2
        region:
          shape: sphere
          pos: [0.15, 0.1, 0.1]
          radius: 0.12
        falloff: 0.04
```

| Key | Meaning |
| --- | --- |
| `type` | `fbm`: smooth gradient noise summed over octaves, for lumps, pores and bark. `ridged`: 1 − 2·abs(fbm), sharp crests between soft hollows, for creases, wrinkles and cracks. `voronoi`: 3D cellular Worley F1 bumps (`1 − 2·min(1, F1)`), for scales, cobbles and (with `invert: true`) pores. `cracks`: 3D cellular Worley edge cracks (`2·min(1, 2·(F2 − F1)) − 1`), recessed along cell borders, for rock cracks and (with `invert: true`) raised veins. `stripes`: sin(2π · p·`dir` / `scale`), for ribs, grooves and fabric folds. |
| `amplitude` | How far the surface moves, in metres, positive and at most `scale` / 2; more would fold the surface over itself. |
| `scale` | The feature size in metres: one noise or cellular cell, or one stripe period. Mutually exclusive with `frequency`. |
| `frequency` | Alternative to `scale`: cycles per metre (`scale` = 1 / `frequency`), positive. |
| `octaves` | Multi-octave types (`fbm`, `ridged`, `voronoi`, `cracks`) only: 1 to 6 (3 when absent for `fbm`/`ridged`, 1 for `voronoi`/`cracks`). |
| `lacunarity` | Multi-octave types only: frequency multiplier per octave, > 1 (2 when absent). |
| `gain` | Multi-octave types only: amplitude multiplier per octave, in (0, 1] (0.5 when absent). |
| `seed` | An integer (0 when absent) that picks another pattern of the same kind. |
| `dir` | `stripes` only, and required there unless `flow` is set: `[x, y, z]`, the direction the stripes change along. |
| `flow` | Optional: the direction field the pattern follows, one of `{tube: true}` (a tube primitive's own centre line), `{axis: [x, y, z]}` (one direction) or `{toward: [x, y, z]}` (the direction toward a point). Noise and cellular patterns stretch along it, and stripes change along it, so they become bands across it. See below. |
| `stretch` | With `flow`, for `fbm`, `ridged`, `voronoi` and `cracks`: how many times longer the pattern is along the flow than across it, 1 to 16 (4 when absent). |
| `ridge` | Optional boolean: sharpens `fbm` into `ridged`, `stripes` into sharp folded creases (`1 − 2·abs(sin)`), and `voronoi` into `cracks`. |
| `invert` | Optional boolean: negates the pattern so raised bumps or ridges become recessed pores, cracks or grooves. |
| `layer` | `mesh` (the default, or `both`): the sampled surface moves and normal-map bakes see it too. `normal`: the mesh stays as it is and only the baked normal map carries the layer; see below. |
| `region` | Optional: a `sphere`, `ellipsoid`, `capsule` or `box` with the keys that shape takes as a primitive (`pos`, `radius`, `radii`, `size`, `round`, `a`, `b`, `radiusB`, `rot`). The layer is full inside it and fades out across `falloff`. |
| `falloff` | With `region` only: the width in metres of the region's edge, `scale` when absent. |

A pattern without `flow` is the same in every direction, which reads as clay, stone or bark. Feather barbs, scale rows, wood grain and the plates down a tail run one way across a surface; `flow` gives them that way:

- `{tube: true}` follows the centre line of the tube the layer is on, round every bend: the pattern's coordinates are the length along the centre line and the offset from it in the tube's own cross-section frame, so rings of `stripes` stay square to the tube and stretched noise runs along it. A point is measured from the sub-segment nearest it, so on the inside of a tight bend the pattern can jump a little where the nearest sub-segment changes.
- `{axis: [x, y, z]}` is one direction in the frame the layer is evaluated in: the primitive's own axes after `rot`, or the group's frame.
- `{toward: [x, y, z]}` runs out from a point written like a region's `pos`, relative to the primitive's centre or in the group's frame: `stripes` become rings about it and stretched noise rays from it. Across the flow the pattern has its `scale` at the point's distance from the centre (at least `scale`), and grows or shrinks in proportion nearer or farther, so place the point at or beyond the surface rather than at the centre.

The pattern is stretched in space, so on the surface it is stretched along the flow's direction within the surface; where the flow runs straight into the surface rather than along it, the pattern there is the same in every direction. Here a tail carries scale plates that stretch along it and a row of grooves across it:

<!-- kiln: tail.sculpt.yaml -->
```yaml
version: 1
name: tail
resolution: 128
color: '#5f7a4a'
primitives:
  - shape: tube
    from: [0, 0.1, 0]
    to: [0.6, 0.1, 0]
    bend: [0, 0.12, 0]
    radius: [[0, 0.06], [1, 0.015]]
    detail:
      - type: cracks
        amplitude: 0.004
        scale: 0.03
        flow: {tube: true}
        stretch: 1.6
      - type: stripes
        amplitude: 0.002
        scale: 0.06
        flow: {tube: true}
```

- A primitive's detail lives in the primitive's own frame: the pattern, `dir` and `region` are measured from its `pos` (a capsule's midpoint, a tube's centroid) along its own axes after `rot`, so the detail moves and turns with it, and `kiln fit` moving it does not make the pattern swim. A mirrored primitive and its reflection take the detail once, after they are joined, with the pattern of the primitive's own side reflected onto the other, so the mesh stays exactly symmetric; a primitive centred on the plane gets one pattern reflected at the plane, which leaves the same faint crease on the plane as a group's detail. Each copy of a `repeat` carries the detail moved, turned and scaled with it, its `amplitude` and `scale` included, with its `seed` raised by the copy's index so no two copies look the same.
- A group's detail moves the group's whole blended surface, in sculpt space, or in the group's `frame` when it sets one, so a pose that turns the members carries the pattern with them; with the document's `mirror` its pattern is reflected at the plane, which leaves a faint crease on the plane where the pattern meets its reflection.
- Document-level `detail` moves the whole sculpt's folded surface in sculpt space (reflected across the document's `mirror` plane when set), expanding the sampled grid and every separate shell's grid by its amplitude.
- In a `surface: separate` group the detail moves the shell's surface: the shell's grid grows to hold it, and `sculpt-detail-undersampled` measures a layer against the shell's own voxel and names the group's `resolution`.
- Detail is part of the surface, so it is bounded exactly: the sampled box grows by the amplitudes, colours and bone weights follow the moved surface, and `kiln compare` and `kiln fit` see it. `snap` targets the surface without detail, so a snapped part sits within the target's amplitude of the surface the mesh draws.
- The grid has to sample the pattern: a mesh layer needs at least 4 voxels across its `scale` and 2 across its finest octave (`scale` / `lacunarity`^(`octaves` − 1)), and `kiln sculpt` warns `sculpt-detail-undersampled` on a layer that has fewer, naming the resolution that samples it. Detail adds a few noise evaluations per sample for each layer near the surface, so the stone above takes about as long as without it.

Detail finer than the mesh should hold, such as pores, fine wrinkles or scales on a game asset with a triangle budget, belongs in a normal map. With `-normal-map` (`auto` by default), `kiln sculpt` bakes one into a `.glb`: over the same unwrapped UVs as `-color-texture`, each texel looks along the mesh normal, out to a cage on either side, for the surface the field gives with every layer, `layer: normal` included (a separate shell's texels search that shell's own surface, so a shell lying close to another surface never takes its normals), and stores that surface's normal in the tangent frame the `.glb`'s `TANGENT` gives the vertex, the frame NSGo Game and other glTF viewers shade the map with. So the map also restores mesh detail that `triangles` or `-decimate` took off the mesh. Here the lumps are meshed, while the ridged wrinkles exist only in the 512-texel map of a 3,000-triangle mesh, which gives their finest octave about 2.6 texels:

<!-- kiln: pebble.sculpt.yaml flags=-normal-map,512 -->
```yaml
version: 1
name: pebble
resolution: 96
triangles: 3000
color: '#8a8378'
primitives:
  - shape: ellipsoid
    pos: [0, 0.2, 0]
    radii: [0.3, 0.2, 0.25]
    detail:
      - type: fbm
        amplitude: 0.012
        scale: 0.12
        seed: 4
      - type: ridged
        layer: normal
        amplitude: 0.004
        scale: 0.03
```

- `-normal-map auto` bakes a 1024-texel map, or 2048 when the UV charts do not fit or when 1024 would give a normal layer fewer than 2 texels across its finest octave, whenever the sculpt has a `layer: normal` layer and writes a `.glb`; a sculpt with mesh layers only is not baked. A size, a power of two from 64 to 4096, bakes at that size whatever the layers, and `off` bakes nothing. When the colours are baked too, both textures share one atlas and one size: an explicit size on either flag sets it, and two different explicit sizes are a usage error.
- `-json` reports `normalMap` with its `size`, the `coverage` of its texels by triangles, the `cage` in metres each texel searched to, and the `misses`: texels whose search found no surface, which take the normal of the nearest surface point instead. More than 1% of misses is a `sculpt-normal-map-miss` warning, usually a part decimated so far that its mesh no longer lies near its surface. A normal layer that is not baked, with `-normal-map off` or an `.obj` or `.stl` output, is a `sculpt-detail-unbaked` warning.
- A texel samples the pattern once, so a normal layer needs about 2 texels across its finest octave on the surface; finer detail aliases into noise. Every chart gets the same texels per metre, so a small part, such as an eye or a claw, gets few texels in all, and a fine layer on it needs a large map. `-json` reports each normal layer in `normalMap.layers`: its `path`, the wavelength of its `finest` octave in metres and the `texels` across it, measured on the triangles the layer moves (those within the primitive's or group's `k`, or two voxels, of its own surface, inside its `region`). A layer with fewer than 2 is a `sculpt-normal-map-coarse` warning on its line, whose fix names the map size that would carry it, or says that none up to 4096 does.
- `kiln sculpt -preview`, `-shading matcap` and `-shading clay` draw the map, so the preview shows the baked detail; `-shading ao` does not.
- A boned sculpt is baked at its rest pose; NSGo Game skins the map's tangents with the normals, so the detail follows the pose.

### Baking AO and ORM maps

`kiln sculpt` can also bake deterministic SDF **Ambient Occlusion** (`-ao-map`) and packed **ORM** (`-orm-map`: R = occlusion, G = roughness, B = metallic) maps onto the same shared UV atlas and size as `-color-texture` and `-normal-map`:

- `-ao-map auto|off|<size>` marches the detailed SDF (including `layer: normal` detail layers and respecting `surface: separate` shells) along the surface normal and four 45° hemisphere directions at each covered texel, dilating charts by 4 texels to prevent seam bleeding. `auto` (the default) bakes at 512 texels (up to 2048 if the UV charts need more room, or matching another explicit map size) whenever the sculpt declares `aoRadius`, `aoStrength` or `aoDarken` or when `-orm-map` bakes; sculpts without those settings write the same bytes as before. `-ao-radius` and `-ao-strength` override the document's `aoRadius` and `aoStrength`.
- `-orm-map auto|off|<size>` bakes a linear `metallicRoughnessTexture` per texel, smoothly blending per-material `roughness` and `metallic` across each primitive's `colorBlend` band (eliminating triangle-edge material seams on decimated meshes) and evaluating 6-point SDF Laplacian curvature for `curvatureRoughness` modulation. Unless `-ao-map off` is given, AO is packed into the ORM image's R channel and both `occlusionTexture` and `metallicRoughnessTexture` reference that single embedded PNG. `auto` bakes whenever `curvatureRoughness` is set.
- When `aoDarken > 0` and AO is baked, `-color-texture auto` automatically bakes a base-colour texture with linear crevice darkening applied before sRGB encoding.
- `-json` reports `aoMap` (`size`, `coverage`, `radius`, `strength`, `meanAO`, `minAO`, `packedInORM`) and `ormMap` (`size`, `coverage`, `meanRoughness`, `meanMetallic`, `meanCurvature`, `hasAO`). All explicit map sizes across `-color-texture`, `-normal-map`, `-ao-map` and `-orm-map` must agree, and exporting a sculpt with AO/ORM settings to `.obj` or `.stl` reports `export-attribute-dropped`.

### Shape keys

Bake a standalone facial clip with `kiln clip face head.glb -expressions face.animation.yaml -name smile -o talking.glb`. No skeleton is needed. To combine it with motion, pass the same `-expressions` file to a clip operation such as `kiln clip idle hero.glb -expressions face.animation.yaml -o idle.glb`.

<!-- kiln: face.animation.yaml -->
```yaml
type: animation
version: 1
length: 1
tracks:
  - property: morph.blink
    keys: [{time: 0, value: 0}, {time: 0.36, value: 0}, {time: 0.43, value: 1}, {time: 0.54, value: 0}]
  - property: morph.jawOpen
    keys: [{time: 0, value: 0}, {time: 0.25, value: 0.7}, {time: 0.6, value: 0}]
```

Use numeric morph tracks only. An optional `target` selects a glTF node by name. Otherwise a track applies to every mesh node with that shape. Kiln samples the file in seconds at the output frame rate, looping it when `loop: true` or holding the last key. A body clip keeps its own duration and unkeyed shapes. Reverse and retime follow source time, mirror swaps recognized left and right shape names, loop eases back to the first weights, and join blends toward the next clip’s weights or the model defaults. Spring baking preserves the shape tracks.

A blink, a smile or an open jaw that an animation dials in by weight is a shape: a named change to the sculpt's frames and primitives, which `kiln sculpt` writes into the `.glb` as a morph target of the same name, at weight 0. Here the lids grow down over the eyes and the jaw frame turns open:

<!-- kiln: face.sculpt.yaml -->
```yaml
version: 1
name: face
resolution: 64
smoothness: 0.02
color: '#d9b89c'
mirror: x
frames:
  - {name: jaw, pos: [0, 0.03, 0.02]}
primitives:
  - {name: head, shape: ellipsoid, pos: [0, 0.1, 0], radii: [0.1, 0.12, 0.11]}
  - {name: eye, shape: sphere, pos: [0.04, 0.13, 0.09], radius: 0.022, color: '#f4f4f0', k: 0.004}
  - {name: lid, shape: ellipsoid, pos: [0.04, 0.145, 0.088], rot: [-0.5, 0, 0], radii: [0.028, 0.012, 0.026], k: 0.004}
  - {name: chin, shape: ellipsoid, frame: jaw, pos: [0, -0.01, 0.06], radii: [0.06, 0.03, 0.045]}
shapes:
  - name: blink
    primitives:
      lid: {radii: [0.028, 0.03, 0.026], move: [0, -0.01, 0.003]}
  - name: jawOpen
    frames:
      jaw: {rot: [0.25, 0, 0]}
```

| Key | Meaning |
| --- | --- |
| `name` | The morph target's name, made of letters, digits, `_`, `.` and `-` and unique among the shapes; required. |
| `frames` | Frame names mapped to the `pos` and `rot` (or `x`, `up` and `lookAt`) that replace the frame's own, applied over any `-pose` as a pose's entries are over the frame. |
| `primitives` | Primitive `name`s mapped to the change: `move` is added to the primitive's `pos`, a capsule's `a` and `b`, or a tube's points, `from` and `to` or strand `guides`, in the coordinates the primitive is written in; any of `pos`, `rot`, `radius`, `radiusB`, `tubeRadius`, `radii`, `size`, `round`, `a`, `b` and `k` that shape the primitive's surface replace its own (a tube takes `move`, `rot` and `k`, a panel `move`, `pos`, `rot` and `k`). |

The mesh is built once, from the sculpt as written; the shapes never change its vertices, only add targets to them. For each shape kiln compiles the sculpt with the shape applied, so snaps, mirrors and frames follow the change, and carries every final vertex onto that surface: first with the primitives the shape moves or turns, blended by how much each shapes the surface at the vertex over a band at least as wide as the farthest the primitive travels, then onto the shape's surface by Newton steps along its gradient. The offset is the change between the vertex's places on the two surfaces, so smoothing, decimation and the split by material carry over, the normal turns with the surface, and a vertex the shape does not reach keeps an offset of exactly 0. glTF applies morph targets before skinning, so a shape and a bone pose combine.

- A shape moves and reshapes what is there. One that adds or removes a piece, or opens or closes a hole, cannot be followed by the same vertices, and one that pushes a part through another folds the surface; `sculpt-shape-unmatched` and `sculpt-shape-self-intersect` report them, and `sculpt-shape-no-effect` a shape that moves nothing, such as one changing a buried primitive or moving a snapped one, which snaps back.
- A mirrored primitive changes on both sides; a wink needs `mirror: false` and a primitive for each eye.
- `-json` lists under `shapes` each shape's `vertices` moved and `maxMove`, and `-preview-shape <name>` draws the preview with that shape at full weight, framed as at rest.
- Only a `.glb` carries morph targets, including a `kiln assemble` output with the sculpt as a part; another format leaves the shapes out with `sculpt-shape-dropped`.
- `kiln mesh` keeps a model's morph targets: `-decimate`, `-target-tris`, `-subdivide`, `-unwrap-uv` and every `-lods` level give each new vertex the offsets of the closest point of the surface they were measured on, and `-normalize-size`, `-center` and `-ground` scale them with the mesh. `-repair`, `-mirror`, `-smooth`, `-taper`, `-twist` and `-bend` would move vertices away from that surface, so they are refused on a part with targets (`mesh-modifier-unsupported`).
- A shape without a name or named twice, one that changes nothing, names a frame or primitive the sculpt lacks, changes a paint primitive or a key the primitive's shape does not read, and a change the sculpt cannot compile (named as the shape's) are each an error on the line at fault.

#### Preset face shapes

`kiln mesh -add-shapes visemes,arkit` adds the standard lip-sync and face-capture sets to a head, sculpted or imported, so a runtime that drives those names finds them: `visemes` the 15 Oculus visemes (`viseme_sil`, `viseme_PP` ... `viseme_U`) and `arkit` ARKit's 52 blend shapes (`eyeBlinkLeft` ... `tongueOut`), Left being the face's own left.

```sh
kiln mesh head.glb -add-shapes visemes,arkit -o out/head-face.glb -json
```

The model must stand Y up and face +Z or -Z. kiln slices it to find the head (above the neck, when there is one), takes the side whose profile has a nose as the front, the chin where that profile falls back toward the neck and the lips at the profile's notch below the nose, and places eyes and brows by a head's usual proportions. `-json` reports them under `face`, with `measured` listing the landmarks read off the surface rather than placed by proportion. Each ARKit shape moves soft regions around those landmarks by a fixed share of the face's height, `jawOpen` turns everything below the lips about a hinge below the ears, and each viseme is a mix of ARKit shapes; `viseme_sil`, the rest pose, moves nothing.

- The shapes are approximations to start a face rig from, not a finished one: check them at full weight against the landmarks before shipping, and expect an artist pass on a hero face. A blink presses the region above the lid line down instead of sliding a lid over the eye, the eye-look shapes shift the eye's surface (a separate eyeball mesh is moved, not turned), and `tongueOut` only pushes the lower lip, since a head rarely has a tongue to move. A head without a mouth opening stretches over `jawOpen` rather than parting its lips.
- Landmarks that miss, on a stylized head without a nose or a model lying down, misplace every shape; turn the model upright first, and read `face` to see where kiln put them.
- The `.glb` stores each target for every vertex of a mesh it moves, so the 67 shapes on a 10,000-vertex head add about 16 MB ([nsgo-game#3886](https://github.com/nsgo-dev/nsgo-game/issues/3886)); decimate first, or add only the set you use.

A scene sets a weight with `morphWeights` on the object, and a cutscene keys it as `morph.<name>`:

<!-- kiln: face.scene.yaml -->
```yaml
version: 4
name: Face
layers:
  - name: stage
    objects:
      - id: view
        "y": 0.13
        posZ: 0.42
        camera:
          fov: 30
          current: true
      - id: key
        "y": 2
        posZ: 2
        rotX: -0.7
        light:
          kind: directional
      - id: face
        model: face.glb
        morphWeights: {jawOpen: 0.3}
```

<!-- kiln: blink.animation.yaml -->
```yaml
type: animation
version: 1
length: 0.4
tracks:
  - property: morph.blink
    keys: [{time: 0, value: 0}, {time: 0.15, value: 1}, {time: 0.4, value: 0}]
```

<!-- kiln: blink.cutscene.yaml scene=face.scene.yaml -->
```yaml
version: 2
kind: timeline
scene: face.scene.yaml
length: 400ms
tracks:
  - id: blink
    kind: animation
    target: face
    clips:
      - {start: 0s, duration: 400ms, animation: blink.animation.yaml}
```

`-add-shapes vrm` adds VRM's 17 expressions to a generated character whose face is painted on its texture, as image-to-3D models paint anime faces, rather than modelled: kiln renders the head from the front, finds the skin, the eyes and the mouth on it, and reports them under `face.painted`. The expressions move a `FaceDecals` mesh riding `Head`, never the face: patches of the painted irises and brows, which the look shapes, `surprised` and the brows of `angry`, `sad` and `happy` slide over the face; eyelids shaded from the skin above the eye to the skin below it that close over the painted eye and its lashes, not over hair painted beside it or the ear, with a tapered lash stroke, straight for `blink` and arched for `happy`; and a cover over the painted mouth with a small smile stroke at rest, which the mouth shapes open into a drawn mouth. The decal is laid on the face's surface, risen over modelled lashes, and drawn from a texture sized to the face (`face.painted.decalTexture`) that blends over it and shades as the face does, with the roughness and metalness under each texel and the face's own toon look, in the `.glb` and the `.vrm`. Given with `vrm`, the `arkit` and `visemes` sets move the decal too, along with the face under it, so `eyeBlinkLeft`, the eye looks, the brows, `jawOpen` and the mouth shapes and visemes close the same lids and open the same mouth for an app driven by face tracking or lip sync. The model must be rigged, since the head is found from its `Head` and `Neck` joints, and a head with no skin-coloured front is refused.

`-face-parts <front.png>` replaces such a face instead of covering it, from the concept's front view: kiln reads the eyes, lashes, brows, mouth and blush off the image as shapes, lays the image over the model's head, and builds a `FaceParts` mesh in its place, a head template measured from the model's face, tucked under its hair, with eyelids closing over eyeballs, a lip seam and a nose, and the eye whites, irises, lash strips, brows and mouth drawn again on a sharp atlas as meshes over it. It adds `Jaw`, `RightEye` and `LeftEye` joints under `Head`, whose eyes the VRM's `lookAt` turns, removes the model's face triangles under the template and the hair's around the eyes that carry painted face, and the `-add-shapes` sets move the parts alone: lids that close over the eyes, which sink as they shut, a mouth that opens into its cavity, and brows; `vrm` also adds `neutral`. It needs `-add-shapes`, a rigged model and its front view; `-face-blush=false` leaves the cheeks unpainted. The report's `faceParts` gives the scale the image was laid at, the eyes' and mouth's places and what was removed.

`-hair-parts <back.png>` goes on to replace the model's hair, from the front view and this back view: kiln reads the hair off both views, sweeps a shell over the head template as wide as the views' hair, and hangs an anime clump down it to each tip along the hair's lower edge outside the fringe, forked into strands that wave and curl to points toward their ends, over a darker cap that stops inside the template's painted hair over the forehead, so no hard edge crosses it, with locks reaching round under the chin where the views show them. The fringe is swept instead: parted on the side where the front view shows more forehead, its strands fan from the parting diagonally across the forehead into points of varying length at the far brow and temple, two sweep over the crown down the parting's side, leaving the forehead there bare, a couple of thin ones fall between the eyes, and a lock hangs down the far temple over the ear; a curled strand stands up from the crown as an ahoge. The clumps carry a cel hair texture, flat with a darker under-face and a soft, broken highlight, the front view's hairpin is kept as a gem and pearls on the head, and the model's own hair, now under the clumps, is removed, along with what the model leaves pressed to the neck when it stands on a template body. Each clump, or a few neighbours past the joint budget, gets a three-joint chain `Hair<n>_0` to `_2` under `Head`, and the VRMC_springBone setup gives them colliders measured inside the head template and the body, so they never touch them at rest; the side locks and fringe are stiffer. It needs `-face-parts` and a rig without hair chains; `-hair-kinds` builds only some kinds. `-hair-from mesh` rebuilds the model's own hair instead of reading it off the views: it drops the skin and hairpin colours spilt onto it, its islands and what hangs below the views' hair, smooths it into the hair's body, sweeps a clump from each lock's end up its shortest path to the crown, removes only the model's hair and what stands outside the scalp above the chin, and reports `meshFrontIoU` and `meshBackIoU`, how much the result and the model's hair overlap. The report's `hairParts` gives the tips, the clumps hung from them and all the clumps by kind, the chains and joints, and how much the hair seen from in front and behind overlaps each view's hair, drawn beside the output as `-hair-front.png` and `-hair-back.png`.

#### Shapes from a deformed copy

A model that is not a sculpt, such as an imported mesh, a CAD part or a whole `kiln assemble` output, takes a shape from a copy of itself deformed elsewhere: by `kiln mesh -bend`, `-twist` or `-taper`, or posed in another tool and written with the same vertices. `kiln mesh -add-shape name=file`, repeatable, adds a morph target that moves each vertex to where the copy holds it at rest, before the other modifiers, so decimation and `-lods` carry it:

```sh
kiln mesh visor.glb -bend x:30 -o out/visor-open.glb
kiln mesh visor.glb -add-shape open=out/visor-open.glb -lods 1,0.5 -o out/visor
```

- The copy must hold the model's visible meshes, parts and vertices in the same order; offsets are taken at rest in world space and brought into each part's own space, its skin's bind space when skinned, so the target works under any pose. A drawable the copy leaves in place gets no target.
- `-json` lists under `shapes` each target's `vertices` moved and `maxMove`. A copy with other vertices, one that moves nothing or a name the model already has is a usage error, as is an output other than `.glb`.
- Deform the model before any shapes are added: a deformer is refused on a part with targets.

### Rigging a sculpt

With `bones`, `kiln sculpt` writes a skinned `.glb`: a joint node per bone, named by the bone, under the mesh's root, and a glTF skin binding every vertex to at most four bones.

<!-- kiln: leg.sculpt.yaml -->
```yaml
version: 1
name: leg
resolution: 32
smoothness: 0.04
skinBlend: 0.08
color: '#c8a080'
bones:
  - name: hip
    head: [0, 1.0, 0]
    tail: [0, 0.55, 0]
  - name: knee
    parent: hip
    head: [0, 0.55, 0]
    tail: [0, 0.1, 0]
  - name: ankle
    parent: knee
    head: [0, 0.1, 0]
    tail: [0, 0.0, 0.15]
primitives:
  - shape: capsule
    a: [0, 1.0, 0]
    b: [0, 0.55, 0]
    radius: 0.09
    radiusB: 0.07
    bone: hip
  - shape: capsule
    a: [0, 0.55, 0]
    b: [0, 0.1, 0]
    radius: 0.07
    radiusB: 0.05
    bone: knee
  - shape: ellipsoid
    pos: [0, 0.05, 0.06]
    radii: [0.06, 0.05, 0.12]
    bone: ankle
```

A vertex's weights follow the same blend as its colour: each primitive's share of the surface goes to its bone, a `subtract` or `intersect` with a `bone` owning the surface it cuts (a mouth bound to a jaw) whether or not it sets `color` or `material`, and a cut without one leaving the weights of what it cuts, so the thigh follows `hip` alone and the knee blends `hip` into `knee` across the band. The band is `skinBlend` wide wherever that is wider than the primitives' `k`, so a hard joint still bends smoothly without changing the surface. The share of a primitive without a `bone` is spread over the bones nearest it, by distance to each bone's segment from `head` to `tail`, mostly to bones within four `skinBlend` of the vertex and smoothly to the rest by inverse-square distance, and a sculpt whose primitives bind no bone is weighted that way throughout. Each vertex keeps its four strongest bones. Weights and joints are evaluated after the modifiers, so `-center`, `-ground` and `-normalize-size` move the joints with the vertices, and `-json` reports `bones`, each with the vertices it influences, and `maxInfluences`; the skin checks of `kiln inspect -skins` run on the result, and an `.obj` or `.stl` keeps only the rest pose.

A joint's rest axes are the sculpt's, so `rotX` on a bone lying along X twists the arm about its length. With `orient: bone` the joint's +Y runs along the bone and its +Z faces the front (+Z, or +Y for a bone along Z), so a positive `rotX` swings any limb forward and `rotZ` swings it sideways, whichever way it points; the mesh, the weights and the rest pose stay the same, and `kiln retarget` takes either.

A scene loads the file with `model:`, and a cutscene poses the bones by their node paths, `<object>/<bone>`, as it poses any glTF model's joints:

<!-- kiln: runner.scene.yaml -->
```yaml
version: 4
name: Runner
layers:
  - name: stage
    objects:
      - id: view
        "y": 0.6
        posZ: 3
        camera:
          fov: 45
          current: true
      - id: key
        "y": 5
        rotX: -0.7
        light:
          kind: directional
      - id: hero
        model: leg.glb
      - id: ball
        "y": 0.35
        posZ: 0.45
```

<!-- kiln: kick.cutscene.yaml scene=runner.scene.yaml -->
```yaml
version: 2
kind: timeline
scene: runner.scene.yaml
length: 1s
tracks:
  - id: kick
    kind: ik
    upper: hero/hip
    lower: hero/knee
    end: hero/ankle
    clips:
      - {start: 0s, duration: 1s, easeIn: 500ms, target: ball, pole: [0, 0.6, -1]}
```

The ankle reaches the ball, as `kiln inspect runner.scene.yaml -anim kick.cutscene.yaml -track hero/ankle` shows. `kiln init -template skinned` writes a boned figure with its scene and a walk cutscene that swings one leg and solves the other by `ik`; build `rig.glb` with `kiln sculpt rig.sculpt.yaml -o rig.glb` before checking or rendering it. NSGo Game draws a skinned part's vertex colours, so a boned sculpt whose primitives' colours differ keeps them in kiln and in the game while a cutscene bends it; `-color-texture` with a size bakes them into a texture instead, for crisp colour edges on a decimated mesh.

`kiln sculpt` decodes the file strictly: an unknown or misspelt key, a value of the wrong type, a version other than 1, a number that is not finite, a `color` that is not `'#rrggbb'`, a `roughness` or `metallic` outside 0 to 1, a material without a name, named `default` or declared twice, a `material` no entry of `materials` names, a tube with fewer than 2 or more than 256 points, two consecutive points (or a closed tube's last and first) within 1e-6 m of each other, a negative `radius` or `width`, every `radius` and `width` 0, an `up` of zero length or along the curve at its first point (the fix names a perpendicular), `closed` with fewer than 3 points, `pos`, `radius`, `radiusB`, `tubeRadius`, `radii`, `size`, `round`, `a` or `b` on a tube, `points`, `up` or `closed` on any other shape, tubes needing more than 65,536 straight pieces, a bone without a name, declared twice, named with `/` or `#` or like the mesh or its root node `main`, with its tail at its head or a `parent` not listed before it, more than 128 bones, a `bone` or `mirrorBone` no bone names (or any `bone` without `bones`), a `mirrorBone` on a primitive that is not mirrored, a `skinBlend` that is not positive, a `colorBlend` that is negative, a `resolution` outside 12 to 1024 or one whose surface would sample more than 8 million triangles, a negative `triangles`, a group without a name or declared twice, a group `op` other than `union`, `subtract` or `intersect`, a group `k` or `colorBlend` that is negative or not finite, a group `surface` other than `fused` or `separate`, `surface: separate` on a `subtract` or `intersect` group, a group `shells`, `resolution`, `smooth` or `blend` without `surface: separate`, a `shells` other than `group` or `member`, a group `resolution` outside 12 to 1024, a group `smooth` outside 0 to 50, a member of a `shells: member` group that is not a union, a first primitive outside separate groups that is not a union (or a group holding it whose `op` is not), a snap to the main solid before any primitive outside separate groups, more than 256 groups, a `group` no entry of `groups` names, a group whose first member is not a union, a group holding the first primitive whose `op` is not a union, a `k`, a `group` or `sharp` on a paint primitive, a paint primitive with neither `color` nor `material`, a `snap` key other than `gap`, `dir`, `mode`, `to` and `reach` or written twice (merge keys `<<` resolve as anywhere else in the file), a `snap` that is neither such a mapping nor `false` on a tube point, `snap: false` on a primitive, a snap `mode` other than `onto`, `outside` or `inside`, a zero-length `dir`, a `reach` that is not positive, a snap on the first primitive, a `to` no entry of `groups` names or naming a group with no member before the snapping primitive, a snap that finds no surface within its reach, two consecutive tube points snapped together, a `repeat` key other than `count`, `offset`, `rot`, `scale`, `pivot`, `color`, `ease`, `along`, `t`, `align`, `closed`, `alternate` and `jitter`, a repeat `count` outside 2 to 256 (or absent), a repeat `scale` that is not positive, an `ease` other than `linear`, `in`, `out` and `inOut`, repeat keys whose t is outside 0 to 1 or not increasing, an `along` that names no primitive, names one that is not a tube or a tube that repeats or snaps, or lists fewer than 2 or more than 256 points or two consecutive points together, `t`, `align` or `closed` without `along`, a `t` outside 0 to 1 or with both ends equal, an `align` other than `tangent` and `none`, `closed` with a named tube or fewer than 3 points, a `pivot` with `along`, an `alternate` key other than `every`, `first`, `offset`, `rot`, `scale` and `color`, an `every` outside 2 to the count, a `first` that is not a copy's index, more than 4,096 primitives once repeats are expanded, a frame without a name, named `default` or declared twice, a frame `parent` not listed before it, a frame `scale` that is not positive, a frame or pose entry whose `rot` and `x` or `lookAt` both set its orientation, with both `x` and `lookAt`, or with `up` but neither, a zero `x` or `up`, an `up` parallel to the frame's +X, a `lookAt` at the frame's own `pos`, more than 256 frames, a `frame` on a primitive, group or bone that no frame names, a pose naming a frame no frame names, a tube point's `frame` no frame names, `rot` or `repeat` on a tube whose points name frames, a `-pose` the file's `poses` do not name (the message lists them), the [character detail](#character-detail) keys out of their ranges, `strands` with a tube's `points`, `from`, `to`, `snap`, `rot` or `closed`, a panel with `radius`, `size`, `a` or `b`, `aspect` without `wrap` or a corner radius longer than half its edges, `strands`, `gather`, `gradient` or `bones` on anything but a tube, a fractional gather `count` on a closed tube, `gradient` or `bones` with the points' own `color` or `bone`, `bones` on a mirrored tube, and a first primitive that is not a union are each an error diagnostic on the line at fault, and nothing is written. After extracting the surface it applies `-smooth` (2 Taubin iterations unless given) and the optional `-decimate`, `-target-tris` (or the file's `triangles`), `-unwrap-uv`, `-center`, `-ground` and `-normalize-size`, and reports the mesh's topology, with `-json` also reporting the `resolution`, the `voxel` edge in metres, the `sampledTriangles` the surface had before decimation (every surface's together, with each separate shell's own grid and triangles under `shells`) and, with a sharp primitive, the `featureVertices` placed on its creases and corners across every surface; `-color-texture` with a size, or `auto` when `aoDarken` darkens the colours, also unwraps the UVs, packed for the texture.

The topology `kiln sculpt` reports, like `kiln inspect -topology`, counts the mesh's `shells`, its pieces connected through vertices welded by position, and lists them in `shellList`, largest first, each with its `triangles`, `bounds` and `centroid`: a mesh can be watertight and still be several pieces. On the final mesh `kiln sculpt` then finds the primitive owning each vertex, the one with the largest share of the shape weights (the weights bones follow), and reports them under `owners`, each primitive (each copy of a repeated one) with its `field`, `name`, `line`, `vertices` and `vertexShare`. Every piece of the main solid but the largest is a `sculpt-fragment` warning on the line of the primitive owning its centroid, giving its size and its gap to the largest piece, with a fix naming the resolution or thickness that keeps it joined, or how far to move the primitive; the two pieces a mirrored primitive leaves, mirror images of each other, are one warning that says so, and a piece of a mirrored primitive without its image names the side it is on; the shells of `surface: separate` groups are meant to stand apart and are not counted. A `sculpt-thin-feature` warning stays a warning only for a primitive that owns a fragment or no vertex, and becomes an info for one that came out whole, and a union primitive owning no vertex is a `sculpt-primitive-buried` info.

### Params, seeds and variants

A sculpt or assembly file can name its numbers under `params:` and write any number as an expression of them, so one file yields a family of models. A param is a number or an expression of `seed` and the params before it; any number in the file can then be an expression too, in a string where it holds a comma inside a `[...]` list. Expressions take CAD's operators and functions plus `rand(lo, hi)`, a number in `[lo, hi)`, `randint(lo, hi)`, a whole number in `[lo, hi]`, and `jitter(x, amount)`, `x` moved by up to `amount` either way. Their values follow from `seed` (0 unless set) and the field they are written in, with list items named by their `name` or `id`, so inserting or editing other lines never moves them, and they are the same on every architecture.

<!-- kiln: rock.sculpt.yaml -->
```yaml
version: 1
resolution: 32
seed: 3
params:
  size: 0.2
  squash: rand(0.5, 0.9)
primitives:
  - {name: body, shape: ellipsoid, pos: [0, size * squash, 0], radii: [size, size * squash, size]}
  - {name: chip, shape: sphere, op: subtract, pos: ['jitter(0, size / 2)', size * squash * 2, 0], radius: size / 2}
```

`-param name=value` replaces a param on `kiln sculpt`, `assemble`, `check`, `inspect`, `render`, `views`, `draw` and `turntable`, and `-seed N` the seed on `kiln sculpt`, `assemble`, `check` and `inspect`; `kiln render`'s `-seed`, also the path tracer's, seeds a sculpt or assembly input too. A name the file does not declare is an error. `kiln sculpt -json` and `kiln assemble -json` report the `params` and `seed` the model was built with. An assembly's `params` and `seed` work the same way: a part's `params` set its `cad` or `sculpt` file's params, possibly from the assembly's own, and an assembly that sets a seed builds every sculpt part with it.

A build job in a `kiln batch` file builds variants of one file. Its `matrix` gives each param a list of values and `seeds` a list or a range `a..b`; every combination of the matrix's values (names in sorted order, the first outermost) is built with each seed, side by side on `-workers` workers, and `params` and `seed` fix the rest. Each output is named by its variant, such as `out/rock_size0.15_seed1.glb`, unless `o` places `{name}`, `{variant}`, `{seed}`, `{i}` or a param itself, and two variants writing one file stop the batch before it starts. `flags` passes the build command more flags. The batch then writes `out/<batch file name>.variants.json` (or `buildManifest`), listing every output in job and variant order with the params, seed and content hash it was built with; the same batch file writes the same files and manifest, whatever the number of workers. `kiln spec batch` lists every key of render and build jobs.

<!-- kiln: rocks.batch.yaml -->
```yaml
jobs:
  - name: rock
    build: rock.sculpt.yaml
    seeds: 1..20
    matrix: {size: [0.15, 0.25]}
    flags: [-resolution, '24']
```

`kiln check` takes several files or a directory, whose scene and model files it checks one by one, printing every finding and a total, or with `-json` one report with each file's outcome; it exits 1 when any file has an error.

## CAD files

A CAD file (`*.cad.yaml`) declares a parametric, watertight polyhedral hard-surface assembly compiled by `kiln cad` into multi-part `.glb`, `.obj`, `.stl`, `.3mf` or `.step` (use `kiln init -template cad` for a starter). Unlike voxel SDF sculpts, CAD solids keep exact double-precision polygonal faces, sharp crease edges, and deterministic manifold topology.

<!-- kiln: bracket.cad.yaml -->
```yaml
version: 1
name: bracket
units: mm
params:
  w: 80
  d: 50
  thick: 8
  boss_r: 14
materials:
  steel:
    color: '#8e99a4'
    roughness: 0.35
    metallic: 0.85
  brass:
    color: '#c9a24b'
    roughness: 0.3
    metallic: 0.9
parts:
  - name: base
    material: steel
    primitive: box
    size: [w, thick, d]
    align:
      y: {anchor: min, to: 0}
  - name: hub
    material: brass
    primitive: pipe
    outerRadius: boss_r
    innerRadius: boss_r / 2
    height: 14
    on: base
    align:
      target: base
      x: center
      z: center
```

- `units` defaults to `m` and accepts `mm`, `cm` or `in`, converted cleanly to metres on export.
- Kiln works +Y up, +Z front, +X right, as glTF does. `up: z` reads the file +Z up, as most CAD tools and Blender write it: every point, size, axis, rotation and selector bound keeps its meaning there (top and bottom are ±Z, front is -Y), and the result is stood up for export. Reports such as `contacts`, `kiln inspect` and drawings measure the exported, +Y-up solid.
- `.stl`, `.3mf` and `.step` are written Z-up, as slicers and CAD tools expect. `.3mf` and `.step` are in the declared unit (a 3MF of an `m` file is in millimetres); `.stl` and `.obj`, which declare none, are always in millimetres and metres, as kiln reads them back, with one named object or product per part and its base colour. A STEP file nests its parts as an assembly, placing each part and `kiln assemble` instance by its rotation and translation. A STEP part is a B-rep solid: faces of a cylinder, cone, sphere or torus, including holes and bosses cut by one, are written on that exact surface bounded by lines, circles and ellipses, coplanar triangles merge into planar faces with holes, and anything else, such as fillets, lofts, sweeps, gears, threads, intersecting curved faces or a non-uniformly scaled primitive, stays faceted. Cylindrical bores and bosses of meshes without CAD history, such as imported files and sculpts, are recognised from their facets. A part that is not closed and manifold is refused with `export-not-solid`.
- Numeric fields accept arithmetic expressions over `params` (`+`, `-`, `*`, `/`, `%`, `^`, parentheses, `pi`, `tau`, `e`, `sin`, `cos`, `tan`, `asin`, `acos`, `atan`, `atan2`, `sqrt`, `abs`, `floor`, `ceil`, `round`, `pow`, `min`, `max`, `deg`, `rad`, `clamp`, `hypot`).
- `-param name=value` on `kiln cad`, `inspect`, `check`, `draw`, `compare`, `render`, `views` and `turntable`, `params:` on an assembly's `cad` part and `params` in a `kiln batch` build job replace a top-level param's value, in the file's `units`, before the params computed from it, so one file builds at several sizes without editing it. A name the file does not declare is an error.
- Primitives and builders: `box`, `cylinder`, `cone`, `sphere`, `torus`, `pipe`, `extrude2d` (2D `profile` with optional inner `holes`), `revolve` (2D `[r, h]` profile around the up axis, auto-closing at `r=0`), `loft` (3D `sections`), `sweep` (2D `profile`, or `radius` for a circle, along a 3D `path` with rotation-minimizing frame, `endScale` and `twist`/`twistDeg`), `gear` (involute spur gear with optional `boreRadius`), `thread` (a plain helical screw thread from `radius`, `pitch` and `turns`, or with `size` an ISO 68-1 metric thread: `size: 8` in `mm` is M8, with the ISO 261 coarse `pitch`, `length` defaulting to twice the size, `hand: left`, ends chamfered to the minor diameter unless `chamfer: false`, and `internal: true` for the tool that taps a hole through a part `length` thick, countersunk at both faces), `text` (one line of the embedded Go fonts, `font` `regular`, `bold`, `italic`, `bolditalic`, `mono` or `monobold`, `size` the em height, extruded `depth` up and readable from above, placed by `textAlign` and centred on half the cap height; subtract it to engrave), and `mesh` (a `.stl`, `.obj`, `.glb` or `.gltf` `file`, relative to the CAD file, read in its format's own units and up axis as `kiln import` reads it and kept at its coordinates, so a downloaded part can be drilled or cut; it must be a closed outward manifold, and `repair: true` first welds it, drops degenerate and duplicate triangles, orients it outward and fills its holes, as `kiln mesh -repair` does). Primitives stand along the up axis; `axis: x|y|z` lays a cylinder, cone, pipe or thread along another, its ends then `cap` faces (`rim` on a pipe) rather than top and bottom.
- A 2D `profile` (and each of `holes`) is a list of `[x, y]` points, where `{arc: [x, y], radius: r}` draws the short arc from the previous point (counter-clockwise, or `cw: true`), `{arc: [x, y], through: [x, y]}` the arc through a third point, and `{fillet: r}` rounds the previous point's corner between two straight edges. It can instead be one shape centred on `center`: `{rect: [w, h], radius: r}` with rounded corners, `{circle: r}` or `{slot: [length, r]}` along x. Arcs are cut into `segments` pieces per full turn (48), and a revolve closes a shape onto itself.
- A sweep `path` is a list of points or an arc: `arc: r` or `ellipse: [rx, ry]` around `center` in `plane` `xy`, `xz` or `yz`, from `start`/`startDeg` (0 along the plane's first axis, turning toward its second) through `angle`/`angleDeg` (a full turn by default, which closes the sweep into a ring) in `segments` pieces.
- For a hanging cable, `path: [[-3,4,0],[3,4,0]]` with `sag: 0.55` lowers the midpoint by 0.55 file units along negative up. A positive drop samples a parabola in 24 spans between two horizontally separated endpoints. Use `endScale` for taper, since `pathScales` needs an explicit path.
- For a shaped sweep, `profileAxis` points the profile’s X axis along a vector projected onto the initial cross-section plane. Use `pathScales: [[0.2, 0.1], [1, 0.3], [0.02, 0.01]]` instead of `endScale` for a blade that widens, then tapers. Give one positive pair per path point after consecutive duplicates and the repeated closing point are removed. These are local X and Y multipliers, including on closed paths.
- For static game props, `kiln cad -palette-atlas` replaces separate part nodes with one GLB primitive and two textures. Each unique opaque base colour and metallic-roughness combination occupies a padded swatch. UVs within a swatch can overlap. Add `-vertex-ao 0.7` to darken sheltered vertices in linear `COLOR_0` without changing the swatches. Kiln traces 48 rays per vertex up to 8% of the model diagonal. Use `-ao-distance 0.4` to limit the ray length to 40 cm. On broad surfaces, `-ao-triangles 4000` lets Kiln sample edge midpoints and face centres and subdivide where the interpolated shadow misses detail. The cap includes the original triangles. A lower cap than the input count is an error. With refinement enabled, the JSON vertex and triangle totals describe the exported mesh and the part reports describe the original solids. Keep the default when parts need independent animation or paintable UVs.
- Rotations use `rot` in radians (matching Kiln scenes) or `rotDeg` in degrees (mutually exclusive). `mirror` accepts an axis (`x`, `y`, `z`), axis list or `[bool, bool, bool]` and flips face winding automatically.
- `on` seats a part flush against an earlier part's face (`top`, `bottom`, `left`, `right`, `front`, `back`, with optional `offset`); `align` aligns `min`/`center`/`max` on `x`/`y`/`z` to a target part or constant.
- `templates` define reusable parameterized part groups instantiated with `use` and `with`; `pattern` expands `linear` (`count`, `step`, `center`), `grid` (`count: [nx, ny, nz]` copies `step` apart on each axis, `center`), `points` (one copy moved by each offset in `points`) or `radial` (`count`, `axis`, `radius`, `startAngle`/`startAngleDeg`, `angle`/`angleDeg`, `rotate`) arrays.
- Sequential hard-surface modifiers and manifold CSG booleans run in a part's `ops:` pipeline (local part space, before `rot`/`move`/`on`/`align`/`pattern`) using semantic selectors instead of vertex/edge indices. `frame: world` on an op places the part first, so that op and every later one, tools included, work where the part ends up (the parent's space, world for a top-level part), before `pattern` repeats it:
  - Edge selectors: `all`, `sharp` (tagged crease or dihedral angle >= `minAngleDeg`), `vertical`, `horizontal`, `top_rim` and `bottom_rim` (every edge of a top or bottom face, hole rims included), `outer_rim` (top and bottom edges of the outer walls, never a hole's), or a list/mapping with `axis`, `material`, `tag`, `region` (`min`/`max`/`minX`..`maxZ`), and `invert`. An edge between coplanar faces is never bevelled.
  - Face selectors: `all`, `top`, `bottom`, `sides`, `rim`, `cap`, `planar`, `front`, `back`, `left`, `right`, `inner`, `outer`, or a list/mapping with `axis`, `normal`, `material`, `tag`, `region`, and `invert`.
  - Modifiers: `bevel` (`edges`, `width`, `segments`, `clamp`; a rounded bevel along a curved seam whose per-edge corners would not close, such as the one a boolean leaves between two cylinders, rolls a ball of radius `width` along it instead), `shell`/`solidify` (`thickness`, `openTop`, `openFaces`, `innerMaterial`), `inset` (`faces`, `amount`, `depth`, `material`, `sideMaterial`), `extrude` (`faces`, `distance`, `scale`, `material`, `sideMaterial`), crease-aware Catmull-Clark `subsurf` (`levels` 1..4, `crease`, `smooth`), `remesh` (`resolution` voxels along the longest side, 64 by default), which rebuilds a closed part as an even smooth triangle surface with the sculpt mesher, rounding edges finer than a voxel, `draft` (tilts vertical `faces`, `sides` by default, by `angle`/`angleDeg` about the `neutral` height, the part's bottom by default; a positive angle narrows the part upward and widens holes selected with `inner`, as a mould pulled along +Y needs) and `hull` (the convex hull of the part and any `part:`/`parts:` tools, such as two bosses joined into a link, with every input vertex it needs as a corner).
  - Manifold booleans: `union`, `subtract`, and `intersect` with inline `part:` or `parts:` (including `pattern:` arrays such as bolt-hole rings batched in a single BVH pass, with `self` available for `on`/`align`). `clearance: e` grows every tool by `e` first (negative shrinks it), for a fit tolerance. The walls a `subtract` cuts are `inner` faces, and coplanar faces come back joined into convex polygons, so selectors and later modifiers see one face per flat region.
- `kiln cad`'s `.glb` and `.obj` output, like an assembly's `cad` part without a `material` and a full-quality `pkg/kiln` build, carries packed, non-overlapping UV charts for a 1024-texel texture (`-uv-size` picks another, which the charts must fit; without it they grow up to 4096 texels to fit), so a texture or material remap applies without another step and `check -require-uv` passes. Each part takes whichever of two layouts leaves its least-resolved triangles more texels: planar charts, or its smooth regions unfolded flat triangle by triangle, which gives a cylinder, cone or fillet one chart at one texel density and a sphere or torus a few compact charts within 5% of it, where planar charts vary it by up to a fifth. CAD materials sample no textures, so the UVs do not change how the model renders.
- `kiln cad -json` reports pairwise assembly `contacts` (`INTERSECTING`, `CONTACT`, `NEAR_GAP`, `DISJOINT`) with exact 3D `clearance` and per-part `craftsmanship` (inward ray-sampled `wallThickness` and mid-plane cross-section area/loops); pass `-critique` to emit warning diagnostics for overlaps, near-gaps, and thin walls. Its lengths, areas and volumes are metres to 6 significant digits whatever the file's `units`, while diagnostics give lengths in those units.
- `kiln inspect -features` recognises each part's planar faces, cylindrical bores and bosses (through or blind), mirror symmetry planes and genus in the file's `units`, and `kiln draw` turns the part into a dimensioned third-angle SVG drawing in those units. Recognition needs at least 8 `segments` on a cylinder.

A mug written +Z up, its handle a circle swept along half an ellipse and its feet a grid placed in the world frame:

<!-- kiln: mug.cad.yaml -->
```yaml
version: 1
up: z
parts:
  - name: mug
    primitive: cylinder
    radius: 0.6
    height: 1.4
    move: [0, 0, 0.7]
    ops:
      - op: union
        part: {primitive: sweep, radius: 0.08, segments: 12, path: {ellipse: [0.42, 0.35], center: [0.55, 0, 0], plane: xz, startDeg: -90, angleDeg: 180, segments: 16}}
      - op: subtract
        part: {primitive: cylinder, radius: 0.48, height: 1.4, move: [0, 0, 0.14]}
      - op: union
        frame: world
        part: {primitive: cylinder, radius: 0.08, height: 0.1, move: [0, 0, 0.02], pattern: {kind: grid, count: [2, 2, 1], step: [0.6, 0.6, 0], center: true}}
```

### Fit and manufacturability

`kiln inspect` and `kiln check` measure the built geometry of a scene, sculpt, CAD model, assembly or imported `.glb`, `.gltf`, `.obj` or `.stl` model without rendering, at the pose being inspected:

```sh
kiln inspect bracket.cad.yaml -measure base,hub -contacts -section y=0.004 -section-svg out/bracket.svg -thickness -json
kiln check   bracket.cad.yaml -min-clearance 0.5mm -min-wall 2mm
```

- `-measure a,b` is the exact distance between the two objects' meshes, with the nearest point on each; meshes that overlap, including one wholly inside the other, report `intersecting` and `penetration`, how deep the deepest vertex of either lies in the other. Volumes count only for closed meshes; an open mesh such as a ground plane intersects only where surfaces cross.
- `-contacts` classifies every pair of objects as `kiln cad` does, with `-near-gap` setting the `NEAR_GAP` limit.
- `-section axis=value` cuts the model with an axis-aligned plane and lists its closed loops by object, holes with negative area; `-section-svg` draws them.
- `-thickness` casts rays inward along vertex normals, split at creases, and from face centres, and gives each object's thinnest wall with its location, 5th percentile and median. Rays that escape an open mesh are skipped, and on a coarse mesh corner rays inflate the median, so judge walls by `min` and `p05`.
- `check` on a model also reports what its build command would: `kiln cad`'s critique and parts that leak once exported, and `kiln sculpt`'s findings, measured on the surface before its smoothing and `triangles` budget. A model that fails to load is reported on the model file, and a glTF missing a file it references names that file.
- `render`, `views` and `turntable` take a model file in place of a scene, lit by the `-studio` rig unless the model brings lights and, for `render`, seen from the 3/4 camera of `-preview`. They and `check -budget` (with `-max-tris`, `-require-uv` and the other asset limits) see a `*.cad.yaml`, `*.sculpt.yaml` or `*.assembly.yaml` as the `.glb` its build command writes, so the triangles, UVs and bones are those of the shipped file. That build is kept in `<user cache dir>/kiln/builds` and reused while the kiln binary, the `-param` and `-seed` flags and the bytes of the file and of every file it references stay the same; `-no-cache` builds afresh, and `-json` says whether it did as `buildCache`: `hit`, `miss` or `off`. `kiln.Check` with `Budget`, and `kiln.Build` and `kiln.LoadAsset`, build a sculpt or assembly the same way, decimated, baked and merged as shipped.
- `inspect -json` reports what `check -budget` measures as `scene.asset`: the visible triangles, vertices, materials, draw calls (one per mesh part), bones and morph targets, each texture with its size and the material slots that sample it, their GPU memory estimated as RGBA8 and as 4x4 block compression (BC7 or ASTC, a byte per texel), both with full mip chains, and each textured part's texel density in texels per metre with `texelSpread`, the densest part over the sparsest. `-max-verts`, `-max-draw-calls`, `-max-texture-size`, `-max-texture-mb` (block-compressed) and `-max-texel-spread` limit them; `-pbr-ranges`, which every `-budget` preset turns on, warns on a material whose mean base colour lies outside sRGB 30 to 240 or whose metalness is mostly neither 0 nor 1.
- `check -min-clearance` fails on intersecting objects and on gaps under the limit, and `check -min-wall` on thinner walls, each on the line of the object, CAD part, assembly part or nearest sculpt primitive to change. Touching objects pass, as deliberate contact. Length flags take metres or a unit after the number (`0.8mm`), and a CAD file's findings give lengths in its `units`. An imported model has no lines, so its findings name the file and the glTF node.

`-print fdm|sla|sls` checks the model for 3D printing, each visible object a separately printed part, with +Y up the build direction unless `-print-up` names the side to put up, or `auto`:

```sh
kiln check   bracket.cad.yaml -print fdm -print-up auto
kiln inspect bracket.cad.yaml -print fdm -print-heatmap out/bracket-print.png -json
```

| Process | Wall | Pin | Hole | Overhang from vertical | Bridge | Clearance | Build volume (x, y up, z) |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `fdm` (0.4 mm nozzle) | 0.8 mm | 2 mm | 2 mm | 45° | 10 mm | 0.4 mm | 250 x 220 x 210 mm |
| `sla` | 0.5 mm | 0.5 mm | 0.5 mm | 45° | none | 0.5 mm | 145 x 185 x 145 mm |
| `sls` | 0.7 mm | 0.8 mm | 1.5 mm | no support | none | 0.3 mm | 165 x 300 x 165 mm |

- These are typical design-guide limits for a common machine of each kind; `-min-wall`, `-min-clearance`, `-print-overhang`, `-print-bridge`, `-print-min-hole`, `-print-min-pin` and `-print-volume` replace them for a particular printer.
- Watertightness is the topology check of `kiln cad`. Support area is the area of downward faces leaning past the overhang limit, projected on the plate, leaving out faces on the plate and flat undersides whose every line ends on walls going down within the bridge span. Walls and clearances are `-thickness` and `-min-clearance` held to the process's limits. A hole or pin is a gap or a solid narrow in two directions, so slots and fins count as walls.
- Automatic orientation tries the six axes and the twelve 45° tilts between them, and picks the one that fits the build volume, then needs the least support, then is lowest, the earlier in that list on ties. `inspect -json` lists every candidate under `print.orientations` and gives the rotation from the model as authored to the chosen one.
- `check` makes an error of an open mesh, a too-small hole, a too-thin pin or wall, a clearance under the limit and a model larger than the build volume, and a warning of supports and too-long bridges, whose fix names the orientation that needs less support.
- `-print-heatmap` renders the model at its print orientation from above and below, red where it needs support, orange on too-long bridges, blue on thin walls, magenta on thin pins and cyan in small holes.

### Game collision

`-collision` on `kiln mesh` and `kiln cad` fits colliders to the visible meshes and writes them into the `.glb` as collision-only nodes with the Godot-style names NSGo Game's glTF loader reads (`gltf.ParseNodeCollider`), so `physics3d.BuildGLTFColliders` builds them without a sidecar:

```sh
kiln cad  cup.cad.yaml -collision decompose -o out/cup.glb
kiln render out/cup.glb -colliders -o out/cup-colliders.png
kiln check out/cup.glb
```

| Mode | Node | Fit |
| --- | --- | --- |
| `hull` | `<name>-convcolonly` | One convex hull of every vertex. |
| `box` | `<name>-boxcolonly` | The smallest of the world-aligned, principal-axis and face-aligned boxes. |
| `capsule` | `<name>-capsulecolonly` | Along the box's longest side, the smallest circle round the section, long enough that the ends stay inside the caps. |
| `decompose[:N]` | `<name>-convcolonly.001` ... | Up to `N` convex pieces (32 by default, at most 64). |
| `bones[:capsule\|box]` | `<bone>-capsulecolonly` or `<bone>-boxcolonly` | For a skinned model, as `capsule` or `box` round the rest positions of the vertices whose largest skin weight is the bone's, one per bone. |

- `decompose` voxelizes the mesh and splits it with axis-aligned planes, worst piece first, at the plane that leaves the least empty space in the two hulls (of planes about as good, one across the piece's longest side, so a ring is cut into arcs rather than stacked into thinner rings), until no piece wastes more than 1% of the mesh's volume; touching pieces whose joint hull would stay under that are merged back. Each piece is the exact hull of the mesh clipped to its box, so a convex part stays one piece and the bracket above two. The result is the same on every run of one `GOARCH`.
- A hull keeps at most 256 corners, `physics3d.MaxHullVertices`, chosen farthest first.
- Box and capsule nodes carry their centre and turn in the node's translation and rotation, which is how the loader fits a body to them; convex nodes are in model space.
- `bones` hitboxes, for `kiln rig` output or a sculpt with bones, are children of their joints, so a hit is named after the bone it struck and a tool that moves the joints carries them along. NSGo Game reads them at the rest pose, as one compound body for the model. A bone whose vertices span no volume gets none, listed in `-json` under `collision.skippedBones`; a model without a skin is a usage error.
- NSGo Game makes a static convex hull of each convex node, and a scene object with the model and a `body3d` but no `collider3d` takes all the nodes as its shape, a compound when there are several, so a decomposed cup falls and holds what is dropped into it as one dynamic body. `body3d.modelColliders: false` gives the object NSGo Game's default box instead.
- `render -colliders` draws every collider node's edges, green, or amber for a trigger, dimmed where the model hides them. The nodes are never drawn otherwise, so a file renders as it did without them.
- `check` on a model with collider nodes voxelizes the mesh and the colliders at 96 cells along the longest side and reports how much of the mesh they cover, the volume they add outside it and how far they reach past it. A collider wholly outside the mesh is an error, one reaching past it by more than `-collider-tolerance` (5% of the longest side unless set) a warning, and covering less than 95% of the mesh a warning. Colliders are measured at the rest pose.

The cup above, 0.084 m³ of wall round a hollow: one hull adds 2.6 times its volume, 8 pieces about 70%, 16 pieces 15 to 20% and the default 32, which stops at about 20, under 10%, none of it more than 5 mm from the wall. Rounding differs between architectures, so the pieces and these figures do too, by a few points.

### Baking high-poly detail to low-poly PBR maps

`kiln bakemaps` projects any high-poly mesh (`*.cad.yaml`, `*.sculpt.yaml`, `*.scene.yaml`, `.glb`, `.gltf`, `.obj`, or `.stl`) onto a low-poly target mesh via a BVH-accelerated cage ray tracer, embedding the baked PBR textures into a `.glb` that keeps the input's skeleton and clips:

```sh
kiln bakemaps bracket.cad.yaml -target-tris 2000 -size 1024 -o out/bracket-baked.glb -json
kiln bakemaps high.glb -low low.glb -maps all -maps-dir out/maps -aa 2 -lods 1.0,0.5,0.25 -o out/lods
```

- Omitting `-low` merges the high-poly assembly at its rest pose, runs QEM decimation (`-target-tris` or `-decimate`, defaulting to 4,000 triangles when the input exceeds 4,000), and packs non-overlapping UV charts for `-size` (power of two `64..4096`, default `1024`); the map is square, unlike `kiln texture -size WxH`, because Kiln packs the charts for a square atlas and a wide map would stretch every texel. A skinned input's skin moves onto the merged mesh, each vertex taking the joint weights of the nearest skinned high-poly triangle as an assembly's `transferSkinFrom` does, so the output keeps the joints, inverse bind matrices and the model's clips; an input with more than one skin fails with `bake-skin-transfer-failed`. Supplying `-low` preserves its hierarchy, skin and clips; add `-unwrap-uv` if it has no UVs.
- Cage rays extrude outward along smoothed welded low-poly normals (`-cage-offset`, default 2% of diagonal) and shoot inward up to `-max-ray-dist` with closest-point fallback, `-aa 1|2|4` supersampling, and 4-texel UV chart dilation.
- `-maps` selects comma-separated maps (default `normal,ao,orm,basecolor`, or `all`): `normal` (glTF `+Y` tangent-space), `object-normal`, `ao` (deterministic cosine-weighted hemisphere ray-traced occlusion with `-ao-samples` and `-ao-distance`), `curvature` (dihedral convexity/concavity centered at 0.5), `height` (signed projection distance normalized to `[0, 1]`), `basecolor` (high-poly materials, base-color textures, and `COLOR_0` in sRGB), `orm` (packed R=AO, G=Roughness, B=Metallic shared across `occlusionTexture` and `metallicRoughnessTexture`), `emissive` (the low-poly emissive texture, with emission brighter than 1 carried by its factor) and `opacity` (base color alpha, also written into the base color map's alpha with the high-poly alpha mode). The default adds `emissive` and `opacity` when a high-poly material gives off light or draws alpha.
- High-poly materials are read as the renderer draws them: normal maps bend the projected normals, occlusion maps darken AO, triplanar materials sample by box projection, textures wrap and filter by their samplers, and KTX2 textures decode from their base level. Whatever the maps cannot carry (clearcoat, transmission, custom shaders, add, multiply or screen blending, front-face culling, morph targets, an undecodable KTX2 texture, or an input `-maps` leaves out) is a `bake-input-ignored` warning, and UV charts covering under 30% of the atlas are a `bake-uv-coverage-low` warning.
- `-maps-dir` writes standalone PNGs per baked map, `-lods` writes a decimated LOD chain into one `.glb` sharing the baked atlas ([Game import sidecars](#game-import-sidecars)), and `-preview` renders a studio-lit PBR preview PNG. `-json` reports `highTriangles`, `lowTriangles`, `size`, `maps`, `uvCoverage`, `rayHitRate`, `misses`, `cageOffset`, `maxRayDist`, `lods`, and output file paths.

### Game import sidecars

Kiln writes NSGo Game's import sidecar (`<file>.import.yaml`) beside the files a game imports, through NSGo Game's `importsettings`, keeping what is already in it.

- `kiln mesh -lods` and `kiln bakemaps -lods` write one `.glb` holding every level; the levels share one copy of the materials and textures. The sidecar gives each level a `minScreenRatio`, a share of the viewport height, NSGo Game's defaults for that many levels, and a later run with as many levels keeps thresholds edited there. The ratios must decrease. `-json` reports `importSidecar`, `lodNodes` and each level's `triangles`, `keptTriangles`, `deviation` and `minScreenRatio`.
- `-lod-layout msft` makes the coarser levels [`MSFT_lod`](https://github.com/KhronosGroup/glTF/tree/main/extensions/2.0/Vendor/MSFT_lod) alternates kept out of the scene, with `extras.MSFT_screencoverage` holding the thresholds, so importers without LOD support draw the finest level alone. NSGo Game does not read the extension; the sidecar names the coarser nodes of the file's first drawable node, and the other nodes draw their finest level at every distance there (`lod-first-node-only`). `-lod-layout siblings` leaves each level in the scene as a `<node>_LOD<n>` node, which NSGo Game pairs on every node and other importers draw stacked. Face decals and face parts are never decimated, `keptTriangles` counting them, and every level shares their one mesh; they become children of the body's levels under `MSFT_lod`, so they switch with it, and NSGo Game draws them over every level of the body. The default, `auto`, writes `MSFT_lod` unless that would cost NSGo Game another node's coarser levels, and siblings then (`lod-scene-siblings`). A node whose name is missing or shared with another keeps one level (`lod-skipped`).
- `-lod-shapes N` keeps morph targets on the N finest levels only, except on face decals and face parts, which keep theirs on every level, so a painted face blinks and speaks at any distance while the body's jaw stays still.
- A coarser level that would draw nothing, such as a part folded away until a shape the level no longer carries opens it, is left out, and the node draws nothing from that level on.
- `.obj`, `.stl`, `.3mf` and `.step` outputs of `kiln mesh -lods`, which the engine does not load as levels, are one file per level, with `lods.json` naming each relative to itself.
- `kiln sprite` gives an untrimmed sheet `image.slice` for its rendered cells and `image.pivot` with each one's ground anchor; `-pixel-art` also sets `image.filter: nearest`.
- `kiln assets get` credits every file it downloads ([Licences](assets.md#licences)).

### Generated characters

An image-to-3D generator hands back one fused shell of half a million triangles with 4096-pixel maps, unwrapped into hundreds of small UV charts. Decimation keeps the corners of every chart, so on its own it stops far above a game budget (`lod-target-missed`); `-free-seams` decimates across the seams and gives each new triangle the UVs of the chart under it, so the levels keep the generator's textures without a rebake, at the cost of a little stretching along seams. A `.glb` `-lods` chain does this by itself for each part the seams hold more than 10% past its share of a level that misses its target, and marks the level `freeSeams` in `-json`; `-keep-seams` keeps every level's seams, and `-toon`, which decimates a model's parts as one surface, never frees them. `-protect` keeps the face, hair and hands finer than the clothes: `head` needs nothing but an upright model, while `face`, `hands` and `character` fit the landmarks `kiln rig` finds and so need a humanoid standing along +Y, facing +Z or -Z as its feet show, or taken to face +Z when a floor-length dress hides them. `-cleanup` drops the debris generators leave before any of it spends budget, keeping the back faces of two-sided sheets; `hidden` also drops faces buried where the surface runs into itself, which opens the shell, so it suits a final mesh rather than one that is decimated or rigged next. `-max-texture 2048 -texture-format jpeg` shrinks the embedded maps, keeping normal maps lossless and unit length.

```sh
kiln mesh hero.glb -cleanup duplicates,islands,enclosed -protect character -free-seams -lods 30000,15000,5000 -report out/hero-lods.png -o out/hero
```

`-json` gives each level its `target`, and its `deviation` from the source both ways, sampled at points of each surface, so `max` is an estimate the true largest distance can only exceed; `-report` lays the source and every level side by side from the front, the side and at the head. A level below what the textures can stretch to is better baked: `kiln bakemaps -target-tris 5000 -protect character` unwraps the decimated mesh anew and bakes the source's maps onto it. `kiln import -look toon` then stages it as a cel-shaded game character: a toon material laid over its textures with `materialOverlay`, lights at the lower intensity toon bands need, and a floor that fades out before its edge. `kiln turntable` turns the lights with the camera for skinned and toon-shaded models, so the back is lit as the front was.

One material cannot give skin a warm shadow and hair a cool one, and NSGo Game lays one material file over a whole model, so `kiln mesh -toon` splits the generator's single material into `face`, `skin`, `hair` and `cloth`, each with its own look, before the same pass decimates. The decimation and `-lods` treat the four parts as the one surface they came from, keeping the borders between them, so `-target-tris` budgets the whole model, `-protect head` still keeps the face and hair finer than the clothes, and the parts meet without gaps; a budget preset allowing fewer than four materials, such as `mobile`, cannot pass. It finds the head as the skin near the top of the model, the chin and neck where that skin narrows, an accessory such as a brooch as skin-toned surface much more saturated than the face, and the eyes and brows a generator paints onto the face as the surface that lies on the face rather than in front of or behind it. Then it:

- turns the face's normals toward an ellipsoid around the head (`-toon-face`), so cel bands cross the face as they would cross a ball, without nose and cheek shadows, and the inverted-hull outline stops tracing the nose and lips; the face also loses its normal map, and since the lips' groove no longer shades, it is inked into the face's base colour as the mouth line;
- paints an angel ring into the hair's base colour (`-toon-ring`) around a sphere fitted to the top of the hair, since MToon and most engines have no anisotropic toon highlight, and, with `-toon-lines`, ink along the clothes' creases;
- keeps hair opaque and gives each part's outline its own hue, deeper and darker.
- delights the base colour (`-toon-flat`): within each colour region of a part, the shading the generator painted in is divided out against the region's lit colour, so the cel bands come only from the shader while stripes, trims, a gem or painted eyes keep their contrast, and the plain area of each region takes one colour; hair also loses its painted sheen, as the angel ring stands in for it, and the parts lose their metal-roughness and normal maps, which toon shading does not read;
- marks an outline width in the face's and hair's vertex colour alpha, wider under the chin, thinner toward the hair's ends and none on lashes and brows.

Each material carries its look in its `extras.kilnToon` (`toon` and `outline` blocks in a material file's terms) and as `VRMC_materials_mtoon`, so VRM tools draw the same shade colour, toony step, rim and outline; the look also names a shade ramp and a rim colour, and the outline mask is baked into MToon's `outlineWidthMultiplyTexture`, which NSGo Game does not draw yet, so they hold only in MToon renderers. The export stores the toon parts' base colour images at PNG's best compression and their mask-only vertex colours as bytes. `kiln render`, `turntable` and `views` draw the looks of a model's materials when the object names no material file, `kiln import` stages such a model for toon shading without an overlay and refuses `-look pbr`, whose rig would blow the looks out, and every later `.glb` Kiln writes keeps each look on the material that draws it, even when two characters' materials share a name. For a scene drawn all in toon shading the `-studio` rig is a dim key and fill without a back rim, which sum with the ambient light to about one on the lit side, so the bands keep the painted colours instead of clipping skin to a flat pink. NSGo Game's own loader does not read the looks yet, so outside Kiln they hold only in MToon renderers. `-toon-debug` paints the parts flat colours to check the split; a part with morph targets or levels of detail is refused, so run `-toon` before adding expressions and with `-lods`, not after.

### Procedural PBR textures

`kiln texture` synthesizes a deterministic, seamlessly tileable set of maps (sRGB `basecolor`, glTF `+Y` tangent-space `normal`, linear `orm` with `R=AO`, `G=Roughness`, `B=Metallic`, a 16-bit `height` and, when the surface gives off light, an sRGB `emissive`) and a `*.material.yaml` that references them, or applies them onto a model `.glb`. The surface is a built-in `-preset` or a `*.texture.yaml` layer stack:

```sh
kiln texture -preset brick -size 512 -o out/brick -json
kiln texture wall.texture.yaml -o out/wall -preview out/wall.png
kiln texture -preset brushed-metal bracket.cad.yaml -tile-size 0.25 -o out/bracket-brushed.glb -json
kiln texture -preset stone -size 1024x256 -tile-size 2 -triplanar -o out/stone-trim
kiln texture -from photo.jpg -size 1024 -o out/photo -tile-preview out/photo-tiled.png -json
kiln texture kit.texture.yaml beam.cad.yaml -strip rail -o out/beam.glb
kiln material -preset cobblestone -o out/cobblestone.png
kiln bakemaps bracket.cad.yaml -material-preset painted-metal -size 512 -o out/bracket-weathered.glb
```

- Presets: realistic `brushed-metal`, `painted-metal`, `leather`, `wood`, `fabric` and `stone`; level-kit `brick`, `tiles`, `planks`, `cobblestone` and `metal-plate`; and stylized `stylized-flat` (flat colour shaded by curvature and cavity) and `stylized-toon` (banded colour). `-color`, `-wear-color`, `-grime-color`, `-roughness min,max`, `-metallic`, `-bump`, `-scale`, `-seed`, `-edge-wear` and `-crevice-grime` adjust them; a layer stack takes only the size, seed, scale, wear, grime and bump flags, the rest being written in the file.
- Baked masks (`-ao`, `-curvature`, `-normal`, `-basecolor`, or one-pass `kiln bakemaps -material-preset`) add curvature-driven edge wear, AO and cavity grime and Reoriented Normal Mapping onto the baked normal map, for presets and stacks alike.
- `-size` is `N` or `WxH`, each side a power of two up to 4096. On a non-square texture the patterns repeat proportionally more often along the longer side, so cells stay square and the maps still tile on both axes.
- On a model, `-tile-size` (1 m by default) is the width one repeat covers: every triangle is box-projected onto the axis plane it faces most, in metres, replacing the model's UVs, so a 3 m wall and a 5 cm bolt show the pattern at the same scale and it runs on across parts and edges. `-tile-size 0` stretches one repeat over the model's UVs, packing charts first when it has none, which baked masks need and select by themselves. `-triplanar` writes `uv: {triplanar: true, scale}` into the material, so NSGo Game projects the maps in object space at that scale on any mesh, UVs or not; glTF has no such projection, so a `.glb` always carries projected UVs.
- `-from` turns a photo or generated image into a set: it is centre-cropped and resampled to `-size` (each side rounded down to a power of two by default), and each half fades into a wrapped copy of the image over `-seam-blend` of its width, which hides the seam while keeping the image's contrast; height is its high-passed luminance, so lighting gradients do not become slopes, and normal, roughness (`-roughness`, 0.55 to 0.9 by default) and AO follow from it. `-json` reports the seam before and after as the mean colour step across the wrapped edges against the mean step inside, so 1 is invisible, and `-tile-preview` writes the base colour tiled 3x3 to look for one.
- A `palette` key, a `.hex` file of `RRGGBB` lines relative to the texture file, or `-palette`, locks the stack, its strips' files and `-color`, `-wear-color` and `-grime-color` to those colours: any other is a `palette-color` error naming the nearest one, and nothing is written. CAD, sculpt and assembly files take the same key, which `kiln check`, `kiln cad`, `kiln sculpt`, `kiln assemble` and `pkg/kiln` builds all enforce, so an off-palette colour fails the build as it fails the check; `kiln check -palette` holds a file to another palette. Preset colours, which no file writes, are not checked.

A layer stack starts from the file's `color`, `roughness`, `metallic` and `emissive` and applies its layers in order. Each layer's `pattern` gives a field from 0 to 1 over the tile (`noise`, `fbm`, `voronoi`, `bricks`, `tiles`, `planks`, `stripes`, `gradient`, `scratches`, `weave`, or the `sum` or `product` of earlier layers), which `levels`, `pow`, `steps` and `invert` reshape. A channel given one value is painted where the field is high; a list is a ramp the field selects from, so `color: ['#6e2d20', '#a8543a']` shades each brick by its random `cell` value. `height` adds the field times its amount, and the normal map is derived from the summed height. `mask` scales a layer's coverage by another layer's field, or by `height`, `slope`, `curvature` or `cavity`, maps of the height the layers above it built, so dirt can settle in the mortar after the bricks are laid:

<!-- kiln: wall.texture.yaml -->
```yaml
version: 1
size: 128
color: '#8a3b2a'
occlusion: 0.6
layers:
  - {name: brick, pattern: bricks, period: [4, 8], jitter: 0.2, height: 1}
  - {pattern: bricks, period: [4, 8], output: cell, color: ['#6e2d20', '#a8543a'], roughness: [0.75, 0.85]}
  - {pattern: bricks, period: [4, 8], output: mask, invert: true, color: '#b8b0a0', roughness: 0.95}
  - {name: grit, pattern: fbm, period: 16, height: 0.1, color: '#000000', blend: multiply, opacity: 0.3}
  - {pattern: sum, of: [cavity], levels: [0.2, 0.6], mask: grit, color: '#3a3026', opacity: 0.6}
```

- `occlusion` darkens the hollows of the final height in the ORM map's AO; `tone` names the layer whose field shades a `-basecolor` input.
- Every pattern repeats a whole number of times across the tile, so the maps tile at every size, and the same file, size, seed and scale give the same bytes within one `GOARCH`. `kiln spec texture` lists every pattern with its parameters and defaults.
- The material references every map but the height map: NSGo Game materials take no height or parallax map, so `height` reaches a render only through the normal map, and the PNG is for displacement elsewhere.

A trim sheet lists `strips` in place of layers: each strip, a preset or a `*.texture.yaml` relative to the sheet, is synthesized as wide as the sheet and as tall as its `height`, tiling across its width, and the strips stack from the top to the sheet's full height, so one material serves a whole kit:

<!-- kiln: kit.texture.yaml -->
```yaml
version: 1
size: 256
strips:
  - {name: bricks, height: 128, preset: brick}
  - {name: wall, height: 64, texture: wall.texture.yaml, scale: 2}
  - {name: plate, height: 64, preset: metal-plate}
```

- `kiln texture <sheet> <model> -strip <name>`, or an assembly material's `strip`, maps the model's faces onto one strip: each face's height spans the strip once and its length repeats it at the strip's own aspect, so a skirting board and a beam both show the whole strip without stretching. `-json` reports every strip's texel rows and `v` range for mapping in other tools.
- `-size` sets only a sheet's width; a strip takes no colour, mask or wear flags, which belong in its own texture file.

### Hybrid organic and hard-surface assembly

`kiln assemble` compiles and combines organic `*.sculpt.yaml` parts (preserving skeletons and glTF skins), hard-surface `*.cad.yaml` parts, standard 3D models, and procedural PBR materials declared in a `*.assembly.yaml` recipe into a single self-contained `.glb` and optional standard NSGo Game `*.scene.yaml`:

```sh
kiln assemble hero.assembly.yaml -o out/hero.glb -scene out/hero.scene.yaml -json
```

- `materials:` declares reusable procedural PBR materials, each a `preset` or a `texture:` path to a `*.texture.yaml` layer stack or trim sheet (with `strip` naming the strip its parts map onto), with `size`, `seed`, `scale`, `wearColor`, `grimeColor`, `bump`, `edgeWear`, `creviceGrime` and, for a preset, `color`, `roughness` and `metallic`; parts may reference a declared material name or any built-in preset directly. A part's material is projected at `tileSize` metres per repeat (1 by default) in the part's own space, as `kiln texture -tile-size` does; `tileSize: 0` stretches it over the part's UV atlas, packed at `texSize` when the part has no UVs.
- `parts:` lists ordered entries with `id`, one source (`sculpt`, `cad`, or `model`), optional `pos`, `rot` (Euler radians), `scale`, `material`, `bakePBR`, `texSize`, `params` (a `cad` or `sculpt` part's param values, so one bolt file can be placed at two lengths; see [Params, seeds and variants](#params-seeds-and-variants)), and `attachTo` to parent hard-surface CAD or model parts directly under a skeleton bone or node introduced by an earlier part.
- `autoRig` rigs and skins a part at build time as `kiln rig` does, its `template`, `up`, `front`, `voxels`, `orient` and `landmarks` taking that command's flags of the same names, so a later part can take its skin with `transferSkinFrom` or hang from one of its joints with `attachTo`; what the fit guessed is reported on the part's line.
- A `sculpt` part is built as `kiln sculpt` builds the file, to its `triangles` budget with its baked maps, skin and shapes, so the assembly needs no prebuilt `.glb`. Its `build` mapping sets `kiln sculpt`'s flags of the same names (`resolution`, `smooth`, `decimate`, `targetTris`, `colorTexture`, `normalMap`, `aoMap`, `ormMap`, `aoRadius`, `aoStrength`, `pose`); `bakePBR` bakes every map at `texSize`, and a procedural `material` replaces the sculpt's own maps. `examples/goblin` builds its body this way.
- Identical materials are written once across the whole `.glb`, under the name the first part using one gives it: a CAD or sculpt material keeps the name its file declares, with a `.001` suffix when another file declares a different material under the same name. Each `cad` part is drawn as one mesh on its part node with one primitive per material, so a part costs one draw call per material rather than one per sub-part; a sub-part keeps its own node when it moves, carries a skin, morph targets or children, or a later part attaches to it, and `mergeByMaterial: false` keeps every sub-part node, for scenes that animate or pick them.
- `shapes` adds morph targets to a part in its own coordinates before it joins the assembly: an entry `preset: visemes` or `preset: arkit` generates that set on the part's face as [`kiln mesh -add-shapes`](#preset-face-shapes) does, and an entry with a `name` and `regions` is one target moving every point within each region's `radius` of its `center` by its `move`, in full at the centre and fading smoothly to nothing at the radius, regions adding where they overlap. A sculpt part's own shapes come first.
- `-scene` writes a standard NSGo Game `version: 4` `*.scene.yaml` referencing the exported `.glb` so the hybrid asset loads directly in `kiln check`, `kiln render`, `pkg/kiln`, and NSGo Game without forking the scene format.

## Reference comparison

A reference file (`*.reference.yaml`) is kiln's own format, like a sculpt file: it ties orthographic reference images, such as a concept sheet's front and side views, to the model's space, so `kiln compare` can show where a model departs from them in metres rather than by eye.

<!-- kiln: blob.reference.yaml -->
```yaml
version: 1
views:
  - view: front
    image: refs/blob-sheet.png
    rect: [0, 0, 512, 512]
    metresPerPixel: 0.0025
    anchor:
      pixel: [256, 480]
      point: [0, 0, 0]
  - view: right
    image: refs/blob-sheet.png
    rect: [512, 0, 512, 512]
    metresPerPixel: 0.0025
    anchor:
      pixel: [256, 480]
    background: '#f4f1ea'
```

```sh
kiln compare blob.sculpt.yaml blob.reference.yaml -json
kiln compare bracket.cad.yaml -ref-front front.png -ref-side side.png -json
kiln compare model.glb -ref-front front.png -ref-height 1.8 -o out/model-compare.png
kiln compare bike.scene.yaml bike.reference.yaml -target pelican -o out/pelican-compare.png
```

`kiln compare` accepts `*.scene.yaml`, `*.sculpt.yaml`, `*.cad.yaml`, `*.assembly.yaml` and standalone 3D models (`.glb`, `.gltf`, `.obj`, `.stl`). Instead of authoring a `*.reference.yaml`, you can pass raw orthographic reference images directly with `-ref-front`, `-ref-right` (or `-ref-side`), `-ref-left`, `-ref-back`, `-ref-top` and `-ref-bottom`, plus optional `-ref-height <metres>` to pin physical scale; when `-ref-height` is omitted, scale and grounding anchor are derived deterministically from the model's bounds and each reference mask's foreground bounds.

Each entry of `views` is one orthographic view: `view` is `front`, `back`, `right`, `left`, `top` or `bottom`, each at most once; `image` is a PNG or JPEG, relative to the reference file; `color` is an optional PNG or JPEG of the view in colour, the size of its rectangle and aligned with it, that `kiln project` paints from; `rect` is an optional `[x, y, w, h]` sub-rectangle of it in pixels (the whole image by default), at most 2048 px a side, so one sheet can hold several views, each with its own scale; `metresPerPixel` is the world size of one pixel; `anchor.pixel` is where `anchor.point` (a scene point, or a sculpt-space point; the origin by default) falls in the rectangle, in pixels from its top-left corner, counting pixel edges, so `[256, 480]` is the corner shared by four pixels; and `background` is the colour around the subject in an image without alpha, the rectangle's top-left pixel by default. The point's component along the view axis is ignored. An `iso` view is refused: a perspective drawing has no single scale, and a reference compared pixel for pixel must be orthographic, which perspective concept art, or a sheet whose views are drawn at different scales without their own `rect` and `metresPerPixel`, is not.

The framing is explicit only. The view shows `w * metresPerPixel` by `h * metresPerPixel` metres around the anchor, and nothing is fitted to the model's bounds, as `-view` and `kiln views` do: a model 10% too tall shows 10% too tall instead of being scaled back into the frame. The image's axes in each view are:

| View | Image right | Image up |
| --- | --- | --- |
| `front` | +x | +y |
| `back` | -x | +y |
| `right` | -z | +y |
| `left` | +z | +y |
| `top` | +x | -z |
| `bottom` | +x | +z |

The reference's silhouette is its pixels with alpha of at least 128 when any pixel of the rectangle is not opaque. Otherwise it is everything a flood fill from the rectangle's border, over pixels within 32 of `background` on every channel, does not reach, so the inside of a closed outline counts as solid while an outline with a gap lets the fill leak inside. The model's silhouette is exact and single-sampled: a scene through the object-ID pass, every visible object included (so pass `-target <id>` when the scene has a ground or a backdrop, which would otherwise fill the frame); a sculpt through its field itself, in sculpt space, before smoothing, which can differ from the exported mesh by up to about one voxel. Each ray is sampled at least every half voxel near the surface, as the mesh is; where `detail` makes the field steeper, a crest can be narrower than that for the same height, so the tracer also halves each stretch it cannot rule a crossing out of by the detail's bound on that steepness (its Lipschitz bound, from the layers' amplitudes, scales, octaves, flows and regions), down to a quarter of that bound's share of the half voxel. A sculpt without detail is sampled as before; one with detail takes up to about half as long again. A sculpt exported with `-center`, `-ground` or `-normalize-size` has other coordinates than its sculpt space, so compare the scene that places the `.glb` instead. The model is compared at its rest pose.

For each view `kiln compare` reports, in metres and square metres along the world axes, keyed by axis:

- `iou`: the shared pixels over the pixels of either silhouette.
- `area`: the reference's and the model's, and the model's `delta` from the reference in m² and in percent.
- `extent`: the reference's and the model's `[min, max]` on the view's two axes.
- `edges`: how far the model reaches past the reference in each direction, such as `"+y": 0.12` when it is 12 cm too tall at the top and `"-x": -0.01` when it stops 1 cm short on the left.
- `size`: the model's extent over the reference's on each axis, and `centroidDelta` the model's centroid minus the reference's.
- `regions`: the connected places where the silhouettes disagree, at most 16, largest first (`regionsOmitted` counts the rest): `over` where the model sticks out past the reference and `under` where it falls short of it, each with its `area`, its `depth` (the farthest its pixels are from the other silhouette), its `centroid`, its `pixel` (its deepest pixel, where the overlay prints its `id`), its `direction` (the unit vector from the nearest pixel of the other silhouette to the deepest: where the model sticks out, or where it must grow), and its `part`. A region less than 2 pixels deep is edge noise, such as a thick outline stroke, and is left out of the list, though it still counts in `iou` and `area`. When either silhouette is empty there is no edge to measure from, so no region is listed.

`part` is read at a model pixel: the deepest pixel of an over region, and the model pixel nearest the deepest pixel of an under region. In a scene, CAD assembly, hybrid assembly or standalone glTF model it is the `object` (scene object id, CAD part name, assembly part id or glTF node name; or `ambiguous` when two scene ids hash to one colour) and the surface `point`; in a sculpt it is the surface `point` and the two `primitives` whose own distance there is smallest, each with its `path` (`primitives[i]`, or `primitives[i]#j` for a repeat's copy), the `line` it is written on, whether its `mirrored` reflection is the nearer, and that `distance`. It is the nearest surface, not a cause: a gap in a smooth blend may belong to a neighbour, which is why two primitives are listed. When a sculpt mirrors on one of the view's axes, `part` also gives the `side` of the plane its point is on (`"+x"` or `"-x"`), and two regions of the same kind whose centroids mirror each other within 2 pixels and whose areas are within a fifth of each other are mirror images: each gives the other's `id` as `mirror`, and the smaller takes the larger's attribution reflected, the same primitives with `mirrored` flipped, so both halves of a symmetric mismatch name the primitive written in the file. A pair whose larger region names a primitive with `mirror: false` keeps its own attributions. Scenes, CAD models, assemblies and assets have no mirror plane to pair across, so their regions are attributed one by one.

For a sculpt, `-suggest` turns the regions into `kiln fit` flags: `suggest.vary` lists `PATH:DELTA` for the position and size of each region's first primitive, and of its second when that is within a pixel as near, along the world axes the region's `direction` runs on (those it has a share of at least 0.3 of): a sphere's or torus's `pos` and `radius`, an ellipsoid's `pos` and `radii`, a box's `pos` and `size`, a capsule's `a`, `b`, `radius` and `radiusB`, and a tube's `points[*].pos` and `points[*].radius`, with every component of a vector when the primitive is written in a frame or, for `radii` and `size`, turned by `rot`. A repeat's copy stands for its primitive. The DELTA is 1.5 times the region's `depth`, at least 2 pixels, rounded up to 0.1 mm, twice that for a box's full `size`, and a number several regions name keeps the largest. A number `kiln fit` would refuse, such as a `pos` the file leaves out or an anchor a snap moves, is listed in `suggest.skipped` with `kiln fit`'s reason, as is everything past 64 numbers; the text output ends with the `kiln fit` command line, with `-ref` or the same direct `-ref-*` flags. Only a sculpt's regions name primitives with numbers to move, so `-suggest` on a scene, CAD model, assembly or asset is a usage error; fit a CAD model's `params` by name.

The overlay sheet, `out/<input name>-compare.png` unless `-o` says otherwise, has one tile per view at the rectangle's size, labelled with the view and its IoU: the reference in grey, the pixels both share darker grey, the model's overshoot red, its shortfall blue, a dark 1 px outline round the model, and each listed region's id at its deepest pixel. The command exits 1 only on errors; the metrics are not judged against a threshold.

### Making a reference from a concept sheet

`kiln reference` writes a reference file, and the masks it points at, from a concept image or a turnaround sheet with the views side by side:

```sh
kiln reference robot-sheet.png -height 1.8 -views front,right,back -o refs/robot.reference.yaml
kiln reference robot-sheet.jpg -height 1.8 -views front,top -rect front=0,0,600,900 -rect top=600,0,600,900 -bg '#f4f1ea' -tol 24
```

It keys the background out the way `kiln compare` does: `-bg auto`, the default, by alpha when any pixel is not opaque and otherwise by colour, a flood fill from the border over pixels within `-tol` (32 by default) of the top-left pixel on every channel, so the inside of a closed outline stays solid; `alpha` and `corner` force one or the other, and `'#rrggbb'` names the background colour. Without `-rect` it finds the views as the runs of columns holding subject, separated by at least one empty column, left to right in `-views` order, leaving out runs with under 1% of the subject's pixels, and fails naming the runs it found when their number is not the views'; give every view a `-rect` (`VIEW=X,Y,W,H` in pixels) for a sheet laid out otherwise or with labels between the figures. In each view, parts of the subject with under 0.5% of its largest part's pixels, such as a label's letters, are dropped. `-height` is the subject's real height in metres, measured on the tallest front, back, right or left view, and sets one `metresPerPixel` for every view, as a turnaround sheet is drawn at one scale. Each view's anchor is the bottom centre of its subject for a side view and the centre for `top` and `bottom`, at the origin, so the model is expected to stand on y = 0 centred on its axis; move a view's `anchor.point` where it is not. It writes each view's mask, the subject opaque on transparent pixels cropped to the view with 8 pixels round it, as `<name>-<view>.png` beside the reference file (`out/<image name>.reference.yaml` unless `-o` says otherwise), which `kiln compare` and `kiln fit` key by alpha. Beside each mask it writes the view in colour, its background transparent, as `<name>-<view>-color.png`, which the view's `color` points at for `kiln project`. `-json` reports the keying, the scale, and for each view its `rect` in the image, its mask's size, the subject's `box`, the `anchor`, its `coverage` of the mask and the `droppedPixels`.

### Painting concept art onto a model

`kiln project` paints orthographic concept images onto a model's UV atlas, the way a texture artist projects a turnaround sheet, and writes a `.glb` sampling the baked base colour, with `<name>-basecolor.png` and the coverage map `<name>-coverage.png` beside it:

```sh
kiln project character.glb refs/character.reference.yaml -size 2048 -o out/character.glb -json
kiln project goblin.sculpt.yaml -view front=front.png -view left=side.png -mirror -o out/goblin.glb
kiln project character.glb -view front=front.png -view back=back.png -flatten -posterize 24
kiln project hero.glb -view front=front.png -view back=back.png -uv unwrap -fill texture -delight -parts -face-density 3 -o out/hero.glb
```

- The model is any file `kiln bakemaps` reads, or a `*.assembly.yaml`, built as `kiln assemble` writes it; a sculpt, alone or as a part, is built as `kiln sculpt` writes it, without its colour texture. The views come from a reference file, painting from each view's `color` image (the rectangle of `image` when it has none) inside the subject `image` keys, or from `-view VIEW=IMAGE` flags, keyed as `kiln compare` keys `-ref-*` images and placed so the subject's height is the model's, standing on its bottom centre. `-mirror` paints the side a symmetric subject's right or left view does not show from that view flipped.
- Concept art is never an exact projection, so each view is first registered to the model's silhouette: `-register similarity` (the default) scales it within `-max-scale`, turns it within `-max-rotate` degrees and moves it at most a fifth of its size to maximise their IoU, `translate` only moves it and `none` keeps the placement. `-json` reports each view's `iouBefore`, `iouAfter`, `scale`, `rotation` and `offset` in pixels, and an IoU under 0.75 after it is a `project-registration` warning.
- Each texel's surface point takes the colour of every view that sees it: in front of the camera, not hidden by other surface along the view, inside the subject. A view's weight is (normal · view)^`-sharpness`, fading out over the 12 degrees before `-max-angle` and over `-feather` pixels inside the subject's outline, so views meet without seams and background never bleeds in. What no view sees is filled by spreading the seen colours over the welded mesh and relaxing them, so an unseen side takes the colours round it rather than a flat mean, or with `-fill original` keeps the model's own colour there (its base colour, vertex colours and base colour texture, such as a sculpt's painted colours); weakly seen texels lean towards the fill. `seen`, `partial` and `unseen` split the surface's texels (green, yellow and red on the coverage map), and more than a quarter unseen is a `project-unseen` warning.
- `-uv auto` paints over the model's own UVs when every part has them inside the unit square without overlapping, keeping its other maps; otherwise, or with `-uv unwrap`, every part is unwrapped and all their charts are packed into one atlas by area, each turned to its smallest bounding rectangle and packed in either orientation with 4 texels between charts. The parts' normal, ORM, occlusion and emissive maps, such as a sculpt's baked detail, are resampled into shared atlases over the new UVs; triplanar and transmission maps are dropped with a `bake-input-ignored` warning. Cutout and blended parts keep their own base colour's alpha in the atlas and hide nothing behind them from the views. `-size` takes the sizes `kiln bakemaps` does.
- `-flatten[=S]` evens out the shading painted into the images, and into the model's own colour that `-fill original` or `texture` fills with, by an edge-preserving filter that stays within each chart, at strength S from 0 to 1. `-posterize N` quantises the atlas to N colours chosen by k-means in Oklab, listed in `palette`, for flat toon looks.
- `-fill texture` is for a generated model reduced by `kiln mesh`: it fills from the model's own base colour texture read through its source UVs at every texel, so a re-unwrapped atlas keeps the generator's detail, and gives that texture a weight of 0.15 (`-fill-weight`): it takes over at grazing angles, where concept art smears, and hands over entirely to a view whose facing weight passes twice that, so a well-seen texel, and the face and eyes at most 0.01, keep the concept's colour. Its colour regions are moved towards the views' colours where they paint them, so the two meet without patches (`-match=false` keeps them). `-delight[=S]` divides out the lighting a generator bakes into its texture: per colour region, grouped by chromaticity so shading does not split a material, it fits the log brightness to the surface normal and ambient occlusion and removes that fit at strength S towards the median facing, lifting shadows and darkening baked highlights, keeping the hue, reported in `delight`.
- `-parts` splits a character into hair, skin, face, eyes and cloth parts, each with its own material, from the head and face [`kiln mesh -add-shapes`](#preset-face-shapes) finds and the colours of the crown and cheeks; hair colour a generator painted onto the jaw and neck becomes skin, while a lock standing off the skull beside or in front of the face stays hair. Each view then paints the hair, skin and cloth only from its own pixels of that part, each part registered on its own (`parts` in each view's report), and, with `-fill texture`, hair and skin colour that crossed the hair line in the generator's texture is mended. It writes `<name>-parts.png`, and refuses a skinned or morphed model, whose split would break its weights. `-face-density F` gives the face and eyes F times the texel density of the rest of the atlas, unwrapping the model, so it excludes `-uv keep`.
- An unseen region is only as good as the views around it: give a back view for a character's back, and with only a front and back keep a textured model's sides and top with `-fill original`.

### Fitting to references

`kiln fit` turns what `kiln compare` measures into numbers: it moves the numbers of a sculpt (`*.sculpt.yaml`) or parametric CAD file (`*.cad.yaml`) that you name, each within a range you give, until the model's silhouettes match the reference images as closely as they can, and writes them back into a copy of the file. It accepts either `-ref <file.reference.yaml>` or the same direct `-ref-front`/`-ref-side`/etc. flags (with optional `-ref-height`) as `kiln compare`, framing each view once before the search starts so the search cannot shrink or move the frame to score better.

```sh
kiln fit blob.sculpt.yaml -ref blob.reference.yaml -vary 'primitives[0].pos:0.05' -vary 'primitives[2].points[*].radius:0.01' -json
kiln fit blob.sculpt.yaml -ref blob.reference.yaml -vary 'primitives[1].rot[2]:10' -o blob.sculpt.yaml
kiln fit housing.cad.yaml -ref-front front.png -ref-side side.png -ref-height 0.12 -vary 'params.width:20' -vary 'height:15' -json
```

For `*.cad.yaml`, each `-vary PATH:DELTA` targets a plain numeric parameter under `params:` (`params.width:20` or shorthand `width:20`) or a direct numeric part field (`parts[0].height:10`, `parts[body].size[0]:10`, `parts[body].move:5`), with `DELTA` in the CAD document's declared `units` (or degrees for rotation/angle fields). Expression-only values are refused with line-accurate errors; expressions that reference fitted `params.*` stay intact and re-evaluate automatically during search and after splicing. Output defaults to `out/<name>.fit.cad.yaml`.

For a sculpt, `-auto` adds the flags `kiln compare -suggest` derives from the same references, less the numbers a `-vary` already names, which keep their own range, so `kiln fit blob.sculpt.yaml -ref blob.reference.yaml -auto` needs no paths at all; the report's `auto` lists the flags it added and the numbers it skipped, and with nothing to vary it fails rather than writing the file unchanged. A CAD model's parameters are not attributed to regions, so `-auto` is a usage error there. Each `-vary PATH:DELTA` names numbers by the field paths diagnostics use, and the most each may move from its value in the file: metres, or degrees for `rot`, whose values the file keeps in radians. `primitives[3].pos` is all three components and `primitives[3].pos[1]` one; `[*]` is every index of a list, such as `primitives[12].points[*].radius`. The numbers kiln fit varies are those that shape a primitive's surface: `pos`, `radius`, `radiusB`, `tubeRadius`, `radii`, `size`, `round`, `a`, `b`, `rot` and `k`, each only on a shape that uses it, and a tube point's `pos`, `radius` and `width`. Everything else is a usage error that names this list, as are a repeat's copy (`primitives[i]#j`, which the repeat derives), a paint primitive, an anchor surface snapping moves (a snapped primitive's `pos`, a snapped capsule's `a`, a snapped tube point's `pos`), which the snap would put back, a key the file does not write (write it out at its current value first), a number that is not a bare integer or decimal written in place (quoted, tagged, or reached through an alias or a `<<` merge key), a number named twice, more than 64 numbers in all, a `DELTA` that is not positive, `-size` outside 32 to 512 and `-max-evals` outside 1 to 20,000. A length or size that must stay positive is kept at 0.1 mm or more.

The search compares masks at most `-size` pixels (128 by default) on their longest side: each view's rectangle shrinks by the smallest whole factor that fits, a block of the reference counting as silhouette when half of it is. The cost of a view is every model pixel outside the reference weighted by its distance from the reference, plus every reference pixel the model misses weighted by its distance from the model, over the reference's area, so it keeps falling while a part that misses the reference altogether moves toward it, where IoU stays flat; the views count equally. The search is a compass search: it visits the numbers in `-vary` order and tries each one's step up, then down, keeping the first that lowers the cost; after a sweep that keeps none it halves every step. Steps start at half of `DELTA` and stop below half a pixel for lengths, or the turn that moves the model's extent by half a pixel for `rot` (at least 0.05°), or when `-max-evals` evaluations (400 by default) are spent; there is no time limit and no randomness, so the same files give the same result on every machine of one architecture. A sculpt evaluation traces its silhouettes on every core, and a CAD evaluation rasterises its triangles on one core; the result does not depend on how many cores there are. The values the search moved are then rounded to 0.1 mm (0.0001 rad for `rot`) and scored again, so the reported result is what the written file gives; a number it never moved keeps its exact value and text, and when rounding loses the whole gain every number keeps its own. After each sweep it writes a line such as `kiln fit: sweep 7  evals 182/400  cost 0.0412  iou 0.873  max step 0.0025 m` to stderr, the IoU being the views' mean at the search's resolution, so stdout keeps only the result, one JSON document with `-json`.

The output, `out/<name>.fit.sculpt.yaml` unless `-o` names another file or the input itself, is the input with only the fitted numbers' bytes changed: comments, key order, flow or block style and a generated JSON layout stay as they were. The report gives the evaluations used and `evalsPerSecond`, the rate the search made them at, which tells how long a larger `-max-evals` or `-size` would take on the same machine, `converged` and `stopReason` (`converged` or `budget`), the cost before and after, and for each view its cost and its IoU before and after, the IoU measured at the reference's own resolution exactly as `kiln compare` measures it. `params` is the patch: each number's `path`, the `line` and `column` it is written at, its `unit`, its value `before` and `after`, the change, its range `lo` to `hi`, `atBound` and `unobserved`. A sculpt a script generates gets regenerated, so apply the patch to the script rather than keeping only the rewritten file.

Silhouettes leave a lot unsaid, so fit narrowly:

- Fit what the views see. A depth along the only view's axis changes no silhouette (`fit-param-unobserved`), and a part hidden behind another in every view cannot be told apart. Give each number a view that shows it.
- Vary a few parts at a time, the ones `kiln compare`'s regions point at, with small ranges. Many coupled numbers, such as a tube point's position against its radius, can match the outline with a lumpy shape; a narrow `DELTA` keeps the search near what you meant.
- A number that ends on the edge of its range (`fit-param-at-bound`) wanted to go further: widen its `DELTA` only after checking the reference's scale and anchor, since a wrong `metresPerPixel` pulls every size the same way.
- Render the result and compare again: the cost measures outlines, not whether the shape reads right.

The loop is author, `kiln compare`, `kiln fit` with narrow ranges on the parts the regions name, then render and compare again.

## 2D scenes

A scene file with no 3D content, no `environment` and no object with a `camera`, `light`, `mesh`, `model`, `gridMap`, `terrain`, `csg`, `path3d`, `posZ`, 3D rotation or `scaleZ`, that draws sprites, particles or a tilemap or sets `virtualWidth` and `virtualHeight`, is a 2D scene, as NSGo Game decides it; every scene before version 4 is one. `kiln render`, `frames`, `inspect` and `check` take it, with `-size`, `-ss`, `-anim`, `-fps`, `-loop`, `-t`, `-frame`, `-transparent`, `-json`, `-o` and, for `frames`, `-range`, `-only`, `-gif`, `-mp4` and `-sheet`; the 3D flags and the other commands refuse it with a usage error. [The hop example](../apps/kiln/examples/hop/README.md) is a complete one.

- Kiln builds it with NSGo Game's `sceneformat.Build` and draws it with `BuiltScene.Draw` into NSGo Game's software canvas rasterizer. The virtual viewport (`virtualWidth` x `virtualHeight`, from the top left, through the scene's `camera`) is scaled uniformly to fit `-size` and centred; the rest is `backgroundColor`, or kiln's clear colour when the scene has none. Sprites are sampled nearest, so pixel art stays crisp at a whole-number scale.
- A sprite's `atlas` names a TexturePacker (JSON Hash or Array) or Aseprite JSON atlas without its `.json`, by its base name or its path from the project root, and the atlas's `meta.image` names its PNG relative to the JSON. The project root is the nearest directory above the scene holding a `game.yaml`, else the scene's own directory. `kiln sprite` writes an atlas a 2D scene can name.
- The cutscene plays 2D tracks: camera clips `hold`, `pan` and `follow`, actor clips `walk`, `drop`, `patrol` and `state`, animation clips keying 2D properties such as `sprite.frame`, activation, driver and control tracks. A 3D action is `anim-rejected` and a target the scene lacks is `anim-node-missing`, each on its line.
- The scene's findings are its schema, parse and build: an atlas the project lacks is `missing-asset` on the sprite's `atlas`, a frame the atlas lacks is `build-failed` on its `frame`, and the object is left out so the rest still builds. A frame in which every pixel is the background is `empty-render`. The 3D lints and the framing, IK and seam checks do not apply.
- `inspect` reports the virtual size, the counts of objects and sprites, each layer, the 2D camera at the pose, `-track` positions (`x`, `y`) at every frame and, with `-render`, the frame's pixel hash.

### Sprite sheets

`kiln sprite` bakes 3D scenes into one sheet and atlas for a 2D game, and `kiln.BakeSprite` does the same from Go. The default atlas is TexturePacker's JSON Hash with Aseprite frame tags and slices, which NSGo Game's `sprite.LoadAtlas` reads; `-atlas-format kiln` lists every frame with its subject, clip, direction, points and boxes for tools of your own, and `sprite.LoadAtlas` does not read it.

```sh
kiln sprite hero.scene.yaml -anim idle=idle.cutscene.yaml -anim walk=walk.cutscene.yaml -loop=walk \
  -dirs 8 -mirror -points hand_r,muzzle -hitboxes body -size 64x64
kiln sprite props.scene.yaml -subjects sword,shield,potion -dirs 1 -ppm shared -size 32x32
```

- Repeating `-anim name=file` puts several clips in one atlas. Frames are named `<clip>_<direction>_<NNNN>` and each clip and direction is a tag `<clip>_<direction>`, played for `1/-fps` a frame; `-loop` loops every clip, `-loop=walk,run` only those, and the others play once. Every clip of a subject shares its scale and anchor.
- `-subjects` packs object ids of the scene, each framed alone, or scene and model files, named by file, under the same cameras. A subject's frames are named by its id, with the direction when `-dirs` is above 1 and the clip and frame number when animated. Each is fitted to its cell unless `-ppm` fixes the pixels per metre or `-ppm shared` takes the largest scale at which every subject fits, so props keep their relative size. Subjects from different scene files keep their own lights; `-studio` gives them one rig.
- `-points` projects objects or bones into every frame as named points, which `sprite.Frame.Point` returns in pixels of the untrimmed cell. `-hitboxes` records each listed object's projected bounding box as a rectangle in the frame's `shapes`, in the order listed.
- `-mirror` renders the directions from the front round to the back and records the others as frames with `flipX` that reuse the mirrored pixels, for subjects symmetric left to right. `sprite.LoadAtlas` gives them `FlipX`, so a sprite draws them mirrored with their pivot, points and shapes, which the atlas records as those of the picture it reuses. `-start-angle` must put every direction's mirror image among the directions.
- The atlas records what rendered it, `device`, `deviceBackend`, `deviceAdapter` and `goarch` (in `meta` of a TexturePacker atlas). `sprite` defaults to `-device cpu`, so a sheet is the same on every machine of an architecture; `-device gpu` or `auto` is faster, but its pixels depend on the GPU and driver.

## Common mistakes

This scene has five of them:

<!-- kiln: mistakes.scene.yaml expect=z-is-draw-order,radians-expected,scaled-parent,csg-first-op-ignored,csg-disjoint-union -->
```yaml
version: 4
name: Mistakes
layers:
  - name: main
    objects:
      - id: cam
        "y": 1
        posZ: 3
        rotX: -0.3
        camera:
          fov: 40
          current: true
      - id: sun
        "y": 3
        rotX: -0.9
        light:
          kind: directional
      - id: ground
        scaleX: 3
        scaleZ: 3
        mesh: plane
      - id: crate
        "y": 0.25
        z: 1
        rotY: 45
        scaleX: 0.5
        scaleY: 0.5
        scaleZ: 0.5
        mesh: box
      - id: table
        x: -0.8
        "y": 0.2
        scaleX: 2
        scaleY: 0.4
        mesh: box
        children:
          - id: lamp
            "y": 0.75
            mesh: sphere
      - id: nut
        x: 0.9
        "y": 0.1
        csg: {op: union}
        children:
          - id: nut_hole
            csg: {shape: cylinder, radius: 0.02, height: 0.3, op: subtract}
          - id: nut_body
            csg: {shape: cylinder, radius: 0.05, height: 0.2, segments: 6}
      - id: pair
        x: 0.6
        "y": 0.1
        posZ: 0.8
        csg: {op: union}
        children:
          - id: pair_a
            x: -0.3
            csg: {shape: box, size: [0.2, 0.2, 0.2]}
          - id: pair_b
            x: 0.3
            csg: {shape: box, size: [0.2, 0.2, 0.2]}
```

<!-- kiln: output check mistakes.scene.yaml -->
```text
mistakes.scene.yaml:24:9: warning z-is-draw-order: z: 1 is the 2D draw order, not a position; it does not move a 3D object; fix: posZ: 1
mistakes.scene.yaml:25:9: warning radians-expected: rotY: 45 is more than a full turn; scene rotations are radians; fix: rotY: 0.7854 (45 degrees in radians)
mistakes.scene.yaml:33:9: warning scaled-parent: non-uniform scale (2, 0.4, 1) on an object with children shears their rotations, so their world transforms are inexact; fix: keep parents and joints unscaled: move the scale to a leaf child that holds the geometry
mistakes.scene.yaml:46:63: warning csg-first-op-ignored: op: subtract on the first part of combiner "nut" is ignored: the first part is the solid the others combine with; fix: put the solid to cut from first and give this part's op to a later part, or remove the op
mistakes.scene.yaml:53:9: warning csg-disjoint-union: union "pair" joins 2 parts that do not touch, which costs a boolean and merges separate parts into one mesh; fix: make each part its own object under an empty parent, and keep csg unions for parts that overlap
```

Warnings do not fail `check`; errors do. In this cutscene the crank turns a little short of two turns, and the pole sits at the crank axle, inside the circle the foot draws:

<!-- kiln: slips.cutscene.yaml scene=pedal.scene.yaml flags=-loop expect=loop-seam,ik-flip -->
```yaml
version: 2
kind: timeline
scene: pedal.scene.yaml
length: 2s
tracks:
  - id: pedalling
    kind: animation
    target: crank
    clips:
      - {start: 0s, duration: 2s, animation: slips.animation.yaml}
  - id: leg
    kind: ik
    upper: hip
    lower: knee
    end: ankle
    clips:
      - {start: 0s, duration: 2s, target: pedal_r_foot, pole: [0, 0.4, 0.1]}
```

<!-- kiln: slips.animation.yaml -->
```yaml
type: animation
version: 1
length: 2
tracks:
  - property: rotZ
    keys: [{time: 0, value: 0}, {time: 2, value: -12.2}]
```

<!-- kiln: output check pedal.scene.yaml -anim slips.cutscene.yaml -loop -->
```text
pedal.scene.yaml:21:11: info coarse-shadow: one shadow-map texel is 0.0049 m, more than a quarter of "spindle_l" (0.015 m across), so its shadow will be blocky or missing; fix: pass -shadow-res 1024 (0.0024 m per texel), or set light.shadow.maxDistance to shadow only what is near the camera, or shrink the scene's extent, usually the ground: the 512 px shadow map spans 2.5 m
slips.cutscene.yaml:10:35: warning loop-seam: "crank" does not end the loop where frame 1 starts: at t=2 s it is turned 21° from t=0 [frames 1,24]; fix: make each track of slips.animation.yaml that keys "crank" end where it starts (its value at t=2 s of the cutscene equal to its value at t=0), or loop the animation with a length that divides 2 s
slips.cutscene.yaml:11:5: warning loop-seam: "hip" does not end the loop where frame 1 starts: at t=2 s it is turned 5.95° from t=0 [frames 1,24]; fix: ik "leg" follows its goal and its upper joint; loop the tracks that move them so they return to their frame-1 pose at t=2 s
slips.cutscene.yaml:11:5: warning loop-seam: "knee" does not end the loop where frame 1 starts: at t=2 s it is turned 12.1° from t=0 [frames 1,24]; fix: ik "leg" follows its goal and its upper joint; loop the tracks that move them so they return to their frame-1 pose at t=2 s
slips.cutscene.yaml:17:57: warning ik-flip: ik "leg": the knee flips to the other side of the leg 4 times [frames 5,11,17,23]; fix: move the pole farther out on the side the knee should bend to, so it never crosses the line from the upper joint to the goal
```

A misspelt id is an error, and an animation with errors is not swept:

<!-- kiln: typo.cutscene.yaml scene=pedal.scene.yaml expect=anim-node-missing -->
```yaml
version: 2
kind: timeline
scene: pedal.scene.yaml
length: 2s
tracks:
  - id: pedalling
    kind: animation
    target: crnak
    clips:
      - {start: 0s, duration: 2s, animation: pedalling.animation.yaml}
```

<!-- kiln: output check pedal.scene.yaml -anim typo.cutscene.yaml -->
```text
pedal.scene.yaml:21:11: info coarse-shadow: one shadow-map texel is 0.0049 m, more than a quarter of "spindle_l" (0.015 m across), so its shadow will be blocky or missing; fix: pass -shadow-res 1024 (0.0024 m per texel), or set light.shadow.maxDistance to shadow only what is near the camera, or shrink the scene's extent, usually the ground: the 512 px shadow map spans 2.5 m
typo.cutscene.yaml:8:5: error anim-node-missing: no object "crnak" in the scene; fix: the nearest id is "crank"
```

The `[frames 5,11,17,23]` part lists the frames a finding holds for, merged into ranges such as `3-4,15-16`. The hip and the knee miss the seam only because the crank does; fixing the crank's animation fixes theirs. With `-json` the same findings are objects with `severity`, `code`, `stage`, `file`, `line`, `column`, `field` (the path in the file, such as `tracks[2].clips[0].pole`), `object`, `frames`, `message`, `fix` and, for `floating-part` and `pivot-off-axis`, `suggest: {object, posDelta}`, the move that fixes it.

In a sculpt file, every group is fused unless it says otherwise: parts closer than about two voxels of the sculpt's grid weld into one slab however small their `k`, so a stack of thin feathers or plates reads as one lumpy mass. Make them a group with `surface: separate`, and `shells: member` when each part should stay a surface of its own (see [Separate shells](#separate-shells)).

## Rendering limits

kiln renders with no window, on the machine's GPU or on NSGo's software GPU (or through NSGo Game's offline CPU path tracer with `-renderer pathtrace`). A few things follow from the raster renderer it draws through:

- `-device cpu|gpu|auto` picks the device of `render`, `frames`, `views`, `inspect -render`, `sprite`, `turntable`, `material` and `batch`. `cpu` is NSGo's software GPU, whose pixels are exact within one architecture. `gpu` renders on the machine's GPU through NSGo's headless hardware renderer (Metal on macOS, Direct3D 11 on Windows, OpenGL through EGL on Linux), often a hundred times faster, and fails when the machine has none; `auto` uses the GPU when there is one and the software GPU otherwise. `auto` is the default, except for `sprite` and `batch`, which produce shipped assets and default to `cpu`. GPU pixels are close to the software GPU's (a few pixels on triangle edges differ) but depend on the GPU and its driver. A run renders every frame, pass, sub-frame and batch job on one device, which the JSON output and `manifest.json` record as `device`, `deviceBackend`, `deviceAdapter` and, when a `gpu` or `auto` run renders on the CPU, `deviceFallback`. These render on the CPU whatever `-device` says, giving that reason: `-shading face-orientation`, `uv`, `matcap`, `ao` and `weights`, `-fast`, `-renderer pathtrace` and 2D scenes. `-device gpu` says so on stderr; `auto` only records it. On the GPU, `frames` and `sprite` render on one copy of the scene unless `-workers` asks for more. `kiln preview` takes `-device` too.

- The directional shadow map is 512 px unless you pass `-shadow-res`, and spans the bounds of everything drawn, so a large ground makes every shadow coarse (`coarse-shadow`, whose fix names the resolution that would be fine). Keep the ground just large enough for the shot, or set the light's `shadow.maxDistance` so the map covers only what is within that distance of the camera.
- Up to 1 directional light, 1 point light and 4 spot lights with `shadows: true` cast shadows (`extra-shadow-light`).
- A material `blend` other than `lighter`, `multiply` or `screen` draws as alpha blending in 3D, which `unrendered-field` reports. Decals with their normal maps, `label3d` and `sprite3d`, material `vertexColors` on CSG parts, `environment.autoExposure`, 3D particles, procedural and physical skies, bloom (`environment.glow`), SSAO, SSR, depth of field (`camera.dof`), lens/screen effects, light fade, spot projectors, and `shadow.bias` / `normalBias` / `opacity` / `maxDistance` / `softness` / `cascades` are all rendered. Auto exposure converges on each frame on its own, so frames of a sequence do not adapt from one another; `-format hdr` and `exr` write the scene's linear light before any exposure.
- glTF models containing content the renderer skips (point/line primitives, skins whose joints fall outside `modelNode`, `KHR_lights_punctual` lights when `modelLights` is not true, or extensions NSGo Game ignores, such as `KHR_materials_specular`) are reported as `model-dropped-content`.
- For smoother edges render with `-msaa 4`, which costs about 15% more than one sample, or follow the scene's `environment.antialiasing` (`msaa2x` and `msaa4x` give 4 samples, as the software GPU has no 2x). `-fxaa auto|on|off` (default `auto`, following `environment.antialiasing: fxaa`) runs a fast CPU FXAA pass on the final output image and stacks with `-msaa` and `-ss`. `-ss 2` or `-ss 3` renders N times larger in each direction and averages each N×N block, which also smooths shading detail inside triangles, at N² the cost. Scenes with local fog volumes, smoke domains, SSR or depth of field render with one sample: `-msaa 4` is then an error, and `msaa4x` in the scene falls back to one sample.
- Local fog volumes sample the directional shadow map along each ray for light shafts; `-fog-shadow-samples` (0–8, default 4; 0 disables shadow sampling) controls quality.
- `-transparent` writes RGBA PNGs with the background (sky and clear color) at alpha 0 while keeping sky IBL lighting on surfaces; it is refused with `-gif`, `-mp4`, and scenes with fog volumes or smoke domains.
- `-format png16` renders into a linear `RGBA16Float` offscreen target and writes 16-bit tone-mapped PNGs to avoid 8-bit banding on smooth gradients; `-format hdr` writes unclamped scene-referred Radiance `.hdr` (including 360° panoramas and path-traced renders) and `-format exr` writes unclamped half-float RGBA OpenEXR `.exr` (preserving alpha under `-transparent`).
- `-region X,Y,W,H` crops rendering to a sub-rectangle of `-size` with identical full-frame projection, LOD and shadows (like Blender's Render Region).
- `-passes beauty,unlit,depth,normal,id|all` renders multiple AOV passes in one run on a shared session (`<out>.<pass>.png`), writing an `idMap` (`#rrggbb` to object id) whenever `id` is included; `-depth-range near,far` controls linear depth contrast.
- `-shading lit|clay|unlit|depth|normal|id` selects shading (`clay` applies a neutral matte grey override material while keeping lights and shadows); `-wireframe` (with optional `-wireframe-color #rrggbb`) overlays depth-tested 1 px triangle edges independent of `-ss`; `-renderer pathtrace` renders through NSGo Game's offline CPU path tracer with `-spp`, `-bounces` and `-seed`.
- `-fast` switches `kiln render`, `kiln frames`, `kiln views` and the `-preview` output of `kiln sculpt`, `kiln cad`, `kiln bakemaps` and `kiln assemble` to Kiln's pure-Go multi-core tile preview rasterizer (skipping software GPU setup, shadow maps and probe baking). It supports `lit`, `clay`, `matcap` (`-matcap clay|pearl|chrome|normal`), `normal`, `silhouette`, `unlit` and `depth` shading, tangent-space normal maps, skinned meshes, `-transparent`, perspective/orthographic cameras and a lightweight screen-space cavity accent so 200k–1M triangle models preview rapidly during iterative modeling loops while staying bit-identical within one `GOARCH`.
- `-view front|back|right|left|top|bottom|iso` and `-frame-object <id>` auto-frame Blender-style orthographic or isometric viewpoints without editing the scene camera; `kiln views` writes a labelled multi-angle turnaround sheet, `kiln turntable` orbits 360° into frames/sheet/GIF/MP4 without a cutscene, `kiln inspect -pick` / `-measure` raycast screen pixels and measure closest surface distances, and `kiln diff` compares two PNGs with metrics and a visual diff.
- `-motion-blur N` (1–64) and `-shutter F` (`(0, 1]`, default 0.5) average N sub-frame poses per frame around the frame time; each sub-frame is a full render, so CPU time grows with N, but frames up to 0.5 megapixels (output size times `-ss` squared) render up to four sub-frames at once on copies of the scene, with the same pixels; `-panorama equirect` renders 6 90° cube faces of `ceil(W/pi)` px into a 2:1 equirectangular image (perspective cameras only).
- Unbaked `reflectionProbe` and `lightProbeGrid` objects are baked automatically at the authored pose when `-probes auto` (default) is active and cached under `<user cache dir>/kiln/probes` by content hash (`-probes off` skips baking). Static lightmaps are baked offline with `kiln bake <scene.yaml>`, writing `<scene>.lightmaps.yaml` beside the scene, which `render`, `frames`, `inspect` and `check` load automatically. `kiln export <scene.yaml> -o <out.glb>` exports a built scene (and optional `-anim` cutscene sampled at `-fps`) to a binary glTF 2.0 file.
- A render where nothing was drawn is an error (`empty-render`), so a camera pointed at nothing is not mistaken for a dark scene. A lit or clay render of a scene with nothing to light it warns `no-lights`, as `check` does, unless `-studio` lights it, and one that drew something but came out black or a single colour warns `blank-render`.

## Determinism

- With `-device cpu`, the same scene, cutscene and animation files, time, `-fps`, `-size`, `-ss`, `-msaa`, `-fxaa`, `-fog-shadow-samples`, `-format`, `-transparent`, `-shading`, `-panorama`, `-motion-blur`/`-shutter`, `-motion-path`, `-probes` and `-renderer`/`-seed` give exactly the same pixels on every machine of one architecture (Go's GOARCH, such as `amd64` or `arm64`). `manifest.json` records `goarch`, the render settings and each frame's `pixelSha256`, a hash of the RGBA pixels (or big-endian RGBA64 pixels for `-format png16`) rather than of the PNG bytes, along with the inputs: the scene and the cutscene (`anim`) with their SHA-256 sums, every animation file the cutscene plays (`animFiles`, each a `file` and its `sha256`), and `fps`, `length` (seconds) and `loop`.
- Across architectures some pixels differ slightly, because arm64 fuses multiply-adds that amd64 rounds separately. Poses are numbers kiln and NSGo Game compute in software and agree within 1e-4 on every architecture; kiln's tests hold poses to that, and hold renders to small images compared with a tolerance (each channel within 3, at most 0.5% of pixels off).
- `kiln sprite` and `kiln frames` render cells and frames several at once on copies of the scene and commit them in order, so `-workers` never changes the output; scenes with smoke domains, whose frames depend on the frames before, render one after another. Every frame picks its LOD levels and visibility ranges from its own camera, without the hysteresis a game applies from frame to frame, so a frame is the same whether rendered alone, in a sequence or out of order.
- A GIF made from the same frames is the same bytes: one palette for the whole clip, chosen deterministically, with no dithering.
- A 2D scene's pixels come from NSGo Game's canvas rasterizer, which samples sprites nearest; they are exact within one architecture, and the hop example's golden is compared with the same tolerance.
- `kiln sprite -pixel-art` shrinks, thresholds alpha, picks the median-cut palette, dithers and outlines with integer arithmetic only, so the same rendered cells give the same sprite sheet everywhere; across architectures the cells themselves can differ in a few edge pixels, which the alpha threshold turns into whole pixels.

## Diagnostic codes

The stage says which step found the problem: `schema`, `parse`, `lint` and `build` load the scene, `scene` measures the built scene at the pose being checked, `anim` loads the cutscene and its animation files against the built scene, `sweep` poses every frame, `bake` bakes static lightmaps and probes, `mesh` runs `kiln mesh`'s modifiers and `kiln rig`'s fit, `export` writes a mesh file, `render` draws, `compare` compares a model with a reference file, and `fit` fits a sculpt to one.

| Code | Stage | Severity | Meaning |
| --- | --- | --- | --- |
| `schema` | schema | warning or error | The file does not match the scene schema. An error when the file also fails to parse, otherwise a warning. |
| `parse` | parse | error | The scene format rejects the file; the message says what it expected. |
| `radians-expected` | lint | warning | A rotation is over a full turn: probably degrees. The fix gives the radians. |
| `z-is-draw-order` | lint | warning | `z` is set on a 3D object; the position is `posZ`. |
| `rotation-is-2d` | lint | warning | `rotation` is set on a 3D object; use `rotX`, `rotY` and `rotZ`. |
| `csg-first-op-ignored` | lint | warning | A combiner's first child has an op other than union, which is ignored. |
| `csg-disjoint-union` | lint | warning | A union joins parts that do not touch. |
| `polygon-winding` | lint | info | A polygon is clockwise; it is reversed when built. |
| `scaled-parent` | lint | warning | A non-uniform scale on an object with children. |
| `unrendered-field` | lint | info | A valid field the renderer does not draw. |
| `extra-shadow-light` | lint | warning | More shadowed lights of a kind than the renderer supports (1 directional, 1 point, 4 spot). |
| `particles-idle` | lint | warning | A `particles3d` emitter without `autostart`: only game code starts one, so kiln never draws it. |
| `camera-unknown` | scene | error | `-camera` names no camera: neither a camera object nor a model's glTF camera node. The message lists the camera ids. |
| `build-failed` | build | error | Building an object failed; it is left out and the rest is built. |
| `csg-failed` | build | error | A CSG boolean failed, on invalid input or over the complexity limit. |
| `missing-asset` | build or anim | error or warning | A material, model or animation file does not exist, or, as a warning, a cutscene's sound or music `source`. |
| `object-skipped` | build | info | An object left out of the build because of the error before it. |
| `model-dropped-content` | build | info or warning | A glTF model contains content the renderer ignores (such as point/line primitives, a skin with joints outside `modelNode`, `KHR_lights_punctual` lights without `modelLights: true`, or an extension NSGo Game ignores, which `kiln mesh` and `kiln export` also drop). |
| `model-material-converted` | build | info | A glTF model's materials were converted to metallic-roughness from another material model, such as `KHR_materials_pbrSpecularGlossiness`, so they approximate the original look. |
| `no-camera` | scene | error | The scene has no camera. |
| `no-lights` | scene | warning | The scene declares no light, no `environment` section and no baked lighting. |
| `outside-view` | scene | error | Nothing of an object is in the camera's view. |
| `behind-camera` | scene | warning | Part of an object is behind the camera. |
| `too-small` | scene | warning | An object covers under 16 pixels. |
| `camera-inside` | scene | warning | The camera is inside an object. |
| `floating-part` | scene | warning | Parts that touch neither the ground nor anything resting on it; comes with `suggest`. |
| `coarse-shadow` | scene | info | A shadow-map texel is larger than a quarter of the smallest shadow caster, named `"object"/node` when it is one part of a model. |
| `skin-weights-invalid` | scene | error | A skin's vertex weights are broken: negative, not finite, not summing to 1 (within 0.001), on a joint past the skin's joints, or a skinned glTF primitive whose `JOINTS_0` or `WEIGHTS_0` does not give every vertex an entry, which NSGo Game then draws rigid. Weights of a glTF skin are read from the file, before NSGo Game normalises them, and summed over every `JOINTS_n`/`WEIGHTS_n` set. A vertex with no weight at all is `skin-vertex-unweighted` instead. |
| `skin-vertex-unweighted` | scene | error | Vertices of a skin have no weight on any joint, so NSGo Game binds each wholly to the first joint it lists and they do not follow the bones around them. |
| `skin-influences-dropped` | scene | warning | A glTF skin gives vertices more than four influences across its `JOINTS_n`/`WEIGHTS_n` sets. NSGo Game keeps each vertex's four largest and renormalises them, so kiln and the game draw those vertices without the rest; the message gives the largest share of a vertex's weight dropped and names the joints that carry only dropped weight. |
| `skin-joint-unweighted` | scene | info | Joints of a skin carry no vertex weight in any set, listed by the id a cutscene names them by; end effectors and helper joints are fine. |
| `skin-weight-bleed` | scene | warning | At least 0.5% of a skin's vertices are weighted 0.1 or more to two joints three or more bones apart in its hierarchy, such as a forearm and the spine, so moving one drags the other's part of the mesh; with the pair most often at fault. |
| `skin-joint-outside` | scene | warning | Weighted joints of a skin sit outside the mesh they deform at bind pose, by more than 2% of its largest extent, so the mesh around them shears instead of bending. |
| `anim-parse` | anim | error | NSGo Game does not accept the cutscene, an animation file or an animation graph (also a clip, mask bone, parameter or condition its model lacks): an unknown key, a wrong type, a missing or out-of-range value; or the cutscene plays a video, or names an animation outside its directory. |
| `anim-scene-mismatch` | anim | warning | The cutscene's `scene` does not name the scene being rendered; the fix gives the path that does. |
| `anim-node-missing` | anim or sweep | error | No object has this id, or a node-path id names no built node of the model (a missing or shared name, an index out of range, a node outside `modelNode`); the fix names the nearest id and, for a model, its joints, and for a misspelt model object in a node path, the nearest node path. In the sweep stage the id came from `-track`. |
| `anim-bad-prop` | anim | error | An animation file keys a property the 3D timeline player does not animate (not one of the nine transform fields or `light.*`, `camera.*`, `material.*`, `morph.*`), or keys one with frames or unsupported colour keys. |
| `keys-invalid` | anim | error | An animation file's keys are invalid, such as times out of order. |
| `ik-chain-broken` | anim | error | `lower` is not a child of `upper`, `end` is not a child of `lower`, or a bone has no length. |
| `ik-target-in-chain` | anim | error | The IK target moves with the chain it is the target of. |
| `scaled-joint` | anim | error | An ik track's upper joint has a non-uniform scale. |
| `anim-rejected` | anim | error | NSGo Game's timeline player refuses a track, such as a 2D action or a `useCamera` target that is not a camera; the message is the player's. |
| `anim-unsupported` | anim | warning or error | A clip that needs what only game code supplies: a `state` clip or a `move3d` clip's `state` (warning; the clip changes nothing else), or a `simulation` track, which needs a physics world (error). |
| `pivot-off-axis` | anim | warning | An object an animation spins (one rotation keyed over at least a full turn) is off the centre of what it turns, so it wobbles; comes with `suggest`. |
| `retarget-unmapped` | anim | warning | `kiln retarget`: a humanoid role maps to a target bone but not to a source bone, so that bone keeps its rest pose. |
| `retarget-dropped-channel` | anim | warning | `kiln retarget`: the source clips move bones that map to no humanoid role or to one the target lacks, so their motion is not carried over. |
| `ik-unreachable` | sweep | warning | Frames where the target is out of the chain's reach, with the largest overshoot. |
| `ik-near-limit` | sweep | warning | Frames where the chain is within 2% of its reach of fully stretched or fully folded. |
| `ik-flip` | sweep | warning | Frames where the knee changes side. |
| `ik-error` | sweep | warning | Frames where the end is more than 1 mm from its goal after every ik track is solved. |
| `loop-seam` | sweep | warning | With `-loop`, an object's pose at t = length differs from t = 0, or the camera the view is rendered through at t = length (the cutscene's or the scene's) is not where frame 1's is. |
| `cycle-seam` | sweep | warning | A track of a looping animation does not end where it starts, so its value jumps each time the animation repeats inside its clip. |
| `extrapolate-held` | sweep | warning | A clip plays an animation past its `length` without looping, so a track's `extrapolate` stops there and the value holds. |
| `anim-intersect` | sweep | warning | With `-anim-contacts`, two objects whose meshes are apart at rest intersect in some frames, with the deepest point; an object and one under it are not compared. |
| `anim-below-ground` | sweep | warning | With `-anim-contacts`, an object on or above the ground at rest dips more than 1 mm under it, with the deepest point. |
| `anim-slide` | sweep | warning | With `-anim-contacts`, a vertex within 5 mm of the ground drifts more than 1 cm along it before it lifts, as a sliding foot. |
| `anim-pop` | sweep | warning | With `-anim-contacts`, an object moves (a quarter of its size or more) or turns (30° or more) between two frames over 4 times as far as in the frames around them. |
| `skin-collapse` | sweep | warning | With `-anim-contacts`, the skin weighted between a joint and its parent shrinks under 40% of its rest cross-section, the candy-wrapper pinch of a joint turned far about its length (about 120° for a sculpted elbow). |
| `cloth-intersect` | sweep | warning | With `-anim-contacts`, two visible `cloth3d` sheets cross at an output frame or a simulation tick, including the initial pose. In `animContacts.clothPairIntersections`, each `peakCrossings` pair indexes the draw triangles of `object` and `other`, respectively. Touching and coplanar sheets do not count. Adjust initial placement, pins or motion. For an initial overlap, use `kiln cloth-separate input.scene.yaml -object banner -o clear.scene.yaml` to translate the selected rest grid and its pins away from every other sheet. Automatic placement chooses the shortest tested translation along face, edge and edge-cross-product axes. Use `-along y` to force upward motion. Clearance defaults to the sum of particle radii per pair, or supply `-gap` in metres. The new file must be a sibling of the input. Check the animation again after moving the pins. For mutual contact, assign the same nonempty `contactGroup` to both sheets. |
| `cloth-self-intersect` | sweep | warning | With `-anim-contacts`, nonadjacent triangles in a simulated `cloth3d` grid cross. Kiln also samples cloth simulation ticks between output frames. Each frame range includes the intervals from those frames up to the next frame or clip end, exclusive. The `animContacts.clothIntersections` report identifies the object, ranges, peak triangle pair count, first peak frame, `maxTimeSeconds` and a world-space point. At that peak, `peakCrossings` lists up to 16 pairs of zero-based triangle indices in the cloth draw mesh and their world-space points, ordered by index. The total includes all pairs. Touching surfaces do not count. Check `selfContact` and `particleRadius`, try `sweptSelfContact` for fast folds, or enable `meshSelfContact` for triangle crossings and increase `substeps` for tight folds. |
| `skin-self-intersect` | sweep | warning | With `-anim-contacts`, the triangles of a skinned object that one joint weighs most cross those of a joint that is not it, its parent or its child, or two parts of the object such as a garment and the body under it cross, though they do not at rest; with the joints and a crossing point. |
| `empty-render` | render | error | Nothing was drawn. |
| `blank-render` | render | warning | A lit or clay render drew something but came out nearly black (99% of its opaque pixels at most 8 of 255) or a single colour. |
| `probes-baked` | render | info | Unbaked reflection probes or light probe grids were baked (or loaded from cache) before rendering. |
| `probe-bake-failed` | render | warning | Baking an unbaked reflection probe or light probe grid failed; that probe renders unbaked. |
| `panorama-ortho` | scene | error | `-panorama equirect` cannot render through an orthographic camera. |
| `panorama-fov-ignored` | scene | warning | The camera sets `fov`, which `-panorama equirect` ignores. |
| `bake-no-static` | bake | error | `kiln bake` found no visible object with `lightmap: {static: true}`. |
| `bake-failed` | bake | error | `kiln bake` failed to bake the scene's lightmaps or light probes. |
| `bake-input-ignored` | bake | warning | `kiln bakemaps` leaves out a high-poly input: a material feature no baked map carries (clearcoat, transmission, IOR, custom shader, unlit or toon shading, outline, rim, backlight, anisotropy, sheen, subsurface, add, multiply or screen blending, front-face culling, lightmap), morph targets, a KTX2 texture it cannot decode, emission or alpha that an explicit `-maps` omits, or a skin a `-low` without one cannot keep. |
| `bake-uv-coverage-low` | bake | warning | The low-poly UV charts cover under 30% of the `kiln bakemaps` atlas, so most texels are wasted; the fix names a `-size` or triangle target, or `-unwrap-uv` for a `-low` mesh. |
| `bake-skin-transfer-failed` | bake | error | `kiln bakemaps` without `-low` cannot move the skinned input's skin onto the merged mesh, such as when the input deforms with more than one skin; nothing is written. |
| `project-unseen` | bake | warning | No `kiln project` view sees more than a quarter of the model's surface, so its colour there comes only from the fill; the coverage map shows it in red. The fix is a view facing it, a larger `-max-angle`, or `-fill original` to keep the model's own colour there. |
| `project-registration` | bake | warning | A `kiln project` view's subject overlaps the model's silhouette by under 0.75 IoU after registration, so its colours land off their surface: the art is drawn in another pose or proportions, or the view is misplaced. |
| `budget-exceeded` | scene | error | Visible triangles, vertices, materials, draw calls, skin bones, a texture's size or the textures' memory exceeded the game asset budget (`-budget`, `-max-tris`, `-max-verts`, `-max-materials`, `-max-draw-calls`, `-max-bones`, `-max-texture-size`, `-max-texture-mb`). |
| `texel-density-spread` | scene | error | The densest textured part has more than `-max-texel-spread` times the texels per metre of the sparsest, which the message names. |
| `pbr-albedo-range` | scene | warning | A material's mean base colour is darker than sRGB 30 or brighter than 240 (`-pbr-ranges`, on in every `-budget` preset). |
| `pbr-metallic-range` | scene | warning | Over a quarter of a material's surface has metalness between 0.1 and 0.9 (`-pbr-ranges`). |
| `asset-missing-uv` | scene | error | A visible mesh part lacks UV coordinates when `-require-uv` or `-budget` is active. |
| `asset-not-watertight` | scene | error | A visible mesh has open boundary edges, non-manifold edges or inverted winding when `-require-watertight` is active. |
| `asset-not-grounded` | scene | error | The scene's world bottom `minY` deviates from `y = 0` by more than `0.01 m` when `-require-grounded` is active. |
| `palette-color` | lint | error | A colour a sculpt, CAD, assembly or texture file writes is not in its `palette` or `-palette` file; the fix names the palette's nearest colour. |
| `parts-intersect` | scene | error | With `-min-clearance` or `-print`, two objects' closed meshes overlap; the message gives how deep and the fix how far to move the later one. |
| `clearance-too-small` | scene | error | With `-min-clearance` or `-print`, two objects are closer than the limit without touching; the fix gives the move that opens the gap. |
| `wall-too-thin` | scene | error | With `-min-wall` or `-print`, an object has a wall thinner than the limit; the message gives where. |
| `print-not-watertight` | scene | error | With `-print`, an object has open, non-manifold or inconsistently wound edges, so a slicer cannot tell its inside from its outside. |
| `print-needs-support` | scene | warning | With `-print`, an object has downward faces leaning past the process's overhang limit; the message gives the support area and the largest area, the fix a better orientation when there is one. |
| `print-bridge-too-long` | scene | warning | With `-print`, a flat underside spans walls farther apart than the process bridges. |
| `print-hole-too-small` | scene | error | With `-print`, an object has a hole narrower than the process keeps open. |
| `print-pin-too-thin` | scene | error | With `-print`, an object has a pin thinner than the process prints. |
| `print-too-large` | scene | error | With `-print`, the model is larger than the build volume at its print orientation; the fix gives an orientation that fits or the scale that does. |
| `collider-misses-mesh` | scene | error | A collider node of a model lies wholly outside its visible mesh, so it collides where nothing is drawn. |
| `collider-overshoots` | scene | warning | A collider reaches past the visible mesh by more than `-collider-tolerance`; the message gives how far and how much of it lies outside. |
| `collider-coverage-low` | scene | warning | A model's colliders cover less than 95% of its visible mesh's volume, so things pass through the rest. |
| `mesh-modifier-unsupported` | mesh | error | `kiln mesh` refused a modifier that would lose data an object carries: `-repair` or `-mirror` on a skinned part (repair gives its new vertices no joints, and the joints have no left/right map), `-unwrap-uv` on a part whose material samples texture maps through its UVs, `-repair` or a deformer (`-mirror`, `-smooth`, `-taper`, `-twist`, `-bend`) on a part with morph targets, which it would leave behind, any modifier on a part whose skin does not give every vertex its joints and weights, or a deformer on a skinned vertex whose rest joint matrix is singular; also `kiln mesh -unwrap-uv` or `kiln cad` UV charts that do not fit `-uv-size`. Nothing is written; the fix names the flag to drop or the size to raise. |
| `sculpt-color-texture-size` | export | error | `kiln sculpt -color-texture` or `-normal-map` was given a size, or `auto` reached 2048, too small for the sculpt's UV charts with 8 texels between them, so neighbouring charts would sample each other's colours or normals; nothing is written. The fix is a larger `-color-texture` or `-normal-map`, or `-decimate` or `-target-tris` to cut the number of charts. |
| `sculpt-thin-feature` | build | warning or info | A sculpt primitive is thinner than two voxels of the sampled grid (its smallest diameter, a tapered capsule's at its thicker end, a box's smallest side with its bevel, a torus's tube, or twice a tube's largest radius), so the surface stays closed but the primitive comes out thinner than written, in pieces or not at all, and a cut that thin may not cut. The fix names the resolution that samples it, or how thick it must be at resolution 1024. An info when only an open tube's tapered end or lens rim is that thin, unless that tube owns a `sculpt-fragment`, and, once the surface is extracted, when the primitive came out in one piece (it owns vertices and no `sculpt-fragment`). |
| `sculpt-color-blend-ignored` | build | warning | A sculpt primitive sets a `colorBlend` that has no colour edge to apply to, so the colours are the same without it: the first primitive's (an edge blends over the `colorBlend` of the later primitive that meets it) or a blend group's first member's, a group's that holds the first primitive, or that of a subtract or intersect, primitive or group, that sets neither `color` nor `material` and so keeps the colour of what it cuts. The fix is the `colorBlend` of the primitives that meet it, or the document's, or a `color` or `material` on the cut. |
| `sculpt-fragment` | build | warning | A piece of a sculpt's main solid does not connect to its largest piece, so the mesh is several pieces: a part that does not reach the body, or a thin part or connection the grid broke. It is placed on the line of the primitive owning the piece's centroid and gives the piece's size and gap; the fix names the resolution or thickness that keeps it whole, or how far to move the primitive, or a `surface: separate` group for a part meant to stand apart. |
| `sculpt-primitive-buried` | build | info | A sculpt union primitive owns no vertex of the final mesh: it lies inside other primitives, is cut away or extracted nothing. Nothing to fix when it only fills the inside. |
| `sculpt-paint-unused` | build | warning | A sculpt's paint primitive (`op: paint`) colours no vertex of the final mesh: its shape misses the surface, or lies wholly inside the solid deeper than half its `colorBlend`. The fix is to move or grow the shape so it crosses the surface, or to widen its `colorBlend`. |
| `sculpt-shell-empty` | build | warning | A shell of a sculpt's separate group (`surface: separate`) extracts no surface, so the mesh has nothing of it: its cuts remove its members entirely. The warning is on the group's line, or the member's with `shells: member`. The fix is to check the group's cuts, or drop the group. |
| `sculpt-sharp-unused` | build | info | A sculpt primitive sets `sharp: true`, but no vertex near its surface came out on a crease or corner, so `sharp` changes nothing: it joins the solid with a `k` above 0 (its own, or the document's `smoothness` when it sets none), its surface meets nothing at an angle and has no edge the resolution resolves, a later primitive or group with a `k` above 0 rounds it, or a box `round` wider than about two voxels makes its edges round. The fix is `k: 0` on the primitive for a crisp join, a smaller `round`, a higher resolution, or dropping `sharp` where the shape is meant to be smooth. |
| `sculpt-detail-undersampled` | build | warning | A sculpt's detail layer is finer than the grid samples: its `scale` spans fewer than 4 voxels, or its finest octave fewer than 2, so the mesh aliases it into blotches or loses it. The fix names the resolution that samples it, or a larger `scale`. |
| `sculpt-detail-unbaked` | export | warning | A sculpt has `layer: normal` detail layers, but `-normal-map off` or an `.obj` or `.stl` output baked no normal map, so the output shows none of them. The fix is a `.glb` with `-normal-map auto` or a size, or `layer: mesh`. |
| `sculpt-shape-no-effect` | build | warning | A shape's morph target moves no vertex of the mesh by more than a hundredth of a voxel: it changes a primitive whose surface does not show, a buried or cut-away one, or moves a snapped primitive, which snaps back. |
| `sculpt-shape-unmatched` | build | warning | Some vertices found no surface of a shape near where its moving primitives carry them, so its target leaves them off that surface: the shape adds, removes, splits or joins pieces, which the same vertices cannot follow. |
| `sculpt-shape-self-intersect` | build | warning | A shape at full weight makes triangle pairs of the mesh cross that do not cross at rest, folding the surface where a part is pushed through another; the message counts them and gives a point where two cross. |
| `sculpt-shape-dropped` | export | warning | A sculpt's shapes are left out: the output, of `kiln sculpt` or of an assembly it is a part of, is not a `.glb`, which alone carries morph targets. |
| `sculpt-normal-map-coarse` | export | warning | The normal map `kiln sculpt` baked spans a `layer: normal` detail layer's finest octave with fewer than 2 texels on the surface the layer moves, so the map aliases it into noise; a small part gets few texels, as every chart gets the same texels per metre. The fix names the `-normal-map` size that carries it, or is a coarser layer or a mesh layer. |
| `sculpt-normal-map-miss` | export | warning | More than 1% of the texels of the normal map `kiln sculpt` baked found no surface along the mesh normal within the cage, so they show the nearest surface's normal, which can be the wrong side of a thin part. The fix is to decimate less or raise the resolution, so the mesh stays near the surface. |
| `sculpt-empty-group` | build | warning | A sculpt declares a blend group no primitive joins with `group`, so the group changes nothing. The fix is `group: <name>` on the primitives that belong to it, or dropping the group. |
| `sculpt-color-texture-skipped` | export | info | `kiln sculpt -color-texture` was given a size for a sculpt whose primitives all have one colour, so it baked no texture: the material's base colour carries the colour. The UVs are still unwrapped. |
| `export-attribute-dropped` | export | warning or info | The output file cannot carry something the meshes have: an `.stl` writes no materials, an `.obj` only what its `.mtl` takes (no map but the base colour map), and a `.3mf` or `.step` only their base colours, so each drops the other material maps, as well as skins (the rest pose is written) and vertex colours, and a `.glb` drops what NSGo Game's exporter reports it skipped of the meshes and their materials, such as a KTX2-only texture or a custom shader. `kiln export` also lists, as one info per kind, the lights and other scene objects a `.glb` has no place for; `kiln mesh` writes the visible meshes only and does not. |
| `export-anim-dropped` | export | warning | A `.glb` clip keys node translation, rotation and scale and morph target weights only, so `kiln export` or `kiln mesh` leaves out what else a clip animates: a cutscene's activation, actor state, dialogue, sound, music, particle and custom tracks, `material.*`, `alpha`, `light.*` and `camera.*` keys, driver tracks on other properties and a changing camera field of view or projection, and a model clip whose nodes `-center`, `-ground` or `-normalize-size` bake into the vertices. |
| `lod-target-missed` | mesh | warning | A `-lods` triangle count could not be reached: decimation keeps the corners of the model's UV charts and its open borders. |
| `lod-first-node-only` | mesh | info | Under `-lod-layout msft`, NSGo Game draws a node of a `-lods` chain at its finest level at every distance: the sidecar names the levels of the file's first drawable node only, and NSGo Game does not read `MSFT_lod`. |
| `lod-scene-siblings` | mesh | info | `-lod-layout auto` kept a `-lods` chain's levels in the scene, which importers without LOD support draw stacked, because as `MSFT_lod` NSGo Game would have drawn this node at its finest level only. |
| `lod-skipped` | mesh | warning | `-lods` left a node at one level: it has no name or shares it with another node, a coarser level decimated one of its parts away, or a node already has its `_LOD<n>` name. |
| `rig-fit-failed` | mesh | error | `kiln rig` cannot fit the skeleton: the mesh is already skinned, has no arms or legs it can find and no `-landmark` for them, or two landmarks coincide; nothing is written. |
| `rig-landmark-estimated` | mesh | warning | `kiln rig` or an assembly's `autoRig` placed landmarks the mesh does not show, such as arms fused to the torso, from body proportions. |
| `rig-orientation-suspect` | mesh | warning | `kiln rig` or an assembly's `autoRig` found the feet pointing backwards, so the model seems not to face `-front`. |
| `vrm-pose-torn` | export | warning | `kiln vrm`'s T-pose stretched more than 0.1% of the model's triangles past three times their length, most often where a sleeve's weights change sharply at the shoulder, and the stretched mesh became the avatar's rest pose; with the joint the torn triangles hang on. |
| `vrm-not-t-pose` | export | warning | `kiln vrm -pose rest` kept an upper or lower arm more than 10 degrees off the X axis, so the avatar's rest is not the T-pose VRM 1.0 requires and runtimes retargeting onto a T-pose hold the arms off by that much. |
| `vrm-unsupported` | export | error | `kiln vrm` cannot write the model as a VRM: it has no humanoid skin with a joint for every bone VRM requires, its arms cannot be turned to a T-pose, or a meta field is missing; nothing is written. |
| `export-not-solid` | export | error or warning | An object is not a closed, consistently wound manifold solid; the message counts its open, non-manifold and inconsistently wound edges and inside-out shells and gives the first edges in world metres. A `.step` is refused, since a STEP solid must be closed, and a `.3mf` is written with a warning, since a slicer has to repair it. |
| `reference-invalid` | compare | error | `kiln compare` refused a reference file's view: an unknown view or `iso`, a view listed twice, no views, an image that is missing or cannot be decoded, a `metresPerPixel` that is not positive, a `rect` that is not four values, reaches outside the image or is more than 2048 px a side (an image without `rect` too), an `anchor.pixel` that is not two values or an `anchor.point` not three, or a `background` that is not `'#rrggbb'`; or, for `kiln project`, a `color` image that cannot be read or is not the rectangle's size. Nothing is compared. |
| `reference-mask` | compare | warning | A reference view's silhouette covers less than 0.5% or more than 95% of its rectangle: the background was probably not told apart from the subject (a wrong `background`, or an outline with a gap the fill leaked through). The fix is an alpha channel, the right `background`, or a closed outline. |
| `reference-clipped` | compare | warning | The model reaches the edge of a view's rectangle, so its area and extent there are cut off, or none of it falls inside the rectangle, so nothing was compared (usually an anchor outside the rectangle or `metresPerPixel` in the wrong unit). The fix is a wider `rect` or a larger `metresPerPixel`, a corrected anchor or scale, or `-target` for a scene with a ground or backdrop. |
| `fit-param-at-bound` | fit | warning | `kiln fit` left a number on the edge of the range its `-vary` DELTA allows, so the best fit may lie beyond it. The fix is a wider DELTA, after checking the reference's scale and anchor. |
| `fit-param-unobserved` | fit | warning | No step `kiln fit` tried on a number changed any view's silhouette, so it kept its value: no view constrains it, such as a depth along the only view's axis, or a part hidden behind others. The fix is a view that sees it, or leaving it out of `-vary`. |
| `fit-no-improvement` | fit | warning | No change within the `-vary` ranges lowered the silhouette cost, so the output has the input's numbers. The fix is to vary the parts `kiln compare`'s regions name, or to check the reference's scale and anchor. |
| `cad-expr` | cad | error | An arithmetic expression in a `*.cad.yaml` file failed to parse or evaluate (unknown parameter or function, division by zero, or non-finite result). |
| `cad-ref` | cad | error | A `*.cad.yaml` file referenced an unknown `material`, `template`, or `on`/`align` target part (targets must be declared earlier in the same scope), or exceeded the template recursion limit. |
| `cad-geometry` | cad | error | A `*.cad.yaml` primitive, builder, transform, or pattern received invalid dimensions or parameters (such as non-positive size, inner radius >= outer radius, or too few profile points), or an op or primitive left a part that passes through itself, which bounds no solid even when watertight. A `shell` wall thicker than the part fails this way; its fix gives the thickest wall that builds. |
| `cad-non-manifold` | cad | error | A `*.cad.yaml` part is not a closed manifold over vertices welded by position (boundary edges, non-manifold edges, or inconsistent half-edge orientation). The diagnostic points at the op that broke it, or at the part when its primitive, its `mesh` file (even after `repair`, which cannot split an edge shared by three faces or close a flat sheet) or the exported mesh is open; `watertight` in `-json` is then false. |
| `cad-no-effect` | cad | warning | A `*.cad.yaml` op changed nothing: a `subtract` or `intersect` tool does not reach the part (tools sit in the part's local space), a `subtract` only touches it, a `bevel` selector matches no edge, or a `draft` selector no face. The fix names the tool or selector to move or widen. |
| `cad-bevel-clamped` | cad | warning | A `bevel` with `clamp` (the default) applied a narrower width than asked, so two corners of an edge would not meet or a face fold. The message gives both widths; the fix is the applied width or less, or fewer short edges. |
