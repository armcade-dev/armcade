package games

import (
	"iter"
	"math/rand/v2"
	"runtime"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func upTo(n int, read *atomic.Int32) iter.Seq[int] {
	return func(yield func(int) bool) {
		for i := range n {
			read.Add(1)
			if !yield(i) {
				return
			}
		}
	}
}

func TestOrderedKeepsTheOrderOfItsInput(t *testing.T) {
	var read atomic.Int32
	var got []int
	for v := range ordered(upTo(200, &read), 8, func(i int) int {
		time.Sleep(time.Duration(rand.IntN(500)) * time.Microsecond) // finishing out of order
		return i * 2
	}) {
		got = append(got, v)
	}
	want := make([]int, 200)
	for i := range want {
		want[i] = i * 2
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestOrderedStopsEarlyWithoutLeaks(t *testing.T) {
	before := runtime.NumGoroutine()
	var read, done atomic.Int32
	n := 0
	for range ordered(upTo(10_000, &read), 4, func(i int) int {
		time.Sleep(time.Duration(rand.IntN(200)) * time.Microsecond)
		done.Add(1)
		return i
	}) {
		if n++; n == 5 {
			break
		}
	}
	// Every goroutine has ended when ordered returns: the count is back where it was at once, not eventually.
	if after := runtime.NumGoroutine(); after > before {
		t.Errorf("%d goroutines before, %d after", before, after)
	}
	if r := read.Load(); r > 5+3*4 {
		t.Errorf("read %d values of the input, want only a few past the 5 taken", r)
	}
	if d := done.Load(); d > read.Load() {
		t.Errorf("computed %d of %d read", d, read.Load())
	}
}

func TestOrderedOfNothingYieldsNothing(t *testing.T) {
	var read atomic.Int32
	for range ordered(upTo(0, &read), 4, func(i int) int { return i }) {
		t.Error("yielded a value of no input")
	}
}
