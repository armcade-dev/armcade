# Emulators, settings and system files

Armcade talks to every emulator through a shared vocabulary (settings, system file kinds) and a few small
interfaces. Each emulator adapter translates that vocabulary into its own config keys and launch arguments.

## Systems vs emulators

| Concern | Belongs to | Example |
|---|---|---|
| Recognise a game (extension, header, ID) | System | A `.rvz` with a game ID at offset `0x58` is GameCube/Wii, whatever the emulator |
| Recognise a system file | System | A PS2 BIOS is a PS2 BIOS for any PS2 emulator |
| Which system files are required, where they go | Emulator | ARMSX2 needs a BIOS; Dolphin needs none |
| Config keys, launch arguments | Emulator | ARMSX2: `upscale_multiplier`, `-nogui -batch` |

Adding a second emulator for a system means a new adapter, not new knowledge about BIOS or game files.

### Classic systems

Consoles libretro cores run through [RetroArch](#retroarch) (`internal/systems`, `classic()`), tried after the others:
their discs share extensions with the PlayStations', which keep them first. A ROM comes plain or as the only file of a
zip or 7z, of which only the header is decompressed. A 7z must be LZMA, LZMA2 or uncompressed, as RetroArch opens no
other (tried on the Retroid Pocket Nova: PPMd, BZip2 and Deflate fail to load). No title is read from a ROM: the ones in
headers are truncated and uppercase, so the file name gives it. A file with the extension that fails the check is not a
game: a `.bin` is one only with a Mega Drive header, so a CD's track or another console's ROM named so is none.

| System | Files | Recognised by | Identity |
|---|---|---|---|
| `nes` | `.nes` `.unf` `.unif` `.fds` | Magic: iNES `NES\x1A`, `UNIF`, a disk's `FDS\x1A` or `\x01*NINTENDO-HVC*` | — |
| `snes` | `.sfc` `.smc` | Extension, 32 KiB or more: no magic, and the header's checksum is wrong in hacks that run | — |
| `gb`, `gbc` | `.gb` `.gbc` | Header checksum (`0x14D`). `gbc` when the CGB flag (`0x143`) is `0xC0`, Color only, or the file is a `.gbc` | — |
| `gba` | `.gba` | Fixed byte `0x96` at `0xB2` and the header's complement check (`0xBD`) | Game code: `gba:AMKE` |
| `n64` | `.z64` `.n64` `.v64` | First four bytes, in any of the three byte orders, whatever the extension | Game code at `0x3B`: `n64:NSME` |
| `virtualboy` | `.vb` | Extension | — |
| `megadrive` | `.md` `.gen` `.smd` `.bin` | `SEGA` in the header at `0x100`, also in a Super Magic Drive's interleaved dump | Product code and revision: `megadrive:T-50396-00` |
| `sega32x` | `.32x` `.bin` | `SEGA 32X` there | As `megadrive`: `sega32x:MK-84506-00` |
| `mastersystem`, `gamegear` | `.sms` `.gg` | Extension, as many dumps have no header; a `TMR SEGA` one (`0x7FF0`, `0x3FF0`, `0x1FF0`) says which by its region (3, 4: Master System; 5 to 7: Game Gear) | — |
| `sg-1000` | `.sg` | Extension | — |
| `pcengine` | `.pce` | Extension | — |
| `atari2600` | `.a26` | Extension | — |
| `atari7800` | `.a78` | `ATARI7800` at offset 1 | — |
| `atarilynx` | `.lnx` | Magic `LYNX` | — |
| `ngp`, `ngpc` | `.ngp` `.ngc` `.ngpc` | SNK's licence text at 0; `ngpc` when the colour flag (`0x23`) is `0x10`, whatever the extension | — |
| `wonderswan`, `wonderswancolor` | `.ws`, `.wsc` | Extension: the header is the ROM's last bytes, not read from an archive | — |
| `segacd` | `.chd` `.cue` `.iso` | `SEGADISCSYSTEM` at the start of the data track. Parts: a `.cue`'s tracks | — |
| `saturn` | `.chd` `.cue` | `SEGA SEGASATURN ` at the start of the data track. Parts: a `.cue`'s tracks. No `.iso`: it holds the data track alone, without the music, and Beetle Saturn loads none | Product number of that first sector: `saturn:T-12705H` |
| `dreamcast` | `.gdi` `.cue` `.chd` `.cdi` | `.gdi`: a sheet (a count, then a line a track), its track files the parts. `.cue`: its third file, the GD-ROM's data track, starts with `SEGA SEGAKATANA `. `.chd`: GD-ROM metadata (`CHGD`), which a CD's CHD lacks. `.cdi`: extension | Product number of the boot sector, from a `.gdi` or `.cue`: `dreamcast:MK-51058`; none from a `.chd` or `.cdi` |
| `xbox` | `.iso` `.chd` | An XDVDFS image (`MICROSOFT*XBOX*MEDIA`) whose root holds `default.xbe`: an XISO, the game partition alone; a whole disc (Redump), where it starts at `0x18300000`; a DVD CHD of either. An Xbox 360 disc starts `default.xex` | Title ID of the XBE's certificate, in hexadecimal: `xbox:4D530004`, none for homebrew without one (`00000000`, `FFFFFFFF`); the title is the certificate's |

The discs share `.chd`, `.cue` and `.iso` with the PlayStations, which are tried first and take only a disc whose
file system says `PLAYSTATION` or `PSP GAME`; a GD-ROM CHD is not one `chd.Open` reads, so only `dreamcast` takes it.
An Xbox disc is read as XDVDFS, which no other console's is.

## Emulators are builds

What the user picks is one name, an emulator: a **build** of a program (`eden`, `eden-gcc`, `eden-nightly`,
`eden-nightly-gcc`, later `dolphin` and `dolphin-dev`). One decision, never a program plus a channel. Each build is
a catalog entry naming the **adapter** that runs it, the Go code of its program:

| Belongs to the build (what is picked) | Belongs to the adapter (what its builds share; a Flatpak build has its own config and data, below) |
|---|---|
| Install, update, remove; its one version on disk | Config files, per-game files, saves |
| Where releases come from, per arch; `update` follows only that source, so it never moves to another channel | System files and where they go |
| What `games use` and `systems use` choose | Launch command, settings it takes, systems it runs |

So a new build (a nightly, another compiler) is catalog data; only a new program needs an adapter. `config` and
`emulators files` take a build or an adapter name and answer for the adapter (`"emulator": "eden"`): setting the
language of `eden-nightly` sets Eden's, as every Eden build reads the same `qt-config.ini`. A Flatpak build is the
exception: it has its own config (below), and `--emulator <build ID>` answers for that installation.

### Emulators installed outside armcade

An emulator the distribution installed (pacman, apt) or the user installed as a Flatpak is a build too, with the
adapter of its program: `dolphin-system` and `dolphin-flatpak` beside `dolphin` and `dolphin-dev`. Armcade says how a
build is installed, not who installed it: it finds the deploy, whatever tool made it. Its catalog entry names no
releases, only how to find it:

```json
"dolphin-system": {
  "adapter": "dolphin",
  "name": "Dolphin (system)",
  "install": {"type": "system", "commands": ["dolphin-emu"]}
},
"dolphin-flatpak": {
  "adapter": "dolphin",
  "name": "Dolphin (Flatpak)",
  "install": {"type": "flatpak", "app_id": "org.DolphinEmu.dolphin-emu"}
}
```

| Piece | System | Flatpak |
|---|---|---|
| Exists | Only while one of its `commands` is in `PATH` (the first found runs) | Only while `flatpak` is in `PATH`, a home folder is known and its app ID is deployed for the device's arch, in the user's installation (`~/.local/share/flatpak`) or else the system's (`/var/lib/flatpak`) |
| Not found | Not a build at all: not listed, and a choice naming it is skipped like any choice of a gone emulator | The same |
| Listed | `"install": "system"`, `installed: true`, version `system`, dated as its program: the package manager knows the real one | `"install": "flatpak"`, `installed: true`; version the first `<release>` of its metainfo, else the first 12 characters of the deployed commit; dated as that commit was installed; its icon the one it exports to the desktop, scalable, else the largest |
| Config, system files | The adapter's, so unchanged: a system Dolphin reads the same `~/.config/dolphin-emu` as its AppImage | Its own, in `~/.var/app/<app ID>/config` and `data` (see below) |
| Which | Every program has one. Tried with the packages of Dolphin, PPSSPP and Azahar; the others' commands are the names their builds install, not yet tried. A DuckStation in `PATH` is someone's own build (official AppImages refuse to start from elsewhere): it is `exec`ed like any other, not mounted | Dolphin, PPSSPP, melonDS, Azahar, Eden and DuckStation: the programs with a Flathub build for aarch64 that armcade runs |

Neither is managed: install, update and remove are the package manager's or Flatpak's, and fail with
`emulator_unmanaged` (its `install` param says which); `emulators update` with no name leaves them out. The builds
armcade installs stay installable beside them. Armcade does not install Flatpaks (`docs/roadmap.md`, section 6).

Both are defaults only where armcade installed no build of their program: they are there already, nothing is
downloaded. Installing armcade's build (`emulators install dolphin`) makes that one run their systems' games from
then on.

Each build keeps its config and data where it reads them, its `Home`: the builds armcade or the system installed
share `~/.config` and `~/.local/share`; a Flatpak has its own, `~/.var/app/<app ID>/config` and `data`, where its
sandbox points `XDG_CONFIG_HOME` and `XDG_DATA_HOME` (off `$HOME`: without a home folder no Flatpak is found). As on
the desktop, two installations are two emulators and armcade does not sync them: settings, system files and the
first-run setup go to the build in use (the one that runs; `--emulator <build>` names one, the program's name its
active build), the RetroAchievements account to every one.

First run: a build armcade installs gets `controller steam` and its adapter's defaults on its first install. One
installed outside is never installed by armcade, so `run` sets them before its first run and leaves a marker: a
controller unset afterwards stays unset. The system build's is `emulators/<name>/adopted`; a Flatpak's is
`.armcade-adopted` in its own config, so one removed with its data and installed again is set up again.

A Flatpak runs as `flatpak run --system|--user --arch=<arch> --branch=<branch> <app ID>`, the deploy found. A game
run gives it the game's folder, read-only, as armcade treats the collection (`--filesystem=<folder>:ro`); opening
its interface or a BIOS gives it nothing. The caller's environment reaches the sandbox, but for the XDG folders,
which the sandbox points into the app's Home whatever it is given.

The melonDS and Azahar Flatpaks lack the DRM lease patch of armcade's builds: on a dual-screen device the bottom
screen stays on the top panel. Known, not fixed.

A distribution's or Flathub's version may be older or newer than the config keys the adapter writes: the same risk as
an upstream changing its config format, more likely here.

What runs a game, the first that applies (`games show` says which in `emulator_choice`: `game`, `system` or
`default`):

1. Its own choice (`games use <path> <emulator>`), else its system's (`systems use <system> <emulator>`). A choice
   whose emulator is gone or not built for the device is skipped.
2. With a catalog default for the system on the device's arch: the active build of the default's program, else the
   default itself, downloaded. A frontend never takes a system whose default is another program's: RetroArch,
   whoever installed it, does not take PlayStation games from DuckStation.
3. Without one (`nds`, `n3ds` on x86_64): a build armcade installed that runs it, by ID; else one installed
   outside armcade, the system's before a Flatpak, by ID; else the first available build that runs it, downloaded.

Only an emulator that reads the game's file format counts, at every step: a system whose emulators differ in the
containers they read (the Switch family) gives each file its `Format`, an adapter declares the ones it reads
(`FormatReader`; none declared: all), and a choice or default that does not read the file is passed over. So a
Switch `.nup` goes to Banana Native while Eden stays the system's default, and a file in a format no emulator on the
device reads is `format_unsupported`. A system's choice must read every format its default reads (`systems use`
refuses it otherwise, and one kept from before is ignored): it stands for the whole system, as `run --bios` and
`systems list` take it.

An emulator that knows it does not run a game (`GameSupporter`: Banana Native and Peanuts Native, once installed, by
the hosts their build has) is passed over the same way, as its system's choice or default, and `unsupported_by` names
it: the game goes to the default among those that run it. Not when it is the game's own choice, or when nothing else
runs the game: then it is `game_unsupported`. Nor for a version it does not run (`game_version_unsupported`), which
another update fixes. An emulator that could only tell once installed is not downloaded to ask it. The others say
nothing of the games they run, so nothing is passed over for a game that fails in them. It is asked at each run: a
game moves to another emulator, where its saves are not, when an update of a build adds or drops it. And what takes
the game over may itself have to be installed.

A program's active build: one armcade installed (a catalog default first, then by ID), else its system build, else
its Flatpak. Installing armcade's build makes it the active one from then on; what was installed outside armcade
runs only until then, nothing downloaded.

## Interfaces

Sketch; each interface is created with the first adapter that needs it.

