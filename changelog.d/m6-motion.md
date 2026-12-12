### Added

- Add `kiln clip idle_alt`, `attack1`, `attack2`, `hit` and `cast`, keyed with anticipation, a forward step on the strikes, overshoot and follow-through. (#274 by @houko)
- Add hand poses, eye gaze and blinks, jaw and upper-chest breathing to every generated clip. (#274 by @houko)
- Add spring chain penetration counts and a key-pose timing ratio to `kiln check -anim-contacts`. (#274 by @houko)

### Changed

- Generate nine clips by default, `idle`, `idle_alt`, `walk`, `run`, `jump`, `attack1`, `attack2`, `hit` and `cast`, with the idle shifting its weight between the feet. (#274 by @houko)

### Fixed

- Stop `kiln check -anim-contacts` reporting a planted foot as sliding when welded vertices renumber between frames. (#274 by @houko)
