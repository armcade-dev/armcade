package emulatorstest

// bananaLauncher starts as Banana Native's AppRun does for --prepare: it works out the same folders from its
// environment and refuses a display (the real one would show dialogs). It leaves "started" in the home, so a test
// can tell it never ran.
const bananaLauncher = `#!/bin/sh
[ "$1" = --prepare ] || { echo "unexpected arguments: $*" >&2; exit 64; }
[ -z "$DISPLAY$WAYLAND_DISPLAY" ] || { echo "a display is set: dialogs would show" >&2; exit 64; }
[ "$APPDIR/AppRun" = "$APPIMAGE" ] || { echo "APPDIR and APPIMAGE are not the launch's" >&2; exit 64; }
f=$2
i=$(basename "$f" | sed -n 's/.*\[\([0-9A-Fa-f]\{16\}\)\].*/\1/p')
PE="$XDG_DATA_HOME/banananative/packer"; OUT="$HOME/Games/BananaNative/packs/$i"; LOGF="$PE/prepare-$i.log"
ST="$(dirname "$OUT")/.$i-prepare-x1y2z3"
mkdir -p "$PE" "$(dirname "$OUT")"
: > "$HOME/started"
`

// BananaLauncher returns a shell script standing in for Banana Native's AppRun asked to --prepare a game: body runs
// with f (the game file), i (its title ID), PE (the packer's folder), OUT (the pack's), LOGF (the packer's log) and
// ST (the stage the new pack is made in, which the body makes: BananaStage).
func BananaLauncher(body string) string { return bananaLauncher + body }

// BananaStage is a BananaLauncher body that makes the stage, with a new pack half made in it.
const BananaStage = `mkdir -p "$ST/pack"; : > "$ST/lock"
`

// BananaPacked is a BananaLauncher body that writes the pack, as the launcher does when its packer ended well.
const BananaPacked = `mkdir -p "$OUT"; printf 'format\t1\ntitle_id\t%s\nname\tGame\n' "$i" > "$OUT/pack.tsv"
`

// PeanutsLauncher is a shell script standing in for Peanuts Native's AppRun asked to --prepare a package: with the
// keys, it writes the .nup named in its log, the pack, and the note of where the .nup is.
const PeanutsLauncher = `#!/bin/sh
[ "$1" = --prepare ] && [ -f "$NX_KEYS" ] || { echo "unexpected arguments or no keys: $*" >&2; exit 64; }
i=010093801237C000; PE="$XDG_DATA_HOME/peanutsnative/packer"; C="$XDG_CONFIG_HOME/peanutsnative"
mkdir -p "$PE" "$C" "$PN_PACKS/$i"
printf '  [   0.1s] romfs   1 / 2 MiB  \r  [   0.2s] romfs   2 / 2 MiB  \n  main: rewriting /x/main\nprogress 1 1 translate\n' > "$PE/prepare-$i.log"
shift; for f in "$@"; do echo "$f"; done > "$PE/$i.inputs"
: > "$PN_NUP_DIR/Dread [$i][v327680].nup"; echo "$PN_NUP_DIR/Dread [$i][v327680].nup" > "$C/$i.nup"
printf 'title_id\t%s\nversion\t327680\n' "$i" > "$PN_PACKS/$i/pack.tsv"
`
