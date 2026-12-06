package cli

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestScanProgressReportsAtMostEveryQuarterSecond(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	now := start
	var out bytes.Buffer
	scan := scanProgress(&out, func() time.Time { return now })
	for _, step := range []struct {
		after time.Duration
		dir   string
	}{{0, "/a"}, {100 * time.Millisecond, "/a"}, {250 * time.Millisecond, "/b"}, {400 * time.Millisecond, "/c"},
		{500 * time.Millisecond, "/d"}} {
		now = start.Add(step.after)
		scan(step.dir)
	}
	want := `{"type":"progress","step":"scan","item":"/b","progress":0}` + "\n" +
		`{"type":"progress","step":"scan","item":"/d","progress":0}` + "\n"
	if out.String() != want {
		t.Errorf("got %q, want %q", out.String(), want)
	}
}

func TestGamesListReportsTheFolderItWalksBeforeItsItems(t *testing.T) {
	dir := gameDir(t)
	env := testEnv(testDirs(t))
	tick := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	env.Now = func() time.Time { tick = tick.Add(time.Second); return tick } // every check is past due
	for _, long := range []string{"--long=false", "--long"} {
		r := runEnv(t, env, nil, "--json", "games", "list", long, dir)
		// One line per entry read (the game, notes.txt); the second may come after the game's item, which another
		// goroutine prints.
		lines := strings.Split(strings.TrimSuffix(r.stdout, "\n"), "\n")
		scan := `{"type":"progress","step":"scan","item":"` + dir + `","progress":0}`
		rest := slices.DeleteFunc(slices.Clone(lines[1:]), func(l string) bool { return l == scan })
		if r.code != ExitOK || len(lines) != 4 || lines[0] != scan || len(rest) != 2 ||
			!strings.Contains(rest[0], "Mario Kart") || rest[1] != `{"ok":true,"data":{"count":1}}` {
			t.Errorf("%s: got code %d, stdout %s", long, r.code, r.stdout)
		}
	}
	if r := runEnv(t, env, nil, "games", "list", dir); strings.Contains(r.stdout+r.stderr, "scan") {
		t.Errorf("without --json: got stdout %q, stderr %q", r.stdout, r.stderr)
	}
}
