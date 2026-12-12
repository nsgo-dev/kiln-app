# Command reference

<!-- Code generated from kiln's command table by `go test ./internal/cli -run TestReference -update` in apps/kiln. DO NOT EDIT. -->

Every command of `kiln`, with its usage line and flags, generated from the command table so it always matches `kiln help`. Flags may come before or after the scene file (`kiln check scene.yaml -json`), and `--` ends the flags. Exit codes: 0 for success or help, 1 when the command fails or reports an error-severity diagnostic, 2 when it is called wrongly. With `-json`, stdout carries exactly one JSON document, also on failure. [Authoring scenes for kiln](authoring.md) explains the files these commands read and every diagnostic code they report.

## kiln init

Scaffold a game asset project: a ready-to-render character, prop or scene template with materials (and looping animations for character), a sculpt template (\*.sculpt.yaml), a skinned template (a boned sculpt, its scene and a walk cutscene posing its joints), a cad template (\*.cad.yaml), or an assembly template (\*.assembly.yaml) of a sculpt and a CAD part.

```sh
kiln init [flags] [dir]
```

| Flag | Default | Description |
| --- | --- | --- |
| `-force` |  | overwrite existing files in the target directory |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-template template` | `character` | project template: character (rigged character + idle & walk loops), prop (grounded hard-surface prop), scene (multi-camera game diorama), sculpt (SDF organic creature template), skinned (boned sculpt with a scene and a walk cutscene: build rig.glb with kiln sculpt rig.sculpt.yaml -o rig.glb, then check -anim walk.cutscene.yaml), cad (parametric polyhedral hard-surface template) or assembly (sculpt body and CAD part with procedural PBR materials, for kiln assemble) |

## kiln score

Score a character's face against its concept's front view: face decals, iris sharpness, a clean blink, VRM presets bound and where the eyes and mouth sit.

```sh
kiln score [flags] <character.glb>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-concept image` |  | the concept's front view image the face is scored against (required) |
| `-device device` | `auto` | render device, as kiln render takes it |
| `-dir dir` |  | keep the renders the score is measured on in this dir |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-o file` |  | write the score to this JSON file, such as review/score.json |
| `-vrm file` |  | count the VRM presets bound in this .vrm file, the character's export, rather than the shapes the model carries |

## kiln render

Render the scene, posed at -t or -frame when -anim is given, or a model file under studio lights, to one PNG.