```go
// internal/systems — one per system
type System interface {
	ID() ID                                   // "ps2", "gc", "wii", "switch"
	Match(path string) (GameFile, error) // ErrNoMatch when the file is not a game of this system
}

// internal/emulators — one per emulator
type Emulator interface {
	ID() string
	Systems() []systems.ID
	Build(idx Index, dev device.Info) (Build, error) // picks the build for this device (arch, page size)
}

type Configurable interface {
	Settings() []config.Setting                                             // what it takes, see Settings
	ReadSettings(userConfig, game string) (map[string]string, error)        // from its config, in armcade's values
	ApplySettings(userConfig, game string, values map[string]string) error // only the keys given; "" resets one
}

type Launcher interface {
	Command(r LaunchRequest) (Command, error) // args + extra env; pure, no writes
}

type SystemFilesUser interface { // not implemented by emulators without system files (Dolphin)
	SystemFiles() []SystemFile                                       // key, required, help
	InstalledSystemFiles(home Home) (map[string]string, error) // key → where it reads it
	InstallSystemFile(home Home, key, path string) error       // copies; a firmware may be a zip
}

type Preparer interface { // run calls it before each game: keys that keep the emulator's dialogs off the game
	Prepare(home Home) error // writes only what changed; Dolphin needs none (one-run -C overrides instead)
}

type GameDirs interface { // emulators open --games-dir: the library's folders in the emulator's game list
	AddGameDirs(home Home, dirs []string) error // after the user's, each once; never removes one
}

type ApplyRequest struct {
	Values  setting.Values           // effective values: device < emulator
	PerGame map[string]setting.Values // by game path; overrides written to the emulator's per-game files
	Account *retroachievements.Account
	Device  device.Info
}
```

Game lists (`GameDirs`), each key as the emulator reads it; subfolders are scanned where that is a choice per
folder:

| Emulator | Where |
|---|---|
| Dolphin | `Dolphin.ini [General] ISOPath<n>` and `ISOPaths`, their count; `RecursiveISOPaths`, for every folder, stays the user's |
| ARMSX2, PCSX2, DuckStation | `[GameList] RecursivePaths`, the key repeated per folder |
| Eden, Azahar | `qt-config.ini [UI] Paths\gamedirs\<n>\path` and `deep_scan` (with `deep_scan\default=false`: a stale `true` left past the list's size would win), and `Paths\gamedirs\size`. A list read empty gets the emulator's own entries first (Eden's `SDMC`, `UserNAND`, `SysNAND`; Azahar's `INSTALLED`, `SYSTEM`), which it adds only to an empty one |
| PPSSPP | `ppsspp.ini [PinnedPaths] Path<n>`, past the highest: the folders its game browser pins |

melonDS and Xenia keep no game list, RPCS3 lists the games it booted (`games.yml`), RetroArch builds playlists.

Armcade keeps no record of the folders it added: one the user removes in the emulator comes back on the next
`emulators open --games-dir`. Writing the list is best-effort: a config that cannot be written leaves it as it was,
and the emulator opens all the same.

The core checks optional interfaces with type assertions. RetroArch (one binary, many cores) would be modelled as
one emulator per core sharing a source; not designed yet.

## Settings

Every setting belongs to one emulator: armcade has no global layer, so each emulator is configured on its own and
a value means exactly what that emulator takes, with no translation between emulators. Armcade **stores no
settings**: `config set` translates the value and writes it into the emulator's own config, and `config get` reads
it back from there. That file is the only record, so a change made in the emulator's own UI shows as it is.

```text
device defaults (proposed by Armcade for the hardware: language from the system)
  < emulator (config --emulator dolphin)
    < system (--system wii) or, in a frontend, core (--core snes9x)
      < game (--game <path>)
```

A setting's `scopes` are the levels its emulator reads it at, no more and no less: armcade adds no level an emulator
lacks. The narrowest level that sets it applies, and `from` says which one that is. Unset at a level, the next wider
one's value applies again.

Keys come from a small **vocabulary** (`internal/config`): concepts several emulators share, so the plugin shows
`render_scale` or `language` alike everywhere. Each emulator **declares** what it takes (`Configurable.Settings`):
the vocabulary keys it supports, narrowed to its own values, default and native key, one entry per system that holds
its own (Dolphin's GameCube and Wii languages); and keys only it has, unprefixed. `internal/settings`
joins both:

```go
type Setting struct { // config.Setting
	Spec                       // Key, Kind (dir, enum, preset), Scopes, Options, Default, Help
	Systems []systems.ID       // empty: all of the emulator's systems
	Cores   []string           // the frontend's cores that have it; empty: the frontend's own, for any core
	Native  string             // for people: "qt-config.ini [System] language_index"
}
```

`config specs --emulator <e>` lists them; a value is validated against the emulator's own values, exactly. A key
the emulator takes at another level is `setting_scope`; a vocabulary key it lacks, `setting_unsupported`; a key no
one has, `not_found`. A `preset`'s values are files the emulator has installed, not armcade's to know: the adapter lists
them (`PresetLister`), for `config set` to check and [`config options`](cli.md#config-options) to print.

| Setting | Levels |
|---|---|
| `updates.dir`, `controller`, `vsync`; Azahar's `graphics_api`; melonDS's `renderer`, `screen_layout` (and all its settings: it has no per-game config) | Emulator |
| `language`, `region`, `render_scale`, `async_shaders`, `aspect_ratio`, `console_mode`; Eden's `cpu_backend`, `gpu_accuracy`; Dolphin's `precompile_shaders`; Azahar's `screen_layout`; Xenia Edge's and Xendroid+'s `upscaler`, `antialiasing`, `anisotropic_filtering`, `accurate_rounding`; `widescreen`; Peanuts Native's `console_mode`, `fps_limit`, `fix_flashing` | Emulator, game |
| Xendroid+'s `frame_rate` | Game, of those it has a patch of |
| Dolphin's `language` and `wii_controller`; Banana Native's `console_mode`, `fps_limit` | System, game: what the emulator keeps per system |
| RetroArch's `video_shader`, `aspect_ratio`, `integer_scale`, `smoothing`, `menu_language` | Emulator, core, game |
| RetroArch's core options: `render_scale`, `widescreen`, `geometry_correction`, `color_correction`, `reduce_flicker`, `gb_colorization`; hakuX-lr's `language`, `region`, `screen_format` | Core, game |

A build's first install (`emulators install`, or `run` installing a missing one) sets `controller steam`: games
Steam launches see only its virtual pad, so they are playable before any settings screen. Later installs and updates
leave it alone; another build of the same program (`eden-nightly` after `eden`) sets it again. An adapter may also
bring defaults of armcade's choosing (`InstallDefaulter`): Azahar gets `render_scale 3`, sharp and smooth on the
Retroid Pocket Duo, and `screen_layout side`, both screens large enough to read and touch on one panel (its own
hybrid adds a small copy of the top screen). Eden, Azahar and PPSSPP get [`vsync off`](#vsync). They are set unless
the user chose a value: a key the emulator's config holds at its default (Azahar writes every key, `\default=true`,
on start) is not a choice. `vsync` alone is set only while the config lacks its key: one turned back on is saved as
the emulator's default.

`emulators open <name>` opens a build with no game, for what has no setting here: its executable alone
(`OpenCommand`; RetroArch on armcade's config files, Xenia on its storage root, Dolphin told its usage statistics
were asked about), in its games' environment, after the same `Prepare`. A Qt interface gets `QT_SCALE_FACTOR`
from the screen (its short side over 720 lines, in quarters: 1.5 at 1080): Steam's session gives it no scale, and
on a handheld it is too small to read or touch. What the user changes there stays, but for the keys armcade
writes: a setting's when it is set, a `Preparer`'s before each run, `controller`'s on a first install.

The RetroAchievements account and `hardcore` (later) are the user's, not an emulator's: `ra login` writes them into
every emulator that supports them.

Rules:

- No raw emulator keys yet; when they come (`eden:Section/key`), one clashing with a key armcade writes is refused.
- Values are armcade's own vocabulary, mapped by each adapter: `language` is a BCP 47 tag (`ja`, `en-US`, `es-ES`,
  `es-419`, `zh-CN`, …), `region` a name (`japan`, `usa`, `europe`, …), `render_scale` a multiple of the console's
  resolution (`0.25`–`12`): each emulator offers its own (Eden 0.25–1.5 and 2–8 whole, Dolphin 1–12 whole, PPSSPP
  1–10 whole, DuckStation, melonDS and Azahar 1–16 whole, ARMSX2
  quarter steps to 3, 3.5, then whole to 8, PCSX2 1–12 whole, Xenia Edge and Xendroid+ 1–3 whole) and maps each to
  what it stores.
  `aspect_ratio` is `auto` (the game's own), `4:3`, `16:9` or `stretch` (the screen's): Dolphin, ARMSX2, PCSX2 and
  DuckStation; Xenia Edge and Xendroid+
  `4:3` and `16:9` only, the console's own switch; not Eden nor PPSSPP, whose consoles are 16:9 already.
  `widescreen` (`on`, `off`) draws a 4:3 game in 16:9 through each emulator's own hack or patches: Dolphin, ARMSX2,
  PCSX2, DuckStation. With `aspect_ratio` `16:9` (or ARMSX2's and PCSX2's `auto`), the picture fills the screen; some
  games glitch at
  the edges.
  `unset` resets the emulator's key to its default (Eden: the key and its `\default` companion are removed).
- Settings are written **when they are set**, never at launch; a new emulator version keeps them, as they live in
  its config.
- Per-game overrides go into the emulator's own per-game files, named after the game's identity, read from its content
  (ARMSX2 and PCSX2 `gamesettings/<serial>_<ELF CRC>.ini`, Dolphin `GameSettings/<ID>.ini`, Eden `custom/<title ID>.ini`
  and Azahar `custom/<program ID>.ini` with `key\use_global=false`, Xenia Edge and Xendroid+
  `config/<title ID>.config.toml`): the emulator's config stays as it is and starting the emulator by hand respects
  them. A game armcade cannot identify has none (`game_unidentified`), but on RetroArch, which names them after the
  game's file. A setting the emulator cannot store per game is passed as a launch argument when the emulator allows it
  (Dolphin `-C`); otherwise it is not offered per game.
- A game's value says where it comes from (`from`: `game`, its own; `emulator`, the emulator's it runs with).
  `unset --game` removes the override, so the emulator's value applies again (Eden: the key and its companions; the
  file stays, as Eden writes it too).
- A game known to need another value than its emulator's has it as its default (`GameDefaulter`): passed on the command
  line, never written, and shown as the game's (`from: game`). It wins over the emulator's value, and the user's own for
  the game wins over it.
- INI editing preserves unmanaged keys, comments and order.
- Armcade assumes the emulator is closed when it writes; an emulator rewriting its config on exit would undo it.

#### VSync

gamescope shows whole frames, so an emulator that waits for the screen adds input lag, and needs it only when it takes
its pace from the screen, as RetroArch does. `vsync` is the emulator's alone: it is about how frames reach the screen,
not about a game.

| Emulator | Key | Its default | First install |
|---|---|---|---|
| Eden | `[Renderer] use_vsync`: `off` Immediate (0), `on` Fifo (2) | `on` | `off` |
| Azahar | `[Renderer] use_vsync` | `on` | `off` |
| PPSSPP | `[Graphics] VerticalSync` | `on` | `off` |
| RetroArch | `video_vsync` | `on` | as it is: it adjusts the audio to the screen's pace, which it has from VSync |
| Dolphin | `GFX.ini [Hardware] VSync` | `off` | as it is |
| DuckStation | `[Display] VSync` | `off` | as it is |
| PCSX2, ARMSX2 | `[EmuCore/GS] VsyncEnable` | `off` | as it is |
| melonDS | `[Screen] VSync` | `off` | as it is |
| RPCS3 | `Video: VSync Mode`: `Full`, `Disabled` | `off` | as it is |

RetroArch without it paces unevenly: on the Retroid Nova (Super Mario World, Snes9x, 60 fps on a 120 Hz screen, 35 s,
twice each) every frame came 16–18 ms after the last with VSync; without it, over a quarter took more than 25 ms.

