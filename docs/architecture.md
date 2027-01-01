# Architecture

Armcade has two parts in two repos:

- **`armcade`** (this repo): a Go CLI that installs and configures emulators, recognises games and runs them. It
  knows nothing about Steam and keeps no list of games.
- **[`armcade-decky`](https://github.com/armcade-dev/armcade-decky)**: a [Decky](https://decky.xyz/) plugin that
  provides the UI and everything Steam: the game folders the user picked, shortcuts and artwork.

A Steam shortcut starts a plain process outside Decky, so whatever a game needs at launch lives in one static binary
that the shortcut calls directly. Without Steam, the same binary works from a terminal, over SSH or from another
frontend (ES-DE).

Related docs: [CLI](cli.md) · [Emulators, settings and system files](emulators.md) ·
[RetroAchievements](retroachievements.md).

```text
┌──────────────────────────── Steam (game mode) ────────────────────────────┐
│  Plugin frontend (TS/React)  ── UI, translations, SteamClient API,         │
│          ▲                      shortcuts, SteamGridDB artwork            │
│          │  callable / events (Decky)                                     │
│          ▼                                                                │
│  Plugin backend (Python)     ── runs the CLI, relays progress,            │
│                                 stores plugin settings (folders, SGDB key) │
└──────────┬────────────────────────────────────────────────────────────────┘
           │ armcade <cmd> --json
           ▼
┌─────────────── armcade (Go, ~/.local/share/armcade/bin/armcade) ──────────┐
│  systems (recognise games) · emulators (adapters) · settings              │
│  system files · retroachievements · run                                   │
└───────────────────────────────────────────▲───────────────────────────────┘
                                            │ shortcut: armcade run <path>
                                     Steam "Play"
```

## Responsibilities

| | `armcade` (CLI) | Plugin |
|---|---|---|
| Emulators | Install, update, rollback, configure | UI |
| Settings, per-game overrides | Validate, write emulator configs | UI |
| RetroAchievements | Sign in, write the token into every emulator | Login form |
| System files | Recognise the files the user picks, install copies where each emulator reads them, check before running | File browser |
| Game updates, DLC | Point emulators at `updates.dir` | UI |
| Games | `games list <path>…`: candidates by name, streamed; `--long`: recognised, with their files and size; `games show`: what runs them; `games prepare`: makes one ready for an emulator that needs it | Which folders; shortcut per game (add, rename, remove); when to prepare, and its progress |
| Run | `run <path>`: check, clean environment, `exec` | Put `run <path>` in the shortcut |
| Artwork | — | SteamGridDB search, resize, `SetCustomArtworkForApp` |
| Launch errors | `run --last` | Listen for the game stopping, toast the translated error |

The CLI never produces UI or translated text and never calls Steam. The plugin never decides what a file is, how a
game starts or what a setting means.

### Plugin UI

Built from Steam's own components (`@decky/ui`), so it looks native and works with the controller:

- Quick access panel: status, **Sync**, update notices, "Open Armcade".
- Full page (`routerHook.addRoute`) with a Steam-settings-like sidebar (`SidebarNavigation`): Games (folders via the
  loader's file picker), Emulators (channel, version, settings, system files), RetroAchievements (user + password in
  a `TextField` with `bIsPassword`), Settings (SteamGridDB key, system files folder).
- Native controls (`ToggleField`, `SliderField`, `Dropdown`, `Tabs`, `ProgressBar`), dialogs (`showModal`: "Remove
  Armcade", Dolphin insecure HTTP warning), controller navigation (`Focusable`, `FooterLegend`), `toaster.toast`.
- Optional "Armcade settings" entry on a game's page (`routerHook.addPatch('/library/app/:appid', …)`): it patches
  Steam's React tree and can break with Steam updates, so it must degrade to nothing.
- Event listeners registered in `definePlugin`, not in panel components (events are dropped when nobody listens).
- To check on the device: the on-screen keyboard when a plugin `TextField` gets focus.

### CLI packages

Planned layout; each package is created with the first feature that needs it.

| Package | Purpose |
|---|---|
| `internal/cli` | Cobra commands; JSON / JSON-lines / text output |
| `internal/state` | Atomic JSON files |
| `internal/systems` | One per system: recognise games by content |
| `internal/titles` | Clean game titles from file names: region, revision and disc tags |
| `internal/archive` | The game an archive holds, a zip or a 7z (`bodgit/sevenzip`) with one file: recognising and hashing read it through here. Of 7z, only the codecs RetroArch opens |
| `internal/chd` | CHD disc images through libchdr (vendored, BSD-3, cgo): an `io.ReaderAt` of their 2048-byte sectors, whatever the disc (DVD, CD track) |
| `internal/rahash` | RetroAchievements hashes of game files through rcheevos' `rc_hash` (vendored, MIT, cgo): the hash emulators send, computed by the same code; CHD discs read through `internal/chd`'s libchdr, CSO and RVZ discs and zip entries (any `io.ReaderAt`) through a Go filereader |
| `internal/switchfs`, `internal/nup`, `internal/gcdisc`, `internal/iso9660`, `internal/xdvdfs` | Read-only file formats a system reads its games' identity from (Switch containers and NCA headers; a NUP file's packages; GameCube/Wii disc headers in Dolphin's formats; the file systems of CDs and DVDs and of Xbox discs, each an `fs.FS` built on `internal/imagefs`); they know nothing of armcade, so formats shared by several systems (ISO 9660, CSO, CHD) get one reader each; `internal/rvz` reads Dolphin's RVZ as the ISO it holds, for hashing |
| `internal/emulators` | Installed builds, atomic swap; one adapter per emulator |
| `internal/catalog` | The emulators: adapter, and how each is installed: origins publishing a file per arch (AppImage), commands in `PATH` (system) or an app ID (Flatpak); default per system and arch |
| `internal/upstream` | Forge release APIs (Forgejo), build per arch, downloads |
| `internal/ini` | Edits emulator INI files, keeping the lines Armcade does not manage |
| `internal/config` | Settings vocabulary |
| `internal/settings` | What each layer offers and accepts, joining the vocabulary with what each emulator declares |
| `internal/platform` | CPU architecture of the device and of executables |
| `internal/device` | Kernel page size, controller naming per bundled SDL, screens, language |
| `internal/retroachievements` | Login, token storage; a dump's hash as `rcheevos` computes it, cached per game; the web API's reads (a console's games, the account's progress, a game's achievements and unlocks), cached; the session that serves an invocation from those caches and stops asking after a failure; a set's story progress |
| `internal/check` | What stops an emulator, and a game, from running: read-only, as coded problems |
| `internal/run` | `armcade run <path>`; executes a game's preparation |
| `internal/proc` | All that differs per operating system about running programs: groups of processes that stop as one (Linux: scopes of the user's systemd), what runs, and a file's lock that says its holder is alive. Knows nothing of emulators |

## CPU architecture

The CPU architecture is an axis of the whole tool, not a detail of one feature: aarch64 first, x86_64 next.
`internal/platform` names it (`aarch64`, `x86_64`, as AppImages do) and every arch-dependent decision goes through it:

| Where | Depends on the architecture |
|---|---|
| Release | One static CLI binary per architecture; the plugin bundles all and copies the one for the device |
| Emulator catalog | Release file per `arch` (and `page_size` where it matters on aarch64) |
| `emulators install --from` | The AppImage's ELF architecture must match the device's |
| Adapters | Arch-specific arguments or environment come from `platform`, never from scattered checks |
| Which emulator | An emulator is offered when the catalog has a file for the device's arch (a system or Flatpak build, when it is found on the device), and each system's default is per arch, so a system can have its own emulator per arch (ARMSX2 on aarch64, PCSX2 on x86_64) |
| Installed builds | Named after their arch (`<name>-<version>-<arch>/`, `current-<arch>`): a folder shared or copied across architectures serves each with its own |
| `games list` | Not at all: game files are the same on every architecture |

## Games are paths

A game is its file, or its folder when its system dumps games as files: `armcade run <path>`,
`armcade games use <path> …`. There is no game registry and no discovery state; `games list <dir>` reads a folder
on demand and stores nothing. The only thing armcade keeps about a game is
the emulator (and a frontend's core) the user chose for it, in one file named after its path, like Claude Code's
project folders (dashes doubled, then slashes made dashes), written by `games use` and removed by `games use --default`.
A system's choice (`systems use`) is one file per system the same way. A multi-disc game is the path of its
playlist, `<name>.m3u` next to its discs, a file armcade writes when the game first runs: the one thing it writes in
a games folder, and only there (see [disc sets](cli.md#disc-sets)).

```text
/run/media/armada/SD/ROMs/switch/Mario-Kart.nsp
~/.config/armcade/games/-run-media-armada-SD-ROMs-switch-Mario--Kart.nsp.json
```

| Consequence | Accepted because |
|---|---|
| Moving or renaming a file makes it a new game for Steam (new shortcut: playtime, collections and Steam Input config stay with the old one) and drops its choice | ROM files rarely move once in place |
| An unplugged disk and a deleted file look the same (`game_missing`) | The plugin knows the path is under `/run/media/…` and can ask "is the card connected?" |
| The path goes into Steam's launch options | To validate: spaces and apostrophes survive Steam's argument splitting and ArmadaOS' rewrite |

## Formats

Emulators of one system may differ in the containers they read: Eden reads Switch packages and cards, Banana Native
only NUP files. So a system whose emulators differ gives each file it recognises a `Format` (`systems.File`), and
`Match` fills it from the content, as it does the system: a name says what a file is worth opening for, never what it
is, and a package renamed `.nup` must still go to Eden. An adapter declares the formats it reads (`FormatReader`;
none declared: every one), and a game's emulator is picked among those that read its file: its own choice, its
system's, then the default by system and format (`Builds.DefaultFor`; see
[what runs a game](emulators.md#emulators-installed-outside-armcade)). A system that gives no format (all but the
Switch family today) is unchanged: its emulators read every file of it.

## Contracts

| Between | Mechanism | Rules |
|---|---|---|
| Frontend ↔ backend | `callable` + `decky.emit` | Never raise: return the CLI envelope as is (Decky drops Python exception messages). Paginate big lists. |
| Backend → CLI | Subprocess per call, explicit env (no Decky `LD_LIBRARY_PATH`, `XDG_RUNTIME_DIR=/run/user/<uid>`) | [CLI output](cli.md#output): one envelope, JSON-lines for jobs, error codes from the catalogue. |
| Backend → frontend progress | Events with `job_id` + `seq` | No delivery or order guarantee: the backend keeps each job's process and last event; the UI asks the backend on mount. |
| CLI ↔ plugin version | `armcade version --json` → `{version, api}` | Each plugin release bundles one CLI version and checks `api`; error codes are part of the API. |
| `run` → user | `armcade run --last --json` + exit code | The frontend listens to `SteamClient.GameSessions.RegisterForAppLifetimeNotifications`; when an Armcade app stops, it asks for the last run result and toasts the translated error. |

**Text**: the CLI never produces translated text. JSON carries codes and parameters plus an English `message` for
logs and as a fallback for unknown codes; plain text output (terminal) is English.

**State**: armcade keeps as little as it can and never a copy of what is elsewhere. Settings live in each
emulator's config, system files in its folders, installed versions are the extracted AppImages on disk with a
`current` link, and its only files are one per game or system with a chosen emulator (see [On disk](#on-disk)). The
CLI keeps nothing in memory between calls. Writes go to a temp file in the same directory, `fsync`, `rename`, `fsync`
of the directory, so a reader never sees a partial file.

## Writes happen when things change

Armcade keeps no copy of what emulators already store: settings live in each emulator's config and system files
in its folders, written when the user changes them. At `run`, only the keys that keep an emulator's dialogs off the
game (quit confirmations, first-run wizards, update checks) are written, by adapters that need them (`Preparer`):

| Trigger | Written |
|---|---|
| `config set|unset` (emulator, later game) | The emulator's config / its per-game file |
| RetroAchievements login or logout | Account keys in every emulator that supports it |
| `emulators files add` | Copies in the emulator's folders |
| `run` (Eden, ARMSX2, PCSX2) | Their unattended keys, only when they differ |
| `run` (ARMSX2, PCSX2, PPSSPP) | The RetroAchievements account, when the emulator lost it (it signs out after a refused login) |
| `config set updates.dir`, `run` (PPSSPP) | Links on its memory stick to the DLC in `updates.dir`, only those missing or gone |
| `config set updates.dir`, `run` (Azahar) | Links on its SD card to the updates and DLC in `updates.dir`, only those missing or gone |
| `emulators open --games-dir` | The folders missing from the emulator's game list ([emulators.md](emulators.md#interfaces)) |

Known limitation: Armcade does not check whether the emulator is running. ARMSX2, PCSX2, Dolphin and Eden rewrite their
config on exit, so a change made while the game is open can be lost.

**Concurrent armcade runs are out of scope**, but for [preparing a game](#prepare), which takes minutes and has a
lock. Armcade assumes one invocation at a time: the plugin runs one command
after another and a game is launched from Steam, not while settings change. Two commands at once can still race
(a lost key in an emulator INI, the same build downloaded twice, `run` launching the version a concurrent install
was switching), and no protection against that is or will be implemented: it is a minor problem that should not
happen in practice, and guarding every cross-file write would cost more than it saves. Each file is written
whole, but commands are not atomic.

## Flows

### Sync (plugin)

1. For each folder the user picked: `armcade games list <dir> --long --json`; for the library, the folders of its
   shortcuts at once with `games list <dir>… --long --recursive=false --json`. A game's problems are its own
   (`problems`: a missing disc key) plus its system's (emulator not installed, system files missing) from one
   `armcade doctor --json`; they are shown to the user before its shortcut is added.
2. List Steam's shortcuts whose exe is Armcade's binary and map them to games by the path in their launch options.
   Steam is the source of truth for which shortcuts exist; the CLI stores nothing about them.
3. For each game without a shortcut:
   1. `AddShortcut(name, exe, startDir, launchOptions)` with **unquoted** paths → appid (Steam ignores the name and
      quotes paths itself). `launchOptions` = `run <path>`.
   2. `SetShortcutName`, `SetShortcutExe`, `SetShortcutStartDir`, `SetAppLaunchOptions`.
4. For shortcuts whose name differs: `SetShortcutName`. For shortcuts whose file is gone: `RemoveShortcut`, only when
   the folder that held it was listed (an unplugged card must not wipe its shortcuts).
5. Artwork (below), then `armcade doctor`.

Re-running sync converges: interrupted runs leave nothing to clean up, no Steam restart, no `shortcuts.vdf` editing.

### Artwork (plugin)

| Step | How |
|---|---|
| Search the game on SteamGridDB by `title` from `games list`, remember the match (user can correct it) | Frontend, `fetchNoCors` from `@decky/api` |
| Pick grid (600×900), wide (920×430), hero, logo: static, no NSFW/humor, PNG, user's language first | Frontend |
| Resize to Steam's sizes, base64 | Frontend (canvas) |
| `SetCustomArtworkForApp` | Frontend |
| SteamGridDB key, match per game, sha256 applied per Steam user | Backend, in the plugin's settings directory |

Resizing keeps each transfer to a few hundred KB, sent once per image. Without a key or network, games get text titles
and art arrives later. To validate: `fetchNoCors` against the SteamGridDB API and CDN.

### Run

Steam runs `~/.local/share/armcade/bin/armcade run <path>`. It checks, and only writes to install a missing
emulator:

1. File exists? → else `game_missing`.
2. Recognise the system by content → else `game_unknown`.
3. Pick the emulator, among those that read the file's [format](#formats): the one chosen for the game, else its
   system's, else the default on the device's arch; these two skip one that does not run this game (`GameSupporter`)
   → none: `format_unsupported` or `emulator_unsupported`.
4. Ask what stops the game (`check.Checker.Game`, the one question `run` and `games show` share): the emulator's and
   its core's problems (`system_files_missing`), the dump's own (`disc_key_missing`), and what the adapter needs of
   this game (`GameChecker`: Banana Native's `game_not_prepared`). A game of an emulator that is
   [preparing](#prepare) one is `prepare_busy`.
5. Emulator installed? → else its latest release is installed first, so a game runs on first use; a failed
   download is `download_failed`; a frontend's missing core likewise. Only once nothing else stops the game: nothing
   is downloaded for one that cannot run. The question is then asked again, as some answers need the installed build
   (`game_unsupported`: whether it has a host for the game). A version outside the adapter's known range or
   installed with `--from` is logged, not blocked.
6. Build the command (arguments + extra environment) from the adapter.
7. Drop `LD_PRELOAD` / `LD_LIBRARY_PATH` injected by the caller (Steam injects both); add the adapter's environment.
8. `exec` the emulator. CPU affinity is left to the OS: ArmadaOS wraps every launch in `armada-game-launch`, which
   resets affinity to its own per-game `cores` setting (all cores by default).

`run`'s only writes are its own: the result (path, emulator, timestamp, `started` or `failed`, error), a log line,
tidying up an emulator an older armcade installed (see
[sources and versions](emulators.md#sources-and-versions)), and the settings of an emulator installed outside armcade
before its first run (see [emulators installed outside armcade](emulators.md#emulators-installed-outside-armcade)).
`started` means handed to the emulator, not that the game ran: a crash right after shows only as the game
stopping. Any failure, at any step including `exec`, is recorded and exits non-zero. `exec` makes the emulator the
process the caller tracks (for Steam: focus, playtime, quit from Steam's menu). The one exception is a build that
runs from its AppImage (DuckStation): `run` stays as its parent until it exits, to unmount it after (see
[sources and versions](emulators.md#sources-and-versions)).

### Prepare

`armcade games prepare <path>` is the job for an emulator whose games run only once prepared on the device
(`GamePreparer`: Banana Native), with the emulator's own tool. Three parts, so that each knows one thing:

- The adapter describes (`Preparation`): the tool's command, the log it writes, the files it makes, what it cannot
  run beside, how a line of the log reads as progress and what the way it ended means. It starts nothing.
- `run.Executor` executes any such description: checks, start, the log followed into ordered progress, cancel,
  tidying up.
- `internal/proc` runs the tool in a group.

1. Recognise the game and pick its emulator as `run` does → one that prepares nothing: `prepare_unsupported`.
2. Take the lock, `~/.local/share/armcade/prepare-<adapter>.lock` (`proc.Lock`) → held: `prepare_busy`. The kernel
   drops it with the process, however it ends, so no stale lock stops the next prepare. `run` asks whether it is
   held, without taking it, before a game of that adapter: a prepare and a game do not fit in memory together.
3. Reclaim what an armcade that died left: its group, when it still runs, is stopped, and the files it noted in the
   lock's file are tidied. Where the group cannot be asked about or stopped, nothing is removed, as it may still
   be written, and nothing is prepared (`exec_failed`).
4. Install the emulator when missing, ask the adapter for the `Preparation` (its refusals of the game come here)
   and execute it in the group `armcade-prepare-<adapter>`: progress by step (`tools`, `import`, `code`, `extract`,
   `shaders`).
5. However it ends (done, failed, SIGTERM: `cancelled`, while the tool starts too), the group is stopped; unless
   the game is prepared, what the tool was writing is removed, and a pack it had moved aside to replace is put
   back. The files stay noted in the lock's file only if the group could not be stopped, for the next to reclaim.

Why a group: the tool starts programs in sessions of their own, which outlive it, armcade and a signal to its
process group, and would go on for minutes holding the memory and writing a pack nobody waits for. A group (a
control group) is what no process leaves by detaching, so stopping it reaches them all with no search for them.

Why a lock and a group: they answer two questions. The lock says an armcade is preparing (it dies with it); the
group says what that armcade started still runs (it outlives it). A prepare that takes the lock asks the second.
`run` asks the first on every launch, as it costs no process, and the second only when the lock's file still
names what a prepare was making: its armcade died, so `run` ends the group and tidies up before the game starts
(a group that does not stop: `exec_failed`, and the game is not started beside it; a packer started outside
armcade since: `prepare_busy`, and its files stay). Where groups cannot be asked
about, the note stays and each launch asks again.

A device whose user has no systemd to make groups prepares no game (`exec_failed`): without a group nothing could
promise to stop what was started.

`games show` then reads the game as ready through the same `GameChecker`: nothing records that a game was prepared.

### Emulators

- `armcade emulators open <name>`: the emulator with no game, started as `run` starts one (installed when missing,
  recorded, `exec`), from a shortcut the plugin makes for the occasion. Only an adapter whose interface a controller
  drives has one to open (`Openable`); another is `open_unsupported`.
- An emulator that makes files of its own from a game, and can make them again, says where (`FileGenerator`):
  they are no part of the game, but `games show` lists them (`generated`) and `games remove` deletes them first.
  Only what can be made again belongs there: never saves, nor the updates and DLC a user copied (`extras`).
- `armcade emulators install|update`: download the emulator's latest (or a given) upstream release for the device's
  architecture and replace the installed version: a build has one, which all its games run. Going back is
  installing an older one with `--version`. See [sources and versions](emulators.md#sources-and-versions).

### Distribution of the CLI

| Step | How |
|---|---|
| Build | Each `armcade` release publishes static binaries for every supported architecture (`make release`): `armcade-linux-aarch64`, `armcade-linux-x86_64`, named as `uname -m` names the architecture. libchdr (CHD images) and rcheevos (RetroAchievements hashes) are C, built with cgo: `zig cc` cross-compiles them against musl, so the binaries stay static; building needs `zig`. Pushing an annotated tag `vX.Y.Z` on `main` runs `.github/workflows/release.yml`: the CI checks, both builds, then a GitHub release with the binaries, `SHA256SUMS` and the version's `CHANGELOG.md` section as notes |
| Bundle | The `armcade-decky` CI downloads the CLI release it pins, checks its sha256 and puts it in the plugin zip's `bin/` (no Go build in the plugin, no `remote_binary`: works for every install path) |
| Install the plugin | Decky › Settings › General › Developer mode, then Developer › "Install Plugin from URL" (release zip) or "Install Plugin from ZIP File"; or unzip into `~/homebrew/plugins/`. Later: Armada Store catalog |
| Update the plugin | Not being in Decky's store, the plugin asks GitHub for its latest release once per session; a newer one shows in the quick access panel and Settings › About, and installs through Decky's own `utilities/install_plugin` (the store's route, not part of `@decky/api`): Decky prompts, checks the zip's sha256 from the release asset's `digest`, then replaces and reloads the plugin |
| Put the CLI in place | On load, the backend copies `bin/armcade-linux-<arch>` to `~/.local/share/armcade/bin/armcade` (temp file, `chmod 755`, `os.replace`) when none is there, it does not answer `version`, or the bundled one is newer; a development build bundled by the deploy script always goes in. The frontend does not sync shortcuts until that file exists |
| Update | Then the backend runs `armcade self update` once per load, so a CLI release reaches the device without a plugin release; the bundled CLI is the oldest the plugin keeps. Replacing is atomic (running games keep the old inode). Nothing checks `api` before updating yet: a breaking CLI release shows `api_mismatch` until the plugin catches up |
| Dev mode | The deploy script builds the CLI and copies it into the plugin's `bin/` |
| Without Decky | Copy the release binary to the stable path once (the README's Install); `armcade self update` keeps it up to date |

Shortcuts never point into the plugin folder: Decky deletes or replaces it on uninstall and update.
Decky's plugin store is out of scope (see [Out of scope](#out-of-scope-for-now)).

## On disk

```text
~/.config/armcade/                  # 0700
├── games/<path: - as --, / as ->.json # emulator (and core) chosen for one game; only for games with a choice
├── systems/<system>.json           # emulator (and core) chosen for a system's games; only for systems with one
└── secrets.json                    # RetroAchievements token: plain text, 0600
~/.local/share/armcade/
├── bin/armcade                     # stable path stored in every shortcut (copied there by the plugin backend)
├── emulators/<name>/               # the installed versions: nothing else records them
│   ├── <name>-<version>-<arch>/           # the installed version: its extracted AppImage, run as AppRun
│   ├── <name>-<version>-<arch>.AppImage   # instead, for a build that only starts from its AppImage (DuckStation)
│   ├── adopted                            # instead, for a system emulator: its first-run settings are set
│   └── current-<arch> -> <name>-<version>-<arch>
├── prepare-<adapter>.lock          # locked while a game is prepared for that emulator; holds what it is making
└── logs/                           # run results and job logs: the only trace when the plugin is absent
~/.local/share/retroarch/           # what RetroArch's builds share, from the libretro buildbot
├── assets/  info/  shaders/        # its resources
└── cores/<core>-<version>-<arch>/  # its libretro cores, one version each: the buildbot's date, or its own release's
```

Emulator configs stay in their usual locations (`~/.config/...`), written only by adapters. The plugin keeps its own
settings (folders, SteamGridDB key, artwork matches and applied sha256) in its Decky settings directory.

## Guarantees

- Games keep launching if Decky breaks or the plugin is uninstalled: shortcuts depend only on `bin/armcade`.
- A game's appid never changes while its file stays in place: the shortcut's exe and launch options are fixed (to
  validate: appid after `SetShortcutName`/`SetShortcutExe` across Steam restarts).
- Starting an emulator by hand gives the same config as starting it through `run`.
- Everything works over SSH (`armcade games list <dir>`, `armcade run <path>`).
- Removing Armcade is an explicit UI action (remove shortcuts, then `armcade self uninstall`): Decky's uninstall hook
  runs in the backend, which cannot call Steam's API.
- Armcade never downloads games, BIOS, keys or firmware.

## Validated on device

AYN Thor, ArmadaOS, Steam client `steamrtarm64`, Decky Loader v3.3.1 (official `PluginLoader-arm64` build),
2026-11-12, through Steam's CEF remote debugging (enabled on that device for development; it is an unauthenticated
local port and not something Armcade enables):

| Check | Result |
|---|---|
| `SteamClient.Apps` shortcut/artwork APIs and `GameSessions.RegisterForAppLifetimeNotifications` | Present |
| Two `AddShortcut` with the same exe | Distinct appids |
| `AddShortcut` arguments | Name ignored; paths quoted by Steam. Fixed with the `Set*` calls above. |
| Shortcut visible in the app store after `AddShortcut` | < 100 ms |
| `SetCustomArtworkForApp(appid, b64, "png", 0)` | 47 ms for a 2.6 MB PNG; written to `config/grid/<appid>p.png` (asset type 0 = portrait grid) |
| Persistence without restarting Steam | `shortcuts.vdf` updated immediately (add and remove) |
| Lifetime events for a launch that fails in < 1 s | `running` and `stopped` received for the same instance |
| `SteamAppId` / `SteamGameId` in the launched process | `SteamAppId` = the shortcut's appid (e.g. `4134649134`); `SteamGameId` = its 64-bit game ID |
| Launched process environment | User with supplementary groups, `XDG_RUNTIME_DIR`, session bus, seat; Steam injects `LD_PRELOAD` (overlay) and `LD_LIBRARY_PATH` (runtime) |

RetroAchievements checks: see [RetroAchievements](retroachievements.md#validated).

## Out of scope for now

- Detecting whether an emulator is running; stopping or killing emulators. (`games prepare` does both for what it
  must: it refuses beside a running Banana Native game, and stops the group it started its tool in.)
- Mounting external disks (`run` only reports the file missing).
- Shortcut icons (`SetShortcutIcon` reliability unclear).
- zsync / delta updates (full AppImage download).
- Post-run hooks (save backups): would need spawn + wait instead of `exec` ([roadmap](roadmap.md), 8 and 9).
- Decky plugin store: submission requires third-party testing on SteamOS (x86 Steam Deck) and a statement that
  generative AI did not write most of the code.
- Applying shortcuts without Decky (e.g. Steam Frame, where Decky is experimental). Driving Steam's CEF remote
  debugging would work but means relying on an unauthenticated local port.

## Open questions

- Game paths in launch options: quoting through Steam's argument splitting and ArmadaOS' rewrite to
  `armada-game-launch %command% …` (paths with spaces and apostrophes).
- Environment of a non-root Decky plugin on ArmadaOS (verify with the first `armcade-decky` build).
- Whether pinning emulators to the big cores helps at all (measure first; on ArmadaOS it would go through its
  per-game `cores` setting, not `taskset`).
- Whether Steam's overlay preload matters to any emulator once removed.
- Steam artwork asset types other than 0 (expected: 1 hero, 2 logo, 3 wide grid) and `SetCustomLogoPositionForApp`
  on shortcuts.
- Whether ArmadaOS and SteamOS on Steam Frame auto-mount external disks, and which file systems.
