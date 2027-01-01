# Changelog

All notable changes to this project are documented in this file. The format is based on
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- Peanuts Native (`peanuts-native`), a fork of Banana Native with more Switch games, for aarch64. Experimental: chosen
  per game (`games use <path> peanuts-native`), Eden and Banana Native stay the defaults. Its games are prepared as
  Banana Native's, into packs of their own. It also takes `.nsp`, `.nsz`, `.xci` and `.xcz` files, with the updates and
  DLC beside them or in `updates.dir`, and the `prod.keys` Eden has (or `emulators files add peanuts-native
  prod_keys=<file>`): a `.nup` about as large as the game is made and kept.
- Peanuts Native's settings: Banana Native's, `async_shaders`, and its own `fix_flashing` for a game whose picture
  flashes.
- `extras_from` in `games list --long`: the emulators in whose `updates.dir` such a game finds its updates and DLC.
- `games prepare` has a step `import`, the making of that file.
- `game_version_unsupported`: the emulator runs the game, but not in the version the file holds; `versions` are the ones
  it runs.

### Changed

- A game its system's emulator, chosen or default, knows it does not run goes to the next that runs it, instead of
  failing with `game_unsupported`; `unsupported_by` in `games list --long` and `games show` names the one passed over.

## [0.11.1] - 2026-12-31

### Changed

- Xbox 360 games run with Xendroid+ on aarch64 unless another emulator is chosen: Forza Horizon 2 and Blur run faster
  or with less than half the GPU's work on the Odin 3. It is downloaded with the first game started; profiles and saves
  are shared with Xenia Edge, but the settings changed in Edge are to be set again. To go back to Edge: `systems use
  xbox360 xenia-edge`, or `games use <path> xenia-edge` for one game. On x86_64, Xenia Edge stays the default.

## [0.11.0] - 2026-12-31

### Added

- Sega Saturn games (`saturn`), as `.chd` or `.cue`, through RetroArch with Beetle Saturn (the default) or
  YabaSanshiro: recognised by content, with their product number as identity (`saturn:T-12705H`), multi-disc games as
  one set, and hashed for RetroAchievements. The BIOS keys are `saturn_bios_jp` and `saturn_bios_us_eu`.
- System files required as one of a set (a Saturn BIOS of either region): `set` and `missing` in `emulators files
  list`, and `one_of`, the sets missing, in `system_files_missing`'s params.
- `build` in the params of `emulator_missing`, `core_missing` and `system_files_missing`: the build the problem is
  about, which `emulator` does not always tell (`retroarch` for `retroarch-system`).
- `vsync`, per emulator (Eden, Azahar, PPSSPP, Dolphin, DuckStation, PCSX2, ARMSX2, melonDS, RPCS3, RetroArch). Off on
  a first install of Eden, Azahar and PPSSPP, which had it on: gamescope shows whole frames, so it only adds input lag.
  Emulators already installed keep theirs.
- Xendroid+ (`xendroid-plus`), a fork of Xenia Edge tuned for Adreno GPUs, for Xbox 360 games on aarch64: Forza
  Horizon 2 at 30 fps on the Odin 3, instead of 22.5. Xenia Edge stays the default. Both share profiles and
  saves; each keeps its own settings.
- `async_shaders`, `accurate_rounding`, `antialiasing` (FXAA) and `anisotropic_filtering` for Xenia Edge, or one of its
  games.
- `frame_rate` for Blur with Xendroid+: 60 fps instead of 30.
- `emulators files list --core <c> --system <s>`: the system files a core reads for one of its systems, required when
  that system's games need them; `systems` in the other lists says which ones a file is for.
- Xbox 360 games in a ZArchive (`.zar`) have an identity, and so settings of their own.

### Changed

- Forza Horizon 2 runs without `accurate_rounding` unless set for it: 22.5 to 25.7 fps on the Odin 3.

### Fixed

- A Mega-CD game without a BIOS failed to start with no message: `doctor`, `games show` and `run` give
  `system_files_missing` for `segacd` with the cores that need one (one of `segacd_bios_us|eu|jp`).
