# AGENTS.md

Rules for anyone, person or agent, changing this repository. The README says what armcade is; this file says how
to work on it.

## What this is

`armcade` is the CLI of [Armcade](https://armcade.dev): it recognises games, installs and configures emulators and
runs games on SteamOS-like handhelds, aarch64 first. The UI is the Decky plugin,
[armcade-decky](https://github.com/armcade-dev/armcade-decky), which calls this CLI for everything.

Read before changing anything: [`docs/architecture.md`](docs/architecture.md) (the split, flows, contracts) and
[`docs/cli.md`](docs/cli.md) (commands, JSON, error codes). [`docs/emulators.md`](docs/emulators.md) says what is set
up in each emulator and why; [`docs/roadmap.md`](docs/roadmap.md) what is left.

## The split

- The CLI never produces UI or translated text and never calls Steam. The plugin never decides what a file is, how
  a game starts or what a setting means: it asks the CLI.
- Armcade keeps no game list: a game is its path. Steam's shortcuts are the plugin's source of truth.
- Every shortcut runs `~/.local/share/armcade/bin/armcade`: `run <path>` for a game, so games launch without the
  plugin; `run --bios <system>` or `emulators open <name>` for the ones the plugin makes for the occasion.
- When the plugin lacks a command or a field, add it here, with its contract golden, rather than working around it
  there.

## The contract

- `--json` prints one envelope, `{"ok": true, "data": {…}}` or `{"ok": false, "error": {code, params, message}}`;
  jobs print JSON-lines progress first. Exit codes 0, 1, 2.
- `code` and `params` are the contract, translated by the plugin; `message` and `help` are English fallbacks.
  Setting keys and option values are contract too.
- `internal/cli/testdata/contract/` holds the exact output of each command. Changing one of those files changes the
  contract: `go test ./internal/cli -run TestJSONContract -update`, then review the diff.
- A contract change that breaks the plugin is a breaking change: `feat!:` with a `BREAKING CHANGE:` footer, and bump
  `api` (`armcade version --json`). While `0.x`, it bumps the minor version.
- Settings screens come from `config specs`: each emulator declares its own keys and options; never assume one
  emulator's options for another.

## Code

- Go, standard library first; no heavy dependency without a reason.
- Strings that act as an enum get a named type and typed constants prefixed with the type name
  (`type RunType string`, `RunTypeMounted`). Open sets of identifiers (setting keys, emulator ids, option values)
  stay plain strings.
- Slices and maps are created with their size when it is known. `iter.Seq` where a caller streams; not everywhere.
- The emulator catalog lists builds only; what belongs to a program (RetroArch's cores, its resources) lives in its
  adapter, shared by every build.
- Errors carry a code from `internal/errs` and the params a UI needs to explain them.
- Emulators must never show a dialog a controller cannot answer: quit confirmations, wizards and update prompts
  stay off. A build's first install binds player 1 to Steam's virtual pad (`controller steam`).
- Armcade never downloads games, BIOS, firmware or keys.
- Tests check behaviour, not implementation; no sleeps or timing to make them pass.

## Checks

What CI runs, and what every commit must pass:

```sh
go mod tidy -diff
go vet ./...
make test             # includes the contract goldens
golangci-lint run
make build-aarch64    # static, cross-compiled with zig cc (libchdr); also build-x86_64
```

armcade runs on Linux, and CI tests it there. On macOS it builds and most packages test, the emulators' settings
included; tests of AppImages, `/proc` or the device fail there: run them in a Linux container.

## On a device

- Copy `dist/armcade-linux-aarch64` to the device's `~/.local/share/armcade/bin/armcade`.
- Ask the user for the device's address and password; never store them in a file.
- Run the CLI with an explicit environment: no Decky `LD_LIBRARY_PATH`, `XDG_RUNTIME_DIR=/run/user/<uid>`. An
  emulator started over SSH needs the session's display (`DISPLAY=:0`, `GAMESCOPE_WAYLAND_DISPLAY=gamescope-0`).
- `pkill -f <pattern>` over SSH also matches the remote shell running it: match the exact process.
- Ask before restarting Steam, and only with no game running.
- Treat the user's game collection as read-only.

## Git

- [Conventional Commits](https://www.conventionalcommits.org/): `type(scope): subject`, imperative, ≤ 72 chars.
  Types: `feat`, `fix`, `docs`, `refactor`, `test`, `perf`, `build`, `ci`, `chore`. Body only when the why is not
  obvious. One logical change per commit, each passing the checks.
- Branches `feat/<topic>` or `fix/<topic>`, merged into `main` with `git merge --no-ff` once CI is green. Never
  commit on `main` or rewrite it.
- A fix to a commit not merged yet goes into that commit (`git commit --fixup`, then `rebase -i --autosquash`); a
  fix to something on `main` is a new `fix:` commit on its own branch.
- Push only when asked.
- A user-visible change adds its line under `## [Unreleased]` in [`CHANGELOG.md`](CHANGELOG.md) in the same commit.
- Releases: an annotated tag `vX.Y.Z` on `main`; pushing it publishes the release (`release.yml`).
- Docs are minimal, lines ≤ 120 characters, the why over the what, updated in the same commit as the code.
- Never commit or print secrets: API keys, RetroAchievements tokens, passwords.
