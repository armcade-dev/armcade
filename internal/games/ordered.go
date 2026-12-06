package games

import (
	"iter"
	"os"
	"runtime"
	"strconv"
	"sync"
)

// workers is how many files are read at once: one per core by default, so recognising (reading headers, hashing
// a little) keeps every core busy and the reads of a slow card or disk overlap. ARMCADE_WORKERS overrides it, to
// measure a device (1: one file at a time).
func workers() int {
	if n, err := strconv.Atoi(os.Getenv("ARMCADE_WORKERS")); err == nil && n > 0 {
		return n
	}
	return runtime.NumCPU()
}

// Ordered yields f of each value of in, computed on every core (workers) and in in's order: for more work on each
// item of a listing that reads files, such as checking a game.
func Ordered[T, R any](in iter.Seq[T], f func(T) R) iter.Seq[R] { return ordered(in, workers(), f) }

// ordered yields f of each value of in, computed by n goroutines at once but yielded in in's order, each as soon as
// it and every one before it are done. At most 2n values are in flight, so a slow one holds back only a few. When
// the caller stops early, in stops being read and every goroutine ends before ordered returns.
func ordered[T, R any](in iter.Seq[T], n int, f func(T) R) iter.Seq[R] {
	return func(yield func(R) bool) {
		type job struct {
			v   T
			out chan R
		}
		jobs := make(chan job)
		pending := make(chan chan R, 2*n) // results to come, in in's order
		done := make(chan struct{})
		var wg sync.WaitGroup
		for range n {
			wg.Go(func() {
				for j := range jobs {
					j.out <- f(j.v) // buffered: a worker never waits for the caller
				}
			})
		}
		go func() {
			defer close(pending)
			defer close(jobs)
			for v := range in {
				select {
				case <-done: // checked first: the selects below may pick a ready send over done
					return
				default:
				}
				out := make(chan R, 1)
				select {
				case pending <- out:
				case <-done:
					return
				}
				select {
				case jobs <- job{v, out}:
				case <-done:
					return
				}
			}
		}()
		defer func() {
			close(done)
			for range pending { // until the reader of in has stopped
			}
			wg.Wait()
		}()
		for out := range pending {
			if !yield(<-out) {
				return
			}
		}
	}
}
