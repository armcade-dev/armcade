package proc_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/armcade-dev/armcade/internal/proc"
)

func TestRunningFindsAProcessByTheFileItRuns(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip(err)
	}
	shell, err := os.ReadFile(sh)
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "program") // a file only this test runs
	if err := os.WriteFile(exe, shell, 0o700); err != nil {
		t.Fatal(err)
	}
	is := func(running string) bool { return running == exe }
	if proc.Running(is) {
		t.Fatal("found before it started")
	}
	cmd := exec.Command(exe, "-c", "read _")
	stdin, err := cmd.StdinPipe() // what it waits on
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if !proc.Running(is) {
		t.Error("not found while it runs")
	}
	_ = stdin.Close()
	_ = cmd.Wait()
	if proc.Running(is) {
		t.Error("found once it ended")
	}
}
