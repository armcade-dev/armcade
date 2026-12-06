package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"iter"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
)

func rows(n int) iter.Seq2[any, []string] {
	return func(yield func(any, []string) bool) {
		for i := range n {
			if !yield(i, []string{fmt.Sprint("title", i), "", "path"}) {
				return
			}
		}
	}
}

func TestStreamPrintsATableAsItGrows(t *testing.T) {
	var out bytes.Buffer
	if err := (&Env{Stdout: &out}).stream(t.Context(), []string{"TITLE", "SYSTEM", "PATH"}, rows(120), "none"); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(lines) != 121 || !strings.HasPrefix(lines[0], "TITLE") || !strings.Contains(lines[1], " -  ") {
		t.Errorf("got %d lines: %q…", len(lines), lines[:2])
	}
	// The first block is out before the rows after it are read.
	var early bytes.Buffer
	shown := 0
	firstRows := func(yield func(any, []string) bool) {
		for i, row := range rows(rowsPerFlush + 1) {
			if i == rowsPerFlush {
				shown = strings.Count(early.String(), "\n")
			}
			if !yield(i, row) {
				return
			}
		}
	}
	if err := (&Env{Stdout: &early}).stream(t.Context(), []string{"TITLE", "SYSTEM", "PATH"}, firstRows, "none"); err != nil {
		t.Fatal(err)
	}
	if shown != rowsPerFlush+1 {
		t.Errorf("%d lines out before the last row, want the header and %d rows", shown, rowsPerFlush)
	}
}

func TestStreamPrintsJSONLinesAndTheCountLast(t *testing.T) {
	var out bytes.Buffer
	if err := (&Env{JSON: true, Stdout: &out}).stream(t.Context(), nil, rows(2), "none"); err != nil {
		t.Fatal(err)
	}
	if want := "0\n1\n{\"ok\":true,\"data\":{\"count\":2}}\n"; out.String() != want {
		t.Errorf("got %q, want %q", out.String(), want)
	}
}

func TestStreamStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	read := 0
	endless := func(yield func(any, []string) bool) {
		for i := 0; ; i++ {
			read++
			if i == 2 {
				cancel() // SIGTERM while the third item is on its way
			}
			if !yield(i, nil) {
				return
			}
		}
	}
	var out bytes.Buffer
	err := (&Env{JSON: true, Stdout: &out}).stream(ctx, nil, endless, "none")
	if coded, ok := errors.AsType[*errs.Error](err); !ok || coded.Code != errs.CodeCancelled {
		t.Fatalf("got %v, want cancelled", err)
	}
	if out.String() != "0\n1\n" || read != 3 {
		t.Errorf("printed %q after reading %d items, want the first two after three", out.String(), read)
	}
}
