package games

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/armcade-dev/armcade/internal/systems"
)

// noGames writes, under a new folder, a tree like a modern console's dump folder: 60,000 files no system takes,
// 100 to a folder, three folders deep.
func noGames(b *testing.B) string {
	b.Helper()
	root := b.TempDir()
	for i := range 600 {
		dir := filepath.Join(root, fmt.Sprintf("title%02d", i/30), fmt.Sprintf("part%02d", i%30), "data")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			b.Fatal(err)
		}
		for j := range 100 {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("chunk%03d.dat", j)), nil, 0o600); err != nil {
				b.Fatal(err)
			}
		}
	}
	return root
}

func BenchmarkListNoGames(b *testing.B) {
	root := noGames(b)
	opts := Options{Recursive: true, Systems: systems.All()}
	for b.Loop() {
		for range List([]string{root}, opts) {
		}
	}
}

func BenchmarkCandidatesNoGames(b *testing.B) {
	root := noGames(b)
	opts := Options{Recursive: true, Systems: systems.All()}
	for b.Loop() {
		for range Candidates([]string{root}, opts) {
		}
	}
}
