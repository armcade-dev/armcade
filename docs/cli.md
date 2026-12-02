# CLI

`armcade <noun> <verb>`, built with [cobra](https://github.com/spf13/cobra).

## Commands

**v1** marks the first release; the rest come later. A game is its file path (`<path>`); Armcade keeps no list of
games (see [architecture](architecture.md#games-are-paths)).

```text
armcade
├── version                                   v1  {version, api, arch}
├── doctor                                    v1  each system's emulator and what stops it (as emulators list), a
│                                                 Vulkan driver, 1 GiB free for armcade's data; ok: nothing found
├── device show                               v1  detected arch, page size, language, controllers (joysticks),
│                                                 screens (connected outputs), Vulkan drivers
├── config specs|get <key>|set <key> <value>|unset <key> --emulator <e> [--system <s>] [--game <path>]
│                                             v1  an emulator's settings, read from and written to its own config
│                                                 (armcade stores none), shared by every build of its program
│                                                 (eden-nightly's are eden's); specs: what it takes, the values each
│                                                 accepts and the one it has (one call for a settings screen).
│                                                 --game: the game's own, over the emulator's; each value says
│                                                 where it comes from (from: game|emulator). --system: one of the
│                                                 emulator's systems, for a setting each holds on its own (Dolphin's
│                                                 GameCube and Wii languages); without it, set writes every system
│                                                 that takes the value and get fails when they differ
│
├── games
│   ├── list (ls) <dir> [--recursive] [--system <s>] [--all]   v1  recognise games and their system
│   ├── use <path> <emulator> | use <path> --default
│   │                                         v1  run this game with another emulator (installed by run when
│   │                                             missing); --default forgets it
│   └── show <path>...                        v1  system, emulator, effective settings, what is missing to run;
│                                                 several paths: {games: […]}, one entry per path in order, a path
│                                                 that cannot be shown as {path, error} (one process for a library)
│
├── systems
│   ├── list                                  v1  each system and the emulator its games run with (system's choice
│   │                                             or the catalog's default for the device)
│   └── use <system> <emulator> | use <system> --default
│                                             v1  run the system's games with an emulator unless a game has its own
│                                                 choice; --default forgets it
│
├── emulators
│   ├── list                                  v1  every emulator built for the device (eden, eden-nightly-gcc…) and
│                                                 its adapter: installed version, its icon (the file its AppImage
│                                                 carries, if any), problems
│   ├── show <name>                           v1  version, required system files (present, version, region)
│   ├── install <name> [--version <v>] [--from <file>]   v1  latest upstream release of that emulator, the one
│                                                 tagged <v>, or a local AppImage, replacing the installed one;
│                                                 a build's first install sets controller steam
│   ├── update [<name>] [--check]             v1  job: latest release of each emulator's own source, so a nightly
│                                                 stays a nightly; --check only reports (no name: every installed
│                                                 emulator); the old version is deleted
│   ├── files list <name>                     v1  system files it reads (key, required, accepts) and where it has them
│   ├── files add <name> <key>=<path>...      v1  install copies of picked files/folders where it reads them
│   └── remove <name>                         v1  delete the emulator; its config and saves stay
│
├── retroachievements (alias: ra)
│   ├── login --username <u>                  v1  password from stdin (one line); stores the token only; writes it
│   │                                             into every emulator that supports it (ARMSX2, PPSSPP), installed
│   │                                             or not: {user, score, softcore_score, emulators}
│   ├── status                                v1  signed_in, user, score and softcore_score (omitted offline), and
│   │                                             per emulator signed_in (with this account), achievements, hardcore
│   └── logout                                v1  signs every emulator out (achievements off), forgets the account
│
├── run <path>                                v1  checks, installs a missing emulator, builds the emulator
│                                                 command, exec
├── run --bios <system>                       v1  boots the system's BIOS with the emulator its games run with: the
│                                                 console's menu, where its own settings are (a PS2's language);
│                                                 emulator_unsupported when that emulator cannot (ARMSX2 can)
├── run --last                                v1  result of the last run (for the plugin's toast): path, emulator,
│                                                 at, status (started|failed), error
├── logs [--follow]                           v1  what armcade changed or ran (install, update, remove, files
│                                                 add, config set|unset, systems|games use, run): a line when each
│                                                 starts and one when it ends; logs/armcade.log, 1 MiB then
│                                                 armcade.log.1; --follow prints new lines until stopped (text only)
│
└── self uninstall --yes                      v1  deletes ~/.config/armcade and ~/.local/share/armcade: choices,
                                                  installed emulators, logs, this binary (later: secrets and the
                                                  accounts it wrote into emulators); emulators' own configs, saves
                                                  and keys stay; shortcuts are removed by the plugin first
```

Plus cobra's `help` and `completion`.

Global flags: `--json`, `--log-level`. Paths are always the XDG ones (`~/.config/armcade`, `~/.local/share/armcade`);
tests inject directories in code. Game paths, and the folder `games list` reads, are made absolute, cleaned and
resolved (`paths.Resolve`: `filepath.Abs`, then `filepath.EvalSymlinks`) before use, and the JSON gives them resolved:
a game is its path, so a file reached through a link (`/run/media/SANDISK` → `/run/media/armada/SANDISK`) must have
one path only. A path that does not resolve (a missing game) stays as given, made absolute, so `game_missing` names it.

The CLI knows nothing about Steam: shortcuts, artwork and the folders a user picked belong to the plugin.

Later candidates: `saves backup|restore`, CHD conversion, RetroAchievements hash check in `games show`.

### `games list`

Reads `<dir>` (recursive by default), recognises each game by content, not only by extension (an `.iso` can be PS2,
GameCube, Wii or PSP), and stores nothing. A game can be a folder, for systems that dump games as their files
(`systems.DirSystem`): it is listed as one game, even without `--recursive`, and never walked into.

```json
{"path": "/run/media/armada/SD/ROMs/switch/Mario Kart 8 Deluxe.nsp",
 "system": "switch", "title": "Mario Kart 8 Deluxe", "emulator": "eden", "emulator_choice": "default",
 "identity": "switch:0100152000022000", "extras": [],
 "problems": [{"code": "system_files_missing",
               "params": {"emulator": "eden", "keys": ["prod_keys", "firmware"]}}]}
```

`emulator` is what `run` would use: `emulator_choice` says why (`game`, `system` or `default`, see `games use` and
`systems use`). `problems` lists what `run` would
have to solve or fail on today (`emulator_missing`, which `run` installs;
`system_files_missing`, `firmware_outdated`), with the same codes and params as the errors, so the user sees them
before playing. Empty
when the game is ready. `emulators list` reports the same problems per emulator.

| Case | Result |
|---|---|
| BIN/CUE | The `.cue`; its `.bin` files are not listed |
| Multi-disc | The `.m3u` when present, else disc 1 with the others in `discs` |
| Switch update / DLC | Listed under the base game's `extras` (title ID suffix `000` = base); an XCI needs keys for its ID; without its game in the folder, skipped as `no_base_game` |
| Region or revision duplicates | Each file is its own game |
| Unrecognised file | Not listed; `--all` adds `skipped: [{path, reason}]` (`unknown`, `no_base_game`, `unreadable`) |
| BIOS, keys, firmware | Skipped as `unknown` (they are installed with `emulators files add`) |

`title` is the file name without region, revision and disc tags, as stores write it: No-Intro's and Redump's
trailing article back in front and their ` - ` as `: ` (`Legend of Zelda, The - The Wind Waker (Europe)` → `The
Legend of Zelda: The Wind Waker`); capitals stay as they come. The plugin uses it for the shortcut name and the
artwork search.

## Output

stdout carries the result, stderr carries logs. Exit code 0 on success, 1 on error, 2 on usage error.

With `--json`, every command prints one envelope:

```json
{"ok": true, "data": {...}}
{"ok": false, "error": {"code": "game_missing",
                        "params": {"path": "/run/media/armada/SD/ROMs/gc/F-Zero GX.rvz"},
                        "message": "Game file not found"}}
```

Jobs (`emulators install|update`, and `run` when it installs; later `games list`) print JSON-lines: progress lines
first, the envelope last.

```json
{"type": "progress", "step": "download", "item": "eden", "progress": 0.25}
{"ok": true, "data": {...}}
```

- One line per whole percent; `progress` stays 0 when the size is unknown. The plugin backend adds its own job ID
  and sequence when relaying them to the frontend (one process per job).
- Without `--json`, progress goes to stderr as text every ten percent (`downloading Eden v0.2.1: 30%`), so a
  `run` that installs a missing emulator shows it too. Steps today: `download`.

Jobs stop cleanly on SIGTERM (partial downloads removed, `cancelled`).

- `data` is always an object, lists inside a named field (`{"emulators": […]}`), so a result can grow without
  breaking the plugin. `internal/cli/testdata/contract/` holds the exact output of each command, checked by a test:
  changing one of those files is changing the contract.
- `code` + `params` are the contract: the plugin turns them into text in the user's language. So are setting keys
  and option values; `help` and `message` are English for terminals and logs.
- `message` is English, for logs, terminals and as a fallback for codes the plugin does not know.
- Codes are versioned with `api` in `armcade version --json`.
- Secrets (passwords, tokens) are read from stdin, never from arguments, and never logged.

## Error codes

| Code | Params | When |
|---|---|---|
| `usage` | `detail` | Invalid command, flag or argument |
| `not_found` | `kind`, `id` (`emulator` for a version) | Unknown emulator, version, setting or file |
| `game_missing` | `path` | The game file does not exist (moved, renamed, disk unplugged) |
| `game_unknown` | `path` | The file is not a game of any supported system |
| `game_unidentified` | `path` | A game whose identity cannot be read (no title ID, no keys to read it): it has no settings of its own |
| `not_a_game` | `path`, `kind` | An update or DLC: it is played through its game |
| `emulator_missing` | `emulator` | Emulator not installed |
| `emulator_unsupported` | `emulator`, `system` or `arch` | The emulator does not run that system's games or on this device (no `emulator`: none does) |
| `arch_mismatch` | `emulator`, `expected`, `actual` | An emulator build for another CPU architecture |
| `invalid_file` | `emulator`, or `key` and `path` | The file to install is not an AppImage (ELF executable), or not what its system file key says |
| `version_invalid` | `version` | A version name that cannot name a file |
| `system_files_missing` | `emulator`, `keys` | BIOS / keys / firmware required and absent |
| `system_file_unknown` | `emulator`, `key`, `keys` | A system file key the emulator does not read (`keys`: those it does) |
| `firmware_outdated` | `emulator`, `keys_version`, `firmware_version` | Only when both versions are known |
| `setting_invalid` | `key`, `value`, `kind`, `options` | Value outside the spec (`options` only for an enum) |
| `setting_differs` | `key`, `values` (by system) | A setting the emulator's systems hold differently, read without `--system` |
| `setting_unsupported` | `key`, `emulator` | The emulator has no such setting |
| `setting_scope` | `key`, `scope` | Setting not taken at that layer (e.g. one an emulator takes only per game) |
| `download_failed` | `url`, `status` | Network or HTTP error (`status` only for HTTP errors) |
| `cancelled` | — | The user stopped armcade (Ctrl-C, SIGTERM) |
| `vulkan_missing` | — | No Vulkan driver installed (doctor) |
| `disk_low` | `path`, `free`, `needed` | Less free space than armcade needs for its data (doctor) |
| `build_unavailable` | `emulator`, `version`, `arch` | The release has no build for the device's architecture |
| `state_corrupt` | `file` | One of armcade's own files cannot be read |
| `io_failed` | `path`, `op` | A file could not be read or written (full disk, read-only folder, permissions) |
| `auth_failed` | `service` | RetroAchievements rejected the credentials |
| `exec_failed` | `emulator`, `errno` | `run` could not exec the emulator |
| `internal` | — | Bug; details in the log |
