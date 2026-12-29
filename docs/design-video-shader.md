# Design: `video_shader`, RetroArch's shader as a setting

Status: implemented in the CLI and the plugin, not released; what is left is at the end. Its content is in `cli.md`
and `emulators.md`: this file goes once the rest is done. Levels came later (`emulators.md`, "Settings"): the shader
has one for all of RetroArch too, and a core's is `core`, not `emulator`.

## Goal

Choose the shader preset RetroArch draws a core's games with (a CRT or LCD filter) from the plugin, per core and
per game, without opening RetroArch's menu.

## Decisions

- **Layers are the emulator's own.** RetroArch loads presets per core and per game, so those are the layers: no
  system layer is invented. Systems sharing a core (Genesis Plus GX: Mega Drive, Master System, Game Gear, Sega CD)
  share its shader; a game's own value, or another core for the system, tells them apart.
- **The catalog is what is installed.** The CLI lists the presets under RetroArch's `shaders/`; it does not know
  them. Its only knowledge is a short list of recommended ones, in the adapter, as with the recommended cores.
- **RetroArch's own files hold the value**, so armcade keeps no state and a preset saved from RetroArch's menu
  lands in the same place.

Not in scope: a shader's parameters (RetroArch's menu: Start+Select → Quick Menu → Shaders), a live preview, other
emulators' post-processing. The layer for all cores (`global.slangp`) came later, with the setting levels.

## Contract

Additive: no `api` bump. The plugin release that bundles this CLI must render `preset` (today it draws any kind
but `enum` as a folder picker).

### The setting

`video_shader`, a vocabulary key (not `shader`: `async_shaders` and `precompile_shaders` are about GPU shader
compilation). Scopes `emulator` (with `--core`, any core) and `game`. Its kind is new:

| Kind | Value |
|---|---|
| `preset` | `off`, or one of the emulator's installed presets, by its path under the emulator's preset folder (`crt/zfast-crt.slangp`) |

`config specs` gives it without `options`, with `default: "off"`; `cores` is the core asked for:

```json
{"key": "video_shader", "kind": "preset", "scopes": ["emulator", "game"], "default": "off",
 "cores": ["snes9x"], "native": "config/{core}/{core}.slangp, a game's config/{core}/{game}.slangp",
 "value": "crt/zfast-crt.slangp", "from": "emulator"}
```

`native` is the same text for every core: a spec is declared without the home, which names a core's folder.

- A `preset`'s values are the adapter's to list (an optional interface, given the home), for `config set` to
  validate and `config options` to print. A value that is neither `off` nor listed is `setting_invalid` (`kind`
  `preset`, no `options` param).
- `config unset`: removes the layer's value; a game takes its core's again.
- A layer holding what armcade did not write (a preset saved from RetroArch's menu) reads as any value outside
  the spec does today: `value` empty and `stored`, here the file's name.
- Without `--core` or `--game`: `setting_scope`.
- With `--game`, the core is the one the game runs on (its own choice, else its system's); a game that does not run
  on RetroArch has no such setting. RetroArch names a game's preset after its file, so the game needs no identity
  here: SNES, PC Engine and the other cartridges without one take it too.

### Its options

```sh
armcade config options video_shader --emulator retroarch --core snes9x --json
```

```json
{"ok": true, "data": {"emulator": "retroarch", "key": "video_shader", "options": [
  {"value": "crt/zfast-crt.slangp", "recommended": true},
  {"value": "handheld/lcd3x.slangp"}
]}}
```

Recommended ones first (those of `--game`'s system, or of `--core`'s systems), then by value; `off` is not listed.
A key of another kind is `setting_unsupported`: its options are in `config specs`. Before RetroArch's resources are installed the list is empty.

## RetroArch

RetroArch (1.22.2, `gfx/video_shader_parse.c`) loads the first preset it finds in `config/` (armcade's
`rgui_config_directory`): `<Core>/<game>.slangp`, `<Core>/<folder>.slangp`, `<Core>/<Core>.slangp`, `global.slangp`.
It stops at the first file: a game's preset hides its core's whatever it holds.

| | Core | Game |
|---|---|---|
| File | `config/<Core>/<Core>.slangp` | `config/<Core>/<game>.slangp` |
| A preset | `#reference "<absolute path of the preset>"` | the same |
| `off` | `shaders = "1"`, `shader0 = "<shaders>/stock.slang"` | the same |
| Unset | no file | no file |

- `<Core>` is the core's `library_name`: the one armcade knows (a core with options, or `library` in
  `retroarch_cores.json`), else the `corename` of its `.info`
  in `info/` (parsed for this). A core without `.info` (not installed) fails as a core that is not installed does.
- `<game>` is the base name, without extension, of the file `run` hands RetroArch: the `.m3u` of a disc set, its
  first disc for a core that loads no playlist.
- Read: no file is unset; one `#reference` into `shaders/` is that preset; that stock pass alone is `off`; anything
  else is `stored`.
- `Preparer` pins `video_shader_enable` and `auto_shaders_enable` to `true`.
- Listed: every `.slangp` under `shaders/`. Recommended: lists of paths in the adapter by a system's screen (CRT,
  LCD; none for the systems of 3D games); a game takes its system's, a core those of every system it runs. A path
  not installed is not marked.

## Plugin

- A `preset` setting is a picker fed by `config options`: the recommended first, the rest grouped by the value's
  first folder. Names are shown as they are; only `off` is translated.
- On a core's (a system's) screen it says the choice holds for every system the core runs.

## To check on the device

Done on the Odin 3 (RetroArch 1.22.2, glcore): a core's `#reference` loads; a preset with `shaders = "0"` crashes
RetroArch, so `off` is a stock pass, which loads over the core's preset; `corename` is the folder for the eight
cores run there, and is not for 13 others (`library` in `retroarch_cores.json`, read from RetroArch's log or the core).

The recommended CRT presets run a SNES game at 549 fps or more there. The picker works from Steam,
and a game started there shows its core's shader.

## Tests

- Adapter: set, get, unset, `off` and `stored` at both layers against a temporary config folder; listing a fake
  `shaders/`.
- Contract goldens: `config specs --core` with `video_shader`, `config options`, `setting_invalid` for a preset.

## Order

1. CLI: the `preset` kind, `config options`, the adapter, docs and changelog.
2. On the device: the checks above; the recommended list.
3. Plugin: the picker.