- Xbox 360 games could hang the GPU of an Adreno 8xx handheld ("Graphics device lost"): Xenia Edge draws without tiles
  there.
- Xbox 360 games did not start, once a day, while a newer Xenia Edge was out: its update dialog, which no pad answers,
  is off.
- Blur showed noise over the picture while shaders were built: it runs without `async_shaders` unless set for it.

## [0.10.0] - 2026-12-29

### Added

- Cartridge and DS games in a `.7z` (LZMA, LZMA2 or uncompressed) holding one file, as in a `.zip`: listed, played and
  hashed for RetroAchievements.
- RetroArch: `video_shader`, the shader preset a core's games are drawn with (`--core`, any core) or one game's
  (`--game`, also a game without identity): `off` or an installed preset (`crt/zfast-crt.slangp`), a setting of the new
  kind `preset`.
- Settings have levels, those each emulator has: `scopes` and `from` take `system` (`--system`) and `core` (`--core`)
  besides `emulator` and `game`, and `from` comes at each level under the emulator's.
- RetroArch: `aspect_ratio`, `integer_scale`, `smoothing`, `menu_language` and `video_shader` for all of it, for a core
  or for a game.
- RetroArch's core options per game too, and new ones: `geometry_correction` (SwanStation, Beetle PSX HW),
  `render_scale` for Beetle PSX, Beetle PSX HW and PCSX-ReARMed, `color_correction` (Gambatte, mGBA), `gb_colorization`
  (Gambatte), `reduce_flicker` (FCEUmm, Genesis Plus GX, PicoDrive, Beetle PCE Fast).
- Dolphin: `widescreen` for the emulator and for Wii games, not only per GameCube game.
- `games list` and `games show` tell the settings of a game RetroArch runs.
- `config options <key> --emulator <e>`: the values of a `preset` setting, those installed, the recommended for the
  game's system (`--game`) or the core's (`--core`) first.
- `config --game` of a game RetroArch runs is on the core it runs on.

### Changed

- The settings screens of the Decky plugin need its 0.9.0 with this release: an older one misses the settings below.
- **Breaking**, with `api` still 1: Dolphin's `language` and `wii_controller` and Banana Native's `console_mode` and
  `fps_limit` are each system's: `config` needs `--system` or `--game` (`setting_scope`), and with `--system` it takes
  those alone. `setting_differs` is gone.
- **Breaking**: hakuX-lr's `aspect_ratio` is `screen_format`; `aspect_ratio` is RetroArch's own.

### Fixed

- A damaged cartridge ROM in an archive is `ra_unhashable` instead of getting a wrong RetroAchievements hash, which was
  then cached (one cached before stays until the file changes). A DS game's is hashed from parts of the ROM, so damage
  to it is not told.

## [0.9.0] - 2026-12-27

### Added

- `emulators open --games-dir <dir>` (repeatable): the emulator's game list shows those folders' games, added after
  the user's folders and never removed. Dolphin, ARMSX2, DuckStation, Eden, Azahar and PPSSPP.
- PCSX2 (`pcsx2`, `pcsx2-nightly`, `pcsx2-flatpak`, `pcsx2-system`), x86_64: `ps2`'s default there. One program with
  ARMSX2 to armcade, in its own root (`$XDG_CONFIG_HOME/PCSX2`): BIOS, dialogs off, the Steam pad, settings (also per
  game; `render_scale` 1–12), RetroAchievements and its game list.