A PPSSPP game with a settings file of its own keeps the VSync it last ran with (see [PPSSPP](#ppsspp-psp)). Not
offered: Xenia Edge and Xendroid+, which already present without waiting where the driver can, and Banana
Native, which always waits (`FIFO`, with no option).

## System files (BIOS, keys, firmware)

Armcade never downloads them. The user picks the files they dumped from their own console (in the plugin, a file
browser, one per file the emulator reads) and armcade **installs copies** where the emulator reads them:
`armcade emulators files add <e> <key>=<path>...`.
Copies keep working when the originals move or their card is out; the user's originals are never modified.

| Emulator | Keys | Installed into | Required |
|---|---|---|---|
| ARMSX2, PCSX2 | `bios`: PS2 BIOS (`SCPH-*.BIN`, 4 MB; `.NVM`/`.MEC` if present) | Its `bios` folder + `[Filenames] BIOS` | Yes |
| Azahar | — (decrypted games need no keys) | — | No |
| Dolphin | — (GameCube IPL optional) | — | No |
| Eden | `prod_keys`, `firmware` (folder of `.nca` or zip), `title_keys` | `~/.local/share/eden/keys/`; its NAND's `system/Contents/registered/` (`[Data%20Storage] nand_directory`, `~/.local/share/eden/nand/` by default) | All but `title_keys`; keys must match or be newer than firmware |
| PPSSPP | — (HLE: no PSP firmware) | — | No |
| melonDS | — (FreeBIOS and generated firmware; DS BIOS and firmware dumps not taken yet) | — | No |
| DuckStation | `bios`: PlayStation BIOS (`SCPH-*.bin`, 512 KB), one per region the games need | Its `[BIOS] SearchDirectory` (`~/.local/share/duckstation/bios/` by default, a Flatpak's in its config folder), next to the others: DuckStation picks one per game's region | Yes |

1. **Keyed by the user**, never guessed: each emulator declares the files it reads (`emulators files list <e>`:
   key, required, what it accepts) and the user says which path is which. A key the emulator does not read is
   `system_file_unknown`; a path that cannot be what its key says (a folder as `prod_keys`, a firmware without NCAs)
   is `invalid_file`. NCA names carry no version, so armcade does not
   compare the firmware's with the keys'.
2. **Install** through the emulator (`SystemFilesUser`), replacing what it had under that key. Eden: the keys
   are copied as `keys/prod.keys` and `keys/title.keys`; the firmware's NCAs (from a folder, or extracted from a zip:
   flat, by base name, at most 4 GiB) replace `nand/system/Contents/registered/`, built aside and swapped in, so a
   failed install leaves the old firmware.
3. **Check** what the emulator has in its own folders, which is what it reads (`emulators files list <e>`,
   `emulators list`, `games list`, before each `run`) → `system_files_missing`. Requirements
   can depend on the game (a DSi BIOS only for DSi games).

Never logged, never uploaded.

## Game updates and DLC

Armcade never installs them into an emulator's NAND. The user keeps them in one folder (`armcade config set
--emulator <e> updates.dir <dir>`) and each emulator is pointed at it when the setting changes, or has them linked
from it where it reads them from its own storage only:

| Emulator | How |
|---|---|
| Eden | `[UI] Paths\external_content_dirs` in `qt-config.ini`, as its only entry (Armcade owns the list). Eden scans it, subfolders included, when it boots a game (validated with updates on x86_64) |
| PPSSPP | DLC only. PPSSPP reads it from its memory stick alone, `PSP/GAME/<ID>/`, so the folder is kept in `ppsspp.ini` under `[Armcade] UpdatesDir` (PPSSPP keeps a section it does not know) and each DLC folder in it, subfolders included, is linked into `PSP/GAME` under the name the game opens it by (its own when it starts with an ID and has no space, else its game's ID): when the setting changes, and before each run, as Eden scans its folder at boot. A name `PSP/GAME` holds already (a DLC copied there by hand) is left alone. Validated on the Thor with Rock Band Unplugged's 57 songs |
| Azahar | Installed titles: Azahar reads an update or DLC only from its SD card, `title/<high>/<low>/`, and boots no CIA, so `games copy` unpacks a CIA into the folder Azahar would install it as. The folder is kept in `qt-config.ini` under `[Armcade] UpdatesDir` (QSettings writes back a section it does not know) and each title in it, subfolders included, is linked as `title/0004000e/<low>` (update) or `title/0004008c/<low>` (DLC), the newest version of each: when the setting changes, and before each run. A title Azahar installed itself (a folder, not a link) is left alone and stays the one it reads. Validated on the AYN Thor (Azahar RF) with Pokémon Sun's and Moon's v2.4.0 updates, byte for byte what Azahar installs |

The setting is per config, as each build reads its own: Eden's, PPSSPP's or Azahar's AppImage builds share it with the
system's (`azahar` and `azahar-rf` one config, one SD card), while a Flatpak build has its own (`eden-flatpak`,
`ppsspp-flatpak`, `azahar-flatpak`), set apart.

Before a run, links are best effort: where none can be made (an emulator's storage on exFAT), the game starts without
its updates and DLC, and only `config set updates.dir` fails. Azahar follows a link when it uninstalls an update or
DLC from its own menu, which empties that title in `updates.dir`.

`games show` gives as `extras` the updates and DLC next to their game and in the `updates.dir` of its system's
emulators, where the plugin copies them, so `games remove --extras` leaves none behind. A game run by an emulator
without `updates.dir` (Banana Native) has them too: they take room all the same.

## Sources and versions

Armcade stores no list of versions: they are read from each emulator's own releases when installing. The
**catalog** (`internal/catalog/catalog.json`, embedded in the binary) lists the emulators: the adapter of each, how
it gets on the device (`install`: today always `"type": "appimage"`, with its **origins**, where its releases are
published, and the file of each `arch` in them), and the default emulator of each system per `arch`. An emulator is
available on the device when an origin has a file for its `arch`. Most have one origin; RPCS3 publishes each `arch`
in its own repository, so it has two.

```json
"emulators": {
  "eden-nightly-gcc": {
    "adapter": "eden",
    "name": "Eden nightly (GCC)",
    "install": {"type": "appimage", "origins": [
      {"type": "forgejo", "url": "https://git.eden-emu.dev", "repo": "eden-ci/nightly", "files": {
        "aarch64": "^Eden-Linux-[0-9a-f]+-aarch64-gcc-standard\\.AppImage$",
        "x86_64": "^Eden-Linux-[0-9a-f]+-amd64-gcc-standard\\.AppImage$"
      }}
    ]}
  }
},
"defaults": {"switch": {"aarch64": "eden", "x86_64": "eden"}}
```

Builds are never removed from the catalog, only added: an installed one must keep finding its adapter. An entry whose
adapter this armcade lacks is ignored, and so are an `install` and an origin of a type it cannot read, so a newer
remote catalog stays readable.

| Piece | How |
|---|---|
| Install | `emulators install <name>` asks the origin publishing the device's `arch` for its latest release, or the one tagged `--version <tag>` where versions are tags, picks the file for that `arch` (from the release's files, or the links in its notes when it has none, as Eden's nightlies), downloads it from upstream, checks it is an ELF for that `arch`, extracts it (`--appimage-extract`, offered by both the type 2 runtime and uruntime) and installs its files as `emulators/<name>/<name>-<version>-<arch>/`. When that version is still installed, it becomes current again without a download |
| Extracted, not mounted | Steam's "Exit game" sends SIGTERM to every process of the game, the AppImage's FUSE server too: it unmounts while the emulator is still exiting, which then crashes with SIGBUS on a page it had not read yet. Run from extracted files, nothing can vanish. A version an older armcade installed as an AppImage is extracted the first time `run` needs it |
| Mounted, for a build that demands it | An entry whose `install` has `"run": "mounted"` keeps its AppImage (`emulators/<name>/<name>-<version>-<arch>.AppImage`) and runs that file, for a build that only starts from its AppImage: DuckStation's official ones check `APPIMAGE` and a FUSE mount, and show an empty "Process Startup Failed" otherwise. It is the exception, and `run` handles the exit above for it: it starts the AppImage with SIGINT and SIGTERM ignored (Steam sends one, then the other a second later) and stays as its parent instead of `exec`ing it. The FUSE process inherits that and outlives Steam's signals; the emulator sets its own handlers and exits as asked; `run` then sends SIGHUP to what still runs the AppImage's file, which unmounts, and exits with the emulator's status (validated with DuckStation on the Odin: no core dump, nothing left mounted). Such a build shows no icon (`current.icon`), which is read from extracted files. One installed extracted before reads as not installed, and `run` installs it again |
| One version per build | Extracted, a version takes 200–300 MB, so a build keeps only one: `install` and `update` replace it, and every game of the build runs it. A game or system picks a build (`eden`, `eden-nightly`), never a version. An older armcade kept older versions and per-game ones: `run` deletes them, keeping the installed one |
| Origins | One `upstream.Releases` implementation per `type`. `forgejo` (Eden): the latest release, no draft, no prerelease. `dolphin`: its update service, the latest build of a `track`. `github` (ARMSX2, PCSX2, PPSSPP, DuckStation, RPCS3, melonDS, Azahar, RetroArch): the newest release whose tag matches `tags`, as stable releases, nightlies and other platforms share one repository, or GitHub's latest without `tags`, for a repository listing its releases out of date order. A github build's version comes from (`version_from`) its `tag`; its release's `name`, when the tag names none (RPCS3's `build-<commit>` is `0.0.44-20683`); or when it was `published`, for a tag moved to each new build (DuckStation's `latest`: `20261126.0140`; melonDS's `drm-leasing`, a prerelease, which a `tags` match accepts; Azahar's `drm-leasing`; Azahar RF's commit tags, rebuilt in place). GitHub lists a page's releases out of date order at times (Azahar RF's RCs), and some projects publish them so (PCSX2's nightlies, a stable point release between nightlies of the next series): of the first page with a match, a build versioned by its tag takes the highest tag, its numbers compared in turn, and another the one published last. Only a tag (forgejo, github by tag) can be installed at an older `--version`; the others offer their newest build only. `url` defaults to GitHub's API and Dolphin's site. Rate limits are no issue: one API call per install, and one per `emulators update` for each installed core of its own origin, `--check` included. A `tags` pattern with a group named `version` versions a build by what it captures of the tag (hakuX-lr's `linux-v0.39.1` is `0.39.1`) and offers the newest only. RetroArch's cores come from the libretro buildbot: its `nightly/linux/<arch>/latest/.index-extended` lists every core's zip with its date, the core's version; it keeps only the newest. A core with an `origin` of its own comes from that instead, read as a build's |
| Integrity | HTTPS from upstream plus the ELF check. Eden publishes no checksums; its `.zsync` files carry a SHA-1 that could be checked later |
| Remote catalog | Read through `catalog.Source`. Serving the same JSON from `armcade.dev` (ETag, last copy cached) replaces `catalog.Embedded` without touching callers, so a new emulator or a renamed asset needs no CLI release. `schema_version` guards format changes; unknown fields are ignored |
| Offline | Only installing reads the network; every command reads the catalog, which is local (embedded; a remote one is cached) |

| Need | Design |
|---|---|
| Channel | One emulator per channel and compiler (`eden`, `eden-gcc`, `eden-nightly`, `eden-nightly-gcc`), each with its own source; there is no channel setting |
| Specific version | `emulators install <name> --version <tag>` |
| Rollback | `emulators install <name> --version <tag>` installs the older release in place of the current one. The version lives in `emulators/<name>/<name>-<version>-<arch>/`, pointed at by a `current-<arch>` link. `emulators remove <name>` deletes it; the emulator's own config, saves and NAND stay |
| File names | The name and version show in a process list (the emulator runs from its version's folder); the `arch` lets a folder copied between a PC and a handheld serve each with its own builds, as each only sees its own |
| Config format changes | Each adapter declares the version range it knows; outside it, it applies what it can and `doctor`/the UI warn that some settings may not apply |
| Build not upstream | `emulators install <name> --from <file> [--version <name>]`: named `local-<sha256 prefix>` by default |

## Emulators

### ARMSX2 and PCSX2 (PS2)

PCSX2 on x86_64 and ARMSX2, its fork for ARM, are one program to armcade (`pcsx2Program`): the same files, each under
a root of its own, so the BIOS, dialogs off, the Steam pad, settings and RetroAchievements work alike. What follows
says ARMSX2; PCSX2 differs only where said. Checked against PCSX2's sources: the same `SettingsVersion`, `[UI]` keys,
SDL binding names, aspect ratio names, per-game files and `secrets.ini`.

- Source: GitHub releases of `ARMSX2/ARMSX2`, one `Linux-arm64.AppImage` per release (no more page-size variants):
  `armsx2` follows the stable tags (`2.9.7`), `armsx2-nightly` the `nightly-YYYYMMDD` ones; the iOS releases in the
  same repository are left out by their tags. aarch64 only. PCSX2: `PCSX2/pcsx2`'s
  `pcsx2-v<version>-linux-appimage-x64-Qt.AppImage`, x86_64 only: `pcsx2` is GitHub's latest release, the stable one
  (`v2.8.2`), `pcsx2-nightly` the newest of all, its nightlies being prereleases (`v2.9.268`); `pcsx2-flatpak`
  (`net.pcsx2.PCSX2`) and `pcsx2-system` (`pcsx2-qt`). `ps2` defaults to ARMSX2 on aarch64, PCSX2 on x86_64.
- Config: everything under `$XDG_CONFIG_HOME/ARMSX2` (PCSX2: `$XDG_CONFIG_HOME/PCSX2`): `inis/PCSX2.ini`,
  RetroAchievements token in `inis/secrets.ini`, a game's own settings in `[Folders] GameSettings` (`gamesettings/`),
  named after its serial and its disc's CRC, `SLUS-20062_45206E61.ini` (the XOR of the 32-bit words of the ELF
  `SYSTEM.CNF` boots, as PCSX2 computes it): written from the game's disc (`config set --game`); read from it, or from
  every file of the serial when no disc is at hand (`games list`, which reads no ELF), as revisions of a game share a
  serial. Armcade writes `[UI] SettingsVersion=1` into a `PCSX2.ini` without it: ARMSX2 offers to reset one without it
  to its defaults ("Settings failed to load, or are the incorrect version"), losing the BIOS and the pad. Before each
  run (`Preparer`) it also pins `[UI] SetupWizardIncomplete=false` (the first-run wizard opens even with `-nogui -batch`
  when a run of ARMSX2's own left it unfinished) and `ConfirmShutdown=false` (asked when the window is closed). A memory
  card still being written on exit asks anyway ("Memory Card Busy"): nothing turns it off. Boot errors (a bad BIOS,
  Vulkan) are a dialog that leaves ARMSX2 open.
- System files: `bios` (required), copied into `[Folders] Bios` (`bios/`) with its `.nvm`/`.mec` and named in
  `[Filenames] BIOS`; a file without a ROMDIR `RESET` entry is not a BIOS (`invalid_file`).
- Settings: `render_scale` → `[EmuCore/GS] upscale_multiplier`, as ARMSX2's own list (0.25–3 by quarters, 3.5, 4–8;
  above 8 only with its extended multipliers; PCSX2's: 1–12 whole); `aspect_ratio` → `[EmuCore/GS] AspectRatio` by name
  (`Auto 4:3/3:2`, its default: 4:3, 3:2 for progressive games, the patch's with a widescreen patch); `widescreen` →
  `[EmuCore] EnableWideScreenPatches`, and for a game its named patch `Widescreen 16:9` in `[Patches] Enable` (on) or
  `Disable` (off, over the emulator's), as ARMSX2 drops that key from a game's file
  (`ClearInvalidPerGameConfiguration`); `render_scale`, `aspect_ratio` and `widescreen` per game too; `controller steam`
  → `[Pad1]` (unset, pad 1 has no binding: ARMSX2 writes no default of its own), a DualShock 2 bound as ARMSX2's own
  automatic mapping binds an SDL gamepad (`SDL-0/FaceSouth`, `SDL-0/+LeftTrigger`…). It binds by SDL player index, not
  by name: Steam hides the physical pads from the games it launches, so player 0 is its virtual one on every handheld
  (Dolphin, which binds by name, gets a different one per handheld).
- Games: discs as ISO, CHD or CSO (package `cso`), recognised by their `SYSTEM.CNF` booting with `BOOT2` and
  identified by its serial. ZSO (LZ4) is not read yet.
- Launch: `-nogui -batch -fullscreen -- <game>`; `run --bios ps2` with `-bios` instead of the game: no disc, into
  the PS2's menu, where its language, clock and screen are set (kept in the BIOS's `.nvm`); ARMSX2 quits when the
  console is powered off.
- Uses the system Vulkan driver (no bundled Mesa).

### Azahar (Nintendo 3DS)

- Source: GitHub prerelease `drm-leasing` of `virtudude/Azahar-AppImage-Enhanced`, a tag moved to each new build
  (`version_from: published`, as DuckStation's), whose `anylinux` aarch64 AppImage carries a commit in its name
  (`Azahar-d16299140-anylinux-aarch64.AppImage`). Why this build: upstream publishes an x86_64 AppImage only, and
  this one adds the DRM lease that puts the bottom screen on a dual-screen handheld's second panel. Its source is
  upstream `2126.1-rc2` plus that patch, so it lags upstream and carries advisory `GHSA-h74v-5mw8-qg8r` (homebrew
  running host code through CIA installs): the user's own dumps are not that, untrusted `.3dsx` and CIA are. Next:
  an armcade-built AppImage of a current Azahar with the patch. aarch64 only.
- Azahar RF (`azahar-rf`, `azahar-rf-rc`): [`rfandango/azahar-rf`](https://github.com/rfandango/azahar-rf), a
  fork tuned for Adreno GPUs with per-game mods (60/120 FPS, 16:9), as
  [`FeralAI/azahar-rf-drm-lease-appimage`](https://github.com/FeralAI/azahar-rf-drm-lease-appimage) packages it: the
  same recipe and lease as `azahar` plus performance-core pinning, a mod manager and Android's display options;
  what Armada Emulation installs. Builds of the `azahar` adapter: RF keeps Azahar's folders and keys. Releases mirror
  RF's tags, `<commit>` stable and `<commit>-rc`, the tag telling the channel (GitHub's prerelease flag is
  unreliable); a patch change is rebuilt under the same tag, so `version_from: published`. Vulkan only. Gaps: the
  `opengl` of `graphics_api` is not built (and carries over from `azahar`, as they share `qt-config.ini`); RF's
  `resolution_factor` takes quarter steps that `render_scale` does not offer; its `async_shader_compilation`
  defaults to on, so unset reads `off` wrongly; FeralAI keeps 14 releases of whichever channel is newest, so
  `azahar-rf` can find none (`not_found`). `n3ds` runs `azahar-rf` by default: the Adreno tuning is what the
  handhelds armcade targets need, and it is what Armada installs; `azahar` stays a `systems use` away.
- Games: `.3ds`/`.cci` (cartridge dump, NCSD), `.cxi`/`.app` (executable, NCCH), `.3dsx` (homebrew) and Azahar's
  zstd-compressed `.zcci`, `.zcxi`, `.z3dsx`, recognised by their headers. The identity is the program ID
  (`n3ds:0004000000030800`), read from the NCCH, or from a compressed file's `titleinfo` metadata (no zstd needed;
  none when absent); homebrew has none. A game's `.cia` is not one: Azahar installs it, it boots none (later).
- Updates and DLC: their CIA (`0004000E…`, `0004008C…`), copied unpacked by `games copy` into `updates.dir` (see
  [Game updates and DLC](#game-updates-and-dlc)), where an installed title's folder is read too. Armcade never
  installs into Azahar's NAND or SD card itself: it links. Why not install the CIA (Azahar's `-i`) before each run:
  a second copy of every update and DLC on internal storage, and the CIA in `updates.dir` read twice; nor
  Azahar's bundles (`.bcci`, a game with its CIAs in one file): they rewrite the user's game. Its cost: a CIA copied
  into `updates.dir` by hand is not read until `games copy`.
- Encrypted dumps (as a cartridge is dumped, or downloaded): Azahar stops on them with a dialog no pad can close, so
  an NCCH without its NoCrypto flag is listed with the problem `game_encrypted` (`games show`) and `run` refuses it.
  Compressed forms are not checked: Azahar compresses decrypted content only. Decrypting (GodMode9) is the user's.
- Config: `~/.config/azahar-emu/qt-config.ini`, a game's own `custom/<program ID>.ini`; data (NAND, SD, saves)
  `~/.local/share/azahar-emu/`. Same Qt INI as Eden's (shared helpers): a value counts only with `key\default=false`
  (armcade writes it; a key at `\default=true` reads as Azahar's default), and in a game's file only with
  `key\use_global=false`. Azahar rewrites `qt-config.ini` whole on start and exit, and writes a game's file on its
  first boot with every key global: a change made while it runs is lost.
- Before each run (`Preparer`): `[UI] confirmClose=false` (Steam's exit closes the window, in 3 s),
  `pauseWhenInBackground=false` (Steam's overlay must not pause the game), `[Miscellaneous]
  check_for_update_on_start=false`; `[Renderer] graphics_api` Vulkan only while the config has none, as the lease
  needs Vulkan and a later build may default to OpenGL: a user's choice of OpenGL is kept. It also creates
  `~/.local/share/azahar-emu/`, without which Azahar asks to migrate Citra's or Lime3DS's data. It links the titles
  of `updates.dir` into the SD card (its own, or `[Data%20Storage] sdmc_directory` with `use_custom_storage`).
- Settings (Azahar's own values in `qt-config.ini`, `\default=false`). Azahar keeps its integer settings as Qt's
  `@Variant(…)` (a `qint64` or `quint64`) and reads a plain number back as its default (a plain `layout_option=3`
  gave its hybrid layout): `graphics_api`, `region_value` and `layout_option` are written so, and any is read so.

  | Setting | Key | Values | Layers |
  |---|---|---|---|
  | `updates.dir` | `[Armcade] UpdatesDir`, linked into the SD card | a folder | Emulator |
  | `controller` | `[Controls] profiles\<n>\*` | `steam` | Emulator |
  | `render_scale` | `[Renderer] resolution_factor` | 1–16 (its 0, auto, left out); set to 3 on the first install | Emulator, game |
  | `region` | `[System] region_value` | `japan` … `taiwan`; unset is Azahar's auto | Emulator, game |
  | `async_shaders` | `[Renderer] async_shader_compilation` | `on`, `off` | Emulator, game |
  | `graphics_api` (own) | `[Renderer] graphics_api` | `vulkan` (this build's default), `opengl` | Emulator |
  | `screen_layout` (own) | `[Layout] layout_option` | `default`, `single`, `large`, `side`, `hybrid`; set to `side` on the first install | Emulator, game |

  `screen_layout` places both screens on one panel; with a second panel the lease switches the game to separate
  windows and restores the value when it stops (separate windows and custom are not offered for that reason).
- `controller steam` writes the current input profile (`[Controls] profile`, 0-based; `profiles\<n+1>\` in Qt's
  1-based arrays), creating profile 0 when there is none, through SDL's GameController API
  (`engine:sdl,api:controller,maptype:all`, no GUID: Steam's pad names its buttons alike on every handheld). Face
  buttons by position, as on a 3DS (A is the east button), L/R the shoulders, ZL/ZR the triggers, Select/Home
  Back/Guide, circle pad and C-stick the sticks; debug, GPIO14 and power are left alone. `unset` removes only those
  inputs. Confirmed on the Retroid Pocket Duo.
- Launch: `-f <game>` (fullscreen) with `DISABLE_AUTO_UPDATES=1`: its AppImage's self-updater hook asks with a
  dialog otherwise (off anyway when extracted, as armcade runs it).
- DRM lease: when gamescope offers `wp_drm_lease_device_v1` (ArmadaOS on a dual-screen device), Azahar leases that
  panel, presents the bottom screen there through `VK_KHR_display` and reads its touchscreen by evdev: Vulkan only.
  `AZAHAR_DRM_LEASE=0` turns it off; `AZAHAR_DRM_LEASE_CONNECTOR`, `_ROTATION`, `_TOUCH` override what it detects.
  Without a lease offer it is plain Azahar, both screens on one panel by `screen_layout`. Validated on the Duo.
- No `language` yet: the 3DS's language is in the console's binary config save in the NAND, not in
  `qt-config.ini` (later, as Dolphin's `SYSCONF`).
- No system files: decrypted games need no keys.

### Dolphin (GameCube, Wii)

- Source: official arm64 and x64 AppImages, listed by Dolphin's update service (`dolphin-emu.org/update/latest/
  <track>/`, the one its updater asks; the download pages are behind a browser challenge, the service is not):
  `dolphin` follows the `beta` track (releases, `2609b`), `dolphin-dev` the `dev` track (every master commit,
  `2609-332`). The service only gives the latest build, so `--version` takes no older one. Uses the system Vulkan
  driver (no bundled Mesa).
- RetroAchievements over plain HTTP (`RetroAchievements.ini` `HostUrl`): the AppImage cannot reach HTTPS hosts (no
  CA bundle, see [RetroAchievements](retroachievements.md#dolphin)).
- Config: `~/.config/dolphin-emu/` (`Dolphin.ini`, `GFX.ini`, `GCPadNew.ini`, `WiimoteNew.ini`, `Hotkeys.ini`,
  `RetroAchievements.ini`, `Profiles/`), `~/.local/share/dolphin-emu/GameSettings/`, Wii language in the NAND's
  binary `SYSCONF` (`IPL.LNG`).
- Settings: `render_scale` → `GFX.ini [Settings] InternalResolution`; for a game,
  `GameSettings/<game ID>.ini [Video_Settings] InternalResolution`, a legacy section Dolphin maps onto the same
  setting (`ConfigLoaders/GameConfigLoader.cpp`). `language`, per system: GameCube → `Dolphin.ini [Core]
  SelectedLanguage` (6 languages), for a game `[Core] GameCubeLanguage`; Wii → `IPL.LNG` in the NAND's binary
  `SYSCONF` (10 languages, Japanese included; package `sysconf`, Dolphin's defaults when it has none yet), and in
  `Backup/SYSCONF` when there is one (Dolphin backs it up while a Wii game runs and restores it on the next start if
  that run was killed), for a game `[Wii] Language`. `async_shaders` → `GFX.ini [Settings] ShaderCompilationMode`, for a game
  `[Video_Settings]`: `off` is Dolphin's default (`0`, the game waits for each new shader: stutter the first time an
  effect shows), `on` its hybrid ubershaders (`2`). Own: `precompile_shaders` (`on`, `off`) → `[Settings]
  WaitForShadersBeforeStarting`, for a game `[Video_Settings]`: the shaders cached by earlier runs built before the
  game starts (none on the first run); off is Dolphin's default. `aspect_ratio` → `GFX.ini [Settings] AspectRatio`, for
  a game `[Video_Settings]`: `AspectMode`'s index (`auto` 0, `16:9` 1, `4:3` 2, `stretch` 3). `widescreen` →
  `GFX.ini [Settings] wideScreenHack`, for a game `[Video_Settings]`; most Wii games are 16:9 without it (the Wii's own
  `SYSCONF` setting). Dolphin also reads a `GameSettings/` file for all the games whose ID begins alike (`G.ini`), but
  offers no such level in its interface: armcade leaves it out.
- Launch: `-b -C <override>… -e <game>`: no main window, with overrides for that run only (`-C
  <System>.<Section>.<Key>=<Value>`, not saved): `Dolphin.Display.Fullscreen=True`;
  `Dolphin.Analytics.PermissionAsked=True` (no analytics prompt on the first run; analytics stay off, Dolphin's
  default); `Dolphin.Interface.ConfirmStop=False` (Steam's exit closes the window: no "stop the emulation?" dialog);
  `Dolphin.Interface.UsePanicHandlers=False` (warnings such as "Invalid read… enable MMU" are logged, not a dialog
  holding the game; critical errors still show); `Dolphin.Interface.SkipNKitWarning=True`;
  `Dolphin.Core.AutoDiscChange=True` (a multi-disc game is given as its `.m3u`, and Dolphin puts the next disc in
  when the game asks: see [disc sets](cli.md#disc-sets)). With `-b` Dolphin quits
  when the game stops. A boot failure ("Failed to init core") still shows a dialog and leaves Dolphin open.
- Controller: `controller steam` binds player 1 to Steam's virtual pad through Dolphin's evdev backend, as the
  kernel names it (`evdev/0/Microsoft X-Box 360 pad 0`): the bundled SDL3 names it after Steam's
  `virtualgamepadinfo.txt`, which changes with the handheld. GameCube pad 1 (`GCPadNew.ini [GCPad1]`) laid out as
  Dolphin's own `SDL Gamepad` profile (`Data/Sys/Profiles/GCPad`); Wii Remote 1 (`WiimoteNew.ini [Wiimote1]`)
  emulated in its `wii_controller` layout, the Nunchuk's the first time, as Dolphin ships no gamepad default for it.
  Binding the pad again keeps the layout. Evdev axes go by index (sticks 0/1 and 3/4, triggers 2 and 5, d-pad 6/7;
  `-` is up).
  GameCube port 1 stays a standard controller on Wii too (Dolphin's default), so Wii games that take a GameCube pad
  (Mario Kart Wii, Smash Bros. Brawl) see both: with the Nunchuk's layout Mario Kart Wii follows the one pressed, but
  it takes the GameCube controller over a Classic one. A game's own `wii_controller` unplugs the port (below).
- `wii_controller` (own, Wii only): how Wii Remote 1 is held on the pad and what is plugged into it, as Wii games
  want different ones and Dolphin has no gamepad default. `nunchuk`: A south, B right trigger, 1/2 west/north,
  −/+/Home Back/Start/Guide, pointer on the right stick, shake on the right shoulder, Nunchuk stick on the left stick,
  C/Z left shoulder/trigger, Nunchuk shake L3. `remote`: the same without the Nunchuk, the left stick tilting the
  remote. `_relative` (both): the pointer moves while the stick is held and stays where it is left (`IR/Relative
  Input`), R3 recentres it: for aiming. `sideways`: held as a NES pad (`Options/Sideways Wiimote`, which also turns
  the D-pad to the screen), 2/1 south/west, A east, B north, D-pad on the d-pad and the left stick, tilt (steering)
  on the right stick, no pointer. `classic`: a Classic Controller by position (A east, B south), its analog L/R on
  the triggers and ZL/ZR on the shoulders. Checked on the Odin: `sideways` (NSMB Wii), `nunchuk_relative` (Super
  Mario Galaxy), `classic` (Mario Kart Wii). Read back from what Dolphin makes of the section (extension, sideways,
  relative pointer), not each binding, so a layout adjusted in Dolphin still reads as its layout. Setting it binds
  Wii Remote 1 to Steam's pad even when `controller` is unset (a layout is one on that pad); resetting it gives the
  first layout, `nunchuk`, as Dolphin has none for a pad. For a game, the
  layout is a profile of Dolphin's, `Profiles/Wiimote/Armcade <Layout>.ini`, named in `GameSettings/<game ID>.ini
  [Controls] WiimoteProfile1`, which Dolphin loads over `[Wiimote1]` when the game starts
  (`InputCommon/InputConfig.cpp`; checked on the Odin), and GameCube port 1 unplugged for it (`[Controls] PadType0 =
  0`): it is on the same pad, and Mario Kart Wii took the GameCube controller over the Classic one. Armcade writes a
  profile only when it is missing: one adjusted and saved in Dolphin's Controllers window stays, for every game
  using it, and a later armcade's change to a layout reaches Dolphin's own config but not a profile already written
  (deleting the profile has the next `config set` write it anew). Resetting a game plugs the port back only when it
  named one of armcade's profiles. A profile of the user's reads as stored. No motion
  sensors: Steam's pad has none (Steam Input's gyro can drive a stick, and so a `_relative` pointer or the tilt).
- Gecko codes enabled by name without the `[author]` suffix; in hardcore only
  `[Gecko_RetroAchievements_Verified]` codes are allowed.

### DuckStation (PlayStation)

- Source: GitHub releases of `stenzek/duckstation`. Linux AppImages (aarch64, x86_64) are only on two rolling tags,
  moved to each new build: `latest` (`duckstation`) and `preview` (`duckstation-preview`); the versioned releases
  (`v0.1-12777`) carry Windows and macOS only. Versions are publication times (`20261126.0140`): only the newest
  installs, older installed ones stay usable through `emulators use`.
- License: CC BY-NC-ND. Unmodified releases may be redistributed; armcade redistributes nothing, it downloads them
  from upstream on the device and configures that copy, as its user would.
- Runs mounted (`"run": "mounted"` in its `install`, see [sources and versions](#sources-and-versions)): official
  builds refuse to start from extracted files ("Repackaging them is not permitted", `Core::ProcessStartup`). Not the
  Flatpak (`duckstation-flatpak`): it holds the official AppImage extracted, started by its `AppRun`, and runs as is.
- Games: BIN/CUE (the `.cue`, package `cue`; its `.bin` is not listed), CHD and ISO, recognised by their
  `PLAYSTATION` volume whose `SYSTEM.CNF` boots with `BOOT` (PS2 discs say `BOOT2`), or a `PSX.EXE` for early
  games without one; the identity is the serial (`psx:SCUS-94426`). A multi-disc game is a [disc set](cli.md#disc-sets),
  its identity its first disc's serial. Not yet: PBP, ECM.
- Data: `~/.local/share/duckstation` (`settings.ini`, `bios/`, `gamesettings/<serial>.ini`), or
  `$XDG_CONFIG_HOME/duckstation` when that is set: armcade launches it with `XDG_CONFIG_HOME` empty, so it is
  the former. Not in a Flatpak, whose sandbox sets that variable whatever `flatpak run` is given: there armcade
  writes `~/.var/app/<app ID>/config/duckstation`, where it reads. It ignores `XDG_DATA_HOME` (`~/.local/share`
  itself), which armcade follows: they agree unless that variable is set.
- Settings: `controller steam` → `[Pad1]`, an `AnalogController` bound as its automatic mapping binds an SDL gamepad
  (`SDL-0/A` is Cross, by SDL player index); `render_scale` → `[GPU] ResolutionScale`, 1–16 (its 0, auto, is left
  out); `aspect_ratio` → `[Display] AspectRatio` by name (`Auto (Game Native)`, `4:3`, `16:9`, `Stretch To Fill`);
  `widescreen` → `[GPU] WidescreenHack`;
  both for a game too, in `gamesettings/<serial>.ini`, which holds only what the game sets.
- Before each run (`Preparer`): `[Main] SetupWizardIncomplete=false` (its first-run wizard), `NoDesktopFile=true`
  (its AppImage's offer to add a launcher), `ConfirmPowerOff=false`, `[AutoUpdater] CheckAtStartup=false`. No
  settings version: a file armcade creates loads as is. And the disc hotkeys, each unless already bound: `[Hotkeys]
  SwitchToNextDisc = SDL-0/Back & SDL-0/RightStick`, `SwitchToPreviousDisc = SDL-0/Back & SDL-0/LeftStick` (Select
  with R3 or L3 on Steam's pad). A game runs without DuckStation's window, so a chord is the only way to change
  the disc of a disc set, and the next disc alone stops at the last one. Written here and not with `controller`,
  which an install made before would never set.
- Launch: `-batch -nogui -fullscreen -- <game>` (a disc set: its `.m3u`, booting disc 1; the memory card is the
  same played from the `.m3u` or from disc 1, named after the game's title); `run --bios psx` with `-bios`: the
  PlayStation's own menu.
- RetroAchievements: `[Cheevos] Username`, `Enabled`, and `Token` encrypted (AES-128-CBC, keyed by SHA-256 of
  `/etc/machine-id` and the user, base64), as DuckStation stores it: a token it cannot decrypt makes it ask to sign
  in again. See [RetroAchievements](retroachievements.md).

### melonDS (Nintendo DS)

- Source: GitHub releases of `virtudude/melonDS`, the prerelease tag `drm-leasing` (the build the Armada Store
  installs), moved to each new build: versions are publication times, as DuckStation's. It is upstream master
  plus one frontend commit (`0398cc4`) that draws the DS bottom screen on a second panel. Upstream melonDS is one
  process on one display, so both screens end up on the top panel of a dual-screen handheld, whose bottom panel is
  a separate gamescope. aarch64 only: the fork publishes no x86_64 asset. Should it stall, armcade would build
  upstream plus that commit itself.
- Games: `.nds` ROMs, recognised by their cartridge header (Nintendo logo CRC `0xCF56` and the header's CRC16),
  identified by the game code (`nds:AMCP`); no title from the ROM (its banner lies deep in the file), so the file name
  gives it. A `.zip` or `.7z` holding exactly one file, a `.nds`, is a DS game too: melonDS opens it itself, and only
  the header is decompressed to recognise it. One holding more files, or none, is not a game. `games list` reads its
  directory even without `--long`, so archives of anything else drop out of the list. DSi-only games (unit code 3) are
  left out: they need DSi mode, its BIOS and NAND.
- Config: `$XDG_CONFIG_HOME/melonDS/melonDS.toml` (package `toml`: a key is set in place, the rest of the file
  kept). melonDS rewrites the whole file when it saves and loads one holding only some keys, the rest at defaults.
  It has no per-game config, so every setting is the emulator's only.
- Before each run (`Preparer`): `[Screen] UseGL = true`, as the bottom-screen lease and GL scaling need melonDS's
  OpenGL display; `PauseLostFocus = false`, as Steam's overlay takes the focus and a paused game would wait; and
  `[Instance0] SaveFilePath` and `SavestatePath` (see Saves).
- Settings: `language` → `[Instance0.Firmware] Language` (the DS's 7 languages; melonDS generates its firmware
  and applies it, no dump needed); `render_scale` → `[3D.GL] ScaleFactor` (1–16 whole, used by the OpenGL
  renderers only). Own: `renderer` (`software`, `opengl`, `compute`) → `[3D] Renderer`, software its default and
  the most accurate; `screen_layout` (`natural`, `vertical`, `horizontal`, `hybrid`) →
  `[Instance0.Window0] ScreenLayout`, where both screens go on one display.
- `controller steam` → `[Instance0] JoystickID = 0` and `[Instance0.Joystick]`, by SDL joystick index on Steam's
  virtual Xbox 360 pad, Nintendo layout by position as Eden's (A east, B south, X north, Y west, L/R the shoulders,
  Select/Start Back/Start, the d-pad on hat 0). `unset` removes only those keys: hotkeys bound in melonDS stay.
- Launch: `-f <game>` (fullscreen). Steam's "Exit game" (SIGTERM) exits cleanly in this build.
- Saves: `$XDG_DATA_HOME/melonDS/saves/<ROM name>.sav` (inside an archive, the name of the `.nds` it holds), and
  savestates in `$XDG_DATA_HOME/melonDS/savestates/`. melonDS's default is next to the ROM, which `games move`
  would leave behind on the old card; before each run armcade points either at its folder, and creates it, only
  while melonDS's key is empty: a folder the user or another tool chose stays. Saves already next to a ROM are not
  moved: copy them into `saves/` by hand. The same for the Flatpak, whose folder is
  `~/.var/app/net.kuribo64.melonDS/data/melonDS/saves`: a save a desktop session wrote next to the ROM is not
  used, and the game's folder is exposed to it read-only.
- No system files: its FreeBIOS and generated firmware run commercial games. No RetroAchievements.
- Bottom screen: when Steam's gamescope offers a DRM lease (`wp_drm_lease_device_v1`; ArmadaOS starts it with
  `--lease-connector DSI-2` on dual-screen devices), melonDS leases that panel, draws the bottom screen there by
  KMS and reads its touchscreen by evdev; the window shows only the top screen. Without an offer it is plain
  melonDS. `MELONDS_DRM_LEASE=0` disables it; `MELONDS_DRM_LEASE_CONNECTOR`, `_ROTATION` and `_TOUCH` override
  what it detects. Armcade sets none of them.
- Tried on the Retroid Pocket Duo (ArmadaOS `20261203.ea8e80e`) by hand, before armcade installed or ran it:
  this build boots Mario Kart DS from a `.zip`, the bottom screen and its touch work, and exiting from Steam gives
  the bottom panel back to ArmadaOS. Not yet validated: a run through armcade, the pad map, and the single-screen
  Odin 3.

### PPSSPP (PSP)

- Source: GitHub releases of `hrydgard/ppsspp`, tags `v1.20.4`; official `anylinux` AppImages for aarch64 and
  x86_64 since 1.20.2. No nightly build: its development builds are on its own build server, not on GitHub.
- Games: UMD dumps as ISO, CSO (package `cso`) or CHD, recognised by their `PSP GAME` volume and identified by the
  `DISC_ID` of `PSP_GAME/PARAM.SFO` (`psp:ULUS10041`). Not yet: ZSO (LZ4) and PSN `EBOOT.PBP`.
- DLC: a folder as the PSP keeps it on its memory stick, `<ID>/` with a `PARAM.PBP` (no executable) whose
  `DISC_ID` is its game's, and its files (`.EDAT`, and whatever the game reads). A game's DLC packs share that
  folder, so one folder holds all of them; dumps that ship each pack as its own folder are merged into one first.
  Read from `updates.dir` (see [Game updates and DLC](#game-updates-and-dlc)). PSN packages (`.pkg`) and zips are
  not read: they are unpacked first. A folder with an `EBOOT.PBP` too is a PSN game sharing it with its DLC: it is
  not taken for DLC, so removing DLC never removes a game. Updates (`PBOOT.PBP`) are not offered: only PPSSPP's development builds load
  them.
- Config: its memory stick is `~/.config/ppsspp`: `PSP/SYSTEM/ppsspp.ini`, and a game's own settings
  `PSP/SYSTEM/<DISC_ID>_ppsspp.ini`, read over `ppsspp.ini` (a key it lacks keeps PPSSPP's value). When a game with
  its own file stops, PPSSPP rewrites that file with every per-game key at the value it ran with, so from then on
  the game keeps its own copy of each.
- Settings, for PPSSPP or a game, in the same section and key of either file: `render_scale` → `[Graphics]
  InternalResolution` (1–10; its 0, auto, and its default on a screen 1000 px wide or more, 2, are left to it);
  `language` → `[SystemParam] GameLanguage` (the PSP's 12 languages; its -1, the default, follows PPSSPP's UI
  language).
- No `controller`: PPSSPP maps any SDL gamepad by itself, Steam's virtual one included.
- Launch: `--fullscreen --pause-menu-exit <game>`: the pause menu's Exit quits to Steam instead of PPSSPP's game
  browser. Nothing modal at start or on quit: a first run only shows an on-screen hint, and its exit confirmation
  (after 5 minutes unsaved) is a popup in its own pad-driven menu.
- No system files: PPSSPP emulates the PSP's firmware.

### RetroArch

- Model: one emulator, `retroarch`, that runs no system itself: it loads a libretro core, the second half of the
  choice that runs a game (`games use <game> retroarch --core <c>`, `systems use <s> retroarch --core <c>`). A game
  without a core of its own takes its system's when the system runs on RetroArch too, whichever build, else the
  system's default: the first core recommended for it. The systems a build runs are those of the recommended cores.
  Video, audio, input, the menu and saves are RetroArch's. The core is not a `config` setting but a choice, kept by
  the game's path as an emulator's is. Its builds are the catalog's like any other's (`retroarch`,
  `retroarch-system`); what it downloads from the libretro buildbot is the adapter's (`Frontend`), kept in
  `~/.local/share/retroarch/` and shared by all of them, so a build added or removed downloads nothing again.
  `emulators remove` leaves it, as saves.
- Its own settings, each a key of its config: `aspect_ratio` → `aspect_ratio_index` (`auto`, the core's, 22; `4:3` 0;
  `16:9` 1; `stretch` 24), `integer_scale` → `video_scale_integer`, `smoothing` → `video_smooth`, `menu_language` →
  `user_language`, which cores and their games may follow. For all of RetroArch they are in `base.cfg`, where its menu
  saves them; for a core or a game, in the overrides RetroArch reads over it, `config/<Core>/<Core>.cfg` and
  `config/<Core>/<game>.cfg` (its notice of them on each start is pinned off).
- A core's options, with the keys and values of its source (`retroarch_options.go`); the rest are in RetroArch's menu
  (Start+Select → Quick Menu → Options):

  | Core | Settings |
  |---|---|
  | SwanStation | `render_scale`, `widescreen`, `geometry_correction` (PGXP) |
  | Beetle PSX HW; Beetle PSX | `render_scale` (1, 2, 4, 8, 16), `geometry_correction`; `render_scale` |
  | PCSX-ReARMed | `render_scale` (1, 2) |
  | Mupen64Plus-Next, Flycast | `render_scale`, `widescreen` |
  | Gambatte; mGBA | `gb_colorization`, `color_correction`; `color_correction` |
  | FCEUmm, Genesis Plus GX, PicoDrive, Beetle PCE Fast | `reduce_flicker` (no limit of sprites per line) |
  | hakuX-lr | `render_scale` (1 to 4, its default 2); `language` (9, `pt-PT` its one Portuguese) and `region` (`usa` NTSC-M, `japan` NTSC-J, `europe` PAL), unset at the core's auto; `screen_format`, the television the console says it has |

  They have no level for all of RetroArch: they are in `config/<Core>/<Core>.opt` (`global_core_options` pinned off). A
  game's `config/<Core>/<game>.opt` is read **instead** of the core's, whole. So armcade starts it as a copy of the
  core's (or of the content folder's, `<folder>.opt`, which the menu saves and the game's hides too). The game's own
  are the options that differ and those set for it, listed in the file (`armcade_own`, a line RetroArch keeps): the
  rest get every change of the core's. A copy the same as the core's is removed; once RetroArch has completed one with
  every option, it stays. RetroArch rewrites the file it read when the core unloads, so one set
  while a game runs is lost.
  Left out: overclocking, frame skipping, dithering and video plugins (each trades one glitch for another, game by
  game: RetroArch's menu has them), and run-ahead (it costs battery on every game for a gain few notice).
- Shader (`video_shader`): the preset RetroArch loads by itself from `config/`, where its menu
  saves them too, so armcade keeps no state. It loads the first file it finds and stops, whatever it holds: a game's
  hides its core's, and `off` is a file.

  | | All of RetroArch | Core | Game |
  |---|---|---|---|
  | File | `config/global.slangp` | `config/<Core>/<Core>.slangp` | `config/<Core>/<game>.slangp` |
  | A preset | `#reference "<its absolute path>"` | the same | the same |
  | `off` | one pass of `shaders/stock.slang` | the same | the same |
  | Unset | no file: no shader | no file: RetroArch's | no file: its core's |

  `<Core>` is the name the core gives itself: `retroarch_options.go`'s or its `library` in `retroarch_cores.json`
  (13 cores whose `.info` says another), else the `corename` of its `.info` in `info/`
  (without one, `core_missing`). `<game>` is the file `run` hands RetroArch, without extension: a set's `.m3u`, or its
  first disc for a core that loads no playlist. A file holding anything else (a preset saved from the menu with its
  own parameters) reads as `stored`, and setting or unsetting replaces or removes it. The presets RetroArch's menu saves
  for a content folder (which wins over the core's) are not read; nor are a folder's overrides and options:
  a game with a file of its own shows what it took from its folder's as its own, and unsetting one goes back to that.
  Two games of one core whose files share a name (`Sonic.md`, `Sonic.gg`) share every file of theirs: RetroArch tells
  them by it. A preset no longer under `shaders/` keeps its value, though `config options` does not list it.
  The values are the `.slangp` files under `shaders/`. The recommended (`retroarch_shader.go`, in the adapter as the
  cores are) are those guides to RetroArch name today, best first; on an Odin 3 at 1080p each CRT one runs a SNES game
  at 549 fps or more, but `crt-royale`, the last of them, adds some 3.5 s to every start. They go by the screen a
  system's games were drawn for: a television's (NES, SNES, Mega Drive and the other home consoles of pixel art) takes
  CRT presets, a handheld's (Game Boy to WonderSwan, Game Gear, Lynx) LCD ones, and both a sharp scaler. A system of 3D
  games (N64, PlayStation, Dreamcast, Xbox) has none: a CRT's mask undoes what `render_scale` gives. A game takes its
  system's, a core those of every system it runs. A shader's parameters are set in RetroArch's menu (Start+Select →
  Quick Menu → Shaders).
- Disc sets: the core is given the `.m3u`, and the disc is changed in RetroArch's menu (Start+Select → Quick Menu →
  Disc Control). RetroArch names a save after the file it is given (`saves/<core>/<name>.srm`), so a game played
  from disc 1 and then as its set would start with an empty memory card: before a run (`SaveCarrier`), when the
  save of what is launched is missing and the other's (the set's, or its first disc's) is there, it is copied, in
  every core's folder; the original stays, and neither is ever written over. So the card follows a game that
  becomes a set and one that stops being so; what is saved after that on one is not carried to the other.
  Savestates and the disc a playlist was left at (`.ldci`) are not carried. Carried: `.srm`, and `.brm`, the Sega CD
  backup RAM Genesis Plus GX keeps per game when set to; a Dreamcast's VMUs are shared by every game (`system/dc`).
  A core that loads no `.m3u` (ClownMDEmu, YabaSanshiro; `no_playlists` in `retroarch_cores.json`) is given the
  first disc alone.
- Source: GitHub releases of `pkgforge-dev/RetroArch-AppImage-Enhanced` (aarch64, x86_64), the stable RetroArch
  with its own Mesa. Its tags carry a build date (`1.22.2@2026-12-02_…`), so versions are publication times.
- Resources: the AppImage holds no menu assets, core info or shaders, and RetroArch's Online Updater cannot run
  headless. Installing any RetroArch build downloads what is missing of the buildbot's `assets.zip`, `info.zip`
  and `shaders_slang.zip` (some 300 MB unpacked) into `assets/`, `info/` and `shaders/`; one there is never
  downloaded again, as the buildbot rebuilds them daily: delete its folder to refresh it.
- Cores: the libretro buildbot's nightly builds, in `cores/`, installed by `run` when the game's is missing (with the
  resources, for a system's build), or ahead with `emulators install retroarch --core <c>`; `emulators update` updates
  them with any build. `emulators list` gives the recommended ones and the installed ones; any other core the buildbot
  builds installs by its ID (`--core <c>`) and runs as any other, unchecked. Nightly cores load in the stable RetroArch
  too, as its own Online Updater gives them: the libretro API is stable.
- A core the buildbot does not build names its own `origin` in `retroarch_cores.json`, as a build's in the catalog:
  hakuX-lr's is the stable releases of `portare-ch/hakuX-lr` (tags `linux-v<version>`, not its nightlies), a
  `.tar.gz` per architecture. It installs and updates as any core, at its release's version
  (`cores/hakux-lr-0.39.1-aarch64/`). The archive is checked against the `.sha256` published next to it
  (`invalid_file` with `file` when it differs), and only its `<core>_libretro.so` and `<core>_libretro.info` are
  taken, wherever they lie in it. A release without the device's archive or its checksum is `build_unavailable`.
  In `emulators update` a core whose origin fails carries its own `error`; the others are updated. The buildbot's `info.zip` knows no such core, so its `.info` is kept next to the core and copied
  into `info/` before each run, when missing or another.
- Which cores armcade recommends: `internal/emulators/retroarch_cores.json`, the adapter's: every core known to
  run each system (after blip's list) that the buildbot builds for Linux, best first; `arches` names the only
  architectures of one it skips some on, and `emulators list` offers it only there (marked below):

  | Systems | Cores, default first |
  |---|---|
  | `nes` | FCEUmm, Mesen, Nestopia, QuickNES, fixNES, MesenCE, RustyNES |
  | `snes` | Snes9x, bsnes, Mesen-S, Beetle Supafaust, Snes9x 2010, Snes9x 2005 Plus, Snes9x 2005, Snes9x 2002, bsnes-mercury Performance, bsnes-mercury Balanced, bsnes-mercury Accuracy, bsnes 2014 Performance, bsnes 2014 Balanced, bsnes 2014 Accuracy, bsnes-hd beta (x86_64), bsnes-jg, bsnes C++98 (v085), Beetle bsnes, nSide (Super Famicom Balanced) |
  | `gb`, `gbc` | Gambatte, mGBA, SameBoy (x86_64), Gearboy, TGB Dual, DoubleCherryGB, fixGB, IroGB |
  | `gba` | mGBA, gpSP, VBA-M, VBA Next, Beetle GBA, Meteor |
  | `n64` | Mupen64Plus-Next, ParaLLEl N64 |
  | `virtualboy` | Beetle VB |
  | `megadrive` | Genesis Plus GX, PicoDrive, BlastEm, ClownMDEmu, Genesis Plus GX Wide |
  | `mastersystem`, `gamegear` | Genesis Plus GX, PicoDrive, Gearsystem, SMS Plus GX, Genesis Plus GX Wide |
  | `sg-1000` | Genesis Plus GX, PicoDrive, Gearsystem, Genesis Plus GX Wide |
  | `segacd` | Genesis Plus GX, PicoDrive, ClownMDEmu, Genesis Plus GX Wide |
  | `sega32x` | PicoDrive |
  | `saturn` | Beetle Saturn, YabaSanshiro |
  | `dreamcast` | Flycast |
  | `xbox` | hakuX-lr (its own releases) |
  | `psx` | SwanStation, PCSX-ReARMed, Beetle PSX HW, Beetle PSX |
  | `pcengine` | Beetle PCE Fast, Beetle PCE, Geargrafx, Beetle SuperGrafx |
  | `atari2600` | Stella, Stella 2014, Stella 2023, Tia |
  | `atari7800` | ProSystem |
  | `atarilynx` | Handy, Beetle Lynx, Gearlynx, Holani |
  | `ngp`, `ngpc` | Beetle NeoPop, RACE |
  | `wonderswan`, `wonderswancolor` | Beetle WonderSwan |

  Left out: melonDS DS, which hangs on SIGTERM unloading itself (Steam's "Exit game"); a core joins once its exit
  from Steam is checked.
- Config: two files in `$XDG_CONFIG_HOME/retroarch/armcade/`, both `0600`, never the user's `retroarch.cfg`:

  | File | Passed as | Whose |
  |---|---|---|
  | `base.cfg` | `--config` | RetroArch's: it saves every setting there when it exits. Armcade only creates it, with `video_driver = "glcore"` (slang shaders and hardware-rendered cores need it) and `menu_driver = "ozone"` |
  | `armcade.cfg` | `--appendconfig` | Armcade's: appended, its keys win over `base.cfg`'s. The pinned keys below and the settings armcade holds; other lines are kept |

  RetroArch saves the appended values into the base config too, which is why armcade gives it one of its own.
- Before each run (`Preparer`), in `armcade.cfg`, writing only what changed:
  - Folders: `assets_directory`, `libretro_info_path` and `video_shader_dir` at its resources;
    `system_directory`, `savefile_directory`, `savestate_directory` and `rgui_config_directory` at `system/`,
    `saves/`, `states/` and `config/` of `$XDG_CONFIG_HOME/retroarch/`, created when missing.
  - Nothing a pad cannot answer: `rgui_show_start_screen`, `quit_press_twice`, `menu_show_online_updater`,
    `menu_show_core_updater` and `pause_nonactive` (Steam's overlay takes the focus) are `false`.
  - `video_fullscreen` and `config_save_on_exit` are `true`; `input_menu_toggle_gamepad_combo = "4"`: Start+Select
    opens RetroArch's menu.
  - `video_shader_enable` and `auto_shaders_enable` are `true`: without them no preset in `config/` is loaded.
- System files (`CoreFilesUser`): the cores read them from `system/`, which they all share, so `emulators files add
  retroarch <key> <file>` installs one for every core. Which a core cannot run without depends on the core and
  on the system it runs, so none is required of RetroArch itself: a core's missing ones for the system at hand are
  `system_files_missing` with `core` in its params. Asked about with no system, a core that runs
  several requires none.
  Files that share a `set` are required as one: any of them serves, and `missing` says which are still to add.
  A file kept under its own name (`psx_bios`) is refused when it is named as another key's.

  | Key | Copied as | Required by |
  |---|---|---|
  | `psx_bios` | its own name, found by size (512 KB): PCSX-ReARMed only finds `scph5500/5501/5502.bin` | SwanStation (PCSX-ReARMed has its own) |
  | `segacd_bios_us`, `segacd_bios_eu`, `segacd_bios_jp` | `bios_CD_U.bin`, `bios_CD_E.bin`, `bios_CD_J.bin` | Genesis Plus GX, Genesis Plus GX Wide and PicoDrive, for `segacd` alone, one of the three (`set`: `segacd_bios`): they load a Mega-CD game with the BIOS of its region only, which armcade does not read. PicoDrive also reads older names (`us_scd2_9306`, `eu_mcd2_9306`, `jp_mcd2_921222`…, `.bin` or `.zip`), which armcade does not look for: a BIOS put there by hand under one is reported missing until added with `files add`. ClownMDEmu has a boot ROM of its own |
  | `saturn_bios_jp`, `saturn_bios_us_eu` | `sega_101.bin`, `mpr-17933.bin` (512 KB each): the same size as a `psx_bios`, but never taken for one | Beetle Saturn and YabaSanshiro, one of the two (`set`: `saturn_bios`): neither loads a game without a BIOS. Beetle Saturn wants the one of the game's region, which armcade does not read; YabaSanshiro takes either, after its own `saturn_bios.bin` |
  | `dc_bios` | `dc/dc_boot.bin` (2 MB) | none: Flycast boots with its own, less compatible |
- `controller steam` → `input_joypad_driver = "sdl2"`, `input_autodetect_enable = "false"` (armcade installs no
  autoconfig profiles) and player 1's 24 `input_player1_*` binds in SDL's GameController layout, RetroPad buttons by
  position (b south, a east, y west, x north). It reads as `steam` only with all of them. `unset` removes exactly
  those keys, from `base.cfg` too, where RetroArch saved its copy of them.
- Launch: `<AppRun> --config <base.cfg> --appendconfig <armcade.cfg> -L <core>_libretro.so <game>`, with
  `DISABLE_AUTO_UPDATES=1` for the AppImage's self-updater hook.
- Validated by hand on the Odin 3 (buildbot nightly) and the Retroid Pocket Duo (this AppImage): Snes9x, mGBA,
  Mupen64Plus-Next (Super Mario 64, GL 3.3 core context), DeSmuME, SwanStation and PCSX-ReARMed load their games,
  zipped ones and CHDs included; the pad's binds, Start+Select, GL and Vulkan, a clean exit from Steam (RetroArch
  ends on SIGTERM). Not yet through this armcade on a device, nor the Ozone menu and the pad from a Steam shortcut.

### RPCS3 (PS3)

- Source: GitHub releases of `RPCS3/rpcs3-binaries-linux-arm64` (aarch64) and `RPCS3/rpcs3-binaries-linux`
  (x86_64), two origins publishing the same builds: one per commit, tagged `build-<commit>` and named by version
  (`0.0.44-20683`). The version is the release's name (`version_from: name`); the newest is GitHub's latest (its
  list is ordered by tag).
- Games: disc dumps as a JB folder (its marker `PS3_GAME/PARAM.SFO`, `CATEGORY` `DG`) or an ISO (`PS3_DISC.SFB`
  and `PS3_GAME/PARAM.SFO`), identified by `TITLE_ID` (`ps3:BLUS30187`) and titled by `TITLE`. A Redump ISO is
  encrypted, but its file tree and `PARAM.SFO` sit in the plain region its first sector lists, so it is recognised;
  RPCS3 needs its disc key next to it (`<name>.dkey` or `.key`, or a 3k3y watermark at 0xF70): without it, the
  game has the problem `disc_key_missing`. Not yet: PSN packages (PKG + RAP).
- Config: `~/.config/rpcs3`: `config.yml`, a game's own `custom_configs/config_<TITLE_ID>.yml`, and the UI's
  `GuiConfigs/CurrentSettings.ini`.
- Settings, for RPCS3 or a game (`custom_configs/config_<TITLE_ID>.yml`, read over `config.yml`, holding only what
  the game sets), edited as YAML nodes (`gopkg.in/yaml.v3`: unknown keys and their order kept): `render_scale` →
  `Video: Resolution Scale` (0.5–3, in 25 % steps; its percent), `aspect_ratio` → `Video: Aspect ratio` (`4:3`,
  `16:9`), `language` → `System: Language` (RPCS3's names, 15 languages), `region` → `System: License Area`
  (`SCEJ`, `SCEA`, `SCEE`, `SCEK`, `SCH`, `SCEH`; Australia is Europe's).
- `controller steam` (RPCS3 only): `input_configs/global/Default.yml` player 1 on evdev, device `Microsoft X-Box 360
  pad 0` (Steam's virtual pad), with its full mapping; set on RPCS3's first install. Reset, player 1 is removed and
  RPCS3 writes its default back.
- Launch: `--no-gui --fullscreen <folder or ISO>`. Before each run (`Preparer`) its welcome, firmware notice, boot
  and exit confirmations and update check are turned off in `CurrentSettings.ini`. The first boot of a game
  compiles its PPU modules for minutes.
- System files: `firmware` (required), the PS3 system software update (`PS3UPDAT.PUP`, magic `SCEUF`). RPCS3
  installs it itself: `emulators files add rpcs3 firmware=<PUP>` runs the installed build (installing its latest
  release first when there is none) with `--headless --installfw`, Qt's `offscreen` platform (no display: it works
  from the plugin's backend) and no `LD_LIBRARY_PATH`, in seconds. It exits 143 whether it installed or not, so a
  `dev_flash/vsh/etc/version.txt` written by that run is the proof; otherwise `invalid_file`.
- Validated on the Odin 3 (0.0.44-20683): LittleBigPlanet plays fairly smoothly (~26 % CPU, 7.2 GB RAM peak). Its
  SDL gamepad fails on aarch64 (the AppImage's SDL lacks camera support, which RPCS3 asks for); evdev works.

### Eden (Switch)

- Source: Forgejo releases at `git.eden-emu.dev` (its GitHub mirror is blocked by a DMCA notice); assets served from
  `stable.eden-emu.dev`, `clang-pgo` variant (upstream's recommendation), `.zsync` per variant.
- Config: `~/.config/eden/qt-config.ini` (Qt INI: string values are written quoted, so commas and non-ASCII
  survive); keys and firmware under `~/.local/share/eden/`. Eden has no config version: a file armcade creates loads
  as is. Before each run (`Preparer`) armcade pins `[UI] confirmStop=2` (never ask: Steam's exit closes the window)
  and `check_for_updates=false`, each with `\default=false` (Eden ignores a value whose companion says default).
  Creating the config also skips Eden's first-start offer to migrate yuzu's or another fork's data. Not pinned: the
  controller applet (`[LibraryApplet] controller_applet_mode`, whose values differ between stable and nightly).
- Settings: `async_shaders` → `[Renderer] use_asynchronous_shaders`; `console_mode` (`docked`, `handheld`) →
  `[System] use_docked_mode`. Own: `cpu_backend` (`nce`, `dynarmic`) → `[Cpu] cpu_backend`, NCE offered and
  default on aarch64 only, as Eden has it there only. Some games break under NCE (Tears of the Kingdom with the
  `clang-pgo` nightly): `config set --emulator eden --game <path> cpu_backend dynarmic`. v0.2.1 aborts Super Mario
  Bros. Wonder 2 s into its boot (break `0xE401`, with NCE or Dynarmic, with or without its update); the nightly
  runs it: `games use <path> eden-nightly-gcc`. `gpu_accuracy` (`low`,
  `medium`, `high`) → `[Renderer] gpu_accuracy`, `GpuAccuracy`'s index; Eden's default is `medium` (`low` only on
  Android).
- `controller steam` binds player 1 (`[Controls] player_0_*`) to Steam's virtual gamepad, the pad games launched
  from Steam receive with the player's Steam Input layout: an Xbox 360 pad (`28de:11ff`), keyed by Eden as SDL GUID
  `03000000de280000ff11000001000000` (SDL's, with the name CRC zeroed). Face buttons by position, as on a Switch (A
  is the east button). `unset` gives player 1 back to Eden's defaults (the keyboard). Validated on an AYN Odin 3
  Portal under ArmadaOS.
- Settings: `language` → `[System] language_index`, `region` → `region_index`, `render_scale` →
  `[Renderer] resolution_setup` (Eden's enum indexes, each with `\default=false`, which Eden needs to read a stored
  value; `unset` removes both). `render_scale` takes its whole enum, `0.25` (`Res1_4X`) to `8` (`Res8X`): 0.25–1.5
  by quarters and whole 2–8 (no 1.75x).
- Launch: `-f -g <game>`; environment `VK_LOADER_DRIVERS_DISABLE=*lvp*` (its bundled Mesa otherwise picks
  llvmpipe) and `DISABLE_AUTO_UPDATES=1` (its AppImage otherwise updates itself in place through zsync, turning the
  installed version into the latest one).
- Flatpak (`eden-flatpak`): its command, `eden-launcher`, is a script that runs Eden as its child. Config, keys and
  NAND are at the same paths in its own Home, `~/.var/app/dev.eden_emu.eden/config` and `data`.
  Games are identified with the first `prod.keys` found: armcade's Home's, then each Eden build's.
- No RetroAchievements (no Switch sets).

### Banana Native (Switch, Switch 2)

- Not an emulator: the game's own ARM64 code runs on the device's CPU, so it is aarch64 only. Source: Forgejo
  releases of `endSly/BananaNative-AppImage` at `git.eden-emu.dev`, a community AppImage of upstream's Linux host.
- Games: NUP files alone (`Formats`), told by content, of `switch` and `switch2`; no keys or firmware. It is
  `switch2`'s default on aarch64, and takes the Switch's `.nup` files by their format, Eden keeping the rest.
- A build runs only the games it has a host for, `usr/bin/nxhost_<TITLE ID>` in its files: without one the game is
  `game_unsupported`, told only once the build is installed.
- Settings: lines `NAME=VALUE` of `~/.config/banananative/settings.env`, and of `<TITLE ID>.env` for one game,
  which the launcher exports to the host: `language` → `DM_LANG` (a game without it gets the nearest it has),
  `console_mode` → `DM_OPMODE`, own `fps_limit` (`auto`, `30`, `40`, `45`, `60`) → `NX_FPS_CAP`, which limits a
  game the way its profile says. Read when a game starts: none needs the game prepared again. The files are
  edited as the launcher's own options dialog does, a line at a time, keeping the rest. `DM_OPMODE` is written
  as the launcher's dialog does, `handheld` or `docked`, and also read as the host's numbers, `0` and `1`. Not
  offered: `DM_GRAPHICS_SCALE`, a Switch 2 game's own scale, which means another size in each game.
- `console_mode` and `fps_limit` are set for each console apart (a Switch game docked, a Switch 2 one handheld).
  They go in the launcher's `switch.env` and `switch2.env`, which win over `settings.env` and lose to the game's own
  file; armcade passes none as environment, which would win over them all. Builds before `20261223222952` read
  neither file, nor `docked` as docked.
- Packs: a game runs from a pack made on the device, `~/Games/BananaNative/packs/<TITLE ID>/`, the one place armcade
  looks. A game is prepared when that folder's `pack.tsv`, which the packer writes last, names its title ID
  (`title_id`), a version of the game no older than the file's newest update (`version`; the packer writes 0 for a
  file without updates, even when its base carries a version) and the shaders the installed build
  plays (the `v-<version>` of `shaders` against the `chain` of the AppImage's `usr/share/banananative/source`); else
  `game_not_prepared`: an updated game or an updated build needs its packs made again. The AppImage's launcher keeps
  the shaders of an older version it knows to look the same; armcade asks to prepare again, which is always right.
- Preparing ([`games prepare`](cli.md#games-prepare)): the AppImage's own `--prepare <file>`, once per game. It
  finds the game by the `[<TITLE ID>]` in the file's name, so armcade asks for it first (`game_name_invalid`), and
  refuses beside a running game, as the launcher would, with its code: a process whose program is `usr/bin/nxhost`
  (the one the hosts are links to) or a `usr/bin/nxhost_*`, of any build. Progress is read from the packer's log
  (`~/.local/share/banananative/packer/prepare-<TITLE ID>.log`): `progress: <done>/<total>` while it reads the
  game's files for their shaders (`extract`; a second reading, of every file when the ones a profile names do not
  hold what it expects, starts over), then `progress <done> <total> <what>` (`shaders`), but for the `keep`
  ones, which count the shaders taken from an older library. Output of the launcher before that log is its
  first-use setup, the `tools` step; a download that setup could not make (`download.err`, or `download failed`
  in a `setup.log` this run wrote: the launcher writes it late, so an earlier run's may be there) is
  `download_failed`.
- Environment of a prepare: the caller's without `DISPLAY` and `WAYLAND_DISPLAY`, since with no display the launcher
  shows no dialog and answers its own questions; `HOME`, `XDG_CONFIG_HOME` and `XDG_DATA_HOME` set to the folders
  armcade then reads the pack and the log from.
- Stopping: the launcher starts the packer in a session of its own, and the packer each of its rewriters, so stopping
  the launcher's process group reaches neither. Armcade runs the launcher in a group
  ([architecture](architecture.md#prepare)) and stops the group when the launcher ends, however it does (SIGTERM,
  SIGKILL after 5 s), then tidies up its stage, the folder beside the packs where the launcher makes the new one
  (`.<TITLE ID>-prepare-<random>/`, upstream's `linux/appimage/pack_swap.py`): an old pack moved into it (`old`) with
  no new one in place is moved back, and the stage is removed. Left alone are a stage whose lock is held, one with
  a disk mounted in it, a folder that holds anything else, and one whose `old` was replaced already: files of the user's may still be in it, and
  the launcher takes them out at the game's next prepare. Stages left are among the game's `generated`. A process of the group killed for lack of memory stops the
  whole group (systemd's default for a scope): `prepare_failed`.
- The launcher's own refusals are told before it runs, with their codes: a game running (`game_running`), and a
  packer started outside armcade, from the AppImage's picker (`prepare_busy`): a process with
  `scripts/pack_android.py` in its command line, as the launcher looks for one, once armcade's own group is
  stopped. That packer writes the same log: armcade removes nothing while one runs, on any way out, and takes a log for its own run's only once it changes. One that starts in between is read from the
  launcher's words.

### Peanuts Native (Switch)

- A [fork of Banana Native](https://github.com/igawa6/peanuts-native) with more Switch games and none of the Switch 2,
  aarch64 only. Upstream publishes an Android app alone:
  [`armcade-dev/peanuts-native-linux`](https://github.com/armcade-dev/peanuts-native-linux) builds the AppImage, with
  Banana Native's launcher, so its adapter is that one's (`bananaProgram`) and what
  [Banana Native](#banana-native-switch-switch-2) says holds, but for what follows.
- Its folders are its own (`~/.config/peanutsnative`, `~/.local/share/peanutsnative`, `~/Games/PeanutsNative/packs`):
  neither plays the packs of the other.
- Experimental, so it is no default: a game runs with it once chosen (`games use <path> peanuts-native`). But for a
  `.nup`, which has no default of its own: with Peanuts Native installed and Banana Native not, it goes to the one there.
- Versions: a game's code is rewritten by rules made for each version of it, and most games have them for one alone. The
  AppImage lists them, `usr/share/peanutsnative/games.tsv` (title ID, version numbers, the names the game shows them
  by), and a file of another version is `game_version_unsupported`. Without the list, or the game in it, nothing is
  said and preparing tells.
- Settings: as Banana Native's, all in `settings.env` or the game's file: with one console, there is no `switch.env`.
  Also `async_shaders` → `DM_VK_PSO_ASYNC` (`2`, `0`) and own `fix_flashing` (`on`, `off`) → `DM_VK_TU_FLUSHALL`, which
  has Turnip empty the GPU's caches after every draw (slower). Banana Native's launcher does not read the second.
- Games with defaults of their own (`peanutsGames`): five whose profile turns `async_shaders` off, as they draw wrong
  with it. The launcher applies it, from `v0.2.3-1-r4` also over `settings.env`.
- All that preparing needs comes in the AppImage: no `tools` step and no download.
- Packages and cards (`.nsp`, `.nsz`, `.xci`, `.xcz`), which Banana Native does not take: preparing first makes a `.nup`
  of them (the `import` step), `~/Games/PeanutsNative/<name> [<TITLE ID>][v<version>].nup`, about as large as the game,
  and the game is then played from it, so it stays, among the game's `generated`. The launcher notes its path in
  `~/.config/peanutsnative/<TITLE ID>.nup`; gone, the game is `game_not_prepared`. The title ID is read from the
  content: the name needs none.
- Updates and DLC are given to that import: those [`games show`](cli.md) lists as `extras`. The launcher takes the
  newest update, so one of a version the build does not run is left out. They are packages too: a `.nup` takes none of
  them, only the DLC in `.nup` files beside it, which the packer finds itself.
- The version of a package is known only with its updates, so a listing does not tell it: `games prepare` does, in
  seconds, as the launcher looks before it imports (`has no build for update v<number>` in its log).
- `prod_keys` is not required: only an import needs it, and a game waiting for one says `system_files_missing`. Armcade
  gives the launcher (`NX_KEYS`) the one added for Peanuts Native (`~/.local/share/peanutsnative/keys/`), else Eden's,
  else `~/.switch/prod.keys`.

### Xenia Edge (Xbox 360)

- Source: [Xenia Edge](https://github.com/has207/xenia-edge), a Xenia Canary fork with an ARM64 JIT. Upstream
  publishes an x86_64 AppImage only (its maintainer does not support aarch64 builds, which do build and run), so
  aarch64 takes [`armcade-dev/xenia-edge-aarch64`](https://github.com/armcade-dev/xenia-edge-aarch64)'s: each upstream
  release built on an arm64 runner, under the same tag (`20261209.2`), for ARMv8.2-A (inline LSE atomics; every
  handheld able to run Xbox 360 games has it), its one patch saying in Xenia's About dialog that the build is
  unofficial and where to report problems. Two origins, as RPCS3's.
- Games, by content (`xbox360`): a disc image whose XDVDFS root holds `default.xex` (`.iso`: a whole Redump disc,
  XGD2 or XGD3, or an XISO); a ZArchive (`.zar`, Cemu's format, which Xenia mounts as a disc) holding one in its root,
  so a Wii U ZArchive is none; a folder of a disc's files, marked by its `default.xex` in any case (Xenia runs that
  file, as named on disk: it takes a bare folder for an XNA game). The identity is the title ID of the XEX's
  execution info (`xbox360:4D5307E6`), in a ZArchive too, whose blocks are zstd. An XEX carries no title: the file name gives it. Not yet: Games on Demand and XBLA packages (STFS, files
  without an extension); Xenia reads no CHD.
- Files: one storage root, `~/.local/share/Xenia`, given on the command line (Xenia reads it before its config):
  `xenia-edge.config.toml`, a game's own `config/<TITLE ID>.config.toml` (only what the game sets, read over it), and
  `content/` (profiles, saves, installed updates and DLC). Xenia rewrites its config whole on every start, from the
  settings it knows, its descriptions as comments after each value: armcade edits it while Xenia is closed.
- Profile: Xenia opens a dialog no pad answers on every start while it loads none ("No Profiles Found", then a
  gamertag to type), and games cannot save without one signed in. Before each run (`Preparer`), when no Account in
  the content folder (`[Storage] content_root`, else `content/`) decrypts, armcade writes a profile named `Armcade`
  where Xenia reads one (`<XUID>/FFFE07D1/00010000/<XUID>/Account`, encrypted with XeKey 0x19 as Xenia's source
  ships it, written whole or not at all). Xenia makes its own Live-enabled; armcade's is offline, which playing and
  saving do not need. When player 1 has none of the profiles signed in (`[Profiles] logged_profile_slot_0_xuid`),
  armcade signs in the first: a content folder copied from elsewhere plays at once. A profile the user signed in is
  left alone. It also sets `[General] discord = false` and `check_for_updates = false`: once a day, with a newer
  release out, Xenia held the game behind an update dialog no pad answers.
- Settings, for Xenia or a game: `render_scale` → `[GPU] draw_resolution_scale_x` and `_y` alike, 1–3 (Xenia takes
  up to 7; past 3 no handheld GPU keeps a game playable); `language` → `[Console] user_language` (13 languages:
  `pt-PT` is its one Portuguese, `zh-TW` and `zh-CN` its two Chinese); `aspect_ratio` (`4:3`, `16:9`) →
  `[Console] widescreen`, the console's own switch, which games follow. Own: `upscaler` (`bilinear`, `cas`, `fsr`)
  → `[Display] postprocess_scaling_and_sharpening`, empty being its default, bilinear; `antialiasing` (`off`, `fxaa`,
  `fxaa_extreme`) → `[Display] postprocess_antialiasing`, empty or `none` being off; `anisotropic_filtering` (`auto`,
  `off`, `2`–`16`) → `[GPU] anisotropic_override`, whose values are steps (`-1` the game's own, `5` 16x).
  `async_shaders` → `[GPU] async_shader_compilation`: while it builds a shader Xenia goes on drawing without it, which
  may show garbage; `off` stops the game instead. Own: `accurate_rounding` → `[GPU] alu_round_toward_zero`, the
  console's rounding, which Turnip has no mode for and Xenia then emulates; `off` breaks the geometry of some games.
- Controller: none to set. Xenia gives player 1 the first SDL pad, which in a game Steam launched is its virtual
  one; its in-game menu opens on Guide, which Steam keeps.
- Launch: `--storage_root=<root> --fullscreen=true <game>`. When the game exits, Xenia goes back to its game list
  (with `--unattended` it would exit, but that also dismisses every in-game dialog): Steam's "Exit game" closes it.
- On an Adreno 8xx it runs with `TU_DEBUG=sysmem`, unless `TU_DEBUG` is already set: with Turnip's tiled drawing, on
  the Odin 3, Forza Horizon 2 hung the GPU ("Graphics device lost") in half the starts of one round and Blur in 2 of 2;
  without it, neither did (8 and 7 starts).
- Games with defaults of their own (`xeniaProgram.games`): Blur `async_shaders off` (noise over the picture for some
  frames, its post-processing missing), Forza Horizon 2 `accurate_rounding off` (about 6 ms of GPU a frame on the
  Odin 3). A game is added once seen to work so.

### Xendroid+ (Xbox 360)

- Source: [Xendroid+](https://github.com/phforner0/Xendroid-Plus), an Android fork of Xenia Edge tuned for Adreno GPUs.
  It publishes no Linux build: [`armcade-dev/xendroid-plus-linux`](https://github.com/armcade-dev/xendroid-plus-linux)
  builds its core as an aarch64 AppImage. `xbox360` defaults to it there, and to Xenia Edge on x86_64;
  `systems use xbox360 xenia-edge` goes back to Edge, `games use` for one game.
- Why: on the Odin 3 it draws Forza Horizon 2 at 30 fps with the GPU at 42 % (Xenia Edge: 22.5 at 99 %), and Blur at the
  same 30 with 42 % instead of 95 %.
- As Xenia Edge (`xeniaProgram`) in its games, settings, launch and `TU_DEBUG=sysmem`, but for its storage
  root, `~/.local/share/Xendroid-Plus`: its config has the same name, and each drops the settings it does not know
  from the file. The profiles, saves and installed content are Edge's: before each run `[Storage] content_root` is
  given Edge's content folder, unless set. Forza Horizon 2's save went Xendroid+ → Edge → Xendroid+ with nothing lost.
- `accurate_rounding` reaches its vertex shaders alone.
- `anisotropic_filtering 16` with `antialiasing fxaa` costs little on the Odin 3: Forza Horizon 2 stays at 30 fps and
  Blur at 60, the GPU 1 to 4 points busier.
- `frame_rate` (`30`, `60`), of some games alone (`fps60`: Blur) → a patch of the game's code in `patches/`, one file
  for each of its versions, which Xendroid+ applies when the hash of the game's default.xex is the file's. Blur runs at
  60 fps on the Odin 3, the GPU at 72 %. A game is added once seen to keep 60. The addresses come from
  [game-patches](https://github.com/xenia-canary/game-patches), whose files have no license, so armcade ships none.
- Games with defaults of their own: Blur `async_shaders off`, as on Xenia Edge. Forza Horizon 2 needs none; Xendroid+
  brings settings of its own for it and other games.
