### Changed

- `kiln mesh -toon` gives the hair's angel ring (`-toon-ring`) as a toon strand highlight that moves with the view instead of painting it into the texture (#260 by @houko).
- All-toon scenes under `-studio` lighting get the full three-point rig back, back rim included, as Kiln's toon materials now take shadow colour from the key light alone (#260 by @houko).
- `-renderer pathtrace` traces sheen and subsurface, and no longer warns about them (#260 by @houko).

### Fixed

- A `.glb` whose `KHR_materials_volume` only makes a subsurface solid no longer warns about an unhandled extension (#260 by @houko).
