# CLI

`armcade <noun> <verb>`, built with [cobra](https://github.com/spf13/cobra).

## Commands

**v1** marks the first release; the rest come later. A game is its file path (`<path>`); Armcade keeps no list of
games (see [architecture](architecture.md#games-are-paths)).

```text
armcade
├── version                                   v1  {version, api, arch}
├── doctor                                    v1  each system's emulator (and core) and what stops it, a
│                                                 Vulkan driver, 1 GiB free for armcade's data; ok: nothing found
├── device show                               v1  detected arch, page size, language, controllers (joysticks),
│                                                 screens (connected outputs), Vulkan drivers
├── config specs|get <key>|set <key> <value>|unset <key> --emulator <e> [--system <s>] [--core <c>] [--game <path>]
│                                             v1  an emulator's settings, read from and written to its own config
│                                                 (armcade stores none): --emulator <build> (dolphin-flatpak) is
│                                                 that installation's, --emulator <emulator> (dolphin) its active
│                                                 build's (emulators.md), armcade's when none is installed. Builds
│                                                 armcade or the system installed share one (eden-nightly's is
│                                                 eden's); a Flatpak keeps its own. specs: what it takes, the values
│                                                 each accepts and the one it has (one call for a settings screen);
│                                                 one set in the emulator's menu to a value armcade has none for
│                                                 gives value "" and stored: the emulator's own text, as it holds it
│                                                 (a preset's: its file's name).
│                                                 --game: the game's own, over the emulator's, in the config of the
│                                                 build that runs it, which --emulator names or is the emulator of
│                                                 (else a usage error). --system: one of the emulator's
│                                                 systems, for a setting each holds on its own (Dolphin's
│                                                 GameCube and Wii languages), which needs it or --game
│                                                 (setting_scope). Each value says the level it comes from
│                                                 (from; see the levels below).
│                                                 --core: a frontend's core (RetroArch's), whose settings are its
│                                                 own (cores: [<c>]); without it, the frontend's. A game's is the one
│                                                 it runs on (another is a usage error). A setting is found by
│                                                 emulator, system and core. A value set while the emulator runs may
│                                                 be lost: most rewrite their config when they exit
├── config options <key> --emulator <e> [--core <c> [--system <s>]] [--game <path>]
│                                             v1  the values of a setting of kind preset (see below)
│
├── games
│   ├── list (ls) <path>... [--long] [--recursive] [--system <s>] [--kind <k>,…] [--all] [--group-discs]
│   │                                         v1  streamed: games by name (nothing opened); --long recognises each
│   │                                             one: system, kind, identity, base, files, size, what runs it
│   │                                             (emulator, emulator_choice), the game's own problems, own (its
│   │                                             own emulator or settings);
│   │                                             --group-discs: a multi-disc game as one, its .m3u (disc sets)
│   ├── use <path> <emulator> [--core <c>] | use <path> --default
│   │                                         v1  run this game with another emulator (installed by run when
│   │                                             missing), and with a frontend's core (default: its system's);
│   │                                             --default forgets it
│   ├── show <path>                           v1  one game: what --long says, plus extras, the emulators that can
│   │                                             run it, effective settings, everything missing to run (a
│   │                                             library: games list --long and doctor)
│   ├── prepare <path>                        job: makes a game its emulator runs only once prepared (Banana
│   │                                             Native) ready, once; minutes: {path, emulator, pack}
│   ├── copy <path> <destdir>                 job: copy the game's files into <destdir> (created): {path, kind,
│   │                                             base, files}; a 3DS CIA unpacked
│   ├── move <path> <destdir>                 job: the same, then remove the source; its choice follows it
│   └── remove <path>                         delete the game's files and forget its choice
│
├── systems
│   ├── list                                  v1  each system and the emulator its games run with (system's choice,
│   │                                             then the default program's active build, ...), and a frontend's
│   │                                             core (core, core_choice)
│   └── use <system> <emulator> [--core <c>] | use <system> --default
│                                             v1  run the system's games with an emulator unless a game has its own
│                                                 choice, and with a frontend's core (default: the first one it
│                                                 recommends); --default forgets it. format_unsupported for one
│                                                 that does not read a file format the system's default reads
│
├── emulators
│   ├── list                                  v1  every emulator built for the device (eden, eden-nightly-gcc…) and
│                                                 its adapter: installed version, its icon (the file its AppImage
│                                                 carries or its Flatpak exports, if any), problems, openable
│                                                 (whether open shows an interface a pad drives); a frontend's
│                                                 cores, offline: those it recommends, a system's best first, then
│                                                 the other installed ones, {id, name, systems, installed}
│   ├── show <name>                           v1  version, required system files (present, version, region)
│   ├── install <name> [--version <v>] [--from <file>] [--core <c>]…
│                                             v1  latest upstream release of that emulator, the one tagged <v>,
│                                                 or a local AppImage, replacing the installed one; a build's
│                                                 first install sets controller steam; --core: its frontend's
│                                                 cores too, at their newest build, the buildbot's or, for a
│                                                 core with an origin of its own (hakux-lr), its project's
│   ├── update [<name>] [--check]             v1  job: latest release of each emulator's own source, so a nightly
│                                                 stays a nightly; --check only reports (no name: every installed
│                                                 emulator, all at once, each upstream given 5 s: one that does
│                                                 not answer is that emulator's error); the old version is
│                                                 deleted. frontends: each frontend's installed cores, once per
│                                                 program, {emulator, cores: [{core, current, latest, updated,
│                                                 error}], error}: a core's error is its own (its upstream not
│                                                 answering) and the others go on, a frontend's upstreams sharing
│                                                 the 5 s of --check; the frontend's, that its cores could not be
│                                                 read
│   ├── files list <name> [--core <c> [--system <s>]]
│                                             v1  its system files (key, required, set, accepts) and where it has them;
│                                                 --core: those a frontend's core reads, required when it needs them
│                                                 whatever it runs; systems: the only ones a file is for, absent when
│                                                 for all the core runs. --system: those it reads for that system,
│                                                 required when its games need them (a Mega-CD BIOS); none for a core
│                                                 not recommended for it. set is only complete with --system.
│                                                 <name>: a build, in its own folders, or an emulator, its active
│                                                 build's, as config --emulator
│   ├── files add <name> <key>=<path>...      v1  install copies of picked files/folders where it reads them
│   ├── remove <name>                         v1  delete the emulator; its config and saves stay, and a frontend's
│                                                 cores and resources, its other builds' too
│   └── open <name>                           v1  starts the emulator with no game, as `run` starts one (installed
│                                                 when missing, recorded for `run --last` as emulator:<name>): its
│                                                 own interface, where what armcade offers no setting for is set;
│                                                 open_unsupported, and nothing installed, for one not openable.
│                                                 --games-dir <dir> (repeatable): added to its game list after the
│                                                 user's folders, once, never removed; missing ones skipped;
│                                                 an empty path or one with a line break is usage
│
├── retroachievements (alias: ra)
│   ├── login --username <u>                  v1  password from stdin (one line); stores the token only; writes it
│   │                                             into every emulator that supports it (ARMSX2, Dolphin,
│   │                                             DuckStation, PCSX2, PPSSPP), installed or not, and each Flatpak's own
│   │                                             config: {user, score, softcore_score, emulators}
│   ├── status                                v1  signed_in, user, score and softcore_score (omitted offline), and
│   │                                             per emulator signed_in (with this account), achievements, hardcore,
│   │                                             as its active build has them
│   ├── logout                                v1  signs every emulator out (achievements off), forgets the account
│   │                                             and its cached progress and unlocks
│   ├── hash <path>... [--recursive] [--group-discs]
│   │                                         v1  streamed, offline: each game's {path, system, console, hash,
│   │                                             problems: []}, as emulators compute it, or {path, system, problems:
│   │                                             [ra_unsupported]}, or {path, system, console, problems:
│   │                                             [ra_unhashable]}; cached per game (see below)
│   ├── list (ls) <path>... [--recursive] [--group-discs]
│   │                                         v1  streamed, read-only: hash's items + {game, progress (signed in)},
│   │                                             looked up online per console (see below)
│   └── show <path>                           v1  read-only, one game: hash's item + {game, progress, story,
│                                                 achievements}, looked up online by its hash (see below)
│
├── run <path>                                v1  checks, installs a missing emulator, builds the emulator
│                                                 command, exec
├── run --bios <system>                       v1  boots the system's BIOS with the emulator its games run with: the
│                                                 console's menu, where its own settings are (a PS2's language);
│                                                 emulator_unsupported when that emulator cannot (ARMSX2 and PCSX2 can)
├── run --last                                v1  result of the last run (for the plugin's toast): path, emulator,
│                                                 at, status (started|failed), error
├── logs [--follow]                           v1  what armcade changed or ran (install, update, remove, files
│                                                 add, config set|unset, systems|games use, run): a line when each
│                                                 starts and one when it ends; logs/armcade.log, 1 MiB then
│                                                 armcade.log.1; --follow prints new lines until stopped (text only)
│
├── self update [--check] [--version <v>]     v1  replaces this armcade with its newest GitHub release (or the one
│                                                 named, even older) for the device, once its sha256 matches the
│                                                 release's SHA256SUMS; a new file renamed over the old one, so a
│                                                 running game keeps it. {current, latest, updated}; --check only
│                                                 compares. A build after a release (git describe) is not older
│                                                 than it; one that is no release (dev) is older than any
└── self uninstall --yes                      v1  deletes ~/.config/armcade and ~/.local/share/armcade: choices,
                                                  installed emulators, logs, this binary (later: secrets and the
                                                  accounts it wrote into emulators), and the installer's link to it
                                                  in ~/.local/bin (a file there, or a link elsewhere, stays);
                                                  emulators' own configs, saves and keys stay; shortcuts are
                                                  removed by the plugin first
```

Plus cobra's `help` and `completion`.

Global flag: `--json`. Paths are always the XDG ones (`~/.config/armcade`, `~/.local/share/armcade`);
tests inject directories in code. Game paths, and the paths `games list` reads, are made absolute, cleaned and
resolved (`paths.Resolve`: `filepath.Abs`, then `filepath.EvalSymlinks`) before use, and the JSON gives them resolved:
a game is its path, so a file reached through a link (`/run/media/SANDISK` → `/run/media/armada/SANDISK`) must have
one path only. A path that does not resolve (a missing game) stays as given, made absolute, so `game_missing` names it.

The CLI knows nothing about Steam: shortcuts, artwork and the folders a user picked belong to the plugin.

Later candidates: `saves backup|restore`, CHD conversion, RetroAchievements hash check in `games show`.

### `config options`

`config specs` gives each setting's `kind`: `dir`, a folder's path; `enum`, one of its `options`; or `preset`, `off` or
a file the emulator has installed (RetroArch's `video_shader`). A preset comes without `options`: this
lists them, read from the emulator's files.

```json
{"ok": true, "data": {"emulator": "retroarch", "key": "video_shader", "options": [
  {"value": "crt/zfast-crt.slangp", "recommended": true}, {"value": "handheld/dot.slangp"}]}}
```

- `value` is the path under the emulator's preset folder, what `config set` takes. The recommended come first, the best
  first, then the rest by value; `off` is not listed. Empty until the emulator's presets are installed.
- Which are recommended depends on the place: with `--game`, those that suit its system; with `--core`, those of every
  system the core runs; without either, none.
- A key of another kind is `setting_unsupported`.

### `config`: levels

A setting is set for the whole emulator, for one of its systems (`--system wii`) or of a frontend's cores (`--core
snes9x`), or for a game (`--game <path>`: over its system's, or the core's it runs on). Its `scopes` in `config specs`,
`emulator`, `system`, `core` and `game`, are the levels its emulator reads it at; `config specs` lists those of the
level asked for, and any other command at a level the setting lacks is `setting_scope`.

`value` is what applies there, and `from` the level it comes from, absent for the emulator's own; unset at every level,
`value` is `""` and `from` the widest. `systems` or `cores` name the ones that have the setting. A game's lists only
what it can have: `frame_rate` is of a few games. Unsetting one lets the next wider level's apply. RetroArch keeps a
game's by its file, so a game without identity (a SNES cartridge) takes them too.

### `games list`

Reads each `<path>` given, a folder (recursive by default) or a file, and stores nothing. As `ls` and `ls -l`:
recognising reads content, which costs from 1 ms (a Switch file) to 75 ms (a PSP CHD) a game on the Odin, so a
caller that syncs a library asks for it only for files it does not know yet.

It streams (see [Output](#output)): one item per file, as soon as it and every file before it are done, then
`{"count": N}`. Files are read on every core at once (`ARMCADE_WORKERS=<n>` sets how many, to measure a slow disk),
yet items come in the order the walk finds them: each path given in turn, a folder in lexical order. That order is
the same on every run; it is not by title, which callers sort by themselves. A file reached twice (a link to it, a
path given twice) is listed once.

A path given that does not exist (a disk unplugged) is an item `{"path", "reason": "missing"}`, and one that cannot
be read `unreadable`, where it comes; the listing goes on with the other paths.

With `--json`, the walk tells where it is, so a client can show it while no item comes (a big folder of no games):
a progress line of step `scan` with the folder being walked, at most every 250 ms and the first after 250 ms, so a
quick listing prints none. `progress` stays 0, as the files to come are unknown. Lines may come between items.
Without `--json`, nothing.

```json
{"type": "progress", "step": "scan", "item": "/run/media/armada/WD/ROMs/switch2/0100A3D008C5C000", "progress": 0}
```

Without `--long` the only files opened are 3DS folder markers and archives (`.zip`, `.7z`). Of an archive, only the
directory is read. One holding one file is listed with the systems that take that file archived (a `.nds`: `nds`);
others are left out. The other files are listed when a system takes their extension, with those `systems` (what the name
allows, not a verdict), the `title` of the name and the `kind` it tells: a Switch title ID in brackets
(`[0100152000022800]`) gives `update` or `dlc` with its game's `base` and the `version` in its name, a 3DS title ID
(`0004000E00164800 Pokemon Sun.cia`) `update` or `dlc` with its game's `base`, and a PSP DLC folder (below) `dlc`, with
its game's `base` when its name starts with the game's ID. An installed 3DS title's folder without an ID in its name has
its TMD read. Anything else is a `game`, and so is any `.nup`, whose name says neither its kind nor its console
(`systems`: `switch` and `switch2`). `--system <s>` keeps the ones `s` takes; `--kind` (below) works on the name's kind.

```json
{"path": "/run/media/armada/SD/ROMs/psp/Patapon (Europe).chd", "title": "Patapon", "systems": ["ps2", "psp", "psx"],
 "kind": "game"}
```

With `--long` (`-l`) each one is recognised by content, not only by extension (an `.iso` can be PS2, GameCube, Wii
or PSP). Each file is an item of its own with its `kind` (`game`; `update` or `dlc` with `base`, the identity of
their game, and `version`), its `files` (every existing file of the game, `path` first: a `.cue`'s tracks, a
PlayStation game's `.sbi`) and their `size` in bytes. A caller groups updates and DLC under their game by `base`
(`games show` lists them as the game's `extras`).

A NUP file (told by its content; a Switch 2 game's must be named `.nup`) holding a base, or an update that carries the
whole game, is a `game` of `switch`, or of `switch2` when its title ID starts with `04`. Its `version` is always
there: the highest of the game's base and updates in the file, `0` for a base alone. One holding only add-ons, or
updates of a base it lacks, is no game yet.

A game also says what runs it on this device, `emulator`, and why, `emulator_choice` (`game`, `system` or `default`,
see `games use` and `systems use`): its file's format can take it to another emulator than its system's (a Switch
`.nup` to Banana Native, not Eden; see [emulators](emulators.md#emulators-installed-outside-armcade)). Both are left
out of an update or DLC, and of a game nothing runs. `unsupported_by` is the emulator that would run it, had it not
known it does not run this game. `extras_from` (`["eden"]`) says whose `updates.dir` a game
takes its updates and DLC from when that is not its emulator's: a package Peanuts Native prepares. Absent otherwise.

Each `--long` item also has `problems`, empty when none: those of the game alone, the file's whatever runs it
(`disc_key_missing`, `game_encrypted`) and what its emulator needs of this game (`game_not_prepared`,
`game_unsupported`; `format_unsupported` when none on the device reads its format). What stops every game of an
emulator (emulator, core, system files) is per system in `doctor`, so a library is read with a few listings and one
`doctor`. A game with its own emulator choice (`games use`) or its own settings in the emulator that runs it (`config
set --game`) has `"own": true`; it is left out otherwise. The choices are read once per listing; a game's settings
file and the file itself again, on every core.

A file of no system is left out; `--all` (which needs `--long`) lists it as `{"path", "reason": "unknown"}`. Without
`--all`, a file whose name no system takes is left out by the walk, unread, as without `--long`: a dump folder of a
console no system is for (tens of thousands of files) costs only its listing. A file
that a system takes but that cannot be read is listed as `unreadable` even without `--all`: it may be a game. Both
come after the games, as a `.bin` comes before the `.cue` that names it: only once every game is known are its files
told apart, and a game's own files are never listed on their own.

A game can be a folder, for systems that dump games as their files (`systems.FolderSystem`). Such a system names
markers, paths inside the folder (a PS3 disc: `PS3_GAME/PARAM.SFO`), compared without case, as dumps copied from
exFAT or NTFS differ. A folder holding one is a candidate by name, its `title` the folder's name and its `systems`
the ones whose marker it holds, and is never walked into, even without `--recursive`; when a path given is one (a
dump unpacked straight into the system's folder), it is listed with the game folders in it, but not its files.
`--long` passes the marker to the system, which says whether it is a game (one it refuses is `unknown`): its `files`
is the folder alone and its `size` that of its tree.

```json
{"path": "/run/media/armada/SD/ROMs/psx/CTR (Europe).cue", "system": "psx", "systems": ["psx"], "title": "CTR",
 "kind": "game", "identity": "psx:SCES-02105",
 "files": ["/…/psx/CTR (Europe).cue", "/…/psx/CTR (Europe).bin", "/…/psx/CTR (Europe).sbi"], "size": 734003200,
 "problems": [], "own": true}
{"path": "/run/media/armada/USB/switch/MK8D [0100152000022800][v393216].nsp", "system": "switch",
 "systems": ["switch"], "title": "MK8D", "kind": "update", "identity": "switch:0100152000022800",
 "base": "switch:0100152000022000", "version": 393216,
 "files": ["/run/media/armada/USB/switch/MK8D [0100152000022800][v393216].nsp"], "size": 1073741824,
 "problems": []}
{"path": "/run/media/armada/USB/switch/notes.txt", "reason": "unknown"}
{"ok": true, "data": {"count": 3}}
```

`--kind` (comma-separated `game`, `update`, `dlc`; default all three) keeps those kinds, like `--system`: `--kind
game` for games alone, `--kind update,dlc` for updates and DLC alone. An update or DLC says its `version` (an
integer; the newest update has the highest) from its plain-text content metadata, else from a `[v65536]` in its
name; nothing is decrypted for it, so a file with neither has none.

`games show` gives the same `emulator`, the one `run` would use, and `emulator_choice`, and adds `emulators`, the
builds that run the game's system on the device and read its file's format: what `games use` takes for it (empty
when none does). For a frontend, `core` and `core_choice` the same way: a game's own core, else its system's when the
system runs on any build of the same frontend (the core is the program's, not the build's), else the system's first
recommended core (`emulators list` gives them). Its `problems` list everything `run` would have to solve or fail on
today, the listing's and its emulator's (`emulator_missing`, which `run` installs; `core_missing`, likewise;
`system_files_missing`, of the game's system; `emulator_unsupported` when no emulator runs the system on the device),
with the same codes and params as the errors, so the user sees them before playing. Empty when the game is ready.
`emulators list` reports each emulator's problems, who put it on the device in `install`: `appimage` (armcade, from its
releases), `system` (the system's package manager) or `flatpak` (found by its deploy; see
[emulators installed outside armcade](emulators.md#emulators-installed-outside-armcade)), and `openable`: false for
one whose own interface no controller drives (Banana Native, Peanuts Native), which `emulators open` refuses (`open_unsupported`).

`games use` refuses an emulator that does not read the game's format, and `systems use` one that does not read a
format the system's default reads (Banana Native for `switch`: Eden's packages and cards would not follow the
choice, and the `.nup` files go to it anyway), both with `format_unsupported`.

### Disc sets

A multi-disc game is a set: its discs in one folder and a playlist `<name>.m3u` next to them, one disc's file name
per line, which the emulator is given so it changes discs (Dolphin on its own, when the game asks). The set's path
is that `.m3u`, **whether the file is there or not**: armcade works the set out from the discs' names and writes the
file when the game first runs, or where it is copied or moved. So a library that has the discs needs nothing done,
and a listing writes nothing.

- Which discs: same folder, same system, names equal but for Redump's or TOSEC's disc tag (`(Disc 2)`, `(Disc 1 of 4)`,
  `(Disk 1)`, `(CD 2)`, `(Disc B)`), compared without case; the `.m3u` is named after what is left (`Killer7 (Europe)
  (Disc 1).rvz` → `Killer7 (Europe).m3u`). Region, revision and any other tag stay, so two regions are two games and
  discs with a label of their own (`(Disc 1) (Arcade Mode)`) are games of their own. The discs must be numbered 1 to N
  (N ≥ 2, and what `of N` says), each a regular file (not a link) and a game of that system, a GameCube disc saying the
  same number and game in its header (a PlayStation's discs have a serial each: the set's identity is its first disc's).
- No set, each disc its own game, as before: a system whose emulators do not take a playlist (GameCube, PlayStation,
  Dreamcast, Sega CD and Saturn do); a folder that cannot be written and has no `.m3u`; another file named as the set
  would be, whatever its extension (`Game (USA).iso` next to `Game (USA) (Disc 1).iso`: they would share saves); a
  disc name starting with `#` or holding `|`.
- A `.m3u` the user wrote (any without armcade's first line, `# armcade: …`) is the set as written, under its own name,
  and is never changed: its lines are file names in its folder (no paths), games of one such system (GameCube discs: of
  one game); `#` lines and blank ones are skipped. The discs it names join no other set. One that is not that is
  `game_unknown`.
- armcade's own `.m3u` is rewritten when the discs there change, and removed when they are a set no more: a disc removed
  with `games remove` or moved away; discs deleted by hand, when the set is next run or removed.
- **`games list --long --group-discs`** gives each set as one item, in place of its discs: `path` the `.m3u`, `files`
  the `.m3u` when it is there, then every disc and its parts (so `path` is first of `files` only once the file is
  written), `size` their sum, `system` and `identity` its first disc's, and `discs`, in order, each `{path, disc, files,
  size}`: what tells a set from any other game. It comes after the other games of its folder and of what is under it,
  which are read first. A disc given as a path lists its set, once, and so does the set's own path. Without the flag
  nothing changes: discs are games and no `.m3u` is listed. `--group-discs` needs `--long`.
- `games show`, `use`, `copy`, `move`, `remove`, `run`, `config --game` and `ra show` take a set by its `.m3u` path,
  there or not; given a disc's path they take that disc alone, as before. `games show` gives its `discs` too. A set's
  choice (`games use`) is its `.m3u` path's; its settings, by identity, are its first disc's (RetroArch's, by file, are
  those of [the file it is handed](emulators.md#retroarch)).
- `ra hash` and `ra list` take `--group-discs` too, with the same items; a set's hash is its first disc's, as emulators
  send for a playlist.

```json
{"path": "/run/media/armada/SD/ROMs/gc/Killer7 (Europe).m3u", "system": "gc", "title": "Killer7", "kind": "game",
 "identity": "gc:GK7P08", "size": 1630118324, "problems": [],
 "files": ["/run/media/armada/SD/ROMs/gc/Killer7 (Europe) (Disc 1).rvz",
           "/run/media/armada/SD/ROMs/gc/Killer7 (Europe) (Disc 2).rvz"]}
```

`games show` also gives the game's `extras`, the updates and DLC whose `base` is its identity, in its folder and in
the `updates.dir` of its system's emulators (subfolders included). They are listed for the room they take, whether the
emulator that runs the game loads them or not (Banana Native reads no `updates.dir`). Only a system with updates and
DLC of their own (Switch files, PSP DLC folders, 3DS CIAs and installed titles) has any: any other game is read alone.
One that is a link to a file kept elsewhere is left out, and so never deleted with the game.
`extras_size` is their bytes together, absent with none.

`games show` gives `generated` for a game an emulator made files from, kept outside the game, which it can make
again (Banana Native: the pack, the packer's work folder and its log, and what a killed prepare left), whichever
build runs the game now; absent when there is nothing:

```json
"generated": {"size": 2271340544, "files": [
  {"path": "/home/armada/Games/BananaNative/packs/0400F2C0115B6001", "size": 585105408},
  {"path": "/home/armada/Games/BananaNative/packs/0400F2C0115B6001-work", "size": 1686235136}]}
```

A `size` is left out, and the total with it, when the files could not be counted within 500 ms.

| Case | Result |
|---|---|
| BIN/CUE | The `.cue`, with its `.bin` files in `files`; they are not listed on their own |
| Multi-disc | Each disc is its own game; with `--group-discs`, where the emulator changes discs (GameCube, PlayStation, Dreamcast, Sega CD, Saturn), the game is one item, its `.m3u`: see [disc sets](#disc-sets) |
| Switch update / DLC | Items of their own, with `base` (title ID suffix `000` = base), whether their game is there or not; an XCI needs keys for its ID; under the game's `extras` in `games show` |
| PSP DLC | A folder game of kind `dlc`, as on the memory stick: `<ID>/PARAM.PBP` (its marker), `base` the `DISC_ID` in it (`psp:ULUS10418`), else the ID its name starts with; `title` its own, no `identity`. Copied, moved and removed whole; under the game's `extras` in `games show` |
| 3DS update / DLC | Its CIA, or the folder of the title installed as Azahar does (`content/00000000.tmd` its marker, and its `.app` contents), by its TMD: `identity` its title ID (`n3ds:0004000E00164800`), `base` its game's (`n3ds:0004000000164800`), `version` the TMD's (2112 = v2.4.0: 6 bits major, 6 minor, 4 micro). A game's CIA, and an update's or DLC's `.cxi`/`.app` alone, are not listed: Azahar runs neither. Encrypted, `game_encrypted`. Under the game's `extras` in `games show` |
| Region or revision duplicates | Each file is its own game |
| Unrecognised file | With `--long`, not listed; `--all` lists it last as `{path, reason: "unknown"}` |
| Unreadable file | Listed last as `{path, reason: "unreadable"}`, with or without `--all` |
| Path given that is gone | `{path, reason: "missing"}` where it comes; the other paths are listed |
| BIOS, keys, firmware | `unknown` (they are installed with `emulators files add`) |

`title` is the file name without region, revision and disc tags, as stores write it: No-Intro's and Redump's
trailing article back in front and their ` - ` as `: ` (`Legend of Zelda, The - The Wind Waker (Europe)` → `The
Legend of Zelda: The Wind Waker`); capitals stay as they come. The plugin uses it for the shortcut name and the
artwork search.

### `games copy`, `games move`, `games remove`

File operations that need to know what a game is, on paths the caller names: where games live is the caller's
policy (the plugin installs into `<root>/ROMs/<system>/`). The path is recognised first, so only a game, an update or
a DLC is copied or deleted, with every file of it (`files`, as `games list --long` gives them).

- `copy` keeps the names, but for a 3DS update's or DLC's CIA: it is copied unpacked, as Azahar installs it, into a
  folder of its name without `.cia` (`<name>/content/00000000.tmd` and its `.app` contents), the only form Azahar reads
  outside its own SD card (see [emulators.md](emulators.md#game-updates-and-dlc)); an encrypted one is `game_encrypted`,
  and nothing is written. Each file goes to a hidden temporary name in `<destdir>` (`games list` skips hidden names),
  and they are renamed at the end, the game's path last: a half copy is never listed. A folder game is copied as its
  tree into one hidden folder, renamed once. A copy stopped by SIGTERM removes what it wrote (`cancelled`); temporary
  files a killed one left are removed by the next copy into that folder. It fails with `already_exists` before writing
  anything when a name is taken, and with `disk_low` when the folder's volume has less free space than the game's
  `size`.
- `move` renames on one file system (a 3DS CIA is unpacked as `copy` does, then removed). Across file systems it copies,
  checks each copy's size, and only then removes the source: a move that fails or is cancelled leaves the game where it
  was. The emulator chosen for the game (`games use`) follows it.
- `remove` deletes the files, the game's path first (a folder game with its tree, only once recognised as a game: a
  folder that is none is `game_unknown`), and forgets its choice. A path already gone is only forgotten,
  so a caller can clean up after a game deleted by hand.
- `remove --extras` also deletes the game's updates and DLC, the `extras` of `games show` (the result lists them
  as `extras`), before the game. Without it they stay: they are the user's files, and nothing makes them again.
  All are checked before anything is deleted. They go by the game's identity: another copy of the game loses them too.
- `remove` of a game deletes first what emulators made from it (`generated` in `games show`; the result lists the
  paths as `generated`): gigabytes nothing would name once the game is gone. `--keep-generated` keeps them, for a
  caller that knows another file of the same game is there: they go by the game's identity, not by its file. While
  a game is being prepared for that emulator it fails with `prepare_busy`, and nothing is deleted. An update or a
  DLC has none; a game deleted by hand leaves them behind.
- The result says the `kind` copied, moved or removed, and an update's or DLC's `base`; `remove` of a path already
  gone has no `kind`.
- `data.path` and `files` are real paths (`<destdir>` through a link is resolved), as `games list` gives them.
- A folder game is handled only whole and alone: one holding another game folder or a file a system takes by name
  is `holds_games`, and a `<destdir>` inside the game is `usage`. A folder game reached through a symlink is not
  listed (links to folders are not followed), but copy, move and remove follow it to the real folder.
- Progress: JSON-lines, step `copy`, `item` the source path, by bytes.
- A [disc set](#disc-sets) goes whole, by its `.m3u` path: `copy` and `move` write the `.m3u` in `<destdir>` when
  the set had none yet, and answer it as `path`, first of `files`; `already_exists` when `<destdir>` has anything
  of that name, whatever its extension. `remove` deletes the `.m3u` and every disc.
- Not handled: a track shared by two `.cue` files goes with the first one removed.

```json
{"type": "progress", "step": "copy", "item": "/run/media/armada/USB/psx/CTR (Europe).chd", "progress": 0.42}
{"ok": true, "data": {"path": "/run/media/armada/SD/ROMs/psx/CTR (Europe).chd", "kind": "game",
                      "files": ["/run/media/armada/SD/ROMs/psx/CTR (Europe).chd",
                                "/run/media/armada/SD/ROMs/psx/CTR (Europe).sbi"]}}
```

### `games prepare`

Some emulators run a game only once it is prepared for them on the device (`game_not_prepared` until then): Banana
Native and Peanuts Native, which rewrite the game's code and translate its shaders into a pack (see
[Banana Native](emulators.md#banana-native-switch-switch-2)). `games prepare <path>` does it, with the emulator that
runs the game, installed first when missing, as `run` does. It takes minutes; once done, the game stays prepared.

Progress, JSON-lines with `item` the game's path, one step after another:

| Step | What | `progress` |
|---|---|---|
| `tools` | The emulator fetching what preparing needs, on its first use only (a download) | Stays 0 |
| `import` | Making the `.nup` the emulator reads from a package or a card (Peanuts Native) | 0 to 1 |
| `code` | Rewriting the game's code | 0 to 1, or stays 0 |
| `extract` | Finding the shaders among the game's files | 0 to 1; may start over once (a second reading) |
| `shaders` | Translating them: most of the time | 0 to 1 |

```json
{"type": "progress", "step": "shaders", "item": "/run/media/armada/SD/ROMs/switch2/Game [0400…].nup", "progress": 0.5}
{"ok": true, "data": {"path": "/run/media/armada/SD/ROMs/switch2/Game [0400…].nup", "emulator": "banana-native",
                      "pack": "/home/armada/Games/BananaNative/packs/0400…"}}
```

- One prepare at a time per emulator, and no game of it meanwhile, as both do not fit in memory: a second prepare,
  or a `run` of one of its games, fails with `prepare_busy`, and a prepare while one of its games runs with
  `game_running`. Other emulators' games run.
- Refused before the emulator's tools start: `prepare_unsupported` (the game's emulator runs it as it is, checked
  before installing anything), `game_unidentified`, `game_name_invalid`, `game_unsupported`, `game_version_unsupported`,
  `disk_low` (less than
  8 GiB free where packs go, and the size of the game for an import), `system_files_missing` (an import without
  `prod_keys`).
- SIGTERM stops it (`cancelled`) with everything it started, and removes the pack it was writing; the game's
  previous pack, if any, stays. An armcade killed outright (SIGKILL) leaves the emulator's tools going: the next
  prepare for that emulator, or the next `run` of one of its games, stops them and removes what they were writing
  before it starts.
- The emulator's tools run in a group of processes (a scope of the user's systemd,
  `armcade-prepare-<emulator>.scope`, its description the game's path): where none can be made, `exec_failed`.
- A failure of the emulator's own tools is `prepare_failed`, its `message` their last lines and `log` their log;
  one of the first-use download, `download_failed`.

### `ra hash`

Lists games as `games list --long` does (items, `scan` progress, `{"count": N}`; games only, not updates or DLC) and
gives each the hash RetroAchievements knows its dump by, and its `console` there (81 for a Famicom Disk System `.fds`,
an `nes` game to armcade), without the network.
A game whose system has no sets (Switch, PS3) or in a format rcheevos cannot read (WBFS, `.cdi`) has
`ra_unsupported` as its problem instead, and one that fails to hash (a disc rcheevos finds no executable on, a
corrupt image) has `ra_unhashable`, its `console` given and nothing cached; the stream goes on after either.

```json
{"path": "/run/media/armada/SD/ROMs/snes/Super Mario World (USA).sfc", "system": "snes", "console": 3,
 "hash": "cdd3c8c37322978ca8669b34bc89c804", "problems": []}
```

Hashing can read a whole disc, so each hash is cached in `~/.local/share/armcade/cache/retroachievements/hashes/`,
one file per game named after its path (as `games use` names its choice), with the mtime of the game's data file (a
`.cue`'s data track, the file itself for a CHD or archive). It is used while both mtimes are equal; anything else hashes
the game again. `games move` and `games remove` forget it.

### `ra list`

The library's view: `ra hash`'s items (`scan` progress, skipped paths, `{"count": N}`), each hashed one with the
`game` the console's listing has for its hash and, signed in, the account's `progress` on it (`unlocked` softcore or
hardcore). It only reads (`systemgames`, `allprogress`), each at the first game of its console: one of each per
console.

```json
{"path": "/run/media/armada/SD/ROMs/snes/Super Mario World (USA).sfc", "system": "snes", "console": 3,
 "hash": "cdd3c8c37322978ca8669b34bc89c804",
 "game": {"id": 228, "title": "Super Mario World", "icon": "https://…", "achievements": 89, "points": 713},
 "progress": {"unlocked": 20, "unlocked_hardcore": 18}, "problems": []}
```

- A game the console's progress does not list has `{0, 0}`. Signed out: no `progress`, and no problem.
- Problems, failures and caches as `ra show`'s; a secrets file that cannot be read fails it. `ra_dump_unknown` (no
  `game`), `auth_failed` or `download_failed` with the last-known listing and progress. The first `download_failed`
  stops every request after it, the first `auth_failed` those that carry the token (`allprogress`). The account's
  progress of a console is cached 5 minutes; `ra show` updates it after play.
- Text: `PROGRESS GAME SYSTEM PATH`, progress `20/89`, `-/89` without one, or `unsupported`, `unhashable`, `unknown`
  (no game for the hash) or `offline` (no listing).

### `ra show`

One game, by its hash (as `ra hash` computes and caches it), as the plugin shows it on Steam's game page: `ra hash`'s
item, plus the `game` the console's listing has for that hash and, signed in, the player's `progress`, the set's
`story` and each achievement. It only reads (`systemgames`, `achievementsets`, `unlocks`): it never starts a session,
so the player is not shown as playing.

```json
{"path": "/run/media/armada/SD/ROMs/snes/Super Mario World (USA).sfc", "system": "snes", "console": 3,
 "hash": "cdd3c8c37322978ca8669b34bc89c804",
 "game": {"id": 228, "title": "Super Mario World", "icon": "https://…", "achievements": 89, "points": 713},
 "progress": {"unlocked": 20, "unlocked_hardcore": 18, "missable_locked": 2, "missable_locked_hardcore": 3},
 "story": {"total": 2, "win_condition": true, "unlocked": 1, "unlocked_hardcore": 1,
           "beaten": false, "beaten_hardcore": false, "next": 345, "next_hardcore": 345},
 "achievements": [{"id": 341, "title": "…", "description": "…", "points": 5, "type": "progression",
                   "badge": "https://…", "badge_locked": "https://…", "rarity": 80.5, "rarity_hardcore": 41.2,
                   "unlocked": true, "unlocked_hardcore": true}],
 "problems": []}
```

- `achievements`: the core set's official ones in RetroAchievements' display order, without the warning it adds for
  an unknown client. `progress` counts over them (`unlocked` softcore or hardcore) and the `missable` ones still
  locked. Signed out: `game` only.
- `story`, only for a set typed with `progression` or `win_condition`, is how far it is from beaten, by
  RetroAchievements' definition: every progression achievement plus any one win condition (`total` counts them as
  one). `next` is the ID of the first progression achievement not earned, else of a win condition; absent when none.
- Only the path (`game_missing`, `game_unknown`, as `games show`) or a secrets file that cannot be read fails the
  command. Everything else is a problem: `ra_unsupported` (no `hash` nor `console`), `ra_unhashable`,
  `ra_dump_unknown` (no `game`), `auth_failed` (the token is refused, also when answered with HTTP 200: sign in again)
  or `download_failed` (no answer, or a refusal of a request without the token). With either of the last two, what is
  known stands in: the cached listing (no `game` only when none is cached), achievements and unlocks, or, without
  them, `progress` alone from the console's cached progress. `missable_locked*` come only when the achievements are
  known: with `achievements`, or alone for a set with no core achievement.
- After the first `download_failed` no request is made; after the first `auth_failed`, none with the token. A request
  unanswered after 10 s counts as offline: the plugin runs `ra show` on every game page.
- Caches in `~/.local/share/armcade/cache/retroachievements/`: the console's listing and the game's achievements for
  7 days; the unlocks are always fetched, their copy used only when that fails. Fetched unlocks update the game's
  counts in the account's progress of its console, so the library is right after play.
- Text: `Super Mario World: 20/89 (18 hardcore)`, `story 1/2, next: <title>; 2 missable left`, then the table.

## Output

stdout carries the result, stderr carries logs. Exit code 0 on success, 1 on error, 2 on usage error.

With `--json`, stdout is JSON lines, and the last line is the envelope:

```json
{"ok": true, "data": {...}}
{"ok": false, "error": {"code": "game_missing",
                        "params": {"path": "/run/media/armada/SD/ROMs/gc/F-Zero GX.rvz"},
                        "message": "Game file not found"}}
```

Most commands print the envelope alone. Before it, a command may print progress lines (`{"type": "progress", …}`)
and items, one per line, with no `type`. A client tells the lines apart by `ok` (the envelope), then `type`
(progress); any other line is an item.

- Jobs (`emulators install|update`, `games copy|move|prepare`, and `run` or `emulators files add` when they install
  an emulator) print progress lines, and so do `games list`, `ra hash` and `ra list` while they walk (step `scan`).
- Listings that can be long or slow (`games list`, `ra hash`, `ra list`) stream their items, each as soon as it is
  known, and end with `{"ok": true, "data": {"count": N}}`. A listing that fails midway ends with the error envelope
  instead, so a client knows it is incomplete; on SIGTERM it stops at once, the items printed staying, and ends
  `cancelled`.
  Without `--json`, their table grows as rows come, aligned 50 rows at a time.

```json
{"type": "progress", "step": "download", "item": "eden", "progress": 0.25}
{"ok": true, "data": {...}}
```

`item` is the emulator, or what is downloaded for its program: `retroarch/assets`, a resource; `retroarch/snes9x`, a
core; a game's path for `copy` and for [`games prepare`](#games-prepare)'s steps.

- One line per whole percent; `progress` stays 0 when the size is unknown. The plugin backend adds its own job ID
  and sequence when relaying them to the frontend (one process per job).
- Without `--json`, progress goes to stderr as text every ten percent (`downloading Eden v0.2.1: 30%`), so a
  `run` that installs a missing emulator shows it too. Steps today: `download`, `copy`, `scan` (`--json` only),
  and a prepare's `tools`, `import`, `code`, `extract`, `shaders`.

Jobs stop cleanly on SIGTERM (partial downloads removed, `cancelled`).

- `data` is always an object, lists inside a named field (`{"emulators": […]}`) or streamed as items, so a result
  can grow without breaking the plugin. `internal/cli/testdata/contract/` holds the exact output of each command, checked by a test:
  changing one of those files is changing the contract.
- `code` + `params` are the contract: the plugin turns them into text in the user's language. So are setting keys
  and option values; `help` and `message` are English for terminals and logs.
- `message` is English, for logs, terminals and as a fallback for codes the plugin does not know.
- Codes are versioned with `api` in `armcade version --json`.
- Secrets (passwords, tokens) are read from stdin, never from arguments, and never logged.

## Error codes

`build` is always the id of the build the problem is about (`retroarch-system`). `emulator` is that same id in
`emulator_missing`, and the program (`retroarch`) in `core_missing` and `system_files_missing`. `build` is absent when
`config set` or `unset` names a program with no build installed, and from a `run --last` recorded by an older armcade.

| Code | Params | When |
|---|---|---|
| `usage` | `detail` | Invalid command, flag or argument |
| `not_found` | `kind`, `id` (`emulator` for a version) | Unknown emulator, version, setting or file |
| `game_missing` | `path` | The game file does not exist (moved, renamed, disk unplugged) |
| `game_unknown` | `path` | The file is not a game of any supported system |
| `already_exists` | `path` | The destination folder already has a file of that name (`games copy`, `games move`) |
| `disc_key_missing` | `path` | An encrypted PS3 ISO (a Redump dump) with no `<name>.dkey` or `.key` next to it nor a 3k3y watermark: RPCS3 cannot read it (a problem of `games list --long` and `games show`; fails `run`) |
| `game_encrypted` | `path` | A 3DS dump, CIA or installed title still encrypted (as dumped from a cartridge or downloaded): Azahar runs only decrypted ones (a problem of `games list --long` and `games show`; fails `run`, and `games copy` of a CIA) |
| `holds_games` | `path`, `game` | A folder game holds another game (a dump unpacked into `ROMs/ps3/`, or a PSP DLC or 3DS title into its system's folder, next to others): it is not copied, moved or removed |
| `game_unidentified` | `path`; from `games prepare` also `emulator` | A game whose identity cannot be read (no title ID, no keys to read it): it has no settings of its own (but on RetroArch, which keeps them by file), and cannot be prepared |
| `not_a_game` | `path`, `kind` | An update or DLC: it is played through its game |
| `emulator_missing` | `emulator`, `build` | Emulator not installed |
| `core_missing` | `emulator`, `core`, `build` | A frontend's core not installed (`emulator` is the frontend: `retroarch`); from `config set`, one with no `.info` to tell where its shader is kept (it reads as unset) |
| `emulator_unmanaged` | `emulator`, `install` (`system` or `flatpak`) | `install`, `update` or `remove` of an emulator installed outside armcade: where it was installed does that |
| `emulator_unsupported` | `emulator` with `system` or `arch`; `system` and `arch` | The emulator does not run that system's games or on this device; without `emulator`, none runs the system on the device |
| `format_unsupported` | `system`, `format`, `arch`; `emulator` | The emulator does not read games in that file format (`nsp`, `nsz`, `xci`, `xcz`, `nup`): `games use`, and `systems use` for a format the system's default reads; without `emulator`, none on the device reads it (a problem of `games list --long` and `games show`; fails `run`) |
| `game_not_prepared` | `path`, `pack`, `emulator` | The game has no complete, up to date pack of its own in `pack`, the folder its emulator runs it from: `games prepare` makes it (a problem of `games list --long` and `games show`; fails `run`) |
| `game_unsupported` | `path`, `title_id`, `emulator` | The installed build of the emulator runs no game with that title ID (a problem of `games list --long` and `games show`; fails `run` and `games prepare`) |
| `game_version_unsupported` | `path`, `title_id`, `version`, `versions`, `emulator` | The installed build runs the game, but not in the version the file holds: `version` is that one's number (0 without an update), `versions` the ones it runs, as the game shows them (`["2.1.0"]`; `v<number>` for one not known). A problem of `games list --long` and `games show`; fails `run` and `games prepare` |
| `game_name_invalid` | `path`, `title_id`, `emulator` | `games prepare` of a file without its title ID in its name (`[<title_id>]`), which the emulator names the pack by |
| `game_running` | `emulator` | `games prepare` while a game of the emulator runs: close it first |
| `prepare_unsupported` | `path`, `emulator` | `games prepare` of a game whose emulator runs it as it is |
| `prepare_busy` | `emulator` | A game is being prepared for the emulator: no other prepare, and no `run` of its games, until it ends |
| `prepare_failed` | `path`, `emulator`; `log` | The emulator's own tools could not prepare the game: `message` carries their last lines, `log` the file with the rest (absent when they wrote none) |
| `open_unsupported` | `emulator` | `emulators open` of an emulator with no interface a controller can drive (`openable` false in `emulators list`) |
| `arch_mismatch` | `emulator`, `expected`, `actual` | An emulator build for another CPU architecture |
| `invalid_file` | `emulator` (and `core`), or `key` and `path`, or `file` | The file to install is not an AppImage (ELF executable), not a core's archive (`core`), or not what its system file key says; `file`: a downloaded file that does not match its checksum, of armcade's own release (its `SHA256SUMS`, or missing from it) or of a core's own project (its `.sha256`) |
| `version_invalid` | `version` | A version name that cannot name a file |
| `system_files_missing` | `emulator`, `keys`, `build`; `core` when the core needs them, for the system at hand; `one_of`, the sets among them, each a list of keys of which one is enough | BIOS / keys / firmware required and absent |
| `system_file_unknown` | `emulator`, `key`, `keys` | A system file key the emulator does not read (`keys`: those it does) |
| `setting_invalid` | `key`, `value`, `kind`, `options` | Value outside the spec, or a preset not installed (`options` only for an enum: a preset's are in `config options`) |
| `setting_unsupported` | `key`, `emulator`; `core` with `--core` | The emulator, or its core, has no such setting; from `config options`, or it is not a preset |
| `setting_scope` | `key`, `scope` | Setting not taken at that level (see [levels](#config-levels)) |
| `download_failed` | `url`, `status`; or `path`, `emulator` | Network or HTTP error (`status` only for HTTP errors); with `path`, an emulator's first-use download in `games prepare` of that game |
| `cancelled` | — | The user stopped armcade (Ctrl-C, SIGTERM) |
| `vulkan_missing` | — | No Vulkan driver installed (doctor) |
| `disk_low` | `path`, `free`, `needed`; `emulator` | Less free space than armcade needs for its data (doctor), a game's copy (`games copy`, `games move`) or, with `emulator`, preparing a game (`path`: the home folder) |
| `build_unavailable` | `emulator`, `version`, `arch`; `core` for a core | The release has no build for the device's architecture (`emulator` is `armcade` for `self update`); with `core`, the newest release of a core's own project has none, or not yet its checksum (`emulator` is the frontend) |
| `state_corrupt` | `file` | One of armcade's own files cannot be read |
| `io_failed` | `path`, `op` | A file could not be read or written (full disk, read-only folder, permissions; an archive whose game is damaged, in a 7z codec other than LZMA and LZMA2 or behind a password. One whose list of files cannot be read is `game_unknown`) |
| `auth_failed` | `service` | RetroAchievements rejected the credentials |
| `ra_unsupported` | `system`, `format` | RetroAchievements cannot identify the game: its system has no sets (`format` empty) or rcheevos cannot read files of `format` (`.wbfs`) for it (a problem of `ra hash`, `ra list` and `ra show`) |
| `ra_unhashable` | `path` | rcheevos could not hash the game, which RetroAchievements could identify: a disc whose executable it cannot find, a corrupt image; `message` says why (a problem of `ra hash`, `ra list` and `ra show`) |
| `ra_dump_unknown` | `hash` | RetroAchievements links no game with achievements to the dump's hash: the game has none, or another dump of it has them (a problem of `ra list` and `ra show`) |
| `exec_failed` | `emulator`, `errno` | `run` could not exec the emulator, or `games prepare` start it (`errno` 0: in a group of its own, which needs the user's systemd to make it and to answer for it) |
| `internal` | — | Bug; details in the log |
