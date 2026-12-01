# Changelog

All notable changes to this project are documented in this file. The format is based on
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Fixed

- Game paths are resolved through symlinks, so a game reached by a linked folder (`/run/media/SANDISK` on ArmadaOS)
  has one path: `games list` gives real paths, and `games use` keeps one choice per file. A choice made before
  through a link is no longer found: make it again.
