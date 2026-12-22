package proc_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"

	"github.com/armcade-dev/armcade/internal/proc"
)

func TestALockIsHeldByOneAtATime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "made", "a.lock")
	first, err := proc.Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := proc.Lock(path); !errors.Is(err, proc.ErrLocked) {
		t.Errorf("a second lock: got %v, want proc.ErrLocked", err)
	}
	first.Unlock()
	second, err := proc.Lock(path)
	if err != nil {
		t.Fatalf("after the first was given back: %v", err)
	}
	second.Unlock()
}

func TestAskingWhetherAFileIsLockedDoesNotLockIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.lock")
	if locked, err := proc.Locked(path); err != nil || locked {
		t.Errorf("a file that is not there: got %v, %v, want not locked", locked, err)
	}
	held, err := proc.Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	if locked, err := proc.Locked(path); err != nil || !locked {
		t.Errorf("a held lock: got %v, %v, want locked", locked, err)
	}
	held.Unlock()
	if locked, err := proc.Locked(path); err != nil || locked {
		t.Errorf("a lock given back: got %v, %v, want not locked", locked, err)
	}
}

// The lock is the kernel's: it goes with its holder, however that ends, and what the holder started does not keep
// it.
func TestALockEndsWithItsHolderAndNotWithWhatItStarted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.lock")
	never := never(t)
	// The holder is this test's own binary, run again to take the lock, start a child that stays, and die.
	holder := exec.Command(os.Args[0], "-test.run=^TestHoldALock$")
	holder.Env = append(os.Environ(), "ARMCADE_TEST_LOCK="+path, "ARMCADE_TEST_NEVER="+never)
	t.Cleanup(func() { // the child ends even when the test fails before it lets it go
		if w, err := os.OpenFile(never, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			_, _ = w.WriteString("\n")
			_ = w.Close()
		}
	})
	out, err := holder.Output()
	if err != nil {
		t.Fatalf("the holder: %v\n%s", err, out)
	}
	if locked, err := proc.Locked(path); err != nil || locked {
		t.Errorf("after its holder died, its child still running: got %v, %v, want not locked", locked, err)
	}
	// The holder's child outlived it, which is what makes the above a proof: it opens the pipe to read, sooner or
	// later, and until it does there is no reader (ENXIO). A child that is gone never does.
	giveUp := time.Now().Add(10 * time.Second) // only a failure waits that long
	for {
		w, err := os.OpenFile(never, os.O_WRONLY|syscall.O_NONBLOCK, 0)
		if errors.Is(err, syscall.ENXIO) && time.Now().Before(giveUp) {
			runtime.Gosched()
			continue
		}
		if err != nil {
			t.Fatalf("the holder's child is gone, so it proves nothing: %v", err)
		}
		_, _ = w.WriteString("\n") // ends the child
		_ = w.Close()
		return
	}
}

// TestHoldALock is the holder of TestALockEndsWithItsHolderAndNotWithWhatItStarted, and nothing as a test.
func TestHoldALock(t *testing.T) {
	path := os.Getenv("ARMCADE_TEST_LOCK")
	if path == "" {
		return
	}
	if _, err := proc.Lock(path); err != nil {
		t.Fatal(err)
	}
	child := exec.Command("sh", "-c", `read _ < "$0"`, os.Getenv("ARMCADE_TEST_NEVER"))
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	os.Exit(0) // with the lock held
}

func TestALocksNoteOutlivesItsHolder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.lock")
	lock, err := proc.Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.SetNote([]byte("a long note")); err != nil {
		t.Fatal(err)
	}
	if err := lock.SetNote([]byte("short")); err != nil {
		t.Fatal(err)
	}
	lock.Unlock()
	next, err := proc.Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Unlock()
	if note, err := next.Note(); err != nil || string(note) != "short" {
		t.Errorf("got %q, %v, want the last note alone", note, err)
	}
}

// A start that never ends, as systemd's may, ends with its command's context.
func TestStartEndsWithItsCommandsContext(t *testing.T) {
	bin, started, never := t.TempDir(), never(t), never(t)
	script := "#!/bin/sh\necho started > '" + started + "'\nread _ < '" + never + "'\n"
	if err := os.WriteFile(filepath.Join(bin, "systemd-run"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		result <- proc.Start(proc.Group{Name: "armcade-test-never-started"}, exec.CommandContext(ctx, "true"))
	}()
	running := make(chan error, 1)
	go func() {
		_, err := os.ReadFile(started) // returns once the stand-in runs
		running <- err
	}()
	select {
	case err := <-running:
		if err != nil {
			t.Fatal(err)
		}
	case err := <-result:
		// nobody writes the pipe now: the read is let go, so the test ends
		if w, openErr := os.OpenFile(started, os.O_WRONLY|syscall.O_NONBLOCK, 0); openErr == nil {
			_ = w.Close()
		}
		t.Fatalf("the start ended before its stand-in ran: %v", err)
	}
	cancel()
	if err := <-result; err == nil {
		t.Error("got a group started, want an error")
	}
}
