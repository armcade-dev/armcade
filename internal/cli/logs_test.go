package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func TestLogsRecordWhatChangedOrRan(t *testing.T) {
	dirs := testDirs(t)
	installEden(t, dirs)                                                   // logged
	runIn(t, dirs, "emulators", "list")                                    // only reads: not logged
	runIn(t, dirs, "config", "set", "--emulator", "eden", "language", "x") // logged, fails
	var out logsOutput
	r := runIn(t, dirs, "--json", "logs")
	if err := jsonData(t, r, &out); err != nil {
		t.Fatal(err)
	}
	want := []string{"start  emulators install eden", "done   emulators install eden",
		"start  config set --emulator eden language x", "failed config set --emulator eden language x: setting_invalid"}
	if len(out.Lines) != len(want) {
		t.Fatalf("got %q", out.Lines)
	}
	for i, w := range want {
		if !strings.Contains(out.Lines[i], w) {
			t.Errorf("line %d: %q lacks %q", i, out.Lines[i], w)
		}
	}
}

func TestLogsQuotePathsWithSpaces(t *testing.T) {
	if got := commandLine([]string{"run", "/sd/Mario Kart 8.nsp"}); got != `run "/sd/Mario Kart 8.nsp"` {
		t.Errorf("got %s", got)
	}
}

func TestLogsWithoutALog(t *testing.T) {
	if r := armcade(t, "logs"); r.code != ExitOK || r.stdout != "\n" {
		t.Errorf("code %d, stdout %q", r.code, r.stdout)
	}
	if r := armcade(t, "--json", "logs", "--follow"); r.code != ExitUsage {
		t.Errorf("--follow with --json: code %d", r.code)
	}
}

func TestFollowLogPrintsWhatIsAppended(t *testing.T) {
	path := t.TempDir() + "/armcade.log"
	write(t, path, "one\n")
	var out bytes.Buffer
	ctx, cancel := context.WithCancel(t.Context())
	tick := make(chan time.Time)
	done := make(chan error)
	go func() { done <- followLog(ctx, path, &out, tick) }()

	tick <- time.Time{} // one more loop
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("two\n")
	_ = f.Close()
	tick <- time.Time{} // a read after the append starts
	tick <- time.Time{} // and is over
	cancel()
	if err := <-done; err != nil || out.String() != "one\ntwo\n" {
		t.Errorf("got %q, %v", out.String(), err)
	}
}

// jsonData decodes the data of a command's --json envelope into v.
func jsonData(t *testing.T, r result, v any) error {
	t.Helper()
	return json.Unmarshal(decode(t, r.stdout).Data, v)
}
