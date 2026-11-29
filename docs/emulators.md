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

Adding a second emulator for a system means a new adapter, not new knowledge about BIOS or game files. The default
emulator per system is a global setting (`emulator.<system>`).

## Interfaces

Sketch; each interface is created with the first adapter that needs it.

```go
// internal/systems — one per system
type System interface {
	ID() ID                                   // "ps2", "gc", "wii", "switch"
	Match(path string) (GameFile, error)      // ErrNoMatch when the file is not a game of this system
	Identify(path string) (SystemFile, error) // kind, version (when knowable), region; by content
}

// internal/emulators — one per emulator
type Emulator interface {
	ID() string
	Systems() []systems.ID
	Build(idx Index, dev device.Info) (Build, error) // picks the build for this device (arch, page size)
}

type Configurable interface {
	Settings() []config.Setting                                       // what it takes, see Settings
	ApplySettings(userConfig string, values map[string]string) error // only the keys given; "" resets one
}

type Launcher interface {
	Command(r LaunchRequest) (Command, error) // args + extra env; pure, no writes
}

type SystemFilesUser interface { // not implemented by emulators without system files (Dolphin)
	Requirements() []Requirement // kind, optional; later cross-checks (Eden: keys ≥ firmware)
}

type SystemFilesLinker interface { // emulators that read system files from fixed places of their own
	LinkSystemFiles(userData string, files []systems.SystemFile) error
}

type ApplyRequest struct {
	Values  setting.Values           // effective values: device < global < emulator
	PerGame map[string]setting.Values // by game path; overrides written to the emulator's per-game files
	Account *retroachievements.Account
	Device  device.Info
}
```

The core checks optional interfaces with type assertions. RetroArch (one binary, many cores) would be modelled as
one emulator per core sharing a source; not designed yet.

## Settings

```text
device defaults (proposed by Armcade for the hardware)
  < global (Settings: language, achievements, hardcore, default emulator per system)
    < emulator (Emulators › Dolphin › Settings)
      < game (only settings whose scope allows it, only when the user overrides them)
```

Keys come from a small **vocabulary** (`internal/config`): concepts at least two emulators share, or armcade's own,
with every value any emulator may take. Each emulator **declares** what it takes (`Configurable.Settings`): the
vocabulary keys it supports, narrowed to its own values, default and native key, one entry per group of systems
whose values differ (Dolphin's GameCube and Wii languages); and keys only it has, unprefixed, set at its own layer.
`internal/settings` joins both:

```go
type Setting struct { // config.Setting
	Spec                       // Key, Kind (path, enum), Scopes, Options, Default, Help
	Systems []systems.ID       // empty: all of the emulator's systems
	Native  string             // for people: "qt-config.ini [System] language_index"
}
```

| Layer | Offered (`config specs [--emulator <e>]`) | A value is validated against |
|---|---|---|
| Global | The vocabulary's global keys | The vocabulary's values |
| Emulator | What the emulator declares at its layer | Its own values, exactly |
| Game (next) | What the game's emulator takes on its system | Same, for that system |

A key another layer takes is `setting_scope`; a vocabulary key the emulator lacks, `setting_unsupported`; a key no
one has, `not_found`. A value set above an emulator reaches it as its **closest** option (`config.Closest`, one
rule for every adapter): the value itself, or for a language one with the same base (`es-419` → `es-ES`); with none
close the emulator keeps its own. `config get` reports what each emulator takes:

```json
{"key": "language", "value": "es-419", "source": "global",
 "applied": [{"emulator": "eden", "value": "es-419", "exact": true},
             {"emulator": "dolphin", "systems": ["gc"], "value": "es-ES", "exact": false}]}
```

| Setting | Layers |
|---|---|
| `system_files.dir`, `updates.dir`, `language`, `region` | Global, emulator |
| `render_scale` | Emulator, game |
| `widescreen` (later) | Emulator, game; offered for a game only where a patch exists |
| `achievements`, `hardcore`, `emulator.<system>` (later) | Global |

Rules:

- No raw emulator keys yet; when they come (`eden:Section/key`), one clashing with a key armcade writes is refused.
- Values are armcade's own vocabulary, mapped by each adapter: `language` is a BCP 47 tag (`ja`, `en-US`, `es-ES`,
  `es-419`, `zh-CN`, …), `region` a name (`japan`, `usa`, `europe`, …), `render_scale` a whole multiple (`1`–`8`).
  A setting armcade holds no value for is never written, so what the user picks in the emulator's own UI stays;
  `unset` resets the emulator's key to its default.
