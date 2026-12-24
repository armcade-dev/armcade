package cli

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/proc"
	"github.com/armcade-dev/armcade/internal/run"
	"github.com/armcade-dev/armcade/internal/systems"
)

// generatedOutput is what emulators made from a game (emulators.FileGenerator): what is there of it, and its bytes.
// A size is left out when it could not be counted in time: a folder of tens of thousands of files on a slow disk.
type generatedOutput struct {
	Size  *int64          `json:"size,omitempty"` // of all the files; none when one of them has none
	Files []generatedFile `json:"files"`
}

type generatedFile struct {
	Path string `json:"path"`
	Size *int64 `json:"size,omitempty"`
}

// generatedSizeWithin is how long games show spends counting the bytes of what was generated from a game: a game's
// page waits for it.
const generatedSizeWithin = 500 * time.Millisecond

// generatedBy is what one build's emulator made from a game, and is there.
type generatedBy struct {
	Build emulators.Build
	Files []string
}

// generators returns the builds whose emulator made files from game that are there, each with those files. A game
// may have been run with more than one, so every build is asked, not only the one that runs it now.
func generators(env *Env, builds emulators.Builds, game systems.File) []generatedBy {
	if game.Kind != systems.KindGame {
		return nil
	}
	var found []generatedBy
	for _, b := range builds.All() {
		generator, ok := b.Emulator.(emulators.FileGenerator)
		if !ok {
			continue
		}
		by := generatedBy{Build: b}
		for _, path := range generator.GeneratedFiles(env.homeOf(b), game) {
			if there(path) {
				by.Files = append(by.Files, path)
			}
		}
		if len(by.Files) > 0 {
			found = append(found, by)
		}
	}
	return found
}

// generatedPaths returns the files of found, each once, sorted.
func generatedPaths(found []generatedBy) []string {
	var paths []string
	for _, by := range found {
		for _, path := range by.Files {
			if !slices.Contains(paths, path) {
				paths = append(paths, path)
			}
		}
	}
	slices.Sort(paths)
	return paths
}

// generated returns what games show says of the files at paths, nil for none; their sizes as far as ctx lets them
// be counted.
func generated(ctx context.Context, paths []string) *generatedOutput {
	if len(paths) == 0 {
		return nil
	}
	out := &generatedOutput{Files: make([]generatedFile, 0, len(paths))}
	total, whole := int64(0), true
	for _, path := range paths {
		file := generatedFile{Path: path}
		if size, ok := sizeOf(ctx, path); ok {
			file.Size = &size
			total += size
		} else {
			whole = false
		}
		out.Files = append(out.Files, file)
	}
	if whole {
		out.Size = &total
	}
	return out
}

// sizeOf returns the bytes of a file, or of the regular files of a folder's tree, unless ctx ends first. What
// cannot be read counts as nothing.
func sizeOf(ctx context.Context, path string) (size int64, ok bool) {
	err := filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil && d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				size += info.Size()
			}
		}
		return nil // an unreadable subfolder must not stop the count
	})
	return size, err == nil
}

// removeGenerated deletes what emulators made from a game (found), and returns the paths deleted. What a
// preparation makes is deleted with that emulator's prepare lock held, and after ending what an armcade that died
// preparing left running, so nothing is removed under a tool that writes it: prepare_busy while a game is prepared.
func removeGenerated(env *Env, found []generatedBy) ([]string, error) {
	for _, by := range found {
		preparer, ok := by.Build.Emulator.(emulators.GamePreparer)
		if !ok {
			continue
		}
		lock, err := lockPrepare(env.prepareLock(by.Build))
		if err != nil {
			return nil, ofEmulator(err, by.Build)
		}
		defer lock.Unlock()
		err = env.Executor.Reclaim(prepareGroup(by.Build), lock.leftover(), preparer.Rival)
		switch {
		case errors.Is(err, proc.ErrUnavailable): // no groups here: no game was ever prepared, so none is now
		case err != nil:
			return nil, ofEmulator(groupFailure(err), by.Build)
		default:
			if err := lock.note(emulators.PrepareFiles{}); err != nil {
				return nil, err
			}
		}
	}
	for _, by := range found { // a launcher started outside armcade holds its stage before its packer runs, and after
		if slices.ContainsFunc(by.Files, run.StageInUse) {
			return nil, ofEmulator(errs.New(errs.CodePrepareBusy, nil, "a game is being prepared outside armcade"), by.Build)
		}
	}
	paths := generatedPaths(found)
	for _, path := range paths {
		if err := os.RemoveAll(path); err != nil {
			return nil, err
		}
	}
	return paths, nil
}
