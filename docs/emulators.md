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
	Specs(q SpecQuery) []setting.Spec               // q: system, optional game, device
	Apply(ctx context.Context, r ApplyRequest) error // writes managed keys only; preserves everything else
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

```go
type Spec struct {
	Key      setting.Key  // shared ("render_scale") or adapter-prefixed ("dolphin.gecko_60fps")
	Kind     Kind         // Bool, Int, Enum
	Min, Max int
	Options  []string
	Default  any
	Scope    Scope        // Global, Emulator, EmulatorOrGame, GameOnly
	Systems  []systems.ID // limited to some of the emulator's systems (empty = all)
}
```

| Setting | Scope |
|---|---|
| `language`, `region`, `achievements`, `hardcore`, `emulator.<system>` | Global |
| Controller base mapping, `channel` | Emulator |
| `render_scale` | Emulator or game |
| `widescreen` | Emulator or game; offered for a game only where a patch exists (`Specs` gets the game) |
| `controls` (Wii Remote profile) | Emulator or game, Wii only |
| `dolphin.gecko_*` | Game only |

Rules:

- A key is shared only when at least two emulators have the concept; anything else is adapter-prefixed.
- No raw emulator keys in v1.
- Settings are written **when they change**, not at launch
  (see [writes](architecture.md#writes-happen-when-things-change)).
- Per-game overrides go into the emulator's own per-game files (ARMSX2 `gamesettings/`, Dolphin
  `GameSettings/<ID>.ini`, Eden's per-game config): the global config stays global and starting the emulator by
  hand respects them. A setting the emulator cannot store per game is passed as a launch argument when the emulator
  allows it (Dolphin `-C`); otherwise it is not offered per game.
- `unset` removes the override from the per-game file (and the file when it becomes empty).
- INI editing preserves unmanaged keys, comments and order.
- A managed key changed inside the emulator's own UI is overwritten at the next re-apply; the UI says which
  settings Armcade controls.

## System files (BIOS, keys, firmware)

Armcade never downloads them. It identifies the ones the user dumped from their own console and points each
emulator at them.

| Emulator | Files | Used from | Required |
|---|---|---|---|
| ARMSX2 | PS2 BIOS (`SCPH-*.BIN`, 4 MB; `.NVM`/`.MEC` if present) | Its `bios` folder (`[Folders] Bios` is configurable) + `[Filenames] BIOS` | Yes |
| Dolphin | — (GameCube IPL optional) | — | No |
| Eden | `prod.keys`, `title.keys`, firmware (`.nca`) | `~/.local/share/eden/keys/`, `nand/system/Contents/registered/` | Yes; keys must match or be newer than firmware |

The user keeps them in one folder (`armcade config set system_files.dir <dir>`; per emulator with `--emulator`).

1. **Identify by content**, never by name alone (dumps get renamed):
   - `prod.keys`: only `name = hex` lines, including `header_key`; `title.keys`: only `<32 hex> = <32 hex>` lines.
   - Firmware: a folder with at least 20 `.nca` files (a dump holds hundreds; a game folder a handful). NCA names
     carry no version: it stays "unknown" unless a known-hash table gives it, and `firmware_outdated` is only
     raised with both versions known.
   - PS2 BIOS (later): its ROMDIR / `ROMVER` entry (version, region).
2. **Point** each emulator at them when the folder changes or an emulator is installed (later also `doctor`),
   idempotently: through its config where the path is configurable (ARMSX2 `[Folders] Bios`), with symlinks where
   it is fixed. Eden: `keys/prod.keys` and `keys/title.keys` link to the found files, and one link per firmware NCA
   in `nand/system/Contents/registered/`. Armcade owns the symlinks there and replaces or removes them to match the
   folder; emulators write regular files, which are never removed (one in the way of a link is kept as `.bak`).
   To validate on a device: Eden reading firmware NCAs through symlinks.
3. **Check** in `emulators list|show`, `games show` and before each `run` (read only) → `system_files_missing` /
   `firmware_outdated`. Requirements can depend on the game (a DSi BIOS only for DSi games).

`games list` reports system files it sees in a game folder, so the plugin can suggest that folder.

Never logged, never uploaded; the user's originals are never modified.

## Sources, channels and versions

Devices never query GitHub's API or emulator websites. Emulator versions are data published by Armcade, not code
in the CLI. Same split as Homebrew (git repos as source of truth, a generated static JSON API at
`formulae.brew.sh/api/…`) and Scoop (one manifest per app with its own update rules).

**Source of truth: repo `armcade-dev/emulators`**, one file per emulator: how to detect new upstream versions and
the known versions with their sha256.

```yaml
# emulators/eden.yaml
name: eden
upstream:                        # how the Action finds new versions (like Scoop's checkver/autoupdate)
  type: forgejo
  repo: https://git.eden-emu.dev/eden-emu/eden
  assets: {aarch64: 'Eden-Linux-.*-aarch64-clang-pgo\.AppImage$'}
versions:
  - version: v0.2.1
    channel: stable
    tested: true                 # checked on a device before merging
    min_api: 1                   # oldest CLI contract that can configure this version
    builds:
      - {arch: aarch64, url: 'https://…/Eden-Linux-v0.2.1-aarch64-clang-pgo.AppImage', sha256: '…', size: 61234567}
  - version: nightly-2026-11-11
    channel: nightly
    tested: false
    builds: [...]
```

**Published: one static file generated by CI**, served with GitHub Pages under `armcade.dev` (the rest of the site
stays free for the website and docs): `https://armcade.dev/api/v1/emulators.json`, every emulator with its versions
and builds. One request gives the client everything; the file stays small (a handful of emulators). `v1` is the API
schema version; other resources (e.g. `systems.json`) can be added under it later.

| Piece | How |
|---|---|
| Client | `emulators update --check` fetches the index with `If-None-Match`, keeps the last copy in `state/emulators-index.json`, compares installed versions and picks the build by `arch` (aarch64 and x86_64, from `internal/platform`) and, where it matters, `page_size`. No API rate limits, no asset-name parsing on devices |
| Offline | `emulators list` and `update --check` use the cached copy and say it may be stale. Nothing is embedded in the binary: without network no emulator could be downloaded anyway |
| Compatibility | The CLI ignores versions whose `min_api` is above its own `api`, so updating the index never breaks devices with an older CLI. What the binary carries is code: adapters and the version range each one knows |
| Downloads | From the upstream URL (GitHub release assets come from its CDN, outside the API rate limit; Dolphin's `dl.dolphin-emu.org` build URLs download directly, only its web pages block automated clients), verified against the sha256 |
| Maintenance | A scheduled GitHub Action in `armcade-dev/emulators` follows each `upstream` rule with its own token, downloads new builds, computes sha256 and opens a PR. Nightlies merge automatically as `tested: false`; stable entries are merged after a device check |
| Later | Sign the generated JSON (Homebrew serves signed `.jws.json` indexes); mirror an emulator (e.g. Cloudflare R2 behind `dl.armcade.dev`) only if upstream drops builds Armcade relies on |

The sha256 exists even for emulators that publish none.

| Need | Design |
|---|---|
| Channel | `channel` is an emulator setting: `stable` (tested with Armcade, merged after a device check) or `nightly` (added automatically by the Action, `tested: false`; the UI warns "development build, not tested with Armcade") |
| Specific version | `emulators install <name> --version <v>`: stays until changed |
| Rollback | Versions installed side by side (`emulators/<name>/<version>.AppImage`, last 2–3 kept) with a `current` link; `emulators use <name> <version>` switches it |
| Config format changes | Each adapter declares the version range it knows; outside it, it applies what it can and `doctor`/the UI warn that some settings may not apply |
| Build not in the index | `emulators install <name> --from <url|file>`: sha256 computed locally, marked **unverified** |
| Version per game | Later: a game-scope `emulator.version` setting `run` would use to pick the AppImage |

## Emulators

### ARMSX2 (PS2)

- Source: GitHub releases, AppImage `Linux-arm64-{4K,16K}-pages` chosen by kernel page size; upstream publishes a
  sha256 per asset. Upstream nightlies come out near daily: `nightly` channel only.
- Config: `~/.config/ARMSX2/inis/PCSX2.ini`; RetroAchievements token in `inis/secrets.ini`.
- Launch: `-nogui -batch -fullscreen -- <game>`.
- Uses the system Vulkan driver (no bundled Mesa).

### Dolphin (GameCube, Wii)

- Source: official development builds, arm64 AppImage downloaded directly from `dl.dolphin-emu.org/builds/…`
  (the URLs work; only the website pages block automated clients). URLs and sha256 are added to the emulator index
  by hand. Uses the system Vulkan driver (no bundled Mesa).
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

- Source: Forgejo releases (publishes `.zsync` per variant).
- Config: `~/.config/eden/qt-config.ini`; keys and firmware under `~/.local/share/eden/`.
- Launch: `-f -g <game>`; environment `VK_LOADER_DRIVERS_DISABLE=*lvp*` (its bundled Mesa otherwise picks
  llvmpipe).
- No RetroAchievements (no Switch sets).
