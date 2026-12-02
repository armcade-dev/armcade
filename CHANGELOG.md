# Changelog

All notable changes to this project are documented in this file. The format is based on
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- `aspect_ratio` setting (`auto`, `4:3`, `16:9`, `stretch`) for Dolphin, ARMSX2 and DuckStation, per game too
  (except ARMSX2).
- `widescreen` setting (`on`, `off`): Dolphin's hack for a GameCube game, ARMSX2's patches, DuckStation's hack.
- Eden's `gpu_accuracy` setting (`low`, `medium`, `high`), per game too: some games need `high` to draw right.
- `emulators list` and `show` give an installed emulator's `icon`: the icon file its AppImage carries, so the plugin
  shows each emulator's own without bundling logos.
- `games show` takes several paths and gives one entry per path (`{games: […]}`), a path that cannot be shown as
  `{path, error}`: a whole library in one process.

### Fixed

- Game paths are resolved through symlinks, so a game reached by a linked folder (`/run/media/SANDISK` on ArmadaOS)
  has one path: `games list` gives real paths, and `games use` keeps one choice per file. A choice made before
  through a link is no longer found: make it again.