- PS2 games as CSO (`.cso`), as ARMSX2 and PCSX2 read them.
- ARMSX2: `render_scale`, `aspect_ratio` and `widescreen` per game, in the file ARMSX2 reads for the game (named after
  its serial and its disc's ELF CRC); a game's widescreen is its `Widescreen 16:9` patch, turned on or off.

## [0.8.0] - 2026-12-25

### Added

- Banana Native settings: `language`, and for the Switch and the Switch 2 apart `console_mode` and its own
  `fps_limit` (`auto`, `30`, `40`, `45`, `60`); each also for one game. Kept in the launcher's own files:
  `settings.env`, a system's in `switch.env` and `switch2.env`, a game's in `<TITLE ID>.env`. Those per system need
  Banana Native `20261223222952` or later.
- `games show` gives `extras_size`, the bytes of the game's updates and DLC.
- 3DS updates and DLC: `games list` recognises their CIAs (an update or DLC of its game's `base`, with its `version`)
  and `games show` lists them under the game's `extras` for Azahar. `games copy` unpacks a CIA into `updates.dir`
  as Azahar installs it. Armcade links each title into Azahar's SD card when the setting changes and before
  each run. An encrypted CIA is `game_encrypted`. Decrypting it stays the user's.
- Nintendo Switch 2 games (system `switch2`) and NUP files (`.nup`), told by content: a Switch 2 game, or a Switch
  game in one. A NUP game's `version` is the one its file holds, `0` for a base never updated.
- Banana Native (`banana-native`, aarch64): runs NUP files, of both consoles, once prepared; `switch2`'s default.
  Eden stays the Switch's and keeps reading its packages and cards: a game's file format now picks among its
  system's emulators.
- `games prepare <path>`: the job that prepares a game for Banana Native, once, in minutes, with progress by step
  (`tools`, `code`, `extract`, `shaders`); it installs the emulator when missing and stops everything it started
  when cancelled. Until then the game's problem is `game_not_prepared`; a build with no host for it,
  `game_unsupported`.
  One prepare at a time, and no game of that emulator meanwhile (`prepare_busy`, `game_running`).
  A game is `game_not_prepared` again once its file is updated, or the emulator is updated to a build that plays
  other shaders.
- `games list --long` says what runs each game on the device (`emulator`, `emulator_choice`); `games show`, the
  emulators that can (`emulators`: what `games use` takes for it).
- `emulators list` and `emulators show`: `openable`, whether `emulators open` shows an interface a controller
  drives. Banana Native's does not: opening it fails with `open_unsupported`.
- `games remove --extras` also deletes the game's updates and DLC, listed in its result as `extras`.
- `games show`: `generated`, the files an emulator made from the game and keeps outside it, with their sizes
  (Banana Native: a prepared game's pack, the packer's work folder and its log, and what a killed prepare left).
- PSP DLC, as Switch updates and DLC: a DLC folder as on the memory stick (`<ID>/PARAM.PBP`) is listed by
  `games list` as `dlc` with its game's `base`, under the game's `extras` in `games show`, and copied whole by
  `games copy`. PPSSPP takes `updates.dir` and, as it reads DLC from its memory stick only, links each DLC folder
  there into `PSP/GAME` when the setting changes and before each run.

### Changed

- `games remove` also deletes what emulators generated from the game (a prepared game's pack and work folder),
  listed in its result as `generated`; `--keep-generated` keeps them.
- A title ID before a file's name (`0004000E00164800 Pokemon Sun.cia`, as 3DS sets name them) is left out of its
  `title`.
- `games use` refuses an emulator that does not read the game's file format, and `systems use` one that does not
  read a format the system's default reads (Banana Native for `switch`), both with `format_unsupported`.
- `games list --long` also gives a game the problems of its own that its emulator finds (`game_not_prepared`,
  `game_unsupported`), and `format_unsupported` for a format no emulator on the device reads.
- `emulator_unsupported` for a system no emulator runs on the device always carries `system` and `arch`.

### Fixed

- `games show` and `games remove --extras` also find a game's updates and DLC in the `updates.dir` of its system's
  emulators, not only next to the game, whichever emulator runs it.
- `run` crashed on a game whose system no emulator runs on this machine; it now fails with
  `emulator_unsupported`.

## [0.7.0] - 2026-12-20

### Added

- Multi-disc Dreamcast and Sega CD games as one game with `--group-discs`: RetroArch's cores get the playlist and
  the disc is changed in its Disc Control menu. ClownMDEmu, which loads no playlist, runs the first disc alone.
- Multi-disc PlayStation games as one game with `--group-discs`, like GameCube's. DuckStation changes disc with
  Select+R3 (next) and Select+L3 (previous) on the pad; RetroArch's cores, in its Disc Control menu, and a save
  made from disc 1 alone is copied to the game's when it becomes one (and back).
- Multi-disc GameCube games as one game: `games list --long --group-discs` (and `ra hash`, `ra list`) gives the
  discs of a game as one item, a playlist `<name>.m3u` next to them that armcade writes when the game first runs or
  is copied; `games show` lists its `discs`. Dolphin gets the playlist and changes discs when the game asks. A
  `.m3u` the user wrote is used as it is. Without the flag nothing changes.

### Changed

- Azahar's first install lays the 3DS screens side by side (`screen_layout side`) unless one was chosen: both are
  large enough to read and touch on one panel, where Azahar's own hybrid layout adds a small copy of the top screen.

### Fixed

- Azahar's `screen_layout`, `region` and `graphics_api` take effect: they were written as plain numbers, which
  Azahar (Azahar RF at least) reads as its default; they are now written, and read, as the Qt variants it keeps.
- `self uninstall` also deletes the installer's `~/.local/bin/armcade` link, which it left pointing at nothing.

## [0.6.0] - 2026-12-19

### Added

- `ra hash`, `ra list`, `ra show`: GameCube and Wii RVZ images (Dolphin's format) are hashed as the ISO they hold,
  byte for byte as Dolphin reads them, so RetroAchievements finds them; they were `ra_unsupported`. Zstandard and
  uncompressed RVZs.
- Azahar RF builds, `azahar-rf` (stable) and `azahar-rf-rc` (release candidates): the Adreno-tuned 3DS fork with the
  DRM lease, as Armada Emulation installs it.

### Changed

- 3DS games run with Azahar RF (`azahar-rf`) by default: `run` installs it the first time. It keeps Azahar's settings
  and saves; `systems use n3ds azahar` goes back.

### Fixed

- `ra show`: a game with many achievements (Mario Kart Wii's 202) no longer fails with `download_failed`: answers
  were cut at 4 MiB, now 32 MiB, and one larger says so.

## [0.5.0] - 2026-12-18

### Added

- `ra hash <path>...`: the hash RetroAchievements knows each game by, as emulators compute it, offline, streamed as
  `games list` streams; a system or format it cannot identify is `ra_unsupported`, a dump that fails to hash
  `ra_unhashable`, and the scan goes on. Hashes are cached per game while its data file is unchanged; `games move`
  and `games remove` forget them.
- `ra list <path>... [--recursive]`: `ra hash`'s items, streamed, each with its RetroAchievements game and, signed
  in, the account's progress on it, read once per console (`allprogress`, cached 5 minutes); read-only, and network
  or account failures are item problems that keep the last-known data.
- `ra show <path>`: whether RetroAchievements has a game, by its dump's hash, with its achievement count and points,
  and, signed in, the player's progress, missable achievements still locked, the story (progression and win
  condition: how far from beaten, what is next) and each achievement; read-only on the account. A hash it does not
  know is `ra_dump_unknown`; a refused token or no network are problems that keep the last-known data, and only the
  path fails the command. The unlocks it fetches update the account's cached progress; `ra logout` removes it.

## [0.4.0] - 2026-12-15

### Added

- Flatpak builds of Dolphin, PPSSPP, melonDS, Azahar, Eden and DuckStation (`dolphin-flatpak`, ...): armcade finds the
  ones installed on the device, whoever installed them, and runs them with `flatpak run`, each with its own config in
  `~/.var/app/<app ID>`. It does not install, update or remove them. The melonDS and Azahar Flatpaks lack the DRM lease
  patch: on a dual-screen device the bottom screen stays on the top panel. As for any melonDS, armcade points the
  Flatpak's saves at its data folder, so saves written next to a ROM on the desktop are not used: copy them once.
- `wii_controller` for Dolphin, per emulator or per game: Wii Remote 1 on Steam's pad with a Nunchuk (`nunchuk`),
  alone (`remote`), with a relative pointer for aiming (`nunchuk_relative`, `remote_relative`), held sideways
  (`sideways`) or as a Classic Controller (`classic`). A game's layout is a Dolphin profile (`Armcade <Layout>`),
  written once, so adjusting it in Dolphin's Controllers window sticks. A game with its own layout sees no
  GameCube controller, which Mario Kart Wii took over the Classic one.
- Original Xbox games (`xbox`): an XISO, a whole disc (Redump) or a DVD CHD, recognised by the title ID and title
  of its `default.xbe`, run with RetroArch's hakuX-lr core. The core comes from its own project's releases, not the
  libretro buildbot, checked against the SHA-256 published with it; it installs and updates as any other
  (`emulators install retroarch --core hakux-lr`, `emulators update`). Not yet validated on a device.
- `emulators update`: each of a frontend's `cores` carries its own `error` when it could not be checked or
  updated, and the others go on.
- `render_scale` for hakuX-lr (`config set --emulator retroarch --core hakux-lr render_scale 3`): 1 to 4, the
  core's default 2.
- `language`, `region` (the video standard: NTSC-M, NTSC-J, PAL) and `aspect_ratio` (`auto`, `4:3`, `16:9`) for
  hakuX-lr.
- Xbox 360 games with Xenia Edge: disc images (`.iso`, Redump XGD2 and XGD3 or XISO), ZArchives (`.zar`) and
  extracted folders (`default.xex`), identified by their title ID. aarch64 runs armcade's own build of each upstream
  release, for ARMv8.2-A CPUs. Before the first game armcade makes a profile signed in on player 1, so saves work and
  no dialog asks for one. Settings: `render_scale`, `language`, `aspect_ratio` and `upscaler`, for Xenia or a game.
- `emulators open <name>`: opens an emulator with no game, on its own interface, for what armcade offers no setting
  for (a Wii Remote without its Nunchuk, per-game profiles). It runs in the environment its games run in, so it
  reads the same config, and is installed when missing; `run --last` gives it as `emulator:<name>`. A Qt interface is
  scaled for the screen (1.5 at 1080 lines), as Steam's session gives it no scale.

### Changed

- A system build no longer runs games before the build armcade installed of the same emulator, nor takes a system
  whose default is another emulator (a system RetroArch, PlayStation games from DuckStation).
- Another build armcade installed of a system's default program (`eden-nightly` alone, say) now runs its games,
  instead of the default being downloaded.
- `emulator_unmanaged` carries the build's `install` type, and its message no longer says the system installed it.
- `config … --game` with `--emulator` naming neither the build that runs the game nor its emulator is a usage
  error: a game's settings are in the config of the build that runs it.
- Setting a key an emulator's INI or TOML config already has changes its value only: the line keeps its spacing
  (`key = value`), its line ending and, in Xenia's config, the comment describing it.

### Fixed

- An emulator's INI or TOML config holding only a line break is no longer rewritten empty when armcade saves it
  unchanged.
- `config specs|get|set --game` with a game RetroArch runs through a core: RetroArch's settings for it (none per
  game yet; `setting_scope` for one), not `emulator_unsupported` ("RetroArch does not run xbox games"), which the
  plugin showed on every RetroArch game's settings.
- melonDS keeps the saves and savestates folders set in its config: `run` sets armcade's only while they are empty.
- DuckStation's BIOS is installed and looked for in its `[BIOS] SearchDirectory`, not always in its `bios` folder.
- Eden's firmware is installed and looked for in the NAND its config sets (`nand_directory`), not always the default.

## [0.3.0] - 2026-12-06

### Added

- `kind` (`game`, `update`, `dlc`) on `games list` items, `games show` and `games copy|move|remove` results, with
  `base`, the game's identity, for an update or DLC. Without `--long` it is what the name tells: a Switch title ID
  in brackets, else `game`.
- `games list --kind game,update,dlc` (default all): every file is an item of its own, updates and DLC with their
  `base` and `version` (from their content metadata, else a `[v65536]` in their name).
- `games list <path>...`: several paths, folders or files; a path that does not exist is an item `{path, reason:
  "missing"}` and the listing goes on.
- `games list --long` items carry `problems`, the file's own (`disc_key_missing`, `game_encrypted`; its system's
  are in `doctor`), and `own: true` for a game with its own emulator choice or settings.
- `games list --json` prints a progress line `{"type": "progress", "step": "scan", "item": "<folder>",
  "progress": 0}` at most every 250 ms while it walks, so a client can show where it is when no item comes.

### Changed

- `games list` streams: one JSON line per item, as soon as it is known, then `{"ok": true, "data": {"count": N}}`
  (or the error envelope if it fails midway); no more `data.games`. Files are read on every core
  (`ARMCADE_WORKERS` overrides it); items keep the walk's order, no longer sorted by title. Without `--json`, the
  table shows as it grows.
- `games show` takes one path again: the many-path form (`{games: […]}`) is gone; a library is read with
  `games list --long` and `doctor`.
- `games list` items carry no `extras` (`games show` keeps them) and `skipped` is gone: with `--all`, a file of no
  system is an item `{path, reason: "unknown"}`, last; an unreadable file is listed as `unreadable` even without
  `--all`. `no_base_game` is gone: an update or DLC is listed whether its game is there or not.

### Fixed

- `games list` no longer crawls through folders of many files that are not games (a Switch 2 or PS5 dump): a
  file's real path is looked up only when it is a symlink, and without `--all` a file whose name no system takes is
  left out by the walk, before any worker reads it.

## [0.2.0] - 2026-12-05

### Added

- `self update [--check] [--version <v>]`: armcade replaces itself with its newest release (or the one named), once
  the download matches the release's `SHA256SUMS`. `invalid_file` gains a `file` param for a file of armcade's
  release.

## [0.1.0] - 2026-12-05

### Added

- Classic consoles through RetroArch: NES, SNES, Game Boy (Color, Advance), N64, Virtual Boy, Mega Drive, Master
  System, Game Gear, SG-1000, Mega-CD, 32X, Dreamcast, PC Engine, Atari 2600, 7800 and Lynx, Neo Geo Pocket
  (Color) and WonderSwan (Color), recognised by content; `run` installs the core a game needs. PlayStation games
  can run on it too; DuckStation stays their default.
- RetroArch (`retroarch`, `retroarch-system`), with its menu assets, core info and shaders from the libretro
  buildbot, shared by its builds. Setting: `controller`.
- RetroArch's libretro cores, from the buildbot: `emulators list` gives the recommended ones, a system's best
  first, and the installed ones; `emulators install retroarch --core <c>` installs one, `emulators update` updates
  them.
- The core RetroArch runs a system's or a game's games with: `--core` on `systems use` and `games use`; a game without
  one takes its system's, else the system's first recommended core. `core` and `core_choice` in `games show`,
  `games use`, `systems list` and `systems use`.
- BIOS files for RetroArch's cores (`emulators files add retroarch psx_bios|segacd_bios_*|dc_bios <file>`), shared
  by every core; a core missing one it needs is `system_files_missing` with the core in its params.
- `emulators files list retroarch --core <c>`: the system files one core reads, required when it needs them.
- A core's own settings, a third dimension after the emulator and the system: `config … --emulator retroarch --core
  <c>`. SwanStation, Mupen64Plus-Next and Flycast take `render_scale` and `widescreen`, written to their options.
- RetroAchievements in RetroArch, and so with every core: `ra login` signs it in too.
- RetroAchievements in Dolphin: `ra login` signs it in too. Its AppImage cannot reach HTTPS hosts, so it talks to
  RetroAchievements over plain HTTP: the login token travels unencrypted.
- RetroAchievements in DuckStation: `ra login` signs it in too, with the token encrypted as DuckStation keeps it.
- Emulators the system installed (pacman, apt) are used as they are: each program has a `<name>-system` build
  (`dolphin-system`, `ppsspp-system`, …) that appears in `emulators list` (`"install": "system"`) while its
  program is in `PATH`. One runs its systems' games when nothing is chosen, instead of a download.
  `emulators list` and `show` say who installed each emulator in `install`.
- Nintendo DS games with melonDS (aarch64): `.nds` and zipped ROMs (a zip's directory is read even without
  `--long`, to list only zips of games); on dual-screen handhelds the bottom screen goes to the second panel, with
  touch. Settings: `controller`, `language`, `render_scale`, `renderer`, `screen_layout`.
- Nintendo 3DS games with Azahar (aarch64): `.3ds`, `.cci`, `.cxi`, `.app`, `.3dsx` and Azahar's compressed forms;
  on dual-screen handhelds the bottom screen goes to the second panel, with touch. Settings: `controller`,
  `render_scale` (3 on the first install unless you chose one), `region`, `async_shaders`, `graphics_api`,
  `screen_layout`. An encrypted dump is a problem (`game_encrypted`) in `games show` and stops `run`, instead of
  Azahar's dialog no pad can close.
- RPCS3 on x86_64: PS3 games run there too, with the builds RPCS3 publishes for it.
- `disc_key_missing`: an encrypted PS3 ISO without its disc key next to it is a problem in `games show` and stops
  `run`, instead of RPCS3 failing to read it.
- RPCS3 settings: `render_scale`, `aspect_ratio`, `language`, `region`, per game too, and `controller steam` (player
  1 on Steam's virtual pad through evdev, set on RPCS3's first install).
- `emulators files add rpcs3 firmware=PS3UPDAT.PUP` installs the PS3 firmware: armcade runs RPCS3 headless to do
  it, installing RPCS3 first when it is not.
- PS3 games with RPCS3 (aarch64): a disc dumped as a JB folder or an ISO, recognised by its `PARAM.SFO` and titled
  by it. A game can now be a folder: `games list` gives it as one game, by a marker file inside it, and `games
  copy|move|remove` handle it whole.
- `games copy`, `games move` and `games remove`: copy, move or delete a game with all its files into a folder the
  caller names, as jobs with progress; a half copy is never listed, and a cancelled one leaves nothing. A moved
  game keeps the emulator chosen for it. New error code `already_exists`.
- `games list --long` and `games show` give each game's `files` (a `.cue`'s tracks, a PlayStation game's `.sbi`),
  their `size` and the `systems` its name allows.
- `games show` reports `emulator_unsupported` when no emulator runs the game's system on the device, instead of no
  problems; it reads only the game, not its folder, unless its system has updates and DLC (Switch).
- `aspect_ratio` setting (`auto`, `4:3`, `16:9`, `stretch`) for Dolphin, ARMSX2 and DuckStation, per game too
  (except ARMSX2).
- `widescreen` setting (`on`, `off`): Dolphin's hack for a GameCube game, ARMSX2's patches, DuckStation's hack.
- Eden's `gpu_accuracy` setting (`low`, `medium`, `high`), per game too: some games need `high` to draw right.
- `emulators list` and `show` give an installed emulator's `icon`: the icon file its AppImage carries, so the plugin
  shows each emulator's own without bundling logos.
- `games show` takes several paths and gives one entry per path (`{games: […]}`), a path that cannot be shown as
  `{path, error}`: a whole library in one process.

### Changed

- `games list` lists by name and opens nothing: each file's `path`, `title` and the `systems` its name allows.
  `--long` (`-l`) recognises each one by content, as `games list` did; `--all` needs it. What runs a game
  (`emulator`, `emulator_choice`, `problems`) is only in `games show`.

### Fixed

- A setting changed in the emulator's own menu to a value armcade has none for (Dolphin's custom aspect ratio,
  DuckStation's automatic resolution) no longer reads as the default: `config get` and `specs` give it in `stored`,
  as the emulator holds it, with `value` "". PPSSPP's auto resolution and its UI-following language still read
  unset, as they are its defaults.
- PlayStation games start again: DuckStation's builds only run from their AppImage, so armcade keeps it instead of
  extracting it (`"run": "mounted"` in the catalog). A DuckStation installed before is installed again by the next
  `run`. Closing a game from Steam no longer makes it dump core: `run` keeps its mount until it has exited.
- `emulators update --check` asks every upstream at once and gives each 5 s: a forge that does not answer (Eden's,
  from the Odin) took over 100 s, holding the plugin's pages.
- Game paths are resolved through symlinks, so a game reached by a linked folder (`/run/media/SANDISK` on ArmadaOS)
  has one path: `games list` gives real paths, and `games use` keeps one choice per file. A choice made before
  through a link is no longer found: make it again.