```sh
kiln render [flags] <scene.yaml | file.cad.yaml | file.sculpt.yaml | file.assembly.yaml | file.glb | file.gltf | file.obj | file.stl>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-all-cameras` |  | render every camera in the scene in one pass into directory -o (default out/\<scene name>-cameras); excludes -camera and -view |
| `-anim file` |  | timeline cutscene file (\*.cutscene.yaml, NSGo Game's format) that animates the scene; its scene field names the scene argument |
| `-bg-color #rrggbb` |  | composite the render (with sky IBL preserved) over a solid #rrggbb backdrop colour; excludes -transparent and -bg-image |
| `-bg-image file` |  | composite the render (with sky IBL preserved) over a resized PNG/JPEG backplate file; excludes -transparent and -bg-color |
| `-bounces N` | `3` | path tracer indirect bounces N (0-64; needs -renderer pathtrace) |
| `-bounds` |  | overlay world-space AABB wireframes around every visible drawable object |
| `-cam-pos x,y,z` |  | free camera world position x,y,z in metres aimed at -look-at or the scene center, with the scene camera's field of view (40 degrees without one) unless -focal-length; excludes -camera, -view and -orbit |
| `-camera id` |  | render through the camera with this id instead of the scene's current camera: a camera object, or a glTF camera node of a model as \<object>/\<node name> or \<object>/#\<node index>, which follows the node's animation; a camera track of -anim takes over once its first clip starts |
| `-colliders` |  | overlay the colliders NSGo Game builds from the models' collision nodes (-col, -colonly, -boxcolonly and the like, as kiln mesh -collision writes), green for solid ones and amber for triggers, darker where the model hides them |
| `-convergence metres` |  | stereo convergence distance in metres (0 keeps parallel eyes; needs -stereo) |
| `-denoise` |  | apply a deterministic edge-stopping A-Trous wavelet denoiser guided by geometry buffers (needs -renderer pathtrace) |
| `-depth-range near,far` |  | linear view-depth range near,far (0 \< near \< far) for -shading depth |
| `-device device` | `auto` | render device: auto (gpu when there is one, else cpu, recorded as deviceFallback), gpu (the hardware GPU through NSGo's headless Metal, Direct3D 11 or OpenGL renderer; fails where there is none) or cpu (NSGo's software GPU, pixels bit-exact per GOARCH; pass it for reproducible output). Every frame of a run renders on one device |
| `-exposure EV` |  | color management exposure compensation in stops EV (overrides scene exposure; 0 EV = 1.0x, +1 EV = 2.0x) |
| `-fast` |  | use the multi-core CPU fast high-poly preview rasterizer instead of the full software GPU pipeline (supports lit, clay, matcap, normal, silhouette, unlit and depth shading) |
| `-focal-length mm` |  | override perspective camera lens focal length in mm (35mm full-frame equivalent, e.g. 24 wide, 50 standard, 85 portrait) |
| `-fog-shadow-samples N` | `4` | directional shadow samples N per local fog volume ray (0-8, 0 disables light shafts); only used when the scene has fog volumes and a shadowed directional light |
| `-format format` | `png` | output image format: png (8-bit sRGB), png16 (16-bit tone-mapped PNG), hdr (linear Radiance .hdr) or exr (linear half-float OpenEXR .exr) |
| `-fps N` | `12` | frames per second N of -anim, 1-240: the clip has round(length\*N) frames, and frame n is posed at t=(n-1)/N |
| `-frame n` |  | pose at 1-based frame n of -anim, at t=(n-1)/fps; excludes -t |
| `-frame-object id` |  | auto-frame the camera tightly around object id and its descendants (like Blender Numpad .) |
| `-fxaa mode` | `auto` | FXAA post-process mode (auto, on or off): auto follows the scene's environment.antialiasing: fxaa; runs on the final WxH image and stacks with -msaa and -ss |
| `-gamma gamma` |  | display gamma override (positive, e.g. 2.2; 0 uses exact sRGB OETF or scene value) |
| `-gizmos` |  | overlay wireframe gizmos for scene lights (sun/point/spot/area) and non-active cameras |
| `-grid` |  | overlay a depth-tested 1 m floor grid on y=0 with RGB world origin axes (X red, Y green, Z blue) |
| `-guides` |  | overlay composition guides: rule-of-thirds lines, center crosshair, and action/title safe frames |
| `-hide ids` |  | comma-separated object ids (and descendants) to hide from rendering |
| `-ipd metres` | `0.065` | interocular distance in metres between left and right stereo cameras (default 0.065; needs -stereo) |
| `-isolate ids` |  | comma-separated object ids to isolate (render only these objects and descendants, keeping lights and cameras) |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-look-at x,y,z` |  | aim the camera at world point x,y,z in metres; -orbit circles it |
| `-loop` |  | -anim repeats: the pose at t=length must equal the pose at t=0, which the loop-seam check tests, and the GIF loops; the length must be a whole number of frames |
| `-matcap preset` |  | MatCap preset for -shading matcap: clay (default), pearl, chrome or normal |
| `-motion-blur N` | `1` | sub-frame motion-blur samples N per frame (1-64, 1 disables motion blur; needs -anim). CPU time grows linearly with N; small frames render up to 4 sub-frames in parallel, so their wall-clock time grows more slowly |
| `-motion-path ids` |  | comma-separated object ids whose animated world-space path is drawn over the rendered image (needs -anim) |
| `-msaa N` |  | multisample count N, 1 or 4: 4 smooths triangle edges about as well as -ss 2 for about 15% more time than 1, where -ss 2 takes 4 times as long; 0 follows the scene's environment.antialiasing, where msaa2x and msaa4x give 4 (the software GPU has no 2x) and anything else 1 |
| `-no-cache` |  | build a \*.cad.yaml, \*.sculpt.yaml or \*.assembly.yaml file afresh instead of reusing the .glb an earlier run built from the same files, flags and kiln binary |
| `-o file` |  | output PNG file (default out/\<scene name>.png), or output directory when -all-cameras is set |
| `-orbit az,el[,dist]` |  | free orbit camera az,el\[,dist\] in degrees (azimuth 0=+Z, elevation -89..89, optional radius metres) circling -look-at, else the centre of the scene or -frame-object, with the scene camera's field of view (40 degrees without one) unless -focal-length; excludes -camera and -view |
| `-panorama mode` |  | panoramic projection mode: equirect renders a 360x180 equirectangular image from 6 cube faces of ceil(W/pi) px (needs 2:1 -size) |
| `-param name=value` |  | set a \*.cad.yaml, \*.sculpt.yaml or \*.assembly.yaml file's top-level param to name=value, in the file's units; repeatable |
| `-passes passes` |  | comma-separated AOV passes to write in one run (beauty, unlit, depth, normal, id, ao, or all); writes \<out>.\<pass>.png or packs all passes as named channels into one file when -format exr, and records idMap when id is included |
| `-probes mode` | `auto` | unbaked reflectionProbe and lightProbeGrid mode: auto (bake at authored pose, cached by scene hash) or off |
| `-region X,Y,W,H` |  | crop render to sub-rectangle X,Y,W,H in output pixels (0 \<= X,Y; W,H > 0; inside -size), matching full-frame projection and shadows |
| `-renderer backend` | `raster` | renderer backend: raster (software GPU) or pathtrace (offline CPU path tracer; without anisotropy, sheen, subsurface or depth of field) |
| `-seed seed` | `1` | path tracer deterministic random seed (positive), and the seed of a \*.sculpt.yaml or \*.assembly.yaml input's rand, randint and jitter calls; with the raster renderer, only the latter |
| `-shading mode` | `lit` | shading mode: lit, clay, unlit, depth, normal, id, face-orientation, uv (UV checker), matcap, ao or weights (skin weights, a colour per joint) |
| `-shadow-res texels` |  | width and height in texels of the directional and spot shadow maps, a power of two from 16 to 8192; 0 is 512. The coarse-shadow check measures against it |
| `-shutter F` | `0.5` | shutter open fraction F of one frame interval (0 \< F \<= 1; needs -anim) |
| `-size WxH` | `960x540` | output size WxH. On -device cpu, NSGo's software GPU uses every core and a frame costs as much for its triangles as for its pixels: 16,000 triangles at 480x270 take a few seconds, 540,000 about a minute |
| `-skeleton` |  | overlay X-ray armature bones and joint diamonds for skinned rigs (or parent-child rig links) |
| `-spp N` | `64` | path tracer samples per pixel N (1-65536; needs -renderer pathtrace) |
| `-ss N` | `1` | supersampling factor N (1-3): render at W\*N x H\*N, then average each NxN block. The cost grows by N^2: 960x540 with -ss 2 takes about 16 s per frame on the cpu |
| `-stamp` |  | burn a metadata strip (scene, size, frame/time, camera, shading) into the bottom of the frame |
| `-stereo mode` |  | stereoscopic 3D mode: sbs (side-by-side 2WxH), tb (top-bottom Wx2H) or anaglyph (red-cyan WxH) |
| `-studio` |  | override scene lighting with a calibrated 3-point studio lookdev rig (warm key, cool fill, back rim) and neutral backdrop |
| `-t seconds` |  | pose time in seconds, from 0 to the length of -anim; excludes -frame |
| `-tonemap curve` |  | color management view transform curve: none, reinhard, aces, neutral, agx or falsecolor (exposure heatmap) |
| `-transparent` |  | write the background as alpha 0 while preserving lighting; pathtrace renders two passes and requires PNG and a solid sky or inactive sky IBL |
| `-view preset` |  | standard Blender-style viewpoint preset auto-framed to the scene (or -frame-object): front, back, right, left, top, bottom (orthographic) or iso (3/4 perspective); excludes -camera |
| `-wireframe` |  | overlay depth-tested 1 px triangle edges on top of the output image (independent of -ss) |
| `-wireframe-color #rrggbb` |  | hex #rrggbb colour for -wireframe edges (default #141820; needs -wireframe) |

## kiln frames

Render the frames of -anim, a timeline cutscene at -fps, to frame-%06d.png, with manifest.json, a contact sheet and optionally a GIF and an MP4.

```sh
kiln frames [flags] <scene.yaml>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-anim file` |  | timeline cutscene file (\*.cutscene.yaml, NSGo Game's format) that animates the scene; its scene field names the scene argument |
| `-bg-color #rrggbb` |  | composite the render (with sky IBL preserved) over a solid #rrggbb backdrop colour; excludes -transparent and -bg-image |
| `-bg-image file` |  | composite the render (with sky IBL preserved) over a resized PNG/JPEG backplate file; excludes -transparent and -bg-color |
| `-bounces N` | `3` | path tracer indirect bounces N (0-64; needs -renderer pathtrace) |
| `-bounds` |  | overlay world-space AABB wireframes around every visible drawable object |
| `-cam-pos x,y,z` |  | free camera world position x,y,z in metres aimed at -look-at or the scene center, with the scene camera's field of view (40 degrees without one) unless -focal-length; excludes -camera, -view and -orbit |
| `-camera id` |  | render through the camera with this id instead of the scene's current camera: a camera object, or a glTF camera node of a model as \<object>/\<node name> or \<object>/#\<node index>, which follows the node's animation; a camera track of -anim takes over once its first clip starts |
| `-colliders` |  | overlay the colliders NSGo Game builds from the models' collision nodes (-col, -colonly, -boxcolonly and the like, as kiln mesh -collision writes), green for solid ones and amber for triggers, darker where the model hides them |
| `-convergence metres` |  | stereo convergence distance in metres (0 keeps parallel eyes; needs -stereo) |
| `-denoise` |  | apply a deterministic edge-stopping A-Trous wavelet denoiser guided by geometry buffers (needs -renderer pathtrace) |
| `-depth-range near,far` |  | linear view-depth range near,far (0 \< near \< far) for -shading depth |
| `-device device` | `auto` | render device: auto (gpu when there is one, else cpu, recorded as deviceFallback), gpu (the hardware GPU through NSGo's headless Metal, Direct3D 11 or OpenGL renderer; fails where there is none) or cpu (NSGo's software GPU, pixels bit-exact per GOARCH; pass it for reproducible output). Every frame of a run renders on one device |
| `-exposure EV` |  | color management exposure compensation in stops EV (overrides scene exposure; 0 EV = 1.0x, +1 EV = 2.0x) |
| `-fast` |  | use the multi-core CPU fast high-poly preview rasterizer instead of the full software GPU pipeline (supports lit, clay, matcap, normal, silhouette, unlit and depth shading) |
| `-focal-length mm` |  | override perspective camera lens focal length in mm (35mm full-frame equivalent, e.g. 24 wide, 50 standard, 85 portrait) |
| `-fog-shadow-samples N` | `4` | directional shadow samples N per local fog volume ray (0-8, 0 disables light shafts); only used when the scene has fog volumes and a shadowed directional light |
| `-format format` | `png` | output image format: png (8-bit sRGB), png16 (16-bit tone-mapped PNG), hdr (linear Radiance .hdr) or exr (linear half-float OpenEXR .exr) |
| `-fps N` | `12` | frames per second N of -anim, 1-240: the clip has round(length\*N) frames, and frame n is posed at t=(n-1)/N |
| `-frame-object id` |  | auto-frame the camera tightly around object id and its descendants (like Blender Numpad .) |
| `-fxaa mode` | `auto` | FXAA post-process mode (auto, on or off): auto follows the scene's environment.antialiasing: fxaa; runs on the final WxH image and stacks with -msaa and -ss |
| `-gamma gamma` |  | display gamma override (positive, e.g. 2.2; 0 uses exact sRGB OETF or scene value) |
| `-gif` |  | also write anim.gif from the rendered frames |
| `-gizmos` |  | overlay wireframe gizmos for scene lights (sun/point/spot/area) and non-active cameras |
| `-grid` |  | overlay a depth-tested 1 m floor grid on y=0 with RGB world origin axes (X red, Y green, Z blue) |
| `-guides` |  | overlay composition guides: rule-of-thirds lines, center crosshair, and action/title safe frames |
| `-hide ids` |  | comma-separated object ids (and descendants) to hide from rendering |
| `-ipd metres` | `0.065` | interocular distance in metres between left and right stereo cameras (default 0.065; needs -stereo) |
| `-isolate ids` |  | comma-separated object ids to isolate (render only these objects and descendants, keeping lights and cameras) |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-look-at x,y,z` |  | aim the camera at world point x,y,z in metres; -orbit circles it |
| `-loop` |  | -anim repeats: the pose at t=length must equal the pose at t=0, which the loop-seam check tests, and the GIF loops; the length must be a whole number of frames |
| `-matcap preset` |  | MatCap preset for -shading matcap: clay (default), pearl, chrome or normal |
| `-motion-blur N` | `1` | sub-frame motion-blur samples N per frame (1-64, 1 disables motion blur; needs -anim). CPU time grows linearly with N; small frames render up to 4 sub-frames in parallel, so their wall-clock time grows more slowly |
| `-motion-path ids` |  | comma-separated object ids whose animated world-space path is drawn over the rendered image (needs -anim) |
| `-mp4` |  | also write anim.mp4 with ffmpeg, which must be on PATH; the frames must be consecutive |
| `-msaa N` |  | multisample count N, 1 or 4: 4 smooths triangle edges about as well as -ss 2 for about 15% more time than 1, where -ss 2 takes 4 times as long; 0 follows the scene's environment.antialiasing, where msaa2x and msaa4x give 4 (the software GPU has no 2x) and anything else 1 |
| `-o dir` |  | output dir (default out/\<scene name>) |
| `-only list` |  | render only the frames in this comma-separated list, such as 1,7,13, under their own numbers |
| `-orbit az,el[,dist]` |  | free orbit camera az,el\[,dist\] in degrees (azimuth 0=+Z, elevation -89..89, optional radius metres) circling -look-at, else the centre of the scene or -frame-object, with the scene camera's field of view (40 degrees without one) unless -focal-length; excludes -camera and -view |
| `-panorama mode` |  | panoramic projection mode: equirect renders a 360x180 equirectangular image from 6 cube faces of ceil(W/pi) px (needs 2:1 -size) |
| `-passes passes` |  | comma-separated AOV passes to write in one run (beauty, unlit, depth, normal, id, ao, or all); writes \<out>.\<pass>.png or packs all passes as named channels into one file when -format exr, and records idMap when id is included |
| `-probes mode` | `auto` | unbaked reflectionProbe and lightProbeGrid mode: auto (bake at authored pose, cached by scene hash) or off |
| `-range A:B` |  | render frames A:B only, 1-based and inclusive |
| `-region X,Y,W,H` |  | crop render to sub-rectangle X,Y,W,H in output pixels (0 \<= X,Y; W,H > 0; inside -size), matching full-frame projection and shadows |
| `-renderer backend` | `raster` | renderer backend: raster (software GPU) or pathtrace (offline CPU path tracer; without anisotropy, sheen, subsurface or depth of field) |
| `-seed seed` | `1` | path tracer deterministic random seed (positive; needs -renderer pathtrace) |
| `-shading mode` | `lit` | shading mode: lit, clay, unlit, depth, normal, id, face-orientation, uv (UV checker), matcap, ao or weights (skin weights, a colour per joint) |
| `-shadow-res texels` |  | width and height in texels of the directional and spot shadow maps, a power of two from 16 to 8192; 0 is 512. The coarse-shadow check measures against it |
| `-sheet` | `true` | write contact.png, every rendered frame in a grid labelled with its number |
| `-shutter F` | `0.5` | shutter open fraction F of one frame interval (0 \< F \<= 1; needs -anim) |
| `-size WxH` | `960x540` | output size WxH. On -device cpu, NSGo's software GPU uses every core and a frame costs as much for its triangles as for its pixels: 16,000 triangles at 480x270 take a few seconds, 540,000 about a minute |
| `-skeleton` |  | overlay X-ray armature bones and joint diamonds for skinned rigs (or parent-child rig links) |
| `-spp N` | `64` | path tracer samples per pixel N (1-65536; needs -renderer pathtrace) |
| `-ss N` | `1` | supersampling factor N (1-3): render at W\*N x H\*N, then average each NxN block. The cost grows by N^2: 960x540 with -ss 2 takes about 16 s per frame on the cpu |
| `-stamp` |  | burn a metadata strip (scene, size, frame/time, camera, shading) into the bottom of the frame |
| `-stereo mode` |  | stereoscopic 3D mode: sbs (side-by-side 2WxH), tb (top-bottom Wx2H) or anaglyph (red-cyan WxH) |
| `-studio` |  | override scene lighting with a calibrated 3-point studio lookdev rig (warm key, cool fill, back rim) and neutral backdrop |
| `-tonemap curve` |  | color management view transform curve: none, reinhard, aces, neutral, agx or falsecolor (exposure heatmap) |
| `-transparent` |  | write the background as alpha 0 while preserving lighting; pathtrace renders two passes and requires PNG and a solid sky or inactive sky IBL |
| `-view preset` |  | standard Blender-style viewpoint preset auto-framed to the scene (or -frame-object): front, back, right, left, top, bottom (orthographic) or iso (3/4 perspective); excludes -camera |
| `-wireframe` |  | overlay depth-tested 1 px triangle edges on top of the output image (independent of -ss) |
| `-wireframe-color #rrggbb` |  | hex #rrggbb colour for -wireframe edges (default #141820; needs -wireframe) |
| `-workers N` |  | frames rendered at once N, each on its own copy of the scene in memory (0 = GOMAXPROCS, at most 8, for frames of at most 500000 supersampled pixels; 1 renders them one after another); the frames are the same for every N. Scenes whose frames depend on the ones before (smoke domains), -renderer pathtrace, -fast and -panorama render one after another |

## kiln views

Render a labelled multi-angle turnaround sheet (front, right, back, left, top, iso).

```sh
kiln views [flags] <scene.yaml | file.cad.yaml | file.sculpt.yaml | file.assembly.yaml | file.glb | file.gltf | file.obj | file.stl>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-anim file` |  | timeline cutscene file (\*.cutscene.yaml, NSGo Game's format) that animates the scene; its scene field names the scene argument |
| `-camera id` |  | render through the camera with this id instead of the scene's current camera: a camera object, or a glTF camera node of a model as \<object>/\<node name> or \<object>/#\<node index>, which follows the node's animation; a camera track of -anim takes over once its first clip starts |
| `-cols N` | `3` | number of grid columns N in the sheet |
| `-device device` | `auto` | render device: auto (gpu when there is one, else cpu, recorded as deviceFallback), gpu (the hardware GPU through NSGo's headless Metal, Direct3D 11 or OpenGL renderer; fails where there is none) or cpu (NSGo's software GPU, pixels bit-exact per GOARCH; pass it for reproducible output). Every frame of a run renders on one device |
| `-dir directory` |  | optional directory to also save each individual \<view>.png tile |
| `-fast` |  | use the multi-core CPU fast high-poly preview rasterizer instead of the full software GPU pipeline |
| `-fog-shadow-samples N` | `4` | directional shadow samples N per local fog volume ray (0-8, 0 disables light shafts); only used when the scene has fog volumes and a shadowed directional light |
| `-fps N` | `12` | frames per second N of -anim, 1-240: the clip has round(length\*N) frames, and frame n is posed at t=(n-1)/N |
| `-frame n` |  | pose at 1-based frame n of -anim, at t=(n-1)/fps; excludes -t |
| `-fxaa mode` | `auto` | FXAA post-process mode (auto, on or off): auto follows the scene's environment.antialiasing: fxaa; runs on the final WxH image and stacks with -msaa and -ss |
| `-hide ids` |  | comma-separated object ids to hide |
| `-isolate ids` |  | comma-separated object ids to isolate |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-loop` |  | -anim repeats: the pose at t=length must equal the pose at t=0, which the loop-seam check tests, and the GIF loops; the length must be a whole number of frames |
| `-matcap preset` |  | MatCap preset for -shading matcap: clay (default), pearl, chrome or normal |
| `-msaa N` |  | multisample count N, 1 or 4: 4 smooths triangle edges about as well as -ss 2 for about 15% more time than 1, where -ss 2 takes 4 times as long; 0 follows the scene's environment.antialiasing, where msaa2x and msaa4x give 4 (the software GPU has no 2x) and anything else 1 |
| `-no-cache` |  | build a \*.cad.yaml, \*.sculpt.yaml or \*.assembly.yaml file afresh instead of reusing the .glb an earlier run built from the same files, flags and kiln binary |
| `-o file` |  | output labelled sheet PNG file (default out/\<scene name>-views.png) |
| `-param name=value` |  | set a \*.cad.yaml, \*.sculpt.yaml or \*.assembly.yaml file's top-level param to name=value, in the file's units; repeatable |
| `-probes mode` | `auto` | unbaked reflectionProbe and lightProbeGrid mode: auto or off |
| `-shading mode` | `lit` | shading mode: lit, clay, unlit, depth, normal, id, face-orientation, uv, matcap, ao or weights |
| `-shadow-res texels` |  | width and height in texels of the directional and spot shadow maps, a power of two from 16 to 8192; 0 is 512. The coarse-shadow check measures against it |
| `-size WxH` | `320x240` | size WxH of each view tile; the sheet is -cols tiles wide and as many rows as the views need, with 2 px between tiles, and its labels grow with the tiles |
| `-ss N` | `1` | supersampling factor N (1-3): render at W\*N x H\*N, then average each NxN block. The cost grows by N^2: 960x540 with -ss 2 takes about 16 s per frame on the cpu |
| `-studio` |  | override scene lighting with a calibrated 3-point studio lookdev rig |
| `-t seconds` |  | pose time in seconds, from 0 to the length of -anim; excludes -frame |
| `-target id` |  | optional object id (and descendants) to frame instead of the whole scene |
| `-views string` | `front,right,back,left,top,iso` | comma-separated viewpoints to render (front, back, right, left, top, bottom, iso) |
| `-wireframe` |  | overlay depth-tested 1 px triangle edges on each view |
| `-wireframe-color #rrggbb` |  | hex #rrggbb colour for -wireframe edges (default #141820; needs -wireframe) |

## kiln turntable

Orbit a camera 360 degrees around the scene (or -target) to numbered frames, sheet, GIF or MP4.

```sh
kiln turntable [flags] <scene.yaml | file.cad.yaml | file.sculpt.yaml | file.assembly.yaml | file.glb | file.gltf | file.obj | file.stl>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-device device` | `auto` | render device: auto (gpu when there is one, else cpu, recorded as deviceFallback), gpu (the hardware GPU through NSGo's headless Metal, Direct3D 11 or OpenGL renderer; fails where there is none) or cpu (NSGo's software GPU, pixels bit-exact per GOARCH; pass it for reproducible output). Every frame of a run renders on one device |
| `-elevation degrees` | `20` | camera elevation angle in degrees (-85 to 85) |
| `-fit sphere` | `sphere` | what the framing keeps in view at every angle: sphere, the bounding sphere, or box, the corners of the bounding box, which fills more of the frame with a tall, flat or long model |
| `-fog-shadow-samples N` | `4` | directional shadow samples N per local fog volume ray (0-8) |
| `-format format` | `png` | output image format: png, png16, hdr or exr |
| `-fov degrees` | `40` | camera vertical field of view in degrees (10 to 120); the camera moves to keep the framing, so it changes only the perspective |
| `-fps N` | `12` | playback frames per second N for GIF/MP4 (1-240) |
| `-frames N` | `24` | number of evenly spaced 360-degree orbit frames N (2-360) |
| `-fxaa mode` | `auto` | FXAA post-process mode: auto, on or off |
| `-gif` |  | also write a seamlessly looping anim.gif |
| `-hide ids` |  | comma-separated object ids to hide |
| `-isolate ids` |  | comma-separated object ids to isolate |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-lights mode` | `auto` | mode of the lights while the camera orbits: world keeps them fixed, camera turns them with the camera so every side is lit as the first frame lights the front, auto is camera when the orbited objects have a skinned or toon-shaded part and world otherwise |
| `-margin M` | `1.15` | camera distance as a multiple M of the distance at which -fit just fits (0.5 to 4): 1 touches the frame edges, below 1 crops |
| `-mp4` |  | also write anim.mp4 with ffmpeg, which must be on PATH |
| `-msaa N` |  | multisample count N, 1 or 4 (0 follows the scene) |
| `-no-cache` |  | build a \*.cad.yaml, \*.sculpt.yaml or \*.assembly.yaml file afresh instead of reusing the .glb an earlier run built from the same files, flags and kiln binary |
| `-o dir` |  | output dir (default out/\<scene name>-turntable) |
| `-param name=value` |  | set a \*.cad.yaml, \*.sculpt.yaml or \*.assembly.yaml file's top-level param to name=value, in the file's units; repeatable |
| `-probes mode` | `auto` | unbaked reflectionProbe and lightProbeGrid mode: auto or off |
| `-shading mode` | `lit` | shading mode: lit, clay, unlit, depth, normal, id, face-orientation, uv, matcap, ao or weights |
| `-shadow-res texels` |  | directional and spot shadow-map resolution in texels (0 is 512) |
| `-sheet` | `true` | write contact.png with every turntable frame labelled by number |
| `-size WxH` | `480x270` | output size WxH |
| `-ss N` | `1` | supersampling factor N (1-3) |
| `-studio` |  | override scene lighting with a calibrated 3-point studio lookdev rig |
| `-target id` |  | optional object id (and descendants) to orbit instead of the scene's subject: every visible object except planes, such as a floor, ground, wall or backdrop, unless the scene holds nothing else |
| `-transparent` |  | write background as alpha 0 in RGBA PNG (excludes -gif and -mp4) |
| `-wireframe` |  | overlay depth-tested 1 px triangle edges on each frame |
| `-wireframe-color #rrggbb` |  | hex #rrggbb colour for -wireframe edges (default #141820; needs -wireframe) |

## kiln sprite

Bake 3D scenes (static or animated) into a multi-direction transparent spritesheet PNG and an engine-ready JSON atlas for 2D/2.5D games.

```sh
kiln sprite [flags] [<scene.yaml>]
```

| Flag | Default | Description |
| --- | --- | --- |
| `-anim file` |  | timeline cutscene (\*.cutscene.yaml) to bake every frame of per direction: one file, or repeat as name=file to put several clips in one atlas, their frames and tags named \<name>\_\<direction> |
| `-atlas-format format` | `texturepacker` | atlas JSON format: texturepacker (TexturePacker JSON Hash with Aseprite meta.frameTags per clip and direction and meta.slices for -points), which NSGo Game's sprite.LoadAtlas and most engines read, or kiln (every frame with its subject, clip, direction, points and boxes) |
| `-device device` | `cpu` | render device: cpu (NSGo's software GPU, pixels bit-exact per GOARCH, so the asset is the same on every machine), gpu (the hardware GPU through NSGo's headless Metal, Direct3D 11 or OpenGL renderer; faster, but pixels vary by GPU and driver; fails where there is none) or auto (gpu when there is one, else cpu, recorded as deviceFallback). Every frame of a run renders on one device |
| `-dirs N` | `8` | number of evenly spaced azimuth directions N (1, 2, 4, 8 or 16) |
| `-dither` |  | ordered (4x4 Bayer) dithering when mapping to -palette |
| `-elevation degrees` | `30` | camera elevation angle in degrees (-85 to 89) |
| `-filter filter` | `area` | -pixel-art downsample filter: area (mean of each NxN block) or nearest (its centre pixel) |
| `-fit` | `true` | frame each subject tightly: one scale for all its directions and frames, the largest at which its posed vertices fit each cell less -margin, with the ground anchor at the same pixel of every cell (orthographic only; -fit=false frames its bounding sphere) |
| `-fov degrees` | `35` | perspective camera vertical FOV in degrees (used when -ortho=false) |
| `-fps N` | `12` | frames per second N of -anim (1-240) |
| `-hide ids` |  | comma-separated object ids to hide |
| `-hitboxes ids` |  | comma-separated object ids whose projected bounding box every frame records (rectangles in frame shapes, in this order) |
| `-isolate ids` |  | comma-separated object ids to isolate |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-loop` |  | mark every clip as looping in the atlas JSON, or with -loop=name,... only those clips; the others play once |
| `-margin N` | `1` | -fit: pixels N kept clear around the subject on every side of a cell |
| `-mirror` |  | render only the directions left of the front and record those right of it as flipX frames that reuse the mirrored pixels; for subjects symmetric left to right |
| `-msaa N` | `4` | multisample count N, 1 or 4 |
| `-o file` |  | output spritesheet PNG file (default out/\<scene name>-sprite.png, or out/subjects-sprite.png without a scene); writes sibling .json atlas |
| `-ortho` | `true` | use orthographic projection for uniform isometric/top-down sprite scale (false uses perspective -fov) |
| `-outline #rrggbb` |  | -pixel-art 1px outline colour #rrggbb drawn around each sprite's opaque pixels |
| `-oversample N` | `4` | internal render factor N (1-8) of -pixel-art |
| `-palette N` |  | -pixel-art palette: a colour count N (2-256) chosen by median cut over the whole sheet, or a fixed palette file (.hex, one RRGGBB per line, or .png of its colours) |
| `-pixel-art` |  | pixel-art sprites: render each cell -oversample times larger, shrink it with -filter, and make every pixel fully opaque or fully transparent; enables -palette, -dither and -outline |
| `-points names` |  | comma-separated object ids or bone names projected into every frame as named points (meta.slices in the TexturePacker atlas, which sprite.LoadAtlas reads as Frame.Point) |
| `-pot` |  | round the sheet's width and height up to powers of two |
| `-ppm N` |  | -fit scale for every subject: pixels per metre N, or shared for the largest at which every subject fits (default each subject's own) |
| `-shading mode` | `lit` | shading mode: lit, clay, unlit, depth, normal, id, face-orientation, uv, matcap, ao or weights |
| `-size WxH` | `64x64` | per-frame sprite cell size WxH |
| `-ss N` | `1` | supersampling factor N (1-3) |
| `-start-angle degrees` |  | azimuth angle in degrees of direction 0 (0 = +Z front) |
| `-studio` |  | override scene lighting with a calibrated 3-point studio lookdev rig (one rig for subjects from different scene files) |
| `-subjects subjects` |  | comma-separated subjects to pack into one atlas, each framed alone under the same cameras and named by its id: object ids of the scene, or scene and model files (named by file name; the scene argument is then optional) |
| `-target id` |  | optional object id (and descendants) to frame instead of the whole scene |
| `-transparent` | `true` | write background as alpha 0 in the spritesheet PNG |
| `-trim` |  | crop each frame to its opaque pixels and pack the frames in rows; the atlas gives each frame's place in its cell as trim |
| `-workers N` |  | cells rendered at once N, each on its own copy of the scene in memory (0 = GOMAXPROCS, at most 8; 1 renders them one after another); the sheet is the same for every N |

## kiln material

Render a standalone Blender-style shader ball preview of a \*.material.yaml file or procedural PBR preset under calibrated 3-point studio lighting.

```sh
kiln material [flags] [file.material.yaml]
```

| Flag | Default | Description |
| --- | --- | --- |
| `-bounces N` | `3` | path tracer indirect bounces N (0-64; needs -renderer pathtrace) |
| `-color #rrggbb` |  | optional hex base color override #rrggbb (needs -preset) |
| `-crevice-grime float` | `-1` | optional crevice grime intensity in \[0, 1\] (needs -preset) |
| `-denoise` |  | apply edge-stopping denoiser (needs -renderer pathtrace) |
| `-device device` | `auto` | render device: auto (gpu when there is one, else cpu, recorded as deviceFallback), gpu (the hardware GPU through NSGo's headless Metal, Direct3D 11 or OpenGL renderer; fails where there is none) or cpu (NSGo's software GPU, pixels bit-exact per GOARCH; pass it for reproducible output). Every frame of a run renders on one device |
| `-edge-wear float` | `-1` | optional edge wear intensity in \[0, 1\] (needs -preset) |
| `-exposure EV` |  | color management exposure compensation in stops EV |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-msaa N` | `4` | multisample count N, 1 or 4 |
| `-o file` |  | output PNG file (default out/\<material name>-preview.png) |
| `-preset preset` |  | procedural PBR surface preset to synthesize and preview instead of a \*.material.yaml file (brushed-metal, painted-metal, leather, wood, fabric, stone, brick, tiles, planks, cobblestone, metal-plate, stylized-flat, stylized-toon) |
| `-renderer backend` | `raster` | renderer backend: raster or pathtrace (offline CPU path tracer; without anisotropy, sheen, subsurface or depth of field) |
| `-root dir` |  | project root dir for resolving textures inside the material file (default auto-detected) |
| `-scale multiplier` | `1` | procedural pattern frequency multiplier (> 0; needs -preset) |
| `-seed seed` |  | procedural texture random seed (needs -preset) |
| `-shape shape` | `sphere` | preview geometry shape: sphere, box, torus, cylinder, capsule or plane |
| `-size WxH` | `480x480` | output preview size WxH |
| `-spp N` | `64` | path tracer samples per pixel N (1-65536; needs -renderer pathtrace) |
| `-ss N` | `1` | supersampling factor N (1-3) |
| `-tex-size N\|WxH` | `512` | procedural texture size N\|WxH in texels, each side a power of two in 64..4096 (needs -preset) |
| `-tonemap curve` |  | color management view transform curve: none, reinhard, aces, neutral, agx or falsecolor |

## kiln texture

Synthesize deterministic, tileable procedural PBR maps (BaseColor, Normal, packed ORM, Height and Emissive) and a \*.material.yaml from a -preset or a \*.texture.yaml layer stack, or apply them onto a 3D model .glb.

```sh
kiln texture [flags] [file.texture.yaml] [model-file]
```

| Flag | Default | Description |
| --- | --- | --- |
| `-ao file` |  | optional input baked AO PNG file |
| `-basecolor file` |  | optional input baked basecolor PNG file |
| `-bump float` | `-1` | optional micro-normal bump strength override (>= 0) |
| `-color #rrggbb` |  | optional hex base color override #rrggbb for a -preset |
| `-crevice-grime float` | `-1` | optional AO/cavity crevice grime intensity in \[0, 1\] |
| `-curvature file` |  | optional input baked curvature PNG file |
| `-edge-wear float` | `-1` | optional curvature-driven edge wear intensity in \[0, 1\] |
| `-from image` |  | make the maps from a photo or generated image (PNG or JPEG) instead of a preset: centre-cropped and resampled to -size (default each side rounded down to a power of two), blended with wrapped copies so it tiles, with height, normal, roughness (-roughness, default 0.55,0.9) and AO derived from its high-passed luminance |
| `-grime-color #rrggbb` |  | optional hex crevice grime color override #rrggbb |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-maps-dir directory` |  | optional directory to also save standalone PNG maps and \*.material.yaml when exporting a .glb |
| `-metallic float` | `-1` | optional base metallic factor override in \[0, 1\] for a -preset |
| `-name name` |  | base output name for map files and material (default preset name or model stem) |
| `-normal file` |  | optional input baked tangent-space normal PNG file (blended via RNM) |
| `-o dir` |  | output dir for PNG maps + \*.material.yaml (default out/\<name>), or output .glb \`file\` when a model input is given |
| `-palette file` |  | fail on any colour the \*.texture.yaml, its strips' files or -color, -wear-color and -grime-color give that is not in this .hex file, in place of the texture file's palette key |
| `-preset preset` | `brushed-metal` | procedural surface preset used without a \*.texture.yaml: brushed-metal, painted-metal, leather, wood, fabric, stone, brick, tiles, planks, cobblestone, metal-plate, stylized-flat, stylized-toon |
| `-preview file` |  | optional studio PBR preview PNG file |
| `-roughness min,max` |  | optional roughness min,max range override in \[0, 1\] for a -preset |
| `-scale multiplier` | `1` | procedural pattern frequency multiplier (> 0) |
| `-seam-blend fraction` | `0.5` | with -from, the fraction of each half of the texture over which the wrapped copy fades in toward the edges (0 keeps the image's own edges) |
| `-seed seed` |  | deterministic random seed |
| `-size N\|WxH` | `512` | texture size N\|WxH in texels, each side a power of two in 64..4096 (a \*.texture.yaml's size when not given) |
| `-strip strip` |  | map the model's faces onto this strip of a \*.texture.yaml trim sheet: each face's height spans the strip once and its length repeats it at the strip's aspect, in place of -tile-size |
| `-tile-preview file` |  | also write the base colour tiled 3x3 to this PNG file, at most 1536 px a side, to show any seam |
| `-tile-size metres` | `1` | metres one repeat covers across the texture's width: a model gets world-scale box-projected UVs, and with -triplanar the \*.material.yaml repeats at that scale; 0 stretches one repeat over the model's UV atlas, as the baked -ao, -curvature, -normal and -basecolor inputs need |
| `-triplanar` |  | write uv: {triplanar: true, scale} into the \*.material.yaml so NSGo Game projects the maps in object space at -tile-size instead of reading mesh UVs |
| `-wear-color #rrggbb` |  | optional hex secondary/wear color override #rrggbb |

## kiln batch

Run a YAML queue of render jobs (multiple cameras, viewpoints, shading modes, lighting overrides or poses), reusing loaded scenes across jobs, and build jobs that build sculpt, assembly or CAD variants over params and seeds side by side and list them in a manifest.

```sh
kiln batch [flags] <jobs.yaml>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-continue` |  | continue running remaining jobs after a job fails |
| `-device device` | `cpu` | render device: cpu (NSGo's software GPU, pixels bit-exact per GOARCH, so the asset is the same on every machine), gpu (the hardware GPU through NSGo's headless Metal, Direct3D 11 or OpenGL renderer; faster, but pixels vary by GPU and driver; fails where there is none) or auto (gpu when there is one, else cpu, recorded as deviceFallback). Every frame of a run renders on one device |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-workers N` |  | build N variants of consecutive build jobs side by side (0: min(GOMAXPROCS, 8)); outputs and the manifest are the same for any N |

## kiln bake

Bake global illumination (lightmaps and light probes) for static objects into a \*.lightmaps.yaml sidecar beside the scene.

```sh
kiln bake [flags] <scene.yaml>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-bounces N` | `2` | indirect light bounces N (0 for direct static light only) |
| `-denoise filter` | `atrous` | post-bake denoise filter: atrous, bilateral or none |
| `-directional` |  | also bake companion L1 SH directional lightmap atlases |
| `-format format` | `rgbm` | lightmap atlas format: rgbm or hdr |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-no-probes` |  | skip baking a LightProbeGrid for dynamic objects |
| `-out file` |  | output \*.lightmaps.yaml sidecar file relative to the scene directory (defaults to scene lightmaps: or \<scene>.lightmaps.yaml) |
| `-padding texels` | `2` | chart gutter padding in texels |
| `-res texels` | `512` | lightmap atlas resolution in texels |
| `-samples N` | `64` | path-tracing samples per texel N |
| `-seed seed` | `1` | deterministic path-tracer RNG seed |
| `-texels-per-unit N` | `8` | lightmap texels per world unit N |

## kiln bakemaps

Bake high-poly geometry and materials onto a low-poly mesh as tangent-space normal, AO, curvature, height, basecolor, packed ORM, emissive and opacity PBR maps embedded in .glb.

```sh
kiln bakemaps [flags] <high-poly-file>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-aa N` | `1` | anti-aliasing samples per texel N (1, 2 or 4) |
| `-ao-distance metres` |  | maximum ambient occlusion ray length in metres (0 auto-computes 15% of diagonal) |
| `-ao-samples N` | `32` | deterministic hemisphere ray samples per texel N for ambient occlusion (1..256) |
| `-cage-offset metres` |  | outward ray origin offset along smoothed low-poly normals in metres (0 auto-computes 2% of high-poly bounding-box diagonal) |
| `-crevice-grime float` | `-1` | optional AO/cavity crevice grime intensity in \[0, 1\] (needs -material-preset) |
| `-decimate ratio` |  | QEM decimation target triangle ratio in (0, 1) when auto-generating the low-poly mesh (excludes -target-tris and -low) |
| `-edge-wear float` | `-1` | optional curvature-driven edge wear intensity in \[0, 1\] (needs -material-preset) |
| `-fast` |  | use the multi-core CPU fast preview rasterizer for -preview |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-lod-layout layout` | `auto` | layout of a .glb -lods chain: msft lists each node's coarser levels as MSFT\_lod alternates the scene does not draw, which NSGo Game, reading the import sidecar instead, switches for the file's first drawable node only; siblings keeps each level as a \<node>\_LOD\<n> node beside its finest one in the scene, which NSGo Game pairs on every node but importers without LOD support draw on top of each other; auto writes msft unless that leaves NSGo Game drawing a node's real coarser levels at its finest level, and siblings then; face decals switch with the body they lie on under msft, and NSGo Game draws their finest level |
| `-lods ratios` |  | comma-separated, decreasing triangle ratios in (0, 1\] (e.g. 1.0,0.5,0.25) of a LOD chain: one .glb holding every level as \<node>\_LOD\<n> nodes (see -lod-layout) that share the baked atlas, with a \<file>.import.yaml giving NSGo Game the screen-ratio thresholds |
| `-low file` |  | explicit low-poly target mesh file (.glb, .gltf, .obj, .stl, \*.scene.yaml, \*.cad.yaml or \*.sculpt.yaml); omitted auto-decimates and unwraps the high-poly input |
| `-maps maps` | `normal,ao,orm,basecolor` | comma-separated PBR maps to bake: normal, object-normal, ao, curvature, height, basecolor, orm, emissive, opacity, or all (the default adds emissive and opacity when a high-poly material gives off light or draws alpha) |
| `-maps-dir directory` |  | optional directory to also write standalone PNG files for every baked map |
| `-material-color #rrggbb` |  | optional hex base color override #rrggbb (needs -material-preset) |
| `-material-preset preset` |  | optional procedural PBR preset to synthesize onto the baked AO, curvature and normal maps (brushed-metal, painted-metal, leather, wood, fabric, stone, brick, tiles, planks, cobblestone, metal-plate, stylized-flat, stylized-toon) |
| `-material-scale multiplier` | `1` | procedural pattern frequency multiplier (> 0; needs -material-preset) |
| `-material-seed seed` |  | procedural material random seed (needs -material-preset) |
| `-max-ray-dist metres` |  | maximum inward ray distance beyond the low-poly surface in metres (0 auto-computes from cage offset and diagonal) |
| `-o file` |  | output baked .glb file (default out/\<name>-baked.glb, or out/\<name>-baked-lods/\<name>.glb with -lods); with -lods also a directory for \<name>.glb |
| `-preview file` |  | optional studio PBR preview PNG file rendered from the baked low-poly mesh |
| `-protect regions` |  | with the auto low-poly mesh, semicolon-separated regions whose detail decimation keeps finer, each a preset or x,y,z,radius in metres in world coordinates after -repair, -subdivide, -mirror, -smooth, -taper, -twist and -bend have moved the geometry, optionally followed by :weight above 1 (default 3), the factor the region's quadric error is stretched by. Presets: head, a sphere around the top of an upright character; and, from the humanoid landmarks kiln rig fits (a character standing along +Y, facing +Z or -Z), face, hands (both, wrist to fingertips) and character (head, face and hands). E.g. character, head:4;0,0.9,0.1,0.15 |
| `-size N` | `1024` | baked texture atlas size N in texels (power of two in 64..4096) |
| `-target-tris N` |  | QEM decimation target triangle count N when auto-generating the low-poly mesh (default 4000 when high-poly exceeds 4000 tris; excludes -decimate and -low) |
| `-unwrap-uv` |  | generate non-overlapping packed UV charts on an explicit -low mesh |

## kiln project

Paint orthographic concept images onto a model's UV atlas: register each view to the model's silhouette, blend the views by facing, fill what none sees, and write a textured .glb with its base colour and coverage maps.

```sh
kiln project [flags] <model> [<file.reference.yaml>]
```

| Flag | Default | Description |
| --- | --- | --- |
| `-delight S` |  | divide the lighting a generator baked into the model's own colour out of it before it fills, by a fit of its brightness to the surface's facing and ambient occlusion per colour region; alone full strength, or -delight=S from 0 to 1; needs -fill original or texture |
| `-face-density F` | `1` | texel density F of the face and eyes over the rest of the atlas (0.25..8), unwrapping the model; needs -parts |
| `-feather pixels` | `4` | pixels in from a subject's outline over which its view's weight fades in |
| `-fill mode` | `diffuse` | mode for what the surface no view sees takes: diffuse (the seen colours spread over the mesh), original (the model's own colour at each vertex, such as a sculpt's painted colours) or texture (the model's own texture at each texel, through the UVs it had, such as a generated model's) |
| `-fill-weight W` |  | weight W of the fill against a view's facing weight, 1 head-on: views take over entirely by twice it (0 means 0.15 with -fill texture, else 0.01) |
| `-flatten S` |  | flatten the shading painted into the images, and into the model's own colour that -fill original or texture keeps, with an edge-preserving filter; alone full strength, or -flatten=S from 0 to 1 |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-match` | `true` | with -fill texture, move each colour region of the generator's texture towards the views' colours where they paint it, so the two meet without patches; -match=false keeps it |
| `-max-angle degrees` | `78` | largest angle in degrees between the surface and a view that it still paints, fading over the last 12 |
| `-max-rotate degrees` | `4` | registration's turn bound in degrees |
| `-max-scale s` | `0.15` | registration's scale bound s: the scale stays within \[1/(1+s), 1+s\] |
| `-mirror` |  | the subject is mirror-symmetric across x = 0: a right or left view also paints the other side, flipped, when that side has no view of its own |
| `-o file` |  | output textured .glb file (default out/\<model name>-projected.glb); the base colour and coverage maps are written beside it as \<name>-basecolor.png and \<name>-coverage.png |
| `-parts` |  | split a character into hair, skin, face, eyes and cloth parts with a material each, paint each part only from the pixels of a view that show that part, fitted on their own, mend hair and skin colour painted across the hair line, and write \<name>-parts.png |
| `-posterize N` |  | quantise the baked atlas to N colours (2..64), a flat toon palette; 0 keeps it |
| `-register mode` | `similarity` | mode of fitting each view to the model's silhouette before painting: similarity (scale, turn and move), translate, or none |
| `-sharpness k` | `4` | power k of each view's facing weight (normal · view)^k; higher keeps each view to the surface that faces it |
| `-size N` | `1024` | atlas width and height N in texels (a power of two kiln bakemaps accepts) |
| `-uv mode` | `auto` | mode for the UVs painted over: auto (the model's when they fit one atlas, else unwrap), keep, or unwrap (every part into one tightly packed atlas) |
| `-view VIEW=IMAGE` |  | a concept image as VIEW=IMAGE (front, back, right, left, top or bottom), placed so its subject's height matches the model's; repeatable, instead of a reference file |

## kiln assets

Search free model, material and HDRI libraries, download an asset with its licence and hashes, fetch its preview, and manage the API keys some libraries need.

```sh
kiln assets [flags] search <words...> | get <source>:<id> | thumb <source>:<id> | sources | setup | key set|list|remove [source]
```

| Flag | Default | Description |
| --- | --- | --- |
| `-format format` | `glb` | model format: glb converts the download through kiln's model loader, gltf keeps the source's own files |
| `-include-nc-nd` |  | also search and download NonCommercial and NoDerivatives licences, which forbid commercial use or modified copies |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-license families` |  | search only these comma-separated licence families: cc0, public-domain, cc-by, cc-by-sa, cc-by-nd, cc-by-nc, cc-by-nc-sa, cc-by-nc-nd (default the first four) |
| `-limit N` | `10` | search results N to list, 1-100 |
| `-max-mb MiB` | `512` | largest download in MiB, also for what archives expand to |
| `-no-open` |  | key set: never offer to open the key page |
| `-o dir` |  | get: asset dir (default assets/\<source>-\<id>); thumb: PNG file (default out/\<source>-\<id>.png) |
| `-open` |  | key set: open the key page in the browser without asking |
| `-refresh` |  | ignore cached search and metadata responses (cached for 24 hours under \<user cache dir>/kiln/assets) |
| `-res resolution` | `1k` | texture and HDRI resolution: 1k, 2k or 4k |
| `-source source` | `all` | search source: polyhaven, ambientcg, sketchfab, polypizza, smithsonian, nasa, objaverse, fuel, or all: every source that needs no key and those whose key is set |
| `-type type` |  | search only this asset type: model, material or hdri |

## kiln gen

Generate concept images and character turnarounds with an OpenAI-compatible images API and 3D models with Tencent Hunyuan 3D, cached so a rerun never pays twice, each file with a provenance sidecar.

```sh
kiln gen [flags] image <prompt...|file.character.yaml> | turnaround <file.character.yaml|prompt...> | model <front.png|views dir> | keys set|list|remove|base <provider> [url]
```

| Flag | Default | Description |
| --- | --- | --- |
| `-background background` |  | image background: transparent, opaque or auto; left to the model when empty |
| `-base-url URL` |  | provider base URL, overriding KILN\_OPENAI\_BASE\_URL / KILN\_HUNYUAN\_BASE\_URL and kiln gen keys base |
| `-dry-run` |  | print the requests without sending them or reading a key |
| `-faces count` |  | model: target face count, 3000-1500000 (0 is the provider's default) |
| `-force` |  | send the request again even when the output or the cache already holds its result |
| `-format format` | `GLB` | model: result format the provider exports and kiln downloads; GLB is what kiln import and kiln rig read |
| `-front file` |  | turnaround: existing front image file to draw the other views from instead of generating one |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-model model` |  | provider model: an image model such as gpt-image-2 (the default), or hy-3d-3.1 (the default), hy-3d-3.0 or hy-3d-express for model |
| `-no-open` |  | keys set: never offer to open the key page |
| `-o string` |  | image: PNG file (default out/gen/\<prompt hash>.png); turnaround: directory of \<view>.png (default out/\<name>-views); model: .glb file (default \<views dir>.glb or \<front>.glb) |
| `-open` |  | keys set: open the key page in the browser without asking |
| `-pbr` | `true` | model: ask for PBR materials |
| `-poll duration` | `10s` | model: how often to poll the job (duration) |
| `-quality quality` |  | image quality: low, medium, high or auto (default the character's image.quality, else high) |
| `-ref file` |  | reference image file to edit from (/v1/images/edits) instead of generating from the prompt alone; repeatable |
| `-size WxH` |  | image WxH, such as 1024x1536, or auto (default the character's image.size, else 1024x1536) |
| `-timeout duration` | `30m0s` | give up after this duration; a submitted model job is resumed by the next run |
| `-view type=url\|file` |  | model: extra view type=url\|file for Hunyuan's multi\_view\_images (back, left, right, top, bottom, left\_front or right\_front); a local file is published with KILN\_GEN\_UPLOAD\_CMD; repeatable |
| `-views views` |  | turnaround: comma-separated views to draw: front, back, left, right, left\_front, right\_front (default the character's views, else front,back,left,right) |

## kiln character

Turn a \*.character.yaml into a game character: generate its turnaround and 3D model or take existing ones, then decimate, texture, give a toon look, rig, add expressions and clips, export glb, vrm and a USD-ready glb, and render a turntable and review sheets, skipping each step whose output is current.

```sh
kiln character [flags] <file.character.yaml>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-device device` | `auto` | render device: auto (gpu when there is one, else cpu, recorded as deviceFallback), gpu (the hardware GPU through NSGo's headless Metal, Direct3D 11 or OpenGL renderer; fails where there is none) or cpu (NSGo's software GPU, pixels bit-exact per GOARCH; pass it for reproducible output). Every frame of a run renders on one device |
| `-dry-run` |  | print the plan and the requests it would send, without sending them or reading a key |
| `-force` |  | redo every step, taking the views and the model from the cache when their requests are unchanged |
| `-frames N` | `36` | turntable frames N |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-mp4` | `true` | write the turntable as anim.mp4 when ffmpeg is on PATH, else as anim.gif |
| `-o dir` |  | output dir (default out/\<name>) |
| `-poll duration` | `10s` | how often to poll the model job (duration) |
| `-regenerate` |  | redo every step and pay again for the views and the model, ignoring the cache |
| `-size WxH` | `720x960` | turntable and review frame size WxH |
| `-ss N` | `2` | supersampling factor N (1-3) of the turntable and review frames, which also use 4x multisampling; on -device cpu 2 makes a 720x960 frame take about a minute and a half, so lower it there to save time |
| `-timeout duration` | `1h0m0s` | give up after this duration; a rerun resumes a submitted model job |
| `-until step` |  | stop after the step named: views, model, mesh, texture, toon, rig, expressions, clips, export, scene, turntable, review |
| `-view type=url` |  | extra view type=url for the model step, as kiln gen model -view; repeatable |
| `-views views` |  | comma-separated views to draw, overriding the character's views |

## kiln import

Import an external 3D model (.glb, .gltf, .obj or .stl) into a ready-to-render NSGo Game \*.scene.yaml with an auto-framed camera, lighting and a fading floor, for its own materials or, with -look toon, cel shading.

```sh
kiln import [flags] <model.glb|.gltf|.obj|.stl>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-center` | `true` | center the imported model horizontally at X=0, Z=0 |
| `-floor` | `true` | add a ground plane under the imported model, wide enough for kiln turntable and fading out before its edge, with its material in \<scene stem>.floor.material.yaml |
| `-ground` | `true` | place the bottom of the imported model at Y=0 |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-look look` |  | look of the lights, backdrop and materials: pbr renders the model's own materials under a physically based rig, and is refused for a model whose materials carry toon looks; toon lights it for toon shading and, unless every material of the model carries a toon look of its own (as kiln mesh -toon writes), lays \<scene stem>.toon.material.yaml (two cel bands with a lavender shadow colour, an outline and a soft rim) over its textures with materialOverlay (default toon for a model whose materials carry toon looks, else pbr) |
| `-normalize-size metres` |  | uniformly scale the model so its largest dimension equals metres (0 keeps native size) |
| `-o file` |  | output scene YAML file (default \<model dir>/\<model stem>.scene.yaml) |
| `-preview file` |  | optional preview PNG file to render immediately after import |
| `-size WxH` | `480x360` | preview PNG size WxH (used with -preview) |
| `-unit unit` |  | length unit the model is in: m, cm, mm or in (default mm for .stl, which carries no unit, and m for the others) |
| `-up axis` |  | the model's up axis, y or z, turned to the scene's +Y (default z for .stl, as slicers and CAD tools write it, and y for the others) |

## kiln mesh

Run geometry modifiers (repair, Loop subdivision, mirror, Taubin smoothing, taper, twist, bend, QEM decimation, LOD chains, auto-UV unwrap, center, ground, normalize-size) and export to .glb, which keeps skins, vertex colours and PBR maps, or .obj, .stl, .3mf or .step, which warn about what they drop.

```sh
kiln mesh [flags] <scene.yaml|model.glb|.gltf|.obj|.stl>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-add-shape name=file` |  | add a morph target name=file (repeatable) that moves each vertex to where file, the model deformed with the same meshes and vertices (such as a kiln mesh -bend output or a posed copy from another tool), holds it at rest, before the other modifiers, so decimation and -lods carry it; needs a .glb output |
| `-add-shapes sets` |  | add preset morph target sets, comma-separated: visemes (the 15 Oculus viseme\_ shapes) and arkit (ARKit's 52 blend shapes), generated procedurally on the face found on the model's head (Y up, facing +Z or -Z), after any -add-shape and before the other modifiers; approximations for an artist to refine; needs a .glb output |
| `-bend axis:degrees` |  | bend geometry into an arc along axis:degrees (e.g. y:45) |
| `-center` |  | center world-space geometry at X=0, Z=0 (and Y=0 unless -ground) |
| `-cleanup passes` |  | comma-separated cleanup passes run before the other modifiers, for the debris image-to-3D generators leave: duplicates (degenerate and repeated triangles), islands (shells smaller than -min-island), enclosed (shells wholly inside another closed shell) and hidden (triangles no ray from outside reaches at rest, such as those inside where a generated surface runs into itself; it opens the surface there, which a pose may reveal and which holds decimation and kiln rig back, so it is best left for a model that is not decimated further); they only drop triangles, so they run on skinned parts and parts with morph targets |
| `-collision shape` |  | add game collision to the .glb as collision-only nodes NSGo Game's glTF loader reads: shape hull (one convex hull), box (an oriented box), capsule, decompose\[:N\] (an approximate convex decomposition into at most N hulls, default 32, at most 64), or bones\[:capsule\|box\] (for a skinned model, a hitbox per bone fitted to the vertices whose largest weight is that bone's, as a child of the joint named \<bone>-capsulecolonly or \<bone>-boxcolonly); every hull keeps at most 256 corners |
| `-decimate ratio` |  | QEM decimation target triangle ratio in (0, 1) (excludes -target-tris and -lods) |
| `-face-blush` | `true` | with -face-parts, paint the concept's blush on the face's skin |
| `-face-parts image` |  | replace the face of a rigged character facing +Z with the parts design's, from the concept's front view image: a head template fitted to the model's head, under its hair, with eyes, lashes, brows and a mouth redrawn from the concept as meshes of their own on a crisp atlas, jaw and eye joints under the Head joint, and the -add-shapes sets moving those parts alone (vrm also adds neutral); needs -add-shapes and a .glb output |
| `-free-seams` |  | decimate across UV seams and give each new triangle the UVs of the source chart under it, so a model cut into many small charts, as image-to-3D generators unwrap theirs, reaches small budgets with its own textures; the texture stretches a little along seams where decimation moved the surface |
| `-ground` |  | shift world-space geometry vertically so minY == 0 |
| `-hair-from views` | `views` | with -hair-parts, what the clumps are built from: views, the front and back views' outline, or mesh, the model's own hair, rebuilt as clean clumps that follow its locks |
| `-hair-kinds kinds` |  | with -hair-parts, the clump kinds to build, comma-separated, of ahoge, fringe, side and back; all when empty |
| `-hair-parts image` |  | with -face-parts, replace the model's hair with the parts design's, from the concept's front view and this back view image: anime clumps swept over the face's head template, one per tip along the views' hair, over a darker cap, with a cel hair material, the hairpin the front view wears, and a spring chain Hair\<n>\_0 to \_2 down each clump with colliders fitted to the head, neck and shoulders, written as the VRMC\_springBone setup; needs a rig without hair chains (kiln rig -chains skirt) |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-keep-seams` |  | with a .glb -lods chain, keep every level's UV seams even when they hold a level well past its target; without it, such a level is decimated across them as -free-seams does, and the level's freeSeams in the JSON says so |
| `-lod-layout layout` | `auto` | layout of a .glb -lods chain: msft lists each node's coarser levels as MSFT\_lod alternates the scene does not draw, which NSGo Game, reading the import sidecar instead, switches for the file's first drawable node only; siblings keeps each level as a \<node>\_LOD\<n> node beside its finest one in the scene, which NSGo Game pairs on every node but importers without LOD support draw on top of each other; auto writes msft unless that leaves NSGo Game drawing a node's real coarser levels at its finest level, and siblings then; face decals switch with the body they lie on under msft, and NSGo Game draws their finest level |
| `-lod-shapes N` |  | keep morph targets on the N finest levels of -lods only, so a face's expressions, which only show up close, do not multiply the file by the level count; face decals keep theirs on every level, so a painted face still blinks and speaks at a distance (0 keeps them on every level) |
| `-lods levels` |  | comma-separated levels of a LOD chain, finest first, each a triangle ratio in (0, 1\] or a whole triangle count above 1 for the whole model (e.g. 1.0,0.5,0.25,0.1 or 30000,15000,5000): a .glb holds every level as \<node>\_LOD\<n> nodes (see -lod-layout) sharing one copy of the textures, with a \<file>.import.yaml giving NSGo Game the screen-ratio thresholds; other formats write a file per level and lods.json; excludes -decimate and -target-tris |
| `-max-error metres` |  | maximum object-space geometric error in metres during decimation (0 unlimited) |
| `-max-texture pixels` |  | downscale every texture the .glb embeds so its longer side is at most pixels (16-16384), renormalising normal maps (0 keeps sizes) |
| `-min-island share` | `0.01` | with -cleanup islands, the share of its object's bounding box diagonal, in (0, 1), under which a shell other than the largest is an island |
| `-mirror axis` |  | mirror across the plane through the origin normal to axis (x, y or z): keeps the side holding most of the geometry, cuts it at the plane, drops faces lying in the plane and welds the seam, interpolating vertex colours, UVs, normals and tangents at the cut; refused on skinned parts, whose joints have no left/right map |
| `-model-clips mode` | `keep` | mode for the glTF animations the models carry: keep writes them into a .glb, drop leaves them out |
| `-normalize-height metres` |  | uniformly scale geometry so its height (Y extent) equals metres, however wide its arms or props reach (excludes -normalize-size) |
| `-normalize-size metres` |  | uniformly scale geometry so its largest dimension equals metres |
| `-o file` |  | output mesh file ending in .glb, .obj, .stl, .3mf or .step (default out/\<name>-processed.glb, or out/\<name>-lods/\<name>.glb with -lods); with -lods also a directory for \<name>.glb |
| `-only ids` |  | comma-separated object ids (and descendants) to process from a scene file |
| `-parts-keep-surface` |  | with -face-parts, -hair-parts and -hair-from mesh, keep the model's own painted face and textured hair: the head template is only fitted, to place the hair's chains, which are traced along the model's locks as -hair-from mesh traces them, join the rig under the Head joint with their colliders and spring setup, and weight the model's hair to the lock nearest each vertex; the -add-shapes sets move the painted face as without -face-parts |
| `-protect regions` |  | semicolon-separated regions whose detail decimation keeps finer, each a preset or x,y,z,radius in metres in world coordinates after -repair, -subdivide, -mirror, -smooth, -taper, -twist and -bend have moved the geometry, optionally followed by :weight above 1 (default 3), the factor the region's quadric error is stretched by. Presets: head, a sphere around the top of an upright character; and, from the humanoid landmarks kiln rig fits (a character standing along +Y, facing +Z or -Z), face, hands (both, wrist to fingertips) and character (head, face and hands). E.g. character, head:4;0,0.9,0.1,0.15 |
| `-repair` |  | before the other modifiers, weld vertices within 0.01 mm (or a millionth of the model's size), drop degenerate and duplicate triangles, orient each object's surface consistently and outward and fill its holes (planar ones by ear clipping, others as a fan); refused on skinned parts |
| `-report file` |  | with -decimate, -target-tris or -lods, also write a PNG file comparing the model before decimation with each result from the front, the side and at the head, labelled with triangle counts and the largest sampled deviation from the source in millimetres |
| `-smooth N` |  | Taubin volume-preserving smoothing iterations N (0-50) for organic rounding |
| `-subdivide N` |  | Loop subdivision levels N (1-3) |
| `-taper axis:factor` |  | linearly taper cross-section along axis:factor (e.g. y:-0.4 narrows top to 60%, y:0.5 flares top to 150%) |
| `-target-tris N` |  | QEM decimation target triangle count N per mesh part (excludes -decimate and -lods) |
| `-texture-format format` | `keep` | format of the .glb's textures: keep, png, or jpeg, which re-encodes opaque colour, metallic-roughness, occlusion and emissive maps at quality 90 and keeps normal maps and images with alpha PNG |
| `-toon` |  | before decimation, split a generated character's one material into face, skin, hair and cloth by its texture colours and the head found at the top of the model, each with a toon look of its own (warm skin shadows, cool hair and cloth shadows, outlines in the part's own hue) in the material's extras and as VRMC\_materials\_mtoon, which kiln render and import read; the look carries a shade ramp, a rim colour and, on the face and hair, an outline width mask in the vertex colours' alpha, thicker under the chin, thinner at hair tips and none on lashes; the parts draw a delit albedo (-toon-flat) without metal-roughness or normal maps, which the .glb leaves out; hair is opaque; needs a .glb output; the decimation and -lods treat the parts as one surface, so -target-tris counts the whole model and -protect weights it as before |
| `-toon-debug` |  | with -toon, paint each part a flat colour instead of its texture (face red, skin orange, hair green, cloth blue) to check the split |
| `-toon-face share` | `0.85` | with -toon, the share (0-1) by which the face's normals turn toward an ellipsoid around the head, so bands cross the face as they cross a ball, without nose and cheek shadows, and the outline does not trace the nose and lips; the lips' groove, which no longer shades, is inked into the face's base colour by the same share |
| `-toon-flat share` | `1` | with -toon, the share (0-1) by which the base colour moves to a delit cel albedo: the shading the generator painted in divided out within each colour region, so the toon bands are the only shading, while stripes, trims, a gem or painted eyes keep theirs; the plain area of each region takes one colour and hair loses its painted sheen |
| `-toon-lines strength` |  | with -toon, the strength (0-1) of ink painted into the clothes' base colour along folds and hems |
| `-toon-ring strength` | `0.6` | with -toon, the strength (0-1) of the angel ring painted into the hair's base colour: a band of sheen around the crown, broken by the strands |
| `-twist axis:degrees` |  | twist geometry smoothly around axis:degrees (e.g. y:90) |
| `-unit unit` |  | length unit of an .stl, .obj, .3mf or .step output: m, cm, mm or in (default mm for .stl and .3mf, m for .obj and .step) |
| `-unwrap-uv` |  | generate non-overlapping planar UV charts and replace UVs/UV2s; refused on parts whose material samples texture maps through UVs |
| `-up axis` |  | up axis of an .stl or .obj output: y or z (default z for .stl, as slicers expect, and y for .obj) |
| `-uv-size texels` | `1024` | with -unwrap-uv, scale the UV charts to fill the UV square and keep 8 texels between them for a texture of texels per side, a power of two from 64 to 4096, whatever the size of the model |

## kiln sculpt

Generate a watertight organic 3D mesh, optionally skinned to bones, from a declarative SDF / metaball smooth-blend YAML file and export to .glb, .obj, .stl, .3mf or .step.

```sh
kiln sculpt [flags] <file.sculpt.yaml>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-ao-map size` | `auto` | bake deterministic SDF ambient occlusion into an occlusion map (or into the R channel of -orm-map) of size texels: auto (512, or up to 2048 while the UV charts do not fit, for a .glb sculpt that sets aoRadius, aoStrength or aoDarken, or when -orm-map bakes), off, or a power of two from 64 to 4096 (forces -unwrap-uv; shares the UV atlas and size with the other baked maps) |
| `-ao-radius metres` |  | override SDF ambient-occlusion marching radius in metres (0 uses the file's aoRadius or an automatic radius from the sculpt's size) |
| `-ao-strength strength` | `-1` | override glTF occlusionTexture strength in \[0, 1\] (-1 uses the file's aoStrength or 1) |
| `-center` |  | center sculpted geometry at X=0, Z=0 (and Y=0 unless -ground) |
| `-color-texture size` | `auto` | bake the blended colours into a base-colour texture of size texels, sampling the sculpt per texel so colour edges stay crisp: auto (512, or up to 2048 while the UV charts do not fit, only when a baked AO or ORM map darkens the colours with aoDarken), off (keep them as vertex colours), or a power of two from 64 to 4096 (forces -unwrap-uv; bakes only when the colours differ) |
| `-decimate ratio` |  | optional QEM decimation target triangle ratio in (0, 1), instead of the file's triangles (excludes -target-tris) |
| `-fast` |  | use the multi-core CPU fast preview rasterizer for -preview |
| `-ground` |  | shift sculpted geometry vertically so minY == 0 |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-normal-map layer: normal` | `auto` | bake the surface detail the mesh does not hold, the layer: normal detail layers and any finer than the grid, into a tangent-space normal map of \`size\` texels: auto (1024, or 2048 when the UV charts do not fit or 1024 gives a normal layer fewer than 2 texels across its finest octave, for a .glb sculpt with a normal detail layer), off, or a power of two from 64 to 4096 (forces -unwrap-uv; shares the UV atlas and size with -color-texture) |
| `-normalize-size metres` |  | uniformly scale sculpted geometry so its largest dimension equals metres |
| `-o file` |  | output mesh file ending in .glb, .obj, .stl, .3mf or .step (default out/\<name>.glb) |
| `-orm-map size` | `auto` | bake a packed occlusion/roughness/metallic (ORM) map of size texels, blending per-material roughness and metallic smoothly across colorBlend with optional curvature modulation: auto (512, or up to 2048 while the UV charts do not fit, for a .glb sculpt that sets curvatureRoughness), off, or a power of two from 64 to 4096 (forces -unwrap-uv; shares the UV atlas and size with the other baked maps) |
| `-param name=value` |  | set a \*.cad.yaml, \*.sculpt.yaml or \*.assembly.yaml file's top-level param to name=value, in the file's units; repeatable |
| `-pose name` |  | apply the pose name from the file's poses, which replaces the pos and rot of the frames it lists |
| `-preview file` |  | optional studio MatCap/clay preview PNG file to render immediately |
| `-preview-by owner` |  | colour the -preview by the owner of each vertex, primitive, group, material or bone, from a fixed palette, and write a legend next to it, its name ending .legend.json in place of .png, naming each colour with its source line, vertex share and place in the image |
| `-preview-shape name` |  | draw the -preview with the shape name from the file's shapes at full weight; the file still writes every shape at weight 0 |
| `-resolution resolution` |  | override voxel grid resolution along the longest axis (12-1024; 0 uses file value or 48) |
| `-seed N` |  | replace a \*.sculpt.yaml or \*.assembly.yaml file's seed, which keys its rand, randint and jitter calls, with N |
| `-size WxH` | `480x480` | preview PNG size WxH (used with -preview) |
| `-smooth N` | `2` | post-extraction Taubin smoothing iterations N (0-50) of the main surface; a separate group's shells take the group's smooth |
| `-target-tris N` |  | optional QEM decimation target triangle count N, overriding the file's triangles (excludes -decimate) |
| `-unwrap-uv` |  | generate non-overlapping planar UV charts on the sculpted mesh |
| `-view preset` |  | look at the -preview from the preset front, back, right (or side), left, top, bottom (orthographic) or iso, or from az,el in degrees (azimuth 0 = +Z, 90 = +X; elevation -89 to 89), instead of the studio camera at 32,22 |

## kiln cad

Build a watertight parametric polyhedral hard-surface assembly from a \*.cad.yaml file and export to .glb, .obj, .stl, .3mf or .step.

```sh
kiln cad [flags] <file.cad.yaml>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-ao-distance metres` |  | maximum vertex occlusion ray length in metres (0 uses 8% of the diagonal) |
| `-ao-triangles N` |  | refine vertex occlusion up to N total GLB triangles without smoothing the shape (0 off) |
| `-center` |  | center assembly at X=0, Z=0 (and Y=0 unless -ground) |
| `-collision shape` |  | add game collision to the .glb as collision-only nodes NSGo Game's glTF loader reads: shape hull (one convex hull), box (an oriented box), capsule, decompose\[:N\] (an approximate convex decomposition into at most N hulls, default 32, at most 64), or bones\[:capsule\|box\] (for a skinned model, a hitbox per bone fitted to the vertices whose largest weight is that bone's, as a child of the joint named \<bone>-capsulecolonly or \<bone>-boxcolonly); every hull keeps at most 256 corners |
| `-critique` |  | emit craftsmanship warnings for intersecting parts, near-gaps and thin walls |
| `-fast` |  | use the multi-core CPU fast preview rasterizer for -preview |
| `-ground` |  | shift assembly vertically so minY == 0 |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-o file` |  | output mesh file ending in .glb, .obj, .stl, .3mf or .step (default out/\<name>.glb) |
| `-palette-atlas` |  | pack opaque CAD parts into one .glb primitive with shared colour and metallic-roughness swatches, replacing part nodes and overlapping same-colour UV charts; refuses alpha, emission, transmission, coat, sheen and subsurface |
| `-param name=value` |  | set a \*.cad.yaml, \*.sculpt.yaml or \*.assembly.yaml file's top-level param to name=value, in the file's units; repeatable |
| `-preview file` |  | optional studio MatCap/clay preview PNG file to render immediately |
| `-size WxH` | `480x480` | preview PNG size WxH (used with -preview) |
| `-unwrap-uv` |  | generate non-overlapping UV charts on the exported mesh, planar or unfolded flat per part, whichever gives its least-resolved triangles more texels; .glb and .obj output always has them |
| `-uv-size texels` | `1024` | scale the UV charts to fill the UV square and keep 8 texels between them for a texture of texels per side, a power of two from 64 to 4096, whatever the size of the model; .stl, .3mf and .step output needs -unwrap-uv |
| `-vertex-ao strength` |  | bake ambient occlusion into linear COLOR\_0 on a palette atlas, with strength from 0 (off) to 1 |

## kiln assemble

Compile and combine organic \*.sculpt.yaml parts (with skins), hard-surface \*.cad.yaml parts and procedural PBR materials into a standard .glb and/or \*.scene.yaml, or into .obj, .stl, .3mf or .step.

```sh
kiln assemble [flags] <file.assembly.yaml>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-exclude ids` |  | comma-separated part ids to omit from exported drawables while keeping them as fit/skin references |
| `-fast` |  | use the multi-core CPU fast preview rasterizer for -preview |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-o file` |  | output combined mesh file ending in .glb, .obj, .stl, .3mf or .step (default out/\<name>.glb) |
| `-param name=value` |  | set a \*.cad.yaml, \*.sculpt.yaml or \*.assembly.yaml file's top-level param to name=value, in the file's units; repeatable |
| `-preview file` |  | optional studio PBR preview PNG file |
| `-scene file` |  | optional standard NSGo Game \*.scene.yaml file referencing the exported .glb (needs a .glb -o) |
| `-seed N` |  | replace a \*.sculpt.yaml or \*.assembly.yaml file's seed, which keys its rand, randint and jitter calls, with N |

## kiln draw

Write a dimensioned SVG engineering drawing of a part or assembly: third-angle front, top and right views with hidden lines dashed, overall dimensions, bore and boss callouts with their positions, and a title block.

```sh
kiln draw [flags] <file.cad.yaml | file.sculpt.yaml | file.assembly.yaml | scene.yaml | model.glb>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-hide ids` |  | comma-separated object ids to leave out |
| `-iso` |  | add an isometric view, visible edges only |
| `-isolate ids` |  | comma-separated object ids to draw alone |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-name name` |  | name in the title block (default: the file's name) |
| `-o file` |  | output SVG file (default out/\<name>.svg) |
| `-param name=value` |  | set a \*.cad.yaml, \*.sculpt.yaml or \*.assembly.yaml file's top-level param to name=value, in the file's units; repeatable |
| `-units units` |  | drawing units: mm, cm, in or m (default: a CAD file's declared units, else m) |

## kiln export

Export a 3D scene (and one or more timeline cutscenes as named glTF clips, or a posed frame) to .glb, .obj, .stl, .3mf or .step.

```sh
kiln export [flags] <scene.yaml>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-anim spec` |  | timeline cutscene spec (\[name=\]file.cutscene.yaml); repeatable or comma-separated to embed multiple named animation clips into one .glb, or single clip posed via -t/-frame |
| `-fps N` | `30` | cutscene sampling rate N in frames per second (1-240; needs -anim) |
| `-frame frame` |  | 1-based pose frame before exporting static geometry (needs single -anim; excludes -t) |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-max-texture pixels` |  | downscale every texture the .glb embeds so its longer side is at most pixels (16-16384), renormalising normal maps (0 keeps sizes) |
| `-model-clips mode` | `keep` | mode for the glTF animations the scene's models carry: keep writes them into a .glb, drop leaves them out |
| `-o file` |  | output file ending in .glb, .obj, .stl, .3mf or .step (default out/\<scene name>.glb) |
| `-only ids` |  | comma-separated object ids (and descendants) to export (selection only) |
| `-t seconds` |  | pose time in seconds before exporting static geometry (needs single -anim; excludes -frame) |
| `-texture-format format` | `keep` | format of the .glb's textures: keep, png, or jpeg, which re-encodes opaque colour, metallic-roughness, occlusion and emissive maps at quality 90 and keeps normal maps and images with alpha PNG |
| `-unit unit` |  | length unit of an .stl, .obj, .3mf or .step output: m, cm, mm or in (default mm for .stl and .3mf, m for .obj and .step) |
| `-up axis` |  | up axis of an .stl or .obj output: y or z (default z for .stl, as slicers expect, and y for .obj) |

## kiln retarget

Transfer humanoid motion, clip events and named morph targets from glTF or motion from BVH onto another humanoid rig.

```sh
kiln retarget [flags] -from <clips.glb|.gltf|.bvh> -to <rig.glb> -o <out.glb>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-clip names` |  | comma-separated source clip names (default every named clip); for a .bvh, the name its motion is written as (default the file's stem) |
| `-fps second` | `30` | keyframes per second of the written clips |
| `-from file` |  | source model file (.glb or .gltf) whose animations to carry over, or a .bvh motion capture |
| `-from-map file` | `auto` | source bone map: auto, or a boneMap YAML file |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-map file` | `auto` | target bone map: auto, or a boneMap YAML file mapping humanoid roles to the target's bones |
| `-o file` |  | output file (.glb): the target with the retargeted clips added (default \<target stem>.retargeted.glb) |
| `-to file` |  | target rigged model file (.glb) |

## kiln clip

Bake facial expressions, generate a humanoid rig's walk or run with footstep events, its idle or idle\_alt with planted feet, or its attacks, jump, hit reaction or cast with hit, takeoff, landing and cast events, its fingers, wrists, eyes, jaw and blink keyed along on a full VRM skeleton, mirror, reverse, retime or loop a clip, crossfade two clips with their events, bake its hair and skirt springs into a clip, or play an NSGo Game animation graph with its machine events and morph weights, as a named glTF animation a cutscene's gltfClip plays, with the hair and skirt chains' swing simulated into it.

```sh
kiln clip [flags] walk|run|idle|idle_alt|attack|attack1|attack2|jump|hit|cast|mirror|reverse|retime|loop|join|springs|graph|face <model.glb>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-anchor hips` | `hips` | join: align hips, a planted foot (left or right), or auto-detect shared support |
| `-arm-swing degrees` |  | walk, run: degrees the arms swing either side of hanging (default 18 walking, 32 running) |
| `-blend seconds` |  | loop or join: seconds to ease into the first pose or overlap with the next clip (default a quarter of the shorter length) |
| `-bounce metres` |  | walk, run: metres the hips rise and fall either side of their mean (default 0.02 leg lengths walking, 0.04 running) |
| `-cadence steps` |  | walk, run: steps per minute (default 110 walking and 165 running for 0.9 m legs, scaling with the square root of leg length) |
| `-clip name` |  | mirror, reverse, retime, loop, join: the rig's clip name to edit |
| `-cycles N` | `1` | walk, run: N cycles of two steps |
| `-distance metres` |  | jump: metres forward the jump lands (default 0.8 leg lengths) |
| `-duration seconds` | `4` | idle: seconds, holding two breaths and one weight shift; idle\_alt: seconds of its two looks round (default 6); attack, attack1, attack2, hit, cast: seconds from standing to standing (default 1, 1.3, 1.4, 0.9 and 1.5 for 0.9 m legs, scaling with the square root of leg length); jump: seconds in all, the ground phases stretched around the flight; graph: seconds the graph plays |
| `-expressions file` |  | bake morph.\<name> tracks from an animation YAML file over the output, or alone with clip face |
| `-flat-feet` |  | walk, run: keep each foot flat for its whole contact instead of rolling it heel to toe |
| `-foot-roll degrees` |  | walk, run: degrees the heel rises as the foot peels off its toe, after striking with its heel and rolling flat (default 30 walking, 40 running; the heel strike is half of it walking and a quarter running) |
| `-fps N` | `30` | keyframes N per second; a cycle or idle is rounded to whole frames of it so it loops on a frame |
| `-graph file` |  | graph: the NSGo Game animation graph file (\*.animgraph.yaml) to play on the rig, whose clips, masks and parameters are checked against it |
| `-ground id` |  | walk, run: visible support mesh id in -ground-scene, incompatible with -in-place |
| `-ground-scene file` |  | walk, run: rest terrain scene file in rig coordinates, with -ground |
| `-height metres` |  | jump: metres the hips rise above where they leave the ground (default 0.35 leg lengths), setting the time in the air |
| `-in-place` |  | walk, run: keep the hips over the origin, the planted feet sliding back, for sprites and engines that move the character themselves; jump: jump straight up |
| `-intensity factor` | `1` | attack, attack1, attack2, jump, hit, cast: factor scaling how far the body moves from standing: the swing's arcs and twist, the crouch and landing depths |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-land both` | `both` | jump: both feet land together, or one, the -side foot first and the other a few frames later |
| `-map file` | `auto` | bone map: auto, or a boneMap YAML file mapping humanoid roles to the rig's bones |
| `-match seconds` |  | join: search up to seconds into the next clip for the closest pose and motion, trimming earlier keys and events |
| `-name name` |  | name of the written clip, replacing one of that name (default the operation's name for a generated clip, the -state or graph for graph, else the edited clip's) |
| `-next name` |  | join: second clip name on the same rig |
| `-o file` |  | output file (.glb): the rig with the clip added, which may be the input (default \<input stem>.clips.glb) |
| `-platform-anim file` |  | walk, run: timeline cutscene file carrying the rig with the rigid motion of -ground |
| `-set name=value` |  | graph: give a parameter a value, name=value, repeatable: a number, from:to for a float ramped over -duration (a sweep across a blend space), true or false for a bool, or the seconds at which a trigger fires |
| `-side left` |  | attack, attack1, attack2: the arm that swings, left or right (default right, left for attack2's overhead chop); jump -land one: the foot that lands first (default right) |
| `-speed factor` | `1` | retime: playback rate factor; 2 plays twice as fast in half the time |
| `-spring-loop auto` | `auto` | -springs bake: auto, yes or no: whether the clip is a cycle, whose springs are played over until they swing the same way each time so it still loops; auto takes walk, run, idle, idle\_alt and loop as cycles, the attacks, jump, hit and cast not, and other clips by whether their last pose is their first |
| `-springs bake` | `bake` | the springs of the rig's VRMC\_springBone setup, which kiln rig -chains writes for its hair and skirt chains: bake simulates their swing over the clip and keys it in, colliding with the legs, hips, head, neck and chest; live keys only the skirt helpers' following of the thighs and leaves the chains to an engine's springs; off leaves them as the clip keys them |
| `-stairs` |  | walk, run: fit footfalls to level treads and clear risers on -ground |
| `-state name` |  | graph: start every machine layer that has the state name in it, instead of at its entry |
| `-step-height metres` |  | walk, run: metres a swinging foot lifts (default 0.08 leg lengths walking, 0.22 running) |
| `-stride metres` |  | walk, run: metres one foot travels per cycle (default 1.3 leg lengths walking, 1.9 running) |
| `-sway metres` |  | idle: metres the hips shift side to side (default 0.025 leg lengths) |
| `-travel-speed m/s` |  | walk, run: target ground speed in m/s before in-place removal, instead of -stride; optionally set -cadence |
| `-trim start,end` |  | retime: start,end seconds of the clip to keep (default all of it) |

## kiln cloth-separate

Move one cloth grid clear of other sheets at rest and write a new scene.

```sh
kiln cloth-separate [flags] <file.scene.yaml>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-along string` | `auto` | world direction: auto, x, -x, y, -y, z or -z |
| `-gap metres` |  | minimum projected clearance in metres; zero uses the sum of each pair's particle radii |
| `-json` |  | write a JSON report to stdout |
| `-o file.scene.yaml` |  | new file.scene.yaml next to the input |
| `-object id` |  | cloth object id to move with its pins |

## kiln rig

Fit a humanoid skeleton named for NSGo Game's humanoid roles, or a quadruped one, to an unskinned mesh and weight it by geodesic voxel binding, so kiln retarget and gltfClip animate it.

```sh
kiln rig [flags] <model.glb|.gltf|.obj|.stl>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-body` |  | replace a humanoid's body with the parts design's template body once rigged: a quad ring loft with the full VRM humanoid skeleton below the face (UpperChest, fifteen finger bones a hand and the toes), its skin a flat colour; the model's skin it replaces goes, its clothing stays as shells weighted to the body near it, and the body's faces under the clothing go. The model needs the toon parts kiln mesh -toon names |
| `-body-back file` |  | with -body, fit the body's visible skin to the concept's back view, image file, too; -body-front and -body-back go together |
| `-body-front file` |  | with -body, fit the body's visible skin to the concept's front view, image file, as the model stands in it |
| `-body-keep-surface` |  | with -body, keep the model's own textured skin and clothing: the fitted body lends them its skeleton (UpperChest, fingers, toes) and weights, the skin taking them where it lies on the body, and adds no surface of its own; not with -outfit or -cloth-from |
| `-body-overlay prefix` |  | with -body-front, also write the visible skin's comparison with the concept's to prefix-front.png and -back.png: grey where both show skin, red where only the model does, blue where only the concept does |
| `-chains kinds` |  | add secondary bone kinds to a humanoid, comma-separated, where the mesh has them hanging loose: hair (chains Hair\<k>\_0 to \_2 under Head down the hair every eighth of the way round the head but the face, k eighths of a turn from the front toward the character's left, the locks either side of the face only where kiln mesh -toon named the face and skin parts, and Hair9\_0 to \_2 up a lock standing out from the top, such as an ahoge) and skirt (chains Skirt\<n>\_0 to \_2 down a skirt or dress all round, each under a helper Skirt\<n>\_root under Hips that kiln clip turns to follow the thighs; -outfit skirt supplies missing sectors from the fitted tiers), for spring tracks to swing; the output carries them as the VRMC\_springBone springs kiln clip bakes and kiln vrm exports, kept out of the head, chest and legs by colliders |
| `-cloth-from mode` |  | with -body, mode mesh rebuilds the model's own clothing as clean cel clothing: shards dropped, its shading smoothed and the texture redrawn in flat colours with clean trim lines; not with -outfit |
| `-compact-fingers` |  | with -body, add only one joint per finger, keeping existing joints |
| `-compact-hair` |  | with hair chains, fit up to five side and back chains without separate cheek or crown chains |
| `-compact-skirt` |  | with skirt chains, fit four diagonal sectors instead of eight |
| `-front axis` | `+z` | axis the character faces in the loaded model: +x, -x, +y, -y, +z or -z; the output faces +Z |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-landmark name=x,y,z` |  | place a landmark at name=x,y,z metres in the loaded model's frame instead of where the fit finds it: a humanoid's crotch, armpit.L/R, hips, spine, chest, neck, head, headTop, clavicle, shoulder, elbow, wrist, handTip, hip, knee, ankle or toe, a quadruped's pelvis, spine, chest, neck, head, nose, tailBase, tail1, tail2, tailTip, scapula, shoulder, elbow, wrist, frontPaw, frontToe, hip, knee, hock, hindPaw or hindToe, limbs with .L or .R (the character's left and right); repeatable |
| `-o file` |  | output file (.glb) (default out/\<name>-rigged.glb) |
| `-orient axes` | `world` | joint rest axes: world keeps the world axes; bone turns each joint's +Y along its bone with +Z to the front, as a sculpt's orient: bone |
| `-outfit pieces` |  | experimental, opt-in: with -body, build the outfit from the garment library's pieces, comma-separated, fitted to the body and, with -body-front, the concept, in place of the model's clothing: boots, bracelet, brooch, buttons, skirt, bow, blouse, sailor-collar, sash; generated keeps the model's clothing that lies away from every piece built. The body's faces under the opaque pieces go; the skirt hangs from the Skirt chains, the boots, cuffs, buttons, brooch, bow and bracelet each wholly from one bone. With -body-overlay, the outfit's comparison with the concept's clothing goes to prefix-outfit-front.png and -back.png |
| `-outfit-fit mode` |  | with -outfit, mode mesh fits the pieces to the model's own clothing before it goes: each takes the clothing's volume, hems, folds and sizes, and keeps its own clean mesh, UVs and flat colours |
| `-preview file` |  | also render the skin weights to PNG file: each vertex in the colour of its bones, blended by weight, the colours listed with the bones in -json, so a joint that pulls on the wrong part shows |
| `-size WxH` | `480x480` | -preview size WxH |
| `-template template` | `humanoid` | skeleton template to fit: humanoid, standing in a T-, A- or I-pose, or quadruped, standing on four legs and facing the -front axis |
| `-up axis` | `+y` | axis the character stands along in the loaded model, after its format's own frame (an .stl is read Z-up): +x, -x, +y, -y, +z or -z; the output stands along +Y |
| `-view preset` |  | look at the -preview from the preset front, back, right (or side), left, top, bottom (orthographic) or iso, or from az,el in degrees, instead of the studio camera at 32,22 |
| `-voxels N` | `160` | voxels N along the character's height that the fit and the weights work at (48-256) |

## kiln vrm

Export a humanoid kiln rig rigged as a VRM 1.0 avatar: its bones, the expressions its morph targets drive, springs from its hair and skirt chains and MToon materials, in a T-pose.

```sh
kiln vrm [flags] <rigged.glb>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-author author` |  | an author of the avatar for its meta, repeatable; required |
| `-avatar-permission who` | `onlyAuthor` | who may act as the avatar: who is onlyAuthor, onlySeparatelyLicensedPerson or everyone |
| `-commercial use` | `personalNonProfit` | commercial use the avatar allows: use is personalNonProfit, personalProfit or corporation |
| `-copyright text` |  | copyright text for the meta |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-modification rights` | `prohibited` | rights to modify it: prohibited, allowModification or allowModificationRedistribution |
| `-name name` |  | the avatar's name in its meta (default the file's name) |
| `-o file` |  | output file (.vrm) (default out/\<name>.vrm) |
| `-other-license url` |  | url of a licence the avatar is also under, such as the terms of the service that generated it |
| `-pose pose` | `t` | rest pose: t turns the arms out level and bakes that in, as VRM 1.0 asks of a humanoid; rest keeps the rig's own |
| `-redistribute` |  | allow others to redistribute the avatar |
| `-version version` |  | the avatar's version in its meta |

## kiln uv

Export a 2D \[0,1\] UV wireframe layout PNG and audit UV coverage, overlaps, out-of-bounds and zero-area UV triangles.

```sh
kiln uv [flags] <scene.yaml>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-hide ids` |  | comma-separated object ids to hide |
| `-isolate ids` |  | comma-separated object ids to isolate |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-o file` |  | output UV layout PNG file (default out/\<scene name>-uv.png) |
| `-object id` |  | optional object id (and descendants) to inspect instead of the whole scene |
| `-size pixels` | `512` | square output image size in pixels (64-4096) |

## kiln scopes

Measure image exposure, luminance distribution, highlight/black clipping, saturation and dynamic range, optionally writing a visual RGB/luminance histogram PNG.

```sh
kiln scopes [flags] <image.png|.exr|.hdr>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-o file` |  | optional visual RGB/luminance histogram PNG file |

## kiln diff

Compare two PNG renders pixel-by-pixel (metrics, diff bounding box and optional visual diff).

```sh
kiln diff [flags] <a.png> <b.png>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-fail-on-diff` |  | exit 1 when any pixel differs beyond -threshold |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-o file` |  | optional output PNG file for a labelled A \| B \| DIFF visual comparison image |
| `-threshold N` |  | per-channel tolerance N (0-255): pixels within N on every channel count as identical |

## kiln reference

Turn a concept image or turnaround sheet into reference masks and a \*.reference.yaml for compare and fit: key out the background, split the views, and scale them to a stated real height.

```sh
kiln reference [flags] <image.png | image.jpg>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-bg auto` | `auto` | how the background is keyed: auto (alpha when any pixel is not opaque, else the top-left pixel's colour), alpha, corner (the top-left pixel's colour), or a '#rrggbb' colour |
| `-height metres` |  | the subject's real height in metres, measured as the tallest front, back, right or left view's subject (required) |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-o file` |  | output reference file (default out/\<image name>.reference.yaml); each view's mask is written beside it as \<name>-\<view>.png |
| `-rect VIEW=X,Y,W,H` |  | a view's rectangle in the image, as VIEW=X,Y,W,H in pixels from the top-left corner, instead of finding it; repeatable, for every view or none |
| `-tol int` | `32` | largest difference (0-255) from the background colour on every channel that a pixel may have and still be background, when keying by colour |
| `-views views` | `front` | the views the image shows, comma-separated, left to right: front, back, right, left, top or bottom |

## kiln compare

Compare a model's silhouettes with orthographic reference images at the reference's own scale: IoU, extents and over/under regions attributed to parts.

```sh
kiln compare [flags] <scene.yaml | file.sculpt.yaml | file.cad.yaml | file.assembly.yaml | model.glb|.obj|.stl> [file.reference.yaml]
```

| Flag | Default | Description |
| --- | --- | --- |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-o file` |  | output overlay sheet PNG file (default out/\<input name>-compare.png) |
| `-param name=value` |  | set a \*.cad.yaml file's top-level param to name=value, in the file's units; repeatable |
| `-ref-back file` |  | direct back-view orthographic reference PNG/JPEG file (alternative to \*.reference.yaml) |
| `-ref-bottom file` |  | direct bottom-view orthographic reference PNG/JPEG file (alternative to \*.reference.yaml) |
| `-ref-front file` |  | direct front-view orthographic reference PNG/JPEG file (alternative to \*.reference.yaml) |
| `-ref-height metres` |  | optional physical model height in metres to pin scale for direct -ref-\* images |
| `-ref-left file` |  | direct left-view orthographic reference PNG/JPEG file (alternative to \*.reference.yaml) |
| `-ref-right file` |  | direct right-view orthographic reference PNG/JPEG file (alternative to \*.reference.yaml) |
| `-ref-side file` |  | alias for -ref-right: direct side-view orthographic reference PNG/JPEG file |
| `-ref-top file` |  | direct top-view orthographic reference PNG/JPEG file (alternative to \*.reference.yaml) |
| `-suggest` |  | for a sculpt, derive the kiln fit -vary flags that can close the regions: each region's primitive's position and size along the region's direction, with a DELTA of 1.5 times its depth |
| `-target id` |  | compare only this object or part id and its descendants (scenes, CAD, assemblies and models); use it when a scene has a ground or backdrop |

## kiln fit

Fit chosen numbers of a sculpt or CAD file to the silhouettes of reference images by a deterministic bounded search, and write them back into a copy of the file.

```sh
kiln fit [flags] <file.sculpt.yaml | file.cad.yaml>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-auto` |  | for a sculpt, also vary what kiln compare -suggest derives from the regions where the silhouettes disagree, besides any -vary |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-max-evals evaluations` | `400` | most evaluations (1-20000) the search may make, its only bound besides convergence |
| `-o file` |  | output file (default out/\<name>.fit.sculpt.yaml or out/\<name>.fit.cad.yaml); it may be the input, which is then rewritten |
| `-ref file` |  | reference file (\*.reference.yaml) whose views the model is fitted to (alternative to direct -ref-\* flags) |
| `-ref-back file` |  | direct back-view orthographic reference PNG/JPEG file (alternative to \*.reference.yaml) |
| `-ref-bottom file` |  | direct bottom-view orthographic reference PNG/JPEG file (alternative to \*.reference.yaml) |
| `-ref-front file` |  | direct front-view orthographic reference PNG/JPEG file (alternative to \*.reference.yaml) |
| `-ref-height metres` |  | optional physical model height in metres to pin scale for direct -ref-\* images |
| `-ref-left file` |  | direct left-view orthographic reference PNG/JPEG file (alternative to \*.reference.yaml) |
| `-ref-right file` |  | direct right-view orthographic reference PNG/JPEG file (alternative to \*.reference.yaml) |
| `-ref-side file` |  | alias for -ref-right: direct side-view orthographic reference PNG/JPEG file |
| `-ref-top file` |  | direct top-view orthographic reference PNG/JPEG file (alternative to \*.reference.yaml) |
| `-size pixels` | `128` | longest side in pixels (32-512) of the masks the search compares; the reference is downsampled to it |
| `-vary PATH:DELTA` |  | number to fit, as PATH:DELTA: a sculpt field path (primitives\[3\].pos:0.05) or CAD parameter/field (params.width:10, width:10, parts\[0\].height:5); repeatable, at most 64 numbers in all, and at least one unless -auto is given (sculpts) |

## kiln inspect

Report the built scene's counts, bounds, camera, lights, islands and, with -anim, its animation over every frame, with every diagnostic, and measure clearances, sections and wall thickness of a scene or model; CPU only unless -render.

```sh
kiln inspect [flags] <scene.yaml | file.cad.yaml | file.sculpt.yaml | file.assembly.yaml | file.glb | file.gltf | file.obj | file.stl>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-anim file` |  | timeline cutscene file (\*.cutscene.yaml, NSGo Game's format) that animates the scene; its scene field names the scene argument |
| `-cam-pos x,y,z` |  | free camera world position x,y,z in metres; excludes -camera, -view and -orbit |
| `-camera id` |  | render through the camera with this id instead of the scene's current camera: a camera object, or a glTF camera node of a model as \<object>/\<node name> or \<object>/#\<node index>, which follows the node's animation; a camera track of -anim takes over once its first clip starts |
| `-contacts` |  | classify every pair of objects as INTERSECTING, CONTACT (within 0.0001 m), NEAR\_GAP (within -near-gap) or DISJOINT, with the exact clearance between their meshes and the nearest points |
| `-device device` | `auto` | render device: auto (gpu when there is one, else cpu, recorded as deviceFallback), gpu (the hardware GPU through NSGo's headless Metal, Direct3D 11 or OpenGL renderer; fails where there is none) or cpu (NSGo's software GPU, pixels bit-exact per GOARCH; pass it for reproducible output). Every frame of a run renders on one device |
| `-features` |  | recognise each object's planar regions, cylindrical bores and bosses (axis, diameter, depth, through or blind), mirror symmetry planes, Euler characteristic, genus and bounds, in the file's declared units |
| `-focal-length mm` |  | override perspective camera lens focal length in mm (35mm full-frame equivalent) |
| `-fog-shadow-samples N` | `4` | directional shadow samples N per local fog volume ray (0-8, 0 disables light shafts); only used when the scene has fog volumes and a shadowed directional light |
| `-fps N` | `12` | frames per second N of -anim, 1-240: the clip has round(length\*N) frames, and frame n is posed at t=(n-1)/N |
| `-frame n` |  | pose at 1-based frame n of -anim, at t=(n-1)/fps; excludes -t |
| `-fxaa mode` | `auto` | FXAA post-process mode (auto, on or off): auto follows the scene's environment.antialiasing: fxaa; runs on the final WxH image and stacks with -msaa and -ss |
| `-hide ids` |  | comma-separated object ids to hide during inspection |
| `-isolate ids` |  | comma-separated object ids to isolate during inspection |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-look-at x,y,z` |  | aim the camera at world point x,y,z in metres; -orbit circles it |
| `-loop` |  | -anim repeats: the pose at t=length must equal the pose at t=0, which the loop-seam check tests, and the GIF loops; the length must be a whole number of frames |
| `-measure idA,idB` |  | two comma-separated object idA,idB whose closest world-space surface distance is measured |
| `-min-clearance length` |  | with -print, the gap separate parts printed in place need, a length in metres or with a unit such as 0.4mm, instead of the process's |
| `-min-wall length` |  | count each object's wall thickness samples thinner than length, in metres or with a unit such as 0.8mm; implies -thickness |
| `-msaa N` |  | multisample count N, 1 or 4: 4 smooths triangle edges about as well as -ss 2 for about 15% more time than 1, where -ss 2 takes 4 times as long; 0 follows the scene's environment.antialiasing, where msaa2x and msaa4x give 4 (the software GPU has no 2x) and anything else 1 |
| `-near-gap length` | `0.002` | largest clearance -contacts reports as NEAR\_GAP, a length in metres or with a unit such as 2mm |
| `-no-cache` |  | build a \*.cad.yaml, \*.sculpt.yaml or \*.assembly.yaml file afresh instead of reusing the .glb an earlier run built from the same files, flags and kiln binary |
| `-nodes` |  | add one record per object: world transform, bounds, triangles and where it lands on screen |
| `-orbit az,el[,dist]` |  | free orbit camera az,el\[,dist\] in degrees circling -look-at, else the scene centre, with the scene camera's field of view (40 degrees without one) unless -focal-length; excludes -camera and -view |
| `-param name=value` |  | set a \*.cad.yaml, \*.sculpt.yaml or \*.assembly.yaml file's top-level param to name=value, in the file's units; repeatable |
| `-pick x,y[;x2,y2...]` |  | semicolon-separated screen pixel coordinates x,y\[;x2,y2...\] in -size to raycast against exact mesh triangles |
| `-print process` |  | check 3D printability for the process fdm, sla or sls: watertightness, support area, bridges, walls, holes, pins, part clearances and build volume, with the orientation that needs the least support |
| `-print-bridge length` |  | with -print, the longest flat span printed between two supports without support, a length in metres or with a unit such as 10mm, instead of the process's |
| `-print-heatmap file` |  | with -print, render the model at its print orientation from above and below to a PNG file, coloured by what each face needs: red support, orange too-long bridge, blue thin wall, magenta thin pin, cyan small hole |
| `-print-min-hole length` |  | with -print, the narrowest hole that stays open, a length in metres or with a unit such as 2mm, instead of the process's |
| `-print-min-pin length` |  | with -print, the thinnest pin that prints, a length in metres or with a unit such as 2mm, instead of the process's |
| `-print-overhang degrees` |  | with -print, the steepest degrees from vertical a downward face prints at without support, instead of the process's |
| `-print-up side` | `+y` | with -print, the side of the model that faces up the build direction: +y, -y, +x, -x, +z, -z, a 45-degree tilt such as +x+y, or auto for the one needing the least support |
| `-print-volume x,y,z` |  | with -print, the build volume x,y,z in metres, y up the build direction, instead of the process's |
| `-render` |  | also render one frame at -size and -ss: adds the render stats, each node's visibleAfterRender and the empty-render check. It costs as much as kiln render |
| `-section axis=value` |  | cut the model with the axis-aligned plane axis=value (for example y=0.2) and report its closed loops with their area, perimeter and bounds |
| `-section-svg file` |  | also draw the -section loops to an SVG file |
| `-seed N` |  | replace a \*.sculpt.yaml or \*.assembly.yaml file's seed, which keys its rand, randint and jitter calls, with N |
| `-shadow-res texels` |  | width and height in texels of the directional and spot shadow maps, a power of two from 16 to 8192; 0 is 512. The coarse-shadow check measures against it |
| `-size WxH` | `960x540` | output size WxH. On -device cpu, NSGo's software GPU uses every core and a frame costs as much for its triangles as for its pixels: 16,000 triangles at 480x270 take a few seconds, 540,000 about a minute |
| `-skins` |  | add one record per skin: its joints with their glTF names, the ids a cutscene names them by, parents, rest positions and weight shares, its parts, vertices, most influences per vertex and weight problems |
| `-ss N` | `1` | supersampling factor N (1-3): render at W\*N x H\*N, then average each NxN block. The cost grows by N^2: 960x540 with -ss 2 takes about 16 s per frame on the cpu |
| `-t seconds` |  | pose time in seconds, from 0 to the length of -anim; excludes -frame |
| `-thickness` |  | measure each object's wall thickness by inward ray casts from its surface: minimum, 5th percentile and median |
| `-topology` |  | audit world-space mesh topology and 3D-printability per object (surface area, signed volume, boundary edges, non-manifold edges, watertightness, inverted winding, connected shells) |
| `-track ids` |  | comma-separated object ids whose world position is reported at every frame of -anim |
| `-view preset` |  | standard viewpoint preset (front, back, right, left, top, bottom or iso) instead of the scene camera; excludes -camera |

## kiln check

Check the scene and the -anim cutscene on the CPU (schema, lint, build, framing, animation sweep over every frame), a model's build findings, clearances, walls and budget, or an animation graph against its model, and print the findings; with several files or a directory, check each and report them together; exit 1 on any error.

```sh
kiln check [flags] <scene.yaml | file.cad.yaml | file.sculpt.yaml | file.assembly.yaml | file.glb | file.gltf | file.obj | file.stl | file.animgraph.yaml | directory>...
```

| Flag | Default | Description |
| --- | --- | --- |
| `-anim file` |  | timeline cutscene file (\*.cutscene.yaml, NSGo Game's format) that animates the scene; its scene field names the scene argument |
| `-anim-contacts` |  | with -anim, pose every frame and warn on objects that intersect though apart at rest, dip under y=0, slide while planted on it, or jump between frames, and on skin that collapses around a twisted joint or passes through itself, and on cloth3d folds that cross themselves at simulation ticks between or on output frames |
| `-anim-ground string` |  | with -anim-contacts, measure foot sliding and penetration against the upper surface of a static scene mesh by object ID |
| `-anim-platform string` |  | with -anim-contacts, measure sliding and penetration relative to a moving rigid mesh by object ID |
| `-budget preset` |  | game-asset budget preset: mobile (5k tris, 10k verts, 2 mats, 8 draw calls, 64 bones, 1024 texels, 4 MiB textures), desktop (30k, 60k, 8, 32, 128, 2048, 32 MiB) or hero (100k, 200k, 16, 64, 256, 4096, 128 MiB); each also requires UVs and checks -pbr-ranges |
| `-camera id` |  | render through the camera with this id instead of the scene's current camera: a camera object, or a glTF camera node of a model as \<object>/\<node name> or \<object>/#\<node index>, which follows the node's animation; a camera track of -anim takes over once its first clip starts |
| `-collider-tolerance metres` |  | how far, in metres, a model's collision node may reach past its visual mesh before a collider-overshoots warning (0: 5% of the model's longest side) |
| `-fps N` | `12` | frames per second N of -anim, 1-240: the clip has round(length\*N) frames, and frame n is posed at t=(n-1)/N |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-loop` |  | -anim repeats: the pose at t=length must equal the pose at t=0, which the loop-seam check tests, and the GIF loops; the length must be a whole number of frames |
| `-max-bones N` |  | fail if total skin bone count exceeds N (overrides -budget) |
| `-max-draw-calls N` |  | fail if visible mesh parts, one draw call each, exceed N (overrides -budget) |
| `-max-materials N` |  | fail if distinct material count exceeds N (overrides -budget) |
| `-max-texel-spread ratio` |  | fail if the highest texel density of a textured part is more than ratio times the lowest |
| `-max-texture-mb MiB` |  | fail if the textures' estimated GPU memory, block-compressed (BC7 or ASTC 4x4, a byte per texel) with full mip chains, exceeds MiB (overrides -budget) |
| `-max-texture-size texels` |  | fail if a texture's longer side exceeds texels (overrides -budget) |
| `-max-tris N` |  | fail if visible triangle count exceeds N (overrides -budget) |
| `-max-verts N` |  | fail if visible vertex count, after UV and normal seams split vertices, exceeds N (overrides -budget) |
| `-min-clearance length` |  | fail on objects whose meshes intersect, or are closer than length without touching, in metres or with a unit such as 0.5mm |
| `-min-wall length` |  | fail on objects with a wall thinner than length, in metres or with a unit such as 0.8mm, measured by inward ray casts |
| `-no-cache` |  | build a \*.cad.yaml, \*.sculpt.yaml or \*.assembly.yaml file afresh instead of reusing the .glb an earlier run built from the same files, flags and kiln binary |
| `-palette file` |  | fail on colours a \*.cad.yaml, \*.sculpt.yaml or \*.assembly.yaml writes that are not in this .hex file, in place of the file's own palette key |
| `-param name=value` |  | set a \*.cad.yaml, \*.sculpt.yaml or \*.assembly.yaml file's top-level param to name=value, in the file's units; repeatable |
| `-pbr-ranges` |  | warn on materials whose mean base colour is outside the PBR albedo range (sRGB 30 to 240) or whose metalness is mostly neither 0 nor 1 |
| `-print process` |  | check 3D printability for the process fdm, sla or sls: watertightness, support area, bridges, walls, holes, pins, part clearances and build volume, with the orientation that needs the least support |
| `-print-bridge length` |  | with -print, the longest flat span printed between two supports without support, a length in metres or with a unit such as 10mm, instead of the process's |
| `-print-heatmap file` |  | with -print, render the model at its print orientation from above and below to a PNG file, coloured by what each face needs: red support, orange too-long bridge, blue thin wall, magenta thin pin, cyan small hole |
| `-print-min-hole length` |  | with -print, the narrowest hole that stays open, a length in metres or with a unit such as 2mm, instead of the process's |
| `-print-min-pin length` |  | with -print, the thinnest pin that prints, a length in metres or with a unit such as 2mm, instead of the process's |
| `-print-overhang degrees` |  | with -print, the steepest degrees from vertical a downward face prints at without support, instead of the process's |
| `-print-up side` | `+y` | with -print, the side of the model that faces up the build direction: +y, -y, +x, -x, +z, -z, a 45-degree tilt such as +x+y, or auto for the one needing the least support |
| `-print-volume x,y,z` |  | with -print, the build volume x,y,z in metres, y up the build direction, instead of the process's |
| `-require-grounded` |  | fail if asset bottom minY deviates from y=0 by more than 0.01 m |
| `-require-uv` |  | fail if any visible mesh part lacks UV coordinates |
| `-require-watertight` |  | fail if any visible mesh is non-watertight or has inverted winding |
| `-seed N` |  | replace a \*.sculpt.yaml or \*.assembly.yaml file's seed, which keys its rand, randint and jitter calls, with N |
| `-shadow-res texels` |  | width and height in texels of the directional and spot shadow maps, a power of two from 16 to 8192; 0 is 512. The coarse-shadow check measures against it |
| `-size WxH` | `960x540` | viewport WxH the framing checks measure against, such as the size you will render at; nothing is rendered |

## kiln preview

Show a model or scene in the kiln-preview desktop window, reusing the running window or launching kiln-preview.

```sh
kiln preview [flags] <path>
```

| Flag | Default | Description |
| --- | --- | --- |
| `-anim file` |  | timeline cutscene file (\*.cutscene.yaml) that animates the asset in the window |
| `-device device` | `auto` | render device: auto (gpu when there is one, else cpu, recorded as deviceFallback), gpu (the hardware GPU through NSGo's headless Metal, Direct3D 11 or OpenGL renderer; fails where there is none) or cpu (NSGo's software GPU, pixels bit-exact per GOARCH; pass it for reproducible output). Every frame of a run renders on one device |
| `-json` |  | write one JSON document to stdout, also on failure |
| `-new-window` |  | launch another kiln-preview window instead of reusing the running one |

## kiln mcp

Serve check, inspect, build, render, views and compare as Model Context Protocol tools, and each format's spec and schema as resources, over stdin and stdout, running each call as its own kiln process.

```sh
kiln mcp
```

No flags.

## kiln schema

Write the JSON Schema of an authoring format to stdout: NSGo Game's scene (the default), material, animation or cutscene files, or kiln's \*.cad.yaml, \*.sculpt.yaml, \*.assembly.yaml, \*.reference.yaml, \*.texture.yaml or kiln batch files.

```sh
kiln schema [cad|sculpt|assembly|reference|texture|character|batch|scene|material|animation|cutscene]
```

No flags.

## kiln spec

Print a compact language reference of an authoring format, generated from its parser's tables: every key, type, default and unit, and an example; without a format, list the formats.

```sh
kiln spec [cad|sculpt|assembly|reference|texture|character|batch|scene|material|animation|cutscene]
```

No flags.

## kiln skill

Print the agent skill (SKILL.md) that teaches the Kiln workflow end to end: author or import, check, review, match concept pictures, bake, rig, animate, export and present.

```sh
kiln skill
```

No flags.

## kiln help

Show the commands, or one command's flags.

```sh
kiln help [command]
```

No flags.
