### Changed

- `kiln mesh -toon` gives the hair's angel ring (`-toon-ring`) as a toon strand highlight that moves with the view instead of painting it into the texture (#PR by @houko).
- All-toon scenes under `-studio` lighting get the full three-point rig back, back rim included, as Kiln's toon materials now take shadow colour from the key light alone (#PR by @houko).
- `-renderer pathtrace` traces sheen and subsurface, and no longer warns about them (#PR by @houko).

### Fixed

- Sculpt and CAD materials with a solid `subsurface` (`radius` above 0) keep it in the `.glb` they build, without the `export-attribute-dropped` warning (#PR by @houko).
- A `.glb` whose `KHR_materials_volume` only makes a subsurface solid no longer warns about an unhandled extension (#PR by @houko).