- Settings are written **when they change**, not at launch
  (see [writes](architecture.md#writes-happen-when-things-change)).
- Per-game overrides go into the emulator's own per-game files (ARMSX2 `gamesettings/`, Dolphin
  `GameSettings/<ID>.ini`, Eden's per-game config): the global config stays global and starting the emulator by
  hand respects them. A setting the emulator cannot store per game is passed as a launch argument when the emulator
  allows it (Dolphin `-C`); otherwise it is not offered per game.
- `unset` removes the override from the per-game file (and the file when it becomes empty).
- INI editing preserves unmanaged keys, comments and order.
- A key armcade holds a value for and the user changes inside the emulator's own UI is overwritten at the next
  re-apply; `config get` says which settings Armcade controls. Armcade assumes the emulator is closed when it writes.

## System files (BIOS, keys, firmware)

Armcade never downloads them. It identifies the ones the user dumped from their own console and points each
emulator at them.

| Emulator | Files | Used from | Required |
|---|---|---|---|
| ARMSX2 | PS2 BIOS (`SCPH-*.BIN`, 4 MB; `.NVM`/`.MEC` if present) | Its `bios` folder (`[Folders] Bios` is configurable) + `[Filenames] BIOS` | Yes |
| Dolphin | — (GameCube IPL optional) | — | No |
| Eden | `prod.keys`, `title.keys`, firmware (`.nca`) | `~/.local/share/eden/keys/`, `nand/system/Contents/registered/` | Yes; keys must match or be newer than firmware |

The user keeps them in one folder (`armcade config set system_files.dir <dir>`; per emulator with `--emulator`).
Symbolic links in it are followed (a BIOS folder often links to dumps kept elsewhere); hidden entries are skipped.

1. **Identify by content**, never by name alone (dumps get renamed):
   - `prod.keys`: only `name = hex` lines, including `header_key`; `title.keys`: only `<32 hex> = <32 hex>` lines.
   - Firmware: a folder with at least 20 `.nca` files (a dump holds hundreds; a game folder a handful), or a `.zip`
     listing as many, as firmware is usually shared (only its central directory is read; a folder wins over a zip).
     A zip is extracted once, flat, into `~/.local/share/armcade/system-files/<kind>-<id>/` (`id` from its path, size
     and modification time; a newer dump replaces the older extraction) and linked from there. NCA names carry no
     version: it stays "unknown" unless a known-hash table gives it, and `firmware_outdated` is only
     raised with both versions known.
   - PS2 BIOS (later): its ROMDIR / `ROMVER` entry (version, region).
2. **Point** each emulator at them when the folder changes or an emulator is installed (later also `doctor`),
   idempotently: through its config where the path is configurable (ARMSX2 `[Folders] Bios`), with symlinks where
   it is fixed. Eden: `keys/prod.keys` and `keys/title.keys` link to the found files, and one link per firmware NCA
   in `nand/system/Contents/registered/`. Armcade owns the symlinks there and replaces or removes them to match the
   folder; emulators write regular files, which are never removed (one in the way of a link is kept as `.bak`).
   Eden reads firmware NCAs through these links (validated on x86_64 with firmware 21.2.0).
3. **Check** in `emulators list|show`, `games show` and before each `run` (read only) → `system_files_missing` /
   `firmware_outdated`. Requirements can depend on the game (a DSi BIOS only for DSi games).

`games list` reports system files it sees in a game folder, so the plugin can suggest that folder.

Never logged, never uploaded; the user's originals are never modified.

## Game updates and DLC

Armcade never installs them into an emulator's NAND. The user keeps them in one folder (`armcade config set
updates.dir <dir>`; per emulator with `--emulator`) and each emulator that can load them from a folder is pointed
at it when the setting changes:

| Emulator | How |
|---|---|
| Eden | `[UI] Paths\external_content_dirs` in `qt-config.ini`, as its only entry (Armcade owns the list). Eden scans it, subfolders included, when it boots a game (validated with updates on x86_64) |

`games list` attaches only the updates and DLC found next to their game; the ones in `updates.dir` are the
emulator's business.

## Sources and versions

Armcade stores no list of versions: they are read from each emulator's own releases when installing. The
**catalog** (`internal/catalog/catalog.json`, embedded in the binary) only says where builds come from: the forge
that publishes the releases and, per `arch`, which release asset is the AppImage.

```json
"eden": {
  "upstream": {"type": "forgejo", "url": "https://git.eden-emu.dev", "repo": "eden-emu/eden"},
  "assets": {
    "aarch64": "^Eden-Linux-.+-aarch64-clang-pgo\\.AppImage$",
    "x86_64": "^Eden-Linux-.+-amd64-clang-pgo\\.AppImage$"
  }
}
```

| Piece | How |
|---|---|
| Install | `emulators install <name>` asks the forge API for the latest stable release (no draft, no prerelease), or the one tagged `--version <tag>`, picks the asset for the device's `arch`, downloads it from upstream, checks it is an ELF for that `arch` and records its sha256. When that version is still installed, it becomes current again without a download |
| Forges | One `upstream.Releases` implementation per `type`: `forgejo` today; `github` with the first emulator released there. Rate limits are no issue: one API call per install |
| Integrity | HTTPS from upstream plus the ELF check. Eden publishes no checksums; its `.zsync` files carry a SHA-1 that could be checked later |
| Remote catalog | Read through `catalog.Source`. Serving the same JSON from `armcade.dev` (ETag, last copy in `state/`) replaces `catalog.Embedded` without touching callers, so a new emulator or a renamed asset needs no CLI release. `schema_version` guards format changes; unknown fields are ignored |
| Offline | Only installing reads the catalog and the network; `list` and `run` never do |

| Need | Design |
|---|---|
| Channel | Latest stable release only. Later, a `channel` emulator setting (`stable` / `nightly`) for emulators whose nightlies matter |
| Specific version | `emulators install <name> --version <tag>` |
| Rollback | Versions installed side by side (`emulators/<name>/<version>.AppImage`, read-only so no self-updating AppImage can change one) with a `current` link; `emulators use <name> <version>` switches it. `emulators remove <name> [--version <v>]` deletes one version (not the current one) or all; the emulator's own config, saves and NAND stay |
| Config format changes | Each adapter declares the version range it knows; outside it, it applies what it can and `doctor`/the UI warn that some settings may not apply |
| Build not upstream | `emulators install <name> --from <file> [--version <name>]`: sha256 computed locally |
| Version per game | `games use <path> <emulator> <version>`: `run` uses (and installs if needed) that AppImage for the game, `current` stays as it is |

## Emulators

### ARMSX2 (PS2)

- Source: GitHub releases, AppImage `Linux-arm64-{4K,16K}-pages` chosen by kernel page size; upstream publishes a
  sha256 per asset. Upstream nightlies come out near daily: `nightly` channel only.
- Config: `~/.config/ARMSX2/inis/PCSX2.ini`; RetroAchievements token in `inis/secrets.ini`.
- Launch: `-nogui -batch -fullscreen -- <game>`.
- Uses the system Vulkan driver (no bundled Mesa).

### Dolphin (GameCube, Wii)

- Source: official development builds, arm64 AppImage downloaded directly from `dl.dolphin-emu.org/builds/…`
  (the URLs work; only the website pages block automated clients): needs an upstream type for its build list. Uses
  the system Vulkan driver (no bundled Mesa).
- RetroAchievements not supported yet: the AppImage cannot reach HTTPS hosts (no CA bundle, see
  [RetroAchievements](retroachievements.md#dolphin)).
- Config: `~/.config/dolphin-emu/` (`Dolphin.ini`, `GFX.ini`, `GCPadNew.ini`, `WiimoteNew.ini`, `Hotkeys.ini`,
  `RetroAchievements.ini`, `Profiles/`), `~/.local/share/dolphin-emu/GameSettings/`, Wii language in the NAND's
  binary `SYSCONF` (`IPL.LNG`).
- Launch: `-b -e <game>`; `-C <System>.<Section>.<Key>=<Value>` for one-run overrides.
- Controller: bundled SDL3 names Steam's virtual pad `SteamOS Handheld Controller`; Y axes inverted.
- Gecko codes enabled by name without the `[author]` suffix; in hardcore only
  `[Gecko_RetroAchievements_Verified]` codes are allowed.

### Eden (Switch)

- Source: Forgejo releases at `git.eden-emu.dev` (its GitHub mirror is blocked by a DMCA notice); assets served from
  `stable.eden-emu.dev`, `clang-pgo` variant (upstream's recommendation), `.zsync` per variant.
- Config: `~/.config/eden/qt-config.ini` (Qt INI: string values are written quoted, so commas and non-ASCII
  survive); keys and firmware under `~/.local/share/eden/`.
- Settings: `language` → `[System] language_index`, `region` → `region_index`, `render_scale` →
  `[Renderer] resolution_setup` (Eden's enum indexes, each with `\default=false`, which Eden needs to read a stored
  value; `unset` removes both). Its fractional and experimental scales are not offered.
- Launch: `-f -g <game>`; environment `VK_LOADER_DRIVERS_DISABLE=*lvp*` (its bundled Mesa otherwise picks
  llvmpipe) and `DISABLE_AUTO_UPDATES=1` (its AppImage otherwise updates itself in place through zsync, turning the
  installed version into the latest one).
- No RetroAchievements (no Switch sets).
