package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/run"
)

func TestRunMissingGameThenLast(t *testing.T) {
	dirs := testDirs(t)
	game := filepath.Join(t.TempDir(), "Mario Kart 8 Deluxe.nsp")

	r := runIn(t, dirs, "--json", "run", game)
	if d := decode(t, r.stdout); r.code != ExitError || d.Error == nil || d.Error.Code != errs.CodeGameMissing {
		t.Fatalf("run: code %d, envelope %+v", r.code, d)
	}

	r = runIn(t, dirs, "--json", "run", "--last")
	var last run.Result
	if err := json.Unmarshal(decode(t, r.stdout).Data, &last); err != nil {
		t.Fatal(err)
	}
	if r.code != ExitOK || last.Status != run.StatusFailed || last.Error == nil || last.Error.Code != errs.CodeGameMissing {
		t.Errorf("last: code %d, result %+v", r.code, last)
	}
}

func TestRunLastWithoutRuns(t *testing.T) {
	r := armcade(t, "--json", "run", "--last")
	if d := decode(t, r.stdout); r.code != ExitError || d.Error == nil || d.Error.Code != errs.CodeNotFound {
		t.Errorf("got code %d, envelope %+v", r.code, d)
	}
}

func TestRunArgs(t *testing.T) {
	for _, args := range [][]string{{"run"}, {"run", "--last", "/x.nsp"}, {"run", "/a.nsp", "/b.nsp"}} {
		if r := armcade(t, args...); r.code != ExitUsage {
			t.Errorf("%v: got code %d, want %d", args, r.code, ExitUsage)
		}
	}
}

func TestRunLastToleratesAFailureWithoutError(t *testing.T) {
	dirs := testDirs(t)
	if err := os.MkdirAll(dirs.Logs(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirs.Logs(), "last-run.json"), []byte(`{"path":"/x.nsp","ok":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := runIn(t, dirs, "run", "--last"); r.code != ExitOK || !strings.Contains(r.stdout, "unknown error") {
		t.Errorf("got code %d, stdout %q", r.code, r.stdout)
	}
}
