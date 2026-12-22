package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"time"
)

// progressLine is one progress report of a job with --json, printed before its envelope (docs/cli.md#output).
type progressLine struct {
	Type     string  `json:"type"`     // always "progress": tells it from the envelope
	Step     string  `json:"step"`     // "download", "copy", "scan"; a prepare's "tools", "code", "shaders"
	Item     string  `json:"item"`     // what the step works on: an emulator ID, a game's path
	Progress float64 `json:"progress"` // 0..1; stays 0 when the total is unknown
}

// progress reports how far a step of a job went: as JSON lines on stdout with --json, every whole percent, or as
// text on stderr, every ten percent. Reporting by thresholds keeps the output short and the same on every run.
type progress struct {
	env   *Env
	line  progressLine
	text  string // "downloading Eden v0.2.1"
	total int64  // ≤ 0 when unknown
	last  int    // last percent reported
}

func newProgress(env *Env, step, item, text string, total int64) *progress {
	return &progress{env: env, line: progressLine{Type: "progress", Step: step, Item: item}, text: text, total: total, last: -1}
}

// at reports done units of total.
func (p *progress) at(done int64) {
	pct, every := 0, 10
	if p.env.JSON {
		every = 1
	}
	if p.total > 0 {
		pct = int(min(done, p.total) * 100 / p.total)
	}
	if pct -= pct % every; pct == p.last {
		return
	}
	p.last = pct
	if p.env.JSON {
		p.line.Progress = float64(pct) / 100
		_ = json.NewEncoder(p.env.Stdout).Encode(p.line) // a lost progress line must not fail the job
		return
	}
	if p.total <= 0 {
		_, _ = fmt.Fprintf(p.env.Stderr, "%s…\n", p.text)
		return
	}
	_, _ = fmt.Fprintf(p.env.Stderr, "%s: %d%%\n", p.text, pct)
}

// reader reports the bytes read from r.
func (p *progress) reader(r io.Reader) io.Reader {
	p.at(0)
	return &countingReader{r: r, report: p.at}
}

type countingReader struct {
	r      io.Reader
	n      int64
	report func(int64)
}

func (c *countingReader) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.n += int64(n)
	c.report(c.n)
	return n, err
}

// scanEvery is how often a listing reports the folder its walk is in.
const scanEvery = 250 * time.Millisecond

// scanProgress returns what tells a listing's walk is alive: given the folder the walk is in as often as it likes, it
// prints a progress line of step "scan" with that folder, at most every scanEvery and the first only after one, so
// a quick listing prints none. progress stays 0: how many files are to come is unknown. Lines go to out, which
// items share from another goroutine (a syncWriter).
func scanProgress(out io.Writer, now func() time.Time) func(dir string) {
	last := now()
	return func(dir string) {
		if t := now(); t.Sub(last) >= scanEvery {
			last = t
			_ = json.NewEncoder(out).Encode(progressLine{Type: "progress", Step: "scan", Item: dir}) // a lost one fails nothing
		}
	}
}

// syncWriter lets two goroutines write lines to w: each json.Encoder.Encode is one Write, so lines never mix.
type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *syncWriter) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(b)
}
