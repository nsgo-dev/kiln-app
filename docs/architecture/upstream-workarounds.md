# Upstream workarounds

Kiln tracks gaps in [NSGo](https://github.com/nsgo-dev/nsgo) and [NSGo Game](https://github.com/nsgo-dev/nsgo-game) here so workarounds can be removed once fixed upstream. Report new upstream bugs to those repositories and link the issue from every workaround.

| Upstream gap | Kiln workaround |
| --- | --- |
| [nsgo#3717](https://github.com/nsgo-dev/nsgo/issues/3717): NSGo's Direct3D 11 headless renderer accepts WARP (Microsoft Basic Render Driver) as hardware, and compiling the scene HLSL there takes over a minute per renderer ([nsgo#3718](https://github.com/nsgo-dev/nsgo/issues/3718)). | `hardwareRenderer` in `apps/kiln/internal/render/device.go` refuses that adapter, so `-device auto` falls back to the CPU and `-device gpu` fails. |
| [nsgo-game#3875](https://github.com/nsgo-dev/nsgo-game/issues/3875): anim3d's quadruped and custom bone profiles and chain retargeting, in NSGo Game 0.5.3, are not used by `anim.Retarget` yet, which maps humanoid roles only. | `autorig.QuadrupedBones` carries the quadruped profile's roles and its Tail chain, but a quadruped rig retargets onto the spine alone. |
